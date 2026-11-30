package appmesh

import (
	"testing"

	"github.com/tj/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func fakeRollout() *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "myns",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						AppMesh: &v1alpha1.AppMeshTrafficRouting{
							VirtualService: &v1alpha1.AppMeshVirtualService{
								Name: "mysvc",
							},
							VirtualNodeGroup: &v1alpha1.AppMeshVirtualNodeGroup{
								CanaryVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{
									Name: "mysvc-canary-vn",
								},
								StableVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{
									Name: "mysvc-stable-vn",
								},
							},
						},
					},
				},
			},
		},
	}
}

func TestSetHeaderRoute(t *testing.T) {
	t.Run("not implemented check", func(t *testing.T) {
		t.Parallel()
		cfg := ReconcilerConfig{
			Rollout: fakeRollout(),
		}
		r := NewReconciler(cfg)

		err := r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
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

func TestSetMirrorRoute(t *testing.T) {
	t.Run("not implemented check", func(t *testing.T) {
		t.Parallel()
		cfg := ReconcilerConfig{
			Rollout: fakeRollout(),
		}
		r := NewReconciler(cfg)

		err := r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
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
