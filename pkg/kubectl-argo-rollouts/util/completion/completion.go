package completion

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

// RolloutNameCompletionFunc Returns a completion function that completes as a first argument
// the Rollouts names that match the toComplete prefix.
func RolloutNameCompletionFunc(o *options.ArgoRolloutsOptions) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return firstArgCompletionFunc(func(ctx context.Context) ([]string, error) {
		// list Rollouts names
		opts := metav1.ListOptions{}
		rolloutIf := o.RolloutsClientset().ArgoprojV1alpha1().Rollouts(o.Namespace())
		rolloutList, err := rolloutIf.List(ctx, opts)
		if err != nil {
			return nil, err
		}

		var rolloutNames []string
		for _, ro := range rolloutList.Items {
			rolloutNames = append(rolloutNames, ro.Name)
		}
		return rolloutNames, nil
	})
}

// ExperimentNameCompletionFunc Returns a completion function that completes as a first argument
// the Experiments names that match the toComplete prefix.
func ExperimentNameCompletionFunc(o *options.ArgoRolloutsOptions) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return firstArgCompletionFunc(func(ctx context.Context) ([]string, error) {
		// list Experiments names
		opts := metav1.ListOptions{}
		expIf := o.RolloutsClientset().ArgoprojV1alpha1().Experiments(o.Namespace())
		expList, err := expIf.List(ctx, opts)
		if err != nil {
			return nil, err
		}

		var expNames []string
		for _, exp := range expList.Items {
			expNames = append(expNames, exp.Name)
		}
		return expNames, nil
	})
}

// AnalysisRunNameCompletionFunc Returns a completion function that completes as a first argument
// the AnalysisRuns names that match the toComplete prefix.
func AnalysisRunNameCompletionFunc(o *options.ArgoRolloutsOptions) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return firstArgCompletionFunc(func(ctx context.Context) ([]string, error) {
		// list AnalysisRuns names
		opts := metav1.ListOptions{}
		arIf := o.RolloutsClientset().ArgoprojV1alpha1().AnalysisRuns(o.Namespace())
		arList, err := arIf.List(ctx, opts)
		if err != nil {
			return nil, err
		}

		var arNames []string
		for _, ar := range arList.Items {
			arNames = append(arNames, ar.Name)
		}
		return arNames, nil
	})
}

// firstArgCompletionFunc returns a completion function that completes, as a first argument and as
// nothing else, the names that listNames returns and that begin with what was typed so far.
// listNames is not called once there is an argument. When it fails nothing is offered and the
// shell is told of an error.
func firstArgCompletionFunc(listNames func(ctx context.Context) ([]string, error)) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(c *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) != 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx := c.Context()
		names, err := listNames(ctx)
		if err != nil {
			return []string{}, cobra.ShellCompDirectiveError
		}

		var matching []string
		for _, name := range names {
			if strings.HasPrefix(name, toComplete) {
				matching = append(matching, name)
			}
		}

		return matching, cobra.ShellCompDirectiveNoFileComp
	}
}
