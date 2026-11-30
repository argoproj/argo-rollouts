package status

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/signals"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	completionutil "github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/util/completion"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/viewcontroller"
)

const (
	statusLong = `Watch rollout until it finishes or the timeout is exceeded. Returns success if
the rollout is healthy upon completion and an error otherwise.`
	statusExample = `
	# Watch the rollout until it succeeds
	%[1]s status guestbook

	# Show the rollout status
    %[1]s status guestbook --watch=false

	# Watch the rollout until it succeeds, fail if it takes more than 60 seconds
	%[1]s status --timeout 60s guestbook
	`
)

type StatusOptions struct {
	Watch   bool
	Timeout time.Duration

	options.ArgoRolloutsOptions
}

// NewCmdStatus returns a new instance of a `rollouts status` command
func NewCmdStatus(o *options.ArgoRolloutsOptions) *cobra.Command {
	statusOptions := StatusOptions{
		ArgoRolloutsOptions: *o,
	}

	var cmd = &cobra.Command{
		Use:          "status ROLLOUT_NAME",
		Short:        "Show the status of a rollout",
		Long:         statusLong,
		Example:      o.Example(statusExample),
		SilenceUsage: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) != 1 {
				return o.UsageErr(c)
			}
			name := args[0]
			controller := viewcontroller.NewRolloutViewController(o.Namespace(), name, statusOptions.KubeClientset(), statusOptions.RolloutsClientset())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			signals.SetupSignalHandler(cancel)
			controller.Start(ctx)

			ri, err := controller.GetRolloutInfo()
			if err != nil {
				return err
			}

			if !statusOptions.Watch {
				fmt.Fprint(o.Out, statusLine(ri))
			} else {
				ri, err = statusOptions.watchUntilDone(ctx, controller)
				if err != nil {
					return err
				}
			}

			return statusError(ri, statusOptions.Watch)
		},
		ValidArgsFunction: completionutil.RolloutNameCompletionFunc(o),
	}
	cmd.Flags().BoolVarP(&statusOptions.Watch, "watch", "w", true, "Watch the status of the rollout until it's done")
	cmd.Flags().DurationVarP(&statusOptions.Timeout, "timeout", "t", time.Duration(0), "The length of time to watch before giving up. Non-zero values should contain a corresponding time unit (e.g. 1s, 2m, 3h). Zero means wait forever")
	return cmd
}

// rolloutView is what the watch of the command needs of the view controller of a rollout.
type rolloutView interface {
	RegisterCallback(callback viewcontroller.RolloutInfoCallback)
	Run(ctx context.Context) error
	GetRolloutInfo() (*rollout.RolloutInfo, error)
}

// watchUntilDone has the view hand every change of the rollout to the watch, waits until the watch
// has ended, and returns the rollout as the view has it then. The channel between the view and the
// watch is never closed: the view can still report a change after the watch has ended.
func (o *StatusOptions) watchUntilDone(ctx context.Context, view rolloutView) (*rollout.RolloutInfo, error) {
	rolloutUpdates := make(chan *rollout.RolloutInfo)
	view.RegisterCallback(func(roInfo *rollout.RolloutInfo) {
		rolloutUpdates <- roInfo
	})
	go view.Run(ctx)
	o.WatchStatus(ctx.Done(), rolloutUpdates)

	// the final rollout info after timeout or reach Healthy or Degraded status
	return view.GetRolloutInfo()
}

// statusLine is what the command prints for a rollout that it does not watch: the status, and
// for a status other than Healthy and Degraded the message after it. The line ends with a newline.
func statusLine(ri *rollout.RolloutInfo) string {
	if ri.Status == "Healthy" || ri.Status == "Degraded" {
		return fmt.Sprintln(ri.Status)
	}
	return fmt.Sprintf("%s - %s\n", ri.Status, ri.Message)
}

// statusError is the error the command ends with for the rollout as it was last read: none for a
// Healthy rollout, one for a Degraded rollout, and for any other status one only when the rollout
// was watched, because the watch then ended before the rollout was done.
func statusError(ri *rollout.RolloutInfo, watched bool) error {
	if ri.Status == "Degraded" {
		return fmt.Errorf("The rollout is in a degraded state with message: %s", ri.Message)
	} else if ri.Status != "Healthy" && watched {
		return fmt.Errorf("Rollout status watch exceeded timeout")
	}

	return nil
}

func (o *StatusOptions) WatchStatus(stopCh <-chan struct{}, rolloutUpdates <-chan *rollout.RolloutInfo) string {
	timeout := make(chan bool)
	var roInfo *rollout.RolloutInfo
	var prevMessage string

	if o.Timeout != 0 {
		go func() {
			time.Sleep(o.Timeout)
			timeout <- true
		}()
	}

	printStatus := func(roInfo rollout.RolloutInfo) {
		message := roInfo.Status
		if roInfo.Message != "" {
			message = fmt.Sprintf("%s - %s", roInfo.Status, roInfo.Message)
		}
		if message != prevMessage {
			fmt.Fprintln(o.Out, message)
			prevMessage = message
		}
	}

	for {
		select {
		case roInfo = <-rolloutUpdates:
			if roInfo != nil {
				printStatus(*roInfo)
				if roInfo.Status == "Healthy" || roInfo.Status == "Degraded" {
					return roInfo.Status
				}
			}
		case <-stopCh:
			return ""
		case <-timeout:
			return ""
		}
	}
}
