package rollout

// Tests of which traffic routers a canary Rollout gets, and in which order
// a pass calls them. The list is worked out from the trafficRouting of the
// Rollout alone. The routers of the list are then built on a controller
// that has no cluster behind it, to see that each entry gets the router of
// its type: building a router asks nothing of the cluster.

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/istio"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/aws/mocks"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

// allEightRouters asks for every traffic router the controller has itself.
// The fields are in another order than the routers are built in.
func allEightRouters() *v1alpha1.RolloutTrafficRouting {
	return &v1alpha1.RolloutTrafficRouting{
		Apisix:     &v1alpha1.ApisixTrafficRouting{},
		Traefik:    &v1alpha1.TraefikTrafficRouting{},
		AppMesh:    &v1alpha1.AppMeshTrafficRouting{},
		Ambassador: &v1alpha1.AmbassadorTrafficRouting{},
		SMI:        &v1alpha1.SMITrafficRouting{},
		ALB:        &v1alpha1.ALBTrafficRouting{},
		Nginx:      &v1alpha1.NginxTrafficRouting{},
		Istio:      &v1alpha1.IstioTrafficRouting{},
	}
}

// TestTrafficRoutersOfARollout: the routers a trafficRouting asks for, in
// the order in which a pass calls them.
func TestTrafficRoutersOfARollout(t *testing.T) {
	kinds := func(kinds ...string) []trafficRouter {
		var routers []trafficRouter
		for _, kind := range kinds {
			routers = append(routers, trafficRouter{kind: kind})
		}
		return routers
	}
	plugins := func(names ...string) map[string]json.RawMessage {
		configs := map[string]json.RawMessage{}
		for _, name := range names {
			configs[name] = json.RawMessage("{}")
		}
		return configs
	}
	tests := []struct {
		name    string
		routing *v1alpha1.RolloutTrafficRouting
		want    []trafficRouter
	}{
		{name: "no trafficRouting"},
		{name: "a trafficRouting that names no router", routing: &v1alpha1.RolloutTrafficRouting{}},
		{name: "Istio", routing: &v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{}}, want: kinds("Istio")},
		{name: "Nginx", routing: &v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{}}, want: kinds("Nginx")},
		{name: "ALB", routing: &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{}}, want: kinds("ALB")},
		{name: "SMI", routing: &v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}}, want: kinds("SMI")},
		{name: "Ambassador", routing: &v1alpha1.RolloutTrafficRouting{Ambassador: &v1alpha1.AmbassadorTrafficRouting{}}, want: kinds("Ambassador")},
		{name: "App Mesh", routing: &v1alpha1.RolloutTrafficRouting{AppMesh: &v1alpha1.AppMeshTrafficRouting{}}, want: kinds("AppMesh")},
		{name: "Traefik", routing: &v1alpha1.RolloutTrafficRouting{Traefik: &v1alpha1.TraefikTrafficRouting{}}, want: kinds("Traefik")},
		{name: "APISIX", routing: &v1alpha1.RolloutTrafficRouting{Apisix: &v1alpha1.ApisixTrafficRouting{}}, want: kinds("Apisix")},
		{
			name:    "a plugin",
			routing: &v1alpha1.RolloutTrafficRouting{Plugins: plugins("argoproj-labs/sample")},
			want:    []trafficRouter{{plugin: "argoproj-labs/sample"}},
		},
		{
			name:    "Nginx and SMI",
			routing: &v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{}, Nginx: &v1alpha1.NginxTrafficRouting{}},
			want:    kinds("Nginx", "SMI"),
		},
		{
			name:    "ALB, Nginx and SMI: Nginx is before ALB",
			routing: &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{}, Nginx: &v1alpha1.NginxTrafficRouting{}, SMI: &v1alpha1.SMITrafficRouting{}},
			want:    kinds("Nginx", "ALB", "SMI"),
		},
		{
			name:    "all eight",
			routing: allEightRouters(),
			want:    kinds("Istio", "Nginx", "ALB", "SMI", "Ambassador", "AppMesh", "Traefik", "Apisix"),
		},
		{
			name: "all eight and a plugin: the plugin is last",
			routing: func() *v1alpha1.RolloutTrafficRouting {
				routing := allEightRouters()
				routing.Plugins = plugins("argoproj-labs/sample")
				return routing
			}(),
			want: append(kinds("Istio", "Nginx", "ALB", "SMI", "Ambassador", "AppMesh", "Traefik", "Apisix"), trafficRouter{plugin: "argoproj-labs/sample"}),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, trafficRoutersOf(tc.routing))
		})
	}

	// What the code does. The plugins of a Rollout are in a map, and a map
	// is walked in an order that differs from one time to the next: two
	// plugins are not called in the same order in every pass.
	t.Run("ALB and two plugins: the plugins are after ALB, in any order", func(t *testing.T) {
		routing := &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{}, Plugins: plugins("first/plugin", "second/plugin")}
		orders := map[string]bool{}
		for i := 0; i < 200; i++ {
			routers := trafficRoutersOf(routing)
			require.Len(t, routers, 3)
			assert.Equal(t, trafficRouter{kind: "ALB"}, routers[0])
			assert.ElementsMatch(t, []trafficRouter{{plugin: "first/plugin"}, {plugin: "second/plugin"}}, routers[1:])
			orders[routers[1].plugin] = true
		}
		assert.Len(t, orders, 2, "200 passes had the two plugins in one order only")
	})
}

// TestRoutersBuiltForARollout: the controller builds one router for each
// entry of the list, of the type the entry says, and stops at the first
// that cannot be built.
func TestRoutersBuiltForARollout(t *testing.T) {
	// The ALB router gets its client for AWS when it is built.
	stubAWS := func(t *testing.T, newClient func() (aws.Client, error)) {
		aws.NewClient = newClient
		t.Cleanup(func() { aws.NewClient = aws.DefaultNewClientFunc })
	}
	// The Ambassador, the Traefik and the APISIX router take what the
	// dynamic client gives them for their kind of object when they are
	// built. This is a client of client-go without a cluster: it keeps
	// what it is asked, and building a router has to ask nothing.
	asked := &noCluster{}
	nowhere, err := dynamic.NewForConfig(asked.config())
	require.NoError(t, err)
	t.Cleanup(func() { assert.Empty(t, asked.take(), "building a router asked the cluster for something") })
	// The Istio router is built with listers once the informer of the
	// VirtualServices has synced. This informer was never started, so it
	// has not.
	notSynced := cache.NewSharedIndexInformer(&cache.ListWatch{}, &unstructured.Unstructured{}, 0, cache.Indexers{})
	controller := &Controller{reconcilerBase: reconcilerBase{
		dynamicclientset: nowhere,
		IstioController:  &istio.IstioController{IstioControllerConfig: istio.IstioControllerConfig{VirtualServiceInformer: notSynced}},
		recorder:         &eventLog{},
	}}
	build := func(routing *v1alpha1.RolloutTrafficRouting) ([]string, error) {
		ro := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}).ro
		ro.Spec.Strategy.Canary.TrafficRouting = routing
		routers, err := controller.NewTrafficRoutingReconciler(&rolloutContext{rollout: ro, log: logutil.WithRollout(ro)})
		var types []string
		for _, router := range routers {
			types = append(types, router.Type())
		}
		return types, err
	}

	t.Run("no router", func(t *testing.T) {
		for _, routing := range []*v1alpha1.RolloutTrafficRouting{nil, {}} {
			ro := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}).ro
			ro.Spec.Strategy.Canary.TrafficRouting = routing
			routers, err := controller.NewTrafficRoutingReconciler(&rolloutContext{rollout: ro, log: logutil.WithRollout(ro)})
			require.NoError(t, err)
			assert.Nil(t, routers)
		}
	})

	t.Run("each of the eight, of its type and in the order of the list", func(t *testing.T) {
		stubAWS(t, aws.FakeNewClientFunc(&mocks.ELBv2APIClient{}))
		routing := allEightRouters()
		var want []string
		for _, router := range trafficRoutersOf(routing) {
			want = append(want, router.kind)
		}
		types, err := build(routing)
		require.NoError(t, err)
		assert.Equal(t, want, types)
		assert.Equal(t, []string{"Istio", "Nginx", "ALB", "SMI", "Ambassador", "AppMesh", "Traefik", "Apisix"}, types)
	})

	t.Run("one alone", func(t *testing.T) {
		stubAWS(t, aws.FakeNewClientFunc(&mocks.ELBv2APIClient{}))
		for _, kind := range []string{"Istio", "Nginx", "ALB", "SMI", "Ambassador", "AppMesh", "Traefik", "Apisix"} {
			routing := allEightRouters()
			for _, other := range []struct {
				kind string
				drop func()
			}{
				{"Istio", func() { routing.Istio = nil }},
				{"Nginx", func() { routing.Nginx = nil }},
				{"ALB", func() { routing.ALB = nil }},
				{"SMI", func() { routing.SMI = nil }},
				{"Ambassador", func() { routing.Ambassador = nil }},
				{"AppMesh", func() { routing.AppMesh = nil }},
				{"Traefik", func() { routing.Traefik = nil }},
				{"Apisix", func() { routing.Apisix = nil }},
			} {
				if other.kind != kind {
					other.drop()
				}
			}
			types, err := build(routing)
			require.NoError(t, err)
			assert.Equal(t, []string{kind}, types)
		}
	})

	t.Run("the Istio router gets the ReplicaSets of the Rollout", func(t *testing.T) {
		// A Rollout that splits by the subsets of a DestinationRule alone. Its router does not give the
		// rule the hash of a ReplicaSet that lacks pods, and it knows the ReplicaSets only from what it
		// is built with: here a canary that wants one pod and has none. It says so before it reads
		// anything.
		v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 0})
		v.ro.Spec.Strategy.Canary.CanaryService = ""
		v.ro.Spec.Strategy.Canary.StableService = ""
		v.ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{
			DestinationRule: &v1alpha1.IstioDestinationRule{Name: "rule", CanarySubsetName: "canary", StableSubsetName: "stable"},
		}}
		routers, err := controller.NewTrafficRoutingReconciler(&rolloutContext{rollout: v.ro, log: logutil.WithRollout(v.ro), allRSs: v.sets})
		require.NoError(t, err)
		require.Len(t, routers, 1)
		assert.EqualError(t, routers[0].UpdateHash(v.hash(2), v.hash(1)),
			"delaying destination rule switch: ReplicaSet "+v.sets[1].Name+" not fully available")
	})

	t.Run("the client for AWS cannot be made: the error, and the routers that were built before ALB", func(t *testing.T) {
		stubAWS(t, func() (aws.Client, error) { return nil, errors.New("no region") })
		types, err := build(allEightRouters())
		assert.EqualError(t, err, "no region")
		assert.Equal(t, []string{"Istio", "Nginx"}, types)
	})

	t.Run("a version of SMI the controller does not know: the error, and the routers that were built before SMI", func(t *testing.T) {
		stubAWS(t, aws.FakeNewClientFunc(&mocks.ELBv2APIClient{}))
		version := defaults.GetSMIAPIVersion()
		defaults.SetSMIAPIVersion("v9")
		t.Cleanup(func() { defaults.SetSMIAPIVersion(version) })
		types, err := build(allEightRouters())
		assert.EqualError(t, err, "Unsupported TrafficSplit API version `v9`")
		assert.Equal(t, []string{"Istio", "Nginx", "ALB"}, types)
	})

	t.Run("a plugin the controller is not configured with: the error, and the routers that were built before it", func(t *testing.T) {
		routing := &v1alpha1.RolloutTrafficRouting{
			Nginx:   &v1alpha1.NginxTrafficRouting{},
			Plugins: map[string]json.RawMessage{"argoproj-labs/sample": json.RawMessage("{}")},
		}
		types, err := build(routing)
		assert.EqualError(t, err, "failed to get traffic router plugin argoproj-labs/sample: unable to start plugin system: unable to find plugin (argoproj-labs/sample): failed to get config: config not initialized, please initialize before use")
		assert.Equal(t, []string{"Nginx"}, types)
	})
}
