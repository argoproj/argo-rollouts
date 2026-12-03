package rollout

// Tests of the ReplicaSet the rollout controller makes for a new pod
// template, built with plain values. None of them needs a clientset, a
// controller or a cluster. That the ReplicaSet is created and scaled on a
// cluster is tested in test/e2e.

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/hash"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
)

// TestDesiredReplicaSet: the ReplicaSet the controller creates for the pod
// template of a Rollout.
func TestDesiredReplicaSet(t *testing.T) {
	canary := func() *v1alpha1.Rollout {
		ro := newCanaryRollout("foo", 10, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		ro.Spec.Template.Labels = map[string]string{"foo": "bar", "tier": "web"}
		ro.Spec.Template.Annotations = map[string]string{"template": "annotation"}
		return ro
	}
	hashOf := func(ro *v1alpha1.Rollout) string {
		return hash.ComputePodTemplateHash(&ro.Spec.Template, ro.Status.CollisionCount)
	}
	withRevision := func(ro *v1alpha1.Rollout, revision string) *appsv1.ReplicaSet {
		rs := newReplicaSet(bumpVersion(ro), 1)
		rs.Name += "-" + revision
		rs.Annotations[annotations.RevisionAnnotation] = revision
		return rs
	}

	t.Run("the first ReplicaSet of a Rollout", func(t *testing.T) {
		ro := canary()
		ro.Spec.MinReadySeconds = 7
		ro.Annotations["team"] = "payments"
		ro.Annotations[corev1.LastAppliedConfigAnnotation] = "{}"
		before := ro.DeepCopy()
		c, requests := canaryLogicContext(ro, nil, nil)
		rs, revision := c.desiredReplicaSet()

		want := hashOf(ro)
		assert.Equal(t, "1", revision)
		assert.Equal(t, "foo-"+want, rs.Name)
		assert.Equal(t, ro.Namespace, rs.Namespace)
		assert.Equal(t, []metav1.OwnerReference{*metav1.NewControllerRef(ro, controllerKind)}, rs.OwnerReferences)
		assert.Equal(t, "Rollout", rs.OwnerReferences[0].Kind)
		assert.True(t, *rs.OwnerReferences[0].Controller)
		// It is made without pods: the controller scales it afterwards.
		assert.Equal(t, int32(0), *rs.Spec.Replicas)
		assert.Equal(t, int32(7), rs.Spec.MinReadySeconds)
		// Labels and pod template: those of the Rollout's template and the hash.
		withHash := map[string]string{"foo": "bar", "tier": "web", v1alpha1.DefaultRolloutUniqueLabelKey: want}
		assert.Equal(t, withHash, rs.Labels)
		assert.Equal(t, withHash, rs.Spec.Template.Labels)
		assert.Equal(t, map[string]string{"template": "annotation"}, rs.Spec.Template.Annotations)
		assert.Equal(t, ro.Spec.Template.Spec, rs.Spec.Template.Spec)
		// Selector: that of the Rollout and the hash.
		assert.Equal(t, &metav1.LabelSelector{MatchLabels: map[string]string{"foo": "bar", v1alpha1.DefaultRolloutUniqueLabelKey: want}}, rs.Spec.Selector)
		// Annotations: the revision, the size of the Rollout, and those of
		// the Rollout that are its own.
		assert.Equal(t, map[string]string{
			annotations.RevisionAnnotation:        "1",
			annotations.DesiredReplicasAnnotation: "10",
			"team":                                "payments",
		}, rs.Annotations)

		// Nothing is changed and nothing asked for.
		assert.Equal(t, before, ro)
		assert.Empty(t, *requests)
	})

	t.Run("the revision is the one after the highest of the older ReplicaSets", func(t *testing.T) {
		ro := canary()
		c, _ := canaryLogicContext(ro, nil, nil)
		c.olderRSs = []*appsv1.ReplicaSet{withRevision(ro, "3"), withRevision(ro, "7"), withRevision(ro, "5")}
		rs, revision := c.desiredReplicaSet()
		assert.Equal(t, "8", revision)
		assert.Equal(t, "8", rs.Annotations[annotations.RevisionAnnotation])
		// The other ReplicaSets of the context are not looked at for it.
		c.olderRSs = nil
		c.allRSs = []*appsv1.ReplicaSet{withRevision(ro, "9")}
		c.otherRSs = c.allRSs
		_, revision = c.desiredReplicaSet()
		assert.Equal(t, "1", revision)
	})

	t.Run("a collision count gives another hash and another name", func(t *testing.T) {
		ro := canary()
		c, _ := canaryLogicContext(ro, nil, nil)
		first, _ := c.desiredReplicaSet()
		ro.Status.CollisionCount = ptr.To[int32](1)
		second, _ := c.desiredReplicaSet()
		assert.NotEqual(t, first.Name, second.Name)
		assert.Equal(t, "foo-"+hashOf(ro), second.Name)
		assert.Equal(t, hashOf(ro), second.Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
		assert.Equal(t, hashOf(ro), second.Spec.Selector.MatchLabels[v1alpha1.DefaultRolloutUniqueLabelKey])
		assert.Equal(t, hashOf(ro), second.Spec.Template.Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
	})

	t.Run("spec.replicas not set: the annotation has the default of 1", func(t *testing.T) {
		ro := canary()
		ro.Spec.Replicas = nil
		c, _ := canaryLogicContext(ro, nil, nil)
		rs, _ := c.desiredReplicaSet()
		assert.Equal(t, "1", rs.Annotations[annotations.DesiredReplicasAnnotation])
		assert.Equal(t, int32(0), *rs.Spec.Replicas)
	})

	t.Run("anti-affinity between the versions", func(t *testing.T) {
		ro := canary()
		ro.Spec.Strategy.Canary.AntiAffinity = &v1alpha1.AntiAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &v1alpha1.RequiredDuringSchedulingIgnoredDuringExecution{},
		}
		c, _ := canaryLogicContext(ro, nil, nil)
		// There is nothing to keep away from before a version is stable.
		rs, _ := c.desiredReplicaSet()
		assert.Nil(t, rs.Spec.Template.Spec.Affinity)

		ro.Status.StableRS = "the-stable-hash"
		rs, _ = c.desiredReplicaSet()
		require.NotNil(t, rs.Spec.Template.Spec.Affinity)
		require.Len(t, rs.Spec.Template.Spec.Affinity.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution, 1)
		// The rule is on the ReplicaSet only: the template of the Rollout,
		// which the hash is made of, does not get it.
		assert.Nil(t, ro.Spec.Template.Spec.Affinity)
		assert.Equal(t, "foo-"+hashOf(ro), rs.Name)
	})

	// Ephemeral metadata: the pods of the ReplicaSet get the labels and
	// annotations of the role the ReplicaSet starts in.
	stableMeta := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "stable"}, Annotations: map[string]string{"note": "stable"}}
	canaryMeta := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{"role": "canary"}, Annotations: map[string]string{"note": "canary"}}
	blueGreen := func() *v1alpha1.Rollout {
		ro := newBlueGreenRollout("foo", 10, nil, "active", "preview")
		ro.Spec.Strategy.BlueGreen.ActiveMetadata = stableMeta
		ro.Spec.Strategy.BlueGreen.PreviewMetadata = canaryMeta
		return ro
	}
	withBoth := func() *v1alpha1.Rollout {
		ro := canary()
		ro.Spec.Strategy.Canary.StableMetadata = stableMeta
		ro.Spec.Strategy.Canary.CanaryMetadata = canaryMeta
		return ro
	}
	ephemeral := []struct {
		name      string
		rollout   func() *v1alpha1.Rollout
		hasStable bool
		want      *v1alpha1.PodTemplateMetadata
	}{
		{name: "canary, no stable ReplicaSet yet: stableMetadata", rollout: withBoth, want: stableMeta},
		{name: "canary, with a stable ReplicaSet: canaryMetadata", rollout: withBoth, hasStable: true, want: canaryMeta},
		{name: "blue-green, no stable ReplicaSet yet: activeMetadata", rollout: blueGreen, want: stableMeta},
		{name: "blue-green, with a stable ReplicaSet: previewMetadata", rollout: blueGreen, hasStable: true, want: canaryMeta},
		{name: "canary without ephemeral metadata", rollout: canary, hasStable: true},
		{
			name: "canary with stableMetadata only, and a stable ReplicaSet: none", hasStable: true,
			rollout: func() *v1alpha1.Rollout {
				ro := canary()
				ro.Spec.Strategy.Canary.StableMetadata = stableMeta
				return ro
			},
		},
		{
			name: "canary with canaryMetadata only, and no stable ReplicaSet: none",
			rollout: func() *v1alpha1.Rollout {
				ro := canary()
				ro.Spec.Strategy.Canary.CanaryMetadata = canaryMeta
				return ro
			},
		},
	}
	for _, tc := range ephemeral {
		t.Run(tc.name, func(t *testing.T) {
			ro := tc.rollout()
			var stableRS *appsv1.ReplicaSet
			if tc.hasStable {
				stableRS = newReplicaSetWithStatus(ro, 10, 10)
				ro = bumpVersion(ro)
			}
			before := ro.DeepCopy()
			c, _ := canaryLogicContext(ro, nil, stableRS)
			rs, _ := c.desiredReplicaSet()

			wantLabels := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hashOf(ro)}
			for k, v := range ro.Spec.Template.Labels {
				wantLabels[k] = v
			}
			wantAnnotations := map[string]string{}
			for k, v := range ro.Spec.Template.Annotations {
				wantAnnotations[k] = v
			}
			if tc.want != nil {
				wantLabels["role"] = tc.want.Labels["role"]
				wantAnnotations["note"] = tc.want.Annotations["note"]
				// What was put on the pods is noted on the ReplicaSet, so
				// that it can be taken off again.
				noted, err := json.Marshal(tc.want)
				require.NoError(t, err)
				assert.Equal(t, string(noted), rs.Annotations[replicasetutil.EphemeralMetadataAnnotation])
			} else {
				assert.NotContains(t, rs.Annotations, replicasetutil.EphemeralMetadataAnnotation)
			}
			assert.Equal(t, wantLabels, rs.Spec.Template.Labels)
			if len(wantAnnotations) == 0 {
				assert.Empty(t, rs.Spec.Template.Annotations)
			} else {
				assert.Equal(t, wantAnnotations, rs.Spec.Template.Annotations)
			}
			// The ReplicaSet itself and its selector do not get them.
			assert.NotContains(t, rs.Labels, "role")
			assert.NotContains(t, rs.Spec.Selector.MatchLabels, "role")
			assert.Equal(t, "foo-"+hashOf(ro), rs.Name)
			assert.Equal(t, before, ro)
		})
	}
}

// TestEquivalentPodTemplatesGetOneReplicaSetName: two Rollouts whose pod
// templates say the same thing in different words, here resource quantities
// given as "2000m" and "2", get a ReplicaSet of the same name, so that
// rewriting a manifest is not an update.
func TestEquivalentPodTemplatesGetOneReplicaSetName(t *testing.T) {
	nameFor := func(ro *v1alpha1.Rollout) string {
		c, _ := canaryLogicContext(ro, nil, nil)
		rs, _ := c.desiredReplicaSet()
		return rs.Name
	}

	// Read from manifests.
	fromManifest := func(resources string) *v1alpha1.Rollout {
		ro := newBlueGreenRollout("guestbook", 1, nil, "active", "")
		require.NoError(t, yaml.Unmarshal([]byte(resources), &ro.Spec.Template.Spec.Containers[0].Resources))
		return ro
	}
	first := fromManifest(`
limits:
  cpu: 2000m
  memory: 8192M
requests:
  cpu: 150m
  memory: 8192M
`)
	second := fromManifest(`
limits:
  cpu: '2'
  memory: 8192M
requests:
  cpu: 0.15
  memory: 8192M
`)
	assert.Equal(t, nameFor(first), nameFor(second))
	// The name itself changes when the Kubernetes libraries change what a
	// pod template looks like written out; then every ReplicaSet of every
	// Rollout gets a new name, which is an update of every Rollout. The
	// test that was here before pinned the same name.
	assert.Equal(t, "guestbook-6f496f9f78", nameFor(first))

	// The same holds for quantities that are built in memory, where "2000m"
	// and "2" are held differently: the hash is made of the template as it
	// is written out.
	inMemory := func(cpu string) *v1alpha1.Rollout {
		ro := newBlueGreenRollout("guestbook", 1, nil, "active", "")
		ro.Spec.Template.Spec.Containers[0].Resources.Limits = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu)}
		return ro
	}
	milli, whole := inMemory("2000m"), inMemory("2")
	assert.NotEqual(t, milli.Spec.Template, whole.Spec.Template)
	assert.Equal(t, nameFor(milli), nameFor(whole))
	// Another amount is another name.
	assert.NotEqual(t, nameFor(milli), nameFor(inMemory("3")))
	assert.NotEqual(t, nameFor(milli), nameFor(first))

	// The controller writes every Rollout out and reads it back before it
	// does anything else. That gives another object with the same content
	// and the same name for its ReplicaSet.
	again := remarshalRollout(first)
	assert.NotSame(t, first, again)
	assert.Equal(t, remarshalRollout(again), again)
	assert.Equal(t, first.Spec.Strategy, again.Spec.Strategy)
	assert.Equal(t, first.Name, again.Name)
	assert.Equal(t, nameFor(first), nameFor(again))
	assert.Equal(t, nameFor(milli), nameFor(remarshalRollout(milli)))
}
