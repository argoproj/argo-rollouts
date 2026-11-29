package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/argoproj/argo-rollouts/utils/plugin"

	istioutil "github.com/argoproj/argo-rollouts/utils/istio"

	goPlugin "github.com/hashicorp/go-plugin"

	rolloutsConfig "github.com/argoproj/argo-rollouts/utils/config"

	"k8s.io/apimachinery/pkg/util/wait"

	"k8s.io/client-go/dynamic/dynamicinformer"
	kubeinformers "k8s.io/client-go/informers"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	notificationcontroller "github.com/argoproj/notifications-engine/pkg/controller"

	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
	log "github.com/sirupsen/logrus"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	appsinformers "k8s.io/client-go/informers/apps/v1"
	batchinformers "k8s.io/client-go/informers/batch/v1"
	coreinformers "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/analysis"
	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/experiments"
	"github.com/argoproj/argo-rollouts/ingress"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	rolloutscheme "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/scheme"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout"
	"github.com/argoproj/argo-rollouts/service"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	"github.com/argoproj/argo-rollouts/utils/queue"
	"github.com/argoproj/argo-rollouts/utils/record"
)

const (
	// DefaultRolloutResyncPeriod is the default time in seconds for rollout resync period
	DefaultRolloutResyncPeriod = 15 * 60

	// DefaultHealthzPort is the default port to check controller's health
	DefaultHealthzPort = 8080

	// DefaultMetricsPort is the default port to expose the metrics endpoint
	DefaultMetricsPort = 8090

	// DefaultRolloutThreads is the default number of rollout worker threads to start with the controller
	DefaultRolloutThreads = 10

	// DefaultExperimentThreads is the default number of experiment worker threads to start with the controller
	DefaultExperimentThreads = 10

	// DefaultAnalysisThreads is the default number of analysis worker threads to start with the controller
	DefaultAnalysisThreads = 30

	// DefaultServiceThreads is the default number of service worker threads to start with the controller
	DefaultServiceThreads = 10

	// DefaultIngressThreads is the default number of ingress worker threads to start with the controller
	DefaultIngressThreads = 10

	// DefaultLeaderElect is the default true leader election should be enabled
	DefaultLeaderElect = true

	// DefaultLeaderElectionLeaseDuration is the default time in seconds that non-leader candidates will wait to force acquire leadership
	DefaultLeaderElectionLeaseDuration = 15 * time.Second

	// DefaultLeaderElectionRenewDeadline is the default time in seconds that the acting master will retry refreshing leadership before giving up
	DefaultLeaderElectionRenewDeadline = 10 * time.Second

	// DefaultLeaderElectionRetryPeriod is the default time in seconds that the leader election clients should wait between tries of actions
	DefaultLeaderElectionRetryPeriod = 2 * time.Second

	defaultLeaderElectionLeaseLockName = "argo-rollouts-controller-lock"
	listenAddr                         = "0.0.0.0:%d"
)

type LeaderElectionOptions struct {
	LeaderElect                 bool
	LeaderElectionNamespace     string
	LeaderElectionLeaseDuration time.Duration
	LeaderElectionRenewDeadline time.Duration
	LeaderElectionRetryPeriod   time.Duration
}

// leaseLockName returns the name of the lease lock used for leader election. When an
// instanceID is configured, it is appended to the default lock name so that controllers
// operating on different instance IDs against a shared cluster elect leaders independently.
// This mirrors Argo Workflows' behavior:
// https://github.com/argoproj/argo-workflows/blob/main/cmd/workflow-controller/main.go#L152
func leaseLockName(instanceID string) string {
	//Keep backwards compatibility for existing users
	if instanceID == "" {
		return defaultLeaderElectionLeaseLockName
	}
	return fmt.Sprintf("%s-%s", defaultLeaderElectionLeaseLockName, instanceID)
}

func NewLeaderElectionOptions() *LeaderElectionOptions {
	return &LeaderElectionOptions{
		LeaderElect:                 DefaultLeaderElect,
		LeaderElectionNamespace:     defaults.Namespace(),
		LeaderElectionLeaseDuration: DefaultLeaderElectionLeaseDuration,
		LeaderElectionRenewDeadline: DefaultLeaderElectionRenewDeadline,
		LeaderElectionRetryPeriod:   DefaultLeaderElectionRetryPeriod,
	}
}

// Manager is the controller implementation for Argo-Rollout resources
type Manager struct {
	wg                      *sync.WaitGroup
	metricsServer           *metrics.MetricsServer
	healthzServer           *http.Server
	rolloutController       *rollout.Controller
	experimentController    *experiments.Controller
	analysisController      *analysis.Controller
	serviceController       *service.Controller
	ingressController       *ingress.Controller
	notificationsController notificationcontroller.NotificationController

	rolloutSynced                 cache.InformerSynced
	experimentSynced              cache.InformerSynced
	analysisRunSynced             cache.InformerSynced
	analysisTemplateSynced        cache.InformerSynced
	clusterAnalysisTemplateSynced cache.InformerSynced
	serviceSynced                 cache.InformerSynced
	ingressSynced                 cache.InformerSynced
	jobSynced                     cache.InformerSynced
	jobPodsSynced                 cache.InformerSynced
	replicasSetSynced             cache.InformerSynced
	configMapSynced               cache.InformerSynced
	secretSynced                  cache.InformerSynced

	rolloutWorkqueue     workqueue.RateLimitingInterface
	serviceWorkqueue     workqueue.RateLimitingInterface
	ingressWorkqueue     workqueue.RateLimitingInterface
	experimentWorkqueue  workqueue.RateLimitingInterface
	analysisRunWorkqueue workqueue.RateLimitingInterface

	refResolver rollout.TemplateRefResolver

	kubeClientSet kubernetes.Interface

	namespace string

	// instanceID is the value of the --instance-id flag. When set, it is appended to the
	// leader election lease lock name so that controllers operating on different instance IDs
	// against a shared cluster elect leaders independently (see leaseLockName).
	instanceID string

	dynamicInformerFactory               dynamicinformer.DynamicSharedInformerFactory
	clusterDynamicInformerFactory        dynamicinformer.DynamicSharedInformerFactory
	istioDynamicInformerFactory          dynamicinformer.DynamicSharedInformerFactory
	namespaced                           bool
	kubeInformerFactory                  kubeinformers.SharedInformerFactory
	replicaSetInformerFactory            kubeinformers.SharedInformerFactory
	notificationConfigMapInformerFactory kubeinformers.SharedInformerFactory
	notificationSecretInformerFactory    kubeinformers.SharedInformerFactory
	jobInformerFactory                   kubeinformers.SharedInformerFactory
	istioPrimaryDynamicClient            dynamic.Interface

	onlyAnalysisMode bool

	// The two things that leading asks of the cluster outside of the informers and the
	// controllers. They are functions so that a test of Run can answer them itself; the
	// constructors set them to ask the cluster.

	// newLeaseLock returns the lock that leader election is held with.
	newLeaseLock func(name, namespace, identity string) resourcelock.Interface
	// istioExists reports whether the cluster has Istio. Not used in analysis-only mode.
	istioExists func() bool
}

// clusterLeaseLock is the lock of the controllers that share a cluster: a Lease of that name.
func (c *Manager) clusterLeaseLock(name, namespace, identity string) resourcelock.Interface {
	return &resourcelock.LeaseLock{
		LeaseMeta:  metav1.ObjectMeta{Name: name, Namespace: namespace},
		Client:     c.kubeClientSet.CoordinationV1(),
		LockConfig: resourcelock.ResourceLockConfig{Identity: identity},
	}
}

// NewAnalysisManager returns a new manager that only runs the analysis controller. It exits the
// process when the manager cannot be created: use NewManagerFromOptions to get the error instead.
func NewAnalysisManager(
	namespace string,
	kubeclientset kubernetes.Interface,
	argoprojclientset clientset.Interface,
	jobInformer batchinformers.JobInformer,
	jobPodsInformer coreinformers.PodInformer,
	analysisRunInformer informers.AnalysisRunInformer,
	analysisTemplateInformer informers.AnalysisTemplateInformer,
	clusterAnalysisTemplateInformer informers.ClusterAnalysisTemplateInformer,
	resyncPeriod time.Duration,
	metricsPort int,
	healthzPort int,
	k8sRequestProvider *metrics.K8sRequestsCountProvider,
	dynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	clusterDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	namespaced bool,
	kubeInformerFactory kubeinformers.SharedInformerFactory,
	jobInformerFactory kubeinformers.SharedInformerFactory,
	analysisSharedSecretNamespace string,
	analysisSharedSecretMode analysis.SharedSecretMode,
) *Manager {
	cm, err := newAnalysisManager(
		namespace,
		kubeclientset,
		argoprojclientset,
		jobInformer,
		jobPodsInformer,
		analysisRunInformer,
		analysisTemplateInformer,
		clusterAnalysisTemplateInformer,
		resyncPeriod,
		metricsPort,
		healthzPort,
		k8sRequestProvider,
		dynamicInformerFactory,
		clusterDynamicInformerFactory,
		namespaced,
		kubeInformerFactory,
		jobInformerFactory,
		analysisSharedSecretNamespace,
		analysisSharedSecretMode,
	)
	if err != nil {
		log.Fatal(err)
	}
	return cm
}

// newAnalysisManager is NewAnalysisManager, except that it returns its errors instead of exiting
// the process.
func newAnalysisManager(
	namespace string,
	kubeclientset kubernetes.Interface,
	argoprojclientset clientset.Interface,
	jobInformer batchinformers.JobInformer,
	jobPodsInformer coreinformers.PodInformer,
	analysisRunInformer informers.AnalysisRunInformer,
	analysisTemplateInformer informers.AnalysisTemplateInformer,
	clusterAnalysisTemplateInformer informers.ClusterAnalysisTemplateInformer,
	resyncPeriod time.Duration,
	metricsPort int,
	healthzPort int,
	k8sRequestProvider *metrics.K8sRequestsCountProvider,
	dynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	clusterDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	namespaced bool,
	kubeInformerFactory kubeinformers.SharedInformerFactory,
	jobInformerFactory kubeinformers.SharedInformerFactory,
	analysisSharedSecretNamespace string,
	analysisSharedSecretMode analysis.SharedSecretMode,
) (*Manager, error) {
	if err := rolloutscheme.AddToScheme(scheme.Scheme); err != nil {
		return nil, err
	}
	log.Info("Creating event broadcaster")

	metricsAddr := fmt.Sprintf(listenAddr, metricsPort)
	metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:                          metricsAddr,
		RolloutLister:                 nil,
		AnalysisRunLister:             analysisRunInformer.Lister(),
		AnalysisTemplateLister:        analysisTemplateInformer.Lister(),
		ClusterAnalysisTemplateLister: clusterAnalysisTemplateInformer.Lister(),
		ExperimentLister:              nil,
		K8SRequestProvider:            k8sRequestProvider,
	})

	healthzServer := NewHealthzServer(fmt.Sprintf(listenAddr, healthzPort))
	analysisRunWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "AnalysisRuns")
	recorder := record.NewEventRecorder(kubeclientset, metrics.MetricRolloutEventsTotal, metrics.MetricNotificationFailedTotal, metrics.MetricNotificationSuccessTotal, metrics.MetricNotificationSend, nil, false)
	analysisController := analysis.NewController(analysis.ControllerConfig{
		KubeClientSet:                 kubeclientset,
		ArgoProjClientset:             argoprojclientset,
		AnalysisRunInformer:           analysisRunInformer,
		JobInformer:                   jobInformer,
		JobPodsInformer:               jobPodsInformer,
		ResyncPeriod:                  resyncPeriod,
		AnalysisRunWorkQueue:          analysisRunWorkqueue,
		MetricsServer:                 metricsServer,
		Recorder:                      recorder,
		AnalysisSharedSecretNamespace: analysisSharedSecretNamespace,
		SharedSecretMode:              analysisSharedSecretMode,
	})

	cm := &Manager{
		wg:                            &sync.WaitGroup{},
		metricsServer:                 metricsServer,
		healthzServer:                 healthzServer,
		jobSynced:                     jobInformer.Informer().HasSynced,
		jobPodsSynced:                 jobPodsInformer.Informer().HasSynced,
		analysisRunSynced:             analysisRunInformer.Informer().HasSynced,
		analysisTemplateSynced:        analysisTemplateInformer.Informer().HasSynced,
		clusterAnalysisTemplateSynced: clusterAnalysisTemplateInformer.Informer().HasSynced,
		analysisRunWorkqueue:          analysisRunWorkqueue,
		analysisController:            analysisController,
		namespace:                     namespace,
		kubeClientSet:                 kubeclientset,
		dynamicInformerFactory:        dynamicInformerFactory,
		clusterDynamicInformerFactory: clusterDynamicInformerFactory,
		namespaced:                    namespaced,
		kubeInformerFactory:           kubeInformerFactory,
		jobInformerFactory:            jobInformerFactory,
		onlyAnalysisMode:              true,
	}
	cm.newLeaseLock = cm.clusterLeaseLock

	_, err := rolloutsConfig.InitializeConfig(kubeclientset, defaults.DefaultRolloutsConfigMapName)
	if err != nil {
		return nil, fmt.Errorf("Failed to init config: %w", err)
	}

	err = plugin.DownloadPlugins(plugin.FileDownloaderImpl{}, kubeclientset)
	if err != nil {
		return nil, fmt.Errorf("Failed to download plugins: %w", err)
	}

	return cm, nil
}

// NewManager returns a new manager to manage all the controllers. It exits the process when the
// manager cannot be created: use NewManagerFromOptions to get the error instead.
func NewManager(
	namespace string,
	kubeclientset kubernetes.Interface,
	argoprojclientset clientset.Interface,
	dynamicclientset dynamic.Interface,
	smiclientset smiclientset.Interface,
	discoveryClient discovery.DiscoveryInterface,
	replicaSetInformer appsinformers.ReplicaSetInformer,
	servicesInformer coreinformers.ServiceInformer,
	ingressWrap *ingressutil.IngressWrap,
	jobInformer batchinformers.JobInformer,
	jobPodsInformer coreinformers.PodInformer,
	rolloutsInformer informers.RolloutInformer,
	experimentsInformer informers.ExperimentInformer,
	analysisRunInformer informers.AnalysisRunInformer,
	analysisTemplateInformer informers.AnalysisTemplateInformer,
	clusterAnalysisTemplateInformer informers.ClusterAnalysisTemplateInformer,
	istioPrimaryDynamicClient dynamic.Interface,
	istioVirtualServiceInformer cache.SharedIndexInformer,
	istioDestinationRuleInformer cache.SharedIndexInformer,
	notificationConfigMapInformerFactory kubeinformers.SharedInformerFactory,
	notificationSecretInformerFactory kubeinformers.SharedInformerFactory,
	resyncPeriod time.Duration,
	instanceID string,
	metricsPort int,
	healthzPort int,
	k8sRequestProvider *metrics.K8sRequestsCountProvider,
	nginxIngressClasses []string,
	albIngressClasses []string,
	dynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	clusterDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	istioDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	namespaced bool,
	kubeInformerFactory kubeinformers.SharedInformerFactory,
	replicaSetInformerFactory kubeinformers.SharedInformerFactory,
	jobInformerFactory kubeinformers.SharedInformerFactory,
	ephemeralMetadataThreads int,
	ephemeralMetadataPodRetries int,
	selfServiceNotificationEnabled bool,
	analysisSharedSecretNamespace string,
	analysisSharedSecretMode analysis.SharedSecretMode,
) *Manager {
	cm, err := newManager(
		namespace,
		kubeclientset,
		argoprojclientset,
		dynamicclientset,
		smiclientset,
		discoveryClient,
		replicaSetInformer,
		servicesInformer,
		ingressWrap,
		jobInformer,
		jobPodsInformer,
		rolloutsInformer,
		experimentsInformer,
		analysisRunInformer,
		analysisTemplateInformer,
		clusterAnalysisTemplateInformer,
		istioPrimaryDynamicClient,
		istioVirtualServiceInformer,
		istioDestinationRuleInformer,
		notificationConfigMapInformerFactory,
		notificationSecretInformerFactory,
		resyncPeriod,
		instanceID,
		metricsPort,
		healthzPort,
		k8sRequestProvider,
		nginxIngressClasses,
		albIngressClasses,
		dynamicInformerFactory,
		clusterDynamicInformerFactory,
		istioDynamicInformerFactory,
		namespaced,
		kubeInformerFactory,
		replicaSetInformerFactory,
		jobInformerFactory,
		ephemeralMetadataThreads,
		ephemeralMetadataPodRetries,
		selfServiceNotificationEnabled,
		analysisSharedSecretNamespace,
		analysisSharedSecretMode,
	)
	if err != nil {
		log.Fatal(err)
	}
	return cm
}

// newManager is NewManager, except that it returns its errors instead of exiting the process.
func newManager(
	namespace string,
	kubeclientset kubernetes.Interface,
	argoprojclientset clientset.Interface,
	dynamicclientset dynamic.Interface,
	smiclientset smiclientset.Interface,
	discoveryClient discovery.DiscoveryInterface,
	replicaSetInformer appsinformers.ReplicaSetInformer,
	servicesInformer coreinformers.ServiceInformer,
	ingressWrap *ingressutil.IngressWrap,
	jobInformer batchinformers.JobInformer,
	jobPodsInformer coreinformers.PodInformer,
	rolloutsInformer informers.RolloutInformer,
	experimentsInformer informers.ExperimentInformer,
	analysisRunInformer informers.AnalysisRunInformer,
	analysisTemplateInformer informers.AnalysisTemplateInformer,
	clusterAnalysisTemplateInformer informers.ClusterAnalysisTemplateInformer,
	istioPrimaryDynamicClient dynamic.Interface,
	istioVirtualServiceInformer cache.SharedIndexInformer,
	istioDestinationRuleInformer cache.SharedIndexInformer,
	notificationConfigMapInformerFactory kubeinformers.SharedInformerFactory,
	notificationSecretInformerFactory kubeinformers.SharedInformerFactory,
	resyncPeriod time.Duration,
	instanceID string,
	metricsPort int,
	healthzPort int,
	k8sRequestProvider *metrics.K8sRequestsCountProvider,
	nginxIngressClasses []string,
	albIngressClasses []string,
	dynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	clusterDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	istioDynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	namespaced bool,
	kubeInformerFactory kubeinformers.SharedInformerFactory,
	replicaSetInformerFactory kubeinformers.SharedInformerFactory,
	jobInformerFactory kubeinformers.SharedInformerFactory,
	ephemeralMetadataThreads int,
	ephemeralMetadataPodRetries int,
	selfServiceNotificationEnabled bool,
	analysisSharedSecretNamespace string,
	analysisSharedSecretMode analysis.SharedSecretMode,
) (*Manager, error) {
	if err := rolloutscheme.AddToScheme(scheme.Scheme); err != nil {
		return nil, err
	}
	log.Info("Creating event broadcaster")

	metricsAddr := fmt.Sprintf(listenAddr, metricsPort)
	metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:                          metricsAddr,
		RolloutLister:                 rolloutsInformer.Lister(),
		AnalysisRunLister:             analysisRunInformer.Lister(),
		AnalysisTemplateLister:        analysisTemplateInformer.Lister(),
		ClusterAnalysisTemplateLister: clusterAnalysisTemplateInformer.Lister(),
		ExperimentLister:              experimentsInformer.Lister(),
		K8SRequestProvider:            k8sRequestProvider,
	})

	healthzServer := NewHealthzServer(fmt.Sprintf(listenAddr, healthzPort))
	rolloutWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Rollouts")
	experimentWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Experiments")
	analysisRunWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "AnalysisRuns")
	serviceWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Services")
	ingressWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Ingresses")

	refResolver := rollout.NewInformerBasedWorkloadRefResolver(namespace, dynamicclientset, discoveryClient, argoprojclientset, rolloutsInformer.Informer())
	apiFactory := notificationapi.NewFactory(record.NewAPIFactorySettings(analysisRunInformer), defaults.Namespace(), notificationSecretInformerFactory.Core().V1().Secrets().Informer(), notificationConfigMapInformerFactory.Core().V1().ConfigMaps().Informer())
	recorder := record.NewEventRecorder(kubeclientset, metrics.MetricRolloutEventsTotal, metrics.MetricNotificationFailedTotal, metrics.MetricNotificationSuccessTotal, metrics.MetricNotificationSend, apiFactory, selfServiceNotificationEnabled)
	toUnstructured := notificationcontroller.WithToUnstructured(objectToUnstructured)
	// The namespace-support controller reads per-namespace configs; that only makes sense with
	// self-service notifications. Without it a single config is used, and the namespace variant
	// logs spurious "trigger ... is not configured" errors for triggers it can't see.
	newNotificationController := notificationcontroller.NewController
	if selfServiceNotificationEnabled {
		newNotificationController = notificationcontroller.NewControllerWithNamespaceSupport
	}
	notificationsController := newNotificationController(dynamicclientset.Resource(v1alpha1.RolloutGVR), rolloutsInformer.Informer(), apiFactory, toUnstructured)

	rolloutController := rollout.NewController(rollout.ControllerConfig{
		Namespace:                       namespace,
		KubeClientSet:                   kubeclientset,
		ArgoProjClientset:               argoprojclientset,
		DynamicClientSet:                dynamicclientset,
		RefResolver:                     refResolver,
		SmiClientSet:                    smiclientset,
		ExperimentInformer:              experimentsInformer,
		AnalysisRunInformer:             analysisRunInformer,
		AnalysisTemplateInformer:        analysisTemplateInformer,
		ClusterAnalysisTemplateInformer: clusterAnalysisTemplateInformer,
		IstioPrimaryDynamicClient:       istioPrimaryDynamicClient,
		IstioVirtualServiceInformer:     istioVirtualServiceInformer,
		IstioDestinationRuleInformer:    istioDestinationRuleInformer,
		ReplicaSetInformer:              replicaSetInformer,
		ServicesInformer:                servicesInformer,
		IngressWrapper:                  ingressWrap,
		RolloutsInformer:                rolloutsInformer,
		ResyncPeriod:                    resyncPeriod,
		RolloutWorkQueue:                rolloutWorkqueue,
		ServiceWorkQueue:                serviceWorkqueue,
		IngressWorkQueue:                ingressWorkqueue,
		MetricsServer:                   metricsServer,
		Recorder:                        recorder,
		EphemeralMetadataThreads:        ephemeralMetadataThreads,
		EphemeralMetadataPodRetries:     ephemeralMetadataPodRetries,
	})

	experimentController := experiments.NewController(experiments.ControllerConfig{
		KubeClientSet:                   kubeclientset,
		ArgoProjClientset:               argoprojclientset,
		ReplicaSetInformer:              replicaSetInformer,
		ExperimentsInformer:             experimentsInformer,
		AnalysisRunInformer:             analysisRunInformer,
		AnalysisTemplateInformer:        analysisTemplateInformer,
		ClusterAnalysisTemplateInformer: clusterAnalysisTemplateInformer,
		ServiceInformer:                 servicesInformer,
		ResyncPeriod:                    resyncPeriod,
		RolloutWorkQueue:                rolloutWorkqueue,
		ExperimentWorkQueue:             experimentWorkqueue,
		MetricsServer:                   metricsServer,
		Recorder:                        recorder,
	})

	analysisController := analysis.NewController(analysis.ControllerConfig{
		KubeClientSet:                 kubeclientset,
		ArgoProjClientset:             argoprojclientset,
		AnalysisRunInformer:           analysisRunInformer,
		JobInformer:                   jobInformer,
		JobPodsInformer:               jobPodsInformer,
		ResyncPeriod:                  resyncPeriod,
		AnalysisRunWorkQueue:          analysisRunWorkqueue,
		MetricsServer:                 metricsServer,
		Recorder:                      recorder,
		AnalysisSharedSecretNamespace: analysisSharedSecretNamespace,
		SharedSecretMode:              analysisSharedSecretMode,
	})

	serviceController := service.NewController(service.ControllerConfig{
		Kubeclientset:     kubeclientset,
		Argoprojclientset: argoprojclientset,
		RolloutsInformer:  rolloutsInformer,
		ServicesInformer:  servicesInformer,
		RolloutWorkqueue:  rolloutWorkqueue,
		ServiceWorkqueue:  serviceWorkqueue,
		ResyncPeriod:      resyncPeriod,
		MetricsServer:     metricsServer,
	})

	ingressController := ingress.NewController(ingress.ControllerConfig{
		Client:           kubeclientset,
		IngressWrap:      ingressWrap,
		IngressWorkQueue: ingressWorkqueue,

		RolloutsInformer: rolloutsInformer,
		RolloutWorkQueue: rolloutWorkqueue,

		MetricsServer: metricsServer,

		ALBClasses:   albIngressClasses,
		NGINXClasses: nginxIngressClasses,
	})

	cm := &Manager{
		wg:                                   &sync.WaitGroup{},
		metricsServer:                        metricsServer,
		healthzServer:                        healthzServer,
		rolloutSynced:                        rolloutsInformer.Informer().HasSynced,
		serviceSynced:                        servicesInformer.Informer().HasSynced,
		ingressSynced:                        ingressWrap.HasSynced,
		jobSynced:                            jobInformer.Informer().HasSynced,
		jobPodsSynced:                        jobPodsInformer.Informer().HasSynced,
		experimentSynced:                     experimentsInformer.Informer().HasSynced,
		analysisRunSynced:                    analysisRunInformer.Informer().HasSynced,
		analysisTemplateSynced:               analysisTemplateInformer.Informer().HasSynced,
		clusterAnalysisTemplateSynced:        clusterAnalysisTemplateInformer.Informer().HasSynced,
		replicasSetSynced:                    replicaSetInformer.Informer().HasSynced,
		configMapSynced:                      notificationConfigMapInformerFactory.Core().V1().ConfigMaps().Informer().HasSynced,
		secretSynced:                         notificationSecretInformerFactory.Core().V1().Secrets().Informer().HasSynced,
		rolloutWorkqueue:                     rolloutWorkqueue,
		experimentWorkqueue:                  experimentWorkqueue,
		analysisRunWorkqueue:                 analysisRunWorkqueue,
		serviceWorkqueue:                     serviceWorkqueue,
		ingressWorkqueue:                     ingressWorkqueue,
		rolloutController:                    rolloutController,
		serviceController:                    serviceController,
		ingressController:                    ingressController,
		experimentController:                 experimentController,
		analysisController:                   analysisController,
		notificationsController:              notificationsController,
		refResolver:                          refResolver,
		namespace:                            namespace,
		instanceID:                           instanceID,
		kubeClientSet:                        kubeclientset,
		dynamicInformerFactory:               dynamicInformerFactory,
		clusterDynamicInformerFactory:        clusterDynamicInformerFactory,
		istioDynamicInformerFactory:          istioDynamicInformerFactory,
		namespaced:                           namespaced,
		kubeInformerFactory:                  kubeInformerFactory,
		replicaSetInformerFactory:            replicaSetInformerFactory,
		jobInformerFactory:                   jobInformerFactory,
		istioPrimaryDynamicClient:            istioPrimaryDynamicClient,
		notificationConfigMapInformerFactory: notificationConfigMapInformerFactory,
		notificationSecretInformerFactory:    notificationSecretInformerFactory,
	}
	cm.newLeaseLock = cm.clusterLeaseLock
	cm.istioExists = func() bool { return istioutil.DoesIstioExist(cm.istioPrimaryDynamicClient, cm.namespace) }

	_, err := rolloutsConfig.InitializeConfig(kubeclientset, defaults.DefaultRolloutsConfigMapName)
	if err != nil {
		return nil, fmt.Errorf("Failed to init config: %w", err)
	}

	err = plugin.DownloadPlugins(plugin.FileDownloaderImpl{}, kubeclientset)
	if err != nil {
		return nil, fmt.Errorf("Failed to download plugins: %w", err)
	}

	return cm, nil
}

// objectToUnstructured is the notifications-engine `WithToUnstructured` opt: it converts a typed
// metav1.Object into *unstructured.Unstructured via a JSON round-trip.
func objectToUnstructured(obj metav1.Object) (*unstructured.Unstructured, error) {
	data, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	res := &unstructured.Unstructured{}
	if err := json.Unmarshal(data, res); err != nil {
		return nil, err
	}
	return res, nil
}

// Run will sync informer caches and start controllers. It will block until stopCh
// is closed, at which point it will shutdown the workqueue and wait for
// controllers to finish processing their current work items.
//
// Run does not exit the process. When it cannot lead, because leader election cannot be set up or
// because the informer caches do not sync, it shuts down what it started and returns the error.
// It returns nil when ctx is done and, with leader election, when the lease is lost.
func (c *Manager) Run(ctx context.Context, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness int, electOpts *LeaderElectionOptions) error {
	defer runtime.HandleCrash()
	defer func() {
		log.Infof("Exiting Main Run function")
	}()

	go func() {
		log.Infof("Starting Healthz Server at %s", c.healthzServer.Addr)
		err := c.healthzServer.ListenAndServe()
		if err != nil {
			log.Error(fmt.Errorf("Healthz Server Error: %w", err))
		}
	}()

	go func() {
		log.Infof("Starting Metric Server at %s", c.metricsServer.Addr)
		if err := c.metricsServer.ListenAndServe(); err != nil {
			log.Error(fmt.Errorf("Metric Server Error: %w", err))
		}
	}()

	runErr := c.lead(ctx, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness, electOpts)

	log.Info("Shutting down workers")
	goPlugin.CleanupClients()

	if !c.onlyAnalysisMode {
		c.serviceWorkqueue.ShutDownWithDrain()
		c.ingressWorkqueue.ShutDownWithDrain()
		c.rolloutWorkqueue.ShutDownWithDrain()
		c.experimentWorkqueue.ShutDownWithDrain()
	}

	c.analysisRunWorkqueue.ShutDownWithDrain()

	ctxWithTimeout, cancel := context.WithTimeout(ctx, 5*time.Second) // give max of 10 seconds for http servers to shut down
	defer cancel()
	c.healthzServer.Shutdown(ctxWithTimeout)
	c.metricsServer.Shutdown(ctxWithTimeout)

	c.wg.Wait()

	return runErr
}

// lead calls startLeading, either directly or once leader election made this instance the leader,
// and then blocks until ctx is done or the leader election lease is lost. It returns the error
// that kept it from leading, if any. What it started is stopped when it returns.
func (c *Manager) lead(ctx context.Context, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness int, electOpts *LeaderElectionOptions) error {
	// startLeading and the leader election run under leadCtx, so that nothing they started is
	// left running when lead returns, whatever made it return.
	leadCtx, stopLeading := context.WithCancel(ctx)
	defer stopLeading()

	if !electOpts.LeaderElect {
		log.Info("Leader election is turned off. Running in single-instance mode")
		if err := c.startLeading(leadCtx, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}

	// id used to distinguish between multiple controller manager instances
	id, err := os.Hostname()
	if err != nil {
		return fmt.Errorf("Error getting hostname for leader election %w", err)
	}

	if electOpts.LeaderElectionNamespace == "" {
		return fmt.Errorf("Error LeaderElectionNamespace is empty")
	}

	// add a uniquifier so that two processes on the same host don't accidentally both become active
	id = id + "_" + string(uuid.NewUUID())
	log.Infof("Leaderelection get id %s", id)

	lockName := leaseLockName(c.instanceID)
	log.Infof("Using leader election lease lock name %s", lockName)

	// The leader elector calls OnStartedLeading on a goroutine of its own and does not wait for
	// it. leadOnce is what lets lead wait for startLeading and return its error.
	var (
		leadOnce sync.Once
		leadErr  error
	)
	elector, err := leaderelection.NewLeaderElector(leaderelection.LeaderElectionConfig{
		Lock:            c.newLeaseLock(lockName, electOpts.LeaderElectionNamespace, id),
		ReleaseOnCancel: false, // We can not set this to true because our context is sent on sig which means our code
		// is still running prior to calling cancel. We would need to shut down and then call cancel in order to set this to true.
		LeaseDuration: electOpts.LeaderElectionLeaseDuration,
		RenewDeadline: electOpts.LeaderElectionRenewDeadline,
		RetryPeriod:   electOpts.LeaderElectionRetryPeriod,
		Callbacks: leaderelection.LeaderCallbacks{
			OnStartedLeading: func(ctx context.Context) {
				log.Infof("I am the new leader: %s", id)
				leadOnce.Do(func() {
					leadErr = c.startLeading(ctx, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness)
					if leadErr != nil {
						// A leader that runs no controllers must not keep renewing the lease.
						stopLeading()
					}
				})
			},
			OnStoppedLeading: func() {
				log.Infof("OnStoppedLeading called, shutting down: %s, context err: %s", id, ctx.Err())
			},
			OnNewLeader: func(identity string) {
				log.Infof("New leader elected: %s", identity)
			},
		},
	})
	if err != nil {
		return fmt.Errorf("Error creating leader elector: %w", err)
	}
	elector.Run(leadCtx)

	// Do returns once a startLeading that had begun has returned, and keeps one that had not
	// begun from beginning now that the leader election is over. leadErr is final after it.
	leadOnce.Do(func() {})
	return leadErr
}

// startLeading starts the informers and, once their caches are synced, the controllers. It
// returns an error, without starting any controller, when ctx is done before the caches are synced.
func (c *Manager) startLeading(ctx context.Context, rolloutThreadiness, serviceThreadiness, ingressThreadiness, experimentThreadiness, analysisThreadiness int) error {
	defer runtime.HandleCrash()
	// Start the informer factories to begin populating the informer caches
	log.Info("Starting Controllers")

	// notice that there is no need to run Start methods in a separate goroutine. (i.e. go kubeInformerFactory.Start(stopCh)
	// Start method is non-blocking and runs all registered informers in a dedicated goroutine.
	c.dynamicInformerFactory.Start(ctx.Done())
	if !c.namespaced {
		c.clusterDynamicInformerFactory.Start(ctx.Done())
	}
	c.kubeInformerFactory.Start(ctx.Done())
	if c.replicaSetInformerFactory != nil {
		c.replicaSetInformerFactory.Start(ctx.Done())
	}

	c.jobInformerFactory.Start(ctx.Done())

	if c.onlyAnalysisMode {
		log.Info("Waiting for controller's informer caches to sync")
		if ok := cache.WaitForCacheSync(ctx.Done(), c.analysisRunSynced, c.analysisTemplateSynced, c.jobSynced, c.jobPodsSynced); !ok {
			return fmt.Errorf("failed to wait for caches to sync: %w", ctx.Err())
		}
		// only wait for cluster scoped informers to sync if we are running in cluster-wide mode
		if c.namespace == metav1.NamespaceAll {
			if ok := cache.WaitForCacheSync(ctx.Done(), c.clusterAnalysisTemplateSynced); !ok {
				return fmt.Errorf("failed to wait for cluster-scoped caches to sync: %w", ctx.Err())
			}
		}
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.analysisController.Run(ctx, analysisThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
	} else {

		c.notificationConfigMapInformerFactory.Start(ctx.Done())
		c.notificationSecretInformerFactory.Start(ctx.Done())
		if ok := cache.WaitForCacheSync(ctx.Done(), c.configMapSynced, c.secretSynced); !ok {
			return fmt.Errorf("failed to wait for configmap/secret caches to sync: %w", ctx.Err())
		}

		// Check if Istio installed on cluster before starting dynamicInformerFactory
		if c.istioExists() {
			c.istioDynamicInformerFactory.Start(ctx.Done())
		}

		// Wait for the caches to be synced before starting workers
		log.Info("Waiting for controller's informer caches to sync")
		if ok := cache.WaitForCacheSync(ctx.Done(), c.serviceSynced, c.ingressSynced, c.jobSynced, c.jobPodsSynced, c.rolloutSynced, c.experimentSynced, c.analysisRunSynced, c.analysisTemplateSynced, c.replicasSetSynced, c.configMapSynced, c.secretSynced); !ok {
			return fmt.Errorf("failed to wait for caches to sync: %w", ctx.Err())
		}
		// only wait for cluster scoped informers to sync if we are running in cluster-wide mode
		if c.namespace == metav1.NamespaceAll {
			if ok := cache.WaitForCacheSync(ctx.Done(), c.clusterAnalysisTemplateSynced); !ok {
				return fmt.Errorf("failed to wait for cluster-scoped caches to sync: %w", ctx.Err())
			}
		}

		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.rolloutController.Run(ctx, rolloutThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.serviceController.Run(ctx, serviceThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.ingressController.Run(ctx, ingressThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.experimentController.Run(ctx, experimentThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.analysisController.Run(ctx, analysisThreadiness) }, time.Second, ctx.Done())
			c.wg.Done()
		}()
		c.wg.Add(1)
		go func() {
			wait.Until(func() { c.notificationsController.Run(rolloutThreadiness, ctx.Done()) }, time.Second, ctx.Done())
			c.wg.Done()
		}()

	}
	log.Info("Started controller")
	return nil
}
