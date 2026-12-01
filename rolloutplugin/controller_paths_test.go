package rolloutplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	controllerutil "github.com/argoproj/argo-rollouts/utils/controller"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

// Tests of paths of the reconciler that the tests of controller_test.go do not take, on the same
// harness: the errors of the plugin and of the API server, promoteFull in the cases it overrides
// or has nothing to do, the runs a RolloutPlugin no longer names in its status, the cache that is
// behind, and what is recorded as an event. Where the code does something that looks wrong, the
// test says so in a comment that begins "What the code does." and asserts it as it is.

// compactJSON is a JSON text without its spaces and line breaks.
func compactJSON(t *testing.T, text string) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, json.Compact(&out, []byte(text)))
	return out.String()
}

// failingPlugin is the stand-in plugin with errors for the methods controller_test.go's stand-in
// cannot fail.
type failingPlugin struct {
	*canaryWorkloadPlugin
	statusErr  error
	verifyErr  error
	promoteErr error
}

func (p *failingPlugin) GetResourceStatus(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin) (*ResourceStatus, error) {
	if p.statusErr != nil {
		p.statusCalls++
		return nil, p.statusErr
	}
	return p.canaryWorkloadPlugin.GetResourceStatus(ctx, rolloutPlugin)
}

func (p *failingPlugin) VerifyWeight(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin, weight int32) (bool, error) {
	if p.verifyErr != nil {
		return false, p.verifyErr
	}
	return p.canaryWorkloadPlugin.VerifyWeight(ctx, rolloutPlugin, weight)
}

func (p *failingPlugin) PromoteFull(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin) error {
	if p.promoteErr != nil {
		p.promoteCalls++
		return p.promoteErr
	}
	return p.canaryWorkloadPlugin.PromoteFull(ctx, rolloutPlugin)
}

// failing makes the reconciler use a failingPlugin around the harness's stand-in.
func (h *reconcileHarness) failing() *failingPlugin {
	p := &failingPlugin{canaryWorkloadPlugin: h.plugin}
	h.r.PluginManager.(*stubPluginManager).plugin = p
	return p
}

// withEvents gives the reconciler an event log.
func (h *reconcileHarness) withEvents() *eventLog {
	events := newEventLog()
	h.r.Recorder = events
	return events
}

// addRun puts an AnalysisRun of the RolloutPlugin, of a revision, into the harness, created at a
// time before the test's clock.
func (h *reconcileHarness) addRun(name, revision string, phase v1alpha1.AnalysisPhase, age time.Duration) {
	h.t.Helper()
	rp := h.get()
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: h.key.Namespace,
			Labels: map[string]string{
				v1alpha1.RolloutTypeLabel:           v1alpha1.RolloutTypeBackgroundRunLabel,
				v1alpha1.RolloutPluginRevisionLabel: analysisutil.RolloutPluginRevisionLabelValue(revision),
			},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(rp, v1alpha1.SchemeGroupVersion.WithKind("RolloutPlugin"))},
		},
		Status: v1alpha1.AnalysisRunStatus{Phase: phase},
	}
	_, err := h.state.storeAnalysisRun(h.key.Namespace, run)
	require.NoError(h.t, err)
	_, stored := h.state.run(h.key.Namespace, name)
	stored.CreationTimestamp = metav1.NewTime(h.now.Add(-age))
}

func (h *reconcileHarness) runNames() []string {
	names := []string{}
	for _, run := range h.analysisRuns() {
		names = append(names, run.Name)
	}
	return names
}

// TestMetricsRemovedOnceTheRolloutPluginIsGone is the third row of TestDeletionCleanupFinalizer:
// the reconcile that finds the RolloutPlugin gone removes its rolloutplugin_reconcile series.
func TestMetricsRemovedOnceTheRolloutPluginIsGone(t *testing.T) {
	defaults.SetMetricCleanupDelaySeconds(0)
	t.Cleanup(func() { defaults.SetMetricCleanupDelaySeconds(defaults.DefaultMetricCleanupDelay) })
	h := newReconcileHarness(t, canaryRolloutPlugin("metrics-gone", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	h.r.MetricsServer = metrics.NewMetricsServer(metrics.ServerConfig{K8SRequestProvider: &metrics.K8sRequestsCountProvider{}})
	_, err := h.reconcileRequest()
	require.NoError(t, err)
	require.True(t, hasReconcileMetric(t, "metrics-gone"))
	require.NoError(t, h.delete(context.Background(), h.get()))

	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, 1, h.plugin.cleanupCalls)
	assert.Nil(t, h.state.rp, "gone once the cleanup removed the last finalizer")
	assert.True(t, hasReconcileMetric(t, "metrics-gone"), "the series stays while the object is there")

	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return !hasReconcileMetric(t, "metrics-gone") }, 5*time.Second, 10*time.Millisecond)
}

// TestStartEventRecordedAgainAfterAConflict: the rollout of a revision is reported as started
// before the status that records it is written. When the first attempt ends in a conflict,
// nothing is written, and the next attempt starts the rollout again.
func TestStartEventRecordedAgainAfterAConflict(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("start-twice", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	events := h.withEvents()
	h.reconcile()
	h.plugin.deploy("rev-2")

	h.plugin.setWeightErr = apierrors.NewConflict(v1alpha1.Resource("statefulsets"), "my-sts", errors.New("modified"))
	_, err := h.r.reconcile(context.Background(), h.get(), log.WithField("test", t.Name()))
	require.True(t, apierrors.IsConflict(err))
	h.plugin.setWeightErr = nil
	cur := h.reconcileN(3)
	require.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)

	// What the code does. One revision, two start events: the conflict returned before the status
	// write, so the retry took the rollout for a new one.
	assert.Equal(t, []string{
		"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2",
		"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2",
		"Normal RolloutPluginCompleted: RolloutPlugin completed update to revision rev-2",
	}, events.Entries())
}

// TestEventMessageIsUsedAsAFormat: some events are recorded with a message built from the spec or
// an error as the format string, and the recorder formats it.
func TestEventMessageIsUsedAsAFormat(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("percent", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	events := h.withEvents()
	h.plugin.validateErr = errors.New(`maxUnavailable "25%" is not allowed`)
	_, cur := h.reconcile()

	assert.Equal(t, `InvalidSpec: Plugin 'argoproj/statefulset' rejected the spec: maxUnavailable "25%" is not allowed`, cur.Status.Message)
	// What the code does. The status has the text; the event has a formatting error where the
	// percent sign was.
	assert.Equal(t, []string{
		`Warning RolloutPluginInvalidSpec: Plugin 'argoproj/statefulset' rejected the spec: maxUnavailable "25%!"(MISSING) is not allowed`,
	}, events.Entries())
}

// TestDeletedEventWhileAnotherFinalizerRemains: the cleanup of a deleted RolloutPlugin records
// RolloutPluginDeleted when it removes its own finalizer, also while another finalizer keeps the
// object.
func TestDeletedEventWhileAnotherFinalizerRemains(t *testing.T) {
	rp := canaryRolloutPlugin("deleted-event", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)})
	rp.Finalizers = []string{"example.com/keep"}
	h := newReconcileHarness(t, rp)
	events := h.withEvents()
	_, err := h.reconcileRequest()
	require.NoError(t, err)
	require.NoError(t, h.delete(context.Background(), h.get()))
	h.state.takeWrites()

	_, err = h.reconcileRequest()
	require.NoError(t, err)
	cur := h.get()
	assert.NotNil(t, cur.DeletionTimestamp)
	assert.Equal(t, []string{"example.com/keep"}, cur.Finalizers)
	assert.Equal(t, []string{"patch rolloutplugins/deleted-event"}, h.state.takeWrites())
	// What the code does. The event says the RolloutPlugin is deleted; it is still there,
	// waiting for the other finalizer.
	assert.Equal(t, []string{"Normal RolloutPluginDeleted: RolloutPlugin 'deleted-event' deleted"}, events.Entries())

	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, 1, h.plugin.cleanupCalls, "no cleanup without its finalizer")
	assert.Empty(t, h.state.takeWrites())
	assert.Len(t, events.Entries(), 1)
}

// TestFinalizerPatchFromAStaleReadIsRefused: the finalizer is added with the resourceVersion of
// the RolloutPlugin the reconcile read, so that a finalizer someone else added after that read is
// not dropped: the patch is refused and Reconcile returns the conflict.
func TestFinalizerPatchFromAStaleReadIsRefused(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("stale-finalizer", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Finalizers = []string{"example.com/other"} })
	h.state.cacheBehind = true

	_, err := h.reconcileRequest()
	assert.True(t, apierrors.IsConflict(err), "got %v", err)
	assert.Equal(t, []string{"example.com/other"}, h.get().Finalizers)
	assert.Equal(t, []string{"patch rolloutplugins/stale-finalizer -> refused"}, h.state.takeWrites())

	h.state.cacheBehind = false
	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, []string{"example.com/other", DeletionCleanupFinalizer}, h.get().Finalizers)
	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, []string{"example.com/other", DeletionCleanupFinalizer}, h.get().Finalizers, "added once")
}

// TestReconcileWaitsForTheCache: a reconcile that reads a RolloutPlugin older than the
// controller's own last write to it does nothing but requeue.
func TestReconcileWaitsForTheCache(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("stale-cache",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	))
	_, err := h.reconcileRequest()
	require.NoError(t, err)
	h.plugin.deploy("rev-2")
	_, err = h.reconcileRequest()
	require.NoError(t, err)
	require.Equal(t, int32(1), stepIndex(t, h.get()))
	h.state.takeWrites()
	statusCalls := h.plugin.statusCalls

	h.state.cacheBehind = true
	result, err := h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{RequeueAfter: controllerutil.StaleCacheRequeueDelay}, result)
	assert.Empty(t, h.state.takeWrites())
	assert.Equal(t, statusCalls, h.plugin.statusCalls, "the plugin is not asked")
	assert.Equal(t, []int32{20}, h.plugin.setWeightCalls)

	h.state.cacheBehind = false
	_, err = h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, int32(2), stepIndex(t, h.get()))
	assert.Equal(t, []int32{20, 60}, h.plugin.setWeightCalls)
}

// TestReconcileWaitsForTheCacheAfterItsFinalizer: the patch that adds the finalizer is a write
// the next reconcile waits for too, when no status write came after it.
func TestReconcileWaitsForTheCacheAfterItsFinalizer(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("stale-finalizer-write", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)}))
	h.reconcileN(2)
	h.state.takeWrites()

	_, err := h.reconcileRequest()
	require.NoError(t, err)
	require.Equal(t, []string{"patch rolloutplugins/stale-finalizer-write"}, h.state.takeWrites(), "the finalizer, and no status to write")
	h.state.cacheBehind = true
	result, err := h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{RequeueAfter: controllerutil.StaleCacheRequeueDelay}, result)
	assert.Empty(t, h.state.takeWrites())
}

// TestStatusPatchConflict: the status is written with the resourceVersion of the RolloutPlugin
// the reconcile read. A status written by someone else since (a user's abort) makes the write a
// Conflict, which reconcile returns without writing, and the user's change stays.
func TestStatusPatchConflict(t *testing.T) {
	t.Run("from a stale read", func(t *testing.T) {
		h := newReconcileHarness(t, canaryRolloutPlugin("status-conflict",
			v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
			v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
		))
		h.reconcile()
		h.plugin.deploy("rev-2")
		read := h.get()
		h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.Abort = true })
		h.state.takeWrites()

		_, err := h.r.reconcile(context.Background(), read, log.WithField("test", t.Name()))
		assert.True(t, apierrors.IsConflict(err), "got %v", err)
		assert.Equal(t, []string{"patch rolloutplugins/status-conflict/status -> refused"}, h.state.takeWrites())
		cur := h.get()
		assert.True(t, cur.Status.Abort)
		assert.Nil(t, cur.Status.CurrentStepIndex)

		_, cur = h.reconcile()
		assert.True(t, cur.Status.Aborted, "the next reconcile reads the abort")
	})

	t.Run("refused by the API server", func(t *testing.T) {
		h := newReconcileHarness(t, canaryRolloutPlugin("status-refused", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)}))
		events := h.withEvents()
		h.reconcile()
		h.plugin.deploy("rev-2")
		h.state.patchStatusErr = func() error {
			return apierrors.NewConflict(rolloutPluginResource, "status-refused", errors.New("modified"))
		}
		_, err := h.r.reconcile(context.Background(), h.get(), log.WithField("test", t.Name()))
		assert.True(t, apierrors.IsConflict(err), "got %v", err)
		assert.Nil(t, h.get().Status.CurrentStepIndex, "nothing written")
		// The SetWeight of step 0 was made: the status write comes after it.
		assert.Equal(t, []int32{20}, h.plugin.setWeightCalls)
		assert.Equal(t, []string{"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2"}, events.Entries(),
			"a failed status write is not an event")
	})
}

// TestPromoteFullOverridesATimeout: a rollout that timed out without timeoutAbort is fully
// promoted when promoteFull is set.
func TestPromoteFullOverridesATimeout(t *testing.T) {
	rp := canaryRolloutPlugin("promote-timeout",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(80)},
	)
	rp.Spec.TimeoutSeconds = int32Ptr(30)
	h := newReconcileHarness(t, rp)
	h.reconcile()
	h.plugin.deploy("rev-2")
	h.plugin.weightStuck = true
	h.reconcileN(2)
	h.advance(40 * time.Second)
	cur := h.reconcileN(2)
	require.Equal(t, conditions.RolloutPluginTimedOutReason, progressingReason(t, cur))

	h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PromoteFull = true })
	_, cur = h.reconcile()
	assert.Equal(t, 1, h.plugin.promoteCalls)
	assert.False(t, cur.Status.PromoteFull)
	cur = h.reconcileN(1)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
	assert.Nil(t, conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionProgressing),
		"the TimedOut condition is gone with the completion")
	assert.Equal(t, []int32{50}, h.plugin.setWeightCalls[:1])
	assert.NotContains(t, h.plugin.weightChanges, int32(80), "the remaining step is skipped")
	assert.False(t, cur.Status.Aborted)
}

// TestPromoteFullClearsSpecPaused: promoteFull on a manually paused rollout takes spec.paused off
// with a patch of the RolloutPlugin before the status is written, and promotes.
func TestPromoteFullClearsSpecPaused(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("promote-paused",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	))
	h.reconcile()
	h.plugin.deploy("rev-2")
	h.reconcileN(1)
	events := h.withEvents()
	h.updateSpec(func(rp *v1alpha1.RolloutPlugin) { rp.Spec.Paused = true })
	cur := h.reconcileN(2)
	require.Equal(t, v1alpha1.RolloutPluginPhasePaused, cur.Status.Phase)
	assert.Equal(t, []string{"Normal RolloutPluginPaused: RolloutPlugin is paused"}, events.Entries(), "a manual pause is reported once")
	generation := cur.Generation
	h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PromoteFull = true })

	// A refused patch of spec.paused ends the reconcile with its error, before the status.
	h.state.patchErr = func() error {
		return apierrors.NewForbidden(rolloutPluginResource, "promote-paused", errors.New("denied"))
	}
	h.state.takeWrites()
	_, err := h.r.reconcile(context.Background(), h.get(), log.WithField("test", t.Name()))
	assert.True(t, apierrors.IsForbidden(err), "got %v", err)
	assert.Equal(t, []string{"patch rolloutplugins/promote-paused -> refused"}, h.state.takeWrites())
	assert.True(t, h.get().Spec.Paused)
	assert.Zero(t, h.plugin.promoteCalls)
	h.state.patchErr = nil

	_, cur = h.reconcile()
	assert.False(t, cur.Spec.Paused)
	assert.Equal(t, generation+1, cur.Generation)
	// What the code does. The status written in the same reconcile says it observed the generation
	// the reconcile started from, not the one its own patch made; the next reconcile catches up.
	assert.Equal(t, generation, cur.Status.ObservedGeneration)
	assert.Equal(t, []string{
		"patch rolloutplugins/promote-paused",
		"patch rolloutplugins/promote-paused/status",
	}, h.state.takeWrites())
	assert.Equal(t, `{"spec":{"paused":null}}`, h.state.lastPatchOf("rolloutplugins", ""))
	assert.Equal(t, 1, h.plugin.promoteCalls)
	assert.Equal(t, []int32{20}, h.plugin.setWeightCalls)

	cur = h.reconcileN(1)
	assert.Equal(t, cur.Generation, cur.Status.ObservedGeneration)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
}

// TestPromoteFullWithNothingToPromote: promoteFull on a rollout that is not in progress is
// cleared, reported, and does not promote the next revision.
func TestPromoteFullWithNothingToPromote(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("promote-nothing",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
	))
	events := h.withEvents()
	_, cur := h.reconcile()
	require.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)

	h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PromoteFull = true })
	_, cur = h.reconcile()
	assert.False(t, cur.Status.PromoteFull)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
	assert.Zero(t, h.plugin.promoteCalls)
	assert.Equal(t, []string{"Normal RolloutPluginPromoteFullNoOp: No rollout in progress to promote"}, events.Entries())

	h.plugin.deploy("rev-2")
	cur = h.reconcileN(2)
	assert.Equal(t, int32(1), stepIndex(t, cur), "the next revision runs its steps")
	assert.Len(t, cur.Status.PauseConditions, 1)
	assert.Zero(t, h.plugin.promoteCalls)
}

// TestResourceStatusErrorRetried: a failed GetResourceStatus is a ReconciliationError in the
// status, retried after a second, with no event; the rollout goes on at its step afterwards.
func TestResourceStatusErrorRetried(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("status-error",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	))
	events := h.withEvents()
	h.reconcile()
	h.plugin.deploy("rev-2")
	h.reconcileN(1)
	plugin := h.failing()
	plugin.statusErr = errors.New("informer not synced")

	result, cur := h.reconcile()
	assert.Equal(t, ctrl.Result{RequeueAfter: time.Second}, result)
	cond := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionProgressing)
	require.NotNil(t, cond)
	assert.Equal(t, corev1.ConditionFalse, cond.Status)
	assert.Equal(t, conditions.RolloutPluginReconciliationErrorReason, cond.Reason)
	assert.Equal(t, "Failed to get resource status: informer not synced", cond.Message)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseDegraded, cur.Status.Phase)
	assert.Equal(t, int32(1), stepIndex(t, cur))
	assert.Equal(t, []string{"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2"}, events.Entries())

	plugin.statusErr = nil
	_, cur = h.reconcile()
	assert.Equal(t, int32(2), stepIndex(t, cur))
	assert.Equal(t, conditions.RolloutPluginProgressingReason, progressingReason(t, cur))
	assert.Equal(t, []int32{20, 60}, h.plugin.setWeightCalls)
}

// TestPromoteFullErrorReported: a failed PromoteFull after the last step is in status.message,
// reported on every attempt and retried after errorRetryDelay; the rollout stays Progressing.
func TestPromoteFullErrorReported(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("promote-error", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	events := h.withEvents()
	h.reconcile()
	h.plugin.deploy("rev-2")
	cur := h.reconcileN(1)
	require.Equal(t, int32(1), stepIndex(t, cur))
	plugin := h.failing()
	plugin.promoteErr = errors.New("partition patch refused")

	for i := 0; i < 2; i++ {
		var result ctrl.Result
		result, cur = h.reconcile()
		assert.Equal(t, ctrl.Result{RequeueAfter: errorRetryDelay}, result)
		assert.Equal(t, "Failed to promote: partition patch refused", cur.Status.Message)
		assert.Equal(t, v1alpha1.RolloutPluginPhaseProgressing, cur.Status.Phase)
	}
	assert.Equal(t, []string{
		"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2",
		"Warning RolloutPluginReconciliationError: Reconciliation failed with error: partition patch refused",
		"Warning RolloutPluginReconciliationError: Reconciliation failed with error: partition patch refused",
	}, events.Entries())

	plugin.promoteErr = nil
	cur = h.reconcileN(2)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
}

// TestSetWeightErrorAtAPauseOrAnalysisStep: a pause or an analysis step sets the weight of the
// step before it again on every reconcile, and a failure of that SetWeight holds the step as a
// failed setWeight step does.
func TestSetWeightErrorAtAPauseOrAnalysisStep(t *testing.T) {
	for name, step := range map[string]v1alpha1.PluginCanaryStep{
		"pause":    {Pause: &v1alpha1.RolloutPause{}},
		"analysis": analysisStep(),
	} {
		t.Run(name, func(t *testing.T) {
			h := newReconcileHarness(t, canaryRolloutPlugin("set-weight-"+name,
				v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
				step,
				v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
			), successTemplate())
			events := h.withEvents()
			h.reconcile()
			h.plugin.deploy("rev-2")
			cur := h.reconcileN(1)
			require.Equal(t, int32(1), stepIndex(t, cur))
			h.plugin.setWeightErr = errors.New("admission webhook denied the patch")

			for i := 0; i < 2; i++ {
				var result ctrl.Result
				result, cur = h.reconcile()
				assert.Equal(t, ctrl.Result{RequeueAfter: errorRetryDelay}, result)
				assert.Equal(t, int32(1), stepIndex(t, cur))
				assert.Equal(t, "Failed to set weight: admission webhook denied the patch", cur.Status.Message)
			}
			assert.Equal(t, []int32{20, 20, 20}, h.plugin.setWeightCalls, "the weight of step 0, at step 1")
			assert.Equal(t, 2, countEvents(events.Events(), conditions.RolloutPluginReconciliationErrorReason))
			assert.Empty(t, cur.Status.PauseConditions, "the pause step does not pause before its weight is set")
			if step.Analysis != nil {
				// The AnalysisRuns are reconciled before the step: the run of the analysis step is
				// there although the step's weight could not be set.
				require.NotNil(t, cur.Status.Canary.CurrentStepAnalysisRunStatus)
				assert.Len(t, h.analysisRuns(), 1)
			}
		})
	}
}

// TestEmptyStepIsAnInvalidSpec: a step of no type known to this version (an empty step, or one
// of a newer CRD) is refused by the spec validation before the steps run; the skip that
// processCanaryRollout has for it is reached only when it is called on its own.
func TestEmptyStepIsAnInvalidSpec(t *testing.T) {
	rp := canaryRolloutPlugin("empty-step",
		v1alpha1.PluginCanaryStep{},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	)
	h := newReconcileHarness(t, rp)
	h.plugin.deploy("rev-2")
	_, cur := h.reconcile()
	cond := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionInvalidSpec)
	require.NotNil(t, cond)
	assert.Contains(t, cond.Message, "spec.strategy.canary.steps[0]")
	assert.Empty(t, h.plugin.setWeightCalls)

	// What the code does. processCanaryRollout skips such a step "for forward compatibility",
	// which reconcile never lets it reach.
	status := cur.Status.DeepCopy()
	status.CurrentStepIndex = int32Ptr(0)
	result, err := h.r.processCanaryRollout(context.Background(), cur, status, h.plugin,
		&pauseContext{rolloutPlugin: cur, log: log.WithField("test", t.Name())}, log.WithField("test", t.Name()))
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.Equal(t, int32(1), *status.CurrentStepIndex)
	assert.Equal(t, "Completed step 0", status.Message)
}

// TestRequeueWhileTheWorkloadConverges: a rollout not in progress is looked at again after 3 s
// while its pods are not all Ready, and not once they are.
func TestRequeueWhileTheWorkloadConverges(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("converging", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	h.plugin.unready = 2
	result, cur := h.reconcile()
	assert.Equal(t, ctrl.Result{RequeueAfter: 3 * time.Second}, result)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseProgressing, cur.Status.Phase)

	h.plugin.unready = 0
	result, cur = h.reconcile()
	assert.Equal(t, ctrl.Result{}, result)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
}

// TestErrorsAreReportedThreeWays: an error of the plugin manager, of the workload read or of
// GetResourceStatus is written to the status and not recorded as an event; an error reconciling
// the AnalysisRuns or aborting is recorded once while it repeats; an error of a step (SetWeight,
// VerifyWeight, PromoteFull) or of the deletion cleanup is recorded on every attempt.
func TestErrorsAreReportedThreeWays(t *testing.T) {
	for name, tt := range map[string]struct {
		steps []v1alpha1.PluginCanaryStep
		// before is run after the rollout of rev-2 has reached step 1, fail makes it fail.
		before func(h *reconcileHarness)
		fail   func(h *reconcileHarness)
		// reconcile is one attempt.
		reconcile func(h *reconcileHarness)
		reason    string
		events    int
	}{
		"plugin manager": {
			fail: func(h *reconcileHarness) {
				h.r.PluginManager.(*stubPluginManager).err = errors.New("plugin process exited")
			},
		},
		"workload read": {
			fail: func(h *reconcileHarness) { h.state.workloadName = "another" },
		},
		"GetResourceStatus": {
			fail: func(h *reconcileHarness) { h.failing().statusErr = errors.New("informer not synced") },
		},
		"AnalysisRun create": {
			steps: []v1alpha1.PluginCanaryStep{{SetWeight: int32Ptr(20)}, analysisStep()},
			fail: func(h *reconcileHarness) {
				h.state.createAnalysisRunErr = func(*v1alpha1.AnalysisRun) error { return errors.New("quota exceeded") }
			},
			reason: conditions.RolloutPluginReconciliationErrorReason, events: 1,
		},
		"abort": {
			fail: func(h *reconcileHarness) {
				h.plugin.abortErr = errors.New("connection refused")
				h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.Abort = true })
			},
			reason: conditions.RolloutPluginReconciliationErrorReason, events: 1,
		},
		"SetWeight": {
			fail:   func(h *reconcileHarness) { h.plugin.setWeightErr = errors.New("denied") },
			reason: conditions.RolloutPluginReconciliationErrorReason, events: 3,
		},
		"VerifyWeight": {
			fail:   func(h *reconcileHarness) { h.failing().verifyErr = errors.New("pods unreadable") },
			reason: conditions.RolloutPluginReconciliationErrorReason, events: 3,
		},
		"PromoteFull": {
			steps:  []v1alpha1.PluginCanaryStep{{SetWeight: int32Ptr(20)}},
			fail:   func(h *reconcileHarness) { h.failing().promoteErr = errors.New("denied") },
			reason: conditions.RolloutPluginReconciliationErrorReason, events: 3,
		},
		"deletion cleanup": {
			fail: func(h *reconcileHarness) {
				h.plugin.deletionCleanupErr = errors.New("denied")
				h.state.rp.Finalizers = []string{DeletionCleanupFinalizer}
				require.NoError(h.t, h.delete(context.Background(), h.get()))
			},
			reconcile: func(h *reconcileHarness) {
				result, err := h.reconcileRequest()
				require.NoError(h.t, err)
				assert.Equal(h.t, ctrl.Result{RequeueAfter: errorRetryDelay}, result)
			},
			reason: "RolloutPluginDeletionCleanupFailed", events: 3,
		},
	} {
		t.Run(name, func(t *testing.T) {
			steps := tt.steps
			if steps == nil {
				steps = []v1alpha1.PluginCanaryStep{{SetWeight: int32Ptr(20)}, {SetWeight: int32Ptr(60)}}
			}
			h := newReconcileHarness(t, canaryRolloutPlugin("errors", steps...), successTemplate())
			h.reconcile()
			h.plugin.deploy("rev-2")
			require.Equal(t, int32(1), stepIndex(t, h.reconcileN(1)))
			events := h.withEvents()
			tt.fail(h)
			for i := 0; i < 3; i++ {
				if tt.reconcile != nil {
					tt.reconcile(h)
				} else {
					h.reconcile()
				}
			}
			reasons := events.Events()
			if tt.reason == "" {
				assert.Empty(t, reasons)
				cur := h.get()
				assert.Equal(t, conditions.RolloutPluginReconciliationErrorReason, progressingReason(t, cur))
				return
			}
			assert.Equal(t, tt.events, countEvents(reasons, tt.reason), "%v", events.Entries())
			assert.Len(t, reasons, tt.events, "no other event: %v", events.Entries())
		})
	}
}

// TestRunsNoLongerInStatus: the AnalysisRuns of the RolloutPlugin that its status no longer names
// are cancelled while they run, kept within the history limits or while their revision is the
// stable or the updated one, and deleted beyond the limits; runs of another owner are left alone.
func TestRunsNoLongerInStatus(t *testing.T) {
	setup := func(t *testing.T, name string) *reconcileHarness {
		rp := canaryRolloutPlugin(name,
			v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
			v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
		)
		rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
		rp.Spec.Analysis = &v1alpha1.AnalysisRunStrategy{SuccessfulRunHistoryLimit: int32Ptr(1), UnsuccessfulRunHistoryLimit: int32Ptr(1)}
		h := newReconcileHarness(t, rp, successTemplate())
		h.reconcile()
		h.plugin.deploy("rev-2")
		cur := h.reconcileN(3)
		require.Len(t, cur.Status.PauseConditions, 1)
		require.NotNil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
		return h
	}

	t.Run("a run of the previous revision is cancelled", func(t *testing.T) {
		h := setup(t, "cancelled")
		previous := h.get().Status.Canary.CurrentBackgroundAnalysisRunStatus.Name
		h.state.takeWrites()

		h.plugin.deploy("rev-3")
		_, cur := h.reconcile()
		require.NotNil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
		current := cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Name
		assert.Equal(t, "cancelled-rev-3", current)
		assert.True(t, h.analysisRun(previous).Spec.Terminate)
		assert.False(t, h.analysisRun(current).Spec.Terminate)
		assert.Equal(t, []string{
			"create analysisruns/cancelled-rev-3",
			"patch analysisruns/" + previous,
			"patch rolloutplugins/cancelled/status",
		}, h.state.takeWrites())

		_, _ = h.reconcile()
		assert.NotContains(t, h.state.takeWrites(), "patch analysisruns/"+previous, "a run told to terminate is not told again")
	})

	t.Run("kept and deleted by the history limits", func(t *testing.T) {
		h := setup(t, "history")
		h.addRun("old-successful-1", "rev-0", v1alpha1.AnalysisPhaseSuccessful, 3*time.Hour)
		h.addRun("old-successful-2", "rev-0", v1alpha1.AnalysisPhaseSuccessful, 2*time.Hour)
		h.addRun("old-failed-1", "rev-0", v1alpha1.AnalysisPhaseFailed, 90*time.Minute)
		h.addRun("old-failed-2", "rev-0", v1alpha1.AnalysisPhaseError, time.Hour)
		h.addRun("old-running", "rev-0", v1alpha1.AnalysisPhaseRunning, 4*time.Hour)
		h.addRun("stable-successful", "rev-1", v1alpha1.AnalysisPhaseSuccessful, 5*time.Hour)
		h.addRun("stable-failed", "rev-1", v1alpha1.AnalysisPhaseFailed, 6*time.Hour)
		h.state.takeWrites()

		h.reconcile()
		assert.Equal(t, []string{
			"patch analysisruns/old-running",
			"delete analysisruns/old-failed-1",
			"delete analysisruns/old-successful-1",
		}, h.state.takeWrites(), "the newest first")
		assert.ElementsMatch(t, []string{
			"history-rev-2", "old-successful-2", "old-failed-2", "old-running", "stable-successful", "stable-failed",
		}, h.runNames(), "the newest run of each kind is kept, and every run of the stable revision")
	})

	t.Run("a run of another owner is left alone", func(t *testing.T) {
		h := setup(t, "other-owner")
		h.addRun("someone-elses", "rev-0", v1alpha1.AnalysisPhaseRunning, time.Hour)
		_, stored := h.state.run(h.key.Namespace, "someone-elses")
		stored.OwnerReferences[0].UID = "another-uid"
		h.addRun("someone-elses-old", "rev-0", v1alpha1.AnalysisPhaseSuccessful, 3*time.Hour)
		_, stored = h.state.run(h.key.Namespace, "someone-elses-old")
		stored.OwnerReferences[0].UID = "another-uid"
		h.addRun("someone-elses-older", "rev-0", v1alpha1.AnalysisPhaseSuccessful, 4*time.Hour)
		_, stored = h.state.run(h.key.Namespace, "someone-elses-older")
		stored.OwnerReferences[0].UID = "another-uid"
		h.state.takeWrites()

		h.reconcile()
		assert.Empty(t, h.state.takeWrites())
		assert.False(t, h.analysisRun("someone-elses").Spec.Terminate)
	})

	t.Run("a run the cache has not seen is read from the API server", func(t *testing.T) {
		h := setup(t, "not-in-cache")
		name := h.get().Status.Canary.CurrentBackgroundAnalysisRunStatus.Name
		h.state.notInCache = map[string]bool{name: true}
		h.setAnalysisRunPhase(name, v1alpha1.AnalysisPhaseRunning)
		h.state.takeWrites()

		_, cur := h.reconcile()
		require.NotNil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
		assert.Equal(t, name, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Name)
		assert.Equal(t, v1alpha1.AnalysisPhaseRunning, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Status)
		assert.Equal(t, []string{"patch rolloutplugins/not-in-cache/status"}, h.state.takeWrites(), "no create of a run that is there")
	})

	t.Run("a run of an old revision is cancelled once the rollout is not in progress", func(t *testing.T) {
		h := setup(t, "not-in-progress")
		h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PauseConditions = nil })
		cur := h.reconcileN(4)
		require.Equal(t, v1alpha1.RolloutPluginPhaseHealthy, cur.Status.Phase)
		h.addRun("old-running", "rev-0", v1alpha1.AnalysisPhaseRunning, time.Hour)
		h.state.takeWrites()

		h.reconcile()
		assert.Equal(t, []string{"patch analysisruns/old-running"}, h.state.takeWrites())
		assert.True(t, h.analysisRun("old-running").Spec.Terminate)
	})

	t.Run("a run that is gone when it is cancelled", func(t *testing.T) {
		h := setup(t, "gone")
		previous := h.get().Status.Canary.CurrentBackgroundAnalysisRunStatus.Name
		h.state.patchAnalysisRunErr = func(name string) error {
			return apierrors.NewNotFound(analysisRunResource, name)
		}
		h.plugin.deploy("rev-3")
		_, cur := h.reconcile()
		assert.Equal(t, "gone-rev-3", cur.Status.Canary.CurrentBackgroundAnalysisRunStatus.Name)
		assert.Contains(t, h.state.takeWrites(), "patch analysisruns/"+previous+" -> refused")
	})
}

// TestAnalysisRunsOfARolloutPlugin: the runs a RolloutPlugin creates, by name, labels,
// annotations and owner, and the events of their phases.
func TestAnalysisRunsOfARolloutPlugin(t *testing.T) {
	rp := canaryRolloutPlugin("runs",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		analysisStep(),
		v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
	)
	rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
	rp.Spec.Strategy.Canary.Steps[1].Analysis.AnalysisRunMetadata = &v1alpha1.AnalysisRunMetadata{
		Labels:      map[string]string{"team": "a", v1alpha1.RolloutTypeLabel: "overridden"},
		Annotations: map[string]string{"note": "b"},
	}
	h := newReconcileHarness(t, rp, successTemplate())
	h.r.InstanceID = "instance-a"
	events := h.withEvents()
	h.reconcile()
	h.plugin.deploy("rev-2")
	cur := h.reconcileN(2)
	require.Equal(t, int32(1), stepIndex(t, cur))
	require.Equal(t, []string{"runs-rev-2", "runs-rev-2-1"}, h.runNames())

	owner := []metav1.OwnerReference{*metav1.NewControllerRef(h.get(), v1alpha1.SchemeGroupVersion.WithKind("RolloutPlugin"))}
	background := h.analysisRun("runs-rev-2")
	assert.Equal(t, map[string]string{
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypeBackgroundRunLabel,
		v1alpha1.RolloutPluginRevisionLabel:   analysisutil.RolloutPluginRevisionLabelValue("rev-2"),
		v1alpha1.LabelKeyControllerInstanceID: "instance-a",
	}, background.Labels)
	assert.Equal(t, map[string]string{v1alpha1.RolloutPluginRevisionAnnotation: "rev-2"}, background.Annotations)
	assert.Equal(t, owner, background.OwnerReferences)
	step := h.analysisRun("runs-rev-2-1")
	assert.Equal(t, map[string]string{
		"team":                                "a",
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypeStepLabel,
		v1alpha1.RolloutPluginRevisionLabel:   analysisutil.RolloutPluginRevisionLabelValue("rev-2"),
		v1alpha1.RolloutCanaryStepIndexLabel:  "1",
		v1alpha1.LabelKeyControllerInstanceID: "instance-a",
	}, step.Labels)
	assert.Equal(t, map[string]string{"note": "b", v1alpha1.RolloutPluginRevisionAnnotation: "rev-2"}, step.Annotations)
	assert.Equal(t, owner, step.OwnerReferences)
	assert.Equal(t, "http://example.com", step.Spec.Metrics[0].Provider.Web.URL)

	h.setAnalysisRunPhase("runs-rev-2-1", v1alpha1.AnalysisPhaseRunning)
	h.reconcile()
	h.setAnalysisRunPhase("runs-rev-2-1", v1alpha1.AnalysisPhaseSuccessful)
	cur = h.reconcileN(2)
	assert.Equal(t, int32(2), stepIndex(t, cur))
	h.setAnalysisRunPhase("runs-rev-2", v1alpha1.AnalysisPhaseFailed)
	h.reconcile()
	assert.Equal(t, []string{
		"Normal RolloutPluginProgressing: RolloutPlugin updated to revision rev-2",
		"Normal RolloutPluginAnalysisRunRunning: Step Analysis Run 'runs-rev-2-1' Status New: 'Running' Previous: ''",
		"Normal RolloutPluginAnalysisRunSuccessful: Step Analysis Run 'runs-rev-2-1' Status New: 'Successful' Previous: 'Running'",
		"Normal RolloutPluginPaused: RolloutPlugin paused at step 2",
		"Warning RolloutPluginAnalysisRunFailed: Background Analysis Run 'runs-rev-2' Status New: 'Failed' Previous: ''",
		"Warning RolloutPluginAborted: Background analysis phase error/failed",
	}, events.Entries())
}

// TestPromoteFullCancelsTheRunsAtOnce: the reconcile that takes promoteFull cancels the running
// step and background runs before it writes the status that no longer names them.
func TestPromoteFullCancelsTheRunsAtOnce(t *testing.T) {
	rp := canaryRolloutPlugin("promote-cancels",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		analysisStep(),
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	)
	rp.Spec.Strategy.Canary.Analysis = backgroundAnalysis()
	h := newReconcileHarness(t, rp, successTemplate())
	h.reconcile()
	h.plugin.deploy("rev-2")
	cur := h.reconcileN(2)
	require.Equal(t, int32(1), stepIndex(t, cur))
	require.Equal(t, []string{"promote-cancels-rev-2", "promote-cancels-rev-2-1"}, h.runNames())
	h.setAnalysisRunPhase("promote-cancels-rev-2", v1alpha1.AnalysisPhaseRunning)
	h.setAnalysisRunPhase("promote-cancels-rev-2-1", v1alpha1.AnalysisPhaseRunning)
	h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PromoteFull = true })
	h.state.takeWrites()

	_, cur = h.reconcile()
	assert.Equal(t, []string{
		"patch analysisruns/promote-cancels-rev-2-1",
		"patch analysisruns/promote-cancels-rev-2",
		"patch rolloutplugins/promote-cancels/status",
	}, h.state.takeWrites())
	assert.Equal(t, `{"spec":{"terminate":true}}`, compactJSON(t, h.state.lastPatchOf("analysisruns", "")))
	assert.Nil(t, cur.Status.Canary.CurrentStepAnalysisRunStatus)
	assert.Nil(t, cur.Status.Canary.CurrentBackgroundAnalysisRunStatus)
}

// TestInconclusiveStepRunWhilePaused: an Inconclusive step run pauses the rollout; while it is
// paused the run is kept and none is created; once the user resumes, the step runs a new one.
func TestInconclusiveStepRunWhilePaused(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("inconclusive-step",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		analysisStep(),
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	), successTemplate())
	h.reconcile()
	h.plugin.deploy("rev-2")
	cur := h.reconcileN(2)
	require.Equal(t, int32(1), stepIndex(t, cur))
	first := cur.Status.Canary.CurrentStepAnalysisRunStatus.Name
	h.setAnalysisRunPhase(first, v1alpha1.AnalysisPhaseInconclusive)

	cur = h.reconcileN(3)
	require.Len(t, cur.Status.PauseConditions, 1)
	assert.Equal(t, v1alpha1.PauseReasonInconclusiveAnalysis, cur.Status.PauseConditions[0].Reason)
	assert.Equal(t, first, cur.Status.Canary.CurrentStepAnalysisRunStatus.Name)
	assert.Equal(t, []string{first}, h.runNames(), "no run is created while paused")

	h.updateStatus(func(status *v1alpha1.RolloutPluginStatus) { status.PauseConditions = nil })
	cur = h.reconcileN(1)
	assert.Equal(t, int32(1), stepIndex(t, cur))
	assert.Len(t, h.runNames(), 2, "the step runs its analysis again")
	assert.NotEqual(t, first, cur.Status.Canary.CurrentStepAnalysisRunStatus.Name)
}

// TestWorkloadReadErrorRetried: a workload that cannot be read is a ReconciliationError in the
// status, looked at again after a second, and the plugin is not asked about it; the rollout goes
// on once it can be read.
func TestWorkloadReadErrorRetried(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("workload-read",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(60)},
	))
	h.reconcile()
	h.plugin.deploy("rev-2")
	h.reconcileN(1)
	h.state.workloadName = "another"
	statusCalls := h.plugin.statusCalls

	result, cur := h.reconcile()
	assert.Equal(t, ctrl.Result{RequeueAfter: time.Second}, result)
	cond := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionProgressing)
	require.NotNil(t, cond)
	assert.Equal(t, conditions.RolloutPluginReconciliationErrorReason, cond.Reason)
	assert.Equal(t, `Failed to get workload: statefulsets.apps "my-sts" not found`, cond.Message)
	assert.Equal(t, statusCalls, h.plugin.statusCalls, "the plugin is not asked")

	h.state.workloadName = "my-sts"
	_, cur = h.reconcile()
	assert.Equal(t, int32(2), stepIndex(t, cur))
	assert.Equal(t, conditions.RolloutPluginProgressingReason, progressingReason(t, cur))
}

// TestTemplateReadErrorIsAnInvalidSpec: the AnalysisTemplates of the spec are read from the API
// server on every reconcile, and any error of that read marks the spec invalid.
func TestTemplateReadErrorIsAnInvalidSpec(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("template-read",
		v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(20)},
		v1alpha1.PluginCanaryStep{Pause: &v1alpha1.RolloutPause{}},
		analysisStep(),
	), successTemplate())
	events := h.withEvents()
	h.reconcile()
	h.plugin.deploy("rev-2")
	cur := h.reconcileN(3)
	require.Equal(t, int32(1), stepIndex(t, cur))
	failures := 1
	h.state.getTemplateErr = func(name string) error {
		if failures == 0 {
			return nil
		}
		failures--
		return apierrors.NewInternalError(errors.New("etcdserver: leader changed"))
	}

	// What the code does. One failed read of a template that is there is reported as an invalid
	// spec, with a warning, and the reconcile asks for no retry: nothing brings the RolloutPlugin
	// back but another change to it or to its workload (B1).
	result, cur := h.reconcile()
	assert.Equal(t, ctrl.Result{}, result)
	cond := conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionInvalidSpec)
	require.NotNil(t, cond)
	assert.Equal(t, "Failed to fetch analysis templates for step 2: AnalysisTemplate 'success-rate' not found: Internal error occurred: etcdserver: leader changed", cond.Message)
	assert.Equal(t, v1alpha1.RolloutPluginPhaseDegraded, cur.Status.Phase)
	assert.Contains(t, events.Entries(), "Warning RolloutPluginInvalidSpec: "+cond.Message)

	_, cur = h.reconcile()
	assert.Nil(t, conditions.GetRolloutPluginCondition(cur.Status, v1alpha1.RolloutPluginConditionInvalidSpec), "the next reconcile reads it")
	assert.Equal(t, int32(1), stepIndex(t, cur))
}

// TestDeletionSkipsAPluginThatIsNotEnabled: a plugin that is not enabled cannot clean up, and the
// deletion of its RolloutPlugin goes on without it. TestRolloutPluginDeletionCleanupFinalizer has
// the same on a cluster.
func TestDeletionSkipsAPluginThatIsNotEnabled(t *testing.T) {
	h := newReconcileHarness(t, canaryRolloutPlugin("not-enabled", v1alpha1.PluginCanaryStep{SetWeight: int32Ptr(50)}))
	_, err := h.reconcileRequest()
	require.NoError(t, err)
	h.r.PluginManager.(*stubPluginManager).err = fmt.Errorf("plugin %q is %w", "argoproj/statefulset", ErrPluginNotEnabled)
	require.NoError(t, h.delete(context.Background(), h.get()))

	result, err := h.reconcileRequest()
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Zero(t, h.plugin.cleanupCalls)
	assert.Nil(t, h.state.rp, "gone")
}
