package datadog

import (
	"os"
	"testing"

	log "github.com/sirupsen/logrus"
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

// TestWhichSecretTheCredentialsComeFrom: which Secret the provider reads its
// credentials from, in which namespace, and when it reads none. The run's
// namespace is the one the controller passes in (the namespace of the
// AnalysisRun); the controller's own is POD_NAMESPACE. A Secret that is not
// among the row's secrets is not found.
func TestWhichSecretTheCredentialsComeFrom(t *testing.T) {
	const runNamespace, controllerNamespace = "the-runs-namespace", "the-controllers-namespace"
	keys := func(address string) *corev1.Secret {
		secret := &corev1.Secret{Data: map[string][]byte{DatadogApiKey: []byte("api-" + address), DatadogAppKey: []byte("app-" + address)}}
		if address != "" {
			secret.Data[DatadogAddress] = []byte(address)
		}
		return secret
	}
	secretRef := func(name string, namespaced bool) v1alpha1.Metric {
		return newMetric(name, namespaced)
	}
	allThree := map[string]string{"DD_API_KEY": "api-env", "DD_APP_KEY": "app-env", "DD_ADDRESS": "https://env.example"}
	const notFound = "failed to find the credentials for datadog metrics provider"
	// The default Secret is named here as text: the constant of the package is what is tested.

	tests := []struct {
		name    string
		metric  v1alpha1.Metric
		env     map[string]string
		secrets map[string]*corev1.Secret
		reads   []string
		config  datadogConfig
		err     string
	}{
		{
			name:    "a namespaced secretRef is read in the namespace of the run",
			metric:  secretRef("dd-creds", true),
			secrets: map[string]*corev1.Secret{runNamespace + "/dd-creds": keys("https://run.example")},
			reads:   []string{runNamespace + "/dd-creds"},
			config:  datadogConfig{Address: "https://run.example", ApiKey: "api-https://run.example", AppKey: "app-https://run.example"},
		},
		{
			name:    "a namespaced secretRef is not looked for in the controller's namespace",
			metric:  secretRef("dd-creds", true),
			secrets: map[string]*corev1.Secret{controllerNamespace + "/dd-creds": keys("https://controller.example")},
			reads:   []string{runNamespace + "/dd-creds"},
			err:     notFound,
		},
		{
			name:    "a secretRef that is not namespaced is read in the controller's namespace",
			metric:  secretRef("dd-creds", false),
			secrets: map[string]*corev1.Secret{runNamespace + "/dd-creds": keys("https://run.example"), controllerNamespace + "/dd-creds": keys("https://controller.example")},
			reads:   []string{controllerNamespace + "/dd-creds"},
			config:  datadogConfig{Address: "https://controller.example", ApiKey: "api-https://controller.example", AppKey: "app-https://controller.example"},
		},
		{
			name:    "a Secret without an address leaves the address empty, which is the default one",
			metric:  secretRef("dd-creds", false),
			secrets: map[string]*corev1.Secret{controllerNamespace + "/dd-creds": keys("")},
			reads:   []string{controllerNamespace + "/dd-creds"},
			config:  datadogConfig{ApiKey: "api-", AppKey: "app-"},
		},
		{
			name:    "a Secret with one of the two keys is not enough",
			metric:  secretRef("dd-creds", false),
			secrets: map[string]*corev1.Secret{controllerNamespace + "/dd-creds": {Data: map[string][]byte{DatadogApiKey: []byte("api")}}},
			reads:   []string{controllerNamespace + "/dd-creds"},
			err:     notFound,
		},
		{
			name:   "namespaced without a name is refused before anything is read",
			metric: secretRef("", true),
			reads:  []string{},
			err:    "secret name is required for namespaced credentials",
		},
		{
			name:    "without a secretRef and without the environment, the Secret datadog in the controller's namespace",
			metric:  secretRef("", false),
			secrets: map[string]*corev1.Secret{runNamespace + "/datadog": keys("https://run.example"), controllerNamespace + "/datadog": keys("https://controller.example")},
			reads:   []string{controllerNamespace + "/datadog"},
			config:  datadogConfig{Address: "https://controller.example", ApiKey: "api-https://controller.example", AppKey: "app-https://controller.example"},
		},
		{
			name:   "without a secretRef and without the environment, no Secret datadog is an error",
			metric: secretRef("", false),
			reads:  []string{controllerNamespace + "/datadog"},
			err:    notFound,
		},
		{
			name:    "without a secretRef, the environment comes first and no Secret is read",
			metric:  secretRef("", false),
			env:     allThree,
			secrets: map[string]*corev1.Secret{controllerNamespace + "/datadog": keys("https://controller.example")},
			reads:   []string{},
			config:  datadogConfig{Address: "https://env.example", ApiKey: "api-env", AppKey: "app-env"},
		},
		{
			name:   "an empty DD_ADDRESS in the environment is the default address",
			metric: secretRef("", false),
			env:    map[string]string{"DD_API_KEY": "api-env", "DD_APP_KEY": "app-env", "DD_ADDRESS": ""},
			reads:  []string{},
			config: datadogConfig{ApiKey: "api-env", AppKey: "app-env"},
		},
		{
			name:    "an empty key in the environment: the Secret datadog is read instead",
			metric:  secretRef("", false),
			env:     map[string]string{"DD_API_KEY": "api-env", "DD_APP_KEY": "", "DD_ADDRESS": "https://env.example"},
			secrets: map[string]*corev1.Secret{controllerNamespace + "/datadog": keys("https://controller.example")},
			reads:   []string{controllerNamespace + "/datadog"},
			config:  datadogConfig{Address: "https://controller.example", ApiKey: "api-https://controller.example", AppKey: "app-https://controller.example"},
		},
		{
			// What the code does. The two keys in the environment are not used without DD_ADDRESS
			// (survey B8): the Secret is read instead, as if the environment had none.
			name:    "the keys in the environment without DD_ADDRESS are not used",
			metric:  secretRef("", false),
			env:     map[string]string{"DD_API_KEY": "api-env", "DD_APP_KEY": "app-env"},
			secrets: map[string]*corev1.Secret{controllerNamespace + "/datadog": keys("https://controller.example")},
			reads:   []string{controllerNamespace + "/datadog"},
			config:  datadogConfig{Address: "https://controller.example", ApiKey: "api-https://controller.example", AppKey: "app-https://controller.example"},
		},
		{
			// What the code does. docs/analysis/datadog.md says that the environment, and then the
			// Secret datadog of the controller's namespace, are tried after a secretRef (survey B7).
			// With a secretRef name only that Secret is read.
			name:    "with a secretRef name, neither the environment nor the Secret datadog is tried",
			metric:  secretRef("dd-creds", false),
			env:     allThree,
			secrets: map[string]*corev1.Secret{controllerNamespace + "/dd-creds": {}, controllerNamespace + "/datadog": keys("https://controller.example")},
			reads:   []string{controllerNamespace + "/dd-creds"},
			err:     notFound,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("POD_NAMESPACE", controllerNamespace)
			for _, key := range []string{"DD_API_KEY", "DD_APP_KEY", "DD_ADDRESS"} {
				value, set := test.env[key]
				t.Setenv(key, value)
				if !set {
					os.Unsetenv(key)
				}
			}
			reads := []string{}
			answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
				reads = append(reads, namespace+"/"+name)
				if secret, ok := test.secrets[namespace+"/"+name]; ok {
					return secret, nil
				}
				return nil, k8serrors.NewNotFound(corev1.Resource("secrets"), name)
			})

			provider, err := NewDatadogProvider(*log.WithField("test", t.Name()), nil, runNamespace, test.metric)

			assert.Equal(t, test.reads, reads)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				assert.Nil(t, provider)
				return
			}
			if assert.NoError(t, err) {
				assert.Equal(t, test.config, provider.config)
			}
		})
	}
}

// TestSecretFinderWantsBothKeys: the finder of a Secret gives nothing, not
// even the address, when the Secret has only one of the two keys.
func TestSecretFinderWantsBothKeys(t *testing.T) {
	for name, data := range map[string]map[string][]byte{
		"only the api key": {DatadogApiKey: []byte("api"), DatadogAddress: []byte("https://dd.example")},
		"only the app key": {DatadogAppKey: []byte("app"), DatadogAddress: []byte("https://dd.example")},
	} {
		t.Run(name, func(t *testing.T) {
			answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
				return &corev1.Secret{Data: data}, nil
			})
			address, apiKey, appKey := NewSecretFinder(nil, "dd-creds", "ns").FindCredentials(*log.WithField("test", t.Name()))
			assert.Equal(t, []string{"", "", ""}, []string{address, apiKey, appKey})
		})
	}
}
