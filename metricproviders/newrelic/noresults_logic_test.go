package newrelic

import (
	"errors"
	"testing"
	"time"

	"github.com/newrelic/newrelic-client-go/v2/pkg/nrdb"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// TestNoResultsIsFailedThenError: What the code does. For a query that
// gives no results, processResponse says Failed, with an error; Run turns
// every error of processResponse into a measurement in Error, so the Failed
// is never seen (survey B14). A measurement in Error does not count towards
// the metric's failureLimit but towards its consecutiveErrorLimit.
func TestNoResultsIsFailedThenError(t *testing.T) {
	now := metav1.NewTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	timeutil.SetNowTimeFunc(func() time.Time { return now.Time })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
	metric := v1alpha1.Metric{
		Name:             "foo",
		SuccessCondition: "result.count == 10",
		Provider:         v1alpha1.MetricProvider{NewRelic: &v1alpha1.NewRelicMetric{Query: "test"}},
	}
	for name, results := range map[string][]nrdb.NRDBResult{
		"no results":       nil,
		"one empty result": {{}},
		"an empty list":    {},
	} {
		t.Run(name, func(t *testing.T) {
			p := NewNewRelicProvider(&mockAPI{response: results}, *log.NewEntry(log.New()))

			value, phase, err := p.processResponse(metric, results)
			assert.Equal(t, "", value)
			assert.Equal(t, v1alpha1.AnalysisPhaseFailed, phase)
			assert.Equal(t, errors.New("no results returned from NRQL query"), err)

			assert.Equal(t, v1alpha1.Measurement{
				Phase:      v1alpha1.AnalysisPhaseError,
				Message:    "no results returned from NRQL query",
				StartedAt:  &now,
				FinishedAt: &now,
			}, p.Run(newAnalysisRun(), metric))
		})
	}
}
