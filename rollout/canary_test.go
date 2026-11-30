package rollout

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

func newCanaryRollout(name string, replicas int, revisionHistoryLimit *int32, steps []v1alpha1.CanaryStep, stepIndex *int32, maxSurge, maxUnavailable intstr.IntOrString) *v1alpha1.Rollout {
	selector := map[string]string{"foo": "bar"}
	labels := map[string]string{"custom": "label"}
	rollout := newRollout(name, replicas, revisionHistoryLimit, selector)
	rollout.ObjectMeta.Labels = labels
	rollout.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		MaxUnavailable: &maxUnavailable,
		MaxSurge:       &maxSurge,
		Steps:          steps,
	}
	rollout.Status.CurrentStepIndex = stepIndex
	rollout.Status.CurrentStepHash = conditions.ComputeStepHash(rollout)
	rollout.Status.CurrentPodHash = hash.ComputePodTemplateHash(&rollout.Spec.Template, rollout.Status.CollisionCount)
	rollout.Status.Selector = metav1.FormatLabelSelector(rollout.Spec.Selector)
	pastTime := metav1.Time{Time: timeutil.MetaNow().Time.Add(time.Second * -10)}
	rollout.Status.Duration = &v1alpha1.RolloutDurationStatus{
		RolloutStartedAt: &pastTime,
	}
	rollout.Status.Phase, rollout.Status.Message = rolloututil.CalculateRolloutPhase(rollout.Spec, rollout.Status)
	return rollout
}

func bumpVersion(rollout *v1alpha1.Rollout) *v1alpha1.Rollout {
	newRollout := rollout.DeepCopy()
	newRollout.Generation = newRollout.Generation + 1
	revision := rollout.Annotations[annotations.RevisionAnnotation]
	newRevision, _ := strconv.Atoi(revision)
	newRevision++
	newRevisionStr := strconv.FormatInt(int64(newRevision), 10)
	annotations.SetRolloutRevision(newRollout, newRevisionStr)
	newRollout.Spec.Template.Spec.Containers[0].Image = "foo/bar" + newRevisionStr
	newRollout.Status.CurrentPodHash = hash.ComputePodTemplateHash(&newRollout.Spec.Template, newRollout.Status.CollisionCount)
	newRollout.Status.CurrentStepHash = conditions.ComputeStepHash(newRollout)
	newRollout.Status.Phase, newRollout.Status.Message = rolloututil.CalculateRolloutPhase(newRollout.Spec, newRollout.Status)
	return newRollout
}

func TestIsDynamicallyRollingBackToStable(t *testing.T) {
	newRSWithHashAndReplicas := func(hash string, available int32) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Labels: map[string]string{
					v1alpha1.DefaultRolloutUniqueLabelKey: hash,
				},
			},
			Status: v1.ReplicaSetStatus{
				AvailableReplicas: available,
			},
		}
	}

	testCases := []struct {
		name                         string
		status                       v1alpha1.RolloutStatus
		trafficRoutingDisabled       bool
		dynamicStableScalingDisabled bool
		rsHash                       string
		rsAvailableReplicas          *int32 // if nil, will set to rollout replicas
		trafficWeights               *v1alpha1.TrafficWeights
		expectedResult               bool
	}{
		{
			name:           "desired RS != stable RS",
			status:         v1alpha1.RolloutStatus{CurrentPodHash: "abc123", StableRS: "def456"},
			rsHash:         "",
			expectedResult: false,
		},
		{
			name:                   "not using traffic routing",
			trafficRoutingDisabled: true,
			status:                 v1alpha1.RolloutStatus{CurrentPodHash: "abc123", StableRS: "abc123"},
			rsHash:                 "",
			expectedResult:         false,
		},
		{
			name:                         "not using dynamicStableScaling",
			dynamicStableScalingDisabled: true,
			status:                       v1alpha1.RolloutStatus{CurrentPodHash: "abc123", StableRS: "abc123"},
			rsHash:                       "",
			expectedResult:               false,
		},
		{
			name: "weighted selector == desired RS",
			status: v1alpha1.RolloutStatus{
				CurrentPodHash: "abc123",
				StableRS:       "abc123",
				Canary: v1alpha1.CanaryStatus{
					Weights: &v1alpha1.TrafficWeights{
						Canary: v1alpha1.WeightDestination{
							PodTemplateHash: "abc123",
						},
					},
				},
			},
			rsHash:         "abc123",
			expectedResult: false,
		},
		{
			name: "weighted selector != desired RS, desired not fully available",
			status: v1alpha1.RolloutStatus{
				CurrentPodHash: "abc123",
				StableRS:       "abc123",
				Canary: v1alpha1.CanaryStatus{
					Weights: &v1alpha1.TrafficWeights{
						Canary: v1alpha1.WeightDestination{
							PodTemplateHash: "def456",
						},
					},
				},
			},
			rsHash:              "abc123",
			rsAvailableReplicas: ptr.To[int32](1),
			expectedResult:      true,
		},
		{
			name: "weighted selector != desired RS, desired RS is fully available",
			status: v1alpha1.RolloutStatus{
				CurrentPodHash: "abc123",
				StableRS:       "abc123",
				Canary: v1alpha1.CanaryStatus{
					Weights: &v1alpha1.TrafficWeights{
						Canary: v1alpha1.WeightDestination{
							PodTemplateHash: "def456",
						},
					},
				},
			},
			rsHash:         "abc123",
			expectedResult: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ro := newCanaryRollout("test", 10, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
			if !tc.trafficRoutingDisabled {
				ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
			}
			if !tc.dynamicStableScalingDisabled {
				ro.Spec.Strategy.Canary.DynamicStableScale = true
			}
			ro.Status = tc.status

			desiredRS := newRSWithHashAndReplicas(tc.rsHash, 1)
			if tc.rsAvailableReplicas != nil {
				desiredRS.Status.AvailableReplicas = *tc.rsAvailableReplicas
			}

			rbToStable, _ := rolloututil.IsDynamicallyRollingBackToStable(ro, desiredRS)

			assert.Equal(t, tc.expectedResult, rbToStable)
		})
	}
}
