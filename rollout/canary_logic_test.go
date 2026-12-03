package rollout

// Tests of the decisions the rollout controller makes at a step of a
// canary, called directly with plain values. None of them needs a
// clientset, a controller or a cluster. What the controller does with these
// decisions on a cluster is tested in test/e2e.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// freezeTime makes the clock of the controller stand still for the test and
// returns the time it shows.
func freezeTime(t *testing.T) metav1.Time {
	t.Helper()
	now := metav1.NewTime(time.Date(2026, time.March, 4, 12, 0, 0, 0, time.UTC))
	timeutil.SetNowTimeFunc(func() time.Time { return now.Time })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
	return now
}

// enqueued is one request to reconcile a Rollout again: after a delay, or
// at once.
type enqueued struct {
	rollout string
	after   time.Duration
	atOnce  bool
}

// canaryLogicContext returns a context for the Rollout and its ReplicaSets
// that can note a pause and a request to be reconciled again, and nothing
// else: it has no client. The second result gets the requests.
func canaryLogicContext(ro *v1alpha1.Rollout, newRS, stableRS *appsv1.ReplicaSet, otherRSs ...*appsv1.ReplicaSet) (*rolloutContext, *[]enqueued) {
	logCtx := logutil.WithRollout(ro)
	var requests []enqueued
	c := &rolloutContext{
		reconcilerBase: reconcilerBase{
			resyncPeriod: 30 * time.Minute,
			enqueueRollout: func(obj any) {
				requests = append(requests, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, atOnce: true})
			},
			enqueueRolloutAfter: func(obj any, after time.Duration) {
				requests = append(requests, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, after: after})
			},
		},
		rollout:      ro,
		log:          logCtx,
		newRS:        newRS,
		stableRS:     stableRS,
		otherRSs:     otherRSs,
		pauseContext: &pauseContext{rollout: ro, log: logCtx},
	}
	return c, &requests
}

// canaryAtStep is a canary Rollout of 10 replicas at revision 2 that is at
// the given step, with a stable ReplicaSet of 9 pods and a new one of 1,
// which is what a setWeight of 10 asks for.
func canaryAtStep(step v1alpha1.CanaryStep) (ro *v1alpha1.Rollout, newRS, stableRS *appsv1.ReplicaSet) {
	steps := []v1alpha1.CanaryStep{step, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	ro = bumpVersion(r1)
	stableRS = newReplicaSetWithStatus(r1, 9, 9)
	newRS = newReplicaSetWithStatus(ro, 1, 1)
	ro.Status.StableRS = stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	return ro, newRS, stableRS
}

func pausedSince(reason v1alpha1.PauseReason, start time.Time) []v1alpha1.PauseCondition {
	return []v1alpha1.PauseCondition{{Reason: reason, StartTime: metav1.NewTime(start)}}
}

// TestCanaryPauseStep: what the controller does about a pause step when it
// reconciles a canary: whether the Rollout is at a pause step, whether the
// pause is noted now, and when the Rollout is looked at again for a pause
// that ends by itself.
func TestCanaryPauseStep(t *testing.T) {
	now := freezeTime(t)
	pause := func(seconds int32) v1alpha1.CanaryStep {
		p := &v1alpha1.RolloutPause{}
		if seconds > 0 {
			d := intstr.FromInt32(seconds)
			p.Duration = &d
		}
		return v1alpha1.CanaryStep{Pause: p}
	}
	tests := []struct {
		name    string
		step    v1alpha1.CanaryStep
		change  func(ro *v1alpha1.Rollout)
		atPause bool
		noted   bool
		again   []enqueued
	}{
		{name: "the step is not a pause", step: v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)}},
		{name: "a pause step that is reached", step: pause(0), atPause: true, noted: true},
		{name: "a timed pause step that is reached", step: pause(10), atPause: true, noted: true},
		{
			name: "spec.paused", step: pause(0),
			change: func(ro *v1alpha1.Rollout) { ro.Spec.Paused = true },
		},
		{
			name: "a full promotion", step: pause(0),
			change: func(ro *v1alpha1.Rollout) { ro.Status.PromoteFull = true },
		},
		{
			name: "no steps", step: pause(0),
			change: func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.Steps = nil },
		},
		{
			name: "all steps are done", step: pause(0),
			change: func(ro *v1alpha1.Rollout) { ro.Status.CurrentStepIndex = ptr.To[int32](2) },
		},
		{
			// controllerPause stays set when someone resumes a Rollout that
			// the controller has paused; the pause condition is gone.
			name: "the Rollout was resumed", step: pause(0), atPause: true,
			change: func(ro *v1alpha1.Rollout) { ro.Status.ControllerPause = true },
		},
		{
			name: "paused, with no end", step: pause(0), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-time.Hour))
			},
		},
		{
			name: "paused for 10 seconds, since now", step: pause(10), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Time)
			},
			again: []enqueued{{rollout: "foo", after: 10 * time.Second}},
		},
		{
			name: "paused for 10 seconds, 4 seconds ago", step: pause(10), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-4*time.Second))
			},
			again: []enqueued{{rollout: "foo", after: 6 * time.Second}},
		},
		{
			name: "paused for 10 seconds, 10 seconds ago", step: pause(10), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-10*time.Second))
			},
		},
		{
			// The resync of the informers, every 30 minutes here, comes
			// before the pause is over.
			name: "paused for an hour, since now", step: pause(3600), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Time)
			},
		},
		{
			name: "paused for an hour, 31 minutes ago", step: pause(3600), atPause: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.ControllerPause = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-31*time.Minute))
			},
			again: []enqueued{{rollout: "foo", after: 29 * time.Minute}},
		},
		{
			name: "paused for another reason, at a pause step that is not noted yet", step: pause(0), atPause: true, noted: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(test.step)
			if test.change != nil {
				test.change(ro)
			}
			c, requests := canaryLogicContext(ro, newRS, stableRS)
			assert.Equal(t, test.atPause, c.reconcileCanaryPause())
			if test.noted {
				assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonCanaryPauseStep}, c.pauseContext.addPauseReasons)
			} else {
				assert.Empty(t, c.pauseContext.addPauseReasons)
			}
			assert.Empty(t, c.pauseContext.removePauseReasons)
			assert.False(t, c.pauseContext.clearPauseConditions)
			assert.Equal(t, test.again, *requests)
		})
	}
}

// TestCompletedCurrentCanaryStep: when the step a canary is at counts as
// done, for each kind of step.
func TestCompletedCurrentCanaryStep(t *testing.T) {
	now := freezeTime(t)
	setWeight := v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)}
	timedPause := func() v1alpha1.CanaryStep {
		d := intstr.FromInt32(10)
		return v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{Duration: &d}}
	}
	indefinitePause := v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}}
	experimentStep := v1alpha1.CanaryStep{Experiment: &v1alpha1.RolloutExperimentStep{}}
	analysisStep := v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}}
	experimentIn := func(phase v1alpha1.AnalysisPhase) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentEx = &v1alpha1.Experiment{Status: v1alpha1.ExperimentStatus{Phase: phase}}
		}
	}
	stepRunIn := func(phase v1alpha1.AnalysisPhase) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentArs.CanaryStep = &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: phase}}
		}
	}
	paused := func(ago time.Duration) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.rollout.Status.ControllerPause = true
			c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-ago))
		}
	}
	trafficRouted := func(c *rolloutContext) {
		c.rollout.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
		c.stableRS.Spec.Replicas = ptr.To[int32](10)
		c.stableRS.Status.Replicas, c.stableRS.Status.AvailableReplicas = 10, 10
	}
	tests := []struct {
		name   string
		step   v1alpha1.CanaryStep
		change func(c *rolloutContext)
		want   bool
	}{
		{name: "setWeight, with the pods it asks for", step: setWeight, want: true},
		{
			name: "setWeight, with the canary pod not available", step: setWeight,
			change: func(c *rolloutContext) { c.newRS.Status.AvailableReplicas = 0 },
		},
		{
			// What the code does, and what TestRolloutAbortRetryPromote ran
			// into on a cluster: the pods a ReplicaSet reports count although
			// the report is older than the ReplicaSet's last change. After an
			// abort that is retried at once, the canary ReplicaSet is back at
			// its size while it still reports the pod that the abort is
			// taking away, and the step counts as done.
			name: "setWeight, with a canary ReplicaSet whose status is behind its last change", step: setWeight,
			change: func(c *rolloutContext) {
				c.newRS.Generation = 3
				c.newRS.Status.ObservedGeneration = 1
			},
			want: true,
		},
		{
			name: "setWeight, with the stable ReplicaSet not scaled down yet", step: setWeight,
			change: func(c *rolloutContext) {
				c.stableRS.Spec.Replicas = ptr.To[int32](10)
				c.stableRS.Status.Replicas = 10
				c.stableRS.Status.AvailableReplicas = 10
			},
		},
		{
			name: "setWeight, with pods of an older ReplicaSet still available", step: setWeight,
			change: func(c *rolloutContext) {
				older := c.stableRS.DeepCopy()
				older.Name = "foo-older"
				older.Spec.Replicas = ptr.To[int32](1)
				older.Status.Replicas, older.Status.AvailableReplicas = 1, 1
				c.otherRSs = append(c.otherRSs, older)
			},
		},
		{
			name: "setWeight, with a weight that is not verified yet", step: setWeight,
			change: func(c *rolloutContext) {
				c.newStatus.Canary.Weights = &v1alpha1.TrafficWeights{Verified: ptr.To(false)}
			},
		},
		{
			name: "setWeight, with a verified weight", step: setWeight, want: true,
			change: func(c *rolloutContext) {
				c.newStatus.Canary.Weights = &v1alpha1.TrafficWeights{Verified: ptr.To(true)}
			},
		},
		{
			name: "spec.paused", step: setWeight,
			change: func(c *rolloutContext) { c.rollout.Spec.Paused = true },
		},
		{
			name: "all steps are done", step: setWeight,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](2) },
		},
		{
			name: "no steps", step: setWeight,
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Steps = nil },
		},
		{
			// setCanaryScale is for a canary with traffic routing, whose
			// stable ReplicaSet keeps its size.
			name: "setCanaryScale, with the pods it asks for", want: true,
			step:   v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{Replicas: ptr.To[int32](1)}},
			change: trafficRouted,
		},
		{
			name: "setCanaryScale, with the canary pod not available",
			step: v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{Replicas: ptr.To[int32](1)}},
			change: func(c *rolloutContext) {
				trafficRouted(c)
				c.newRS.Status.AvailableReplicas = 0
			},
		},
		{
			name: "setCanaryScale, without traffic routing, where it asks for nothing",
			step: v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{Replicas: ptr.To[int32](1)}},
		},

		{name: "a pause that is not noted yet", step: indefinitePause},
		{name: "a pause with no end", step: indefinitePause, change: paused(time.Hour)},
		{
			name: "a pause that someone has ended", step: indefinitePause, want: true,
			change: func(c *rolloutContext) { c.rollout.Status.ControllerPause = true },
		},
		{name: "a pause of 10 seconds, 10 seconds on", step: timedPause(), change: paused(10 * time.Second)},
		{name: "a pause of 10 seconds, 11 seconds on", step: timedPause(), change: paused(11 * time.Second), want: true},
		{
			name: "a pause of 10 seconds, 11 seconds on, with spec.paused", step: timedPause(),
			change: func(c *rolloutContext) {
				paused(11 * time.Second)(c)
				c.rollout.Spec.Paused = true
			},
		},

		{name: "an experiment that is not there yet", step: experimentStep},
		{name: "an experiment without a phase", step: experimentStep, change: experimentIn("")},
		{name: "an experiment that is running", step: experimentStep, change: experimentIn(v1alpha1.AnalysisPhaseRunning)},
		{name: "an experiment that is successful", step: experimentStep, change: experimentIn(v1alpha1.AnalysisPhaseSuccessful), want: true},
		{name: "an experiment that has failed", step: experimentStep, change: experimentIn(v1alpha1.AnalysisPhaseFailed)},
		{name: "an experiment that is inconclusive", step: experimentStep, change: experimentIn(v1alpha1.AnalysisPhaseInconclusive)},
		{name: "an experiment that ended in an error", step: experimentStep, change: experimentIn(v1alpha1.AnalysisPhaseError)},

		{name: "an analysis whose run is not there yet", step: analysisStep},
		{name: "an analysis whose run has no phase", step: analysisStep, change: stepRunIn("")},
		{name: "an analysis whose run is running", step: analysisStep, change: stepRunIn(v1alpha1.AnalysisPhaseRunning)},
		{name: "an analysis whose run is successful", step: analysisStep, change: stepRunIn(v1alpha1.AnalysisPhaseSuccessful), want: true},
		{name: "an analysis whose run has failed", step: analysisStep, change: stepRunIn(v1alpha1.AnalysisPhaseFailed)},
		{name: "an analysis whose run is inconclusive", step: analysisStep, change: stepRunIn(v1alpha1.AnalysisPhaseInconclusive)},
		{name: "an analysis whose run ended in an error", step: analysisStep, change: stepRunIn(v1alpha1.AnalysisPhaseError)},
		{
			name: "an analysis step of which only the background run is successful", step: analysisStep,
			change: func(c *rolloutContext) {
				c.currentArs.CanaryBackground = &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: v1alpha1.AnalysisPhaseSuccessful}}
			},
		},

		{name: "setHeaderRoute", step: v1alpha1.CanaryStep{SetHeaderRoute: &v1alpha1.SetHeaderRoute{Name: "route"}}, want: true},
		{name: "setMirrorRoute", step: v1alpha1.CanaryStep{SetMirrorRoute: &v1alpha1.SetMirrorRoute{Name: "route"}}, want: true},
		{name: "a step that is nothing", step: v1alpha1.CanaryStep{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(test.step)
			c, requests := canaryLogicContext(ro, newRS, stableRS)
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.completedCurrentCanaryStep())
			assert.Empty(t, *requests)
			assert.Empty(t, c.pauseContext.addPauseReasons)
		})
	}
}
