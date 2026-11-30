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

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/traefik"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These are component tests of the Traefik traffic router: the router is
// built here, with the dynamic client of the test, through NewDynamicClient
// and NewReconciler as the Rollout controller does, and SetWeight is called
// as the controller calls it. The TraefikServices it reads and writes are
// real objects in the test's namespace, at traefik.io/v1alpha1, the group
// and version the router asks for unless the controller is started with
// others. The kind has no schema in the e2e cluster and nothing there acts
// on it. The Rollout the router works for is a value of the test; no
// controller reconciles anything here.
//
// What a weight does to a TraefikService is tested with values in
// rollout/trafficrouting/traefik. These tests are about what only a cluster
// shows: the read and the write of the right object, an object that is not
// there, and what happens when the API server refuses. No other test on a
// cluster runs this router. What these stand for among the unit tests of
// that package is in test/migration-ledger.yaml.

func newTraefikRouterTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	if !s.ServesResource(traefik.GetMappingGVR()) {
		s.T().SkipNow()
	}
	return s
}

// newTraefikRouter builds the router for a Rollout whose Services are
// "stable" and "canary" and whose TraefikService has the given name. The
// Rollout is not in the cluster.
func newTraefikRouter(s *fixtures.Test, client dynamic.Interface, traefikService string) (*traefik.Reconciler, *fixtures.RecordedEvents) {
	ro := &rov1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "traefik-rollout", Namespace: s.Namespace()},
		Spec: rov1.RolloutSpec{Strategy: rov1.RolloutStrategy{Canary: &rov1.CanaryStrategy{
			StableService:  "stable",
			CanaryService:  "canary",
			TrafficRouting: &rov1.RolloutTrafficRouting{Traefik: &rov1.TraefikTrafficRouting{WeightedTraefikServiceName: traefikService}},
		}}},
	}
	events := &fixtures.RecordedEvents{}
	return traefik.NewReconciler(&traefik.ReconcilerConfig{Rollout: ro, Client: traefik.NewDynamicClient(client, s.Namespace()), Recorder: events}), events
}

// traefikRouterService is the manifest of a TraefikService that sends
// everything to the first of two Services.
func traefikRouterService(name, first, second string) string {
	return fmt.Sprintf(`
---
apiVersion: traefik.io/v1alpha1
kind: TraefikService
metadata:
  name: %s
spec:
  weighted:
    services:
    - name: %s
      port: 80
      weight: 100
    - name: %s
      port: 80
      weight: 0
`, name, first, second)
}

func traefikRouterObject(s *fixtures.Test, name string) *unstructured.Unstructured {
	s.T().Helper()
	obj, err := s.DynamicClient().Resource(traefik.GetMappingGVR()).Namespace(s.Namespace()).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	return obj
}

// traefikRouterWeights reads a TraefikService and lists its weighted
// Services in their order: "stable:80 70, canary:80 30".
func traefikRouterWeights(s *fixtures.Test, name string) string {
	s.T().Helper()
	list, _, err := unstructured.NestedSlice(traefikRouterObject(s, name).Object, "spec", "weighted", "services")
	require.NoError(s.T(), err)
	var entries []string
	for _, item := range list {
		entry := item.(map[string]any)
		entries = append(entries, fmt.Sprintf("%v:%v %v", entry["name"], entry["port"], entry["weight"]))
	}
	return strings.Join(entries, ", ")
}

// A weight goes into the two entries of the Rollout's TraefikService. One
// that is not there, has no weighted Services or no entry for one of the
// Rollout's Services is an error and is not written.
func TestTraefikRouterSetsWeightsInItsTraefikService(t *testing.T) {
	s := newTraefikRouterTest(t)
	s.ApplyManifests(traefikRouterService("weighted", "stable", "canary") + traefikRouterService("of-another-rollout", "stable", "canary-of-another") + `
---
apiVersion: traefik.io/v1alpha1
kind: TraefikService
metadata:
  name: mirroring
spec:
  mirroring:
    name: stable
    port: 80
`)

	router, events := newTraefikRouter(s, s.DynamicClient(), "weighted")
	require.NoError(t, router.SetWeight(30))
	assert.Equal(t, "stable:80 70, canary:80 30", traefikRouterWeights(s, "weighted"))
	assert.Empty(t, events.Take())
	require.NoError(t, router.SetWeight(0))
	assert.Equal(t, "stable:80 100, canary:80 0", traefikRouterWeights(s, "weighted"))
	assert.Empty(t, events.Take())
	// The other TraefikServices of the namespace are not the Rollout's.
	assert.Equal(t, "stable:80 100, canary-of-another:80 0", traefikRouterWeights(s, "of-another-rollout"))

	router, events = newTraefikRouter(s, s.DynamicClient(), "service-that-is-not-there")
	err := router.SetWeight(30)
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, events.Take())
	_, err = s.DynamicClient().Resource(traefik.GetMappingGVR()).Namespace(s.Namespace()).Get(context.Background(), "service-that-is-not-there", metav1.GetOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "the TraefikService that was missing: %v", err)

	for name, wantErr := range map[string]string{
		"of-another-rollout": "traefik canary service was not found",
		"mirroring":          "spec.weighted.services was not found in traefik service manifest",
	} {
		written := traefikRouterObject(s, name).GetResourceVersion()
		router, events = newTraefikRouter(s, s.DynamicClient(), name)
		assert.EqualError(t, router.SetWeight(30), wantErr, name)
		assert.Empty(t, events.Take(), name)
		assert.Equal(t, written, traefikRouterObject(s, name).GetResourceVersion(), "the TraefikService %s was written", name)
	}
	assert.Equal(t, "stable:80 100, canary-of-another:80 0", traefikRouterWeights(s, "of-another-rollout"))
}

// What the API server refuses, the router returns, and an update that is
// refused is a Warning. The refusals are real: the router's client acts as a
// user that may only read, and then as one that may do nothing.
func TestTraefikRouterReturnsWhatTheAPIServerRefuses(t *testing.T) {
	s := newTraefikRouterTest(t)
	s.ApplyManifests(traefikRouterService("weighted", "stable", "canary"))

	const reader, nobody = "traefik-router-reader", "traefik-router-nobody"
	s.AllowUser(reader, rbacv1.PolicyRule{APIGroups: []string{"traefik.io"}, Resources: []string{"traefikservices"}, Verbs: []string{"get"}})
	mayRead := s.DynamicClientAs(reader)
	require.Eventually(t, func() bool {
		_, err := mayRead.Resource(traefik.GetMappingGVR()).Namespace(s.Namespace()).Get(context.Background(), "weighted", metav1.GetOptions{})
		return err == nil
	}, 30*time.Second, 250*time.Millisecond, "the reader was not allowed to read")
	written := traefikRouterObject(s, "weighted").GetResourceVersion()

	// The read goes through and the update is refused: for another weight, and for the weight the
	// object has. What the code does: the TraefikService is updated on every call, changed or not,
	// so a user that may only read cannot set even the weight it has.
	router, events := newTraefikRouter(s, mayRead, "weighted")
	for _, weight := range []int32{30, 0} {
		err := router.SetWeight(weight)
		require.Error(t, err)
		assert.True(t, k8serrors.IsForbidden(err), "not the refusal of the API server: %v", err)
		assert.Contains(t, err.Error(), `cannot update resource "traefikservices"`)
		assert.Equal(t, []string{`Warning TraefikServiceUpdateError: Error updating traefik service "weighted": ` + err.Error()}, events.Take())
	}

	// The read is refused.
	router, events = newTraefikRouter(s, s.DynamicClientAs(nobody), "weighted")
	err := router.SetWeight(30)
	require.Error(t, err)
	assert.True(t, k8serrors.IsForbidden(err), "not the refusal of the API server: %v", err)
	assert.Contains(t, err.Error(), `cannot get resource "traefikservices"`)
	assert.Empty(t, events.Take())

	assert.Equal(t, "stable:80 100, canary:80 0", traefikRouterWeights(s, "weighted"))
	assert.Equal(t, written, traefikRouterObject(s, "weighted").GetResourceVersion(), "the TraefikService was written")
}
