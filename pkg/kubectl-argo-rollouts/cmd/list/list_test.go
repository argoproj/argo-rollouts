package list

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestListCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdList(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  list <rollout|experiment> [flags]\n  list [command]")
}

func TestListRolloutsCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdListRollouts(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{"-h"})
	usage := cmd.UsageString()
	assert.Contains(t, usage, "Usage:\n  rollouts [flags]")
	assert.Contains(t, usage, "Aliases:\n  rollouts, ro, rollout")
}

func TestListExperimentsCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdListExperiments(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	usage := cmd.UsageString()
	assert.Contains(t, usage, "Usage:\n  experiments [flags]")
	assert.Contains(t, usage, "Aliases:\n  experiments, exp, experiment")
}
