// Package commands builds the cobra command of the Argo Rollouts controller.
// It lives in its own package so that tooling such as hack/gen-docs can build
// the command without running it.
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	notificationcontroller "github.com/argoproj/notifications-engine/pkg/controller"
	"github.com/argoproj/pkg/kubeclientmetrics"
	"github.com/go-logr/logr"
	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	_ "k8s.io/client-go/plugin/pkg/client/auth/azure"
	_ "k8s.io/client-go/plugin/pkg/client/auth/gcp"
	_ "k8s.io/client-go/plugin/pkg/client/auth/oidc"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/argoproj/argo-rollouts/metricproviders"
	"github.com/argoproj/argo-rollouts/rollout"
	"github.com/argoproj/argo-rollouts/rolloutplugin"
	statefulset "github.com/argoproj/argo-rollouts/rolloutplugin/plugins/statefulset"
	"github.com/argoproj/argo-rollouts/utils/errors"
	"github.com/argoproj/argo-rollouts/utils/record"

	"github.com/argoproj/argo-rollouts/analysis"
	"github.com/argoproj/argo-rollouts/controller"
	"github.com/argoproj/argo-rollouts/controller/metrics"
	jobprovider "github.com/argoproj/argo-rollouts/metricproviders/job"
	v1alpha1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	"github.com/argoproj/argo-rollouts/pkg/signals"
	rolloutsConfig "github.com/argoproj/argo-rollouts/utils/config"
	controllerutil "github.com/argoproj/argo-rollouts/utils/controller"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/tolerantinformer"
	"github.com/argoproj/argo-rollouts/utils/version"
)

const (
	// CLIName is the name of the CLI
	cliName    = "rollouts-controller"
	jsonFormat = "json"
	textFormat = "text"

	controllerAnalysis      = "analysis"
	controllerRolloutPlugin = "rolloutplugin"
	listenAddr              = "0.0.0.0:%d"
)

var supportedControllers = map[string]bool{
	controllerAnalysis:      true,
	controllerRolloutPlugin: true,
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

// NewCommand returns the root command of the Argo Rollouts controller.
func NewCommand() *cobra.Command {
	var (
		clientConfig                   clientcmd.ClientConfig
		rolloutResyncPeriod            int64
		logLevel                       string
		logFormat                      string
		klogLevel                      int
		metricsPort                    int
		healthzPort                    int
		instanceID                     string
		qps                            float32
		burst                          int
		rolloutThreads                 int
		experimentThreads              int
		analysisThreads                int
		serviceThreads                 int
		ingressThreads                 int
		ephemeralMetadataThreads       int
		ephemeralMetadataPodRetries    int
		targetGroupBindingVersion      string
		albTagKeyResourceID            string
		istioVersion                   string
		trafficSplitVersion            string
		traefikAPIGroup                string
		traefikVersion                 string
		ambassadorVersion              string
		ingressVersion                 string
		appmeshCRDVersion              string
		albIngressClasses              []string
		nginxIngressClasses            []string
		awsVerifyTargetGroup           bool
		trafficRoutingPropagationDelay time.Duration
		namespaced                     bool
		printVersion                   bool
		selfServiceNotificationEnabled bool
		controllersEnabled             []string
		pprofAddress                   string
		analysisSharedSecretNamespace  string
		analysisSharedSecretMode       string
	)
	electOpts := controller.NewLeaderElectionOptions()
	var command = cobra.Command{
		Use:   cliName,
		Short: cliName + " is a controller to operate on rollout CRD",
		RunE: func(c *cobra.Command, args []string) error {
			if printVersion {
				fmt.Println(version.GetVersion())
				return nil
			}
			if analysisSharedSecretMode == "" {
				analysisSharedSecretMode = string(analysis.DefaultSharedSecretMode)
			}
			if !analysis.ValidSharedSecretMode(analysis.SharedSecretMode(analysisSharedSecretMode)) {
				return fmt.Errorf("invalid --analysis-shared-secret-mode %q: must be one of %q or %q",
					analysisSharedSecretMode, analysis.SharedSecretModeLabelFilter, analysis.SharedSecretModeAllSecrets)
			}
			logger := log.New()
			setLogLevel(logLevel)
			if logFormat != "" {
				log.SetFormatter(createFormatter(logFormat))
				logger.SetFormatter(createFormatter(logFormat))
			}
			logutil.SetKLogLogger(logger)
			logutil.SetKLogLevel(klogLevel)

			// set up signals so we handle the first shutdown signal gracefully
			ctx := signals.SetupSignalHandlerContext()

			defaults.SetVerifyTargetGroup(awsVerifyTargetGroup)
			defaults.SetTrafficRoutingPropagationDelay(trafficRoutingPropagationDelay)
			defaults.SetTargetGroupBindingAPIVersion(targetGroupBindingVersion)
			defaults.SetalbTagKeyResourceID(albTagKeyResourceID)
			defaults.SetIstioAPIVersion(istioVersion)
			defaults.SetAmbassadorAPIVersion(ambassadorVersion)
			defaults.SetSMIAPIVersion(trafficSplitVersion)
			defaults.SetAppMeshCRDVersion(appmeshCRDVersion)
			defaults.SetTraefikAPIGroup(traefikAPIGroup)
			defaults.SetTraefikVersion(traefikVersion)

			config, err := clientConfig.ClientConfig()
			errors.CheckError(err)
			config.QPS = qps
			config.Burst = burst
			namespace := metav1.NamespaceAll
			configNS, _, err := clientConfig.Namespace()
			errors.CheckError(err)
			if namespaced {
				namespace = configNS
			}
			log.WithFields(log.Fields{
				"version":     version.GetVersion(),
				"namespace":   namespace,
				"instanceID":  instanceID,
				"metricsPort": metricsPort,
				"healthzPort": healthzPort,
			}).Info("Argo Rollouts controller starting")

			k8sRequestProvider := &metrics.K8sRequestsCountProvider{}
			kubeclientmetrics.AddMetricsTransportWrapper(config, k8sRequestProvider.IncKubernetesRequest)

			kubeClient, err := kubernetes.NewForConfig(config)
			errors.CheckError(err)
			argoprojClient, err := clientset.NewForConfig(config)
			errors.CheckError(err)
			dynamicClient, err := dynamic.NewForConfig(config)
			errors.CheckError(err)
			discoveryClient, err := discovery.NewDiscoveryClientForConfig(config)
			errors.CheckError(err)
			smiClient, err := smiclientset.NewForConfig(config)
			errors.CheckError(err)
			resyncDuration := time.Duration(rolloutResyncPeriod) * time.Second
			kubeInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(
				kubeClient,
				resyncDuration,
				kubeinformers.WithNamespace(namespace))
			// replicaSetInformerFactory uses a label selector to limit the ReplicaSets cached to only
			// those managed by Rollouts. This reduces memory usage significantly on clusters with large
			// numbers of ReplicaSets from Deployments or other controllers.
			replicaSetInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(
				kubeClient,
				resyncDuration,
				kubeinformers.WithNamespace(namespace),
				kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
					options.LabelSelector = v1alpha1.DefaultRolloutUniqueLabelKey
				}))
			instanceIDSelector := controllerutil.InstanceIDRequirement(instanceID)
			instanceIDTweakListFunc := func(options *metav1.ListOptions) {
				options.LabelSelector = instanceIDSelector.String()
			}
			jobKubeClient, _, err := metricproviders.GetAnalysisJobClientset(kubeClient)
			errors.CheckError(err)
			jobNs := metricproviders.GetAnalysisJobNamespace()
			if jobNs == "" {
				// if not set explicitly use the configured ns
				jobNs = namespace
			}
			jobInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(
				jobKubeClient,
				resyncDuration,
				kubeinformers.WithNamespace(jobNs),
				kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
					options.LabelSelector = jobprovider.AnalysisRunUIDLabelKey
				}))
			// We need three dynamic informer factories:
			// 1. The first is the dynamic informer for rollouts, analysisruns, analysistemplates, experiments
			dynamicInformerFactory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(dynamicClient, resyncDuration, namespace, instanceIDTweakListFunc)
			// 2. The second is for the clusteranalysistemplate. Notice we must instantiate this with
			// metav1.NamespaceAll. The reason why we need a cluster specific dynamic informer factory
			// is to support the mode when the rollout controller is started and only operating against
			// a single namespace (i.e. rollouts-controller --namespace foo).
			clusterDynamicInformerFactory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(dynamicClient, resyncDuration, metav1.NamespaceAll, instanceIDTweakListFunc)
			// 3. We finally need an istio dynamic informer factory which does not use a tweakListFunc.
			_, istioPrimaryDynamicClient := istioutil.GetPrimaryClusterDynamicClient(kubeClient, namespace)
			if istioPrimaryDynamicClient == nil {
				istioPrimaryDynamicClient = dynamicClient
			}
			istioDynamicInformerFactory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(istioPrimaryDynamicClient, resyncDuration, namespace, nil)

			var notificationConfigNamespace string
			if selfServiceNotificationEnabled {
				notificationConfigNamespace = metav1.NamespaceAll
			} else {
				notificationConfigNamespace = defaults.Namespace()
			}
			notificationSecretInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(
				kubeClient,
				resyncDuration,
				kubeinformers.WithNamespace(notificationConfigNamespace),
				kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
					options.Kind = "Secret"
					options.FieldSelector = fmt.Sprintf("metadata.name=%s", record.NotificationSecret)
				}),
			)

			notificationConfigMapInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(
				kubeClient,
				resyncDuration,
				kubeinformers.WithNamespace(notificationConfigNamespace),
				kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
					options.Kind = "ConfigMap"
					options.FieldSelector = fmt.Sprintf("metadata.name=%s", record.NotificationConfigMap)
				}),
			)

			mode, err := ingressutil.DetermineIngressMode(ingressVersion, kubeClient.DiscoveryClient)
			errors.CheckError(err)
			ingressWrapper, err := ingressutil.NewIngressWrapper(mode, kubeClient, kubeInformerFactory)
			errors.CheckError(err)

			if pprofAddress != "" {
				mux := controller.NewPProfServer()
				go func() { log.Println(http.ListenAndServe(pprofAddress, mux)) }()
			}

			enabledControllers, err := getEnabledControllers(controllersEnabled)
			errors.CheckError(err)

			// Create shared MetricsServer that will be used by all controllers
			log.Info("Creating shared metrics server")
			metricsServerConfig := metrics.ServerConfig{
				Addr:                          fmt.Sprintf(listenAddr, metricsPort),
				AnalysisRunLister:             tolerantinformer.NewTolerantAnalysisRunInformer(dynamicInformerFactory).Lister(),
				AnalysisTemplateLister:        tolerantinformer.NewTolerantAnalysisTemplateInformer(dynamicInformerFactory).Lister(),
				ClusterAnalysisTemplateLister: tolerantinformer.NewTolerantClusterAnalysisTemplateInformer(clusterDynamicInformerFactory).Lister(),
				K8SRequestProvider:            k8sRequestProvider,
			}
			if !enabledControllers[controllerAnalysis] {
				metricsServerConfig.RolloutLister = tolerantinformer.NewTolerantRolloutInformer(dynamicInformerFactory).Lister()
				metricsServerConfig.ExperimentLister = tolerantinformer.NewTolerantExperimentInformer(dynamicInformerFactory).Lister()
			}
			if enabledControllers[controllerRolloutPlugin] {
				metricsServerConfig.RolloutPluginLister = tolerantinformer.NewTolerantRolloutPluginInformer(dynamicInformerFactory).Lister()
			}
			metricsServer := metrics.NewMetricsServer(metricsServerConfig)

			var cm *controller.Manager

			// currently only supports running analysis controller independently
			if enabledControllers[controllerAnalysis] {
				log.Info("Running only analysis controller")
				cm = controller.NewAnalysisManager(
					namespace,
					kubeClient,
					argoprojClient,
					jobInformerFactory.Batch().V1().Jobs(),
					jobInformerFactory.Core().V1().Pods(),
					tolerantinformer.NewTolerantAnalysisRunInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantAnalysisTemplateInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantClusterAnalysisTemplateInformer(clusterDynamicInformerFactory),
					resyncDuration,
					metricsServer,
					healthzPort,
					dynamicInformerFactory,
					clusterDynamicInformerFactory,
					namespaced,
					kubeInformerFactory,
					jobInformerFactory,
					analysisSharedSecretNamespace,
					analysis.SharedSecretMode(analysisSharedSecretMode),
				)
			} else {
				cm = controller.NewManager(
					namespace,
					kubeClient,
					argoprojClient,
					dynamicClient,
					smiClient,
					discoveryClient,
					replicaSetInformerFactory.Apps().V1().ReplicaSets(),
					kubeInformerFactory.Core().V1().Services(),
					ingressWrapper,
					jobInformerFactory.Batch().V1().Jobs(),
					jobInformerFactory.Core().V1().Pods(),
					tolerantinformer.NewTolerantRolloutInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantExperimentInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantAnalysisRunInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantAnalysisTemplateInformer(dynamicInformerFactory),
					tolerantinformer.NewTolerantClusterAnalysisTemplateInformer(clusterDynamicInformerFactory),
					istioPrimaryDynamicClient,
					istioDynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer(),
					istioDynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer(),
					notificationConfigMapInformerFactory,
					notificationSecretInformerFactory,
					resyncDuration,
					instanceID,
					metricsServer,
					healthzPort,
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
					analysis.SharedSecretMode(analysisSharedSecretMode))
			}

			// Setup RolloutPlugin Controller if enabled (uses controller-runtime)
			if enabledControllers[controllerRolloutPlugin] {
				log.Info("Setting up RolloutPlugin controller")

				// Determine leader election namespace
				leaderElectionNamespace := electOpts.LeaderElectionNamespace
				if leaderElectionNamespace == "" {
					if namespaced && namespace != metav1.NamespaceAll {
						leaderElectionNamespace = namespace
					} else {
						leaderElectionNamespace = defaults.Namespace()
					}
					// Update electOpts with the computed namespace for standard controllers
					electOpts.LeaderElectionNamespace = leaderElectionNamespace
				}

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
					// hook passed to cm.Run below), so the RolloutPlugin controller runs on the same leader
					// as the rest of the controllers using a single lease rather than a competing one.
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
					log.Fatalf("Failed to create controller-runtime manager: %s", err.Error())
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
					log.Fatalf("Failed to get config for built-in plugin registration: %s", err.Error())
				}
				if err := pluginManager.RegisterBuiltinPlugins(cfg.GetAllPlugins(), builtinFactories); err != nil {
					log.Fatalf("Failed to register built-in plugins: %s", err.Error())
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
					log.Fatalf("Failed to setup RolloutPlugin controller: %s", err.Error())
				}

				// Run the standard controllers and the RolloutPlugin controller concurrently.
				var wg sync.WaitGroup

				// leadingCh receives the leader context once the standard controllers win leadership
				// (or immediately, in single-instance mode). The RolloutPlugin controller-runtime
				// manager and notifications controller are started only after this fires, so they run
				// exclusively on the leader pod and share the standard controllers' lease instead of
				// running on every replica.
				leadingCh := make(chan context.Context, 1)

				wg.Add(1)
				go func() {
					defer wg.Done()
					log.Info("Starting standard controllers")
					onStartedLeading := func(leaderCtx context.Context) {
						leadingCh <- leaderCtx
					}
					if err := cm.Run(ctx, rolloutThreads, serviceThreads, ingressThreads, experimentThreads, analysisThreads, electOpts, onStartedLeading); err != nil {
						log.WithError(err).Error("Error running standard controllers")
						os.Exit(1)
					}
					log.Info("Standard controllers stopped")
				}()

				// Wait until this instance becomes leader, then start the RolloutPlugin controllers
				// using the leader context so they shut down if leadership is lost.
				wg.Add(1)
				go func() {
					defer wg.Done()
					var leaderCtx context.Context
					select {
					case leaderCtx = <-leadingCh:
						log.Info("Became leader, starting RolloutPlugin controllers")
					case <-ctx.Done():
						return // shutting down before we ever led
					}

					// The analysis-only manager (--controllers=analysis,rolloutplugin) does not start the
					// notification informers, so start them here. Start is a no-op for already started ones.
					for _, factory := range []kubeinformers.SharedInformerFactory{notificationConfigMapInformerFactory, notificationSecretInformerFactory} {
						factory.Start(leaderCtx.Done())
						for informerType, synced := range factory.WaitForCacheSync(leaderCtx.Done()) {
							if !synced {
								if leaderCtx.Err() != nil {
									return // leadership lost or shutting down
								}
								log.Errorf("Failed to wait for RolloutPlugin notification %v cache to sync", informerType)
								os.Exit(1)
							}
						}
					}

					// Plugins create their clients and start their watches only on the leader.
					if err := pluginManager.Start(leaderCtx); err != nil {
						log.WithError(err).Error("Failed to start RolloutPlugin plugins")
						os.Exit(1)
					}

					var pluginWg sync.WaitGroup

					// Start NotificationController for RolloutPlugin.
					pluginWg.Add(1)
					go func() {
						defer pluginWg.Done()
						log.Info("Starting RolloutPlugin notifications controller")
						rolloutPluginNotificationsController.Run(rolloutThreads, leaderCtx.Done())
						log.Info("RolloutPlugin notifications controller stopped")
					}()

					// Start controller-runtime manager for RolloutPlugin
					pluginWg.Add(1)
					go func() {
						defer pluginWg.Done()
						log.Info("Starting RolloutPlugin controller (controller-runtime)")
						if err := mgr.Start(leaderCtx); err != nil {
							log.WithError(err).Error("Error running RolloutPlugin controller")
							os.Exit(1)
						}
						log.Info("RolloutPlugin controller stopped")
					}()

					pluginWg.Wait()
				}()

				log.Info("All controllers started successfully")

				// wg unblocks both on graceful shutdown (ctx cancelled) and on losing
				// leadership.
				wg.Wait()
				log.Info("All controllers stopped")
			} else {
				// RolloutPlugin controller is disabled, run only standard controllers
				log.Info("RolloutPlugin controller disabled, running only standard controllers")
				log.Info("Starting standard controllers")
				if err := cm.Run(ctx, rolloutThreads, serviceThreads, ingressThreads, experimentThreads, analysisThreads, electOpts, nil); err != nil {
					log.WithError(err).Error("Error running standard controllers")
					return err
				}
				log.Info("Standard controllers stopped gracefully")
			}

			return nil
		},
	}

	defaultALBIngressClass := []string{"alb"}
	defaultNGINXIngressClass := []string{"nginx"}

	clientConfig = addKubectlFlagsToCmd(&command)
	command.Flags().Int64Var(&rolloutResyncPeriod, "rollout-resync", controller.DefaultRolloutResyncPeriod, "Time period in seconds for rollouts resync.")
	command.Flags().BoolVar(&namespaced, "namespaced", false, "runs controller in namespaced mode (does not require cluster RBAC)")
	command.Flags().StringVar(&logLevel, "loglevel", "info", "Set the logging level. One of: debug|info|warn|error")
	command.Flags().StringVar(&logFormat, "logformat", "", "Set the logging format. One of: text|json")
	command.Flags().IntVar(&klogLevel, "kloglevel", 0, "Set the klog logging level")
	command.Flags().IntVar(&metricsPort, "metricsPort", controller.DefaultMetricsPort, "Set the port the metrics endpoint should be exposed over")
	command.Flags().IntVar(&metricsPort, "metricsport", controller.DefaultMetricsPort, "Set the port the metrics endpoint should be exposed over (deprecated, use --metricsPort)")
	command.Flags().MarkDeprecated("metricsport", "use --metricsPort instead")
	command.Flags().IntVar(&healthzPort, "healthzPort", controller.DefaultHealthzPort, "Set the port the healthz endpoint should be exposed over")
	command.Flags().StringVar(&instanceID, "instance-id", "", "Indicates which argo rollout objects the controller should operate on")
	command.Flags().Float32Var(&qps, "qps", defaults.DefaultQPS, "Maximum QPS (queries per second) to the K8s API server")
	command.Flags().IntVar(&burst, "burst", defaults.DefaultBurst, "Maximum burst for throttle.")
	command.Flags().IntVar(&rolloutThreads, "rollout-threads", controller.DefaultRolloutThreads, "Set the number of worker threads for the Rollout controller")
	command.Flags().IntVar(&experimentThreads, "experiment-threads", controller.DefaultExperimentThreads, "Set the number of worker threads for the Experiment controller")
	command.Flags().IntVar(&analysisThreads, "analysis-threads", controller.DefaultAnalysisThreads, "Set the number of worker threads for the Analysis controller")
	command.Flags().IntVar(&serviceThreads, "service-threads", controller.DefaultServiceThreads, "Set the number of worker threads for the Service controller")
	command.Flags().IntVar(&ingressThreads, "ingress-threads", controller.DefaultIngressThreads, "Set the number of worker threads for the Ingress controller")
	command.Flags().IntVar(&ephemeralMetadataThreads, "ephemeral-metadata-threads", rollout.DefaultEphemeralMetadataThreads, "Set the number of worker threads for the Ephemeral Metadata reconciler")
	command.Flags().IntVar(&ephemeralMetadataPodRetries, "ephemeral-metadata-update-pod-retries", rollout.DefaultEphemeralMetadataPodRetries, "Set the number of retries to update pod Ephemeral Metadata")
	command.Flags().StringVar(&targetGroupBindingVersion, "aws-target-group-binding-api-version", defaults.DefaultTargetGroupBindingAPIVersion, "Set the default AWS TargetGroupBinding apiVersion that controller uses when verifying target group weights.")
	command.Flags().StringVar(&albTagKeyResourceID, "alb-tag-key-resource-id", defaults.DefaultAlbTagKeyResourceID, "Set the default AWS LoadBalancer tag key for resource ID that controller uses when verifying target group weights.")
	command.Flags().StringVar(&istioVersion, "istio-api-version", defaults.DefaultIstioVersion, "Set the default Istio apiVersion that controller should look when manipulating VirtualServices.")
	command.Flags().StringVar(&ambassadorVersion, "ambassador-api-version", defaults.DefaultAmbassadorVersion, "Set the Ambassador apiVersion that controller should look when manipulating Ambassador Mappings.")
	command.Flags().StringVar(&trafficSplitVersion, "traffic-split-api-version", defaults.DefaultSMITrafficSplitVersion, "Set the default TrafficSplit apiVersion that controller uses when creating TrafficSplits.")
	command.Flags().StringVar(&traefikAPIGroup, "traefik-api-group", defaults.DefaultTraefikAPIGroup, "Set the default Traefik apiGroup that controller uses.")
	command.Flags().StringVar(&traefikVersion, "traefik-api-version", defaults.DefaultTraefikVersion, "Set the default Traefik apiVersion that controller uses.")
	command.Flags().StringVar(&ingressVersion, "ingress-api-version", "", "Set the Ingress apiVersion that the controller should use.")
	command.Flags().StringVar(&appmeshCRDVersion, "appmesh-crd-version", defaults.DefaultAppMeshCRDVersion, "Set the default AppMesh CRD Version that controller uses when manipulating resources.")
	command.Flags().StringArrayVar(&albIngressClasses, "alb-ingress-classes", defaultALBIngressClass, "Defines all the ingress class annotations that the alb ingress controller operates on. Defaults to alb")
	command.Flags().StringArrayVar(&nginxIngressClasses, "nginx-ingress-classes", defaultNGINXIngressClass, "Defines all the ingress class annotations that the nginx ingress controller operates on. Defaults to nginx")
	command.Flags().BoolVar(&awsVerifyTargetGroup, "alb-verify-weight", false, "Verify ALB target group weights before progressing through steps (requires AWS privileges)")
	command.Flags().MarkDeprecated("alb-verify-weight", "Use --aws-verify-target-group instead")
	command.Flags().BoolVar(&awsVerifyTargetGroup, "aws-verify-target-group", false, "Verify ALB target group before progressing through steps (requires AWS privileges)")
	command.Flags().DurationVar(&trafficRoutingPropagationDelay, "traffic-routing-propagation-delay", defaults.DefaultTrafficRoutingPropagationDelay, "With blueGreen.trafficRouting: how long to wait after a traffic weight change was verified (or applied, for traffic routers that cannot verify weights) before relying on it, i.e. switching the active service or completing the promotion")
	command.Flags().BoolVar(&printVersion, "version", false, "Print version")
	command.Flags().BoolVar(&electOpts.LeaderElect, "leader-elect", controller.DefaultLeaderElect, "If true, controller will perform leader election between instances to ensure no more than one instance of controller operates at a time")
	command.Flags().DurationVar(&electOpts.LeaderElectionLeaseDuration, "leader-election-lease-duration", controller.DefaultLeaderElectionLeaseDuration, "The duration that non-leader candidates will wait after observing a leadership renewal until attempting to acquire leadership of a led but unrenewed leader slot. This is effectively the maximum duration that a leader can be stopped before it is replaced by another candidate. This is only applicable if leader election is enabled.")
	command.Flags().DurationVar(&electOpts.LeaderElectionRenewDeadline, "leader-election-renew-deadline", controller.DefaultLeaderElectionRenewDeadline, "The duration that the acting leader will keep retrying to renew its leadership slot before it stops leading. This must be less than the lease duration. This is only applicable if leader election is enabled.")
	command.Flags().DurationVar(&electOpts.LeaderElectionRetryPeriod, "leader-election-retry-period", controller.DefaultLeaderElectionRetryPeriod, "The duration the clients should wait between attempting acquisition and renewal of a leadership. This is only applicable if leader election is enabled.")
	command.Flags().BoolVar(&selfServiceNotificationEnabled, "self-service-notification-enabled", false, "Allows rollouts controller to pull notification config from the namespace that the rollout resource is in. This is useful for self-service notification.")
	command.Flags().StringSliceVar(&controllersEnabled, "controllers", nil, "Explicitly specify the list of controllers to run. Supported values: 'analysis', 'rolloutplugin'. Examples: --controllers=analysis (analysis only), --controllers=rolloutplugin (default controllers + rolloutplugin), --controllers=analysis,rolloutplugin (analysis + rolloutplugin). Default: analysis + rollout/experiment/service/ingress controllers (no rolloutplugin)")
	command.Flags().StringVar(&pprofAddress, "enable-pprof-address", "", "Enable pprof profiling on controller by providing a server address.")
	command.Flags().StringVar(&analysisSharedSecretNamespace, "analysis-shared-secret-namespace", "", "Namespace containing secrets that may be referenced by AnalysisRuns")
	command.Flags().StringVar(&analysisSharedSecretMode, "analysis-shared-secret-mode", string(analysis.DefaultSharedSecretMode), "Controls which secrets in the shared-secret namespace AnalysisRuns may read: 'LabelFilter' (default, only labeled secrets) or 'AllSecrets' (any secret in the namespace)")
	return &command
}

func addKubectlFlagsToCmd(cmd *cobra.Command) clientcmd.ClientConfig {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	loadingRules.DefaultClientConfig = &clientcmd.DefaultClientConfig
	overrides := clientcmd.ConfigOverrides{}
	kflags := clientcmd.RecommendedConfigOverrideFlags("")
	cmd.PersistentFlags().StringVar(&loadingRules.ExplicitPath, "kubeconfig", "", "Path to a kube config. Only required if out-of-cluster")
	clientcmd.BindOverrideFlags(&overrides, cmd.PersistentFlags(), kflags)
	return clientcmd.NewInteractiveDeferredLoadingClientConfig(loadingRules, &overrides, os.Stdin)
}

// setLogLevel parses and sets a logrus log level
func setLogLevel(logLevel string) {
	level, err := log.ParseLevel(logLevel)
	if err != nil {
		log.Fatal(err)
	}
	log.SetLevel(level)
}

func createFormatter(logFormat string) log.Formatter {
	var formatType log.Formatter
	switch strings.ToLower(logFormat) {
	case jsonFormat:
		formatType = &log.JSONFormatter{}
	case textFormat:
		formatType = &log.TextFormatter{
			FullTimestamp: true,
		}
	default:
		log.Infof("Unknown format: %s. Using text logformat", logFormat)
		formatType = &log.TextFormatter{
			FullTimestamp: true,
		}
	}

	return formatType
}

func getEnabledControllers(controllersEnabled []string) (map[string]bool, error) {
	enabledControllers := make(map[string]bool)
	for _, controller := range controllersEnabled {
		if supportedControllers[controller] {
			enabledControllers[controller] = true
		} else {
			return nil, fmt.Errorf("unsupported controller: %s", controller)
		}
	}
	return enabledControllers, nil
}
