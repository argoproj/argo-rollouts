package rollout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	core "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	resourceversionutil "github.com/argoproj/argo-rollouts/utils/resourceversion"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

var (
	noTimestamp = metav1.Time{}
)

func newBlueGreenRollout(name string, replicas int, revisionHistoryLimit *int32, activeSvc string, previewSvc string) *v1alpha1.Rollout {
	rollout := newRollout(name, replicas, revisionHistoryLimit, map[string]string{"foo": "bar"})
	abortScaleDownDelaySeconds := int32(0)
	rollout.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{
		ActiveService:              activeSvc,
		PreviewService:             previewSvc,
		AbortScaleDownDelaySeconds: &abortScaleDownDelaySeconds,
	}
	pastTime := metav1.Time{Time: timeutil.MetaNow().Time.Add(time.Second * -10)}
	rollout.Status.Duration = &v1alpha1.RolloutDurationStatus{
		RolloutStartedAt: &pastTime,
	}
	rollout.Status.CurrentStepHash = conditions.ComputeStepHash(rollout)
	rollout.Status.CurrentPodHash = hash.ComputePodTemplateHash(&rollout.Spec.Template, rollout.Status.CollisionCount)
	return rollout
}

func TestBlueGreenCompletedRolloutRestart(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Status.Conditions = []v1alpha1.RolloutCondition{}

	completedHealthyCond := conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionFalse, conditions.RolloutHealthyReason, conditions.RolloutNotHealthyMessage)
	conditions.SetRolloutCondition(&r.Status, *completedHealthyCond)
	completedCond, _ := newCompletedCondition(true)
	conditions.SetRolloutCondition(&r.Status, completedCond)

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	previewSvc := newService("preview", 80, nil, r)
	activeSvc := newService("active", 80, nil, r)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	rs := newReplicaSet(r, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	generatedConditions := generateConditionsPatchWithCompletedHealthy(false, conditions.ReplicaSetUpdatedReason, rs, false, "", false, true)

	f.expectCreateReplicaSetAction(rs)                          // create replica set
	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r) // update rollout conditions
	f.expectGetRolloutAction(r)                                 // second reconciliation
	servicePatchIndex := f.expectPatchServiceAction(previewSvc, rsPodHash)
	f.expectPatchReplicaSetAction(rs) // scale up RS
	expectedPatchWithoutSubs := `{
		"status":{
			"blueGreen" : {
				"previewSelector": "%s"
			},
			"conditions": %s,
			"selector": "foo=bar",
			"stableRS": "%s",
			"phase": "Progressing",
			"message": "more replicas need to be updated",
			"duration": {
				"completionStatus": "Promoted"
			}
		}
	}`
	expectedPatch := calculatePatch(r, fmt.Sprintf(expectedPatchWithoutSubs, rsPodHash, generatedConditions, rsPodHash))
	patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r, expectedPatch)
	f.runWithSyncs(getKey(r, t), 2)

	f.verifyPatchedService(servicePatchIndex, rsPodHash, "")

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	updatedProgressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, updatedProgressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, updatedProgressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, updatedProgressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, rs.Name), updatedProgressingCondition.Message)

	patch := f.getPatchedRollout(patchRolloutIndex)
	assert.Equal(t, expectedPatch, patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

func TestBlueGreenCreatesReplicaSet(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Status.Conditions = []v1alpha1.RolloutCondition{}
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	previewSvc := newService("preview", 80, nil, r)
	activeSvc := newService("active", 80, nil, r)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	rs := newReplicaSet(r, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	generatedConditions := generateConditionsPatchWithCompleted(false, conditions.ReplicaSetUpdatedReason, rs, false, "", true)

	f.expectCreateReplicaSetAction(rs)                          // sync 1: create replica set
	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r) // sync 1: set Progressing condition, then exit early
	f.expectGetRolloutAction(r)                                 // re-seed between syncs
	servicePatchIndex := f.expectPatchServiceAction(previewSvc, rsPodHash)
	f.expectPatchReplicaSetAction(rs) // sync 2: scale up RS
	expectedPatchWithoutSubs := `{
		"status":{
			"blueGreen" : {
				"previewSelector": "%s"
			},
			"conditions": %s,
			"selector": "foo=bar",
			"stableRS": "%s",
			"phase": "Progressing",
			"message": "more replicas need to be updated",
			"duration": {
				"completionStatus": "Promoted"
			}
		}
	}`
	expectedPatch := calculatePatch(r, fmt.Sprintf(expectedPatchWithoutSubs, rsPodHash, generatedConditions, rsPodHash))
	patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r, expectedPatch)
	f.runWithSyncs(getKey(r, t), 2)

	f.verifyPatchedService(servicePatchIndex, rsPodHash, "")

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	updatedProgressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, updatedProgressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, updatedProgressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, updatedProgressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, rs.Name), updatedProgressingCondition.Message)

	patch := f.getPatchedRollout(patchRolloutIndex)
	assert.Equal(t, expectedPatch, patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

// TestBlueGreenSetPreviewService ensures the preview service is set to the desired ReplicaSet
func TestBlueGreenSetPreviewService(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	rs := newReplicaSetWithStatus(r, 1, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)

	previewSvc := newService("preview", 80, nil, r)
	selector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rsPodHash}
	activeSvc := newService("active", 80, selector, r)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

	servicePatch := f.expectPatchServiceAction(previewSvc, rsPodHash)
	f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))

	f.verifyPatchedService(servicePatch, rsPodHash, "")
}

// TestBlueGreenProgressDeadlineAbort tests aborting an update if it is timeout
func TestBlueGreenProgressDeadlineAbort(t *testing.T) {
	// Two cases to be tested:
	//   1. the rollout is making progress, but timeout just happens
	//   2. the rollout is not making progress due to timeout and the rollout spec
	//      is changed to set ProgressDeadlineAbort
	tests := []bool{true, false}

	var runRolloutProgressDeadlineAbort func(isTimeout bool)
	runRolloutProgressDeadlineAbort = func(isTimeout bool) {
		f := newFixture(t)
		defer f.Close()

		// Established rollout (rs1 is stable and active) with an in-flight update (rs2).
		// This is not a new deployment: a stable ReplicaSet already exists, so progress-deadline
		// abort applies to ithe in-flight update that has tmed out.
		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		progressDeadlineSeconds := int32(1)
		r1.Spec.ProgressDeadlineSeconds = &progressDeadlineSeconds
		r1.Spec.ProgressDeadlineAbort = true
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 0) // new RS is not yet available, so the update is stuck in-flight
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2.Status.StableRS = rs1PodHash
		r2.Status.BlueGreen.ActiveSelector = rs1PodHash
		r2.Status.BlueGreen.PreviewSelector = rs2PodHash
		r2.Status.UpdatedReplicas = 1
		r2.Status.ReadyReplicas = 1
		r2.Status.AvailableReplicas = 1

		var progressingTimeoutCond *v1alpha1.RolloutCondition
		if isTimeout {
			msg := fmt.Sprintf("ReplicaSet %q has timed out progressing.", "foo-"+rs2PodHash)
			progressingTimeoutCond = conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
		} else {
			progressingTimeoutCond = conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, conditions.TimedOutReason, conditions.TimedOutReason)
		}
		conditions.SetRolloutCondition(&r2.Status, *progressingTimeoutCond)

		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)

		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
		f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

		f.kubeobjects = append(f.kubeobjects, rs1, rs2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

		patchIndex := f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))

		f.verifyPatchedRolloutAborted(patchIndex, "foo-"+rs2PodHash)
	}

	for _, tc := range tests {
		runRolloutProgressDeadlineAbort(tc)
	}
}

// TestSetServiceManagedBy ensures the managed by annotation is set in the service is set
func TestSetServiceManagedBy(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	rs := newReplicaSetWithStatus(r, 1, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)

	previewSvc := newService("preview", 80, nil, r)
	selector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rsPodHash}
	activeSvc := newService("active", 80, selector, r)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

	servicePatch := f.expectPatchServiceAction(previewSvc, rsPodHash)
	f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))

	f.verifyPatchedService(servicePatch, rsPodHash, "")
}

func TestBlueGreenHandlePause(t *testing.T) {
	t.Run("NoPauseIfNewRSIsNotHealthy", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 2, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 2, 2)
		rs2 := newReplicaSetWithStatus(r2, 2, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 2, 2, 4, 2, false, true, false)

		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		patchRolloutIndex := f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))

		patch := f.getPatchedRollout(patchRolloutIndex)
		assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
	})
	t.Run("AddPause", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)
		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		addPauseConditionPatchIndex := f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))

		patch := f.getPatchedRollout(addPauseConditionPatchIndex)
		f.run(getKey(r2, t))

		expectedPatch := `{
			"status": {
				"pauseConditions": [{
					"reason": "%s",
					"startTime": "%s"
				}],
				"controllerPause": true,
				"phase": "Paused",
				"message": "BlueGreenPause",
				"duration": {
					"manualPauseStartedAt": "%s"
				}
			}
		}`
		now := timeutil.Now().UTC().Format(time.RFC3339)
		assert.JSONEq(t, calculatePatch(r2, fmt.Sprintf(expectedPatch, v1alpha1.PauseReasonBlueGreenPause, now, now)), patch)

	})

	t.Run("AddPausedConditionWhilePaused", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, false)
		r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))

		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

		// The generation is already observed, so the only change is checkPausedConditions adding the
		// paused/progressing conditions in a single patch (no observedGeneration change).
		addPauseConditionPatchIndex := f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))

		patch := f.getPatchedRollout(addPauseConditionPatchIndex)
		expectedPatch := `{
			"status": {
				"conditions": %s
			}
		}`
		addedConditions := generateConditionsPatchWithPause(true, conditions.RolloutPausedReason, rs2, true, "", true, false)
		assert.JSONEq(t, cleanPatch(fmt.Sprintf(expectedPatch, addedConditions)), patch)
	})

	t.Run("NoActionsAfterPausing", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, false)
		progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		pausedCondition, _ := newPausedCondition(true)
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)

		completedCondition, _ := newCompletedCondition(false)
		conditions.SetRolloutCondition(&r2.Status, completedCondition)
		r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		patchIndex := f.expectPatchRolloutActionWithPatch(r2, OnlyObservedGenerationPatch)
		f.run(getKey(r2, t))
		patch := f.getPatchedRollout(patchIndex)
		assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
	})

	t.Run("NoActionsAfterPausedOnInconclusiveRun", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)
		r2.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{
			Templates: []v1alpha1.AnalysisTemplateRef{{
				TemplateName: "test",
			}},
		}

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)
		now := timeutil.MetaNow()
		r2.Status.Duration.ManualPauseStartedAt = &metav1.Time{Time: now.Add(time.Second * -5)}
		r2.Status.PauseConditions = append(r2.Status.PauseConditions, v1alpha1.PauseCondition{
			Reason:    v1alpha1.PauseReasonInconclusiveAnalysis,
			StartTime: now,
		})
		progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		pausedCondition, _ := newPausedCondition(true)
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)
		r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		at := analysisTemplate("test")

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
		f.analysisTemplateLister = append(f.analysisTemplateLister, at)
		f.objects = append(f.objects, at)

		patchIndex := f.expectPatchRolloutActionWithPatch(r2, OnlyObservedGenerationPatch)
		f.run(getKey(r2, t))
		patch := f.getPatchedRollout(patchIndex)
		assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
	})

	t.Run("NoAutoPromoteBeforeDelayTimePasses", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r2 := bumpVersion(r1)
		r2.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, false)
		progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		pausedCondition, _ := newPausedCondition(true)
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)

		completedCondition, _ := newCompletedCondition(false)
		conditions.SetRolloutCondition(&r2.Status, completedCondition)
		r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		patchIndex := f.expectPatchRolloutActionWithPatch(r2, OnlyObservedGenerationPatch)
		f.run(getKey(r2, t))
		patch := f.getPatchedRollout(patchIndex)
		assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
	})

	t.Run("AutoPromoteAfterDelayTimePasses", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r2 := bumpVersion(r1)
		r2.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, false)
		now := timeutil.MetaNow()
		before := metav1.NewTime(now.Add(-1 * time.Minute))
		r2.Status.PauseConditions[0].StartTime = before
		r2.Status.ControllerPause = true
		progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		pausedCondition, _ := newPausedCondition(true)
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)
		r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		expectedPatchWithoutSubs := `{
			"status": {
				"blueGreen": {
					"activeSelector": "%s"
				},
				"stableRS": "%s",
				"pauseConditions": null,
				"controllerPause": null,
				"selector": "foo=bar,rollouts-pod-template-hash=%s",
				"phase": "Healthy",
				"message": null,
				"duration": {
					"completionStatus": "Promoted",
					"finishedAt": "%s"
				}
			}
		}`
		expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, rs2PodHash, rs2PodHash, rs2PodHash, now.UTC().Format(time.RFC3339)))
		f.expectPatchServiceAction(activeSvc, rs2PodHash)
		patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
		f.run(getKey(r2, t))

		rolloutPatch := f.getPatchedRolloutWithoutConditions(patchRolloutIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
		f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
	})

	t.Run("NoAutoPromoteAfterDelayTimePassesIfUserPaused", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r2 := bumpVersion(r1)
		r2.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, false)
		now := timeutil.MetaNow()
		before := metav1.NewTime(now.Add(-1 * time.Minute))
		r2.Status.PauseConditions[0].StartTime = before
		r2.Status.ControllerPause = true
		r2.Spec.Paused = true
		r2.Status.Duration.ManualPauseStartedAt = &before
		progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		pausedCondition, _ := newPausedCondition(true)
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)

		completedCondition, _ := newCompletedCondition(false)
		conditions.SetRolloutCondition(&r2.Status, completedCondition)
		r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
		patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
		f.run(getKey(r2, t))

		rolloutPatch := f.getPatchedRollout(patchRolloutIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
	})

	t.Run("NoPauseWhenAutoPromotionEnabledIsNotSet", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "")
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, "", rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)
		r2.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](10)

		progressingCondition, _ := newProgressingCondition(conditions.NewReplicaSetReason, rs2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc)

		servicePatchIndex := f.expectPatchServiceAction(activeSvc, rs2PodHash)

		generatedConditions := generateConditionsPatchWithCompleted(true, conditions.ReplicaSetUpdatedReason, rs2, true, "", true)
		newSelector := metav1.FormatLabelSelector(rs2.Spec.Selector)
		expectedPatchWithoutSubs := `{
			"status": {
				"blueGreen": {
					"activeSelector": "%s"
				},
				"stableRS": "%s",
				"conditions": %s,
				"selector": "%s",
				"phase": "Healthy",
				"message": null,
				"duration": {
					"completionStatus": "Promoted",
					"finishedAt": "%s"
				}
			}
		}`
		now := timeutil.MetaNow().UTC().Format(time.RFC3339)
		expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, rs2PodHash, rs2PodHash, generatedConditions, newSelector, now))
		patchIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
		f.run(getKey(r2, t))
		f.verifyPatchedService(servicePatchIndex, rs2PodHash, "")

		rolloutPatch := f.getPatchedRollout(patchIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
		f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
	})

	t.Run("PauseWhenAutoPromotionEnabledIsFalse", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2 = updateBlueGreenRolloutStatus(r2, "", rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)

		progressingCondition, _ := newProgressingCondition(conditions.NewReplicaSetReason, rs2, "")
		conditions.SetRolloutCondition(&r2.Status, progressingCondition)

		completedCondition, _ := newCompletedCondition(false)
		conditions.SetRolloutCondition(&r2.Status, completedCondition)
		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc)

		now := timeutil.MetaNow().UTC().Format(time.RFC3339)
		expectedPatchWithoutSubs := `{
			"status": {
				"pauseConditions": [{
					"reason":"%s",
					"startTime": "%s"
				}],
				"controllerPause": true,
				"phase": "Paused",
				"message": "BlueGreenPause",
				"duration": {
					"manualPauseStartedAt": "%s"
				}
			}
		}`
		expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, v1alpha1.PauseReasonBlueGreenPause, now, now))
		patchIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
		f.run(getKey(r2, t))

		rolloutPatch := f.getPatchedRollout(patchIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
	})

	t.Run("SkipPauseReconcileWhenActiveHasPodHashSelector", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r1 = updateBlueGreenRolloutStatus(r1, "", "", "", 1, 1, 1, 1, false, false, false)

		activeSelector := map[string]string{"foo": "bar"}

		activeSvc := newService("active", 80, activeSelector, r1)

		f.objects = append(f.objects, r1)
		f.kubeobjects = append(f.kubeobjects, activeSvc, rs1)
		f.rolloutLister = append(f.rolloutLister, r1)
		f.replicaSetLister = append(f.replicaSetLister, rs1)
		f.serviceLister = append(f.serviceLister, activeSvc)

		servicePatchIndex := f.expectPatchServiceAction(activeSvc, rs1PodHash)
		expectedPatchWithoutSubs := `{
			"status": {
				"blueGreen": {
					"activeSelector": "%s"
				},
				"stableRS": "%s",
				"conditions": %s,
				"selector": "%s",
				"phase": "Healthy",
				"message": null,
				"duration": {
					"completionStatus": "Promoted",
					"finishedAt": "%s"
				}
			}
		}`

		generateConditions := generateConditionsPatchWithCompleted(true, conditions.ReplicaSetUpdatedReason, rs1, false, "", true)
		newSelector := metav1.FormatLabelSelector(rs1.Spec.Selector)
		now := timeutil.MetaNow().UTC().Format(time.RFC3339)
		expectedPatch := calculatePatch(r1, fmt.Sprintf(expectedPatchWithoutSubs, rs1PodHash, rs1PodHash, generateConditions, newSelector, now))
		patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r1, expectedPatch)
		f.run(getKey(r1, t))

		f.verifyPatchedService(servicePatchIndex, rs1PodHash, "")

		rolloutPatch := f.getPatchedRollout(patchRolloutIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
		f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
	})

	t.Run("ContinueAfterUnpaused", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		r2 := bumpVersion(r1)
		r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))

		rs1 := newReplicaSetWithStatus(r1, 1, 1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		r2.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](10)
		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)
		r2.Status.ControllerPause = true
		completedCondition, _ := newCompletedCondition(false)
		conditions.SetRolloutCondition(&r2.Status, completedCondition)
		pausedCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
		conditions.SetRolloutCondition(&r2.Status, pausedCondition)
		pausedDuration := int64(5)
		r2.Status.Duration.ManualPauseStartedAt = &metav1.Time{Time: timeutil.MetaNow().Add(time.Second * -1 * time.Duration(pausedDuration))}

		activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
		activeSvc := newService("active", 80, activeSelector, r2)
		previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
		previewSvc := newService("preview", 80, previewSelector, r2)

		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		servicePatchIndex := f.expectPatchServiceAction(activeSvc, rs2PodHash)
		unpausePatchIndex := f.expectPatchRolloutAction(r2)
		f.expectGetRolloutAction(r2) // second reconciliation
		patchRolloutIndex := f.expectPatchRolloutAction(r2)
		f.runWithSyncs(getKey(r2, t), 2)

		f.verifyPatchedService(servicePatchIndex, rs2PodHash, "")
		unpausePatch := f.getPatchedRollout(unpausePatchIndex)
		_, availableCondition := newAvailableCondition(true)
		_, progressingCondition := newProgressingCondition(conditions.RolloutResumedReason, rs2, "")
		_, compCondition := newCompletedCondition(false)
		unpauseConditions := fmt.Sprintf("[%s, %s, %s]", availableCondition, compCondition, progressingCondition)
		expectedUnpausePatch := `{
			"status": {
				"conditions": %s,
				"duration": {
					"totalManualPauseDurationSeconds": %d,
					"manualPauseStartedAt": null
				}
			}
		}`
		assert.JSONEq(t, cleanPatch(fmt.Sprintf(expectedUnpausePatch, unpauseConditions, pausedDuration)), unpausePatch)

		// By the second reconciliation the rollout has fully promoted to the new ReplicaSet
		// and become healthy. observedGeneration was already persisted in the unpause patch.
		_, available2ndCondition := newAvailableCondition(true)
		_, healthy2ndCondition := newHealthyCondition(true)
		_, progressing2ndCondition := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
		_, completed2ndCondition := newCompletedCondition(true)
		generatedConditions := fmt.Sprintf("[%s, %s, %s, %s]", available2ndCondition, healthy2ndCondition, progressing2ndCondition, completed2ndCondition)
		expectedPatchWithoutSubs := `{
			"status": {
				"blueGreen": {
					"activeSelector": "%s"
				},
				"stableRS": "%s",
				"controllerPause":null,
				"conditions": %s,
				"selector": "%s",
				"phase": "Healthy",
				"message": null,
				"duration": {
					"finishedAt": "%s",
					"completionStatus": "Promoted"
				}
			}
		}`
		now := timeutil.MetaNow().UTC().Format(time.RFC3339)
		newSelector := metav1.FormatLabelSelector(rs2.Spec.Selector)
		expectedPatch := cleanPatch(fmt.Sprintf(expectedPatchWithoutSubs, rs2PodHash, rs2PodHash, generatedConditions, newSelector, now))
		rolloutPatch := f.getPatchedRollout(patchRolloutIndex)
		assert.Equal(t, expectedPatch, rolloutPatch)
	})
}

func TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](10)
	r2 = updateBlueGreenRolloutStatus(r2, "", rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	f.expectPatchServiceAction(s, rs2PodHash)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatchWithoutSubs := `{
		"status":{
			"blueGreen": {
				"activeSelector": "%s"
			},
			"stableRS": "%s",
			"conditions": %s,
			"selector": "%s",
			"phase": "Healthy",
			"message": null,
			"duration": {
				"finishedAt": "%s",
				"completionStatus": "Promoted"
			}
		}
	}`
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	newSelector := metav1.FormatLabelSelector(rs2.Spec.Selector)
	expectedCondition := generateConditionsPatchWithCompleted(true, conditions.ReplicaSetUpdatedReason, rs2, true, "", true)
	expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, rs2PodHash, rs2PodHash, expectedCondition, newSelector, now))
	assert.Equal(t, expectedPatch, patch)
	f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
}

func TestBlueGreenRolloutStatusHPAStatusFieldsActiveSelectorSet(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
	r2 := bumpVersion(r)

	rs1 := newReplicaSetWithStatus(r, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	previewSvc := newService("preview", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r2)

	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 0, 0, 0, 0, true, false, false)
	r2.Status.Selector = ""
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2, previewSvc, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	expectedPatchWithoutSubs := `{
		"status":{
			"HPAReplicas":1,
			"readyReplicas":1,
			"availableReplicas":1,
			"updatedReplicas":1,
			"replicas":2,
			"selector":"foo=bar,rollouts-pod-template-hash=%s"
		}
	}`
	//_, availableStr := newAvailableCondition(true)
	expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, rs1PodHash))

	patchIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
	f.run(getKey(r2, t))

	rolloutPatch := f.getPatchedRolloutWithoutConditions(patchIndex)
	assert.Equal(t, expectedPatch, rolloutPatch)
}

func TestBlueGreenRolloutStatusHPAStatusFieldsNoActiveSelector(t *testing.T) {
	ro := newBlueGreenRollout("foo", 2, nil, "active", "")
	rs := newReplicaSetWithStatus(ro, 1, 1)
	ro.Status.CurrentPodHash = rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	ro.Status.StableRS = rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: ""}, ro)

	progressingCondition, progressingConditionStr := newProgressingCondition(conditions.ReplicaSetUpdatedReason, rs, "")
	conditions.SetRolloutCondition(&ro.Status, progressingCondition)
	ro.Status.Phase, ro.Status.Message = rolloututil.CalculateRolloutPhase(ro.Spec, ro.Status)

	f := newFixture(t)
	defer f.Close()
	f.objects = append(f.objects, ro)
	f.kubeobjects = append(f.kubeobjects, activeSvc)
	f.rolloutLister = append(f.rolloutLister, ro)
	f.replicaSetLister = append(f.replicaSetLister, rs)
	f.serviceLister = append(f.serviceLister, activeSvc)

	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := ctrl.newRolloutContext(ro)
	assert.NoError(t, err)

	err = roCtx.syncRolloutStatusBlueGreen(nil, activeSvc)
	assert.Nil(t, err)
	assert.Len(t, f.client.Actions(), 1)
	result := f.client.Actions()[0].(core.PatchAction).GetPatch()
	_, availableStr := newAvailableCondition(false)
	_, compCond := newCompletedCondition(true)
	expectedPatchWithoutSub := `{
		"status":{
			"HPAReplicas":1,
			"readyReplicas": 1,
			"availableReplicas": 1,
			"updatedReplicas":1,
			"replicas":1,
			"conditions":[%s, %s, %s],
			"selector":"foo=bar"
		}
	}`
	expectedPatch := calculatePatch(ro, fmt.Sprintf(expectedPatchWithoutSub, progressingConditionStr, availableStr, compCond))
	assert.Equal(t, expectedPatch, string(result))
}

func TestBlueGreenRolloutScaleUpdateActiveRS(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	r2 := bumpVersion(r1)

	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2.Spec.Replicas = ptr.To[int32](2)
	f.rolloutLister = append(f.rolloutLister, r2)

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 1, 1, false, true, false)
	f.objects = append(f.objects, r2)
	previewSvc := newService("preview", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r2)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	f.expectPatchReplicaSetAction(rs1)
	f.expectPatchReplicaSetAction(rs2)
	f.expectPatchRolloutAction(r1)

	f.run(getKey(r2, t))
}

func TestBlueGreenRolloutScaleUpdateStableRS(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "active", "")
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	r2 := bumpVersion(r1)

	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	// Make the new RS the active and the old one stable to simulate post-promotion analysis step.
	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs2PodHash, rs1PodHash, 1, 1, 2, 1, false, true, false)

	f.rolloutLister = append(f.rolloutLister, r2)

	f.objects = append(f.objects, r2)
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	f.kubeobjects = append(f.kubeobjects, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc)

	f.expectPatchRolloutAction(r1)

	// Patch the rollout to get it in the state we want (old RS is stable and new is active)
	f.run(getKey(r2, t))
	// Actually update the replicas now that we are in the desired state (old RS is stable and new is active)
	r2.Spec.Replicas = ptr.To[int32](2)

	f.expectPatchReplicaSetAction(rs1)
	f.expectPatchReplicaSetAction(rs2)
	f.run(getKey(r2, t))
}

func TestBlueGreenStableRSReconciliationShouldNotScaleOnFirstTimeRollout(t *testing.T) {
	f := newFixture(t)
	prevOutput := log.StandardLogger().Out
	defer func() {
		log.SetOutput(prevOutput)
	}()
	defer f.Close()

	// Setup Logging capture
	buf := bytes.NewBufferString("")
	log.SetOutput(buf)

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Status.Conditions = []v1alpha1.RolloutCondition{}
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	previewSvc := newService("preview", 80, nil, r)
	activeSvc := newService("active", 80, nil, r)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	rs := newReplicaSet(r, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	generatedConditions := generateConditionsPatchWithCompleted(false, conditions.ReplicaSetUpdatedReason, rs, false, "", true)

	f.expectCreateReplicaSetAction(rs)                // sync 1: create RS
	f.expectUpdateRolloutStatusAction(r)              // sync 1: update conditions
	f.expectGetRolloutAction(r)                       // re-seed between syncs
	f.expectPatchServiceAction(previewSvc, rsPodHash) // sync 2
	f.expectPatchReplicaSetAction(rs)                 // sync 2: scale up RS
	expectedPatchWithoutSubs := `{
		"status":{
			"blueGreen" : {
				"previewSelector": "%s"
			},
			"conditions": %s,
			"selector": "foo=bar",
			"stableRS": "%s",
			"phase": "Progressing",
			"message": "more replicas need to be updated"
		}
	}`
	expectedPatch := calculatePatch(r, fmt.Sprintf(expectedPatchWithoutSubs, rsPodHash, generatedConditions, rsPodHash))
	f.expectPatchRolloutActionWithPatch(r, expectedPatch) // sync 2: patch status
	f.runWithSyncs(getKey(r, t), 2)

	logMessage := buf.String()
	assert.True(t, strings.Contains(logMessage, "msg=\"Stable ReplicaSet doesn't exist and hence no reconciliation is required.\""), logMessage)
}

func TestPreviewReplicaCountHandleScaleUpPreviewCheckPoint(t *testing.T) {
	t.Run("TrueAfterMeetingMinAvailable", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 5, nil, "active", "")
		r1.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](3)
		rs1 := newReplicaSetWithStatus(r1, 5, 5)
		r2 := bumpVersion(r1)

		rs2 := newReplicaSetWithStatus(r2, 3, 3)
		f.kubeobjects = append(f.kubeobjects, rs1, rs2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r2)

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 3, 3, 8, 5, false, true, false)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc)
		f.serviceLister = append(f.serviceLister, activeSvc)

		patchIndex := f.expectPatchRolloutAction(r1)
		f.run(getKey(r2, t))
		patch := f.getPatchedRollout(patchIndex)

		assert.Contains(t, patch, `"scaleUpPreviewCheckPoint":true`)

	})
	t.Run("FalseAfterActiveServiceSwitch", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 5, nil, "active", "")
		r1.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](3)
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
		rs1 := newReplicaSetWithStatus(r1, 5, 5)
		r2 := bumpVersion(r1)

		rs2 := newReplicaSetWithStatus(r2, 5, 5)
		f.kubeobjects = append(f.kubeobjects, rs1, rs2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 5, 5, 8, 5, false, true, false)
		r2.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc)
		f.serviceLister = append(f.serviceLister, activeSvc)

		patchIndex := f.expectPatchRolloutAction(r1)

		f.run(getKey(r2, t))
		patch := f.getPatchedRollout(patchIndex)
		assert.Contains(t, patch, `"scaleUpPreviewCheckPoint":null`)
	})
	t.Run("TrueWhenScalingUpPreview", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		r1 := newBlueGreenRollout("foo", 5, nil, "active", "")
		r1.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](3)
		rs1 := newReplicaSetWithStatus(r1, 5, 5)
		r2 := bumpVersion(r1)

		rs2 := newReplicaSetWithStatus(r2, 3, 3)
		f.kubeobjects = append(f.kubeobjects, rs1, rs2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

		activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r2)

		r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 5, 5, 8, 5, false, true, false)
		r2.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)
		f.kubeobjects = append(f.kubeobjects, activeSvc)
		f.serviceLister = append(f.serviceLister, activeSvc)

		f.expectPatchReplicaSetAction(rs1)
		f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))
	})
}

func TestBlueGreenRolloutIgnoringScalingUsePreviewRSCount(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r1.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](3)
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs1.Spec.Replicas = ptr.To[int32](2)
	rs1.Annotations[annotations.DesiredReplicasAnnotation] = "2"
	r2 := bumpVersion(r1)

	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	previewSvc := newService("preview", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r2)

	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 2, 1, 1, 1, false, true, true)
	// Scaling up the rollout
	r2.Spec.Replicas = ptr.To[int32](2)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	rs2idx := f.expectPatchReplicaSetAction(rs2)
	f.expectPatchRolloutAction(r1)

	f.run(getKey(r2, t))
	rs2Updated := f.getPatchedReplicaSet(rs2idx)
	assert.Equal(t, int32(3), *rs2Updated.Spec.Replicas)
	assert.Equal(t, "2", rs2Updated.Annotations[annotations.DesiredReplicasAnnotation])
}

func TestBlueGreenRolloutCompleted(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs2)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 1, 1, false, true, true)
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	patchIndex := f.expectPatchRolloutAction(r1)

	f.run(getKey(r2, t))

	newConditions := generateConditionsPatchWithHealthy(true, conditions.NewRSAvailableReason, rs2, true, "", true, true)
	expectedPatch := fmt.Sprintf(`{
		"status":{
			"conditions":%s
		}
	}`, newConditions)
	patch := f.getPatchedRollout(patchIndex)
	assert.Equal(t, cleanPatch(expectedPatch), patch)
}

func TestBlueGreenRolloutCompletedFalse(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	// A blue-green rollout waiting for promotion
	r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)

	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
	activeSvc := newService("active", 80, activeSelector, r2)
	previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	previewSvc := newService("preview", 80, previewSelector, r2)

	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, true)
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))

	// Configure the rollout as already healthy and paused waiting for promotion
	healthyCondition, _ := newHealthyCondition(true)
	conditions.SetRolloutCondition(&r2.Status, healthyCondition)
	progressingCondition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionUnknown, conditions.RolloutPausedReason, conditions.RolloutPausedMessage)
	conditions.SetRolloutCondition(&r2.Status, *progressingCondition)
	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2, activeSvc, previewSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	rolloutPatch := v1alpha1.Rollout{}
	err := json.Unmarshal([]byte(patch), &rolloutPatch)
	assert.NoError(t, err)

	healthyCond := conditions.GetRolloutCondition(rolloutPatch.Status, v1alpha1.RolloutHealthy)
	assert.NotNil(t, healthyCond)
	assert.Equal(t, corev1.ConditionFalse, healthyCond.Status)

	completedCond := conditions.GetRolloutCondition(rolloutPatch.Status, v1alpha1.RolloutCompleted)
	assert.NotNil(t, completedCond)
	assert.Equal(t, corev1.ConditionFalse, completedCond.Status)
}

func TestBlueGreenUnableToReadScaleDownAt(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = "Abcd123"

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))
	updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(0), *updatedRS.Spec.Replicas)
	patch := f.getPatchedRollout(patchIndex)

	expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
	assert.Equal(t, expectedPatch, patch)

}

func TestBlueGreenNotReadyToScaleDownOldReplica(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	inTheFuture := timeutil.Now().Add(10 * time.Second).UTC().Format(time.RFC3339)

	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
	assert.Equal(t, expectedPatch, patch)
}

func TestBlueGreenReadyToScaleDownOldReplica(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	inThePast := timeutil.Now().Add(-10 * time.Second).UTC().Format(time.RFC3339)

	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inThePast

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))
	updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(0), *updatedRS.Spec.Replicas)
	// A merge patch removes an annotation by naming it with a null value.
	assert.Contains(t, f.getReplicaSetScalePatch(updatedRSIndex), fmt.Sprintf(`"%s":null`, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey))

	patch := f.getPatchedRollout(patchIndex)
	//TODO: fix
	expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
	assert.Equal(t, expectedPatch, patch)
}

// TestBlueGreenClearsCanaryWeights verifies that traffic weights recorded while the rollout used
// the canary strategy are cleared once it uses blue-green. Otherwise the canary's stable
// ReplicaSet stays "referenced" and is never scaled down (issue #4223).
func TestBlueGreenClearsCanaryWeights(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	r2.Status.Canary.Weights = &v1alpha1.TrafficWeights{
		Canary: v1alpha1.WeightDestination{PodTemplateHash: rs1PodHash},
		Stable: v1alpha1.WeightDestination{Weight: 100, PodTemplateHash: rs1PodHash},
	}
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := calculatePatch(r2, `{
		"status": {
			"observedGeneration": "",
			"canary": {"weights": null}
		}
	}`)
	assert.Equal(t, expectedPatch, patch)
}

func TestFastRollback(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	//Setting the scaleDownAt time
	inTheFuture := timeutil.Now().Add(10 * time.Second).UTC().Format(time.RFC3339)
	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture
	rs2.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	// Switch back to version 1
	r2.Spec.Template = r1.Spec.Template
	r2.Annotations[annotations.RevisionAnnotation] = "3"
	r2.Status.CurrentPodHash = rs1PodHash
	rs1.Annotations[annotations.RevisionAnnotation] = "3"

	r2 = updateBlueGreenRolloutStatus(r2, "", rs1PodHash, rs1PodHash, 1, 1, 2, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	f.expectPatchReplicaSetAction(rs1)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
	assert.Equal(t, expectedPatch, patch)
}

func TestBlueGreenScaleDownLimit(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)
	r3.Spec.Strategy.BlueGreen.ScaleDownDelayRevisionLimit = ptr.To[int32](1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs3 := newReplicaSetWithStatus(r3, 1, 1)
	rs3PodHash := rs3.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	//Setting the scaleDownAt time
	inTheFuture := timeutil.MetaNow().Add(10 * time.Second).UTC().Format(time.RFC3339)
	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture
	rs2.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs3PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2, rs3)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)

	r3 = updateBlueGreenRolloutStatus(r3, "", rs3PodHash, rs3PodHash, 1, 1, 3, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r3)
	f.objects = append(f.objects, r3)
	f.serviceLister = append(f.serviceLister, s)

	updateRSIndex := f.expectPatchReplicaSetAction(rs1)
	patchIndex := f.expectPatchRolloutAction(r3)
	f.run(getKey(r3, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := calculatePatch(r3, OnlyObservedGenerationPatch)
	assert.Equal(t, expectedPatch, patch)

	updatedRS := f.getPatchedReplicaSet(updateRSIndex)
	assert.Equal(t, int32(0), *updatedRS.Spec.Replicas)
	assert.Equal(t, rs1.Name, updatedRS.Name)
}

// TestBlueGreenAbort Switches active service back to previous ReplicaSet when Rollout is aborted
func TestBlueGreenAbort(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)
	r2.Status.Abort = true
	now := timeutil.MetaNow()
	r2.Status.AbortedAt = &now

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	serviceSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	s := newService("bar", 80, serviceSelector, r2)
	f.kubeobjects = append(f.kubeobjects, s, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs1PodHash, 1, 1, 2, 1, false, true, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.serviceLister = append(f.serviceLister, s)

	f.expectPatchServiceAction(s, rs1PodHash)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))
	expectedConditions := generateConditionsPatch(true, conditions.RolloutAbortedReason, r2, true, "", false)
	expectedPatch := fmt.Sprintf(`{
		"status": {
			"blueGreen": {
				"activeSelector": "%s"
			},
			"conditions": %s,
			"selector": "foo=bar,rollouts-pod-template-hash=%s",
			"phase": "Degraded",
			"message": "%s: %s"
		}
	}`, rs1PodHash, expectedConditions, rs1PodHash, conditions.RolloutAbortedReason, fmt.Sprintf(conditions.RolloutAbortedMessage, 2))
	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
}

func TestBlueGreenHandlePauseAutoPromoteWithConditions(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r2 := bumpVersion(r1)
	r2.Spec.Strategy.BlueGreen.AutoPromotionSeconds = 10

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2 = updateBlueGreenRolloutStatus(r2, rs2PodHash, rs1PodHash, rs1PodHash, 1, 1, 2, 1, true, true, true)
	now := timeutil.MetaNow()
	before := metav1.NewTime(now.Add(-1 * time.Minute))
	r2.Status.PauseConditions[0].StartTime = before
	r2.Status.ControllerPause = true
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)
	r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)
	//completedCondition, _ := newCompletedCondition(true)
	//conditions.SetRolloutCondition(&r2.Status, completedCondition)
	r2.Status.Phase, r2.Status.Message = rolloututil.CalculateRolloutPhase(r2.Spec, r2.Status)

	activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}
	activeSvc := newService("active", 80, activeSelector, r2)
	previewSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	previewSvc := newService("preview", 80, previewSelector, r2)

	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc, rs1, rs2)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	expectedPatchWithoutSubs := `{
			"status": {
				"blueGreen": {
					"activeSelector": "%s"
				},
				"conditions": [%s, %s, %s, %s],
				"stableRS": "%s",
				"pauseConditions": null,
				"controllerPause": null,
				"selector": "foo=bar,rollouts-pod-template-hash=%s",
				"phase": "Healthy",
				"message": null
			}
		}`
	availableCondBytes, err := json.Marshal(r2.Status.Conditions[0])
	assert.Nil(t, err)
	updatedProgressingCond, _ := newProgressingCondition(conditions.ReplicaSetUpdatedReason, rs2, "")
	progressingCondBytes, err := json.Marshal(updatedProgressingCond)
	assert.Nil(t, err)
	pausedCondBytes, err := json.Marshal(r2.Status.Conditions[3])
	assert.Nil(t, err)
	completeCond, _ := newCompletedCondition(true)
	completeCondBytes, err := json.Marshal(completeCond)
	assert.Nil(t, err)
	expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchWithoutSubs, rs2PodHash, string(availableCondBytes), string(completeCondBytes), string(pausedCondBytes), string(progressingCondBytes), rs2PodHash, rs2PodHash))
	f.expectPatchServiceAction(activeSvc, rs2PodHash)
	patchRolloutIndex := f.expectPatchRolloutActionWithPatch(r2, expectedPatch)
	f.run(getKey(r2, t))

	rolloutPatch := f.getPatchedRollout(patchRolloutIndex)
	assert.Equal(t, expectedPatch, rolloutPatch)
}

// Verifies with blue-green, we add a scaledown delay to the old ReplicaSet after promoting desired
// ReplicaSet to stable.
// NOTE: As of v1.1, scale down delays are added to  ReplicaSets on *subsequent* reconciliations
// after the desired RS has been promoted to stable
func TestBlueGreenAddScaleDownDelay(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 1, nil, "active", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	completedCondition, _ := newHealthyCondition(true)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)
	progressingCondition, _ := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	activeSelector := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}
	activeSvc := newService("active", 80, activeSelector, r2)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	rs1Patch := f.expectPatchReplicaSetAction(rs1) // set scale-down-deadline annotation
	f.run(getKey(r2, t))

	f.verifyPatchedReplicaSet(rs1Patch, 30)
}

// Once a blue-green Rollout is fully promoted, its stable ReplicaSet is also its new ReplicaSet, and both
// reconcileBlueGreenStableReplicaSet and reconcileNewReplicaSet scale it. A change of spec.replicas must be sent, and
// reported, once.
func TestBlueGreenFullyPromotedScalesReplicaSetOnce(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "")
	rs := newReplicaSetWithStatus(r, 1, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r = updateBlueGreenRolloutStatus(r, "", rsPodHash, rsPodHash, 1, 1, 1, 1, false, true, true)
	r.Spec.Replicas = ptr.To[int32](2)
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rsPodHash}, r)

	f.kubeobjects = append(f.kubeobjects, rs, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs)
	f.serviceLister = append(f.serviceLister, activeSvc)
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	scaleIndex := f.expectPatchReplicaSetAction(rs)
	f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))

	assert.Equal(t, int32(2), *f.getPatchedReplicaSet(scaleIndex).Spec.Replicas)
	scalingEvents := 0
	for _, event := range f.events {
		if event == conditions.ScalingReplicaSetReason {
			scalingEvents++
		}
	}
	assert.Equal(t, 1, scalingEvents, "events: %v", f.events)
}

// When the stable ReplicaSet is also the new one, c.newRS can be a newer copy of it than c.stableRS: rolloutBlueGreen
// takes c.newRS from syncReplicaSetRevision, which returns the ReplicaSet as the API server stored it after an
// update. reconcileBlueGreenStableReplicaSet must scale that copy and must not put the older one in its place.
func TestReconcileBlueGreenStableReplicaSetKeepsNewerCopyOfNewRS(t *testing.T) {
	newContext := func(t *testing.T, rolloutReplicas int) (*rolloutContext, *k8sfake.Clientset, *appsv1.ReplicaSet, *appsv1.ReplicaSet) {
		t.Helper()
		ro := newBlueGreenRollout("foo", rolloutReplicas, nil, "active", "")
		// The copy from the informer, read at the start of the reconcile.
		cached := newReplicaSetWithStatus(ro, 1, 1)
		cached.ResourceVersion = "100"
		// The copy syncReplicaSetRevision returned after it bumped the revision, which is also what the API has.
		synced := cached.DeepCopy()
		synced.ResourceVersion = "101"
		synced.Annotations[annotations.RevisionAnnotation] = "4"
		kubeclient := k8sfake.NewSimpleClientset(synced.DeepCopy())
		roCtx := &rolloutContext{
			log:      logutil.WithRollout(ro),
			rollout:  ro,
			stableRS: cached,
			newRS:    synced,
			reconcilerBase: reconcilerBase{
				kubeclientset:            kubeclient,
				recorder:                 record.NewFakeEventRecorder(),
				replicaSetVersionTracker: resourceversionutil.NewTracker(),
			},
			pauseContext: &pauseContext{rollout: ro},
		}
		return roCtx, kubeclient, cached, synced
	}

	t.Run("nothing to scale", func(t *testing.T) {
		roCtx, kubeclient, _, synced := newContext(t, 1)

		require.NoError(t, roCtx.reconcileBlueGreenStableReplicaSet())

		assert.Empty(t, kubeclient.Actions())
		assert.Same(t, synced, roCtx.newRS, "c.newRS must stay the newer copy")
		assert.Same(t, synced, roCtx.stableRS)
	})
	t.Run("scaled", func(t *testing.T) {
		roCtx, kubeclient, _, synced := newContext(t, 2)

		require.NoError(t, roCtx.reconcileBlueGreenStableReplicaSet())

		require.Len(t, kubeclient.Actions(), 1)
		patch, ok := kubeclient.Actions()[0].(core.PatchAction)
		require.True(t, ok, "expected a patch, got %s", kubeclient.Actions()[0].GetVerb())
		assert.JSONEq(t, fmt.Sprintf(`{"metadata":{"uid":"%s"},"spec":{"replicas":2}}`, synced.UID), string(patch.GetPatch()))
		// Both are the ReplicaSet as the API has it after the scale: scaled, and with the newer revision.
		assert.Same(t, roCtx.newRS, roCtx.stableRS)
		assert.Equal(t, int32(2), *roCtx.newRS.Spec.Replicas)
		assert.Equal(t, "4", roCtx.newRS.Annotations[annotations.RevisionAnnotation])
		// reconcileNewReplicaSet, which runs next, has nothing left to scale.
		scaled, err := roCtx.reconcileNewReplicaSet()
		require.NoError(t, err)
		assert.False(t, scaled)
		assert.Len(t, kubeclient.Actions(), 1)
	})
}

func TestBlueGreenRollbackNotAbortedAfterProgressDeadline(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 2, nil, "active", "")
	progressDeadlineSeconds := int32(20)
	r1.Spec.ProgressDeadlineSeconds = &progressDeadlineSeconds
	r1.Spec.ProgressDeadlineAbort = true
	r1.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](600)
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 2, 2)
	rs2 := newReplicaSetWithStatus(r2, 2, 2)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	inTheFuture := timeutil.Now().Add(600 * time.Second).UTC().Format(time.RFC3339)
	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture

	// Roll back from the healthy, promoted revision 2 back to revision 1 after
	// progressDeadlineSeconds has elapsed since the previous update completed.
	rRollback := updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 2, 2, 4, 2, false, true, true)
	rRollback.Spec.Template = r1.Spec.Template
	rRollback.Generation = r2.Generation + 1
	rRollback.Status.ObservedGeneration = strconv.FormatInt(r2.Generation, 10)
	rRollback.Status.CurrentPodHash = rs2PodHash
	rRollback.Annotations[annotations.RevisionAnnotation] = "3"
	rs1.Annotations[annotations.RevisionAnnotation] = "3"

	pastCompletion := metav1.Time{Time: timeutil.Now().Add(-30 * time.Second)}
	conditions.SetRolloutCondition(&rRollback.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionTrue, conditions.RolloutHealthyReason, conditions.RolloutHealthyMessage))
	conditions.RemoveRolloutCondition(&rRollback.Status, v1alpha1.RolloutProgressing)
	conditions.SetRolloutCondition(&rRollback.Status, v1alpha1.RolloutCondition{
		Type:               v1alpha1.RolloutProgressing,
		Status:             corev1.ConditionTrue,
		LastUpdateTime:     pastCompletion,
		LastTransitionTime: pastCompletion,
		Reason:             conditions.NewRSAvailableReason,
		Message:            fmt.Sprintf(conditions.ReplicaSetCompletedMessage, rs2.Name),
	})

	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, rRollback)
	f.kubeobjects = append(f.kubeobjects, activeSvc, rs1, rs2)
	f.serviceLister = append(f.serviceLister, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.rolloutLister = append(f.rolloutLister, rRollback)
	f.objects = append(f.objects, rRollback)

	patchIndex := f.expectPatchRolloutAction(rRollback)
	f.run(getKey(rRollback, t))

	ro := f.getPatchedRolloutAsObject(patchIndex)
	require.NotNil(t, ro)
	assert.False(t, ro.Status.Abort)
	assert.Nil(t, ro.Status.AbortedAt)
	assert.Equal(t, rs1PodHash, ro.Status.CurrentPodHash)
	assert.NotEqual(t, v1alpha1.RolloutPhaseDegraded, ro.Status.Phase)

	progCond := conditions.GetRolloutCondition(ro.Status, v1alpha1.RolloutProgressing)
	require.NotNil(t, progCond)
	assert.Equal(t, corev1.ConditionTrue, progCond.Status)
	assert.Equal(t, conditions.ReplicaSetUpdatedReason, progCond.Reason)
}

func TestBlueGreenRollbackFromPausedCompletedRevisionTimesOut(t *testing.T) {
	r1 := newBlueGreenRollout("foo", 2, nil, "active", "")
	progressDeadlineSeconds := int32(20)
	r1.Spec.ProgressDeadlineSeconds = &progressDeadlineSeconds
	r1.Spec.ProgressDeadlineAbort = true
	r1.Spec.Strategy.BlueGreen.ScaleDownDelaySeconds = ptr.To[int32](600)
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 2, 0)
	rs2 := newReplicaSetWithStatus(r2, 2, 2)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	inTheFuture := timeutil.Now().Add(600 * time.Second).UTC().Format(time.RFC3339)
	rs1.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = inTheFuture

	// Stage 1: Unpause and roll back to stalled revision 1 while Healthy is already False and
	// Progressing still carries NewRSAvailableReason from the prior completed revision.
	rRollback := updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 2, 2, 4, 2, false, false, true)
	rRollback.Spec.Paused = false
	rRollback.Spec.Template = r1.Spec.Template
	rRollback.Generation = r2.Generation + 1
	rRollback.Status.ObservedGeneration = strconv.FormatInt(r2.Generation, 10)
	rRollback.Status.CurrentPodHash = rs2PodHash
	rRollback.Annotations[annotations.RevisionAnnotation] = "3"
	rs1.Annotations[annotations.RevisionAnnotation] = "3"

	pastCompletion := metav1.Time{Time: timeutil.Now().Add(-30 * time.Second)}
	conditions.SetRolloutCondition(&rRollback.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionFalse, conditions.RolloutHealthyReason, conditions.RolloutNotHealthyMessage))
	conditions.SetRolloutCondition(&rRollback.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutPaused, corev1.ConditionTrue, conditions.RolloutPausedReason, conditions.RolloutPausedMessage))
	conditions.RemoveRolloutCondition(&rRollback.Status, v1alpha1.RolloutProgressing)
	conditions.SetRolloutCondition(&rRollback.Status, v1alpha1.RolloutCondition{
		Type:               v1alpha1.RolloutProgressing,
		Status:             corev1.ConditionTrue,
		LastUpdateTime:     pastCompletion,
		LastTransitionTime: pastCompletion,
		Reason:             conditions.NewRSAvailableReason,
		Message:            fmt.Sprintf(conditions.ReplicaSetCompletedMessage, rs2.Name),
	})

	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, rRollback)
	var ro *v1alpha1.Rollout
	{
		f := newFixture(t)
		defer f.Close()
		f.kubeobjects = append(f.kubeobjects, activeSvc, rs1, rs2)
		f.serviceLister = append(f.serviceLister, activeSvc)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
		f.rolloutLister = append(f.rolloutLister, rRollback)
		f.objects = append(f.objects, rRollback)

		patchIndex := f.expectPatchRolloutAction(rRollback)
		f.run(getKey(rRollback, t))

		ro = f.getPatchedRolloutAsObject(patchIndex)
		require.NotNil(t, ro)
		assert.False(t, ro.Status.Abort)
		assert.Nil(t, ro.Status.AbortedAt)
		assert.Equal(t, rs1PodHash, ro.Status.CurrentPodHash)

		progCond := conditions.GetRolloutCondition(ro.Status, v1alpha1.RolloutProgressing)
		require.NotNil(t, progCond)
		assert.Equal(t, corev1.ConditionTrue, progCond.Status)
		assert.Equal(t, conditions.ReplicaSetUpdatedReason, progCond.Reason)
		assert.True(t, progCond.LastUpdateTime.Time.After(pastCompletion.Time))
	}

	// Stage 2: Once unpaused status sync clears RolloutPaused and progressDeadlineSeconds elapses
	// with rs1 still unavailable, evaluateProgressDeadlineAbort must abort the stalled rollback.
	roStalled := rRollback.DeepCopy()
	roStalled.Status.ObservedGeneration = strconv.FormatInt(roStalled.Generation, 10)
	roStalled.Status.CurrentPodHash = ro.Status.CurrentPodHash
	conditions.SetRolloutCondition(&roStalled.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutPaused, corev1.ConditionFalse, conditions.RolloutPausedReason, conditions.RolloutPausedMessage))
	conditions.SetRolloutCondition(&roStalled.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutCompleted, corev1.ConditionFalse, conditions.RolloutCompletedReason, conditions.RolloutCompletedReason))
	conditions.RemoveRolloutCondition(&roStalled.Status, v1alpha1.RolloutProgressing)
	conditions.SetRolloutCondition(&roStalled.Status, v1alpha1.RolloutCondition{
		Type:               v1alpha1.RolloutProgressing,
		Status:             corev1.ConditionTrue,
		LastUpdateTime:     pastCompletion,
		LastTransitionTime: pastCompletion,
		Reason:             conditions.ReplicaSetUpdatedReason,
		Message:            fmt.Sprintf(conditions.ReplicaSetProgressingMessage, rs1.Name),
	})

	{
		f := newFixture(t)
		defer f.Close()
		activeSvc2 := activeSvc.DeepCopy()
		rs1Copy := rs1.DeepCopy()
		rs2Copy := rs2.DeepCopy()
		f.kubeobjects = append(f.kubeobjects, activeSvc2, rs1Copy, rs2Copy)
		f.serviceLister = append(f.serviceLister, activeSvc2)
		f.replicaSetLister = append(f.replicaSetLister, rs1Copy, rs2Copy)
		f.rolloutLister = append(f.rolloutLister, roStalled)
		f.objects = append(f.objects, roStalled)

		f.expectPatchReplicaSetAction(rs1Copy)
		patchIndex := f.expectPatchRolloutAction(roStalled)
		f.run(getKey(roStalled, t))

		aborted := f.getPatchedRolloutAsObject(patchIndex)
		require.NotNil(t, aborted)
		assert.True(t, aborted.Status.Abort)
		assert.NotNil(t, aborted.Status.AbortedAt)
		assert.Equal(t, v1alpha1.RolloutPhaseDegraded, aborted.Status.Phase)

		progCond := conditions.GetRolloutCondition(aborted.Status, v1alpha1.RolloutProgressing)
		require.NotNil(t, progCond)
		assert.Equal(t, corev1.ConditionFalse, progCond.Status)
		assert.Equal(t, conditions.RolloutAbortedReason, progCond.Reason)
	}
}

func TestBlueGreenUnhealthyCompletedRolloutFromPausedResetsProgressing(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newBlueGreenRollout("foo", 2, nil, "active", "")
	progressDeadlineSeconds := int32(20)
	r1.Spec.ProgressDeadlineSeconds = &progressDeadlineSeconds
	r1.Spec.ProgressDeadlineAbort = true

	rs1 := newReplicaSetWithStatus(r1, 2, 0)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	roInput := updateBlueGreenRolloutStatus(r1, "", rs1PodHash, rs1PodHash, 0, 2, 2, 2, false, false, true)
	roInput.Spec.Paused = false
	roInput.Status.ObservedGeneration = strconv.FormatInt(roInput.Generation, 10)
	roInput.Status.CurrentPodHash = rs1PodHash
	roInput.Status.StableRS = rs1PodHash
	roInput.Annotations[annotations.RevisionAnnotation] = "1"
	rs1.Annotations[annotations.RevisionAnnotation] = "1"

	pastCompletion := metav1.Time{Time: timeutil.Now().Add(-30 * time.Second)}
	conditions.SetRolloutCondition(&roInput.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionFalse, conditions.RolloutHealthyReason, conditions.RolloutNotHealthyMessage))
	conditions.SetRolloutCondition(&roInput.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutPaused, corev1.ConditionFalse, conditions.RolloutPausedReason, conditions.RolloutPausedMessage))
	conditions.RemoveRolloutCondition(&roInput.Status, v1alpha1.RolloutProgressing)
	conditions.SetRolloutCondition(&roInput.Status, v1alpha1.RolloutCondition{
		Type:               v1alpha1.RolloutProgressing,
		Status:             corev1.ConditionTrue,
		LastUpdateTime:     pastCompletion,
		LastTransitionTime: pastCompletion,
		Reason:             conditions.NewRSAvailableReason,
		Message:            fmt.Sprintf(conditions.ReplicaSetCompletedMessage, rs1.Name),
	})

	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, roInput)
	f.kubeobjects = append(f.kubeobjects, activeSvc, rs1)
	f.serviceLister = append(f.serviceLister, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1)
	f.rolloutLister = append(f.rolloutLister, roInput)
	f.objects = append(f.objects, roInput)

	patchIndex := f.expectPatchRolloutAction(roInput)
	f.run(getKey(roInput, t))

	ro := f.getPatchedRolloutAsObject(patchIndex)
	require.NotNil(t, ro)
	assert.False(t, ro.Status.Abort)
	assert.Nil(t, ro.Status.AbortedAt)

	progCond := conditions.GetRolloutCondition(ro.Status, v1alpha1.RolloutProgressing)
	require.NotNil(t, progCond)
	assert.Equal(t, corev1.ConditionTrue, progCond.Status)
	assert.Equal(t, conditions.ReplicaSetNotAvailableReason, progCond.Reason)
	assert.True(t, progCond.LastUpdateTime.Time.After(pastCompletion.Time))
}
