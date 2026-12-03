//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/alb"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/aws"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// These are component tests of the ALB traffic router: the router is built
// here, with the way to Ingresses that the Rollout controller gives it, a
// cache that an informer fills and a client, and its methods are called as
// the Rollout controller calls them. The Ingresses it reads and patches are
// real objects in the test's namespace. The Rollout it works for is a value
// of the test; no controller reconciles anything here, and no load balancer
// controller of AWS is needed: only the objects are looked at.
//
// What the router decides for one Ingress (which annotations, which paths)
// is tested with values in rollout/trafficrouting/alb. These tests are about
// what only a cluster shows: the reads and the writes over all Ingresses of
// a Rollout, what the API server makes of the patches, an Ingress that is
// not there, and a write that is refused. What they stand for among the unit
// tests of that package is in test/migration-ledger.yaml.

// routerIngressClass is the class of the Ingresses of the component tests of
// the ALB and the nginx router. No controller has it. The ingress controller
// of Argo Rollouts acts on Ingresses of the classes alb and nginx. An
// ingress controller that the cluster runs, as k3s does, may take an Ingress
// without a class for its own and write to its status, which would be a
// write that these tests do not expect.
const routerIngressClass = "argo-rollouts-component-test"

// routerIngresses is the way to Ingresses that the Rollout controller gives
// its routers: the wrapper of utils/ingress, with an informer for the
// namespace of the test that has synced, and with the client given for the
// writes. The informer reads as the test does, whatever client the writes go
// through; tweak, if given, changes what it lists and watches.
func routerIngresses(s *fixtures.Test, writes kubernetes.Interface, tweak ...func(options *metav1.ListOptions)) *ingressutil.IngressWrap {
	s.T().Helper()
	options := []kubeinformers.SharedInformerOption{kubeinformers.WithNamespace(s.Namespace())}
	for i := range tweak {
		options = append(options, kubeinformers.WithTweakListOptions(tweak[i]))
	}
	factory := kubeinformers.NewSharedInformerFactoryWithOptions(s.KubeClient(), 0, options...)
	wrapper, err := ingressutil.NewIngressWrapper(ingressutil.IngressModeNetworking, writes, factory)
	require.NoError(s.T(), err)
	informer := wrapper.Informer()
	stop := make(chan struct{})
	s.T().Cleanup(func() { close(stop) })
	factory.Start(stop)
	require.True(s.T(), cache.WaitForCacheSync(stop, informer.HasSynced), "the informer for Ingresses did not sync")
	return wrapper
}

// ingressOnceCached returns the Ingress as the API server has it, once the
// cache of the wrapper has it so too. A router reads the cache: a call that
// is to see a write has to wait for the cache to have it. Nothing but the
// test and the router it calls writes to the Ingresses of these tests.
func ingressOnceCached(s *fixtures.Test, wrapper *ingressutil.IngressWrap, name string) *networkingv1.Ingress {
	s.T().Helper()
	ing := s.GetIngressByName(name)
	require.Eventually(s.T(), func() bool {
		cached, err := wrapper.GetCached(s.Namespace(), name)
		return err == nil && cached.GetObjectMeta().GetResourceVersion() == ing.ResourceVersion
	}, 30*time.Second, 50*time.Millisecond, "the cache does not get Ingress %s as the API server has it", name)
	return ing
}

// routerIngressVersions is the resourceVersion of each of these Ingresses:
// what tells whether a write that the API server refused left one changed.
// Whether a router sent a write at all is told by the writes of its client
// (fixtures.RecordingKubeClient): the API server stores nothing for a patch
// that changes nothing.
func routerIngressVersions(s *fixtures.Test, names ...string) []string {
	s.T().Helper()
	var versions []string
	for _, name := range names {
		versions = append(versions, name+" "+s.GetIngressByName(name).ResourceVersion)
	}
	return versions
}

// routerIngressAnnotations is the annotations of an Ingress without the one
// that kubectl leaves on what it applies.
func routerIngressAnnotations(ing *networkingv1.Ingress) map[string]string {
	annotations := map[string]string{}
	for key, value := range ing.Annotations {
		if key != "kubectl.kubernetes.io/last-applied-configuration" {
			annotations[key] = value
		}
	}
	return annotations
}

// routerIngressPaths lists the paths of an Ingress, one text per rule with
// the rule's paths in their order:
//
//	"/* ImplementationSpecific to header-route:use-annotation, /* ImplementationSpecific to stable:use-annotation"
func routerIngressPaths(ing *networkingv1.Ingress) []string {
	rules := []string{}
	for _, rule := range ing.Spec.Rules {
		text := ""
		if rule.Host != "" {
			text = "host " + rule.Host + ": "
		}
		if rule.HTTP == nil {
			rules = append(rules, text+"no http")
			continue
		}
		var paths []string
		for _, path := range rule.HTTP.Paths {
			pathType := "(no pathType)"
			if path.PathType != nil {
				pathType = string(*path.PathType)
			}
			backend := "(no service)"
			if service := path.Backend.Service; service != nil {
				backend = service.Name + ":" + service.Port.Name
				if service.Port.Number != 0 {
					backend = fmt.Sprintf("%s:%d", service.Name, service.Port.Number)
				}
			}
			paths = append(paths, fmt.Sprintf("%s %s to %s", path.Path, pathType, backend))
		}
		rules = append(rules, text+strings.Join(paths, ", "))
	}
	return rules
}

// albRouterIngress is the manifest of an Ingress as one for the AWS load
// balancer controller, with the class of these tests in place of alb: these
// annotations, and a rule for each list of Services, with a path "/*" to the
// port "use-annotation" of each Service of the list.
func albRouterIngress(name string, annotations map[string]string, rules ...[]string) string {
	manifest := fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  annotations:
    kubernetes.io/ingress.class: %s
`, name, routerIngressClass)
	keys := make([]string, 0, len(annotations))
	for key := range annotations {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		manifest += fmt.Sprintf("    %s: %q\n", key, annotations[key])
	}
	manifest += "spec:\n  rules:\n"
	for _, services := range rules {
		manifest += "  - http:\n      paths:\n"
		for _, service := range services {
			manifest += fmt.Sprintf(`      - path: /*
        pathType: ImplementationSpecific
        backend:
          service:
            name: %s
            port:
              name: use-annotation
`, service)
		}
	}
	return manifest
}

const (
	// albRouterAction and albRouterManaged are the two annotations that the
	// router writes for a weight, for a Rollout whose stable Service is
	// "stable".
	albRouterAction  = "alb.ingress.kubernetes.io/actions.stable"
	albRouterManaged = ingressutil.ManagedAnnotations
	// albRouterToStable is the path of albRouterIngress to the Service
	// "stable", as routerIngressPaths writes it.
	albRouterToStable = "/* ImplementationSpecific to stable:use-annotation"
)

// albRouterForward is the action that forwards the weight to the Service
// "canary" and the rest to "stable", on port 80.
func albRouterForward(weight int) string {
	return fmt.Sprintf(`{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary","ServicePort":"80","Weight":%d},{"ServiceName":"stable","ServicePort":"80","Weight":%d}]}}`, weight, 100-weight)
}

// albRouterRollout is the Rollout a router is built for: one with the
// Services "stable" and "canary" that routes with these Ingresses on port
// 80, with alb.ingress when it is one and alb.ingresses otherwise. It is
// not in the cluster.
func albRouterRollout(s *fixtures.Test, name string, ingresses []string, managedRoutes ...string) *rov1.Rollout {
	routing := &rov1.ALBTrafficRouting{ServicePort: 80}
	if len(ingresses) == 1 {
		routing.Ingress = ingresses[0]
	} else {
		routing.Ingresses = ingresses
	}
	ro := &rov1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace()},
		Spec: rov1.RolloutSpec{Strategy: rov1.RolloutStrategy{Canary: &rov1.CanaryStrategy{
			StableService:  "stable",
			CanaryService:  "canary",
			TrafficRouting: &rov1.RolloutTrafficRouting{ALB: routing},
		}}},
	}
	for _, route := range managedRoutes {
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, rov1.MangedRoutes{Name: route})
	}
	return ro
}

// newALBRouter builds the router for a Rollout as the Rollout controller
// does, with this way to Ingresses and a recorder that keeps the events.
func newALBRouter(t *testing.T, ro *rov1.Rollout, ingresses *ingressutil.IngressWrap, more ...func(cfg *alb.ReconcilerConfig)) (*alb.Reconciler, *fixtures.RecordedEvents) {
	t.Helper()
	events := &fixtures.RecordedEvents{}
	cfg := alb.ReconcilerConfig{
		Rollout:        ro,
		Recorder:       events,
		ControllerKind: rov1.SchemeGroupVersion.WithKind("Rollout"),
		IngressWrapper: ingresses,
		Status:         &ro.Status,
	}
	for _, change := range more {
		change(&cfg)
	}
	router, err := alb.NewReconciler(cfg)
	require.NoError(t, err)
	return router, events
}

// A weight goes into every Ingress of the Rollout, as the action between the
// canary and the stable Service and with the action listed as managed by the
// Rollout: one patch and one event each. When it is there already, nothing
// is written and nothing recorded. An Ingress that is not there is an error,
// and none is made; so is one whose list of what is managed cannot be read.
func TestALBRouterSetsTheWeightOnItsIngresses(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifests(albRouterIngress("first", nil, []string{"stable"}) + albRouterIngress("second", nil, []string{"stable"}))
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	ingressOnceCached(s, ingresses, "first")
	ingressOnceCached(s, ingresses, "second")
	const managed = `{"weights":["alb.ingress.kubernetes.io/actions.stable"]}`
	at := func(weight int) map[string]string {
		return map[string]string{
			"kubernetes.io/ingress.class": routerIngressClass,
			albRouterAction:               albRouterForward(weight),
			albRouterManaged:              managed,
		}
	}

	// A Rollout with one Ingress, which has no action yet.
	router, events := newALBRouter(t, albRouterRollout(s, "weights", []string{"first"}), ingresses)
	require.NoError(t, router.SetWeight(10))
	first := ingressOnceCached(s, ingresses, "first")
	assert.Equal(t, at(10), routerIngressAnnotations(first))
	assert.Equal(t, []string{albRouterToStable}, routerIngressPaths(first))
	assert.Equal(t, []string{"Normal PatchingALBIngress: Updating Ingress `first` to desiredWeight '10'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/first"}, writes.Take())

	// The same weight again: nothing is sent.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, writes.Take(), "an Ingress that had the weight was written")
	assert.Empty(t, events.Take())

	// Another weight.
	require.NoError(t, router.SetWeight(25))
	assert.Equal(t, at(25), routerIngressAnnotations(ingressOnceCached(s, ingresses, "first")))
	assert.Equal(t, []string{"Normal PatchingALBIngress: Updating Ingress `first` to desiredWeight '25'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/first"}, writes.Take())

	// A Rollout with both Ingresses, one at another weight and one without an action: both get the
	// weight, in the order the Rollout names them.
	router, events = newALBRouter(t, albRouterRollout(s, "weights", []string{"second", "first"}), ingresses)
	require.NoError(t, router.SetWeight(40))
	assert.Equal(t, at(40), routerIngressAnnotations(ingressOnceCached(s, ingresses, "first")))
	assert.Equal(t, at(40), routerIngressAnnotations(ingressOnceCached(s, ingresses, "second")))
	assert.Equal(t, []string{
		"Normal PatchingALBIngress: Updating Ingress `second` to desiredWeight '40'",
		"Normal PatchingALBIngress: Updating Ingress `first` to desiredWeight '40'",
	}, events.Take())
	assert.Equal(t, []string{"patch ingresses/second", "patch ingresses/first"}, writes.Take())

	// The same weight again: nothing is sent.
	require.NoError(t, router.SetWeight(40))
	assert.Empty(t, writes.Take(), "an Ingress that had the weight was written")
	assert.Empty(t, events.Take())

	// The first Ingress of the Rollout is not there: an error, and the one after it is not written.
	router, events = newALBRouter(t, albRouterRollout(s, "weights", []string{"missing", "first"}), ingresses)
	err := router.SetWeight(50)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, writes.Take(), "an Ingress was written")
	assert.Empty(t, events.Take())

	// The second Ingress of the Rollout is not there. What the code does: the first one has the new
	// weight by the time the second is found to be missing.
	router, events = newALBRouter(t, albRouterRollout(s, "weights", []string{"first", "missing"}), ingresses)
	err = router.SetWeight(50)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Equal(t, at(50), routerIngressAnnotations(s.GetIngressByName("first")))
	assert.Equal(t, []string{"Normal PatchingALBIngress: Updating Ingress `first` to desiredWeight '50'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/first"}, writes.Take())
	assert.Nil(t, s.FindIngress("missing"), "the Ingress that was missing was made")

	// An Ingress whose list of what is managed cannot be read: the error of reading it, and neither it
	// nor the Ingress after it is written.
	s.ApplyManifests(albRouterIngress("unreadable", map[string]string{albRouterManaged: "test"}, []string{"stable"}))
	ingressOnceCached(s, ingresses, "unreadable")
	router, events = newALBRouter(t, albRouterRollout(s, "weights", []string{"unreadable", "second"}), ingresses)
	require.EqualError(t, router.SetWeight(60), "invalid character 'e' in literal true (expecting 'r')")
	assert.Empty(t, writes.Take(), "an Ingress was written")
	assert.Empty(t, events.Take())
}

// Each Ingress of a Rollout has to get the weight, whatever the Ingresses
// before it have: one that has the weight already is no reason to leave the
// next one as it is.
func TestALBRouterSetsTheWeightOnAnIngressAfterOneThatHasIt(t *testing.T) {
	fixtures.KnownFailure(t, "with several ALB Ingresses, setting a weight ends at the first Ingress that has the weight already: an Ingress after it keeps the weight it had (test/migration-reports/fix-plans/alb-ingress-after-an-unchanged-one-not-written.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifests(albRouterIngress("first", nil, []string{"stable"}) + albRouterIngress("second", nil, []string{"stable"}))
	ingresses := routerIngresses(s, s.KubeClient())
	ingressOnceCached(s, ingresses, "first")
	ingressOnceCached(s, ingresses, "second")

	// Both at 5; then the first alone at 10, as when the patch of the second had failed.
	router, _ := newALBRouter(t, albRouterRollout(s, "weights", []string{"first", "second"}), ingresses)
	require.NoError(t, router.SetWeight(5))
	ingressOnceCached(s, ingresses, "first")
	ingressOnceCached(s, ingresses, "second")
	firstOnly, _ := newALBRouter(t, albRouterRollout(s, "weights", []string{"first"}), ingresses)
	require.NoError(t, firstOnly.SetWeight(10))
	ingressOnceCached(s, ingresses, "first")
	require.Equal(t, albRouterForward(5), s.GetIngressByName("second").Annotations[albRouterAction])

	require.NoError(t, router.SetWeight(10))
	assert.Equal(t, albRouterForward(10), s.GetIngressByName("first").Annotations[albRouterAction])
	assert.Equal(t, albRouterForward(10), s.GetIngressByName("second").Annotations[albRouterAction],
		"the second Ingress of the Rollout was left at the weight it had")
}

// A header route is three things in each Ingress of the Rollout: an action
// that forwards to the canary Service, a condition with the headers, and a
// path to the action before the paths that were there. The API server takes
// the patch that adds them and the one that takes them away again, by a step
// without a match or by the removal of the managed routes; a call that finds
// things as it wants them writes nothing.
func TestALBRouterWritesAndRemovesAHeaderRoute(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifests(albRouterIngress("first", nil, []string{"stable"}) + albRouterIngress("second", nil, []string{"stable"}))
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	ingressOnceCached(s, ingresses, "first")
	ingressOnceCached(s, ingresses, "second")
	bothPatched := []string{"patch ingresses/first", "patch ingresses/second"}
	const (
		headerAction    = "alb.ingress.kubernetes.io/actions.header-route"
		headerCondition = "alb.ingress.kubernetes.io/conditions.header-route"
		toHeaderRoute   = "/* ImplementationSpecific to header-route:use-annotation"
		toCanary        = `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary","ServicePort":"80","Weight":100}]}}`
		chrome          = `[{"field":"http-header","httpHeaderConfig":{"httpHeaderName":"Agent","values":["Chrome"]}}]`
	)
	withWeight := map[string]string{
		"kubernetes.io/ingress.class": routerIngressClass,
		albRouterAction:               albRouterForward(10),
		albRouterManaged:              `{"routes":["alb.ingress.kubernetes.io/actions.stable"]}`,
	}
	withRoute := map[string]string{
		"kubernetes.io/ingress.class": routerIngressClass,
		albRouterAction:               albRouterForward(10),
		headerAction:                  toCanary,
		headerCondition:               chrome,
		albRouterManaged:              `{"routes":["alb.ingress.kubernetes.io/actions.stable","alb.ingress.kubernetes.io/actions.header-route","alb.ingress.kubernetes.io/conditions.header-route"]}`,
	}
	step := &rov1.SetHeaderRoute{Name: "header-route", Match: []rov1.HeaderRoutingMatch{{HeaderName: "Agent", HeaderValue: &rov1.StringMatch{Exact: "Chrome"}}}}
	noMatch := &rov1.SetHeaderRoute{Name: "header-route"}
	cached := func() (*networkingv1.Ingress, *networkingv1.Ingress) {
		return ingressOnceCached(s, ingresses, "first"), ingressOnceCached(s, ingresses, "second")
	}
	// routeEvents checks that one event was recorded for each Ingress, in the order of the Rollout. What
	// the code does: the text of the event ends with the step printed as a number, which is no text
	// anyone can read and has an address in it; only its beginning is compared.
	routeEvents := func(events []string) {
		t.Helper()
		if assert.Len(t, events, 2) {
			assert.True(t, strings.HasPrefix(events[0], "Normal PatchingALBIngress: Updating Ingress `first` to headerRoute '"), events[0])
			assert.True(t, strings.HasPrefix(events[1], "Normal PatchingALBIngress: Updating Ingress `second` to headerRoute '"), events[1])
		}
	}

	router, events := newALBRouter(t, albRouterRollout(s, "routes", []string{"first", "second"}, "header-route"), ingresses)
	require.NoError(t, router.SetWeight(10))
	first, second := cached()
	require.Equal(t, withWeight, routerIngressAnnotations(first))
	require.Equal(t, withWeight, routerIngressAnnotations(second))
	events.Take()
	assert.Equal(t, bothPatched, writes.Take())

	// The removal of the managed routes, as the controller asks for it in every pass over a Rollout
	// that is not updating: there is no route, and nothing is sent.
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take(), "an Ingress without a route was written")
	assert.Empty(t, events.Take())

	// The step.
	require.NoError(t, router.SetHeaderRoute(step))
	first, second = cached()
	for _, ing := range []*networkingv1.Ingress{first, second} {
		assert.Equal(t, withRoute, routerIngressAnnotations(ing), ing.Name)
		assert.Equal(t, []string{toHeaderRoute + ", " + albRouterToStable}, routerIngressPaths(ing), ing.Name)
	}
	routeEvents(events.Take())
	assert.Equal(t, bothPatched, writes.Take())

	// The step again: nothing is sent.
	require.NoError(t, router.SetHeaderRoute(step))
	assert.Empty(t, writes.Take(), "an Ingress that had the route was written")
	assert.Empty(t, events.Take())

	// A weight leaves the route as it is.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, writes.Take(), "an Ingress that had the weight was written")
	events.Take()

	// The step without a match takes the route out.
	require.NoError(t, router.SetHeaderRoute(noMatch))
	first, second = cached()
	for _, ing := range []*networkingv1.Ingress{first, second} {
		assert.Equal(t, withWeight, routerIngressAnnotations(ing), ing.Name)
		assert.Equal(t, []string{albRouterToStable}, routerIngressPaths(ing), ing.Name)
	}
	routeEvents(events.Take())
	assert.Equal(t, bothPatched, writes.Take())

	// The route once more, and the removal of the managed routes takes it out.
	require.NoError(t, router.SetHeaderRoute(step))
	cached()
	events.Take()
	writes.Take()
	require.NoError(t, router.RemoveManagedRoutes())
	first, second = cached()
	for _, ing := range []*networkingv1.Ingress{first, second} {
		assert.Equal(t, withWeight, routerIngressAnnotations(ing), ing.Name)
		assert.Equal(t, []string{albRouterToStable}, routerIngressPaths(ing), ing.Name)
	}
	assert.Equal(t, []string{
		"Normal PatchingALBIngress: Updating Ingress `first` removing managed routes",
		"Normal PatchingALBIngress: Updating Ingress `second` removing managed routes",
	}, events.Take())
	assert.Equal(t, bothPatched, writes.Take())

	// The removal again: nothing is sent.
	require.NoError(t, router.RemoveManagedRoutes())
	assert.Empty(t, writes.Take(), "an Ingress without a route was written")
	assert.Empty(t, events.Take())

	// An Ingress that is not there is an error for the step and for the removal.
	router, events = newALBRouter(t, albRouterRollout(s, "routes", []string{"missing"}, "header-route"), ingresses)
	err := router.SetHeaderRoute(step)
	assert.True(t, k8serrors.IsNotFound(err), "the step: not a NotFound error: %v", err)
	err = router.RemoveManagedRoutes()
	assert.True(t, k8serrors.IsNotFound(err), "the removal: not a NotFound error: %v", err)
	// And for a weight: this Rollout names its Ingress in alb.ingress, the others of these tests that
	// have an error from SetWeight name theirs in alb.ingresses.
	err = router.SetWeight(10)
	assert.True(t, k8serrors.IsNotFound(err), "the weight: not a NotFound error: %v", err)
	assert.Empty(t, events.Take())
	assert.Empty(t, writes.Take())

	// An Ingress whose list of what is managed cannot be read: the step and the removal return the
	// error of reading it, and neither it nor the Ingress after it is written.
	const unreadable = "invalid character 'e' in literal true (expecting 'r')"
	s.ApplyManifests(albRouterIngress("unreadable", map[string]string{albRouterManaged: "test"}, []string{"stable"}))
	ingressOnceCached(s, ingresses, "unreadable")
	router, events = newALBRouter(t, albRouterRollout(s, "routes", []string{"unreadable", "first"}, "header-route"), ingresses)
	require.EqualError(t, router.SetHeaderRoute(step), unreadable)
	require.EqualError(t, router.RemoveManagedRoutes(), unreadable)
	assert.Empty(t, events.Take())
	assert.Empty(t, writes.Take(), "an Ingress was written")
}

// A patch that the API server refuses is an error that names the Ingress and
// has the refusal in it, and it ends the call: the Ingresses after it are
// not patched. Two refusals are made here for real: a client that may not
// patch Ingresses, and a patch that would leave a rule without paths.
func TestALBRouterPatchThatIsRefused(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const (
		headerAction    = "alb.ingress.kubernetes.io/actions.header-route"
		headerCondition = "alb.ingress.kubernetes.io/conditions.header-route"
		toCanary        = `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary","ServicePort":"80","Weight":100}]}}`
		chrome          = `[{"field":"http-header","httpHeaderConfig":{"httpHeaderName":"Agent","values":["Chrome"]}}]`
	)
	s.ApplyManifests(albRouterIngress("first", nil, []string{"stable"}) + albRouterIngress("second", nil, []string{"stable"}) +
		// An Ingress as nobody but a person makes it: the path of the header route is the only one of
		// a rule of its own.
		albRouterIngress("odd", map[string]string{
			albRouterAction:  albRouterForward(10),
			headerAction:     toCanary,
			headerCondition:  chrome,
			albRouterManaged: `{"refused":["alb.ingress.kubernetes.io/actions.stable","alb.ingress.kubernetes.io/actions.header-route","alb.ingress.kubernetes.io/conditions.header-route"]}`,
		}, []string{"stable"}, []string{"header-route"}))

	// The router may read, by its cache, and may not write.
	mayNotWrite := routerIngresses(s, s.KubeClientAs("alb-router-nobody"))
	for _, name := range []string{"first", "second", "odd"} {
		ingressOnceCached(s, mayNotWrite, name)
	}
	written := routerIngressVersions(s, "first", "second", "odd")
	router, events := newALBRouter(t, albRouterRollout(s, "refused", []string{"first", "second"}, "header-route"), mayNotWrite)

	err := router.SetWeight(10)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error patching alb ingress `first`: ingresses.networking.k8s.io \"first\" is forbidden: "), err.Error())
	// What the code does: the event that says the Ingress is updated is recorded before the patch is
	// sent, so it is there for a patch that was refused. There is none for the second Ingress, which the
	// call did not get to.
	assert.Equal(t, []string{"Normal PatchingALBIngress: Updating Ingress `first` to desiredWeight '10'"}, events.Take())

	err = router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "header-route", Match: []rov1.HeaderRoutingMatch{{HeaderName: "Agent", HeaderValue: &rov1.StringMatch{Exact: "Chrome"}}}})
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error patching alb ingress `first`: ingresses.networking.k8s.io \"first\" is forbidden: "), err.Error())
	assert.Len(t, events.Take(), 1)

	oddRouter, oddEvents := newALBRouter(t, albRouterRollout(s, "refused", []string{"odd", "first"}, "header-route"), mayNotWrite)
	err = oddRouter.RemoveManagedRoutes()
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error patching alb ingress `odd`: ingresses.networking.k8s.io \"odd\" is forbidden: "), err.Error())
	assert.Equal(t, []string{"Normal PatchingALBIngress: Updating Ingress `odd` removing managed routes"}, oddEvents.Take())
	assert.Equal(t, written, routerIngressVersions(s, "first", "second", "odd"), "an Ingress was written")

	// A router that may write. What the code does: taking the route out of the odd Ingress leaves its
	// second rule without paths, and the API server does not take an Ingress with such a rule. The
	// Ingress stays as it is, with the route.
	client, writes := s.RecordingKubeClient()
	mayWrite := routerIngresses(s, client)
	ingressOnceCached(s, mayWrite, "odd")
	oddRouter, oddEvents = newALBRouter(t, albRouterRollout(s, "refused", []string{"odd", "first"}, "header-route"), mayWrite)
	for what, call := range map[string]func() error{
		"the removal of the managed routes": oddRouter.RemoveManagedRoutes,
		"the step without a match":          func() error { return oddRouter.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "header-route"}) },
	} {
		err = call()
		if assert.Error(t, err, what) {
			assert.True(t, strings.HasPrefix(err.Error(), "error patching alb ingress `odd`: Ingress.networking.k8s.io \"odd\" is invalid: "), "%s: %v", what, err)
			assert.Contains(t, err.Error(), "spec.rules[1].http.paths", what)
		}
		assert.Len(t, oddEvents.Take(), 1, what)
		assert.Equal(t, []string{"patch ingresses/odd -> 422"}, writes.Take(), what)
	}
	assert.Equal(t, written, routerIngressVersions(s, "first", "second", "odd"), "an Ingress was written")
}

// An Ingress may have no annotation at all: its class can be given in its
// spec. A Rollout with managed routes has to be able to work with such an
// Ingress: the removal of the managed routes, which the controller asks for
// before it sets a weight, finds nothing to remove, and the weight is set.
func TestALBRouterWorksWithAnIngressWithoutAnnotations(t *testing.T) {
	fixtures.KnownFailure(t, "for an Ingress without any annotation, the ALB router panics when it removes managed routes or sets a header route (assignment to entry in nil map), so a Rollout with managedRoutes never sets a weight on it (test/migration-reports/fix-plans/alb-ingress-without-annotations-panics.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	// kubectl apply would leave an annotation of its own on the Ingress.
	implementationSpecific := networkingv1.PathTypeImplementationSpecific
	_, err := s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Create(context.Background(), &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "bare", Namespace: s.Namespace()},
		Spec: networkingv1.IngressSpec{
			IngressClassName: ptr.To(routerIngressClass),
			Rules: []networkingv1.IngressRule{{IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
				Paths: []networkingv1.HTTPIngressPath{{
					Path:     "/*",
					PathType: &implementationSpecific,
					Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
						Name: "stable",
						Port: networkingv1.ServiceBackendPort{Name: "use-annotation"},
					}},
				}},
			}}}},
		},
	}, metav1.CreateOptions{})
	require.NoError(t, err)
	ingresses := routerIngresses(s, s.KubeClient())
	bare := ingressOnceCached(s, ingresses, "bare")
	require.Empty(t, bare.Annotations, "the Ingress got an annotation from somewhere")

	router, _ := newALBRouter(t, albRouterRollout(s, "bare", []string{"bare"}, "header-route"), ingresses)
	require.NotPanics(t, func() { err = router.RemoveManagedRoutes() }, "the removal of the managed routes")
	require.NoError(t, err)
	require.NoError(t, router.SetWeight(10))
	bare = ingressOnceCached(s, ingresses, "bare")
	assert.Equal(t, albRouterForward(10), bare.Annotations[albRouterAction])

	require.NotPanics(t, func() {
		err = router.SetHeaderRoute(&rov1.SetHeaderRoute{Name: "header-route", Match: []rov1.HeaderRoutingMatch{{HeaderName: "Agent", HeaderValue: &rov1.StringMatch{Exact: "Chrome"}}}})
	}, "the header route")
	require.NoError(t, err)
}

// albRouterAWS is AWS for the test of the verification: the load balancers
// it has by DNS name, and the target groups of each by its ARN. asked counts
// the questions it was asked. With fails, the question for a load balancer
// is answered with that error.
type albRouterAWS struct {
	loadBalancers map[string]*elbv2types.LoadBalancer
	targetGroups  map[string][]aws.TargetGroupMeta
	asked         int
	fails         error
}

func (a *albRouterAWS) FindLoadBalancerByDNSName(_ context.Context, dnsName string) (*elbv2types.LoadBalancer, error) {
	a.asked++
	if a.fails != nil {
		return nil, a.fails
	}
	return a.loadBalancers[dnsName], nil
}

func (a *albRouterAWS) GetTargetGroupMetadata(_ context.Context, loadBalancerARN string) ([]aws.TargetGroupMeta, error) {
	a.asked++
	return a.targetGroups[loadBalancerARN], nil
}

func (a *albRouterAWS) GetTargetGroupHealth(_ context.Context, _ string) ([]elbv2types.TargetHealthDescription, error) {
	a.asked++
	return nil, nil
}

// add gives AWS a load balancer for an Ingress of the test, with a target
// group for its canary Service that has this weight and one for its stable
// Service, tagged as the AWS load balancer controller tags them.
func (a *albRouterAWS) add(s *fixtures.Test, ingress string, canaryWeight int32) {
	arn := albRouterLoadBalancerARN(ingress)
	a.loadBalancers[albRouterHostname(ingress)] = &elbv2types.LoadBalancer{
		LoadBalancerName: ptr.To("lb-of-" + ingress),
		LoadBalancerArn:  ptr.To(arn),
		DNSName:          ptr.To(albRouterHostname(ingress)),
	}
	a.targetGroups[arn] = []aws.TargetGroupMeta{
		albRouterTargetGroup(s, ingress, "canary", canaryWeight),
		albRouterTargetGroup(s, ingress, "stable", 100-canaryWeight),
	}
}

// addGroup gives the load balancer of an Ingress one more target group, for
// this Service at this weight: what the AWS load balancer controller makes
// for a Service of an experiment that the action of the Ingress names.
func (a *albRouterAWS) addGroup(s *fixtures.Test, ingress, service string, weight int32) {
	arn := albRouterLoadBalancerARN(ingress)
	a.targetGroups[arn] = append(a.targetGroups[arn], albRouterTargetGroup(s, ingress, service, weight))
}

// albRouterLoadBalancerARN is the ARN that the test gives the load balancer
// of an Ingress.
func albRouterLoadBalancerARN(ingress string) string {
	return "arn:aws:elasticloadbalancing:us-east-2:123456789012:loadbalancer/app/lb-of-" + ingress + "/1234567890123456"
}

// albRouterTargetGroup is the target group of a Service at the load balancer
// of an Ingress, at this weight, tagged as the AWS load balancer controller
// tags it.
func albRouterTargetGroup(s *fixtures.Test, ingress, service string, weight int32) aws.TargetGroupMeta {
	name := service + "-of-" + ingress
	return aws.TargetGroupMeta{
		TargetGroup: elbv2types.TargetGroup{
			TargetGroupName: ptr.To(name),
			TargetGroupArn:  ptr.To("arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/" + name + "/1234567890123456"),
		},
		Weight: ptr.To(weight),
		Tags:   map[string]string{"ingress.k8s.aws/resource": fmt.Sprintf("%s/%s-%s:80", s.Namespace(), ingress, service)},
	}
}

// albRouterHostname is the hostname that the test gives the load balancer of
// an Ingress.
func albRouterHostname(ingress string) string {
	return "lb-of-" + ingress + "-123456.us-west-2.elb.amazonaws.com"
}

// albRouterFound is what the status of a Rollout says about the load
// balancer of an Ingress and its two target groups once the router has found
// them at albRouterAWS.
func albRouterFound(ingress string) rov1.ALBStatus {
	ref := func(kind, name string) rov1.AwsResourceRef {
		return rov1.AwsResourceRef{
			Name:     name,
			ARN:      "arn:aws:elasticloadbalancing:us-east-2:123456789012:" + kind + "/" + name + "/1234567890123456",
			FullName: name + "/1234567890123456",
		}
	}
	lb := ref("loadbalancer/app", "lb-of-"+ingress)
	return rov1.ALBStatus{
		Ingress:           ingress,
		LoadBalancer:      lb,
		CanaryTargetGroup: ref("targetgroup", "canary-of-"+ingress),
		StableTargetGroup: ref("targetgroup", "stable-of-"+ingress),
	}
}

// The verification of weights reads the hostname of each Ingress's load
// balancer from the status of the Ingress, as the cache has it, asks AWS for
// the load balancer and its target groups, writes them into the status of
// the Rollout, and says whether the canary's target group of every Ingress
// has the weight. AWS is a value of the test; the Ingresses and their status
// are real.
func TestALBRouterVerifiesTheWeightsOfItsIngresses(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifests(albRouterIngress("first", nil, []string{"stable"}) + albRouterIngress("second", nil, []string{"stable"}))
	ingresses := routerIngresses(s, s.KubeClient())
	// The load balancer controller of AWS writes the hostname into the status of an Ingress.
	for _, name := range []string{"first", "second"} {
		ing := s.GetIngressByName(name)
		ing.Status.LoadBalancer.Ingress = []networkingv1.IngressLoadBalancerIngress{{Hostname: albRouterHostname(name)}}
		_, err := s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).UpdateStatus(context.Background(), ing, metav1.UpdateOptions{})
		require.NoError(t, err)
		ingressOnceCached(s, ingresses, name)
	}
	// verifying is a Rollout in the middle of an update, at a setWeight step, which is when weights are
	// verified, and the router for it, with verification switched on and with this AWS.
	verifying := func(names []string, at *albRouterAWS) (*alb.Reconciler, *rov1.RolloutStatus, *fixtures.RecordedEvents) {
		ro := albRouterRollout(s, "verify", names)
		ro.Spec.Strategy.Canary.Steps = []rov1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &rov1.RolloutPause{}}}
		ro.Status.StableRS = "abc123"
		ro.Status.CurrentPodHash = "def456"
		ro.Status.CurrentStepIndex = ptr.To[int32](0)
		status := &rov1.RolloutStatus{}
		router, events := newALBRouter(t, ro, ingresses, func(cfg *alb.ReconcilerConfig) {
			cfg.Status = status
			cfg.VerifyWeight = ptr.To(true)
			cfg.AWS = at
		})
		return router, status, events
	}
	canaryVerified := func(ingress string, weight int) string {
		return fmt.Sprintf("Normal TargetGroupVerified: Service canary (TargetGroup arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/canary-of-%s/1234567890123456) verified: canary weight %d set", ingress, weight)
	}

	// AWS has no load balancer of that hostname.
	atAWS := &albRouterAWS{loadBalancers: map[string]*elbv2types.LoadBalancer{}, targetGroups: map[string][]aws.TargetGroupMeta{}}
	router, status, events := verifying([]string{"first"}, atAWS)
	verified, err := router.VerifyWeight(10)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, rov1.RolloutStatus{ALB: &rov1.ALBStatus{}, ALBs: []rov1.ALBStatus{{}}}, *status)
	assert.Equal(t, []string{"Warning LoadBalancerNotFound: Failed to find load balancer: " + albRouterHostname("first")}, events.Take())

	// One Ingress, its canary at the weight.
	atAWS.add(s, "first", 10)
	router, status, events = verifying([]string{"first"}, atAWS)
	verified, err = router.VerifyWeight(10)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.True(t, *verified)
	assert.Equal(t, rov1.RolloutStatus{ALB: ptr.To(albRouterFound("first")), ALBs: []rov1.ALBStatus{albRouterFound("first")}}, *status)
	assert.Equal(t, []string{canaryVerified("first", 10)}, events.Take())

	// Two Ingresses, each with its load balancer, both canaries at the weight. status.alb, which has
	// room for one load balancer, has the one of the Ingress that came last.
	atAWS.add(s, "second", 10)
	router, status, events = verifying([]string{"first", "second"}, atAWS)
	verified, err = router.VerifyWeight(10)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.True(t, *verified)
	assert.Equal(t, rov1.RolloutStatus{ALB: ptr.To(albRouterFound("second")), ALBs: []rov1.ALBStatus{albRouterFound("first"), albRouterFound("second")}}, *status)
	assert.Equal(t, []string{canaryVerified("first", 10), canaryVerified("second", 10)}, events.Take())

	// Two Ingresses, the canary of the second at another weight.
	atAWS.add(s, "second", 20)
	router, status, events = verifying([]string{"first", "second"}, atAWS)
	verified, err = router.VerifyWeight(10)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, rov1.RolloutStatus{ALB: ptr.To(albRouterFound("second")), ALBs: []rov1.ALBStatus{albRouterFound("first"), albRouterFound("second")}}, *status)
	assert.Equal(t, []string{
		canaryVerified("first", 10),
		"Warning TargetGroupUnverified: Service canary (TargetGroup arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/canary-of-second/1234567890123456) not verified: canary weight 10 not yet set (current: 20)",
	}, events.Take())

	// The second Ingress of the Rollout is not there: not verified, with the error. What the code does:
	// AWS has been asked about the first by then, and the status has what was found.
	router, status, events = verifying([]string{"first", "missing"}, atAWS)
	verified, err = router.VerifyWeight(10)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, rov1.RolloutStatus{ALB: ptr.To(albRouterFound("first")), ALBs: []rov1.ALBStatus{albRouterFound("first"), {}}}, *status)
	assert.Equal(t, []string{canaryVerified("first", 10)}, events.Take())

	// The Service of an experiment is verified with the canary: its target group has to be there and at
	// its weight.
	experiment := rov1.WeightDestination{ServiceName: "experiment", Weight: 5}
	experimentGroup := "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/experiment-of-%s/1234567890123456"
	experimentVerified := func(ingress string) string {
		return fmt.Sprintf("Normal TargetGroupVerified: Service experiment (TargetGroup "+experimentGroup+") verified: canary weight 5 set", ingress)
	}
	withExperiment := func(experimentWeights map[string]int32) *albRouterAWS {
		at := &albRouterAWS{loadBalancers: map[string]*elbv2types.LoadBalancer{}, targetGroups: map[string][]aws.TargetGroupMeta{}}
		for _, ingress := range []string{"first", "second"} {
			at.add(s, ingress, 10)
			if weight, ok := experimentWeights[ingress]; ok {
				at.addGroup(s, ingress, "experiment", weight)
			}
		}
		return at
	}
	// AWS has no target group for it.
	router, _, events = verifying([]string{"first"}, withExperiment(nil))
	verified, err = router.VerifyWeight(10, experiment)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, []string{canaryVerified("first", 10)}, events.Take())
	// Its target group is at another weight.
	router, _, events = verifying([]string{"first"}, withExperiment(map[string]int32{"first": 20}))
	verified, err = router.VerifyWeight(10, experiment)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, []string{
		canaryVerified("first", 10),
		fmt.Sprintf("Warning TargetGroupUnverified: Service experiment (TargetGroup "+experimentGroup+") not verified: canary weight 5 not yet set (current: 20)", "first"),
	}, events.Take())
	// It is at its weight.
	router, _, events = verifying([]string{"first"}, withExperiment(map[string]int32{"first": 5}))
	verified, err = router.VerifyWeight(10, experiment)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.True(t, *verified)
	assert.Equal(t, []string{canaryVerified("first", 10), experimentVerified("first")}, events.Take())
	// Two Ingresses, and at each load balancer the canary and the experiment at their weights. What the
	// code does: that is not verified. Four weights are found as asked for, and the verdict wants as
	// many as there are Ingresses and experiment Services together, which is three
	// (test/migration-reports/fix-plans/alb-weights-verified-by-a-count-that-does-not-fit.md).
	router, _, events = verifying([]string{"first", "second"}, withExperiment(map[string]int32{"first": 5, "second": 5}))
	verified, err = router.VerifyWeight(10, experiment)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, []string{
		canaryVerified("first", 10), experimentVerified("first"),
		canaryVerified("second", 10), experimentVerified("second"),
	}, events.Take())
	// And with the experiment's target group of the second at another weight it is verified.
	router, _, _ = verifying([]string{"first", "second"}, withExperiment(map[string]int32{"first": 5, "second": 20}))
	verified, err = router.VerifyWeight(10, experiment)
	require.NoError(t, err)
	require.NotNil(t, verified)
	assert.True(t, *verified)

	// AWS answers with an error: not verified, with that error and an event that has it, and AWS is not
	// asked about the Ingress after it.
	failing := &albRouterAWS{fails: errors.New("Throttling: Rate exceeded")}
	router, _, events = verifying([]string{"first", "second"}, failing)
	verified, err = router.VerifyWeight(10)
	require.EqualError(t, err, "Throttling: Rate exceeded")
	require.NotNil(t, verified)
	assert.False(t, *verified)
	assert.Equal(t, []string{"Warning TargetGroupVerifyError: Failed to verify Service canary (TargetGroup unknown): Throttling: Rate exceeded"}, events.Take())
	assert.Equal(t, 1, failing.asked, "AWS was asked again after it had answered with an error")

	// Verification switched off: there is no answer, AWS is not asked, and what the status had about
	// load balancers is cleared.
	notAsked := &albRouterAWS{}
	status = &rov1.RolloutStatus{ALB: ptr.To(albRouterFound("first")), ALBs: []rov1.ALBStatus{albRouterFound("first")}}
	router, events = newALBRouter(t, albRouterRollout(s, "verify", []string{"first"}), ingresses, func(cfg *alb.ReconcilerConfig) {
		cfg.Status = status
		cfg.VerifyWeight = ptr.To(false)
		cfg.AWS = notAsked
	})
	verified, err = router.VerifyWeight(10)
	require.NoError(t, err)
	assert.Nil(t, verified)
	assert.Equal(t, rov1.RolloutStatus{}, *status)
	assert.Empty(t, events.Take())
	assert.Zero(t, notAsked.asked, "AWS was asked although verification is switched off")

	// The verification writes to no Ingress: the status of the first is as the test left it.
	text, err := json.Marshal(s.GetIngressByName("first").Status.LoadBalancer.Ingress)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"hostname":"`+albRouterHostname("first")+`"}]`, string(text))
}
