//go:build e2e
// +build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// These tests are about the ingress controller: the part of the controller
// that watches Ingresses. An Ingress that a Rollout routes traffic with and
// that someone changed makes that Rollout reconcile, which puts the Ingress
// right. And an AWS ALB Ingress that still carries the traffic weights of a
// Rollout that is gone is set back to send everything to the stable Service.
// Neither needs an ingress controller of AWS or nginx in the cluster: only
// the objects are looked at. The unit tests of the ingress package stay as
// they are (test/migration-ledger.yaml).

const (
	albManagedAnnotation = ingressutil.ManagedAnnotations
	nginxCanaryWeight    = "nginx.ingress.kubernetes.io/canary-weight"
)

func albActionKey(service string) string {
	return ingressutil.ALBIngressAnnotation + ingressutil.ALBActionPrefix + service
}

// albAction is the value of an ALB action annotation that splits traffic
// between a Service and its canary, 85 to 15. The two have different ports,
// so that a reset shows whose port it took. more is JSON for more fields of
// the ForwardConfig, with a leading comma.
func albAction(service string, more string) string {
	return fmt.Sprintf(`{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":%q,"ServicePort":"80","Weight":85},{"ServiceName":%q,"ServicePort":"8080","Weight":15}]%s}}`,
		service, service+"-canary", more)
}

// albIngress is an Ingress of class alb with one action, for the Service,
// that the named Rollout is said to manage. managed, if not empty, is the
// value of the annotation that says so, in place of the one that names the
// Rollout.
func albIngress(name, service, action, rollout, managed string) string {
	if managed == "" {
		managed = managedByRollout(rollout, service)
	}
	return fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  annotations:
    kubernetes.io/ingress.class: alb
    %s: %q
    %s: %q
spec:
  rules:
  - http:
      paths:
      - path: /*
        pathType: ImplementationSpecific
        backend:
          service:
            name: %s
            port:
              name: use-annotation
`, name, albActionKey(service), action, albManagedAnnotation, managed, service)
}

// managedByRollout is the value of the annotation that says that the Rollout
// manages the action for the Service, as albIngress writes it.
func managedByRollout(rollout, service string) string {
	value, _ := json.Marshal(map[string][]string{
		rollout: {albActionKey(service), ingressutil.ALBIngressAnnotation + ingressutil.ALBConditionPrefix + service},
	})
	return string(value)
}

// resetAction is what the controller sets an action to when the Rollout
// that managed it is gone: everything to the Service the action is named
// after.
func resetAction(service string, more string) string {
	return fmt.Sprintf(`{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":%q,"ServicePort":"80","Weight":100}]%s}}`, service, more)
}

// TestIngressALBResetWhenItsRolloutIsGone: an ALB Ingress carries the
// traffic split of a Rollout that no longer exists. The controller sets the
// action back to send everything to the stable Service, keeps what the
// action says about stickiness, and takes the Rollout out of the annotation
// that lists what is managed. An Ingress whose annotations it cannot make
// sense of it leaves as it is.
func TestIngressALBResetWhenItsRolloutIsGone(t *testing.T) {
	s := fixtures.New(t)
	const sticky = `,"TargetGroupStickinessConfig":{"Enabled":true,"DurationSeconds":300}`
	g := s.Given()
	// The ones that have to stay as they are come first. What each is given
	// as its action and as its managed annotation is what it has to have at
	// the end; reading them once they are applied would be too late to know
	// what the controller did to them.
	untouched := map[string]struct{ action, managed string }{
		"managed-not-json": {albAction("svc", ""), "not json"},
		"action-not-json":  {"{", managedByRollout("no-such-rollout", "svc")},
		"action-no-group":  {"{}", managedByRollout("no-such-rollout", "svc")},
	}
	for name, given := range untouched {
		g.ApplyManifests(albIngress(name, "svc", given.action, "", given.managed))
	}
	g.ApplyManifests(
		albIngress("split", "svc", albAction("svc", ""), "no-such-rollout", "") +
			albIngress("split-sticky", "svc", albAction("svc", sticky), "no-such-rollout", ""))
	w := g.When()

	for name, more := range map[string]string{"split": "", "split-sticky": sticky} {
		w.WaitFor("the action of Ingress "+name+" to be reset", func(w *fixtures.When) bool {
			_, managed := w.GetIngressByName(name).Annotations[albManagedAnnotation]
			return !managed
		})
		assert.JSONEq(t, resetAction("svc", more), s.GetIngressByName(name).Annotations[albActionKey("svc")], name)
	}

	// Touch the ones that stay, and give the controller one more Ingress to
	// reset: when that is done it has been through what came before.
	for name := range untouched {
		w.PatchIngress(name, `{"metadata":{"labels":{"touched":"yes"}}}`)
	}
	g.ApplyManifests(albIngress("split-later", "svc", albAction("svc", ""), "no-such-rollout", ""))
	w.WaitFor("the action of the last Ingress to be reset", func(w *fixtures.When) bool {
		_, managed := w.GetIngressByName("split-later").Annotations[albManagedAnnotation]
		return !managed
	})
	for name, given := range untouched {
		annotations := s.GetIngressByName(name).Annotations
		assert.Equal(t, given.action, annotations[albActionKey("svc")], name)
		assert.Equal(t, given.managed, annotations[albManagedAnnotation], name)
	}
	// An update that the API server refuses leaves an Ingress as it is, too.
	s.ExpectNoControllerSyncErrors()
}

// nginxRollout is a canary Rollout of one nginx pod that routes traffic
// with an nginx Ingress, with its Services and its Ingress.
func nginxRollout(name string) string {
	return plainService(name+"-stable", "app: "+name, "") +
		plainService(name+"-canary", "app: "+name, "") +
		fmt.Sprintf(`
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %[1]s-ingress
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
            name: %[1]s-stable
            port:
              number: 80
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
          stableIngress: %[1]s-ingress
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
`, name)
}

// rolloutAndIngresses is the state that WaitForUnchanged watches for a
// Rollout with Ingresses: the resource versions of the Rollout and of the
// Ingresses.
func rolloutAndIngresses(ingresses ...string) func(w *fixtures.When) string {
	return func(w *fixtures.When) string {
		state := w.GetRollout().ResourceVersion
		for _, name := range ingresses {
			state += " " + w.GetIngressByName(name).ResourceVersion
		}
		return state
	}
}

// healthyNginxRollout applies the Rollout of nginxRollout, waits until it is
// Healthy, has made its canary Ingress with no traffic on it, and nothing
// has changed about the Rollout and its two Ingresses for a while, and
// returns the name of the canary Ingress.
func healthyNginxRollout(t *testing.T, s *fixtures.Test, name string) (*fixtures.When, string) {
	t.Helper()
	w := s.Given().
		RolloutObjects(nginxRollout(name)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	canary := name + "-" + name + "-ingress" + ingressutil.CanaryIngressSuffix
	w.WaitFor("the canary Ingress with a weight of 0", func(w *fixtures.When) bool {
		ing := w.FindIngress(canary)
		return ing != nil && ing.Annotations[nginxCanaryWeight] == "0"
	})
	// Making the canary Ingress makes the Rollout reconcile once more. A
	// change the test made now could be put right by that reconcile, whatever
	// the ingress controller does about the change.
	w.WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(name+"-ingress", canary))
	return w, canary
}

// TestIngressRepairedByItsRollout: someone changes the canary Ingress of a
// Rollout that is at rest, so that half the traffic would go to the canary.
// The Rollout has no reason of its own to reconcile; the ingress controller
// gives it one, and the Rollout puts the weight back.
func TestIngressRepairedByItsRollout(t *testing.T) {
	s := fixtures.New(t)
	const name = "repaired"
	w, canary := healthyNginxRollout(t, s, name)

	w.PatchIngress(canary, fmt.Sprintf(`{"metadata":{"annotations":{%q:"50"}}}`, nginxCanaryWeight)).
		WaitFor("the canary Ingress to have a weight of 0 again", func(w *fixtures.When) bool {
			return w.GetIngressByName(canary).Annotations[nginxCanaryWeight] == "0"
		})

	// The same for a change to the Ingress the Rollout was given. It gets a
	// second path to the stable Service; the canary Ingress follows, with
	// the canary Service behind the path. The repair above was a write to
	// the canary Ingress like any other, with a reconcile of the Rollout
	// after it: wait for that to be over.
	path := func(p string) string {
		return fmt.Sprintf(`{"path":%q,"pathType":"Prefix","backend":{"service":{"name":%q,"port":{"number":80}}}}`, p, name+"-stable")
	}
	w.WaitForUnchanged("the Rollout and its Ingresses", unchangedFor, rolloutAndIngresses(name+"-ingress", canary)).
		PatchIngress(name+"-ingress", fmt.Sprintf(`{"spec":{"rules":[{"http":{"paths":[%s,%s]}}]}}`, path("/"), path("/extra"))).
		WaitFor("the canary Ingress to have the second path", func(w *fixtures.When) bool {
			rules := w.GetIngressByName(canary).Spec.Rules
			return len(rules) == 1 && rules[0].HTTP != nil && len(rules[0].HTTP.Paths) == 2
		})
	paths := s.GetIngressByName(canary).Spec.Rules[0].HTTP.Paths
	for _, p := range paths {
		require.NotNil(t, p.Backend.Service, p.Path)
		assert.Equal(t, name+"-canary", p.Backend.Service.Name, p.Path)
	}
	assert.Equal(t, "/extra", paths[1].Path)
	assert.Equal(t, "0", s.GetIngressByName(canary).Annotations[nginxCanaryWeight])
}

// What follows are tests of what the controller should do and does not.
// They are skipped unless run by name; each has a plan for the fix.

// TestIngressCanaryIngressRecreated: someone deletes the canary Ingress of a
// Rollout that is at rest. As for a change to it, the Rollout hears of it
// and makes the Ingress again.
func TestIngressCanaryIngressRecreated(t *testing.T) {
	fixtures.KnownFailure(t, "the ingress controller ignores an Ingress that is gone, so a deleted canary Ingress comes back only at its Rollout's next reconcile (test/migration-reports/fix-plans/ingress-deleted-canary-ingress-not-recreated.md)")
	s := fixtures.New(t)
	const name = "recreated"
	w, canary := healthyNginxRollout(t, s, name)

	w.DeleteObject("ingress", canary).
		WaitFor("the canary Ingress to be there again", func(w *fixtures.When) bool {
			return w.FindIngress(canary) != nil
		})
}

// TestIngressALBOfAnotherInstanceIsLeftAlone: two controllers with different
// instance IDs share a cluster. An ALB Ingress carries the traffic split of
// a Rollout that belongs to the other one. This controller does not have
// that Rollout in its cache, and must not take that for the Rollout being
// gone.
//
// The Ingress names the Rollout in the annotation as it is written today. A
// fix that puts the instance ID into the annotation (option B of the plan)
// needs the annotation of this test written the new way.
func TestIngressALBOfAnotherInstanceIsLeftAlone(t *testing.T) {
	fixtures.KnownFailure(t, "an ALB Ingress whose Rollout belongs to a controller with another instance ID is reset as if the Rollout were gone (test/migration-reports/fix-plans/ingress-alb-reset-for-rollout-of-another-instance.md)")
	s := fixtures.New(t)
	g := s.Given()
	// A Rollout of another controller: it exists, with another instance ID
	// than the one of the controller of the e2e tests, which does not look
	// at it.
	g.ApplyManifestsOfAnotherInstance(`
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: theirs
spec:
  replicas: 0
  selector:
    matchLabels:
      app: theirs
  strategy:
    canary:
      stableService: svc
      canaryService: svc-canary
      trafficRouting:
        alb:
          ingress: theirs
          servicePort: 80
  template:
    metadata:
      labels:
        app: theirs
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
`)
	g.ApplyManifests(albIngress("theirs", "svc", albAction("svc", ""), "theirs", ""))

	// An Ingress whose Rollout is gone for good shows when the controller
	// has been through both.
	g.ApplyManifests(albIngress("orphan", "svc", albAction("svc", ""), "no-such-rollout", ""))
	g.When().WaitFor("the action of the orphaned Ingress to be reset", func(w *fixtures.When) bool {
		_, managed := w.GetIngressByName("orphan").Annotations[albManagedAnnotation]
		return !managed
	})
	// What the Ingress was given is what it has to have still. Reading it
	// once it is applied would be too late to know what the controller did.
	annotations := s.GetIngressByName("theirs").Annotations
	assert.Equal(t, albAction("svc", ""), annotations[albActionKey("svc")], "the traffic split of the other controller's Rollout was changed")
	assert.Equal(t, managedByRollout("theirs", "svc"), annotations[albManagedAnnotation])
}
