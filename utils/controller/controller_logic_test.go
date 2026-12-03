package controller

// What the worker does with one item of its queue, as a table: the item, and
// what the sync handler returns for it, are values of the test. The queue is a
// real one on a clock that the test moves, the metrics server is a list of the
// error metrics counted, and the error handlers of the process are replaced by
// a list for the time of a row.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/util/workqueue"
	testingclock "k8s.io/utils/clock/testing"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/utils/queue"
)

// errorMetrics stands in for the metrics server: it records each error
// metric counted, as "KIND NAMESPACE/NAME". The worker calls no other method
// of it; another call would be a call on nil.
type errorMetrics struct {
	metrics.MetricsRecorder
	counted []string
}

func (m *errorMetrics) IncError(namespace, name, kind string) {
	m.counted = append(m.counted, kind+" "+namespace+"/"+name)
}

// TestWhatTheWorkerDoesWithAnItem: whether processNextWorkItem calls the sync
// handler and with what, which errors it hands to the error handlers, which
// error metrics it counts, how often it adds the item back rate-limited, and
// whether the item comes back to the queue once any delay is over.
func TestWhatTheWorkerDoesWithAnItem(t *testing.T) {
	notFound := k8serrors.NewNotFound(schema.GroupResource{Group: "argoproj.io", Resource: "rollouts"}, "guestbook")

	for _, tt := range []struct {
		name      string
		item      any
		syncErr   error
		panics    bool
		synced    []string
		handled   []string
		counted   []string
		requeues  int
		comesBack bool
	}{
		{
			name:   "a key namespace/name that syncs: the handler is called with it, and it does not come back",
			item:   "default/guestbook",
			synced: []string{"default/guestbook"},
		},
		{
			name:   "a key without a namespace, as for an object of no namespace: the handler is called with it",
			item:   "guestbook",
			synced: []string{"guestbook"},
		},
		{
			name:      "a sync that fails: the error is handled and counted, and the key comes back after a back-off",
			item:      "default/guestbook",
			syncErr:   errors.New("sync failed"),
			synced:    []string{"default/guestbook"},
			handled:   []string{"sync failed"},
			counted:   []string{"rollout default/guestbook"},
			requeues:  1,
			comesBack: true,
		},
		{
			name:      "a sync that panics: as a sync that fails",
			item:      "default/guestbook",
			panics:    true,
			synced:    []string{"default/guestbook"},
			handled:   []string{"Recovered from Panic"},
			counted:   []string{"rollout default/guestbook"},
			requeues:  1,
			comesBack: true,
		},
		{
			name:    "a sync that finds nothing: the error is counted and not handled, and the key does not come back",
			item:    "default/guestbook",
			syncErr: notFound,
			synced:  []string{"default/guestbook"},
			counted: []string{"rollout default/guestbook"},
		},
		{
			name:      "a sync on a stale cache: nothing is handled or counted, and the key comes back after a delay without a back-off",
			item:      "default/guestbook",
			syncErr:   StaleCacheError,
			synced:    []string{"default/guestbook"},
			comesBack: true,
		},
		{
			name:    "an item that is not a string: the handler is not called, the error is handled, and the item does not come back",
			item:    1,
			handled: []string{"expected string in workqueue but got 1"},
		},
		{
			// A key that cache.SplitMetaNamespaceKey refuses. The worker's
			// own keys come from MetaNamespaceKeyFunc and are never of this
			// form; the row asserts what becomes of one all the same, which
			// no test did: it is dropped without a retry and without an
			// error metric, and only the error handlers hear of it.
			name:    "a key with two slashes: the handler is not called, the error is handled and not counted, and the key does not come back",
			item:    "a/b/c",
			handled: []string{`unexpected key format: "a/b/c"`},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var handled []string
			errorHandlers := utilruntime.ErrorHandlers
			t.Cleanup(func() { utilruntime.ErrorHandlers = errorHandlers })
			utilruntime.ErrorHandlers = []utilruntime.ErrorHandler{func(ctx context.Context, err error, msg string, keysAndValues ...any) {
				handled = append(handled, err.Error())
			}}

			fakeClock := testingclock.NewFakeClock(time.Now())
			q := workqueue.NewRateLimitingQueueWithConfig(queue.DefaultArgoRolloutsRateLimiter(), workqueue.RateLimitingQueueConfig{Clock: fakeClock})
			defer q.ShutDown()
			q.Add(tt.item)

			var synced []string
			syncHandler := func(ctx context.Context, key string) error {
				synced = append(synced, key)
				if tt.panics {
					panic("the sync panics")
				}
				return tt.syncErr
			}
			metricsServer := &errorMetrics{}

			assert.True(t, processNextWorkItem(context.Background(), q, "rollout", syncHandler, metricsServer), "the worker goes on")
			assert.Equal(t, tt.synced, synced, "the keys synced")
			assert.Equal(t, tt.handled, handled, "the errors handled")
			assert.Equal(t, tt.counted, metricsServer.counted, "the error metrics counted")
			assert.Equal(t, tt.requeues, q.NumRequeues(tt.item), "the rate-limited adds")
			assert.Equal(t, 0, q.Len(), "the item is back in the queue at once")

			fakeClock.Step(time.Hour)
			if tt.comesBack {
				assert.Eventually(t, func() bool { return q.Len() == 1 }, time.Second, time.Millisecond, "the item does not come back")
			} else {
				assert.Never(t, func() bool { return q.Len() > 0 }, 100*time.Millisecond, 5*time.Millisecond, "the item comes back")
			}
		})
	}
}
