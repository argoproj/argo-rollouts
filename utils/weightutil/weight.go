package weightutil

import (
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func MaxTrafficWeight(ro *v1alpha1.Rollout) int32 {
	maxWeight := int32(100)
	if ro.Spec.Strategy.Canary != nil && ro.Spec.Strategy.Canary.TrafficRouting != nil && ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight != nil {
		maxWeight = *ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight
	} else if bg := ro.Spec.Strategy.BlueGreen; bg != nil && bg.TrafficRouting != nil && bg.TrafficRouting.MaxTrafficWeight != nil {
		maxWeight = *bg.TrafficRouting.MaxTrafficWeight
	}
	return maxWeight
}
