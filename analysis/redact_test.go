package analysis

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestRedactSecrets(t *testing.T) {
	secrets := []string{"s3cr3t", "", "other"}
	assert.Equal(t, `up{token="*****"} and *****`, redactSecrets(`up{token="s3cr3t"} and other`, secrets))
	assert.Equal(t, "nothing to hide", redactSecrets("nothing to hide", secrets))
	assert.Equal(t, "as it is", redactSecrets("as it is", nil))

	given := map[string]string{"query": `up{token="s3cr3t"}`, "s3cr3t": "plain"}
	assert.Equal(t, map[string]string{"query": `up{token="*****"}`, "s3cr3t": "plain"}, redactSecretsInMap(given, secrets))
	assert.Equal(t, `up{token="s3cr3t"}`, given["query"], "the map of the provider was changed")
	assert.Nil(t, redactSecretsInMap(nil, secrets))
	assert.Equal(t, given, redactSecretsInMap(given, nil))
}

// TestSecretNotInMetricMetadataOrValue: a provider is run with the values of
// Secrets filled in, and can hand them back in what it reports about the
// metric and in the value it measured. Neither is stored as it came. The
// metadata of the measurement is: providers read it back.
func TestSecretNotInMetricMetadataOrValue(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	const secretValue = "TOPSECRET-b1Zr8"
	f.addSecret(metav1.NamespaceDefault, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "token", Namespace: metav1.NamespaceDefault},
		Data:       map[string][]byte{"value": []byte(secretValue)},
	})
	c, _, _ := f.newController(noResyncPeriodFunc)
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{{
				Name:      "token",
				ValueFrom: &v1alpha1.ValueFrom{SecretKeyRef: &v1alpha1.SecretKeyRef{Name: "token", Key: "value"}},
			}},
			Metrics: []v1alpha1.Metric{{
				Name: "check",
				Provider: v1alpha1.MetricProvider{
					Prometheus: &v1alpha1.PrometheusMetric{Query: `up{token="{{args.token}}"}`},
				},
			}},
		},
	}
	measurement := newMeasurement(v1alpha1.AnalysisPhaseSuccessful)
	measurement.Value = "the token was " + secretValue
	measurement.Metadata = map[string]string{"resume-with": secretValue}
	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(measurement)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{"ResolvedPrometheusQuery": `up{token="` + secretValue + `"}`}, nil)

	newRun := c.reconcileAnalysisRun(run)

	require.Len(t, newRun.Status.MetricResults, 1)
	result := newRun.Status.MetricResults[0]
	assert.Equal(t, map[string]string{"ResolvedPrometheusQuery": `up{token="*****"}`}, result.Metadata)
	require.Len(t, result.Measurements, 1)
	assert.Equal(t, "the token was *****", result.Measurements[0].Value)
	assert.Equal(t, map[string]string{"resume-with": secretValue}, result.Measurements[0].Metadata)
}
