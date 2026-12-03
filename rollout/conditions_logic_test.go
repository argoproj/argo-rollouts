package rollout

// Tests of which conditions of a Rollout the controller changes when the
// Rollout is paused, resumed or tried again after an abort, by calling the
// function that decides with a Rollout. None of them needs a clientset, a
// controller or a cluster.

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// TestPausedConditions: the conditions that have to change so that they say
// whether the Rollout is paused. A row starts from a canary in the middle
// of an update whose Progressing condition says ReplicaSetUpdated and which
// has no Paused condition.
func TestPausedConditions(t *testing.T) {
	type condition struct {
		Type    v1alpha1.RolloutConditionType
		Status  corev1.ConditionStatus
		Reason  string
		Message string
	}
	progressing := func(reason, message string) condition {
		return condition{v1alpha1.RolloutProgressing, corev1.ConditionUnknown, reason, message}
	}
	pausedIs := func(status corev1.ConditionStatus) condition {
		return condition{v1alpha1.RolloutPaused, status, conditions.RolloutPausedReason, conditions.RolloutPausedMessage}
	}
	nowPaused := []condition{progressing(conditions.RolloutPausedReason, conditions.RolloutPausedMessage), pausedIs(corev1.ConditionTrue)}
	set := func(ro *v1alpha1.Rollout, condType v1alpha1.RolloutConditionType, status corev1.ConditionStatus, reason string) {
		conditions.RemoveRolloutCondition(&ro.Status, condType)
		conditions.SetRolloutCondition(&ro.Status, *conditions.NewRolloutCondition(condType, status, reason, "said before"))
	}
	paused := func(ro *v1alpha1.Rollout) {
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, time.Now())
	}
	saysPaused := func(ro *v1alpha1.Rollout) {
		set(ro, v1alpha1.RolloutProgressing, corev1.ConditionUnknown, conditions.RolloutPausedReason)
		set(ro, v1alpha1.RolloutPaused, corev1.ConditionTrue, conditions.RolloutPausedReason)
	}
	saysAborted := func(ro *v1alpha1.Rollout) {
		set(ro, v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.RolloutAbortedReason)
	}
	tests := []struct {
		name   string
		change func(ro *v1alpha1.Rollout)
		want   []condition
	}{
		{name: "not paused"},
		{name: "paused by the controller", change: paused, want: nowPaused},
		{name: "spec.paused", change: func(ro *v1alpha1.Rollout) { ro.Spec.Paused = true }, want: nowPaused},
		{name: "paused, and the conditions say so", change: func(ro *v1alpha1.Rollout) { paused(ro); saysPaused(ro) }},
		{
			name: "paused, and only the Paused condition says so",
			change: func(ro *v1alpha1.Rollout) {
				paused(ro)
				set(ro, v1alpha1.RolloutPaused, corev1.ConditionTrue, conditions.RolloutPausedReason)
			},
			want: nowPaused[:1],
		},
		{
			name: "resumed", change: saysPaused,
			want: []condition{progressing(conditions.RolloutResumedReason, conditions.RolloutResumedMessage), pausedIs(corev1.ConditionFalse)},
		},
		{
			name: "not paused, and the Paused condition says so",
			change: func(ro *v1alpha1.Rollout) {
				set(ro, v1alpha1.RolloutPaused, corev1.ConditionFalse, conditions.RolloutPausedReason)
			},
		},
		{
			// The Progressing condition of a Rollout that is fully promoted
			// is left as it is: it says that the Rollout has completed.
			name: "paused while fully promoted",
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Paused = true
				ro.Status.StableRS = ro.Status.CurrentPodHash
			},
			want: nowPaused[1:],
		},
		{
			name: "resumed while fully promoted",
			change: func(ro *v1alpha1.Rollout) {
				saysPaused(ro)
				ro.Status.StableRS = ro.Status.CurrentPodHash
			},
			want: []condition{pausedIs(corev1.ConditionFalse)},
		},
		{
			name: "aborted",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.Abort = true
				saysAborted(ro)
			},
		},
		{
			// Nothing about the pause is said while the Progressing
			// condition says that the Rollout was aborted.
			name: "aborted and paused",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.Abort = true
				saysAborted(ro)
				paused(ro)
			},
		},
		{
			// A retry takes status.abort away.
			name: "tried again after an abort", change: saysAborted,
			want: []condition{progressing(conditions.RolloutRetryReason, conditions.RolloutRetryMessage)},
		},
		{
			name:   "tried again after an abort, and paused",
			change: func(ro *v1alpha1.Rollout) { saysAborted(ro); paused(ro) },
			want:   []condition{progressing(conditions.RolloutRetryReason, conditions.RolloutRetryMessage)},
		},
		{
			name: "no conditions at all, and paused",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.Conditions = nil
				paused(ro)
			},
			want: nowPaused,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro := analysisLogicRollout()
			if test.change != nil {
				test.change(ro)
			}
			var got []condition
			for _, cond := range pausedConditions(ro) {
				got = append(got, condition{cond.Type, cond.Status, cond.Reason, cond.Message})
			}
			assert.Equal(t, test.want, got)
		})
	}
}

// TestPausedConditionsWaitForTheFullReconcile: while the Rollout has a
// generation that the status has not observed, the conditions about the
// pause are left to the reconcile of the whole status. The context here
// has no client: writing them would be a panic.
func TestPausedConditionsWaitForTheFullReconcile(t *testing.T) {
	ro := analysisLogicRollout()
	ro.Spec.Paused = true
	ro.Status.ObservedGeneration = strconv.Itoa(int(ro.Generation) - 1)
	c := analysisLogicContext(t, ro)
	assert.NotPanics(t, func() { assert.NoError(t, c.checkPausedConditions()) })

	// The same when the conditions say what there is to say.
	ro = analysisLogicRollout()
	ro.Status.ObservedGeneration = strconv.Itoa(int(ro.Generation))
	c = analysisLogicContext(t, ro)
	assert.NotPanics(t, func() { assert.NoError(t, c.checkPausedConditions()) })

	// With the generation observed and a pause to report, it does write.
	ro = analysisLogicRollout()
	ro.Spec.Paused = true
	ro.Status.ObservedGeneration = strconv.Itoa(int(ro.Generation))
	c = analysisLogicContext(t, ro)
	assert.Panics(t, func() { _ = c.checkPausedConditions() })
}
