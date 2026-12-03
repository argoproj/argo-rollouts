package newrelic

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/newrelic/newrelic-client-go/v2/pkg/nrdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// TestWhichSecretTheProfileIs: NewNewRelicAPIClient reads one Secret, in
// the controller's namespace (POD_NAMESPACE): the one the metric's profile
// names, or newrelic. What it does with what it finds there.
func TestWhichSecretTheProfileIs(t *testing.T) {
	const controllerNamespace = "the-controllers-namespace"
	complete := map[string][]byte{"personal-api-key": []byte("NRAK-1"), "account-id": []byte("12345")}
	const incomplete = "account ID or personal API key not found"
	tests := []struct {
		name      string
		profile   string
		secrets   map[string]map[string][]byte
		reads     []string
		accountID int
		err       string
	}{
		{
			name:      "without a profile, the Secret newrelic",
			secrets:   map[string]map[string][]byte{controllerNamespace + "/newrelic": complete},
			reads:     []string{controllerNamespace + "/newrelic"},
			accountID: 12345,
		},
		{
			name:      "the Secret the profile names, and not newrelic",
			profile:   "my-newrelic",
			secrets:   map[string]map[string][]byte{controllerNamespace + "/my-newrelic": {"personal-api-key": []byte("NRAK-2"), "account-id": []byte("678")}, controllerNamespace + "/newrelic": complete},
			reads:     []string{controllerNamespace + "/my-newrelic"},
			accountID: 678,
		},
		{
			name:    "a profile that is not there",
			profile: "my-newrelic",
			secrets: map[string]map[string][]byte{controllerNamespace + "/newrelic": complete},
			reads:   []string{controllerNamespace + "/my-newrelic"},
			err:     `secrets "my-newrelic" not found`,
		},
		{
			name:    "without the personal API key",
			secrets: map[string]map[string][]byte{controllerNamespace + "/newrelic": {"account-id": []byte("12345")}},
			reads:   []string{controllerNamespace + "/newrelic"},
			err:     incomplete,
		},
		{
			name:    "without the account ID",
			secrets: map[string]map[string][]byte{controllerNamespace + "/newrelic": {"personal-api-key": []byte("NRAK-1")}},
			reads:   []string{controllerNamespace + "/newrelic"},
			err:     incomplete,
		},
		{
			name:    "an account ID that is not a number",
			secrets: map[string]map[string][]byte{controllerNamespace + "/newrelic": {"personal-api-key": []byte("NRAK-1"), "account-id": []byte("12a")}},
			reads:   []string{controllerNamespace + "/newrelic"},
			err:     `could not parse account ID: strconv.Atoi: parsing "12a": invalid syntax`,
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
			metric := v1alpha1.Metric{Provider: v1alpha1.MetricProvider{NewRelic: &v1alpha1.NewRelicMetric{Profile: test.profile}}}

			client, err := NewNewRelicAPIClient(metric, nil)

			assert.Equal(t, test.reads, reads)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				assert.Nil(t, client)
				return
			}
			if assert.NoError(t, err) {
				assert.Equal(t, test.accountID, client.(*NewRelicClient).AccountID)
			}
		})
	}
}

// TestTheReadErrorIsReturned: the error of the read is what
// NewNewRelicAPIClient returns, as it is.
func TestTheReadErrorIsReturned(t *testing.T) {
	refused := errors.New("secrets is forbidden")
	answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
		return nil, refused
	})
	client, err := NewNewRelicAPIClient(v1alpha1.Metric{Provider: v1alpha1.MetricProvider{NewRelic: &v1alpha1.NewRelicMetric{}}}, nil)
	assert.Same(t, refused, err)
	assert.Nil(t, client)
}

// TestTheClientAsksNerdGraphWithTheKeyOfTheSecret: the client that
// NewNewRelicAPIClient makes sends its query to the NerdGraph URL of the
// Secret, with the Secret's personal API key, for the Secret's account. The
// URL wins over a region. An HTTP server in the test stands in for New
// Relic.
func TestTheClientAsksNerdGraphWithTheKeyOfTheSecret(t *testing.T) {
	type request struct {
		Method, Path, APIKey string
		Variables            map[string]any
	}
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		requests = append(requests, request{Method: r.Method, Path: r.URL.Path, APIKey: r.Header.Get("Api-Key"), Variables: body.Variables})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"actor":{"account":{"nrql":{"results":[{"count":10}]}}}}}`)
	}))
	defer server.Close()
	answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
		return &corev1.Secret{Data: map[string][]byte{
			"personal-api-key":   []byte("NRAK-THE-KEY"),
			"account-id":         []byte("12345"),
			"region":             []byte("eu"),
			"base-url-nerdgraph": []byte(server.URL + "/graphql"),
		}}, nil
	})
	metric := v1alpha1.Metric{Provider: v1alpha1.MetricProvider{NewRelic: &v1alpha1.NewRelicMetric{Query: "FROM Transaction SELECT count(*)"}}}

	client, err := NewNewRelicAPIClient(metric, nil)
	require.NoError(t, err)
	results, err := client.Query(metric)
	require.NoError(t, err)

	assert.Equal(t, []nrdb.NRDBResult{{"count": float64(10)}}, results)
	assert.Equal(t, []request{{
		Method:    http.MethodPost,
		Path:      "/graphql",
		APIKey:    "NRAK-THE-KEY",
		Variables: map[string]any{"accountId": float64(12345), "query": "FROM Transaction SELECT count(*)", "timeout": float64(defaultNrqlTimeout)},
	}}, requests)
}
