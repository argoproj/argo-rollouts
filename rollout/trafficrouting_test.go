package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/mocks"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

// newFakeTrafficRoutingReconciler returns a fake TrafficRoutingReconciler with mocked success return values
func newFakeSingleTrafficRoutingReconciler() *mocks.TrafficRoutingReconciler {
	trafficRoutingReconciler := mocks.TrafficRoutingReconciler{}
	trafficRoutingReconciler.On("Type").Return("fake")
	trafficRoutingReconciler.On("SetWeight", mock.Anything, mock.Anything).Return(nil)
	trafficRoutingReconciler.On("SetHeaderRoute", mock.Anything, mock.Anything).Return(nil)
	trafficRoutingReconciler.On("SetMirrorRoute", mock.Anything, mock.Anything).Return(nil)
	trafficRoutingReconciler.On("VerifyWeight", mock.Anything).Return(ptr.To[bool](true), nil)
	trafficRoutingReconciler.On("UpdateHash", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	trafficRoutingReconciler.On("RemoveManagedRoutes", mock.Anything, mock.Anything).Return(nil)
	return &trafficRoutingReconciler
}

func TestCheckReplicasAvailableWithReplicaProgressThreshold(t *testing.T) {
	tests := []struct {
		name              string
		availableReplicas int
		threshold         *v1alpha1.ReplicaProgressThreshold
		expectedResult    bool
		description       string
	}{
		{
			name:              "threshold met - 80% available with 80% threshold",
			availableReplicas: 4,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 80,
			},
			expectedResult: true,
			description:    "Should return true when threshold is met (4/5 = 80% >= 80%)",
		},
		{
			name:              "threshold not met - 60% available with 80% threshold",
			availableReplicas: 3,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 80,
			},
			expectedResult: false,
			description:    "Should return false when threshold is not met (3/5 = 60% < 80%)",
		},
		{
			name:              "nil threshold - requires 100% availability",
			availableReplicas: 4,
			threshold:         nil,
			expectedResult:    false,
			description:       "Should return false with nil threshold, requiring 100% availability (4/5 = 80%)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCanaryRollout("foo", 10, nil, nil, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
			r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
				SMI: &v1alpha1.SMITrafficRouting{},
			}
			r.Spec.Strategy.Canary.ReplicaProgressThreshold = tt.threshold

			roCtx := &rolloutContext{
				rollout:      r,
				log:          logutil.WithRollout(r),
				pauseContext: &pauseContext{rollout: r},
			}

			// Create a ReplicaSet with specified available replicas out of 5
			// For 50% weight on 10 total replicas = 5 desired replicas
			rs := newReplicaSetWithStatus(r, 5, tt.availableReplicas)

			// Check if replicas are available for 50% weight
			result := roCtx.checkReplicasAvailable(rs, 50)

			assert.Equal(t, tt.expectedResult, result, tt.description)
		})
	}
}

func TestCheckReplicasAvailableWithCustomMaxTrafficWeight(t *testing.T) {
	tests := []struct {
		name              string
		totalReplicas     int32
		availableReplicas int
		desiredWeight     int32
		maxTrafficWeight  int32
		expectedResult    bool
		description       string
	}{
		{
			name:              "custom maxTrafficWeight - replicas available",
			totalReplicas:     2,
			availableReplicas: 1,
			desiredWeight:     50000000,
			maxTrafficWeight:  100000000,
			expectedResult:    true,
			description:       "With maxTrafficWeight=100000000, 50% weight on 2 replicas needs 1 replica (2*50000000/100000000=1)",
		},
		{
			name:              "custom maxTrafficWeight - replicas not available",
			totalReplicas:     2,
			availableReplicas: 0,
			desiredWeight:     50000000,
			maxTrafficWeight:  100000000,
			expectedResult:    false,
			description:       "With maxTrafficWeight=100000000, 50% weight on 2 replicas needs 1 replica but 0 available",
		},
		{
			name:              "custom maxTrafficWeight - high weight needs all replicas",
			totalReplicas:     2,
			availableReplicas: 2,
			desiredWeight:     100000000,
			maxTrafficWeight:  100000000,
			expectedResult:    true,
			description:       "With maxTrafficWeight=100000000, 100% weight on 2 replicas needs 2 replicas",
		},
		{
			name:              "custom maxTrafficWeight - low weight needs zero replicas",
			totalReplicas:     2,
			availableReplicas: 0,
			desiredWeight:     0,
			maxTrafficWeight:  100000000,
			expectedResult:    true,
			description:       "With maxTrafficWeight=100000000, 0% weight needs 0 replicas",
		},
		{
			name:              "custom maxTrafficWeight - weight times replicas exceeds int32",
			totalReplicas:     43,
			availableReplicas: 0,
			desiredWeight:     50000000,
			maxTrafficWeight:  100000000,
			expectedResult:    false,
			description:       "With maxTrafficWeight=100000000, 50% weight on 43 replicas needs 21 replicas but 0 available",
		},
		{
			name:              "default maxTrafficWeight - same behavior as before",
			totalReplicas:     10,
			availableReplicas: 5,
			desiredWeight:     50,
			maxTrafficWeight:  0, // 0 means use default (100)
			expectedResult:    true,
			description:       "With default maxTrafficWeight (100), 50% weight on 10 replicas needs 5 replicas",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCanaryRollout("foo", int(tt.totalReplicas), nil, nil, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
			r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
				SMI: &v1alpha1.SMITrafficRouting{},
			}
			if tt.maxTrafficWeight > 0 {
				r.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](tt.maxTrafficWeight)
			}

			roCtx := &rolloutContext{
				rollout: r,
				log:     logutil.WithRollout(r),
			}

			rs := newReplicaSetWithStatus(r, int(tt.totalReplicas), tt.availableReplicas)

			result := roCtx.checkReplicasAvailable(rs, tt.desiredWeight)

			assert.Equal(t, tt.expectedResult, result, tt.description)
		})
	}
}
