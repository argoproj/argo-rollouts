//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/appmesh"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	appmeshutil "github.com/argoproj/argo-rollouts/utils/appmesh"
)

// These are component tests of the App Mesh traffic router: the router is
// built here, with the dynamic client of the test, and its methods are called
// as the Rollout controller calls them. The virtual services, virtual routers
// and virtual nodes it reads and writes are real objects in the test's
// namespace, of kinds that have no schema in the e2e cluster and that nothing
// there acts on. The Rollout it works for is a value of the test; no
// controller reconciles anything here.
//
// What the router decides (which routes, which weights, which hash for which
// node) is tested with values in rollout/trafficrouting/appmesh. These tests
// are about what only a cluster shows: the reads, the writes, their order,
// objects that are not there, and what happens when the API server refuses.
// What they stand for among the unit tests of that package is in
// test/migration-ledger.yaml.

func newAppMeshRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.AppMeshEnabled {
		s.T().SkipNow()
	}
	return s
}

// appMeshRouterRollout is the Rollout a router is built for: it names a
// virtual service, the routes of its router that are the Rollout's (none for
// all of them), and its two virtual nodes. It is not in the cluster.
func appMeshRouterRollout(s *fixtures.Test, virtualService string, routes []string, canaryNode, stableNode string) *rov1.Rollout {
	return &rov1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "mesh-rollout", Namespace: s.Namespace()},
		Spec: rov1.RolloutSpec{Strategy: rov1.RolloutStrategy{Canary: &rov1.CanaryStrategy{
			TrafficRouting: &rov1.RolloutTrafficRouting{AppMesh: &rov1.AppMeshTrafficRouting{
				VirtualService: &rov1.AppMeshVirtualService{Name: virtualService, Routes: routes},
				VirtualNodeGroup: &rov1.AppMeshVirtualNodeGroup{
					CanaryVirtualNodeRef: &rov1.AppMeshVirtualNodeReference{Name: canaryNode},
					StableVirtualNodeRef: &rov1.AppMeshVirtualNodeReference{Name: stableNode},
				},
			}},
		}}},
	}
}

// newAppMeshRouter builds the router for a Rollout as the Rollout controller
// does, with the given client and a recorder that keeps the events.
func newAppMeshRouter(client dynamic.Interface, ro *rov1.Rollout) (*appmesh.Reconciler, *fixtures.RecordedEvents) {
	events := &fixtures.RecordedEvents{}
	return appmesh.NewReconciler(appmesh.ReconcilerConfig{Rollout: ro, Client: client, Recorder: events}), events
}

const (
	// appMeshObjects is a virtual service "service" whose router "router" has an http and a grpc route
	// that send everything to the node "stable", and the two nodes.
	appMeshObjects = `
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: service
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: router
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: router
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
            name: canary
          weight: 0
        - virtualNodeRef:
            name: stable
          weight: 100
  - name: secondary
    grpcRoute:
      match:
        serviceName: a-service
      action:
        weightedTargets:
        - virtualNodeRef:
            name: canary
          weight: 0
        - virtualNodeRef:
            name: stable
          weight: 100
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualNode
metadata:
  name: canary
spec:
  podSelector:
    matchLabels:
      app: component
  serviceDiscovery:
    dns:
      hostname: canary.local
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualNode
metadata:
  name: stable
spec:
  podSelector:
    matchLabels:
      app: component
  serviceDiscovery:
    dns:
      hostname: stable.local
`
	appMeshHashLabel = "rollouts-pod-template-hash"
)

func appMeshObject(s *fixtures.Test, gvr schema.GroupVersionResource, name string) *unstructured.Unstructured {
	s.T().Helper()
	obj, err := s.DynamicClient().Resource(gvr).Namespace(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	return obj
}

// appMeshRoutes reads a virtual router and lists its routes in their order,
// one line each: the name, the type, and the targets with their weights in
// their order.
//
//	"primary httpRoute: canary 55, stable 45"
func appMeshRoutes(s *fixtures.Test, name string) []string {
	s.T().Helper()
	router := appMeshObject(s, appmeshutil.GetAppMeshVirtualRouterGVR(), name)
	list, _, err := unstructured.NestedSlice(router.Object, "spec", "routes")
	require.NoError(s.T(), err)
	lines := []string{}
	for _, item := range list {
		route := item.(map[string]any)
		rule, routeType, err := appmesh.GetRouteRule(route)
		require.NoError(s.T(), err)
		targets, _, err := unstructured.NestedSlice(rule, "action", "weightedTargets")
		require.NoError(s.T(), err)
		var described []string
		for _, target := range targets {
			node, _, _ := unstructured.NestedString(target.(map[string]any), "virtualNodeRef", "name")
			described = append(described, fmt.Sprintf("%s %v", node, target.(map[string]any)["weight"]))
		}
		lines = append(lines, fmt.Sprintf("%v %s: %s", route["name"], routeType, strings.Join(described, ", ")))
	}
	return lines
}

// appMeshNode reads a virtual node and describes it: the Rollout its
// annotations say it is managed by, and the labels its pods are selected by.
//
//	"managed by nobody: app=component,rollouts-pod-template-hash=abc123"
func appMeshNode(s *fixtures.Test, name string) string {
	s.T().Helper()
	node := appMeshObject(s, appmeshutil.GetAppMeshVirtualNodeGVR(), name)
	labels, _, err := unstructured.NestedStringMap(node.Object, "spec", "podSelector", "matchLabels")
	require.NoError(s.T(), err)
	var pairs []string
	for k, v := range labels {
		pairs = append(pairs, k+"="+v)
	}
	slices.Sort(pairs)
	manager := node.GetAnnotations()[rov1.ManagedByRolloutsKey]
	if manager == "" {
		manager = "nobody"
	}
	return "managed by " + manager + ": " + strings.Join(pairs, ",")
}

// A weight goes into the routes of the virtual router that the Rollout's
// virtual service names: into all of them, or into the ones the Rollout
// names, with one update of the router, and with none when it has the weight.
// A virtual service or a router that is not there is an error and a Warning,
// and a virtual service without a router is an error.
func TestAppMeshRouterSetsWeightsInItsVirtualRouter(t *testing.T) {
	s := newAppMeshRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(appMeshObjects + `
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: service-of-a-node
spec:
  provider:
    virtualNode:
      virtualNodeRef:
        name: stable
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: service-of-no-router
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: router-that-is-not-there
`)
	client, writes := s.RecordingDynamicClient()

	router, events := newAppMeshRouter(client, appMeshRouterRollout(s, "service", nil, "canary", "stable"))
	require.NoError(t, router.SetWeight(55))
	assert.Equal(t, []string{"primary httpRoute: canary 55, stable 45", "secondary grpcRoute: canary 55, stable 45"}, appMeshRoutes(s, "router"))
	assert.Equal(t, []string{"update virtualrouters/router"}, writes.Take())
	assert.Empty(t, events.Take())

	// The same weight again: nothing is sent.
	require.NoError(t, router.SetWeight(55))
	assert.Empty(t, writes.Take(), "a virtual router that had the weight was written")

	// A Rollout that names one route.
	router, events = newAppMeshRouter(client, appMeshRouterRollout(s, "service", []string{"primary"}, "canary", "stable"))
	require.NoError(t, router.SetWeight(20))
	assert.Equal(t, []string{"primary httpRoute: canary 20, stable 80", "secondary grpcRoute: canary 55, stable 45"}, appMeshRoutes(s, "router"))
	assert.Equal(t, []string{"update virtualrouters/router"}, writes.Take())
	assert.Empty(t, events.Take())

	// What is not there.
	for _, tc := range []struct {
		virtualService string
		wantErr        string
		wantEvents     []string
	}{
		{"service-that-is-not-there", "Virtual-service is missing", []string{"Warning VirtualServiceNotFound: VirtualService `service-that-is-not-there` not found in namespace `" + s.Namespace() + "`"}},
		{"service-of-a-node", "Virtual-service is not associated with virtual-router", []string{}},
		{"service-of-no-router", "Virtual-router is missing", []string{"Warning VirtualRouterNotFound: VirtualRouter for `service-of-no-router` not found in namespace `" + s.Namespace() + "`"}},
	} {
		router, events = newAppMeshRouter(client, appMeshRouterRollout(s, tc.virtualService, nil, "canary", "stable"))
		assert.EqualError(t, router.SetWeight(70), tc.wantErr, tc.virtualService)
		assert.Equal(t, tc.wantEvents, events.Take(), tc.virtualService)
		assert.Empty(t, writes.Take(), tc.virtualService)
	}
	assert.Equal(t, []string{"primary httpRoute: canary 20, stable 80", "secondary grpcRoute: canary 55, stable 45"}, appMeshRoutes(s, "router"))
}

// UpdateHash writes the hash of the stable ReplicaSet into the pod selector
// of the stable node and then the one of the canary into the canary node,
// next to the labels that are there. A node that is not there is an error
// and a Warning, and ends the call: the stable node before anything is
// written, the canary node after the stable one has its hash.
func TestAppMeshRouterWritesTheHashesIntoItsVirtualNodes(t *testing.T) {
	s := newAppMeshRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(appMeshObjects + `
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualNode
metadata:
  name: without-labels
  annotations:
    of: someone-else
spec:
  podSelector: {}
`)
	nodeGVR := appmeshutil.GetAppMeshVirtualNodeGVR()
	client, writes := s.RecordingDynamicClient()
	stableThenCanary := []string{"update virtualnodes/stable", "update virtualnodes/canary"}

	router, events := newAppMeshRouter(client, appMeshRouterRollout(s, "service", nil, "canary", "stable"))
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	// What the code does: the node does not say which Rollout manages it.
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=abc123", appMeshNode(s, "canary"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=def456", appMeshNode(s, "stable"))
	assert.Equal(t, stableThenCanary, writes.Take())
	assert.Empty(t, events.Take())
	// Nothing but the selector differs from what was applied.
	canary := appMeshObject(s, nodeGVR, "canary")
	hostname, _, _ := unstructured.NestedString(canary.Object, "spec", "serviceDiscovery", "dns", "hostname")
	assert.Equal(t, "canary.local", hostname)

	// What the code does: the hashes the nodes have are two updates again. The Rollout controller
	// calls UpdateHash on every reconcile.
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	assert.Equal(t, stableThenCanary, writes.Take())

	// No hashes, as for a Rollout that has no ReplicaSets yet: the defaults.
	require.NoError(t, router.UpdateHash("", ""))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=canary-hash", appMeshNode(s, "canary"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=stable-hash", appMeshNode(s, "stable"))
	assert.Equal(t, stableThenCanary, writes.Take())

	// A canary node whose selector has no labels gets them; its annotations stay.
	router, _ = newAppMeshRouter(client, appMeshRouterRollout(s, "service", nil, "without-labels", "stable"))
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	assert.Equal(t, "managed by nobody: "+appMeshHashLabel+"=abc123", appMeshNode(s, "without-labels"))
	assert.Equal(t, "someone-else", appMeshObject(s, nodeGVR, "without-labels").GetAnnotations()["of"])
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=def456", appMeshNode(s, "stable"))
	assert.Equal(t, []string{"update virtualnodes/stable", "update virtualnodes/without-labels"}, writes.Take())

	// The stable node is not there: nothing is written, the canary node neither.
	router, events = newAppMeshRouter(client, appMeshRouterRollout(s, "service", nil, "canary", "node-that-is-not-there"))
	assert.EqualError(t, router.UpdateHash("new-canary", "new-stable"), "Virtual-node is missing")
	assert.Equal(t, []string{"Warning VirtualNodeNotFound: VirtualNode `node-that-is-not-there` not found in namespace `" + s.Namespace() + "`"}, events.Take())
	assert.Empty(t, writes.Take(), "something was written though the stable node is missing")

	// The canary node is not there: the stable node has its new hash by then.
	router, events = newAppMeshRouter(client, appMeshRouterRollout(s, "service", nil, "node-that-is-not-there", "stable"))
	assert.EqualError(t, router.UpdateHash("new-canary", "new-stable"), "Virtual-node is missing")
	assert.Equal(t, []string{"Warning VirtualNodeNotFound: VirtualNode `node-that-is-not-there` not found in namespace `" + s.Namespace() + "`"}, events.Take())
	assert.Equal(t, []string{"update virtualnodes/stable"}, writes.Take())
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=new-stable", appMeshNode(s, "stable"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=canary-hash", appMeshNode(s, "canary"))
}

// What the API server refuses, the router returns, and it stops there: no
// write is tried after one that was refused. A read that is refused is not
// taken for "not there": no Warning says so. The refusals are real: the
// router's client acts as users with fewer and fewer rights.
func TestAppMeshRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newAppMeshRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(appMeshObjects)
	ro := appMeshRouterRollout(s, "service", nil, "canary", "stable")
	owner, _ := newAppMeshRouter(s.DynamicClient(), ro)
	require.NoError(t, owner.UpdateHash("abc123", "def456"))

	// reader reads everything and writes nothing; stableWriter may also update the node "stable";
	// serviceReader reads virtual services only; nobody may do nothing.
	const reader, stableWriter, serviceReader, nobody = "appmesh-router-reader", "appmesh-router-stable-writer", "appmesh-router-service-reader", "appmesh-router-nobody"
	readAll := rbacv1.PolicyRule{APIGroups: []string{"appmesh.k8s.aws"}, Resources: []string{"virtualservices", "virtualrouters", "virtualnodes"}, Verbs: []string{"get"}}
	s.AllowUser(reader, readAll)
	s.AllowUser(stableWriter, readAll, rbacv1.PolicyRule{APIGroups: []string{"appmesh.k8s.aws"}, Resources: []string{"virtualnodes"}, ResourceNames: []string{"stable"}, Verbs: []string{"update"}})
	s.AllowUser(serviceReader, rbacv1.PolicyRule{APIGroups: []string{"appmesh.k8s.aws"}, Resources: []string{"virtualservices"}, Verbs: []string{"get"}})
	clients, writes := map[string]dynamic.Interface{}, map[string]*fixtures.RecordedWrites{}
	for _, user := range []string{reader, stableWriter, serviceReader, nobody} {
		clients[user], writes[user] = s.RecordingDynamicClientAs(user)
	}
	for _, user := range []string{reader, stableWriter, serviceReader} {
		require.Eventually(t, func() bool {
			_, err := clients[user].Resource(appmeshutil.GetAppMeshVirtualServiceGVR()).Namespace(s.Namespace()).Get(context.Background(), "service", metav1.GetOptions{})
			return err == nil
		}, 30*time.Second, 250*time.Millisecond, "%s was not allowed to read", user)
	}
	// refused checks one call: it failed with the refusal of the API server for this verb on this object.
	refused := func(what string, err error, verb, resource, name string) {
		t.Helper()
		if !assert.Error(t, err, what) {
			return
		}
		assert.True(t, k8serrors.IsForbidden(err), "%s: not the refusal of the API server: %v", what, err)
		assert.Contains(t, err.Error(), fmt.Sprintf(`%s.appmesh.k8s.aws %q is forbidden`, resource, name), what)
		assert.Contains(t, err.Error(), fmt.Sprintf(`cannot %s resource %q`, verb, resource), what)
	}
	routesBefore := appMeshRoutes(s, "router")

	// The reads go through and the update of the router is refused.
	router, events := newAppMeshRouter(clients[reader], ro)
	refused("a weight, the update", router.SetWeight(30), "update", "virtualrouters", "router")
	assert.Equal(t, []string{"update virtualrouters/router -> 403"}, writes[reader].Take())
	// The weight the router has needs no update, so a user that may only read can set it.
	require.NoError(t, router.SetWeight(0))
	assert.Empty(t, writes[reader].Take())
	// The update of the stable node is refused. The canary node is not tried after that.
	refused("the hashes, the update of the stable node", router.UpdateHash("new-canary", "new-stable"), "update", "virtualnodes", "stable")
	assert.Equal(t, []string{"update virtualnodes/stable -> 403"}, writes[reader].Take())
	// What the code does: the hashes the nodes have are an update too, so a user that may only read
	// cannot set even those.
	refused("the hashes the nodes have", router.UpdateHash("abc123", "def456"), "update", "virtualnodes", "stable")
	assert.Equal(t, []string{"update virtualnodes/stable -> 403"}, writes[reader].Take())
	assert.Empty(t, events.Take())

	// The update of the stable node goes through and the one of the canary node is refused.
	router, events = newAppMeshRouter(clients[stableWriter], ro)
	refused("the hashes, the update of the canary node", router.UpdateHash("new-canary", "new-stable"), "update", "virtualnodes", "canary")
	assert.Equal(t, []string{"update virtualnodes/stable", "update virtualnodes/canary -> 403"}, writes[stableWriter].Take())
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=new-stable", appMeshNode(s, "stable"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=abc123", appMeshNode(s, "canary"))
	assert.Empty(t, events.Take())

	// The read of the router is refused, which is not "the router is missing".
	router, events = newAppMeshRouter(clients[serviceReader], ro)
	refused("a weight, the read of the router", router.SetWeight(30), "get", "virtualrouters", "router")
	assert.Empty(t, writes[serviceReader].Take())
	assert.Empty(t, events.Take())

	// Every read is refused, which is not "the virtual service is missing" or "the node is missing".
	router, events = newAppMeshRouter(clients[nobody], ro)
	refused("a weight, the read of the virtual service", router.SetWeight(30), "get", "virtualservices", "service")
	refused("the hashes, the read of the stable node", router.UpdateHash("newer-canary", "newer-stable"), "get", "virtualnodes", "stable")
	assert.Empty(t, writes[nobody].Take())
	assert.Empty(t, events.Take())

	assert.Equal(t, routesBefore, appMeshRoutes(s, "router"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=new-stable", appMeshNode(s, "stable"))
	assert.Equal(t, "managed by nobody: app=component,"+appMeshHashLabel+"=abc123", appMeshNode(s, "canary"))
}
