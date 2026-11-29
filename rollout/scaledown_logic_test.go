package rollout

// Tests of the decisions the rollout controller makes about the scale-down
// of old ReplicaSets, called directly with plain values. None of them needs
// a clientset, a controller or a cluster. That an old ReplicaSet is kept
// for its delay and scaled down after it on a cluster is tested in
// test/e2e.

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// routedCanary is a canary Rollout of 10 replicas with traffic routing.
func routedCanary() *v1alpha1.Rollout {
	ro, _, _ := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
	ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
	return ro
}

// oldReplicaSet is a ReplicaSet of the Rollout with all its pods available
// and, if deadline is not empty, that scale-down deadline.
func oldReplicaSet(ro *v1alpha1.Rollout, replicas int32, deadline string) *appsv1.ReplicaSet {
	rs := newReplicaSetWithStatus(ro, int(replicas), int(replicas))
	if deadline != "" {
		rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = deadline
	}
	return rs
}

// TestScaleDownDelayPlan: what the scale-down delay means for one old
// ReplicaSet in one pass. In every row a ReplicaSet inside its delay is to
// have 5 replicas, and the ReplicaSet has 3.
func TestScaleDownDelayPlan(t *testing.T) {
	now := freezeTime(t)
	in := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	blueGreen := func() *v1alpha1.Rollout { return newBlueGreenRollout("foo", 5, nil, "active", "") }
	blueGreenLimit := func(limit int32) func() *v1alpha1.Rollout {
		return func() *v1alpha1.Rollout {
			ro := blueGreen()
			ro.Spec.Strategy.BlueGreen.ScaleDownDelayRevisionLimit = ptr.To(limit)
			return ro
		}
	}
	const resync = 30 * time.Minute

	tests := []struct {
		name     string
		rollout  func() *v1alpha1.Rollout
		deadline string
		// before is the number of ReplicaSets before this one that count
		// against scaleDownDelayRevisionLimit.
		before int32
		want   scaleDownDelayPlan
	}{
		// A ReplicaSet without a deadline gets one and is kept as it is.
		{
			name: "blue-green, no deadline yet: the default delay of 30 seconds", rollout: blueGreen,
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)},
		},
		{
			name: "blue-green, no deadline yet: scaleDownDelaySeconds 10",
			rollout: func() *v1alpha1.Rollout {
				ro := blueGreen()
				ro.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](10)
				return ro
			},
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(10 * time.Second)},
		},
		{
			// What the controller does today, and upstream issue 1992: with
			// a delay of 0 the ReplicaSet is kept in this pass and gets no
			// deadline (a deadline 0 seconds away is not written), so the
			// next pass decides the same again. See
			// TestScaleDownDelayOfZeroKeepsTheReplicaSet.
			name: "blue-green, no deadline yet: scaleDownDelaySeconds 0",
			rollout: func() *v1alpha1.Rollout {
				ro := blueGreen()
				ro.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](0)
				return ro
			},
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(time.Duration(0))},
		},
		{
			name: "canary with traffic routing, no deadline yet: the default delay of 30 seconds", rollout: routedCanary,
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)},
		},
		{
			name: "canary with traffic routing, no deadline yet: scaleDownDelaySeconds 45",
			rollout: func() *v1alpha1.Rollout {
				ro := routedCanary()
				ro.Spec.Strategy.Canary.ScaleDownDelaySeconds = ptr.To[int32](45)
				return ro
			},
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(45 * time.Second)},
		},

		// scaleDownDelayRevisionLimit: no more than that many ReplicaSets
		// are kept for a delay.
		{
			name: "no deadline yet, limit 1, the first", rollout: blueGreenLimit(1),
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)},
		},
		{
			name: "no deadline yet, limit 1, one before it: scaled down at once", rollout: blueGreenLimit(1), before: 1,
			want: scaleDownDelayPlan{replicas: 0},
		},
		{
			name: "no deadline yet, limit 2, one before it", rollout: blueGreenLimit(2), before: 1,
			want: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)},
		},
		{
			name: "no deadline yet, limit 0: scaled down at once", rollout: blueGreenLimit(0),
			want: scaleDownDelayPlan{replicas: 0},
		},
		{
			name: "no deadline yet, limit 1 on a canary, one before it: scaled down at once", before: 1,
			rollout: func() *v1alpha1.Rollout {
				ro := routedCanary()
				ro.Spec.Strategy.Canary.ScaleDownDelayRevisionLimit = ptr.To[int32](1)
				return ro
			},
			want: scaleDownDelayPlan{replicas: 0},
		},
		{
			name: "deadline ahead, limit 1, the first", rollout: blueGreenLimit(1), deadline: in(20 * time.Second),
			want: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)},
		},
		{
			name: "deadline ahead, limit 1, one before it: scaled down at once", rollout: blueGreenLimit(1), deadline: in(20 * time.Second), before: 1,
			want: scaleDownDelayPlan{replicas: 0, counted: true},
		},
		{
			name: "deadline ahead, limit 2, one before it", rollout: blueGreenLimit(2), deadline: in(20 * time.Second), before: 1,
			want: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)},
		},
		{
			name: "deadline ahead, limit 0: scaled down at once", rollout: blueGreenLimit(0), deadline: in(20 * time.Second),
			want: scaleDownDelayPlan{replicas: 0, counted: true},
		},

		// A ReplicaSet with a deadline is kept until the deadline, and the
		// Rollout is looked at again then if that is before the resync.
		{
			name: "deadline 20 seconds ahead", rollout: blueGreen, deadline: in(20 * time.Second),
			want: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)},
		},
		{
			name: "deadline one second before the resync", rollout: blueGreen, deadline: in(resync - time.Second),
			want: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(resync - time.Second)},
		},
		{
			name: "deadline at the resync: the resync is in time", rollout: blueGreen, deadline: in(resync),
			want: scaleDownDelayPlan{replicas: 5, counted: true},
		},
		{
			name: "deadline two hours ahead", rollout: blueGreen, deadline: in(2 * time.Hour),
			want: scaleDownDelayPlan{replicas: 5, counted: true},
		},
		{
			name: "deadline ahead on a canary with traffic routing", rollout: routedCanary, deadline: in(20 * time.Second),
			want: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)},
		},
		{
			name: "deadline now: scaled down", rollout: blueGreen, deadline: in(0),
			want: scaleDownDelayPlan{replicas: 0, counted: true},
		},
		{
			name: "deadline one second ago: scaled down", rollout: blueGreen, deadline: in(-time.Second),
			want: scaleDownDelayPlan{replicas: 0, counted: true},
		},
		{
			name: "a deadline that cannot be read: scaled down", rollout: blueGreen, deadline: "abcd",
			want: scaleDownDelayPlan{replicas: 0, counted: true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := tc.rollout()
			rs := oldReplicaSet(ro, 3, tc.deadline)
			annotationsBefore := map[string]string{}
			for k, v := range rs.Annotations {
				annotationsBefore[k] = v
			}
			c, requests := canaryLogicContext(ro, nil, nil, rs)
			assert.Equal(t, tc.want, c.scaleDownDelayPlan(rs, tc.before, 5))
			// The plan is a decision: nothing is changed and nothing asked for.
			assert.Empty(t, *requests)
			assert.Equal(t, annotationsBefore, rs.Annotations)
			assert.Equal(t, int32(3), *rs.Spec.Replicas)
		})
	}
}

// TestScaleDownDelayHelperWithoutAWrite: what the controller does with the
// plan where it has nothing to write on the ReplicaSet: it counts the
// ReplicaSet and asks to be looked at again when the plan says so.
func TestScaleDownDelayHelperWithoutAWrite(t *testing.T) {
	now := freezeTime(t)
	in := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	tests := []struct {
		name      string
		deadline  string
		before    int32
		wantCount int32
		wantSize  int32
		want      []enqueued
	}{
		{name: "deadline ahead", deadline: in(20 * time.Second), wantCount: 1, wantSize: 5, want: []enqueued{{rollout: "foo", after: 20 * time.Second}}},
		{name: "deadline ahead, two before it", deadline: in(20 * time.Second), before: 2, wantCount: 3, wantSize: 5, want: []enqueued{{rollout: "foo", after: 20 * time.Second}}},
		{name: "deadline beyond the resync", deadline: in(2 * time.Hour), wantCount: 1, wantSize: 5},
		{name: "deadline passed", deadline: in(-time.Minute), before: 1, wantCount: 2, wantSize: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := newBlueGreenRollout("foo", 5, nil, "active", "")
			rs := oldReplicaSet(ro, 3, tc.deadline)
			c, requests := canaryLogicContext(ro, nil, nil, rs)
			count, size, err := c.scaleDownDelayHelper(rs, tc.before, 5)
			require.NoError(t, err)
			assert.Equal(t, tc.wantCount, count)
			assert.Equal(t, tc.wantSize, size)
			assert.Equal(t, tc.want, append([]enqueued(nil), *requests...))
		})
	}
	t.Run("no deadline yet, one before it and limit 1: not counted", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 5, nil, "active", "")
		ro.Spec.Strategy.BlueGreen.ScaleDownDelayRevisionLimit = ptr.To[int32](1)
		rs := oldReplicaSet(ro, 3, "")
		c, requests := canaryLogicContext(ro, nil, nil, rs)
		count, size, err := c.scaleDownDelayHelper(rs, 1, 5)
		require.NoError(t, err)
		assert.Equal(t, int32(1), count)
		assert.Equal(t, int32(0), size)
		assert.Empty(t, *requests)
	})
}

// TestScaleDownDelayOfZeroKeepsTheReplicaSet shows what the controller does
// today with scaleDownDelaySeconds: 0 on a blue-green Rollout, which is
// upstream issue 1992 and not what the field's documentation says: the old
// ReplicaSet keeps its pods, nothing is written on it, and the Rollout is
// looked at again at once, where the same is decided again.
func TestScaleDownDelayOfZeroKeepsTheReplicaSet(t *testing.T) {
	freezeTime(t)
	ro := newBlueGreenRollout("foo", 5, nil, "active", "")
	ro.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](0)
	rs := oldReplicaSet(ro, 3, "")
	c, requests := canaryLogicContext(ro, nil, nil, rs)
	for pass := 1; pass <= 3; pass++ {
		// No clientset is set: a write would end this test with a nil
		// pointer.
		count, size, err := c.scaleDownDelayHelper(rs, 0, 5)
		require.NoError(t, err)
		assert.Equal(t, int32(1), count)
		assert.Equal(t, int32(3), size, "the ReplicaSet keeps its pods")
		assert.Len(t, *requests, pass)
		assert.Equal(t, enqueued{rollout: "foo", after: 0}, (*requests)[pass-1])
		assert.NotContains(t, rs.Annotations, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
	}
}

// TestGetScaleDownRevisionLimit: how many old ReplicaSets may be kept for a
// scale-down delay.
func TestGetScaleDownRevisionLimit(t *testing.T) {
	blueGreen := newBlueGreenRollout("foo", 5, nil, "active", "")
	assert.Equal(t, int32(math.MaxInt32), GetScaleDownRevisionLimit(blueGreen), "blue-green without a limit")
	blueGreen.Spec.Strategy.BlueGreen.ScaleDownDelayRevisionLimit = ptr.To[int32](2)
	assert.Equal(t, int32(2), GetScaleDownRevisionLimit(blueGreen))
	blueGreen.Spec.Strategy.BlueGreen.ScaleDownDelayRevisionLimit = ptr.To[int32](0)
	assert.Equal(t, int32(0), GetScaleDownRevisionLimit(blueGreen), "a limit of 0 is a limit")

	canary := routedCanary()
	assert.Equal(t, int32(math.MaxInt32), GetScaleDownRevisionLimit(canary), "canary without a limit")
	canary.Spec.Strategy.Canary.ScaleDownDelayRevisionLimit = ptr.To[int32](3)
	assert.Equal(t, int32(3), GetScaleDownRevisionLimit(canary))

	assert.Equal(t, int32(math.MaxInt32), GetScaleDownRevisionLimit(&v1alpha1.Rollout{}), "no strategy")
}

// TestCanaryScaleDownBudget: how many pods the old ReplicaSets of a canary
// Rollout may lose in one pass.
func TestCanaryScaleDownBudget(t *testing.T) {
	tests := []struct {
		name string
		// replicas is spec.replicas; nil is the default of 1.
		replicas       *int32
		maxUnavailable intstr.IntOrString
		// available are the available pods of each ReplicaSet of the Rollout.
		available []int32
		want      int32
	}{
		{name: "every pod is needed", replicas: ptr.To[int32](10), maxUnavailable: intstr.FromInt(0), available: []int32{9, 1}, want: 0},
		{name: "three pods more than needed", replicas: ptr.To[int32](10), maxUnavailable: intstr.FromInt(0), available: []int32{9, 1, 3}, want: 3},
		{name: "maxUnavailable adds to it", replicas: ptr.To[int32](10), maxUnavailable: intstr.FromInt(2), available: []int32{9, 1, 3}, want: 5},
		{name: "maxUnavailable in percent", replicas: ptr.To[int32](10), maxUnavailable: intstr.FromString("30%"), available: []int32{9, 1}, want: 3},
		{name: "fewer pods than needed", replicas: ptr.To[int32](10), maxUnavailable: intstr.FromInt(1), available: []int32{4, 1}, want: -4},
		{name: "no pod available", replicas: ptr.To[int32](4), maxUnavailable: intstr.FromInt(0), available: []int32{0, 0}, want: -4},
		{name: "spec.replicas not set", maxUnavailable: intstr.FromInt(0), available: []int32{3}, want: 2},
		{name: "spec.replicas 0", replicas: ptr.To[int32](0), maxUnavailable: intstr.FromInt(1), available: []int32{3, 2}, want: 5},
		{name: "what TestCanaryRolloutScaleDownOldRsDontScaleDownTooMuch arranged", replicas: ptr.To[int32](4), maxUnavailable: intstr.FromInt(0), available: []int32{5, 5, 0}, want: 6},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), tc.maxUnavailable)
			c, _ := canaryLogicContext(ro, nil, nil)
			for _, available := range tc.available {
				// Pods that are not available do not count: each ReplicaSet
				// has two more of them.
				rs := newReplicaSetWithStatus(ro, int(available)+2, int(available))
				c.allRSs = append(c.allRSs, rs)
			}
			// A ReplicaSet that is not there any more is passed over.
			c.allRSs = append(c.allRSs, nil)
			ro.Spec.Replicas = tc.replicas
			assert.Equal(t, tc.want, c.canaryScaleDownBudget())
		})
	}
}

// TestCanaryOldReplicaSetPlans: what one pass does with the old ReplicaSets
// of a canary Rollout, the ReplicaSets that are neither the stable nor the
// new one. They are given from the newest to the oldest.
func TestCanaryOldReplicaSetPlans(t *testing.T) {
	now := freezeTime(t)
	in := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }

	// old describes an old ReplicaSet: its replicas and its deadline.
	type old struct {
		replicas int32
		deadline string
	}
	// plan is what is wanted for the ReplicaSet at that place of the list.
	type plan struct {
		of       int
		replicas int32
		delay    scaleDownDelayPlan
	}
	basic := func() *v1alpha1.Rollout {
		ro, _, _ := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
		return ro
	}
	promoted := func(change func(ro *v1alpha1.Rollout)) func() *v1alpha1.Rollout {
		return func() *v1alpha1.Rollout {
			ro := routedCanary()
			ro.Status.StableRS = ro.Status.CurrentPodHash
			if change != nil {
				change(ro)
			}
			return ro
		}
	}
	tests := []struct {
		name    string
		rollout func() *v1alpha1.Rollout
		old     []old
		// referenced is the place in the list of a ReplicaSet that the
		// weights in the status of the Rollout still name; -1 for none.
		referenced int
		budget     int32
		want       []plan
	}{
		// Without traffic routing every pod of an old ReplicaSet takes
		// requests, so they go as far as the budget allows.
		{
			name: "basic: a third version while the second is the canary", rollout: basic, referenced: -1,
			old: []old{{replicas: 1}}, budget: 1,
			want: []plan{{of: 0, replicas: 0}},
		},
		{
			name: "basic: a budget of 6 for two ReplicaSets of 5: the newer one goes first", rollout: basic, referenced: -1,
			old: []old{{replicas: 5}, {replicas: 5}}, budget: 6,
			want: []plan{{of: 0, replicas: 0}, {of: 1, replicas: 4}},
		},
		{
			name: "basic: a budget smaller than the ReplicaSet", rollout: basic, referenced: -1,
			old: []old{{replicas: 5}}, budget: 3,
			want: []plan{{of: 0, replicas: 2}},
		},
		{
			name: "basic: the budget is used up by the first", rollout: basic, referenced: -1,
			old: []old{{replicas: 5}, {replicas: 5}}, budget: 5,
			want: []plan{{of: 0, replicas: 0}},
		},
		{
			name: "basic: a budget larger than all of them", rollout: basic, referenced: -1,
			old: []old{{replicas: 2}, {replicas: 3}}, budget: 50,
			want: []plan{{of: 0, replicas: 0}, {of: 1, replicas: 0}},
		},
		{
			name: "basic: no budget", rollout: basic, referenced: -1,
			old: []old{{replicas: 5}}, budget: 0,
		},
		{
			name: "basic: a negative budget", rollout: basic, referenced: -1,
			old: []old{{replicas: 5}}, budget: -2,
		},
		{
			name: "basic: a ReplicaSet without pods is passed over", rollout: basic, referenced: -1,
			old: []old{{replicas: 0}, {replicas: 4}}, budget: 3,
			want: []plan{{of: 1, replicas: 1}},
		},
		{
			name: "basic: a deadline on the ReplicaSet makes no difference", rollout: basic, referenced: -1,
			old: []old{{replicas: 4, deadline: in(time.Hour)}}, budget: 3,
			want: []plan{{of: 0, replicas: 1}},
		},
		{
			name: "basic: what the status names is not looked at", rollout: basic, referenced: 0,
			old: []old{{replicas: 4}}, budget: 4,
			want: []plan{{of: 0, replicas: 0}},
		},

		// With traffic routing and in the middle of an update: an old
		// ReplicaSet gets no requests unless the status still names it.
		{
			name: "routed, mid-update: the ReplicaSet the weights name is left alone", rollout: routedCanary, referenced: 0,
			old: []old{{replicas: 5}}, budget: 5,
		},
		{
			name: "routed, mid-update: a ReplicaSet nothing names goes to 0", rollout: routedCanary, referenced: -1,
			old: []old{{replicas: 5}}, budget: 5,
			want: []plan{{of: 0, replicas: 0}},
		},
		{
			name: "routed, mid-update: the named one is left, the other goes", rollout: routedCanary, referenced: 0,
			old: []old{{replicas: 5}, {replicas: 3}}, budget: 5,
			want: []plan{{of: 1, replicas: 0}},
		},
		{
			// The budget decides whether a ReplicaSet is looked at, not how
			// far it goes down.
			name: "routed, mid-update: a budget of 1 takes the whole ReplicaSet, and then no other", rollout: routedCanary, referenced: -1,
			old: []old{{replicas: 5}, {replicas: 3}}, budget: 1,
			want: []plan{{of: 0, replicas: 0}},
		},
		{
			name: "routed, mid-update: no budget", rollout: routedCanary, referenced: -1,
			old: []old{{replicas: 5}}, budget: 0,
		},
		{
			name: "routed, mid-update: a ReplicaSet with a deadline is kept until then", rollout: routedCanary, referenced: -1,
			old: []old{{replicas: 5, deadline: in(20 * time.Second)}}, budget: 5,
			want: []plan{{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)}}},
		},

		// With traffic routing and fully promoted: an old ReplicaSet is the
		// stable one of before, and is kept for the scale-down delay.
		{
			name: "routed, promoted: the old ReplicaSet gets a deadline and keeps its pods", rollout: promoted(nil), referenced: -1,
			old: []old{{replicas: 5}}, budget: 5,
			want: []plan{{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, addDeadline: ptr.To(30 * time.Second)}}},
		},
		{
			name: "routed, promoted: inside its delay it keeps its pods", rollout: promoted(nil), referenced: -1,
			old: []old{{replicas: 5, deadline: in(20 * time.Second)}}, budget: 5,
			want: []plan{{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(20 * time.Second)}}},
		},
		{
			name: "routed, promoted: after its deadline it goes to 0", rollout: promoted(nil), referenced: -1,
			old: []old{{replicas: 5, deadline: in(-time.Second)}}, budget: 5,
			want: []plan{{of: 0, replicas: 0, delay: scaleDownDelayPlan{counted: true}}},
		},
		{
			name: "routed, promoted, dynamicStableScale: it goes to 0 at once", referenced: -1,
			rollout: promoted(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.DynamicStableScale = true }),
			old:     []old{{replicas: 5}, {replicas: 2, deadline: in(time.Hour)}}, budget: 50,
			want: []plan{{of: 0, replicas: 0}, {of: 1, replicas: 0}},
		},
		{
			name: "routed, promoted: a ReplicaSet that is kept uses no budget", rollout: promoted(nil), referenced: -1,
			old: []old{{replicas: 5}, {replicas: 3}}, budget: 1,
			want: []plan{
				{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, addDeadline: ptr.To(30 * time.Second)}},
				{of: 1, replicas: 3, delay: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)}},
			},
		},
		{
			name: "routed, promoted, scaleDownDelayRevisionLimit 1: the second goes to 0", referenced: -1,
			rollout: promoted(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.ScaleDownDelayRevisionLimit = ptr.To[int32](1) }),
			old:     []old{{replicas: 5}, {replicas: 3}}, budget: 50,
			want: []plan{
				{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, addDeadline: ptr.To(30 * time.Second)}},
				{of: 1, replicas: 0},
			},
		},
		{
			name: "routed, promoted, scaleDownDelayRevisionLimit 2: the third goes to 0", referenced: -1,
			rollout: promoted(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.ScaleDownDelayRevisionLimit = ptr.To[int32](2) }),
			old:     []old{{replicas: 5, deadline: in(time.Minute)}, {replicas: 3}, {replicas: 2, deadline: in(time.Minute)}}, budget: 50,
			want: []plan{
				{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, requeueAfter: ptr.To(time.Minute)}},
				{of: 1, replicas: 3, delay: scaleDownDelayPlan{replicas: 3, counted: true, addDeadline: ptr.To(30 * time.Second)}},
				{of: 2, replicas: 0, delay: scaleDownDelayPlan{counted: true}},
			},
		},
		{
			name: "routed, promoted: the ReplicaSet the weights name is left alone", rollout: promoted(nil), referenced: 1,
			old: []old{{replicas: 5}, {replicas: 3}}, budget: 50,
			want: []plan{{of: 0, replicas: 5, delay: scaleDownDelayPlan{replicas: 5, counted: true, addDeadline: ptr.To(30 * time.Second)}}},
		},
		{
			name: "routed, promoted: no budget", rollout: promoted(nil), referenced: -1,
			old: []old{{replicas: 5}}, budget: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := tc.rollout()
			// Each old ReplicaSet is of a version of its own.
			var oldRSs []*appsv1.ReplicaSet
			version := ro
			for _, o := range tc.old {
				version = bumpVersion(version)
				oldRSs = append(oldRSs, oldReplicaSet(version, o.replicas, o.deadline))
			}
			if tc.referenced >= 0 {
				ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{
					PodTemplateHash: oldRSs[tc.referenced].Labels[v1alpha1.DefaultRolloutUniqueLabelKey],
				}}
			}
			c, requests := canaryLogicContext(ro, nil, nil, oldRSs...)

			var got []plan
			for _, p := range c.canaryOldReplicaSetPlans(oldRSs, tc.budget) {
				place := -1
				for i, rs := range oldRSs {
					if rs == p.rs {
						place = i
					}
				}
				got = append(got, plan{of: place, replicas: p.replicas, delay: p.delay})
			}
			assert.Equal(t, tc.want, got)
			// The plans are a decision: nothing is changed or asked for.
			assert.Empty(t, *requests)
			for i, o := range tc.old {
				assert.Equal(t, o.replicas, *oldRSs[i].Spec.Replicas)
			}
		})
	}
}

// TestNeedsTargetGroupVerification: whether the stable target group of an
// ALB canary has to be verified before its old ReplicaSets may get a
// scale-down deadline.
func TestNeedsTargetGroupVerification(t *testing.T) {
	now := freezeTime(t)
	deadline := now.Add(time.Minute).UTC().Format(time.RFC3339)
	alb := func() *v1alpha1.Rollout {
		ro := routedCanary()
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: "main"}}
		return ro
	}
	type old struct {
		replicas int32
		deadline string
	}
	tests := []struct {
		name    string
		rollout func() *v1alpha1.Rollout
		old     []old
		want    bool
	}{
		{name: "ALB: an old ReplicaSet with pods and no deadline", rollout: alb, old: []old{{replicas: 3}}, want: true},
		{name: "ALB: no old ReplicaSet", rollout: alb},
		{name: "ALB: the old ReplicaSet has no pods", rollout: alb, old: []old{{replicas: 0}}},
		{name: "ALB: the old ReplicaSet has a deadline already", rollout: alb, old: []old{{replicas: 3, deadline: deadline}}},
		{name: "ALB: a deadline that has passed is a deadline", rollout: alb, old: []old{{replicas: 3, deadline: now.Add(-time.Minute).UTC().Format(time.RFC3339)}}},
		{name: "ALB: one with a deadline, one without pods", rollout: alb, old: []old{{replicas: 3, deadline: deadline}, {replicas: 0}}},
		{name: "ALB: one with a deadline, then one with pods and none", rollout: alb, old: []old{{replicas: 3, deadline: deadline}, {replicas: 0}, {replicas: 1}}, want: true},
		{name: "another traffic router", rollout: routedCanary, old: []old{{replicas: 3}}},
		{
			name: "a canary without traffic routing", old: []old{{replicas: 3}},
			rollout: func() *v1alpha1.Rollout {
				ro := routedCanary()
				ro.Spec.Strategy.Canary.TrafficRouting = nil
				return ro
			},
		},
		{
			name: "blue-green", old: []old{{replicas: 3}},
			rollout: func() *v1alpha1.Rollout { return newBlueGreenRollout("foo", 5, nil, "active", "") },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro := tc.rollout()
			var oldRSs []*appsv1.ReplicaSet
			version := ro
			for _, o := range tc.old {
				version = bumpVersion(version)
				oldRSs = append(oldRSs, oldReplicaSet(version, o.replicas, o.deadline))
			}
			assert.Equal(t, tc.want, needsTargetGroupVerification(ro, oldRSs))
		})
	}
}
