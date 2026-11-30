package set

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestSetCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdSet(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:")
	assert.Contains(t, stderr, "set COMMAND")
}

func TestSetImageCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdSetImage(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	for _, args := range [][]string{
		{},
		{"guestbook"},
		{"guestbook", "forgot-equals-sign"},
		{"guestbook", "too=many=equals=signs"},
	} {
		cmd.SetArgs(args)
		err := cmd.Execute()
		assert.Error(t, err)
		stdout := o.Out.(*bytes.Buffer).String()
		stderr := o.ErrOut.(*bytes.Buffer).String()
		assert.Empty(t, stdout)
		assert.Contains(t, stderr, "Usage:")
		assert.Contains(t, stderr, "image ROLLOUT")
		o.Out.(*bytes.Buffer).Reset()
		o.ErrOut.(*bytes.Buffer).Reset()
	}
}
