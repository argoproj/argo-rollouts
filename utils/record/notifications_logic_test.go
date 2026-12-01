package record

// What the recorder does with an event besides handing it to client-go's
// recorder: the metrics it counts, the notifications it sends and the errors it
// logs. The recorder is the product's (newTestEventRecorder); the notifications
// API is a stand-in that keeps what it is asked, and has no service behind it.
// What a real API server stores and what a real notification service receives
// is in test/e2e/record_notifications_test.go.

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/argoproj/notifications-engine/pkg/api"
	"github.com/argoproj/notifications-engine/pkg/mocks"
	"github.com/argoproj/notifications-engine/pkg/services"
	"github.com/argoproj/notifications-engine/pkg/subscriptions"
	"github.com/argoproj/notifications-engine/pkg/triggers"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// standInAPI is a notifications API that answers RunTrigger with the results
// and the error it is given, and Send with the error it is given. It keeps the
// triggers it ran and the notifications it was asked to send.
type standInAPI struct {
	config     api.Config
	results    []triggers.ConditionResult
	triggerErr error
	sendErr    error

	// triggerRuns are "trigger for namespace/name".
	triggerRuns []string
	// sends are "namespace/name templates -> service:recipient".
	sends []string
}

var _ api.API = &standInAPI{}

func objectName(obj map[string]any) string {
	meta, _ := obj["metadata"].(map[string]any)
	return fmt.Sprintf("%v/%v", meta["namespace"], meta["name"])
}

func (a *standInAPI) RunTrigger(trigger string, vars map[string]any) ([]triggers.ConditionResult, error) {
	a.triggerRuns = append(a.triggerRuns, trigger+" for "+objectName(vars))
	return a.results, a.triggerErr
}

func (a *standInAPI) Send(obj map[string]any, templates []string, dest services.Destination) error {
	a.sends = append(a.sends, fmt.Sprintf("%s %s -> %s:%s", objectName(obj), strings.Join(templates, ","), dest.Service, dest.Recipient))
	return a.sendErr
}

func (a *standInAPI) GetConfig() api.Config {
	return a.config
}

func (a *standInAPI) AddNotificationService(string, services.NotificationService) {}

func (a *standInAPI) GetNotificationServices() map[string]services.NotificationService {
	return nil
}

// conditionKey is the key the notifications engine gives the result of the
// i-th condition of a trigger, whose `when` is when: the index, and the SHA-1
// of the condition in unpadded base64 for URLs (notifications-engine,
// pkg/triggers/service.go).
func conditionKey(i int, when string) string {
	sum := sha1.Sum([]byte(when))
	return fmt.Sprintf("[%d].%s", i, base64.RawURLEncoding.EncodeToString(sum[:]))
}

// series returns each series of a metric vector as its labels and its value,
// sorted: "name=guestbook,namespace=shop,reason=FooReason,type=Normal 1". A
// histogram's value is the number of its observations.
func series(t *testing.T, c prometheus.Collector) []string {
	t.Helper()
	ch := make(chan prometheus.Metric, 100)
	c.Collect(ch)
	close(ch)
	out := []string{}
	for m := range ch {
		var d dto.Metric
		require.NoError(t, m.Write(&d))
		var pairs []string
		for _, l := range d.GetLabel() {
			pairs = append(pairs, l.GetName()+"="+l.GetValue())
		}
		value := fmt.Sprint(d.GetCounter().GetValue())
		if d.Histogram != nil {
			value = fmt.Sprintf("observed %d", d.GetHistogram().GetSampleCount())
		}
		out = append(out, strings.Join(pairs, ",")+" "+value)
	}
	sort.Strings(out)
	return out
}

var logMessage = regexp.MustCompile(`level=error msg="((?:[^"\\]|\\.)*)"`)

// errorLines runs f and returns the messages it logged at the level error,
// in order.
func errorLines(f func()) []string {
	prev := log.StandardLogger().Out
	defer log.SetOutput(prev)
	buf := &bytes.Buffer{}
	log.SetOutput(buf)
	f()
	out := []string{}
	for _, m := range logMessage.FindAllStringSubmatch(buf.String(), -1) {
		out = append(out, strings.ReplaceAll(m[1], `\"`, `"`))
	}
	return out
}

func subscribedRollout(annotations map[string]string, labels map[string]string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{ObjectMeta: metav1.ObjectMeta{Name: "guestbook", Namespace: "shop", Annotations: annotations, Labels: labels}}
}

const subscribeFooReason = "notifications.argoproj.io/subscribe.on-foo-reason.webhook"

// TestSendNotificationsSendsAndCounts: for an event of a Rollout, which
// trigger is run for which destination, which results are sent, what is
// counted in notification_send_success and notification_send_error, and which
// errors are returned. The duration of every call is observed once in
// notification_send, labelled with the namespace and the name.
func TestSendNotificationsSendsAndCounts(t *testing.T) {
	const success = "name=guestbook,namespace=shop,reason=FooReason,type=Normal 1"
	triggered := func(i int, when string, templates ...string) triggers.ConditionResult {
		return triggers.ConditionResult{Key: conditionKey(i, when), Triggered: true, Templates: templates}
	}
	notTriggered := func(i int, when string, templates ...string) triggers.ConditionResult {
		return triggers.ConditionResult{Key: conditionKey(i, when), Triggered: false, Templates: templates}
	}
	subscribed := map[string]string{subscribeFooReason: "team-a"}

	tests := []struct {
		name        string
		annotations map[string]string
		labels      map[string]string
		config      api.Config
		opts        EventOptions
		results     []triggers.ConditionResult
		triggerErr  error
		sendErr     error

		wantTriggerRuns []string
		wantSends       []string
		wantErrors      []string
		wantSuccess     []string
		wantFailed      []string
	}{
		{
			name:            "a condition without a when that triggered is sent once and counted as sent",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{success},
		},
		{
			// The engine evaluates a condition without a when as false. The
			// recorder sends it all the same: such a trigger always sends.
			name:            "a condition without a when is sent though the engine says it did not trigger",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{notTriggered(0, "", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{success},
		},
		{
			name:            "a condition with a when that triggered is sent once and counted as sent",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "rollout.spec.paused", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{success},
		},
		{
			name:            "a condition with a when that did not trigger is not sent and not counted",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{notTriggered(0, "rollout.spec.paused", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
		},
		{
			name:            "each condition that is to be sent is sent with its templates",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "", "first"), triggered(1, "rollout.spec.paused", "second", "third"), notTriggered(2, "rollout.spec.replicas == 0", "fourth")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook first -> webhook:team-a", "shop/guestbook second,third -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Normal 2"},
		},
		{
			name:            "a failed send of a condition without a when is counted as failed and returned",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			sendErr:         errors.New("refused"),
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantErrors:      []string{"refused"},
			wantFailed:      []string{success},
		},
		{
			name:            "a failed send of a condition that triggered is counted as failed and returned",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "rollout.spec.paused", "on-foo")},
			sendErr:         errors.New("refused"),
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantErrors:      []string{"refused"},
			wantFailed:      []string{success},
		},
		{
			name:            "each recipient is a destination of its own: the trigger runs and sends for each",
			annotations:     map[string]string{subscribeFooReason: "team-a;team-b"},
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook", "on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a", "shop/guestbook on-foo -> webhook:team-b"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Normal 2"},
		},
		{
			name:        "a subscription of the configuration that selects the labels of the Rollout comes before the Rollout's own",
			annotations: subscribed,
			labels:      map[string]string{"app": "guestbook"},
			config: api.Config{Subscriptions: subscriptions.DefaultSubscriptions{{
				Recipients: []string{"webhook:team-c"},
				Triggers:   []string{"on-foo-reason"},
				Selector:   labels.SelectorFromSet(labels.Set{"app": "guestbook"}),
			}}},
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook", "on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-c", "shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Normal 2"},
		},
		{
			name:        "a subscription of the configuration whose selector the Rollout does not match is not a destination",
			annotations: subscribed,
			labels:      map[string]string{"app": "another"},
			config: api.Config{Subscriptions: subscriptions.DefaultSubscriptions{{
				Recipients: []string{"webhook:team-c"},
				Triggers:   []string{"on-foo-reason"},
				Selector:   labels.SelectorFromSet(labels.Set{"app": "guestbook"}),
			}}},
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{success},
		},
		{
			name:            "a trigger that is not configured: nothing is sent, nothing counted, no error",
			annotations:     subscribed,
			triggerErr:      errors.New("trigger 'on-foo-reason' is not configured"),
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
		},
		{
			// What the code does. An error of the trigger is returned, and the
			// results that came with it are not sent, but it is not counted in
			// notification_send_error, as a failed send is.
			name:            "another error of the trigger is returned, its results are not sent, and it is not counted",
			annotations:     subscribed,
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo")},
			triggerErr:      errors.New("boom"),
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantErrors:      []string{"boom"},
		},
		{
			name:        "a Rollout that subscribes to another trigger: the trigger is not run",
			annotations: map[string]string{"notifications.argoproj.io/subscribe.on-bar-reason.webhook": "team-a"},
			results:     []triggers.ConditionResult{triggered(0, "", "on-foo")},
		},
		{
			name:    "a Rollout without a subscription: the trigger is not run",
			results: []triggers.ConditionResult{triggered(0, "", "on-foo")},
		},
		{
			name:            "the trigger is the reason in kebab case after on-",
			annotations:     map[string]string{"notifications.argoproj.io/subscribe.on-rollout-step-completed.webhook": "team-a"},
			opts:            EventOptions{EventType: "Normal", EventReason: "RolloutStepCompleted"},
			results:         []triggers.ConditionResult{triggered(0, "", "on-step")},
			wantTriggerRuns: []string{"on-rollout-step-completed for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-step -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=RolloutStepCompleted,type=Normal 1"},
		},
		{
			name:            "the counters have the type of the event",
			annotations:     subscribed,
			opts:            EventOptions{EventType: "Warning", EventReason: "FooReason"},
			results:         []triggers.ConditionResult{triggered(0, "", "on-foo"), triggered(1, "rollout.spec.paused", "on-foo")},
			sendErr:         errors.New("refused"),
			wantTriggerRuns: []string{"on-foo-reason for shop/guestbook"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a", "shop/guestbook on-foo -> webhook:team-a"},
			wantErrors:      []string{"refused", "refused"},
			wantFailed:      []string{"name=guestbook,namespace=shop,reason=FooReason,type=Warning 2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := tt.opts
			if opts.EventReason == "" {
				opts = EventOptions{EventType: "Normal", EventReason: "FooReason"}
			}
			notifications := &standInAPI{config: tt.config, results: tt.results, triggerErr: tt.triggerErr, sendErr: tt.sendErr}
			rec := newTestEventRecorder(nil, false)

			errs := rec.sendNotifications(notifications, subscribedRollout(tt.annotations, tt.labels), opts)

			var errTexts []string
			for _, err := range errs {
				errTexts = append(errTexts, err.Error())
			}
			assert.Equal(t, tt.wantErrors, errTexts, "errors")
			if tt.wantErrors == nil {
				assert.Nil(t, errs, "no error is a nil list")
			}
			assert.Equal(t, tt.wantTriggerRuns, notifications.triggerRuns, "triggers run")
			assert.Equal(t, tt.wantSends, notifications.sends, "notifications sent")
			assert.Equal(t, append([]string{}, tt.wantSuccess...), series(t, rec.NotificationSuccessCounter), "notification_send_success")
			assert.Equal(t, append([]string{}, tt.wantFailed...), series(t, rec.NotificationFailedCounter), "notification_send_error")
			assert.Equal(t, []string{"name=guestbook,namespace=shop observed 1"}, series(t, rec.NotificationSendPerformance), "notification_send")
			assert.Empty(t, series(t, rec.RolloutEventCounter), "rollout_events_total")
			assert.Empty(t, recordedEvents(rec), "events")
		})
	}
}

// TestSendNotificationsWithoutAnAPI: with no API, one error, nothing counted
// but the duration.
func TestSendNotificationsWithoutAnAPI(t *testing.T) {
	rec := newTestEventRecorder(nil, false)

	errs := rec.sendNotifications(nil, subscribedRollout(map[string]string{subscribeFooReason: "team-a"}, nil), EventOptions{EventType: "Normal", EventReason: "FooReason"})

	require.Len(t, errs, 1)
	assert.EqualError(t, errs[0], "NotificationsAPI is nil")
	assert.Empty(t, series(t, rec.NotificationSuccessCounter))
	assert.Empty(t, series(t, rec.NotificationFailedCounter))
	assert.Equal(t, []string{"name=guestbook,namespace=shop observed 1"}, series(t, rec.NotificationSendPerformance))
}

// TestEventfRecordsNotifiesAndCounts: what one call of Eventf or Warnf does
// with the factory of notification APIs the recorder has: the event it hands
// to client-go's recorder, rollout_events_total, the APIs it asks the factory
// for, what is sent through them, what is counted when that fails, and the
// errors it logs.
func TestEventfRecordsNotifiesAndCounts(t *testing.T) {
	const counted = "name=guestbook,namespace=shop,reason=FooReason,type=Normal 1"
	sendsOnce := func() *standInAPI {
		return &standInAPI{results: []triggers.ConditionResult{{Key: conditionKey(0, ""), Templates: []string{"on-foo"}}}}
	}
	rollout := subscribedRollout(map[string]string{subscribeFooReason: "team-a"}, nil)
	analysisRun := &v1alpha1.AnalysisRun{ObjectMeta: metav1.ObjectMeta{Name: "run", Namespace: "shop", Annotations: map[string]string{subscribeFooReason: "team-a"}}}

	tests := []struct {
		name        string
		object      runtime.Object
		warn        bool
		opts        EventOptions
		selfService bool
		// factory is the factory of the recorder, nil for none; it may use the API.
		factory func(notifications *standInAPI) api.Factory
		api     *standInAPI

		wantEvents      []string
		wantEventsTotal []string
		wantSends       []string
		wantSuccess     []string
		wantFailed      []string
		wantErrorLog    []string
	}{
		{
			name:            "an event of a Rollout is recorded and counted, and its notification is sent and counted",
			object:          rollout,
			opts:            EventOptions{EventReason: "FooReason"},
			factory:         func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{counted},
		},
		{
			name:            "with self-service notifications, the API of the Rollout's namespace sends",
			object:          rollout,
			opts:            EventOptions{EventReason: "FooReason"},
			selfService:     true,
			factory:         func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{counted},
		},
		{
			name:        "with self-service notifications, each API the factory gives sends",
			object:      rollout,
			opts:        EventOptions{EventReason: "FooReason"},
			selfService: true,
			factory: func(a *standInAPI) api.Factory {
				return &mocks.FakeFactory{ApiMap: map[string]api.API{"shop": a, "argo-rollouts": a}}
			},
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a", "shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Normal 2"},
		},
		{
			name:   "the factory fails: the failure is counted and logged, nothing is sent",
			object: rollout,
			opts:   EventOptions{EventReason: "FooReason"},
			factory: func(a *standInAPI) api.Factory {
				return &recordingAPIFactory{api: a, err: errors.New("no configuration")}
			},
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantFailed:      []string{counted},
			wantErrorLog:    []string{"notifications failed to get apis for eventReason FooReason with error: no configuration"},
		},
		{
			name:        "with self-service notifications, the factory fails: the failure is counted and logged, nothing is sent",
			object:      rollout,
			opts:        EventOptions{EventReason: "FooReason"},
			selfService: true,
			factory: func(a *standInAPI) api.Factory {
				return &recordingAPIFactory{api: a, err: errors.New("no configuration")}
			},
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantFailed:      []string{counted},
			wantErrorLog:    []string{"notifications failed to get apis for eventReason FooReason with error: no configuration"},
		},
		{
			// The factory of the notifications engine gives the APIs of the
			// namespaces it could read together with the error of the others.
			name:        "with self-service notifications, the factory fails for one namespace: the failure is counted, and the API it gave sends",
			object:      rollout,
			opts:        EventOptions{EventReason: "FooReason"},
			selfService: true,
			factory: func(a *standInAPI) api.Factory {
				return &mocks.FakeFactory{ApiMap: map[string]api.API{"argo-rollouts": a}, Err: errors.New("no configuration in shop")}
			},
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{counted},
			wantFailed:      []string{counted},
			wantErrorLog:    []string{"notifications failed to get apis for eventReason FooReason with error: no configuration in shop"},
		},
		{
			name:            "a send fails: it is counted as failed and logged",
			object:          rollout,
			opts:            EventOptions{EventReason: "FooReason"},
			factory:         func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:             &standInAPI{results: []triggers.ConditionResult{{Key: conditionKey(0, ""), Triggered: true, Templates: []string{"on-foo"}}}, sendErr: errors.New("refused")},
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantFailed:      []string{counted},
			wantErrorLog: []string{
				"Failed to execute the sending of notification on empty condition, trigger: on-foo-reason, destination: {webhook team-a}, namespace config:  : refused",
				"Notifications failed to send for eventReason FooReason with error: [refused]",
			},
		},
		{
			name:            "Warnf: the event and the counters have the type Warning",
			object:          rollout,
			warn:            true,
			opts:            EventOptions{EventReason: "FooReason"},
			factory:         func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:             sendsOnce(),
			wantEvents:      []string{"Warning FooReason Rollout is paused"},
			wantEventsTotal: []string{"name=guestbook,namespace=shop,reason=FooReason,type=Warning 1"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Warning 1"},
		},
		{
			name:            "Eventf with the type Warning: the event and the counters have the type Warning",
			object:          rollout,
			opts:            EventOptions{EventType: "Warning", EventReason: "FooReason"},
			factory:         func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:             sendsOnce(),
			wantEvents:      []string{"Warning FooReason Rollout is paused"},
			wantEventsTotal: []string{"name=guestbook,namespace=shop,reason=FooReason,type=Warning 1"},
			wantSends:       []string{"shop/guestbook on-foo -> webhook:team-a"},
			wantSuccess:     []string{"name=guestbook,namespace=shop,reason=FooReason,type=Warning 1"},
		},
		{
			name:    "an event without a reason is only logged: no event, no count, no notification",
			object:  rollout,
			factory: func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:     sendsOnce(),
		},
		{
			name:       "an event of an AnalysisRun is recorded and notified, and not counted among the events of Rollouts",
			object:     analysisRun,
			opts:       EventOptions{EventReason: "FooReason"},
			factory:    func(a *standInAPI) api.Factory { return &recordingAPIFactory{api: a} },
			api:        sendsOnce(),
			wantEvents: []string{"Normal FooReason Rollout is paused"},
			wantSends:  []string{"shop/run on-foo -> webhook:team-a"},
			wantSuccess: []string{
				"name=run,namespace=shop,reason=FooReason,type=Normal 1",
			},
		},
		{
			name:            "no factory: the event is recorded and counted, nothing is sent",
			object:          rollout,
			opts:            EventOptions{EventReason: "FooReason"},
			api:             sendsOnce(),
			wantEvents:      []string{"Normal FooReason Rollout is paused"},
			wantEventsTotal: []string{counted},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var factory api.Factory
			if tt.factory != nil {
				factory = tt.factory(tt.api)
			}
			rec := newTestEventRecorder(factory, tt.selfService)

			errorLog := errorLines(func() {
				if tt.warn {
					rec.Warnf(tt.object, tt.opts, "Rollout is %s", "paused")
				} else {
					rec.Eventf(tt.object, tt.opts, "Rollout is %s", "paused")
				}
			})

			assert.Equal(t, tt.wantEvents, recordedEvents(rec), "events")
			assert.Equal(t, append([]string{}, tt.wantEventsTotal...), series(t, rec.RolloutEventCounter), "rollout_events_total")
			assert.Equal(t, tt.wantSends, tt.api.sends, "notifications sent")
			assert.Equal(t, append([]string{}, tt.wantSuccess...), series(t, rec.NotificationSuccessCounter), "notification_send_success")
			assert.Equal(t, append([]string{}, tt.wantFailed...), series(t, rec.NotificationFailedCounter), "notification_send_error")
			assert.Equal(t, append([]string{}, tt.wantErrorLog...), errorLog, "errors logged")
			if f, ok := factory.(*recordingAPIFactory); ok {
				asked := []int{f.getAPICalls, f.getAPIsFromNamespaceCalls}
				switch {
				case tt.opts.EventReason == "":
					assert.Equal(t, []int{0, 0}, asked, "the factory was asked")
				case tt.selfService:
					assert.Equal(t, []int{0, 1}, asked, "GetAPI, GetAPIsFromNamespace")
					assert.Equal(t, "shop", f.namespace)
				default:
					assert.Equal(t, []int{1, 0}, asked, "GetAPI, GetAPIsFromNamespace")
				}
			}
		})
	}
}

// TestTheTriggerOfAReason: the trigger an event runs is its reason in kebab
// case, after on-.
func TestTheTriggerOfAReason(t *testing.T) {
	tests := []struct {
		reason string
		want   string
	}{
		{reason: "RolloutPaused", want: "on-rollout-paused"},
		{reason: "RolloutStepCompleted", want: "on-rollout-step-completed"},
		{reason: "AnalysisRunFailed", want: "on-analysis-run-failed"},
		{reason: "Paused", want: "on-paused"},
		{reason: "HTTPRouteUpdated", want: "on-http-route-updated"},
		{reason: "RolloutUpdatedToV2", want: "on-rollout-updated-to-v2"},
		{reason: "Step2Completed", want: "on-step2-completed"},
		{reason: "", want: "on-"},
	}
	for _, tt := range tests {
		t.Run(tt.reason, func(t *testing.T) {
			assert.Equal(t, tt.want, translateReasonToTrigger(tt.reason))
		})
	}
}
