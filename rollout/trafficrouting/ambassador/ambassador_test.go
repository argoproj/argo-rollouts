package ambassador_test

import (
	"context"
	"testing"

	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/ambassador"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

func TestReconcilerSetHeaderRoute(t *testing.T) {
	type fixture struct {
		rollout    *v1alpha1.Rollout
		reconciler *ambassador.Reconciler
	}

	setup := func() *fixture {
		r := rollout("main-service", "canary-service", []string{"myapp-mapping"})
		l, _ := test.NewNullLogger()
		return &fixture{
			rollout: r,
			reconciler: &ambassador.Reconciler{
				Rollout: r,
				Log:     l.WithContext(context.TODO()),
			},
		}
	}
	t.Run("SetHeaderRoute", func(t *testing.T) {
		t.Run("will always return nil", func(t *testing.T) {
			// given
			t.Parallel()
			f := setup()

			// when
			err := f.reconciler.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
				Name: "set-header",
				Match: []v1alpha1.HeaderRoutingMatch{{
					HeaderName: "header-name",
					HeaderValue: &v1alpha1.StringMatch{
						Exact: "value",
					},
				}},
			})

			// then
			assert.Nil(t, err)

			err = f.reconciler.RemoveManagedRoutes()
			assert.Nil(t, err)
		})
	})
}

func TestReconcilerSetMirrorRoute(t *testing.T) {
	type fixture struct {
		rollout    *v1alpha1.Rollout
		reconciler *ambassador.Reconciler
	}

	setup := func() *fixture {
		r := rollout("main-service", "canary-service", []string{"myapp-mapping"})
		l, _ := test.NewNullLogger()
		return &fixture{
			rollout: r,
			reconciler: &ambassador.Reconciler{
				Rollout: r,
				Log:     l.WithContext(context.TODO()),
			},
		}
	}
	t.Run("SetMirrorRoute", func(t *testing.T) {
		t.Run("will always return nil", func(t *testing.T) {
			// given
			t.Parallel()
			f := setup()

			// when
			err := f.reconciler.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
				Name: "mirror-route",
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{Exact: "GET"},
				}},
			})

			// then
			assert.Nil(t, err)

			err = f.reconciler.RemoveManagedRoutes()
			assert.Nil(t, err)
		})
	})
}

func TestGetMappingService(t *testing.T) {
	t.Run("will return empty string if service not found", func(t *testing.T) {
		// given
		t.Parallel()
		manifest := "kind: Deployment"

		// when
		service := ambassador.GetMappingService(toUnstructured(t, manifest))

		// then
		assert.Equal(t, "", service)
	})
}

func TestGetMappingGVR(t *testing.T) {
	t.Run("will return default gvr if apiVersion not provided", func(t *testing.T) {
		// when
		gvr := ambassador.GetMappingGVR()

		// then
		assert.Equal(t, "getambassador.io", gvr.Group)
		assert.Equal(t, "v2", gvr.Version)
		assert.Equal(t, "mappings", gvr.Resource)
	})
	t.Run("will get gvr successfully", func(t *testing.T) {
		// given
		defaults.SetAmbassadorAPIVersion("v1")

		// when
		gvr := ambassador.GetMappingGVR()

		// then
		assert.Equal(t, "getambassador.io", gvr.Group)
		assert.Equal(t, "v1", gvr.Version)
		assert.Equal(t, "mappings", gvr.Resource)
	})
	t.Run("will get valid gvr even if apiVersion has the wrong domain", func(t *testing.T) {
		// given
		apiVersion := "invalid.com/v1alpha1"
		defaults.SetAmbassadorAPIVersion(apiVersion)

		// when
		gvr := ambassador.GetMappingGVR()

		// then
		assert.Equal(t, "invalid.com", gvr.Group)
		assert.Equal(t, "v1alpha1", gvr.Version)
		assert.Equal(t, "mappings", gvr.Resource)
		assert.Equal(t, apiVersion, defaults.GetAmbassadorAPIVersion())
	})
	t.Run("will get correct gvr for x.getambassador.io api group", func(t *testing.T) {
		// given
		apiVersion := "x.getambassador.io/v3alpha1"
		defaults.SetAmbassadorAPIVersion(apiVersion)

		// when
		gvr := ambassador.GetMappingGVR()

		// then
		assert.Equal(t, "x.getambassador.io", gvr.Group)
		assert.Equal(t, "v3alpha1", gvr.Version)
		assert.Equal(t, "ambassadormappings", gvr.Resource)
		assert.Equal(t, apiVersion, defaults.GetAmbassadorAPIVersion())
	})
}

func toUnstructured(t *testing.T, manifest string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}

	dec := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)
	_, _, err := dec.Decode([]byte(manifest), nil, obj)
	if err != nil {
		t.Fatal(err)
	}
	return obj
}

func rollout(stableSvc, canarySvc string, mappings []string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Ambassador: &v1alpha1.AmbassadorTrafficRouting{
							Mappings: mappings,
						},
					},
				},
			},
		},
	}
}
