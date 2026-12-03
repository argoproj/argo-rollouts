package get

// The loop behind `get --watch`: what it prints when an update arrives, and
// that it ends when it is told to. The updates come through a channel the
// test writes to; there is no informer, no client and no cluster.

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info/testdata"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

// longEnough is how long the tests wait for something that has to happen.
// Nothing here waits that long unless the code under test is broken.
const longEnough = 20 * time.Second

// What the terminal is sent before each print of a watch: cursor home, clear
// the screen, cursor to the first cell.
const clearScreen = "\033[H\033[2J\033[0;0H"

func TestWatchCallsBackWithTheLatestUpdateAndEndsWhenStopped(t *testing.T) {
	first := &rollout.RolloutInfo{Status: "Progressing"}
	second := &rollout.RolloutInfo{Status: "Healthy"}
	stop := make(chan struct{})
	updates := make(chan *rollout.RolloutInfo)
	type call struct {
		info *rollout.RolloutInfo
		at   time.Time
	}
	calls := make(chan call, 100)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		Watch(stop, updates, func(i *rollout.RolloutInfo) { calls <- call{info: i, at: time.Now()} })
	}()
	next := func() call {
		t.Helper()
		select {
		case c := <-calls:
			return c
		case <-time.After(longEnough):
			require.FailNow(t, "the watch did not call back")
			return call{}
		}
	}

	// The first update is passed on at once.
	updates <- first
	firstCall := next()
	assert.Same(t, first, firstCall.info)

	// An update that follows within a fifth of a second is held back, so that
	// a terminal does not flicker, and it is not lost: the tick of the watch,
	// once a second, passes it on.
	updates <- second
	secondCall := next()
	assert.Same(t, second, secondCall.info)
	assert.GreaterOrEqual(t, secondCall.at.Sub(firstCall.at), 200*time.Millisecond, "the second update was held back")

	close(stop)
	select {
	case <-ended:
	case <-time.After(longEnough):
		require.FailNow(t, "the watch did not end when it was stopped")
	}
}

// timesPrinted says how often out is the text one print of a watch makes, and
// fails the test when it is anything else. A watch prints again with every
// tick, once a second, so a test that is held up for a second sees its one
// update twice.
func timesPrinted(t *testing.T, out, onePrint string) int {
	t.Helper()
	times := strings.Count(out, onePrint)
	require.Equal(t, strings.Repeat(onePrint, times), out)
	return times
}

func TestWatchRolloutClearsTheScreenAndPrintsTheRollout(t *testing.T) {
	objs := testdata.NewBlueGreenRollout()
	roInfo := info.NewRolloutInfo(objs.Rollouts[0], objs.ReplicaSets, objs.Pods, objs.Experiments, objs.AnalysisRuns, nil)
	streams, _, onePrint, _ := genericclioptions.NewTestIOStreams()
	(&GetOptions{NoColor: true, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}).PrintRollout(roInfo)
	require.Contains(t, onePrint.String(), "bluegreen-demo")

	streams, _, out, _ := genericclioptions.NewTestIOStreams()
	o := &GetOptions{NoColor: true, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}
	stop := make(chan struct{})
	updates := make(chan *rollout.RolloutInfo)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		o.WatchRollout(stop, updates)
	}()

	// The watch takes the update and prints it before it looks at its
	// channels again, so once it has ended the print is in the buffer.
	updates <- roInfo
	close(stop)
	select {
	case <-ended:
	case <-time.After(longEnough):
		require.FailNow(t, "the watch did not end when it was stopped")
	}

	assert.GreaterOrEqual(t, timesPrinted(t, out.String(), clearScreen+onePrint.String()), 1)
}

// `get experiment --watch` has a loop of its own, which no test ran.
func TestWatchExperimentClearsTheScreenAndPrintsTheExperiment(t *testing.T) {
	objs := testdata.NewExperimentAnalysisRollout()
	expInfo := info.NewExperimentInfo(objs.Experiments[0], objs.ReplicaSets, objs.AnalysisRuns, objs.Pods)
	streams, _, onePrint, _ := genericclioptions.NewTestIOStreams()
	(&GetOptions{NoColor: true, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}).PrintExperiment(expInfo)
	require.Contains(t, onePrint.String(), "rollout-experiment-analysis-6f646bf7b7-1-vcv27")

	streams, _, out, _ := genericclioptions.NewTestIOStreams()
	o := &GetOptions{NoColor: true, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}
	stop := make(chan struct{})
	updates := make(chan *rollout.ExperimentInfo)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		o.WatchExperiment(stop, updates)
	}()

	updates <- expInfo
	close(stop)
	select {
	case <-ended:
	case <-time.After(longEnough):
		require.FailNow(t, "the watch did not end when it was stopped")
	}

	assert.GreaterOrEqual(t, timesPrinted(t, out.String(), clearScreen+onePrint.String()), 1)
}
