package metrics

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/cache"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/argoproj/argo-rollouts/utils/defaults"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	listers "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

// newFakeServerConfig returns the configuration of a metrics server whose
// listers list the objects given, and nothing else. The listers are the
// generated ones, each over a store in memory that has the index a lister
// needs. There is no clientset and no informer: what the metrics server reads
// of the cluster, it reads through these listers.
func newFakeServerConfig(objs ...runtime.Object) ServerConfig {
	newStore := func() cache.Indexer {
		return cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	}
	rollouts, analysisRuns, analysisTemplates, clusterAnalysisTemplates, experiments := newStore(), newStore(), newStore(), newStore(), newStore()
	for _, obj := range objs {
		var store cache.Indexer
		switch obj.(type) {
		case *v1alpha1.Rollout:
			store = rollouts
		case *v1alpha1.AnalysisRun:
			store = analysisRuns
		case *v1alpha1.AnalysisTemplate:
			store = analysisTemplates
		case *v1alpha1.ClusterAnalysisTemplate:
			store = clusterAnalysisTemplates
		case *v1alpha1.Experiment:
			store = experiments
		default:
			panic(fmt.Sprintf("newFakeServerConfig has no lister for a %T", obj))
		}
		if err := store.Add(obj); err != nil {
			panic(err)
		}
	}

	return ServerConfig{
		RolloutLister:                 listers.NewRolloutLister(rollouts),
		AnalysisRunLister:             listers.NewAnalysisRunLister(analysisRuns),
		AnalysisTemplateLister:        listers.NewAnalysisTemplateLister(analysisTemplates),
		ClusterAnalysisTemplateLister: listers.NewClusterAnalysisTemplateLister(clusterAnalysisTemplates),
		ExperimentLister:              listers.NewExperimentLister(experiments),
		K8SRequestProvider:            &K8sRequestsCountProvider{},
	}
}

func testHttpResponse(t *testing.T, handler http.Handler, expectedResponse string, testFunc func(t assert.TestingT, s any, contains any, msgAndArgs ...any) bool) {
	t.Helper()
	req, err := http.NewRequest("GET", "/metrics", nil)
	assert.NoError(t, err)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, rr.Code, http.StatusOK)
	body := rr.Body.String()
	for _, line := range strings.Split(expectedResponse, "\n") {
		testFunc(t, body, line)
	}
}

type testCombination struct {
	resource         string
	expectedResponse string
}

func TestIncError(t *testing.T) {
	expectedResponse := `# HELP analysis_run_reconcile_error Error occurring during the analysis run
# TYPE analysis_run_reconcile_error counter
analysis_run_reconcile_error{name="name",namespace="ns"} 1
# HELP experiment_reconcile_error Error occurring during the experiment
# TYPE experiment_reconcile_error counter
experiment_reconcile_error{name="name",namespace="ns"} 1
# HELP rollout_reconcile_error Error occurring during the rollout
# TYPE rollout_reconcile_error counter
rollout_reconcile_error{name="name",namespace="ns"} 1`

	metricsServ := NewMetricsServer(newFakeServerConfig())

	metricsServ.IncError("ns", "name", logutil.AnalysisRunKey)
	metricsServ.IncError("ns", "name", logutil.ExperimentKey)
	metricsServ.IncError("ns", "name", logutil.RolloutKey)
	testHttpResponse(t, metricsServ.Handler, expectedResponse, assert.Contains)
}

func TestControllerRuntimeMetricsExposed(t *testing.T) {
	// The RolloutPlugin manager runs with its own metrics server disabled and shares
	// this metrics server, so controller-runtime's built-in metrics are only exposed
	// if the server also gathers ctrlmetrics.Registry. controller-runtime registers its
	// real metrics lazily when a manager starts, which doesn't happen in this unit test,
	// so we register a sentinel metric into that registry and assert it surfaces on the
	// endpoint — proving the gatherer is wired in. The endpoint only exposes the
	// controller_runtime_* families from that registry (see filteredGatherer), so the
	// sentinel must carry that prefix to mirror real behavior.
	sentinel := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "controller_runtime_test_gatherer_sentinel",
		Help: "sentinel to verify controller-runtime registry is gathered",
	})
	ctrlmetrics.Registry.MustRegister(sentinel)
	defer ctrlmetrics.Registry.Unregister(sentinel)
	sentinel.Set(1)

	expectedResponse := `controller_runtime_test_gatherer_sentinel 1`
	metricsServ := NewMetricsServer(newFakeServerConfig())
	testHttpResponse(t, metricsServ.Handler, expectedResponse, assert.Contains)
}

// TestMetricsEndpointNoDuplicateCollectorError guards against the regression where
// gathering both registry.DefaultGatherer and controller-runtime's registry unfiltered
// exposes the go_*/process_* collectors twice, making prometheus fail the whole scrape
// with "was collected before with the same name and label values". The endpoint must
// return 200 with real metrics, not an error body.
func TestMetricsEndpointNoDuplicateCollectorError(t *testing.T) {
	metricsServ := NewMetricsServer(newFakeServerConfig())
	req, err := http.NewRequest("GET", "/metrics", nil)
	assert.NoError(t, err)
	rr := httptest.NewRecorder()
	metricsServ.Handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	body := rr.Body.String()
	assert.NotContains(t, body, "An error has occurred while serving metrics")
	assert.NotContains(t, body, "was collected before with the same name and label values")
	// The default Go collector must still surface exactly once.
	assert.Equal(t, 1, strings.Count(body, "\ngo_goroutines "))
}

func TestVersionInfo(t *testing.T) {
	expectedResponse := `# HELP argo_rollouts_controller_info Running Argo-rollouts version
# TYPE argo_rollouts_controller_info gauge`
	metricsServ := NewMetricsServer(newFakeServerConfig())
	testHttpResponse(t, metricsServ.Handler, expectedResponse, assert.Contains)
}

func TestRemove(t *testing.T) {
	defaults.SetMetricCleanupDelaySeconds(1)

	expectedResponse := `analysis_run_reconcile_error{name="name1",namespace="ns"} 1
experiment_reconcile_error{name="name1",namespace="ns"} 1
rollout_reconcile_error{name="name1",namespace="ns"} 1
rolloutplugin_reconcile_error{name="name1",namespace="ns"} 1`
	metricsServ := NewMetricsServer(newFakeServerConfig())

	metricsServ.IncError("ns", "name1", logutil.RolloutKey)
	metricsServ.IncError("ns", "name1", logutil.AnalysisRunKey)
	metricsServ.IncError("ns", "name1", logutil.ExperimentKey)
	metricsServ.IncError("ns", "name1", logutil.RolloutPluginKey)
	testHttpResponse(t, metricsServ.Handler, expectedResponse, assert.Contains)

	metricsServ.Remove("ns", "name1", logutil.AnalysisRunKey)
	metricsServ.Remove("ns", "name1", logutil.ExperimentKey)
	metricsServ.Remove("ns", "name1", logutil.RolloutKey)
	metricsServ.Remove("ns", "name1", logutil.RolloutPluginKey)

	//Sleep for 2x the cleanup delay to allow metrics to be removed
	time.Sleep(defaults.GetMetricCleanupDelaySeconds() * 2)
	testHttpResponse(t, metricsServ.Handler, expectedResponse, assert.NotContains)
}

// TestEmitRolloutDuration_Promoted tests metric emission for promoted rollouts
func TestEmitRolloutDuration_Promoted(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-5 * time.Minute))
	finishedAt := now
	totalManualPauseDurationSeconds := int64(60) // 1 minute
	completionStatus := v1alpha1.CompletionStatusPromoted

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt:                &startTime,
				FinishedAt:                      &finishedAt,
				CompletionStatus:                &completionStatus,
				TotalManualPauseDurationSeconds: &totalManualPauseDurationSeconds,
			},
		},
	}

	// Total: 5 minutes = 300 seconds
	// Progression: 5 minutes - 1 minute pause = 240 seconds
	// Manual pause: 1 minute = 60 seconds
	expected := `
# HELP rollout_manual_pause_duration_seconds Time spent in manual pause waiting for human intervention
# TYPE rollout_manual_pause_duration_seconds histogram
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="0"} 0
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="60"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="300"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="7200"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="14400"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="28800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_manual_pause_duration_seconds_sum{status="Promoted"} 60
rollout_manual_pause_duration_seconds_count{status="Promoted"} 1

# HELP rollout_progression_duration_seconds Active progression time for a rollout (excluding manual pause time)
# TYPE rollout_progression_duration_seconds histogram
rollout_progression_duration_seconds_bucket{status="Promoted",le="30"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="60"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="120"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="300"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="900"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_progression_duration_seconds_sum{status="Promoted"} 240
rollout_progression_duration_seconds_count{status="Promoted"} 1

# HELP rollout_duration_seconds Total wall-clock time for a rollout from start to completion/abort/supersede
# TYPE rollout_duration_seconds histogram
rollout_duration_seconds_bucket{status="Promoted",le="30"} 0
rollout_duration_seconds_bucket{status="Promoted",le="60"} 0
rollout_duration_seconds_bucket{status="Promoted",le="120"} 0
rollout_duration_seconds_bucket{status="Promoted",le="300"} 1
rollout_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_duration_seconds_bucket{status="Promoted",le="1200"} 1
rollout_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_duration_seconds_bucket{status="Promoted",le="7200"} 1
rollout_duration_seconds_bucket{status="Promoted",le="14400"} 1
rollout_duration_seconds_bucket{status="Promoted",le="28800"} 1
rollout_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_duration_seconds_sum{status="Promoted"} 300
rollout_duration_seconds_count{status="Promoted"} 1
`
	m.EmitRolloutDuration(rollout.Status.Duration)

	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_ManuallyPromoted tests metric emission for manually promoted rollouts
func TestEmitRolloutDuration_ManuallyPromoted(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-3 * time.Minute))
	finishedAt := now
	completionStatus := v1alpha1.CompletionStatusFastPromoted

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &startTime,
				FinishedAt:       &finishedAt,
				CompletionStatus: &completionStatus,
			},
		},
	}

	// Total: 3 minutes = 180 seconds
	// Progression: 3 minutes (no pause) = 180 seconds
	// Manual pause: 0 seconds
	expected := `
# HELP rollout_manual_pause_duration_seconds Time spent in manual pause waiting for human intervention
# TYPE rollout_manual_pause_duration_seconds histogram
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="0"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="60"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="300"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="600"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="1800"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="3600"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="7200"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="14400"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="28800"} 1
rollout_manual_pause_duration_seconds_bucket{status="FastPromoted",le="+Inf"} 1
rollout_manual_pause_duration_seconds_sum{status="FastPromoted"} 0
rollout_manual_pause_duration_seconds_count{status="FastPromoted"} 1

# HELP rollout_progression_duration_seconds Active progression time for a rollout (excluding manual pause time)
# TYPE rollout_progression_duration_seconds histogram
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="30"} 0
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="60"} 0
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="120"} 0
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="300"} 1
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="600"} 1
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="900"} 1
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="1800"} 1
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="3600"} 1
rollout_progression_duration_seconds_bucket{status="FastPromoted",le="+Inf"} 1
rollout_progression_duration_seconds_sum{status="FastPromoted"} 180
rollout_progression_duration_seconds_count{status="FastPromoted"} 1

# HELP rollout_duration_seconds Total wall-clock time for a rollout from start to completion/abort/supersede
# TYPE rollout_duration_seconds histogram
rollout_duration_seconds_bucket{status="FastPromoted",le="30"} 0
rollout_duration_seconds_bucket{status="FastPromoted",le="60"} 0
rollout_duration_seconds_bucket{status="FastPromoted",le="120"} 0
rollout_duration_seconds_bucket{status="FastPromoted",le="300"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="600"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="1200"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="1800"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="3600"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="7200"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="14400"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="28800"} 1
rollout_duration_seconds_bucket{status="FastPromoted",le="+Inf"} 1
rollout_duration_seconds_sum{status="FastPromoted"} 180
rollout_duration_seconds_count{status="FastPromoted"} 1
`
	m.EmitRolloutDuration(rollout.Status.Duration)

	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_Aborted tests metric emission for aborted rollouts
func TestEmitRolloutDuration_Aborted(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-2 * time.Minute))
	finishedAt := now
	completionStatus := v1alpha1.CompletionStatusAborted

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &startTime,
				FinishedAt:       &finishedAt,
				CompletionStatus: &completionStatus,
			},
		},
	}

	// Total: 2 minutes = 120 seconds
	// Progression: 2 minutes (no pause) = 120 seconds
	// Manual pause: 0 seconds
	expected := `
# HELP rollout_manual_pause_duration_seconds Time spent in manual pause waiting for human intervention
# TYPE rollout_manual_pause_duration_seconds histogram
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="0"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="60"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="300"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="1800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="3600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="7200"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="14400"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="28800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Aborted",le="+Inf"} 1
rollout_manual_pause_duration_seconds_sum{status="Aborted"} 0
rollout_manual_pause_duration_seconds_count{status="Aborted"} 1

# HELP rollout_progression_duration_seconds Active progression time for a rollout (excluding manual pause time)
# TYPE rollout_progression_duration_seconds histogram
rollout_progression_duration_seconds_bucket{status="Aborted",le="30"} 0
rollout_progression_duration_seconds_bucket{status="Aborted",le="60"} 0
rollout_progression_duration_seconds_bucket{status="Aborted",le="120"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="300"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="600"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="900"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="1800"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="3600"} 1
rollout_progression_duration_seconds_bucket{status="Aborted",le="+Inf"} 1
rollout_progression_duration_seconds_sum{status="Aborted"} 120
rollout_progression_duration_seconds_count{status="Aborted"} 1

# HELP rollout_duration_seconds Total wall-clock time for a rollout from start to completion/abort/supersede
# TYPE rollout_duration_seconds histogram
rollout_duration_seconds_bucket{status="Aborted",le="30"} 0
rollout_duration_seconds_bucket{status="Aborted",le="60"} 0
rollout_duration_seconds_bucket{status="Aborted",le="120"} 1
rollout_duration_seconds_bucket{status="Aborted",le="300"} 1
rollout_duration_seconds_bucket{status="Aborted",le="600"} 1
rollout_duration_seconds_bucket{status="Aborted",le="1200"} 1
rollout_duration_seconds_bucket{status="Aborted",le="1800"} 1
rollout_duration_seconds_bucket{status="Aborted",le="3600"} 1
rollout_duration_seconds_bucket{status="Aborted",le="7200"} 1
rollout_duration_seconds_bucket{status="Aborted",le="14400"} 1
rollout_duration_seconds_bucket{status="Aborted",le="28800"} 1
rollout_duration_seconds_bucket{status="Aborted",le="+Inf"} 1
rollout_duration_seconds_sum{status="Aborted"} 120
rollout_duration_seconds_count{status="Aborted"} 1
`
	m.EmitRolloutDuration(rollout.Status.Duration)

	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_Superseded tests metric emission for superseded rollouts
func TestEmitRolloutDuration_Superseded(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-1 * time.Minute))
	finishedAt := now
	completionStatus := v1alpha1.CompletionStatusSuperseded

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &startTime,
				FinishedAt:       &finishedAt,
				CompletionStatus: &completionStatus,
			},
		},
	}

	// Total: 1 minute = 60 seconds
	// Progression: 1 minute (no pause) = 60 seconds
	// Manual pause: 0 seconds
	expected := `
# HELP rollout_manual_pause_duration_seconds Time spent in manual pause waiting for human intervention
# TYPE rollout_manual_pause_duration_seconds histogram
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="0"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="60"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="300"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="1800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="3600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="7200"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="14400"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="28800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Superseded",le="+Inf"} 1
rollout_manual_pause_duration_seconds_sum{status="Superseded"} 0
rollout_manual_pause_duration_seconds_count{status="Superseded"} 1

# HELP rollout_progression_duration_seconds Active progression time for a rollout (excluding manual pause time)
# TYPE rollout_progression_duration_seconds histogram
rollout_progression_duration_seconds_bucket{status="Superseded",le="30"} 0
rollout_progression_duration_seconds_bucket{status="Superseded",le="60"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="120"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="300"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="600"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="900"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="1800"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="3600"} 1
rollout_progression_duration_seconds_bucket{status="Superseded",le="+Inf"} 1
rollout_progression_duration_seconds_sum{status="Superseded"} 60
rollout_progression_duration_seconds_count{status="Superseded"} 1

# HELP rollout_duration_seconds Total wall-clock time for a rollout from start to completion/abort/supersede
# TYPE rollout_duration_seconds histogram
rollout_duration_seconds_bucket{status="Superseded",le="30"} 0
rollout_duration_seconds_bucket{status="Superseded",le="60"} 1
rollout_duration_seconds_bucket{status="Superseded",le="120"} 1
rollout_duration_seconds_bucket{status="Superseded",le="300"} 1
rollout_duration_seconds_bucket{status="Superseded",le="600"} 1
rollout_duration_seconds_bucket{status="Superseded",le="1200"} 1
rollout_duration_seconds_bucket{status="Superseded",le="1800"} 1
rollout_duration_seconds_bucket{status="Superseded",le="3600"} 1
rollout_duration_seconds_bucket{status="Superseded",le="7200"} 1
rollout_duration_seconds_bucket{status="Superseded",le="14400"} 1
rollout_duration_seconds_bucket{status="Superseded",le="28800"} 1
rollout_duration_seconds_bucket{status="Superseded",le="+Inf"} 1
rollout_duration_seconds_sum{status="Superseded"} 60
rollout_duration_seconds_count{status="Superseded"} 1
`
	m.EmitRolloutDuration(rollout.Status.Duration)

	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_WithManualPause tests that manual pause time is correctly calculated
func TestEmitRolloutDuration_WithManualPause(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-10 * time.Minute))
	finishedAt := now
	totalManualPauseDurationSeconds := int64(300) // 5 minutes
	completionStatus := v1alpha1.CompletionStatusPromoted

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout-pause",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt:                &startTime,
				FinishedAt:                      &finishedAt,
				CompletionStatus:                &completionStatus,
				TotalManualPauseDurationSeconds: &totalManualPauseDurationSeconds,
			},
		},
	}

	// Total: 10 minutes = 600 seconds
	// Progression: 10 minutes - 5 minutes pause = 300 seconds
	// Manual pause: 5 minutes = 300 seconds
	expected := `
# HELP rollout_manual_pause_duration_seconds Time spent in manual pause waiting for human intervention
# TYPE rollout_manual_pause_duration_seconds histogram
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="0"} 0
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="60"} 0
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="300"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="7200"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="14400"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="28800"} 1
rollout_manual_pause_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_manual_pause_duration_seconds_sum{status="Promoted"} 300
rollout_manual_pause_duration_seconds_count{status="Promoted"} 1

# HELP rollout_progression_duration_seconds Active progression time for a rollout (excluding manual pause time)
# TYPE rollout_progression_duration_seconds histogram
rollout_progression_duration_seconds_bucket{status="Promoted",le="30"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="60"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="120"} 0
rollout_progression_duration_seconds_bucket{status="Promoted",le="300"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="900"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_progression_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_progression_duration_seconds_sum{status="Promoted"} 300
rollout_progression_duration_seconds_count{status="Promoted"} 1

# HELP rollout_duration_seconds Total wall-clock time for a rollout from start to completion/abort/supersede
# TYPE rollout_duration_seconds histogram
rollout_duration_seconds_bucket{status="Promoted",le="30"} 0
rollout_duration_seconds_bucket{status="Promoted",le="60"} 0
rollout_duration_seconds_bucket{status="Promoted",le="120"} 0
rollout_duration_seconds_bucket{status="Promoted",le="300"} 0
rollout_duration_seconds_bucket{status="Promoted",le="600"} 1
rollout_duration_seconds_bucket{status="Promoted",le="1200"} 1
rollout_duration_seconds_bucket{status="Promoted",le="1800"} 1
rollout_duration_seconds_bucket{status="Promoted",le="3600"} 1
rollout_duration_seconds_bucket{status="Promoted",le="7200"} 1
rollout_duration_seconds_bucket{status="Promoted",le="14400"} 1
rollout_duration_seconds_bucket{status="Promoted",le="28800"} 1
rollout_duration_seconds_bucket{status="Promoted",le="+Inf"} 1
rollout_duration_seconds_sum{status="Promoted"} 600
rollout_duration_seconds_count{status="Promoted"} 1
`
	m.EmitRolloutDuration(rollout.Status.Duration)

	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_NilDurationStatus tests that no metrics are emitted when durationStatus is nil
func TestEmitRolloutDuration_NilDurationStatus(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: nil,
		},
	}

	// Should not panic and should not emit metrics
	m.EmitRolloutDuration(rollout.Status.Duration)

	expected := ``
	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_NilRolloutStartedAt tests that no metrics are emitted when rolloutStartedAt is nil
func TestEmitRolloutDuration_NilRolloutStartedAt(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: nil,
			},
		},
	}

	// Should not panic and should not emit metrics
	m.EmitRolloutDuration(rollout.Status.Duration)

	expected := ``
	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}

// TestEmitRolloutDuration_NilFinishedAt tests that no metrics are emitted when finishedAt is nil (rollout still in progress)
func TestEmitRolloutDuration_NilFinishedAt(t *testing.T) {
	m := NewMetricsServer(newFakeServerConfig())

	now := metav1.Now()
	startTime := metav1.NewTime(now.Add(-5 * time.Minute))

	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollout",
			Namespace: "default",
		},
		Status: v1alpha1.RolloutStatus{
			Duration: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &startTime,
				FinishedAt:       nil, // Still in progress
			},
		},
	}

	// Should not panic and should not emit metrics
	m.EmitRolloutDuration(rollout.Status.Duration)

	expected := ``
	err := testutil.GatherAndCompare(m.registry, strings.NewReader(expected), "rollout_duration_seconds", "rollout_progression_duration_seconds", "rollout_manual_pause_duration_seconds")
	require.NoError(t, err)
}
