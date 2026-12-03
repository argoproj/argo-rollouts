package rollout

// Tests of the decisions the rollout controller makes about the ReplicaSets
// of a Rollout, called directly with plain values. None of them needs a
// clientset, a controller or a cluster.

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/dynamic/dynamiclister"
	appslisters "k8s.io/client-go/listers/apps/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/istio"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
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

// TestReplicaSetsToCleanUpCreatedInTheSameSecond: What the code does. Old
// ReplicaSets are ordered by creationTimestamp, which has whole seconds, and
// those of the same second by name; their revision is not looked at. Of two
// versions made in the same second, the newer is deleted for the revision
// history limit when its name sorts first, and the older is kept. A
// Deployment's controller orders by revision. Seen on a cluster in
// TestRolloutRevisionHistoryLimit (fork run 46602831552, two of 26 runs).
func TestReplicaSetsToCleanUpCreatedInTheSameSecond(t *testing.T) {
	now := freezeTime(t)
	second := metav1.NewTime(now.Add(-time.Hour).Truncate(time.Second))
	tests := []struct {
		name                 string
		olderName, newerName string
		want                 []string
	}{
		{name: "the newer sorts first by name: the newer goes", olderName: "rollout-zzz", newerName: "rollout-aaa", want: []string{"rollout-aaa"}},
		{name: "the older sorts first by name: the older goes", olderName: "rollout-aaa", newerName: "rollout-zzz", want: []string{"rollout-aaa"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := abortedCanary()
			c.rollout.Spec.RevisionHistoryLimit = ptr.To[int32](1)
			made := func(name, revision string) *appsv1.ReplicaSet {
				rs := c.stableRS.DeepCopy()
				rs.Name = name
				rs.CreationTimestamp = second
				rs.Annotations = map[string]string{annotations.RevisionAnnotation: revision}
				rs.Spec.Replicas = ptr.To[int32](0)
				rs.Status.Replicas, rs.Status.AvailableReplicas = 0, 0
				rs.Generation, rs.Status.ObservedGeneration = 3, 3
				return rs
			}
			older, newer := made(test.olderName, "2"), made(test.newerName, "3")
			var got []string
			for _, rs := range c.replicaSetsToCleanUp([]*appsv1.ReplicaSet{newer, older}) {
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

// TestScalingEventIsAboutTheNewAndTheStableReplicaSet: a ReplicaSet in
// between, of an update that was itself replaced, keeps the number it was
// last sized for. It does not make a pass a scaling pass: nothing would ever
// bring its annotation up to date, and the Rollout would do nothing but
// scale from then on.
func TestScalingEventIsAboutTheNewAndTheStableReplicaSet(t *testing.T) {
	const annotation = "rollout.argoproj.io/desired-replicas"
	c := abortedCanary()
	inBetween := c.stableRS.DeepCopy()
	inBetween.Name = "in-between"
	inBetween.Annotations[annotation] = "5"
	c.otherRSs = []*appsv1.ReplicaSet{inBetween}
	c.olderRSs = []*appsv1.ReplicaSet{c.stableRS, inBetween}
	c.allRSs = []*appsv1.ReplicaSet{c.stableRS, inBetween, c.newRS}

	// The context has no client: the new ReplicaSet has the revision and
	// the annotations it is to have, so there is nothing to write.
	scaling, err := c.isScalingEvent()
	require.NoError(t, err)
	assert.False(t, scaling)

	// The same number on the stable ReplicaSet does.
	c.stableRS.Annotations[annotation] = "5"
	scaling, err = c.isScalingEvent()
	require.NoError(t, err)
	assert.True(t, scaling)
}

// failingServices is a lister of Services whose every read fails.
type failingServices struct{ err error }

func (f failingServices) List(labels.Selector) ([]*corev1.Service, error)    { return nil, f.err }
func (f failingServices) Services(string) corelisters.ServiceNamespaceLister { return f }
func (f failingServices) Get(string) (*corev1.Service, error)                { return nil, f.err }

// failingDestinationRules is a lister of DestinationRules whose every read
// fails.
type failingDestinationRules struct{ err error }

func (f failingDestinationRules) List(labels.Selector) ([]*unstructured.Unstructured, error) {
	return nil, f.err
}
func (f failingDestinationRules) Get(string) (*unstructured.Unstructured, error) { return nil, f.err }
func (f failingDestinationRules) Namespace(string) dynamiclister.NamespaceLister { return f }

// TestReplicaSetIsReferenced: whether something still points at a
// ReplicaSet, so that it must not be scaled down: the status of the Rollout,
// one of its Services, or a subset of its Istio DestinationRule. Services
// and DestinationRules are in listers over stores in memory.
func TestReplicaSetIsReferenced(t *testing.T) {
	const hash = "the-hash"
	selecting := func(name, selects string) *corev1.Service {
		svc := &corev1.Service{}
		svc.Name, svc.Namespace = name, metav1.NamespaceDefault
		svc.Spec.Selector = map[string]string{"app": "x"}
		if selects != "" {
			svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = selects
		}
		return svc
	}
	destinationRule := func(subsets ...any) *unstructured.Unstructured {
		rule := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": istioutil.GetIstioDestinationRuleGVR().GroupVersion().String(),
			"kind":       "DestinationRule",
			"metadata":   map[string]any{"name": "rule", "namespace": metav1.NamespaceDefault},
			"spec":       map[string]any{"host": "x"},
		}}
		if subsets != nil {
			_ = unstructured.SetNestedSlice(rule.Object, subsets, "spec", "subsets")
		}
		return rule
	}
	subset := func(name, hash string) any {
		s := map[string]any{"name": name}
		if hash != "" {
			s["labels"] = map[string]any{v1alpha1.DefaultRolloutUniqueLabelKey: hash}
		}
		return s
	}
	type world struct {
		rollout  *v1alpha1.Rollout
		services []*corev1.Service
		// rules are the DestinationRules of the cluster; noIstio is a
		// controller that has no Istio to look at.
		rules   []*unstructured.Unstructured
		noIstio bool
		// servicesFail and rulesFail make every read of that kind fail.
		servicesFail, rulesFail bool
	}
	canary := func(change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
		ro := analysisLogicRollout()
		ro.Spec.Strategy.Canary.CanaryService, ro.Spec.Strategy.Canary.StableService = "canary", "stable"
		ro.Status.StableRS, ro.Status.CurrentPodHash = "stable-hash", "current-hash"
		if change != nil {
			change(ro)
		}
		return ro
	}
	blueGreen := func(change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
		ro := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		ro.Status.StableRS, ro.Status.CurrentPodHash = "stable-hash", "current-hash"
		if change != nil {
			change(ro)
		}
		return ro
	}
	withRule := func(ro *v1alpha1.Rollout) {
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{
			VirtualService:  &v1alpha1.IstioVirtualService{Name: "vsvc"},
			DestinationRule: &v1alpha1.IstioDestinationRule{Name: "rule", CanarySubsetName: "canary", StableSubsetName: "stable"},
		}}
	}
	others := []*corev1.Service{selecting("canary", "current-hash"), selecting("stable", "stable-hash"), selecting("active", "stable-hash"), selecting("preview", "current-hash")}
	tests := []struct {
		name string
		world
		// rsHash is the hash of the ReplicaSet that is asked about; "the-hash"
		// when not given.
		noHash bool
		want   bool
	}{
		{name: "nothing points at it", world: world{rollout: canary(nil), services: others}},
		{name: "a ReplicaSet without a hash", world: world{rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.StableRS = "" })}, noHash: true},

		{name: "the stable ReplicaSet of the status", world: world{rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.StableRS = hash })}, want: true},
		{name: "the current ReplicaSet of the status", world: world{rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.CurrentPodHash = hash })}, want: true},
		{name: "the active selector of the status", world: world{rollout: blueGreen(func(ro *v1alpha1.Rollout) { ro.Status.BlueGreen.ActiveSelector = hash })}, want: true},
		{name: "the preview selector of the status", world: world{rollout: blueGreen(func(ro *v1alpha1.Rollout) { ro.Status.BlueGreen.PreviewSelector = hash })}, want: true},
		{
			name: "the canary of the recorded weights", want: true,
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{PodTemplateHash: hash}}
			})},
		},
		{
			name: "the stable of the recorded weights", want: true,
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Stable: v1alpha1.WeightDestination{PodTemplateHash: hash}}
			})},
		},
		{
			name: "recorded weights that name others",
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{PodTemplateHash: "current-hash"}}
			}), services: others},
		},

		{name: "the canary Service selects it", world: world{rollout: canary(nil), services: []*corev1.Service{selecting("canary", hash), selecting("stable", "stable-hash")}}, want: true},
		{name: "the stable Service selects it", world: world{rollout: canary(nil), services: []*corev1.Service{selecting("canary", "current-hash"), selecting("stable", hash)}}, want: true},
		{name: "the active Service selects it", world: world{rollout: blueGreen(nil), services: []*corev1.Service{selecting("active", hash), selecting("preview", "current-hash")}}, want: true},
		{name: "the preview Service selects it", world: world{rollout: blueGreen(nil), services: []*corev1.Service{selecting("active", "stable-hash"), selecting("preview", hash)}}, want: true},
		{name: "a Service of another Rollout selects it", world: world{rollout: canary(nil), services: append([]*corev1.Service{selecting("someone-elses", hash)}, others...)}},
		{name: "the Services select no hash", world: world{rollout: canary(nil), services: []*corev1.Service{selecting("canary", ""), selecting("stable", "")}}},
		{name: "the Services do not exist", world: world{rollout: canary(nil)}},
		{
			name: "the Rollout names no Services",
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.CanaryService, ro.Spec.Strategy.Canary.StableService = "", ""
			}), services: []*corev1.Service{selecting("", hash)}},
		},
		{
			// When it cannot be found out, the ReplicaSet is left alone.
			name: "the Services cannot be read", world: world{rollout: canary(nil), servicesFail: true}, want: true,
		},

		{
			// Traffic routing that is not Istio's has no DestinationRule
			// to look at.
			name: "traffic routing without Istio",
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
			}), services: others, rules: []*unstructured.Unstructured{destinationRule(subset("canary", hash))}},
		},
		{name: "a subset of the DestinationRule has its hash", want: true, world: world{rollout: canary(withRule), services: others,
			rules: []*unstructured.Unstructured{destinationRule(subset("stable", "stable-hash"), subset("canary", hash))}}},
		{name: "the subsets have other hashes", world: world{rollout: canary(withRule), services: others,
			rules: []*unstructured.Unstructured{destinationRule(subset("stable", "stable-hash"), subset("canary", "current-hash"))}}},
		{name: "a subset without labels", world: world{rollout: canary(withRule), services: others,
			rules: []*unstructured.Unstructured{destinationRule(subset("stable", ""), subset("canary", ""))}}},
		{name: "a DestinationRule without subsets", world: world{rollout: canary(withRule), services: others, rules: []*unstructured.Unstructured{destinationRule()}}},
		{name: "the DestinationRule does not exist", world: world{rollout: canary(withRule), services: others}},
		{
			name: "the Rollout names no DestinationRule",
			world: world{rollout: canary(func(ro *v1alpha1.Rollout) {
				withRule(ro)
				ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule = nil
			}), services: others, rules: []*unstructured.Unstructured{destinationRule(subset("canary", hash))}},
		},
		{
			name:  "a Rollout without traffic routing",
			world: world{rollout: canary(nil), services: others, rules: []*unstructured.Unstructured{destinationRule(subset("canary", hash))}},
		},
		{
			name:  "a controller without Istio",
			world: world{rollout: canary(withRule), services: others, noIstio: true},
		},
		{name: "the DestinationRule cannot be read", world: world{rollout: canary(withRule), services: others, rulesFail: true}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := analysisLogicContext(t, test.rollout)
			serviceStore := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
			for _, svc := range test.services {
				assert.NoError(t, serviceStore.Add(svc))
			}
			c.servicesLister = corelisters.NewServiceLister(serviceStore)
			if test.servicesFail {
				c.servicesLister = failingServices{errors.New("the cache is not there")}
			}
			if !test.noIstio {
				ruleStore := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
				for _, rule := range test.rules {
					assert.NoError(t, ruleStore.Add(rule))
				}
				c.IstioController = &istio.IstioController{DestinationRuleLister: dynamiclister.New(ruleStore, istioutil.GetIstioDestinationRuleGVR())}
				if test.rulesFail {
					c.IstioController.DestinationRuleLister = failingDestinationRules{errors.New("the cache is not there")}
				}
			}
			rs := &appsv1.ReplicaSet{}
			if !test.noHash {
				rs.Labels = map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}
			}
			assert.Equal(t, test.want, c.isReplicaSetReferenced(rs))
		})
	}
}

// TestMigratedDeploymentScale: the size of the Deployment that a Rollout
// takes its pod template from, while the Rollout takes over its pods with
// workloadRef.scaleDown: progressively.
func TestMigratedDeploymentScale(t *testing.T) {
	type state struct {
		scaleDown string
		noRef     bool
		// revision of the new ReplicaSet.
		revision string
		phase    v1alpha1.RolloutPhase
		// replicas is spec.replicas; -1 is not set.
		replicas int32
		ready    int32
		// rsSize is what the new ReplicaSet has, wanted what it is sized for
		// in this pass.
		rsSize, wanted int32
	}
	taking := state{scaleDown: v1alpha1.ScaleDownProgressively, revision: "1", phase: v1alpha1.RolloutPhaseProgressing, replicas: 5, ready: 2, rsSize: 5, wanted: 5}
	with := func(change func(s *state)) state {
		s := taking
		change(&s)
		return s
	}
	tests := []struct {
		name string
		state
		want  int32
		leave bool
	}{
		{name: "2 of 5 pods of the Rollout are ready: the Deployment keeps the other 3", state: taking, want: 3},
		{name: "all 5 are ready: none", state: with(func(s *state) { s.ready = 5 }), want: 0},
		{name: "more are ready than are wanted: below zero, which is none", state: with(func(s *state) { s.ready = 7 }), want: -2},
		{name: "none is ready yet: the Deployment is left as it is", state: with(func(s *state) { s.ready = 0 }), leave: true},
		{
			name:  "none is ready and the Rollout's ReplicaSet is being scaled down: the Deployment gets all 5 back",
			state: with(func(s *state) { s.ready, s.rsSize, s.wanted = 0, 5, 0 }), want: 5,
		},
		{
			name:  "none is ready and the Rollout's ReplicaSet is being scaled up: left as it is",
			state: with(func(s *state) { s.ready, s.rsSize, s.wanted = 0, 2, 5 }), leave: true,
		},
		{name: "the Rollout is Healthy: none", state: with(func(s *state) { s.phase = v1alpha1.RolloutPhaseHealthy }), want: 0},
		{name: "Healthy with no pod ready in its status: none all the same", state: with(func(s *state) { s.phase, s.ready = v1alpha1.RolloutPhaseHealthy, 0 }), want: 0},
		{name: "spec.replicas not set, not Healthy: left as it is", state: with(func(s *state) { s.replicas = -1 }), leave: true},
		{name: "spec.replicas not set, Healthy: none", state: with(func(s *state) { s.replicas, s.phase = -1, v1alpha1.RolloutPhaseHealthy }), want: 0},
		{name: "Paused counts as not Healthy", state: with(func(s *state) { s.phase = v1alpha1.RolloutPhasePaused }), want: 3},
		{name: "Degraded counts as not Healthy", state: with(func(s *state) { s.phase = v1alpha1.RolloutPhaseDegraded }), want: 3},
		// Only the first revision of the Rollout takes the Deployment's pods over.
		{name: "revision 2: left as it is", state: with(func(s *state) { s.revision = "2" }), leave: true},
		{name: "revision 2 and Healthy: left as it is", state: with(func(s *state) { s.revision, s.phase = "2", v1alpha1.RolloutPhaseHealthy }), leave: true},
		{name: "scaleDown: onsuccess is not this", state: with(func(s *state) { s.scaleDown = v1alpha1.ScaleDownOnSuccess }), leave: true},
		{name: "scaleDown: never", state: with(func(s *state) { s.scaleDown = v1alpha1.ScaleDownNever }), leave: true},
		{name: "scaleDown not set", state: with(func(s *state) { s.scaleDown = "" }), leave: true},
		{name: "a Rollout with a template of its own", state: with(func(s *state) { s.noRef = true }), leave: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := newCanaryRollout("foo", 5, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
			newRS := newReplicaSetWithStatus(ro, int(tc.rsSize), int(tc.ready))
			newRS.Annotations[annotations.RevisionAnnotation] = tc.revision
			if !tc.noRef {
				ro.Spec.WorkloadRef = &v1alpha1.ObjectRef{APIVersion: "apps/v1", Kind: "Deployment", Name: "workload", ScaleDown: tc.scaleDown}
			}
			ro.Spec.Replicas = nil
			if tc.replicas >= 0 {
				ro.Spec.Replicas = ptr.To(tc.replicas)
			}
			ro.Status.Phase, ro.Status.ReadyReplicas = tc.phase, tc.ready
			c, _ := canaryLogicContext(ro, newRS, nil)
			target, ok := c.migratedDeploymentScale(tc.wanted)
			assert.Equal(t, !tc.leave, ok)
			assert.Equal(t, tc.want, target)
		})
	}

	// What the Deployment is given for a target.
	assert.Equal(t, int32(3), deploymentReplicasFor(3))
	assert.Equal(t, int32(0), deploymentReplicasFor(0))
	assert.Equal(t, int32(0), deploymentReplicasFor(-2))
}

// TestOwnReplicaSetsAreReturnedAsCopies: the ReplicaSets of a Rollout that a
// pass works on are copies of the ones in the controller's cache, so that
// what the pass changes on them is not changed in the cache, which other
// passes read. The ReplicaSets here are the Rollout's own already: nothing
// is adopted or released, which would be writes.
func TestOwnReplicaSetsAreReturnedAsCopies(t *testing.T) {
	ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	own := newReplicaSetWithStatus(ro, 3, 3)
	other := newCanaryRollout("other", 3, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	other.UID = "another-uid"
	other.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"app": "other"}}
	other.Spec.Template.Labels = map[string]string{"app": "other"}
	foreign := newReplicaSetWithStatus(other, 2, 2)
	elsewhere := own.DeepCopy()
	elsewhere.Namespace = "elsewhere"

	store := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	for _, rs := range []*appsv1.ReplicaSet{own, foreign, elsewhere} {
		assert.NoError(t, store.Add(rs))
	}
	c := &Controller{reconcilerBase: reconcilerBase{replicaSetLister: appslisters.NewReplicaSetLister(store)}}

	got, err := c.getReplicaSetsForRollouts(ro)
	assert.NoError(t, err)
	if assert.Len(t, got, 1, "its own, not that of another Rollout or of another namespace") {
		assert.Equal(t, own, got[0])
		assert.NotSame(t, own, got[0])
		got[0].Annotations["changed"] = "by a pass"
		got[0].Spec.Replicas = ptr.To[int32](0)
		assert.NotContains(t, own.Annotations, "changed")
		assert.Equal(t, int32(3), *own.Spec.Replicas)
	}

	t.Run("a selector that is not a selector", func(t *testing.T) {
		broken := ro.DeepCopy()
		broken.Spec.Selector = &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{Key: "app", Operator: "Sometimes"}}}
		got, err := c.getReplicaSetsForRollouts(broken)
		assert.ErrorContains(t, err, "rollout default/foo has invalid label selector")
		assert.Nil(t, got)
	})
}
