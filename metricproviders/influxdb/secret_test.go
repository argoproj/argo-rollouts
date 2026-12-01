package influxdb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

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

// TestWhichSecretTheProfileIs: NewInfluxdbAPI reads one Secret, in the
// controller's namespace (POD_NAMESPACE): the one the metric's profile
// names, or influxdb. What it does with what it finds there.
func TestWhichSecretTheProfileIs(t *testing.T) {
	const controllerNamespace = "the-controllers-namespace"
	// The keys are named here as text: the constants of the package are what is tested.
	complete := map[string][]byte{"authToken": []byte("token"), "org": []byte("org"), "address": []byte("http://influx.example:8086")}
	without := func(key string) map[string][]byte {
		data := map[string][]byte{}
		for k, v := range complete {
			if k != key {
				data[k] = v
			}
		}
		return data
	}
	const incomplete = "authToken, org, or address not found"
	tests := []struct {
		name    string
		profile string
		secrets map[string]map[string][]byte
		reads   []string
		err     string
	}{
		{
			name:    "without a profile, the Secret influxdb",
			secrets: map[string]map[string][]byte{controllerNamespace + "/influxdb": complete},
			reads:   []string{controllerNamespace + "/influxdb"},
		},
		{
			name:    "the Secret the profile names, and not influxdb",
			profile: "my-influx",
			secrets: map[string]map[string][]byte{controllerNamespace + "/my-influx": complete, controllerNamespace + "/influxdb": complete},
			reads:   []string{controllerNamespace + "/my-influx"},
		},
		{
			name:    "a profile that is not there",
			profile: "my-influx",
			secrets: map[string]map[string][]byte{controllerNamespace + "/influxdb": complete},
			reads:   []string{controllerNamespace + "/my-influx"},
			err:     `secrets "my-influx" not found`,
		},
		{
			name:    "without the token",
			secrets: map[string]map[string][]byte{controllerNamespace + "/influxdb": without("authToken")},
			reads:   []string{controllerNamespace + "/influxdb"},
			err:     incomplete,
		},
		{
			name:    "without the org",
			secrets: map[string]map[string][]byte{controllerNamespace + "/influxdb": without("org")},
			reads:   []string{controllerNamespace + "/influxdb"},
			err:     incomplete,
		},
		{
			name:    "without the address",
			secrets: map[string]map[string][]byte{controllerNamespace + "/influxdb": without("address")},
			reads:   []string{controllerNamespace + "/influxdb"},
			err:     incomplete,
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
			metric := v1alpha1.Metric{Provider: v1alpha1.MetricProvider{Influxdb: &v1alpha1.InfluxdbMetric{Profile: test.profile}}}

			api, err := NewInfluxdbAPI(metric, nil)

			assert.Equal(t, test.reads, reads)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				assert.Nil(t, api)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, api)
			}
		})
	}
}

// TestTheReadErrorIsReturned: the error of the read is what NewInfluxdbAPI
// returns, as it is.
func TestTheReadErrorIsReturned(t *testing.T) {
	refused := errors.New("secrets is forbidden")
	answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
		return nil, refused
	})
	api, err := NewInfluxdbAPI(v1alpha1.Metric{Provider: v1alpha1.MetricProvider{Influxdb: &v1alpha1.InfluxdbMetric{}}}, nil)
	assert.Same(t, refused, err)
	assert.Nil(t, api)
}

// TestTheClientAsksTheAddressOfTheSecret: the query API that NewInfluxdbAPI
// makes sends the query to the address of the Secret, with its token and
// for its org. An HTTP server in the test stands in for InfluxDB.
func TestTheClientAsksTheAddressOfTheSecret(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+r.Header.Get("Authorization")+" "+string(body))
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		_, _ = io.WriteString(w, `#datatype,string,long,dateTime:RFC3339,double
#group,false,false,false,false
#default,_result,,,
,result,table,_time,_value
,,0,2020-02-18T10:34:08.135814545Z,1.5
`)
	}))
	defer server.Close()
	answerSecretReads(t, func(namespace, name string) (*corev1.Secret, error) {
		return &corev1.Secret{Data: map[string][]byte{
			"authToken": []byte("the-token"),
			"org":       []byte("the-org"),
			"address":   []byte(server.URL),
		}}, nil
	})

	api, err := NewInfluxdbAPI(v1alpha1.Metric{Provider: v1alpha1.MetricProvider{Influxdb: &v1alpha1.InfluxdbMetric{}}}, nil)
	require.NoError(t, err)
	result, err := api.Query(context.Background(), `from(bucket: "b")`)
	require.NoError(t, err)

	var values []any
	for result.Next() {
		values = append(values, result.Record().Value())
	}
	assert.Equal(t, []any{1.5}, values)
	assert.Equal(t, []string{`POST /api/v2/query?org=the-org Token the-token {"dialect":{"annotations":["datatype","group","default"],"delimiter":",","header":true},"query":"from(bucket: \"b\")","type":"flux"}`}, requests)
}
