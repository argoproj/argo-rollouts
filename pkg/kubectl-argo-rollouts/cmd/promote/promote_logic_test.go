package promote

// What a promotion sends for a Rollout as it was read: which patches, with
// which text, or the reason why it sends none. The function is called with
// values; there is no client and no cluster.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// notSent is what the table writes for a patch that is nil: PromoteRollout
// sends a patch when it is not nil, whatever is in it.
const notSent = "(not sent)"

func patchText(patch []byte) string {
	if patch == nil {
		return notSent
	}
	return string(patch)
}

// canaryWithSteps is a canary Rollout with as many setWeight steps as asked.
func canaryWithSteps(steps int, change ...func(*v1alpha1.Rollout)) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{}}}}
	for i := 0; i < steps; i++ {
		ro.Spec.Strategy.Canary.Steps = append(ro.Spec.Strategy.Canary.Steps, v1alpha1.CanaryStep{SetWeight: ptr.To(int32(10 * (i + 1)))})
	}
	for _, c := range change {
		c(ro)
	}
	return ro
}

func blueGreen(change ...func(*v1alpha1.Rollout)) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{}}}}
	for _, c := range change {
		c(ro)
	}
	return ro
}

func noStrategy(change ...func(*v1alpha1.Rollout)) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{}
	for _, c := range change {
		c(ro)
	}
	return ro
}

func atStep(index int32) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) { ro.Status.CurrentStepIndex = ptr.To(index) }
}

// pausedByItsUser is spec.paused, what `kubectl argo rollouts pause` sets.
func pausedByItsUser(ro *v1alpha1.Rollout) { ro.Spec.Paused = true }

func withPauseCondition(reason v1alpha1.PauseReason) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) {
		ro.Status.PauseConditions = append(ro.Status.PauseConditions, v1alpha1.PauseCondition{Reason: reason})
	}
}

func controllerPause(ro *v1alpha1.Rollout) { ro.Status.ControllerPause = true }

func stepAnalysis(phase v1alpha1.AnalysisPhase) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) {
		ro.Status.Canary.CurrentStepAnalysisRunStatus = &v1alpha1.RolloutAnalysisRunStatus{Status: phase}
	}
}

func hashes(stable, current string) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) {
		ro.Status.StableRS = stable
		ro.Status.CurrentPodHash = current
	}
}

func TestWhatAPromotionSends(t *testing.T) {
	const (
		skipCurrent = 1 << iota
		skipAll
		full
	)
	const (
		unpause          = `{"spec":{"paused":false}}`
		clearPause       = `{"status":{"pauseConditions":null}}`
		promoteFull      = `{"status":{"promoteFull":true}}`
		bothUnpauseClear = `{"spec":{"paused":false},"status":{"pauseConditions":null}}`
		bothUnpauseFull  = `{"spec":{"paused":false},"status":{"promoteFull":true}}`
	)
	for _, row := range []struct {
		name    string
		rollout *v1alpha1.Rollout
		flags   int
		// The patch of the spec, the patch of the status subresource, and the
		// one patch that is sent in place of both when the status subresource
		// answers NotFound (Rollouts 0.9). It is only ever sent when there is a
		// status patch, so in the rows without one it says what would never go.
		spec, status, unified string
		err                   string
	}{
		// Without a flag.
		{
			name:    "a canary paused at a pause step: the pause conditions are cleared and the step stays",
			rollout: canaryWithSteps(3, atStep(1), withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause),
			spec:    notSent, status: clearPause, unified: bothUnpauseClear,
		},
		{
			name:    "a blue-green paused before promotion: the pause conditions are cleared",
			rollout: blueGreen(withPauseCondition(v1alpha1.PauseReasonBlueGreenPause), controllerPause),
			spec:    notSent, status: clearPause, unified: bothUnpauseClear,
		},
		{
			// TestPromoteCmdSuccessUnpause. Its reactor cleared the pause
			// conditions itself when it saw the first of these two patches, so
			// the old test passed without the second.
			name:    "paused by its user and by the controller: two patches, one unpauses and one clears the pause conditions",
			rollout: noStrategy(pausedByItsUser, withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause),
			spec:    unpause, status: clearPause, unified: bothUnpauseClear,
		},
		{
			// TestPromoteCmdSuccesFirstStep.
			name:    "a canary in the middle of a step, no step index recorded: on to step 1",
			rollout: canaryWithSteps(2),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "currentStepIndex":1}}`,
			unified: `{"spec":{"paused":false},"status":{"pauseConditions":null, "currentStepIndex":1}}`,
		},
		{
			name:    "a canary in the middle of its last step, step 1 of 2: the index is set to 2, past the last step",
			rollout: canaryWithSteps(2, atStep(1)),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "currentStepIndex":2}}`,
			unified: `{"spec":{"paused":false},"status":{"pauseConditions":null, "currentStepIndex":2}}`,
		},
		{
			// TestPromoteCmdSuccessDoNotGoPastLastStep.
			name:    "a canary that has done its last step: the index stays where it is",
			rollout: canaryWithSteps(2, atStep(2)),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "currentStepIndex":2}}`,
			unified: `{"spec":{"paused":false},"status":{"pauseConditions":null, "currentStepIndex":2}}`,
		},
		{
			// What the code does. A Rollout that only its user paused, with
			// `pause`, has no pause condition, so the promotion takes it for a
			// Rollout in the middle of a step: it is unpaused and the step it
			// was paused in is skipped.
			name:    "a canary paused by its user in step 0: unpaused, and on to step 1",
			rollout: canaryWithSteps(2, atStep(0), pausedByItsUser),
			spec:    unpause,
			status:  `{"status":{"pauseConditions":null, "currentStepIndex":1}}`,
			unified: `{"spec":{"paused":false},"status":{"pauseConditions":null, "currentStepIndex":1}}`,
		},
		{
			// TestPromoteNoStepCanary, which asserted that something is
			// printed. What the code does: nothing is sent, and the command
			// prints "rollout 'NAME' promoted" all the same.
			name:    "a canary without steps that is not paused: nothing is sent",
			rollout: canaryWithSteps(0),
			spec:    notSent, status: notSent, unified: bothUnpauseClear,
		},
		{
			// What the code does: as the row before, nothing is sent and the
			// command says "promoted".
			name:    "a blue-green that is not paused: nothing is sent",
			rollout: blueGreen(),
			spec:    notSent, status: notSent, unified: bothUnpauseClear,
		},
		{
			name:    "a blue-green paused by its user only: unpaused",
			rollout: blueGreen(pausedByItsUser),
			spec:    unpause, status: notSent, unified: bothUnpauseClear,
		},

		// Without a flag, a canary whose step analysis is Inconclusive.
		{
			// TestPromoteInconclusiveStep. Its reactor overwrote the pause
			// conditions and controllerPause from every patch, the last of
			// which was the unpause, so the old test passed whatever the
			// status patch said. What the code does with the third patch: an
			// installation without the status subresource gets the plain
			// patch, which neither clears controllerPause nor moves the step.
			name:    "paused by an inconclusive step analysis: the pause is cleared, controllerPause too, and the step moves on",
			rollout: canaryWithSteps(2, pausedByItsUser, withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    unpause,
			status:  `{"status":{"pauseConditions":null, "controllerPause":false, "currentStepIndex":1}}`,
			unified: bothUnpauseClear,
		},
		{
			name:    "the same without spec.paused, in the last step, step 1 of 2: no spec patch, the index is set to 2",
			rollout: canaryWithSteps(2, atStep(1), withPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "controllerPause":false, "currentStepIndex":2}}`,
			unified: bothUnpauseClear,
		},
		{
			name:    "an inconclusive analysis after the last step: the index stays where it is",
			rollout: canaryWithSteps(2, atStep(2), withPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "controllerPause":false, "currentStepIndex":2}}`,
			unified: bothUnpauseClear,
		},
		{
			name:    "an inconclusive step analysis without controllerPause: as any paused Rollout, the step stays",
			rollout: canaryWithSteps(2, withPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis), stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent, status: clearPause, unified: bothUnpauseClear,
		},
		{
			name:    "an inconclusive step analysis and no pause condition: as a Rollout in the middle of a step",
			rollout: canaryWithSteps(2, controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent,
			status:  `{"status":{"pauseConditions":null, "currentStepIndex":1}}`,
			unified: `{"spec":{"paused":false},"status":{"pauseConditions":null, "currentStepIndex":1}}`,
		},
		{
			name:    "a step analysis that is Running, paused by the controller: as any paused Rollout, the step stays",
			rollout: canaryWithSteps(2, withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseRunning)),
			spec:    notSent, status: clearPause, unified: bothUnpauseClear,
		},
		{
			// What the code does. A canary whose steps were taken away while
			// it was paused on an inconclusive step analysis: the pause
			// conditions stay, because the patch that clears them is only
			// written together with a step index and there is none.
			name:    "an inconclusive step analysis on a canary that has no steps: nothing is sent, the pause conditions stay",
			rollout: canaryWithSteps(0, withPauseCondition(v1alpha1.PauseReasonInconclusiveAnalysis), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent, status: notSent, unified: bothUnpauseClear,
		},
		{
			name:    "a blue-green with a stale inconclusive step status: as any paused Rollout",
			rollout: blueGreen(withPauseCondition(v1alpha1.PauseReasonBlueGreenPause), controllerPause, stepAnalysis(v1alpha1.AnalysisPhaseInconclusive)),
			spec:    notSent, status: clearPause, unified: bothUnpauseClear,
		},

		// --full.
		{
			// TestPromoteCmdFull.
			name:    "full, the stable hash is not the current one: promoteFull",
			rollout: noStrategy(hashes("abc123", "def456")),
			flags:   full,
			spec:    notSent, status: promoteFull, unified: bothUnpauseFull,
		},
		{
			// TestPromoteCmdAlreadyFullyPromoted. What the code does: the
			// command prints "rollout 'NAME' fully promoted" although it sent
			// nothing.
			name:    "full, already fully promoted: nothing is sent",
			rollout: noStrategy(hashes("abc123", "abc123")),
			flags:   full,
			spec:    notSent, status: notSent, unified: bothUnpauseFull,
		},
		{
			// TestPromoteCmdFullWithSpecPaused, which asserted the second of
			// the two patches and, of the first, only what its own reactor
			// wrote.
			name:    "full, paused by its user at step 1 of 3: unpaused and promoteFull, the step index is left to the controller",
			rollout: canaryWithSteps(3, atStep(1), pausedByItsUser, hashes("abc123", "def456")),
			flags:   full,
			spec:    unpause, status: promoteFull, unified: bothUnpauseFull,
		},
		{
			name:    "full, paused by its user and already fully promoted: unpaused",
			rollout: canaryWithSteps(3, atStep(3), pausedByItsUser, hashes("abc123", "abc123")),
			flags:   full,
			spec:    unpause, status: notSent, unified: bothUnpauseFull,
		},
		{
			name:    "full, paused at a pause step: promoteFull, the pause conditions are not in the patch",
			rollout: canaryWithSteps(3, atStep(1), withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause, hashes("abc123", "def456")),
			flags:   full,
			spec:    notSent, status: promoteFull, unified: bothUnpauseFull,
		},

		// The deprecated skip flags.
		{
			// TestPromoteCmdSuccesSkipAllSteps.
			name:    "skip all steps of a canary with 2 steps: the index is set to 2",
			rollout: canaryWithSteps(2),
			flags:   skipAll,
			spec:    notSent, status: `{"status":{"currentStepIndex":2}}`, unified: `{"status":{"currentStepIndex":2}}`,
		},
		{
			// What the code does: with a skip flag a paused Rollout stays
			// paused, neither spec.paused nor the pause conditions are touched.
			name:    "skip all steps of a canary paused at step 1 of 3: the index is set to 3 and nothing else",
			rollout: canaryWithSteps(3, atStep(1), pausedByItsUser, withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep), controllerPause),
			flags:   skipAll,
			spec:    notSent, status: `{"status":{"currentStepIndex":3}}`, unified: `{"status":{"currentStepIndex":3}}`,
		},
		{
			// TestPromoteCmdSuccesFirstStepWithSkipFirstStep.
			name:    "skip the current step, no step index recorded: the index is set to 1",
			rollout: canaryWithSteps(2),
			flags:   skipCurrent,
			spec:    notSent, status: `{"status":{"currentStepIndex":1}}`, unified: `{"status":{"currentStepIndex":1}}`,
		},
		{
			name:    "skip the current step in the last step, step 1 of 2: the index is set to 2",
			rollout: canaryWithSteps(2, atStep(1)),
			flags:   skipCurrent,
			spec:    notSent, status: `{"status":{"currentStepIndex":2}}`, unified: `{"status":{"currentStepIndex":2}}`,
		},
		{
			name:    "skip the current step after the last step: the index stays where it is",
			rollout: canaryWithSteps(2, atStep(2)),
			flags:   skipCurrent,
			spec:    notSent, status: `{"status":{"currentStepIndex":2}}`, unified: `{"status":{"currentStepIndex":2}}`,
		},
		{
			// What the code does: of the three flags the first of skip
			// current, skip all, full decides; the others are not looked at.
			name:    "skip all steps together with full: the steps are skipped, promoteFull is not set",
			rollout: canaryWithSteps(2, pausedByItsUser, hashes("abc123", "def456")),
			flags:   skipAll | full,
			spec:    notSent, status: `{"status":{"currentStepIndex":2}}`, unified: `{"status":{"currentStepIndex":2}}`,
		},
		{
			name:    "skip the current step together with full: one step is skipped, promoteFull is not set",
			rollout: canaryWithSteps(2, pausedByItsUser, hashes("abc123", "def456")),
			flags:   skipCurrent | full,
			spec:    notSent, status: `{"status":{"currentStepIndex":1}}`, unified: `{"status":{"currentStepIndex":1}}`,
		},
		{
			// TestPromoteSkipFlagOnBlueGreenError.
			name:    "skip all steps of a blue-green: refused",
			rollout: blueGreen(),
			flags:   skipAll,
			err:     "Cannot skip steps of a bluegreen rollout. Run without a flags",
		},
		{
			name:    "skip the current step of a blue-green: refused",
			rollout: blueGreen(withPauseCondition(v1alpha1.PauseReasonBlueGreenPause)),
			flags:   skipCurrent,
			err:     "Cannot skip steps of a bluegreen rollout. Run without a flags",
		},
		{
			// TestPromoteSkipFlagOnNoStepCanaryError.
			name:    "skip the current step of a canary without steps: refused",
			rollout: canaryWithSteps(0),
			flags:   skipCurrent,
			err:     "Cannot skip steps of a rollout without steps",
		},
		{
			name:    "skip all steps of a canary without steps: refused",
			rollout: canaryWithSteps(0, withPauseCondition(v1alpha1.PauseReasonCanaryPauseStep)),
			flags:   skipAll,
			err:     "Cannot skip steps of a rollout without steps",
		},
		{
			// What the code does. A Rollout without a strategy, which the
			// controller reports as InvalidSpec, is neither refused nor
			// changed: the command prints "promoted" and has sent nothing.
			name:    "skip the current step of a Rollout without a strategy: nothing is sent",
			rollout: noStrategy(),
			flags:   skipCurrent,
			spec:    notSent, status: notSent, unified: notSent,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			spec, status, unified, err := promotionPatches(row.rollout, row.flags&skipCurrent != 0, row.flags&skipAll != 0, row.flags&full != 0)
			if row.err != "" {
				assert.EqualError(t, err, row.err)
				assert.Equal(t, []string{notSent, notSent, notSent}, []string{patchText(spec), patchText(status), patchText(unified)})
				return
			}
			assert.NoError(t, err)
			assert.Equal(t,
				[]string{"spec: " + row.spec, "status: " + row.status, "without the status subresource: " + row.unified},
				[]string{"spec: " + patchText(spec), "status: " + patchText(status), "without the status subresource: " + patchText(unified)})
		})
	}
}

// What the code does. `promote --skip-all-steps` of a Rollout that has neither
// a canary nor a blue-green strategy ends in a panic: the check of the skip
// flags lets it through, and the patch is then computed from the canary steps
// of a strategy that is not there. The controller reports such a Rollout as
// InvalidSpec; the plugin can still be pointed at it.
func TestSkipAllStepsOfARolloutWithoutAStrategyPanics(t *testing.T) {
	assert.PanicsWithError(t, "runtime error: invalid memory address or nil pointer dereference", func() {
		_, _, _, _ = promotionPatches(noStrategy(), false, true, false)
	})
}
