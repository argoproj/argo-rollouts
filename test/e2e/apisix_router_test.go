//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/utils/ptr"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/apisix"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	a6util "github.com/argoproj/argo-rollouts/utils/apisix"
)

// These are component tests of the APISIX traffic router: the router is
// built here, with the dynamic client of the test, and its methods are
// called as the Rollout controller calls them. The ApisixRoutes it reads and
// writes are real objects in the test's namespace, checked by the API server
// against the CRD of APISIX. The Rollout it works for exists, because a
// header route is owned by its Rollout and an object whose owner is not
// there is collected; it is of an instance no controller serves, so nothing
// reconciles it.
//
// What the router makes of the rules of a route is tested with values in
// rollout/trafficrouting/apisix, and the weights of a Rollout that goes
// through its steps in TestAPISIXCanaryStep. These tests are about what
// only a cluster shows of the router itself: the reads and writes, the
// header route as the API server stores it, whose route is removed and
// whose is left, and what happens when the API server refuses. What they
// stand for among the unit tests of that package is in
// test/migration-ledger.yaml.

func newApisixRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.ApisixEnabled {
		s.T().SkipNow()
	}
	return s
}

// a6RouterRollout creates the Rollout "a6-rollout", of an instance no
// controller serves, and returns it as the API server has it. Its Services
// are "stable" and "canary".
func a6RouterRollout(s *fixtures.Test) *rov1.Rollout {
	s.T().Helper()
	s.ApplyManifestsOfAnotherInstance(`
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: a6-rollout
spec:
  replicas: 0
  selector:
    matchLabels:
      app: a6-rollout
  template:
    metadata:
      labels:
        app: a6-rollout
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
  strategy:
    canary:
      stableService: stable
      canaryService: canary
      trafficRouting:
        apisix:
          route:
            name: base
`)
	ro, err := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace()).Get(context.Background(), "a6-rollout", metav1.GetOptions{})
	require.NoError(s.T(), err)
	return ro
}

// a6RouterWith is the Rollout with another routing: the route it names, the
// rules of that route that are its own (nil for the rule named like the
// route), and the routes it may make and remove. What a router is built for
// is a value; the Rollout in the cluster stays as it is.
func a6RouterWith(ro *rov1.Rollout, route string, rules []string, managedRoutes ...string) *rov1.Rollout {
	ro = ro.DeepCopy()
	routing := ro.Spec.Strategy.Canary.TrafficRouting
	routing.Apisix.Route = &rov1.ApisixRoute{Name: route, Rules: rules}
	routing.ManagedRoutes = nil
	for _, name := range managedRoutes {
		routing.ManagedRoutes = append(routing.ManagedRoutes, rov1.MangedRoutes{Name: name})
	}
	return ro
}

// newA6Router builds the router for a Rollout as the Rollout controller
// does, with the given client and a recorder that keeps the events.
func newA6Router(s *fixtures.Test, client dynamic.Interface, ro *rov1.Rollout) (*apisix.Reconciler, *fixtures.RecordedEvents) {
	events := &fixtures.RecordedEvents{}
	return apisix.NewReconciler(&apisix.ReconcilerConfig{Rollout: ro, Client: a6util.NewDynamicClient(client, s.Namespace()), Recorder: events}), events
}

// a6RouterBaseRoute is the route "base" with a rule "base" and a rule
// "other" that send everything to the stable Service.
const a6RouterBaseRoute = `
---
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: base
spec:
  http:
  - name: base
    match:
      paths:
      - /*
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 100
    - serviceName: canary
      servicePort: 80
      weight: 0
  - name: other
    match:
      paths:
      - /other/*
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 100
    - serviceName: canary
      servicePort: 80
      weight: 0
`

func a6RouterRoute(s *fixtures.Test, name string) (*unstructured.Unstructured, error) {
	return a6util.NewDynamicClient(s.DynamicClient(), s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
}

// a6RouterRules reads an ApisixRoute and lists its rules in their order, one
// line each: the name, the priority where there is one, the backends with
// their weights in their order, and the expressions of the match where there
// are any.
//
//	"base: stable 70, canary 30"
//	"base priority 1: canary 100 when Header trace Equal debug"
func a6RouterRules(s *fixtures.Test, name string) []string {
	s.T().Helper()
	route, err := a6RouterRoute(s, name)
	require.NoError(s.T(), err)
	list, _, err := unstructured.NestedSlice(route.Object, "spec", "http")
	require.NoError(s.T(), err)
	lines := []string{}
	for _, item := range list {
		rule := item.(map[string]any)
		line := fmt.Sprint(rule["name"])
		if priority, found := rule["priority"]; found {
			line += fmt.Sprintf(" priority %v", priority)
		}
		var backends []string
		backendList, _ := rule["backends"].([]any)
		for _, b := range backendList {
			backend := b.(map[string]any)
			weight := "no weight"
			if w, found := backend["weight"]; found {
				weight = fmt.Sprint(w)
			}
			backends = append(backends, fmt.Sprintf("%v %s", backend["serviceName"], weight))
		}
		line += ": " + strings.Join(backends, ", ")
		if exprList, found, _ := unstructured.NestedSlice(rule, "match", "exprs"); found {
			var exprs []string
			for _, e := range exprList {
				expr := e.(map[string]any)
				scope, _, _ := unstructured.NestedString(expr, "subject", "scope")
				subject, _, _ := unstructured.NestedString(expr, "subject", "name")
				exprs = append(exprs, fmt.Sprintf("%s %s %v %v", scope, subject, expr["op"], expr["value"]))
			}
			line += " when " + strings.Join(exprs, " and ")
		}
		lines = append(lines, line)
	}
	return lines
}

func a6RouterGone(s *fixtures.Test, name string) bool {
	_, err := a6RouterRoute(s, name)
	return k8serrors.IsNotFound(err)
}

// A weight goes into the backends of the Rollout's rules of its route: the
// rule with the name of the route when the Rollout names none, the rules it
// names otherwise. A route that is not there, or has no backend for one of
// the Services, is an error and nothing is sent.
func TestApisixRouterSetsWeightsInItsRoute(t *testing.T) {
	s := newApisixRouterTest(t)
	defer s.ReportPanic()
	ro := a6RouterRollout(s)
	s.ApplyManifests(a6RouterBaseRoute + `
---
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: of-another-rollout
spec:
  http:
  - name: of-another-rollout
    match:
      paths:
      - /*
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 100
    - serviceName: canary-of-another
      servicePort: 80
      weight: 0
`)
	client, writes := s.RecordingDynamicClient()

	router, events := newA6Router(s, client, a6RouterWith(ro, "base", nil))
	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, []string{"base: stable 70, canary 30", "other: stable 100, canary 0"}, a6RouterRules(s, "base"))
	assert.Equal(t, []string{"update apisixroutes/base"}, writes.Take())
	assert.Empty(t, events.Take())

	// What the code does: the weight the route has is an update again. The Rollout controller sets
	// the weight on every reconcile.
	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, []string{"update apisixroutes/base"}, writes.Take())

	router, events = newA6Router(s, client, a6RouterWith(ro, "base", []string{"other"}))
	require.NoError(t, router.SetWeight(10))
	assert.Equal(t, []string{"base: stable 70, canary 30", "other: stable 90, canary 10"}, a6RouterRules(s, "base"))
	assert.Equal(t, []string{"update apisixroutes/base"}, writes.Take())
	assert.Empty(t, events.Take())

	router, events = newA6Router(s, client, a6RouterWith(ro, "route-that-is-not-there", nil))
	err := router.SetWeight(50)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, writes.Take())
	assert.Empty(t, events.Take())

	router, events = newA6Router(s, client, a6RouterWith(ro, "of-another-rollout", nil))
	assert.EqualError(t, router.SetWeight(50), "apisix route canary backend was not found")
	assert.Empty(t, writes.Take(), "a route without a backend for the canary was written")
	assert.Empty(t, events.Take())
	assert.Equal(t, []string{"of-another-rollout: stable 100, canary-of-another 0"}, a6RouterRules(s, "of-another-rollout"))
}

// The life of a header route. A step with a match creates it as a copy of
// the Rollout's route that the Rollout owns; a step with another match
// updates it; a step without a match deletes it. RemoveManagedRoutes deletes
// the managed routes that the Rollout owns. A route of that name that is not
// the Rollout's is left alone by all of them, and the Rollout's own route is
// never written.
func TestApisixRouterMakesChangesAndRemovesItsHeaderRoute(t *testing.T) {
	s := newApisixRouterTest(t)
	defer s.ReportPanic()
	ro := a6RouterRollout(s)
	s.ApplyManifests(a6RouterBaseRoute + `
---
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: of-someone-else
spec:
  http:
  - name: base
    match:
      paths:
      - /elsewhere/*
    backends:
    - serviceName: elsewhere
      servicePort: 80
`)
	base, err := a6RouterRoute(s, "base")
	require.NoError(t, err)
	byTrace := &rov1.SetHeaderRoute{Name: "set-header", Match: []rov1.HeaderRoutingMatch{{HeaderName: "trace", HeaderValue: &rov1.StringMatch{Exact: "debug"}}}}
	client, writes := s.RecordingDynamicClient()

	router, events := newA6Router(s, client, a6RouterWith(ro, "base", nil, "set-header"))
	require.NoError(t, router.SetHeaderRoute(byTrace))
	// What the code does: the header route is a copy of the whole route. The rule "other" is not the
	// Rollout's, and it is in the header route as it is in the Rollout's route.
	assert.Equal(t, []string{"base priority 1: canary 100 when Header trace Equal debug", "other: stable 100, canary 0"}, a6RouterRules(s, "set-header"))
	assert.Equal(t, []string{"create apisixroutes"}, writes.Take())
	created, err := a6RouterRoute(s, "set-header")
	require.NoError(t, err)
	assert.Equal(t, []metav1.OwnerReference{{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "Rollout",
		Name:               "a6-rollout",
		UID:                ro.UID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}}, created.GetOwnerReferences())
	// What the code does: the labels of the Rollout's route are the labels of the header route.
	require.NotEmpty(t, base.GetLabels(), "the harness gives every object it applies labels")
	assert.Equal(t, base.GetLabels(), created.GetLabels())
	paths, _, _ := unstructured.NestedStringSlice(created.Object["spec"].(map[string]any)["http"].([]any)[0].(map[string]any), "match", "paths")
	assert.Equal(t, []string{"/*"}, paths)
	assert.Empty(t, events.Take())

	// Another match: the route is updated. Its priority is not raised again.
	byAgent := &rov1.SetHeaderRoute{Name: "set-header", Match: []rov1.HeaderRoutingMatch{
		{HeaderName: "agent", HeaderValue: &rov1.StringMatch{Regex: "fire.*"}},
		{HeaderName: "agent", HeaderValue: &rov1.StringMatch{Prefix: "chrome"}},
	}}
	require.NoError(t, router.SetHeaderRoute(byAgent))
	assert.Equal(t, []string{"base priority 1: canary 100 when Header agent RegexMatch fire.* and Header agent RegexMatch ^chrome.*", "other: stable 100, canary 0"}, a6RouterRules(s, "set-header"))
	assert.Equal(t, []string{"update apisixroutes/set-header"}, writes.Take())
	assert.Empty(t, events.Take())

	// What the code does: the match the route has is an update again. The Rollout controller sets
	// the header route on every reconcile while the Rollout is at the step.
	require.NoError(t, router.SetHeaderRoute(byAgent))
	assert.Equal(t, []string{"update apisixroutes/set-header"}, writes.Take())

	// A step without a match: the route is deleted. Again: nothing is sent.
	withoutMatch := &rov1.SetHeaderRoute{Name: "set-header"}
	require.NoError(t, router.SetHeaderRoute(withoutMatch))
	assert.True(t, a6RouterGone(s, "set-header"), "the header route is still there")
	assert.Equal(t, []string{"delete apisixroutes/set-header"}, writes.Take())
	require.NoError(t, router.SetHeaderRoute(withoutMatch))
	assert.Empty(t, writes.Take(), "something was sent for a step without a match and without a route")
	assert.Empty(t, events.Take())

	// What the code does: an empty list of matches is not "no match". The router asks for a route
	// whose rule has an empty list of expressions, and the API server refuses it, because the CRD
	// of APISIX wants at least one.
	err = router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "set-header", Match: []rov1.HeaderRoutingMatch{}})
	require.Error(t, err)
	assert.True(t, k8serrors.IsInvalid(err), "not refused as invalid: %v", err)
	assert.Equal(t, []string{"create apisixroutes -> 422"}, writes.Take())
	assert.Equal(t, []string{`Warning ApisixRouteCreateError: Error create apisix route "set-header": ` + err.Error()}, events.Take())
	assert.True(t, a6RouterGone(s, "set-header"))

	// A route of the name of the step that is not the Rollout's: an error with and without a match,
	// and the removal passes it over. Nothing is sent.
	router, events = newA6Router(s, client, a6RouterWith(ro, "base", nil, "of-someone-else"))
	const duplicate = "duplicate ApisixRoute [of-someone-else] already exists"
	assert.EqualError(t, router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "of-someone-else", Match: byTrace.Match}), duplicate)
	assert.EqualError(t, router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "of-someone-else"}), duplicate)
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take(), "something was sent for the route of someone else")
	assert.Empty(t, events.Take())

	// The removal: of three managed routes, the one the Rollout owns is deleted, the one of someone
	// else is left, and the one that is not there is passed over. Again: nothing to do.
	router, events = newA6Router(s, client, a6RouterWith(ro, "base", nil, "route-that-is-not-there", "of-someone-else", "set-header"))
	require.NoError(t, router.SetHeaderRoute(byTrace))
	assert.Equal(t, []string{"base priority 1: canary 100 when Header trace Equal debug", "other: stable 100, canary 0"}, a6RouterRules(s, "set-header"))
	assert.Equal(t, []string{"create apisixroutes"}, writes.Take())
	require.NoError(t, router.RemoveManagedRoutes())
	assert.True(t, a6RouterGone(s, "set-header"), "the header route is still there")
	assert.Equal(t, []string{"delete apisixroutes/set-header"}, writes.Take())
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take())
	assert.Empty(t, events.Take())
	assert.Equal(t, []string{"base: elsewhere no weight"}, a6RouterRules(s, "of-someone-else"))

	// The Rollout's route is not there: nothing to copy, so no header route.
	router, events = newA6Router(s, client, a6RouterWith(ro, "route-that-is-not-there", nil, "set-header"))
	err = router.SetHeaderRoute(byTrace)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, writes.Take())
	assert.Empty(t, events.Take())
	assert.True(t, a6RouterGone(s, "set-header"))
}

// What the API server refuses, the router returns, and a write that is
// refused is a Warning. A read that is refused is not taken for "there is
// none": no header route is made, and the removal does not pass over it.
// The refusals are real: the router's client acts as users with fewer and
// fewer rights.
func TestApisixRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newApisixRouterTest(t)
	defer s.ReportPanic()
	ro := a6RouterRollout(s)
	s.ApplyManifests(a6RouterBaseRoute)
	byTrace := &rov1.SetHeaderRoute{Name: "set-header", Match: []rov1.HeaderRoutingMatch{{HeaderName: "trace", HeaderValue: &rov1.StringMatch{Exact: "debug"}}}}
	withHeaderRoute := a6RouterWith(ro, "base", nil, "set-header")
	owner, _ := newA6Router(s, s.DynamicClient(), withHeaderRoute)
	require.NoError(t, owner.SetHeaderRoute(byTrace))

	// reader reads every route and writes none; baseReader reads the route "base" and no other;
	// nobody may do nothing.
	const reader, baseReader, nobody = "a6-router-reader", "a6-router-base-reader", "a6-router-nobody"
	s.AllowUser(reader, rbacv1.PolicyRule{APIGroups: []string{"apisix.apache.org"}, Resources: []string{"apisixroutes"}, Verbs: []string{"get"}})
	s.AllowUser(baseReader, rbacv1.PolicyRule{APIGroups: []string{"apisix.apache.org"}, Resources: []string{"apisixroutes"}, ResourceNames: []string{"base"}, Verbs: []string{"get"}})
	clients, writes := map[string]dynamic.Interface{}, map[string]*fixtures.RecordedWrites{}
	for _, user := range []string{reader, baseReader, nobody} {
		clients[user], writes[user] = s.RecordingDynamicClientAs(user)
	}
	for _, user := range []string{reader, baseReader} {
		require.Eventually(t, func() bool {
			_, err := a6util.NewDynamicClient(clients[user], s.Namespace()).Get(context.Background(), "base", metav1.GetOptions{})
			return err == nil
		}, 30*time.Second, 250*time.Millisecond, "%s was not allowed to read", user)
	}
	// Whether APISIX is installed is asked with a LIST of ApisixRoutes (a6util.DoesApisixExist):
	// with a client that may list them, it is. A LIST is not a write: none of the writes below is it.
	assert.True(t, a6util.DoesApisixExist(s.DynamicClient(), s.Namespace()), "APISIX is not installed for a client that may list ApisixRoutes")
	// What the code does. Any error of that LIST counts as "APISIX is not installed", a refusal too:
	// for a client that may get ApisixRoutes and may not list them, there is no APISIX.
	assert.False(t, a6util.DoesApisixExist(clients[reader], s.Namespace()), "APISIX is installed for a client that may not list ApisixRoutes")
	assert.False(t, a6util.DoesApisixExist(clients[nobody], s.Namespace()), "APISIX is installed for a client that may do nothing")
	// refused checks one call: it failed with the refusal of the API server for this verb.
	refused := func(what string, err error, verb string) string {
		t.Helper()
		if !assert.Error(t, err, what) {
			return ""
		}
		assert.True(t, k8serrors.IsForbidden(err), "%s: not the refusal of the API server: %v", what, err)
		assert.Contains(t, err.Error(), fmt.Sprintf(`cannot %s resource "apisixroutes"`, verb), what)
		return err.Error()
	}
	rulesBefore, headerRulesBefore := a6RouterRules(s, "base"), a6RouterRules(s, "set-header")

	// The reads go through and every write is refused.
	router, events := newA6Router(s, clients[reader], withHeaderRoute)
	text := refused("a weight, the update", router.SetWeight(30), "update")
	assert.Equal(t, []string{"update apisixroutes/base -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteUpdateError: Error updating apisix route "base": ` + text}, events.Take())
	// The weight the route has is an update too, so a user that may only read cannot set even that.
	text = refused("the weight the route has", router.SetWeight(0), "update")
	assert.Equal(t, []string{"update apisixroutes/base -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteUpdateError: Error updating apisix route "base": ` + text}, events.Take())
	// The same for the header route: the step that made it is an update of it.
	text = refused("a header route that exists, the update", router.SetHeaderRoute(byTrace), "update")
	assert.Equal(t, []string{"update apisixroutes/set-header -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteUpdateError: Error update apisix route "set-header": ` + text}, events.Take())
	text = refused("a step without a match, the deletion", router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "set-header"}), "delete")
	assert.Equal(t, []string{"delete apisixroutes/set-header -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteDeleteError: Error delete apisix route "set-header": ` + text}, events.Take())
	text = refused("the removal of managed routes, the deletion", router.RemoveManagedRoutes(), "delete")
	assert.Equal(t, []string{"delete apisixroutes/set-header -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteDeleteError: Error deleting apisix route "set-header": ` + text}, events.Take())
	router, events = newA6Router(s, clients[reader], a6RouterWith(ro, "base", nil, "another-header"))
	text = refused("a new header route, the create", router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "another-header", Match: byTrace.Match}), "create")
	assert.Equal(t, []string{"create apisixroutes -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{`Warning ApisixRouteCreateError: Error create apisix route "another-header": ` + text}, events.Take())

	// The Rollout's route can be read and the header route cannot. That is not "there is no header
	// route": none is made, and the removal ends with the refusal instead of passing over it.
	router, events = newA6Router(s, clients[baseReader], withHeaderRoute)
	refused("a header route, the read of it", router.SetHeaderRoute(byTrace), "get")
	refused("the removal of managed routes, the read", router.RemoveManagedRoutes(), "get")
	assert.Empty(t, writes[baseReader].Take(), "something was sent after a read that was refused")
	assert.Empty(t, events.Take())

	// Nothing can be read.
	router, events = newA6Router(s, clients[nobody], withHeaderRoute)
	refused("a weight, the read", router.SetWeight(30), "get")
	refused("a header route, the read of the Rollout's route", router.SetHeaderRoute(byTrace), "get")
	assert.Empty(t, writes[nobody].Take(), "something was sent after a read that was refused")
	assert.Empty(t, events.Take())

	assert.Equal(t, rulesBefore, a6RouterRules(s, "base"))
	assert.Equal(t, headerRulesBefore, a6RouterRules(s, "set-header"))
	assert.True(t, a6RouterGone(s, "another-header"), "a header route was made though the create was refused")
}
