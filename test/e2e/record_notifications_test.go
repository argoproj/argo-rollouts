//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/tools/cache"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/record"
)

// A component test of the event recorder of the controller (utils/record):
// the recorder is built here as the controller builds it, with the clients of
// the test and a notification configuration in the test's namespace, and is
// handed events of Rollouts that no controller reconciles. A webhook in the
// test process stands in for the notification service.
//
// What the recorder decides (which trigger, which result is sent, what is
// counted) is tested with values in utils/record. This test is about what only
// a cluster shows: the Event objects the API server stores, and that the
// configuration and the Secret are read from the API server and the
// notification is rendered and posted from them.

// recorderMetrics are the metrics a recorder counts into, with the names and
// labels of controller/metrics, of the test's own.
type recorderMetrics struct {
	events, failed, success *prometheus.CounterVec
	send                    *prometheus.HistogramVec
}

func newRecorderMetrics() recorderMetrics {
	labels := []string{"namespace", "name", "type", "reason"}
	return recorderMetrics{
		events:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "rollout_events_total"}, labels),
		failed:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "notification_send_error"}, labels),
		success: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "notification_send_success"}, labels),
		send:    prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "notification_send", Buckets: []float64{0.01, 0.15, .25, .5, 1}}, []string{"namespace", "name"}),
	}
}

// recorderSeries returns each series of a counter vector as its labels and
// its value, sorted: "name=web,namespace=ns,reason=FooReason,type=Normal 1".
func recorderSeries(t *testing.T, c *prometheus.CounterVec) []string {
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
		out = append(out, fmt.Sprintf("%s %v", strings.Join(pairs, ","), d.GetCounter().GetValue()))
	}
	sort.Strings(out)
	return out
}

// recorderRollout is a Rollout of no pods with the label tier, and more YAML
// for its metadata.
func recorderRollout(name, tier, metadata string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
  labels:
    tier: %[2]s%[3]s
spec:
  replicas: 0
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
  strategy:
    canary: {}
`, name, tier, indentLines(metadata, 2))
}

// An event of a Rollout is stored by the API server as an Event of that
// Rollout. When the Rollout subscribes to the trigger of the reason and the
// trigger's condition holds for it, the notification is rendered from the
// configuration, the context and the Secret in the API server, and posted
// once. When the condition does not hold, or the Rollout does not subscribe,
// nothing is posted.
func TestRecorderStoresTheEventAndPostsTheNotification(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()

	// The notification service: it keeps "METHOD path X-Token body" of each request.
	var mu sync.Mutex
	posted := []string{}
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		mu.Lock()
		posted = append(posted, fmt.Sprintf("%s %s %s %s", r.Method, r.URL.Path, r.Header.Get("X-Token"), body))
		mu.Unlock()
	}))
	defer webhook.Close()
	takePosted := func() []string {
		mu.Lock()
		defer mu.Unlock()
		taken := posted
		posted = []string{}
		return taken
	}

	s.ApplyManifests(fmt.Sprintf(`
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: %s
data:
  context: |
    environment: e2e
  service.webhook.test: |
    url: %s
    headers:
    - name: X-Token
      value: $token
  template.rollout-noticed: |
    webhook:
      test:
        method: POST
        path: /noticed
        body: '{"rollout":"{{.rollout.metadata.name}}","namespace":"{{.rollout.metadata.namespace}}","environment":"{{.context.environment}}"}'
  trigger.on-foo-reason: |
    - when: rollout.metadata.labels.tier == 'web'
      send: [rollout-noticed]
---
apiVersion: v1
kind: Secret
metadata:
  name: %s
stringData:
  token: s3cr3t-token
`, record.NotificationConfigMap, webhook.URL, record.NotificationSecret))
	const subscribe = "\nannotations:\n  notifications.argoproj.io/subscribe.on-foo-reason.test: \"\""
	s.ApplyManifestsOfAnotherInstance(recorderRollout("web", "web", subscribe) + recorderRollout("batch", "batch", subscribe) + recorderRollout("quiet", "web", ""))

	// The informers of the configuration and the Secret, as the controller makes them
	// (controller/options.go), in the namespace of the test.
	byName := func(name string) kubeinformers.SharedInformerOption {
		return kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
			options.FieldSelector = "metadata.name=" + name
		})
	}
	secrets := kubeinformers.NewSharedInformerFactoryWithOptions(s.KubeClient(), 0, kubeinformers.WithNamespace(s.Namespace()), byName(record.NotificationSecret))
	configMaps := kubeinformers.NewSharedInformerFactoryWithOptions(s.KubeClient(), 0, kubeinformers.WithNamespace(s.Namespace()), byName(record.NotificationConfigMap))
	secretInformer := secrets.Core().V1().Secrets().Informer()
	configMapInformer := configMaps.Core().V1().ConfigMaps().Informer()
	factory := notificationapi.NewFactory(record.NewAPIFactorySettings(nil), s.Namespace(), secretInformer, configMapInformer)
	secrets.Start(s.Context.Done())
	configMaps.Start(s.Context.Done())
	require.True(t, cache.WaitForCacheSync(s.Context.Done(), secretInformer.HasSynced, configMapInformer.HasSynced))

	metrics := newRecorderMetrics()
	recorder := record.NewEventRecorder(s.KubeClient(), metrics.events, metrics.failed, metrics.success, metrics.send, factory, false)
	counted := func(name string) string {
		return fmt.Sprintf("name=%s,namespace=%s,reason=FooReason,type=Normal 1", name, s.Namespace())
	}

	// The recorder sends the notification before Eventf returns: what was posted is known then.
	web := pluginGetRollout(s, "web")
	recorder.Eventf(web, record.EventOptions{EventReason: "FooReason"}, "Rollout %s is noticed", web.Name)
	assert.Equal(t, []string{fmt.Sprintf(`POST /noticed s3cr3t-token {"rollout":"web","namespace":"%s","environment":"e2e"}`, s.Namespace())}, takePosted())
	assert.Equal(t, []string{counted("web")}, recorderSeries(t, metrics.success), "notification_send_success")

	// The condition of the trigger does not hold for this Rollout.
	batch := pluginGetRollout(s, "batch")
	recorder.Eventf(batch, record.EventOptions{EventReason: "FooReason"}, "Rollout %s is noticed", batch.Name)
	assert.Empty(t, takePosted(), "a notification whose condition does not hold was posted")

	// This Rollout subscribes to nothing.
	quiet := pluginGetRollout(s, "quiet")
	recorder.Eventf(quiet, record.EventOptions{EventReason: "FooReason"}, "Rollout %s is noticed", quiet.Name)
	assert.Empty(t, takePosted(), "a notification of a Rollout that subscribes to nothing was posted")

	assert.Equal(t, []string{counted("web")}, recorderSeries(t, metrics.success), "notification_send_success")
	assert.Empty(t, recorderSeries(t, metrics.failed), "notification_send_error")
	assert.Equal(t, []string{counted("batch"), counted("quiet"), counted("web")}, recorderSeries(t, metrics.events), "rollout_events_total")

	// The API server stores one Event for each, asynchronously.
	for _, ro := range []*rov1.Rollout{web, batch, quiet} {
		var events []corev1.Event
		s.Given().When().WaitFor("the Event of "+ro.Name, func(*fixtures.When) bool {
			list, err := s.KubeClient().CoreV1().Events(s.Namespace()).List(s.Context, metav1.ListOptions{FieldSelector: "involvedObject.uid=" + string(ro.UID)})
			require.NoError(t, err)
			events = list.Items
			return len(events) > 0
		})
		require.Len(t, events, 1, "the Events of %s", ro.Name)
		event := events[0]
		assert.Equal(t, corev1.ObjectReference{
			Kind:            "Rollout",
			Namespace:       s.Namespace(),
			Name:            ro.Name,
			UID:             ro.UID,
			APIVersion:      rov1.SchemeGroupVersion.String(),
			ResourceVersion: ro.ResourceVersion,
		}, event.InvolvedObject)
		assert.Equal(t, corev1.EventTypeNormal, event.Type)
		assert.Equal(t, "FooReason", event.Reason)
		assert.Equal(t, "Rollout "+ro.Name+" is noticed", event.Message)
		assert.Equal(t, corev1.EventSource{Component: "rollouts-controller"}, event.Source)
		assert.Equal(t, int32(1), event.Count)
	}
	assert.Empty(t, takePosted(), "something was posted later")
}
