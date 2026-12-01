package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	notificationcontroller "github.com/argoproj/notifications-engine/pkg/controller"
	"github.com/go-logr/logr"
	log "github.com/sirupsen/logrus"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	"github.com/argoproj/argo-rollouts/rolloutplugin"
	statefulset "github.com/argoproj/argo-rollouts/rolloutplugin/plugins/statefulset"
	rolloutsConfig "github.com/argoproj/argo-rollouts/utils/config"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/record"
	"github.com/argoproj/argo-rollouts/utils/tolerantinformer"
)

// The RolloutPlugin controller (--controllers=rolloutplugin) is a controller-runtime manager with
// the plugins it drives and a notifications controller of its own. It is built with the other
// controllers and started on the leader only, after them, with the leader's context, so that it
// shares their lease. This is the wiring that cmd/rollouts-controller/main.go of upstream does
// inline, moved here so that NewManagerFromOptions and RunWithOptions build and run it as the
// binary does, also for a controller inside the e2e test binary.

// rolloutPluginController is what RunWithOptions starts once this instance leads.
type rolloutPluginController struct {
	mgr                     ctrl.Manager
	pluginManager           *rolloutplugin.DefaultPluginManager
	notificationsController notificationcontroller.NotificationController
	// notificationInformerFactories are started on the leader: the analysis-only manager does
	// not start them, and Start is a no-op for informers that are started already.
	notificationInformerFactories []kubeinformers.SharedInformerFactory
}

// newRolloutPluginScheme builds the runtime scheme used by the RolloutPlugin
// controller-runtime manager. It also points controller-runtime at a null logger so its
// "log.SetLogger never called" warning is suppressed (we use logrus for our own logging).
func newRolloutPluginScheme() *k8sruntime.Scheme {
	ctrl.SetLogger(logr.New(ctrllog.NullLogSink{}))

	scheme := k8sruntime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))
	return scheme
}

// newRolloutPluginController sets up the RolloutPlugin controller. It returns the errors that the
// binary of upstream ends the process with.
func newRolloutPluginController(
	config *rest.Config,
	namespace string,
	namespaced bool,
	instanceID string,
	instanceIDSelector labels.Requirement,
	selfServiceNotificationEnabled bool,
	kubeClient kubernetes.Interface,
	argoprojClient clientset.Interface,
	dynamicClient dynamic.Interface,
	dynamicInformerFactory dynamicinformer.DynamicSharedInformerFactory,
	notificationConfigMapInformerFactory kubeinformers.SharedInformerFactory,
	notificationSecretInformerFactory kubeinformers.SharedInformerFactory,
	metricsServer *metrics.MetricsServer,
) (*rolloutPluginController, error) {
	log.Info("Setting up RolloutPlugin controller")

	rolloutPluginCacheByObject := cache.ByObject{
		Label: labels.NewSelector().Add(instanceIDSelector),
	}
	mgrOpts := ctrl.Options{
		Scheme: newRolloutPluginScheme(),
		Metrics: metricsserver.Options{
			BindAddress: "0", // Disable metrics server, use standard controller's metrics
		},
		HealthProbeBindAddress: "0", // Disable health probe, use standard controller's healthz
		// Leave controller-runtime's own leader election disabled. Instead, this manager is
		// started only after the standard controllers win leadership (see the onStartedLeading
		// hook passed to Run by RunWithOptions), so the RolloutPlugin controller runs on the same
		// leader as the rest of the controllers using a single lease rather than a competing one.
		LeaderElection: false,
		Cache: cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&v1alpha1.RolloutPlugin{}: rolloutPluginCacheByObject,
			},
			// Workload watches cache only metadata, whose largest part is often
			// managedFields, which the controller never reads.
			DefaultTransform: func(obj any) (any, error) {
				if workload, ok := obj.(*metav1.PartialObjectMetadata); ok {
					workload.SetManagedFields(nil)
				}
				return obj, nil
			},
		},
	}
	if namespaced && namespace != metav1.NamespaceAll {
		log.WithField("namespace", namespace).Info("RolloutPlugin controller running in namespaced mode")
		mgrOpts.Cache.DefaultNamespaces = map[string]cache.Config{
			namespace: {},
		}
	} else {
		log.Info("RolloutPlugin controller running in cluster-scoped mode")
	}

	mgr, err := ctrl.NewManager(config, mgrOpts)
	if err != nil {
		return nil, fmt.Errorf("Failed to create controller-runtime manager: %w", err)
	}

	// Get the singleton plugin manager instance, seeded with the controller's
	// watch namespace so lazily loaded external RPC plugins get the right namespace.
	pluginManager := rolloutplugin.GetGlobalPluginManager(namespace)

	// Built-in plugins are opt-in via the argo-rollouts-config ConfigMap (resourcePlugins),
	// the same as external plugins. An entry with a builtin:// location (e.g.
	// "builtin://statefulset") registers the corresponding in-process plugin below.
	builtinFactories := map[string]rolloutplugin.BuiltinPluginFactory{
		"statefulset": func(logCtx *log.Entry, args []string) (rolloutplugin.ResourcePlugin, error) {
			return statefulset.NewPlugin(logCtx, config, args)
		},
	}
	cfg, err := rolloutsConfig.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("Failed to get config for built-in plugin registration: %w", err)
	}
	if err := pluginManager.RegisterBuiltinPlugins(cfg.GetAllPlugins(), builtinFactories); err != nil {
		return nil, fmt.Errorf("Failed to register built-in plugins: %w", err)
	}

	// Create EventRecorder for RolloutPlugin notifications
	rolloutPluginApiFactory := notificationapi.NewFactory(
		record.NewAPIFactorySettingsForRolloutPlugin(tolerantinformer.NewTolerantAnalysisRunInformer(dynamicInformerFactory)),
		defaults.Namespace(),
		notificationSecretInformerFactory.Core().V1().Secrets().Informer(),
		notificationConfigMapInformerFactory.Core().V1().ConfigMaps().Informer(),
	)
	rolloutPluginRecorder := record.NewEventRecorder(
		kubeClient,
		metrics.MetricRolloutPluginEventsTotal,
		metrics.MetricNotificationFailedTotal,
		metrics.MetricNotificationSuccessTotal,
		metrics.MetricNotificationSend,
		rolloutPluginApiFactory,
		selfServiceNotificationEnabled,
	)

	// Create NotificationController for RolloutPlugin for custom triggers.
	newRolloutPluginNotificationController := notificationcontroller.NewController
	if selfServiceNotificationEnabled {
		newRolloutPluginNotificationController = notificationcontroller.NewControllerWithNamespaceSupport
	}
	rolloutPluginNotificationsController := newRolloutPluginNotificationController(
		dynamicClient.Resource(v1alpha1.RolloutPluginGVR),
		tolerantinformer.NewTolerantRolloutPluginInformer(dynamicInformerFactory).Informer(),
		rolloutPluginApiFactory,
		notificationcontroller.WithToUnstructured(func(obj metav1.Object) (*unstructured.Unstructured, error) {
			data, err := json.Marshal(obj)
			if err != nil {
				return nil, err
			}
			res := &unstructured.Unstructured{}
			err = json.Unmarshal(data, res)
			if err != nil {
				return nil, err
			}
			return res, nil
		}),
	)

	// Set up the RolloutPlugin controller
	if err = (&rolloutplugin.RolloutPluginReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		KubeClientset:     kubeClient,
		ArgoProjClientset: argoprojClient,
		DynamicClientset:  dynamicClient,
		PluginManager:     pluginManager,
		InstanceID:        instanceID,
		MetricsServer:     metricsServer,
		Recorder:          rolloutPluginRecorder,
	}).SetupWithManager(mgr); err != nil {
		return nil, fmt.Errorf("Failed to setup RolloutPlugin controller: %w", err)
	}

	return &rolloutPluginController{
		mgr:                           mgr,
		pluginManager:                 pluginManager,
		notificationsController:       rolloutPluginNotificationsController,
		notificationInformerFactories: []kubeinformers.SharedInformerFactory{notificationConfigMapInformerFactory, notificationSecretInformerFactory},
	}, nil
}

// run starts the RolloutPlugin controllers with the leader's context and blocks until they have
// stopped, which they do when leaderCtx is done. It returns an error when they cannot be started
// or the controller-runtime manager fails; upstream's binary ends the process then. When the
// manager fails, the notifications controller is stopped too, so that run returns.
func (r *rolloutPluginController) run(leaderCtx context.Context, rolloutThreads int) error {
	leaderCtx, stop := context.WithCancel(leaderCtx)
	defer stop()

	// The analysis-only manager (--controllers=analysis,rolloutplugin) does not start the
	// notification informers, so start them here. Start is a no-op for already started ones.
	for _, factory := range r.notificationInformerFactories {
		factory.Start(leaderCtx.Done())
		for informerType, synced := range factory.WaitForCacheSync(leaderCtx.Done()) {
			if !synced {
				if leaderCtx.Err() != nil {
					return nil // leadership lost or shutting down
				}
				return fmt.Errorf("Failed to wait for RolloutPlugin notification %v cache to sync", informerType)
			}
		}
	}

	// Plugins create their clients and start their watches only on the leader.
	if err := r.pluginManager.Start(leaderCtx); err != nil {
		return fmt.Errorf("Failed to start RolloutPlugin plugins: %w", err)
	}

	var (
		pluginWg sync.WaitGroup
		mgrErr   error
	)

	// Start NotificationController for RolloutPlugin.
	pluginWg.Add(1)
	go func() {
		defer pluginWg.Done()
		log.Info("Starting RolloutPlugin notifications controller")
		r.notificationsController.Run(rolloutThreads, leaderCtx.Done())
		log.Info("RolloutPlugin notifications controller stopped")
	}()

	// Start controller-runtime manager for RolloutPlugin
	pluginWg.Add(1)
	go func() {
		defer pluginWg.Done()
		log.Info("Starting RolloutPlugin controller (controller-runtime)")
		if err := r.mgr.Start(leaderCtx); err != nil {
			log.WithError(err).Error("Error running RolloutPlugin controller")
			mgrErr = err
			stop()
			return
		}
		log.Info("RolloutPlugin controller stopped")
	}()

	pluginWg.Wait()
	return mgrErr
}
