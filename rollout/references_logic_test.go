package rollout

// Tests of how the rollout controller finds the Services and Ingresses a
// Rollout names, and what it reports when one is missing. The Services are
// in a lister over a store in memory and the Ingresses in a map. None of the
// tests needs a clientset, a controller or a cluster. That a Rollout which
// names a missing Service is reported as invalid, and becomes healthy once
// the Service is there, is tested in test/e2e.

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/validation"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// ingressesInMemory answers reads of Ingresses from a map of names. The
// rollout controller writes Ingresses through the same interface; a test of
// a lookup has nothing to write.
type ingressesInMemory struct {
	names map[string]bool
	// err, if set, is what every read fails with.
	err error
}

func (i ingressesInMemory) GetCached(namespace, name string) (*ingressutil.Ingress, error) {
	if i.err != nil {
		return nil, i.err
	}
	if !i.names[namespace+"/"+name] {
		return nil, k8serrors.NewNotFound(schema.GroupResource{Group: "networking.k8s.io", Resource: "ingress"}, name)
	}
	return ingressutil.NewIngress(&networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}), nil
}

func (i ingressesInMemory) Get(context.Context, string, string, metav1.GetOptions) (*ingressutil.Ingress, error) {
	panic("a lookup reads from the cache only")
}

func (i ingressesInMemory) Patch(context.Context, string, string, types.PatchType, []byte, metav1.PatchOptions, ...string) (*ingressutil.Ingress, error) {
	panic("a lookup writes nothing")
}

func (i ingressesInMemory) Create(context.Context, string, *ingressutil.Ingress, metav1.CreateOptions) (*ingressutil.Ingress, error) {
	panic("a lookup writes nothing")
}

// TestReferencedServices: the Services a Rollout names, each with the place
// that names it, and the error for one that is not there.
func TestReferencedServices(t *testing.T) {
	blueGreen := func(active, preview string) *v1alpha1.Rollout {
		return newBlueGreenRollout("foo", 1, nil, active, preview)
	}
	canary := func(stable, canarySvc, ping, pong string) *v1alpha1.Rollout {
		ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		ro.Spec.Strategy.Canary.StableService, ro.Spec.Strategy.Canary.CanaryService = stable, canarySvc
		if ping != "" || pong != "" {
			ro.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: ping, PongService: pong}
		}
		return ro
	}
	type found struct {
		name string
		as   validation.ServiceType
	}
	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		// services are the Services of the namespace of the Rollout.
		services []string
		want     []found
		wantErr  string
	}{
		{
			name: "blue-green: active and preview", rollout: blueGreen("active", "preview"), services: []string{"preview", "active", "other"},
			want: []found{{"active", validation.ActiveService}, {"preview", validation.PreviewService}},
		},
		{
			name: "blue-green without a preview Service", rollout: blueGreen("active", ""), services: []string{"active"},
			want: []found{{"active", validation.ActiveService}},
		},
		{
			name: "blue-green: the active Service is missing", rollout: blueGreen("active", "preview"), services: []string{"preview"},
			wantErr: `spec.strategy.blueGreen.activeService: Invalid value: "active": service "active" not found`,
		},
		{
			name: "blue-green: the preview Service is missing", rollout: blueGreen("active", "preview"), services: []string{"active"},
			wantErr: `spec.strategy.blueGreen.previewService: Invalid value: "preview": service "preview" not found`,
		},
		{
			name: "blue-green: both are missing: the active one is named", rollout: blueGreen("active", "preview"),
			wantErr: `spec.strategy.blueGreen.activeService: Invalid value: "active": service "active" not found`,
		},
		{name: "canary without Services", rollout: canary("", "", "", "")},
		{
			name: "canary: stable and canary", rollout: canary("stable", "canary", "", ""), services: []string{"canary", "stable"},
			want: []found{{"stable", validation.StableService}, {"canary", validation.CanaryService}},
		},
		{
			name: "canary: only a canary Service", rollout: canary("", "canary", "", ""), services: []string{"canary"},
			want: []found{{"canary", validation.CanaryService}},
		},
		{
			name: "canary: the stable Service is missing", rollout: canary("stable", "canary", "", ""), services: []string{"canary"},
			wantErr: `spec.strategy.canary.stableService: Invalid value: "stable": service "stable" not found`,
		},
		{
			name: "canary: the canary Service is missing", rollout: canary("stable", "canary", "", ""), services: []string{"stable"},
			wantErr: `spec.strategy.canary.canaryService: Invalid value: "canary": service "canary" not found`,
		},
		{
			name: "canary with ping and pong", rollout: canary("stable", "canary", "ping", "pong"), services: []string{"stable", "canary", "ping", "pong"},
			want: []found{{"stable", validation.StableService}, {"canary", validation.CanaryService}, {"ping", validation.PingService}, {"pong", validation.PongService}},
		},
		{
			name: "canary: the ping Service is missing", rollout: canary("", "", "ping", "pong"), services: []string{"pong"},
			wantErr: `spec.strategy.canary.pingPong.pingService: Invalid value: "ping": service "ping" not found`,
		},
		{
			name: "canary: the pong Service is missing", rollout: canary("", "", "ping", "pong"), services: []string{"ping"},
			wantErr: `spec.strategy.canary.pingPong.pongService: Invalid value: "pong": service "pong" not found`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
			for _, name := range tc.services {
				require.NoError(t, store.Add(&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: tc.rollout.Namespace}}))
				// A Service of that name in another namespace is not the one.
			}
			for _, name := range []string{"active", "preview", "stable", "canary", "ping", "pong"} {
				require.NoError(t, store.Add(&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "elsewhere"}}))
			}
			c, _ := canaryLogicContext(tc.rollout, nil, nil)
			c.servicesLister = corelisters.NewServiceLister(store)

			services, err := c.getReferencedServices()
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Nil(t, services)
				return
			}
			require.NoError(t, err)
			var got []found
			for _, s := range *services {
				assert.Equal(t, tc.rollout.Namespace, s.Service.Namespace)
				got = append(got, found{s.Service.Name, s.Type})
			}
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("a read that fails for another reason is returned as it is", func(t *testing.T) {
		broken := errors.New("the cache is not there")
		for _, ro := range []*v1alpha1.Rollout{blueGreen("active", ""), blueGreen("", "preview"), canary("stable", "", "", ""), canary("", "canary", "", ""), canary("", "", "ping", ""), canary("", "", "", "pong")} {
			c, _ := canaryLogicContext(ro, nil, nil)
			c.servicesLister = failingServices{broken}
			services, err := c.getReferencedServices()
			assert.Same(t, broken, err)
			assert.Nil(t, services)
		}
	})
}

// TestReferencedIngresses: the Ingresses a canary Rollout with ALB or NGINX
// traffic routing names, and the error for one that is not there.
func TestReferencedIngresses(t *testing.T) {
	routed := func(routing v1alpha1.RolloutTrafficRouting) *v1alpha1.Rollout {
		ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		ro.Spec.Strategy.Canary.TrafficRouting = &routing
		return ro
	}
	alb := func(one string, several ...string) *v1alpha1.Rollout {
		return routed(v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: one, Ingresses: several}})
	}
	nginx := func(one string, several ...string) *v1alpha1.Rollout {
		return routed(v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: one, StableIngresses: several}})
	}
	tests := []struct {
		name      string
		rollout   *v1alpha1.Rollout
		ingresses []string
		want      []string
		wantErr   string
	}{
		{name: "blue-green", rollout: newBlueGreenRollout("foo", 1, nil, "active", ""), ingresses: []string{"main"}, want: []string{}},
		{name: "canary without traffic routing", rollout: newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0)), want: []string{}},
		{name: "canary with another traffic router", rollout: routed(v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}}), want: []string{}},

		{name: "ALB: one Ingress", rollout: alb("main"), ingresses: []string{"main", "other"}, want: []string{"main"}},
		{
			name: "ALB: the Ingress is missing", rollout: alb("main"), ingresses: []string{"other"},
			wantErr: `spec.strategy.canary.trafficRouting.alb.ingress: Invalid value: "main": ingress.networking.k8s.io "main" not found`,
		},
		{name: "ALB: several Ingresses", rollout: alb("", "first", "second"), ingresses: []string{"second", "first"}, want: []string{"first", "second"}},
		{
			name: "ALB: the first of several is missing", rollout: alb("", "first", "second"), ingresses: []string{"second"},
			wantErr: `spec.strategy.canary.trafficRouting.alb.ingresses: Invalid value: ["first","second"]: ingress.networking.k8s.io "first" not found`,
		},
		{
			name: "ALB: the second of several is missing", rollout: alb("", "first", "second"), ingresses: []string{"first"},
			wantErr: `spec.strategy.canary.trafficRouting.alb.ingresses: Invalid value: ["first","second"]: ingress.networking.k8s.io "second" not found`,
		},
		{name: "ALB: with both fields the list counts", rollout: alb("main", "first"), ingresses: []string{"first"}, want: []string{"first"}},

		{name: "NGINX: one Ingress", rollout: nginx("main"), ingresses: []string{"main", "other"}, want: []string{"main"}},
		{
			name: "NGINX: the Ingress is missing", rollout: nginx("main"),
			wantErr: `spec.strategy.canary.trafficRouting.nginx.stableIngress: Invalid value: "main": ingress.networking.k8s.io "main" not found`,
		},
		{name: "NGINX: several Ingresses", rollout: nginx("", "first", "second"), ingresses: []string{"first", "second"}, want: []string{"first", "second"}},
		{
			name: "NGINX: the second of several is missing", rollout: nginx("", "first", "second"), ingresses: []string{"first"},
			wantErr: `spec.strategy.canary.trafficRouting.nginx.StableIngresses: Invalid value: ["first","second"]: ingress.networking.k8s.io "second" not found`,
		},
		{name: "NGINX: with both fields the list counts", rollout: nginx("main", "first"), ingresses: []string{"first"}, want: []string{"first"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			there := ingressesInMemory{names: map[string]bool{"elsewhere/main": true, "elsewhere/first": true, "elsewhere/second": true}}
			for _, name := range tc.ingresses {
				there.names[tc.rollout.Namespace+"/"+name] = true
			}
			c, _ := canaryLogicContext(tc.rollout, nil, nil)
			c.ingressWrapper = there

			ingresses, err := c.getReferencedIngresses()
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Nil(t, ingresses)
				return
			}
			require.NoError(t, err)
			got := []string{}
			for _, ing := range *ingresses {
				got = append(got, ing.GetName())
				assert.Equal(t, tc.rollout.Namespace, ing.GetNamespace())
			}
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("a read that fails for another reason is returned as it is", func(t *testing.T) {
		broken := errors.New("the cache is not there")
		for _, ro := range []*v1alpha1.Rollout{alb("main"), alb("", "first"), nginx("main"), nginx("", "first")} {
			c, _ := canaryLogicContext(ro, nil, nil)
			c.ingressWrapper = ingressesInMemory{err: broken}
			ingresses, err := c.getReferencedIngresses()
			assert.Same(t, broken, err)
			assert.Nil(t, ingresses)
		}
	})
}

// TestReferencedMappingsAndMeshesWithoutACluster: what the lookups of
// Ambassador Mappings and of App Mesh resources say before they ask the
// cluster. What the lookup of Mappings says about objects that are missing
// takes a cluster; for the App Mesh resources it is in
// TestReferencedAppMeshResources.
func TestReferencedMappingsAndMeshesWithoutACluster(t *testing.T) {
	canary := func(routing *v1alpha1.RolloutTrafficRouting) *v1alpha1.Rollout {
		ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		ro.Spec.Strategy.Canary.TrafficRouting = routing
		return ro
	}
	for name, ro := range map[string]*v1alpha1.Rollout{
		"blue-green":                         newBlueGreenRollout("foo", 1, nil, "active", ""),
		"canary without traffic routing":     canary(nil),
		"canary with another traffic router": canary(&v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}}),
	} {
		t.Run(name, func(t *testing.T) {
			// No client is set: asking the cluster would end the test.
			c, _ := canaryLogicContext(ro, nil, nil)
			mappings, err := c.getAmbassadorMappings()
			require.NoError(t, err)
			assert.Empty(t, mappings)
			meshes, err := c.getReferencedAppMeshResources()
			require.NoError(t, err)
			assert.Empty(t, meshes)
		})
	}
	t.Run("Ambassador without a mapping", func(t *testing.T) {
		c, _ := canaryLogicContext(canary(&v1alpha1.RolloutTrafficRouting{Ambassador: &v1alpha1.AmbassadorTrafficRouting{}}), nil, nil)
		mappings, err := c.getAmbassadorMappings()
		assert.EqualError(t, err, "spec.strategy.canary.trafficRouting.ambassador.mappings: Invalid value: null: must provide at least one mapping")
		assert.Nil(t, mappings)
	})
	t.Run("App Mesh without a virtual service", func(t *testing.T) {
		c, _ := canaryLogicContext(canary(&v1alpha1.RolloutTrafficRouting{AppMesh: &v1alpha1.AppMeshTrafficRouting{}}), nil, nil)
		meshes, err := c.getReferencedAppMeshResources()
		assert.EqualError(t, err, "spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: null: must provide virtual-service")
		assert.Nil(t, meshes)
	})
}
