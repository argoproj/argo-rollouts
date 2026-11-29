//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These tests are about the service controller: the part of the controller
// that watches Services. It does two things. A Service that a Rollout manages
// and that someone changed makes that Rollout reconcile, which puts the
// Service right; a Service that carries the marks of a Rollout and belongs to
// none is cleaned of them. What they stand for among the unit tests of the
// service package is in test/migration-ledger.yaml.

const hashKey = rov1.DefaultRolloutUniqueLabelKey

// plainService is a Service manifest. selector is the YAML of its selector;
// metadata is more YAML for its metadata, such as annotations.
func plainService(name, selector, metadata string) string {
	return fmt.Sprintf(`
---
apiVersion: v1
kind: Service
metadata:
  name: %s%s
spec:
  ports:
  - port: 80
    targetPort: 80
  selector:%s
`, name, indentLines(metadata, 2), indentLines(selector, 4))
}

// managedBy is the annotation by which a Service says which Rollout manages
// it.
func managedBy(rollout string) string {
	return fmt.Sprintf("annotations:\n  %s: %s", rov1.ManagedByRolloutsKey, rollout)
}

// canaryRollout is a canary Rollout of nginx pods that names a stable and a
// canary Service, <name>-stable and <name>-canary.
func canaryRollout(name string, replicas int) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: %[2]d
  selector:
    matchLabels:
      app: %[1]s
  strategy:
    canary:
      stableService: %[1]s-stable
      canaryService: %[1]s-canary
      steps:
      - pause: {}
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
`, name, replicas)
}

// canaryRolloutWithServices is the Rollout of canaryRollout with one pod, and
// its two Services.
func canaryRolloutWithServices(name string) string {
	return plainService(name+"-stable", "app: "+name, "") +
		plainService(name+"-canary", "app: "+name, "") +
		canaryRollout(name, 1)
}

// unchangedFor is how long the objects of a Rollout have to stay as they are
// before a test takes the Rollout to be at rest and changes one of them.
const unchangedFor = 3 * time.Second

// rolloutAndServices is the state that WaitForUnchanged watches for a Rollout
// with Services: the resource versions of the Rollout and of the Services.
func rolloutAndServices(services ...string) func(w *fixtures.When) string {
	return func(w *fixtures.When) string {
		state := w.GetRollout().ResourceVersion
		for _, name := range services {
			state += " " + w.GetServiceByName(name).ResourceVersion
		}
		return state
	}
}

// healthyRolloutWithServices applies the Rollout of canaryRolloutWithServices,
// waits until it is Healthy, its stable Service points at its pods and
// nothing has changed about the three for a while, and returns the hash that
// the Service's selector then has.
func healthyRolloutWithServices(t *testing.T, s *fixtures.Test, name string) (*fixtures.When, string) {
	t.Helper()
	w := s.Given().
		RolloutObjects(canaryRolloutWithServices(name)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	var hash string
	w.WaitFor("the stable Service to select the stable pods", func(w *fixtures.When) bool {
		hash = w.GetRollout().Status.StableRS
		svc := w.GetServiceByName(name + "-stable")
		return hash != "" && svc.Spec.Selector[hashKey] == hash && svc.Annotations[rov1.ManagedByRolloutsKey] == name
	})
	// The Rollout's own write to the Service makes the Rollout reconcile once
	// more. A change the test made now could be put right by that reconcile,
	// whatever the service controller does about the change.
	w.WaitForUnchanged("the Rollout and its Services", unchangedFor, rolloutAndServices(name+"-stable", name+"-canary"))
	return w, hash
}

// cleaned reports whether the Service has neither the hash in its selector
// nor the annotation that names a Rollout.
func cleaned(svc *corev1.Service) bool {
	_, hasHash := svc.Spec.Selector[hashKey]
	_, hasAnnotation := svc.Annotations[rov1.ManagedByRolloutsKey]
	return !hasHash && !hasAnnotation
}

// orphanedService is a Service with a hash in its selector that names a
// Rollout which does not exist. The controller cleans it. A test that asserts
// that the controller left another Service alone makes one of these after
// that Service and waits for it to be cleaned: the controller has then been
// through what came before.
func orphanedService(name string) string {
	return plainService(name, "app: x\n"+hashKey+": abc123", managedBy("no-such-rollout"))
}

// TestServiceRepairedByItsRollout: someone changes the Service of a Rollout
// that is at rest. The Rollout has no reason of its own to reconcile; the
// service controller gives it one, and the Rollout puts the Service right.
func TestServiceRepairedByItsRollout(t *testing.T) {
	s := fixtures.New(t)
	const name = "repaired"
	w, hash := healthyRolloutWithServices(t, s, name)
	stable := name + "-stable"

	// The hash in the selector is changed: the Service selects no pod.
	w.PatchService(stable, fmt.Sprintf(`{"spec":{"selector":{%q:"0000000000"}}}`, hashKey)).
		WaitFor("the stable Service to select the stable pods again", func(w *fixtures.When) bool {
			return w.GetServiceByName(stable).Spec.Selector[hashKey] == hash
		})

	// The same, and the annotation that says whose the Service is is gone
	// too. The controller then finds the Rollout through its own index. The
	// repair above was a write to the Service like any other, with a
	// reconcile of the Rollout after it: wait for that to be over.
	w.WaitForUnchanged("the Rollout and its Services", unchangedFor, rolloutAndServices(stable, name+"-canary")).
		PatchService(stable, fmt.Sprintf(`{"metadata":{"annotations":{%q:null}},"spec":{"selector":{%q:"0000000000"}}}`, rov1.ManagedByRolloutsKey, hashKey)).
		WaitFor("the stable Service to be the Rollout's again", func(w *fixtures.When) bool {
			svc := w.GetServiceByName(stable)
			return svc.Spec.Selector[hashKey] == hash && svc.Annotations[rov1.ManagedByRolloutsKey] == name
		})
	assert.Equal(t, map[string]string{"app": name, hashKey: hash}, s.GetServiceByName(stable).Spec.Selector)
}

// TestServicesNobodyManages: Services that carry the marks of a Rollout and
// are no Rollout's. One that names a Rollout which does not exist is cleaned:
// the hash leaves its selector and the annotation goes. So is one that names
// a Rollout which exists and does not name the Service. One that has a hash
// in its selector and no annotation is left as it is, which is what keeps
// the Services of Experiments working. One that has the annotation and no
// hash is left as it is too: the controller looks only at Services with a
// hash. (That last one is what the controller does today, and what option A
// of test/migration-reports/fix-plans/service-without-hash-not-repaired.md
// would change.)
func TestServicesNobodyManages(t *testing.T) {
	s := fixtures.New(t)
	const orphan, disowned, unmarked, annotated = "orphan", "disowned", "unmarked", "annotated"
	g := s.Given()
	// A Rollout that exists and names other Services than the ones here. It
	// is applied as another controller's so that nothing reconciles it; the
	// service controller asks the API server for the Rollout a Service names,
	// whoever the Rollout belongs to.
	g.ApplyManifestsOfAnotherInstance(canaryRollout("other", 0))
	g.ApplyManifests(
		// The ones that have to stay as they are come first.
		plainService(unmarked, "app: x\n"+hashKey+": abc123", "") +
			plainService(annotated, "app: x", managedBy("no-such-rollout")) +
			orphanedService(orphan) +
			plainService(disowned, "app: x\n"+hashKey+": abc123", managedBy("other")))
	w := g.When()

	for _, name := range []string{orphan, disowned} {
		w.WaitFor("Service "+name+" to be cleaned", func(w *fixtures.When) bool {
			return cleaned(w.GetServiceByName(name))
		})
		assert.Equal(t, map[string]string{"app": "x"}, s.GetServiceByName(name).Spec.Selector, name)
	}

	// The other two were there before the ones that were cleaned. Touch them
	// once more and give the controller another Service to clean: when that
	// is done it has been through what came before.
	w.PatchService(unmarked, `{"metadata":{"labels":{"touched":"yes"}}}`).
		PatchService(annotated, `{"metadata":{"labels":{"touched":"yes"}}}`)
	g.ApplyManifests(orphanedService("orphan-later"))
	w.WaitFor("the last orphaned Service to be cleaned", func(w *fixtures.When) bool {
		return cleaned(w.GetServiceByName("orphan-later"))
	})
	assert.Equal(t, map[string]string{"app": "x", hashKey: "abc123"}, s.GetServiceByName(unmarked).Spec.Selector)
	left := s.GetServiceByName(annotated)
	assert.Equal(t, "no-such-rollout", left.Annotations[rov1.ManagedByRolloutsKey])
	assert.Equal(t, map[string]string{"app": "x"}, left.Spec.Selector)
	// A patch that the API server refuses leaves a Service as it is, too.
	s.ExpectNoControllerSyncErrors()
}

// TestServiceOfAnotherInstanceIsLeftAlone: two controllers with different
// instance IDs share a cluster. A Service carries the marks of a Rollout
// that belongs to the other one. This controller does not have that Rollout
// in its cache; it asks the API server, finds that the Rollout names the
// Service, and leaves the Service as it is.
func TestServiceOfAnotherInstanceIsLeftAlone(t *testing.T) {
	s := fixtures.New(t)
	const name = "theirs"
	stable := name + "-stable"
	g := s.Given()
	g.ApplyManifestsOfAnotherInstance(canaryRollout(name, 0))
	g.ApplyManifests(plainService(stable, "app: "+name+"\n"+hashKey+": abc123", managedBy(name)))
	w := g.When()

	// An orphaned Service made after it shows when the controller has been
	// through both. Then once more, as in TestServicesNobodyManages.
	g.ApplyManifests(orphanedService("orphan"))
	w.WaitFor("the orphaned Service to be cleaned", func(w *fixtures.When) bool {
		return cleaned(w.GetServiceByName("orphan"))
	})
	w.PatchService(stable, `{"metadata":{"labels":{"touched":"yes"}}}`)
	g.ApplyManifests(orphanedService("orphan-later"))
	w.WaitFor("the last orphaned Service to be cleaned", func(w *fixtures.When) bool {
		return cleaned(w.GetServiceByName("orphan-later"))
	})
	svc := s.GetServiceByName(stable)
	assert.Equal(t, map[string]string{"app": name, hashKey: "abc123"}, svc.Spec.Selector)
	assert.Equal(t, name, svc.Annotations[rov1.ManagedByRolloutsKey])
	s.ExpectNoControllerSyncErrors()
}

// TestServiceCleanUpIsRetried: the API server refuses the patch that cleans
// an orphaned Service, twice. The controller tries again until it works.
func TestServiceCleanUpIsRetried(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "orphan"
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "patch", Resource: "services", Name: name, Status: http.StatusInternalServerError, Times: 2})
	g := s.Given()
	g.ApplyManifests(orphanedService(name))

	g.When().WaitFor("the orphaned Service to be cleaned", func(w *fixtures.When) bool {
		return cleaned(w.GetServiceByName(name))
	})
	assert.Equal(t, 2, failures.Hits())
}

// What follows are tests of what the controller should do and does not.
// They are skipped unless run by name; each has a plan for the fix.

// TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead: the service
// controller asks the API server for the Rollout that a Service names, to
// see whether the Service is still that Rollout's. When that read fails, the
// controller does not know, and must leave the Service alone.
//
// The Rollout is one of another controller, as in
// TestServiceOfAnotherInstanceIsLeftAlone: a Rollout that this controller
// has to ask the API server for, also after a fix that looks in its own
// cache first.
func TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead(t *testing.T) {
	fixtures.KnownFailure(t, "a failed read of the Rollout is taken for a Rollout that no longer names the Service, and the Service loses its selector (test/migration-reports/fix-plans/service-stripped-when-rollout-read-fails.md)")
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "read-fails"
	stable := name + "-stable"
	g := s.Given()
	g.ApplyManifestsOfAnotherInstance(canaryRollout(name, 0))
	// Nothing reads this Rollout by name but the service controller, for the
	// Service below.
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "get", Resource: "rollouts", Name: name, Status: http.StatusInternalServerError, Times: 1})
	g.ApplyManifests(plainService(stable, "app: "+name+"\n"+hashKey+": abc123", managedBy(name)))
	w := g.When()
	w.WaitFor("the controller to read the Rollout", func(w *fixtures.When) bool { return failures.Hits() >= 1 })

	// Whatever the controller does about the Service after that read, it
	// asks for at once. An orphaned Service made now is cleaned by a patch
	// that is asked for later: when that one is through, so is the other.
	g.ApplyManifests(orphanedService("orphan"))
	w.WaitFor("the orphaned Service to be cleaned", func(w *fixtures.When) bool {
		return cleaned(w.GetServiceByName("orphan"))
	})
	for _, call := range s.ControllerWrites() {
		if call.Resource == "services" && call.Name == stable {
			t.Errorf("the controller wrote to the Service whose Rollout it could not read: %s %s/%s -> %d", call.Verb, call.Resource, call.Name, call.Status)
		}
	}
	svc := s.GetServiceByName(stable)
	assert.Equal(t, map[string]string{"app": name, hashKey: "abc123"}, svc.Spec.Selector)
	assert.Equal(t, name, svc.Annotations[rov1.ManagedByRolloutsKey])
}

// TestServiceWithoutHashIsRepaired: someone takes the hash out of the
// selector of a Service that a Rollout manages, so that the Service selects
// the pods of every revision. As for any other change to the Service, the
// Rollout puts it right.
func TestServiceWithoutHashIsRepaired(t *testing.T) {
	fixtures.KnownFailure(t, "a Service that has lost the hash of its selector is ignored by the service controller, so its Rollout repairs it only at its next reconcile (test/migration-reports/fix-plans/service-without-hash-not-repaired.md)")
	s := fixtures.New(t)
	const name = "hash-removed"
	w, hash := healthyRolloutWithServices(t, s, name)
	stable := name + "-stable"

	w.PatchService(stable, fmt.Sprintf(`{"spec":{"selector":{%q:null}}}`, hashKey)).
		WaitFor("the stable Service to select the stable pods again", func(w *fixtures.When) bool {
			return w.GetServiceByName(stable).Spec.Selector[hashKey] == hash
		})
}
