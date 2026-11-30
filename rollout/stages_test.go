package rollout

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

func TestCanaryStageTableMatchesLegacyOrder(t *testing.T) {
	expected := []string{
		"syncRevisionOnChange",
		"syncReplicaSets",
		"podRestart",
		"ephemeralMetadata",
		"revisionHistory",
		"pingPongService",
		"stableCanaryService",
		"trafficRouting",
		"experiments",
		"analysis",
		"replicaSetScaling",
		"canaryPause",
		"stepPlugins",
	}
	names := make([]string, len(canaryStages))
	for i, stage := range canaryStages {
		names[i] = stage.name
	}
	assert.Equal(t, expected, names)
}

// TestBlueGreenStageTableMatchesLegacyOrder guards against accidental reordering of the
// blue-green reconcile pipeline.
func TestBlueGreenStageTableMatchesLegacyOrder(t *testing.T) {
	expected := []string{
		"previewService",
		"podTemplateChange",
		"podRestart",
		"replicaSets",
		"pause",
		"activeService",
		"targetGroups",
		"analysis",
		"ephemeralMetadata",
	}
	names := make([]string, len(blueGreenStages))
	for i, stage := range blueGreenStages {
		names[i] = stage.name
	}
	assert.Equal(t, expected, names)
}

// TestStageErrorEndsPassWithoutStatusSync verifies the current error semantics: a stage error
// stops the remaining stages, is returned for workqueue backoff, and ends the pass without a
// status sync. A normal stop (e.g. waiting for scaling) still syncs status.
func TestStageErrorEndsPassWithoutStatusSync(t *testing.T) {
	orig := canaryStages
	defer func() { canaryStages = orig }()
	boom := errors.New("service update failed")

	t.Run("stage error", func(t *testing.T) {
		laterStageRan := false
		canaryStages = []strategyStage{
			{"failing", func(c *rolloutContext) stageResult {
				return stageResult{outcome: stageStopNoStatus, err: boom}
			}},
			{"later", func(c *rolloutContext) stageResult {
				laterStageRan = true
				return stageResult{outcome: stageContinue}
			}},
		}
		// A bare context suffices: if the status sync were not skipped, syncRolloutStatusCanary
		// would dereference nil members and panic.
		ctx := &rolloutContext{}
		err := ctx.rolloutCanary()
		assert.ErrorIs(t, err, boom)
		assert.True(t, ctx.skipStatusSync)
		assert.False(t, laterStageRan, "a stage error must stop the remaining stages")
	})

	t.Run("normal stop", func(t *testing.T) {
		canaryStages = []strategyStage{
			{"waiting", func(c *rolloutContext) stageResult {
				return stageResult{outcome: stageStop}
			}},
		}
		ctx := &rolloutContext{log: logutil.WithRollout(&v1alpha1.Rollout{})}
		err := ctx.runCanaryStages()
		assert.NoError(t, err)
		assert.False(t, ctx.skipStatusSync, "a normal stop must still sync status")
	})
}
