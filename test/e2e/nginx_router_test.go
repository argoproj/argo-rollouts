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
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/nginx"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// These are component tests of the nginx traffic router: the router is
// built here, with the way to Ingresses that the Rollout controller gives
// it, a cache that an informer fills and a client, and SetWeight is called
// as the Rollout controller calls it. The stable Ingresses it reads and the
// canary Ingresses it makes and patches are real objects in the test's
// namespace. The Rollout it works for is stored, because the canary Ingress
// is owned by it, as a Rollout of another controller: neither the controller
// of the e2e tests nor an nginx ingress controller does anything here.
//
// What the canary Ingress has to be like, and the patch that makes it so,
// are tested with values in rollout/trafficrouting/nginx. These tests are
// about what only a cluster shows: the reads, the create and the patches
// over all stable Ingresses of a Rollout, what the API server makes of them,
// a cache that is behind, and a write that is refused. What they stand for
// among the unit tests of that package is in test/migration-ledger.yaml.

const (
	nginxRouterCanary = "nginx.ingress.kubernetes.io/canary"
	nginxRouterWeight = "nginx.ingress.kubernetes.io/canary-weight"
)

// nginxRouterStableIngress is the manifest of a stable Ingress: a path "/"
// to port 80 of the Service "stable", with the class of these tests in
// place of nginx.
func nginxRouterStableIngress(name string) string {
	return fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  annotations:
    kubernetes.io/ingress.class: %s
    nginx.ingress.kubernetes.io/proxy-body-size: 8m
spec:
  rules:
  - host: %s.example.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: stable
            port:
              number: 80
`, name, routerIngressClass, name)
}

// nginxRouterRollout stores a Rollout with the Services "stable" and
// "canary" that routes with these stable Ingresses, with nginx.stableIngress
// when it is one and nginx.stableIngresses otherwise, and returns it as it
// is stored. It is stored as the Rollout of another controller, with no
// replicas: the controller of the e2e tests does not look at it.
func nginxRouterRollout(s *fixtures.Test, name string, stableIngresses ...string) *rov1.Rollout {
	s.T().Helper()
	routing := "stableIngress: " + stableIngresses[0]
	if len(stableIngresses) > 1 {
		routing = "stableIngresses: [" + strings.Join(stableIngresses, ", ") + "]"
	}
	s.ApplyManifestsOfAnotherInstance(fmt.Sprintf(`
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 0
  selector:
    matchLabels:
      app: %[1]s
  strategy:
    canary:
      stableService: stable
      canaryService: canary
      trafficRouting:
        nginx:
          %[2]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
`, name, routing))
	ro, err := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	return ro
}

// newNginxRouter builds the router for a Rollout as the Rollout controller
// does, with this way to Ingresses and a recorder that keeps the events.
func newNginxRouter(ro *rov1.Rollout, ingresses *ingressutil.IngressWrap) (*nginx.Reconciler, *fixtures.RecordedEvents) {
	events := &fixtures.RecordedEvents{}
	return nginx.NewReconciler(nginx.ReconcilerConfig{
		Rollout:        ro,
		Recorder:       events,
		ControllerKind: rov1.SchemeGroupVersion.WithKind("Rollout"),
		IngressWrapper: ingresses,
	}), events
}

// nginxRouterOwner is the owner reference that the router gives a canary
// Ingress: the Rollout, as its controller.
func nginxRouterOwner(ro *rov1.Rollout) []metav1.OwnerReference {
	return []metav1.OwnerReference{{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "Rollout",
		Name:               ro.Name,
		UID:                ro.UID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}}
}

// For a stable Ingress without a canary Ingress the router makes one: the
// rules of the stable Ingress with the canary Service behind them, the class
// of the stable Ingress, the two canary annotations with the weight, and the
// Rollout as its owner. From then on it patches it: for another weight, and
// for a change to the stable Ingress. When the canary Ingress is as wanted,
// nothing is written. A stable Ingress that is not there, or that does not
// send to the stable Service, is an error, and nothing is made.
func TestNginxRouterMakesAndPatchesItsCanaryIngress(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "single", "first")
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	router, events := newNginxRouter(ro, ingresses)
	const canary = "single-first-canary"
	wanted := func(weight string) map[string]string {
		return map[string]string{"kubernetes.io/ingress.class": routerIngressClass, nginxRouterCanary: "true", nginxRouterWeight: weight}
	}

	// The stable Ingress is not there.
	err := router.SetWeight(10)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error retrieving stableIngress `first` from cache: "), err.Error())
	assert.Contains(t, err.Error(), "not found")
	assert.Nil(t, s.FindIngress(canary), "a canary Ingress was made for a stable Ingress that is not there")
	assert.Empty(t, events.Take())
	assert.Empty(t, writes.Take())

	// The stable Ingress is there and sends to another Service: an error that names both, and nothing
	// is made.
	s.ApplyManifests(strings.Replace(nginxRouterStableIngress("first"), "name: stable", "name: something-else", 1))
	ingressOnceCached(s, ingresses, "first")
	require.EqualError(t, router.SetWeight(10), "ingress `first` has no rules using service stable backend")
	assert.Nil(t, s.FindIngress(canary), "a canary Ingress was made for a stable Ingress without the stable Service")
	assert.Empty(t, events.Take())
	assert.Empty(t, writes.Take())

	// The stable Ingress sends to the stable Service, a canary Ingress is not there.
	s.ApplyManifests(nginxRouterStableIngress("first"))
	ingressOnceCached(s, ingresses, "first")
	require.NoError(t, router.SetWeight(10))
	made := ingressOnceCached(s, ingresses, canary)
	assert.Equal(t, wanted("10"), made.Annotations)
	assert.Empty(t, made.Labels)
	assert.Equal(t, nginxRouterOwner(ro), made.OwnerReferences)
	assert.Equal(t, []string{"host first.example.com: / Prefix to canary:80"}, routerIngressPaths(made))
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `single-first-canary` with weight `10`"}, events.Take())
	assert.Equal(t, []string{"create ingresses"}, writes.Take(), "the canary Ingress is made and the stable Ingress is not written")

	// The same weight again: nothing is sent.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, writes.Take(), "a canary Ingress that was as wanted was written")
	assert.Empty(t, events.Take())

	// Another weight. An annotation that someone else put on the canary Ingress stays.
	_, err = s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Patch(context.Background(), canary, types.MergePatchType,
		[]byte(`{"metadata":{"annotations":{"example.com/of-someone-else":"kept"}}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	ingressOnceCached(s, ingresses, canary)
	require.NoError(t, router.SetWeight(25))
	patched := ingressOnceCached(s, ingresses, canary)
	withTheirs := wanted("25")
	withTheirs["example.com/of-someone-else"] = "kept"
	assert.Equal(t, withTheirs, patched.Annotations)
	assert.Equal(t, made.UID, patched.UID, "the canary Ingress was made anew")
	assert.Equal(t, []string{"Normal PatchingCanaryIngress: Updating Ingress `single-first-canary` to desiredWeight '25'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/single-first-canary"}, writes.Take())

	// The stable Ingress gets a second path: the canary Ingress follows, with the canary Service behind
	// both, and keeps its weight.
	path := func(p string) string {
		return fmt.Sprintf(`{"path":%q,"pathType":"Prefix","backend":{"service":{"name":"stable","port":{"number":80}}}}`, p)
	}
	_, err = s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Patch(context.Background(), "first", types.MergePatchType,
		[]byte(fmt.Sprintf(`{"spec":{"rules":[{"host":"first.example.com","http":{"paths":[%s,%s]}}]}}`, path("/"), path("/extra"))), metav1.PatchOptions{})
	require.NoError(t, err)
	ingressOnceCached(s, ingresses, "first")
	require.NoError(t, router.SetWeight(25))
	patched = ingressOnceCached(s, ingresses, canary)
	assert.Equal(t, []string{"host first.example.com: / Prefix to canary:80, /extra Prefix to canary:80"}, routerIngressPaths(patched))
	assert.Equal(t, withTheirs, patched.Annotations)
	assert.Equal(t, []string{"Normal PatchingCanaryIngress: Updating Ingress `single-first-canary` to desiredWeight '25'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/single-first-canary"}, writes.Take())
}

// A Rollout with several stable Ingresses has a canary Ingress for each, and
// each is looked at in every call: one that is as wanted does not keep the
// router from the next.
func TestNginxRouterSeveralStableIngresses(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "several", "first", "second")
	s.ApplyManifests(nginxRouterStableIngress("first"))
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	ingressOnceCached(s, ingresses, "first")
	router, events := newNginxRouter(ro, ingresses)
	const firstCanary, secondCanary = "several-first-canary", "several-second-canary"
	weightOf := func(name string) string { return s.GetIngressByName(name).Annotations[nginxRouterWeight] }

	// The second stable Ingress is not there. What the code does: the canary Ingress of the first is
	// made before the second is found to be missing.
	err := router.SetWeight(10)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error retrieving stableIngress `second` from cache: "), err.Error())
	assert.Equal(t, "10", weightOf(firstCanary))
	assert.Nil(t, s.FindIngress(secondCanary))
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `several-first-canary` with weight `10`"}, events.Take())
	assert.Equal(t, []string{"create ingresses"}, writes.Take())

	// Both are there: the canary Ingress of the second is made, the one of the first is as wanted.
	s.ApplyManifests(nginxRouterStableIngress("second"))
	ingressOnceCached(s, ingresses, "second")
	ingressOnceCached(s, ingresses, firstCanary)
	require.NoError(t, router.SetWeight(10))
	second := ingressOnceCached(s, ingresses, secondCanary)
	assert.Equal(t, "10", second.Annotations[nginxRouterWeight])
	assert.Equal(t, nginxRouterOwner(ro), second.OwnerReferences)
	assert.Equal(t, []string{"host second.example.com: / Prefix to canary:80"}, routerIngressPaths(second))
	assert.Equal(t, []string{"create ingresses"}, writes.Take(), "one canary Ingress is made, and the one that was as wanted is not written")
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `several-second-canary` with weight `10`"}, events.Take())

	// Another weight: both are patched, in the order the Rollout names their stable Ingresses.
	require.NoError(t, router.SetWeight(30))
	ingressOnceCached(s, ingresses, firstCanary)
	ingressOnceCached(s, ingresses, secondCanary)
	assert.Equal(t, []string{"30", "30"}, []string{weightOf(firstCanary), weightOf(secondCanary)})
	assert.Equal(t, []string{
		"Normal PatchingCanaryIngress: Updating Ingress `several-first-canary` to desiredWeight '30'",
		"Normal PatchingCanaryIngress: Updating Ingress `several-second-canary` to desiredWeight '30'",
	}, events.Take())
	assert.Equal(t, []string{"patch ingresses/several-first-canary", "patch ingresses/several-second-canary"}, writes.Take())

	// Someone changes the weight on the second: it is put back, although the first is as wanted.
	_, err = s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Patch(context.Background(), secondCanary, types.MergePatchType,
		[]byte(fmt.Sprintf(`{"metadata":{"annotations":{%q:"50"}}}`, nginxRouterWeight)), metav1.PatchOptions{})
	require.NoError(t, err)
	ingressOnceCached(s, ingresses, secondCanary)
	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, []string{"30", "30"}, []string{weightOf(firstCanary), weightOf(secondCanary)})
	assert.Equal(t, []string{"patch ingresses/several-second-canary"}, writes.Take(), "the second is put back, and the first, which was as wanted, is not written")
	assert.Equal(t, []string{"Normal PatchingCanaryIngress: Updating Ingress `several-second-canary` to desiredWeight '30'"}, events.Take())
}

// The router decides between "create" and "patch" by its cache, and the
// cache can be behind: the canary Ingress is there and the router does not
// know. The API server then answers the create with "already exists", and
// the router reads the Ingress from the API server and patches it. The cache
// of this router lists and watches the stable Ingress only, so it never has
// the canary Ingress.
func TestNginxRouterPatchesACanaryIngressThatItsCacheDoesNotHave(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "behind", "first")
	s.ApplyManifests(nginxRouterStableIngress("first"))
	const canary = "behind-first-canary"
	all := routerIngresses(s, s.KubeClient())
	ingressOnceCached(s, all, "first")
	knows, _ := newNginxRouter(ro, all)
	require.NoError(t, knows.SetWeight(10))
	made := ingressOnceCached(s, all, canary)

	client, writes := s.RecordingKubeClient()
	onlyStable := routerIngresses(s, client, func(options *metav1.ListOptions) { options.FieldSelector = "metadata.name=first" })
	ingressOnceCached(s, onlyStable, "first")
	_, err := onlyStable.GetCached(s.Namespace(), canary)
	require.True(t, k8serrors.IsNotFound(err), "the cache that was to lack the canary Ingress: %v", err)
	behind, events := newNginxRouter(ro, onlyStable)

	// Another weight: the Ingress that is there is patched, not made anew. What the code does: the event
	// that says a canary Ingress is being created is recorded before the create is sent.
	require.NoError(t, behind.SetWeight(40))
	patched := s.GetIngressByName(canary)
	assert.Equal(t, "40", patched.Annotations[nginxRouterWeight])
	assert.Equal(t, made.UID, patched.UID, "the canary Ingress was made anew")
	assert.Equal(t, []string{
		"Normal CreatingCanaryIngress: Creating canary ingress `behind-first-canary` with weight `40`",
		"Normal PatchingCanaryIngress: Updating Ingress `behind-first-canary` to desiredWeight '40'",
	}, events.Take())
	assert.Equal(t, []string{"create ingresses -> 409", "patch ingresses/behind-first-canary"}, writes.Take())

	// The same weight: the create is sent and answered as before, the Ingress is read and found as
	// wanted, and no patch is sent.
	require.NoError(t, behind.SetWeight(40))
	assert.Equal(t, []string{"create ingresses -> 409"}, writes.Take(), "a canary Ingress that was as wanted was written")
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `behind-first-canary` with weight `40`"}, events.Take())

	// A router that may create Ingresses and may not read them: the create is answered with "already
	// exists", and the read that follows is refused.
	const creator = "nginx-router-creator"
	s.AllowUser(creator, rbacv1.PolicyRule{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"ingresses"}, Verbs: []string{"create"}})
	mayCreate := s.KubeClientAs(creator)
	require.Eventually(t, func() bool {
		probe := &networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{Name: canary},
			Spec: networkingv1.IngressSpec{DefaultBackend: &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
				Name: "canary",
				Port: networkingv1.ServiceBackendPort{Number: 80},
			}}},
		}
		_, err := mayCreate.NetworkingV1().Ingresses(s.Namespace()).Create(context.Background(), probe, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
		return k8serrors.IsAlreadyExists(err)
	}, 30*time.Second, 250*time.Millisecond, "the creator was not allowed to create")
	onlyStableMayCreate := routerIngresses(s, mayCreate, func(options *metav1.ListOptions) { options.FieldSelector = "metadata.name=first" })
	ingressOnceCached(s, onlyStableMayCreate, "first")
	cannotRead, events := newNginxRouter(ro, onlyStableMayCreate)
	err = cannotRead.SetWeight(60)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error retrieving canary ingress `behind-first-canary` from api: ingresses.networking.k8s.io \"behind-first-canary\" is forbidden: "), err.Error())
	assert.Equal(t, patched.ResourceVersion, s.GetIngressByName(canary).ResourceVersion, "the canary Ingress was written")
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `behind-first-canary` with weight `60`"}, events.Take())
}

// An Ingress that has the name of the Rollout's canary Ingress and is not
// controlled by the Rollout is not the Rollout's to change: an error, and
// the Ingress stays as it is, whether it has no owner or another one. Once
// the Rollout controls it, it is patched.
func TestNginxRouterLeavesAnIngressThatIsNotItsOwn(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "theirs", "first")
	const canary = "theirs-first-canary"
	// An Ingress of that name that someone made, and something that will own it.
	s.ApplyManifests(nginxRouterStableIngress("first") + strings.Replace(nginxRouterStableIngress(canary), "name: stable", "name: something-else", 1) + `
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: owner
`)
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	ingressOnceCached(s, ingresses, "first")
	ingressOnceCached(s, ingresses, canary)
	router, events := newNginxRouter(ro, ingresses)
	const notTheRollouts = "canary ingress `theirs-first-canary` controlled by different object"
	setOwners := func(owners []metav1.OwnerReference) {
		t.Helper()
		ing := s.GetIngressByName(canary)
		ing.OwnerReferences = owners
		_, err := s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Update(context.Background(), ing, metav1.UpdateOptions{})
		require.NoError(t, err)
		ingressOnceCached(s, ingresses, canary)
	}

	// No owner.
	require.EqualError(t, router.SetWeight(10), notTheRollouts)
	assert.Empty(t, writes.Take(), "an Ingress that is not the Rollout's was written")

	// Controlled by something else.
	owner, err := s.KubeClient().CoreV1().ConfigMaps(s.Namespace()).Get(context.Background(), "owner", metav1.GetOptions{})
	require.NoError(t, err)
	setOwners([]metav1.OwnerReference{*metav1.NewControllerRef(owner, corev1.SchemeGroupVersion.WithKind("ConfigMap"))})
	require.EqualError(t, router.SetWeight(10), notTheRollouts)
	assert.Empty(t, writes.Take(), "an Ingress that is not the Rollout's was written")

	// Owned by the Rollout, which does not control it.
	owned := nginxRouterOwner(ro)
	owned[0].Controller = nil
	setOwners(owned)
	require.EqualError(t, router.SetWeight(10), notTheRollouts)
	assert.Empty(t, writes.Take(), "an Ingress that is not the Rollout's was written")
	assert.Empty(t, events.Take())

	// Controlled by the Rollout: it is made the canary Ingress that the Rollout wants.
	setOwners(nginxRouterOwner(ro))
	require.NoError(t, router.SetWeight(10))
	theirs := ingressOnceCached(s, ingresses, canary)
	assert.Equal(t, "true", theirs.Annotations[nginxRouterCanary])
	assert.Equal(t, "10", theirs.Annotations[nginxRouterWeight])
	assert.Equal(t, []string{"host first.example.com: / Prefix to canary:80"}, routerIngressPaths(theirs))
	assert.Equal(t, []string{"Normal PatchingCanaryIngress: Updating Ingress `theirs-first-canary` to desiredWeight '10'"}, events.Take())
	assert.Equal(t, []string{"patch ingresses/theirs-first-canary"}, writes.Take())
}

// A create or a patch that the API server refuses is an error that names
// the canary Ingress and has the refusal in it, and it ends the call: the
// stable Ingresses after it are not looked at. The refusal is real: the
// router of this test writes as a user who may do nothing.
func TestNginxRouterWriteThatIsRefused(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "refused", "first", "second")
	s.ApplyManifests(nginxRouterStableIngress("first") + nginxRouterStableIngress("second"))
	const firstCanary, secondCanary = "refused-first-canary", "refused-second-canary"
	mayNotWrite := routerIngresses(s, s.KubeClientAs("nginx-router-nobody"))
	ingressOnceCached(s, mayNotWrite, "first")
	ingressOnceCached(s, mayNotWrite, "second")
	router, events := newNginxRouter(ro, mayNotWrite)

	// The create.
	err := router.SetWeight(10)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error creating canary ingress `refused-first-canary`: ingresses.networking.k8s.io is forbidden: "), err.Error())
	assert.Nil(t, s.FindIngress(firstCanary))
	assert.Nil(t, s.FindIngress(secondCanary))
	// What the code does: the event is recorded before the create is sent.
	assert.Equal(t, []string{"Normal CreatingCanaryIngress: Creating canary ingress `refused-first-canary` with weight `10`"}, events.Take())

	// The patch: a router that may write makes the canary Ingresses, and this one is asked for another
	// weight.
	mayWrite := routerIngresses(s, s.KubeClient())
	ingressOnceCached(s, mayWrite, "first")
	ingressOnceCached(s, mayWrite, "second")
	maker, _ := newNginxRouter(ro, mayWrite)
	require.NoError(t, maker.SetWeight(10))
	first := ingressOnceCached(s, mayNotWrite, firstCanary)
	second := ingressOnceCached(s, mayNotWrite, secondCanary)

	err = router.SetWeight(20)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "error patching canary ingress `refused-first-canary`: ingresses.networking.k8s.io \"refused-first-canary\" is forbidden: "), err.Error())
	assert.Equal(t, first.ResourceVersion, s.GetIngressByName(firstCanary).ResourceVersion, "the canary Ingress was written")
	assert.Equal(t, second.ResourceVersion, s.GetIngressByName(secondCanary).ResourceVersion, "the canary Ingress was written")
	assert.Equal(t, []string{"Normal PatchingCanaryIngress: Updating Ingress `refused-first-canary` to desiredWeight '20'"}, events.Take())
}

// A label that someone put on the canary Ingress has to stay when the
// Rollout changes the weight, as an annotation does.
func TestNginxRouterKeepsTheLabelsOfItsCanaryIngress(t *testing.T) {
	fixtures.KnownFailure(t, "the nginx router takes every label off its canary Ingress with each patch, and patches a canary Ingress for a label alone, while it keeps annotations that others put there (test/migration-reports/fix-plans/nginx-canary-ingress-labels-removed.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	ro := nginxRouterRollout(s, "labels", "first")
	s.ApplyManifests(nginxRouterStableIngress("first"))
	const canary = "labels-first-canary"
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	ingressOnceCached(s, ingresses, "first")
	router, _ := newNginxRouter(ro, ingresses)
	require.NoError(t, router.SetWeight(10))
	ingressOnceCached(s, ingresses, canary)

	_, err := s.KubeClient().NetworkingV1().Ingresses(s.Namespace()).Patch(context.Background(), canary, types.MergePatchType,
		[]byte(`{"metadata":{"labels":{"team":"payments"}}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	ingressOnceCached(s, ingresses, canary)
	writes.Take()

	// The same weight: there is nothing to write.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, writes.Take(), "a canary Ingress that was as wanted was written")

	// Another weight: the label is still there.
	require.NoError(t, router.SetWeight(20))
	patched := s.GetIngressByName(canary)
	assert.Equal(t, "20", patched.Annotations[nginxRouterWeight])
	assert.Equal(t, map[string]string{"team": "payments"}, patched.Labels)
}
