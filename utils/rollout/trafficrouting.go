package rollout

import (
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// GetTrafficRouting returns the traffic routing configuration of the rollout's strategy, or nil.
// Today only canary has one; blue-green support is added separately.
func GetTrafficRouting(ro *v1alpha1.Rollout) *v1alpha1.RolloutTrafficRouting {
	if ro == nil {
		return nil
	}
	if ro.Spec.Strategy.Canary != nil {
		return ro.Spec.Strategy.Canary.TrafficRouting
	}
	// TODO(blue-green): return the blue-green strategy's traffic routing configuration once it exists.
	return nil
}
