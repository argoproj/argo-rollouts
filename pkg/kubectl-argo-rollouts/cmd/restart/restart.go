package restart

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/typed/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	completionutil "github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/util/completion"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

const (
	restartExample = `
	# Restart the pods of a rollout in now
	%[1]s restart ROLLOUT_NAME

	# Restart the pods of a rollout in ten seconds
	%[1]s restart ROLLOUT_NAME --in 10s`

	restartPatch = `{
	"spec": {
		"restartAt": "%s"
	}
}`
)

func NewCmdRestart(o *options.ArgoRolloutsOptions) *cobra.Command {
	var (
		in string
	)
	var cmd = &cobra.Command{
		Use:          "restart ROLLOUT",
		Short:        "Restart the pods of a rollout",
		Example:      o.Example(restartExample),
		SilenceUsage: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) != 1 {
				return o.UsageErr(c)
			}
			restartAt, delay, err := restartTime(o.Now().Time, in)
			if err != nil {
				panic(err)
			}
			name := args[0]
			rolloutIf := o.RolloutsClientset().ArgoprojV1alpha1().Rollouts(o.Namespace())
			ro, err := RestartRollout(rolloutIf, name, &restartAt)
			if err != nil {
				return err
			}
			fmt.Fprintf(o.Out, "rollout '%s' restarts in %s\n", ro.Name, delay)
			return nil
		},
		ValidArgsFunction: completionutil.RolloutNameCompletionFunc(o),
	}
	cmd.Flags().StringVarP(&in, "in", "i", "", "Amount of time before a restart. (e.g. 30s, 5m, 1h)")
	return cmd
}

// restartTime says when a restart asked for at the time now is due: now, or as much later as the
// value of --in says. The time is in UTC. The second result is how the command words the delay,
// "0s" when none was asked for. A value that is no duration is an error.
func restartTime(now time.Time, in string) (time.Time, string, error) {
	restartAt := now.UTC()
	if in != "" {
		duration, err := v1alpha1.DurationString(in).Duration()
		if err != nil {
			return time.Time{}, "", err
		}
		restartAt = restartAt.Add(duration)
	} else {
		in = "0s"
	}
	return restartAt, in, nil
}

// RestartRollout restarts a rollout
func RestartRollout(rolloutIf clientset.RolloutInterface, name string, restartAt *time.Time) (*v1alpha1.Rollout, error) {
	ctx := context.TODO()
	return rolloutIf.Patch(ctx, name, types.MergePatchType, restartAtPatch(restartAt), metav1.PatchOptions{})
}

// restartAtPatch is the merge patch that sets the time at which a rollout restarts its pods: the
// time given, to the second, or the current time in UTC when none is given.
func restartAtPatch(restartAt *time.Time) []byte {
	if restartAt == nil {
		t := timeutil.Now().UTC()
		restartAt = &t
	}
	patch := fmt.Sprintf(restartPatch, restartAt.Format(time.RFC3339))
	return []byte(patch)
}
