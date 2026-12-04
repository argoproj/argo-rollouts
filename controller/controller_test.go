package controller

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	notificationcontroller "github.com/argoproj/notifications-engine/pkg/controller"
	smifake "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned/fake"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	discoveryfake "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/dynamic/dynamicinformer"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubeinformers "k8s.io/client-go/informers"
	k8sfake "k8s.io/client-go/kubernetes/fake"

	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/analysis"
	"github.com/argoproj/argo-rollouts/controller/metrics"
	experimentsController "github.com/argoproj/argo-rollouts/experiments"
	"github.com/argoproj/argo-rollouts/ingress"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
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

type fixture struct {
	t *testing.T

	client     *fake.Clientset
	kubeclient *k8sfake.Clientset
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{}
	f.t = t

	f.client = fake.NewSimpleClientset()
	f.kubeclient = k8sfake.NewSimpleClientset()
	return f
}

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
		kubeClientSet:                        f.kubeclient,
		namespace:                            "",
		namespaced:                           false,
		notificationSecretInformerFactory:    kubeinformers.NewSharedInformerFactoryWithOptions(f.kubeclient, noResyncPeriodFunc()),
		notificationConfigMapInformerFactory: kubeinformers.NewSharedInformerFactoryWithOptions(f.kubeclient, noResyncPeriodFunc()),
	}

	metricsAddr := fmt.Sprintf(listenAddr, 8090)
	cm.metricsServer = metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:               metricsAddr,
		K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
	})

	i := informers.NewSharedInformerFactory(f.client, noResyncPeriodFunc())
	k8sI := kubeinformers.NewSharedInformerFactory(f.kubeclient, noResyncPeriodFunc())
	tgbGVR := schema.GroupVersionResource{
		Group:    "elbv2.k8s.aws",
		Version:  "v1beta1",
		Resource: "targetgroupbindings",
	}
	vsvcGVR := istioutil.GetIstioVirtualServiceGVR()
	destGVR := istioutil.GetIstioDestinationRuleGVR()
	scheme := runtime.NewScheme()
	listMapping := map[schema.GroupVersionResource]string{
		tgbGVR:  "TargetGroupBindingList",
		vsvcGVR: vsvcGVR.Resource + "List",
		destGVR: destGVR.Resource + "List",
	}

	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listMapping)
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, 0)
	istioVirtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
	istioDestinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

	cm.dynamicInformerFactory = dynamicInformerFactory
	cm.clusterDynamicInformerFactory = dynamicInformerFactory
	cm.kubeInformerFactory = k8sI
	cm.jobInformerFactory = k8sI
	cm.istioPrimaryDynamicClient = dynamicClient
	cm.istioDynamicInformerFactory = dynamicInformerFactory

	mode, err := ingressutil.DetermineIngressMode("extensions/v1beta1", &discoveryfake.FakeDiscovery{})
	assert.NoError(t, err)
	ingressWrapper, err := ingressutil.NewIngressWrapper(mode, f.kubeclient, k8sI)
	assert.NoError(t, err)

	cm.rolloutController = rolloutController.NewController(rolloutController.ControllerConfig{
		Namespace:                       metav1.NamespaceAll,
		KubeClientSet:                   f.kubeclient,
		ArgoProjClientset:               f.client,
		DynamicClientSet:                dynamicClient,
		ExperimentInformer:              i.Argoproj().V1alpha1().Experiments(),
		AnalysisRunInformer:             i.Argoproj().V1alpha1().AnalysisRuns(),
		AnalysisTemplateInformer:        i.Argoproj().V1alpha1().AnalysisTemplates(),
		ClusterAnalysisTemplateInformer: i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		ReplicaSetInformer:              k8sI.Apps().V1().ReplicaSets(),
		ServicesInformer:                k8sI.Core().V1().Services(),
		IngressWrapper:                  ingressWrapper,
		RolloutsInformer:                i.Argoproj().V1alpha1().Rollouts(),
		IstioPrimaryDynamicClient:       dynamicClient,
		IstioVirtualServiceInformer:     istioVirtualServiceInformer,
		IstioDestinationRuleInformer:    istioDestinationRuleInformer,
		ResyncPeriod:                    noResyncPeriodFunc(),
		RolloutWorkQueue:                rolloutWorkqueue,
		ServiceWorkQueue:                serviceWorkqueue,
		IngressWorkQueue:                ingressWorkqueue,
		MetricsServer:                   cm.metricsServer,
		Recorder:                        record.NewFakeEventRecorder(),
	})

	cm.analysisController = analysis.NewController(analysis.ControllerConfig{
		KubeClientSet:        f.kubeclient,
		ArgoProjClientset:    f.client,
		AnalysisRunInformer:  i.Argoproj().V1alpha1().AnalysisRuns(),
		JobInformer:          k8sI.Batch().V1().Jobs(),
		JobPodsInformer:      k8sI.Core().V1().Pods(),
		ResyncPeriod:         noResyncPeriodFunc(),
		AnalysisRunWorkQueue: analysisRunWorkqueue,
		MetricsServer:        cm.metricsServer,
		Recorder:             record.NewFakeEventRecorder(),
	})

	cm.ingressController = ingress.NewController(ingress.ControllerConfig{
		Client:           f.kubeclient,
		IngressWrap:      ingressWrapper,
		IngressWorkQueue: ingressWorkqueue,

		RolloutsInformer: i.Argoproj().V1alpha1().Rollouts(),
		RolloutWorkQueue: rolloutWorkqueue,
		ALBClasses:       []string{"alb"},
		NGINXClasses:     []string{"nginx"},
		MetricsServer:    cm.metricsServer,
	})

	cm.serviceController = service.NewController(service.ControllerConfig{
		Kubeclientset:     f.kubeclient,
		Argoprojclientset: f.client,
		RolloutsInformer:  i.Argoproj().V1alpha1().Rollouts(),
		ServicesInformer:  k8sI.Core().V1().Services(),
		RolloutWorkqueue:  rolloutWorkqueue,
		ServiceWorkqueue:  serviceWorkqueue,
		ResyncPeriod:      0,
		MetricsServer:     cm.metricsServer,
	})

	cm.experimentController = experimentsController.NewController(experimentsController.ControllerConfig{
		KubeClientSet:                   f.kubeclient,
		ArgoProjClientset:               f.client,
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
		Recorder:                        record.NewFakeEventRecorder(),
	})

	apiFactory := notificationapi.NewFactory(record.NewAPIFactorySettings(i.Argoproj().V1alpha1().AnalysisRuns()), "default", k8sI.Core().V1().Secrets().Informer(), k8sI.Core().V1().ConfigMaps().Informer())
	// rolloutsInformer := rolloutinformers.NewRolloutInformer(f.client, "", time.Minute, cache.Indexers{})
	cm.notificationsController = notificationcontroller.NewController(dynamicClient.Resource(v1alpha1.RolloutGVR), i.Argoproj().V1alpha1().Rollouts().Informer(), apiFactory,
		notificationcontroller.WithToUnstructured(func(obj metav1.Object) (*unstructured.Unstructured, error) {
			return nil, nil
		}),
	)

	return cm
}

func TestNewManager(t *testing.T) {
	// Constructor selection between NewController (global config) and
	// NewControllerWithNamespaceSupport (per-namespace configs) is driven by
	// selfServiceNotificationEnabled; both flag values must yield a usable Manager.
	for _, selfService := range []bool{false, true} {
		t.Run(fmt.Sprintf("selfService=%v", selfService), func(t *testing.T) {
			f := newFixture(t)

			i := informers.NewSharedInformerFactory(f.client, noResyncPeriodFunc())
			k8sI := kubeinformers.NewSharedInformerFactory(f.kubeclient, noResyncPeriodFunc())

			scheme := runtime.NewScheme()
			listMapping := map[schema.GroupVersionResource]string{}
			dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listMapping)
			dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, 0)
			istioVirtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
			istioDestinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

			mode, err := ingressutil.DetermineIngressMode("extensions/v1beta1", &discoveryfake.FakeDiscovery{})
			assert.NoError(t, err)
			ingressWrapper, err := ingressutil.NewIngressWrapper(mode, f.kubeclient, k8sI)
			assert.NoError(t, err)

			k8sRequestProvider := &metrics.K8sRequestsCountProvider{}
			metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
				Addr:                          fmt.Sprintf(listenAddr, 8090),
				RolloutLister:                 i.Argoproj().V1alpha1().Rollouts().Lister(),
				AnalysisRunLister:             i.Argoproj().V1alpha1().AnalysisRuns().Lister(),
				AnalysisTemplateLister:        i.Argoproj().V1alpha1().AnalysisTemplates().Lister(),
				ClusterAnalysisTemplateLister: i.Argoproj().V1alpha1().ClusterAnalysisTemplates().Lister(),
				ExperimentLister:              i.Argoproj().V1alpha1().Experiments().Lister(),
				RolloutPluginLister:           i.Argoproj().V1alpha1().RolloutPlugins().Lister(),
				K8SRequestProvider:            k8sRequestProvider,
			})
			cm := NewManager(
				"default",
				f.kubeclient,
				f.client,
				dynamicClient,
				smifake.NewSimpleClientset(),
				&discoveryfake.FakeDiscovery{},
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
				metricsServer,
				8080,
				[]string{"nginx"},
				[]string{"alb"},
				dynamicInformerFactory,
				dynamicInformerFactory,
				dynamicInformerFactory,
				false,
				k8sI,
				k8sI,
				k8sI,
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
	f := newFixture(t)

	i := informers.NewSharedInformerFactory(f.client, noResyncPeriodFunc())
	k8sI := kubeinformers.NewSharedInformerFactory(f.kubeclient, noResyncPeriodFunc())

	scheme := runtime.NewScheme()
	listMapping := map[schema.GroupVersionResource]string{}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listMapping)
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, 0)

	k8sRequestProvider := &metrics.K8sRequestsCountProvider{}
	metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:                          fmt.Sprintf(listenAddr, 8090),
		AnalysisRunLister:             i.Argoproj().V1alpha1().AnalysisRuns().Lister(),
		AnalysisTemplateLister:        i.Argoproj().V1alpha1().AnalysisTemplates().Lister(),
		ClusterAnalysisTemplateLister: i.Argoproj().V1alpha1().ClusterAnalysisTemplates().Lister(),
		K8SRequestProvider:            k8sRequestProvider,
	})

	cm := NewAnalysisManager(
		"default",
		f.kubeclient,
		f.client,
		k8sI.Batch().V1().Jobs(),
		k8sI.Core().V1().Pods(),
		i.Argoproj().V1alpha1().AnalysisRuns(),
		i.Argoproj().V1alpha1().AnalysisTemplates(),
		i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		noResyncPeriodFunc(),
		metricsServer,
		8080,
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
	cm.Run(ctx, 1, 1, 1, 1, 1, electOpts, nil)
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
	cm.Run(ctx, 1, 1, 1, 1, 1, electOpts, nil)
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

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

func waitForListener(t *testing.T, addr string) {
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}, 10*time.Second, 10*time.Millisecond)
}

func TestRunClosesMetricsListenerWhileHealthzDrains(t *testing.T) {
	f := newFixture(t)
	cm := f.newManager(t)

	// A healthz request that only finishes when the test releases it.
	release := make(chan struct{})
	entered := make(chan struct{})
	cm.healthzServer.Addr = freeAddr(t)
	cm.healthzServer.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
	})
	cm.metricsServer.Addr = freeAddr(t)

	electOpts := NewLeaderElectionOptions()
	electOpts.LeaderElect = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		cm.Run(ctx, 1, 1, 1, 1, 1, electOpts)
	}()
	waitForListener(t, cm.healthzServer.Addr)
	waitForListener(t, cm.metricsServer.Addr)

	go func() {
		resp, err := http.Get("http://" + cm.healthzServer.Addr + "/")
		if err == nil {
			resp.Body.Close()
		}
	}()
	<-entered
	cancel()

	// The metrics server stops accepting connections without waiting for the healthz request.
	assert.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", cm.metricsServer.Addr)
		if err != nil {
			return true
		}
		conn.Close()
		return false
	}, 3*time.Second, 10*time.Millisecond)

	close(release)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
}
