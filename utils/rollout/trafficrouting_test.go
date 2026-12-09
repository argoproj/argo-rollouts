package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestGetTrafficRouting(t *testing.T) {
	t.Run("nil rollout", func(t *testing.T) {
		assert.Nil(t, GetTrafficRouting(nil))
	})
	t.Run("no strategy", func(t *testing.T) {
		assert.Nil(t, GetTrafficRouting(&v1alpha1.Rollout{}))
	})
	t.Run("canary without traffic routing", func(t *testing.T) {
		ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			Canary: &v1alpha1.CanaryStrategy{},
		}}}
		assert.Nil(t, GetTrafficRouting(ro))
	})
	t.Run("canary with traffic routing", func(t *testing.T) {
		tr := &v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "stable-ingress"}}
		ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			Canary: &v1alpha1.CanaryStrategy{TrafficRouting: tr},
		}}}
		assert.Same(t, tr, GetTrafficRouting(ro))
	})
	t.Run("blue-green", func(t *testing.T) {
		ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "active"},
		}}}
		assert.Nil(t, GetTrafficRouting(ro))
	})
}
