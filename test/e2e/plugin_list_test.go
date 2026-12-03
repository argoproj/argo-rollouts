//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/list"
	completionutil "github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/util/completion"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Component tests of `list` and of the completion of names of the kubectl
// plugin; see plugin_commands_test.go for what a component test of the plugin
// is. What the columns of a line are for a Rollout or an Experiment is tested
// with values in pkg/kubectl-argo-rollouts; these tests are about which
// objects the API server is asked for.

// `list rollouts` and `list experiments` print the objects of the namespace,
// of all namespaces with --all-namespaces, and for Rollouts the one that
// --name names. The watch of `list rollouts --watch` prints a line when a
// column of a Rollout changes.
func TestPluginListRolloutsAndExperiments(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	clients, _ := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}

	// A namespace without Rollouts and Experiments.
	for _, kind := range []string{"rollouts", "experiments"} {
		stdout, stderr, err := plugin.run(list.NewCmdList, kind)
		require.NoError(t, err, kind)
		assert.Empty(t, stdout, kind)
		assert.Equal(t, "No resources found.\n", stderr, kind)
	}

	// Two Rollouts and an Experiment in the namespace of the test, and one of each in another.
	elsewhere := s.SecondNamespace()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("list-a", "") + pluginRollout("list-b", "") + pluginExperiment("list-experiment") +
		pluginInNamespace(pluginRollout("list-c", ""), "list-c", elsewhere) + pluginInNamespace(pluginExperiment("list-experiment-c"), "list-experiment-c", elsewhere))
	pluginSetRolloutStatus(s, "list-a", func(status *rov1.RolloutStatus) {
		index := int32(1)
		status.CurrentStepIndex = &index
		status.Phase = rov1.RolloutPhasePaused
		status.Message = "CanaryPauseStep"
		status.Replicas, status.ReadyReplicas, status.UpdatedReplicas, status.AvailableReplicas = 2, 1, 1, 1
	})
	const (
		header = "NAME STRATEGY STATUS STEP SET-WEIGHT READY DESIRED UP-TO-DATE AVAILABLE"
		lineA  = "list-a Canary Paused 1/2 50 1/2 0 1 1"
		// A Rollout without a status counts as progressing, at its first step.
		lineB = "list-b Canary Progressing - 50 0/0 0 0 0"
		lineC = "list-c Canary Progressing - 50 0/0 0 0 0"
	)

	// The namespace of the test: what is in the other namespace is not in the list.
	stdout, stderr, err := plugin.run(list.NewCmdList, "rollouts")
	require.NoError(t, err)
	assert.Equal(t, []string{header, lineA, lineB}, pluginPrinted(stdout))
	assert.Empty(t, stderr)

	stdout, stderr, err = plugin.run(list.NewCmdList, "rollouts", "--name", "list-b")
	require.NoError(t, err)
	assert.Equal(t, []string{header, lineB}, pluginPrinted(stdout))
	assert.Empty(t, stderr)

	// --timestamps: a first column with the time at which the line was made.
	stdout, stderr, err = plugin.run(list.NewCmdList, "rollouts", "--timestamps")
	require.NoError(t, err)
	assert.Empty(t, stderr)
	if stamped := pluginPrinted(stdout); assert.Len(t, stamped, 3, stdout) {
		assert.Equal(t, "TIMESTAMP "+header, stamped[0])
		timeA, restA, _ := strings.Cut(stamped[1], " ")
		timeB, restB, _ := strings.Cut(stamped[2], " ")
		assert.Equal(t, []string{lineA, lineB}, []string{restA, restB})
		for _, stamp := range []string{timeA, timeB} {
			_, err := time.Parse(time.RFC3339, stamp)
			assert.NoError(t, err, "the timestamp %q", stamp)
		}
	}

	// All namespaces: the list has a column for the namespace and the objects of both namespaces. It
	// has those of the other tests as well, which ofThisTest leaves out.
	ofThisTest := func(stdout string) []string {
		lines := []string{}
		for _, line := range pluginPrinted(stdout)[1:] {
			if strings.HasPrefix(line, s.Namespace()+" ") || strings.HasPrefix(line, elsewhere+" ") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	stdout, stderr, err = plugin.run(list.NewCmdList, "rollouts", "--all-namespaces")
	require.NoError(t, err)
	assert.Equal(t, "NAMESPACE "+header, pluginPrinted(stdout)[0])
	// In which order the namespaces come is the API server's affair.
	assert.ElementsMatch(t, []string{s.Namespace() + " " + lineA, s.Namespace() + " " + lineB, elsewhere + " " + lineC}, ofThisTest(stdout))
	assert.Empty(t, stderr)

	const experimentHeader, experimentLine, experimentLineC = "NAME STATUS DURATION REMAINING AGE", "list-experiment Failed - - <age>", "list-experiment-c Failed - - <age>"
	stdout, stderr, err = plugin.run(list.NewCmdList, "experiments")
	require.NoError(t, err)
	assert.Equal(t, []string{experimentHeader, experimentLine}, pluginPrinted(stdout))
	assert.Empty(t, stderr)
	stdout, stderr, err = plugin.run(list.NewCmdList, "experiments", "--all-namespaces")
	require.NoError(t, err)
	assert.Equal(t, "NAMESPACE "+experimentHeader, pluginPrinted(stdout)[0])
	assert.ElementsMatch(t, []string{s.Namespace() + " " + experimentLine, elsewhere + " " + experimentLineC}, ofThisTest(stdout))
	assert.Empty(t, stderr)

	// The watch of `list rollouts --watch`, with a context that the test ends: the command itself
	// watches until its process ends. It begins after the list it is given.
	rollouts := clients.Rollouts.ArgoprojV1alpha1().Rollouts(s.Namespace())
	listed, err := rollouts.List(s.Context, metav1.ListOptions{})
	require.NoError(t, err)
	watched := &pluginOutput{}
	logger := log.New()
	logger.SetOutput(&pluginOutput{})
	listOptions := &list.ListOptions{ArgoRolloutsOptions: pluginPrintOptions(watched)}
	listOptions.Log = logger
	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()
	watchEnded := make(chan struct{})
	go func() {
		defer close(watchEnded)
		defer s.ReportPanic()
		// The error is not looked at. When its context ends the function can take the end of its
		// watch for a failure before it looks at the context, and try to open the watch again; with
		// bad luck six times, a second apart, after which it returns the error of the last try.
		_ = listOptions.PrintRolloutUpdates(ctx, rollouts, listed)
	}()
	// A change that is in no column, and then one that is: the second is printed, the first is not.
	_, err = rollouts.Patch(s.Context, "list-a", types.MergePatchType, []byte(`{"metadata":{"annotations":{"touched":"once"}}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	pluginSetRolloutStatus(s, "list-b", func(status *rov1.RolloutStatus) { status.AvailableReplicas = 1 })
	const changedB = "list-b Canary Progressing - 50 0/0 0 0 1"
	assert.Eventually(t, func() bool { return strings.Contains(watched.String(), "list-b") }, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the watch did not print the Rollout that changed")
	cancel()
	pluginEnded(t, watchEnded, "the watch")
	assert.Equal(t, []string{changedB}, pluginPrinted(watched.String()))
}

// The completion of a name asks the API server for the Rollouts, Experiments
// or AnalysisRuns of the namespace and offers those whose name begins with
// what was typed. When the list is refused it offers nothing and says so.
func TestPluginNameCompletion(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	// What is in another namespace is not offered.
	elsewhere := s.SecondNamespace()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("guestbook", "") + pluginRollout("guestbook-canary", "") + pluginRollout("other", "") +
		pluginExperiment("guestbook-experiment") + pluginExperiment("other-experiment") +
		pluginAnalysisRun("guestbook-run") + pluginAnalysisRun("other-run") +
		pluginInNamespace(pluginRollout("guestbook-elsewhere", ""), "guestbook-elsewhere", elsewhere) +
		pluginInNamespace(pluginExperiment("guestbook-elsewhere"), "guestbook-elsewhere", elsewhere) +
		pluginInNamespace(pluginAnalysisRun("guestbook-elsewhere"), "guestbook-elsewhere", elsewhere))
	clients, writes := s.RecordingClients()
	o, _, _ := pluginCommands{s: s, clients: clients}.options()
	// cobra gives a completion function the command with the context of the run.
	cmd := &cobra.Command{}
	cmd.SetContext(s.Context)

	for _, row := range []struct {
		typed string
		want  []string
	}{
		{"", []string{"guestbook", "guestbook-canary", "other"}},
		{"guest", []string{"guestbook", "guestbook-canary"}},
		{"guestbook-", []string{"guestbook-canary"}},
		{"canary", nil},
		{"seagull", nil},
	} {
		names, directive := completionutil.RolloutNameCompletionFunc(o)(cmd, []string{}, row.typed)
		assert.Equal(t, row.want, names, "Rollouts that begin with %q", row.typed)
		assert.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	}
	names, directive := completionutil.ExperimentNameCompletionFunc(o)(cmd, []string{}, "guest")
	assert.Equal(t, []string{"guestbook-experiment"}, names)
	assert.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	names, directive = completionutil.AnalysisRunNameCompletionFunc(o)(cmd, []string{}, "guest")
	assert.Equal(t, []string{"guestbook-run"}, names)
	assert.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	assert.Empty(t, writes.Take(), "a completion wrote something")

	// A user that may not list.
	refused, _ := s.RecordingClientsAs("plugin-nobody")
	o, _, _ = pluginCommands{s: s, clients: refused}.options()
	for what, complete := range map[string]func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective){
		"Rollouts":     completionutil.RolloutNameCompletionFunc(o),
		"Experiments":  completionutil.ExperimentNameCompletionFunc(o),
		"AnalysisRuns": completionutil.AnalysisRunNameCompletionFunc(o),
	} {
		names, directive = complete(cmd, []string{}, "guest")
		assert.Equal(t, []string{}, names, what)
		assert.Equal(t, cobra.ShellCompDirectiveError, directive, what)
	}
}
