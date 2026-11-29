package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	notificationcontroller "github.com/argoproj/notifications-engine/pkg/controller"
	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
	k8srecord "k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/analysis"
	"github.com/argoproj/argo-rollouts/controller/metrics"
	experimentsController "github.com/argoproj/argo-rollouts/experiments"
	"github.com/argoproj/argo-rollouts/ingress"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	rolloutController "github.com/argoproj/argo-rollouts/rollout"
	"github.com/argoproj/argo-rollouts/service"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	"github.com/argoproj/argo-rollouts/utils/queue"
	"github.com/argoproj/argo-rollouts/utils/record"
)

var (
	alwaysReady        = func() bool { return true }
	noResyncPeriodFunc = func() time.Duration { return 0 }
)

// fixture gives a test a Manager to run that has no clientset. What Run asks
// of a cluster outside of the informers and the controllers, the Manager of
// the fixture asks of the fixture: the lock of the leader election is a
// record in memory, and there is no Istio.
type fixture struct {
	t *testing.T

	lock *memoryLock
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{}
	f.t = t

	f.lock = &memoryLock{}
	return f
}

// newLeaseLock is the Manager's newLeaseLock: it hands out the lock of the
// fixture and keeps what the Manager asked for.
func (f *fixture) newLeaseLock(name, namespace, identity string) resourcelock.Interface {
	f.lock.mu.Lock()
	defer f.lock.mu.Unlock()
	f.lock.name, f.lock.namespace, f.lock.identity = name, namespace, identity
	return f.lock
}

// noCluster is a client for a cluster that cannot be reached: a real client
// whose every call fails before it leaves the process. The rollout controller
// asks its cluster whether it has Istio as soon as it is started, and goes on
// asking as long as the answer is an error; this is who it asks.
func (f *fixture) noCluster(t *testing.T) dynamic.Interface {
	t.Helper()
	client, err := dynamic.NewForConfig(&rest.Config{
		Host: "no-cluster.invalid",
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("this test has no cluster")
		},
	})
	require.NoError(t, err)
	return client
}

// memoryLock is a lock for the leader election that lives in the test: what
// the Lease is in a cluster. Whoever asks first gets it and can renew it,
// unless updateErr says no.
type memoryLock struct {
	mu sync.Mutex
	// What the Manager asked a lock for.
	name, namespace, identity string
	record                    *resourcelock.LeaderElectionRecord
	// updateErr, if set, is asked before every update; an error it returns is
	// the answer to the update.
	updateErr func() error
}

func (l *memoryLock) Get(ctx context.Context) (*resourcelock.LeaderElectionRecord, []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.record == nil {
		return nil, nil, k8serrors.NewNotFound(schema.GroupResource{Group: "coordination.k8s.io", Resource: "leases"}, l.name)
	}
	record := *l.record
	raw, err := json.Marshal(record)
	return &record, raw, err
}

func (l *memoryLock) Create(ctx context.Context, ler resourcelock.LeaderElectionRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.record != nil {
		return k8serrors.NewAlreadyExists(schema.GroupResource{Group: "coordination.k8s.io", Resource: "leases"}, l.name)
	}
	l.record = &ler
	return nil
}

func (l *memoryLock) Update(ctx context.Context, ler resourcelock.LeaderElectionRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.updateErr != nil {
		if err := l.updateErr(); err != nil {
			return err
		}
	}
	l.record = &ler
	return nil
}

func (l *memoryLock) RecordEvent(string) {}

func (l *memoryLock) Identity() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.identity
}

func (l *memoryLock) Describe() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.namespace + "/" + l.name
}

// noEvents is the event recorder of the controllers of the fixture's Manager.
// They are started and given nothing to do, so there is nothing to record.
type noEvents struct{}

func (noEvents) Eventf(runtime.Object, record.EventOptions, string, ...any) {}
func (noEvents) Warnf(runtime.Object, record.EventOptions, string, ...any)  {}
func (noEvents) K8sRecorder() k8srecord.EventRecorder                       { return nil }

func (f *fixture) newManager(t *testing.T) *Manager {
	rolloutWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Rollouts")
	serviceWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Services")
	ingressWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Ingresses")
	experimentWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Experiments")
	analysisRunWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "AnalysisRuns")

	cm := &Manager{
		wg:                                   &sync.WaitGroup{},
		healthzServer:                        NewHealthzServer(fmt.Sprintf(listenAddr, 8080)),
		rolloutSynced:                        alwaysReady,
		experimentSynced:                     alwaysReady,
		analysisRunSynced:                    alwaysReady,
		analysisTemplateSynced:               alwaysReady,
		clusterAnalysisTemplateSynced:        alwaysReady,
		serviceSynced:                        alwaysReady,
		ingressSynced:                        alwaysReady,
		jobSynced:                            alwaysReady,
		jobPodsSynced:                        alwaysReady,
		replicasSetSynced:                    alwaysReady,
		configMapSynced:                      alwaysReady,
		secretSynced:                         alwaysReady,
		rolloutWorkqueue:                     rolloutWorkqueue,
		serviceWorkqueue:                     serviceWorkqueue,
		ingressWorkqueue:                     ingressWorkqueue,
		experimentWorkqueue:                  experimentWorkqueue,
		analysisRunWorkqueue:                 analysisRunWorkqueue,
		namespace:                            "",
		namespaced:                           false,
		notificationSecretInformerFactory:    kubeinformers.NewSharedInformerFactory(nil, noResyncPeriodFunc()),
		notificationConfigMapInformerFactory: kubeinformers.NewSharedInformerFactory(nil, noResyncPeriodFunc()),
		newLeaseLock:                         f.newLeaseLock,
		istioExists:                          func() bool { return false },
	}

	metricsAddr := fmt.Sprintf(listenAddr, 8090)
	cm.metricsServer = metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:               metricsAddr,
		K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
	})

	// The informers the controllers are built on. No factory here has a client, and none of
	// these three is started.
	i := informers.NewSharedInformerFactory(nil, noResyncPeriodFunc())
	k8sI := kubeinformers.NewSharedInformerFactory(nil, noResyncPeriodFunc())
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(nil, 0)
	istioVirtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
	istioDestinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

	// The factories the Manager starts when it leads. Nothing was asked of them, so there is
	// nothing for them to start.
	cm.dynamicInformerFactory = dynamicinformer.NewDynamicSharedInformerFactory(nil, 0)
	cm.clusterDynamicInformerFactory = dynamicinformer.NewDynamicSharedInformerFactory(nil, 0)
	cm.kubeInformerFactory = kubeinformers.NewSharedInformerFactory(nil, noResyncPeriodFunc())
	cm.jobInformerFactory = kubeinformers.NewSharedInformerFactory(nil, noResyncPeriodFunc())
	cm.istioDynamicInformerFactory = dynamicinformer.NewDynamicSharedInformerFactory(nil, 0)

	ingressWrapper, err := ingressutil.NewIngressWrapper(ingressutil.IngressModeNetworking, nil, k8sI)
	assert.NoError(t, err)

	cm.rolloutController = rolloutController.NewController(rolloutController.ControllerConfig{
		Namespace:                       metav1.NamespaceAll,
		ExperimentInformer:              i.Argoproj().V1alpha1().Experiments(),
		AnalysisRunInformer:             i.Argoproj().V1alpha1().AnalysisRuns(),
		AnalysisTemplateInformer:        i.Argoproj().V1alpha1().AnalysisTemplates(),
		ClusterAnalysisTemplateInformer: i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		ReplicaSetInformer:              k8sI.Apps().V1().ReplicaSets(),
		ServicesInformer:                k8sI.Core().V1().Services(),
		IngressWrapper:                  ingressWrapper,
		RolloutsInformer:                i.Argoproj().V1alpha1().Rollouts(),
		IstioPrimaryDynamicClient:       f.noCluster(t),
		IstioVirtualServiceInformer:     istioVirtualServiceInformer,
		IstioDestinationRuleInformer:    istioDestinationRuleInformer,
		ResyncPeriod:                    noResyncPeriodFunc(),
		RolloutWorkQueue:                rolloutWorkqueue,
		ServiceWorkQueue:                serviceWorkqueue,
		IngressWorkQueue:                ingressWorkqueue,
		MetricsServer:                   cm.metricsServer,
		Recorder:                        noEvents{},
	})

	cm.analysisController = analysis.NewController(analysis.ControllerConfig{
		AnalysisRunInformer:  i.Argoproj().V1alpha1().AnalysisRuns(),
		JobInformer:          k8sI.Batch().V1().Jobs(),
		JobPodsInformer:      k8sI.Core().V1().Pods(),
		ResyncPeriod:         noResyncPeriodFunc(),
		AnalysisRunWorkQueue: analysisRunWorkqueue,
		MetricsServer:        cm.metricsServer,
		Recorder:             noEvents{},
	})

	cm.ingressController = ingress.NewController(ingress.ControllerConfig{
		IngressWrap:      ingressWrapper,
		IngressWorkQueue: ingressWorkqueue,

		RolloutsInformer: i.Argoproj().V1alpha1().Rollouts(),
		RolloutWorkQueue: rolloutWorkqueue,
		ALBClasses:       []string{"alb"},
		NGINXClasses:     []string{"nginx"},
		MetricsServer:    cm.metricsServer,
	})

	cm.serviceController = service.NewController(service.ControllerConfig{
		RolloutsInformer: i.Argoproj().V1alpha1().Rollouts(),
		ServicesInformer: k8sI.Core().V1().Services(),
		RolloutWorkqueue: rolloutWorkqueue,
		ServiceWorkqueue: serviceWorkqueue,
		ResyncPeriod:     0,
		MetricsServer:    cm.metricsServer,
	})

	cm.experimentController = experimentsController.NewController(experimentsController.ControllerConfig{
		ReplicaSetInformer:              k8sI.Apps().V1().ReplicaSets(),
		ExperimentsInformer:             i.Argoproj().V1alpha1().Experiments(),
		AnalysisRunInformer:             i.Argoproj().V1alpha1().AnalysisRuns(),
		AnalysisTemplateInformer:        i.Argoproj().V1alpha1().AnalysisTemplates(),
		ClusterAnalysisTemplateInformer: i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		ServiceInformer:                 k8sI.Core().V1().Services(),
		ResyncPeriod:                    noResyncPeriodFunc(),
		RolloutWorkQueue:                rolloutWorkqueue,
		ExperimentWorkQueue:             experimentWorkqueue,
		MetricsServer:                   cm.metricsServer,
		Recorder:                        noEvents{},
	})

	apiFactory := notificationapi.NewFactory(record.NewAPIFactorySettings(i.Argoproj().V1alpha1().AnalysisRuns()), "default", k8sI.Core().V1().Secrets().Informer(), k8sI.Core().V1().ConfigMaps().Informer())
	// The notifications controller is given no client: its informer is never started, so it
	// has nothing to send and nothing to write.
	cm.notificationsController = notificationcontroller.NewController(nil, i.Argoproj().V1alpha1().Rollouts().Informer(), apiFactory,
		notificationcontroller.WithToUnstructured(func(obj metav1.Object) (*unstructured.Unstructured, error) {
			return nil, nil
		}),
	)

	return cm
}

// apiClients are real clients for an API server that only knows its version
// and answers that nothing else exists (newTestAPIServer). NewManager and
// NewAnalysisManager read the controller's ConfigMap when they are called,
// and end the process when the read fails; "not found" is an answer they go
// on with.
type apiClients struct {
	kube      kubernetes.Interface
	argoproj  clientset.Interface
	dynamic   dynamic.Interface
	smi       smiclientset.Interface
	discovery discovery.DiscoveryInterface
}

func newAPIClients(t *testing.T) apiClients {
	t.Helper()
	config := &rest.Config{Host: newTestAPIServer(t, "", 0).URL}
	var c apiClients
	var err error
	c.kube, err = kubernetes.NewForConfig(config)
	require.NoError(t, err)
	c.argoproj, err = clientset.NewForConfig(config)
	require.NoError(t, err)
	c.dynamic, err = dynamic.NewForConfig(config)
	require.NoError(t, err)
	c.smi, err = smiclientset.NewForConfig(config)
	require.NoError(t, err)
	c.discovery, err = discovery.NewDiscoveryClientForConfig(config)
	require.NoError(t, err)
	return c
}

func TestNewManager(t *testing.T) {
	// Constructor selection between NewController (global config) and
	// NewControllerWithNamespaceSupport (per-namespace configs) is driven by
	// selfServiceNotificationEnabled; both flag values must yield a usable Manager.
	for _, selfService := range []bool{false, true} {
		t.Run(fmt.Sprintf("selfService=%v", selfService), func(t *testing.T) {
			c := newAPIClients(t)

			i := informers.NewSharedInformerFactory(c.argoproj, noResyncPeriodFunc())
			k8sI := kubeinformers.NewSharedInformerFactory(c.kube, noResyncPeriodFunc())

			dynamicClient := c.dynamic
			dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, 0)
			istioVirtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
			istioDestinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

			mode, err := ingressutil.DetermineIngressMode("extensions/v1beta1", c.discovery)
			assert.NoError(t, err)
			ingressWrapper, err := ingressutil.NewIngressWrapper(mode, c.kube, k8sI)
			assert.NoError(t, err)

			k8sRequestProvider := &metrics.K8sRequestsCountProvider{}
			cm := NewManager(
				"default",
				c.kube,
				c.argoproj,
				dynamicClient,
				c.smi,
				c.discovery,
				k8sI.Apps().V1().ReplicaSets(),
				k8sI.Core().V1().Services(),
				ingressWrapper,
				k8sI.Batch().V1().Jobs(),
				k8sI.Core().V1().Pods(),
				i.Argoproj().V1alpha1().Rollouts(),
				i.Argoproj().V1alpha1().Experiments(),
				i.Argoproj().V1alpha1().AnalysisRuns(),
				i.Argoproj().V1alpha1().AnalysisTemplates(),
				i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
				dynamicClient,
				istioVirtualServiceInformer,
				istioDestinationRuleInformer,
				k8sI,
				k8sI,
				noResyncPeriodFunc(),
				"test",
				8090,
				8080,
				k8sRequestProvider,
				nil,
				nil,
				dynamicInformerFactory,
				nil,
				nil,
				false,
				nil,
				nil,
				nil,
				rolloutController.DefaultEphemeralMetadataThreads,
				rolloutController.DefaultEphemeralMetadataPodRetries,
				selfService,
				"",
				analysis.SharedSecretModeLabelFilter,
			)

			assert.NotNil(t, cm)
			assert.NotNil(t, cm.notificationsController)
			assert.Equal(t, "test", cm.instanceID)
		})
	}
}

func TestObjectToUnstructured(t *testing.T) {
	obj := &v1alpha1.Rollout{
		TypeMeta:   metav1.TypeMeta{APIVersion: "argoproj.io/v1alpha1", Kind: "Rollout"},
		ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "bar", Labels: map[string]string{"app": "demo"}},
	}
	u, err := objectToUnstructured(obj)
	require.NoError(t, err)
	assert.Equal(t, "Rollout", u.GetKind())
	assert.Equal(t, "foo", u.GetName())
	assert.Equal(t, "bar", u.GetNamespace())
	assert.Equal(t, "demo", u.GetLabels()["app"])
}

func TestNewAnalysisManager(t *testing.T) {
	c := newAPIClients(t)

	i := informers.NewSharedInformerFactory(c.argoproj, noResyncPeriodFunc())
	k8sI := kubeinformers.NewSharedInformerFactory(c.kube, noResyncPeriodFunc())

	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(c.dynamic, 0)

	k8sRequestProvider := &metrics.K8sRequestsCountProvider{}
	cm := NewAnalysisManager(
		"default",
		c.kube,
		c.argoproj,
		k8sI.Batch().V1().Jobs(),
		k8sI.Core().V1().Pods(),
		i.Argoproj().V1alpha1().AnalysisRuns(),
		i.Argoproj().V1alpha1().AnalysisTemplates(),
		i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		noResyncPeriodFunc(),
		8090,
		8080,
		k8sRequestProvider,
		nil,
		dynamicInformerFactory,
		false,
		nil,
		nil,
		"",
		analysis.SharedSecretModeLabelFilter,
	)

	assert.NotNil(t, cm)
}

func TestPrimaryController(t *testing.T) {
	f := newFixture(t)

	cm := f.newManager(t)
	electOpts := NewLeaderElectionOptions()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(5 * time.Second)
		cancel()
	}()
	cm.Run(ctx, 1, 1, 1, 1, 1, electOpts)
}

func TestPrimaryControllerSingleInstanceWithShutdown(t *testing.T) {
	f := newFixture(t)

	cm := f.newManager(t)
	electOpts := NewLeaderElectionOptions()
	electOpts.LeaderElect = false
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(5 * time.Second)
		cancel()
	}()
	cm.Run(ctx, 1, 1, 1, 1, 1, electOpts)
}

func TestLeaseLockName(t *testing.T) {
	tests := []struct {
		name       string
		instanceID string
		expected   string
	}{
		{
			name:       "no instance id uses the default lock name",
			instanceID: "",
			expected:   defaultLeaderElectionLeaseLockName,
		},
		{
			name:       "instance id is appended to the default lock name",
			instanceID: "my-instance",
			expected:   defaultLeaderElectionLeaseLockName + "-my-instance",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, leaseLockName(tt.instanceID))
		})
	}
}
