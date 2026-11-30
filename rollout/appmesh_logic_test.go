package rollout

// Tests of what the controller makes of the two App Mesh objects a Rollout
// refers to, the VirtualService it names and the VirtualRouter of that
// VirtualService: which one is handed to the validation, and what an object
// that is missing, or cannot be read, becomes. The reads are answered by the
// test with values: none of the tests needs a clientset or a cluster. The
// reads themselves, through the dynamic client, belong to the App Mesh
// router.

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/appmesh"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

// appMeshObjects answers the two reads of App Mesh objects from what the
// test gives it, and writes down what was read.
type appMeshObjects struct {
	virtualService    *unstructured.Unstructured
	virtualServiceErr error
	virtualRouter     *unstructured.Unstructured
	virtualRouterErr  error
	reads             []string
}

func (o *appMeshObjects) GetVirtualServiceCR(_ context.Context, namespace string, name string) (*unstructured.Unstructured, error) {
	o.reads = append(o.reads, "the VirtualService "+namespace+"/"+name)
	return o.virtualService, o.virtualServiceErr
}

func (o *appMeshObjects) GetVirtualRouterCRForVirtualService(_ context.Context, virtualService *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	o.reads = append(o.reads, "the VirtualRouter of the VirtualService "+virtualService.GetNamespace()+"/"+virtualService.GetName())
	return o.virtualRouter, o.virtualRouterErr
}

// TestReferencedAppMeshResources: the App Mesh objects of a Rollout for the
// validation of its references.
func TestReferencedAppMeshResources(t *testing.T) {
	virtualService := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: mysvc
  namespace: default
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: mysvc-vrouter
`)
	virtualRouter := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: mysvc-vrouter
  namespace: default
spec:
  listeners:
    - portMapping:
        port: 8080
        protocol: http
  routes:
    - name: primary
      httpRoute:
        match:
          prefix: /
        action:
          weightedTargets:
            - virtualNodeRef:
                name: mysvc-canary-vn
              weight: 0
            - virtualNodeRef:
                name: mysvc-stable-vn
              weight: 100
`)
	notFound := func(resource, name string) error {
		return k8serrors.NewNotFound(schema.GroupResource{Group: "appmesh.k8s.aws", Resource: resource}, name)
	}
	forbidden := errors.New("virtualservices.appmesh.k8s.aws is forbidden")
	withAppMesh := func() *v1alpha1.Rollout {
		ro := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			AppMesh: &v1alpha1.AppMeshTrafficRouting{
				VirtualService: &v1alpha1.AppMeshVirtualService{Name: "mysvc", Routes: []string{"primary"}},
				VirtualNodeGroup: &v1alpha1.AppMeshVirtualNodeGroup{
					CanaryVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{Name: "mysvc-canary-vn"},
					StableVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{Name: "mysvc-stable-vn"},
				},
			},
		}
		return ro
	}
	const readService, readRouter = "the VirtualService default/mysvc", "the VirtualRouter of the VirtualService default/mysvc"

	tests := []struct {
		name    string
		rollout func() *v1alpha1.Rollout
		objects appMeshObjects
		want    []unstructured.Unstructured
		reads   []string
		err     string
		// invalid says that the error is one of a field of the Rollout, for
		// which the Rollout gets the InvalidSpec condition. Any other error
		// ends the pass as it is.
		invalid bool
	}{
		{
			name:    "the VirtualService and its VirtualRouter are there: the VirtualRouter",
			rollout: withAppMesh, objects: appMeshObjects{virtualService: virtualService, virtualRouter: virtualRouter},
			want: []unstructured.Unstructured{*virtualRouter}, reads: []string{readService, readRouter},
		},
		{
			name:    "the VirtualService is not there: the field that names it is invalid, and no VirtualRouter is read",
			rollout: withAppMesh, objects: appMeshObjects{virtualServiceErr: notFound("virtualservices", "mysvc")},
			reads: []string{readService}, invalid: true,
			err: `spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: "mysvc.default": virtualservices.appmesh.k8s.aws "mysvc" not found`,
		},
		{
			name:    "its VirtualRouter is not there: the same field is invalid",
			rollout: withAppMesh, objects: appMeshObjects{virtualService: virtualService, virtualRouterErr: notFound("virtualrouters", "mysvc-vrouter")},
			reads: []string{readService, readRouter}, invalid: true,
			err: `spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: "mysvc.default": virtualrouters.appmesh.k8s.aws "mysvc-vrouter" not found`,
		},
		{
			name:    "the VirtualService cannot be read: the error as it is",
			rollout: withAppMesh, objects: appMeshObjects{virtualServiceErr: forbidden},
			reads: []string{readService}, err: "virtualservices.appmesh.k8s.aws is forbidden",
		},
		{
			name:    "the VirtualRouter cannot be read: the error as it is",
			rollout: withAppMesh, objects: appMeshObjects{virtualService: virtualService, virtualRouterErr: forbidden},
			reads: []string{readService, readRouter}, err: "virtualservices.appmesh.k8s.aws is forbidden",
		},
		{
			name: "a Rollout in another namespace: its VirtualService is read there",
			rollout: func() *v1alpha1.Rollout {
				ro := withAppMesh()
				ro.Namespace = "elsewhere"
				return ro
			},
			objects: appMeshObjects{virtualServiceErr: notFound("virtualservices", "mysvc")},
			reads:   []string{"the VirtualService elsewhere/mysvc"}, invalid: true,
			err: `spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: "mysvc.elsewhere": virtualservices.appmesh.k8s.aws "mysvc" not found`,
		},
		{
			name: "App Mesh without a VirtualService: invalid, and nothing is read",
			rollout: func() *v1alpha1.Rollout {
				ro := withAppMesh()
				ro.Spec.Strategy.Canary.TrafficRouting.AppMesh.VirtualService = nil
				return ro
			},
			invalid: true,
			err:     "spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: null: must provide virtual-service",
		},
		{
			name: "another traffic router: nothing, and nothing is read",
			rollout: func() *v1alpha1.Rollout {
				ro := withAppMesh()
				ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}}
				return ro
			},
			want: []unstructured.Unstructured{},
		},
		{
			name: "no traffic routing: nothing",
			rollout: func() *v1alpha1.Rollout {
				ro := withAppMesh()
				ro.Spec.Strategy.Canary.TrafficRouting = nil
				return ro
			},
			want: []unstructured.Unstructured{},
		},
		{
			name:    "blue-green: nothing",
			rollout: func() *v1alpha1.Rollout { return newBlueGreenRollout("rollout", 1, nil, "active", "") },
			want:    []unstructured.Unstructured{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			objects := tc.objects
			got, err := referencedAppMeshResources(context.Background(), tc.rollout(), &objects)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.reads, objects.reads)
			if tc.err == "" {
				require.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tc.err)
			var fieldErr *field.Error
			assert.Equal(t, tc.invalid, errors.As(err, &fieldErr))
		})
	}

	// What the code does. A VirtualService that names no VirtualRouter is
	// not reported as an invalid reference of the Rollout: the reader of the
	// App Mesh router answers with an error of its own, which is not a "not
	// found", and that ends every pass over the Rollout with an error, with
	// no InvalidSpec condition to say why.
	t.Run("a VirtualService without a VirtualRouter: an error that is not one of a field", func(t *testing.T) {
		routerless := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: mysvc
  namespace: default
spec:
  provider:
    virtualNode:
      virtualNodeRef:
        name: mysvc-vn
`)
		// The reader of the router itself, without a client: it answers
		// before it reads anything.
		reader := &routerOfTheAppMeshReader{appMeshObjects: appMeshObjects{virtualService: routerless}, own: appmesh.NewResourceClient(nil)}
		got, err := referencedAppMeshResources(context.Background(), withAppMesh(), reader)
		assert.Nil(t, got)
		assert.EqualError(t, err, "Virtual-service is not associated with virtual-router")
		var fieldErr *field.Error
		assert.False(t, errors.As(err, &fieldErr))
	})
}

// routerOfTheAppMeshReader answers the read of a VirtualService from what
// the test gives it, and asks the reader of the App Mesh router for the
// VirtualRouter of that VirtualService.
type routerOfTheAppMeshReader struct {
	appMeshObjects
	own *appmesh.ResourceClient
}

func (r *routerOfTheAppMeshReader) GetVirtualRouterCRForVirtualService(ctx context.Context, virtualService *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	return r.own.GetVirtualRouterCRForVirtualService(ctx, virtualService)
}
