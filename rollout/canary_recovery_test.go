package rollout

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
)

func newCanaryRecoveryContext(availableStable int) *rolloutContext {
	r1 := newCanaryRollout("recovery", 2, nil, []v1alpha1.CanaryStep{{SetWeight: int32Ptr(10)}}, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r1.Status.StableRS = r1.Status.CurrentPodHash
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)
	r3.Status.PromoteFull = true
	stable := newReplicaSetWithStatus(r1, 2, availableStable)
	intermediate := newReplicaSetWithStatus(r2, 1, 1)
	latest := newReplicaSetWithStatus(r3, 0, 0)
	rc := &rolloutContext{
		rollout: r3, log: logutil.WithRollout(r3), newRS: latest, stableRS: stable,
		allRSs:         []*appsv1.ReplicaSet{stable, intermediate, latest},
		otherRSs:       []*appsv1.ReplicaSet{intermediate},
		reconcilerBase: reconcilerBase{kubeclientset: k8sfake.NewSimpleClientset(stable, intermediate, latest), recorder: record.NewFakeEventRecorder()},
	}
	rc.pauseContext = &pauseContext{rollout: r3, log: rc.log}
	return rc
}

func observeCanaryRecovery(t *testing.T, rc *rolloutContext, recoveryPodsFail bool, minimumAvailable int32) {
	t.Helper()
	sets := make([]*appsv1.ReplicaSet, len(rc.allRSs))
	for i, rs := range rc.allRSs {
		observed, err := rc.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Get(context.Background(), rs.Name, metav1.GetOptions{})
		require.NoError(t, err)
		sets[i] = observed
	}
	stable, intermediate, latest := sets[0], sets[1], sets[2]
	// Observe requested scale-downs before allowing newly created pods to become
	// available, so the assertions also catch a transient loss of serving capacity.
	stable.Status.AvailableReplicas = min(stable.Status.AvailableReplicas, *stable.Spec.Replicas)
	intermediate.Status.AvailableReplicas = min(intermediate.Status.AvailableReplicas, *intermediate.Spec.Replicas)
	assert.GreaterOrEqual(t, stable.Status.AvailableReplicas+intermediate.Status.AvailableReplicas+latest.Status.AvailableReplicas, minimumAvailable)
	const maxReplicas = 3 // Two desired replicas plus one surge replica.
	assert.LessOrEqual(t, *stable.Spec.Replicas+*intermediate.Spec.Replicas+*latest.Spec.Replicas, int32(maxReplicas))
	if !recoveryPodsFail {
		latest.Status.AvailableReplicas = *latest.Spec.Replicas
	}
	for _, rs := range sets {
		rs.Status.Replicas = *rs.Spec.Replicas
		rs.Status.ReadyReplicas = rs.Status.AvailableReplicas
		_, err := rc.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).UpdateStatus(context.Background(), rs, metav1.UpdateOptions{})
		require.NoError(t, err)
	}
	rc.stableRS, rc.newRS = stable, latest
	rc.allRSs, rc.otherRSs = sets, []*appsv1.ReplicaSet{intermediate}
}

func TestCanaryFullPromotionRecoversWithHealthyIntermediateReplicaSet(t *testing.T) {
	for _, tc := range []struct {
		name             string
		availableStable  int
		recoveryPodsFail bool
	}{
		{name: "unavailable stable"},
		{name: "partially available stable", availableStable: 1},
		{name: "recovery pods fail", recoveryPodsFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := newCanaryRecoveryContext(tc.availableStable)
			minimumAvailable := int32(tc.availableStable + 1)
			// Allow a separate reconciliation for each scale operation and subsequent
			// availability observation. The API fake does not run a ReplicaSet controller.
			const maxReconciliations = 10
			for attempt := 0; attempt < maxReconciliations; attempt++ {
				_, err := rc.reconcileCanaryReplicaSets()
				require.NoError(t, err)
				observeCanaryRecovery(t, rc, tc.recoveryPodsFail, minimumAvailable)
			}
			assert.Zero(t, *rc.stableRS.Spec.Replicas)
			assert.Equal(t, int32(2), *rc.newRS.Spec.Replicas)
			if tc.recoveryPodsFail {
				assert.Zero(t, rc.newRS.Status.AvailableReplicas)
				assert.Equal(t, int32(1), *rc.otherRSs[0].Spec.Replicas)
			} else {
				assert.Equal(t, int32(2), rc.newRS.Status.AvailableReplicas)
				assert.Zero(t, *rc.otherRSs[0].Spec.Replicas)
			}
		})
	}
}

func TestCanaryRecoveryPreservesProgressionControls(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*rolloutContext)
	}{
		{"not fully promoted", func(rc *rolloutContext) { rc.rollout.Status.PromoteFull = false }},
		{"aborted", func(rc *rolloutContext) { rc.rollout.Status.Abort = true }},
		{"aborting during reconciliation", func(rc *rolloutContext) { rc.pauseContext.AddAbort("analysis failed") }},
		{"paused", func(rc *rolloutContext) { rc.rollout.Spec.Paused = true }},
		{"inconclusive analysis", func(rc *rolloutContext) {
			rc.rollout.Status.PauseConditions = []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonInconclusiveAnalysis}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := newCanaryRecoveryContext(0)
			tc.configure(rc)
			_, err := rc.reconcileCanaryReplicaSets()
			require.NoError(t, err)
			for _, rs := range rc.allRSs {
				actual, err := rc.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Get(context.Background(), rs.Name, metav1.GetOptions{})
				require.NoError(t, err)
				assert.Equal(t, *rs.Spec.Replicas, *actual.Spec.Replicas)
			}
		})
	}
}

func TestCanaryRecoveryEligibility(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*rolloutContext)
	}{
		{"traffic routed", func(rc *rolloutContext) {
			rc.rollout.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}}
		}},
		{"stable ReplicaSet missing", func(rc *rolloutContext) { rc.stableRS = nil }},
		{"new ReplicaSet is already stable", func(rc *rolloutContext) { rc.newRS = rc.stableRS }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := newCanaryRecoveryContext(0)
			stable := rc.stableRS
			tc.configure(rc)

			reclaimed, err := rc.reclaimUnavailableStableReplicas()
			require.NoError(t, err)
			assert.False(t, reclaimed)
			actual, err := rc.kubeclientset.AppsV1().ReplicaSets(stable.Namespace).Get(context.Background(), stable.Name, metav1.GetOptions{})
			require.NoError(t, err)
			assert.Equal(t, *stable.Spec.Replicas, *actual.Spec.Replicas)
		})
	}
}

func TestCanaryRecoveryPreservesStableAvailability(t *testing.T) {
	const minReadySeconds = 60 // Require a full minute of readiness before availability.
	for _, tc := range []struct {
		name            string
		availableStable int
		readyStable     int32
		minReadySeconds int32
		expectedStable  int32
		expectedReclaim bool
	}{
		{name: "ready pod waiting for minReadySeconds", availableStable: 1, readyStable: 2, minReadySeconds: minReadySeconds, expectedStable: 2},
		{name: "not ready pod could become ready before scale-down", availableStable: 1, readyStable: 1, minReadySeconds: minReadySeconds, expectedStable: 2},
		{name: "partly available without minReadySeconds", availableStable: 1, readyStable: 1, expectedStable: 1, expectedReclaim: true},
		{name: "fully unavailable with minReadySeconds", minReadySeconds: minReadySeconds, expectedReclaim: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc := newCanaryRecoveryContext(tc.availableStable)
			// The rollout can have a different setting for its new revision.
			rc.stableRS.Spec.MinReadySeconds = tc.minReadySeconds
			rc.stableRS.Status.ReadyReplicas = tc.readyStable
			_, err := rc.kubeclientset.AppsV1().ReplicaSets(rc.stableRS.Namespace).Update(context.Background(), rc.stableRS, metav1.UpdateOptions{})
			require.NoError(t, err)

			reclaimed, err := rc.reconcileCanaryReplicaSets()
			require.NoError(t, err)
			assert.Equal(t, tc.expectedReclaim, reclaimed)
			stable, err := rc.kubeclientset.AppsV1().ReplicaSets(rc.stableRS.Namespace).Get(context.Background(), rc.stableRS.Name, metav1.GetOptions{})
			require.NoError(t, err)
			// Check the scale request without assuming which pod Kubernetes deletes.
			assert.Equal(t, tc.expectedStable, *stable.Spec.Replicas)
			assert.GreaterOrEqual(t, *stable.Spec.Replicas, stable.Status.AvailableReplicas)
		})
	}
}

func TestCanaryRecoveryReturnsScaleDownError(t *testing.T) {
	rc := newCanaryRecoveryContext(0)
	scaleErr := errors.New("replicaset patch rejected")
	rc.kubeclientset.(*k8sfake.Clientset).PrependReactor("patch", "replicasets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		rs := replicaSetFromScalePatch(t, action)
		if rs.Name == rc.stableRS.Name && *rs.Spec.Replicas < *rc.stableRS.Spec.Replicas {
			return true, nil, scaleErr
		}
		return false, nil, nil
	})
	_, err := rc.reconcileCanaryReplicaSets()
	require.ErrorIs(t, err, scaleErr)
	stable, err := rc.kubeclientset.AppsV1().ReplicaSets(rc.stableRS.Namespace).Get(context.Background(), rc.stableRS.Name, metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, int32(2), *stable.Spec.Replicas)
	assert.Equal(t, int32(1), *rc.otherRSs[0].Spec.Replicas)
}
