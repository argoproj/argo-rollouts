package terminate

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	types "k8s.io/apimachinery/pkg/types"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	completionutil "github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/util/completion"
)

const (
	terminatePatch = `{"spec":{"terminate":true}}`

	// What is printed for an AnalysisRun and for an Experiment that was terminated; %s is its name.
	analysisRunTerminated = "analysisRun '%s' terminated\n"
	experimentTerminated  = "experiment '%s' retried\n"
)

const (
	terminateExample = `
	# Terminate an AnalysisRun
	%[1]s terminate analysisrun guestbook-877894d5b-4-success-rate.1

	# Terminate a failed experiment
	%[1]s terminate experiment my-experiment`

	terminateAnalysisRunExample = `
	# Terminate an AnalysisRun
	%[1]s terminate analysisrun guestbook-877894d5b-4-success-rate.1`

	terminateExperimentExample = `
	# Terminate an experiment
	%[1]s terminate experiment my-experiment`
)

// NewCmdTerminate returns a new instance of an `argo rollouts terminate` command
func NewCmdTerminate(o *options.ArgoRolloutsOptions) *cobra.Command {
	var cmd = &cobra.Command{
		Use:          "terminate <analysisrun|experiment> RESOURCE_NAME",
		Short:        "Terminate an AnalysisRun or Experiment",
		Long:         "This command consists of multiple subcommands which can be used to terminate an AnalysisRun or Experiment that is in progress.",
		Example:      o.Example(terminateExample),
		SilenceUsage: true,
		RunE: func(c *cobra.Command, args []string) error {
			return o.UsageErr(c)
		},
	}
	cmd.AddCommand(NewCmdTerminateAnalysisRun(o))
	cmd.AddCommand(NewCmdTerminateExperiment(o))
	return cmd
}

// NewCmdTerminateAnalysisRun returns a new instance of an `argo rollouts terminate analysisRun` command
func NewCmdTerminateAnalysisRun(o *options.ArgoRolloutsOptions) *cobra.Command {
	var cmd = &cobra.Command{
		Use:          "analysisrun ANALYSISRUN_NAME",
		Aliases:      []string{"ar", "analysisruns"},
		Short:        "Terminate an AnalysisRun",
		Long:         "This command terminates an AnalysisRun.",
		Example:      o.Example(terminateAnalysisRunExample),
		SilenceUsage: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return o.UsageErr(c)
			}
			ns := o.Namespace()
			analysisRunIf := o.RolloutsClientset().ArgoprojV1alpha1().AnalysisRuns(ns)
			return terminateEach(o.Out, analysisRunTerminated, args, func(name string) (string, error) {
				ro, err := analysisRunIf.Patch(context.TODO(), name, types.MergePatchType, []byte(terminatePatch), metav1.PatchOptions{})
				if err != nil {
					return "", err
				}
				return ro.Name, nil
			})
		},
		ValidArgsFunction: completionutil.AnalysisRunNameCompletionFunc(o),
	}
	return cmd
}

// NewCmdTerminateExperiment returns a new instance of an `argo rollouts terminate experiment` command
func NewCmdTerminateExperiment(o *options.ArgoRolloutsOptions) *cobra.Command {
	var cmd = &cobra.Command{
		Use:          "experiment EXPERIMENT_NAME",
		Aliases:      []string{"exp", "experiments"},
		Short:        "Terminate an experiment",
		Long:         "This command terminates an Experiment.",
		Example:      o.Example(terminateExperimentExample),
		SilenceUsage: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return o.UsageErr(c)
			}
			ns := o.Namespace()
			experimentIf := o.RolloutsClientset().ArgoprojV1alpha1().Experiments(ns)
			return terminateEach(o.Out, experimentTerminated, args, func(name string) (string, error) {
				ro, err := experimentIf.Patch(context.TODO(), name, types.MergePatchType, []byte(terminatePatch), metav1.PatchOptions{})
				if err != nil {
					return "", err
				}
				return ro.Name, nil
			})
		},
		ValidArgsFunction: completionutil.ExperimentNameCompletionFunc(o),
	}
	return cmd
}

// terminateEach terminates the objects of the names in turn: it calls terminate for each, which
// returns the name of the object as it was written, and writes the message for it to out. It stops
// at the first name for which terminate fails and returns that error.
func terminateEach(out io.Writer, message string, names []string, terminate func(name string) (string, error)) error {
	for _, name := range names {
		terminated, err := terminate(name)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, message, terminated)
	}
	return nil
}
