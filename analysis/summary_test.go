package analysis

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// successLimitRun is a run with one metric that took its two measurements,
// a failed one and then a successful one, and has a consecutiveSuccessLimit
// of 2: the limit is not reached.
func successLimitRun(f *fixture, failureLimit *intstr.IntOrString) *v1alpha1.AnalysisRun {
	limit := intstr.FromInt(2)
	count := intstr.FromInt(2)
	finished := metav1.NewTime(f.now.Add(-time.Second))
	return &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: "success-limit", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:                    "check",
				Count:                   &count,
				ConsecutiveSuccessLimit: &limit,
				FailureLimit:            failureLimit,
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:               "check",
				Phase:              v1alpha1.AnalysisPhaseRunning,
				Count:              2,
				Failed:             1,
				Successful:         1,
				ConsecutiveSuccess: 1,
				Measurements: []v1alpha1.Measurement{
					{Phase: v1alpha1.AnalysisPhaseFailed, StartedAt: &finished, FinishedAt: &finished},
					{Phase: v1alpha1.AnalysisPhaseSuccessful, StartedAt: &finished, FinishedAt: &finished},
				},
			}},
		},
	}
}

// TestRunSummaryCountsAMetricByItsPhase: a metric that did not reach its
// consecutiveSuccessLimit is failed, or inconclusive when a failureLimit
// applies as well and was kept. The summary of the run counts it as that,
// and the run says why. It used to be counted as successful, without a
// message.
func TestRunSummaryCountsAMetricByItsPhase(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	// The failureLimit is switched off: the success limit decides alone.
	off := intstr.FromInt(-1)
	run := successLimitRun(f, &off)
	status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{})
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
	assert.Equal(t, "Metric \"check\" assessed Failed due to consecutiveSuccess (1) < consecutiveSuccessLimit (2)", message)
	assert.Equal(t, v1alpha1.RunSummary{Count: 1, Failed: 1}, run.Status.RunSummary)

	// With a failureLimit that was kept, the metric is inconclusive.
	kept := intstr.FromInt(1)
	run = successLimitRun(f, &kept)
	status, message = c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{})
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, status)
	assert.Equal(t, "Metric \"check\" assessed Inconclusive due to consecutiveSuccess (1) < consecutiveSuccessLimit (2)", message)
	assert.Equal(t, v1alpha1.RunSummary{Count: 1, Inconclusive: 1}, run.Status.RunSummary)

	// The same metric in dry-run mode: the run succeeds, and the dry-run
	// summary and the message of the metric say what the metric did.
	run = successLimitRun(f, &off)
	status, _ = c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{"check": true})
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, v1alpha1.RunSummary{}, run.Status.RunSummary)
	if assert.NotNil(t, run.Status.DryRunSummary) {
		assert.Equal(t, v1alpha1.RunSummary{Count: 1, Failed: 1}, *run.Status.DryRunSummary)
	}
	assert.Equal(t, "Metric assessed Failed due to consecutiveSuccess (1) < consecutiveSuccessLimit (2)", run.Status.MetricResults[0].Message)
}

func TestConsecutiveSuccessLimitNotReachedMessage(t *testing.T) {
	two := intstr.FromInt(2)
	zero := intstr.FromInt(0)
	withLimit := v1alpha1.Metric{Name: "check", ConsecutiveSuccessLimit: &two}
	one := v1alpha1.MetricResult{ConsecutiveSuccess: 1}

	assert.Equal(t, "consecutiveSuccess (1) < consecutiveSuccessLimit (2)", consecutiveSuccessLimitNotReachedMessage(withLimit, one, v1alpha1.AnalysisPhaseFailed))
	assert.Equal(t, "consecutiveSuccess (1) < consecutiveSuccessLimit (2)", consecutiveSuccessLimitNotReachedMessage(withLimit, one, v1alpha1.AnalysisPhaseInconclusive))
	// Nothing to say of a metric that succeeded or ended in an error, of one that reached
	// the limit, and of one that has none.
	assert.Empty(t, consecutiveSuccessLimitNotReachedMessage(withLimit, one, v1alpha1.AnalysisPhaseSuccessful))
	assert.Empty(t, consecutiveSuccessLimitNotReachedMessage(withLimit, one, v1alpha1.AnalysisPhaseError))
	assert.Empty(t, consecutiveSuccessLimitNotReachedMessage(withLimit, v1alpha1.MetricResult{ConsecutiveSuccess: 2}, v1alpha1.AnalysisPhaseFailed))
	assert.Empty(t, consecutiveSuccessLimitNotReachedMessage(v1alpha1.Metric{Name: "check"}, one, v1alpha1.AnalysisPhaseFailed))
	assert.Empty(t, consecutiveSuccessLimitNotReachedMessage(v1alpha1.Metric{Name: "check", ConsecutiveSuccessLimit: &zero}, one, v1alpha1.AnalysisPhaseFailed))
}
