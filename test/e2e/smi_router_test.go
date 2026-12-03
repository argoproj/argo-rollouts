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

	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/smi"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These are component tests of the SMI traffic router: the router is built
// here, with the SMI client of the test, and its methods are called as the
// Rollout controller calls them. The TrafficSplits it reads and writes are
// real objects in the test's namespace, at v1alpha1, the version the router
// asks for unless the controller is started with another; one test is about
// the other two versions. The Rollouts it works for exist too, because a
// TrafficSplit is owned by its Rollout and an object whose owner is not
// there is collected; they are of an instance no controller serves, so
// nothing reconciles them.
//
// What the router asks for (name, root service, backends, the patch) is
// tested with values in rollout/trafficrouting/smi. These tests are about
// what only a cluster shows: the read, the create, the patch, what the API
// server makes of them, and what happens when it refuses. What they stand
// for among the unit tests of that package is in test/migration-ledger.yaml.

func newSMIRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.SMIEnabled {
		s.T().SkipNow()
	}
	return s
}

// smiRouterRollouts creates one Rollout per name that routes with SMI, of an
// instance no controller serves, and returns them as the API server has
// them. splitNames gives the TrafficSplit a Rollout names; a Rollout that is
// not in it names none.
func smiRouterRollouts(s *fixtures.Test, splitNames map[string]string, names ...string) map[string]*rov1.Rollout {
	s.T().Helper()
	manifests := ""
	for _, name := range names {
		routing := "{}"
		if split := splitNames[name]; split != "" {
			routing = "{trafficSplitName: " + split + "}"
		}
		manifests += fmt.Sprintf(`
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
      stableService: stable
      canaryService: canary
      trafficRouting:
        smi: %[2]s
`, name, routing)
	}
	s.ApplyManifestsOfAnotherInstance(manifests)
	rollouts := map[string]*rov1.Rollout{}
	for _, name := range names {
		ro, err := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
		require.NoError(s.T(), err)
		rollouts[name] = ro
	}
	return rollouts
}

// newSMIRouter builds the router for a Rollout as the Rollout controller
// does, with the given client and a recorder that keeps the events.
func newSMIRouter(t *testing.T, client smiclientset.Interface, ro *rov1.Rollout) (*smi.Reconciler, *fixtures.RecordedEvents) {
	t.Helper()
	return newSMIRouterAt(t, "", client, ro)
}

// newSMIRouterAt is newSMIRouter for a version of the SMI API. The controller
// has one version for all its routers, a setting of the process that a test
// in this binary must not change: other tests run beside it, and the
// controller may run in it. So the test names the version to the router; ""
// is what the controller passes, the setting of the process.
func newSMIRouterAt(t *testing.T, version string, client smiclientset.Interface, ro *rov1.Rollout) (*smi.Reconciler, *fixtures.RecordedEvents) {
	t.Helper()
	events := &fixtures.RecordedEvents{}
	router, err := smi.NewReconciler(smi.ReconcilerConfig{
		Rollout:        ro,
		Client:         client,
		Recorder:       events,
		ControllerKind: rov1.SchemeGroupVersion.WithKind("Rollout"),
		APIVersion:     version,
	})
	require.NoError(t, err)
	return router, events
}

// smiSplitResource is the TrafficSplit resource in a version of the SMI API.
func smiSplitResource(version string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "split.smi-spec.io", Version: version, Resource: "trafficsplits"}
}

// smiSplitAt is smiSplit for a TrafficSplit read in the given version of the
// API, and it also returns the API versions of the writes the API server
// noted for the object (the apiVersion of its managed fields), without
// repeats.
func smiSplitAt(s *fixtures.Test, version, name string) (string, []string) {
	s.T().Helper()
	split, err := s.DynamicClient().Resource(smiSplitResource(version)).Namespace(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	root, _, err := unstructured.NestedString(split.Object, "spec", "service")
	require.NoError(s.T(), err)
	rawBackends, _, err := unstructured.NestedSlice(split.Object, "spec", "backends")
	require.NoError(s.T(), err)
	var backends, owners, writtenAt []string
	for _, raw := range rawBackends {
		backend, ok := raw.(map[string]any)
		require.True(s.T(), ok, "a backend that is no object: %v", raw)
		backends = append(backends, fmt.Sprintf("%v %v", backend["service"], backend["weight"]))
	}
	for _, owner := range split.GetOwnerReferences() {
		text := owner.Kind + " " + owner.Name
		if ptr.Deref(owner.Controller, false) {
			text += " (controller)"
		}
		owners = append(owners, text)
	}
	for _, entry := range split.GetManagedFields() {
		if !slices.Contains(writtenAt, entry.APIVersion) {
			writtenAt = append(writtenAt, entry.APIVersion)
		}
	}
	text := "root " + root + ": " + strings.Join(backends, ", ")
	if len(owners) == 0 {
		return text + "; owned by nobody", writtenAt
	}
	return text + "; owned by " + strings.Join(owners, ", "), writtenAt
}

// smiSplit reads a TrafficSplit and describes it: its root service, its
// backends with their weights in their order, and its owners.
//
//	"root stable: canary 10, stable 90; owned by Rollout a (controller)"
func smiSplit(s *fixtures.Test, name string) string {
	s.T().Helper()
	split, err := s.SMIClient().SplitV1alpha1().TrafficSplits(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	var backends, owners []string
	for _, backend := range split.Spec.Backends {
		backends = append(backends, backend.Service+" "+backend.Weight.String())
	}
	for _, owner := range split.OwnerReferences {
		text := owner.Kind + " " + owner.Name
		if ptr.Deref(owner.Controller, false) {
			text += " (controller)"
		}
		owners = append(owners, text)
	}
	text := "root " + split.Spec.Service + ": " + strings.Join(backends, ", ")
	if len(owners) == 0 {
		return text + "; owned by nobody"
	}
	return text + "; owned by " + strings.Join(owners, ", ")
}

// A Rollout without a TrafficSplit gets one: named after the Rollout when it
// names none, with the stable Service as its root, owned by the Rollout. A
// weight after that is a patch of the backends, and a weight the
// TrafficSplit has already is no write at all.
func TestSMIRouterCreatesAndPatchesItsTrafficSplit(t *testing.T) {
	s := newSMIRouterTest(t)
	defer s.ReportPanic()
	rollouts := smiRouterRollouts(s, map[string]string{"named": "split-of-named"}, "unnamed", "named")
	client, writes := s.RecordingSMIClient()
	router, events := newSMIRouter(t, client, rollouts["unnamed"])

	require.NoError(t, router.SetWeight(10))
	assert.Equal(t, "root stable: canary 10, stable 90; owned by Rollout unnamed (controller)", smiSplit(s, "unnamed"))
	assert.Equal(t, []string{"create trafficsplits"}, writes.Take())
	assert.Equal(t, []string{"Normal TrafficSplitCreated: TrafficSplit `unnamed` created"}, events.Take())
	// The owner reference as the API server took it: the garbage collector goes by the UID.
	created, err := s.SMIClient().SplitV1alpha1().TrafficSplits(s.Namespace()).Get(context.Background(), "unnamed", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, []metav1.OwnerReference{{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "Rollout",
		Name:               "unnamed",
		UID:                rollouts["unnamed"].UID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}}, created.OwnerReferences)

	// Another weight, and two more destinations as an experiment step gives them: a patch, no event.
	experiment := []rov1.WeightDestination{{ServiceName: "experiment-a", Weight: 5}, {ServiceName: "experiment-b", Weight: 5}}
	require.NoError(t, router.SetWeight(50, experiment...))
	assert.Equal(t, "root stable: canary 50, experiment-a 5, experiment-b 5, stable 40; owned by Rollout unnamed (controller)", smiSplit(s, "unnamed"))
	assert.Equal(t, []string{"patch trafficsplits/unnamed"}, writes.Take())
	assert.Empty(t, events.Take())

	// The same again: nothing is sent.
	require.NoError(t, router.SetWeight(50, experiment...))
	assert.Empty(t, writes.Take(), "a TrafficSplit that had the weights was written")
	assert.Empty(t, events.Take())

	// Back to 0: the TrafficSplit stays, with the canary at 0.
	require.NoError(t, router.SetWeight(0))
	assert.Equal(t, "root stable: canary 0, stable 100; owned by Rollout unnamed (controller)", smiSplit(s, "unnamed"))
	assert.Equal(t, []string{"patch trafficsplits/unnamed"}, writes.Take())
	assert.Empty(t, events.Take())

	// A Rollout that names its TrafficSplit gets one of that name, and none of its own name.
	router, events = newSMIRouter(t, client, rollouts["named"])
	require.NoError(t, router.SetWeight(100))
	assert.Equal(t, "root stable: canary 100, stable 0; owned by Rollout named (controller)", smiSplit(s, "split-of-named"))
	assert.Equal(t, []string{"create trafficsplits"}, writes.Take())
	assert.Equal(t, []string{"Normal TrafficSplitCreated: TrafficSplit `split-of-named` created"}, events.Take())
	_, err = s.SMIClient().SplitV1alpha1().TrafficSplits(s.Namespace()).Get(context.Background(), "named", metav1.GetOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "a TrafficSplit with the name of the Rollout: %v", err)
}

// A TrafficSplit that the Rollout does not control is left as it is, and the
// weight is an error: one that nobody owns, and one of another Rollout.
func TestSMIRouterLeavesATrafficSplitThatIsNotItsOwn(t *testing.T) {
	s := newSMIRouterTest(t)
	defer s.ReportPanic()
	rollouts := smiRouterRollouts(s, map[string]string{"wants-nobodys": "nobodys", "wants-the-neighbours": "neighbour"}, "wants-nobodys", "wants-the-neighbours", "neighbour")
	s.ApplyManifests(`
apiVersion: split.smi-spec.io/v1alpha1
kind: TrafficSplit
metadata:
  name: nobodys
spec:
  service: stable
  backends:
  - service: canary
    weight: "1"
  - service: stable
    weight: "99"
`)
	// The neighbour's TrafficSplit is made by the neighbour's router.
	client, writes := s.RecordingSMIClient()
	neighbour, _ := newSMIRouter(t, client, rollouts["neighbour"])
	require.NoError(t, neighbour.SetWeight(20))
	assert.Equal(t, []string{"create trafficsplits"}, writes.Take())

	for split, rollout := range map[string]string{"nobodys": "wants-nobodys", "neighbour": "wants-the-neighbours"} {
		router, events := newSMIRouter(t, client, rollouts[rollout])

		// 20 is what the neighbour's has: the refusal comes before any comparing.
		for _, weight := range []int32{20, 50} {
			assert.EqualError(t, router.SetWeight(weight), "Rollout does not own TrafficSplit `"+split+"`")
		}
		assert.Empty(t, writes.Take(), "something was sent for the TrafficSplit %s", split)
		assert.Empty(t, events.Take())
	}
	assert.Equal(t, "root stable: canary 1, stable 99; owned by nobody", smiSplit(s, "nobodys"))
	assert.Equal(t, "root stable: canary 20, stable 80; owned by Rollout neighbour (controller)", smiSplit(s, "neighbour"))
}

// The router speaks one version of the SMI API. At v1alpha2 and v1alpha3,
// whose weights are numbers where v1alpha1 has quantities, it does what it
// does at v1alpha1, and through that version of the API: it reads, creates
// when there is no TrafficSplit, patches when the weights differ, sends
// nothing when they do not, and leaves a TrafficSplit that is not its
// Rollout's.
func TestSMIRouterAtTheOtherVersionsOfTheAPI(t *testing.T) {
	s := newSMIRouterTest(t)
	defer s.ReportPanic()
	versions := []string{"v1alpha2", "v1alpha3"}
	for _, version := range versions {
		if !s.ServesResource(smiSplitResource(version)) {
			t.Skipf("the cluster does not serve TrafficSplits at %s", version)
		}
	}
	experiment := []rov1.WeightDestination{{ServiceName: "experiment-a", Weight: 5}, {ServiceName: "experiment-b", Weight: 5}}

	for _, version := range versions {
		owner, nobodys := "owner-"+version, "nobodys-"+version
		wantsOwners, wantsNobodys := "wants-the-owners-"+version, "wants-nobodys-"+version
		rollouts := smiRouterRollouts(s, map[string]string{wantsOwners: owner, wantsNobodys: nobodys}, owner, wantsOwners, wantsNobodys)
		s.ApplyManifests(fmt.Sprintf(`
apiVersion: split.smi-spec.io/%s
kind: TrafficSplit
metadata:
  name: %s
spec:
  service: stable
  backends:
  - service: canary
    weight: 1
  - service: stable
    weight: 99
`, version, nobodys))
		client, writes := s.RecordingSMIClient()
		router, events := newSMIRouterAt(t, version, client, rollouts[owner])
		ownedBy := "; owned by Rollout " + owner + " (controller)"

		// There is none: it is created, here with the destinations of an experiment step.
		require.NoError(t, router.SetWeight(10, experiment...), version)
		split, writtenAt := smiSplitAt(s, version, owner)
		assert.Equal(t, "root stable: canary 10, experiment-a 5, experiment-b 5, stable 80"+ownedBy, split, version)
		assert.Equal(t, []string{"split.smi-spec.io/" + version}, writtenAt, "the version the create came in at")
		assert.Equal(t, []string{"create trafficsplits"}, writes.Take(), version)
		assert.Equal(t, []string{"Normal TrafficSplitCreated: TrafficSplit `" + owner + "` created"}, events.Take(), version)

		// Another weight: a patch, no event.
		require.NoError(t, router.SetWeight(50), version)
		split, writtenAt = smiSplitAt(s, version, owner)
		assert.Equal(t, "root stable: canary 50, stable 50"+ownedBy, split, version)
		assert.Equal(t, []string{"split.smi-spec.io/" + version}, writtenAt, "the version the patch came in at")
		assert.Equal(t, []string{"patch trafficsplits/" + owner}, writes.Take(), version)
		assert.Empty(t, events.Take(), version)

		// The same again: nothing is sent.
		require.NoError(t, router.SetWeight(50), version)
		assert.Empty(t, writes.Take(), "%s: a TrafficSplit that had the weights was written", version)
		assert.Empty(t, events.Take(), version)

		// One that nobody owns and one of another Rollout: an error, and nothing is sent. 50 is
		// what the owner's has: the refusal comes before any comparing.
		for name, rollout := range map[string]string{nobodys: wantsNobodys, owner: wantsOwners} {
			router, events := newSMIRouterAt(t, version, client, rollouts[rollout])
			for _, weight := range []int32{50, 20} {
				assert.EqualError(t, router.SetWeight(weight), "Rollout does not own TrafficSplit `"+name+"`", version)
			}
			assert.Empty(t, writes.Take(), "%s: something was sent for the TrafficSplit %s", version, name)
			assert.Empty(t, events.Take(), version)
		}
		split, _ = smiSplitAt(s, version, nobodys)
		assert.Equal(t, "root stable: canary 1, stable 99; owned by nobody", split, version)
		split, _ = smiSplitAt(s, version, owner)
		assert.Equal(t, "root stable: canary 50, stable 50"+ownedBy, split, version)
	}
}

// What the API server refuses, the router returns. A read that is refused is
// not taken for "there is none": nothing is created. A create that is
// refused is an event; a patch that is refused is not. The refusals are
// real: the router's client acts as a user that may only read, and then as
// one that may do nothing.
func TestSMIRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newSMIRouterTest(t)
	defer s.ReportPanic()
	rollouts := smiRouterRollouts(s, nil, "has-a-split", "has-none")
	owner, _ := newSMIRouter(t, s.SMIClient(), rollouts["has-a-split"])
	require.NoError(t, owner.SetWeight(10))

	const reader, nobody = "smi-router-reader", "smi-router-nobody"
	s.AllowUser(reader, rbacv1.PolicyRule{
		APIGroups: []string{"split.smi-spec.io"},
		Resources: []string{"trafficsplits"},
		Verbs:     []string{"get"},
	})
	mayRead, readerWrites := s.RecordingSMIClientAs(reader)
	require.Eventually(t, func() bool {
		_, err := mayRead.SplitV1alpha1().TrafficSplits(s.Namespace()).Get(context.Background(), "has-a-split", metav1.GetOptions{})
		return err == nil
	}, 30*time.Second, 250*time.Millisecond, "the reader was not allowed to read")

	// The read goes through and the patch is refused.
	router, events := newSMIRouter(t, mayRead, rollouts["has-a-split"])
	err := router.SetWeight(60)
	require.Error(t, err)
	assert.True(t, k8serrors.IsForbidden(err), "not the refusal of the API server: %v", err)
	assert.Contains(t, err.Error(), `cannot patch resource "trafficsplits"`)
	assert.Equal(t, []string{"patch trafficsplits/has-a-split -> 403"}, readerWrites.Take())
	assert.Empty(t, events.Take())

	// The weight it has needs no patch, so a user that may only read can set it.
	require.NoError(t, router.SetWeight(10))
	assert.Empty(t, readerWrites.Take())
	assert.Empty(t, events.Take())

	// The read says there is none, and the create is refused. What the code does: the event for a
	// creation that failed is of type Normal.
	router, events = newSMIRouter(t, mayRead, rollouts["has-none"])
	err = router.SetWeight(10)
	require.Error(t, err)
	assert.True(t, k8serrors.IsForbidden(err), "not the refusal of the API server: %v", err)
	assert.Contains(t, err.Error(), `cannot create resource "trafficsplits"`)
	assert.Equal(t, []string{"create trafficsplits -> 403"}, readerWrites.Take())
	assert.Equal(t, []string{"Normal TrafficSplitNotCreated: TrafficSplit `has-none` failed creation: " + err.Error()}, events.Take())

	// The read is refused. That is not "not found": the router does not go on to create one, for
	// the Rollout that has a TrafficSplit and for the one that has none. Nothing is sent at all.
	mayNothing, nobodyWrites := s.RecordingSMIClientAs(nobody)
	for _, name := range []string{"has-a-split", "has-none"} {
		router, events = newSMIRouter(t, mayNothing, rollouts[name])
		err = router.SetWeight(60)
		require.Error(t, err, name)
		assert.True(t, k8serrors.IsForbidden(err), "%s: not the refusal of the API server: %v", name, err)
		assert.Contains(t, err.Error(), `cannot get resource "trafficsplits"`, name)
		assert.Empty(t, nobodyWrites.Take(), "%s: something was sent after a read that was refused", name)
		assert.Empty(t, events.Take(), name)
	}

	assert.Equal(t, "root stable: canary 10, stable 90; owned by Rollout has-a-split (controller)", smiSplit(s, "has-a-split"))
	_, err = s.SMIClient().SplitV1alpha1().TrafficSplits(s.Namespace()).Get(context.Background(), "has-none", metav1.GetOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "a TrafficSplit for the Rollout that had none: %v", err)
}
