package rollout

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"

	logutil "github.com/argoproj/argo-rollouts/utils/log"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

func TestPingPongCanaryPromoteStable(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{PingPong: &v1alpha1.PingPongSpec{}}
	ro.Status.Canary.StablePingPong = v1alpha1.PPPing
	roCtx := &rolloutContext{
		pauseContext: &pauseContext{},
		rollout:      ro,
		reconcilerBase: reconcilerBase{
			recorder: &eventLog{},
		},
	}
	newStatus := &v1alpha1.RolloutStatus{
		CurrentPodHash: "2f646bf702",
		StableRS:       "15fb5ffc01",
	}

	// test call
	err := roCtx.promoteStable(newStatus, "reason")

	assert.Nil(t, err)
	assert.Equal(t, v1alpha1.PPPong, newStatus.Canary.StablePingPong)
}

// TestRollbackWindow verifies the rollback window conditions
func TestRollbackWindow(t *testing.T) {
	now := timeutil.MetaNow()

	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-4",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 5)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-3",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 4)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-2",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 3)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-1",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 2)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-experiment",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute)},
				Annotations: map[string]string{
					v1alpha1.ExperimentNameAnnotationKey: "my-experiment",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo",
				CreationTimestamp: now,
			},
		},
	}
	testRuns := []struct {
		stableRS       *appsv1.ReplicaSet
		newRS          *appsv1.ReplicaSet
		revisionWindow int32
		expectedWithin bool
	}{
		{
			replicaSets[0], nil, 1, false,
		},
		{
			replicaSets[0], replicaSets[1], 1, false,
		},
		{
			replicaSets[1], replicaSets[0], 1, true,
		},
		{
			replicaSets[2], replicaSets[0], 2, true,
		},
		{
			replicaSets[3], replicaSets[0], 2, false,
		},
		// from 5->3 the window is 1 because experiments are excluded
		{
			replicaSets[5], replicaSets[3], 1, true,
		},
	}
	for _, test := range testRuns {
		ctx := &rolloutContext{
			allRSs:   replicaSets,
			newRS:    test.newRS,
			stableRS: test.stableRS,
		}

		ctx.rollout = &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "foo",
				Namespace: "default",
			},
			Spec: v1alpha1.RolloutSpec{
				RollbackWindow: &v1alpha1.RollbackWindowSpec{
					Revisions: test.revisionWindow,
				},
			},
		}
		ctx.log = logutil.WithRollout(ctx.rollout)
		if test.expectedWithin {
			assert.True(t, ctx.isRollbackWithinWindow())
		} else {
			assert.False(t, ctx.isRollbackWithinWindow())
		}
	}
}

func Test_shouldFullPromote(t *testing.T) {
	now := timeutil.MetaNow()
	before1m := metav1.Time{Time: now.Add(-time.Minute)}
	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo",
				CreationTimestamp: now,
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "bar",
				CreationTimestamp: before1m,
			},
			Status: v1.ReplicaSetStatus{
				AvailableReplicas: int32(1),
			},
		},
	}
	// test canary
	ctx := &rolloutContext{
		allRSs:   replicaSets,
		stableRS: replicaSets[0],
		newRS:    replicaSets[1],
		rollout: &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "foo",
				Namespace: "default",
			},
			Spec: v1alpha1.RolloutSpec{
				RollbackWindow: &v1alpha1.RollbackWindowSpec{
					Revisions: 1,
				},
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{},
				},
			},
		},
	}
	ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
	ctx.log = logutil.WithRollout(ctx.rollout)
	newStatus := v1alpha1.RolloutStatus{}

	result := ctx.shouldFullPromote(newStatus)
	assert.Equal(t, result, "Rollback within window")

	// test bluegreen
	podHash := "xxx"
	ctx.rollout.Spec.Strategy.Canary = nil
	ctx.rollout.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{}
	newStatus.BlueGreen = v1alpha1.BlueGreenStatus{ActiveSelector: podHash}
	newStatus.CurrentPodHash = podHash

	result = ctx.shouldFullPromote(newStatus)
	assert.Equal(t, result, "Rollback within window")
}

func TestShouldFullPromoteWithReplicaProgressThreshold(t *testing.T) {
	tests := []struct {
		name                     string
		availableReplicas        int32
		threshold                *v1alpha1.ReplicaProgressThreshold
		expectedPromotionMessage string
		description              string
	}{
		{
			name:              "threshold met - 90% available with 90% threshold",
			availableReplicas: 9,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 90,
			},
			expectedPromotionMessage: "Completed all 1 canary steps",
			description:              "Should promote when threshold is met (9/10 = 90%)",
		},
		{
			name:              "threshold not met - 80% available with 90% threshold",
			availableReplicas: 8,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 90,
			},
			expectedPromotionMessage: "",
			description:              "Should not promote when threshold is not met (8/10 = 80% < 90%)",
		},
		{
			name:                     "nil threshold - requires 100% availability",
			availableReplicas:        9,
			threshold:                nil,
			expectedPromotionMessage: "",
			description:              "Should not promote with nil threshold, requiring 100% availability (9/10 = 90%)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create stable RS and new RS
			stableRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "stable",
					Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "stablehash"},
				},
				Spec: appsv1.ReplicaSetSpec{
					Replicas: int32Ptr(10),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: int32(10),
				},
			}

			newRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "new",
					Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "newhash"},
				},
				Spec: appsv1.ReplicaSetSpec{
					Replicas: int32Ptr(10),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: tt.availableReplicas,
				},
			}

			replicaSets := []*appsv1.ReplicaSet{stableRS, newRS}

			ctx := &rolloutContext{
				allRSs:   replicaSets,
				stableRS: stableRS,
				newRS:    newRS,
				rollout: &v1alpha1.Rollout{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "foo",
						Namespace: "default",
					},
					Spec: v1alpha1.RolloutSpec{
						Replicas: int32Ptr(10),
						Strategy: v1alpha1.RolloutStrategy{
							Canary: &v1alpha1.CanaryStrategy{
								Steps: []v1alpha1.CanaryStep{
									{SetWeight: int32Ptr(100)},
								},
								ReplicaProgressThreshold: tt.threshold,
							},
						},
					},
				},
			}
			ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
			ctx.log = logutil.WithRollout(ctx.rollout)

			// Set to last step to trigger full promotion check
			ctx.rollout.Status.CurrentStepIndex = int32Ptr(1)
			ctx.rollout.Status.StableRS = "stablehash"
			newStatus := v1alpha1.RolloutStatus{}

			result := ctx.shouldFullPromote(newStatus)

			assert.Equal(t, tt.expectedPromotionMessage, result, tt.description)
		})
	}
}

// TestShouldFullPromoteCanaryAvailableVsDesired verifies that promotion is allowed when canary
// has >= desired replicas (e.g. after HPA scales spec.replicas down), and blocked only when
// canary has fewer available than desired.
func TestShouldFullPromoteCanaryAvailableVsDesired(t *testing.T) {
	tests := []struct {
		name                     string
		rolloutReplicas          int32
		canaryAvailableReplicas  int32
		expectedPromotionMessage string
	}{
		{
			name:                     "block when canary has fewer available than desired",
			rolloutReplicas:          10,
			canaryAvailableReplicas:  5,
			expectedPromotionMessage: "",
		},
		{
			name:                     "promote when canary available equals desired",
			rolloutReplicas:          10,
			canaryAvailableReplicas:  10,
			expectedPromotionMessage: "Completed all 1 canary steps",
		},
		{
			name:                     "promote when canary has more available than desired (e.g. HPA scaled down)",
			rolloutReplicas:          1,
			canaryAvailableReplicas:  2,
			expectedPromotionMessage: "Completed all 1 canary steps",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stableRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{Name: "stable", Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "stablehash"}},
				Spec:       appsv1.ReplicaSetSpec{Replicas: &tt.rolloutReplicas},
				Status:     v1.ReplicaSetStatus{AvailableReplicas: tt.rolloutReplicas},
			}
			newRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{Name: "new", Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "newhash"}},
				Spec:       appsv1.ReplicaSetSpec{Replicas: &tt.rolloutReplicas},
				Status:     v1.ReplicaSetStatus{AvailableReplicas: tt.canaryAvailableReplicas},
			}
			replicaSets := []*appsv1.ReplicaSet{stableRS, newRS}

			ctx := &rolloutContext{
				allRSs:   replicaSets,
				stableRS: stableRS,
				newRS:    newRS,
				rollout: &v1alpha1.Rollout{
					ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "default"},
					Spec: v1alpha1.RolloutSpec{
						Replicas: int32Ptr(tt.rolloutReplicas),
						Strategy: v1alpha1.RolloutStrategy{
							Canary: &v1alpha1.CanaryStrategy{
								Steps: []v1alpha1.CanaryStep{{SetWeight: int32Ptr(100)}},
							},
						},
					},
				},
			}
			ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
			ctx.log = logutil.WithRollout(ctx.rollout)
			ctx.rollout.Status.CurrentStepIndex = int32Ptr(1)
			ctx.rollout.Status.StableRS = "stablehash"

			result := ctx.shouldFullPromote(v1alpha1.RolloutStatus{})
			assert.Equal(t, tt.expectedPromotionMessage, result)
		})
	}
}
