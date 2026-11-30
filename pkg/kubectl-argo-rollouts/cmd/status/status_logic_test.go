package status

// What `status` prints for a Rollout, what it returns, and what its watch does
// with the updates it gets. The functions are called with the info of a
// Rollout, and the watch with a channel the test writes to; there is no
// informer, no client and no cluster.

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info/testdata"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/viewcontroller"
)

// infoOf is the info of the first Rollout of a directory of info/testdata, as
// the command computes it from the objects of the namespace.
func infoOf(objs *testdata.RolloutObjects) *rollout.RolloutInfo {
	return info.NewRolloutInfo(objs.Rollouts[0], objs.ReplicaSets, objs.Pods, objs.Experiments, objs.AnalysisRuns, nil)
}

func withStatus(status, message string) *rollout.RolloutInfo {
	return &rollout.RolloutInfo{Status: status, Message: message}
}

const (
	abortedMessage = `RolloutAborted: metric "web" assessed Failed due to failed (1) > failureLimit (0)`
	invalidMessage = "InvalidSpec: The Rollout \"rollout-invalid\" is invalid: spec.template.metadata.labels: Invalid value: map[string]string{\"app\":\"doesnt-match\"}: `selector` does not match template `labels`"
)

func TestWhatStatusPrintsAndReturns(t *testing.T) {
	const (
		noError  = ""
		timedOut = "Rollout status watch exceeded timeout"
	)
	for _, row := range []struct {
		name string
		info *rollout.RolloutInfo
		// With --watch=false: the line the command prints and the error it
		// returns.
		line  string
		error string
		// With the watch, whose lines are in TestStatusWatch: the error the
		// command returns for the Rollout as it is when the watch has ended.
		errorAfterWatch string
	}{
		// The Rollouts of info/testdata that the old tests of the command used.
		{
			// TestStatusBlueGreenRollout, and the error of TestWatchTimeoutRollout.
			name:  "a blue-green paused before promotion",
			info:  infoOf(testdata.NewBlueGreenRollout()),
			line:  "Paused - BlueGreenPause\n",
			error: noError, errorAfterWatch: timedOut,
		},
		{
			// TestStatusInvalidRollout.
			name:            "a Rollout with an invalid spec",
			info:            infoOf(testdata.NewInvalidRollout()),
			line:            "Degraded\n",
			error:           "The rollout is in a degraded state with message: " + invalidMessage,
			errorAfterWatch: "The rollout is in a degraded state with message: " + invalidMessage,
		},
		{
			// TestStatusAbortedRollout, and the error of TestWatchAbortedRollout.
			name:            "an aborted Rollout",
			info:            infoOf(testdata.NewAbortedRollout()),
			line:            "Degraded\n",
			error:           "The rollout is in a degraded state with message: " + abortedMessage,
			errorAfterWatch: "The rollout is in a degraded state with message: " + abortedMessage,
		},
		{
			name:  "a canary that is progressing",
			info:  infoOf(testdata.NewExperimentAnalysisJobRollout()),
			line:  "Progressing - more replicas need to be updated\n",
			error: noError, errorAfterWatch: timedOut,
		},

		// By status.
		{
			name:  "Healthy: the status alone, no error with or without a watch",
			info:  withStatus("Healthy", ""),
			line:  "Healthy\n",
			error: noError, errorAfterWatch: noError,
		},
		{
			name:  "Healthy with a message: the message is not printed",
			info:  withStatus("Healthy", "all good"),
			line:  "Healthy\n",
			error: noError, errorAfterWatch: noError,
		},
		{
			name:            "Degraded without a message",
			info:            withStatus("Degraded", ""),
			line:            "Degraded\n",
			error:           "The rollout is in a degraded state with message: ",
			errorAfterWatch: "The rollout is in a degraded state with message: ",
		},
		{
			name:  "Paused: no error unless it was watched",
			info:  withStatus("Paused", "CanaryPauseStep"),
			line:  "Paused - CanaryPauseStep\n",
			error: noError, errorAfterWatch: timedOut,
		},
		{
			// What the code does: without a watch the dash is printed with
			// nothing after it, where the watch prints the status alone.
			name:  "Progressing without a message: the dash is printed all the same",
			info:  withStatus("Progressing", ""),
			line:  "Progressing - \n",
			error: noError, errorAfterWatch: timedOut,
		},
		{
			name:  "the status is compared as it is written",
			info:  withStatus("healthy", "lower case"),
			line:  "healthy - lower case\n",
			error: noError, errorAfterWatch: timedOut,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			check := func(want string, got error, what string) {
				t.Helper()
				if want == noError {
					assert.NoError(t, got, what)
				} else {
					assert.EqualError(t, got, want, what)
				}
			}
			assert.Equal(t, row.line, statusLine(row.info))
			check(row.error, statusError(row.info, false), "not watched")
			check(row.errorAfterWatch, statusError(row.info, true), "watched")
		})
	}
}

func TestStatusWatch(t *testing.T) {
	// How a watch of a row ends, when its updates have not ended it.
	const (
		itsStopChannel = "its stop channel is closed"
		itsTimeout     = "its timeout"
	)
	const shortTimeout = 50 * time.Millisecond

	for _, row := range []struct {
		name string
		// The value of --timeout; none means that the watch waits for ever.
		timeout time.Duration
		// The updates the watch gets, in order. nil is an update without an info.
		updates []*rollout.RolloutInfo
		endedBy string
		printed string
		returns string
	}{
		{
			// TestWatchAbortedRollout.
			name:    "a Rollout that is Degraded when the watch begins: one line, and the watch ends",
			updates: []*rollout.RolloutInfo{infoOf(testdata.NewAbortedRollout())},
			printed: "Degraded - " + abortedMessage + "\n",
			returns: "Degraded",
		},
		{
			name:    "a Rollout that is Healthy when the watch begins",
			updates: []*rollout.RolloutInfo{withStatus("Healthy", "")},
			printed: "Healthy\n",
			returns: "Healthy",
		},
		{
			name: "a line for each change of the status or of the message, none for a repeat, until Healthy",
			updates: []*rollout.RolloutInfo{
				withStatus("Progressing", "more replicas need to be updated"),
				withStatus("Progressing", "more replicas need to be updated"),
				withStatus("Progressing", "updated replicas are still becoming available"),
				nil,
				withStatus("Paused", "CanaryPauseStep"),
				withStatus("Paused", "CanaryPauseStep"),
				withStatus("Progressing", ""),
				withStatus("Progressing", "more replicas need to be updated"),
				withStatus("Healthy", ""),
			},
			printed: "Progressing - more replicas need to be updated\n" +
				"Progressing - updated replicas are still becoming available\n" +
				"Paused - CanaryPauseStep\n" +
				"Progressing\n" +
				"Progressing - more replicas need to be updated\n" +
				"Healthy\n",
			returns: "Healthy",
		},
		{
			name:    "Degraded after Progressing: the watch ends there",
			updates: []*rollout.RolloutInfo{withStatus("Progressing", "x"), withStatus("Degraded", "y")},
			printed: "Progressing - x\nDegraded - y\n",
			returns: "Degraded",
		},
		{
			name:    "Healthy before a timeout of an hour: the watch does not wait for the timeout",
			timeout: time.Hour,
			updates: []*rollout.RolloutInfo{withStatus("Progressing", "x"), withStatus("Healthy", "")},
			printed: "Progressing - x\nHealthy\n",
			returns: "Healthy",
		},
		{
			// TestWatchTimeoutRollout, with a timeout of a twentieth of a
			// second where the old test waited one.
			name:    "a Rollout that stays paused, with a timeout: one line, and nothing is returned",
			timeout: shortTimeout,
			updates: []*rollout.RolloutInfo{infoOf(testdata.NewBlueGreenRollout())},
			endedBy: itsTimeout,
			printed: "Paused - BlueGreenPause\n",
			returns: "",
		},
		{
			name:    "no update at all, with a timeout",
			timeout: shortTimeout,
			endedBy: itsTimeout,
			returns: "",
		},
		{
			name:    "a Rollout that stays paused, and the command is interrupted",
			updates: []*rollout.RolloutInfo{withStatus("Paused", "CanaryPauseStep")},
			endedBy: itsStopChannel,
			printed: "Paused - CanaryPauseStep\n",
			returns: "",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			streams, _, out, errOut := genericclioptions.NewTestIOStreams()
			o := &StatusOptions{Timeout: row.timeout, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}
			stop := make(chan struct{})
			updates := make(chan *rollout.RolloutInfo)
			returned := make(chan string, 1)
			began := time.Now()
			go func() { returned <- o.WatchStatus(stop, updates) }()

			// The channel has no buffer: an update that is sent has been taken
			// by the watch, which prints it before it takes the next.
			for i, update := range row.updates {
				select {
				case updates <- update:
				case <-time.After(10 * time.Second):
					require.FailNow(t, "the watch did not take an update", "update %d", i)
				}
			}
			if row.endedBy == itsStopChannel {
				close(stop)
			}

			select {
			case status := <-returned:
				assert.Equal(t, row.returns, status)
			case <-time.After(10 * time.Second):
				require.FailNow(t, "the watch did not end")
			}
			if row.endedBy == itsTimeout {
				assert.GreaterOrEqual(t, time.Since(began), row.timeout, "the watch ended before its timeout")
			}
			assert.Equal(t, row.printed, out.String())
			assert.Empty(t, errOut.String())
		})
	}
}

// fedView is a view of a Rollout that a test feeds: Run hands the updates to
// the callback in their order and then waits for the end of its context.
type fedView struct {
	callback viewcontroller.RolloutInfoCallback
	updates  []*rollout.RolloutInfo
	final    *rollout.RolloutInfo
	err      error
}

func (v *fedView) RegisterCallback(callback viewcontroller.RolloutInfoCallback) {
	v.callback = callback
}

func (v *fedView) Run(ctx context.Context) error {
	for _, update := range v.updates {
		v.callback(update)
	}
	<-ctx.Done()
	return nil
}

func (v *fedView) GetRolloutInfo() (*rollout.RolloutInfo, error) { return v.final, v.err }

// TestWatchUntilDone is what the command does between the view of a Rollout
// and its watch. Every change the view reports reaches the watch. When the
// watch has ended the command reads the Rollout once more and goes by that.
// And a change that the view reports after the watch has ended is not sent
// into a closed channel: the command once closed the channel there, and
// ended in a panic when the Rollout changed in that moment.
func TestWatchUntilDone(t *testing.T) {
	newOptions := func() (*StatusOptions, *bytes.Buffer) {
		streams, _, out, _ := genericclioptions.NewTestIOStreams()
		// The timeout ends a watch that is fed nothing, so that a broken test ends.
		return &StatusOptions{Timeout: 5 * time.Second, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}, out
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	final := withStatus("Healthy", "")
	view := &fedView{
		updates: []*rollout.RolloutInfo{withStatus("Progressing", "more replicas need to be updated"), withStatus("Healthy", "")},
		final:   final,
	}
	o, out := newOptions()
	got, err := o.watchUntilDone(ctx, view)
	require.NoError(t, err)
	assert.Equal(t, "Progressing - more replicas need to be updated\nHealthy\n", out.String())
	assert.Same(t, final, got, "the Rollout as it was read after the watch")

	// A change after the watch has ended. Nobody reads the channel any more, so the callback
	// waits; what it must not do is panic.
	panicked := make(chan any, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				panicked <- r
			}
		}()
		view.callback(withStatus("Progressing", "a change after the watch"))
	}()
	select {
	case r := <-panicked:
		t.Fatalf("a change after the watch had ended: %v", r)
	case <-time.After(200 * time.Millisecond):
	}
	assert.Equal(t, "Progressing - more replicas need to be updated\nHealthy\n", out.String(), "something was printed after the watch had ended")

	// The read after the watch decides: here the watch ended for a Rollout that was Degraded, and
	// the read fails.
	readFails := &fedView{updates: []*rollout.RolloutInfo{withStatus("Degraded", "ProgressDeadlineExceeded")}, err: errors.New("the Rollout is gone")}
	o, out = newOptions()
	got, err = o.watchUntilDone(ctx, readFails)
	assert.EqualError(t, err, "the Rollout is gone")
	assert.Nil(t, got)
	assert.Equal(t, "Degraded - ProgressDeadlineExceeded\n", out.String())
}

// `status` takes the name of one Rollout. Two names are a usage error, and the
// command stops there: the options of this test have no client, so a command
// that went on to look for the first name would panic. TestStatusUsage has the
// case without a name.
func TestStatusOfTwoNamesIsAUsageError(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdStatus(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{"one", "two"})

	var err error
	require.NotPanics(t, func() { err = cmd.Execute() })
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Usage:\n  status ROLLOUT_NAME [flags]")
	assert.Contains(t, o.ErrOut.(*bytes.Buffer).String(), "Usage:\n  status ROLLOUT_NAME [flags]")
	assert.Empty(t, o.Out.(*bytes.Buffer).String())
}
