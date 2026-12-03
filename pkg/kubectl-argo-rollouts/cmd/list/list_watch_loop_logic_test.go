package list

// The loop of `list rollouts --watch`: what it asks a watch for, what it
// prints for the events of one, and what it does when a watch ends. The loop
// is given the call that opens a watch as a function. The function of these
// tests hands out channels the test writes to, wrapped in apimachinery's
// ProxyWatcher, or an error; there is no clientset and no cluster.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

// watchAnswers answers the calls that open a watch, in order: with a watch
// over a channel of the test, or with an error. It records what each call
// asked for. A call beyond the last answer gets an error of its own.
type watchAnswers struct {
	answers []any // chan watch.Event or error
	asked   []metav1.ListOptions
	// The watches that were handed out, to see which of them were stopped.
	opened []*watch.ProxyWatcher
}

// stopped says of each watch that was handed out whether it was stopped.
func (w *watchAnswers) stopped() []bool {
	var stopped []bool
	for _, opened := range w.opened {
		stopped = append(stopped, opened.Stopping())
	}
	return stopped
}

func (w *watchAnswers) open(_ context.Context, opts metav1.ListOptions) (watch.Interface, error) {
	w.asked = append(w.asked, opts)
	if len(w.asked) > len(w.answers) {
		return nil, errors.New("the test has no answer for this watch")
	}
	switch answer := w.answers[len(w.asked)-1].(type) {
	case chan watch.Event:
		opened := watch.NewProxyWatcher(answer)
		w.opened = append(w.opened, opened)
		return opened, nil
	case error:
		return nil, answer
	}
	panic("an answer is a channel of events or an error")
}

func withResourceVersion(version string) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) { ro.ResourceVersion = version }
}

func event(eventType watch.EventType, ro v1alpha1.Rollout) watch.Event {
	return watch.Event{Type: eventType, Object: &ro}
}

// deliver sends an event into a watch of the test and returns when the loop
// has taken it. The channels have no buffer, and the loop deals with an event
// before it looks at its channels or its context again.
func deliver(t *testing.T, events chan watch.Event, e watch.Event) {
	t.Helper()
	select {
	case events <- e:
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the loop did not take an event from its watch")
	}
}

// watchLoop starts the loop on the list of TestListWithWatch, read at
// resourceVersion 100, and returns what it prints, what it logs, and a
// function that ends it and returns its error.
func watchLoop(t *testing.T, flags ListOptions, answers *watchAnswers) (stdout, logged *bytes.Buffer, end func() error, returned <-chan error) {
	t.Helper()
	setClock(t)
	streams, _, out, _ := genericclioptions.NewTestIOStreams()
	logged = &bytes.Buffer{}
	logger := log.New()
	logger.SetOutput(logged)
	o := flags
	o.ArgoRolloutsOptions = options.ArgoRolloutsOptions{IOStreams: streams, Log: logger}
	listed := &v1alpha1.RolloutList{
		ListMeta: metav1.ListMeta{ResourceVersion: "100"},
		Items:    []v1alpha1.Rollout{blueGreen(), canary()},
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- o.printRolloutUpdates(ctx, answers.open, listed) }()
	end = func() error {
		t.Helper()
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(30 * time.Second):
			require.FailNow(t, "the loop did not return when its context ended")
			return nil
		}
	}
	return out, logged, end, done
}

func TestWatchOfRolloutsPrintsALineForAChange(t *testing.T) {
	events := make(chan watch.Event)
	answers := &watchAnswers{answers: []any{events}}
	stdout, logged, end, _ := watchLoop(t, ListOptions{}, answers)

	deliver(t, events, event(watch.Modified, canary()))
	deliver(t, events, event(watch.Modified, canary(available(3), withResourceVersion("101"))))
	deliver(t, events, event(watch.Modified, canary(available(3), withResourceVersion("102"))))
	// What the code does: the kind of the event is not looked at. A Rollout
	// that is deleted is compared like one that is modified, so its deletion
	// prints nothing, and it is remembered: when it is there again with the
	// same columns, that prints nothing either.
	deliver(t, events, event(watch.Deleted, canary(available(3), withResourceVersion("103"))))
	deliver(t, events, event(watch.Added, canary(available(3), withResourceVersion("104"))))
	deliver(t, events, event(watch.Modified, blueGreen(available(4), withResourceVersion("105"))))

	assert.Equal(t, []bool{false}, answers.stopped())
	require.NoError(t, end())
	assert.Equal(t, []bool{true}, answers.stopped(), "the watch is stopped when the loop ends")
	assert.Equal(t, table(`
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           3········
bg-guestbook   BlueGreen  Progressing   -     -           1/4    5        3           4········
`), stdout.String())
	assert.Equal(t, []metav1.ListOptions{{ResourceVersion: "100"}}, answers.asked, "one watch, from the resourceVersion of the list")
	assert.Empty(t, logged.String())
}

func TestWatchOfRolloutsAsksForTheNameOfTheList(t *testing.T) {
	events := make(chan watch.Event)
	answers := &watchAnswers{answers: []any{events}}
	stdout, _, end, _ := watchLoop(t, ListOptions{name: "can-guestbook", allNamespaces: true}, answers)

	deliver(t, events, event(watch.Modified, canary(available(3))))

	require.NoError(t, end())
	assert.Equal(t, table(`
test       can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           3········
`), stdout.String())
	assert.Equal(t, []metav1.ListOptions{{ResourceVersion: "100", FieldSelector: "metadata.name=can-guestbook"}}, answers.asked)
}

func TestWatchOfRolloutsIsOpenedAgainWhenItEnds(t *testing.T) {
	expired := &metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonExpired, Message: "too old resource version"}
	for _, row := range []struct {
		name string
		// What the first watch delivers before it ends, and how it ends.
		delivers []watch.Event
		ends     func(t *testing.T, first chan watch.Event)
		// The resourceVersions the two watches are asked for.
		asked []string
		// Everything that is printed: for what the first watch delivered, and
		// for the blue-green Rollout that the second delivers.
		printed string
	}{
		{
			name:     "its channel is closed: the next watch starts after the last Rollout that was seen",
			delivers: []watch.Event{event(watch.Modified, canary(available(3), withResourceVersion("101")))},
			ends:     func(_ *testing.T, first chan watch.Event) { close(first) },
			asked:    []string{"100", "101"},
			printed: `
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           3········
bg-guestbook   BlueGreen  Progressing   -     -           1/4    5        3           4········
`,
		},
		{
			name:  "its channel is closed before any Rollout was seen: the next watch starts where the list was read",
			ends:  func(_ *testing.T, first chan watch.Event) { close(first) },
			asked: []string{"100", "100"},
			printed: `
bg-guestbook  BlueGreen  Progressing   -     -           1/4    5        3           4········
`,
		},
		{
			// An event that carries no Rollout is what an API server sends
			// when it gives a watch up.
			name:     "an error event: the same",
			delivers: []watch.Event{event(watch.Modified, canary(available(3), withResourceVersion("101")))},
			ends: func(t *testing.T, first chan watch.Event) {
				deliver(t, first, watch.Event{Type: watch.Error, Object: expired})
			},
			asked: []string{"100", "101"},
			printed: `
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           3········
bg-guestbook   BlueGreen  Progressing   -     -           1/4    5        3           4········
`,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			first, second := make(chan watch.Event), make(chan watch.Event)
			answers := &watchAnswers{answers: []any{first, second}}
			stdout, logged, end, _ := watchLoop(t, ListOptions{}, answers)

			for _, e := range row.delivers {
				deliver(t, first, e)
			}
			row.ends(t, first)
			// This is taken once the loop has opened the second watch.
			deliver(t, second, event(watch.Modified, blueGreen(available(4), withResourceVersion("102"))))

			assert.Equal(t, []bool{true, false}, answers.stopped(), "the watch that ended is stopped")
			require.NoError(t, end())
			assert.Equal(t, []bool{true, true}, answers.stopped())
			assert.Equal(t, table(row.printed), stdout.String())
			var asked []string
			for _, opts := range answers.asked {
				asked = append(asked, opts.ResourceVersion)
			}
			assert.Equal(t, row.asked, asked)
			assert.Empty(t, logged.String(), "a watch that is opened again at once is not logged")
		})
	}
}

func TestWatchOfRolloutsThatCannotBeOpened(t *testing.T) {
	refused := errors.New("rollouts.argoproj.io is forbidden")
	answers := &watchAnswers{answers: []any{refused}}
	stdout, logged, _, returned := watchLoop(t, ListOptions{}, answers)

	select {
	case err := <-returned:
		assert.Same(t, refused, err)
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the loop did not return")
	}
	assert.Empty(t, stdout.String())
	assert.Empty(t, logged.String())
	assert.Len(t, answers.asked, 1)
}

// This test takes six seconds: the loop waits a second after each attempt
// that fails, and the wait is not something a caller can set.
func TestWatchOfRolloutsGivesUpWhenItCannotBeOpenedAgain(t *testing.T) {
	refused := errors.New("the server is currently unable to handle the request")
	first := make(chan watch.Event)
	answers := &watchAnswers{answers: []any{first, refused, refused, refused, refused, refused, refused, refused, refused, refused}}
	stdout, logged, _, returned := watchLoop(t, ListOptions{}, answers)

	deliver(t, first, event(watch.Modified, canary(available(3), withResourceVersion("101"))))
	close(first)
	began := time.Now()

	select {
	case err := <-returned:
		assert.Same(t, refused, err, "the error of the last attempt is returned")
	case <-time.After(20 * time.Second):
		require.FailNow(t, "the loop did not give up")
	}
	// Six attempts are logged and waited after; the seventh is returned.
	assert.Len(t, answers.asked, 8, "the first watch and seven attempts to open another")
	for _, opts := range answers.asked[1:] {
		assert.Equal(t, metav1.ListOptions{ResourceVersion: "101"}, opts)
	}
	assert.Equal(t, 6, strings.Count(logged.String(), `level=warning msg="the server is currently unable to handle the request"`), logged.String())
	assert.GreaterOrEqual(t, time.Since(began), 6*time.Second, "a second is waited after each of the six")
	assert.Equal(t, table(`
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           3········
`), stdout.String(), "what was printed before the watch ended is still printed")
}
