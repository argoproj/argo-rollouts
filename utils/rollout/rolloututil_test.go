package rollout

import (
	"strconv"
	"testing"
	"time"

	"github.com/tj/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

func newCanaryRollout() *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "can-guestbook",
			Namespace: "test",
		},
		Spec: v1alpha1.RolloutSpec{
			Replicas: ptr.To[int32](5),
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					Steps: []v1alpha1.CanaryStep{
						{
							SetWeight: ptr.To[int32](10),
						},
						{
							Pause: &v1alpha1.RolloutPause{
								Duration: v1alpha1.DurationFromInt(60),
							},
						},
						{
							SetWeight: ptr.To[int32](20),
						},
					},
				},
			},
		},
		Status: v1alpha1.RolloutStatus{
			CurrentStepIndex:  ptr.To[int32](1),
			Replicas:          4,
			ReadyReplicas:     1,
			UpdatedReplicas:   3,
			AvailableReplicas: 2,
		},
	}
}

func newBlueGreenRollout() *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "bg-guestbook",
			Namespace: "test",
		},
		Spec: v1alpha1.RolloutSpec{
			Replicas: ptr.To[int32](5),
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{},
			},
		},
		Status: v1alpha1.RolloutStatus{
			CurrentStepIndex:  ptr.To[int32](1),
			Replicas:          4,
			ReadyReplicas:     1,
			UpdatedReplicas:   3,
			AvailableReplicas: 2,
		},
	}
}

func TestIsFullyPromoted(t *testing.T) {
	{
		ro := &v1alpha1.Rollout{
			Status: v1alpha1.RolloutStatus{
				StableRS:       "abc123",
				CurrentPodHash: "abc123",
			},
		}
		assert.True(t, IsFullyPromoted(ro))
	}
	{
		ro := &v1alpha1.Rollout{
			Status: v1alpha1.RolloutStatus{
				StableRS:       "abc123",
				CurrentPodHash: "def456",
			},
		}
		assert.False(t, IsFullyPromoted(ro))
	}
}

func TestRolloutStatusDegraded(t *testing.T) {
	ro := newCanaryRollout()
	ro.Status.Conditions = append(ro.Status.Conditions, v1alpha1.RolloutCondition{
		Type:    v1alpha1.RolloutProgressing,
		Reason:  "ProgressDeadlineExceeded",
		Message: "timed out",
	})
	status, message := GetRolloutPhase(ro)
	assert.Equal(t, v1alpha1.RolloutPhaseDegraded, status)
	assert.Equal(t, "ProgressDeadlineExceeded: timed out", message)
}

func TestRolloutStatusPaused(t *testing.T) {
	ro := newCanaryRollout()
	ro.Spec.Paused = true
	status, message := GetRolloutPhase(ro)
	assert.Equal(t, v1alpha1.RolloutPhasePaused, status)
	assert.Equal(t, "manually paused", message)
}

func TestRolloutStatusProgressing(t *testing.T) {
	{
		ro := newCanaryRollout()
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.UpdatedReplicas = 4
		ro.Status.AvailableReplicas = 4
		ro.Status.Replicas = 5
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "more replicas need to be updated", message)
	}
	{
		ro := newCanaryRollout()
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 4
		ro.Status.Replicas = 5
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "updated replicas are still becoming available", message)
	}
	{
		ro := newCanaryRollout()
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.Replicas = 7
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "old replicas are pending termination", message)
	}
	{
		ro := newBlueGreenRollout()
		ro.Status.BlueGreen.ActiveSelector = "abc1234"
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "def5678"
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "active service cutover pending", message)
	}
	{
		ro := newBlueGreenRollout()
		ro.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &v1alpha1.RolloutAnalysis{}
		ro.Status.BlueGreen.ActiveSelector = "def5678"
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "def5678"
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "waiting for analysis to complete", message)
	}
	{
		ro := newBlueGreenRollout()
		ro.Status.BlueGreen.ActiveSelector = "def5678"
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "def5678"
		ro.Spec.Replicas = ptr.To[int32](5)
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "waiting for post-promotion verification to complete", message)
	}
	{
		// Scenario when a newly created rollout has partially filled in status (with hashes)
		// but no updated replica count
		ro := newCanaryRollout()
		ro.Spec.Replicas = nil
		ro.Status = v1alpha1.RolloutStatus{
			ObservedGeneration: strconv.Itoa(int(ro.Generation)),
			StableRS:           "abc1234",
			CurrentPodHash:     "abc1234",
		}
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "more replicas need to be updated", message)
	}
	{
		// Rollout observed generation is not updated
		ro := newCanaryRollout()
		ro.Generation = 2
		ro.Spec.Replicas = nil
		ro.Status = v1alpha1.RolloutStatus{
			StableRS:           "abc1234",
			CurrentPodHash:     "abc1234",
			ObservedGeneration: "1",
		}
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "waiting for rollout spec update to be observed", message)
	}
	{
		// Make sure we skip isGenerationObserved check when rollout is a v0.9 legacy rollout using
		// a hash and not a numeric observed generation
		ro := newCanaryRollout()
		ro.Generation = 2
		ro.Spec.Replicas = nil
		ro.Status = v1alpha1.RolloutStatus{
			StableRS:           "abc1234",
			CurrentPodHash:     "abc1234",
			ObservedGeneration: "7d66d4485f",
		}
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "more replicas need to be updated", message)
	}
	{
		// Verify isGenerationObserved detects a v0.9 legacy rollout which has an all numeric hash
		ro := newCanaryRollout()
		ro.Generation = 2
		ro.Spec.Replicas = nil
		ro.Status = v1alpha1.RolloutStatus{
			StableRS:           "abc1234",
			CurrentPodHash:     "abc1234",
			ObservedGeneration: "1366344857",
		}
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "more replicas need to be updated", message)
	}
	{
		// Verify rollout is considered progressing if we did not finish restarting pods
		oneMinuteAgo := metav1.Time{Time: time.Now().Add(-1 * time.Minute)}
		ro := newCanaryRollout()
		ro.Spec.RestartAt = &oneMinuteAgo
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.ReadyReplicas = 5
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "abc1234"
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "rollout is restarting", message)
	}
	{
		// Rollout observed workload generation is not updated
		ro := newCanaryRollout()
		ro.Spec.TemplateResolvedFromRef = true
		annotations.SetRolloutWorkloadRefGeneration(ro, "2")
		ro.Status = v1alpha1.RolloutStatus{
			WorkloadObservedGeneration: "1",
		}
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
		assert.Equal(t, "waiting for rollout spec update to be observed for the reference workload", message)
	}
	{
		ro := newCanaryRollout()

		observed := isWorkloadGenerationObserved(ro)
		assert.True(t, observed)

		annotations.SetRolloutWorkloadRefGeneration(ro, "2")
		ro.Status.WorkloadObservedGeneration = "222222222222222222"
		observed = isWorkloadGenerationObserved(ro)
		assert.True(t, observed)

		ro.Status.WorkloadObservedGeneration = "1"
		observed = isWorkloadGenerationObserved(ro)
		assert.False(t, observed)

		ro.Status.WorkloadObservedGeneration = "2"
		observed = isWorkloadGenerationObserved(ro)
		assert.True(t, observed)
	}
}

func TestRolloutStatusHealthy(t *testing.T) {
	{
		ro := newCanaryRollout()
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.ReadyReplicas = 5
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "abc1234"
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status)
		assert.Equal(t, "", message)
	}
	{
		ro := newBlueGreenRollout()
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.ReadyReplicas = 5
		ro.Status.BlueGreen.ActiveSelector = "abc1234"
		ro.Status.CurrentPodHash = "abc1234"
		ro.Status.StableRS = "abc1234"
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status)
		assert.Equal(t, "", message)
	}
	{
		oneMinuteAgo := metav1.Time{Time: time.Now().Add(-1 * time.Minute)}
		ro := newCanaryRollout()
		ro.Spec.RestartAt = &oneMinuteAgo
		ro.Status.RestartedAt = &oneMinuteAgo
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.ReadyReplicas = 5
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "abc1234"
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status)
		assert.Equal(t, "", message)
	}
	{
		// Rollout observed workload generation is updated
		ro := newCanaryRollout()
		annotations.SetRolloutWorkloadRefGeneration(ro, "2")
		ro.Status.Replicas = 5
		ro.Status.UpdatedReplicas = 5
		ro.Status.AvailableReplicas = 5
		ro.Status.ReadyReplicas = 5
		ro.Status.StableRS = "abc1234"
		ro.Status.CurrentPodHash = "abc1234"
		ro.Status.WorkloadObservedGeneration = "2"
		status, message := GetRolloutPhase(ro)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status)
		assert.Equal(t, "", message)
	}
}

func TestCanaryStepString(t *testing.T) {
	ten := intstr.FromInt(10)
	tenS := intstr.FromString("10s")
	tests := []struct {
		step           v1alpha1.CanaryStep
		expectedString string
	}{
		{
			step:           v1alpha1.CanaryStep{SetWeight: ptr.To[int32](20)},
			expectedString: "setWeight: 20",
		},
		{
			step:           v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}},
			expectedString: "pause",
		},
		{
			step:           v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{Duration: &ten}},
			expectedString: "pause: 10",
		},
		{
			step:           v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{Duration: &tenS}},
			expectedString: "pause: 10s",
		},
		{
			step:           v1alpha1.CanaryStep{Experiment: &v1alpha1.RolloutExperimentStep{}},
			expectedString: "experiment",
		},
		{
			step:           v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{}},
			expectedString: "analysis",
		},
		{
			step:           v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{Weight: ptr.To[int32](20)}},
			expectedString: "setCanaryScale{weight: 20}",
		},
		{
			step:           v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{MatchTrafficWeight: true}},
			expectedString: "setCanaryScale{matchTrafficWeight: true}",
		},
		{
			step:           v1alpha1.CanaryStep{SetCanaryScale: &v1alpha1.SetCanaryScale{Replicas: ptr.To[int32](5)}},
			expectedString: "setCanaryScale{replicas: 5}",
		},
		{
			step:           v1alpha1.CanaryStep{Plugin: &v1alpha1.PluginStep{Name: "foo"}},
			expectedString: "plugin: foo",
		},
		{
			step:           v1alpha1.CanaryStep{SetHeaderRoute: &v1alpha1.SetHeaderRoute{Name: "foo"}},
			expectedString: "setHeaderRoute: foo",
		},
		{
			step:           v1alpha1.CanaryStep{SetMirrorRoute: &v1alpha1.SetMirrorRoute{Name: "foo"}},
			expectedString: "setMirrorRoute: foo",
		},
	}
	for _, test := range tests {
		assert.Equal(t, test.expectedString, CanaryStepString(test.step))
	}
}

func TestIsUnpausing(t *testing.T) {
	ro := newCanaryRollout()
	ro.Status.Phase = v1alpha1.RolloutPhasePaused
	ro.Status.Message = "canary pause"
	ro.Status.PauseConditions = []v1alpha1.PauseCondition{
		{
			Reason: v1alpha1.PauseReasonCanaryPauseStep,
		},
	}
	ro.Status.ControllerPause = true
	status, message := GetRolloutPhase(ro)
	assert.Equal(t, v1alpha1.RolloutPhasePaused, status)
	assert.Equal(t, "canary pause", message)

	ro.Status.PauseConditions = nil
	status, message = GetRolloutPhase(ro)
	assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status)
	assert.Equal(t, "waiting for rollout to unpause", message)
}

func TestShouldVerifyWeight(t *testing.T) {
	ro := newCanaryRollout()
	ro.Status.StableRS = "34feab23f"
	ro.Status.CurrentStepIndex = ptr.To[int32](0)
	ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
		SetWeight: ptr.To[int32](20),
	}}
	assert.Equal(t, true, ShouldVerifyWeight(ro, 20))

	ro.Status.StableRS = ""
	assert.Equal(t, false, ShouldVerifyWeight(ro, 20))

	ro.Status.StableRS = "34feab23f"
	ro.Status.CurrentStepIndex = nil
	ro.Spec.Strategy.Canary.Steps = nil
	assert.Equal(t, false, ShouldVerifyWeight(ro, 20))

	// Test when the weight is 100, because we are at end of rollout
	ro.Status.StableRS = "34feab23f"
	ro.Status.CurrentStepIndex = nil
	ro.Spec.Strategy.Canary.Steps = nil
	assert.Equal(t, true, ShouldVerifyWeight(ro, 100))
}

// TestShouldVerifyWeightOnAbort covers the abort case: the canary weight is driven to 0 and the
// canary is scaled down once the router reports the shift, so the shift must be verified whichever
// step the rollout was on when it was aborted. CurrentStepIndex is reset to 0 on abort, and step 0
// is not necessarily a setWeight step.
func TestShouldVerifyWeightOnAbort(t *testing.T) {
	newAbortedRollout := func(step v1alpha1.CanaryStep) *v1alpha1.Rollout {
		ro := newCanaryRollout()
		ro.Status.StableRS = "34feab23f"
		ro.Status.CurrentStepIndex = ptr.To[int32](0)
		ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{step}
		ro.Status.Abort = true
		return ro
	}

	pauseStep := v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}}
	setWeightStep := v1alpha1.CanaryStep{SetWeight: ptr.To[int32](20)}

	assert.True(t, ShouldVerifyWeight(newAbortedRollout(pauseStep), 0),
		"aborted from a non-setWeight step: the abort weight of 0 still has to be verified")
	assert.True(t, ShouldVerifyWeight(newAbortedRollout(setWeightStep), 0),
		"aborted from a setWeight step: unchanged")

	// The abort clause is specific to the weight being driven to 0; anything else falls through to
	// the usual step-based check.
	assert.False(t, ShouldVerifyWeight(newAbortedRollout(pauseStep), 20))
	assert.True(t, ShouldVerifyWeight(newAbortedRollout(setWeightStep), 20))

	// Not aborted, so a weight of 0 at a non-setWeight step is not verified.
	notAborted := newAbortedRollout(pauseStep)
	notAborted.Status.Abort = false
	assert.False(t, ShouldVerifyWeight(notAborted, 0))

	// Once the canary is at 0 replicas there is nothing left to protect, so stop polling the cloud
	// provider on every resync of a rollout parked in the aborted state.
	scaledDown := newAbortedRollout(setWeightStep)
	scaledDown.Status.UpdatedReplicas = 0
	assert.False(t, ShouldVerifyWeight(scaledDown, 0), "canary already at 0 replicas -> stop verifying")

	// The preconditions still apply: nothing is verified before there is a stable RS, or once the
	// rollout is fully promoted.
	noStable := newAbortedRollout(pauseStep)
	noStable.Status.StableRS = ""
	assert.False(t, ShouldVerifyWeight(noStable, 0))

	fullyPromoted := newAbortedRollout(pauseStep)
	fullyPromoted.Status.CurrentPodHash = fullyPromoted.Status.StableRS
	assert.False(t, ShouldVerifyWeight(fullyPromoted, 0))
}

func Test_isGenerationObserved(t *testing.T) {
	tests := []struct {
		name string
		ro   *v1alpha1.Rollout
		want bool
	}{
		{
			name: "test parse generation failed",
			ro: &v1alpha1.Rollout{
				Status: v1alpha1.RolloutStatus{
					ObservedGeneration: "invalid",
				},
			},
			want: true,
		},
		{
			name: "test status.generation more than spec.generation",
			ro: &v1alpha1.Rollout{
				Status: v1alpha1.RolloutStatus{
					ObservedGeneration: "10",
				},
				ObjectMeta: metav1.ObjectMeta{
					Generation: 9,
				},
			},
			want: true,
		},
		{
			name: "test status.generation equal to spec.generation",
			ro: &v1alpha1.Rollout{
				Status: v1alpha1.RolloutStatus{
					ObservedGeneration: "10",
				},
				ObjectMeta: metav1.ObjectMeta{
					Generation: 10,
				},
			},
			want: true,
		},
		{
			name: "test status.generation less than spec.generation",
			ro: &v1alpha1.Rollout{
				Status: v1alpha1.RolloutStatus{
					ObservedGeneration: "10",
				},
				ObjectMeta: metav1.ObjectMeta{
					Generation: 11,
				},
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isGenerationObserved(tt.ro); got != tt.want {
				t.Errorf("isGenerationObserved() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCalculateRolloutPluginPhaseReplicaReadiness verifies a RolloutPlugin with no rollout in
// progress is Healthy only once every replica is updated and available.
func TestCalculateRolloutPluginPhaseReplicaReadiness(t *testing.T) {
	converged := v1alpha1.RolloutPluginStatus{
		DesiredReplicas:   3,
		UpdatedReplicas:   3,
		AvailableReplicas: 3,
		StableRevision:    "rev-2",
		UpdatedRevision:   "rev-2",
	}
	tests := []struct {
		name      string
		mutate    func(s *v1alpha1.RolloutPluginStatus)
		wantPhase v1alpha1.RolloutPluginPhase
		wantMsg   string
	}{
		{name: "converged and available", mutate: func(s *v1alpha1.RolloutPluginStatus) {}, wantPhase: v1alpha1.RolloutPluginPhaseHealthy},
		{name: "no revision reported yet", mutate: func(s *v1alpha1.RolloutPluginStatus) { s.StableRevision = "" }, wantPhase: v1alpha1.RolloutPluginPhaseProgressing, wantMsg: "waiting for the workload's revision"},
		{name: "stable behind updated", mutate: func(s *v1alpha1.RolloutPluginStatus) { s.StableRevision = "rev-1" }, wantPhase: v1alpha1.RolloutPluginPhaseProgressing, wantMsg: "waiting for pods to converge"},
		{name: "replicas not updated", mutate: func(s *v1alpha1.RolloutPluginStatus) { s.UpdatedReplicas = 2 }, wantPhase: v1alpha1.RolloutPluginPhaseProgressing, wantMsg: "more replicas need to be updated"},
		{name: "replicas not available", mutate: func(s *v1alpha1.RolloutPluginStatus) { s.AvailableReplicas = 2 }, wantPhase: v1alpha1.RolloutPluginPhaseProgressing, wantMsg: "updated replicas are still becoming available"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := *converged.DeepCopy()
			tt.mutate(&status)
			phase, msg := CalculateRolloutPluginPhase(v1alpha1.RolloutPluginSpec{}, status)
			assert.Equal(t, tt.wantPhase, phase)
			assert.Equal(t, tt.wantMsg, msg)
		})
	}
}
