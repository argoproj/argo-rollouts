package rollout

// Tests of small things a pass keeps in its context: what the status says
// about the current AnalysisRuns, what halts all scaling, and what a pause
// or an abort leaves in the status.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
)

// TestCurrentAnalysisRunsInTheStatus: the status repeats the name, the phase
// and the message of each current run of the Rollout's strategy, which is
// what `kubectl argo rollouts get` and a promotion read.
func TestCurrentAnalysisRunsInTheStatus(t *testing.T) {
	run := func(name string, phase v1alpha1.AnalysisPhase, message string) *v1alpha1.AnalysisRun {
		return &v1alpha1.AnalysisRun{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Status:     v1alpha1.AnalysisRunStatus{Phase: phase, Message: message},
		}
	}
	said := func(name string, phase v1alpha1.AnalysisPhase, message string) *v1alpha1.RolloutAnalysisRunStatus {
		return &v1alpha1.RolloutAnalysisRunStatus{Name: name, Status: phase, Message: message}
	}
	all := analysisutil.CurrentAnalysisRuns{
		CanaryStep:             run("step", v1alpha1.AnalysisPhaseInconclusive, "no verdict"),
		CanaryBackground:       run("background", v1alpha1.AnalysisPhaseError, "no answer"),
		BlueGreenPrePromotion:  run("pre", v1alpha1.AnalysisPhaseRunning, ""),
		BlueGreenPostPromotion: run("post", v1alpha1.AnalysisPhaseFailed, "too slow"),
	}

	t.Run("a canary: its step run and its background run", func(t *testing.T) {
		ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{}})
		c, _ := canaryLogicContext(ro, newRS, stableRS)
		c.SetCurrentAnalysisRuns(all)
		assert.Equal(t, said("step", v1alpha1.AnalysisPhaseInconclusive, "no verdict"), c.newStatus.Canary.CurrentStepAnalysisRunStatus)
		assert.Equal(t, said("background", v1alpha1.AnalysisPhaseError, "no answer"), c.newStatus.Canary.CurrentBackgroundAnalysisRunStatus)
		assert.Nil(t, c.newStatus.BlueGreen.PrePromotionAnalysisRunStatus)
		assert.Nil(t, c.newStatus.BlueGreen.PostPromotionAnalysisRunStatus)
		assert.Equal(t, all, c.currentArs)
	})

	t.Run("a canary with a background run only", func(t *testing.T) {
		ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
		c, _ := canaryLogicContext(ro, newRS, stableRS)
		c.SetCurrentAnalysisRuns(analysisutil.CurrentAnalysisRuns{CanaryBackground: run("background", v1alpha1.AnalysisPhaseRunning, "")})
		assert.Nil(t, c.newStatus.Canary.CurrentStepAnalysisRunStatus)
		assert.Equal(t, said("background", v1alpha1.AnalysisPhaseRunning, ""), c.newStatus.Canary.CurrentBackgroundAnalysisRunStatus)
	})

	t.Run("no run: the status of the pass says nothing, whatever the status before it said", func(t *testing.T) {
		ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
		ro.Status.Canary.CurrentStepAnalysisRunStatus = said("old", v1alpha1.AnalysisPhaseRunning, "")
		c, _ := canaryLogicContext(ro, newRS, stableRS)
		c.SetCurrentAnalysisRuns(analysisutil.CurrentAnalysisRuns{})
		assert.Nil(t, c.newStatus.Canary.CurrentStepAnalysisRunStatus)
		assert.Nil(t, c.newStatus.Canary.CurrentBackgroundAnalysisRunStatus)
	})

	t.Run("blue-green: the run before and the run after the promotion", func(t *testing.T) {
		c, _, _ := blueGreenBeforePromotion()
		c.SetCurrentAnalysisRuns(all)
		assert.Equal(t, said("pre", v1alpha1.AnalysisPhaseRunning, ""), c.newStatus.BlueGreen.PrePromotionAnalysisRunStatus)
		assert.Equal(t, said("post", v1alpha1.AnalysisPhaseFailed, "too slow"), c.newStatus.BlueGreen.PostPromotionAnalysisRunStatus)
		assert.Nil(t, c.newStatus.Canary.CurrentStepAnalysisRunStatus)
		assert.Nil(t, c.newStatus.Canary.CurrentBackgroundAnalysisRunStatus)
	})
}

// TestHaltProgress: what stops every change of the sizes of ReplicaSets and
// of the active Service: spec.paused, and a pause for an AnalysisRun without
// a verdict. The other pauses do not: a canary at a pause step is scaled
// when its size is changed.
func TestHaltProgress(t *testing.T) {
	tests := []struct {
		name   string
		change func(ro *v1alpha1.Rollout)
		want   string
	}{
		{name: "nothing"},
		{name: "spec.paused", change: func(ro *v1alpha1.Rollout) { ro.Spec.Paused = true }, want: "user paused"},
		{
			name: "paused for an inconclusive AnalysisRun", want: "inconclusive analysis",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			},
		},
		{
			name: "spec.paused and paused for an inconclusive AnalysisRun", want: "user paused",
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Paused = true
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			},
		},
		{
			name: "at a pause step",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, time.Now())
			},
		},
		{
			name: "paused before a blue-green promotion",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, time.Now())
			},
		},
		{
			name: "paused for an inconclusive Experiment",
			change: func(ro *v1alpha1.Rollout) {
				ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveExperiment, time.Now())
			},
		},
		{
			name:   "aborted",
			change: func(ro *v1alpha1.Rollout) { ro.Status.Abort = true },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
			if test.change != nil {
				test.change(ro)
			}
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			assert.Equal(t, test.want, c.haltProgress())
		})
	}
}

// TestHaltedCanaryScalesNothing: a canary that is halted leaves its
// ReplicaSets as they are, although none has the size the Rollout asks for.
// The context has no client: a write would end the test.
func TestHaltedCanaryScalesNothing(t *testing.T) {
	for name, halt := range map[string]func(ro *v1alpha1.Rollout){
		"spec.paused": func(ro *v1alpha1.Rollout) { ro.Spec.Paused = true },
		"paused for an inconclusive AnalysisRun": func(ro *v1alpha1.Rollout) {
			ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
		},
	} {
		t.Run(name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
			// The Rollout was scaled from 10 to 20 while it was held.
			ro.Spec.Replicas = ptr.To[int32](20)
			old := stableRS.DeepCopy()
			old.Name = "old"
			halt(ro)
			c, requests := canaryLogicContext(ro, newRS, stableRS, old)
			c.allRSs = []*appsv1.ReplicaSet{stableRS, old, newRS}
			c.olderRSs = []*appsv1.ReplicaSet{stableRS, old}

			scaled, err := c.reconcileCanaryReplicaSets()
			require.NoError(t, err)
			assert.False(t, scaled)
			assert.Empty(t, *requests)
		})
	}
}

// TestPauseStatus: what the pauses and the abort of a pass leave in the
// status it writes.
func TestPauseStatus(t *testing.T) {
	now := freezeTime(t)
	hourAgo := metav1.NewTime(now.Add(-time.Hour))
	paused := func(reason v1alpha1.PauseReason) *v1alpha1.Rollout {
		ro, _, _ := canaryAtStep(v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}})
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = []v1alpha1.PauseCondition{{Reason: reason, StartTime: hourAgo}}
		return ro
	}
	contextOf := func(ro *v1alpha1.Rollout) *pauseContext {
		c, _ := canaryLogicContext(ro, nil, nil)
		return c.pauseContext
	}

	t.Run("a second pause is added to the one that is there, which keeps its time", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonBlueGreenPause)
		p := contextOf(ro)
		p.AddPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis)
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Equal(t, []v1alpha1.PauseCondition{
			{Reason: v1alpha1.PauseReasonBlueGreenPause, StartTime: hourAgo},
			{Reason: v1alpha1.PauseReasonInconclusiveAnalysis, StartTime: now},
		}, status.PauseConditions)
		assert.True(t, status.ControllerPause)
		assert.False(t, status.Abort)
	})

	t.Run("a pause that is there is not added again", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonInconclusiveAnalysis)
		p := contextOf(ro)
		p.AddPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis)
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Equal(t, []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonInconclusiveAnalysis, StartTime: hourAgo}}, status.PauseConditions)
		assert.True(t, status.ControllerPause)
	})

	t.Run("an abort takes the pauses away, with the note that the controller paused", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonBlueGreenPause)
		p := contextOf(ro)
		p.AddAbort("the analysis failed")
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.True(t, status.Abort)
		assert.Equal(t, &now, status.AbortedAt)
	})

	t.Run("an abort also takes away a pause that is added in the same pass", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonBlueGreenPause)
		p := contextOf(ro)
		p.AddPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis)
		p.AddAbort("the analysis failed")
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.True(t, status.Abort)
	})

	t.Run("a Rollout that was aborted before stays so, with the time it has", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonBlueGreenPause)
		ro.Status.Abort = true
		ro.Status.AbortedAt = &hourAgo
		p := contextOf(ro)
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Empty(t, status.PauseConditions)
		assert.True(t, status.Abort)
		assert.Equal(t, &hourAgo, status.AbortedAt)
	})

	t.Run("an abort that is taken back leaves the pauses", func(t *testing.T) {
		ro := paused(v1alpha1.PauseReasonCanaryPauseStep)
		ro.Status.Abort = true
		ro.Status.AbortedAt = &hourAgo
		p := contextOf(ro)
		p.RemoveAbort()
		var status v1alpha1.RolloutStatus
		p.CalculatePauseStatus(&status)
		assert.Equal(t, []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonCanaryPauseStep, StartTime: hourAgo}}, status.PauseConditions)
		assert.True(t, status.ControllerPause)
		assert.False(t, status.Abort)
		assert.Nil(t, status.AbortedAt)
	})
}
