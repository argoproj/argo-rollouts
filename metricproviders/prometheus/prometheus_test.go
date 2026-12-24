package prometheus

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

const (
	AccessToken          = "MyAccessToken"
	BasicAuthCredentials = "myuser:mypassword"
)

type OAuthResponse struct {
	TokenType   string `json:"token_type,omitempty"`
	AccessToken string `json:"access_token,omitempty"`
	Expiry      string `json:"expires_in,omitempty"`
}

func newMatrix(baseline float64) model.Matrix {
	return model.Matrix{
		&model.SampleStream{
			Values: []model.SamplePair{
				{
					Timestamp: 1234,
					Value:     model.SampleValue(baseline + 1.0),
				},
				{
					Timestamp: 1234,
					Value:     model.SampleValue(baseline + 2.0),
				},
			},
		},
		&model.SampleStream{
			Values: []model.SamplePair{
				{
					Timestamp: 1234,
					Value:     model.SampleValue(baseline + 3.0),
				},
				{
					Timestamp: 1234,
					Value:     model.SampleValue(baseline + 4.0),
				},
			},
		},
	}
}

func newScalar(f float64) model.Value {
	return &model.Scalar{
		Value:     model.SampleValue(f),
		Timestamp: model.Time(0),
	}
}

func newAnalysisRun() *v1alpha1.AnalysisRun {
	return &v1alpha1.AnalysisRun{}
}

func TestType(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newScalar(10),
	}
	timeout := int64(5)
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query:   "test",
				Timeout: &timeout,
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)
	assert.NoError(t, err)
	assert.Equal(t, ProviderType, p.Type())
	assert.Equal(t, p.timeout, time.Duration(timeout*int64(time.Second)))
}

func TestRunSuccessfully(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newScalar(10),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "10", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestRunSuccessfullyWithRangeQuery(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newMatrix(10),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "all(result, # > 10)",
		FailureCondition: "all(result, # < 10)",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
				RangeQuery: &v1alpha1.PrometheusRangeQueryArgs{
					Start: `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC") - duration("1h")`,
					End:   `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC")`,
					Step:  "1m",
				},
			},
		},
	}

	p, err := NewPrometheusProvider(mock, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "[11,12,13,14]", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
	assert.Equal(t, "2023-08-13 23:00:00 +0000 UTC", mock.startTimeSent.String())
	assert.Equal(t, "2023-08-14 00:00:00 +0000 UTC", mock.endTimeSent.String())
	assert.Equal(t, "1m0s", mock.stepSent.String())
}

func TestRunUnparsableStartTime(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newMatrix(10),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "all(result, # > 10)",
		FailureCondition: "all(result, # < 10)",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
				RangeQuery: &v1alpha1.PrometheusRangeQueryArgs{
					Start: `now() - duration("??")`,
					End:   `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC")`,
					Step:  "1m",
				},
			},
		},
	}
	expectedErr := fmt.Errorf(`failed to parse rangeQuery.start as time: time: invalid duration "??"`)

	p, err := NewPrometheusProvider(mock, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, expectedErr.Error(), measurement.Message)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunUnparsableEndTime(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newMatrix(10),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "all(result, # > 10)",
		FailureCondition: "all(result, # < 10)",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
				RangeQuery: &v1alpha1.PrometheusRangeQueryArgs{
					Start: `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC") - duration("1h")`,
					End:   `now() - duration("??")`,
					Step:  "1m",
				},
			},
		},
	}
	expectedErr := fmt.Errorf(`failed to parse rangeQuery.end as time: time: invalid duration "??"`)

	p, err := NewPrometheusProvider(mock, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, expectedErr.Error(), measurement.Message)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunUnparsableStep(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newMatrix(10),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "all(result, # > 10)",
		FailureCondition: "all(result, # < 10)",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
				RangeQuery: &v1alpha1.PrometheusRangeQueryArgs{
					Start: `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC") - duration("1h")`,
					End:   `date("2023-08-14 00:00:00", "2006-01-02 15:04:05", "UTC")`,
					Step:  "??",
				},
			},
		},
	}
	expectedErr := fmt.Errorf("failed to parse rangeQuery.step as duration: time: invalid duration \"??\"")

	p, err := NewPrometheusProvider(mock, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, expectedErr.Error(), measurement.Message)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunSuccessfullyWithEnv(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newScalar(10),
	}
	address := "http://127.0.0.1:9090"
	os.Setenv(EnvVarArgoRolloutsPrometheusAddress, address)
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "10", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestRunSuccessfullyWithWarning(t *testing.T) {
	e := log.NewEntry(log.New())
	mock := &mockAPI{
		value:    newScalar(10),
		warnings: v1.Warnings([]string{"warning", "warning2"}),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "10", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, `"warning", "warning2"`, measurement.Metadata["warnings"])
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestRunSuccessfullyWithWarningWithEnv(t *testing.T) {
	e := log.NewEntry(log.New())
	mock := &mockAPI{
		value:    newScalar(10),
		warnings: v1.Warnings([]string{"warning", "warning2"}),
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "10", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, `"warning", "warning2"`, measurement.Metadata["warnings"])
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestRunWithQueryError(t *testing.T) {
	e := log.NewEntry(log.New())
	expectedErr := fmt.Errorf("bad big bug :(")
	mock := &mockAPI{
		err: expectedErr,
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.Equal(t, expectedErr.Error(), measurement.Message)
	assert.NoError(t, err)
	assert.NotNil(t, measurement.StartedAt)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunWithResolveArgsError(t *testing.T) {
	e := log.Entry{}
	expectedErr := fmt.Errorf("failed to resolve {{args.var}}")
	mock := &mockAPI{
		err: expectedErr,
	}
	metric := v1alpha1.Metric{
		Name: "foo",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test-{{args.var}}",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.Equal(t, expectedErr.Error(), measurement.Message)
	assert.NoError(t, err)
	assert.NotNil(t, measurement.StartedAt)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestGetStatusReturnsResolvedQuery(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{}
	metric := v1alpha1.Metric{
		Name: "foo",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "resolved-query",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)
	metricsMetadata := p.GetMetadata(metric)
	assert.NotNil(t, metricsMetadata)
	assert.NoError(t, err)
	assert.Equal(t, "resolved-query", metricsMetadata["ResolvedPrometheusQuery"])
}

func TestRunWithEvaluationError(t *testing.T) {
	e := log.WithField("", "")
	mock := &mockAPI{}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.Equal(t, "Prometheus metric type not supported", measurement.Message)
	assert.NoError(t, err)
	assert.NotNil(t, measurement.StartedAt)
	assert.Equal(t, "", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestResume(t *testing.T) {
	e := log.WithField("", "")
	mock := &mockAPI{}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	assert.NoError(t, err)
	now := metav1.Now()
	previousMeasurement := v1alpha1.Measurement{
		StartedAt: &now,
		Phase:     v1alpha1.AnalysisPhaseInconclusive,
	}
	measurement := p.Resume(newAnalysisRun(), metric, previousMeasurement)
	assert.Equal(t, previousMeasurement, measurement)
}

func TestTerminate(t *testing.T) {
	e := log.NewEntry(log.New())
	mock := &mockAPI{}
	metric := v1alpha1.Metric{}
	p, err := NewPrometheusProvider(mock, *e, metric)
	assert.NoError(t, err)
	now := metav1.Now()
	previousMeasurement := v1alpha1.Measurement{
		StartedAt: &now,
		Phase:     v1alpha1.AnalysisPhaseRunning,
	}
	measurement := p.Terminate(newAnalysisRun(), metric, previousMeasurement)
	assert.Equal(t, previousMeasurement, measurement)
}

func TestGarbageCollect(t *testing.T) {
	e := log.NewEntry(log.New())
	mock := &mockAPI{}
	metric := v1alpha1.Metric{}
	p, err := NewPrometheusProvider(mock, *e, metric)
	assert.NoError(t, err)
	err = p.GarbageCollect(nil, v1alpha1.Metric{}, 0)
	assert.NoError(t, err)
}

func TestProcessScalarResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	metric := v1alpha1.Metric{
		SuccessCondition: "result == 10",
		FailureCondition: "result != 10",
	}

	response := &model.Scalar{
		Value:     model.SampleValue(10),
		Timestamp: model.Time(0),
	}

	value, status, err := p.processResponse(metric, response)
	assert.Nil(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, "10", value)

}

func TestProcessNaNResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}

	response := &model.Scalar{
		Value:     model.SampleValue(math.NaN()),
		Timestamp: model.Time(0),
	}

	t.Run("inconclusive", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "result >= 0.9",
			FailureCondition: "result < 0.9",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, status)
		assert.Equal(t, "NaN", value)
	})

	t.Run("success", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "result >= 0.9 || isNaN(result)",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "NaN", value)
	})

	t.Run("failure", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "result >= 0.9",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "NaN", value)
	})
}

func TestProcessInfResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}

	response := &model.Scalar{
		Value:     model.SampleValue(math.Inf(0)),
		Timestamp: model.Time(0),
	}

	t.Run("success", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "result >= 0.9",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "+Inf", value)
	})

	t.Run("failure", func(t *testing.T) {
		metric := v1alpha1.Metric{
			FailureCondition: "isInf(result)",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "+Inf", value)
	})
}

func TestProcessVectorResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	metric := v1alpha1.Metric{
		SuccessCondition: "10 in result",
		FailureCondition: "len(result) != 2",
	}

	response := model.Vector{
		{
			Value:     model.SampleValue(10),
			Timestamp: model.Time(0),
		},
		{
			Value:     model.SampleValue(11),
			Timestamp: model.Time(0),
		},
	}
	value, status, err := p.processResponse(metric, response)
	assert.Nil(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, "[10,11]", value)

}

func TestProcessInvalidResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	metric := v1alpha1.Metric{
		SuccessCondition: "true",
		FailureCondition: "true",
	}

	value, status, err := p.processResponse(metric, nil)
	assert.NotNil(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, status)
	assert.Equal(t, "", value)

}

func TestProcessEmptyVectorResponse(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	response := model.Vector{}

	t.Run("success condition len zero", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "len(result) == 0",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "[]", value)
	})

	t.Run("failure condition len zero", func(t *testing.T) {
		metric := v1alpha1.Metric{
			FailureCondition: "len(result) == 0",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "[]", value)
	})

	t.Run("unguarded index returns error", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "result[0] < 10",
		}

		value, status, err := p.processResponse(metric, response)
		assert.ErrorContains(t, err, "metric result is nil or empty")
		assert.Equal(t, v1alpha1.AnalysisPhaseError, status)
		assert.Equal(t, "[]", value)
	})
}

func TestProcessVectorWithNilSamples(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}

	t.Run("all nil entries", func(t *testing.T) {
		response := model.Vector{nil}
		metric := v1alpha1.Metric{
			SuccessCondition: "len(result) == 0",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "[]", value)
	})

	t.Run("mixed nil and valid entries", func(t *testing.T) {
		response := model.Vector{
			nil,
			{
				Value:     model.SampleValue(10),
				Timestamp: model.Time(0),
			},
		}
		metric := v1alpha1.Metric{
			SuccessCondition: "len(result) == 1 && result[0] == 10",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "[10]", value)
	})
}

func TestProcessVectorWithNaN(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	nanAndTen := model.Vector{
		{
			Value:     model.SampleValue(math.NaN()),
			Timestamp: model.Time(0),
		},
		{
			Value:     model.SampleValue(10),
			Timestamp: model.Time(0),
		},
	}

	t.Run("all NaN succeeds", func(t *testing.T) {
		response := model.Vector{
			{
				Value:     model.SampleValue(math.NaN()),
				Timestamp: model.Time(0),
			},
		}
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {isNaN(#)})",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "[NaN]", value)
	})

	t.Run("any NaN fails", func(t *testing.T) {
		metric := v1alpha1.Metric{
			FailureCondition: "any(result, {isNaN(#)})",
		}

		value, status, err := p.processResponse(metric, nanAndTen)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "[NaN,10]", value)
	})

	t.Run("all non-NaN fails without failure condition", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {!isNaN(#) && # >= 10})",
		}

		value, status, err := p.processResponse(metric, nanAndTen)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "[NaN,10]", value)
	})

	t.Run("inconclusive when both conditions are false", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {!isNaN(#) && # >= 10})",
			FailureCondition: "all(result, {isNaN(#)})",
		}

		value, status, err := p.processResponse(metric, nanAndTen)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, status)
		assert.Equal(t, "[NaN,10]", value)
	})
}

func TestProcessVectorWithInf(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	response := model.Vector{
		{
			Value:     model.SampleValue(math.Inf(1)),
			Timestamp: model.Time(0),
		},
		{
			Value:     model.SampleValue(math.Inf(-1)),
			Timestamp: model.Time(0),
		},
	}

	t.Run("all inf succeeds", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {isInf(#)})",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
		assert.Equal(t, "[+Inf,-Inf]", value)
	})

	t.Run("any inf fails", func(t *testing.T) {
		metric := v1alpha1.Metric{
			FailureCondition: "any(result, {isInf(#)})",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "[+Inf,-Inf]", value)
	})
}

func TestProcessMultiElementVectorEdgeCases(t *testing.T) {
	logCtx := log.WithField("test", "test")
	p := Provider{
		logCtx: *logCtx,
	}
	response := model.Vector{
		{
			Value:     model.SampleValue(10),
			Timestamp: model.Time(0),
		},
		{
			Value:     model.SampleValue(20),
			Timestamp: model.Time(0),
		},
	}

	t.Run("all fails when later element violates condition", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {# < 15})",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "[10,20]", value)
	})

	t.Run("inconclusive when both conditions are false", func(t *testing.T) {
		metric := v1alpha1.Metric{
			SuccessCondition: "all(result, {# < 15})",
			FailureCondition: "all(result, {# > 15})",
		}

		value, status, err := p.processResponse(metric, response)
		assert.Nil(t, err)
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, status)
		assert.Equal(t, "[10,20]", value)
	})
}

func TestRunWithEmptyVectorEvaluationError(t *testing.T) {
	e := log.WithField("", "")
	mock := &mockAPI{
		value: model.Vector{},
	}
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] < 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query: "test",
			},
		},
	}
	p, err := NewPrometheusProvider(mock, *e, metric)
	assert.NoError(t, err)
	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.Equal(t, "", measurement.Value)
	assert.Contains(t, measurement.Message, "metric result is nil or empty")
}

func TestNewPrometheusAPI(t *testing.T) {
	os.Unsetenv(EnvVarArgoRolloutsPrometheusAddress)
	address := ":invalid::url"
	metric := v1alpha1.Metric{
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: address,
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NotNil(t, err)
	log.Infof("api:%v", api)

	metric.Provider.Prometheus.Address = "https://www.example.com"
	metric.Provider.Prometheus.Insecure = true
	_, err = NewPrometheusAPI(metric)
	assert.Nil(t, err)
}

func TestNewPrometheusAPIWithEnv(t *testing.T) {
	os.Unsetenv(EnvVarArgoRolloutsPrometheusAddress)
	os.Setenv(EnvVarArgoRolloutsPrometheusAddress, ":invalid::url")
	address := ""
	metric := v1alpha1.Metric{
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: address,
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NotNil(t, err)
	log.Infof("api:%v", api)

	os.Unsetenv(EnvVarArgoRolloutsPrometheusAddress)
	os.Setenv(EnvVarArgoRolloutsPrometheusAddress, "https://www.example.com")
	_, err = NewPrometheusAPI(metric)
	assert.Nil(t, err)
}

func TestNewPrometheusAddressNotConfigured(t *testing.T) {
	os.Unsetenv(EnvVarArgoRolloutsPrometheusAddress)
	os.Setenv(EnvVarArgoRolloutsPrometheusAddress, "")
	address := ""
	metric := v1alpha1.Metric{
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: address,
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NotNil(t, err)
	log.Infof("api:%v", api)
}

func TestNewPrometheusAPIMissingBasicAuthUsername(t *testing.T) {
	metric := v1alpha1.Metric{
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://127.0.0.1:9090",
				Authentication: v1alpha1.Authentication{
					BasicAuth: v1alpha1.BasicAuthConfig{
						Password: "mypassword",
					},
				},
			},
		},
	}

	_, err := NewPrometheusAPI(metric)
	assert.EqualError(t, err, "missing mandatory parameter in metric for basic auth setup: username")
}

func TestNewPrometheusAPIMissingBasicAuthPassword(t *testing.T) {
	metric := v1alpha1.Metric{
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://127.0.0.1:9090",
				Authentication: v1alpha1.Authentication{
					BasicAuth: v1alpha1.BasicAuthConfig{
						Username: "myuser",
					},
				},
			},
		},
	}

	_, err := NewPrometheusAPI(metric)
	assert.EqualError(t, err, "missing mandatory parameter in metric for basic auth setup: password")
}

func TestNewPrometheusNegativeTimeout(t *testing.T) {
	e := log.Entry{}
	mock := &mockAPI{
		value: newScalar(10),
	}
	timeout := int64(-20)
	metric := v1alpha1.Metric{
		Name: "foo",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Query:   "test",
				Timeout: &timeout,
			},
		},
	}
	p, err := NewPrometheusProvider(mock, e, metric)
	assert.NotNil(t, err)
	assert.Nil(t, p)
}

func TestRunSuccessfulWithOAuth(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer(AccessToken)
	oAuthServer := mockOAuthServer(AccessToken)
	defer promServer.Close()
	defer oAuthServer.Close()

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     oAuthServer.URL + "/ok",
						ClientID:     "someId",
						ClientSecret: "mySecret",
						Scopes: []string{
							"myFirstScope",
							"mySecondScope",
						},
					},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "[10]", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestNewPromApiErrorWithIncompleteOAuthParams(t *testing.T) {

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://promurl",
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     "http://tokenurl",
						ClientSecret: "mySecret",
						Scopes: []string{
							"myFirstScope",
							"mySecondScope",
						},
					},
				},
			},
		},
	}
	_, err := NewPrometheusAPI(metric)
	assert.Error(t, err)

	metric = v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://promurl",
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL: "http://tokenurl",
						ClientID: "someId",
						Scopes: []string{
							"myFirstScope",
							"mySecondScope",
						},
					},
				},
			},
		},
	}
	_, err = NewPrometheusAPI(metric)
	assert.Error(t, err)

	metric = v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://promurl",
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     "http://tokenurl",
						ClientID:     "someId",
						ClientSecret: "mySecret",
					},
				},
			},
		},
	}
	_, err = NewPrometheusAPI(metric)
	// scopes are optional
	assert.NoError(t, err)
}

func TestRunErrorOAuthFailure(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer(AccessToken)
	oAuthServer := mockOAuthServer(AccessToken)
	defer promServer.Close()
	defer oAuthServer.Close()

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     oAuthServer.URL + "/ko",
						ClientID:     "someId",
						ClientSecret: "mySecret",
						Scopes: []string{
							"myFirstScope",
							"mySecondScope",
						},
					},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NoError(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunSuccessfulWithBasicAuth(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer("")
	defer promServer.Close()

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					BasicAuth: v1alpha1.BasicAuthConfig{
						Username: "myuser",
						Password: "mypassword",
					},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "[10]", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
}

func TestRunErrorBasicAuthFailure(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer("")
	defer promServer.Close()

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					BasicAuth: v1alpha1.BasicAuthConfig{
						Username: "wronguser",
						Password: "wrongpassword",
					},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NoError(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestRunSuccessfulWithGoogleAuth(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer(AccessToken)
	defer promServer.Close()
	recorder := &scopeRecorder{}
	tokenServer := mockGoogleTokenServer(recorder, AccessToken)
	defer tokenServer.Close()

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", writeFakeGoogleCredentials(t, tokenServer.URL))

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					Google: &v1alpha1.GoogleConfig{},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NotNil(t, measurement.StartedAt)
	assert.NoError(t, err)
	assert.Equal(t, "[10]", measurement.Value)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
	assert.Equal(t, GoogleMonitoringReadScope, recorder.get())
}

// also covers composition: the prometheus server rejects the query unless the custom header survives
func TestRunSuccessfulWithGoogleAuthCustomScopes(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServerWithCustomHeader(AccessToken, "X-Scope-OrgID", "tenant-1")
	defer promServer.Close()
	recorder := &scopeRecorder{}
	tokenServer := mockGoogleTokenServer(recorder, AccessToken)
	defer tokenServer.Close()

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", writeFakeGoogleCredentials(t, tokenServer.URL))

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Headers: []v1alpha1.WebMetricHeader{{Key: "X-Scope-OrgID", Value: "tenant-1"}},
				Authentication: v1alpha1.Authentication{
					Google: &v1alpha1.GoogleConfig{
						Scopes: []string{"https://www.googleapis.com/auth/cloud-platform"},
					},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NoError(t, err)
	assert.Equal(t, "[10]", measurement.Value)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
	assert.Equal(t, "https://www.googleapis.com/auth/cloud-platform", recorder.get())
}

func TestRunErrorGoogleAuthFailure(t *testing.T) {
	e := log.Entry{}
	promServer := mockPromServer(AccessToken)
	oAuthServer := mockOAuthServer(AccessToken)
	defer promServer.Close()
	defer oAuthServer.Close()

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", writeFakeGoogleCredentials(t, oAuthServer.URL+"/ko"))

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: promServer.URL,
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					Google: &v1alpha1.GoogleConfig{},
				},
			},
		},
	}
	api, err := NewPrometheusAPI(metric)
	assert.NoError(t, err)
	p, err := NewPrometheusProvider(api, e, metric)

	measurement := p.Run(newAnalysisRun(), metric)
	assert.NoError(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
}

func TestNewPromApiErrorWithGoogleAuthInvalidCredentials(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(t.TempDir(), "does-not-exist.json"))

	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://promurl",
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					Google: &v1alpha1.GoogleConfig{},
				},
			},
		},
	}
	_, err := NewPrometheusAPI(metric)
	assert.Error(t, err)
}

func TestNewPromApiErrorWithGoogleAndOAuth2(t *testing.T) {
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result[0] == 10",
		FailureCondition: "result[0] != 10",
		Provider: v1alpha1.MetricProvider{
			Prometheus: &v1alpha1.PrometheusMetric{
				Address: "http://promurl",
				Query:   "test",
				Authentication: v1alpha1.Authentication{
					Google: &v1alpha1.GoogleConfig{},
					OAuth2: v1alpha1.OAuth2Config{
						TokenURL:     "http://tokenurl",
						ClientID:     "myClientID",
						ClientSecret: "mySecret",
					},
				},
			},
		},
	}
	_, err := NewPrometheusAPI(metric)
	assert.EqualError(t, err, "google and oauth2 authentication are mutually exclusive")
}

// testRSAKey is generated once: key generation is the slowest operation in these tests
var testRSAKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(fmt.Sprintf("Error generating RSA key: %v", err))
	}
	return key
})

// writeFakeGoogleCredentials writes a service account key whose token_uri points at the test server
func writeFakeGoogleCredentials(t *testing.T, tokenURL string) string {
	t.Helper()
	keyDER, err := x509.MarshalPKCS8PrivateKey(testRSAKey())
	if err != nil {
		t.Fatalf("Error marshaling RSA key: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	credentials, err := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     "fake-project",
		"private_key_id": "fake-key-id",
		"private_key":    string(keyPEM),
		"client_email":   "fake@fake-project.iam.gserviceaccount.com",
		"client_id":      "123456789",
		"token_uri":      tokenURL,
	})
	if err != nil {
		t.Fatalf("Error marshaling credentials: %v", err)
	}
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, credentials, 0600); err != nil {
		t.Fatalf("Error writing credentials file: %v", err)
	}
	return path
}

// scopeRecorder captures the requested scope from the test server goroutine
type scopeRecorder struct {
	mutex sync.Mutex
	scope string
}

func (r *scopeRecorder) set(scope string) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.scope = scope
}

func (r *scopeRecorder) get() string {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.scope
}

func mockGoogleTokenServer(recorder *scopeRecorder, accessToken string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		segments := strings.Split(r.FormValue("assertion"), ".")
		if len(segments) != 3 {
			http.Error(w, "malformed assertion", http.StatusBadRequest)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(segments[1])
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		claims := struct {
			Scope string `json:"scope"`
		}{}
		if err := json.Unmarshal(payload, &claims); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		recorder.set(claims.Scope)
		mockOAuthOKResponse(w, r, accessToken)
	}))
}

func mockPromServerWithCustomHeader(expectedAccessToken, headerKey, headerValue string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+expectedAccessToken || r.Header.Get(headerKey) != headerValue {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		promResponse := `{"data":{"result":[{"metric":{"__name__":"myMetric"},"value":[0, "10"]}],"resultType":"vector"},"status":"success"}`
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(promResponse))
	}))
}

func mockOAuthServer(accessToken string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.StandardLogger().Infof("Received oauth query")
		switch strings.TrimSpace(r.URL.Path) {
		case "/ok":
			mockOAuthOKResponse(w, r, accessToken)
		case "/ko":
			mockOAuthKOResponse(w, r)
		default:
			http.NotFoundHandler().ServeHTTP(w, r)
		}
	}))
}

func mockOAuthOKResponse(w http.ResponseWriter, r *http.Request, accessToken string) {

	oAuthResponse := fmt.Sprintf(`{"token_type":"Bearer","expires_in":3599,"access_token":"%s"}`, accessToken)

	sc := http.StatusOK
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(sc)
	w.Write([]byte(oAuthResponse))
}

func mockOAuthKOResponse(w http.ResponseWriter, r *http.Request) {
	sc := http.StatusUnauthorized
	w.WriteHeader(sc)
}

func mockPromServer(expectedAuthorizationHeader string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		log.StandardLogger().Infof("Received prom query")

		authorizationHeader := r.Header.Get("Authorization")
		// Reject call if we don't find the expected oauth token
		if (expectedAuthorizationHeader != "" && ("Bearer "+expectedAuthorizationHeader) != authorizationHeader) || (expectedAuthorizationHeader == "" && ("Basic "+base64.StdEncoding.EncodeToString([]byte(BasicAuthCredentials))) != authorizationHeader) {

			log.StandardLogger().Infof("Authorization header not as expected, rejecting")
			sc := http.StatusUnauthorized
			w.WriteHeader(sc)

		} else {
			log.StandardLogger().Infof("Authorization header as expected, continuing")
			promResponse := `{"data":{"result":[{"metric":{"__name__":"myMetric"},"value":[0, "10"]}],"resultType":"vector"},"status":"success"}`

			sc := http.StatusOK
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(sc)
			w.Write([]byte(promResponse))
		}
	}))
}
