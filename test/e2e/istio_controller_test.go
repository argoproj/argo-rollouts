//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/util/retry"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
)

// These tests are about what the controller does with the Istio objects of a
// Rollout beyond following its steps: it puts back what someone else changed,
// and it tries again a write that failed. What they stand for among the unit
// tests of rollout/trafficrouting/istio is in test/migration-ledger.yaml.

// istioChange changes an Istio object with the client of the test, as a
// person or another program would.
func istioChange(s *fixtures.Test, gvr schema.GroupVersionResource, name string, change func(obj *unstructured.Unstructured)) {
	s.T().Helper()
	client := s.DynamicClient().Resource(gvr).Namespace(s.Namespace())
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		obj, err := client.Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		change(obj)
		_, err = client.Update(context.Background(), obj, metav1.UpdateOptions{})
		return err
	})
	require.NoError(s.T(), err)
}

// A Rollout that is paused at a step is not reconciled for minutes unless
// something happens to it. A change to its VirtualService or to its
// DestinationRule is such a thing: the controller watches both, and puts back
// the weights and the hashes that the step calls for. A DestinationRule that
// no Rollout manages is not its business, whatever labels its subsets carry.
func TestIstioPutsBackWhatIsChangedByHand(t *testing.T) {
	s := newIstioTest(t)
	const vsvc, rule, canarySubset = "istio-subset-split-vsvc", "istio-subset-split-destrule", 1
	asTheStepWantsIt := func(w *fixtures.When) bool {
		routes := istioHTTPRoutes(s, vsvc)
		destrule := w.GetDestinationRule()
		if len(destrule.Spec.Subsets) != 2 || destrule.Annotations[rov1.ManagedByRolloutsKey] != "istio-subset-split" {
			return false
		}
		stableHash := w.GetReplicaSetByRevision("1").Spec.Template.Labels[rov1.DefaultRolloutUniqueLabelKey]
		canaryHash := w.GetReplicaSetByRevision("2").Spec.Template.Labels[rov1.DefaultRolloutUniqueLabelKey]
		return slices.Equal(routes, []string{"primary: istio-subset-split/stable 90, istio-subset-split/canary 10"}) &&
			destrule.Spec.Subsets[0].Labels[rov1.DefaultRolloutUniqueLabelKey] == stableHash &&
			destrule.Spec.Subsets[canarySubset].Labels[rov1.DefaultRolloutUniqueLabelKey] == canaryHash
	}
	w := s.Given().
		RolloutObjects("@istio/istio-subset-split.yaml").
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the VirtualService and the DestinationRule to be as the step wants them", asTheStepWantsIt)

	// A rule of someone else, with a label like the ones the controller writes.
	s.ApplyManifests(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: of-someone-else
spec:
  host: somewhere
  subsets:
  - name: theirs
    labels:
      rollouts-pod-template-hash: abc123
`)
	theirs, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), "of-someone-else")
	require.NoError(t, err)

	// Each change is made when the controller is done with what came before: a reconcile that was on
	// its way anyway would put it right too, and say nothing about the watch.
	atRest := func() {
		w.WaitForUnchanged("the VirtualService and the DestinationRule", 2*time.Second, func(*fixtures.When) string {
			return strings.Join(istioVersions(s, vsvc), " ") + " " + istioRule(s, rule)
		})
	}

	// The weights.
	atRest()
	istioChange(s, istioutil.GetIstioVirtualServiceGVR(), vsvc, func(obj *unstructured.Unstructured) {
		routes, _, _ := unstructured.NestedSlice(obj.Object, "spec", "http")
		destinations := routes[0].(map[string]any)["route"].([]any)
		destinations[0].(map[string]any)["weight"] = int64(50)
		destinations[1].(map[string]any)["weight"] = int64(50)
		require.NoError(t, unstructured.SetNestedSlice(obj.Object, routes, "spec", "http"))
	})
	w.WaitFor("the weights of the step to be put back", asTheStepWantsIt)

	// The hash of the canary subset.
	atRest()
	istioChange(s, istioutil.GetIstioDestinationRuleGVR(), rule, func(obj *unstructured.Unstructured) {
		subsets, _, _ := unstructured.NestedSlice(obj.Object, "spec", "subsets")
		labels := subsets[canarySubset].(map[string]any)["labels"].(map[string]any)
		delete(labels, rov1.DefaultRolloutUniqueLabelKey)
		require.NoError(t, unstructured.SetNestedSlice(obj.Object, subsets, "spec", "subsets"))
	})
	w.WaitFor("the hash of the canary subset to be put back", asTheStepWantsIt)

	w.WaitForRolloutStatus("Paused")
	theirsNow, err := istioObject(s, istioutil.GetIstioDestinationRuleGVR(), "of-someone-else")
	require.NoError(t, err)
	assert.Equal(t, theirs.GetResourceVersion(), theirsNow.GetResourceVersion(), "a DestinationRule that no Rollout manages was written")
}

// An update of the VirtualService that the API server refuses fails the sync
// and is tried again until it goes through: here the update that takes the
// mirror routes out when the Rollout is promoted.
func TestIstioVirtualServiceUpdateIsTriedAgain(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newIstioTest(t)
	const vsvc = "rollouts-demo-vsvc"
	hasMirrorRoutes := func(*fixtures.When) bool {
		routes := istioHTTPRoutes(s, vsvc)
		return len(routes) == 3 && strings.HasPrefix(routes[0], "mirror-route-1: ") && strings.HasPrefix(routes[1], "mirror-route-2: ")
	}
	w := s.Given().
		RolloutObjects("@mirror-route/istio-mirror-host.yaml").
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the two mirror routes", hasMirrorRoutes).
		WaitForControllerQuiet(2 * time.Second)

	refused := s.FailControllerCalls(fixtures.Fault{
		Verb:     "update",
		Resource: "virtualservices",
		Status:   http.StatusInternalServerError,
		Times:    2,
	})
	w.PromoteRolloutFull().
		WaitFor("two updates of the VirtualService to be refused", func(*fixtures.When) bool { return refused.Hits() == 2 })
	// The controller says which of its updates failed.
	said := slices.ContainsFunc(s.ControllerLog(), func(line string) bool {
		return strings.Contains(line, "[RemoveManagedRoutes] failed to update kubernetes virtual service")
	})
	assert.True(t, said, "no line of the controller's log is about the update that takes the managed routes out")

	w.WaitFor("the mirror routes to be gone and all traffic on stable", func(*fixtures.When) bool {
		return slices.Equal(istioHTTPRoutes(s, vsvc), []string{"primary: stable-service 100, canary-service 0"})
	}).
		WaitForRolloutStatus("Healthy")
	assert.Equal(t, 2, refused.Hits())
}

// istioRolloutWithoutRouteNames is the manifest of a canary Rollout of two
// pods that names no route of its VirtualService, which it need not when the
// VirtualService has one route, with its two Services and the VirtualService.
// route is the YAML of that one route's first lines: "- name: x" for a route
// with a name, "-" for one without. managedRoute goes into managedRoutes;
// steps is the YAML of the steps.
func istioRolloutWithoutRouteNames(name, route, managedRoute, steps string) string {
	service := func(kind string) string {
		return fmt.Sprintf(`
---
apiVersion: v1
kind: Service
metadata:
  name: %[1]s-%[2]s
spec:
  selector:
    app: %[1]s
  ports:
  - name: http
    port: 80
    protocol: TCP
    targetPort: 80
`, name, kind)
	}
	return service("stable") + service("canary") + fmt.Sprintf(`
---
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: %[1]s
spec:
  hosts:
  - %[1]s
  http:
  %[2]s
    route:
    - destination:
        host: %[1]s-stable
      weight: 100
    - destination:
        host: %[1]s-canary
      weight: 0
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 2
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
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
  strategy:
    canary:
      stableService: %[1]s-stable
      canaryService: %[1]s-canary
      trafficRouting:
        managedRoutes:
        - name: %[3]s
        istio:
          virtualService:
            name: %[1]s
      steps:%[4]s
`, name, route, managedRoute, indentLines(steps, 6))
}

// istioRouteOf is the line of istioHTTPRoutes for the route of that name
// ("(no name)" for the one without), or "" when there is none.
func istioRouteOf(s *fixtures.Test, vsvc, route string) string {
	for _, line := range istioHTTPRoutes(s, vsvc) {
		if strings.HasPrefix(line, route+": ") {
			return line
		}
	}
	return ""
}

// A Rollout that names no route sets its weights in the one route of its
// VirtualService. It has to go on doing so when it has put a mirror route
// next to it: the mirror route takes the requests it matches, the route
// itself all the others.
func TestIstioWeightReachesTheRouteWhileThereIsAMirrorRoute(t *testing.T) {
	fixtures.KnownFailure(t, "while a mirror route is there, a Rollout that names no route sets its weights in the mirror route only (test/migration-reports/fix-plans/istio-weight-not-set-next-to-a-managed-route.md)")
	s := newIstioTest(t)
	const name = "mirror-and-weight"
	w := s.Given().
		RolloutObjects(istioRolloutWithoutRouteNames(name, "-", "mirror-1", `
- setWeight: 20
- setMirrorRoute:
    name: mirror-1
    percentage: 100
    match:
    - method:
        exact: GET
- pause: {}
- setWeight: 40
- pause: {}
`)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutCanaryStepIndex(2).
		WaitForRolloutStatus("Paused")
	assert.Equal(t, "(no name): mirror-and-weight-stable 80, mirror-and-weight-canary 20", istioRouteOf(s, name, "(no name)"))
	assert.NotEmpty(t, istioRouteOf(s, name, "mirror-1"), "no mirror route at the first pause")

	w.PromoteRollout().
		WaitForRolloutCanaryStepIndex(4).
		WaitForRolloutStatus("Paused")
	assert.Equal(t, "(no name): mirror-and-weight-stable 60, mirror-and-weight-canary 40", istioRouteOf(s, name, "(no name)"),
		"the Rollout is past its step setWeight 40 and the route of the VirtualService does not have that weight")
}

// A VirtualService with one route needs no route named in the Rollout,
// whether the route has a name or not. The Rollout has to go on setting its
// weights there when it has put a header route next to it.
func TestIstioWeightReachesANamedRouteNextToAHeaderRoute(t *testing.T) {
	fixtures.KnownFailure(t, "next to a header route, a Rollout that names no route no longer sets its weights in the one route of its VirtualService when that route has a name, and says nothing (test/migration-reports/fix-plans/istio-weight-not-set-next-to-a-managed-route.md)")
	s := newIstioTest(t)
	const name = "header-and-weight"
	w := s.Given().
		RolloutObjects(istioRolloutWithoutRouteNames(name, "- name: the-only-one", "by-header", `
- setWeight: 20
- pause: {}
- setHeaderRoute:
    name: by-header
    match:
    - headerName: agent
      headerValue:
        exact: firefox
- setWeight: 40
- pause: {}
`)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutCanaryStepIndex(1).
		WaitForRolloutStatus("Paused")
	assert.Equal(t, "the-only-one: header-and-weight-stable 80, header-and-weight-canary 20", istioRouteOf(s, name, "the-only-one"))

	w.PromoteRollout().
		WaitForRolloutCanaryStepIndex(4).
		WaitForRolloutStatus("Paused")
	assert.NotEmpty(t, istioRouteOf(s, name, "by-header"), "no header route at the second pause")
	assert.Equal(t, "the-only-one: header-and-weight-stable 60, header-and-weight-canary 40", istioRouteOf(s, name, "the-only-one"),
		"the Rollout is past its step setWeight 40 and the route of the VirtualService does not have that weight")
}
