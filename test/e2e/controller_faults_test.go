//go:build e2e
// +build e2e

package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These tests reach into the controller: they make some of its calls to the
// API server fail, or look at what it writes. They need the controller inside
// the test binary (E2E_CONTROLLER=inprocess) and are skipped without it.

// TestIstioDestinationRuleCleanupConflict deletes a Rollout whose
// DestinationRule the controller then has to clean, and makes the first two
// attempts fail with an update conflict. The controller has to try again
// until the clean-up is done.
//
// A conflict here used to end the controller process with a nil-pointer panic
// (test/migration-reports/fix-plans/istio-destinationrule-sync-error-crashes-controller.md).
func TestIstioDestinationRuleCleanupConflict(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newIstioTest(t)

	w := s.Given().
		RolloutObjects("@istio/istio-subset-split.yaml").
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		// The controller writes the hash of the stable ReplicaSet into the
		// DestinationRule in the reconcile after the one that makes the
		// Rollout healthy. Wait for it, and for the controller to be done,
		// so that the only updates of the rule from here on are the clean-up.
		WaitFor("the DestinationRule to carry the Rollout's labels", func(w *fixtures.When) bool {
			destrule := w.GetDestinationRule()
			if _, managed := destrule.Annotations[v1alpha1.ManagedByRolloutsKey]; !managed {
				return false
			}
			for _, subset := range destrule.Spec.Subsets {
				if _, labelled := subset.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]; !labelled {
					return false
				}
			}
			return len(destrule.Spec.Subsets) > 0
		}).
		WaitForControllerQuiet(2 * time.Second)

	conflicts := s.FailControllerCalls(fixtures.Fault{
		Verb:     "update",
		Resource: "destinationrules",
		Status:   http.StatusConflict,
		Times:    2,
	})
	w.DeleteRollout().
		WaitFor("the DestinationRule to be cleaned", func(w *fixtures.When) bool {
			_, managed := w.GetDestinationRule().Annotations[v1alpha1.ManagedByRolloutsKey]
			return !managed
		}).
		Then().
		Assert(func(t *fixtures.Then) {
			// Without the conflicts the test would have shown nothing.
			assert.Equal(s.T(), 2, conflicts.Hits())

			destrule := t.GetDestinationRule()
			for _, subset := range destrule.Spec.Subsets {
				assert.NotContains(s.T(), subset.Labels, v1alpha1.DefaultRolloutUniqueLabelKey)
			}
		})
}

// TestHealthyRolloutControllerQuiet checks that the controller leaves a
// Rollout alone once it is healthy: nothing changes, so there is nothing to
// write. A controller that keeps writing is reacting to its own changes.
func TestHealthyRolloutControllerQuiet(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)

	then := s.Given().
		HealthyRollout("@functional/rollout-basic.yaml").
		When().
		Then()
	// The controller created a ReplicaSet at least. If no write of it was
	// seen, seeing none below would mean nothing.
	if !assert.NotEmpty(t, s.ControllerWrites(), "none of the controller's writes was recorded") {
		return
	}
	then.ExpectControllerQuiet(10 * time.Second)
}

// TestScaleDownOnSuccessUpdateConflict is TestScaleDownOnSuccess, except that
// the controller's updates of the Deployment fail with a conflict for a
// while, as one does when the Deployment's status is written at the same
// moment. Once they no longer fail, the controller has to scale the
// Deployment down.
//
// One failed update is not enough to show the defect: when a change event for
// the Rollout is still waiting, the controller syncs once more and succeeds.
// So the updates fail until the controller has nothing left to do on its own.
// scaleDownOnSuccessManifest is a blue-green Rollout that takes its pod
// template from a Deployment and is to scale the Deployment down once it is
// Healthy itself.
const scaleDownOnSuccessManifest = `
kind: Service
apiVersion: v1
metadata:
  name: rollout-bluegreen-active
spec:
  selector:
    app: rollout-ref-deployment
  ports:
  - protocol: TCP
    port: 80
    targetPort: 8080
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: rollout-ref-deployment
spec:
  replicas: 2
  workloadRef:
    apiVersion: apps/v1
    kind: Deployment
    name: rollout-ref-deployment
    scaleDown: onsuccess
  strategy:
    blueGreen:
      activeService: rollout-bluegreen-active
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: rollout-ref-deployment
spec:
  replicas: 2
  selector:
    matchLabels:
      app: rollout-ref-deployment
  template:
    metadata:
      labels:
        app: rollout-ref-deployment
    spec:
      containers:
        - name: rollouts-demo
          image: argoproj/rollouts-demo:green
`

func TestScaleDownOnSuccessUpdateConflict(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newFunctionalTest(t)

	conflicts := s.FailControllerCalls(fixtures.Fault{
		Verb:     "update",
		Resource: "deployments",
		Status:   http.StatusConflict,
	})
	w := s.Given().
		RolloutObjects(scaleDownOnSuccessManifest).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the controller to try to scale the Deployment down", func(w *fixtures.When) bool {
			return conflicts.Hits() > 0
		}).
		// What the controller does after this, it does because the scale-down
		// failed, not because the Rollout gave it something else to do.
		WaitForControllerQuiet(3 * time.Second)

	conflicts.Remove()
	w.Then().
		ExpectDeploymentReplicasCount("The deployment has been scaled to 0 replicas", "rollout-ref-deployment", 0)
}

// TestScaleDownOnSuccessWaitsForAReadableDeployment: the controller reads
// the Deployment before it scales it down. While that read fails the
// Deployment keeps its pods, and the controller goes on trying; once the
// read works, the Deployment is scaled down.
func TestScaleDownOnSuccessWaitsForAReadableDeployment(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newFunctionalTest(t)

	reads := s.FailControllerCalls(fixtures.Fault{
		Verb:     "get",
		Resource: "deployments",
		Status:   http.StatusInternalServerError,
	})
	w := s.Given().
		RolloutObjects(scaleDownOnSuccessManifest).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("the controller to have tried twice to read the Deployment", func(w *fixtures.When) bool {
			return reads.Hits() >= 2
		})
	w.Then().
		ExpectDeploymentReplicasCount("The deployment still has its replicas", "rollout-ref-deployment", 2)

	reads.Remove()
	w.Then().
		ExpectDeploymentReplicasCount("The deployment has been scaled to 0 replicas", "rollout-ref-deployment", 0)
}
