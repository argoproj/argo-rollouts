package rollout

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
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

func TestCanaryRolloutWithMaxWeightInTrafficRouting(t *testing.T) {
	testCases := []struct {
		name                    string
		maxWeight               *int32
		setWeight               int32
		expectedCreatedReplicas int32
		expectedUpdatedReplicas int32
	}{
		{
			name:                    "max weight 100",
			maxWeight:               int32Ptr(100),
			setWeight:               10,
			expectedCreatedReplicas: 0,
			expectedUpdatedReplicas: 1,
		},
		{
			name:                    "max weight 1000",
			maxWeight:               int32Ptr(1000),
			setWeight:               200,
			expectedCreatedReplicas: 0,
			expectedUpdatedReplicas: 2,
		},
	}

	for _, tc := range testCases {
		f := newFixture(t)
		defer f.Close()
		steps := []v1alpha1.CanaryStep{{
			SetWeight: int32Ptr(tc.setWeight),
		}}
		r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))

		canarySVCName := "canary"
		stableSVCName := "stable"

		ingressName := "ingress"
		r1.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			MaxTrafficWeight: tc.maxWeight,
			Nginx: &v1alpha1.NginxTrafficRouting{
				StableIngress: ingressName,
			},
		}
		r1.Spec.Strategy.Canary.StableService = stableSVCName
		r1.Spec.Strategy.Canary.CanaryService = canarySVCName
		r1.Status.StableRS = "895c6c4f9"
		r2 := bumpVersion(r1)

		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)

		rs1 := newReplicaSetWithStatus(r1, 10, 10)
		rs2 := newReplicaSetWithStatus(r2, 1, 0)

		stableSvc := newService(stableSVCName, 80,
			map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, r1)

		canarySvc := newService(canarySVCName, 80,
			map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, r1)
		f.replicaSetLister = append(f.replicaSetLister, rs1)

		ing := newIngress(ingressName, canarySvc, stableSvc)
		ing.Spec.Rules[0].HTTP.Paths[0].Backend.ServiceName = stableSVCName
		f.kubeobjects = append(f.kubeobjects, rs1, canarySvc, stableSvc, ing)
		f.serviceLister = append(f.serviceLister, canarySvc, stableSvc)
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))

		createdRSIndex := f.expectCreateReplicaSetAction(rs2)        // sync 1: create RS
		updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r2) // sync 1: update status
		f.expectGetRolloutAction(r2)                                 // re-seed between syncs
		f.expectPatchRolloutAction(r2)                               // sync 2: patch status
		updatedRSIndex := f.expectUpdateReplicaSetAction(rs2)        // sync 2: scale up RS
		f.runWithSyncs(getKey(r2, t), 2)

		createdRS := f.getCreatedReplicaSet(createdRSIndex)
		assert.Equal(t, tc.expectedCreatedReplicas, *createdRS.Spec.Replicas)
		updatedRS := f.getUpdatedReplicaSet(updatedRSIndex)
		assert.Equal(t, tc.expectedUpdatedReplicas, *updatedRS.Spec.Replicas)

		updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
		progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
		assert.NotNil(t, progressingCondition)
		assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
		assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
		assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, createdRS.Name), progressingCondition.Message)
	}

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
