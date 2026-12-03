//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// These tests are about what the rollout controller does with a canary or a
// blue-green Rollout that waits: at a pause, with spec.paused, for a Service
// that is not there, for a scale-down delay, for a promotion while someone
// scales it. They stand for unit tests of rollout/canary_test.go and
// rollout/bluegreen_test.go that asserted the calls the controller made to a
// fake API server; which ones is in test/migration-ledger.yaml and in
// test/migration-reports/rollout/survey-canary-bluegreen.md, section
// "Scenario groups".

// newRolloutScenarioTest sets up one test of this file.
func newRolloutScenarioTest(t *testing.T) *fixtures.Test {
	return fixtures.New(t)
}

// scaleDownDeadlineKey is the annotation in which the controller notes when
// an old ReplicaSet is to be scaled down.
const scaleDownDeadlineKey = rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey

// scenarioRollout is a Rollout of nginx pods. strategy is the YAML of
// spec.strategy, such as "canary:\n  steps:\n  - pause: {}".
func scenarioRollout(name string, replicas int, strategy string) string {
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
  strategy:%[3]s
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
`, name, replicas, indentLines(strategy, 4))
}

// blueGreenScenario is a blue-green Rollout with its active Service,
// <name>-active, and, if preview is set, its preview Service,
// <name>-preview. more is more YAML for spec.strategy.blueGreen.
func blueGreenScenario(name string, replicas int, preview bool, more string) string {
	manifests := plainService(name+"-active", "app: "+name, "")
	strategy := "blueGreen:\n  activeService: " + name + "-active"
	if preview {
		manifests += plainService(name+"-preview", "app: "+name, "")
		strategy += "\n  previewService: " + name + "-preview"
	}
	strategy += indentLines(more, 2)
	return manifests + scenarioRollout(name, replicas, strategy)
}

// pauseConditionOf returns the pause condition the Rollout has for that
// reason, or nil.
func pauseConditionOf(ro *rov1.Rollout, reason rov1.PauseReason) *rov1.PauseCondition {
	for i := range ro.Status.PauseConditions {
		if ro.Status.PauseConditions[i].Reason == reason {
			return &ro.Status.PauseConditions[i]
		}
	}
	return nil
}

// hasPausedCondition reports whether the Rollout has the condition Paused
// with the status True. The controller writes it in the reconcile after the
// one in which it pauses the Rollout.
func hasPausedCondition(ro *rov1.Rollout) bool {
	cond := conditions.GetRolloutCondition(ro.Status, rov1.RolloutPaused)
	return cond != nil && cond.Status == corev1.ConditionTrue
}

// stepIndexOf is the canary step the Rollout is at, or -1 when its status
// has none.
func stepIndexOf(ro *rov1.Rollout) int32 {
	if ro.Status.CurrentStepIndex == nil {
		return -1
	}
	return *ro.Status.CurrentStepIndex
}

// reconciledWithoutAWrite gives the controller a reason to reconcile the
// Rollout, by a label that means nothing to it, waits until the controller
// has begun a reconcile of the Rollout as it is after that, and fails the
// test if the controller writes anything in the test's namespace then. A
// controller that is merely quiet has not shown that a reconcile of the
// Rollout has nothing to write.
func reconciledWithoutAWrite(s *fixtures.Test, w *fixtures.When) {
	writes := len(s.ControllerWrites())
	version := w.PokeRollout()
	w.WaitFor("the controller to reconcile the Rollout once more", func(*fixtures.When) bool {
		for _, line := range s.ControllerLog() {
			if strings.Contains(line, "Started syncing rollout") && strings.Contains(line, "resourceVersion="+version) {
				return true
			}
		}
		return false
	})
	w.Then().ExpectNoControllerWritesSince(writes, 3*time.Second)
}

// scaledTo reports whether the ReplicaSet is to have n pods and has n
// available.
func scaledTo(rs *appsv1.ReplicaSet, n int32) bool {
	return rs.Spec.Replicas != nil && *rs.Spec.Replicas == n && rs.Status.AvailableReplicas == n
}

// waitForScaleDownDeadline waits until the ReplicaSet has a scale-down
// deadline. It returns the deadline, the moment the test saw it, and how
// many pods the ReplicaSet had at that moment.
func waitForScaleDownDeadline(t *testing.T, w *fixtures.When, rsName string) (deadline, seen time.Time, pods int) {
	t.Helper()
	var written string
	w.WaitFor("ReplicaSet "+rsName+" to get a scale-down deadline", func(w *fixtures.When) bool {
		written = w.GetReplicaSetByName(rsName).Annotations[scaleDownDeadlineKey]
		if written == "" {
			return false
		}
		seen, pods = time.Now(), w.LivePodsOfReplicaSet(rsName)
		return true
	})
	var err error
	deadline, err = time.Parse(time.RFC3339, written)
	require.NoError(t, err, "the scale-down deadline of %s is %q", rsName, written)
	return deadline, seen, pods
}

// waitForNoPods waits until the ReplicaSet has no pod left that is not being
// deleted, and returns the moment the test saw that.
func waitForNoPods(w *fixtures.When, rsName string) time.Time {
	var gone time.Time
	w.WaitFor("the pods of ReplicaSet "+rsName+" to go", func(w *fixtures.When) bool {
		if w.LivePodsOfReplicaSet(rsName) > 0 {
			return false
		}
		gone = time.Now()
		return true
	})
	return gone
}

// TestCanaryPausedAtAStepIsLeftAlone: a canary Rollout that has reached a
// pause step without a duration. The status says so, with the time the pause
// began, the step the Rollout is at, and the counts and the selector an
// autoscaler reads. After that the controller has nothing to do, and writes
// nothing: not to the Rollout, not to its ReplicaSets.
func TestCanaryPausedAtAStepIsLeftAlone(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutScenarioTest(t)
	w := s.Given().
		HealthyRollout("@functional/rollout-basic.yaml").
		When()

	updated := time.Now()
	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		// The condition Paused comes one reconcile after the pause itself.
		// Both ReplicaSets have their pod by now: the step before the pause
		// is over only when they do.
		WaitFor("the condition Paused and the counts of a paused canary", func(w *fixtures.When) bool {
			ro := w.GetRollout()
			return hasPausedCondition(ro) && ro.Status.HPAReplicas == 2
		})

	ro := w.GetRollout()
	require.Len(t, ro.Status.PauseConditions, 1)
	pause := ro.Status.PauseConditions[0]
	assert.Equal(t, rov1.PauseReasonCanaryPauseStep, pause.Reason)
	// The time in the status has whole seconds.
	assert.False(t, pause.StartTime.Time.Before(updated.Truncate(time.Second)), "the pause began at %v, before the update at %v", pause.StartTime, updated)
	assert.False(t, pause.StartTime.Time.After(time.Now()), "the pause began at %v, which is yet to come", pause.StartTime)
	assert.True(t, ro.Status.ControllerPause)
	assert.EqualValues(t, 1, stepIndexOf(ro))
	assert.Equal(t, rov1.RolloutPhasePaused, ro.Status.Phase)
	assert.Equal(t, string(rov1.PauseReasonCanaryPauseStep), ro.Status.Message)
	// What an autoscaler reads: the pods of both ReplicaSets, and the
	// selector of the Rollout.
	assert.EqualValues(t, 2, ro.Status.HPAReplicas)
	assert.Equal(t, "app=basic", ro.Status.Selector)
	// A pause without an end waits for a person, and its time is kept apart
	// from the duration of the update.
	if assert.NotNil(t, ro.Status.Duration) {
		assert.NotNil(t, ro.Status.Duration.ManualPauseStartedAt)
	}
	then := w.Then().ExpectCanaryStablePodCount(1, 1)

	// The controller wrote the status above at least. If no write of it was
	// seen, seeing none below would mean nothing.
	require.NotEmpty(t, s.ControllerWrites(), "none of the controller's writes was recorded")
	then.ExpectControllerQuiet(5 * time.Second)
	reconciledWithoutAWrite(s, w)

	after := w.GetRollout()
	assert.EqualValues(t, 1, stepIndexOf(after))
	assert.Equal(t, ro.Status.PauseConditions, after.Status.PauseConditions)
	w.Then().ExpectCanaryStablePodCount(1, 1)
}

// TestBlueGreenPausedBeforePromotionIsLeftAlone: a blue-green Rollout whose
// new ReplicaSet is ready and that waits for a person to promote it. The
// status says so, the preview Service is on the new ReplicaSet and the
// active Service on the old one, and after that the controller writes
// nothing.
func TestBlueGreenPausedBeforePromotionIsLeftAlone(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutScenarioTest(t)
	const name = "bg-paused"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, true, "autoPromotionEnabled: false")).
		When()

	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the condition Paused", func(w *fixtures.When) bool {
			return hasPausedCondition(w.GetRollout())
		})

	ro := w.GetRollout()
	require.Len(t, ro.Status.PauseConditions, 1)
	assert.Equal(t, rov1.PauseReasonBlueGreenPause, ro.Status.PauseConditions[0].Reason)
	assert.True(t, ro.Status.ControllerPause)
	assert.Equal(t, string(rov1.PauseReasonBlueGreenPause), ro.Status.Message)
	then := w.Then().
		ExpectActiveRevision("1").
		ExpectPreviewRevision("2").
		ExpectRevisionPodCount("1", 1).
		ExpectRevisionPodCount("2", 1)

	require.NotEmpty(t, s.ControllerWrites(), "none of the controller's writes was recorded")
	then.ExpectControllerQuiet(5 * time.Second)
	reconciledWithoutAWrite(s, w)

	after := w.GetRollout()
	assert.Equal(t, rov1.RolloutPhasePaused, after.Status.Phase)
	assert.Equal(t, ro.Status.PauseConditions, after.Status.PauseConditions)
	w.Then().
		ExpectActiveRevision("1").
		ExpectPreviewRevision("2").
		ExpectRevisionPodCount("1", 1).
		ExpectRevisionPodCount("2", 1)
}

// TestSpecPausedHoldsATimedCanaryPause: a canary Rollout is at a pause step
// of ten seconds when someone sets spec.paused. The ten seconds pass and the
// Rollout stays at the step: it is paused by hand now, and says so. Once
// spec.paused is taken back, the step is over, because its time is, and the
// Rollout finishes.
func TestSpecPausedHoldsATimedCanaryPause(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "paused-timed-step"
	const pause = 10 * time.Second
	w := s.Given().
		HealthyRollout(scenarioRollout(name, 1, "canary:\n  steps:\n  - setWeight: 50\n  - pause: {duration: 10s}")).
		When()

	w.UpdateSpec().WaitForRolloutCanaryStepIndex(1)
	step := pauseConditionOf(w.GetRollout(), rov1.PauseReasonCanaryPauseStep)
	require.NotNil(t, step, "the Rollout is at its pause step without a pause condition")
	w.UpdateSpec(`{"spec":{"paused":true}}`)
	// If the step was nearly over when spec.paused was set, the Rollout may
	// have gone on before the controller saw it, and the test would say
	// nothing about the controller.
	require.Less(t, time.Since(step.StartTime.Time), pause-3*time.Second, "the test set spec.paused too late in the pause step to show anything")

	w.WaitForRolloutMessage("manually paused").
		// Until well after the end of the ten seconds.
		WaitForUnchanged("the step of the Rollout", pause+3*time.Second, func(w *fixtures.When) string {
			ro := w.GetRollout()
			return fmt.Sprint(stepIndexOf(ro), ro.Status.StableRS, ro.Status.Phase)
		})

	ro := w.GetRollout()
	assert.Greater(t, time.Since(step.StartTime.Time), pause, "the time of the pause step is not over yet")
	assert.EqualValues(t, 1, stepIndexOf(ro), "the Rollout left its step while spec.paused was set")
	assert.Equal(t, rov1.RolloutPhasePaused, ro.Status.Phase)
	assert.Equal(t, "manually paused", ro.Status.Message)
	assert.NotEqual(t, ro.Status.CurrentPodHash, ro.Status.StableRS, "the new version was made the stable one while spec.paused was set")
	if assert.NotNil(t, ro.Status.Duration) {
		assert.NotNil(t, ro.Status.Duration.ManualPauseStartedAt, "a pause by hand is to be counted apart from the duration of the update")
	}
	w.Then().ExpectCanaryStablePodCount(1, 1)

	w.UpdateSpec(`{"spec":{"paused":false}}`).
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectStableRevision("2").
		ExpectRevisionPodCount("2", 1)
}

// TestSpecPausedHoldsABlueGreenAutoPromotion: a blue-green Rollout waits the
// ten seconds of autoPromotionSeconds before it switches its active Service
// when someone sets spec.paused. The ten seconds pass and the active Service
// stays where it is. Once spec.paused is taken back, the Service is switched,
// because the time is over.
func TestSpecPausedHoldsABlueGreenAutoPromotion(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "paused-auto-promotion"
	const autoPromotion = 10 * time.Second
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, false, "autoPromotionSeconds: 10")).
		When()

	w.UpdateSpec().WaitForRolloutStatus("Paused")
	waiting := pauseConditionOf(w.GetRollout(), rov1.PauseReasonBlueGreenPause)
	require.NotNil(t, waiting, "the Rollout is paused before its promotion without a pause condition")
	w.UpdateSpec(`{"spec":{"paused":true}}`)
	require.Less(t, time.Since(waiting.StartTime.Time), autoPromotion-3*time.Second, "the test set spec.paused too late before the promotion to show anything")

	w.WaitForRolloutMessage("manually paused").
		WaitForUnchanged("the active Service", autoPromotion+3*time.Second, func(w *fixtures.When) string {
			ro := w.GetRollout()
			return fmt.Sprint(w.GetServiceByName(name + "-active").Spec.Selector[hashKey], ro.Status.BlueGreen.ActiveSelector, ro.Status.StableRS, ro.Status.Phase)
		})

	assert.Greater(t, time.Since(waiting.StartTime.Time), autoPromotion, "the time before the promotion is not over yet")
	w.Then().
		ExpectActiveRevision("1").
		ExpectRolloutStatus("Paused").
		ExpectRolloutMessage("manually paused").
		ExpectRevisionPodCount("1", 1).
		ExpectRevisionPodCount("2", 1)

	w.UpdateSpec(`{"spec":{"paused":false}}`).
		WaitForActiveRevision("2").
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectStableRevision("2")
}

// TestCanaryWithAMissingServiceIsInvalidUntilItExists: a canary Rollout
// names a canary Service that is not there. The Rollout is invalid, says
// which field is wrong and why, and gets no ReplicaSet. When the Service is
// made, the Rollout becomes Healthy without anyone touching it.
func TestCanaryWithAMissingServiceIsInvalidUntilItExists(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name, missing = "names-missing-service", "missing-canary"
	w := s.Given().
		RolloutObjects(plainService(name+"-stable", "app: "+name, "") +
			scenarioRollout(name, 1, "canary:\n  stableService: "+name+"-stable\n  canaryService: "+missing)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Degraded")

	ro := w.GetRollout()
	message := fmt.Sprintf(`The Rollout "%s" is invalid: spec.strategy.canary.canaryService: Invalid value: "%s": service "%s" not found`, name, missing, missing)
	if invalid := conditions.GetRolloutCondition(ro.Status, rov1.InvalidSpec); assert.NotNil(t, invalid, "no condition InvalidSpec") {
		assert.Equal(t, corev1.ConditionTrue, invalid.Status)
		assert.Equal(t, conditions.InvalidSpecReason, invalid.Reason)
		assert.Equal(t, message, invalid.Message)
	}
	assert.Equal(t, "InvalidSpec: "+message, ro.Status.Message)
	// The Rollout is found invalid before a ReplicaSet is made for it.
	w.Then().ExpectReplicaSets("no ReplicaSet for an invalid Rollout", func(list *appsv1.ReplicaSetList) bool {
		return len(list.Items) == 0
	})
	if inProcess, err := fixtures.ControllerInProcess(); err == nil && inProcess {
		// Nor did the controller try to make one.
		for _, call := range s.ControllerWrites() {
			assert.False(t, call.Verb == "create" && call.Resource == "replicasets", "the controller tried to create a ReplicaSet for an invalid Rollout: %v", call)
		}
	}

	w.ApplyManifests(plainService(missing, "app: "+name, "")).
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectRevisionPodCount("1", 1)
	assert.Nil(t, conditions.GetRolloutCondition(w.GetRollout().Status, rov1.InvalidSpec), "the Rollout is Healthy and still has the condition InvalidSpec")
}

// TestBlueGreenScaleDownDelayAndRollbackInsideIt: what happens to the old
// ReplicaSet of a blue-green Rollout with scaleDownDelaySeconds, and to a
// Rollout that is set back to that ReplicaSet while it still waits.
//
// After a promotion the old ReplicaSet gets a deadline, the delay from then,
// and keeps its pod; it is scaled down no earlier than the deadline, and the
// deadline is taken off it. A Rollout whose template is set back to an old
// ReplicaSet that is still inside its delay goes back to it at once: the
// pause before a promotion is left out, the ReplicaSet loses its deadline
// and keeps its pod beyond it, and the ReplicaSet the Rollout came from goes
// after a delay of its own.
func TestBlueGreenScaleDownDelayAndRollbackInsideIt(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "bg-scale-down-delay"
	const delay = 10 * time.Second
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, false, "scaleDownDelaySeconds: 10\nautoPromotionEnabled: false")).
		When()
	rs1 := w.GetReplicaSetByRevision("1").Name

	// The first update, promoted by hand.
	w.UpdateSpec().WaitForRolloutStatus("Paused")
	rs2 := w.GetReplicaSetByRevision("2").Name
	promoted := time.Now()
	w.PromoteRollout().
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectActiveRevision("2")

	deadline, seen, pods := waitForScaleDownDeadline(t, w, rs1)
	// The deadline is written in whole seconds.
	assert.False(t, deadline.Before(promoted.Add(delay-time.Second)), "the deadline %v is less than the delay after the promotion at %v", deadline, promoted)
	assert.False(t, deadline.After(seen.Add(delay)), "the deadline %v is more than the delay after %v, when it was there", deadline, seen)
	require.True(t, seen.Before(deadline.Add(-2*time.Second)), "the test saw the deadline too late to say what the ReplicaSet had before it")
	assert.Equal(t, 1, pods, "inside its delay the old ReplicaSet keeps its pod")

	gone := waitForNoPods(w, rs1)
	assert.False(t, gone.Before(deadline), "the old ReplicaSet lost its pod at %v, before its deadline %v", gone, deadline)
	old := w.GetReplicaSetByName(rs1)
	assert.EqualValues(t, 0, *old.Spec.Replicas)
	assert.NotContains(t, old.Annotations, scaleDownDeadlineKey, "a ReplicaSet that is scaled down keeps no deadline")

	// A second update, promoted by hand, and then back to the template of
	// the ReplicaSet it replaced, while that one is inside its delay.
	w.UpdateSpec().WaitForRolloutStatus("Paused")
	rs3 := w.GetReplicaSetByRevision("3").Name
	w.PromoteRollout().
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectActiveRevision("3")
	oldDeadline, seen, _ := waitForScaleDownDeadline(t, w, rs2)
	require.True(t, seen.Before(oldDeadline.Add(-3*time.Second)), "the test is too late to go back inside the delay of the ReplicaSet")

	// No promotion: with autoPromotionEnabled: false the Rollout would wait
	// for one if the controller paused it. The undo names no revision, as
	// `kubectl argo rollouts undo` without --to-revision: of the three
	// revisions there are, that is the second, the one before the newest.
	w.UndoRollout(0).WaitForRolloutStatus("Healthy")
	ro := w.GetRollout()
	back := w.GetReplicaSetByName(rs2)
	assert.Equal(t, back.Labels[hashKey], ro.Status.BlueGreen.ActiveSelector, "the active Service is not on the ReplicaSet the Rollout went back to")
	assert.Equal(t, back.Labels[hashKey], ro.Status.StableRS)
	assert.Empty(t, ro.Status.PauseConditions)
	assert.Equal(t, "4", back.Annotations[annotations.RevisionAnnotation], "going back to a ReplicaSet makes it the newest revision")
	assert.NotContains(t, back.Annotations, scaleDownDeadlineKey, "the ReplicaSet the Rollout went back to still has a deadline")

	// The ReplicaSet the Rollout came from is the old one now.
	deadline3, _, _ := waitForScaleDownDeadline(t, w, rs3)

	// Beyond the deadline it had, the ReplicaSet the Rollout went back to is
	// as it was.
	beyond := time.Until(oldDeadline) + 2*time.Second
	if beyond < 2*time.Second {
		beyond = 2 * time.Second
	}
	w.WaitForUnchanged("the ReplicaSet the Rollout went back to", beyond, func(w *fixtures.When) string {
		rs := w.GetReplicaSetByName(rs2)
		return fmt.Sprint(*rs.Spec.Replicas, w.LivePodsOfReplicaSet(rs2), rs.Annotations[scaleDownDeadlineKey])
	})
	assert.True(t, time.Now().After(oldDeadline), "the deadline the ReplicaSet had has not passed yet")
	back = w.GetReplicaSetByName(rs2)
	assert.EqualValues(t, 1, *back.Spec.Replicas, "the ReplicaSet the Rollout went back to was scaled down at the deadline it had")
	assert.Equal(t, 1, w.LivePodsOfReplicaSet(rs2))
	assert.NotContains(t, back.Annotations, scaleDownDeadlineKey)

	gone = waitForNoPods(w, rs3)
	assert.False(t, gone.Before(deadline3), "the ReplicaSet the Rollout came from lost its pod at %v, before its deadline %v", gone, deadline3)
	w.Then().ExpectRolloutStatus("Healthy")
}

// TestBlueGreenOldReplicaSetWithAnUnreadableDeadline: the old ReplicaSet of
// a blue-green Rollout waits out a delay of ten minutes when its deadline is
// changed into something that is not a time. The controller does not keep
// such a ReplicaSet: it is scaled down at once.
func TestBlueGreenOldReplicaSetWithAnUnreadableDeadline(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "bg-unreadable-deadline"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, false, "scaleDownDelaySeconds: 600")).
		When()
	rs1 := w.GetReplicaSetByRevision("1").Name

	w.UpdateSpec().WaitForRolloutStatus("Healthy")
	_, _, pods := waitForScaleDownDeadline(t, w, rs1)
	require.Equal(t, 1, pods, "the old ReplicaSet has no pod to lose")

	w.UpdateResource(appsv1.SchemeGroupVersion.WithResource("replicasets"), rs1, func(rs *unstructured.Unstructured) error {
		written := rs.GetAnnotations()
		written[scaleDownDeadlineKey] = "Abcd123"
		rs.SetAnnotations(written)
		return nil
	})
	// The wait gives up long before the ten minutes are over.
	waitForNoPods(w, rs1)
	old := w.GetReplicaSetByName(rs1)
	assert.EqualValues(t, 0, *old.Spec.Replicas)
	assert.NotContains(t, old.Annotations, scaleDownDeadlineKey)
	w.Then().ExpectRolloutStatus("Healthy").ExpectActiveRevision("2")
}

// TestBlueGreenScaledWhileItWaitsForPromotion: a blue-green Rollout waits
// for a person to promote it when its replicas go from one to two. Both
// ReplicaSets get two pods, the one behind the active Service and the one
// behind the preview Service. The status keeps to the active one in what an
// autoscaler reads, and the Rollout goes on waiting: scaling it promotes
// nothing.
func TestBlueGreenScaledWhileItWaitsForPromotion(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "bg-scaled-paused"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, true, "autoPromotionEnabled: false")).
		When()
	active := w.GetReplicaSetByRevision("1")

	w.UpdateSpec().WaitForRolloutStatus("Paused")
	preview := w.GetReplicaSetByRevision("2").Name
	w.ScaleRollout(2).
		WaitFor("both ReplicaSets to have two pods, and the status to follow", func(w *fixtures.When) bool {
			ro := w.GetRollout()
			return scaledTo(w.GetReplicaSetByName(active.Name), 2) && scaledTo(w.GetReplicaSetByName(preview), 2) &&
				ro.Status.HPAReplicas == 2 && ro.Status.AvailableReplicas == 2 && ro.Status.Phase == rov1.RolloutPhasePaused
		})

	// Scaling is a pass that sizes the two ReplicaSets and writes the
	// status. A pass that does the first and then ends in an error leaves
	// the same state behind one retry later; only the controller's log
	// tells the two apart. A pass that was refused as a conflict is not
	// counted: the update to the second version above can have one, when
	// two passes follow each other faster than the cache. With the
	// controller outside the test binary there is no log, and this checks
	// nothing.
	s.ExpectNoControllerSyncErrorsButConflicts()

	ro := w.GetRollout()
	// The selector of the scale subresource is that of the active ReplicaSet.
	assert.Contains(t, ro.Status.Selector, active.Labels[hashKey])
	assert.NotNil(t, pauseConditionOf(ro, rov1.PauseReasonBlueGreenPause), "the Rollout lost its pause when it was scaled")
	assert.Equal(t, active.Labels[hashKey], ro.Status.StableRS)
	w.Then().
		ExpectActiveRevision("1").
		ExpectPreviewRevision("2")

	w.PromoteRollout().
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectActiveRevision("2").
		ExpectRevisionPodCount("2", 2)
}

// TestBlueGreenPreviewReplicaCountScaledWhileItWaits: a blue-green Rollout
// of two replicas with previewReplicaCount: 1 waits for its promotion with
// one preview pod when its replicas go to four. The ReplicaSet behind the
// active Service gets four pods; the preview ReplicaSet stays at one, and
// knows that the Rollout is to have four. After the promotion it gets four.
func TestBlueGreenPreviewReplicaCountScaledWhileItWaits(t *testing.T) {
	s := newRolloutScenarioTest(t)
	const name = "bg-scaled-preview-count"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 2, true, "autoPromotionEnabled: false\npreviewReplicaCount: 1")).
		When()
	active := w.GetReplicaSetByRevision("1").Name

	w.UpdateSpec().WaitForRolloutStatus("Paused")
	preview := w.GetReplicaSetByRevision("2").Name
	w.Then().
		ExpectRevisionPodCount("1", 2).
		ExpectRevisionPodCount("2", 1)

	w.ScaleRollout(4).
		WaitFor("the active ReplicaSet to have four pods, and the preview ReplicaSet to know of four", func(w *fixtures.When) bool {
			return scaledTo(w.GetReplicaSetByName(active), 4) &&
				w.GetReplicaSetByName(preview).Annotations[annotations.DesiredReplicasAnnotation] == "4"
		}).
		WaitForUnchanged("the preview ReplicaSet", 3*time.Second, func(w *fixtures.When) string {
			rs := w.GetReplicaSetByName(preview)
			return fmt.Sprint(*rs.Spec.Replicas, rs.Status.Replicas)
		})
	assert.EqualValues(t, 1, *w.GetReplicaSetByName(preview).Spec.Replicas, "the preview ReplicaSet was scaled with the Rollout")
	assert.Equal(t, 1, w.LivePodsOfReplicaSet(preview))
	w.Then().
		ExpectRolloutStatus("Paused").
		ExpectActiveRevision("1").
		ExpectPreviewRevision("2")

	w.PromoteRollout().
		WaitForRolloutStatus("Healthy").
		Then().
		ExpectActiveRevision("2").
		ExpectRevisionPodCount("2", 4)
}

// TestBlueGreenScaledDuringPostPromotionAnalysis: the active Service of a
// blue-green Rollout is on the new ReplicaSet already, and the old one is
// still the stable one because the analysis after the promotion runs, when
// the replicas go from one to two. Both ReplicaSets get two pods: the old one
// is what the Rollout goes back to if the analysis fails.
func TestBlueGreenScaledDuringPostPromotionAnalysis(t *testing.T) {
	s := newRolloutScenarioTest(t)
	s.ApplyManifests("@functional/analysistemplate-sleep-job.yaml")
	const name = "bg-scaled-analysis"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, false, `
postPromotionAnalysis:
  templates:
  - templateName: sleep-job
  args:
  - name: duration
    value: "30"`)).
		When()
	stable := w.GetReplicaSetByRevision("1")
	stableHash := stable.Labels[hashKey]

	w.UpdateSpec().
		WaitFor("the active Service to be on the new ReplicaSet and the analysis to have begun", func(w *fixtures.When) bool {
			ro := w.GetRollout()
			return ro.Status.CurrentPodHash != stableHash && ro.Status.BlueGreen.ActiveSelector == ro.Status.CurrentPodHash &&
				ro.Status.BlueGreen.PostPromotionAnalysisRunStatus != nil
		})
	fresh := w.GetReplicaSetByRevision("2").Name

	// The analysis sleeps for half a minute. If it is over before both
	// ReplicaSets have their pods, the state this test is about is gone.
	analysisOver := false
	w.ScaleRollout(2).
		WaitFor("both ReplicaSets to have two pods while the analysis runs", func(w *fixtures.When) bool {
			if w.GetRollout().Status.StableRS != stableHash {
				analysisOver = true
				return true
			}
			return scaledTo(w.GetReplicaSetByName(stable.Name), 2) && scaledTo(w.GetReplicaSetByName(fresh), 2)
		})
	require.False(t, analysisOver, "the analysis was over before both ReplicaSets had two pods: the test has shown nothing")
	ro := w.GetRollout()
	assert.Equal(t, stableHash, ro.Status.StableRS)
	assert.Equal(t, ro.Status.CurrentPodHash, ro.Status.BlueGreen.ActiveSelector)

	w.WaitForRolloutStatus("Healthy").
		Then().
		ExpectStableRevision("2").
		ExpectActiveRevision("2").
		ExpectRevisionPodCount("2", 2)
}

// TestPingPongServicesFollowTheVersions: a canary with a ping and a pong
// Service. The one that does not have the stable version is given the new
// version at an update, and keeps it at the promotion, with which it becomes
// the one that has the stable version. The other is left where it is, and
// is the one that gets the version after that.
func TestPingPongServicesFollowTheVersions(t *testing.T) {
	s := newRolloutScenarioTest(t)
	selected := func(w *fixtures.When, service string) string {
		return w.GetServiceByName(service).Spec.Selector[hashKey]
	}
	w := s.Given().
		RolloutTemplate("@functional/alb-pingpong-rollout.yaml", map[string]string{
			"pause: {duration: 5s}": "pause: {}",
		}).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	ro := w.GetRollout()
	first := ro.Status.StableRS
	assert.Equal(t, rov1.PPPing, ro.Status.Canary.StablePingPong)
	assert.Equal(t, first, selected(w, "ping-service"))

	// The second version goes to the pong Service.
	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the pong Service to select the second version", func(w *fixtures.When) bool {
			hash := w.GetRollout().Status.CurrentPodHash
			return hash != first && selected(w, "pong-service") == hash
		})
	second := w.GetRollout().Status.CurrentPodHash
	assert.Equal(t, first, selected(w, "ping-service"), "the Service of the stable version was moved by the update")
	assert.Equal(t, rov1.PPPing, w.GetRollout().Status.Canary.StablePingPong)

	w.PromoteRollout().
		WaitFor("the second version to be the stable one, with the pong Service", func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.StableRS == second && status.Canary.StablePingPong == rov1.PPPong && status.Phase == rov1.RolloutPhaseHealthy
		})
	assert.Equal(t, second, selected(w, "pong-service"))
	assert.Equal(t, first, selected(w, "ping-service"), "the ping Service was moved by the promotion")

	// The third version goes to the ping Service.
	w.UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitFor("the ping Service to select the third version", func(w *fixtures.When) bool {
			hash := w.GetRollout().Status.CurrentPodHash
			return hash != second && selected(w, "ping-service") == hash
		})
	assert.Equal(t, second, selected(w, "pong-service"), "the Service of the stable version was moved by the update")
	assert.Equal(t, rov1.PPPong, w.GetRollout().Status.Canary.StablePingPong)
}

// TestBlueGreenNextVersionWaitsForItsOwnPromotion: a blue-green Rollout with
// previewReplicaCount and without auto-promotion gets a third version while
// its second one is promoted and not the stable one yet, here because the
// analysis after the promotion runs. The third version is a new update: it
// gets previewReplicaCount pods and waits for someone to promote it, and the
// active Service stays where it is.
func TestBlueGreenNextVersionWaitsForItsOwnPromotion(t *testing.T) {
	// It fails today: the status field that says "the preview was promoted
	// and may be scaled up", scaleUpPreviewCheckPoint, is not reset with the
	// pod template, and with it set the controller takes the pause before
	// promotion for over. In fork run 46314531540 the third version had the
	// active Service three quarters of a second after it was applied.
	fixtures.KnownFailure(t, "a version applied to a blue-green Rollout with previewReplicaCount before the one before it is stable is promoted without anyone asking (test/migration-reports/fix-plans/bluegreen-next-version-promoted-without-asking.md)")
	s := newRolloutScenarioTest(t)
	s.ApplyManifests("@functional/analysistemplate-sleep-job.yaml")
	const name = "bg-next-version"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 2, true, `
autoPromotionEnabled: false
previewReplicaCount: 1
postPromotionAnalysis:
  templates:
  - templateName: sleep-job
  args:
  - name: duration
    value: "45"`)).
		When()
	first := w.GetRollout().Status.StableRS

	w.UpdateSpec().WaitForRolloutStatus("Paused")
	w.PromoteRollout().
		WaitFor("the active Service to be on the second version and the analysis after the promotion to have begun", func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.CurrentPodHash != first && status.BlueGreen.ActiveSelector == status.CurrentPodHash &&
				status.BlueGreen.PostPromotionAnalysisRunStatus != nil
		})
	ro := w.GetRollout()
	second := ro.Status.CurrentPodHash
	require.Equal(t, first, ro.Status.StableRS, "the second version is the stable one already: the test has shown nothing")
	require.True(t, ro.Status.BlueGreen.ScaleUpPreviewCheckPoint, "the status does not say that the preview of the second version was promoted")

	w.UpdateSpec().
		WaitFor("the third version to have a ReplicaSet with a pod available", func(w *fixtures.When) bool {
			hash := w.GetRollout().Status.CurrentPodHash
			if hash == second {
				return false
			}
			rs := w.FindReplicaSetByName(name + "-" + hash)
			return rs != nil && rs.Status.AvailableReplicas >= 1
		})
	third := w.GetRollout().Status.CurrentPodHash
	state := func(w *fixtures.When) string {
		ro := w.GetRollout()
		rs := w.GetReplicaSetByName(name + "-" + third)
		return fmt.Sprint(ro.Status.BlueGreen.ActiveSelector, " ", *rs.Spec.Replicas, " ", pauseConditionOf(ro, rov1.PauseReasonBlueGreenPause) != nil)
	}
	w.WaitForUnchanged("the active Service, the size of the third ReplicaSet and the pause", 5*time.Second, state)

	ro = w.GetRollout()
	assert.Equal(t, second, ro.Status.BlueGreen.ActiveSelector, "the active Service was moved without a promotion")
	assert.NotEqual(t, third, ro.Status.StableRS, "the third version was made the stable one without a promotion")
	assert.EqualValues(t, 1, *w.GetReplicaSetByName(name + "-" + third).Spec.Replicas, "the third version has more than previewReplicaCount pods before it is promoted")
	assert.NotNil(t, pauseConditionOf(ro, rov1.PauseReasonBlueGreenPause), "the Rollout does not wait for a promotion of the third version")
}

// TestScalingAPromotedBlueGreenRolloutHasNoFailedSync: a blue-green Rollout
// that is fully promoted is scaled from one replica to two. It gets its two
// pods, and no sync of the controller fails on the way.
//
// It fails today, going by the code: for a promoted Rollout the stable
// ReplicaSet and the new one are the same object, the controller updates it
// once as the one and once as the other in the same reconcile, and the
// second update is made with what the object was before the first. The API
// server refuses it, the sync ends in an error, and the next one finds the
// ReplicaSet scaled.
func TestScalingAPromotedBlueGreenRolloutHasNoFailedSync(t *testing.T) {
	fixtures.KnownFailure(t, "scaling a promoted blue-green Rollout makes one sync fail on the controller's own write (test/migration-reports/fix-plans/bluegreen-scale-conflicts-with-own-write.md)")
	// Without the controller's log there is nothing to look at.
	fixtures.RequireInProcessController(t)
	s := newRolloutScenarioTest(t)
	const name = "bg-scaled-promoted"
	w := s.Given().
		HealthyRollout(blueGreenScenario(name, 1, false, "")).
		When()
	rs := w.GetReplicaSetByRevision("1").Name
	require.NotEmpty(t, s.ControllerLog(), "nothing of the controller's log was recorded")

	w.ScaleRollout(2).
		WaitForRolloutStatus("Healthy").
		WaitFor("the ReplicaSet to have two pods", func(w *fixtures.When) bool {
			return scaledTo(w.GetReplicaSetByName(rs), 2) && w.GetRollout().Status.AvailableReplicas == 2
		})
	s.ExpectNoControllerSyncErrors()
}
