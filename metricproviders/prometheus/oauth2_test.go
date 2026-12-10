package prometheus

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestOAuth2MeasurementTimeout(t *testing.T) {
	for _, test := range []struct {
		name        string
		partialBody bool
	}{
		{name: "token response headers"},
		{name: "token response body", partialBody: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			release := make(chan struct{})
			tokenCanceled := make(chan struct{}, 1)
			tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if test.partialBody {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, "{\"access_token\":")
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
					tokenCanceled <- struct{}{}
				case <-release:
				}
			}))
			defer tokenServer.Close()
			defer close(release)

			queryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("the query ran before the token was available")
			}))
			defer queryServer.Close()
			metric := oauth2TestMetric(tokenServer.URL, queryServer.URL)
			api, err := NewPrometheusAPI(metric)
			require.NoError(t, err)
			provider, err := NewPrometheusProvider(api, log.Entry{}, metric)
			require.NoError(t, err)

			result := make(chan v1alpha1.Measurement, 1)
			go func() {
				result <- provider.Run(newAnalysisRun(), metric)
			}()
			select {
			case measurement := <-result:
				require.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
				require.Contains(t, measurement.Message, context.DeadlineExceeded.Error())
			case <-time.After(2 * time.Second):
				t.Fatal("measurement did not honor its one-second timeout")
			}
			select {
			case <-tokenCanceled:
			case <-time.After(time.Second):
				t.Fatal("the token request was not canceled")
			}
		})
	}
}

func TestOAuth2AuthenticationRetrySharesDeadline(t *testing.T) {
	var attempts, issuedTokens atomic.Int32
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(600 * time.Millisecond):
		}
		if _, _, basic := r.BasicAuth(); basic {
			http.Error(w, "use credentials in the request body", http.StatusUnauthorized)
			return
		}
		if r.Form.Get("client_id") != "client" || r.Form.Get("client_secret") != "secret" {
			t.Error("OAuth2 retry did not send the credentials in the request body")
			http.Error(w, "invalid credentials", http.StatusUnauthorized)
			return
		}
		issuedTokens.Add(1)
		mockOAuthOKResponse(w, r, AccessToken)
	}))
	defer tokenServer.Close()

	queryServer := mockPromServer(AccessToken)
	defer queryServer.Close()
	api, err := NewPrometheusAPI(oauth2TestMetric(tokenServer.URL, queryServer.URL))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, err = api.Query(ctx, "up", time.Now())
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.EqualValues(t, 2, attempts.Load())
	require.Zero(t, issuedTokens.Load())
}

func TestOAuth2PreservesTLSAndHeaders(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Metrics-Tenant") != "tenant" {
			http.Error(w, "missing custom header", http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/token" {
			mockOAuthOKResponse(w, r, AccessToken)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+AccessToken {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{\"status\":\"success\",\"data\":{\"resultType\":\"vector\",\"result\":[{\"metric\":{},\"value\":[0,\"1\"]}]}}")
	}))
	defer server.Close()

	metric := oauth2TestMetric(server.URL+"/token", server.URL)
	metric.Provider.Prometheus.Headers = []v1alpha1.WebMetricHeader{{Key: "X-Metrics-Tenant", Value: "tenant"}}
	api, err := NewPrometheusAPI(metric)
	require.NoError(t, err)
	provider, err := NewPrometheusProvider(api, log.Entry{}, metric)
	require.NoError(t, err)
	measurement := provider.Run(newAnalysisRun(), metric)
	require.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	require.Contains(t, measurement.Message, "certificate")

	metric.Provider.Prometheus.Insecure = true
	api, err = NewPrometheusAPI(metric)
	require.NoError(t, err)
	provider, err = NewPrometheusProvider(api, log.Entry{}, metric)
	require.NoError(t, err)
	measurement = provider.Run(newAnalysisRun(), metric)
	require.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
	require.Equal(t, "[1]", measurement.Value)
}

func oauth2TestMetric(tokenURL, queryURL string) v1alpha1.Metric {
	timeout := int64(1)
	return v1alpha1.Metric{
		Name:             "oauth2-test",
		SuccessCondition: "result[0] == 1",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: queryURL,
				Query:   "up",
				Timeout: &timeout,
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     tokenURL,
						ClientID:     "client",
						ClientSecret: "secret",
					},
				},
			},
		},
	}
}
