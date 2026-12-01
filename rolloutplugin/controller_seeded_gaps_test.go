package rolloutplugin

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// Tests of five behaviours of the reconciler that no test held, unit or e2e: each of them is
// broken by one of the seeded bugs of test/e2e/seeded-bugs (rpl-01, rpl-02, rpl-03, rpl-13 and
// rpl-22), which the comment of its test names. On the harness of harness_test.go, as the tests of
// controller_test.go and controller_paths_test.go.

// finishTerminatedRun is what the analysis controller does to a run told to terminate: it ends
// Successful, with the message "Run Terminated".
func (h *reconcileHarness) finishTerminatedRun(name string) {
	h.t.Helper()
	_, run := h.state.run(h.key.Namespace, name)
	require.NotNil(h.t, run, "no AnalysisRun %s", name)
	require.True(h.t, run.Spec.Terminate, "AnalysisRun %s was not told to terminate", name)
	run.Status.Phase = v1alpha1.AnalysisPhaseSuccessful
	run.Status.Message = "Run Terminated"
	run.ResourceVersion = h.state.nextResourceVersion()
}

// deleteRunByUser is a delete of an AnalysisRun by someone else than the reconciler (a user with
// kubectl), so it is not among the writes the harness records for the reconciler.
func (h *reconcileHarness) deleteRunByUser(name string) {
	h.t.Helper()
	i, run := h.state.run(h.key.Namespace, name)
	require.NotNil(h.t, run, "no AnalysisRun %s", name)
	h.state.runs = slices.Delete(h.state.runs, i, i+1)
}

// healthyCondition returns the Healthy condition of the status, which must be there.
func healthyCondition(t *testing.T, rp *v1alpha1.RolloutPlugin) *v1alpha1.RolloutPluginCondition {
	t.Helper()
	cond := conditions.GetRolloutPluginCondition(rp.Status, v1alpha1.RolloutPluginConditionHealthy)
	require.NotNil(t, cond, "no Healthy condition")
	return cond
}

// TestRunReferencesFollowTheRunsWhileNoRolloutIsInProgress: once no rollout is in progress (it
// timed out, was aborted or completed), the reconciler cancels the background AnalysisRun and keeps
// refreshing the reference status has to it: the phase and message the run ends with once the
// analysis controller has terminated it, and no reference once the run is gone. Seeded bug rpl-01
// (rpl-01-stale-ar-refs-when-idle) stops the refresh, and the reference keeps saying Running.
func TestRunReferencesFollowTheRunsWhileNoRolloutIsInProgress(t *testing.T) {
	for name, tt := range map[string]struct {
		timeoutSeconds *int32
		// weightStuck is the stand-in plugin's: the pods of rev-2 never become available, and the
		// rollout stays at its first step.
		weightStuck bool
		// stop takes the rollout of rev-2, whose background run is Running, to where no rollout is
		// in progress, and to the reconcile after that.
		stop  func(h *reconcileHarness) *v1alpha1.RolloutPlugin
		phase v1alpha1.RolloutPluginPhase
	}{
		"timed out": {
			timeoutSeconds: int32Ptr(30),
			weightStuck:    true,
			stop: func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
				h.advance(40 * time.Second)
				cur := h.reconcileN(2)
				require.Equal(h.t, conditions.RolloutPluginTimedOutReason, progressingReason(h.t, cur))
				return cur
			},
			phase: v1alpha1.RolloutPluginPhaseDegraded,
		},
		"aborted": {
			stop: func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
				h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.Abort = true })
				cur := h.reconcileN(2)
				require.True(h.t, cur.Status.Aborted)
				return cur
			},
			phase: v1alpha1.RolloutPluginPhaseDegraded,
		},
		"completed": {
			stop: func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
				h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PauseConditions = nil })
				cur := h.reconcileN(3)
				completed := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionCompleted)
				require.NotNil(h.t, completed)
				require.Equal(h.t, corev1.ConditionTrue, completed.Status)
				return cur
			},
			phase: v1alpha1.RolloutPluginPhaseHealthy,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rp := canaryRolloutPlugin("idle-refs",
				v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
				v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
			)
			rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
			rp.Spec.TimeoutSeconds = tt.timeoutSeconds
			h := newReconcileHarness(t, rp, successTemplate())
			h.reconcile()
			h.plugin.deploy("rev-2")
			h.plugin.weightStuck = tt.weightStuck
			_, cur := h.reconcile()
			require.NotNil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
			background := cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Name
			require.Equal(t, "idle-refs-rev-2", background)
			h.setAnalysisRunPhase(background, v1alpha1.AnalysisPhaseRunning)
			_, cur = h.reconcile()
			require.True(t, conditions.IsRolloutPluginInProgress(&cur.Status))
			require.Equal(t, &v1alpha1.RolloutAnalysisRunStatus{Name: background, Status: v1alpha1.AnalysisPhaseRunning},
				cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)

			cur = tt.stop(h)
			assert.Equal(t, tt.phase, cur.Status.Phase)
			assert.True(t, h.analysisRun(background).Spec.Terminate, "the run is cancelled once no rollout is in progress")

			h.finishTerminatedRun(background)
			_, cur = h.reconcile()
			assert.Equal(t, &v1alpha1.RolloutAnalysisRunStatus{
				Name:    background,
				Status:  v1alpha1.AnalysisPhaseSuccessful,
				Message: "Run Terminated",
			}, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus, "the reference says how the run ended")
			assert.Nil(t, cur.Status.Canary.CurrentStepAnalysisRunStatus)
			assert.Equal(t, tt.phase, cur.Status.Phase)

			h.deleteRunByUser(background)
			_, cur = h.reconcile()
			assert.Nil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus, "no reference to a run that is gone")
			assert.Equal(t, tt.phase, cur.Status.Phase)
		})
	}
}

// TestFiveSuccessfulRunsAreKeptByDefault: without spec.analysis.successfulRunHistoryLimit, the
// garbage collection of the AnalysisRuns of old revisions keeps the five newest successful ones
// (defaults.DefaultAnalysisRunSuccessfulHistoryLimit) and deletes the others. Seeded bug rpl-02
// (rpl-02-success-history-limit) keeps ten.
func TestFiveSuccessfulRunsAreKeptByDefault(t *testing.T) {
	for name, analysis := range map[string]*v1alpha1.AnalysisRunStrategy{
		"no spec.analysis": nil,
		"spec.analysis without successfulRunHistoryLimit": {UnsuccessfulRunHistoryLimit: int32Ptr(1)},
	} {
		t.Run(name, func(t *testing.T) {
			rp := canaryRolloutPlugin("default-history",
				v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
				v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
			)
			rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
			rp.Spec.Analysis = analysis
			h := newReconcileHarness(t, rp, successTemplate())
			h.reconcile()
			h.plugin.deploy("rev-2")
			cur := h.reconcileN(3)
			require.Len(t, cur.Status.PauseConditions, 1, "the garbage collection runs while a rollout is in progress")
			// Seven successful runs of an old revision, old-successful-1 the newest.
			for i := 1; i <= 7; i++ {
				h.addRun(fmt.Sprintf("old-successful-%d", i), "rev-0", v1alpha1.AnalysisPhaseSuccessful, time.Duration(i)*time.Hour)
			}
			h.state.takeWrites()

			h.reconcile()
			assert.Equal(t, []string{
				"delete analysisruns/old-successful-6",
				"delete analysisruns/old-successful-7",
			}, h.state.takeWrites(), "the two oldest are deleted")
			assert.ElementsMatch(t, []string{
				"default-history-rev-2",
				"old-successful-1", "old-successful-2", "old-successful-3", "old-successful-4", "old-successful-5",
			}, h.runNames())

			h.reconcile()
			assert.Empty(t, h.state.takeWrites(), "five are kept")
		})
	}
}

// TestBackgroundRunThatCannotBeCreatedHoldsTheRollout: a background AnalysisRun the API server
// refuses to create is a reconciliation error, as a step run is (TestAnalysisRunCreateErrorResumesAtStep):
// the status says so, the rollout holds before its first step and the create is retried a second
// later, reported by one warning event while it repeats; once the create goes through, the rollout
// runs its steps with the run. Seeded bug rpl-03 (rpl-03-bg-create-error-dropped) drops the error,
// and the rollout goes on without background analysis.
func TestBackgroundRunThatCannotBeCreatedHoldsTheRollout(t *testing.T) {
	rp := canaryRolloutPlugin("bg-create-error",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	)
	rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
	h := newReconcileHarness(t, rp, successTemplate())
	events := h.withEvents()
	h.reconcile()
	refuse := true
	h.state.createAnalysisRunErr = func(run *v1alpha1.AnalysisRun) error {
		if refuse {
			return apierrors.NewForbidden(analysisRunResource, run.Name, errors.New("exceeded quota: analysisruns"))
		}
		return nil
	}
	h.plugin.deploy("rev-2")
	h.state.takeWrites()

	const refused = `analysisruns.argoproj.io "bg-create-error-rev-2" is forbidden: exceeded quota: analysisruns`
	for i := 0; i < 3; i++ {
		h.advance(time.Minute)
		result, cur := h.reconcile()
		assert.Equal(t, ctrl.Result{RequeueAfter: time.Second}, result)
		cond := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionProgressing)
		require.NotNil(t, cond)
		assert.Equal(t, corev1.ConditionFalse, cond.Status)
		assert.Equal(t, conditions.RolloutPluginReconciliationErrorReason, cond.Reason)
		assert.Equal(t, "Failed to reconcile AnalysisRuns: "+refused, cond.Message)
		assert.Equal(t, v1alpha1.RolloutPluginPhaseDegraded, cur.Status.Phase)
		assert.Nil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
		assert.Nil(t, cur.Status.CurrentStepIndex, "the first step is not run")
	}
	// What the code does. The second attempt writes the status again although nothing in it
	// changed but the order of its conditions: the Progressing condition, set back to Progressing
	// by the clear of a stale error and then to the persisted error, moves to the end of the list.
	// The third attempt writes nothing.
	assert.Equal(t, []string{
		"create analysisruns/bg-create-error-rev-2 -> refused",
		"patch rolloutplugins/bg-create-error/status",
		"create analysisruns/bg-create-error-rev-2 -> refused",
		"patch rolloutplugins/bg-create-error/status",
		"create analysisruns/bg-create-error-rev-2 -> refused",
	}, h.state.takeWrites())
	assert.Empty(t, h.plugin.setWeightCalls, "the workload is not touched")
	assert.Equal(t, []string{
		"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2",
		"Warning RolloutPluginReconciliationError: Reconciliation failed with error: " + refused,
	}, events.Entries())

	refuse = false
	_, cur := h.reconcile()
	require.NotNil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
	assert.Equal(t, "bg-create-error-rev-2", cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Name)
	assert.Equal(t, conditions.RolloutPluginProgressingReason, progressingReason(t, cur))
	assert.Equal(t, int32(1), stepIndex(t, cur))
	assert.Equal(t, []int32{20}, h.plugin.setWeightCalls)
}

// TestManualPauseReportedWhenTheRolloutPauses: setting spec.paused in the middle of a rollout is
// reported by a RolloutPluginPaused event in the reconcile that pauses the rollout, and not again
// while it stays paused; a pause after a resume is reported again. Seeded bug rpl-13
// (rpl-13-manual-pause-event-inverted) reports no event when the rollout pauses, and one on every
// later reconcile while it stays paused.
func TestManualPauseReportedWhenTheRolloutPauses(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("manual-pause-event",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(80)},
	))
	h.reconcile()
	h.plugin.deploy("rev-2")
	require.Equal(t, int32(1), stepIndex(t, h.reconcileN(1)))
	events := h.withEvents()
	const paused = "Normal RolloutPluginPaused: RolloutPlugin is paused"

	h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Spec.Paused = true })
	_, cur := h.reconcile()
	assert.Equal(t, v1alpha1.RolloutPluginPhasePaused, cur.Status.Phase)
	assert.Equal(t, []string{paused}, events.Entries(), "reported in the reconcile that pauses the rollout")

	for i := 0; i < 3; i++ {
		h.advance(time.Minute)
		_, cur = h.reconcile()
		assert.Equal(t, v1alpha1.RolloutPluginPhasePaused, cur.Status.Phase)
	}
	assert.Equal(t, []string{paused}, events.Entries(), "not reported again while it stays paused")
	assert.Equal(t, int32(1), stepIndex(t, cur))

	h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Spec.Paused = false })
	_, cur = h.reconcile()
	require.Equal(t, int32(2), stepIndex(t, cur))
	h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Spec.Paused = true })
	h.reconcileN(2)
	assert.Equal(t, []string{
		paused,
		"Normal RolloutPluginResumed: " + conditions.RolloutPluginResumedMessage,
		paused,
	}, events.Entries(), "a second pause is reported again")
}

// TestHealthyOnlyWhileConvergedAndNotPaused: the Healthy condition is True while no rollout is in
// progress, nothing is paused and every pod runs the stable revision and is available, and turns
// False when any of that stops being so: a rollout in progress, an aborted one, pods that are not
// available, or spec.paused even with every pod healthy (as for a Rollout). Seeded bug rpl-22
// (rpl-22-healthy-or-instead-of-and) keeps it True in each of these.
func TestHealthyOnlyWhileConvergedAndNotPaused(t *testing.T) {
	for name, change := range map[string]func(h *reconcileHarness) *v1alpha1.RolloutPlugin{
		"a rollout in progress": func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
			h.plugin.deploy("rev-2")
			_, cur := h.reconcile()
			require.Equal(h.t, int32(1), stepIndex(h.t, cur))
			require.Equal(h.t, v1alpha1.RolloutPluginPhaseProgressing, cur.Status.Phase)
			return cur
		},
		"an aborted rollout": func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
			h.plugin.deploy("rev-2")
			h.reconcileN(2)
			h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.Abort = true })
			_, cur := h.reconcile()
			require.True(h.t, cur.Status.Aborted)
			require.Equal(h.t, v1alpha1.RolloutPluginPhaseDegraded, cur.Status.Phase)
			return cur
		},
		"pods not available": func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
			h.plugin.unready = 2
			_, cur := h.reconcile()
			require.Equal(h.t, v1alpha1.RolloutPluginPhaseProgressing, cur.Status.Phase)
			return cur
		},
		"spec.paused with every pod healthy": func(h *reconcileHarness) *v1alpha1.RolloutPlugin {
			h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Spec.Paused = true })
			_, cur := h.reconcile()
			require.Equal(h.t, v1alpha1.RolloutPluginPhasePaused, cur.Status.Phase)
			return cur
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newReconcileHarness(t, canaryRolloutPlugin("healthy",
				v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
				v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
			))
			_, cur := h.reconcile()
			require.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
			healthy := healthyCondition(t, cur)
			assert.Equal(t, corev1.ConditionTrue, healthy.Status)
			assert.Equal(t, conditions.RolloutPluginHealthyMessage, healthy.Message)

			cur = change(h)
			healthy = healthyCondition(t, cur)
			assert.Equal(t, corev1.ConditionFalse, healthy.Status)
			assert.Equal(t, conditions.RolloutPluginHealthyReason, healthy.Reason)
			assert.Equal(t, conditions.RolloutPluginNotHealthyMessage, healthy.Message)
		})
	}
}
