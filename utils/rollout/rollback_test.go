package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// rollingBack is a canary Rollout of 10 replicas with traffic routing and
// dynamicStableScale that was set back to its stable version, "stable",
// while the weights in its status still name the version it was moving to,
// "canary".
func rollingBack() *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Replicas = ptr.To[int32](10)
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		TrafficRouting:     &v1alpha1.RolloutTrafficRouting{},
		DynamicStableScale: true,
	}
	ro.Status.StableRS, ro.Status.CurrentPodHash = "stable", "stable"
	ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{PodTemplateHash: "canary"}}
	return ro
}

func replicaSetOf(hash string, available int32) *appsv1.ReplicaSet {
	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "rs-" + hash, Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}},
		Status:     appsv1.ReplicaSetStatus{AvailableReplicas: available},
	}
}

// TestIsDynamicallyRollingBackToStable: a Rollout is rolling back to its
// stable version when it is back on it, scales the stable ReplicaSet with
// the traffic, still sends requests to another version, and the stable
// ReplicaSet does not have all its pods back.
func TestIsDynamicallyRollingBackToStable(t *testing.T) {
	tests := []struct {
		name      string
		change    func(ro *v1alpha1.Rollout)
		available int32
		want      bool
		wantHash  string
	}{
		{name: "rolling back, one pod of the stable version available", available: 1, want: true, wantHash: "canary"},
		{name: "rolling back, no pod available", available: 0, want: true, wantHash: "canary"},
		{name: "rolling back, one pod short", available: 9, want: true, wantHash: "canary"},
		{name: "the stable ReplicaSet has all its pods", available: 10},
		{name: "the stable ReplicaSet has more than all its pods", available: 11},
		{name: "in the middle of an update", change: func(ro *v1alpha1.Rollout) { ro.Status.CurrentPodHash = "canary" }, available: 1},
		{name: "blue-green", available: 1, change: func(ro *v1alpha1.Rollout) {
			ro.Spec.Strategy = v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{}}
		}},
		{name: "without traffic routing", change: func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.TrafficRouting = nil }, available: 1},
		{name: "without dynamicStableScale", change: func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.DynamicStableScale = false }, available: 1},
		{name: "no weights in the status", change: func(ro *v1alpha1.Rollout) { ro.Status.Canary.Weights = nil }, available: 1},
		{name: "the weights name the stable version", available: 1, change: func(ro *v1alpha1.Rollout) {
			ro.Status.Canary.Weights.Canary.PodTemplateHash = "stable"
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := rollingBack()
			if tc.change != nil {
				tc.change(ro)
			}
			got, hash := IsDynamicallyRollingBackToStable(ro, replicaSetOf("stable", tc.available))
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantHash, hash)
		})
	}
}

// TestAbortOrDynamicRollbackToStable: whether only the stable ReplicaSet has
// to be available before traffic is changed.
func TestAbortOrDynamicRollbackToStable(t *testing.T) {
	all := func(stableAvailable int32) []*appsv1.ReplicaSet {
		return []*appsv1.ReplicaSet{replicaSetOf("other", 3), replicaSetOf("stable", stableAvailable), replicaSetOf("canary", 5)}
	}
	t.Run("aborted", func(t *testing.T) {
		ro := rollingBack()
		ro.Status.Abort = true
		assert.True(t, AbortOrDynamicRollbackToStable(ro, nil, "stable"))
		// Whatever else holds.
		ro.Spec.Strategy.Canary.DynamicStableScale = false
		assert.True(t, AbortOrDynamicRollbackToStable(ro, all(10), "gone"))
	})
	t.Run("rolling back to stable", func(t *testing.T) {
		assert.True(t, AbortOrDynamicRollbackToStable(rollingBack(), all(1), "stable"))
	})
	t.Run("the stable ReplicaSet has all its pods back", func(t *testing.T) {
		assert.False(t, AbortOrDynamicRollbackToStable(rollingBack(), all(10), "stable"))
	})
	t.Run("the stable ReplicaSet is not among the ReplicaSets", func(t *testing.T) {
		assert.False(t, AbortOrDynamicRollbackToStable(rollingBack(), all(1), "gone"))
		assert.False(t, AbortOrDynamicRollbackToStable(rollingBack(), nil, "stable"))
	})
	t.Run("the ReplicaSet looked at is the one with the stable hash", func(t *testing.T) {
		// "other" has 3 of 10 pods and "stable" all 10: looking at the
		// first ReplicaSet instead would say true.
		assert.False(t, AbortOrDynamicRollbackToStable(rollingBack(), all(10), "stable"))
		// And the other way round.
		rss := []*appsv1.ReplicaSet{replicaSetOf("other", 10), replicaSetOf("stable", 3)}
		assert.True(t, AbortOrDynamicRollbackToStable(rollingBack(), rss, "stable"))
	})
	t.Run("not rolling back", func(t *testing.T) {
		ro := rollingBack()
		ro.Spec.Strategy.Canary.DynamicStableScale = false
		assert.False(t, AbortOrDynamicRollbackToStable(ro, all(1), "stable"))
	})
}
