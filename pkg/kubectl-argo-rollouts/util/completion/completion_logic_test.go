package completion

// Which names the shell is offered for what was typed. The completion
// function is given the list of names as a function of the test; there is no
// client and no cluster.

import (
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info/testdata"
)

func TestNamesThatCompleteWhatWasTyped(t *testing.T) {
	// The names of the old tests: the Rollouts of info/testdata/canary, the
	// Experiment of experiment-analysis and the AnalysisRun of experiment-step,
	// each in the order of its list.
	var canaryRollouts, experiments, analysisRuns []string
	for _, ro := range testdata.NewCanaryRollout().Rollouts {
		canaryRollouts = append(canaryRollouts, ro.Name)
	}
	for _, exp := range testdata.NewExperimentAnalysisRollout().Experiments {
		experiments = append(experiments, exp.Name)
	}
	for _, run := range testdata.NewExperimentAnalysisJobRollout().AnalysisRuns {
		analysisRuns = append(analysisRuns, run.Name)
	}
	allSix := []string{"canary-demo", "canary-demo-workloadRef", "canary-demo-workloadRef-deploy", "canary-demo-pingpong", "canary-demo-weights", "canary-demo-weights-na"}
	assert.Equal(t, allSix, canaryRollouts, "the Rollouts of testdata, in the order of their files")

	const (
		noFiles = cobra.ShellCompDirectiveNoFileComp
		failed  = cobra.ShellCompDirectiveError
	)
	for _, row := range []struct {
		name string
		// The arguments the command line has already, and what is typed of
		// the next one.
		args       []string
		toComplete string
		// What the list of names returns.
		names   []string
		listErr error
		// What the shell is given: nil and an empty list are not the same to
		// this table, though they are to a shell.
		completions []string
		directive   cobra.ShellCompDirective
		listed      bool
	}{
		// TestRolloutNameCompletionFuncNoArgs.
		{name: "nothing typed: every Rollout", names: canaryRollouts, toComplete: "", completions: allSix, directive: noFiles, listed: true},
		{name: "the beginning of all six", names: canaryRollouts, toComplete: "cana", completions: allSix, directive: noFiles, listed: true},
		{name: "the whole name of one, which the others begin with", names: canaryRollouts, toComplete: "canary-demo", completions: allSix, directive: noFiles, listed: true},
		{name: "the beginning of one", names: canaryRollouts, toComplete: "canary-demo-p", completions: []string{"canary-demo-pingpong"}, directive: noFiles, listed: true},
		{name: "the beginning of none", names: canaryRollouts, toComplete: "seagull", completions: nil, directive: noFiles, listed: true},
		// TestExperimentNameCompletionFuncNoArgs.
		{name: "an Experiment, nothing typed", names: experiments, toComplete: "", completions: []string{"rollout-experiment-analysis-6f646bf7b7-1-vcv27"}, directive: noFiles, listed: true},
		{name: "an Experiment, its beginning", names: experiments, toComplete: "roll", completions: []string{"rollout-experiment-analysis-6f646bf7b7-1-vcv27"}, directive: noFiles, listed: true},
		{name: "an Experiment, another beginning", names: experiments, toComplete: "seagull", completions: nil, directive: noFiles, listed: true},
		// TestAnalysisRunNameCompletionFuncNoArgs.
		{name: "an AnalysisRun, nothing typed", names: analysisRuns, toComplete: "", completions: []string{"canary-demo-645d5dbc4c-2-0-stress-test"}, directive: noFiles, listed: true},
		{name: "an AnalysisRun, its beginning", names: analysisRuns, toComplete: "canary", completions: []string{"canary-demo-645d5dbc4c-2-0-stress-test"}, directive: noFiles, listed: true},
		{name: "an AnalysisRun, another beginning", names: analysisRuns, toComplete: "seagull", completions: nil, directive: noFiles, listed: true},

		// The three ...OneArg tests, which stay: the names are not even listed.
		{name: "there is an argument already: nothing is offered and nothing is listed", args: []string{"canary"}, names: canaryRollouts, toComplete: "", completions: nil, directive: noFiles, listed: false},
		{name: "there are two arguments already", args: []string{"canary-demo", "x"}, names: canaryRollouts, toComplete: "cana", completions: nil, directive: noFiles, listed: false},

		// What the old tests did not have.
		{name: "the completions keep the order of the list", names: []string{"web-b", "api", "web-a"}, toComplete: "web", completions: []string{"web-b", "web-a"}, directive: noFiles, listed: true},
		{name: "a name is no completion of something longer than itself", names: canaryRollouts, toComplete: "canary-demo-pingpong-2", completions: nil, directive: noFiles, listed: true},
		{name: "what was typed is in the middle of a name", names: canaryRollouts, toComplete: "demo", completions: nil, directive: noFiles, listed: true},
		{name: "upper and lower case differ", names: canaryRollouts, toComplete: "Canary-demo-p", completions: nil, directive: noFiles, listed: true},
		{name: "no names", names: nil, toComplete: "", completions: nil, directive: noFiles, listed: true},
		{
			name:    "the names cannot be listed: an empty list, and the shell is told of an error",
			listErr: errors.New("rollouts.argoproj.io is forbidden"), toComplete: "cana",
			completions: []string{}, directive: failed, listed: true,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			type contextKey struct{}
			ctx := context.WithValue(context.Background(), contextKey{}, row.name)
			cmd := &cobra.Command{}
			cmd.SetContext(ctx)
			listed := false
			complete := firstArgCompletionFunc(func(listCtx context.Context) ([]string, error) {
				listed = true
				assert.Equal(t, ctx, listCtx, "the names are listed with the context of the command")
				return row.names, row.listErr
			})

			completions, directive := complete(cmd, row.args, row.toComplete)

			assert.Equal(t, row.completions, completions)
			assert.Equal(t, row.directive, directive)
			assert.Equal(t, row.listed, listed)
		})
	}
}
