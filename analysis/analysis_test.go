package analysis

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/metric"
	"github.com/argoproj/argo-rollouts/metricproviders/mocks"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/uuid"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

func timePtr(t metav1.Time) *metav1.Time {
	return &t
}

func newMeasurement(status v1alpha1.AnalysisPhase) v1alpha1.Measurement {
	now := metav1.Now()
	return v1alpha1.Measurement{
		Phase:      status,
		Value:      "100",
		StartedAt:  &now,
		FinishedAt: &now,
	}
}

func newRun() *v1alpha1.AnalysisRun {
	return &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "metric1",
					Interval: "60s",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
				{
					Name:     "metric2",
					Interval: "60s",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "metric1",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Value:      "1",
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
				{
					Name: "metric2",
					Measurements: []v1alpha1.Measurement{
						{
							Value:      "2",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						},
						{
							Value:      "3",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
						},
					},
				},
			},
		},
	}
}

// newTerminatingRun returns a run which is terminating because of the given status
func newTerminatingRun(status v1alpha1.AnalysisPhase, isDryRun bool) *v1alpha1.AnalysisRun {
	var dryRunArray []v1alpha1.DryRun
	if isDryRun {
		dryRunArray = append(dryRunArray, v1alpha1.DryRun{MetricName: "run-forever"})
		dryRunArray = append(dryRunArray, v1alpha1.DryRun{MetricName: "failed-metric"})
	}
	run := v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "run-forever",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
				{
					Name: "failed-metric",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
			DryRun: dryRunArray,
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:   "run-forever",
					DryRun: isDryRun,
					Phase:  v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Phase:     v1alpha1.AnalysisPhaseRunning,
						StartedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
				{
					Name:   "failed-metric",
					Count:  1,
					DryRun: isDryRun,
					Measurements: []v1alpha1.Measurement{{
						Phase:      status,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}
	run.Status.MetricResults[1].Phase = status
	switch status {
	case v1alpha1.AnalysisPhaseFailed:
		run.Status.MetricResults[1].Failed = 1
	case v1alpha1.AnalysisPhaseInconclusive:
		run.Status.MetricResults[1].Inconclusive = 1
	case v1alpha1.AnalysisPhaseError:
		run.Status.MetricResults[1].Error = 1
		run.Status.MetricResults[1].Measurements = []v1alpha1.Measurement{{
			Phase:      v1alpha1.AnalysisPhaseError,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-120 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-120 * time.Second))),
		}}
	}
	return &run
}

func TestGenerateMetricTasksInterval(t *testing.T) {
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:     "success-rate",
				Interval: "60s",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-50 * time.Second))),
					FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-50 * time.Second))),
				}},
			}},
		},
	}
	{
		// ensure we don't take measurements when within the interval
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 0, len(tasks))
	}
	{
		// ensure we do take measurements when outside interval
		successRate := run.Status.MetricResults[0]
		successRate.Measurements[0].StartedAt = timePtr(metav1.NewTime(time.Now().Add(-61 * time.Second)))
		successRate.Measurements[0].FinishedAt = timePtr(metav1.NewTime(time.Now().Add(-61 * time.Second)))
		run.Status.MetricResults[0] = successRate
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
	}
}

func TestGenerateMetricTasksFailing(t *testing.T) {
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "success-rate",
				},
				{
					Name: "latency",
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "latency",
				Phase: v1alpha1.AnalysisPhaseFailed,
			}},
		},
	}
	// ensure we don't perform more measurements when one result already failed
	tasks := generateMetricTasks(run, run.Spec.Metrics)
	assert.Equal(t, 0, len(tasks))
	run.Status.MetricResults = nil
	// ensure we schedule tasks when no results are failed
	tasks = generateMetricTasks(run, run.Spec.Metrics)
	assert.Equal(t, 2, len(tasks))
}

func TestGenerateMetricTasksNoIntervalOrCount(t *testing.T) {
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "success-rate",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Count: 1,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-50 * time.Second))),
					FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-50 * time.Second))),
				}},
			}},
		},
	}
	{
		// ensure we don't take measurement when result count indicates we completed
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 0, len(tasks))
	}
	{
		// ensure we do take measurements when measurement has not been taken
		successRate := run.Status.MetricResults[0]
		successRate.Measurements = nil
		successRate.Count = 0
		run.Status.MetricResults[0] = successRate
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
	}
}

func TestGenerateMetricTasksIncomplete(t *testing.T) {
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "success-rate",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Value:     "99",
					Phase:     v1alpha1.AnalysisPhaseSuccessful,
					StartedAt: timePtr(metav1.NewTime(time.Now().Add(-50 * time.Second))),
				}},
			}},
		},
	}
	{
		// ensure we don't take measurement when interval is not specified and we already took measurement
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
		assert.NotNil(t, tasks[0].incompleteMeasurement)
	}
}

func TestGenerateMetricTasksHonorInitialDelay(t *testing.T) {
	now := metav1.Now()
	nowMinus10 := metav1.NewTime(now.Add(-10 * time.Second))
	nowMinus20 := metav1.NewTime(now.Add(-20 * time.Second))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					InitialDelay: "20s",
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
		},
	}
	{
		// ensure we don't take measurement for metrics with start delays when no startAt is set
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 0, len(tasks))
	}
	{
		run.Status.StartedAt = &nowMinus10
		// ensure we don't take measurement for metrics with start delays where we haven't waited the start delay
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 0, len(tasks))
	}
	{
		run.Status.StartedAt = &nowMinus20
		// ensure we do take measurement for metrics with start delays where we have waited the start delay
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
	}
	{
		run.Spec.Metrics[0].InitialDelay = "invalid-start-delay"
		// ensure we don't take measurement for metrics with invalid start delays
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 0, len(tasks))
	}
}

func TestGenerateMetricTasksHonorResumeAt(t *testing.T) {
	now := metav1.Now()
	nowMinus50 := metav1.NewTime(now.Add(-50 * time.Second))
	nowMinus10 := metav1.NewTime(now.Add(-10 * time.Second))
	nowPlus10 := metav1.NewTime(now.Add(10 * time.Second))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "success-rate",
				},
				{
					Name: "success-rate2",
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "success-rate",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Value:     "99",
						Phase:     v1alpha1.AnalysisPhaseSuccessful,
						StartedAt: &nowMinus50,
						ResumeAt:  &nowPlus10,
					}},
				}, {
					Name:  "success-rate2",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Value:     "99",
						Phase:     v1alpha1.AnalysisPhaseSuccessful,
						StartedAt: &nowMinus50,
						ResumeAt:  &nowMinus10,
					}},
				},
			},
		},
	}
	{
		// ensure we don't take measurement when resumeAt has not passed
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
		assert.Equal(t, "success-rate2", tasks[0].metric.Name)
	}
}

// TestGenerateMetricTasksError ensures we generate a task when have a measurement which was errored

func TestGenerateMetricTasksError(t *testing.T) {
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "success-rate",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Error: 1,
				Measurements: []v1alpha1.Measurement{{
					Phase:      v1alpha1.AnalysisPhaseError,
					StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-120 * time.Second))),
					FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-120 * time.Second))),
				}},
			}},
		},
	}
	{
		run := run.DeepCopy()
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
	}
	{
		run := run.DeepCopy()
		run.Spec.Metrics[0].Interval = "5m"
		tasks := generateMetricTasks(run, run.Spec.Metrics)
		assert.Equal(t, 1, len(tasks))
	}
}

func TestAssessRunStatus(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "latency",
				},
				{
					Name: "success-rate",
				},
			},
		},
	}
	{
		// ensure if one metric is still running, entire run is still running
		run.Status = v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "latency",
					Phase: v1alpha1.AnalysisPhaseSuccessful,
				},
				{
					Name:  "success-rate",
					Phase: v1alpha1.AnalysisPhaseRunning,
				},
			},
		}
		status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{})
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, status)
		assert.Equal(t, "", message)
	}
	{
		// ensure we take the worst of the completed metrics
		run.Status = v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "latency",
					Phase: v1alpha1.AnalysisPhaseSuccessful,
				},
				{
					Name:  "success-rate",
					Phase: v1alpha1.AnalysisPhaseFailed,
				},
			},
		}
		status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{})
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
		assert.Equal(t, "", message)
	}
}

// TestAssessRunStatusUpdateResult ensures we update the metricresult status properly
// based on latest measurements
func TestAssessRunStatusUpdateResult(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "sleep-infinity",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
				{
					Name: "fail-after-30",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "sleep-infinity",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Phase:     v1alpha1.AnalysisPhaseRunning,
						StartedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
				{
					Name:   "fail-after-30",
					Count:  1,
					Failed: 1,
					Phase:  v1alpha1.AnalysisPhaseRunning, // This should flip to Failed
					Measurements: []v1alpha1.Measurement{{
						Phase:      v1alpha1.AnalysisPhaseFailed,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}
	status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{})
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, status)
	assert.Equal(t, "", message)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, run.Status.MetricResults[1].Phase)
}

func TestAssessMetricStatusNoMeasurements(t *testing.T) {
	// no measurements yet taken
	metric := v1alpha1.Metric{
		Name: "success-rate",
	}
	result := v1alpha1.MetricResult{
		Measurements: nil,
	}
	assert.Equal(t, v1alpha1.AnalysisPhasePending, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))
}

func TestAssessMetricStatusInFlightMeasurement(t *testing.T) {
	// in-flight measurement
	metric := v1alpha1.Metric{
		Name: "success-rate",
	}
	result := v1alpha1.MetricResult{
		Measurements: []v1alpha1.Measurement{
			{
				Value:      "99",
				Phase:      v1alpha1.AnalysisPhaseSuccessful,
				StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
				FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			},
			{
				Value:     "99",
				Phase:     v1alpha1.AnalysisPhaseRunning,
				StartedAt: timePtr(metav1.NewTime(time.Now())),
			},
		},
	}
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, true))
}
func TestAssessMetricStatusFailureLimit(t *testing.T) { // max failures
	failureLimit := intstr.FromInt(2)
	metric := v1alpha1.Metric{
		Name:         "success-rate",
		FailureLimit: &failureLimit,
		Interval:     "60s",
	}
	result := v1alpha1.MetricResult{
		Failed: 3,
		Count:  3,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseFailed,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))
	newFailureLimit := intstr.FromInt(3)
	metric.FailureLimit = &newFailureLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))
}

func TestAssessMetricStatusConsecutiveSuccessLimit(t *testing.T) {
	failureLimit := intstr.FromInt(-1)
	consecutiveSuccessLimit := intstr.FromInt(3)
	metric := v1alpha1.Metric{
		Name:                    "success-rate",
		ConsecutiveSuccessLimit: &consecutiveSuccessLimit,
		FailureLimit:            &failureLimit,
		Interval:                "60s",
	}
	result := v1alpha1.MetricResult{
		Failed:             3,
		Successful:         4,
		ConsecutiveSuccess: 3,
		Count:              7,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseFailed,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}

	/////////////////////////////////////////////////////////////////////////
	// For indefinite analysis (count is not set)

	// When ConsecutiveSuccess == ConsecutiveSuccessLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	// When ConsecutiveSuccess < ConsecutiveSuccessLimit
	consecutiveSuccessLimit = intstr.FromInt(5)
	metric.ConsecutiveSuccessLimit = &consecutiveSuccessLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	/////////////////////////////////////////////////////////////////////////
	// For limited analysis (count is >= 1)

	/// When metric.Count is reached
	metricCount := intstr.FromInt(7)
	metric.Count = &metricCount

	//// ConsecutiveSuccess=3 < ConsecutiveSuccessLimit=5
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	//// ConsecutiveSuccess = ConsecutiveSuccessLimit = 3
	consecutiveSuccessLimit = intstr.FromInt(3)
	metric.ConsecutiveSuccessLimit = &consecutiveSuccessLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	/// When metric.Count is not reached
	metricCount = intstr.FromInt(9)
	metric.Count = &metricCount

	//// ConsecutiveSuccess = ConsecutiveSuccessLimit = 3
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	//// ConsecutiveSuccess=3 < ConsecutiveSuccessLimit=5
	consecutiveSuccessLimit = intstr.FromInt(5)
	metric.ConsecutiveSuccessLimit = &consecutiveSuccessLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))
}

func TestAssessMetricStatusFailureLimitAndConsecutiveSuccessLimit(t *testing.T) {
	failureLimit := intstr.FromInt(4)
	consecutiveSuccessLimit := intstr.FromInt(4)
	metric := v1alpha1.Metric{
		Name:                    "success-rate",
		ConsecutiveSuccessLimit: &consecutiveSuccessLimit,
		FailureLimit:            &failureLimit,
		Interval:                "60s",
	}
	result := v1alpha1.MetricResult{
		Failed:             3,
		Successful:         4,
		ConsecutiveSuccess: 3,
		Count:              7,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseFailed,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}

	/////////////////////////////////////////////////////////////////////////
	// For indefinite analysis (count is not set)

	// FailureLimit is not violated and consecutiveSuccessLimit not yet satisfied.
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	// FailureLimit is violated and consecutiveSuccessLimit is not yet satisfied.
	result.Failed = 5
	result.Successful = 9
	result.Count = 9
	result.ConsecutiveSuccess = 0
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	// FailureLimit is not violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 3
	result.Successful = 5
	result.Count = 8
	result.ConsecutiveSuccess = 4
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	// FailureLimit is violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 5
	result.Successful = 5
	result.Count = 10
	result.ConsecutiveSuccess = 4
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	/////////////////////////////////////////////////////////////////////////
	// For limited analysis (count is >= 1)
	metricCount := intstr.FromInt(10)
	metric.Count = &metricCount

	/// When metric.Count is reached

	//// FailureLimit is not violated and consecutiveSuccessLimit not yet satisfied.
	result.Failed = 4
	result.Successful = 6
	result.Count = 10
	result.ConsecutiveSuccess = 3

	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, assessMetricStatus(metric, result, true))

	//// FailureLimit is violated and consecutiveSuccessLimit is not yet satisfied.
	result.Failed = 5
	result.Successful = 5
	result.Count = 10
	result.ConsecutiveSuccess = 3

	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	//// FailureLimit is not violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 4
	result.Successful = 6
	result.Count = 10
	result.ConsecutiveSuccess = 4

	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	//// FailureLimit is violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 5
	result.Successful = 5
	result.Count = 10
	result.ConsecutiveSuccess = 4

	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	/// When metric.Count is not yet reached

	//// FailureLimit is not violated and consecutiveSuccessLimit not yet satisfied.
	result.Failed = 3
	result.Successful = 5
	result.Count = 8
	result.ConsecutiveSuccess = 3

	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	//// FailureLimit is violated and consecutiveSuccessLimit is not yet satisfied.
	result.Failed = 5
	result.Successful = 3
	result.Count = 8
	result.ConsecutiveSuccess = 3

	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))

	//// FailureLimit is not violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 3
	result.Successful = 5
	result.Count = 8
	result.ConsecutiveSuccess = 4

	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))

	//// FailureLimit is violated and consecutiveSuccessLimit is satisfied.
	result.Failed = 5
	result.Successful = 4
	result.Count = 9
	result.ConsecutiveSuccess = 4

	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, assessMetricStatus(metric, result, true))
}

func TestAssessMetricStatusInconclusiveLimit(t *testing.T) {
	inconclusiveLimit := intstr.FromInt(2)
	metric := v1alpha1.Metric{
		Name:              "success-rate",
		InconclusiveLimit: &inconclusiveLimit,
		Interval:          "60s",
	}
	result := v1alpha1.MetricResult{
		Inconclusive: 3,
		Count:        3,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseInconclusive,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, assessMetricStatus(metric, result, true))
	newInconclusiveLimit := intstr.FromInt(3)
	metric.InconclusiveLimit = &newInconclusiveLimit
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))
}

func TestAssessMetricStatusConsecutiveErrors(t *testing.T) {
	metric := v1alpha1.Metric{
		Name:     "success-rate",
		Interval: "60s",
	}
	result := v1alpha1.MetricResult{
		ConsecutiveError: 5,
		Count:            5,
		Measurements: []v1alpha1.Measurement{{
			Phase:      v1alpha1.AnalysisPhaseError,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}
	assert.Equal(t, v1alpha1.AnalysisPhaseError, assessMetricStatus(metric, result, false))
	assert.Equal(t, v1alpha1.AnalysisPhaseError, assessMetricStatus(metric, result, true))
	result.ConsecutiveError = 4
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, true))
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, assessMetricStatus(metric, result, false))
}

func TestAssessMetricStatusCountReached(t *testing.T) {
	count := intstr.FromInt(10)
	metric := v1alpha1.Metric{
		Name:  "success-rate",
		Count: &count,
	}
	result := v1alpha1.MetricResult{
		Successful: 10,
		Count:      10,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseSuccessful,
			StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
			FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
		}},
	}
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, assessMetricStatus(metric, result, false))
	result.Successful = 5
	result.Inconclusive = 5
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, assessMetricStatus(metric, result, false))
}

func TestCalculateNextReconcileTimeInterval(t *testing.T) {
	now := metav1.Now()
	nowMinus30 := metav1.NewTime(now.Add(time.Second * -30))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:     "success-rate",
				Interval: "60s",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					StartedAt:  &nowMinus30,
					FinishedAt: &nowMinus30,
				}},
			}},
		},
	}
	// ensure we requeue at correct interval
	assert.Equal(t, now.Add(time.Second*30), *calculateNextReconcileTime(run, run.Spec.Metrics))
	// when in-flight is not set, we do not requeue
	run.Status.MetricResults[0].Measurements[0].FinishedAt = nil
	run.Status.MetricResults[0].Measurements[0].Phase = v1alpha1.AnalysisPhaseRunning
	assert.Nil(t, calculateNextReconcileTime(run, run.Spec.Metrics))
	// do not queue completed metrics
	nowMinus120 := metav1.NewTime(now.Add(time.Second * -120))
	run.Status.MetricResults[0] = v1alpha1.MetricResult{
		Phase: v1alpha1.AnalysisPhaseSuccessful,
		Measurements: []v1alpha1.Measurement{{
			Value:      "99",
			Phase:      v1alpha1.AnalysisPhaseSuccessful,
			StartedAt:  &nowMinus120,
			FinishedAt: &nowMinus120,
		}},
	}
	assert.Nil(t, calculateNextReconcileTime(run, run.Spec.Metrics))
}

func TestCalculateNextReconcileTimeInitialDelay(t *testing.T) {
	now := metav1.Now()
	nowMinus30 := metav1.NewTime(now.Add(time.Second * -30))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "success-rate",
					Interval: "60s",
				},
				{
					Name:         "start-delay",
					Interval:     "60s",
					InitialDelay: "40s",
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:     v1alpha1.AnalysisPhaseRunning,
			StartedAt: &nowMinus30,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					StartedAt:  &nowMinus30,
					FinishedAt: &nowMinus30,
				}},
			}},
		},
	}
	// ensure we requeue after start delay
	assert.Equal(t, now.Add(time.Second*10), *calculateNextReconcileTime(run, run.Spec.Metrics))
	run.Spec.Metrics[1].InitialDelay = "not-valid-start-delay"
	// skip invalid start delay and use the other metrics next reconcile time
	assert.Equal(t, now.Add(time.Second*30), *calculateNextReconcileTime(run, run.Spec.Metrics))

}

func TestCalculateNextReconcileTimeNoInterval(t *testing.T) {
	now := metav1.Now()
	count := intstr.FromInt(1)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:  "success-rate",
				Count: &count,
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseSuccessful,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					StartedAt:  &now,
					FinishedAt: &now,
				}},
			}},
		},
	}
	assert.Nil(t, calculateNextReconcileTime(run, run.Spec.Metrics))
}

func TestCalculateNextReconcileEarliestMetric(t *testing.T) {
	now := metav1.Now()
	nowMinus30 := metav1.NewTime(now.Add(time.Second * -30))
	nowMinus50 := metav1.NewTime(now.Add(time.Second * -50))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "success-rate",
					Interval: "60s",
				},
				{
					Name:     "latency",
					Interval: "60s",
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "success-rate",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Value:      "99",
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  &nowMinus30,
						FinishedAt: &nowMinus30,
					}},
				},
				{
					Name:  "latency",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Value:      "1",
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  &nowMinus50,
						FinishedAt: &nowMinus50,
					}},
				},
			},
		},
	}
	// ensure we requeue at correct interval
	assert.Equal(t, now.Add(time.Second*10), *calculateNextReconcileTime(run, run.Spec.Metrics))
}

func TestCalculateNextReconcileHonorResumeAt(t *testing.T) {
	now := metav1.Now()
	nowMinus30 := metav1.NewTime(now.Add(time.Second * -30))
	nowPlus10 := metav1.NewTime(now.Add(time.Second * 10))
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:     "success-rate",
				Interval: "60s",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Value:     "99",
					Phase:     v1alpha1.AnalysisPhaseSuccessful,
					StartedAt: &nowMinus30,
					ResumeAt:  &nowPlus10,
				}},
			}},
		},
	}
	// ensure we requeue at correct interval
	assert.Equal(t, now.Add(time.Second*10), *calculateNextReconcileTime(run, run.Spec.Metrics))
}

// TestCalculateNextReconcileUponError ensure we requeue at error interval when we error

func TestCalculateNextReconcileUponError(t *testing.T) {
	now := metav1.Now()
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "success-rate",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "success-rate",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Error: 1,
				Measurements: []v1alpha1.Measurement{{
					Value:      "99",
					Phase:      v1alpha1.AnalysisPhaseError,
					StartedAt:  &now,
					FinishedAt: &now,
				}},
			}},
		},
	}
	{
		run := run.DeepCopy()
		assert.Equal(t, now.Add(DefaultErrorRetryInterval), *calculateNextReconcileTime(run, run.Spec.Metrics))
	}
	{
		run := run.DeepCopy()
		run.Spec.Metrics[0].Interval = "5m"
		assert.Equal(t, now.Add(DefaultErrorRetryInterval), *calculateNextReconcileTime(run, run.Spec.Metrics))
	}
}

func TestReconcileAnalysisRunInitial(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:     "success-rate",
				Interval: "60s",
				Provider: v1alpha1.MetricProvider{
					Prometheus: &v1alpha1.PrometheusMetric{},
				},
			}},
		},
	}
	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
	{
		newRun := c.reconcileAnalysisRun(run)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, newRun.Status.MetricResults[0].Phase)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, newRun.Status.Phase)
		assert.Equal(t, 1, len(newRun.Status.MetricResults[0].Measurements))
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Measurements[0].Phase)
	}
	{
		// now set count to one and run should be completed immediately
		newCount := intstr.FromInt(1)
		run.Spec.Metrics[0].Count = &newCount
		newRun := c.reconcileAnalysisRun(run)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Phase)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
		assert.Equal(t, 1, len(newRun.Status.MetricResults[0].Measurements))
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Measurements[0].Phase)
	}
	{
		// run should complete immediately if both count and interval are omitted
		count := intstr.FromInt(0)
		run.Spec.Metrics[0].Count = &count
		run.Spec.Metrics[0].Interval = ""
		newRun := c.reconcileAnalysisRun(run)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Phase)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
		assert.Equal(t, 1, len(newRun.Status.MetricResults[0].Measurements))
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Measurements[0].Phase)
	}
}

func TestReconcileAnalysisRunInvalid(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "success-rate",
			}},
		},
	}
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
}

// TestReconcileAnalysisRunTerminateSiblingAfterFail verifies we terminate a metric when we assess
// a sibling has already Failed
func TestReconcileAnalysisRunTerminateSiblingAfterFail(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	// mocks terminate to cancel the in-progress measurement
	f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseInconclusive), nil)

	for _, status := range []v1alpha1.AnalysisPhase{v1alpha1.AnalysisPhaseFailed, v1alpha1.AnalysisPhaseInconclusive, v1alpha1.AnalysisPhaseError} {
		run := newTerminatingRun(status, false)
		newRun := c.reconcileAnalysisRun(run)

		assert.Equal(t, status, newRun.Status.Phase)
		assert.Equal(t, status, newRun.Status.MetricResults[1].Phase)
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, newRun.Status.MetricResults[0].Phase)
		// ensure the in-progress measurement is now terminated
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, newRun.Status.MetricResults[0].Measurements[0].Phase)
		assert.NotNil(t, newRun.Status.MetricResults[0].Measurements[0].FinishedAt)
		assert.Equal(t, "Metric Terminated", newRun.Status.MetricResults[0].Message)
		assert.Equal(t, "Metric Terminated", newRun.Status.MetricResults[0].Measurements[0].Message)
	}
}

func TestReconcileAnalysisRunResumeInProgress(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name: "test",
				Provider: v1alpha1.MetricProvider{
					Job: &v1alpha1.JobMetric{},
				},
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{{
				Name:  "test",
				Phase: v1alpha1.AnalysisPhaseRunning,
				Measurements: []v1alpha1.Measurement{{
					Phase:     v1alpha1.AnalysisPhaseRunning,
					StartedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
				}},
			}},
		},
	}

	// mocks resume to complete the in-progress measurement
	f.provider.On("Resume", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)

	newRun := c.reconcileAnalysisRun(&run)

	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Phase)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.MetricResults[0].Measurements[0].Phase)
	assert.NotNil(t, newRun.Status.MetricResults[0].Measurements[0].FinishedAt)
}

// TestRunMeasurementsResetConsecutiveErrorCounter verifies we reset the metric consecutiveError counter
// when metric measures success, failed, or inconclusive.
func TestRunMeasurementsResetConsecutiveErrorCounter(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	//for _, status := range []v1alpha1.AnalysisPhase{v1alpha1.AnalysisPhaseSuccessful, v1alpha1.AnalysisPhaseInconclusive, v1alpha1.AnalysisPhaseFailed, v1alpha1.AnalysisPhaseError} {
	for _, status := range []v1alpha1.AnalysisPhase{v1alpha1.AnalysisPhaseError} {
		run := v1alpha1.AnalysisRun{
			Spec: v1alpha1.AnalysisRunSpec{
				Metrics: []v1alpha1.Metric{{
					Name: "test",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				}},
			},
			Status: v1alpha1.AnalysisRunStatus{
				Phase: v1alpha1.AnalysisPhaseRunning,
				MetricResults: []v1alpha1.MetricResult{{
					Name:             "test",
					Phase:            v1alpha1.AnalysisPhaseRunning,
					ConsecutiveError: 4,
					Count:            4,
					Error:            4,
				}},
			},
		}
		f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(status), nil)

		newRun := c.reconcileAnalysisRun(&run)
		if status == v1alpha1.AnalysisPhaseError {
			assert.Equal(t, int32(5), newRun.Status.MetricResults[0].ConsecutiveError)
			assert.Equal(t, int32(5), newRun.Status.MetricResults[0].Error)
			assert.Equal(t, int32(4), newRun.Status.MetricResults[0].Count)
		} else {
			assert.Equal(t, int32(0), newRun.Status.MetricResults[0].ConsecutiveError)
			assert.Equal(t, int32(4), newRun.Status.MetricResults[0].Error)
			assert.Equal(t, int32(5), newRun.Status.MetricResults[0].Count)
		}
	}
}

// TestTrimMeasurementHistory verifies we trim the measurement list appropriately to the correct length
// and retain the newest measurements
func TestTrimMeasurementHistory(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	f.provider.On("GarbageCollect", mock.Anything, mock.Anything, mock.Anything).Return(nil)

	{
		run := newRun()
		err := c.garbageCollectMeasurements(run, map[string]*v1alpha1.MeasurementRetention{}, 2)
		assert.Nil(t, err)
		assert.Len(t, run.Status.MetricResults[0].Measurements, 1)
		assert.Equal(t, "1", run.Status.MetricResults[0].Measurements[0].Value)
		assert.Len(t, run.Status.MetricResults[1].Measurements, 2)
		assert.Equal(t, "2", run.Status.MetricResults[1].Measurements[0].Value)
		assert.Equal(t, "3", run.Status.MetricResults[1].Measurements[1].Value)
	}
	{
		run := newRun()
		err := c.garbageCollectMeasurements(run, map[string]*v1alpha1.MeasurementRetention{}, 1)
		assert.Nil(t, err)
		assert.Len(t, run.Status.MetricResults[0].Measurements, 1)
		assert.Equal(t, "1", run.Status.MetricResults[0].Measurements[0].Value)
		assert.Len(t, run.Status.MetricResults[1].Measurements, 1)
		assert.Equal(t, "3", run.Status.MetricResults[1].Measurements[0].Value)
	}
	{
		run := newRun()
		var measurementRetentionMetricsMap = map[string]*v1alpha1.MeasurementRetention{}
		measurementRetentionMetricsMap["metric2"] = &v1alpha1.MeasurementRetention{MetricName: "*", Limit: 2}
		err := c.garbageCollectMeasurements(run, measurementRetentionMetricsMap, 1)
		assert.Nil(t, err)
		assert.Len(t, run.Status.MetricResults[0].Measurements, 1)
		assert.Equal(t, "1", run.Status.MetricResults[0].Measurements[0].Value)
		assert.Len(t, run.Status.MetricResults[1].Measurements, 2)
		assert.Equal(t, "2", run.Status.MetricResults[1].Measurements[0].Value)
		assert.Equal(t, "3", run.Status.MetricResults[1].Measurements[1].Value)
	}
	{
		run := newRun()
		var measurementRetentionMetricsMap = map[string]*v1alpha1.MeasurementRetention{}
		measurementRetentionMetricsMap["metric2"] = &v1alpha1.MeasurementRetention{MetricName: "metric2", Limit: 2}
		err := c.garbageCollectMeasurements(run, measurementRetentionMetricsMap, 1)
		assert.Nil(t, err)
		assert.Len(t, run.Status.MetricResults[0].Measurements, 1)
		assert.Equal(t, "1", run.Status.MetricResults[0].Measurements[0].Value)
		assert.Len(t, run.Status.MetricResults[1].Measurements, 2)
		assert.Equal(t, "2", run.Status.MetricResults[1].Measurements[0].Value)
		assert.Equal(t, "3", run.Status.MetricResults[1].Measurements[1].Value)
	}
}

func TestGarbageCollectArgResolution(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	c.newProvider = func(logCtx log.Entry, namespace string, metric v1alpha1.Metric) (metric.Provider, error) {
		assert.Equal(t, "https://prometheus.kubeaddons:8080", metric.Provider.Prometheus.Address)
		return f.provider, nil
	}

	f.provider.On("GarbageCollect", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "metric1",
					Interval: "60s",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{
							Address: "https://prometheus.kubeaddons:{{args.port}}",
						},
					},
				},
				{
					Name:     "metric2",
					Interval: "60s",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{
							Address: "https://prometheus.kubeaddons:{{args.port}}",
						},
					},
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "metric1",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{
						{
							Value:      "1",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						},
						{
							Value:      "2",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						},
					},
				},
				{
					Name: "metric2",
					Measurements: []v1alpha1.Measurement{
						{
							Value:      "2",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						},
						{
							Value:      "3",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
						},
						{
							Value:      "4",
							Phase:      v1alpha1.AnalysisPhaseSuccessful,
							StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
							FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-30 * time.Second))),
						},
					},
				},
			},
		},
	}
	run.Spec.Args = append(run.Spec.Args, v1alpha1.Argument{
		Name:  "port",
		Value: ptr.To[string]("8080"),
	})
	var measurementRetentionMetricsMap = map[string]*v1alpha1.MeasurementRetention{}
	measurementRetentionMetricsMap["metric2"] = &v1alpha1.MeasurementRetention{MetricName: "metric2", Limit: 2}
	err := c.garbageCollectMeasurements(run, measurementRetentionMetricsMap, 1)
	assert.Nil(t, err)
	assert.Len(t, run.Status.MetricResults[0].Measurements, 1)
	assert.Equal(t, "2", run.Status.MetricResults[0].Measurements[0].Value)
	assert.Len(t, run.Status.MetricResults[1].Measurements, 2)
	assert.Equal(t, "3", run.Status.MetricResults[1].Measurements[0].Value)
	assert.Equal(t, "4", run.Status.MetricResults[1].Measurements[1].Value)
}

func TestResolveMetricArgsUnableToSubstitute(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	// Dry-Run or not if the args resolution fails then we should fail the analysis
	for _, isDryRun := range [3]bool{false, true, false} {
		var dryRunArray []v1alpha1.DryRun
		if isDryRun {
			dryRunArray = append(dryRunArray, v1alpha1.DryRun{MetricName: "*"})
		}
		run := &v1alpha1.AnalysisRun{
			Spec: v1alpha1.AnalysisRunSpec{
				Metrics: []v1alpha1.Metric{{
					Name:             "rate",
					SuccessCondition: "{{args.does-not-exist}}",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{
							Query: "{{args.metric-name}}",
						},
					},
				}},
				DryRun: dryRunArray,
			},
		}
		newRun := c.reconcileAnalysisRun(run)
		assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
		assert.Equal(t, "Unable to resolve metric arguments: failed to resolve {{args.metric-name}}", newRun.Status.Message)
	}
}

func TestGetMetadataIsCalled(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	arg := "success-rate"
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{
				{
					Name:  "metric-name",
					Value: &arg,
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "rate",
				SuccessCondition: "result[0] > 0",
				Provider: v1alpha1.MetricProvider{
					Prometheus: &v1alpha1.PrometheusMetric{
						Query: "{{args.metric-name}}",
					},
				},
			}},
		},
	}
	metricMetadata := map[string]string{"foo": "bar"}
	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(metricMetadata, nil)
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.Equal(t, metricMetadata, newRun.Status.MetricResults[0].Metadata)
}

// TestSecretContentReferenceSuccess verifies that secret arguments are properly resolved
func TestSecretContentReferenceSuccess(t *testing.T) {
	f := newFixture(t)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-metric-secret",
			Namespace: metav1.NamespaceDefault,
		},
		Data: map[string][]byte{
			"apikey": []byte("12345"),
		},
	}
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), secret, metav1.CreateOptions{})
	argName := "apikey"
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{{
				Name: argName,
				ValueFrom: &v1alpha1.ValueFrom{
					SecretKeyRef: &v1alpha1.SecretKeyRef{
						Name: "web-metric-secret",
						Key:  "apikey",
					},
				},
			}},
			Metrics: []v1alpha1.Metric{{
				Name: "rate",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{
						Headers: []v1alpha1.WebMetricHeader{{
							Key:   "apikey",
							Value: "{{args.apikey}}",
						}},
					},
				},
			}},
		},
	}
	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
}

// TestSecretContentReferenceProviderError verifies that secret values are redacted in logs
func TestSecretContentReferenceProviderError(t *testing.T) {
	buf := bytes.NewBufferString("")
	log.SetOutput(buf)
	f := newFixture(t)
	secretName, secretKey, secretValue := "web-metric-secret", "apikey", "12345"
	arg := "success-rate"
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: metav1.NamespaceDefault,
		},
		Data: map[string][]byte{
			secretKey: []byte(secretValue),
		},
	}
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), secret, metav1.CreateOptions{})
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{
				{
					Name: "secret",
					ValueFrom: &v1alpha1.ValueFrom{
						SecretKeyRef: &v1alpha1.SecretKeyRef{
							Name: secretName,
							Key:  secretKey,
						},
					},
				},
				{
					Name:  "metric-name",
					Value: &arg,
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "rate",
				SuccessCondition: "result > {{args.metric-name}}",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{
						Headers: []v1alpha1.WebMetricHeader{{
							Key:   "apikey",
							Value: "{{args.secret}}",
						}},
					},
				},
			}},
		},
	}

	error := fmt.Errorf("Error with Header Value: %v", secretValue)
	expectedValue := "Error with Header Value: *****"
	measurement := newMeasurement(v1alpha1.AnalysisPhaseError)
	measurement.Message = error.Error()

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(measurement)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
	newRun := c.reconcileAnalysisRun(run)
	logMessage := buf.String()

	assert.Equal(t, expectedValue, newRun.Status.MetricResults[0].Measurements[0].Message)
	assert.False(t, strings.Contains(logMessage, "12345"))
	assert.True(t, strings.Contains(logMessage, "*****"))
}

// TestSecretContentReferenceAndMultipleArgResolutionSuccess verifies that both secret and non-secret arguments are resolved properly
func TestSecretContentReferenceAndMultipleArgResolutionSuccess(t *testing.T) {
	f := newFixture(t)
	secretName, secretKey, secretValue := "web-metric-secret", "apikey", "12345"
	arg := "success-rate"
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: metav1.NamespaceDefault,
		},
		Data: map[string][]byte{
			secretKey: []byte(secretValue),
		},
	}
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), secret, metav1.CreateOptions{})
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{
				{
					Name: "secret",
					ValueFrom: &v1alpha1.ValueFrom{
						SecretKeyRef: &v1alpha1.SecretKeyRef{
							Name: secretName,
							Key:  secretKey,
						},
					},
				},
				{
					Name:  "metric-name",
					Value: &arg,
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "secret",
				SuccessCondition: "result > {{args.metric-name}}",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{
						Headers: []v1alpha1.WebMetricHeader{{
							Key:   "apikey",
							Value: "{{args.secret}}",
						}},
					},
				},
			}},
		},
	}

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{}, nil)
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
}

func TestSecretNotFound(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	args := []v1alpha1.Argument{{
		Name: "secret-does-not-exist",
		ValueFrom: &v1alpha1.ValueFrom{
			SecretKeyRef: &v1alpha1.SecretKeyRef{
				Name: "secret-does-not-exist",
			},
			//SecretKeyRef: nil,
		},
	}}
	tasks := []metricTask{{
		metric: v1alpha1.Metric{
			Name:             "metric-name",
			SuccessCondition: "{{args.secret-does-not-exist}}",
		},
		incompleteMeasurement: nil,
	}}
	_, _, err := c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	expectedErr := fmt.Sprintf("secret %s not found in namespace %s", args[0].ValueFrom.SecretKeyRef.Name, metav1.NamespaceDefault)
	assert.Equal(t, expectedErr, err.Error())
}

func TestKeyNotInSecret(t *testing.T) {
	f := newFixture(t)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "secret-name",
			Namespace: metav1.NamespaceDefault,
		},
	}
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), secret, metav1.CreateOptions{})

	args := []v1alpha1.Argument{{
		Name: "secret-wrong-key",
		ValueFrom: &v1alpha1.ValueFrom{
			SecretKeyRef: &v1alpha1.SecretKeyRef{
				Name: "secret-name",
				Key:  "key-name",
			},
		},
	}}
	tasks := []metricTask{{
		metric: v1alpha1.Metric{
			Name:             "metric-name",
			SuccessCondition: "{{args.secret-wrong-key}}",
		},
		incompleteMeasurement: nil,
	}}
	_, _, err := c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	assert.Equal(t, "key 'key-name' does not exist in secret 'secret-name'", err.Error())
}

func TestSecretResolution(t *testing.T) {
	f := newFixture(t)
	secretName, secretKey, secretData := "web-metric-secret", "apikey", "12345"
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: metav1.NamespaceDefault,
		},
		Data: map[string][]byte{
			secretKey: []byte(secretData),
		},
	}
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), secret, metav1.CreateOptions{})

	args := []v1alpha1.Argument{{
		Name: "secret",
		ValueFrom: &v1alpha1.ValueFrom{
			SecretKeyRef: &v1alpha1.SecretKeyRef{
				Name: secretName,
				Key:  secretKey,
			},
		},
	}}
	tasks := []metricTask{{
		metric: v1alpha1.Metric{
			Name:             "metric-name",
			SuccessCondition: "{{args.secret}}",
		},
		incompleteMeasurement: nil,
	}}
	metricTaskList, secretList, _ := c.resolveArgs(tasks, args, metav1.NamespaceDefault)

	assert.Equal(t, secretData, metricTaskList[0].metric.SuccessCondition)
	assert.Contains(t, secretList, secretData)
}

// TestAssessMetricFailureInconclusiveOrError verifies that assessMetricFailureInconclusiveOrError returns the correct phases and messages
// for Failed, Inconclusive, and Error metrics respectively
func TestAssessMetricFailureInconclusiveOrError(t *testing.T) {
	metric := v1alpha1.Metric{}
	result := v1alpha1.MetricResult{
		Failed: 1,
		Measurements: []v1alpha1.Measurement{{
			Phase: v1alpha1.AnalysisPhaseFailed,
		}},
	}
	phase, msg := assessMetricFailureInconclusiveOrError(metric, result)
	expectedMsg := fmt.Sprintf("failed (%d) > failureLimit (%d)", result.Failed, 0)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, phase)
	assert.Equal(t, expectedMsg, msg)
	assert.Equal(t, phase, assessMetricStatus(metric, result, true))

	result = v1alpha1.MetricResult{
		Inconclusive: 1,
		Measurements: []v1alpha1.Measurement{{
			Phase: v1alpha1.AnalysisPhaseInconclusive,
		}},
	}
	phase, msg = assessMetricFailureInconclusiveOrError(metric, result)
	expectedMsg = fmt.Sprintf("inconclusive (%d) > inconclusiveLimit (%d)", result.Inconclusive, 0)
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, phase)
	assert.Equal(t, expectedMsg, msg)
	assert.Equal(t, phase, assessMetricStatus(metric, result, true))

	result = v1alpha1.MetricResult{
		ConsecutiveError: 5, //default ConsecutiveErrorLimit for Metrics is 4
		Measurements: []v1alpha1.Measurement{{
			Phase: v1alpha1.AnalysisPhaseError,
		}},
	}
	phase, msg = assessMetricFailureInconclusiveOrError(metric, result)
	expectedMsg = fmt.Sprintf("consecutiveErrors (%d) > consecutiveErrorLimit (%d)", result.ConsecutiveError, defaults.DefaultConsecutiveErrorLimit)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, phase)
	assert.Equal(t, expectedMsg, msg)
	assert.Equal(t, phase, assessMetricStatus(metric, result, true))
}

func StartAssessRunStatusErrorMessageAnalysisPhaseFail(t *testing.T, isDryRun bool) (v1alpha1.AnalysisPhase, string, *v1alpha1.RunSummary) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := newTerminatingRun(v1alpha1.AnalysisPhaseFailed, isDryRun)
	run.Status.MetricResults[0].Phase = v1alpha1.AnalysisPhaseSuccessful
	status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{"run-forever": isDryRun, "failed-metric": isDryRun})
	return status, message, run.Status.DryRunSummary
}

func TestAssessRunStatusErrorMessageAnalysisPhaseFail(t *testing.T) {
	status, message, dryRunSummary := StartAssessRunStatusErrorMessageAnalysisPhaseFail(t, false)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
	assert.Equal(t, "Metric \"failed-metric\" assessed Failed due to failed (1) > failureLimit (0)", message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        0,
		Successful:   0,
		Failed:       0,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func TestAssessRunStatusErrorMessageAnalysisPhaseFailInDryRunMode(t *testing.T) {
	status, message, dryRunSummary := StartAssessRunStatusErrorMessageAnalysisPhaseFail(t, true)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, "", message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        2,
		Successful:   1,
		Failed:       1,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func StartAssessRunStatusErrorMessageFromProvider(t *testing.T, providerMessage string, isDryRun bool) (v1alpha1.AnalysisPhase, string, *v1alpha1.RunSummary) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := newTerminatingRun(v1alpha1.AnalysisPhaseFailed, isDryRun)
	run.Status.MetricResults[0].Phase = v1alpha1.AnalysisPhaseSuccessful // All metrics must complete, or assessRunStatus will not return message
	run.Status.MetricResults[1].Message = providerMessage
	status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{"run-forever": isDryRun, "failed-metric": isDryRun})
	return status, message, run.Status.DryRunSummary
}

// TestAssessRunStatusErrorMessageFromProvider verifies that the message returned by assessRunStatus
// includes the error message from the provider
func TestAssessRunStatusErrorMessageFromProvider(t *testing.T) {
	providerMessage := "Provider Error"
	status, message, dryRunSummary := StartAssessRunStatusErrorMessageFromProvider(t, providerMessage, false)
	expectedMessage := fmt.Sprintf("Metric \"failed-metric\" assessed Failed due to failed (1) > failureLimit (0): \"Error Message: %s\"", providerMessage)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
	assert.Equal(t, expectedMessage, message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        0,
		Successful:   0,
		Failed:       0,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func TestAssessRunStatusErrorMessageFromProviderInDryRunMode(t *testing.T) {
	providerMessage := "Provider Error"
	status, message, dryRunSummary := StartAssessRunStatusErrorMessageFromProvider(t, providerMessage, true)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, "", message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        2,
		Successful:   1,
		Failed:       1,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func StartAssessRunStatusMultipleFailures(t *testing.T, isDryRun bool) (v1alpha1.AnalysisPhase, string, *v1alpha1.RunSummary) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := newTerminatingRun(v1alpha1.AnalysisPhaseFailed, isDryRun)
	run.Status.MetricResults[0].Phase = v1alpha1.AnalysisPhaseFailed
	run.Status.MetricResults[0].Failed = 1
	status, message := c.assessRunStatus(run, run.Spec.Metrics, map[string]bool{"run-forever": isDryRun, "failed-metric": isDryRun})
	return status, message, run.Status.DryRunSummary
}

// TestAssessRunStatusMultipleFailures verifies that if there are multiple failed metrics, assessRunStatus returns the message
// from the first failed metric
func TestAssessRunStatusMultipleFailures(t *testing.T) {
	status, message, dryRunSummary := StartAssessRunStatusMultipleFailures(t, false)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, status)
	assert.Equal(t, "Metric \"run-forever\" assessed Failed due to failed (1) > failureLimit (0)", message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        0,
		Successful:   0,
		Failed:       0,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func TestAssessRunStatusMultipleFailuresInDryRunMode(t *testing.T) {
	status, message, dryRunSummary := StartAssessRunStatusMultipleFailures(t, true)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status)
	assert.Equal(t, "", message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        2,
		Successful:   0,
		Failed:       2,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, dryRunSummary)
}

func StartAssessRunStatusWorstMessageInReconcileAnalysisRun(t *testing.T, isDryRun bool) *v1alpha1.AnalysisRun {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := newTerminatingRun(v1alpha1.AnalysisPhaseFailed, isDryRun)
	run.Status.MetricResults[0].Phase = v1alpha1.AnalysisPhaseFailed
	run.Status.MetricResults[0].Failed = 1

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseFailed), nil)

	return c.reconcileAnalysisRun(run)
}

// TestAssessRunStatusWithOnlyDryRunMetrics verifies that if only dry-run metrics are getting evaluated then, the final
// status of the analysis run is always successful.
func TestAssessRunStatusWithOnlyDryRunMetrics(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "success-metric",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
			DryRun: []v1alpha1.DryRun{{
				MetricName: "success-metric",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:       "success-metric",
					Count:      1,
					Successful: 1,
					DryRun:     true,
					Phase:      v1alpha1.AnalysisPhaseSuccessful,
					Measurements: []v1alpha1.Measurement{{
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseFailed), nil)
	f.provider.On("Resume", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)

	newRun := c.reconcileAnalysisRun(&run)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
}

// TestAssessRunStatusWithMixedMetrics verifies that the status of dry-run metrics doesn't impact the final state of the
// analysis run.
func TestAssessRunStatusWithMixedMetrics(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	run := v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "run-forever",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
				{
					Name: "success-metric",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
			DryRun: []v1alpha1.DryRun{{
				MetricName: "success-metric",
			}},
		},
		Status: v1alpha1.AnalysisRunStatus{
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:         "run-forever",
					Inconclusive: 1,
					DryRun:       false,
					Phase:        v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Phase:     v1alpha1.AnalysisPhaseRunning,
						StartedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
				{
					Name:   "success-metric",
					Count:  1,
					Failed: 1,
					DryRun: true,
					Phase:  v1alpha1.AnalysisPhaseSuccessful,
					Measurements: []v1alpha1.Measurement{{
						Phase:      v1alpha1.AnalysisPhaseFailed,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseFailed), nil)
	f.provider.On("Resume", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful), nil)

	newRun := c.reconcileAnalysisRun(&run)
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, newRun.Status.Phase)
	assert.Equal(t, "Metric \"run-forever\" assessed Inconclusive due to inconclusive (1) > inconclusiveLimit (0)", newRun.Status.Message)
}

// TestAssessRunStatusWorstMessageInReconcileAnalysisRun verifies that the worstMessage returned by assessRunStatus is set as the
// status of the AnalysisRun returned by reconcileAnalysisRun
func TestAssessRunStatusWorstMessageInReconcileAnalysisRun(t *testing.T) {
	newRun := StartAssessRunStatusWorstMessageInReconcileAnalysisRun(t, false)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, newRun.Status.Phase)
	assert.Equal(t, "Metric \"run-forever\" assessed Failed due to failed (1) > failureLimit (0)", newRun.Status.Message)
}

func TestAssessRunStatusWorstMessageInReconcileAnalysisRunInDryRunMode(t *testing.T) {
	newRun := StartAssessRunStatusWorstMessageInReconcileAnalysisRun(t, true)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.Equal(t, "", newRun.Status.Message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        2,
		Successful:   0,
		Failed:       2,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, newRun.Status.DryRunSummary)
	assert.Equal(t, "Metric assessed Failed due to failed (1) > failureLimit (0)", newRun.Status.MetricResults[0].Message)
	assert.Equal(t, "Metric assessed Failed due to failed (1) > failureLimit (0)", newRun.Status.MetricResults[1].Message)
}

func StartTerminatingAnalysisRun(t *testing.T, isDryRun bool) *v1alpha1.AnalysisRun {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseError), nil)

	now := metav1.Now()
	var dryRunArray []v1alpha1.DryRun
	if isDryRun {
		dryRunArray = append(dryRunArray, v1alpha1.DryRun{MetricName: "success-rate"})
	}
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Terminate: true,
			Args: []v1alpha1.Argument{
				{
					Name:  "service",
					Value: ptr.To[string]("rollouts-demo-canary.default.svc.cluster.local"),
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "success-rate",
				InitialDelay:     "20s",
				Interval:         "20s",
				SuccessCondition: "result[0] > 0.90",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{},
				},
			}},
			DryRun: dryRunArray,
		},
		Status: v1alpha1.AnalysisRunStatus{
			StartedAt: &now,
			Phase:     v1alpha1.AnalysisPhaseRunning,
		},
	}
	return c.reconcileAnalysisRun(run)
}

func TestTerminateAnalysisRun(t *testing.T) {
	newRun := StartTerminatingAnalysisRun(t, false)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.Equal(t, "Run Terminated", newRun.Status.Message)
}

func TestTerminateAnalysisRunInDryRunMode(t *testing.T) {
	newRun := StartTerminatingAnalysisRun(t, true)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.Equal(t, "Run Terminated", newRun.Status.Message)
	expectedDryRunSummary := v1alpha1.RunSummary{
		Count:        1,
		Successful:   0,
		Failed:       0,
		Inconclusive: 0,
		Error:        0,
	}
	assert.Equal(t, &expectedDryRunSummary, newRun.Status.DryRunSummary)
}

func TestInvalidDryRunConfigThrowsError(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	// Mocks terminate to cancel the in-progress measurement
	f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseInconclusive), nil)

	var dryRunArray []v1alpha1.DryRun
	dryRunArray = append(dryRunArray, v1alpha1.DryRun{MetricName: "error-rate"})
	now := metav1.Now()
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Terminate: true,
			Args: []v1alpha1.Argument{
				{
					Name:  "service",
					Value: ptr.To[string]("rollouts-demo-canary.default.svc.cluster.local"),
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "success-rate",
				InitialDelay:     "20s",
				Interval:         "20s",
				SuccessCondition: "result[0] > 0.90",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{},
				},
			}},
			DryRun: dryRunArray,
		},
		Status: v1alpha1.AnalysisRunStatus{
			StartedAt: &now,
			Phase:     v1alpha1.AnalysisPhaseRunning,
		},
	}
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
	assert.Equal(t, "Analysis spec invalid: dryRun[0]: Rule didn't match any metric name(s)", newRun.Status.Message)
}

func TestInvalidMeasurementsRetentionConfigThrowsError(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	// Mocks terminate to cancel the in-progress measurement
	f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseInconclusive), nil)

	var measurementsRetentionArray []v1alpha1.MeasurementRetention
	measurementsRetentionArray = append(measurementsRetentionArray, v1alpha1.MeasurementRetention{MetricName: "error-rate"})
	now := metav1.Now()
	run := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Terminate: true,
			Args: []v1alpha1.Argument{
				{
					Name:  "service",
					Value: ptr.To[string]("rollouts-demo-canary.default.svc.cluster.local"),
				},
			},
			Metrics: []v1alpha1.Metric{{
				Name:             "success-rate",
				InitialDelay:     "20s",
				Interval:         "20s",
				SuccessCondition: "result[0] > 0.90",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{},
				},
			}},
			MeasurementRetention: measurementsRetentionArray,
		},
		Status: v1alpha1.AnalysisRunStatus{
			StartedAt: &now,
			Phase:     v1alpha1.AnalysisPhaseRunning,
		},
	}
	newRun := c.reconcileAnalysisRun(run)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
	assert.Equal(t, "Analysis spec invalid: measurementRetention[0]: Rule didn't match any metric name(s)", newRun.Status.Message)
}

func TestExceededTtlChecked(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	testTTLStrategy := func(
		t *testing.T,
		ttlStrategy *v1alpha1.TTLStrategy,
		expiredStatus *v1alpha1.AnalysisRunStatus,
		notExpiredStatus *v1alpha1.AnalysisRunStatus) {
		testId := string(uuid.NewUUID())
		ttlExpiredRun := &v1alpha1.AnalysisRun{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "expired-run" + testId,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: v1alpha1.AnalysisRunSpec{
				TTLStrategy: ttlStrategy,
			},
			Status: *expiredStatus,
		}
		_ = c.reconcileAnalysisRun(ttlExpiredRun)
		if notExpiredStatus != nil {
			ttlNotExpiredRun := &v1alpha1.AnalysisRun{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "not-expired-run" + testId,
					Namespace: metav1.NamespaceDefault,
				},
				Spec: v1alpha1.AnalysisRunSpec{
					TTLStrategy: ttlStrategy,
				},
				Status: *notExpiredStatus,
			}
			_ = c.reconcileAnalysisRun(ttlNotExpiredRun)
		}

		pi := f.expectDeleteAnalysisRunAction(ttlExpiredRun)
		assert.Equal(t, fmt.Sprintf("%s/%s", metav1.NamespaceDefault, "expired-run"+testId), f.getDeletedAnalysisRunNamespaceAndName(pi))
		// Nothing else is deleted
		assert.Equal(t, 1, len(filterInformerActions(f.client.Actions())))
		// Clear actions to avoid affecting other test instances.
		f.client.ClearActions()
		f.actions = nil
	}

	ttlNotExpiredCompletedTime := f.now.Add(-86400 * time.Second)
	ttlExpiredCompletedTime := ttlNotExpiredCompletedTime.Add(-1 * time.Second)
	secondsOfOneDay := int32(86400)

	// Test completed TTL.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	})
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	})
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseError,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseError,
	})
	// Test successful TTL.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterSuccess: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	})
	// Test failed TTL.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterFailure: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	})

	// Test success TTL does not affect failed run.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterSuccess: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	})
	// Test failed TTL does not affect successful run.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterFailure: &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	})
	// Test success TTL overrides completed TTL.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: ptr.To[int32](100000),
		SecondsAfterSuccess:    &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	})
	// Test failed TTL overrides completed TTL.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: ptr.To[int32](100000),
		SecondsAfterFailure:    &secondsOfOneDay,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	})
	// Test completed TTL still evaluated when non-matching overrides exist.
	testTTLStrategy(t, &v1alpha1.TTLStrategy{
		SecondsAfterCompletion: &secondsOfOneDay,
		SecondsAfterFailure:    ptr.To[int32](86401),
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseSuccessful,
	}, &v1alpha1.AnalysisRunStatus{
		CompletedAt: timePtr(metav1.NewTime(ttlNotExpiredCompletedTime)),
		Phase:       v1alpha1.AnalysisPhaseFailed,
	})
}

func TestTtlNotGCInProgressAnalysisRun(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	expectedCount := intstr.FromInt(3)
	origRun := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "metric1",
					Interval: "60s",
					Count:    &expectedCount,
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:     v1alpha1.AnalysisPhaseRunning,
			StartedAt: timePtr(metav1.NewTime(time.Now())),
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "metric1",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Count: 1,
					Measurements: []v1alpha1.Measurement{{
						Value:      "1",
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}
	newRun := c.reconcileAnalysisRun(origRun)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, newRun.Status.Phase)
	assert.Nil(t, newRun.Status.CompletedAt)
	// Nothing else is deleted
	assert.Equal(t, 0, len(filterInformerActions(f.client.Actions())))
}

func TestCompletedTimeFilled(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	expectedCount := intstr.FromInt(1)
	origRun := &v1alpha1.AnalysisRun{
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:     "metric1",
					Interval: "60s",
					Count:    &expectedCount,
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{},
					},
				},
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:     v1alpha1.AnalysisPhaseRunning,
			StartedAt: timePtr(metav1.NewTime(time.Now())),
			MetricResults: []v1alpha1.MetricResult{
				{
					Name:  "metric1",
					Phase: v1alpha1.AnalysisPhaseSuccessful,
					Count: 1,
					Measurements: []v1alpha1.Measurement{{
						Value:      "1",
						Phase:      v1alpha1.AnalysisPhaseSuccessful,
						StartedAt:  timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
						FinishedAt: timePtr(metav1.NewTime(time.Now().Add(-60 * time.Second))),
					}},
				},
			},
		},
	}
	newRun := c.reconcileAnalysisRun(origRun)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	assert.NotNil(t, newRun.Status.CompletedAt)
	assert.Equal(t, f.now, newRun.Status.CompletedAt.Time)
}

func TestReconcileAnalysisRunOnRunNotFound(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	buf := bytes.NewBufferString("")
	log.SetOutput(buf)

	// Prepend since there is a default reaction that captures it.
	f.client.Fake.PrependReactor("delete", "analysisruns", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, k8serrors.NewNotFound(k8sschema.GroupResource{Resource: "analysisruns"}, "test")
	})

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "run" + string(uuid.NewUUID()),
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			TTLStrategy: &v1alpha1.TTLStrategy{
				SecondsAfterCompletion: ptr.To[int32](1),
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:       v1alpha1.AnalysisPhaseSuccessful,
			CompletedAt: timePtr(metav1.NewTime(f.now.Add(-2 * time.Second))),
		},
	}
	_ = c.reconcileAnalysisRun(origRun)
	logMessage := buf.String()
	assert.Contains(t, logMessage, "Trying to cleanup TTL exceeded analysis run")
	assert.NotContains(t, logMessage, "Failed to garbage collect analysis run")
	// One deletion issued.
	assert.Len(t, f.client.Fake.Actions(), 1)
	assert.Equal(t, "delete", f.client.Fake.Actions()[0].GetVerb())
	assert.Equal(t, "analysisruns", f.client.Fake.Actions()[0].GetResource().Resource)
}

func TestReconcileAnalysisRunOnOtherRunErrors(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	buf := bytes.NewBufferString("")
	log.SetOutput(buf)

	// Prepend since there is a default reaction that captures it.
	f.client.Fake.PrependReactor("delete", "analysisruns", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, errors.New("some error")
	})

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "run" + string(uuid.NewUUID()),
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			TTLStrategy: &v1alpha1.TTLStrategy{
				SecondsAfterCompletion: ptr.To[int32](1),
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:       v1alpha1.AnalysisPhaseSuccessful,
			CompletedAt: timePtr(metav1.NewTime(f.now.Add(-2 * time.Second))),
		},
	}
	_ = c.reconcileAnalysisRun(origRun)
	logMessage := buf.String()
	assert.Contains(t, logMessage, "Failed to garbage collect analysis run")
	// One deletion issued.
	assert.Len(t, f.client.Fake.Actions(), 1)
	assert.Equal(t, "delete", f.client.Fake.Actions()[0].GetVerb())
	assert.Equal(t, "analysisruns", f.client.Fake.Actions()[0].GetResource().Resource)
}

func TestMaybeGarbageCollectAnalysisRunNoGCIfNotCompleted(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "run" + string(uuid.NewUUID()),
			Namespace: metav1.NamespaceDefault,
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseRunning,
		},
	}
	logger := logutil.WithAnalysisRun(origRun)
	err := c.maybeGarbageCollectAnalysisRun(origRun, logger)
	// No error, no deletion issued.
	assert.NoError(t, err)
	assert.Empty(t, f.client.Fake.Actions())
}

func TestMaybeGarbageCollectAnalysisRunNoGCIfNoTTLStrategy(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "run" + string(uuid.NewUUID()),
			Namespace: metav1.NamespaceDefault,
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseSuccessful,
		},
	}
	logger := logutil.WithAnalysisRun(origRun)
	err := c.maybeGarbageCollectAnalysisRun(origRun, logger)
	// No error, no deletion issued.
	assert.NoError(t, err)
	assert.Empty(t, f.client.Fake.Actions())
}

func TestMaybeGarbageCollectAnalysisRunNoGCIfWithDeletionTimestamp(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "run" + string(uuid.NewUUID()),
			Namespace:         metav1.NamespaceDefault,
			DeletionTimestamp: timePtr(metav1.NewTime(f.now)),
		},
		Spec: v1alpha1.AnalysisRunSpec{
			TTLStrategy: &v1alpha1.TTLStrategy{
				SecondsAfterCompletion: ptr.To[int32](1),
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase:       v1alpha1.AnalysisPhaseSuccessful,
			CompletedAt: timePtr(metav1.NewTime(f.now.Add(-2 * time.Second))),
		},
	}
	logger := logutil.WithAnalysisRun(origRun)
	err := c.maybeGarbageCollectAnalysisRun(origRun, logger)
	// No error, no deletion issued.
	assert.NoError(t, err)
	assert.Empty(t, f.client.Fake.Actions())
}

func TestMaybeGarbageCollectAnalysisRunNoGCIfNoCompletedAt(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	origRun := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "run" + string(uuid.NewUUID()),
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			TTLStrategy: &v1alpha1.TTLStrategy{
				SecondsAfterCompletion: ptr.To[int32](1),
			},
		},
		Status: v1alpha1.AnalysisRunStatus{
			Phase: v1alpha1.AnalysisPhaseSuccessful,
		},
	}
	logger := logutil.WithAnalysisRun(origRun)
	err := c.maybeGarbageCollectAnalysisRun(origRun, logger)
	// No error, no deletion issued.
	assert.NoError(t, err)
	assert.Empty(t, f.client.Fake.Actions())
}

func TestResolveArgsUsesSharedSecretNamespaceWhenEnabled(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	sharedNamespace := "shared-secrets"

	sharedSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "token-secret",
			Namespace: sharedNamespace,
			Labels: map[string]string{
				sharedSecretLabel: "true",
			},
		},
		Data: map[string][]byte{
			"apiToken": []byte("shared-token"),
		},
	}

	c, _, _ := f.newControllerWithSharedSecret(noResyncPeriodFunc, sharedNamespace, SharedSecretModeLabelFilter)

	_, err := f.kubeclient.CoreV1().Secrets(sharedNamespace).
		Create(context.TODO(), sharedSecret, metav1.CreateOptions{})
	require.NoError(t, err)

	args := []v1alpha1.Argument{
		{
			Name: "api-token",
			ValueFrom: &v1alpha1.ValueFrom{
				SecretKeyRef: &v1alpha1.SecretKeyRef{
					Name:         "token-secret",
					Key:          "apiToken",
					SharedSecret: true,
				},
			},
		},
	}

	tasks := []metricTask{
		{
			metric: v1alpha1.Metric{
				Name: "webmetric",
			},
		},
	}

	resolvedTasks, secrets, err := c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	require.NoError(t, err)
	require.NotNil(t, resolvedTasks)
	assert.Contains(t, secrets, "shared-token")
	require.NotNil(t, args[0].Value)
	assert.Equal(t, "shared-token", *args[0].Value)
}

// TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled verifies that in LabelFilter mode
// (the default), a shared secret that exists in the configured namespace but is missing the
// required label is rejected rather than resolved.
func TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	sharedNamespace := "shared-secrets"

	unlabeledSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "token-secret",
			Namespace: sharedNamespace,
		},
		Data: map[string][]byte{
			"apiToken": []byte("shared-token"),
		},
	}

	c, _, _ := f.newControllerWithSharedSecret(noResyncPeriodFunc, sharedNamespace, SharedSecretModeLabelFilter)

	_, err := f.kubeclient.CoreV1().Secrets(sharedNamespace).
		Create(context.TODO(), unlabeledSecret, metav1.CreateOptions{})
	require.NoError(t, err)

	args := []v1alpha1.Argument{
		{
			Name: "api-token",
			ValueFrom: &v1alpha1.ValueFrom{
				SecretKeyRef: &v1alpha1.SecretKeyRef{
					Name:         "token-secret",
					Key:          "apiToken",
					SharedSecret: true,
				},
			},
		},
	}

	tasks := []metricTask{
		{
			metric: v1alpha1.Metric{
				Name: "webmetric",
			},
		},
	}

	_, _, err = c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	require.Error(t, err)
	assert.ErrorContains(t, err, "not labeled")
	assert.ErrorContains(t, err, "token-secret")
}

// TestResolveArgsDefaultsEmptyModeToLabelFilter verifies that a controller built with an unset
// shared-secret mode still enforces the label requirement (fail-closed), rather than skipping the
// check and reading an unlabeled secret.
func TestResolveArgsDefaultsEmptyModeToLabelFilter(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	sharedNamespace := "shared-secrets"

	unlabeledSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "token-secret",
			Namespace: sharedNamespace,
		},
		Data: map[string][]byte{
			"apiToken": []byte("shared-token"),
		},
	}

	// Pass an empty mode; NewController should normalize it to the secure default.
	c, _, _ := f.newControllerWithSharedSecret(noResyncPeriodFunc, sharedNamespace, "")
	require.Equal(t, SharedSecretModeLabelFilter, c.sharedSecretMode)

	_, err := f.kubeclient.CoreV1().Secrets(sharedNamespace).
		Create(context.TODO(), unlabeledSecret, metav1.CreateOptions{})
	require.NoError(t, err)

	args := []v1alpha1.Argument{
		{
			Name: "api-token",
			ValueFrom: &v1alpha1.ValueFrom{
				SecretKeyRef: &v1alpha1.SecretKeyRef{
					Name:         "token-secret",
					Key:          "apiToken",
					SharedSecret: true,
				},
			},
		},
	}

	tasks := []metricTask{
		{
			metric: v1alpha1.Metric{
				Name: "webmetric",
			},
		},
	}

	_, _, err = c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	require.Error(t, err)
	assert.ErrorContains(t, err, "not labeled")
}

// TestResolveArgsRejectsSharedSecretWhenNamespaceUnset verifies that a sharedSecret reference is
// rejected (feature disabled) when the admin has not configured a shared-secret namespace.
func TestResolveArgsRejectsSharedSecretWhenNamespaceUnset(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	c, _, _ := f.newController(noResyncPeriodFunc)

	args := []v1alpha1.Argument{
		{
			Name: "api-token",
			ValueFrom: &v1alpha1.ValueFrom{
				SecretKeyRef: &v1alpha1.SecretKeyRef{
					Name:         "token-secret",
					Key:          "apiToken",
					SharedSecret: true,
				},
			},
		},
	}

	tasks := []metricTask{
		{
			metric: v1alpha1.Metric{
				Name: "webmetric",
			},
		},
	}

	_, _, err := c.resolveArgs(tasks, args, metav1.NamespaceDefault)
	require.Error(t, err)
	assert.ErrorContains(t, err, "disabled")
}

func TestReconcileAnalysisRunSecretBackedLimits(t *testing.T) {
	newRun := func(metric v1alpha1.Metric) *v1alpha1.AnalysisRun {
		metric.Name = "secret-limit"
		metric.Provider = v1alpha1.MetricProvider{Job: &v1alpha1.JobMetric{}}
		return &v1alpha1.AnalysisRun{
			ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault},
			Spec: v1alpha1.AnalysisRunSpec{
				Metrics: []v1alpha1.Metric{metric},
				Args: []v1alpha1.Argument{{
					Name:      "limit",
					ValueFrom: &v1alpha1.ValueFrom{SecretKeyRef: &v1alpha1.SecretKeyRef{Name: "limits", Key: "limit"}},
				}},
			},
		}
	}
	newController := func(t *testing.T, f *fixture, secretValue string) *Controller {
		c, _, _ := f.newController(noResyncPeriodFunc)
		_, err := f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "limits"},
			Data:       map[string][]byte{"limit": []byte(secretValue)},
		}, metav1.CreateOptions{})
		require.NoError(t, err)
		return c
	}
	fromArg := func() *intstr.IntOrString {
		return ptr.To(intstr.FromString("{{args.limit}}"))
	}
	// reconcile takes one measurement with the given phase
	reconcile := func(f *fixture, c *Controller, run *v1alpha1.AnalysisRun, phase v1alpha1.AnalysisPhase) *v1alpha1.AnalysisRun {
		f.provider.On("Run", mock.Anything, mock.Anything).Return(newMeasurement(phase), nil).Once()
		f.provider.On("GetMetadata", mock.Anything).Return(map[string]string{}).Once()
		for _, result := range run.Status.MetricResults {
			for i := range result.Measurements {
				result.Measurements[i].FinishedAt = ptr.To(metav1.NewTime(time.Now().Add(-time.Hour)))
			}
		}
		return c.reconcileAnalysisRun(run)
	}

	t.Run("failureLimit is taken from the secret", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, "2")
		run := newRun(v1alpha1.Metric{FailureLimit: fromArg(), Interval: "1s"})

		for i := 0; i < 2; i++ {
			run = reconcile(f, c, run, v1alpha1.AnalysisPhaseFailed)
			assert.Equal(t, v1alpha1.AnalysisPhaseRunning, run.Status.Phase)
		}
		run = reconcile(f, c, run, v1alpha1.AnalysisPhaseFailed)
		assert.Equal(t, v1alpha1.AnalysisPhaseFailed, run.Status.Phase)
	})

	t.Run("count is taken from the secret", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, "2")
		run := newRun(v1alpha1.Metric{Count: fromArg(), Interval: "1s"})

		run = reconcile(f, c, run, v1alpha1.AnalysisPhaseSuccessful)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, run.Status.Phase)
		run = reconcile(f, c, run, v1alpha1.AnalysisPhaseSuccessful)
		assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, run.Status.Phase)
	})

	t.Run("a secret which is not an integer errors the run without quoting it", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, "hunter2")

		run := c.reconcileAnalysisRun(newRun(v1alpha1.Metric{FailureLimit: fromArg()}))

		assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.Phase)
		assert.Equal(t, `Unable to resolve metric arguments: metric "secret-limit": failureLimit must be an integer that fits in an int32`, run.Status.Message)
	})

	t.Run("a validation error does not quote the secret", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, "987654")

		run := c.reconcileAnalysisRun(newRun(v1alpha1.Metric{Count: ptr.To(intstr.FromInt(1)), FailureLimit: fromArg()}))

		assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.Phase)
		assert.Contains(t, run.Status.Message, "Analysis spec invalid")
		assert.NotContains(t, run.Status.Message, "987654")
	})

	t.Run("the run's args do not receive the secret value", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, "2")
		run := newRun(v1alpha1.Metric{FailureLimit: fromArg()})
		resolved, err := getResolvedMetricsWithoutSecrets(run.Spec.Metrics, run.Spec.Args)
		require.NoError(t, err)

		secretBacked, err := c.resolveSecretLimits(run, resolved)

		require.NoError(t, err)
		assert.True(t, secretBacked)
		assert.Equal(t, 2, resolved[0].FailureLimit.IntValue())
		assert.Nil(t, run.Spec.Args[0].Value)
		assert.Equal(t, "{{args.limit}}", run.Spec.Metrics[0].FailureLimit.String())
	})
}

// terminateProvider returns a result per metric from Terminate. Unlike the mock, it does not read the run,
// which other metrics' goroutines are writing to.
type terminateProvider struct {
	*mocks.Provider
	lock    sync.Mutex
	results map[string]v1alpha1.Measurement
	calls   []string
}

func (p *terminateProvider) Terminate(_ *v1alpha1.AnalysisRun, m v1alpha1.Metric, _ v1alpha1.Measurement) v1alpha1.Measurement {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.calls = append(p.calls, m.Name)
	return p.results[m.Name]
}

func TestReconcileAnalysisRunSecretBackedLimitErrors(t *testing.T) {
	const badValue = "hunter2"

	// newInFlightRun returns a running run with one measurement in progress and limits taken from a secret
	newInFlightRun := func() *v1alpha1.AnalysisRun {
		startedAt := ptr.To(metav1.NewTime(time.Now().Add(-time.Minute)))
		return &v1alpha1.AnalysisRun{
			ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault},
			Spec: v1alpha1.AnalysisRunSpec{
				Metrics: []v1alpha1.Metric{{
					Name:         "secret-limit",
					Count:        ptr.To(intstr.FromInt32(5)),
					FailureLimit: ptr.To(intstr.FromString("{{args.limit}}")),
					Interval:     "1s",
					Provider:     v1alpha1.MetricProvider{Job: &v1alpha1.JobMetric{}},
				}},
				Args: []v1alpha1.Argument{{
					Name:      "limit",
					ValueFrom: &v1alpha1.ValueFrom{SecretKeyRef: &v1alpha1.SecretKeyRef{Name: "limits", Key: "limit"}},
				}},
				TTLStrategy: &v1alpha1.TTLStrategy{SecondsAfterCompletion: ptr.To(int32(60))},
			},
			Status: v1alpha1.AnalysisRunStatus{
				Phase:     v1alpha1.AnalysisPhaseRunning,
				StartedAt: startedAt,
				MetricResults: []v1alpha1.MetricResult{{
					Name:  "secret-limit",
					Phase: v1alpha1.AnalysisPhaseRunning,
					Measurements: []v1alpha1.Measurement{{
						Phase:     v1alpha1.AnalysisPhaseRunning,
						StartedAt: startedAt,
					}},
				}},
			},
		}
	}
	// newController returns a controller whose limit secret holds secretValue, or has no secret when it is empty
	newController := func(t *testing.T, f *fixture, secretValue string) *Controller {
		c, _, _ := f.newController(noResyncPeriodFunc)
		if secretValue == "" {
			return c
		}
		_, err := f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Create(context.TODO(), &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "limits"},
			Data:       map[string][]byte{"limit": []byte(secretValue)},
		}, metav1.CreateOptions{})
		require.NoError(t, err)
		return c
	}
	terminated := func() v1alpha1.Measurement {
		m := newMeasurement(v1alpha1.AnalysisPhaseInconclusive)
		m.FinishedAt = ptr.To(metav1.Now())
		return m
	}
	assertErrored := func(t *testing.T, run *v1alpha1.AnalysisRun) {
		assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.Phase)
		measurement := run.Status.MetricResults[0].Measurements[0]
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, measurement.Phase)
		assert.NotNil(t, measurement.FinishedAt)
		assert.False(t, run.Spec.Terminate)
		assert.Nil(t, run.Spec.Args[0].Value)
		require.NotNil(t, run.Status.CompletedAt)
		assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.MetricResults[0].Phase)
		assert.Equal(t, int32(1), run.Status.RunSummary.Count)
		assert.Equal(t, int32(1), run.Status.RunSummary.Error)
		run.Status.CompletedAt = ptr.To(metav1.NewTime(time.Now().Add(-time.Hour)))
		assert.True(t, isAnalysisRunTtlExceeded(run))
	}

	for _, test := range []struct {
		name        string
		secretValue string
	}{
		{"the secret is not an integer", badValue},
		{"the secret makes the metric invalid", "987654"},
		{"the secret is deleted", ""},
	} {
		t.Run(test.name+" while a measurement is in progress", func(t *testing.T) {
			f := newFixture(t)
			defer f.Close()
			c := newController(t, f, test.secretValue)
			f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(terminated(), nil).Once()

			run := c.reconcileAnalysisRun(newInFlightRun())

			f.provider.AssertExpectations(t)
			assertErrored(t, run)
			assert.NotContains(t, run.Status.Message, badValue)
			assert.NotContains(t, run.Status.Message, "987654")
		})
	}

	t.Run("a failed termination is retried", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, badValue)
		enqueued := false
		c.enqueueAnalysisAfter = func(any, time.Duration) { enqueued = true }
		failed := newMeasurement(v1alpha1.AnalysisPhaseError)
		failed.FinishedAt = ptr.To(metav1.Now())
		f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(failed, nil).Once()
		original := newInFlightRun()

		run := c.reconcileAnalysisRun(original)

		assert.Contains(t, run.Status.Message, "Waiting to terminate in-progress measurements")
		assert.NotContains(t, run.Status.Message, badValue)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, run.Status.Phase)
		assert.Equal(t, original.Status.MetricResults, run.Status.MetricResults)
		assert.Nil(t, run.Status.CompletedAt)
		assert.True(t, enqueued)

		f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(terminated(), nil).Once()

		run = c.reconcileAnalysisRun(run)

		f.provider.AssertExpectations(t)
		assertErrored(t, run)
	})

	setSecret := func(t *testing.T, f *fixture, value string) {
		_, err := f.kubeclient.CoreV1().Secrets(metav1.NamespaceDefault).Update(context.TODO(), &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "limits"},
			Data:       map[string][]byte{"limit": []byte(value)},
		}, metav1.UpdateOptions{})
		require.NoError(t, err)
	}
	failedTermination := func() v1alpha1.Measurement {
		m := newMeasurement(v1alpha1.AnalysisPhaseError)
		m.FinishedAt = ptr.To(metav1.Now())
		return m
	}
	const reason = `Unable to resolve metric arguments: metric "secret-limit": failureLimit must be an integer that fits in an int32`

	t.Run("cleanup is finished when the secret is repaired after a failed termination", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, badValue)
		f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(failedTermination(), nil).Once()
		run := c.reconcileAnalysisRun(newInFlightRun())

		setSecret(t, f, "2")
		// Resume is not expected
		f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(terminated(), nil).Once()
		run = c.reconcileAnalysisRun(run)

		f.provider.AssertExpectations(t)
		assertErrored(t, run)
		assert.Equal(t, reason, run.Status.Message)
	})

	// newTwoMetricRun has two measurements in progress, the second of which fails to terminate
	partiallyTerminate := func(t *testing.T, c *Controller, provider *terminateProvider) *v1alpha1.AnalysisRun {
		original := newInFlightRun()
		second := original.Spec.Metrics[0].DeepCopy()
		second.Name = "second"
		original.Spec.Metrics = append(original.Spec.Metrics, *second)
		result := original.Status.MetricResults[0].DeepCopy()
		result.Name = "second"
		original.Status.MetricResults = append(original.Status.MetricResults, *result)
		provider.results = map[string]v1alpha1.Measurement{"secret-limit": terminated(), "second": failedTermination()}

		run := c.reconcileAnalysisRun(original)

		assert.ElementsMatch(t, []string{"secret-limit", "second"}, provider.calls)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, run.Status.Phase)
		assert.Nil(t, run.Status.CompletedAt)
		assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.MetricResults[0].Phase)
		assert.NotNil(t, run.Status.MetricResults[0].Measurements[0].FinishedAt)
		assert.Equal(t, original.Status.MetricResults[1], run.Status.MetricResults[1])
		return run
	}

	for _, secretValue := range []string{badValue, "2"} {
		t.Run("a partial termination is not undone when the secret is then "+secretValue, func(t *testing.T) {
			f := newFixture(t)
			defer f.Close()
			c := newController(t, f, badValue)
			provider := &terminateProvider{Provider: f.provider}
			c.newProvider = func(log.Entry, string, v1alpha1.Metric) (metric.Provider, error) { return provider, nil }
			run := partiallyTerminate(t, c, provider)

			setSecret(t, f, secretValue)
			// only the second metric is terminated. Run and Resume are not expected.
			provider.results, provider.calls = map[string]v1alpha1.Measurement{"second": terminated()}, nil
			run = c.reconcileAnalysisRun(run)

			assert.Equal(t, []string{"second"}, provider.calls)
			assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.Phase)
			assert.Equal(t, reason, run.Status.Message)
			assert.Equal(t, int32(2), run.Status.RunSummary.Error)
			assert.NotNil(t, run.Status.CompletedAt)
			assert.NotNil(t, run.Status.MetricResults[1].Measurements[0].FinishedAt)
		})
	}

	t.Run("a dry-run metric is counted in the dry-run summary", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		c := newController(t, f, badValue)
		original := newInFlightRun()
		original.Spec.DryRun = []v1alpha1.DryRun{{MetricName: "secret-limit"}}
		original.Status.MetricResults[0].DryRun = true
		f.provider.On("Terminate", mock.Anything, mock.Anything, mock.Anything).Return(terminated(), nil).Once()

		run := c.reconcileAnalysisRun(original)

		require.NotNil(t, run.Status.DryRunSummary)
		assert.Equal(t, int32(1), run.Status.DryRunSummary.Count)
		assert.Equal(t, int32(1), run.Status.DryRunSummary.Error)
		assert.Equal(t, int32(0), run.Status.RunSummary.Error)
	})

	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("termination is retried until it succeeds after the secret is repaired, dry-run %t", dryRun), func(t *testing.T) {
			f := newFixture(t)
			defer f.Close()
			c := newController(t, f, badValue)
			provider := &terminateProvider{Provider: f.provider}
			c.newProvider = func(log.Entry, string, v1alpha1.Metric) (metric.Provider, error) { return provider, nil }

			// "secret-limit" stops, "second" fails to stop and "idle" has nothing in progress
			original := newInFlightRun()
			for _, name := range []string{"second", "idle"} {
				m := original.Spec.Metrics[0].DeepCopy()
				m.Name = name
				original.Spec.Metrics = append(original.Spec.Metrics, *m)
				result := original.Status.MetricResults[0].DeepCopy()
				result.Name = name
				original.Status.MetricResults = append(original.Status.MetricResults, *result)
			}
			finished := newMeasurement(v1alpha1.AnalysisPhaseSuccessful)
			finished.FinishedAt = ptr.To(metav1.Now())
			original.Status.MetricResults[2].Measurements = []v1alpha1.Measurement{finished}
			if dryRun {
				original.Spec.DryRun = []v1alpha1.DryRun{{MetricName: "secret-limit"}}
				original.Status.MetricResults[0].DryRun = true
			}
			provider.results = map[string]v1alpha1.Measurement{"secret-limit": terminated(), "second": failedTermination()}
			run := c.reconcileAnalysisRun(original)

			setSecret(t, f, "2")
			provider.results, provider.calls = map[string]v1alpha1.Measurement{"second": failedTermination()}, nil
			run = c.reconcileAnalysisRun(run)

			assert.Equal(t, []string{"second"}, provider.calls)
			assert.Equal(t, v1alpha1.AnalysisPhaseRunning, run.Status.Phase)
			assert.Nil(t, run.Status.CompletedAt)
			assert.Nil(t, run.Status.MetricResults[1].Measurements[0].FinishedAt)

			provider.results, provider.calls = map[string]v1alpha1.Measurement{"second": terminated()}, nil
			run = c.reconcileAnalysisRun(run)

			assert.Equal(t, []string{"second"}, provider.calls)
			assert.Equal(t, v1alpha1.AnalysisPhaseError, run.Status.Phase)
			assert.Equal(t, reason, run.Status.Message)
			assert.NotNil(t, run.Status.CompletedAt)
			assert.Equal(t, int32(3), run.Status.RunSummary.Error+run.Status.DryRunSummary.Error)
			assert.Equal(t, int32(0), run.Status.RunSummary.Successful+run.Status.RunSummary.Inconclusive)
		})
	}
}
