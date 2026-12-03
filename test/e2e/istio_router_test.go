//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"encoding/json"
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
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/istio"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
)

// These are component tests of the Istio traffic router: the router is built
// here, with the clients of the test and without listers, and its methods are
// called as the Rollout controller calls them. The VirtualServices and
// DestinationRules it reads and writes are real objects in the test's
// namespace. The Rollout it works for is a value of the test; no controller
// reconciles anything here.
//
// What the router decides (which routes, which weights, which subsets) is
// tested with values in rollout/trafficrouting/istio. These tests are about
// what only a cluster shows: the reads, the writes, what the API server makes
// of them, and what happens when an object is not there. What they stand for
// among the unit tests of that package is in test/migration-ledger.yaml.

func newIstioRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.IstioEnabled {
		s.T().SkipNow()
	}
	return s
}

// istioRouterRollout is the Rollout a router is built for. It is not in the
// cluster.
func istioRouterRollout(s *fixtures.Test, name string, routing *rov1.IstioTrafficRouting, managedRoutes ...string) *rov1.Rollout {
	ro := &rov1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace()},
		Spec: rov1.RolloutSpec{Strategy: rov1.RolloutStrategy{Canary: &rov1.CanaryStrategy{
			StableService:  "stable",
			CanaryService:  "canary",
			TrafficRouting: &rov1.RolloutTrafficRouting{Istio: routing},
		}}},
	}
	for _, route := range managedRoutes {
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, rov1.MangedRoutes{Name: route})
	}
	return ro
}

// newIstioRouterWith builds the router for a Rollout as the Rollout controller
// does, with this client and a recorder that keeps the events. It has no
// listers, so every read is a GET. The tests give it a client that records
// the writes sent through it, or one that acts as a user the API server
// refuses.
func newIstioRouterWith(client dynamic.Interface, ro *rov1.Rollout) (*istio.Reconciler, *fixtures.RecordedEvents) {
	events := &fixtures.RecordedEvents{}
	return istio.NewReconciler(ro, client, events, nil, nil, nil), events
}

// istioVirtualService is the manifest of a VirtualService with these HTTP
// routes, given as the YAML of the list's items.
func istioVirtualService(name, httpRoutes string) string {
	return fmt.Sprintf(`
---
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: %s
spec:
  hosts:
  - %s
  http:%s
`, name, name, httpRoutes)
}

const (
	// istioRouteStableCanary is a route without a name that sends everything to stable.
	istioRouteStableCanary = `
  - route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`
	istioRoutePrimary = `
  - name: primary
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`
	istioRouteOfTheUser = `
  - name: of-the-user
    match:
    - uri:
        prefix: /api
    route:
    - destination:
        host: stable
      weight: 100`
	istioRouteByHeader = `
  - name: by-header
    match:
    - headers:
        agent:
          exact: firefox
    route:
    - destination:
        host: canary
      weight: 100`
)

func istioObject(s *fixtures.Test, gvr schema.GroupVersionResource, name string) (*unstructured.Unstructured, error) {
	return s.DynamicClient().Resource(gvr).Namespace(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
}

// istioHTTPRoutes reads a VirtualService and lists its HTTP routes in their
// order, one line each: the name ("(no name)" without one), the destinations
// with their weights, and where there is one the match, the mirror and the
// names of the route's other fields. A destination is its host with
// "/subset" and ":port" where it has them, and "no weight" when the field is
// not there.
func istioHTTPRoutes(s *fixtures.Test, name string) []string {
	s.T().Helper()
	obj, err := istioObject(s, istioutil.GetIstioVirtualServiceGVR(), name)
	require.NoError(s.T(), err)
	list, _, err := unstructured.NestedSlice(obj.Object, "spec", "http")
	require.NoError(s.T(), err)
	destination := func(d map[string]any) string {
		text, _ := d["host"].(string)
		if subset, _ := d["subset"].(string); subset != "" {
			text += "/" + subset
		}
		if number, found, _ := unstructured.NestedFieldNoCopy(d, "port", "number"); found {
			text += fmt.Sprintf(":%v", number)
		}
		return text
	}
	lines := []string{}
	for _, item := range list {
		route := item.(map[string]any)
		line := "(no name)"
		if name, _ := route["name"].(string); name != "" {
			line = name
		}
		var destinations []string
		destinationList, _ := route["route"].([]any)
		for _, d := range destinationList {
			weighted := d.(map[string]any)
			to, _ := weighted["destination"].(map[string]any)
			weight := "no weight"
			if w, found := weighted["weight"]; found {
				weight = fmt.Sprint(w)
			}
			destinations = append(destinations, destination(to)+" "+weight)
		}
		line += ": " + strings.Join(destinations, ", ")
		if match, found := route["match"]; found {
			text, err := json.Marshal(match)
			require.NoError(s.T(), err)
			line += " match " + string(text)
		}
		if mirror, found := route["mirror"].(map[string]any); found {
			percentage, _, _ := unstructured.NestedFieldNoCopy(route, "mirrorPercentage", "value")
			line += fmt.Sprintf(" mirror %s %v%%", destination(mirror), percentage)
		}
		var others []string
		for field := range route {
			if !slices.Contains([]string{"name", "route", "match", "mirror", "mirrorPercentage"}, field) {
				others = append(others, field)
			}
		}
		if len(others) > 0 {
			slices.Sort(others)
			line += " also " + strings.Join(others, ", ")
		}
		lines = append(lines, line)
	}
	return lines
}

// istioVersions is the resourceVersion of each of these VirtualServices: what
// tells whether one was changed. It does not tell whether an update was sent:
// the API server stores nothing for an update that changes nothing.
func istioVersions(s *fixtures.Test, names ...string) []string {
	s.T().Helper()
	var versions []string
	for _, name := range names {
		obj, err := istioObject(s, istioutil.GetIstioVirtualServiceGVR(), name)
		require.NoError(s.T(), err)
		versions = append(versions, name+" "+obj.GetResourceVersion())
	}
	return versions
}

// A weight goes into every VirtualService of the Rollout, one write and one
// event each; when it is there already, nothing is written and nothing is
// recorded. A VirtualService that is not there is an error and a Warning.
func TestIstioRouterSetsWeightsInItsVirtualServices(t *testing.T) {
	s := newIstioRouterTest(t)
	defer s.ReportPanic()
	namedRoutes := func(name string) string {
		return fmt.Sprintf(`
  - name: %s
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: another
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`, name)
	}
	s.ApplyManifests(istioVirtualService("vsvc-a", istioRouteStableCanary) + istioVirtualService("vsvc-b", istioRouteStableCanary) +
		istioVirtualService("vsvc-c", namedRoutes("route-c")) + istioVirtualService("vsvc-d", namedRoutes("route-d")))
	client, writes := s.RecordingDynamicClient()

	both := istioRouterRollout(s, "weights", &rov1.IstioTrafficRouting{VirtualServices: []rov1.IstioVirtualService{{Name: "vsvc-a"}, {Name: "vsvc-b"}}})
	router, events := newIstioRouterWith(client, both)

	require.NoError(t, router.SetWeight(10))
	assert.Equal(t, []string{"(no name): stable 90, canary 10"}, istioHTTPRoutes(s, "vsvc-a"))
	assert.Equal(t, []string{"(no name): stable 90, canary 10"}, istioHTTPRoutes(s, "vsvc-b"))
	assert.Equal(t, []string{"update virtualservices/vsvc-a", "update virtualservices/vsvc-b"}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-a` set to desiredWeight '10'",
		"Normal Updated VirtualService: VirtualService `vsvc-b` set to desiredWeight '10'",
	}, events.Take())

	// The same weight again: nothing is sent.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, writes.Take(), "a VirtualService that had the weight was written")
	assert.Empty(t, events.Take())

	// Each VirtualService gets the weight in the routes that the Rollout names for it, and in no other.
	ownRoutes := istioRouterRollout(s, "weights", &rov1.IstioTrafficRouting{VirtualServices: []rov1.IstioVirtualService{
		{Name: "vsvc-c", Routes: []string{"route-c"}},
		{Name: "vsvc-d", Routes: []string{"route-d"}},
	}})
	router, events = newIstioRouterWith(client, ownRoutes)
	require.NoError(t, router.SetWeight(10))
	assert.Equal(t, []string{"route-c: stable 90, canary 10", "another: stable 100, canary 0"}, istioHTTPRoutes(s, "vsvc-c"))
	assert.Equal(t, []string{"route-d: stable 90, canary 10", "another: stable 100, canary 0"}, istioHTTPRoutes(s, "vsvc-d"))
	assert.Equal(t, []string{"update virtualservices/vsvc-c", "update virtualservices/vsvc-d"}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-c` set to desiredWeight '10'",
		"Normal Updated VirtualService: VirtualService `vsvc-d` set to desiredWeight '10'",
	}, events.Take())

	// A route the VirtualService does not have: the error of the weights comes back from SetWeight as
	// it is, and nothing is sent.
	noSuchRoute := istioRouterRollout(s, "weights", &rov1.IstioTrafficRouting{VirtualService: &rov1.IstioVirtualService{Name: "vsvc-c", Routes: []string{"route-not-found"}}})
	router, events = newIstioRouterWith(client, noSuchRoute)
	assert.EqualError(t, router.SetWeight(20), "HTTP Route 'route-not-found' is not found in the defined Virtual Service.")
	assert.Equal(t, []string{"route-c: stable 90, canary 10", "another: stable 100, canary 0"}, istioHTTPRoutes(s, "vsvc-c"))
	assert.Empty(t, writes.Take())
	assert.Empty(t, events.Take())

	// The second VirtualService of the Rollout is not there. What the code does: the first one has
	// the new weight by the time the second is found to be missing.
	oneMissing := istioRouterRollout(s, "weights", &rov1.IstioTrafficRouting{VirtualServices: []rov1.IstioVirtualService{{Name: "vsvc-a"}, {Name: "vsvc-missing"}}})
	router, events = newIstioRouterWith(client, oneMissing)
	err := router.SetWeight(20)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Equal(t, []string{"(no name): stable 80, canary 20"}, istioHTTPRoutes(s, "vsvc-a"))
	assert.Equal(t, []string{"update virtualservices/vsvc-a"}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-a` set to desiredWeight '20'",
		"Warning VirtualServiceNotFound: VirtualService `vsvc-missing` not found",
	}, events.Take())

	// The only VirtualService of the Rollout is not there: an error for a weight, none for the removal
	// of managed routes, and neither sends anything.
	onlyMissing := istioRouterRollout(s, "weights", &rov1.IstioTrafficRouting{VirtualService: &rov1.IstioVirtualService{Name: "vsvc-missing"}}, "by-header")
	router, events = newIstioRouterWith(client, onlyMissing)
	err = router.SetWeight(30)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take())
	assert.Equal(t, []string{
		"Warning VirtualServiceNotFound: VirtualService `vsvc-missing` not found",
		"Warning VirtualServiceNotFound: VirtualService `vsvc-missing` not found",
	}, events.Take())
}

// The managed routes are taken out of every VirtualService of the Rollout
// that is there; one that is not there does not stop it.
func TestIstioRouterRemovesManagedRoutesFromItsVirtualServices(t *testing.T) {
	s := newIstioRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(istioVirtualService("vsvc-1", istioRouteByHeader+istioRoutePrimary+istioRouteOfTheUser) +
		istioVirtualService("vsvc-3", istioRouteOfTheUser+istioRouteByHeader+istioRoutePrimary))

	ro := istioRouterRollout(s, "removal", &rov1.IstioTrafficRouting{VirtualServices: []rov1.IstioVirtualService{
		{Name: "vsvc-1", Routes: []string{"primary"}},
		{Name: "vsvc-2", Routes: []string{"primary"}},
		{Name: "vsvc-3", Routes: []string{"primary"}},
	}}, "by-header")
	client, writes := s.RecordingDynamicClient()
	router, events := newIstioRouterWith(client, ro)

	require.NoError(t, router.RemoveManagedRoutes())

	assert.Equal(t, []string{
		"primary: stable 100, canary 0",
		`of-the-user: stable 100 match [{"uri":{"prefix":"/api"}}]`,
	}, istioHTTPRoutes(s, "vsvc-1"))
	assert.Equal(t, []string{
		`of-the-user: stable 100 match [{"uri":{"prefix":"/api"}}]`,
		"primary: stable 100, canary 0",
	}, istioHTTPRoutes(s, "vsvc-3"))
	assert.Equal(t, []string{"update virtualservices/vsvc-1", "update virtualservices/vsvc-3"}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-1` removed all managed routes.",
		"Warning VirtualServiceNotFound: VirtualService `vsvc-2` not found",
		"Normal Updated VirtualService: VirtualService `vsvc-3` removed all managed routes.",
	}, events.Take())

	// Again, with nothing left to remove: nothing is sent.
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take(), "a VirtualService without managed routes was written")
	assert.Equal(t, []string{"Warning VirtualServiceNotFound: VirtualService `vsvc-2` not found"}, events.Take())
}

// Header and mirror routes are written into the VirtualService as the API
// server takes them: with the host of the DestinationRule, which the router
// reads for that and does not write, with the port of the route that gets the
// weights, and with the other fields of the other routes left as they were.
func TestIstioRouterWritesHeaderAndMirrorRoutes(t *testing.T) {
	s := newIstioRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(`
---
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: rule
spec:
  host: the-host
  subsets:
  - name: stable-subset
    labels:
      app: component
  - name: canary-subset
    labels:
      app: component
` + istioVirtualService("vsvc-by-subset", `
  - route:
    - destination:
        host: the-host
        subset: stable-subset
      weight: 100
    - destination:
        host: the-host
        subset: canary-subset
      weight: 0`) + istioVirtualService("vsvc-with-more", `
  - name: primary
    retries:
      attempts: 3
      perTryTimeout: 10s
      retryOn: gateway-error,connect-failure,refused-stream
    route:
    - destination:
        host: stable
        port:
          number: 8443
      weight: 100
    - destination:
        host: canary
        port:
          number: 8443
      weight: 0
  - name: secondary
    retries:
      attempts: 3
      perTryTimeout: 10s
      retryOn: gateway-error,connect-failure,refused-stream
    corsPolicy:
      allowOrigins:
      - exact: https://example.com
      allowMethods:
      - POST
      - GET
      allowCredentials: false
      allowHeaders:
      - X-Foo-Bar
      maxAge: 24h
    route:
    - destination:
        host: stable
        port:
          number: 8443
      weight: 100
    - destination:
        host: canary
        port:
          number: 8443
      weight: 0`))
	const (
		firefox     = ` match [{"headers":{"agent":{"exact":"firefox"}}}]`
		getRequests = ` match [{"method":{"exact":"GET"}}]`
	)
	headerStep := &rov1.SetHeaderRoute{Name: "by-header", Match: []rov1.HeaderRoutingMatch{{HeaderName: "agent", HeaderValue: &rov1.StringMatch{Exact: "firefox"}}}}
	mirrorStep := &rov1.SetMirrorRoute{Name: "mirror-1", Match: []rov1.RouteMatch{{Method: &rov1.StringMatch{Exact: "GET"}}}}

	// By subset.
	client, writes := s.RecordingDynamicClient()
	bySubset := istioRouterRollout(s, "routes", &rov1.IstioTrafficRouting{
		VirtualService:  &rov1.IstioVirtualService{Name: "vsvc-by-subset"},
		DestinationRule: &rov1.IstioDestinationRule{Name: "rule", CanarySubsetName: "canary-subset", StableSubsetName: "stable-subset"},
	}, "by-header", "mirror-1")
	router, events := newIstioRouterWith(client, bySubset)

	require.NoError(t, router.SetHeaderRoute(headerStep))
	assert.Equal(t, []string{
		"by-header: the-host/canary-subset 100" + firefox,
		"(no name): the-host/stable-subset 100, the-host/canary-subset 0",
	}, istioHTTPRoutes(s, "vsvc-by-subset"))

	require.NoError(t, router.SetMirrorRoute(mirrorStep))
	assert.Equal(t, []string{
		"by-header: the-host/canary-subset 100" + firefox,
		"mirror-1: the-host/stable-subset 100, the-host/canary-subset no weight" + getRequests + " mirror the-host/canary-subset 100%",
		"(no name): the-host/stable-subset 100, the-host/canary-subset 0",
	}, istioHTTPRoutes(s, "vsvc-by-subset"))
	// One write for each call, to the VirtualService: the DestinationRule is read for its host and
	// not written.
	assert.Equal(t, []string{"update virtualservices/vsvc-by-subset", "update virtualservices/vsvc-by-subset"}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-by-subset` set headerRoute 'by-header'",
		"Normal Updated VirtualService: VirtualService `vsvc-by-subset` set mirrorRoute 'mirror-1'",
	}, events.Take())

	// With ports and with fields the router knows nothing of.
	withMore := istioRouterRollout(s, "routes", &rov1.IstioTrafficRouting{
		VirtualService: &rov1.IstioVirtualService{Name: "vsvc-with-more", Routes: []string{"primary"}},
	}, "by-header", "mirror-1")
	router, events = newIstioRouterWith(client, withMore)
	const (
		primary   = "primary: stable:8443 100, canary:8443 0 also retries"
		secondary = "secondary: stable:8443 100, canary:8443 0 also corsPolicy, retries"
	)
	secondaryBefore := istioHTTPRouteNamed(s, "vsvc-with-more", "secondary")

	require.NoError(t, router.SetHeaderRoute(headerStep))
	assert.Equal(t, []string{
		"by-header: canary:8443 100" + firefox,
		primary,
		secondary,
	}, istioHTTPRoutes(s, "vsvc-with-more"))

	require.NoError(t, router.SetMirrorRoute(mirrorStep))
	assert.Equal(t, []string{
		"by-header: canary:8443 100" + firefox,
		"mirror-1: stable:8443 100, canary:8443 no weight" + getRequests + " mirror canary:8443 100%",
		primary,
		secondary,
	}, istioHTTPRoutes(s, "vsvc-with-more"))

	require.NoError(t, router.SetWeight(25))
	assert.Equal(t, []string{
		"by-header: canary:8443 100" + firefox,
		"mirror-1: stable:8443 75, canary:8443 25" + getRequests + " mirror canary:8443 100%",
		"primary: stable:8443 75, canary:8443 25 also retries",
		secondary,
	}, istioHTTPRoutes(s, "vsvc-with-more"))

	require.NoError(t, router.RemoveManagedRoutes())
	assert.Equal(t, []string{
		"primary: stable:8443 75, canary:8443 25 also retries",
		secondary,
	}, istioHTTPRoutes(s, "vsvc-with-more"))
	assert.Equal(t, secondaryBefore, istioHTTPRouteNamed(s, "vsvc-with-more", "secondary"), "a route the router has nothing to do with is not as it was")
	assert.Equal(t, []string{
		"update virtualservices/vsvc-with-more", "update virtualservices/vsvc-with-more",
		"update virtualservices/vsvc-with-more", "update virtualservices/vsvc-with-more",
	}, writes.Take())
	assert.Equal(t, []string{
		"Normal Updated VirtualService: VirtualService `vsvc-with-more` set headerRoute 'by-header'",
		"Normal Updated VirtualService: VirtualService `vsvc-with-more` set mirrorRoute 'mirror-1'",
		"Normal Updated VirtualService: VirtualService `vsvc-with-more` set to desiredWeight '25'",
		"Normal Updated VirtualService: VirtualService `vsvc-with-more` removed all managed routes.",
	}, events.Take())
}

// istioHTTPRouteNamed is one HTTP route of a VirtualService, whole, as the
// API server returns it.
func istioHTTPRouteNamed(s *fixtures.Test, vsvc, route string) map[string]any {
	s.T().Helper()
	obj, err := istioObject(s, istioutil.GetIstioVirtualServiceGVR(), vsvc)
	require.NoError(s.T(), err)
	list, _, err := unstructured.NestedSlice(obj.Object, "spec", "http")
	require.NoError(s.T(), err)
	for _, item := range list {
		if r := item.(map[string]any); r["name"] == route {
			return r
		}
	}
	require.Fail(s.T(), "no route "+route+" in VirtualService "+vsvc)
	return nil
}

// istioRule describes a DestinationRule: who manages it, and each subset with
// its labels and the names of its other fields.
func istioRule(s *fixtures.Test, name string) string {
	s.T().Helper()
	obj, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), name)
	require.NoError(s.T(), err)
	text := "managed by " + obj.GetAnnotations()[rov1.ManagedByRolloutsKey] + ":"
	if obj.GetAnnotations()[rov1.ManagedByRolloutsKey] == "" {
		text = "managed by nobody:"
	}
	subsets, _, err := unstructured.NestedSlice(obj.Object, "spec", "subsets")
	require.NoError(s.T(), err)
	for _, item := range subsets {
		subset := item.(map[string]any)
		labels, _, _ := unstructured.NestedStringMap(subset, "labels")
		var pairs, others []string
		for k, v := range labels {
			pairs = append(pairs, k+"="+v)
		}
		slices.Sort(pairs)
		for field := range subset {
			if field != "name" && field != "labels" {
				others = append(others, field)
			}
		}
		slices.Sort(others)
		text += fmt.Sprintf(" %v{%s}", subset["name"], strings.Join(pairs, ","))
		if len(others) > 0 {
			text += " also " + strings.Join(others, ",")
		}
	}
	return text
}

// UpdateHash writes the hashes and the name of the Rollout into the
// DestinationRule and leaves the rest of it; with the hashes there already,
// the object in the cluster stays as it is. The controller that watches
// DestinationRules leaves what was written, because the Rollout named there
// exists and names the rule. A DestinationRule that is not there is an error
// and a Warning.
func TestIstioRouterWritesTheHashesIntoItsDestinationRule(t *testing.T) {
	s := newIstioRouterTest(t)
	defer s.ReportPanic()
	// The controller looks up the Rollout that a DestinationRule says it is managed by, and takes the
	// hashes out again when there is none. So there is one for each rule, of an instance no controller
	// serves.
	staticRollout := func(name, rule string) string {
		return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 0
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
  strategy:
    canary:
      trafficRouting:
        istio:
          virtualService:
            name: vsvc
            routes:
            - primary
          destinationRule:
            name: %[2]s
            canarySubsetName: canary
            stableSubsetName: stable
`, name, rule)
	}
	s.ApplyManifestsOfAnotherInstance(staticRollout("by-subset", "rule") + staticRollout("by-subset-plain", "rule-plain"))
	s.ApplyManifests(`
---
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: rule
spec:
  host: ratings.prod.svc.cluster.local
  trafficPolicy:
    loadBalancer:
      simple: LEAST_CONN
  subsets:
  - name: stable
    labels:
      version: v3
    trafficPolicy:
      loadBalancer:
        simple: ROUND_ROBIN
  - name: canary
    trafficPolicy:
      loadBalancer:
        simple: ROUND_ROBIN
---
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: rule-plain
spec:
  host: ratings.prod.svc.cluster.local
  subsets:
  - name: stable
    labels:
      version: v3
  - name: canary
`)
	// A Rollout that routes by subset has no Services of its own.
	bySubset := func(name, rule string) *rov1.Rollout {
		ro := istioRouterRollout(s, name, &rov1.IstioTrafficRouting{
			VirtualService:  &rov1.IstioVirtualService{Name: "vsvc", Routes: []string{"primary"}},
			DestinationRule: &rov1.IstioDestinationRule{Name: rule, CanarySubsetName: "canary", StableSubsetName: "stable"},
		})
		ro.Spec.Strategy.Canary.StableService, ro.Spec.Strategy.Canary.CanaryService = "", ""
		return ro
	}
	version := func(rule string) string {
		obj, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), rule)
		require.NoError(t, err)
		return obj.GetResourceVersion()
	}

	// A rule with fields the router knows nothing of.
	client, writes := s.RecordingDynamicClient()
	router, events := newIstioRouterWith(client, bySubset("by-subset", "rule"))
	before, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), "rule")
	require.NoError(t, err)
	assert.Equal(t, "managed by nobody: stable{version=v3} also trafficPolicy canary{} also trafficPolicy", istioRule(s, "rule"))

	require.NoError(t, router.UpdateHash("abc123", "def456"))

	const written = "managed by by-subset: stable{rollouts-pod-template-hash=def456,version=v3} also trafficPolicy canary{rollouts-pod-template-hash=abc123} also trafficPolicy"
	assert.Equal(t, written, istioRule(s, "rule"))
	assert.Equal(t, []string{"update destinationrules/rule"}, writes.Take())
	assert.Equal(t, []string{"Normal UpdatedDestinationRule: DestinationRule rule subset updated (canary: abc123, stable: def456)"}, events.Take())
	after, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), "rule")
	require.NoError(t, err)
	specBefore, _, _ := unstructured.NestedMap(before.Object, "spec")
	specAfter, _, _ := unstructured.NestedMap(after.Object, "spec")
	for _, spec := range []map[string]any{specBefore, specAfter} {
		for _, subset := range spec["subsets"].([]any) {
			delete(subset.(map[string]any), "labels")
		}
	}
	assert.Equal(t, specBefore, specAfter, "something other than the labels of the subsets is not as it was")

	// The controller has seen the change by now if it is going to; what was written stays.
	s.Given().When().WaitForUnchanged("the DestinationRule", 3*time.Second, func(*fixtures.When) string { return istioRule(s, "rule") })
	assert.Equal(t, written, istioRule(s, "rule"))

	// The same hashes again: the object stays as it is. That is the API server's doing: the router
	// sends a rule whose subsets have fields of their own again on every call, and records the event
	// again (the table of the DestinationRule a Rollout wants, in rollout/trafficrouting/istio, pins
	// that). So what is sent and recorded is not looked at here.
	unchanged := version("rule")
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	assert.Equal(t, unchanged, version("rule"), "a DestinationRule that had the hashes was changed")
	writes.Take()

	// A rule whose subsets have a name and labels and nothing else: the second call sends nothing.
	router, events = newIstioRouterWith(client, bySubset("by-subset-plain", "rule-plain"))
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	assert.Equal(t, "managed by by-subset-plain: stable{rollouts-pod-template-hash=def456,version=v3} canary{rollouts-pod-template-hash=abc123}", istioRule(s, "rule-plain"))
	assert.Equal(t, []string{"update destinationrules/rule-plain"}, writes.Take())
	assert.Equal(t, []string{"Normal UpdatedDestinationRule: DestinationRule rule-plain subset updated (canary: abc123, stable: def456)"}, events.Take())
	require.NoError(t, router.UpdateHash("abc123", "def456"))
	assert.Empty(t, writes.Take(), "a DestinationRule that had the hashes was written")
	assert.Empty(t, events.Take(), "an event for a call that wrote nothing")

	// A DestinationRule that is not there.
	router, events = newIstioRouterWith(client, bySubset("by-subset", "rule-missing"))
	err = router.UpdateHash("abc123", "def456")
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, writes.Take())
	assert.Equal(t, []string{"Warning DestinationRuleNotFound: DestinationRule `rule-missing` not found"}, events.Take())
}

// What the API server refuses, the router returns: a read or a write that
// fails for another reason than "not found" ends the call with that error,
// under the name of the step that failed, and nothing is recorded as done.
// The refusals are real: the router's client acts as a user that may only
// read, and then as one that may do nothing.
func TestIstioRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newIstioRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(istioVirtualService("vsvc", istioRouteByHeader+istioRoutePrimary) + `
---
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: rule
spec:
  host: the-host
  subsets:
  - name: stable
    labels:
      app: component
  - name: canary
    labels:
      app: component
`)
	const reader, nobody = "istio-router-reader", "istio-router-nobody"
	s.AllowUser(reader, rbacv1.PolicyRule{
		APIGroups: []string{"networking.istio.io"},
		Resources: []string{"virtualservices", "destinationrules"},
		Verbs:     []string{"get"},
	})
	mayRead := s.DynamicClientAs(reader)
	require.Eventually(t, func() bool {
		_, err := mayRead.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(s.Namespace()).Get(context.Background(), "vsvc", metav1.GetOptions{})
		return err == nil
	}, 30*time.Second, 250*time.Millisecond, "the reader was not allowed to read")

	// Whether Istio is installed, the controller asks with a LIST of VirtualServices
	// (istioutil.DoesIstioExist): with a client that may list them, it is.
	assert.True(t, istioutil.DoesIstioExist(s.DynamicClient(), s.Namespace()), "Istio is not installed for a client that may list VirtualServices")
	// What the code does. Any error of that LIST counts as "Istio is not installed", a refusal too:
	// for a client that may get VirtualServices and may not list them, there is no Istio.
	assert.False(t, istioutil.DoesIstioExist(mayRead, s.Namespace()), "Istio is installed for a client that may not list VirtualServices")

	byHost := istioRouterRollout(s, "refused", &rov1.IstioTrafficRouting{VirtualService: &rov1.IstioVirtualService{Name: "vsvc", Routes: []string{"primary"}}}, "by-header", "mirror-1")
	bySubset := istioRouterRollout(s, "refused", &rov1.IstioTrafficRouting{
		VirtualService:  &rov1.IstioVirtualService{Name: "vsvc", Routes: []string{"primary"}},
		DestinationRule: &rov1.IstioDestinationRule{Name: "rule", CanarySubsetName: "canary", StableSubsetName: "stable"},
	})
	bySubset.Spec.Strategy.Canary.StableService, bySubset.Spec.Strategy.Canary.CanaryService = "", ""
	headerStep := &rov1.SetHeaderRoute{Name: "by-header", Match: []rov1.HeaderRoutingMatch{{HeaderName: "agent", HeaderValue: &rov1.StringMatch{Exact: "chrome"}}}}
	mirrorStep := &rov1.SetMirrorRoute{Name: "mirror-1", Match: []rov1.RouteMatch{{Method: &rov1.StringMatch{Exact: "GET"}}}}
	routesBefore := istioHTTPRoutes(s, "vsvc")
	written := istioVersions(s, "vsvc")
	ruleBefore := istioRule(s, "rule")

	// refused checks one call: it failed, the API server's refusal is in the error, and the error
	// begins with the name the router gives the step ("" for an error that is passed on as it is).
	refused := func(what string, err error, begins string) {
		t.Helper()
		if !assert.Error(t, err, what) {
			return
		}
		assert.True(t, k8serrors.IsForbidden(err), "%s: not the refusal of the API server: %v", what, err)
		if begins == "" {
			assert.True(t, strings.HasPrefix(err.Error(), "virtualservices.networking.istio.io ") || strings.HasPrefix(err.Error(), "destinationrules.networking.istio.io "), "%s: %v", what, err)
		} else {
			assert.True(t, strings.HasPrefix(err.Error(), begins), "%s: %v", what, err)
		}
	}

	// Reads go through, writes are refused.
	router, events := newIstioRouterWith(mayRead, byHost)
	refused("a weight, the update", router.SetWeight(10), "")
	refused("a header route, the update", router.SetHeaderRoute(headerStep), "[SetHeaderRoute] failed to update routes: ")
	refused("a mirror route, the update", router.SetMirrorRoute(mirrorStep), "[SetMirrorRoute] failed to update virtual service ")
	refused("the removal of managed routes, the update", router.RemoveManagedRoutes(), "[RemoveManagedRoutes] failed to update kubernetes virtual service: ")
	assert.Empty(t, events.Take(), "something was recorded as done")
	router, events = newIstioRouterWith(mayRead, bySubset)
	refused("the hashes, the update", router.UpdateHash("abc123", "def456"), "")
	assert.Empty(t, events.Take(), "something was recorded as done")

	// Reads are refused. That is not "not found": no Warning says the object is missing, and the
	// removal of managed routes does not pass over it.
	mayNothing := s.DynamicClientAs(nobody)
	assert.False(t, istioutil.DoesIstioExist(mayNothing, s.Namespace()), "Istio is installed for a client that may do nothing")
	router, events = newIstioRouterWith(mayNothing, byHost)
	refused("a weight, the read", router.SetWeight(10), "")
	refused("a header route, the read", router.SetHeaderRoute(headerStep), "[SetHeaderRoute] failed to get istio virtual service: ")
	refused("a mirror route, the read", router.SetMirrorRoute(mirrorStep), "[SetMirrorRoute] failed to get virtual service: ")
	refused("the removal of managed routes, the read", router.RemoveManagedRoutes(), "[RemoveManagedRoutes] failed to get virtual service: ")
	assert.Empty(t, events.Take())
	router, events = newIstioRouterWith(mayNothing, bySubset)
	refused("the hashes, the read", router.UpdateHash("abc123", "def456"), "")
	assert.Empty(t, events.Take())

	assert.Equal(t, written, istioVersions(s, "vsvc"), "the VirtualService was changed")
	assert.Equal(t, routesBefore, istioHTTPRoutes(s, "vsvc"))
	assert.Equal(t, ruleBefore, istioRule(s, "rule"))
}
