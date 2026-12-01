package wavefront

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// answerSecretReads makes every read of a Secret by the package, until the
// test ends, a call of read with the namespace and the name that are asked
// for. The tests that use it pass nil for the clientset: the read of a
// Secret is the only use the package makes of it.
func answerSecretReads(t *testing.T, read func(namespace, name string) (*corev1.Secret, error)) {
	t.Helper()
	before := getSecret
	getSecret = func(_ kubernetes.Interface, namespace, name string) (*corev1.Secret, error) {
		return read(namespace, name)
	}
	t.Cleanup(func() { getSecret = before })
}

// TestWhichSecretHasTheTokens: NewWavefrontAPI reads one Secret, always the
// same: wavefront-api-tokens in the controller's namespace (POD_NAMESPACE).
// The token is the value of the key that is the metric's address, and the
// client asks https://<address>/api/v2/.
func TestWhichSecretHasTheTokens(t *testing.T) {
	const controllerNamespace = "the-controllers-namespace"
	tokens := map[string][]byte{"one.wavefront.example": []byte("token-one"), "two.wavefront.example": []byte("token-two")}
	tests := []struct {
		name    string
		address string
		secrets map[string]map[string][]byte
		token   string
		baseURL string
		err     string
	}{
		{
			name:    "the token of the address",
			address: "two.wavefront.example",
			secrets: map[string]map[string][]byte{controllerNamespace + "/wavefront-api-tokens": tokens},
			token:   "token-two",
			baseURL: "https://two.wavefront.example/api/v2/",
		},
		{
			name:    "an address without a token",
			address: "three.wavefront.example",
			secrets: map[string]map[string][]byte{controllerNamespace + "/wavefront-api-tokens": tokens},
			err:     "API token not found",
		},
		{
			name:    "no Secret of tokens",
			address: "one.wavefront.example",
			secrets: map[string]map[string][]byte{controllerNamespace + "/wavefront": tokens},
			err:     `secrets "wavefront-api-tokens" not found`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("POD_NAMESPACE", controllerNamespace)
			reads := []string{}
			answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
				reads = append(reads, namespace+"/"+name)
				if data, ok := test.secrets[namespace+"/"+name]; ok {
					return &corev1.Secret{Data: data}, nil
				}
				return nil, k8serrors.NewNotFound(corev1.Resource("secrets"), name)
			})
			metric := v1alpha1.Metric{Provider: v1alpha1.MetricProvider{Wavefront: &v1alpha1.WavefrontMetric{Address: test.address}}}

			api, err := NewWavefrontAPI(metric, nil)

			assert.Equal(t, []string{controllerNamespace + "/wavefront-api-tokens"}, reads)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				assert.Nil(t, api)
				return
			}
			if assert.NoError(t, err) {
				client := api.(*WavefrontClient).Client
				assert.Equal(t, test.address, client.Config.Address)
				assert.Equal(t, test.token, client.Config.Token)
				assert.Equal(t, test.baseURL, client.BaseURL.String())
			}
		})
	}
}

// TestTheReadErrorIsReturned: the error of the read is what NewWavefrontAPI
// returns, as it is.
func TestTheReadErrorIsReturned(t *testing.T) {
	refused := errors.New("secrets is forbidden")
	answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
		return nil, refused
	})
	api, err := NewWavefrontAPI(v1alpha1.Metric{Provider: v1alpha1.MetricProvider{Wavefront: &v1alpha1.WavefrontMetric{Address: "one.wavefront.example"}}}, nil)
	assert.Same(t, refused, err)
	assert.Nil(t, api)
}
