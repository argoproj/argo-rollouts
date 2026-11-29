package replicaset

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestTrafficRoutedCanaryWithMaxTrafficWeight: with traffic routing, the
// number of canary pods for a weight is that weight's share of
// maxTrafficWeight, which is 100 unless the Rollout says otherwise. The same
// goes for the stable pods with dynamicStableScale and for the pods that
// the traffic of the moment needs.
func TestTrafficRoutedCanaryWithMaxTrafficWeight(t *testing.T) {
	tests := []struct {
		name      string
		replicas  int32
		setWeight int32
		// maxWeight is trafficRouting.maxTrafficWeight; nil is not set.
		maxWeight *int32
		dynamic   bool
		// stableTraffic is the weight the stable version has at the moment,
		// with dynamicStableScale; -1 is no weights in the status.
		stableTraffic          int32
		wantCanary, wantStable int32
	}{
		{name: "10 of 100 for 10 replicas", replicas: 10, setWeight: 10, stableTraffic: -1, wantCanary: 1, wantStable: 10},
		{name: "200 of 1000 for 10 replicas", replicas: 10, setWeight: 200, maxWeight: ptr.To[int32](1000), stableTraffic: -1, wantCanary: 2, wantStable: 10},
		{name: "10 of 1000 for 10 replicas: one pod, rounded up", replicas: 10, setWeight: 10, maxWeight: ptr.To[int32](1000), stableTraffic: -1, wantCanary: 1, wantStable: 10},
		{name: "500 of 1000 for 5 replicas: rounded up", replicas: 5, setWeight: 500, maxWeight: ptr.To[int32](1000), stableTraffic: -1, wantCanary: 3, wantStable: 5},
		{name: "1000 of 1000", replicas: 10, setWeight: 1000, maxWeight: ptr.To[int32](1000), stableTraffic: -1, wantCanary: 10, wantStable: 10},
		{name: "0 of 1000", replicas: 10, setWeight: 0, maxWeight: ptr.To[int32](1000), stableTraffic: -1, wantCanary: 0, wantStable: 10},
		{name: "25 of 50", replicas: 10, setWeight: 25, maxWeight: ptr.To[int32](50), stableTraffic: -1, wantCanary: 5, wantStable: 10},

		{name: "dynamicStableScale: 200 of 1000", replicas: 10, setWeight: 200, maxWeight: ptr.To[int32](1000), dynamic: true, stableTraffic: -1, wantCanary: 2, wantStable: 8},
		{name: "dynamicStableScale: 20 of 100", replicas: 10, setWeight: 20, dynamic: true, stableTraffic: -1, wantCanary: 2, wantStable: 8},
		{
			// The traffic has not moved yet: the stable version still gets
			// 950 of 1000, and keeps the pods for that.
			name: "dynamicStableScale: 200 of 1000 while the stable version still has 950", replicas: 10, setWeight: 200, maxWeight: ptr.To[int32](1000), dynamic: true,
			stableTraffic: 950, wantCanary: 2, wantStable: 10,
		},
		{
			name: "dynamicStableScale: 200 of 1000 once the stable version has 800", replicas: 10, setWeight: 200, maxWeight: ptr.To[int32](1000), dynamic: true,
			stableTraffic: 800, wantCanary: 2, wantStable: 8,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := &v1alpha1.Rollout{}
			ro.Spec.Replicas = ptr.To(tc.replicas)
			ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
				Steps:              []v1alpha1.CanaryStep{{SetWeight: ptr.To(tc.setWeight)}, {Pause: &v1alpha1.RolloutPause{}}},
				TrafficRouting:     &v1alpha1.RolloutTrafficRouting{MaxTrafficWeight: tc.maxWeight},
				DynamicStableScale: tc.dynamic,
			}
			ro.Status.StableRS, ro.Status.CurrentPodHash = "stable", "canary"
			ro.Status.CurrentStepIndex = ptr.To[int32](1)
			var weights *v1alpha1.TrafficWeights
			if tc.stableTraffic >= 0 {
				weights = &v1alpha1.TrafficWeights{Stable: v1alpha1.WeightDestination{Weight: tc.stableTraffic}}
			}
			canary, stable := CalculateReplicaCountsForTrafficRoutedCanary(ro, nil, nil, weights)
			assert.Equal(t, tc.wantCanary, canary, "canary")
			assert.Equal(t, tc.wantStable, stable, "stable")
		})
	}

	t.Run("fully promoted: the new ReplicaSet has every pod, whatever the maximum", func(t *testing.T) {
		ro := &v1alpha1.Rollout{}
		ro.Spec.Replicas = ptr.To[int32](10)
		ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
			Steps:          []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](200)}},
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{MaxTrafficWeight: ptr.To[int32](1000)},
		}
		ro.Status.StableRS, ro.Status.CurrentPodHash = "stable", "stable"
		canary, stable := CalculateReplicaCountsForTrafficRoutedCanary(ro, nil, nil, nil)
		assert.Equal(t, int32(10), canary)
		assert.Equal(t, int32(10), stable)
	})
}
