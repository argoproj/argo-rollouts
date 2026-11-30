package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

func newService(name string, port int, selector map[string]string, ro *v1alpha1.Rollout) *corev1.Service {
	s := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: corev1.ServiceSpec{
			Selector: selector,
			Ports: []corev1.ServicePort{{
				Protocol:   "TCP",
				Port:       int32(port),
				TargetPort: intstr.FromInt(port),
			}},
		},
	}
	if ro != nil {
		s.Annotations = map[string]string{
			v1alpha1.ManagedByRolloutsKey: ro.Name,
		}
	}
	return s
}

// TestShouldVerifyTargetGroups returns whether or not we should verify the target group
func TestShouldVerifyTargetGroups(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	t.Run("CanaryNotUsingTrafficRouting", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))

		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("CanaryNotFullyPromoted", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{
				Ingress: "ingress",
			},
		}
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "somethingelse"
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("CanaryFullyPromoted", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{
				Ingress: "ingress",
			},
		}
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		assert.True(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("BlueGreenFullyPromoted", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")

		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenBeforePromotion", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "oldrshash"}, ro)
		ro.Status.StableRS = "oldrshash"
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenAfterPromotionAfterPromotionAnalysisStarted", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "oldrshash"
		ro.Status.BlueGreen.PostPromotionAnalysisRunStatus = &v1alpha1.RolloutAnalysisRunStatus{}
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenAfterPromotion", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "oldrshash"
		assert.True(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
}
