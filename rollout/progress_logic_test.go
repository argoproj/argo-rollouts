package rollout

// Tests of when a Rollout that makes no progress is looked at again, by
// calling the function that decides with plain values. None of them needs a
// clientset, a controller or a cluster.

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// TestStuckRolloutIsLookedAtAgain: a Rollout whose Progressing condition has not
// changed is looked at again when its progress deadline is up, so that it
// can be marked as timed out; nothing else would make the controller look.
// The function returns how long that is from now, 0 for "at once" and -1
// for "not at all".
//
// A row starts from a canary in the middle of an update, at a setWeight
// step, with the default deadline of ten minutes.
func TestStuckRolloutIsLookedAtAgain(t *testing.T) {
	now := freezeTime(t)
	// This function reads a clock of its own.
	nowFn = func() time.Time { return now.Time }
	t.Cleanup(func() { nowFn = func() time.Time { return time.Now() } })

	const never = time.Duration(-1)
	progressingSince := func(ro *v1alpha1.Rollout, ago time.Duration, reason string) {
		conditions.RemoveRolloutCondition(&ro.Status, v1alpha1.RolloutProgressing)
		cond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, reason, "")
		cond.LastUpdateTime = metav1.NewTime(now.Add(-ago))
		// The deadline counts from the last update of the condition, not
		// from the last change of its status.
		cond.LastTransitionTime = metav1.NewTime(now.Add(-ago - time.Hour))
		ro.Status.Conditions = append(ro.Status.Conditions, *cond)
	}
	tests := []struct {
		name string
		// ago is how long ago the Progressing condition was last updated.
		ago    time.Duration
		step   *v1alpha1.CanaryStep
		change func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus)
		want   time.Duration
		// again is the request to be reconciled again; the delay has a
		// second added, against the skew of the queue.
		again []enqueued
	}{
		{name: "updated 3 minutes ago", ago: 3 * time.Minute, want: 7 * time.Minute, again: []enqueued{{rollout: "foo", after: 7*time.Minute + time.Second}}},
		{name: "updated now", ago: 0, want: 10 * time.Minute, again: []enqueued{{rollout: "foo", after: 10*time.Minute + time.Second}}},
		{
			name: "updated 9 minutes and 59 seconds ago", ago: 9*time.Minute + 59*time.Second, want: time.Second,
			again: []enqueued{{rollout: "foo", after: 2 * time.Second}},
		},
		{
			name: "updated half a second short of ten minutes ago", ago: 10*time.Minute - 500*time.Millisecond, want: 0,
			again: []enqueued{{rollout: "foo", atOnce: true}},
		},
		{name: "updated 20 minutes ago", ago: 20 * time.Minute, want: 0, again: []enqueued{{rollout: "foo", atOnce: true}}},
		{
			name: "a deadline of 30 seconds, updated 10 seconds ago", ago: 10 * time.Second,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				ro.Spec.ProgressDeadlineSeconds = ptr.To[int32](30)
			},
			want: 20 * time.Second, again: []enqueued{{rollout: "foo", after: 21 * time.Second}},
		},

		{
			name: "no Progressing condition", ago: 3 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				conditions.RemoveRolloutCondition(&ro.Status, v1alpha1.RolloutProgressing)
			},
			want: never,
		},
		{
			name: "timed out already", ago: 20 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				progressingSince(ro, 20*time.Minute, conditions.TimedOutReason)
			},
			want: never,
		},
		{
			name: "paused by the controller", ago: 3 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)
			},
			want: never,
		},
		{
			name: "spec.paused", ago: 3 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) { ro.Spec.Paused = true },
			want:   never,
		},
		{
			name: "aborted", ago: 3 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) { ro.Status.Abort = true },
			want:   never,
		},
		{
			// A step that may take any time: a pause, an analysis, an
			// experiment.
			name: "at a pause step", ago: 3 * time.Minute, step: &v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}},
			want: never,
		},
		{
			name: "at an analysis step", ago: 3 * time.Minute, step: &v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{}},
			want: never,
		},
		{
			name: "at an experiment step", ago: 3 * time.Minute, step: &v1alpha1.CanaryStep{Experiment: &v1alpha1.RolloutExperimentStep{}},
			want: never,
		},
		{
			// How a blue-green Rollout that waits for its promotion looks.
			name: "the Paused condition is true", ago: 3 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				conditions.SetRolloutCondition(&ro.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutPaused, corev1.ConditionTrue, conditions.RolloutPausedReason, ""))
			},
			want: never,
		},
		{
			name: "healthy", ago: 20 * time.Minute,
			change: func(ro *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus) {
				newStatus.CurrentStepIndex = ptr.To[int32](2)
				newStatus.StableRS = newStatus.CurrentPodHash
				newStatus.Replicas, newStatus.UpdatedReplicas, newStatus.AvailableReplicas, newStatus.ReadyReplicas = 10, 10, 10, 10
				ro.Status.ObservedGeneration = strconv.Itoa(int(ro.Generation))
			},
			want: never,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			step := v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)}
			if test.step != nil {
				step = *test.step
			}
			ro, newRS, stableRS := canaryAtStep(step)
			progressingSince(ro, test.ago, conditions.ReplicaSetUpdatedReason)
			newStatus := ro.Status.DeepCopy()
			if test.change != nil {
				test.change(ro, newStatus)
			}
			c, requests := canaryLogicContext(ro, newRS, stableRS)
			assert.Equal(t, test.want, c.requeueStuckRollout(*newStatus))
			assert.Equal(t, test.again, *requests)
		})
	}
}
