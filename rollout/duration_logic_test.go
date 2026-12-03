package rollout

// Tests of the bookkeeping of how long a rollout takes
// (status.duration), called directly with plain values. None of them needs
// a clientset, a controller or a cluster. The same bookkeeping is followed
// on a cluster in test/e2e/duration_test.go, which cannot see whether the
// duration metric is to be emitted.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// TestStatusDuration: what status.duration becomes in one reconcile, and
// whether a duration metric is to be emitted for a rollout that has ended.
//
// Every row starts from a canary of 10 replicas in the middle of an update
// to revision 2, at a setWeight step, with 9 stable pods and 1 new one. Its
// update began 10 seconds ago.
func TestStatusDuration(t *testing.T) {
	now := freezeTime(t)
	started := metav1.NewTime(now.Add(-10 * time.Second))
	ago := func(d time.Duration) *metav1.Time {
		at := metav1.NewTime(now.Add(-d))
		return &at
	}
	status := func(s v1alpha1.CompletionStatus) *v1alpha1.CompletionStatus { return &s }
	inProgress := func() *v1alpha1.RolloutDurationStatus {
		return &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started}
	}
	ended := func(as v1alpha1.CompletionStatus) *v1alpha1.RolloutDurationStatus {
		return &v1alpha1.RolloutDurationStatus{RolloutStartedAt: ago(time.Hour), FinishedAt: ago(time.Minute), CompletionStatus: status(as)}
	}
	startedNow := &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &now}
	promoteNew := func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
		newStatus.StableRS = newStatus.CurrentPodHash
		c.newRS.Spec.Replicas = ptr.To[int32](10)
		c.newRS.Status.Replicas, c.newRS.Status.AvailableReplicas = 10, 10
	}
	indefinitePause := v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}}
	timedPause := func() v1alpha1.CanaryStep {
		d := intstr.FromInt32(30)
		return v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{Duration: &d}}
	}

	tests := []struct {
		name string
		// step is the step the canary is at; a setWeight when not given.
		step *v1alpha1.CanaryStep
		// change changes the context of the reconcile and the status the
		// reconcile has computed so far.
		change func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus)
		want   *v1alpha1.RolloutDurationStatus
		// metric is the duration that is to be emitted as a metric, nil for
		// none.
		metric *v1alpha1.RolloutDurationStatus
	}{
		{name: "in the middle of the update", want: inProgress()},
		{
			name:   "the new ReplicaSet is stable and has all its pods",
			change: promoteNew,
			want:   &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusPromoted)},
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusPromoted)},
		},
		{
			name: "the new ReplicaSet is stable and does not have all its pods yet",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				newStatus.StableRS = newStatus.CurrentPodHash
			},
			want: inProgress(),
		},
		{
			name: "the new ReplicaSet has all its pods and is not stable yet",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.newRS.Status.AvailableReplicas = 10
			},
			want: inProgress(),
		},
		{
			name:   "aborted",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) { c.rollout.Status.Abort = true },
			want:   &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusAborted)},
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusAborted)},
		},
		{
			name:   "aborted in this pass",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) { c.pauseContext.AddAbort("why") },
			want:   &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusAborted)},
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusAborted)},
		},
		{
			// The update that was under way ends as superseded, which is
			// what the metric is for, and a new one begins.
			name: "the pod template was changed again",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.CurrentPodHash = "the-hash-before"
			},
			want:   startedNow,
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusSuperseded)},
		},
		{
			name: "the steps were changed",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.CurrentStepHash = "the-hash-before"
			},
			want:   startedNow,
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusSuperseded)},
		},
		{
			// The pod template is that of the stable ReplicaSet again. The
			// update goes on under its start, marked as what it has become.
			name: "the pod template was set back to the stable one",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.newRS = c.stableRS
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, CompletionStatus: status(v1alpha1.CompletionStatusFastRolledBack)},
		},
		{
			name: "the pod template was set back to the stable one, which has all its pods",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.newRS = c.stableRS
				newStatus.CurrentPodHash = newStatus.StableRS
				c.stableRS.Spec.Replicas = ptr.To[int32](10)
				c.stableRS.Status.Replicas, c.stableRS.Status.AvailableReplicas = 10, 10
			},
			want:   &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusFastRolledBack)},
			metric: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusFastRolledBack)},
		},
		{
			name: "the pod template was set back to that of an older ReplicaSet",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.CurrentPodHash = "the-hash-before"
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, CompletionStatus: status(v1alpha1.CompletionStatusRolledBack)},
		},
		{
			name: "the pod template was set back to that of an older ReplicaSet, within the rollback window",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.CurrentPodHash = "the-hash-before"
				c.rollout.Spec.RollbackWindow = &v1alpha1.RollbackWindowSpec{Revisions: 1}
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, CompletionStatus: status(v1alpha1.CompletionStatusFastRolledBack)},
		},

		{
			name: "a rollout that has ended, and nothing new",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusPromoted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusPromoted)
				promoteNew(c, newStatus)
			},
			want: ended(v1alpha1.CompletionStatusPromoted),
		},
		{
			name: "a rollout that has ended, and a new pod template",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusPromoted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusPromoted)
				c.rollout.Status.CurrentPodHash = "the-hash-before"
			},
			want: startedNow,
		},
		{
			// A change of strategy changes the hash of the steps and rolls
			// nothing out.
			name: "a rollout that has ended, and changed steps with nothing to roll out",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusPromoted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusPromoted)
				c.rollout.Status.CurrentStepHash = "the-hash-before"
				promoteNew(c, newStatus)
			},
			want: ended(v1alpha1.CompletionStatusPromoted),
		},
		{
			name: "a rollout that was aborted, and still is",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Abort = true
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusAborted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusAborted)
				aborted := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, "False", conditions.RolloutAbortedReason, "aborted")
				conditions.SetRolloutCondition(&c.rollout.Status, *aborted)
			},
			want: ended(v1alpha1.CompletionStatusAborted),
		},
		{
			// An abort of a Rollout that is fully promoted is taken back
			// by the controller; nothing was, and nothing is, rolling out.
			name: "a rollout that has ended, with an abort that was taken back",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusPromoted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusPromoted)
				aborted := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, "False", conditions.RolloutAbortedReason, "aborted")
				conditions.SetRolloutCondition(&c.rollout.Status, *aborted)
				promoteNew(c, newStatus)
			},
			want: ended(v1alpha1.CompletionStatusPromoted),
		},
		{
			// A retry takes status.abort away; the Progressing condition
			// still says that the Rollout was aborted.
			name: "a rollout that was aborted, and is retried",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = ended(v1alpha1.CompletionStatusAborted)
				newStatus.Duration = ended(v1alpha1.CompletionStatusAborted)
				aborted := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, "False", conditions.RolloutAbortedReason, "aborted")
				conditions.SetRolloutCondition(&c.rollout.Status, *aborted)
			},
			want: startedNow,
		},
		{
			name: "a new Rollout",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.CurrentPodHash = ""
				c.rollout.Status.Duration = nil
				newStatus.Duration = nil
			},
			want: startedNow,
		},
		{
			// What a Rollout looks like whose status was written before
			// there was a duration in it.
			name: "no duration in the status, and nothing new",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = nil
				newStatus.Duration = nil
			},
			want: nil,
		},
		{
			name: "no duration in the status, and changed steps with nothing to roll out",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration = nil
				newStatus.Duration = nil
				c.rollout.Status.CurrentStepHash = "the-hash-before"
				promoteNew(c, newStatus)
			},
			want: nil,
		},
		{
			name: "an invalid spec",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				invalid := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, "True", conditions.InvalidSpecReason, "invalid")
				conditions.SetRolloutCondition(newStatus, *invalid)
				c.rollout.Status.Abort = true
			},
			want: inProgress(),
		},

		// A pause that someone has to end is counted apart.
		{
			name: "paused at a pause step with no end", step: &indefinitePause,
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				newStatus.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Time)
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, ManualPauseStartedAt: &now},
		},
		{
			name: "paused at a pause step that ends by itself", step: ptr.To(timedPause()),
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				newStatus.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Time)
			},
			want: inProgress(),
		},
		{
			name: "paused for an inconclusive analysis",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				newStatus.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, ManualPauseStartedAt: &now},
		},
		{
			name:   "spec.paused",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) { c.rollout.Spec.Paused = true },
			want:   &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, ManualPauseStartedAt: &now},
		},
		{
			name: "still paused", step: &indefinitePause,
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration.ManualPauseStartedAt = ago(5 * time.Second)
				newStatus.Duration = c.rollout.Status.Duration.DeepCopy()
				newStatus.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-5*time.Second))
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, ManualPauseStartedAt: ago(5 * time.Second)},
		},
		{
			name: "a pause of 5 seconds has ended", step: &indefinitePause,
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration.ManualPauseStartedAt = ago(5 * time.Second)
				newStatus.Duration = c.rollout.Status.Duration.DeepCopy()
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, TotalManualPauseDurationSeconds: ptr.To[int64](5)},
		},
		{
			name: "a second pause, of 7 seconds, has ended", step: &indefinitePause,
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration.ManualPauseStartedAt = ago(7 * time.Second)
				c.rollout.Status.Duration.TotalManualPauseDurationSeconds = ptr.To[int64](5)
				newStatus.Duration = c.rollout.Status.Duration.DeepCopy()
			},
			want: &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &started, TotalManualPauseDurationSeconds: ptr.To[int64](12)},
		},
		{
			// A full promotion out of a pause.
			name: "the rollout ends while it is paused",
			change: func(c *rolloutContext, newStatus *v1alpha1.RolloutStatus) {
				c.rollout.Status.Duration.ManualPauseStartedAt = ago(5 * time.Second)
				newStatus.Duration = c.rollout.Status.Duration.DeepCopy()
				promoteNew(c, newStatus)
			},
			want: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusPromoted),
				TotalManualPauseDurationSeconds: ptr.To[int64](5),
			},
			metric: &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &started, FinishedAt: &now, CompletionStatus: status(v1alpha1.CompletionStatusPromoted),
				TotalManualPauseDurationSeconds: ptr.To[int64](5),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			step := v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)}
			if test.step != nil {
				step = *test.step
			}
			ro, newRS, stableRS := canaryAtStep(step)
			ro.Status.Duration = inProgress()
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			newStatus := ro.Status.DeepCopy()
			if test.change != nil {
				test.change(c, newStatus)
			}
			got := c.calculateStatusDuration(newStatus)
			assert.Equal(t, test.want, got)
			assert.Equal(t, test.metric, c.pendingDurationMetric)
		})
	}
}

// TestStatusDurationBlueGreen: the two things the bookkeeping does
// differently for a blue-green Rollout. A change of the steps means nothing
// to it, and its pause before promotion counts as one that someone has to
// end only when auto-promotion is off.
func TestStatusDurationBlueGreen(t *testing.T) {
	now := freezeTime(t)
	paused := func(c *rolloutContext) *v1alpha1.RolloutStatus {
		newStatus := c.rollout.Status.DeepCopy()
		newStatus.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Time)
		return newStatus
	}

	c, _, _ := blueGreenBeforePromotion()
	started := c.rollout.Status.Duration.RolloutStartedAt
	got := c.calculateStatusDuration(paused(c))
	assert.Equal(t, &v1alpha1.RolloutDurationStatus{RolloutStartedAt: started, ManualPauseStartedAt: &now}, got)

	c, _, _ = blueGreenBeforePromotion()
	c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
	c.rollout.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 30
	got = c.calculateStatusDuration(paused(c))
	assert.Equal(t, &v1alpha1.RolloutDurationStatus{RolloutStartedAt: started}, got)

	c, _, _ = blueGreenBeforePromotion()
	c.rollout.Status.CurrentStepHash = "the-hash-before"
	got = c.calculateStatusDuration(c.rollout.Status.DeepCopy())
	assert.Equal(t, &v1alpha1.RolloutDurationStatus{RolloutStartedAt: started}, got)
	assert.Nil(t, c.pendingDurationMetric)

	c, _, _ = blueGreenBeforePromotion()
	c.rollout.Status.CurrentPodHash = "the-hash-before"
	got = c.calculateStatusDuration(c.rollout.Status.DeepCopy())
	assert.Equal(t, &v1alpha1.RolloutDurationStatus{RolloutStartedAt: &now}, got)
	if assert.NotNil(t, c.pendingDurationMetric) {
		assert.Equal(t, v1alpha1.CompletionStatusSuperseded, *c.pendingDurationMetric.CompletionStatus)
	}
}
