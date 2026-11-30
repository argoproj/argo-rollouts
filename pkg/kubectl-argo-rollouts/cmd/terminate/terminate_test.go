package terminate

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestTerminateCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdTerminate(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  terminate <analysisrun|experiment> RESOURCE")
}

func TestTerminateAnalysisCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdTerminateAnalysisRun(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	assert.Error(t, err)
	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "Usage:\n  analysisrun ANALYSISRUN")
	assert.Contains(t, stderr, "Aliases:\n  analysisrun, ar, analysisruns")
}

func TestTerminateExperimentCmdUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdTerminateExperiment(o)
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
