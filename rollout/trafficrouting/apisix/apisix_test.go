package apisix

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

const SetHeaderRouteName = "set-header"
const HeaderName = "header-name"

const (
	stableServiceName     string = "stable-rollout"
	fakeStableServiceName string = "fake-stable-rollout"
	canaryServiceName     string = "canary-rollout"
	fakeCanaryServiceName string = "fake-canary-rollout"
	apisixRouteName       string = "mocks-apisix-route"
	setHeaderName         string = "mocks-set-header"
)

func TestUpdateHash(t *testing.T) {
	t.Run("UpdateHash", func(t *testing.T) {
		// Given
		t.Parallel()
		cfg := ReconcilerConfig{
			Rollout: newRollout(stableServiceName, canaryServiceName, apisixRouteName),
		}
		r := NewReconciler(&cfg)

		// When
		err := r.UpdateHash("", "")

		// Then
		assert.NoError(t, err)
	})
}

func TestGetHttpRouteError(t *testing.T) {
	type testcase struct {
		routes []any
		ref    string
	}
	testcases := []testcase{
		{
			routes: nil,
			ref:    "nil",
		},
		{
			routes: []any{""},
			ref:    "Failed type",
		},
		{
			routes: []any{
				map[string]any{
					"x": nil,
				},
			},
			ref: "noname",
		},
		{
			routes: []any{
				map[string]any{
					"name": 123,
				},
			},
			ref: "name type error",
		},
		{
			routes: []any{
				map[string]any{
					"name": "123",
				},
			},
			ref: "name not found",
		},
	}

	for _, tc := range testcases {
		_, err := GetHttpRoute(tc.routes, tc.ref)
		assert.Error(t, err)
	}
}

func TestGetBackendsError(t *testing.T) {
	testcases := []any{
		nil,
		123,
		map[string]any{},
		map[string]any{
			"backends": "123",
		},
	}

	for _, tc := range testcases {
		_, err := GetBackends(tc)
		assert.Error(t, err)
	}
}

func TestSetBackendWeightError(t *testing.T) {
	type testcase struct {
		backendName string
		backends    []any
		weight      int64
	}
	testcases := []testcase{
		{},
		{
			backends: []any{
				"",
			},
		},
		{
			backends: []any{
				map[string]any{
					"abc": 123,
				},
			},
		},
		{
			backends: []any{
				map[string]any{
					"serviceName": 123,
				},
			},
		},
	}

	for _, tc := range testcases {
		err := setBackendWeight(tc.backendName, tc.backends, tc.weight)
		assert.Error(t, err)
	}
}

func TestVerifyWeight(t *testing.T) {
	t.Run("VerifyWeight", func(t *testing.T) {
		// Given
		t.Parallel()
		cfg := ReconcilerConfig{
			Rollout: newRollout(stableServiceName, canaryServiceName, apisixRouteName),
		}
		r := NewReconciler(&cfg)

		// When
		isSynced, err := r.VerifyWeight(32)

		// Then
		assert.Nil(t, isSynced)
		assert.Nil(t, err)
	})
}

func TestType(t *testing.T) {
	t.Run("Type", func(t *testing.T) {
		// Given
		cfg := ReconcilerConfig{
			Rollout: newRollout(stableServiceName, canaryServiceName, apisixRouteName),
		}
		r := NewReconciler(&cfg)

		// When
		reconcilerType := r.Type()

		// Then
		assert.Equal(t, Type, reconcilerType)
	})
}

func newRollout(stableSvc, canarySvc, apisixRouteRef string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
			UID:       "1a2b2d82-50a4-4d83-9ff4-cdc6f5197d30",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Apisix: &v1alpha1.ApisixTrafficRouting{
							Route: &v1alpha1.ApisixRoute{
								Name: apisixRouteRef,
							},
						},
						ManagedRoutes: []v1alpha1.MangedRoutes{
							{
								Name: SetHeaderRouteName,
							},
						},
					},
				},
			},
		},
	}
}
