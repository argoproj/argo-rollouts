package rollout

// Tests of which ephemeral metadata the rollout controller wants on the
// pods of which ReplicaSet, called directly with plain values. None of them
// needs a clientset, a controller or a cluster. That the metadata gets onto
// the ReplicaSets and the pods on a cluster is tested in test/e2e.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
)

// TestEphemeralMetadataPlan: the ReplicaSets whose pods get ephemeral
// metadata, with the metadata of each, in the order they are gone through.
func TestEphemeralMetadataPlan(t *testing.T) {
	stable := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "stable"}}
	fresh := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "new"}}
	canary := func(canaryMeta, stableMeta *v1alpha1.PodTemplateMetadata) *v1alpha1.Rollout {
		ro := newCanaryRollout("foo", 5, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		ro.Spec.Strategy.Canary.CanaryMetadata, ro.Spec.Strategy.Canary.StableMetadata = canaryMeta, stableMeta
		return ro
	}
	blueGreen := func(previewMeta, activeMeta *v1alpha1.PodTemplateMetadata) *v1alpha1.Rollout {
		ro := newBlueGreenRollout("foo", 5, nil, "active", "preview")
		ro.Spec.Strategy.BlueGreen.PreviewMetadata, ro.Spec.Strategy.BlueGreen.ActiveMetadata = previewMeta, activeMeta
		return ro
	}
	// The roles of the ReplicaSets of a row.
	const (
		newOne    = "the new ReplicaSet"
		stableOne = "the stable ReplicaSet"
		other     = "another ReplicaSet"
		older     = "an older ReplicaSet"
		missing   = "no ReplicaSet"
	)
	type want struct {
		of       string
		metadata *v1alpha1.PodTemplateMetadata
	}
	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		// state is "steady" (the new ReplicaSet is the stable one), "first"
		// (no stable version yet) or "updating".
		state string
		// noNew is a pass that has no ReplicaSet for the template yet.
		noNew bool
		want  []want
	}{
		{name: "canary without ephemeral metadata", rollout: canary(nil, nil), state: "updating"},
		{name: "blue-green without ephemeral metadata", rollout: blueGreen(nil, nil), state: "updating"},
		{
			name: "canary, steady: the stable metadata on the one ReplicaSet, none on the others", rollout: canary(fresh, stable), state: "steady",
			want: []want{{newOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "canary, first version: the stable metadata", rollout: canary(fresh, stable), state: "first",
			want: []want{{newOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "canary, updating: the canary metadata on the new one, the stable metadata on the stable one", rollout: canary(fresh, stable), state: "updating",
			want: []want{{newOne, fresh}, {stableOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "canary with canaryMetadata only, steady: none anywhere", rollout: canary(fresh, nil), state: "steady",
			want: []want{{newOne, nil}, {other, nil}, {older, nil}},
		},
		{
			name: "canary with canaryMetadata only, updating", rollout: canary(fresh, nil), state: "updating",
			want: []want{{newOne, fresh}, {stableOne, nil}, {other, nil}, {older, nil}},
		},
		{
			name: "canary with stableMetadata only, updating", rollout: canary(nil, stable), state: "updating",
			want: []want{{newOne, nil}, {stableOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "blue-green, steady: the active metadata", rollout: blueGreen(fresh, stable), state: "steady",
			want: []want{{newOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "blue-green, updating: the preview metadata on the new one, the active metadata on the stable one", rollout: blueGreen(fresh, stable), state: "updating",
			want: []want{{newOne, fresh}, {stableOne, stable}, {other, nil}, {older, nil}},
		},
		{
			name: "blue-green with previewMetadata only, updating", rollout: blueGreen(fresh, nil), state: "updating",
			want: []want{{newOne, fresh}, {stableOne, nil}, {other, nil}, {older, nil}},
		},
		{
			// The pass has no ReplicaSet for the template: its hash is not
			// the stable one, so this counts as updating, with nothing to
			// put the new metadata on.
			name: "canary, a pass without a new ReplicaSet", rollout: canary(fresh, stable), state: "updating", noNew: true,
			want: []want{{missing, fresh}, {stableOne, stable}, {other, nil}, {older, nil}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r1 := tc.rollout
			r2 := bumpVersion(r1)
			r3 := bumpVersion(r2)
			r4 := bumpVersion(r3)
			olderRS, otherRS := newReplicaSetWithStatus(r1, 0, 0), newReplicaSetWithStatus(r2, 1, 1)
			stableRS, newRS := newReplicaSetWithStatus(r3, 5, 5), newReplicaSetWithStatus(r4, 1, 1)
			ro := r4
			names := map[*appsv1.ReplicaSet]string{olderRS: older, otherRS: other, stableRS: stableOne, newRS: newOne, nil: missing}

			var c *rolloutContext
			switch tc.state {
			case "updating":
				ro.Status.StableRS = stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
				c, _ = canaryLogicContext(ro, newRS, stableRS, otherRS, olderRS)
			case "steady":
				ro.Status.StableRS = newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
				c, _ = canaryLogicContext(ro, newRS, newRS, otherRS, olderRS)
			case "first":
				ro.Status.StableRS = ""
				c, _ = canaryLogicContext(ro, newRS, nil, otherRS, olderRS)
			}
			if tc.noNew {
				c.newRS = nil
			}
			var got []want
			for _, each := range c.ephemeralMetadataPlan() {
				got = append(got, want{names[each.rs], each.metadata})
			}
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("a Rollout without a strategy", func(t *testing.T) {
		ro := canary(fresh, stable)
		ro.Spec.Strategy = v1alpha1.RolloutStrategy{}
		c, _ := canaryLogicContext(ro, newReplicaSetWithStatus(canary(nil, nil), 1, 1), nil)
		assert.Empty(t, c.ephemeralMetadataPlan())
	})
}

// TestHasEphemeralMetadataConfigured: whether a Rollout asks for ephemeral
// metadata at all; if not, its pods are not even listed.
func TestHasEphemeralMetadataConfigured(t *testing.T) {
	some := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "x"}}
	empty := &v1alpha1.PodTemplateMetadata{}
	tests := []struct {
		name     string
		strategy v1alpha1.RolloutStrategy
		want     bool
	}{
		{name: "no strategy"},
		{name: "canary without", strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{}}},
		{name: "canary with canaryMetadata", strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{CanaryMetadata: some}}, want: true},
		{name: "canary with stableMetadata", strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{StableMetadata: some}}, want: true},
		{name: "canary with metadata that is empty", strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{StableMetadata: empty}}, want: true},
		{name: "blue-green without", strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{}}},
		{name: "blue-green with previewMetadata", strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{PreviewMetadata: some}}, want: true},
		{name: "blue-green with activeMetadata", strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveMetadata: some}}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := &v1alpha1.Rollout{}
			ro.Spec.Strategy = tc.strategy
			assert.Equal(t, tc.want, hasEphemeralMetadataConfigured(ro))
		})
	}
}

// TestIsZeroReplicaReplicaSet: a ReplicaSet that is to have no pods has no
// pods to put metadata on, and they are not listed.
func TestIsZeroReplicaReplicaSet(t *testing.T) {
	sized := func(replicas *int32) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{Spec: appsv1.ReplicaSetSpec{Replicas: replicas}}
	}
	assert.True(t, isZeroReplicaReplicaSet(nil))
	assert.True(t, isZeroReplicaReplicaSet(sized(ptr.To[int32](0))))
	assert.False(t, isZeroReplicaReplicaSet(sized(ptr.To[int32](1))))
	// Without a number a ReplicaSet has one pod.
	assert.False(t, isZeroReplicaReplicaSet(sized(nil)))
	// What it is to have counts, not what it has.
	draining := sized(ptr.To[int32](0))
	draining.Status.Replicas = 3
	assert.True(t, isZeroReplicaReplicaSet(draining))
}

// TestSyncEphemeralMetadataOfAReplicaSetThatHasIt: a ReplicaSet whose pod
// template has the metadata already is not written, and when it is to have
// no pods its pods are not asked for either. The context has no client: a
// write or a read ends the test. With a pod to have, the sync does go to
// the API server for the pods, which here ends in a panic.
func TestSyncEphemeralMetadataOfAReplicaSetThatHasIt(t *testing.T) {
	metadata := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "stable"}}
	ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	ro.Spec.Strategy.Canary.StableMetadata = metadata
	withMetadata := func(replicas int) *appsv1.ReplicaSet {
		rs := newReplicaSetWithStatus(ro, replicas, replicas)
		changed, modified := replicasetutil.SyncReplicaSetEphemeralPodMetadata(rs, metadata)
		require.True(t, modified)
		return changed
	}
	c, _ := canaryLogicContext(ro, nil, nil)

	assert.NoError(t, c.syncEphemeralMetadata(context.Background(), nil, metadata))
	assert.NoError(t, c.syncEphemeralMetadata(context.Background(), withMetadata(0), metadata))
	assert.Panics(t, func() { _ = c.syncEphemeralMetadata(context.Background(), withMetadata(1), metadata) })
}
