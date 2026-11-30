package restart

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestRestartCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdRestart(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:")
	assert.Contains(t, stderr, "restart ROLLOUT")
}

func TestRestartInvalidIn(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdRestart(o)
	o.AddKubectlFlags(cmd)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{"guestbook", "--in", "not-valid-time"})
	// What the code does. A value of --in that is no duration ends the command in a panic, where every
	// other bad argument of the plugin is answered with an error. The panic is named, because these
	// options have no client and a command that reaches for one panics too: a bare assert.Panics
	// would be met by a command that took the value and went on.
	assert.PanicsWithError(t, `time: invalid duration "not-valid-time"`, func() {
		cmd.Execute()
	})
}
