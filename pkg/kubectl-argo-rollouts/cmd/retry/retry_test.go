package retry

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestRetryCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdRetry(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  retry <rollout|experiment> RESOURCE")
}

func TestRetryRolloutCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdRetryRollout(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  rollout ROLLOUT")
	assert.Contains(t, stderr, "Aliases:\n  rollout, ro, rollouts")
}

func TestRetryExperimentCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdRetryExperiment(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  experiment EXPERIMENT")
	assert.Contains(t, stderr, "Aliases:\n  experiment, exp, experiments")
}
