package smi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

func fakeRollout(stableSvc, canarySvc, rootSvc string, trafficSplitName string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						SMI: &v1alpha1.SMITrafficRouting{
							RootService:      rootSvc,
							TrafficSplitName: trafficSplitName,
						},
					},
				},
			},
		},
	}
}

func TestType(t *testing.T) {
	rollout := fakeRollout("stable-service", "canary-service", "root-service", "traffic-split-name")
	r, err := NewReconciler(ReconcilerConfig{
		Rollout:        rollout,
		ControllerKind: schema.GroupVersionKind{},
	})
	assert.Nil(t, err)
	assert.Equal(t, Type, r.Type())
}

func TestUnsupportedTrafficSplitApiVersionError(t *testing.T) {
	ro := fakeRollout("stable-service", "canary-service", "root-service", "traffic-split-name")
	defaults.SetSMIAPIVersion("does-not-exist")
	defer defaults.SetSMIAPIVersion(defaults.DefaultSMITrafficSplitVersion)
	_, err := NewReconciler(ReconcilerConfig{
		Rollout:        ro,
		ControllerKind: schema.GroupVersionKind{},
	})
	assert.EqualError(t, err, "Unsupported TrafficSplit API version `does-not-exist`")
}

func TestReconcileSetHeaderRoute(t *testing.T) {
	t.Run("not implemented", func(t *testing.T) {
		ro := fakeRollout("stable-service", "canary-service", "", "")
		r, err := NewReconciler(ReconcilerConfig{
			Rollout:        ro,
			ControllerKind: schema.GroupVersionKind{},
		})
		assert.Nil(t, err)

		err = r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
			Name: "set-header",
			Match: []v1alpha1.HeaderRoutingMatch{{
				HeaderName: "header-name",
				HeaderValue: &v1alpha1.StringMatch{
					Exact: "value",
				},
			}},
		})
		assert.Nil(t, err)

		err = r.RemoveManagedRoutes()
		assert.Nil(t, err)
	})
}

func TestReconcileSetMirrorRoute(t *testing.T) {
	t.Run("not implemented", func(t *testing.T) {
		ro := fakeRollout("stable-service", "canary-service", "", "")
		r, err := NewReconciler(ReconcilerConfig{
			Rollout:        ro,
			ControllerKind: schema.GroupVersionKind{},
		})
		assert.Nil(t, err)

		err = r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
			Name: "mirror-route",
			Match: []v1alpha1.RouteMatch{{
				Method: &v1alpha1.StringMatch{Exact: "GET"},
			}},
		})
		assert.Nil(t, err)

		err = r.RemoveManagedRoutes()
		assert.Nil(t, err)
	})
}
