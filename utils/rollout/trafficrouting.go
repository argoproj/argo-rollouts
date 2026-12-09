package rollout

import (
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// GetTrafficRouting returns the traffic routing configuration of the rollout's strategy
// (spec.strategy.canary.trafficRouting or spec.strategy.blueGreen.trafficRouting), or nil.
func GetTrafficRouting(ro *v1alpha1.Rollout) *v1alpha1.RolloutTrafficRouting {
	if ro == nil {
		return nil
	}
	if ro.Spec.Strategy.Canary != nil {
		return ro.Spec.Strategy.Canary.TrafficRouting
	}
	if ro.Spec.Strategy.BlueGreen != nil {
		return ro.Spec.Strategy.BlueGreen.TrafficRouting
	}
	return nil
}
