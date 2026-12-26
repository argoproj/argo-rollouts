package lint

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	options "github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/fake"
)

func TestLintValidRollout(t *testing.T) {
	tf, o := options.NewFakeArgoRolloutsOptions()
	defer tf.Cleanup()

	cmd := NewCmdLint(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE

	tests := []string{
		"testdata/valid.yml",
		"testdata/valid.json",
		"testdata/valid-workload-ref.yaml",
		"testdata/valid-with-another-empty-object.yml",
		"testdata/valid-istio-v1alpha3.yml",
		"testdata/valid-istio-v1beta1.yml",
		"testdata/valid-blue-green.yml",
		"testdata/valid-ingress-smi.yml",
		"testdata/valid-ingress-smi-multi.yml",
		"testdata/valid-alb-canary.yml",
		"testdata/valid-nginx-canary.yml",
		"testdata/valid-nginx-basic-canary.yml",
		"testdata/valid-istio-v1beta1-mulitiple-virtualsvcs.yml",
		"testdata/valid-nginx-smi-with-vsvc.yaml",
		"testdata/valid-analysis-experiment.yml",
	}

	for _, filename := range tests {
		t.Run(filename, func(t *testing.T) {
			cmd.SetArgs([]string{"-f", filename})
			err := cmd.Execute()
			assert.NoError(t, err)

			stdout := o.Out.(*bytes.Buffer).String()
			assert.Empty(t, stdout)
		})
	}
}

func TestLintInvalidRollout(t *testing.T) {
	var runCmd func(string, string)

	tests := []struct {
		filename string
		errmsg   string
	}{
		{
			"testdata/invalid.yml",
			"Error: spec.strategy.maxSurge: Invalid value: 0: MaxSurge and MaxUnavailable both can not be zero\n",
		},
		{
			"testdata/invalid-empty-rollout-vsvc.yml",
			"Error: spec.selector: Required value: Rollout has missing field '.spec.selector'\n",
		},
		{
			"testdata/invalid.json",
			"Error: spec.strategy.maxSurge: Invalid value: 0: MaxSurge and MaxUnavailable both can not be zero\n",
		},
		{
			"testdata/invalid-multiple-docs.yml",
			"Error: spec.strategy.maxSurge: Invalid value: 0: MaxSurge and MaxUnavailable both can not be zero\n",
		},
		{
			"testdata/invalid-unknown-field.yml",
			"Error: error unmarshaling JSON: while decoding JSON: json: unknown field \"unknown-strategy\"\n",
		},
		{
			"testdata/invalid-service-labels.yml",
			"Error: spec.strategy.canary.canaryService: Invalid value: \"istio-host-split-canary\": Service \"istio-host-split-canary\" has label that doesn't match \"app\" in rollout\n",
		},
		{
			"testdata/invalid-ping-pong.yml",
			"Error: spec.strategy.canary.pingPong.pingService: Invalid value: \"ping-service\": Service \"ping-service\" has label that doesn't match \"app\" in rollout\n",
		},
		{
			"testdata/invalid-ingress-smi-multi.yml",
			"Error: spec.strategy.canary.canaryService: Invalid value: \"rollout-smi-experiment-canary\": Service \"rollout-smi-experiment-canary\" has label that doesn't match \"app\" in rollout\n",
		},
		{
			filename: "testdata/invalid-nginx-canary.yml",
			errmsg:   "Error: spec.strategy.steps[1].experiment.templates[0].weight: Invalid value: 20: Experiment template weight is only available for TrafficRouting with SMI, ALB, Istio and Plugins at this time\n",
		},
		{
			"testdata/invalid-analysistemplate.yml",
			"Error: AnalysisTemplate \"success-rate\": error unmarshaling JSON: while decoding JSON: json: unknown field \"sucessCondition\"\n",
		},
		{
			"testdata/invalid-clusteranalysistemplate.yml",
			"Error: ClusterAnalysisTemplate \"success-rate\": error unmarshaling JSON: while decoding JSON: json: unknown field \"metric\"\n",
		},
		{
			"testdata/invalid-analysisrun.yml",
			"Error: AnalysisRun \"success-rate-\": error unmarshaling JSON: while decoding JSON: json: unknown field \"failurelimits\"\n",
		},
		{
			"testdata/invalid-experiment.yml",
			"Error: Experiment \"baseline-vs-canary\": error unmarshaling JSON: while decoding JSON: json: unknown field \"replica\"\n",
		},
	}

	runCmd = func(filename string, errmsg string) {
		t.Run(filename, func(t *testing.T) {
			tf, o := options.NewFakeArgoRolloutsOptions()
			defer tf.Cleanup()

			cmd := NewCmdLint(o)
			cmd.PersistentPreRunE = o.PersistentPreRunE
			cmd.SetArgs([]string{"-f", filename})
			err := cmd.Execute()
			assert.Error(t, err)

			stdout := o.Out.(*bytes.Buffer).String()
			stderr := o.ErrOut.(*bytes.Buffer).String()
			assert.Empty(t, stdout)
			assert.Equal(t, errmsg, stderr)
		})
	}

	for _, t := range tests {
		runCmd(t.filename, t.errmsg)
	}
}

func TestLintRolloutWithEphemeralMetadataOverrideWarning(t *testing.T) {
	tf, o := options.NewFakeArgoRolloutsOptions()
	defer tf.Cleanup()

	cmd := NewCmdLint(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{"-f", "testdata/warning-ephemeral-metadata-override.yml"})
	err := cmd.Execute()
	assert.NoError(t, err)

	stdout := o.Out.(*bytes.Buffer).String()
	stderr := o.ErrOut.(*bytes.Buffer).String()
	assert.Empty(t, stdout)
	assert.Equal(t,
		"Warning: Rollout \"warning-rollout\" defines label \"role\" in both spec.template.metadata.labels and spec.strategy.canary.canaryMetadata.labels. Overriding pod template metadata with ephemeral metadata is deprecated and will be prohibited in a future version of Argo Rollouts. Define it in only one place.\n"+
			"Warning: Rollout \"warning-rollout\" defines label \"role\" in both spec.template.metadata.labels and spec.strategy.canary.stableMetadata.labels. Overriding pod template metadata with ephemeral metadata is deprecated and will be prohibited in a future version of Argo Rollouts. Define it in only one place.\n",
		stderr)
}
