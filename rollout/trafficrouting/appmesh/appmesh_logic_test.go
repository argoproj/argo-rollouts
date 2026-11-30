package appmesh

// Tests of what the App Mesh router decides, called with values: a Rollout,
// and a virtual service, a virtual router or a virtual node as it would be
// read from the cluster. None of them has a client or a cluster. What the
// router reads from and writes to a cluster is tested in test/e2e.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// meshObject is an App Mesh object of a test, from its YAML, decoded as the
// dynamic client decodes what the API server sends: a whole number is an
// int64.
func meshObject(t *testing.T, manifest string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}
	_, _, err := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme).Decode([]byte(manifest), nil, obj)
	require.NoError(t, err)
	return obj
}

// TestVirtualRouterOfAVirtualService is the table of which virtual router a
// virtual service leads to: the one its provider names, in the namespace the
// reference names or else in its own.
func TestVirtualRouterOfAVirtualService(t *testing.T) {
	virtualService := func(provider string) string {
		return `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: the-service
  namespace: the-namespace
spec:
  awsName: the-service.the-namespace.svc.cluster.local` + provider
	}
	tests := []struct {
		name          string
		vsvc          string
		wantNamespace string
		wantName      string
		wantErr       string
		// wantPanic is what the call panics with.
		wantPanic string
	}{
		{
			name: "a router by name: it is looked for in the namespace of the virtual service",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        name: the-router`),
			wantNamespace: "the-namespace",
			wantName:      "the-router",
		},
		{
			name: "a router by name and namespace",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        name: the-router
        namespace: another-namespace`),
			wantNamespace: "another-namespace",
			wantName:      "the-router",
		},
		{
			name: "an empty namespace is no namespace",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        name: the-router
        namespace: ""`),
			wantNamespace: "the-namespace",
			wantName:      "the-router",
		},
		{
			name: "a namespace that is not a string is no namespace",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        name: the-router
        namespace: 7`),
			wantNamespace: "the-namespace",
			wantName:      "the-router",
		},
		{
			name: "the provider is a virtual node",
			vsvc: virtualService(`
  provider:
    virtualNode:
      virtualNodeRef:
        name: the-node`),
			wantErr: "Virtual-service is not associated with virtual-router",
		},
		{
			name:    "no provider",
			vsvc:    virtualService(""),
			wantErr: "Virtual-service is not associated with virtual-router",
		},
		{
			name: "a router reference that is not an object: the same error as for none",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef: the-router`),
			wantErr: "Virtual-service is not associated with virtual-router",
		},
		{
			// What the code does. The name is taken out of the reference without a look at what is
			// there, so a reference without a name is a panic and not an error. The Rollout
			// controller calls this for every Rollout with App Mesh routing on every reconcile.
			name: "a router reference without a name: a panic",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        namespace: another-namespace`),
			wantPanic: "interface conversion: interface {} is nil, not string",
		},
		{
			// What the code does. As above.
			name: "a router reference whose name is not a string: a panic",
			vsvc: virtualService(`
  provider:
    virtualRouter:
      virtualRouterRef:
        name: 7`),
			wantPanic: "interface conversion: interface {} is int64, not string",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vsvc := meshObject(t, tc.vsvc)
			if tc.wantPanic != "" {
				assert.PanicsWithError(t, tc.wantPanic, func() { _, _, _ = virtualRouterOf(vsvc) })
				return
			}
			namespace, name, err := virtualRouterOf(vsvc)
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.wantNamespace, namespace)
			assert.Equal(t, tc.wantName, name)
		})
	}
}

// meshRollout is a Rollout named "the-rollout" in "the-namespace" whose
// virtual nodes are "canary-node" and "stable-node". routes are the routes
// of the virtual router it names; without any, every route is its own.
func meshRollout(routes ...string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "the-rollout", Namespace: "the-namespace"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{AppMesh: &v1alpha1.AppMeshTrafficRouting{
				VirtualService: &v1alpha1.AppMeshVirtualService{Name: "the-service", Routes: routes},
				VirtualNodeGroup: &v1alpha1.AppMeshVirtualNodeGroup{
					CanaryVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{Name: "canary-node"},
					StableVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{Name: "stable-node"},
				},
			}},
		}}},
	}
}

// meshRouter is the manifest of a virtual router named "the-router" in
// "the-namespace" with these routes, given as the YAML of the list's items.
func meshRouter(routes ...string) string {
	return `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: the-router
  namespace: the-namespace
spec:
  listeners:
  - portMapping:
      port: 8080
      protocol: http
  routes:` + strings.Join(routes, "")
}

// meshRoute is a route of the given type with a target for the canary node
// and one for the stable node, in that order.
func meshRoute(name, routeType string, canary, stable int) string {
	return fmt.Sprintf(`
  - name: %s
    %s:
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary-node
          weight: %d
        - virtualNodeRef:
            name: stable-node
          weight: %d`, name, routeType, canary, stable)
}

// meshRoutes lists the routes of a virtual router in their order, one line
// each: the name, the type, and the targets with their weights in their
// order. A target whose reference names a namespace is "namespace/node".
//
//	"primary httpRoute: canary-node 55, stable-node 45"
//	"another: of no type the router knows"
func meshRoutes(t *testing.T, router *unstructured.Unstructured) []string {
	t.Helper()
	list, _, err := unstructured.NestedSlice(router.Object, "spec", "routes")
	require.NoError(t, err)
	lines := []string{}
	for _, item := range list {
		route := item.(map[string]any)
		rule, routeType, err := GetRouteRule(route)
		if err != nil {
			lines = append(lines, fmt.Sprintf("%v: of no type the router knows", route["name"]))
			continue
		}
		targets, _, err := unstructured.NestedSlice(rule, "action", "weightedTargets")
		require.NoError(t, err)
		var described []string
		for _, target := range targets {
			node, _, _ := unstructured.NestedString(target.(map[string]any), "virtualNodeRef", "name")
			if namespace, _, _ := unstructured.NestedString(target.(map[string]any), "virtualNodeRef", "namespace"); namespace != "" {
				node = namespace + "/" + node
			}
			described = append(described, fmt.Sprintf("%s %v", node, target.(map[string]any)["weight"]))
		}
		lines = append(lines, fmt.Sprintf("%v %s: %s", route["name"], routeType, strings.Join(described, ", ")))
	}
	return lines
}

// withoutWeights is a copy of a virtual router without the weights of its
// targets: what has to be the same before and after a weight is set.
func withoutWeights(t *testing.T, router *unstructured.Unstructured) map[string]any {
	t.Helper()
	router = router.DeepCopy()
	list, _, err := unstructured.NestedSlice(router.Object, "spec", "routes")
	require.NoError(t, err)
	for _, item := range list {
		route := item.(map[string]any)
		_, routeType, err := GetRouteRule(route)
		if err != nil {
			continue
		}
		targets, _, err := unstructured.NestedSlice(route, routeType, "action", "weightedTargets")
		require.NoError(t, err)
		for _, target := range targets {
			delete(target.(map[string]any), "weight")
		}
		require.NoError(t, unstructured.SetNestedSlice(route, targets, routeType, "action", "weightedTargets"))
	}
	require.NoError(t, unstructured.SetNestedSlice(router.Object, list, "spec", "routes"))
	return router.Object
}

// withFloatWeights is a copy of a virtual router in which the weight of
// every target is a float64. A whole number from the API server is an int64;
// one from a manifest that was read as plain YAML is a float64.
func withFloatWeights(t *testing.T, router *unstructured.Unstructured) *unstructured.Unstructured {
	t.Helper()
	router = router.DeepCopy()
	list, _, err := unstructured.NestedSlice(router.Object, "spec", "routes")
	require.NoError(t, err)
	for _, item := range list {
		route := item.(map[string]any)
		_, routeType, err := GetRouteRule(route)
		require.NoError(t, err)
		targets, _, err := unstructured.NestedSlice(route, routeType, "action", "weightedTargets")
		require.NoError(t, err)
		for _, target := range targets {
			weight, isInt := target.(map[string]any)["weight"].(int64)
			require.True(t, isInt)
			target.(map[string]any)["weight"] = float64(weight)
		}
		require.NoError(t, unstructured.SetNestedSlice(route, targets, routeType, "action", "weightedTargets"))
	}
	require.NoError(t, unstructured.SetNestedSlice(router.Object, list, "spec", "routes"))
	return router
}

// TestWeightsOfAVirtualRouter is the table of what setting a weight does to
// a virtual router: which routes get it, what each target of those routes
// gets, whether there is anything to write, and the errors. want has all
// routes of the router after the call.
func TestWeightsOfAVirtualRouter(t *testing.T) {
	const notWellFormed = `: Invalid value: "the-router": not well-formed`
	tests := []struct {
		name string
		// routes are the routes the Rollout names.
		routes []string
		router string
		// asFloats makes every weight of the router a float64 before the call.
		asFloats    bool
		weight      int32
		want        []string
		wantChanged bool
		wantErr     string
	}{
		{
			name:        "an http route: the canary node gets the weight and the stable node the rest",
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 100)),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:        "a tcp route",
			router:      meshRouter(meshRoute("primary", "tcpRoute", 0, 100)),
			weight:      55,
			want:        []string{"primary tcpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:        "an http2 route",
			router:      meshRouter(meshRoute("primary", "http2Route", 0, 100)),
			weight:      55,
			want:        []string{"primary http2Route: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:        "a grpc route",
			router:      meshRouter(meshRoute("primary", "grpcRoute", 0, 100)),
			weight:      55,
			want:        []string{"primary grpcRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:   "an http route that has the weight: nothing to write",
			router: meshRouter(meshRoute("primary", "httpRoute", 0, 100)),
			weight: 0,
			want:   []string{"primary httpRoute: canary-node 0, stable-node 100"},
		},
		{
			name:   "a tcp route that has the weight: nothing to write",
			router: meshRouter(meshRoute("primary", "tcpRoute", 0, 100)),
			weight: 0,
			want:   []string{"primary tcpRoute: canary-node 0, stable-node 100"},
		},
		{
			name:   "an http2 route that has the weight: nothing to write",
			router: meshRouter(meshRoute("primary", "http2Route", 0, 100)),
			weight: 0,
			want:   []string{"primary http2Route: canary-node 0, stable-node 100"},
		},
		{
			name:   "a grpc route that has the weight: nothing to write",
			router: meshRouter(meshRoute("primary", "grpcRoute", 0, 100)),
			weight: 0,
			want:   []string{"primary grpcRoute: canary-node 0, stable-node 100"},
		},
		{
			name:        "only the stable target differs: something to write",
			router:      meshRouter(meshRoute("primary", "httpRoute", 55, 100)),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:        "only the canary target differs: something to write",
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 45)),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name:        "no routes named: every route gets the weight",
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 100), meshRoute("secondary", "grpcRoute", 0, 100)),
			weight:      20,
			want:        []string{"primary httpRoute: canary-node 20, stable-node 80", "secondary grpcRoute: canary-node 20, stable-node 80"},
			wantChanged: true,
		},
		{
			name:        "one of two routes has the weight: something to write, and both have it after",
			router:      meshRouter(meshRoute("primary", "httpRoute", 20, 80), meshRoute("secondary", "grpcRoute", 0, 100)),
			weight:      20,
			want:        []string{"primary httpRoute: canary-node 20, stable-node 80", "secondary grpcRoute: canary-node 20, stable-node 80"},
			wantChanged: true,
		},
		{
			name:        "a route named: it gets the weight and the other route is left",
			routes:      []string{"primary"},
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 100), meshRoute("secondary", "grpcRoute", 0, 100)),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45", "secondary grpcRoute: canary-node 0, stable-node 100"},
			wantChanged: true,
		},
		{
			name:        "a route named and one that is not there: the one that is there gets the weight",
			routes:      []string{"unknown", "primary"},
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 100)),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			// What the code does. A route the Rollout names and the router does not have is no error:
			// the weight is set nowhere and nothing says so.
			name:   "only a route named that is not there: nothing to write and no error",
			routes: []string{"unknown"},
			router: meshRouter(meshRoute("primary", "httpRoute", 0, 100)),
			weight: 55,
			want:   []string{"primary httpRoute: canary-node 0, stable-node 100"},
		},
		{
			// The Rollout controller looks at every route of the router before it gets here, and
			// refuses this one. The router looks at the routes it is told to set.
			name:   "a route that is not named is not looked at beyond its name",
			routes: []string{"primary"},
			router: meshRouter(meshRoute("primary", "httpRoute", 0, 100), `
  - name: another
    badRoute: {}`),
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45", "another: of no type the router knows"},
			wantChanged: true,
		},
		{
			// The Rollout controller refuses a route with more or fewer than two targets before it
			// gets here. The router leaves a target that is neither of its nodes as it is.
			name: "a target of another node is left, and a reference that names the namespace of the Rollout is the Rollout's node",
			router: meshRouter(`
  - name: primary
    httpRoute:
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary-node
            namespace: the-namespace
          weight: 0
        - virtualNodeRef:
            name: another-node
          weight: 10
        - virtualNodeRef:
            name: stable-node
            namespace: ""
          weight: 90`),
			weight:      30,
			want:        []string{"primary httpRoute: the-namespace/canary-node 30, another-node 10, stable-node 70"},
			wantChanged: true,
		},
		{
			// What the code does. A target that names one of the Rollout's nodes in another namespace
			// is not the Rollout's node, and no error: the other target of the route is changed alone,
			// and the weights of the route no longer add up to what they did.
			name: "the canary node in another namespace: only the stable target is changed",
			router: meshRouter(`
  - name: primary
    httpRoute:
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary-node
            namespace: another-namespace
          weight: 1
        - virtualNodeRef:
            name: stable-node
          weight: 99`),
			weight:      40,
			want:        []string{"primary httpRoute: another-namespace/canary-node 1, stable-node 60"},
			wantChanged: true,
		},
		{
			// What the code does. As above, the other way round.
			name: "the stable node in another namespace: only the canary target is changed",
			router: meshRouter(`
  - name: primary
    httpRoute:
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary-node
          weight: 1
        - virtualNodeRef:
            name: stable-node
            namespace: another-namespace
          weight: 99`),
			weight:      40,
			want:        []string{"primary httpRoute: canary-node 40, another-namespace/stable-node 99"},
			wantChanged: true,
		},
		{
			name:     "weights that are floats are compared as numbers: nothing to write",
			router:   meshRouter(meshRoute("primary", "httpRoute", 55, 45)),
			asFloats: true,
			weight:   55,
			want:     []string{"primary httpRoute: canary-node 55, stable-node 45"},
		},
		{
			name:        "weights that are floats and differ: something to write",
			router:      meshRouter(meshRoute("primary", "httpRoute", 0, 100)),
			asFloats:    true,
			weight:      55,
			want:        []string{"primary httpRoute: canary-node 55, stable-node 45"},
			wantChanged: true,
		},
		{
			name: "no routes",
			router: `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: the-router
  namespace: the-namespace
spec:
  listeners: []`,
			weight:  55,
			wantErr: `spec.routes: Invalid value: "the-router": No routes found`,
		},
		{
			name:    "routes that are not a list",
			router:  meshRouter(" none"),
			weight:  55,
			wantErr: `spec.routes: Invalid value: "the-router": No routes found`,
		},
		{
			// What the code does. An empty list of routes is no error: there is nothing to set the
			// weight in and nothing says so. The Rollout controller refuses such a router before it
			// gets here.
			name:   "an empty list of routes: nothing to write and no error",
			router: meshRouter(" []"),
			weight: 55,
			want:   []string{},
		},
		{
			name: "a route that is not an object",
			router: meshRouter(`
  - malformed-content`),
			weight:  55,
			wantErr: "spec.routes[0]" + notWellFormed,
		},
		{
			name: "a route without a name",
			router: meshRouter(`
  - httpRoute: {}`),
			weight:  55,
			wantErr: "spec.routes[0].name" + notWellFormed,
		},
		{
			name: "a route of a type the router does not know",
			router: meshRouter(`
  - name: primary
    badRoute: {}`),
			weight:  55,
			wantErr: "spec.routes[0]" + notWellFormed,
		},
		{
			name: "a route without targets",
			router: meshRouter(`
  - name: primary
    httpRoute: {}`),
			weight:  55,
			wantErr: "spec.routes[0].httpRoute.action.weightedTargets" + notWellFormed,
		},
		{
			name: "a target that is not an object",
			router: meshRouter(`
  - name: primary
    grpcRoute:
      action:
        weightedTargets:
        - canary-node`),
			weight:  55,
			wantErr: "spec.routes[0].grpcRoute.action.weightedTargets[0]" + notWellFormed,
		},
		{
			name: "a target without a node",
			router: meshRouter(`
  - name: primary
    httpRoute:
      action:
        weightedTargets:
        - weight: 100`),
			weight:  55,
			wantErr: "spec.routes[0].httpRoute.action.weightedTargets[0].virtualNodeRef" + notWellFormed,
		},
		{
			name: "a weight that is not a number, also of a node that is not the Rollout's",
			router: meshRouter(`
  - name: primary
    httpRoute:
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary-node
          weight: 0
        - virtualNodeRef:
            name: another-node
          weight: a lot`),
			weight:  55,
			wantErr: "spec.routes[0].httpRoute.action.weightedTargets[1].weight" + notWellFormed,
		},
		{
			name:    "an error in the second route: nothing to write, though the first route is one of the Rollout's",
			router:  meshRouter(meshRoute("primary", "httpRoute", 0, 100), "\n  - name: secondary\n    httpRoute: {}"),
			weight:  55,
			wantErr: "spec.routes[1].httpRoute.action.weightedTargets" + notWellFormed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			router := meshObject(t, tc.router)
			if tc.asFloats {
				router = withFloatWeights(t, router)
			}
			before := router.DeepCopy()
			r := NewReconciler(ReconcilerConfig{Rollout: meshRollout(tc.routes...)})

			got, changed, err := r.virtualRouterWithWeight(context.Background(), tc.routes, router, tc.weight)

			assert.Equal(t, before.Object, router.Object, "the router that was passed in was changed")
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Nil(t, got)
				assert.False(t, changed)
				// The method that sends the router hands the error on and sends nothing: this
				// router has no client, so an update would end the test.
				assert.EqualError(t, r.reconcileVirtualRouter(context.Background(), tc.routes, router, tc.weight), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, meshRoutes(t, got))
			assert.Equal(t, tc.wantChanged, changed)
			assert.Equal(t, withoutWeights(t, router), withoutWeights(t, got), "something other than a weight is not as it was")
			if !tc.wantChanged {
				assert.Equal(t, router.Object, got.Object)
			}
		})
	}
}

// TestHashesOfTheVirtualNodes is the table of which hash each of the two
// virtual nodes is given for the hashes of the canary and the stable
// ReplicaSet. The two nodes must not select the same pods, so the canary
// node gets a hash no ReplicaSet has when there is no canary of its own.
func TestHashesOfTheVirtualNodes(t *testing.T) {
	tests := []struct {
		name           string
		canary, stable string
		wantCanary     string
		wantStable     string
	}{
		{name: "two hashes", canary: "canary-new", stable: "stable-new", wantCanary: "canary-new", wantStable: "stable-new"},
		{name: "no hashes: the defaults", canary: "", stable: "", wantCanary: "canary-hash", wantStable: "stable-hash"},
		{name: "the same hash twice: it is the stable one's, and the canary node gets the default", canary: "12345", stable: "12345", wantCanary: "canary-hash", wantStable: "12345"},
		{name: "no canary hash", canary: "", stable: "stable-new", wantCanary: "canary-hash", wantStable: "stable-new"},
		{name: "no stable hash", canary: "canary-new", stable: "", wantCanary: "canary-new", wantStable: "stable-hash"},
		{name: "the canary hash is the default of the stable one, and there is no stable hash", canary: "stable-hash", stable: "", wantCanary: "canary-hash", wantStable: "stable-hash"},
		{
			// What the code does. The default of the canary node is given without a look at whether
			// the stable node has it: with this hash for both, both nodes select the same pods, which
			// the default is there to prevent. A hash of a ReplicaSet does not look like this one.
			name: "the same hash twice and it is the default of the canary: both nodes get it", canary: "canary-hash", stable: "canary-hash", wantCanary: "canary-hash", wantStable: "canary-hash",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			canary, stable := virtualNodeHashes(tc.canary, tc.stable)
			assert.Equal(t, tc.wantCanary, canary, "the canary node")
			assert.Equal(t, tc.wantStable, stable, "the stable node")
		})
	}
}

// TestVirtualNodeWithAHash is the table of what a hash does to a virtual
// node: the label of the hash in the pod selector, and nothing else. want is
// the whole node after the call.
func TestVirtualNodeWithAHash(t *testing.T) {
	node := func(metadata, spec string) string {
		return `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualNode
metadata:
  name: the-node
  namespace: the-namespace` + metadata + `
spec:
  listeners:
  - portMapping:
      port: 8080
      protocol: http` + spec
	}
	tests := []struct {
		name    string
		node    string
		hash    string
		want    string
		wantErr string
	}{
		{
			name: "a selector without the label: it is added and the other labels stay",
			node: node("", `
  podSelector:
    matchLabels:
      app: the-app`),
			hash: "abc123",
			want: node("", `
  podSelector:
    matchLabels:
      app: the-app
      rollouts-pod-template-hash: abc123`),
		},
		{
			name: "a selector with another hash: it is replaced",
			node: node("", `
  podSelector:
    matchLabels:
      app: the-app
      rollouts-pod-template-hash: old`),
			hash: "abc123",
			want: node("", `
  podSelector:
    matchLabels:
      app: the-app
      rollouts-pod-template-hash: abc123`),
		},
		{
			name: "a selector with the hash: the node is as it was",
			node: node("", `
  podSelector:
    matchLabels:
      rollouts-pod-template-hash: abc123`),
			hash: "abc123",
			want: node("", `
  podSelector:
    matchLabels:
      rollouts-pod-template-hash: abc123`),
		},
		{
			name: "a selector without matchLabels: they are added",
			node: node("", `
  podSelector: {}`),
			hash: "abc123",
			want: node("", `
  podSelector:
    matchLabels:
      rollouts-pod-template-hash: abc123`),
		},
		{
			name: "no selector: one is added",
			node: node("", ""),
			hash: "abc123",
			want: node("", `
  podSelector:
    matchLabels:
      rollouts-pod-template-hash: abc123`),
		},
		{
			// UpdateHash never asks for this: it gives a node a default where there is no hash.
			name: "no hash: the label is taken out",
			node: node("", `
  podSelector:
    matchLabels:
      app: the-app
      rollouts-pod-template-hash: old`),
			hash: "",
			want: node("", `
  podSelector:
    matchLabels:
      app: the-app`),
		},
		{
			// What the code does. The name of the Rollout is put into a copy of the node's annotations
			// that is thrown away: the node that is written says nowhere which Rollout manages it,
			// whether it had annotations or not.
			name: "the annotations stay as they are: no Rollout is named as the manager",
			node: node(`
  annotations:
    of: someone-else`, `
  podSelector:
    matchLabels:
      app: the-app`),
			hash: "abc123",
			want: node(`
  annotations:
    of: someone-else`, `
  podSelector:
    matchLabels:
      app: the-app
      rollouts-pod-template-hash: abc123`),
		},
		{
			name: "matchLabels that are not an object",
			node: node("", `
  podSelector:
    matchLabels: all`),
			hash:    "abc123",
			wantErr: ".spec.podSelector.matchLabels accessor error: all is of the type string, expected map[string]interface{}",
		},
		{
			name: "a selector that is not an object",
			node: node("", `
  podSelector: all`),
			hash:    "abc123",
			wantErr: ".spec.podSelector.matchLabels accessor error: all is of the type string, expected map[string]interface{}",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vnode := meshObject(t, tc.node)

			got, err := virtualNodeWithHash(vnode, "the-rollout", tc.hash)

			assert.Equal(t, meshObject(t, tc.node).Object, vnode.Object, "the node that was passed in was changed")
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, meshObject(t, tc.want).Object, got.Object)
		})
	}
}
