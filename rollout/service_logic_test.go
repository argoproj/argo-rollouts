package rollout

// Tests of the decisions the rollout controller makes about the Services of
// a Rollout: which ReplicaSet a Service is to select, whether it is switched
// now, and with which patch. They call the functions that decide with plain
// values. None of them needs a clientset, a controller or a cluster.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestServiceSwitchIsDue: whether a Service of a canary is switched to a
// ReplicaSet now. A Service that the Rollout does not manage yet is taken
// over only once the ReplicaSet has all its pods available, so that the
// pods are not overloaded; a Service it manages follows as soon as one pod
// is available.
func TestServiceSwitchIsDue(t *testing.T) {
	const wanted = "the-hash-of-the-replicaset"
	replicaSet := func(replicas, available int32) *appsv1.ReplicaSet {
		rs := &appsv1.ReplicaSet{}
		rs.Labels = map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: wanted}
		rs.Spec.Replicas = ptr.To(replicas)
		rs.Status.Replicas, rs.Status.AvailableReplicas = replicas, available
		return rs
	}
	service := func(selects string, managed bool) *corev1.Service {
		svc := &corev1.Service{}
		svc.Name = "svc"
		svc.Spec.Selector = map[string]string{"app": "x"}
		if selects != "" {
			svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = selects
		}
		if managed {
			svc.Annotations = map[string]string{v1alpha1.ManagedByRolloutsKey: "foo"}
		}
		return svc
	}
	tests := []struct {
		name string
		svc  *corev1.Service
		rs   *appsv1.ReplicaSet
		// whatever is true when the availability of the ReplicaSet is not to
		// be looked at.
		whatever bool
		want     bool
	}{
		{name: "not managed yet, no pod available", svc: service("", false), rs: replicaSet(3, 0)},
		{name: "not managed yet, one pod of three available", svc: service("", false), rs: replicaSet(3, 1)},
		{name: "not managed yet, two pods of three available", svc: service("", false), rs: replicaSet(3, 2)},
		{name: "not managed yet, all pods available", svc: service("", false), rs: replicaSet(3, 3), want: true},
		{name: "not managed yet, more pods available than asked for", svc: service("", false), rs: replicaSet(3, 4), want: true},
		{name: "not managed yet, a ReplicaSet scaled to zero", svc: service("", false), rs: replicaSet(0, 0)},
		{name: "not managed yet and on another hash, all pods available", svc: service("another", false), rs: replicaSet(3, 3), want: true},
		{name: "not managed yet and on another hash, one pod of three available", svc: service("another", false), rs: replicaSet(3, 1)},

		{name: "managed, no pod available", svc: service("another", true), rs: replicaSet(3, 0)},
		{name: "managed, one pod of three available", svc: service("another", true), rs: replicaSet(3, 1), want: true},
		{name: "managed, all pods available", svc: service("another", true), rs: replicaSet(3, 3), want: true},
		{name: "managed, with no hash in its selector, one pod available", svc: service("", true), rs: replicaSet(3, 1), want: true},

		{name: "on the ReplicaSet already, managed", svc: service(wanted, true), rs: replicaSet(3, 3)},
		{name: "on the ReplicaSet already, not managed", svc: service(wanted, false), rs: replicaSet(3, 3)},
		{name: "on the ReplicaSet already, whatever its pods", svc: service(wanted, true), rs: replicaSet(3, 0), whatever: true},

		{name: "whatever its pods: not managed yet, no pod available", svc: service("", false), rs: replicaSet(3, 0), whatever: true, want: true},
		{name: "whatever its pods: managed, no pod available", svc: service("another", true), rs: replicaSet(3, 0), whatever: true, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := analysisLogicContext(t, analysisLogicRollout())
			assert.Equal(t, test.want, c.serviceSwitchIsDue(test.svc, test.rs, !test.whatever))
		})
	}
}

// TestSwitchSelectorPatch: the patch that switches a Service. For a Service
// that does not name a Rollout as its manager the patch adds that
// annotation; for one that does it changes the selector only.
func TestSwitchSelectorPatch(t *testing.T) {
	ro := analysisLogicRollout()
	unmanaged := &corev1.Service{}
	assert.JSONEq(t, `{"metadata":{"annotations":{"argo-rollouts.argoproj.io/managed-by-rollouts":"foo"}},"spec":{"selector":{"rollouts-pod-template-hash":"abc"}}}`,
		generatePatch(unmanaged, "abc", ro))

	managed := &corev1.Service{}
	managed.Annotations = map[string]string{v1alpha1.ManagedByRolloutsKey: "someone"}
	assert.JSONEq(t, `{"spec":{"selector":{"rollouts-pod-template-hash":"abc"}}}`, generatePatch(managed, "abc", ro))
}

// TestCanaryServiceTarget: the ReplicaSet the canary Service of a Rollout is
// to select, or none when the Service is left as it is in this pass.
func TestCanaryServiceTarget(t *testing.T) {
	const (
		theNew    = "the new ReplicaSet"
		theStable = "the stable ReplicaSet"
		leave     = "left as it is"
	)
	trafficRouted := func(c *rolloutContext) {
		c.rollout.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
	}
	// What an update leaves that was taken back to the stable ReplicaSet
	// while dynamicStableScale had scaled the stable ReplicaSet down: the
	// Rollout is fully promoted again, the canary Service and the weights
	// are still on the ReplicaSet of the update, and the stable ReplicaSet,
	// which is the new one of this pass, does not have all its pods back.
	dynamicRollback := func(c *rolloutContext) {
		trafficRouted(c)
		c.rollout.Spec.Strategy.Canary.DynamicStableScale = true
		c.rollout.Status.Canary.Weights = &v1alpha1.TrafficWeights{
			Canary: v1alpha1.WeightDestination{PodTemplateHash: c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]},
		}
		c.newRS = c.stableRS
		c.rollout.Status.CurrentPodHash = c.rollout.Status.StableRS
	}
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   string
	}{
		{name: "in the middle of an update", want: theNew},
		{name: "in the middle of an update, with traffic routing", change: trafficRouted, want: theNew},
		{name: "aborted", change: func(c *rolloutContext) { c.rollout.Status.Abort = true }, want: theStable},
		{name: "aborted in this pass", change: func(c *rolloutContext) { c.pauseContext.AddAbort("why") }, want: theStable},
		{
			// With traffic routing the router moves the canary Service
			// back, when the weight of the canary is gone.
			name:   "aborted, with traffic routing",
			change: func(c *rolloutContext) { trafficRouted(c); c.rollout.Status.Abort = true },
			want:   leave,
		},
		{
			name:   "aborted, with no stable ReplicaSet",
			change: func(c *rolloutContext) { c.rollout.Status.Abort = true; c.stableRS = nil },
			want:   leave,
		},
		{name: "rolled back with dynamicStableScale, the stable pods not all back", change: dynamicRollback, want: leave},
		{
			name: "rolled back with dynamicStableScale, the stable pods all back",
			change: func(c *rolloutContext) {
				dynamicRollback(c)
				c.stableRS.Status.AvailableReplicas = 10
			},
			want: theStable,
		},
		{
			name: "rolled back without dynamicStableScale",
			change: func(c *rolloutContext) {
				dynamicRollback(c)
				c.rollout.Spec.Strategy.Canary.DynamicStableScale = false
			},
			want: theStable,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			if test.change != nil {
				test.change(c)
			}
			got := leave
			switch target := c.canaryServiceTarget(); {
			case target == nil:
			case target == stableRS:
				got = theStable
			case target == newRS:
				got = theNew
			default:
				t.Fatalf("a ReplicaSet that is neither: %s", target.Name)
			}
			assert.Equal(t, test.want, got)
		})
	}
}

// TestActiveServiceTarget: the ReplicaSet the active Service of a blue-green
// Rollout is to select after a pass. The Rollout here has its new
// ReplicaSet ready and its active Service on the stable one, and asks for a
// pause before promotion.
func TestActiveServiceTarget(t *testing.T) {
	now := freezeTime(t)
	const (
		theNew    = "the new ReplicaSet"
		theStable = "the stable ReplicaSet"
		leave     = "left alone"
	)
	promoted := func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Status.ControllerPause = true }
	onNew := func(c *rolloutContext, activeSvc *corev1.Service) {
		activeSvc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	}
	tests := []struct {
		name   string
		change func(c *rolloutContext, activeSvc *corev1.Service)
		want   string
	}{
		{name: "waiting for its pause to be noted", want: theStable},
		{
			name: "paused before promotion",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Time)
			},
			want: theStable,
		},
		{name: "promoted", change: promoted, want: theNew},
		{
			name: "promoted, with a pre-promotion analysis that is running",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
				c.currentArs.BlueGreenPrePromotion = runIn(v1alpha1.AnalysisPhaseRunning, "")
			},
			want: theStable,
		},
		{
			name: "promoted, with a pre-promotion analysis that is successful",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
				c.currentArs.BlueGreenPrePromotion = runIn(v1alpha1.AnalysisPhaseSuccessful, "")
			},
			want: theNew,
		},
		{
			name: "no pause is asked for",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
			},
			want: theNew,
		},
		{
			name: "auto-promotion after 10 seconds, paused 11 seconds ago",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-11*time.Second))
			},
			want: theNew,
		},
		{
			name: "auto-promotion after 10 seconds, paused 4 seconds ago",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-4*time.Second))
			},
			want: theStable,
		},
		{name: "a full promotion", change: func(c *rolloutContext, activeSvc *corev1.Service) { c.rollout.Status.PromoteFull = true }, want: theNew},
		{name: "on the new ReplicaSet already", change: onNew, want: theNew},
		{
			name: "aborted while on the new ReplicaSet",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				onNew(c, activeSvc)
				c.rollout.Status.Abort = true
			},
			want: theStable,
		},
		{
			name: "aborted after someone promoted",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.rollout.Status.Abort = true
			},
			want: theStable,
		},

		{
			name: "spec.paused, after someone promoted",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.rollout.Spec.Paused = true
			},
			want: leave,
		},
		{
			name: "paused for an inconclusive analysis, on the new ReplicaSet and aborted",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				onNew(c, activeSvc)
				c.rollout.Status.Abort = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Time)
			},
			want: leave,
		},
		{
			name: "promoted, and the new ReplicaSet has lost its pod",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.newRS.Status.AvailableReplicas = 0
			},
			want: leave,
		},
		{
			// The annotation says how many pods the Rollout wanted when the
			// ReplicaSet was last scaled.
			name: "promoted, and the new ReplicaSet was sized for another number of replicas",
			change: func(c *rolloutContext, activeSvc *corev1.Service) {
				promoted(c, activeSvc)
				c.newRS.Annotations["rollout.argoproj.io/desired-replicas"] = "2"
			},
			want: leave,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _, activeSvc := blueGreenBeforePromotion()
			stableHash := c.stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			newHash := c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			if test.change != nil {
				test.change(c, activeSvc)
			}
			hash, ok := c.activeServiceTarget(activeSvc)
			got := leave
			switch {
			case !ok:
				assert.Empty(t, hash)
			case hash == stableHash:
				got = theStable
			case hash == newHash:
				got = theNew
			default:
				t.Fatalf("a hash that is neither: %q", hash)
			}
			assert.Equal(t, test.want, got)
		})
	}
}
