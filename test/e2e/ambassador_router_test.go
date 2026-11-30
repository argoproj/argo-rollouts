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
	"k8s.io/client-go/dynamic"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/ambassador"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These are component tests of the Ambassador traffic router: the router is
// built here, with the dynamic client of the test, and SetWeight is called
// as the Rollout controller calls it. The Mappings it reads and writes are
// real objects in the test's namespace, at getambassador.io/v2, the version
// the router asks for unless the controller is started with another. The
// kind has no schema in the e2e cluster and nothing there acts on it. The
// Rollout the router works for is a value of the test; no controller
// reconciles anything here.
//
// What a canary mapping looks like, its name and the joined error are tested
// with values in rollout/trafficrouting/ambassador. These tests are about
// what only a cluster shows: when a canary mapping is created, updated and
// deleted, what is recorded, and what happens when a mapping is not there
// or the API server refuses. What they stand for among the unit tests of
// that package is in test/migration-ledger.yaml.

func newAmbassadorRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.ServesResource(ambassador.GetMappingGVR()) {
		s.T().SkipNow()
	}
	return s
}

// ambassadorRouterRollout is the Rollout a router is built for: its Services
// are "stable" and "canary", and these are its mappings. It is not in the
// cluster.
func ambassadorRouterRollout(s *fixtures.Test, mappings ...string) *rov1.Rollout {
	return &rov1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "ambassador-rollout", Namespace: s.Namespace()},
		Spec: rov1.RolloutSpec{Strategy: rov1.RolloutStrategy{Canary: &rov1.CanaryStrategy{
			StableService:  "stable",
			CanaryService:  "canary",
			TrafficRouting: &rov1.RolloutTrafficRouting{Ambassador: &rov1.AmbassadorTrafficRouting{Mappings: mappings}},
		}}},
	}
}

// newAmbassadorRouter builds the router for a Rollout as the Rollout
// controller does, with the given client and a recorder that keeps the
// events.
func newAmbassadorRouter(s *fixtures.Test, client dynamic.Interface, ro *rov1.Rollout) (*ambassador.Reconciler, *fixtures.RecordedEvents) {
	events := &fixtures.RecordedEvents{}
	return ambassador.NewReconciler(ro, ambassador.NewDynamicClient(client, s.Namespace()), events), events
}

// ambassadorMappings is the manifest of one base mapping per name, each
// sending /<name>/ to the stable Service.
func ambassadorMappings(names ...string) string {
	manifests := ""
	for _, name := range names {
		manifests += fmt.Sprintf(`
---
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: %[1]s
spec:
  prefix: /%[1]s/
  service: stable:8080
`, name)
	}
	return manifests
}

// ambassadorMapping reads a mapping and describes it: where it sends, with
// which weight ("no weight" when the field is not there), and its labels
// and owners when it has any.
//
//	"/base/ to canary:8080 at 13"
//	"not there"
func ambassadorMapping(s *fixtures.Test, name string) string {
	s.T().Helper()
	mapping, err := s.DynamicClient().Resource(ambassador.GetMappingGVR()).Namespace(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return "not there"
	}
	require.NoError(s.T(), err)
	spec, _ := mapping.Object["spec"].(map[string]any)
	weight := "no weight"
	if w, found := spec["weight"]; found {
		weight = fmt.Sprint(w)
	}
	text := fmt.Sprintf("%v to %v at %s", spec["prefix"], spec["service"], weight)
	if len(mapping.GetLabels()) > 0 {
		text += " with labels"
	}
	if len(mapping.GetOwnerReferences()) > 0 {
		text += " with an owner"
	}
	return text
}

func ambassadorWeightEvent(weight int) string {
	return fmt.Sprintf("Normal CanaryMappingWeightUpdate: Set canary mapping weight to %d", weight)
}

// The life of a canary mapping. At weight 0 there is none and none is made.
// The first weight above 0 creates it as a copy of the base mapping that
// sends to the canary Service; a weight after that updates it; weight 0
// sets it to 0, waits, and deletes it. The base mapping is never written.
func TestAmbassadorRouterCreatesUpdatesAndDeletesItsCanaryMapping(t *testing.T) {
	s := newAmbassadorRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(ambassadorMappings("base"))
	client, writes := s.RecordingDynamicClient()
	router, events := newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "base"))

	// Weight 0 and no canary mapping: the state of every Rollout that is not in the middle of an
	// update. What the code does: every call records that the weight was set, whatever it did.
	require.NoError(t, router.SetWeight(0))
	assert.Equal(t, "not there", ambassadorMapping(s, "base-canary"))
	assert.Empty(t, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(0)}, events.Take())

	// What the code does: the canary mapping has neither the labels of the base mapping (the harness
	// gives every object it applies some) nor an owner.
	require.NoError(t, router.SetWeight(13))
	assert.Equal(t, "/base/ to canary:8080 at 13", ambassadorMapping(s, "base-canary"))
	assert.Equal(t, []string{"create mappings"}, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(13)}, events.Take())

	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, "/base/ to canary:8080 at 30", ambassadorMapping(s, "base-canary"))
	assert.Equal(t, []string{"update mappings/base-canary"}, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(30)}, events.Take())

	// What the code does: the weight the canary mapping has is an update again.
	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, []string{"update mappings/base-canary"}, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(30)}, events.Take())

	// What the code does: with a canary mapping there, weight 0 holds the caller for five seconds
	// between the update to 0 and the deletion. The caller is the reconcile of the Rollout.
	started := time.Now()
	require.NoError(t, router.SetWeight(0))
	assert.GreaterOrEqual(t, time.Since(started), 5*time.Second, "SetWeight(0) came back before its wait was over")
	assert.Equal(t, "not there", ambassadorMapping(s, "base-canary"))
	assert.Equal(t, []string{"update mappings/base-canary", "delete mappings/base-canary"}, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(0)}, events.Take())

	// None of the writes was of the base mapping.
	assert.Equal(t, "/base/ to stable:8080 at no weight with labels", ambassadorMapping(s, "base"))
}

// A base mapping that has a weight of its own, or is not there, is an error
// and a Warning, and gets no canary mapping. The mappings of a Rollout are
// handled one by one: the ones that can be handled are, and the errors of
// the others come back together.
func TestAmbassadorRouterRefusesABaseMappingItCannotUse(t *testing.T) {
	s := newAmbassadorRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(ambassadorMappings("one", "two", "three") + `
---
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: weighted
spec:
  prefix: /weighted/
  service: stable:8080
  weight: 20
`)
	const hasAWeight = `Ambassador mapping "weighted" can not define weight`
	client, writes := s.RecordingDynamicClient()

	router, events := newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "weighted"))
	assert.EqualError(t, router.SetWeight(20), hasAWeight)
	assert.Equal(t, []string{ambassadorWeightEvent(20), "Warning AmbassadorMappingConfigError: " + hasAWeight}, events.Take())
	assert.Empty(t, writes.Take())

	router, events = newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "absent"))
	err := router.SetWeight(20)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Equal(t, []string{ambassadorWeightEvent(20), `Warning AmbassadorMappingNotFound: Ambassador mapping "absent" not found`}, events.Take())
	assert.Empty(t, writes.Take())

	// What the code does: at weight 0 the base mappings are not read, so neither of the two is an
	// error then.
	router, events = newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "weighted", "absent"))
	require.NoError(t, router.SetWeight(0))
	assert.Equal(t, []string{ambassadorWeightEvent(0)}, events.Take())
	assert.Empty(t, writes.Take())

	// Three mappings: three canary mappings.
	router, events = newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "one", "two", "three"))
	require.NoError(t, router.SetWeight(13))
	for _, name := range []string{"one", "two", "three"} {
		assert.Equal(t, "/"+name+"/ to canary:8080 at 13", ambassadorMapping(s, name+"-canary"))
	}
	assert.Equal(t, []string{"create mappings", "create mappings", "create mappings"}, writes.Take())
	assert.Equal(t, []string{ambassadorWeightEvent(13)}, events.Take())

	// One that can be handled and two that cannot. The mappings are handled at the same time, so the
	// order of the two errors, in the text and among the events, is not fixed.
	router, events = newAmbassadorRouter(s, client, ambassadorRouterRollout(s, "weighted", "one", "absent"))
	err = router.SetWeight(40)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "2 errors found: ["), err.Error())
	assert.Contains(t, err.Error(), "["+hasAWeight+"]")
	assert.Contains(t, err.Error(), `"absent" not found]`)
	assert.Equal(t, "/one/ to canary:8080 at 40", ambassadorMapping(s, "one-canary"))
	assert.Equal(t, []string{"update mappings/one-canary"}, writes.Take())
	recorded := events.Take()
	require.NotEmpty(t, recorded)
	assert.Equal(t, ambassadorWeightEvent(40), recorded[0])
	warnings := recorded[1:]
	slices.Sort(warnings)
	assert.Equal(t, []string{"Warning AmbassadorMappingConfigError: " + hasAWeight, `Warning AmbassadorMappingNotFound: Ambassador mapping "absent" not found`}, warnings)
	assert.Equal(t, "not there", ambassadorMapping(s, "weighted-canary"))
	assert.Equal(t, "not there", ambassadorMapping(s, "absent-canary"))
}

// What the API server refuses, the router returns and records as a Warning,
// with one exception that is what the code does: a canary mapping that
// cannot be deleted is recorded and not returned. A read that is refused is
// not taken for "there is none": nothing is sent after it. The refusals are
// real: the router's client acts as users with fewer and fewer rights.
func TestAmbassadorRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newAmbassadorRouterTest(t)
	defer s.ReportPanic()
	s.ApplyManifests(ambassadorMappings("has-a-canary", "has-none", "another"))
	owner, _ := newAmbassadorRouter(s, s.DynamicClient(), ambassadorRouterRollout(s, "has-a-canary"))
	require.NoError(t, owner.SetWeight(13))

	// reader reads and writes nothing; updater may also update; nobody may do nothing.
	const reader, updater, nobody = "ambassador-router-reader", "ambassador-router-updater", "ambassador-router-nobody"
	mappings := func(verbs ...string) rbacv1.PolicyRule {
		return rbacv1.PolicyRule{APIGroups: []string{"getambassador.io"}, Resources: []string{"mappings"}, Verbs: verbs}
	}
	s.AllowUser(reader, mappings("get"))
	s.AllowUser(updater, mappings("get", "update"))
	clients, writes := map[string]dynamic.Interface{}, map[string]*fixtures.RecordedWrites{}
	for _, user := range []string{reader, updater, nobody} {
		clients[user], writes[user] = s.RecordingDynamicClientAs(user)
	}
	for _, user := range []string{reader, updater} {
		require.Eventually(t, func() bool {
			_, err := clients[user].Resource(ambassador.GetMappingGVR()).Namespace(s.Namespace()).Get(context.Background(), "has-none", metav1.GetOptions{})
			return err == nil
		}, 30*time.Second, 250*time.Millisecond, "%s was not allowed to read", user)
	}
	refused := func(what string, err error, verb string) {
		t.Helper()
		if !assert.Error(t, err, what) {
			return
		}
		assert.True(t, k8serrors.IsForbidden(err), "%s: not the refusal of the API server: %v", what, err)
		assert.Contains(t, err.Error(), fmt.Sprintf(`cannot %s resource "mappings"`, verb), what)
	}

	// The create is refused.
	router, events := newAmbassadorRouter(s, clients[reader], ambassadorRouterRollout(s, "has-none"))
	err := router.SetWeight(13)
	refused("the create", err, "create")
	assert.Equal(t, []string{"create mappings -> 403"}, writes[reader].Take())
	assert.Equal(t, []string{ambassadorWeightEvent(13), "Warning CanaryMappingCreationError: Error creating canary mapping: " + err.Error()}, events.Take())

	// The update is refused: for another weight, and for the weight the canary mapping has, which
	// is an update too.
	router, events = newAmbassadorRouter(s, clients[reader], ambassadorRouterRollout(s, "has-a-canary"))
	for _, weight := range []int{40, 13} {
		err = router.SetWeight(int32(weight))
		refused(fmt.Sprintf("the update to %d", weight), err, "update")
		assert.Equal(t, []string{"update mappings/has-a-canary-canary -> 403"}, writes[reader].Take())
		assert.Equal(t, []string{ambassadorWeightEvent(weight), `Warning CanaryMappingUpdateError: Error updating canary mapping "has-a-canary-canary": ` + err.Error()}, events.Take())
	}
	assert.Equal(t, "/has-a-canary/ to canary:8080 at 13", ambassadorMapping(s, "has-a-canary-canary"))

	// The read is refused. That is not "there is no canary mapping": nothing is sent, for one
	// mapping and for three, whose errors come back together.
	router, events = newAmbassadorRouter(s, clients[nobody], ambassadorRouterRollout(s, "has-none"))
	refused("the read", router.SetWeight(13), "get")
	assert.Equal(t, []string{ambassadorWeightEvent(13)}, events.Take())
	router, events = newAmbassadorRouter(s, clients[nobody], ambassadorRouterRollout(s, "has-a-canary", "has-none", "another"))
	err = router.SetWeight(13)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "3 errors found: ["), err.Error())
	for _, name := range []string{"has-a-canary-canary", "has-none-canary", "another-canary"} {
		assert.Contains(t, err.Error(), fmt.Sprintf(`[mappings.getambassador.io %q is forbidden: `, name))
	}
	assert.Equal(t, []string{ambassadorWeightEvent(13)}, events.Take())
	assert.Empty(t, writes[nobody].Take(), "something was sent after a read that was refused")
	assert.Equal(t, "not there", ambassadorMapping(s, "has-none-canary"))
	assert.Equal(t, "not there", ambassadorMapping(s, "another-canary"))

	// The update to 0 goes through and the deletion is refused. What the code does: SetWeight
	// reports success. The canary mapping stays, at weight 0, and a Warning is recorded.
	router, events = newAmbassadorRouter(s, clients[updater], ambassadorRouterRollout(s, "has-a-canary"))
	require.NoError(t, router.SetWeight(0))
	assert.Equal(t, "/has-a-canary/ to canary:8080 at 0", ambassadorMapping(s, "has-a-canary-canary"))
	assert.Equal(t, []string{"update mappings/has-a-canary-canary", "delete mappings/has-a-canary-canary -> 403"}, writes[updater].Take())
	recorded := events.Take()
	require.Len(t, recorded, 2, "%v", recorded)
	assert.Equal(t, ambassadorWeightEvent(0), recorded[0])
	assert.True(t, strings.HasPrefix(recorded[1], `Warning CanaryMappingCleanupError: Error deleting canary mapping "has-a-canary-canary": mappings.getambassador.io "has-a-canary-canary" is forbidden: `), recorded[1])
	assert.Contains(t, recorded[1], `cannot delete resource "mappings"`)
}
