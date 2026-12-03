package completion

import (
	"sort"
	"testing"

	"github.com/spf13/cobra"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestRolloutNameCompletionFuncOneArg(t *testing.T) {
	o := optionstest.New()
	cmd := &cobra.Command{
		Short:             "Fake cmd for unit-test",
		PersistentPreRunE: o.PersistentPreRunE,
	}
	compFunc := RolloutNameCompletionFunc(o)

	comps, directive := compFunc(cmd, []string{"canary"}, "")
	checkCompletion(t, comps, []string{}, directive, cobra.ShellCompDirectiveNoFileComp)
}

func TestExperimentNameCompletionFuncOneArg(t *testing.T) {
	o := optionstest.New()
	cmd := &cobra.Command{
		Short:             "Fake cmd for unit-test",
		PersistentPreRunE: o.PersistentPreRunE,
	}
	compFunc := ExperimentNameCompletionFunc(o)

	comps, directive := compFunc(cmd, []string{"canary"}, "")
	checkCompletion(t, comps, []string{}, directive, cobra.ShellCompDirectiveNoFileComp)
}

func TestAnalysisRunNameCompletionFuncOneArg(t *testing.T) {
	o := optionstest.New()
	cmd := &cobra.Command{
		Short:             "Fake cmd for unit-test",
		PersistentPreRunE: o.PersistentPreRunE,
	}
	compFunc := AnalysisRunNameCompletionFunc(o)

	comps, directive := compFunc(cmd, []string{"canary"}, "")
	checkCompletion(t, comps, []string{}, directive, cobra.ShellCompDirectiveNoFileComp)

}

func checkCompletion(t *testing.T, comps, expectedComps []string, directive, expectedDirective cobra.ShellCompDirective) {
	if e, d := expectedDirective, directive; e != d {
		t.Errorf("expected directive\n%v\nbut got\n%v", e, d)
	}

	sort.Strings(comps)
	sort.Strings(expectedComps)

	if len(expectedComps) != len(comps) {
		t.Fatalf("expected completions\n%v\nbut got\n%v", expectedComps, comps)
	}

	for i := range comps {
		if expectedComps[i] != comps[i] {
			t.Errorf("expected completions\n%v\nbut got\n%v", expectedComps, comps)
			break
		}
	}
}
