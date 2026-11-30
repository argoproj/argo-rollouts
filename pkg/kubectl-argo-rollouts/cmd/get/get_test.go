package get

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestGetUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdGet(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
}

func TestGetRolloutUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdGetRollout(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stderr := o.ErrOut.(*bytes.Buffer).String()
	expectedOut := "Aliases:\n  rollout, ro, rollouts"
	assert.Contains(t, stderr, expectedOut)
}

func TestGetExperimentUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdGetExperiment(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stderr := o.ErrOut.(*bytes.Buffer).String()
	expectedOut := "Aliases:\n  experiment, exp, experiments"
	assert.Contains(t, stderr, expectedOut)
}
