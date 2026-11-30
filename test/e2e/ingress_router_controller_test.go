//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// These tests are about what the controller does with the Ingresses of a
// Rollout that routes by an ALB or by nginx, beyond what its routers do when
// they are called once (alb_router_test.go, nginx_router_test.go): it tries
// again a write that failed, and it puts back what someone else changed, on
// each Ingress of a Rollout that has several. No load balancer controller
// and no nginx is needed: only the objects are looked at. What they stand
// for among the unit tests of rollout/trafficrouting/alb and nginx is in
// test/migration-ledger.yaml.

// albRolloutOf is a canary Rollout of one nginx pod that routes traffic with
// these ALB Ingresses, with its two Services and the Ingresses. An update
// sets a weight of 25 and pauses.
func albRolloutOf(name string, ingresses ...string) string {
	manifest := plainService(name+"-stable", "app: "+name, "") + plainService(name+"-canary", "app: "+name, "")
	for _, ingress := range ingresses {
		manifest += fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  annotations:
    kubernetes.io/ingress.class: alb
spec:
  rules:
  - http:
      paths:
      - path: /*
        pathType: ImplementationSpecific
        backend:
          service:
            name: %s-stable
            port:
              name: use-annotation
`, ingress, name)
	}
	routing := "ingress: " + ingresses[0]
	if len(ingresses) > 1 {
		routing = "ingresses: [" + strings.Join(ingresses, ", ") + "]"
	}
	return manifest + fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 1
  selector:
    matchLabels:
      app: %[1]s
  strategy:
    canary:
      stableService: %[1]s-stable
      canaryService: %[1]s-canary
      trafficRouting:
        alb:
          %[2]s
          servicePort: 80
      steps:
      - setWeight: 25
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
`, name, routing)
}

// albSplit is the action of the Rollout of albRolloutOf with this weight on
// its canary Service.
func albSplit(name string, weight int) string {
	return fmt.Sprintf(`{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"%[1]s-canary","ServicePort":"80","Weight":%[2]d},{"ServiceName":"%[1]s-stable","ServicePort":"80","Weight":%[3]d}]}}`,
		name, weight, 100-weight)
}

// albSplitIs reports whether the Ingress has that action for the Rollout of
// albRolloutOf.
func albSplitIs(name, ingress string, weight int) func(w *fixtures.When) bool {
	return func(w *fixtures.When) bool {
		return w.GetIngressByName(ingress).Annotations[albActionKey(name+"-stable")] == albSplit(name, weight)
	}
}

// A patch of the ALB Ingress that the API server refuses fails the sync and
// is tried again until it goes through: here the patch that sets the weight
// of the first step of an update.
func TestALBIngressPatchIsTriedAgain(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name, ingress = "alb-again", "alb-again-ingress"
	w := s.Given().
		RolloutObjects(albRolloutOf(name, ingress)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the Ingress to send everything to the stable Service", albSplitIs(name, ingress, 0)).
		WaitForUnchanged("the Rollout and its Ingress", unchangedFor, rolloutAndIngresses(ingress))

	refused := s.FailControllerCalls(fixtures.Fault{
		Verb:     "patch",
		Resource: "ingresses",
		Name:     ingress,
		Status:   http.StatusInternalServerError,
		Times:    2,
	})
	w.UpdateSpec().
		WaitFor("two patches of the Ingress to be refused", func(*fixtures.When) bool { return refused.Hits() == 2 })
	// The sync in which the patch was refused ended in that error: the controller says so, and that is
	// what has the Rollout looked at again.
	w.WaitFor("a sync of the Rollout to end in the error of the patch", func(*fixtures.When) bool {
		return slices.ContainsFunc(s.ControllerLog(), func(line string) bool {
			return strings.Contains(line, "syncHandler error") && strings.Contains(line, "error patching alb ingress")
		})
	})

	w.WaitFor("the Ingress to have the weight of the step", albSplitIs(name, ingress, 25)).
		WaitForRolloutStatus("Paused")
	assert.Equal(t, 2, refused.Hits())
}

// Someone changes the weights in an ALB Ingress of a Rollout that is at
// rest. The Rollout has no reason of its own to reconcile; the ingress
// controller gives it one, and the Rollout puts the weights back, in each of
// its Ingresses.
func TestALBIngressesRepairedByTheirRollout(t *testing.T) {
	fixtures.KnownFailure(t, "with several ALB Ingresses, setting a weight ends at the first Ingress that has the weight already: a change to an Ingress after it is not put back (test/migration-reports/fix-plans/alb-ingress-after-an-unchanged-one-not-written.md)")
	s := fixtures.New(t)
	const name, first, second = "alb-repair", "alb-repair-first", "alb-repair-second"
	w := s.Given().
		RolloutObjects(albRolloutOf(name, first, second)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the first Ingress to send everything to the stable Service", albSplitIs(name, first, 0)).
		WaitFor("the second Ingress to send everything to the stable Service", albSplitIs(name, second, 0)).
		WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(first, second))

	half := fmt.Sprintf(`{"metadata":{"annotations":{%q:%q}}}`, albActionKey(name+"-stable"), albSplit(name, 50))
	w.PatchIngress(first, half).
		WaitFor("the first Ingress to send everything to the stable Service again", albSplitIs(name, first, 0)).
		WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(first, second)).
		PatchIngress(second, half).
		WaitFor("the second Ingress to send everything to the stable Service again", albSplitIs(name, second, 0))
}

// nginxRolloutOf is nginxRollout for a Rollout with several stable
// Ingresses: a canary Rollout of one nginx pod that routes traffic with
// these nginx Ingresses, with its two Services and the Ingresses.
func nginxRolloutOf(name string, ingresses ...string) string {
	manifest := plainService(name+"-stable", "app: "+name, "") + plainService(name+"-canary", "app: "+name, "")
	for _, ingress := range ingresses {
		manifest += fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  annotations:
    kubernetes.io/ingress.class: nginx
spec:
  rules:
  - http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: %s-stable
            port:
              number: 80
`, ingress, name)
	}
	return manifest + fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 1
  selector:
    matchLabels:
      app: %[1]s
  strategy:
    canary:
      stableService: %[1]s-stable
      canaryService: %[1]s-canary
      trafficRouting:
        nginx:
          stableIngresses: [%[2]s]
      steps:
      - setWeight: 25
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
`, name, strings.Join(ingresses, ", "))
}

// nginxWeightIs reports whether the Ingress is there with that canary
// weight.
func nginxWeightIs(ingress, weight string) func(w *fixtures.When) bool {
	return func(w *fixtures.When) bool {
		ing := w.FindIngress(ingress)
		return ing != nil && ing.Annotations[nginxCanaryWeight] == weight
	}
}

// A canary Ingress that the API server refuses to create fails the sync and
// is tried again until it is there.
func TestNginxCanaryIngressCreateIsTriedAgain(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "nginx-again"
	canary := ingressutil.GetCanaryIngressName(name, name+"-ingress")
	refused := s.FailControllerCalls(fixtures.Fault{
		Verb:     "create",
		Resource: "ingresses",
		Status:   http.StatusInternalServerError,
		Times:    2,
	})
	w := s.Given().
		RolloutObjects(nginxRollout(name)).
		When().
		ApplyManifests().
		WaitFor("two creates of the canary Ingress to be refused", func(*fixtures.When) bool { return refused.Hits() == 2 })
	// The sync in which the create was refused ended in that error: the controller says so, and that
	// is what has the Rollout looked at again.
	w.WaitFor("a sync of the Rollout to end in the error of the create", func(*fixtures.When) bool {
		return slices.ContainsFunc(s.ControllerLog(), func(line string) bool {
			return strings.Contains(line, "syncHandler error") && strings.Contains(line, "error creating canary ingress")
		})
	})

	w.WaitFor("the canary Ingress with a weight of 0", nginxWeightIs(canary, "0")).
		WaitForRolloutStatus("Healthy")
	assert.Equal(t, 2, refused.Hits())
}

// A Rollout with several stable nginx Ingresses has a canary Ingress for
// each: both get the weight of a step, and a weight that someone changes on
// either is put back, whatever the other has.
func TestNginxRolloutWithSeveralStableIngresses(t *testing.T) {
	s := fixtures.New(t)
	const name, first, second = "nginx-several", "nginx-several-first", "nginx-several-second"
	firstCanary, secondCanary := ingressutil.GetCanaryIngressName(name, first), ingressutil.GetCanaryIngressName(name, second)
	w := s.Given().
		RolloutObjects(nginxRolloutOf(name, first, second)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the first canary Ingress with a weight of 0", nginxWeightIs(firstCanary, "0")).
		WaitFor("the second canary Ingress with a weight of 0", nginxWeightIs(secondCanary, "0"))
	for _, canary := range []string{firstCanary, secondCanary} {
		paths := s.GetIngressByName(canary).Spec.Rules[0].HTTP.Paths
		if assert.Len(t, paths, 1, canary) && assert.NotNil(t, paths[0].Backend.Service, canary) {
			assert.Equal(t, name+"-canary", paths[0].Backend.Service.Name, canary)
		}
	}

	// The step of an update.
	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the first canary Ingress with the weight of the step", nginxWeightIs(firstCanary, "25")).
		WaitFor("the second canary Ingress with the weight of the step", nginxWeightIs(secondCanary, "25")).
		WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(first, second, firstCanary, secondCanary))

	// A change by hand, to the second and then to the first.
	half := fmt.Sprintf(`{"metadata":{"annotations":{%q:"50"}}}`, nginxCanaryWeight)
	w.PatchIngress(secondCanary, half).
		WaitFor("the second canary Ingress to have the weight of the step again", nginxWeightIs(secondCanary, "25")).
		WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(first, second, firstCanary, secondCanary)).
		PatchIngress(firstCanary, half).
		WaitFor("the first canary Ingress to have the weight of the step again", nginxWeightIs(firstCanary, "25"))
	assert.Equal(t, "25", s.GetIngressByName(secondCanary).Annotations[nginxCanaryWeight])
}

// A Rollout whose weights are parts of a maxTrafficWeight other than 100
// gets the canary pods for that share: 200 of 1000 is a fifth, one pod of
// five, and the stable ReplicaSet keeps all of its pods, as it does with a
// traffic router. The router is asked for 200 of 1000.
func TestNginxRolloutWithAMaxTrafficWeight(t *testing.T) {
	s := fixtures.New(t)
	const name, ingress = "nginx-max-weight", "nginx-max-weight-ingress"
	const total = "nginx.ingress.kubernetes.io/canary-weight-total"
	canary := ingressutil.GetCanaryIngressName(name, ingress)
	manifest := nginxRolloutOf(name, ingress)
	for old, changed := range map[string]string{
		"  replicas: 1\n":                         "  replicas: 5\n",
		"      trafficRouting:\n        nginx:\n": "      trafficRouting:\n        maxTrafficWeight: 1000\n        nginx:\n",
		"      - setWeight: 25\n":                 "      - setWeight: 200\n",
	} {
		require.Equal(t, 1, strings.Count(manifest, old), "the manifest of the Rollout has no %q to change", old)
		manifest = strings.Replace(manifest, old, changed, 1)
	}
	w := s.Given().
		RolloutObjects(manifest).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the canary Ingress with a weight of 0", nginxWeightIs(canary, "0"))
	assert.Equal(t, "1000", s.GetIngressByName(canary).Annotations[total])

	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the canary Ingress with the weight of the step", nginxWeightIs(canary, "200"))
	assert.Equal(t, "1000", s.GetIngressByName(canary).Annotations[total])
	stable, updated := w.GetReplicaSetByRevision("1"), w.GetReplicaSetByRevision("2")
	assert.EqualValues(t, 1, *updated.Spec.Replicas, "the canary ReplicaSet has the pods of another share than 200 of 1000")
	assert.EqualValues(t, 1, updated.Status.AvailableReplicas)
	assert.EqualValues(t, 5, *stable.Spec.Replicas, "the stable ReplicaSet gave up pods for the canary")
	weights := w.GetRollout().Status.Canary.Weights
	if assert.NotNil(t, weights) {
		assert.EqualValues(t, 200, weights.Canary.Weight)
		assert.EqualValues(t, 800, weights.Stable.Weight)
	}
}
