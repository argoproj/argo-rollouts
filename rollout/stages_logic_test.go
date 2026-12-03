package rollout

// Tests of the two stages at the head of the canary pipeline, which bring
// the revision of the new ReplicaSet and of the Rollout up to date. What a
// stage makes of the outcome of that sync is a function of the outcome and
// is called with one. The stages themselves run here on a context without
// a clientset, for Rollouts whose sync has nothing to write. That a sync
// writes, and what a failed write leaves behind on a cluster, is tested in
// test/e2e.

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

// TestCanaryStagesAfterTheRevisionSync: what the first two stages of the
// canary pipeline do with the result of the sync of the revision.
func TestCanaryStagesAfterTheRevisionSync(t *testing.T) {
	refused := errors.New("error updating replicaset in updateReplicaSet foo-abc: api server unavailable")
	// updating is the context of a pass over a Rollout of 10 replicas at
	// revision 2, at its step setWeight: 10, with the one pod that takes.
	updating := func(t *testing.T, changes ...func(v *routedVersions)) *rolloutContext {
		v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
		for _, change := range changes {
			change(v)
		}
		c, _ := passContext(t, v.ro, v.sets)
		return c
	}
	// templateChanged is the Rollout before the first status of its new pod
	// template: the status still has the hash of the template before it.
	templateChanged := func(v *routedVersions) { v.ro.Status.CurrentPodHash = v.hash(1) }
	// behind is a new ReplicaSet whose revision is not that of the Rollout
	// yet, so that the sync has something to write. The context has no
	// clientset: a sync that is made ends the test with a nil pointer.
	behind := func(v *routedVersions) { v.sets[1].Annotations[annotations.RevisionAnnotation] = "1" }
	synced := &appsv1.ReplicaSet{}
	synced.Name = "as-the-sync-left-it"

	tests := []struct {
		name    string
		changes []func(v *routedVersions)
		stage   func(c *rolloutContext) stageResult
		// outcome and err are the result of the stage, and kept says that the
		// context has the new ReplicaSet it had before, as the same object.
		outcome stageOutcome
		err     string
		kept    bool
	}{
		// The first stage: a change of the pod template or of the steps.
		{
			name:    "first stage, nothing has changed: it goes on, and makes no sync",
			changes: []func(v *routedVersions){behind},
			stage:   canaryStageSyncRevisionOnChange,
			outcome: stageContinue, kept: true,
		},
		{
			name:    "first stage, the pod template has changed: the sync is made, and the pipeline stops for the status",
			changes: []func(v *routedVersions){templateChanged},
			stage:   canaryStageSyncRevisionOnChange,
			outcome: stageStop,
		},
		{
			name:    "first stage, the steps have changed: the same",
			changes: []func(v *routedVersions){func(v *routedVersions) { v.ro.Status.CurrentStepHash = "of-other-steps" }},
			stage:   canaryStageSyncRevisionOnChange,
			outcome: stageStop,
		},
		{
			name:    "first stage, the sync has failed: the pass ends with the error and without a status, and the new ReplicaSet stays",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSyncOnChange(nil, refused) },
			outcome: stageStopNoStatus, kept: true,
			err: "failed to getAllReplicaSetsAndSyncRevision in rolloutCanary with PodTemplateOrStepsChanged: error updating replicaset in updateReplicaSet foo-abc: api server unavailable",
		},
		{
			name:    "first stage, the sync has failed and has a ReplicaSet all the same: that one is not taken either",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSyncOnChange(synced, refused) },
			outcome: stageStopNoStatus, kept: true,
			err: "failed to getAllReplicaSetsAndSyncRevision in rolloutCanary with PodTemplateOrStepsChanged: error updating replicaset in updateReplicaSet foo-abc: api server unavailable",
		},
		{
			name:    "first stage, the sync has succeeded: its ReplicaSet is the new one, and the pipeline stops for the status",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSyncOnChange(synced, nil) },
			outcome: stageStop,
		},

		// The second stage: in every pass that gets this far.
		{
			name:    "second stage: the sync is made, and the pipeline goes on",
			stage:   canaryStageSyncReplicaSets,
			outcome: stageContinue,
		},
		{
			name:    "second stage, the sync has failed: the pass ends with the error and without a status, and the new ReplicaSet stays",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSync(nil, refused) },
			outcome: stageStopNoStatus, kept: true,
			err: "failed to getAllReplicaSetsAndSyncRevision in rolloutCanary create true: error updating replicaset in updateReplicaSet foo-abc: api server unavailable",
		},
		{
			name:    "second stage, the sync has failed and has a ReplicaSet all the same: that one is not taken either",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSync(synced, refused) },
			outcome: stageStopNoStatus, kept: true,
			err: "failed to getAllReplicaSetsAndSyncRevision in rolloutCanary create true: error updating replicaset in updateReplicaSet foo-abc: api server unavailable",
		},
		{
			name:    "second stage, the sync has succeeded: its ReplicaSet is the new one, and the pipeline goes on",
			stage:   func(c *rolloutContext) stageResult { return c.afterRevisionSync(synced, nil) },
			outcome: stageContinue,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := updating(t, tc.changes...)
			before := c.newRS
			asItWas := before.DeepCopy()

			result := tc.stage(c)

			assert.Equal(t, tc.outcome, result.outcome)
			if tc.err == "" {
				assert.NoError(t, result.err)
			} else {
				assert.EqualError(t, result.err, tc.err)
				// The error of the sync is inside the one of the stage.
				assert.ErrorIs(t, result.err, refused)
			}
			switch {
			case tc.kept:
				assert.Same(t, before, c.newRS)
			case c.newRS == synced:
				// What the sync handed over is what the context has.
			default:
				// The stage made the sync itself. It had nothing to write, and
				// hands over a copy of the ReplicaSet.
				assert.NotSame(t, before, c.newRS)
				assert.Equal(t, asItWas, c.newRS)
			}
			assert.Equal(t, asItWas, before, "the ReplicaSet the context had is not changed")
		})
	}

	t.Run("a Rollout whose new ReplicaSet is not there yet: the second stage goes on without one", func(t *testing.T) {
		c := updating(t)
		c.newRS = nil
		assert.Equal(t, stageResult{outcome: stageContinue}, canaryStageSyncReplicaSets(c))
		assert.Nil(t, c.newRS)
	})
}

// TestAFailedRevisionSyncEndsThePassWithoutAStatus: the result the two
// stages have for a failed sync is the one that ends a pass before its
// status is worked out.
func TestAFailedRevisionSyncEndsThePassWithoutAStatus(t *testing.T) {
	refused := errors.New("api server unavailable")
	for name, failed := range map[string]func(c *rolloutContext) stageResult{
		"first stage":  func(c *rolloutContext) stageResult { return c.afterRevisionSyncOnChange(nil, refused) },
		"second stage": func(c *rolloutContext) stageResult { return c.afterRevisionSync(nil, refused) },
	} {
		t.Run(name, func(t *testing.T) {
			v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
			c, _ := passContext(t, v.ro, v.sets)
			laterStageRan := false
			err := c.runStages([]strategyStage{
				{"sync", failed},
				{"later", func(*rolloutContext) stageResult {
					laterStageRan = true
					return stageResult{outcome: stageContinue}
				}},
			})
			assert.ErrorIs(t, err, refused)
			assert.True(t, c.skipStatusSync)
			assert.False(t, laterStageRan)
			assert.Equal(t, v.sets[1], c.newRS)
			assert.Equal(t, v.hash(2), c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
		})
	}
}
