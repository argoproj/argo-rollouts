package rollout

// Tests of the decisions the rollout controller makes about the pause of a
// blue-green Rollout before its promotion, called directly with plain
// values. None of them needs a clientset, a controller or a cluster. What
// the controller does with these decisions on a cluster is tested in
// test/e2e.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// blueGreenBeforePromotion is a blue-green Rollout of one replica at
// revision 2 whose new ReplicaSet has its pod available and whose active
// Service still selects the stable ReplicaSet, of revision 1. The Rollout
// asks for a pause before promotion (autoPromotionEnabled: false).
func blueGreenBeforePromotion() (c *rolloutContext, requests *[]enqueued, activeSvc *corev1.Service) {
	r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	ro := bumpVersion(r1)
	ro.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)
	stableRS := newReplicaSetWithStatus(r1, 1, 1)
	newRS := newReplicaSetWithStatus(ro, 1, 1)
	stableHash := stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	ro.Status.StableRS = stableHash
	ro.Status.BlueGreen.ActiveSelector = stableHash
	c, requests = canaryLogicContext(ro, newRS, stableRS)
	c.allRSs = []*appsv1.ReplicaSet{stableRS, newRS}
	c.olderRSs = []*appsv1.ReplicaSet{stableRS}
	activeSvc = newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: stableHash}, ro)
	return c, requests, activeSvc
}

// TestBlueGreenPause: whether the controller pauses a blue-green Rollout
// before its promotion, ends that pause, or leaves things as they are, and
// when it asks to be looked at again for a pause that ends by itself.
func TestBlueGreenPause(t *testing.T) {
	now := freezeTime(t)
	pausedSinceFor := func(ago time.Duration) func(c *rolloutContext, activeSvc *corev1.Service) {
		return func(c *rolloutContext, activeSvc *corev1.Service) {
			c.rollout.Status.ControllerPause = true
			c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-ago))
		}
	}
	autoPromoteAfter := func(seconds int32, then func(c *rolloutContext, activeSvc *corev1.Service)) func(c *rolloutContext, activeSvc *corev1.Service) {
		return func(c *rolloutContext, activeSvc *corev1.Service) {
			c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
			c.rollout.Spec.Strategy.BlueGreen.AutoPromotionSeconds = seconds
			if then != nil {
				then(c, activeSvc)
			}
		}
	}
	withPrePromotionRun := func(phase v1alpha1.AnalysisPhase) func(c *rolloutContext, activeSvc *corev1.Service) {
		return func(c *rolloutContext, activeSvc *corev1.Service) {
			c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
			if phase != "" {
				c.currentArs.BlueGreenPrePromotion = &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: phase}}
			}
		}
	}
	const (
		nothing = ""
		pause   = "pause"
		end     = "end the pause"
	)
	tests := []struct {
		name   string
		change func(c *rolloutContext, activeSvc *corev1.Service)
		want   string
		again  []enqueued
	}{
		{name: "the new ReplicaSet is ready and a pause is asked for", want: pause},
		{
			name:   "the new ReplicaSet has no available pod yet",
			change: func(c *rolloutContext, activeSvc *corev1.Service) { c.newRS.Status.AvailableReplicas = 0 },
			want:   nothing,
		},
		{
			name:   "aborted",
			change: func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Status.Abort = true },
			want:   nothing,
		},
		{
			name:   "spec.paused",
			change: func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Spec.Paused = true },
			want:   nothing,
		},
		{
			name: "paused for an inconclusive analysis",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)
			},
			want: nothing,
		},
		{name: "paused, and nobody has promoted", change: pausedSinceFor(time.Hour), want: nothing},
		{
			// controllerPause stays set when someone promotes a Rollout
			// that the controller has paused; the pause condition is gone.
			// Nothing is to be done about the pause: the promotion follows
			// from this state elsewhere.
			name:   "someone has promoted",
			change: func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Status.ControllerPause = true },
			want:   nothing,
		},

		{
			name: "no pause is asked for",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
			},
			want: end,
		},
		{
			name: "auto-promotion is on, explicitly",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(true)
			},
			want: end,
		},
		{name: "auto-promotion after 10 seconds, not paused yet", change: autoPromoteAfter(10, nil), want: pause},
		{
			name: "auto-promotion after 10 seconds, paused since now", change: autoPromoteAfter(10, pausedSinceFor(0)), want: nothing,
			again: []enqueued{{rollout: "foo", after: 10 * time.Second}},
		},
		{
			name: "auto-promotion after 10 seconds, paused 4 seconds ago", change: autoPromoteAfter(10, pausedSinceFor(4*time.Second)), want: nothing,
			again: []enqueued{{rollout: "foo", after: 6 * time.Second}},
		},
		{name: "auto-promotion after 10 seconds, paused 10 seconds ago", change: autoPromoteAfter(10, pausedSinceFor(10*time.Second)), want: nothing},
		{name: "auto-promotion after 10 seconds, paused 11 seconds ago", change: autoPromoteAfter(10, pausedSinceFor(11*time.Second)), want: end},
		{
			name: "auto-promotion after 10 seconds, paused 11 seconds ago, with spec.paused",
			change: autoPromoteAfter(10, func(c *rolloutContext, activeSvc *corev1.Service) {
				pausedSinceFor(11*time.Second)(c, activeSvc)
				c.rollout.Spec.Paused = true
			}),
			want: nothing,
		},
		{
			// Its pre-promotion run turned out inconclusive while it waited.
			name: "auto-promotion after 10 seconds, paused 11 seconds ago, and paused for an inconclusive analysis too",
			change: autoPromoteAfter(10, func(c *rolloutContext, activeSvc *corev1.Service) {
				pausedSinceFor(11*time.Second)(c, activeSvc)
				c.rollout.Status.PauseConditions = append(c.rollout.Status.PauseConditions,
					pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)...)
			}),
			want: nothing,
		},
		{
			// The resync of the informers, every 30 minutes here, comes
			// before the pause is over.
			name: "auto-promotion after an hour, paused since now", change: autoPromoteAfter(3600, pausedSinceFor(0)), want: nothing,
		},
		{
			name: "auto-promotion after 10 seconds, with auto-promotion switched off",
			change: autoPromoteAfter(10, func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)
				pausedSinceFor(11*time.Second)(c, activeSvc)
			}),
			want: nothing,
		},

		{name: "a pre-promotion analysis that has no run yet", change: withPrePromotionRun(""), want: nothing},
		{name: "a pre-promotion analysis that is running", change: withPrePromotionRun(v1alpha1.AnalysisPhaseRunning), want: nothing},
		{name: "a pre-promotion analysis that has failed", change: withPrePromotionRun(v1alpha1.AnalysisPhaseFailed), want: nothing},
		{name: "a pre-promotion analysis that is successful", change: withPrePromotionRun(v1alpha1.AnalysisPhaseSuccessful), want: pause},

		{
			name: "the active Service selects the new ReplicaSet already",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				activeSvc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			},
			want: end,
		},
		{
			name: "the active Service selects no ReplicaSet",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				delete(activeSvc.Spec.Selector, v1alpha1.DefaultRolloutUniqueLabelKey)
			},
			want: end,
		},
		{
			name:   "a full promotion",
			change: func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Status.PromoteFull = true },
			want:   end,
		},
		{
			name: "the new ReplicaSet is the stable one",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Status.StableRS = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			},
			want: end,
		},
		{
			name: "a rollback to a ReplicaSet that is still within its scale-down delay",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
				c.newRSWithinDelay = true
			},
			want: end,
		},
		{
			name: "a rollback to a ReplicaSet whose scale-down delay is over",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
			},
			want: pause,
		},
		{
			name: "the preview checkpoint is passed",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
			},
			want: end,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, requests, activeSvc := blueGreenBeforePromotion()
			if test.change != nil {
				test.change(c, activeSvc)
			}
			c.reconcileBlueGreenPause(activeSvc, nil)
			got := nothing
			switch {
			case len(c.pauseContext.addPauseReasons) > 0:
				assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonBlueGreenPause}, c.pauseContext.addPauseReasons)
				assert.Empty(t, c.pauseContext.removePauseReasons)
				got = pause
			case len(c.pauseContext.removePauseReasons) > 0:
				assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonBlueGreenPause}, c.pauseContext.removePauseReasons)
				got = end
			}
			assert.Equal(t, test.want, got)
			assert.False(t, c.pauseContext.addAbort)
			assert.False(t, c.pauseContext.clearPauseConditions)
			assert.Equal(t, test.again, *requests)
		})
	}
}

// TestScaleUpPreviewCheckPoint: status.blueGreen.scaleUpPreviewCheckPoint of
// a Rollout with previewReplicaCount. It becomes true once the pause before
// promotion is over and the new ReplicaSet has previewReplicaCount pods
// available, and then stays true; from then on the new ReplicaSet is scaled
// to its full size.
func TestScaleUpPreviewCheckPoint(t *testing.T) {
	freezeTime(t)
	promoted := func(c *rolloutContext) { c.rollout.Status.ControllerPause = true }
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   bool
	}{
		{
			name:   "no previewReplicaCount",
			change: func(c *rolloutContext) { promoted(c); c.rollout.Spec.Strategy.BlueGreen.PreviewReplicaCount = nil },
		},
		{name: "the pause is not noted yet"},
		{
			name: "paused",
			change: func(c *rolloutContext) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, time.Now())
			},
		},
		{name: "promoted, with previewReplicaCount pods available", change: promoted, want: true},
		{
			name: "no pause is asked for, with previewReplicaCount pods available", want: true,
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil },
		},
		{
			name:   "promoted, with fewer pods available",
			change: func(c *rolloutContext) { promoted(c); c.newRS.Status.AvailableReplicas = 0 },
		},
		{
			name:   "promoted, with more pods available",
			change: func(c *rolloutContext) { promoted(c); c.newRS.Status.AvailableReplicas = 2 },
		},
		{
			name: "promoted in this pass: the pause was only just noted",
			change: func(c *rolloutContext) {
				promoted(c)
				c.pauseContext.AddPauseCondition(v1alpha1.PauseReasonBlueGreenPause)
			},
		},
		{
			name: "promoted, with a pre-promotion analysis that is running",
			change: func(c *rolloutContext) {
				promoted(c)
				c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
				c.currentArs.BlueGreenPrePromotion = &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: v1alpha1.AnalysisPhaseRunning}}
			},
		},
		{
			name: "promoted, with a pre-promotion analysis that is successful", want: true,
			change: func(c *rolloutContext) {
				promoted(c)
				c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
				c.currentArs.BlueGreenPrePromotion = &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: v1alpha1.AnalysisPhaseSuccessful}}
			},
		},
		{
			name: "it was true already, whatever else holds", want: true,
			change: func(c *rolloutContext) {
				c.rollout.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
				c.newRS.Status.AvailableReplicas = 0
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, time.Now())
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _, _ := blueGreenBeforePromotion()
			// More replicas than previewReplicaCount, so that the two
			// cannot be taken for each other.
			c.rollout.Spec.Replicas = ptr.To[int32](3)
			c.rollout.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.calculateScaleUpPreviewCheckPoint(c.newStatus))
		})
	}
}

// TestBlueGreenPauseIsOverOncePreviewCheckPointIsPassed: with
// previewReplicaCount, the pause before promotion counts as over from the
// moment the checkpoint is passed, also in a pass whose Rollout still has
// the pause condition and although auto-promotion is off. The active
// Service is switched on that ground.
func TestBlueGreenPauseIsOverOncePreviewCheckPointIsPassed(t *testing.T) {
	now := freezeTime(t)
	c, _, _ := blueGreenBeforePromotion()
	c.rollout.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
	c.rollout.Status.ControllerPause = true
	c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Time)
	assert.False(t, c.pauseContext.CompletedBlueGreenPause())

	c.rollout.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
	assert.True(t, c.pauseContext.CompletedBlueGreenPause())

	// Not in a pass that has just noted a pause.
	c.pauseContext.AddPauseCondition(v1alpha1.PauseReasonBlueGreenPause)
	assert.False(t, c.pauseContext.CompletedBlueGreenPause())
}

// TestBlueGreenScaleStatus: the replica counts and the selector that the
// scale subresource of a blue-green Rollout shows, which is what an
// autoscaler reads: those of the ReplicaSet behind the active Service, or
// of all ReplicaSets as long as no ReplicaSet is behind it.
func TestBlueGreenScaleStatus(t *testing.T) {
	r1 := newBlueGreenRollout("foo", 5, nil, "active", "preview")
	r2 := bumpVersion(r1)
	// Every number is another one, so that a wrong field shows.
	sized := func(ro *v1alpha1.Rollout, spec, pods, ready, available int32) *appsv1.ReplicaSet {
		rs := newReplicaSet(ro, int(spec))
		rs.Status.Replicas, rs.Status.ReadyReplicas, rs.Status.AvailableReplicas = pods, ready, available
		return rs
	}
	stable := func() *appsv1.ReplicaSet { return sized(r1, 10, 9, 8, 7) }
	preview := func() *appsv1.ReplicaSet { return sized(r2, 20, 4, 3, 2) }
	hashOf := func(rs *appsv1.ReplicaSet) string { return rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] }
	selectorOf := func(rs *appsv1.ReplicaSet) string {
		return "foo=bar," + v1alpha1.DefaultRolloutUniqueLabelKey + "=" + hashOf(rs)
	}
	// readyBefore is what the status has as its ready replicas before.
	const readyBefore = 77

	tests := []struct {
		name   string
		allRSs []*appsv1.ReplicaSet
		active string
		want   v1alpha1.RolloutStatus
	}{
		{
			name: "the active Service is on the stable ReplicaSet", allRSs: []*appsv1.ReplicaSet{stable(), preview()}, active: hashOf(stable()),
			want: v1alpha1.RolloutStatus{HPAReplicas: 9, ReadyReplicas: 8, AvailableReplicas: 7, Selector: selectorOf(stable())},
		},
		{
			name: "the active Service is on the new ReplicaSet", allRSs: []*appsv1.ReplicaSet{stable(), preview()}, active: hashOf(preview()),
			want: v1alpha1.RolloutStatus{HPAReplicas: 4, ReadyReplicas: 3, AvailableReplicas: 2, Selector: selectorOf(preview())},
		},
		{
			name: "the active ReplicaSet among ones that are gone", allRSs: []*appsv1.ReplicaSet{nil, preview(), nil, stable()}, active: hashOf(stable()),
			want: v1alpha1.RolloutStatus{HPAReplicas: 9, ReadyReplicas: 8, AvailableReplicas: 7, Selector: selectorOf(stable())},
		},
		{
			// The ready replicas are left as they are: the caller has set
			// them to those of all ReplicaSets before.
			name: "the active Service selects no ReplicaSet yet", allRSs: []*appsv1.ReplicaSet{stable(), preview()}, active: "",
			want: v1alpha1.RolloutStatus{HPAReplicas: 13, ReadyReplicas: readyBefore, AvailableReplicas: 9, Selector: "foo=bar"},
		},
		{
			name: "the active Service selects a ReplicaSet that is not there", allRSs: []*appsv1.ReplicaSet{stable(), preview()}, active: "abc123",
			want: v1alpha1.RolloutStatus{HPAReplicas: 13, ReadyReplicas: readyBefore, AvailableReplicas: 9, Selector: "foo=bar"},
		},
		{
			name: "no active ReplicaSet, and one that is gone", allRSs: []*appsv1.ReplicaSet{nil, preview()}, active: "",
			want: v1alpha1.RolloutStatus{HPAReplicas: 4, ReadyReplicas: readyBefore, AvailableReplicas: 2, Selector: "foo=bar"},
		},
		{
			name: "no ReplicaSet at all", active: hashOf(stable()),
			want: v1alpha1.RolloutStatus{HPAReplicas: 0, ReadyReplicas: readyBefore, AvailableReplicas: 0, Selector: "foo=bar"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := canaryLogicContext(r2.DeepCopy(), nil, nil)
			c.allRSs = tc.allRSs
			status := v1alpha1.RolloutStatus{ReadyReplicas: readyBefore, HPAReplicas: 55, AvailableReplicas: 66, Selector: "before"}
			status.BlueGreen.ActiveSelector = tc.active
			tc.want.BlueGreen.ActiveSelector = tc.active
			c.setBlueGreenScaleStatus(&status)
			// Nothing but the four fields is touched.
			assert.Equal(t, tc.want, status)
		})
	}
}
