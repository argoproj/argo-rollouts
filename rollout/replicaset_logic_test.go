package rollout

// Tests of the decisions the rollout controller makes about the ReplicaSets
// of a Rollout, called directly with plain values. None of them needs a
// clientset, a controller or a cluster.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// abortedCanary is a context for a canary with traffic routing at revision
// 2 that was aborted, whose stable ReplicaSet has all 10 of its pods back.
func abortedCanary() *rolloutContext {
	ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
	ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
	ro.Status.Abort = true
	stableRS.Spec.Replicas = ptr.To[int32](10)
	stableRS.Status.Replicas, stableRS.Status.AvailableReplicas = 10, 10
	c, _ := canaryLogicContext(ro, newRS, stableRS)
	return c
}

// TestShouldDelayScaleDownOnAbort: whether the ReplicaSet of an update that
// was aborted is kept for a while before it is scaled down.
func TestShouldDelayScaleDownOnAbort(t *testing.T) {
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   bool
	}{
		{name: "an aborted canary with traffic routing", want: true},
		{name: "not aborted", change: func(c *rolloutContext) { c.rollout.Status.Abort = false }},
		{name: "aborted in this pass", want: true, change: func(c *rolloutContext) {
			c.rollout.Status.Abort = false
			c.pauseContext.AddAbort("why")
		}},
		{name: "a canary without traffic routing", change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.TrafficRouting = nil }},
		{name: "no stable ReplicaSet", change: func(c *rolloutContext) { c.stableRS = nil }},
		{
			// A delay of 0 means that the ReplicaSet is kept for good.
			name:   "abortScaleDownDelaySeconds: 0",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.AbortScaleDownDelaySeconds = ptr.To[int32](0) },
		},
		{
			name: "abortScaleDownDelaySeconds: 45", want: true,
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.AbortScaleDownDelaySeconds = ptr.To[int32](45) },
		},
		{
			// With dynamicStableScale the canary is scaled down as the
			// stable ReplicaSet comes back, unless a delay is asked for.
			name:   "dynamicStableScale",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.DynamicStableScale = true },
		},
		{
			name: "dynamicStableScale with abortScaleDownDelaySeconds: 45", want: true,
			change: func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.DynamicStableScale = true
				c.rollout.Spec.Strategy.Canary.AbortScaleDownDelaySeconds = ptr.To[int32](45)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := abortedCanary()
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.shouldDelayScaleDownOnAbort())
		})
	}

	t.Run("blue-green", func(t *testing.T) {
		c, _, _ := blueGreenBeforePromotion()
		c.rollout.Status.Abort = true
		// The Rollout of these tests asks for no delay.
		assert.Equal(t, ptr.To[int32](0), c.rollout.Spec.Strategy.BlueGreen.AbortScaleDownDelaySeconds)
		assert.False(t, c.shouldDelayScaleDownOnAbort())
		c.rollout.Spec.Strategy.BlueGreen.AbortScaleDownDelaySeconds = nil
		assert.True(t, c.shouldDelayScaleDownOnAbort())
		c.rollout.Spec.Strategy.BlueGreen.AbortScaleDownDelaySeconds = ptr.To[int32](10)
		assert.True(t, c.shouldDelayScaleDownOnAbort())
		c.rollout.Status.Abort = false
		assert.False(t, c.shouldDelayScaleDownOnAbort())
	})
}

// TestNewReplicaSetPlan: what a reconcile does with the new ReplicaSet,
// which would be scaled to 3 pods if the Rollout were not aborted. After an
// abort with a scale-down delay it is held at its size: it gets a deadline
// once the stable ReplicaSet has all its pods, and goes to zero when the
// deadline is past.
func TestNewReplicaSetPlan(t *testing.T) {
	now := freezeTime(t)
	deadline := func(in time.Duration) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.newRS.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = now.Add(in).UTC().Format(time.RFC3339)
		}
	}
	scale := func(replicas int32) newReplicaSetPlan { return newReplicaSetPlan{replicas: replicas} }
	hold := func(addDeadline, requeueAfter *time.Duration) newReplicaSetPlan {
		return newReplicaSetPlan{replicas: 3, hold: true, addDeadline: addDeadline, requeueAfter: requeueAfter}
	}
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   newReplicaSetPlan
	}{
		{name: "not aborted", change: func(c *rolloutContext) { c.rollout.Status.Abort = false }, want: scale(3)},
		{
			name:   "not aborted, with a deadline that is past",
			change: func(c *rolloutContext) { c.rollout.Status.Abort = false; deadline(-time.Minute)(c) },
			want:   scale(3),
		},
		{
			name: "aborted, without traffic routing, with a deadline that is past",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.TrafficRouting = nil
				deadline(-time.Minute)(c)
			},
			want: scale(3),
		},

		// The default delay is 30 seconds.
		{name: "aborted, no deadline yet, the stable pods all there", want: hold(ptr.To(30*time.Second), nil)},
		{
			name:   "aborted, no deadline yet, with a delay of 45 seconds",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.AbortScaleDownDelaySeconds = ptr.To[int32](45) },
			want:   hold(ptr.To(45*time.Second), nil),
		},
		{
			name:   "aborted, no deadline yet, more stable pods than asked for",
			change: func(c *rolloutContext) { c.stableRS.Status.AvailableReplicas = 11 },
			want:   hold(ptr.To(30*time.Second), nil),
		},
		{
			// The deadline scales the canary to zero whatever the stable
			// ReplicaSet has by then, so it is not set before the stable
			// ReplicaSet can take all the traffic.
			name:   "aborted, no deadline yet, one stable pod missing",
			change: func(c *rolloutContext) { c.stableRS.Status.AvailableReplicas = 9 },
			want:   hold(nil, nil),
		},

		{name: "aborted, the deadline 20 seconds ahead", change: deadline(20 * time.Second), want: hold(nil, ptr.To(20*time.Second))},
		{name: "aborted, the deadline a second ahead", change: deadline(time.Second), want: hold(nil, ptr.To(time.Second))},
		{name: "aborted, the deadline now", change: deadline(0), want: scale(0)},
		{name: "aborted, the deadline a minute past", change: deadline(-time.Minute), want: scale(0)},
		{
			name: "aborted, the deadline past, and the stable pods not all there",
			change: func(c *rolloutContext) {
				deadline(-time.Minute)(c)
				c.stableRS.Status.AvailableReplicas = 9
			},
			want: scale(0),
		},
		{
			name: "aborted, a deadline that cannot be read",
			change: func(c *rolloutContext) {
				c.newRS.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = "Abcd123"
			},
			want: scale(3),
		},
		{
			// What the code does today, not what one would expect: a
			// deadline that is further away than the resync of the
			// informers, 30 minutes here, does not hold the ReplicaSet in
			// this pass.
			name:   "aborted, the deadline 31 minutes ahead",
			change: deadline(31 * time.Minute),
			want:   scale(3),
		},
		{name: "aborted, the deadline 29 minutes ahead", change: deadline(29 * time.Minute), want: hold(nil, ptr.To(29*time.Minute))},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := abortedCanary()
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.newReplicaSetPlan(3))
		})
	}
}

// TestReplicaSetsToCleanUp: which old ReplicaSets are deleted for the
// revision history limit of the Rollout. The ReplicaSets of a row are
// given from the oldest to the newest; one is kept or deleted by what it is
// called.
func TestReplicaSetsToCleanUp(t *testing.T) {
	now := freezeTime(t)
	type old struct {
		name string
		// what makes the controller leave the ReplicaSet, if anything
		pods, scaledUp, notObserved, beingDeleted bool
	}
	empty := func(name string) old { return old{name: name} }
	tests := []struct {
		name  string
		limit *int32
		old   []old
		want  []string
	}{
		{name: "no old ReplicaSets", limit: ptr.To[int32](1)},
		{name: "as many as the limit", limit: ptr.To[int32](2), old: []old{empty("a"), empty("b")}},
		{name: "one more than the limit: the oldest goes", limit: ptr.To[int32](2), old: []old{empty("a"), empty("b"), empty("c")}, want: []string{"a"}},
		{name: "three more than the limit", limit: ptr.To[int32](1), old: []old{empty("a"), empty("b"), empty("c"), empty("d")}, want: []string{"a", "b", "c"}},
		{name: "a limit of 0: all go", limit: ptr.To[int32](0), old: []old{empty("a"), empty("b")}, want: []string{"a", "b"}},
		{
			// The default is 10.
			name: "no limit in the spec, 11 old ReplicaSets",
			old: []old{
				empty("a"), empty("b"), empty("c"), empty("d"), empty("e"), empty("f"),
				empty("g"), empty("h"), empty("i"), empty("j"), empty("k"),
			},
			want: []string{"a"},
		},
		{
			// One that is left is not made up for by a newer one.
			name: "the oldest still has pods", limit: ptr.To[int32](1),
			old: []old{{name: "a", pods: true}, empty("b"), empty("c")}, want: []string{"b"},
		},
		{
			name: "the oldest is still scaled up", limit: ptr.To[int32](1),
			old: []old{{name: "a", scaledUp: true}, empty("b"), empty("c")}, want: []string{"b"},
		},
		{
			name: "the oldest has a change its controller has not observed", limit: ptr.To[int32](1),
			old: []old{{name: "a", notObserved: true}, empty("b"), empty("c")}, want: []string{"b"},
		},
		{
			// One that is being deleted already is not counted at all.
			name: "the oldest is being deleted", limit: ptr.To[int32](1),
			old: []old{{name: "a", beingDeleted: true}, empty("b"), empty("c")}, want: []string{"b"},
		},
		{
			name: "being deleted, and then as many as the limit", limit: ptr.To[int32](2),
			old: []old{{name: "a", beingDeleted: true}, empty("b"), empty("c")},
		},
		{
			name: "a newer one is being deleted, and the others are as many as the limit", limit: ptr.To[int32](2),
			old: []old{empty("a"), {name: "b", beingDeleted: true}, empty("c")},
		},
		{
			name: "all beyond the limit still have pods", limit: ptr.To[int32](1),
			old: []old{{name: "a", pods: true}, {name: "b", pods: true}, empty("c")},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := abortedCanary()
			c.rollout.Spec.RevisionHistoryLimit = test.limit
			var oldRSs []*appsv1.ReplicaSet
			for i, o := range test.old {
				rs := c.stableRS.DeepCopy()
				rs.Name = o.name
				rs.CreationTimestamp = metav1.NewTime(now.Add(time.Duration(i-100) * time.Hour))
				rs.Spec.Replicas = ptr.To[int32](0)
				rs.Status.Replicas, rs.Status.AvailableReplicas = 0, 0
				rs.Generation, rs.Status.ObservedGeneration = 3, 3
				if o.pods {
					rs.Status.Replicas = 1
				}
				if o.scaledUp {
					rs.Spec.Replicas = ptr.To[int32](1)
				}
				if o.notObserved {
					rs.Generation = 4
				}
				if o.beingDeleted {
					rs.DeletionTimestamp = &now
				}
				// Not in the order of their age.
				oldRSs = append([]*appsv1.ReplicaSet{rs}, oldRSs...)
			}
			var got []string
			for _, rs := range c.replicaSetsToCleanUp(oldRSs) {
				got = append(got, rs.Name)
			}
			assert.Equal(t, test.want, got)
		})
	}
}

// TestReplicasChanged: whether spec.replicas of the Rollout is another
// number than its new or its stable ReplicaSet was last sized for. The
// controller then only scales, and leaves the rest of the reconcile for the
// next pass.
func TestReplicasChanged(t *testing.T) {
	const annotation = "rollout.argoproj.io/desired-replicas"
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   bool
	}{
		{name: "both were sized for the replicas of the spec"},
		{name: "the new ReplicaSet was sized for another number", want: true, change: func(c *rolloutContext) { c.newRS.Annotations[annotation] = "5" }},
		{name: "the stable ReplicaSet was sized for another number", want: true, change: func(c *rolloutContext) { c.stableRS.Annotations[annotation] = "5" }},
		{name: "spec.replicas changed", want: true, change: func(c *rolloutContext) { c.rollout.Spec.Replicas = ptr.To[int32](12) }},
		{
			// 1 is what no spec.replicas means.
			name: "no spec.replicas, and ReplicaSets sized for 1",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Replicas = nil
				c.newRS.Annotations[annotation] = "1"
				c.stableRS.Annotations[annotation] = "1"
			},
		},
		{name: "no spec.replicas, and ReplicaSets sized for 10", want: true, change: func(c *rolloutContext) { c.rollout.Spec.Replicas = nil }},
		{
			name:   "a ReplicaSet without the annotation",
			change: func(c *rolloutContext) { delete(c.newRS.Annotations, annotation) },
		},
		{
			name:   "an annotation that is no number",
			change: func(c *rolloutContext) { c.newRS.Annotations[annotation] = "many" },
		},
		{
			// A ReplicaSet at zero is not one the Rollout is sizing.
			name: "the new ReplicaSet was sized for another number and is scaled to zero",
			change: func(c *rolloutContext) {
				c.newRS.Annotations[annotation] = "5"
				c.newRS.Spec.Replicas = ptr.To[int32](0)
			},
		},
		{
			name:   "no stable ReplicaSet",
			change: func(c *rolloutContext) { c.stableRS = nil },
		},
		{
			name: "no stable ReplicaSet, and the new one was sized for another number", want: true,
			change: func(c *rolloutContext) { c.stableRS = nil; c.newRS.Annotations[annotation] = "5" },
		},
		{
			// A ReplicaSet in between, of an update that was itself
			// replaced, keeps the number it was last sized for. It does not
			// count: nothing would ever bring its annotation up to date.
			name: "another ReplicaSet was sized for another number",
			change: func(c *rolloutContext) {
				other := c.stableRS.DeepCopy()
				other.Name = "in-between"
				other.Annotations[annotation] = "5"
				c.otherRSs = append(c.otherRSs, other)
				c.allRSs = append(c.allRSs, other)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := abortedCanary()
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, replicasChanged(c.rollout, c.newRS, c.stableRS))
		})
	}
}
