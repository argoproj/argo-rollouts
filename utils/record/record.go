package record

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/argoproj/notifications-engine/pkg/api"
	"github.com/argoproj/notifications-engine/pkg/services"
	"github.com/argoproj/notifications-engine/pkg/subscriptions"
	"github.com/prometheus/client_golang/prometheus"
	log "github.com/sirupsen/logrus"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	k8sinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/record"
	"k8s.io/kubectl/pkg/scheme"
	"sigs.k8s.io/yaml"

	argoinformers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	rolloutscheme "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/scheme"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

func init() {
	// Add argo-rollouts custom resources to the default Kubernetes Scheme so Events can be
	// logged for argo-rollouts types.
	utilruntime.Must(rolloutscheme.AddToScheme(scheme.Scheme))
}

const (
	controllerAgentName   = "rollouts-controller"
	NotificationConfigMap = "argo-rollouts-notification-configmap"
	NotificationSecret    = "argo-rollouts-notification-secret"
)

type EventOptions struct {
	// EventType is the kubernetes event type (Normal or Warning). Defaults to Normal
	EventType string
	// EventReason is a Kubernetes EventReason of why this event is generated.
	// Reason should be short and unique; it  should be in UpperCamelCase format (starting with a
	// capital letter). "reason" will be used to automate handling of events, so imagine people
	// writing switch statements to handle them.
	EventReason string
}

type EventRecorder interface {
	Eventf(object runtime.Object, opts EventOptions, messageFmt string, args ...any)
	Warnf(object runtime.Object, opts EventOptions, messageFmt string, args ...any)
	K8sRecorder() record.EventRecorder
}

// EventRecorderAdapter implements the EventRecorder interface
type EventRecorderAdapter struct {
	// Recorder is a K8s EventRecorder
	Recorder record.EventRecorder
	// RolloutEventCounter is a counter to increment on events
	RolloutEventCounter *prometheus.CounterVec
	// NotificationFailCounter is a counter to increment on failing to send notifications
	NotificationFailedCounter *prometheus.CounterVec
	// NotificationSuccessCounter is a counter to increment on successful send notifications
	NotificationSuccessCounter  *prometheus.CounterVec
	NotificationSendPerformance *prometheus.HistogramVec

	eventf func(object runtime.Object, warn bool, opts EventOptions, messageFmt string, args ...any)
	// apiFactory is a notifications engine API factory
	apiFactory                     api.Factory
	selfServiceNotificationEnabled bool
}

func NewEventRecorder(kubeclientset kubernetes.Interface, rolloutEventCounter *prometheus.CounterVec, notificationFailedCounter *prometheus.CounterVec, notificationSuccessCounter *prometheus.CounterVec, notificationSendPerformance *prometheus.HistogramVec, apiFactory api.Factory, selfServiceNotificationEnabled bool) EventRecorder {
	// Create event broadcaster
	// Add argo-rollouts custom resources to the default Kubernetes Scheme so Events can be
	// logged for argo-rollouts types.
	eventBroadcaster := record.NewBroadcaster()
	eventBroadcaster.StartLogging(log.Infof)
	eventBroadcaster.StartRecordingToSink(&typedcorev1.EventSinkImpl{Interface: kubeclientset.CoreV1().Events("")})
	k8srecorder := eventBroadcaster.NewRecorder(scheme.Scheme, corev1.EventSource{Component: controllerAgentName})
	recorder := &EventRecorderAdapter{
		Recorder:                       k8srecorder,
		RolloutEventCounter:            rolloutEventCounter,
		NotificationFailedCounter:      notificationFailedCounter,
		NotificationSuccessCounter:     notificationSuccessCounter,
		NotificationSendPerformance:    notificationSendPerformance,
		apiFactory:                     apiFactory,
		selfServiceNotificationEnabled: selfServiceNotificationEnabled,
	}
	recorder.eventf = recorder.defaultEventf
	return recorder
}

// FakeEventRecorder wraps EventRecorderAdapter but with a convenience function to get all the event
// reasons which were emitted
type FakeEventRecorder struct {
	EventRecorderAdapter
	// acquire eventsLock before using events
	events     []string
	eventsLock sync.Mutex
}

func (e *FakeEventRecorder) appendEvents(events ...string) {
	e.eventsLock.Lock()
	defer e.eventsLock.Unlock()

	e.events = append(e.events, events...)
}

// Events returns a list of received events, with thread safety
func (e *FakeEventRecorder) Events() []string {

	e.eventsLock.Lock()
	defer e.eventsLock.Unlock()

	if e.events == nil {
		return nil
	}

	return append(make([]string, 0), e.events...)
}

func NewFakeApiFactory() api.Factory {
	var (
		settings = api.Settings{ConfigMapName: "my-config-map", SecretName: "my-secret", InitGetVars: func(cfg *api.Config, configMap *corev1.ConfigMap, secret *corev1.Secret) (api.GetVars, error) {
			return func(obj map[string]any, dest services.Destination) map[string]any {
				return map[string]any{"obj": obj}
			}, nil
		}}
	)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config-map", Namespace: "default"},
		Data: map[string]string{
			"service.slack": `{"token": "abc"}`,
		},
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-secret", Namespace: "default"},
	}

	clientset := k8sfake.NewSimpleClientset(cm, secret)
	informerFactory := k8sinformers.NewSharedInformerFactory(clientset, time.Minute)

	secrets := informerFactory.Core().V1().Secrets().Informer()
	configMaps := informerFactory.Core().V1().ConfigMaps().Informer()
	apiFactory := api.NewFactory(settings, "default", secrets, configMaps)
	go informerFactory.Start(context.Background().Done())
	if !cache.WaitForCacheSync(context.Background().Done(), configMaps.HasSynced, secrets.HasSynced) {
		log.Info("failed to sync informers")
	}

	return apiFactory
}

func NewFakeEventRecorder() *FakeEventRecorder {
	recorder := NewEventRecorder(
		k8sfake.NewSimpleClientset(),
		prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "rollout_events_total",
			},
			[]string{"name", "namespace", "type", "reason"},
		),
		prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "notification_send_error",
			},
			[]string{"name", "namespace", "type", "reason"},
		),
		prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "notification_send_success",
			},
			[]string{"name", "namespace", "type", "reason"},
		),
		prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "notification_send_performance",
				Help:    "Notification send performance.",
				Buckets: []float64{0.01, 0.15, .25, .5, 1},
			},
			[]string{"namespace", "name"},
		),
		NewFakeApiFactory(),
		false,
	).(*EventRecorderAdapter)
	recorder.Recorder = record.NewFakeRecorder(1000)
	fakeRecorder := &FakeEventRecorder{}
	recorder.eventf = func(object runtime.Object, warn bool, opts EventOptions, messageFmt string, args ...any) {
		recorder.defaultEventf(object, warn, opts, messageFmt, args...)
		fakeRecorder.appendEvents(opts.EventReason)
	}
	fakeRecorder.EventRecorderAdapter = *recorder
	return fakeRecorder
}

func (e *EventRecorderAdapter) Eventf(object runtime.Object, opts EventOptions, messageFmt string, args ...any) {
	if opts.EventType == "" {
		opts.EventType = corev1.EventTypeNormal
	}
	e.eventf(object, opts.EventType == corev1.EventTypeWarning, opts, messageFmt, args...)
}

func (e *EventRecorderAdapter) Warnf(object runtime.Object, opts EventOptions, messageFmt string, args ...any) {
	opts.EventType = corev1.EventTypeWarning
	e.eventf(object, true, opts, messageFmt, args...)
}

// defaultEventf is the default implementation of eventf, which is able to be overwritten for
// test purposes
func (e *EventRecorderAdapter) defaultEventf(object runtime.Object, warn bool, opts EventOptions, messageFmt string, args ...any) {
	logCtx := logutil.WithObject(object)

	if opts.EventReason != "" {
		logCtx = logCtx.WithField("event_reason", opts.EventReason)
		e.Recorder.Eventf(object, opts.EventType, opts.EventReason, messageFmt, args...)

		// Increment the events counter (rollout_events_total, or rolloutplugin_events_total for
		// the RolloutPlugin recorder)
		kind, namespace, name := logutil.KindNamespaceName(logCtx)
		if kind == "Rollout" || kind == "RolloutPlugin" {
			e.RolloutEventCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
		}

		if e.apiFactory != nil {
			apis, err := e.getNotificationAPIs(namespace)
			if err != nil {
				logCtx.Errorf("notifications failed to get apis for eventReason %s with error: %s", opts.EventReason, err)
				e.NotificationFailedCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
			}

			for _, api := range apis {
				err := e.sendNotifications(api, object, opts)
				if err != nil {
					logCtx.Errorf("Notifications failed to send for eventReason %s with error: %s", opts.EventReason, err)
				}
			}
		}

	}
	logFn := logCtx.Infof
	if warn {
		logFn = logCtx.Warnf
	}
	logFn(messageFmt, args...)
}

func (e *EventRecorderAdapter) getNotificationAPIs(namespace string) (map[string]api.API, error) {
	if e.selfServiceNotificationEnabled {
		return e.apiFactory.GetAPIsFromNamespace(namespace)
	}

	notificationAPI, err := e.apiFactory.GetAPI()
	if err != nil {
		return nil, err
	}

	return map[string]api.API{namespace: notificationAPI}, nil
}

func (e *EventRecorderAdapter) K8sRecorder() record.EventRecorder {
	return e.Recorder
}

func getAnalysisRunsFilterWithLabels(ro v1alpha1.Rollout, arInformer argoinformers.AnalysisRunInformer) (any, error) {

	set := labels.Set(map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: ro.Status.CurrentPodHash,
	})

	revision, _ := annotations.GetRevisionAnnotation(&ro)
	ars, err := arInformer.Lister().AnalysisRuns(ro.Namespace).List(labels.SelectorFromSet(set))
	if err != nil {
		return nil, fmt.Errorf("error getting analysisruns from informer for namespace: %s error: %w", ro.Namespace, err)
	}
	if len(ars) == 0 {
		return nil, nil
	}

	filteredArs := make([]*v1alpha1.AnalysisRun, 0, len(ars))
	for _, ar := range ars {
		arRevision, _ := annotations.GetRevisionAnnotation(ar)
		if arRevision == revision {
			filteredArs = append(filteredArs, ar)
		}
	}

	sort.Slice(filteredArs, func(i, j int) bool {
		ts1 := filteredArs[i].ObjectMeta.CreationTimestamp.Time
		ts2 := filteredArs[j].ObjectMeta.CreationTimestamp.Time
		return ts1.After(ts2)
	})

	var arsObj any
	arBytes, err := json.Marshal(filteredArs)

	if err != nil {
		return nil, fmt.Errorf("Failed to marshal analysisRuns for rollout revision: %s, err: %w", string(revision), err)
	}

	err = json.Unmarshal(arBytes, &arsObj)
	if err != nil {
		return nil, fmt.Errorf("Failed to unmarshal analysisRuns for rollout revision: %s, err: %w", string(revision), err)
	}

	return arsObj, nil
}

func getAnalysisRunsForRolloutPlugin(rp v1alpha1.RolloutPlugin, arInformer argoinformers.AnalysisRunInformer) (any, error) {
	allArs, err := arInformer.Lister().AnalysisRuns(rp.Namespace).List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("error getting analysisruns from informer for namespace: %s error: %w", rp.Namespace, err)
	}
	ars := make([]*v1alpha1.AnalysisRun, 0, len(allArs))
	for _, ar := range allArs {
		if controllerRef := metav1.GetControllerOf(ar); controllerRef != nil && controllerRef.UID == rp.UID {
			ars = append(ars, ar)
		}
	}
	if len(ars) == 0 {
		return nil, nil
	}

	// Sorting by creation timestamp (newest first)
	sort.Slice(ars, func(i, j int) bool {
		ts1 := ars[i].ObjectMeta.CreationTimestamp.Time
		ts2 := ars[j].ObjectMeta.CreationTimestamp.Time
		return ts1.After(ts2)
	})

	var arsObj any
	arBytes, err := json.Marshal(ars)
	if err != nil {
		return nil, fmt.Errorf("Failed to marshal analysisRuns for rolloutPlugin %s: %w", rp.Name, err)
	}

	err = json.Unmarshal(arBytes, &arsObj)
	if err != nil {
		return nil, fmt.Errorf("Failed to unmarshal analysisRuns for rolloutPlugin %s: %w", rp.Name, err)
	}

	return arsObj, nil
}

func NewAPIFactorySettings(arInformer argoinformers.AnalysisRunInformer) api.Settings {
	return api.Settings{
		SecretName:    NotificationSecret,
		ConfigMapName: NotificationConfigMap,
		InitGetVars: func(cfg *api.Config, configMap *corev1.ConfigMap, secret *corev1.Secret) (api.GetVars, error) {
			notificationContext, err := getNotificationContext(configMap)
			if err != nil {
				return nil, err
			}

			return func(obj map[string]any, dest services.Destination) map[string]any {

				var vars = map[string]any{
					"rollout": obj,
					"time":    timeExprs,
					"secrets": secret.Data,
					"context": notificationContext,
				}

				if arInformer == nil {
					log.Infof("Notification is not set for analysisRun Informer: %s", dest)
					return vars
				}

				var ro v1alpha1.Rollout
				err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj, &ro)

				if err != nil {
					log.Errorf("unable to send notification: bad rollout object: %v", err)
					return vars
				}

				arsObj, err := getAnalysisRunsFilterWithLabels(ro, arInformer)

				if err != nil {
					log.Errorf("Error calling getAnalysisRunsFilterWithLabels for namespace: %s",
						ro.Namespace)
					return vars

				}

				if arsObj == nil {
					arsObj = make([]*v1alpha1.AnalysisRun, 0)
				}

				vars = map[string]any{
					"rollout":      obj,
					"analysisRuns": arsObj,
					"time":         timeExprs,
					"secrets":      secret.Data,
					"context":      notificationContext,
				}
				return vars
			}, nil
		},
	}
}

func getNotificationContext(configMap *corev1.ConfigMap) (map[string]string, error) {
	notificationContext := map[string]string{}
	if configMap == nil || configMap.Data == nil {
		return notificationContext, nil
	}
	if contextYAML, ok := configMap.Data["context"]; ok {
		if err := yaml.Unmarshal([]byte(contextYAML), &notificationContext); err != nil {
			return nil, err
		}
	}
	return notificationContext, nil
}

// TODO try merging with existing NewAPIFactorySettings if possible
func NewAPIFactorySettingsForRolloutPlugin(arInformer argoinformers.AnalysisRunInformer) api.Settings {
	return api.Settings{
		SecretName:    NotificationSecret,
		ConfigMapName: NotificationConfigMap,
		InitGetVars: func(cfg *api.Config, configMap *corev1.ConfigMap, secret *corev1.Secret) (api.GetVars, error) {
			notificationContext, err := getNotificationContext(configMap)
			if err != nil {
				return nil, err
			}

			return func(obj map[string]any, dest services.Destination) map[string]any {
				var vars = map[string]any{
					"rolloutPlugin": obj,
					"time":          timeExprs,
					"secrets":       secret.Data,
					"context":       notificationContext,
				}

				if arInformer == nil {
					log.Infof("Notification is not set for analysisRun Informer: %s", dest)
					return vars
				}

				var rp v1alpha1.RolloutPlugin
				err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj, &rp)

				if err != nil {
					log.Errorf("unable to send notification: bad rolloutPlugin object: %v", err)
					return vars
				}

				arsObj, err := getAnalysisRunsForRolloutPlugin(rp, arInformer)

				if err != nil {
					log.Errorf("Error calling getAnalysisRunsForRolloutPlugin for namespace: %s",
						rp.Namespace)
					return vars
				}

				vars = map[string]any{
					"rolloutPlugin": obj,
					"analysisRuns":  arsObj,
					"time":          timeExprs,
					"secrets":       secret.Data,
					"context":       notificationContext,
				}
				return vars
			}, nil
		},
	}
}

// Send notifications for triggered event if user is subscribed
func (e *EventRecorderAdapter) sendNotifications(notificationsAPI api.API, object runtime.Object, opts EventOptions) []error {
	logCtx := logutil.WithObject(object)
	_, namespace, name := logutil.KindNamespaceName(logCtx)
	startTime := timeutil.Now()
	defer func() {
		duration := time.Since(startTime)
		e.NotificationSendPerformance.WithLabelValues(namespace, name).Observe(duration.Seconds())
		logCtx.WithField("time_ms", duration.Seconds()*1e3).Debug("Notification sent")
	}()

	if notificationsAPI == nil {
		return []error{fmt.Errorf("NotificationsAPI is nil")}
	}

	cfg := notificationsAPI.GetConfig()
	destByTrigger := cfg.GetGlobalDestinations(object.(metav1.Object).GetLabels())
	destByTrigger.Merge(subscriptions.NewAnnotations(object.(metav1.Object).GetAnnotations()).GetDestinations(cfg.DefaultTriggers, cfg.ServiceDefaultTriggers))
	trigger := translateReasonToTrigger(opts.EventReason)
	destinations := destByTrigger[trigger]
	if len(destinations) == 0 {
		logCtx.Debugf("No configured destinations for trigger: %s", trigger)
		return nil
	}

	objMap, err := toObjectMap(object)
	if err != nil {
		return []error{err}
	}

	emptyCondition := hash("")

	// We should not return in these loops because we want other configured notifications to still send if they can.
	errors := []error{}
	for _, destination := range destinations {
		res, err := notificationsAPI.RunTrigger(trigger, objMap)
		if err != nil {
			// A "trigger is not configured" error is expected whenever a lifecycle
			// event fires without a matching trigger configured. Log it at debug
			// level and do not treat it as a notification failure.
			if strings.Contains(err.Error(), "is not configured") {
				logCtx.Debugf("Skipping trigger %s: %v", trigger, err)
				continue
			}
			log.Errorf("Failed to run trigger, trigger: %s, destination: %s, namespace config: %s : %v",
				trigger, destination, notificationsAPI.GetConfig().Namespace, err)
			errors = append(errors, err)
			continue
		}
		log.Infof("Trigger %s result: %v", trigger, res)

		for _, c := range res {
			log.Infof("Result when condition hash: %s, templates: %s", c.Key, c.Templates)
			s := strings.Split(c.Key, ".")[1]
			if s != emptyCondition && c.Triggered == true {
				err = notificationsAPI.Send(objMap, c.Templates, destination)
				if err != nil {
					log.Errorf("Failed to execute the sending of notification on not empty condition, trigger: %s, destination: %s, namespace config: %s : %v",
						trigger, destination, notificationsAPI.GetConfig().Namespace, err)
					e.NotificationFailedCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
					errors = append(errors, err)
					continue
				}
				e.NotificationSuccessCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
			} else if s == emptyCondition {
				err = notificationsAPI.Send(objMap, c.Templates, destination)
				if err != nil {
					log.Errorf("Failed to execute the sending of notification on empty condition, trigger: %s, destination: %s, namespace config: %s : %v",
						trigger, destination, notificationsAPI.GetConfig().Namespace, err)
					e.NotificationFailedCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
					errors = append(errors, err)
					continue
				}
				e.NotificationSuccessCounter.WithLabelValues(namespace, name, opts.EventType, opts.EventReason).Inc()
			}
		}
	}
	if len(errors) == 0 {
		return nil
	}
	return errors
}

// This function is copied over from notification engine to make sure we honour emptyCondition
// emptyConditions today are not handled well in notification engine.
// TODO: update notification engine to handle emptyConditions and remove this function and its usage
func hash(input string) string {
	h := sha1.New()
	_, _ = h.Write([]byte(input))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// toObjectMap converts an object to a map for the purposes of sending to the notification engine
func toObjectMap(object any) (map[string]any, error) {
	objBytes, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	var objMap map[string]any
	err = json.Unmarshal(objBytes, &objMap)
	if err != nil {
		return nil, err
	}

	// The JSON marshalling above drops the `spec.template` and `spec.selectors` fields if the rollout
	// is using workload referencing. The following restores those fields in the returned object map
	// so that notification templates can refer to them (as if workload ref was not used).
	if ro, ok := object.(*v1alpha1.Rollout); ok && ro.Spec.WorkloadRef != nil {
		templateBytes, err := json.Marshal(ro.Spec.Template)
		if err != nil {
			return nil, err
		}
		var templateMap map[string]any
		err = json.Unmarshal(templateBytes, &templateMap)
		if err != nil {
			return nil, err
		}
		err = unstructured.SetNestedMap(objMap, templateMap, "spec", "template")
		if err != nil {
			return nil, err
		}

		selectorBytes, err := json.Marshal(ro.Spec.Selector)
		if err != nil {
			return nil, err
		}
		var selectorMap map[string]any
		err = json.Unmarshal(selectorBytes, &selectorMap)
		if err != nil {
			return nil, err
		}
		err = unstructured.SetNestedMap(objMap, selectorMap, "spec", "selector")
		if err != nil {
			return nil, err
		}
	}
	return objMap, nil
}

func translateReasonToTrigger(reason string) string {
	var matchFirstCap = regexp.MustCompile("(.)([A-Z][a-z]+)")
	var matchAllCap = regexp.MustCompile("([a-z0-9])([A-Z])")
	trigger := matchFirstCap.ReplaceAllString(reason, "${1}-${2}")
	trigger = matchAllCap.ReplaceAllString(trigger, "${1}-${2}")
	return "on-" + strings.ToLower(trigger)
}

var timeExprs = map[string]any{
	"Parse": parse,
	"Now":   now,
}

func parse(timestamp string) time.Time {
	res, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		panic(err)
	}
	return res
}

func now() time.Time {
	return time.Now()
}
