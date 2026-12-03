package apisix

// Tests of what the APISIX router decides, called with values: a Rollout,
// an ApisixRoute as it would be read from the cluster, a weight or a step.
// None of them has a client or a cluster. What the router reads from and
// writes to a cluster is tested in test/e2e.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// routeObject is an ApisixRoute of a test, from its YAML, decoded as the
// dynamic client decodes what the API server sends: a whole number is an
// int64.
func routeObject(t *testing.T, manifest string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}
	_, _, err := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme).Decode([]byte(manifest), nil, obj)
	require.NoError(t, err)
	return obj
}

// apisixRouteWith is the manifest of an ApisixRoute named "the-route" with
// these rules, given as the YAML of the list's items.
func apisixRouteWith(rules ...string) string {
	return `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: the-route
  namespace: the-namespace
spec:
  http:` + strings.Join(rules, "")
}

// rulesOf is the list of rules of an ApisixRoute given as a manifest.
func rulesOf(t *testing.T, manifest string) []any {
	t.Helper()
	rules, found, err := unstructured.NestedSlice(routeObject(t, manifest).Object, "spec", "http")
	require.NoError(t, err)
	require.True(t, found)
	return rules
}

// routeRollout is a Rollout named "the-rollout" in "the-namespace" whose
// Services are "stable" and "canary" and whose ApisixRoute is "the-route".
// rules are the rules of the route that are the Rollout's; nil is "the rule
// named like the route". managedRoutes are the routes it may make and remove.
func routeRollout(rules []string, managedRoutes ...string) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "the-rollout", Namespace: "the-namespace", UID: "uid-of-the-rollout"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService: "stable",
			CanaryService: "canary",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{
				Apisix: &v1alpha1.ApisixTrafficRouting{Route: &v1alpha1.ApisixRoute{Name: "the-route", Rules: rules}},
			},
		}}},
	}
	for _, name := range managedRoutes {
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{Name: name})
	}
	return ro
}

// TestWhatTheRouterDoesWithoutItsClient is the list of the calls that are
// answered without reading or writing an ApisixRoute. The router has no
// client and no recorder here: a call to either is a nil dereference.
func TestWhatTheRouterDoesWithoutItsClient(t *testing.T) {
	r := NewReconciler(&ReconcilerConfig{Rollout: routeRollout(nil)})

	assert.Equal(t, "Apisix", r.Type())

	verified, err := r.VerifyWeight(32)
	assert.NoError(t, err)
	assert.Nil(t, verified, "the router says whether the weight is verified, which it cannot know")

	assert.NoError(t, r.UpdateHash("abc123", "def456"))

	assert.NoError(t, r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
		Name:  "mirror-route",
		Match: []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: "GET"}}},
	}))

	// A Rollout without managed routes has nothing to remove, and nothing is looked for.
	assert.NoError(t, r.RemoveManagedRoutes())
	withAnEmptyList := routeRollout(nil)
	withAnEmptyList.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{}
	assert.NoError(t, NewReconciler(&ReconcilerConfig{Rollout: withAnEmptyList}).RemoveManagedRoutes())
}

// TestWeightsOfAnApisixRoute is the table of what setting a weight does to
// the rules of an ApisixRoute: which rules get it, what each backend of
// those rules gets, and the errors. want has all rules of the route after
// the call, whole.
func TestWeightsOfAnApisixRoute(t *testing.T) {
	const twoBackends = `
  - name: the-route
    match:
      paths:
      - /*
      methods:
      - GET
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 100
    - serviceName: canary
      servicePort: 80
      weight: 0`
	const another = `
  - name: another
    match:
      paths:
      - /another/*
    backends:
    - serviceName: stable
      servicePort: 8080
      weight: 100
    - serviceName: canary
      servicePort: 8080
      weight: 0`
	tests := []struct {
		name string
		// rules are the rules the Rollout names; nil is none.
		rules   []string
		route   string
		weight  int32
		want    string
		wantErr string
	}{
		{
			name:   "no rules named: the rule with the name of the route gets the weight, and no other",
			route:  apisixRouteWith(twoBackends, another),
			weight: 30,
			want: apisixRouteWith(`
  - name: the-route
    match:
      paths:
      - /*
      methods:
      - GET
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 70
    - serviceName: canary
      servicePort: 80
      weight: 30`, another),
		},
		{
			name:   "a rule named: it gets the weight and the rule with the name of the route does not",
			rules:  []string{"another"},
			route:  apisixRouteWith(twoBackends, another),
			weight: 30,
			want: apisixRouteWith(twoBackends, `
  - name: another
    match:
      paths:
      - /another/*
    backends:
    - serviceName: stable
      servicePort: 8080
      weight: 70
    - serviceName: canary
      servicePort: 8080
      weight: 30`),
		},
		{
			name:   "two rules named: both get the weight",
			rules:  []string{"another", "the-route"},
			route:  apisixRouteWith(twoBackends, another),
			weight: 100,
			want: apisixRouteWith(`
  - name: the-route
    match:
      paths:
      - /*
      methods:
      - GET
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 0
    - serviceName: canary
      servicePort: 80
      weight: 100`, `
  - name: another
    match:
      paths:
      - /another/*
    backends:
    - serviceName: stable
      servicePort: 8080
      weight: 0
    - serviceName: canary
      servicePort: 8080
      weight: 100`),
		},
		{
			name: "backends without a weight get one, and a backend of another Service is left",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: canary
      servicePort: 80
    - serviceName: somewhere-else
      servicePort: 80
      weight: 5
    - serviceName: stable
      servicePort: 80`),
			weight: 0,
			want: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 0
    - serviceName: somewhere-else
      servicePort: 80
      weight: 5
    - serviceName: stable
      servicePort: 80
      weight: 100`),
		},
		{
			// What the code does. An empty list of rules is not "no rules": the rule with the name of
			// the route is not taken, the weight is set nowhere and nothing says so.
			name:   "an empty list of rules: no rule gets the weight and there is no error",
			rules:  []string{},
			route:  apisixRouteWith(twoBackends, another),
			weight: 30,
			want:   apisixRouteWith(twoBackends, another),
		},
		{
			name:    "no rules named and no rule with the name of the route",
			route:   apisixRouteWith(another),
			weight:  30,
			wantErr: "Apisix http route rule the-route not found",
		},
		{
			name:    "a rule named that the route does not have",
			rules:   []string{"another", "missing"},
			route:   apisixRouteWith(twoBackends, another),
			weight:  30,
			wantErr: "Apisix http route rule missing not found",
		},
		{
			name: "no rules in the route",
			route: `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: the-route`,
			weight:  30,
			wantErr: "spec.http was not found in Apisix Route manifest",
		},
		{
			name:    "rules that are not a list",
			route:   apisixRouteWith(" none"),
			weight:  30,
			wantErr: ".spec.http accessor error: none is of the type string, expected []interface{}",
		},
		{
			name: "a rule before the one that is looked for is not an object",
			route: apisixRouteWith(`
  - not-a-rule`, twoBackends),
			weight:  30,
			wantErr: "Failed type assertion for Apisix http route",
		},
		{
			name: "a rule before the one that is looked for has no name",
			route: apisixRouteWith(`
  - backends: []`, twoBackends),
			weight:  30,
			wantErr: "Apisix http route rule name field not found",
		},
		{
			name: "a rule without backends",
			route: apisixRouteWith(`
  - name: the-route
    match:
      paths:
      - /*`),
			weight:  30,
			wantErr: "Apisix http route backends not found",
		},
		{
			name: "no backend for the canary Service",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 100
    - serviceName: canary-of-another
      servicePort: 80
      weight: 0`),
			weight:  30,
			wantErr: "apisix route canary backend was not found",
		},
		{
			name: "no backend for the stable Service",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: stable-of-another
      servicePort: 80
      weight: 100
    - serviceName: canary
      servicePort: 80
      weight: 0`),
			weight:  30,
			wantErr: "apisix route stable backend was not found",
		},
		{
			name: "a backend before the one that is looked for has no Service name",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - servicePort: 80
    - serviceName: canary
      servicePort: 80`),
			weight:  30,
			wantErr: "serviceName field was not found in backend",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			route := routeObject(t, tc.route)
			ro := routeRollout(tc.rules)

			got, err := (&Reconciler{}).processSetWeightRoutes(tc.weight, route, ro, "the-route")

			assert.Equal(t, routeObject(t, tc.route).Object, route.Object, "the route that was passed in was changed")
			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, rulesOf(t, tc.want), got)
		})
	}
}

// TestHeaderRouteMadeFromTheRouteOfTheRollout is what a header route starts
// as when there is none of its name yet: the whole object, next to the route
// of the Rollout it is copied from.
func TestHeaderRouteMadeFromTheRouteOfTheRollout(t *testing.T) {
	// A route as the cluster has it.
	const base = `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: the-route
  namespace: the-namespace
  uid: 0d8e3a5c-0c8b-4d7e-9a57-6a3f6a2b9b11
  resourceVersion: "4711"
  generation: 3
  creationTimestamp: "2024-01-01T00:00:00Z"
  labels:
    team: a
  annotations:
    kubectl.kubernetes.io/last-applied-configuration: '{"kind":"ApisixRoute"}'
  finalizers:
  - example.com/held
  ownerReferences:
  - apiVersion: v1
    kind: ConfigMap
    name: owner-of-the-route
    uid: 6c1d1f7e-3f0e-4d43-8a0f-0f2f3c1f6e21
  managedFields:
  - manager: kubectl
    operation: Apply
spec:
  http:
  - name: the-route
    priority: 2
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
status:
  conditions:
  - type: ResourcesAvailable
    status: "True"`
	// What the code does. The copy loses the four fields the API server gave the route, and the
	// owners of the route make way for the Rollout. Everything else is carried over as it is: the
	// labels, the annotations (so the header route says kubectl applied it, with a configuration that
	// is not its own), the finalizers (so a route that is held by a finalizer gives a header route
	// that is held too), the record of who manages which field, and the status.
	const want = `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: set-header
  namespace: the-namespace
  labels:
    team: a
  annotations:
    kubectl.kubernetes.io/last-applied-configuration: '{"kind":"ApisixRoute"}'
  finalizers:
  - example.com/held
  ownerReferences:
  - apiVersion: argoproj.io/v1alpha1
    kind: Rollout
    name: the-rollout
    uid: uid-of-the-rollout
    controller: true
    blockOwnerDeletion: true
  managedFields:
  - manager: kubectl
    operation: Apply
spec:
  http:
  - name: the-route
    priority: 2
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
status:
  conditions:
  - type: ResourcesAvailable
    status: "True"`
	route := routeObject(t, base)

	got := newHeaderRoute(route, "set-header", routeRollout(nil, "set-header"))

	assert.Equal(t, routeObject(t, want).Object, got.Object)
	assert.Equal(t, routeObject(t, base).Object, route.Object, "the route that was passed in was changed")

	// A route with nothing but a name and its rules.
	plain := apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: stable
      servicePort: 80`)
	got = newHeaderRoute(routeObject(t, plain), "set-header", routeRollout(nil, "set-header"))
	assert.Equal(t, routeObject(t, `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: set-header
  namespace: the-namespace
  ownerReferences:
  - apiVersion: argoproj.io/v1alpha1
    kind: Rollout
    name: the-rollout
    uid: uid-of-the-rollout
    controller: true
    blockOwnerDeletion: true
spec:
  http:
  - name: the-route
    backends:
    - serviceName: stable
      servicePort: 80`).Object, got.Object)
}

// TestRulesOfAHeaderRoute is the table of what a header-route step makes of
// the rules of a route: of a copy of the Rollout's route (a new header
// route) or of the header route that exists. In the Rollout's rules the
// canary backend gets everything, the stable backend is taken out, and the
// rule matches the headers of the step; a new route also gets a priority one
// above the one it had. want has all rules of the route after the call,
// whole.
func TestRulesOfAHeaderRoute(t *testing.T) {
	exact := func(header, value string) v1alpha1.HeaderRoutingMatch {
		return v1alpha1.HeaderRoutingMatch{HeaderName: header, HeaderValue: &v1alpha1.StringMatch{Exact: value}}
	}
	const twoBackends = `
  - name: the-route
    match:
      paths:
      - /*
    backends:
    - serviceName: stable
      servicePort: 80
      weight: 70
    - serviceName: canary
      servicePort: 80
      weight: 30`
	const another = `
  - name: another
    priority: 7
    match:
      paths:
      - /another/*
    backends:
    - serviceName: stable
      servicePort: 8080
      weight: 70
    - serviceName: canary
      servicePort: 8080
      weight: 30`
	// A header route as an earlier step left it.
	const existing = `
  - name: the-route
    priority: 2
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`
	tests := []struct {
		name    string
		rules   []string
		route   string
		isNew   bool
		match   []v1alpha1.HeaderRoutingMatch
		want    string
		wantErr string
	}{
		{
			name:  "a new route: the canary backend alone at 100, priority 1, and the header as an expression next to the paths",
			route: apisixRouteWith(twoBackends),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name: "a new route from a rule with a priority: one above it",
			route: apisixRouteWith(`
  - name: the-route
    priority: 5
    backends:
    - serviceName: stable
      servicePort: 80
    - serviceName: canary
      servicePort: 80`),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 6
    match:
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name:  "a route that exists: the priority stays, and the expressions are those of the step",
			route: apisixRouteWith(existing),
			match: []v1alpha1.HeaderRoutingMatch{exact("agent", "firefox")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 2
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: agent
        op: Equal
        value: firefox
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name:  "an exact, a regex and a prefix match: three expressions in the order of the step, a prefix as a regex",
			route: apisixRouteWith(twoBackends),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{
				exact("header-name", "value"),
				{HeaderName: "header-name", HeaderValue: &v1alpha1.StringMatch{Regex: "value"}},
				{HeaderName: "other-header", HeaderValue: &v1alpha1.StringMatch{Prefix: "value"}},
			},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: header-name
        op: Equal
        value: value
      - subject:
          scope: Header
          name: header-name
        op: RegexMatch
        value: value
      - subject:
          scope: Header
          name: other-header
        op: RegexMatch
        value: ^value.*
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name:  "the same three matches on a route that exists",
			route: apisixRouteWith(existing),
			match: []v1alpha1.HeaderRoutingMatch{
				exact("header-name", "value"),
				{HeaderName: "header-name", HeaderValue: &v1alpha1.StringMatch{Regex: "value"}},
				{HeaderName: "other-header", HeaderValue: &v1alpha1.StringMatch{Prefix: "value"}},
			},
			want: apisixRouteWith(`
  - name: the-route
    priority: 2
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: header-name
        op: Equal
        value: value
      - subject:
          scope: Header
          name: header-name
        op: RegexMatch
        value: value
      - subject:
          scope: Header
          name: other-header
        op: RegexMatch
        value: ^value.*
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			// What the code does. The header route is a copy of the whole route of the Rollout, and
			// only the Rollout's rules are made into header rules. A rule that is not the Rollout's is
			// in the header route as it is in the Rollout's route, with both backends and no header to
			// match: the same rule in two routes.
			name:  "a rule named: it becomes a header rule, and the other rule stays in the route as it is",
			rules: []string{"the-route"},
			route: apisixRouteWith(twoBackends, another),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`, another),
		},
		{
			name:  "two rules named: both become header rules, each one above its own priority",
			rules: []string{"another", "the-route"},
			route: apisixRouteWith(twoBackends, another),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`, `
  - name: another
    priority: 8
    match:
      paths:
      - /another/*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 8080
      weight: 100`),
		},
		{
			// What the code does. Expressions the rule of the Rollout's route has are not kept next to
			// the header: the header rule matches requests the rule it was made from does not.
			name: "a rule that has expressions of its own: they are replaced by the header",
			route: apisixRouteWith(`
  - name: the-route
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Query
          name: tenant
        op: Equal
        value: a
    backends:
    - serviceName: stable
      servicePort: 80
    - serviceName: canary
      servicePort: 80`),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			// What the code does. A step with an empty list of matches is not a step without a match,
			// which takes the header route away: it asks for a route whose rule has an empty list of
			// expressions. The CRD of APISIX wants at least one, so the API server refuses the route.
			name:  "an empty list of matches: an empty list of expressions",
			route: apisixRouteWith(twoBackends),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      paths:
      - /*
      exprs: []
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name: "no backend for the stable Service: there is nothing to take out, and that is no error",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: somewhere-else
      servicePort: 80
      weight: 5
    - serviceName: canary
      servicePort: 80
      weight: 0`),
			isNew: true,
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: 1
    match:
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: somewhere-else
      servicePort: 80
      weight: 5
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
		{
			name: "no backend for the canary Service",
			route: apisixRouteWith(`
  - name: the-route
    backends:
    - serviceName: stable
      servicePort: 80`),
			isNew:   true,
			match:   []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			wantErr: "apisix route canary backend was not found",
		},
		{
			name: "no rules in the route",
			route: `
apiVersion: apisix.apache.org/v2
kind: ApisixRoute
metadata:
  name: the-route`,
			isNew:   true,
			match:   []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			wantErr: "spec.http was not found in Apisix Route manifest",
		},
		{
			name:    "no rules named and no rule with the name of the route",
			route:   apisixRouteWith(another),
			isNew:   true,
			match:   []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			wantErr: "Apisix http route rule the-route not found",
		},
		{
			name: "a rule without backends",
			route: apisixRouteWith(`
  - name: the-route
    priority: 1`),
			isNew:   true,
			match:   []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			wantErr: "Apisix http route backends not found",
		},
		{
			name: "a priority that is not a whole number",
			route: apisixRouteWith(`
  - name: the-route
    priority: high
    backends:
    - serviceName: canary
      servicePort: 80`),
			isNew:   true,
			match:   []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			wantErr: ".priority accessor error: high is of the type string, expected int64",
		},
		{
			name: "a priority that is not a whole number, on a route that exists: it is not looked at",
			route: apisixRouteWith(`
  - name: the-route
    priority: high
    backends:
    - serviceName: canary
      servicePort: 80`),
			match: []v1alpha1.HeaderRoutingMatch{exact("trace", "debug")},
			want: apisixRouteWith(`
  - name: the-route
    priority: high
    match:
      exprs:
      - subject:
          scope: Header
          name: trace
        op: Equal
        value: debug
    backends:
    - serviceName: canary
      servicePort: 80
      weight: 100`),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			route := routeObject(t, tc.route)
			r := &Reconciler{Rollout: routeRollout(tc.rules, "set-header")}

			err := r.processSetHeaderApisixRoute(&v1alpha1.SetHeaderRoute{Name: "set-header", Match: tc.match}, route, tc.isNew)

			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Equal(t, routeObject(t, tc.route).Object, route.Object, "the route was changed though the call failed")
				return
			}
			require.NoError(t, err)
			// Nothing but the rules differs from the route that was passed in.
			assert.Equal(t, routeObject(t, tc.want).Object, route.Object)
		})
	}
}
