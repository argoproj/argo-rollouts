//go:build e2e
// +build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Scenarios of the analysis controller with the metric providers that read
// their credentials from a Secret and ask an HTTP API: Datadog, InfluxDB and
// New Relic. The controller builds the provider for each measurement, reads
// the Secret from the API server and sends the query; an HTTP server inside
// the test stands in for the provider's API, and the Secret gives its
// address. The unit tests of the providers answer the read of the Secret
// themselves; these are where the read is made for real.
//
// Wavefront has no scenario: its client always asks https://<address>/api/v2/,
// and the address is a key of the Secret, which cannot hold a port, so it
// cannot be pointed at a server of the test.
//
// InfluxDB and New Relic read the Secret of their profile in the
// controller's namespace, which for the controller of the e2e tests is
// fixtures.SharedSecretNamespace (it has no POD_NAMESPACE): the Secret is
// made there with a name of the test's own.

// apiRequest is what providerAPI saw of one request: the method and the
// path, the headers it was asked to keep, and the body.
type apiRequest struct {
	Line    string
	Headers map[string]string
	Body    string
}

// providerAPI is an HTTP server inside the test that stands in for the API
// of a metric provider. It answers every request with the same reply, and
// keeps what it saw of each.
type providerAPI struct {
	*httptest.Server
	mu       sync.Mutex
	requests []apiRequest
}

func newProviderAPI(t *testing.T, contentType, reply string, headers ...string) *providerAPI {
	a := &providerAPI{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen := apiRequest{Line: r.Method + " " + r.URL.Path, Headers: map[string]string{}, Body: string(body)}
		if r.URL.RawQuery != "" {
			seen.Line += "?" + r.URL.RawQuery
		}
		for _, header := range headers {
			seen.Headers[header] = r.Header.Get(header)
		}
		a.mu.Lock()
		a.requests = append(a.requests, seen)
		a.mu.Unlock()
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(a.Close)
	return a
}

// Requests are the requests the server has answered, in order.
func (a *providerAPI) Requests() []apiRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]apiRequest(nil), a.requests...)
}

// secretWithKeys is a Secret manifest with these keys.
func secretWithKeys(name string, data map[string]string) string {
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var lines []string
	for _, key := range keys {
		lines = append(lines, fmt.Sprintf("  %s: %q", key, data[key]))
	}
	return fmt.Sprintf(`
---
apiVersion: v1
kind: Secret
metadata:
  name: %s
stringData:
%s
`, name, strings.Join(lines, "\n"))
}

// providerRunMeasuredOnce waits for the run to end and returns its one
// measurement of the metric, after asserting that the run and the metric are
// Successful.
func providerRunMeasuredOnce(t *testing.T, s *fixtures.Test, w *fixtures.When, name, metric string) rov1.Measurement {
	t.Helper()
	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase, run.Status.Message)
	result := metricResult(run, metric)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, result.Phase, result.Message)
	require.Len(t, result.Measurements, 1)
	return result.Measurements[0]
}

// TestAnalysisRunDatadogMetric: a Datadog metric with a namespaced secretRef
// reads the Secret of that name in the run's namespace, and asks the address
// of the Secret with its two keys, at API v2.
func TestAnalysisRunDatadogMetric(t *testing.T) {
	s := fixtures.New(t)
	const name = "datadog"
	api := newProviderAPI(t, "application/json", `{"data": {"attributes": {"columns": [{"values": [0.25]}]}}}`, "DD-API-KEY", "DD-APPLICATION-KEY")
	g := s.Given()
	g.ApplyManifests(secretWithKeys("datadog-keys", map[string]string{"api-key": "API-KEY-d81", "app-key": "APP-KEY-d82", "address": api.URL}) +
		analysisRun(name, `
metrics:
- name: cpu
  successCondition: result < 0.5
  provider:
    datadog:
      apiVersion: v2
      interval: 5m
      query: "avg:kubernetes.cpu.user.total{*}"
      secretRef:
        name: datadog-keys
        namespaced: true`))
	w := g.When()

	measurement := providerRunMeasuredOnce(t, s, w, name, "cpu")
	assert.Equal(t, "0.25", measurement.Value)
	requests := api.Requests()
	require.Len(t, requests, 1)
	assert.Equal(t, "POST /api/v2/query/scalar", requests[0].Line)
	assert.Equal(t, map[string]string{"DD-API-KEY": "API-KEY-d81", "DD-APPLICATION-KEY": "APP-KEY-d82"}, requests[0].Headers)
	var body struct {
		Data struct {
			Type       string `json:"type"`
			Attributes struct {
				From    int64               `json:"from"`
				To      int64               `json:"to"`
				Queries []map[string]string `json:"queries"`
			} `json:"attributes"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(requests[0].Body), &body), requests[0].Body)
	assert.Equal(t, "scalar_request", body.Data.Type)
	assert.Equal(t, []map[string]string{{"aggregator": "last", "data_source": "metrics", "name": "query", "query": "avg:kubernetes.cpu.user.total{*}"}}, body.Data.Attributes.Queries)
	assert.Equal(t, int64(5*60*1000), body.Data.Attributes.To-body.Data.Attributes.From, "the interval")
}

// TestAnalysisRunInfluxdbMetric: an InfluxDB metric reads the Secret of its
// profile in the controller's namespace, and asks the address of the Secret
// with its token, for its org.
func TestAnalysisRunInfluxdbMetric(t *testing.T) {
	s := fixtures.New(t)
	const name = "influxdb"
	api := newProviderAPI(t, "text/csv; charset=utf-8", `#datatype,string,long,dateTime:RFC3339,double
#group,false,false,false,false
#default,_result,,,
,result,table,_time,_value
,,0,2020-02-18T10:34:08.135814545Z,1.5
`, "Authorization")
	profile := s.CreateSharedSecret("influxdb", nil, map[string]string{"authToken": "TOKEN-i51", "org": "the-org", "address": api.URL})
	g := s.Given()
	g.ApplyManifests(analysisRun(name, fmt.Sprintf(`
metrics:
- name: points
  successCondition: result[0] == 1.5
  provider:
    influxdb:
      profile: %s
      query: 'from(bucket: "b")'`, profile)))
	w := g.When()

	measurement := providerRunMeasuredOnce(t, s, w, name, "points")
	assert.Equal(t, "[1.5]", measurement.Value)
	assert.Equal(t, []apiRequest{{
		Line:    "POST /api/v2/query?org=the-org",
		Headers: map[string]string{"Authorization": "Token TOKEN-i51"},
		Body:    `{"dialect":{"annotations":["datatype","group","default"],"delimiter":",","header":true},"query":"from(bucket: \"b\")","type":"flux"}`,
	}}, api.Requests())
}

// TestAnalysisRunNewRelicMetric: a New Relic metric reads the Secret of its
// profile in the controller's namespace, and asks NerdGraph at the URL of the
// Secret with its personal API key, for its account.
func TestAnalysisRunNewRelicMetric(t *testing.T) {
	s := fixtures.New(t)
	const name = "newrelic"
	api := newProviderAPI(t, "application/json", `{"data":{"actor":{"account":{"nrql":{"results":[{"count":10}]}}}}}`, "Api-Key")
	profile := s.CreateSharedSecret("newrelic", nil, map[string]string{"personal-api-key": "NRAK-n61", "account-id": "12345", "base-url-nerdgraph": api.URL + "/graphql"})
	g := s.Given()
	g.ApplyManifests(analysisRun(name, fmt.Sprintf(`
metrics:
- name: transactions
  successCondition: result.count == 10
  provider:
    newRelic:
      profile: %s
      query: "FROM Transaction SELECT count(*)"`, profile)))
	w := g.When()

	measurement := providerRunMeasuredOnce(t, s, w, name, "transactions")
	assert.Equal(t, `{"count":10}`, measurement.Value)
	requests := api.Requests()
	require.Len(t, requests, 1)
	assert.Equal(t, "POST /graphql", requests[0].Line)
	assert.Equal(t, map[string]string{"Api-Key": "NRAK-n61"}, requests[0].Headers)
	var body struct {
		Variables map[string]any `json:"variables"`
	}
	require.NoError(t, json.Unmarshal([]byte(requests[0].Body), &body), requests[0].Body)
	assert.Equal(t, map[string]any{"accountId": float64(12345), "query": "FROM Transaction SELECT count(*)", "timeout": float64(5)}, body.Variables)
}
