package rollout

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8sinformers "k8s.io/client-go/informers"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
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

// TestCanaryRolloutBumpVersion verifies we correctly bump revision of Rollout and new ReplicaSet
func TestCanaryRolloutBumpVersion(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newCanaryRollout("foo", 10, nil, nil, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	r1.Status.StableRS = rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2 := bumpVersion(r1)
	r2.Annotations[annotations.RevisionAnnotation] = "1"
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	rs2 := newReplicaSetWithStatus(r2, 1, 0)
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	createdRSIndex := f.expectCreateReplicaSetAction(rs2)                  // create RS
	updatedRolloutRevisionIndex := f.expectUpdateRolloutAction(r2)         // update rollout revision
	updatedRolloutConditionsIndex := f.expectUpdateRolloutStatusAction(r2) // update rollout conditions
	f.expectGetRolloutAction(r2)                                           // second reconciliation
	f.expectPatchRolloutAction(r2)                                         // patch status
	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)                   // scale up RS
	f.runWithSyncs(getKey(r2, t), 2)

	createdRS := f.getCreatedReplicaSet(createdRSIndex)
	assert.Equal(t, int32(0), *createdRS.Spec.Replicas)
	assert.Equal(t, "2", createdRS.Annotations[annotations.RevisionAnnotation])

	updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(1), *updatedRS.Spec.Replicas)

	updatedRollout := f.getUpdatedRollout(updatedRolloutRevisionIndex)
	assert.Equal(t, "2", updatedRollout.Annotations[annotations.RevisionAnnotation])

	updatedRollout = f.getUpdatedRollout(updatedRolloutConditionsIndex)
	progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, progressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, createdRS.Name), progressingCondition.Message)
}

func TestReconcileCanaryStepsHandleBaseCases(t *testing.T) {
	fake := fake.Clientset{}
	k8sfake := k8sfake.Clientset{}

	// Handle case with no steps
	r := newCanaryRollout("test", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	roCtx := &rolloutContext{
		rollout: r,
		log:     logutil.WithRollout(r),
		reconcilerBase: reconcilerBase{
			argoprojclientset: &fake,
			kubeclientset:     &k8sfake,
			recorder:          record.NewFakeEventRecorder(),
		},
	}
	stepResult := roCtx.reconcileCanaryPause()
	assert.False(t, stepResult)
	assert.Len(t, fake.Actions(), 0)

	r2 := newCanaryRollout("test", 1, nil, []v1alpha1.CanaryStep{{SetWeight: int32Ptr(10)}}, nil, intstr.FromInt(0), intstr.FromInt(1))
	r2.Status.CurrentStepIndex = int32Ptr(1)
	roCtx2 := &rolloutContext{
		rollout: r2,
		log:     logutil.WithRollout(r),
		reconcilerBase: reconcilerBase{
			argoprojclientset: &fake,
			kubeclientset:     &k8sfake,
			recorder:          record.NewFakeEventRecorder(),
		},
	}
	stepResult = roCtx2.reconcileCanaryPause()
	assert.False(t, stepResult)
	assert.Len(t, fake.Actions(), 0)
}

func TestCanaryRolloutEnterPauseState(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 0, 0)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, false)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatchTemplate := `{
		"status":{
			"pauseConditions":[{
				"reason": "%s",
				"startTime": "%s"
			}],
			"conditions": %s,
			"controllerPause": true,
			"phase": "Paused",
			"message": "%s",
			"duration": {
				"manualPauseStartedAt": "%s"
			}
		}
	}`

	conditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, r2, false, "", false)
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatchWithoutObservedGen := fmt.Sprintf(expectedPatchTemplate, v1alpha1.PauseReasonCanaryPauseStep, now, conditions, v1alpha1.PauseReasonCanaryPauseStep, now)
	expectedPatch := calculatePatch(r2, expectedPatchWithoutObservedGen)
	assert.JSONEq(t, expectedPatch, patch)
}

func TestCanaryRolloutNoProgressWhilePaused(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 0, 0)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))
}

func TestCanaryRolloutUpdatePauseConditionWhilePaused(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)

	completedCondition, _ := newCompletedCondition(false)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 0, 0)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	addPausedConditionPatch := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(addPausedConditionPatch)
	assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
}

func TestCanaryRolloutResetProgressDeadlineOnRetry(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	progressingCondition, _ := newProgressingCondition(conditions.RolloutAbortedReason, r2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 0, 0)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, false)
	r2.Status.Abort = false
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	// The retry condition patch modifies the rollout and the controller exits early,
	// so only a single patch happens in this reconciliation.
	resetDeadlinePatch := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(resetDeadlinePatch)
	_, retryCondition := newProgressingCondition(conditions.RolloutRetryReason, r2, "")
	expectedPatch := fmt.Sprintf(`{
		"status": {
			"conditions": [%s],
			"phase": "Progressing",
			"message": "more replicas need to be updated"
		}
	}`, retryCondition)
	assert.JSONEq(t, expectedPatch, patch)
}

// TestCanaryPromoteFullProgressDeadlineAbort verifies that a progress-deadline abort during a full
// promotion emits a single RolloutAborted event across reconciles. The full promotion calls
// RemoveAbort on every reconcile, so calculateRolloutConditions never reports this abort.
func TestCanaryPromoteFullProgressDeadlineAbort(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](2), intstr.FromInt(10), intstr.FromInt(0))
	r1.Spec.ProgressDeadlineSeconds = ptr.To[int32](1)
	r1.Spec.ProgressDeadlineAbort = true
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 10, 0) // the new pods never become available
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.StableRS = rs1PodHash
	r2.Status.Replicas = 20
	r2.Status.UpdatedReplicas = 10
	r2.Status.ReadyReplicas = 10
	r2.Status.AvailableReplicas = 10
	r2.Status.CurrentPodHash = rs2PodHash
	r2.Status.CurrentStepHash = conditions.ComputeStepHash(r2)
	r2.Status.CurrentStepIndex = ptr.To[int32](2)
	r2.Status.PromoteFull = true
	msg := fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, rs2.Name)
	timedOutCond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
	conditions.SetRolloutCondition(&r2.Status, *timedOutCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	patchIndex := f.expectPatchRolloutAction(r2) // sync 1: record the abort
	f.expectGetRolloutAction(r2)                 // re-seed between syncs
	f.runWithSyncs(getKey(r2, t), 2)             // sync 2: still timed out, nothing to patch

	patchedRollout := f.getPatchedRolloutAsObject(patchIndex)
	assert.True(t, patchedRollout.Status.Abort)
	f.assertEvents([]string{conditions.RolloutAbortedReason, conditions.RolloutNotCompletedReason})
}

// TestCanaryPromoteFullProgressDeadlineAbortScalingEvent verifies that a scaling event after a
// progress-deadline abort during a full promotion does not emit a second RolloutAborted event.
// syncReplicasOnly does not call RemoveAbort, so calculateRolloutConditions sees the recorded abort.
func TestCanaryPromoteFullProgressDeadlineAbortScalingEvent(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 2, nil, steps, ptr.To[int32](2), intstr.FromInt(10), intstr.FromInt(0))
	r1.Spec.ProgressDeadlineSeconds = ptr.To[int32](1)
	r1.Spec.ProgressDeadlineAbort = true
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 2, 2)
	rs2 := newReplicaSetWithStatus(r2, 2, 0) // the new pods never become available
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.StableRS = rs1PodHash
	r2.Status.Replicas = 4
	r2.Status.UpdatedReplicas = 2
	r2.Status.ReadyReplicas = 2
	r2.Status.AvailableReplicas = 2
	r2.Status.CurrentPodHash = rs2PodHash
	r2.Status.CurrentStepHash = conditions.ComputeStepHash(r2)
	r2.Status.CurrentStepIndex = ptr.To[int32](2)
	r2.Status.PromoteFull = true
	msg := fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, rs2.Name)
	timedOutCond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
	conditions.SetRolloutCondition(&r2.Status, *timedOutCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	// scale the rollout between the two syncs, as an HPA would
	f.reseedRolloutMutator = func(ro *v1alpha1.Rollout) {
		ro.Spec.Replicas = ptr.To[int32](3)
	}

	patchIndex := f.expectPatchRolloutAction(r2) // sync 1: record the abort
	f.expectGetRolloutAction(r2)                 // re-seed between syncs
	f.expectPatchReplicaSetAction(rs1)           // sync 2: update the stable desired replicas annotation
	f.expectPatchReplicaSetAction(rs2)           // sync 2: scale the canary to 3
	f.expectPatchRolloutAction(r2)               // sync 2: patch status
	f.runWithSyncs(getKey(r2, t), 2)

	patchedRollout := f.getPatchedRolloutAsObject(patchIndex)
	assert.True(t, patchedRollout.Status.Abort)
	f.assertEvents([]string{conditions.RolloutAbortedReason, conditions.RolloutNotCompletedReason, conditions.ScalingReplicaSetReason})
}

// TestCanaryPromoteFullProgressDeadlineAbortAfterRetry verifies that a stalled full promotion that is
// aborted again right after a retry emits RolloutAborted. A retry only clears status.abort, so
// status.abortedAt from the earlier abort is still set in this reconcile.
func TestCanaryPromoteFullProgressDeadlineAbortAfterRetry(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](2), intstr.FromInt(10), intstr.FromInt(0))
	r1.Spec.ProgressDeadlineSeconds = ptr.To[int32](1)
	r1.Spec.ProgressDeadlineAbort = true
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 10, 0) // the new pods never become available
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.StableRS = rs1PodHash
	r2.Status.Replicas = 20
	r2.Status.UpdatedReplicas = 10
	r2.Status.ReadyReplicas = 10
	r2.Status.AvailableReplicas = 10
	r2.Status.CurrentPodHash = rs2PodHash
	r2.Status.CurrentStepHash = conditions.ComputeStepHash(r2)
	r2.Status.CurrentStepIndex = ptr.To[int32](2)
	r2.Status.PromoteFull = true
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	// the earlier abort was retried: status.abort is false, status.abortedAt is still set
	abortedAt := metav1.NewTime(timeutil.Now().Add(-1 * time.Minute))
	r2.Status.AbortedAt = &abortedAt
	msg := fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, rs2.Name)
	timedOutCond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
	conditions.SetRolloutCondition(&r2.Status, *timedOutCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	patchIndex := f.expectPatchRolloutAction(r2) // record the abort
	f.run(getKey(r2, t))

	patchedRollout := f.getPatchedRolloutAsObject(patchIndex)
	assert.True(t, patchedRollout.Status.Abort)
	f.assertEvents([]string{conditions.RolloutAbortedReason, conditions.RolloutNotCompletedReason})
}

// TestCanaryPromoteFullProgressDeadlineAbortAfterRetryScalingEvent verifies that a stalled full
// promotion that is aborted again by a scaling event right after a retry emits RolloutAborted.
// status.abortedAt from the earlier abort is still set, and the Progressing reason is still
// TimedOut, not RolloutRetry, because the full promotion never set the aborted condition.
func TestCanaryPromoteFullProgressDeadlineAbortAfterRetryScalingEvent(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 2, nil, steps, ptr.To[int32](2), intstr.FromInt(10), intstr.FromInt(0))
	r1.Spec.ProgressDeadlineSeconds = ptr.To[int32](1)
	r1.Spec.ProgressDeadlineAbort = true
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 2, 2)
	rs2 := newReplicaSetWithStatus(r2, 2, 0) // the new pods never become available
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	// scale the rollout, as an HPA would, so this reconcile goes through syncReplicasOnly
	r2.Spec.Replicas = ptr.To[int32](3)
	r2.Status.StableRS = rs1PodHash
	r2.Status.Replicas = 4
	r2.Status.UpdatedReplicas = 2
	r2.Status.ReadyReplicas = 2
	r2.Status.AvailableReplicas = 2
	r2.Status.CurrentPodHash = rs2PodHash
	r2.Status.CurrentStepHash = conditions.ComputeStepHash(r2)
	r2.Status.CurrentStepIndex = ptr.To[int32](2)
	r2.Status.PromoteFull = true
	// the earlier abort was retried: status.abort is false, status.abortedAt is still set
	abortedAt := metav1.NewTime(timeutil.Now().Add(-1 * time.Minute))
	r2.Status.AbortedAt = &abortedAt
	msg := fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, rs2.Name)
	timedOutCond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
	conditions.SetRolloutCondition(&r2.Status, *timedOutCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	f.expectPatchReplicaSetAction(rs1)           // update the stable desired replicas annotation
	f.expectPatchReplicaSetAction(rs2)           // scale the canary to 3
	patchIndex := f.expectPatchRolloutAction(r2) // record the abort
	f.run(getKey(r2, t))

	patchedRollout := f.getPatchedRolloutAsObject(patchIndex)
	assert.True(t, patchedRollout.Status.Abort)
	progressingCond := conditions.GetRolloutCondition(patchedRollout.Status, v1alpha1.RolloutProgressing)
	if assert.NotNil(t, progressingCond) {
		assert.Equal(t, conditions.RolloutAbortedReason, progressingCond.Reason)
	}
	f.assertEvents([]string{conditions.ScalingReplicaSetReason, conditions.RolloutAbortedReason, conditions.RolloutNotCompletedReason})
}

// TestCanaryAbortBeforeRetryReconciled verifies that an abort that arrives after a retry, before a
// full reconcile cleared status.abortedAt, emits RolloutAborted. The Progressing reason is still
// RolloutRetry in that window.
func TestCanaryAbortBeforeRetryReconciled(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {SetWeight: ptr.To[int32](20)}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 1, 10, false)
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	r2.Status.Abort = true
	abortedAt := metav1.NewTime(timeutil.Now().Add(-1 * time.Minute))
	r2.Status.AbortedAt = &abortedAt
	retryCond, _ := newProgressingCondition(conditions.RolloutRetryReason, r2, "")
	conditions.SetRolloutCondition(&r2.Status, retryCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	f.expectPatchReplicaSetAction(rs1)           // scale the stable ReplicaSet back up
	patchIndex := f.expectPatchRolloutAction(r2) // set the aborted condition
	f.run(getKey(r2, t))

	patchedRollout := f.getPatchedRolloutAsObject(patchIndex)
	progressingCond := conditions.GetRolloutCondition(patchedRollout.Status, v1alpha1.RolloutProgressing)
	if assert.NotNil(t, progressingCond) {
		assert.Equal(t, conditions.RolloutAbortedReason, progressingCond.Reason)
	}
	f.assertEvents([]string{conditions.ScalingReplicaSetReason, conditions.RolloutAbortedReason, conditions.RolloutNotCompletedReason})
}

func TestCanaryRolloutIncrementStepAfterUnPaused(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	r2 := bumpVersion(r1)
	rs2 := newReplicaSetWithStatus(r2, 0, 0)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, false)
	r2.Status.AvailableReplicas = 10
	r2.Status.ControllerPause = true

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs2)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))
	patch := f.getPatchedRollout(patchIndex)
	expectedPatchTemplate := `{
	"status":{
		"controllerPause": null,
		"conditions" : %s,
		"currentStepIndex": 1
	}
}`
	generatedConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, rs2, false, "", false)
	expectedPatch := calculatePatch(r2, fmt.Sprintf(expectedPatchTemplate, generatedConditions))
	assert.JSONEq(t, expectedPatch, patch)
}

func TestCanaryRolloutUpdateStatusWhenAtEndOfSteps(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	expectedStableRS := r2.Status.CurrentPodHash
	rs1 := newReplicaSetWithStatus(r1, 0, 0)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 10, 10)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 10, 10, false)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatchWithoutStableRS := `{
		"status": {
			"stableRS": "%s",
			"conditions": %s,
			"phase": "Healthy",
			"message": null,
			"duration": {
				"completionStatus": "Promoted",
				"finishedAt": "%s"
			}
		}
	}`
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutStableRS, expectedStableRS, generateConditionsPatchWithCompleted(true, conditions.ReplicaSetUpdatedReason, rs2, false, "", true), now)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
	f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
}

func TestResetCurrentStepIndexOnStepChange(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}

	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)
	expectedCurrentPodHash := r2.Status.CurrentPodHash
	r2.Spec.Strategy.Canary.Steps = append(steps, v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}})
	expectedCurrentStepHash := conditions.ComputeStepHash(r2)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, false)
	r2.Status.CurrentPodHash = rs1PodHash

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	createRSIndex := f.expectCreateReplicaSetAction(rs1) // sync 1: create RS
	f.expectUpdateRolloutStatusAction(r2)                // sync 1: update status
	f.expectGetRolloutAction(r2)                         // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r2)         // sync 2: patch status
	f.runWithSyncs(getKey(r2, t), 2)
	createdRS := f.getCreatedReplicaSet(createRSIndex)

	patch := f.getPatchedRollout(patchIndex)
	expectedPatchWithoutPodHash := `{
		"status": {
			"currentStepIndex":0,
			"currentPodHash": "%s",
			"currentStepHash": "%s",
			"conditions": %s,
			"duration": {
				"rolloutStartedAt": "%s"
			}
		}
	}`
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, createdRS, false, "", false)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutPodHash, expectedCurrentPodHash, expectedCurrentStepHash, newConditions, now)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
	f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
}

func TestResetCurrentStepIndexOnPodSpecChange(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	steps := []v1alpha1.CanaryStep{
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}

	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	expectedCurrentPodHash := r2.Status.CurrentPodHash
	r2.Status.CurrentPodHash = rs1PodHash
	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 0, 10, false)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	createdRSIndex := f.expectCreateReplicaSetAction(rs1) // sync 1: create RS
	f.expectUpdateRolloutStatusAction(r2)                 // sync 1: update status
	f.expectGetRolloutAction(r2)                          // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r2)          // sync 2: patch status

	f.runWithSyncs(getKey(r2, t), 2)

	patch := f.getPatchedRollout(patchIndex)
	updatedRS := f.getUpdatedReplicaSet(createdRSIndex)

	expectedPatchWithoutPodHash := `{
		"status": {
			"currentStepIndex":0,
			"currentPodHash": "%s",
			"conditions": %s,
			"duration": {
				"rolloutStartedAt": "%s"
			}
		}
	}`
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, updatedRS, false, "", false)
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutPodHash, expectedCurrentPodHash, newConditions, now)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
	f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
}

func TestCanaryRolloutCreateFirstReplicasetNoSteps(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 10, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	// simulate a brand-new rollout
	r.Status.CurrentPodHash = ""
	r.Status.Duration = nil
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	rs := newReplicaSet(r, 1)

	f.expectCreateReplicaSetAction(rs)                          // sync 1: create RS
	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r) // sync 1: update status
	f.expectGetRolloutAction(r)                                 // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r)                 // sync 2: patch status
	f.expectPatchReplicaSetAction(rs)                           // sync 2: scale up rs
	f.runWithSyncs(getKey(r, t), 2)

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, progressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, rs.Name), progressingCondition.Message)

	patch := f.getPatchedRollout(patchIndex)
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatch := `{
		"status":{
			"stableRS":"` + rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] + `",
			"currentPodHash":"` + rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] + `",
			"conditions": %s,
			"duration": {
				"rolloutStartedAt": "` + now + `"
			}
		}
	}`
	newConditions := generateConditionsPatchWithCompleted(false, conditions.ReplicaSetUpdatedReason, rs, false, "", true)

	assert.JSONEq(t, calculatePatch(r, fmt.Sprintf(expectedPatch, newConditions)), patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

func TestCanaryRolloutCreateFirstReplicasetWithSteps(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r := newCanaryRollout("foo", 10, nil, steps, nil, intstr.FromInt(1), intstr.FromInt(0))
	// simulate a brand-new rollout
	r.Status.CurrentPodHash = ""
	r.Status.Duration = nil
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	rs := newReplicaSet(r, 1)

	f.expectCreateReplicaSetAction(rs)                          // sync 1: create RS
	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r) // sync 1: update status
	f.expectGetRolloutAction(r)                                 // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r)                 // sync 2: patch status
	f.expectPatchReplicaSetAction(rs)                           // sync 2: scale up rs
	f.runWithSyncs(getKey(r, t), 2)

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, progressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, rs.Name), progressingCondition.Message)

	patch := f.getPatchedRollout(patchIndex)
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatchWithSub := `{
		"status":{
			"stableRS":"` + rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] + `",
			"currentStepIndex":1,
			"currentPodHash":"` + rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] + `",
			"conditions": %s,
			"duration": {
				"rolloutStartedAt": "` + now + `"
			}
		}
	}`
	expectedPatch := fmt.Sprintf(expectedPatchWithSub, generateConditionsPatchWithCompleted(false, conditions.ReplicaSetUpdatedReason, rs, false, "", true))

	assert.JSONEq(t, calculatePatch(r, expectedPatch), patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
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
		updatedRSIndex := f.expectPatchReplicaSetAction(rs2)         // sync 2: scale up RS
		f.runWithSyncs(getKey(r2, t), 2)

		createdRS := f.getCreatedReplicaSet(createdRSIndex)
		assert.Equal(t, tc.expectedCreatedReplicas, *createdRS.Spec.Replicas)
		updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
		assert.Equal(t, tc.expectedUpdatedReplicas, *updatedRS.Spec.Replicas)

		updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
		progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
		assert.NotNil(t, progressingCondition)
		assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
		assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
		assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, createdRS.Name), progressingCondition.Message)
	}

}
func TestCanaryRolloutCreateNewReplicaWithCorrectWeight(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r1.Status.StableRS = "895c6c4f9"
	r2 := bumpVersion(r1)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs2 := newReplicaSetWithStatus(r2, 1, 0)
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	createdRSIndex := f.expectCreateReplicaSetAction(rs2)        // sync 1: create RS
	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r2) // sync 1: update status
	f.expectGetRolloutAction(r2)                                 // re-seed between syncs
	f.expectPatchRolloutAction(r2)                               // sync 2: patch status
	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)         // sync 2: scale up RS
	f.runWithSyncs(getKey(r2, t), 2)

	createdRS := f.getCreatedReplicaSet(createdRSIndex)
	assert.Equal(t, int32(0), *createdRS.Spec.Replicas)
	updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(1), *updatedRS.Spec.Replicas)

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, progressingCondition)
	assert.Equal(t, conditions.NewReplicaSetReason, progressingCondition.Reason)
	assert.Equal(t, corev1.ConditionTrue, progressingCondition.Status)
	assert.Equal(t, fmt.Sprintf(conditions.NewReplicaSetMessage, createdRS.Name), progressingCondition.Message)
}

func TestCanaryRolloutScaleUpNewReplicaWithCorrectWeight(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(40),
	}}
	r1 := newCanaryRollout("foo", 5, nil, steps, int32Ptr(0), intstr.FromInt(0), intstr.FromInt(1))
	r1.Status.StableRS = "895c6c4f9"
	r2 := bumpVersion(r1)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs2)
	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)
	f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	updatedRS := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(2), *updatedRS.Spec.Replicas)
}

func TestCanaryRolloutScaleDownStableToMatchWeight(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(0), intstr.FromInt(1))
	r1.Status.StableRS = r1.Status.CurrentPodHash

	r2 := bumpVersion(r1)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	rs2 := newReplicaSetWithStatus(r2, 0, 0)
	f.kubeobjects = append(f.kubeobjects, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs2)
	updatedRSIndex := f.expectPatchReplicaSetAction(rs1)
	f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	// Only the scale of rs1 changes: its desired-replicas annotation is already 10.
	assert.Equal(t, rs1.Name, f.getPatchedReplicaSet(updatedRSIndex).Name)
	assert.JSONEq(t, fmt.Sprintf(`{"metadata":{"uid":"%s"},"spec":{"replicas":9}}`, rs1.UID), f.getReplicaSetScalePatch(updatedRSIndex))
}

func TestCanaryRolloutScaleDownOldRs(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r1.Status.StableRS = r1.Status.CurrentPodHash
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs3 := newReplicaSetWithStatus(r3, 1, 1)

	f.objects = append(f.objects, r3)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, rs3)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)

	updateRSIndex := f.expectPatchReplicaSetAction(rs2)
	f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	// Only the scale of rs2 changes: its desired-replicas annotation is already 10.
	assert.Equal(t, rs2.Name, f.getPatchedReplicaSet(updateRSIndex).Name)
	assert.JSONEq(t, fmt.Sprintf(`{"metadata":{"uid":"%s"},"spec":{"replicas":0}}`, rs2.UID), f.getReplicaSetScalePatch(updateRSIndex))
}

// TestCanaryRolloutScaleDownOldRsDontScaleDownTooMuch catches a bug where we scaled down too many old replicasets
// due to miscalculating scaleDownCount
func TestCanaryRolloutScaleDownOldRsDontScaleDownTooMuch(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r1 := newCanaryRollout("foo", 4, nil, nil, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)
	r3.Status.StableRS = r3.Status.CurrentPodHash

	rs1 := newReplicaSetWithStatus(r1, 5, 5)
	rs2 := newReplicaSetWithStatus(r2, 5, 5)
	rs3 := newReplicaSetWithStatus(r3, 5, 0)

	f.objects = append(f.objects, r3)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, rs3)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)

	updatedRS1Index := f.expectPatchReplicaSetAction(rs1)
	updatedRS2Index := f.expectPatchReplicaSetAction(rs2)
	f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	updatedRS1 := f.getPatchedReplicaSet(updatedRS1Index)
	assert.Equal(t, int32(0), *updatedRS1.Spec.Replicas)
	updatedRS2 := f.getPatchedReplicaSet(updatedRS2Index)
	assert.Equal(t, int32(4), *updatedRS2.Spec.Replicas)
}

// TestCanaryDontScaleDownOldRsDuringInterruptedUpdate tests when we need to prevent scale down an
// intermediate V2 ReplicaSet when applying a V3 spec in the middle of updating a traffic routed
// canary going from V1 -> V2 (i.e. because we haven't shifted traffic away from V2 yet).
func TestCanaryDontScaleDownOldRsDuringInterruptedUpdate(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: ptr.To[int32](100),
		},
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 5, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
	r1.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		SMI: &v1alpha1.SMITrafficRouting{},
	}
	r1.Spec.Strategy.Canary.StableService = "stable-svc"
	r1.Spec.Strategy.Canary.CanaryService = "canary-svc"
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)

	stableSvc := newService("stable-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: r1.Status.CurrentPodHash}, r1)
	canarySvc := newService("canary-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: r3.Status.CurrentPodHash}, r3)
	r3.Status.StableRS = r1.Status.CurrentPodHash

	rs1 := newReplicaSetWithStatus(r1, 5, 5)
	rs2 := newReplicaSetWithStatus(r2, 5, 5)
	rs3 := newReplicaSetWithStatus(r3, 5, 0)
	r3.Status.Canary.Weights = &v1alpha1.TrafficWeights{
		Canary: v1alpha1.WeightDestination{
			PodTemplateHash: replicasetutil.GetPodTemplateHash(rs2),
		},
	}

	f.objects = append(f.objects, r3)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, rs3, canarySvc, stableSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)
	f.serviceLister = append(f.serviceLister, canarySvc, stableSvc)

	f.expectPatchRolloutAction(r3)
	f.run(getKey(r3, t))
}

// TestCanaryScaleDownOldRsDuringInterruptedUpdate tests that we proceed with scale down of an
// intermediate V2 ReplicaSet when applying a V3 spec in the middle of updating a traffic routed
// canary going from V1 -> V2 (i.e. after we have shifted traffic away from V2). This test is the
// same as TestCanaryDontScaleDownOldRsDuringInterruptedUpdate but rs3 is fully available
func TestCanaryScaleDownOldRsDuringInterruptedUpdate(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: ptr.To[int32](100),
		},
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 5, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
	r1.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		SMI: &v1alpha1.SMITrafficRouting{},
	}
	r1.Spec.Strategy.Canary.StableService = "stable-svc"
	r1.Spec.Strategy.Canary.CanaryService = "canary-svc"
	r2 := bumpVersion(r1)
	r3 := bumpVersion(r2)

	stableSvc := newService("stable-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: r1.Status.CurrentPodHash}, r1)
	canarySvc := newService("canary-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: r3.Status.CurrentPodHash}, r3)
	r3.Status.StableRS = r1.Status.CurrentPodHash

	rs1 := newReplicaSetWithStatus(r1, 5, 5)
	rs2 := newReplicaSetWithStatus(r2, 5, 5)
	rs3 := newReplicaSetWithStatus(r3, 5, 5)

	f.objects = append(f.objects, r3)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, rs3, canarySvc, stableSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)
	f.serviceLister = append(f.serviceLister, canarySvc, stableSvc)

	f.expectPatchRolloutAction(r3)
	updatedRSIndex := f.expectPatchReplicaSetAction(rs2)
	f.run(getKey(r3, t))

	updatedRs2 := f.getPatchedReplicaSet(updatedRSIndex)
	assert.Equal(t, int32(0), *updatedRs2.Spec.Replicas)
}

func TestRollBackToStable(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	r2.Spec.Template = r1.Spec.Template

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 9, 10, false)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	updatedRSIndex := f.expectUpdateReplicaSetAction(rs1) // Bump replicaset revision from 1 to 3
	f.expectUpdateRolloutAction(r2)                       // Bump rollout revision from 1 to 3
	patchIndex := f.expectPatchRolloutAction(r2)          // Patch rollout status
	f.run(getKey(r2, t))

	expectedRS1 := rs1.DeepCopy()
	expectedRS1.Annotations[annotations.RevisionAnnotation] = "3"
	expectedRS1.Annotations[annotations.RevisionHistoryAnnotation] = "1"
	firstUpdatedRS1 := f.getUpdatedReplicaSet(updatedRSIndex)
	assert.Equal(t, expectedRS1, firstUpdatedRS1)

	expectedPatchWithoutSub := `{
		"status":{
			"currentPodHash": "%s",
			"currentStepIndex":1,
			"conditions": %s,
			"duration": {
				"completionStatus": "FastRolledBack"
			}
		}
	}`
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, rs1, false, "", true)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutSub, hash.ComputePodTemplateHash(&r2.Spec.Template, r2.Status.CollisionCount), newConditions)
	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

func TestRollBackToActiveReplicaSetWithinWindow(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	// For the fast rollback to work, we need to:
	// 1. Have the previous revision be active (i.e. not scaled down)
	// 2. Be in rollback window (within window revisions and previous creation timestamp)
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	r2.Spec.RollbackWindow = &v1alpha1.RollbackWindowSpec{Revisions: 1}
	rs1.CreationTimestamp = timeutil.MetaTime(time.Now().Add(-1 * time.Hour))
	rs2.CreationTimestamp = timeutil.MetaNow()

	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	// Switch back to version 1
	r2.Spec.Template = r1.Spec.Template

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	// Since old replicaset is still active, expect twice the number of replicas
	r2 = updateCanaryRolloutStatus(r2, rs2PodHash, 2, 2, 2, false)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	f.expectUpdateReplicaSetAction(rs1)                 // Update replicaset revision from 1 to 3
	f.expectUpdateRolloutAction(r2)                     // Update rollout revision from 1 to 3
	rolloutPatchIndex := f.expectPatchRolloutAction(r2) // Patch rollout status
	f.run(getKey(r2, t))

	expectedStepIndex := len(steps)
	patch := f.getPatchedRolloutWithoutConditions(rolloutPatchIndex)

	// Assert current pod hash is the old replicaset and steps were skipped
	assert.Regexp(t, fmt.Sprintf(`"currentPodHash":"%s"`, rs1PodHash), patch)
	assert.Regexp(t, fmt.Sprintf(`"currentStepIndex":%d`, expectedStepIndex), patch)
}

func TestGradualShiftToNewStable(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: ptr.To[int32](10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](1), intstr.FromInt(3), intstr.FromInt(0))

	r2 := bumpVersion(r1)
	rs2 := newReplicaSetWithStatus(r2, 4, 4)

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 13, 4, 13, false)
	maxSurge := intstr.FromInt(3)
	r2.Spec.Strategy.Canary.MaxSurge = &maxSurge
	r2.Status.CurrentPodHash = rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	updatedR2SIndex := f.expectPatchReplicaSetAction(rs1)
	patchIndex := f.expectPatchRolloutAction(r1)
	f.run(getKey(r2, t))

	updatedRS2 := f.getPatchedReplicaSet(updatedR2SIndex)
	assert.Equal(t, rs1.Name, updatedRS2.Name)
	assert.Equal(t, int32(6), *updatedRS2.Spec.Replicas)

	expectedPatchWithoutSub := `{
		"status":{
			"conditions": %s
		}
	}`
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, r2, false, "", false)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutSub, newConditions)
	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
}

func TestRollBackToStableAndStepChange(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))

	r2 := bumpVersion(r1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	r2.Spec.Template = r1.Spec.Template

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 9, 10, false)
	r2.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](20)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	updatedRSIndex := f.expectUpdateReplicaSetAction(rs1)
	//f.expectUpdateReplicaSetAction(rs1)
	f.expectUpdateRolloutAction(r2)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	updatedReplicaSet := f.getUpdatedReplicaSet(updatedRSIndex)
	assert.Equal(t, "3", updatedReplicaSet.Annotations[annotations.RevisionAnnotation])
	assert.Equal(t, "1", updatedReplicaSet.Annotations[annotations.RevisionHistoryAnnotation])

	expectedPatchWithoutSub := `{
		"status":{
			"currentPodHash": "%s",
			"currentStepHash": "%s",
			"currentStepIndex":1,
			"conditions": %s,
			"duration": {
				"completionStatus": "FastRolledBack"
			}
		}
	}`
	newPodHash := hash.ComputePodTemplateHash(&r2.Spec.Template, r2.Status.CollisionCount)
	newStepHash := conditions.ComputeStepHash(r2)
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, rs1, false, "", true)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutSub, newPodHash, newStepHash, newConditions)
	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

func TestCanaryRolloutIncrementStepIfSetWeightsAreCorrect(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{
		SetWeight: int32Ptr(10),
	}}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2 := bumpVersion(r1)
	rs2 := newReplicaSetWithStatus(r2, 0, 0)
	r3 := bumpVersion(r2)
	rs3 := newReplicaSetWithStatus(r3, 1, 1)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2, rs3)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2, rs3)

	r3 = updateCanaryRolloutStatus(r3, rs1PodHash, 10, 1, 10, false)
	f.rolloutLister = append(f.rolloutLister, r3)
	f.objects = append(f.objects, r3)

	patchIndex := f.expectPatchRolloutAction(r3)
	f.run(getKey(r3, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := `{
		"status":{
			"currentStepIndex":1,
			"conditions": %s
		}
	}`
	newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, rs3, false, "", false)
	assert.JSONEq(t, calculatePatch(r3, fmt.Sprintf(expectedPatch, newConditions)), patch)
}

func TestSyncRolloutWaitAddToQueue(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: int32Ptr(10),
		}, {
			Pause: &v1alpha1.RolloutPause{
				Duration: v1alpha1.DurationFromInt(10),
			},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 1, 10, true)
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)

	completedCondition, _ := newCompletedCondition(false)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)

	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	key := fmt.Sprintf("%s/%s", r2.Namespace, r2.Name)
	c, i, k8sI := f.newController(func() time.Duration { return 30 * time.Minute })
	f.runController(key, true, false, c, i, k8sI)

	// When the controller starts, it will enqueue the rollout while syncing the informer and during the reconciliation step
	f.enqueuedObjectsLock.Lock()
	defer f.enqueuedObjectsLock.Unlock()
	assert.Equal(t, 2, f.enqueuedObjects[key])
}

func TestSyncRolloutIgnoreWaitOutsideOfReconciliationPeriod(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: int32Ptr(10),
		},
		{
			Pause: &v1alpha1.RolloutPause{
				Duration: v1alpha1.DurationFromInt(3600), // 1 hour
			},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)

	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 1, 10, true)
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)

	completedCondition, _ := newCompletedCondition(false)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	key := fmt.Sprintf("%s/%s", r2.Namespace, r2.Name)
	c, i, k8sI := f.newController(func() time.Duration { return 30 * time.Minute })
	f.runController(key, true, false, c, i, k8sI)
	// When the controller starts, it will enqueue the rollout so we expect the rollout to enqueue at least once.
	f.enqueuedObjectsLock.Lock()
	defer f.enqueuedObjectsLock.Unlock()
	assert.Equal(t, 1, f.enqueuedObjects[key])
}

func TestSyncRolloutWaitIncrementStepIndex(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: int32Ptr(10),
		},
		{
			Pause: &v1alpha1.RolloutPause{
				Duration: v1alpha1.DurationFromInt(5),
			},
		},
		{
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(1), intstr.FromInt(0))
	r1.Status.StableRS = "895c6c4f9"

	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 9, 9)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 1, 10, false)
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	earlier := timeutil.MetaNow()
	earlier.Time = earlier.Add(-10 * time.Second)
	r2.Status.ControllerPause = true
	r2.Status.PauseConditions = []v1alpha1.PauseCondition{{
		Reason:    v1alpha1.PauseReasonCanaryPauseStep,
		StartTime: earlier,
	}}
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	patch := f.getPatchedRolloutWithoutConditions(patchIndex)
	expectedPatch := `{
		"status":{
			"controllerPause": null,
			"pauseConditions": null,
			"currentStepIndex":2
		}
	}`
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
}

func TestCanaryRolloutStatusHPAStatusFields(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: ptr.To[int32](20),
		}, {
			Pause: &v1alpha1.RolloutPause{},
		},
	}
	r1 := newCanaryRollout("foo", 5, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
	r1.Status.Selector = ""
	r2 := bumpVersion(r1)
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, r2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	rs1 := newReplicaSetWithStatus(r1, 4, 4)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 5, 1, 10, true)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	expectedPatchWithSub := `{
		"status":{
			"HPAReplicas":5,
			"selector":"foo=bar"
		}
	}`

	index := f.expectPatchRolloutActionWithPatch(r2, expectedPatchWithSub)
	f.run(getKey(r2, t))

	patch := f.getPatchedRolloutWithoutConditions(index)
	assert.JSONEq(t, calculatePatch(r2, expectedPatchWithSub), patch)
}

func TestCanaryRolloutWithCanaryService(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	rollout := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	canarySvc := newService("canary", 80, nil, rollout)
	rs := newReplicaSetWithStatus(rollout, 1, 1)
	rollout.Spec.Strategy.Canary.CanaryService = canarySvc.Name

	f.rolloutLister = append(f.rolloutLister, rollout)
	f.objects = append(f.objects, rollout)
	f.kubeobjects = append(f.kubeobjects, canarySvc, rs)
	f.serviceLister = append(f.serviceLister, canarySvc)

	_ = f.expectPatchServiceAction(canarySvc, rollout.Status.CurrentPodHash)
	_ = f.expectPatchRolloutAction(rollout)
	f.run(getKey(rollout, t))
}

func TestCanarySVCSelectors(t *testing.T) {
	for _, tc := range []struct {
		canaryReplicas      int32
		canaryAvailReplicas int32

		shouldTargetNewRS bool
	}{
		{0, 0, false},
		{2, 0, false},
		{2, 1, false},
		{2, 2, true},
	} {
		namespace := "namespace"
		selectorNewRSVal := "new-rs-xxx"
		stableService := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "stable",
				Namespace: namespace,
			},
		}
		canaryService := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "canary",
				Namespace: namespace,
			},
		}
		kubeclient := k8sfake.NewSimpleClientset(stableService, canaryService)
		informers := k8sinformers.NewSharedInformerFactory(kubeclient, 0)
		servicesLister := informers.Core().V1().Services().Lister()

		rollout := &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "selector-labels-test",
				Namespace: namespace,
			},
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						StableService: stableService.Name,
						CanaryService: canaryService.Name,
					},
				},
			},
		}

		rc := rolloutContext{
			log: logutil.WithRollout(rollout),
			reconcilerBase: reconcilerBase{
				servicesLister: servicesLister,
				kubeclientset:  kubeclient,
				recorder:       record.NewFakeEventRecorder(),
			},
			rollout: rollout,
			newRS: &v1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "canary",
					Namespace: namespace,
					Labels: map[string]string{
						v1alpha1.DefaultRolloutUniqueLabelKey: selectorNewRSVal,
					},
				},
				Spec: v1.ReplicaSetSpec{
					Replicas: ptr.To[int32](tc.canaryReplicas),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: tc.canaryAvailReplicas,
				},
			},
			stableRS: &v1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "stable",
					Namespace: namespace,
				},
			},
		}

		stopchan := make(chan struct{})
		defer close(stopchan)
		informers.Start(stopchan)
		informers.WaitForCacheSync(stopchan)
		err := rc.reconcileStableAndCanaryService()
		assert.NoError(t, err, "unable to reconcileStableAndCanaryService")
		updatedCanarySVC, err := servicesLister.Services(rc.rollout.Namespace).Get(canaryService.Name)
		assert.NoError(t, err, "unable to get updated canary service")
		if tc.shouldTargetNewRS {
			assert.Equal(t, selectorNewRSVal, updatedCanarySVC.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey],
				"canary SVC should have newRS selector label when newRS has %d replicas and %d AvailableReplicas",
				tc.canaryReplicas, tc.canaryAvailReplicas)
		} else {
			assert.Empty(t, updatedCanarySVC.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey],
				"canary SVC should not have newRS selector label when newRS has %d replicas and %d AvailableReplicas",
				tc.canaryReplicas, tc.canaryAvailReplicas)
		}
	}
}

func TestCanarySVCSelectorsBasicCanaryAbortServiceSwitchBack(t *testing.T) {
	for _, tc := range []struct {
		canaryReplicas      int32
		canaryAvailReplicas int32
		shouldAbortRollout  bool
		shouldTargetNewRS   bool
	}{
		{2, 2, false, true}, // Rollout, canaryService should point at the canary RS
		{2, 2, true, false}, // Rollout aborted, canaryService should point at the stable RS
	} {
		namespace := "namespace"
		selectorLabel := "selector-labels-test"
		selectorNewRSVal := "new-rs-xxx"
		selectorStableRSVal := "stable-rs-xxx"
		stableService := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "stable",
				Namespace:   namespace,
				Annotations: map[string]string{v1alpha1.ManagedByRolloutsKey: selectorLabel},
				Labels: map[string]string{
					v1alpha1.DefaultRolloutUniqueLabelKey: selectorStableRSVal,
				},
			},
		}
		canaryService := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "canary",
				Namespace:   namespace,
				Annotations: map[string]string{v1alpha1.ManagedByRolloutsKey: selectorLabel},
			},
		}
		kubeclient := k8sfake.NewSimpleClientset(stableService, canaryService)
		informers := k8sinformers.NewSharedInformerFactory(kubeclient, 0)
		servicesLister := informers.Core().V1().Services().Lister()

		rollout := &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      selectorLabel,
				Namespace: namespace,
			},
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						StableService: stableService.Name,
						CanaryService: canaryService.Name,
					},
				},
			},
		}

		pc := pauseContext{
			rollout: rollout,
		}
		if tc.shouldAbortRollout {
			pc.AddAbort("Add Abort")
		}

		rc := rolloutContext{
			log:          logutil.WithRollout(rollout),
			pauseContext: &pc,
			reconcilerBase: reconcilerBase{
				servicesLister: servicesLister,
				kubeclientset:  kubeclient,
				recorder:       record.NewFakeEventRecorder(),
			},
			rollout: rollout,
			newRS: &v1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "canary",
					Namespace: namespace,
					Labels: map[string]string{
						v1alpha1.DefaultRolloutUniqueLabelKey: selectorNewRSVal,
					},
				},
				Spec: v1.ReplicaSetSpec{
					Replicas: ptr.To[int32](tc.canaryReplicas),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: tc.canaryAvailReplicas,
				},
			},
			stableRS: &v1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "stable",
					Namespace: namespace,
					Labels: map[string]string{
						v1alpha1.DefaultRolloutUniqueLabelKey: selectorStableRSVal,
					},
				},
				Spec: v1.ReplicaSetSpec{
					Replicas: ptr.To[int32](tc.canaryReplicas),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: tc.canaryAvailReplicas,
				},
			},
		}

		stopchan := make(chan struct{})
		defer close(stopchan)
		informers.Start(stopchan)
		informers.WaitForCacheSync(stopchan)
		err := rc.reconcileStableAndCanaryService()
		assert.NoError(t, err, "unable to reconcileStableAndCanaryService")
		updatedCanarySVC, err := servicesLister.Services(rc.rollout.Namespace).Get(canaryService.Name)
		assert.NoError(t, err, "unable to get updated canary service")
		if tc.shouldTargetNewRS {
			assert.Equal(t, selectorNewRSVal, updatedCanarySVC.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey],
				"canary SVC should have newRS selector label when newRS has %d replicas and %d AvailableReplicas",
				tc.canaryReplicas, tc.canaryAvailReplicas)
		} else {
			assert.Equal(t, selectorStableRSVal, updatedCanarySVC.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey],
				"canary SVC should have stableRS selector label when newRS has %d replicas and %d AvailableReplicas",
				tc.canaryReplicas, tc.canaryAvailReplicas)
		}
	}
}

func TestCanaryRolloutWithInvalidCanaryServiceName(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	rollout := newCanaryRollout("foo", 0, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	canarySvc := newService("invalid-canary", 80, make(map[string]string), rollout)
	rs := newReplicaSetWithStatus(rollout, 0, 0)
	rollout.Spec.Strategy.Canary.CanaryService = canarySvc.Name

	f.rolloutLister = append(f.rolloutLister, rollout)
	f.objects = append(f.objects, rollout)
	f.kubeobjects = append(f.kubeobjects, rs)

	patchIndex := f.expectPatchRolloutAction(rollout)
	f.runExpectError(getKey(rollout, t), true)

	patch := make(map[string]any)
	patchData := f.getPatchedRollout(patchIndex)
	err := json.Unmarshal([]byte(patchData), &patch)
	assert.NoError(t, err)

	c, ok, err := unstructured.NestedSlice(patch, "status", "conditions")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Len(t, c, 2)

	condition, ok := c[1].(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, conditions.InvalidSpecReason, condition["reason"])
	assert.Equal(t, "The Rollout \"foo\" is invalid: spec.strategy.canary.canaryService: Invalid value: \"invalid-canary\": service \"invalid-canary\" not found", condition["message"])
}

func TestCanaryRolloutWithStableService(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	rollout := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	stableSvc := newService("stable", 80, nil, rollout)
	rs := newReplicaSetWithStatus(rollout, 1, 1)
	rollout.Spec.Strategy.Canary.StableService = stableSvc.Name
	rollout.Status.StableRS = rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	f.rolloutLister = append(f.rolloutLister, rollout)
	f.objects = append(f.objects, rollout)
	f.kubeobjects = append(f.kubeobjects, stableSvc, rs)
	f.serviceLister = append(f.serviceLister, stableSvc)

	_ = f.expectPatchServiceAction(stableSvc, rollout.Status.CurrentPodHash)
	_ = f.expectPatchRolloutAction(rollout)
	f.run(getKey(rollout, t))
}

func TestCanaryRolloutWithInvalidStableServiceName(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	rollout := newCanaryRollout("foo", 0, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	rs := newReplicaSetWithStatus(rollout, 0, 0)
	rollout.Spec.Strategy.Canary.StableService = "invalid-stable"
	rollout.Status.StableRS = rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	f.rolloutLister = append(f.rolloutLister, rollout)
	f.objects = append(f.objects, rollout)
	f.kubeobjects = append(f.kubeobjects, rs)

	patchIndex := f.expectPatchRolloutAction(rollout)
	f.runExpectError(getKey(rollout, t), true)

	patch := make(map[string]any)
	patchData := f.getPatchedRollout(patchIndex)
	err := json.Unmarshal([]byte(patchData), &patch)
	assert.NoError(t, err)

	c, ok, err := unstructured.NestedSlice(patch, "status", "conditions")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Len(t, c, 2)

	condition, ok := c[1].(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, conditions.InvalidSpecReason, condition["reason"])
	assert.Equal(t, "The Rollout \"foo\" is invalid: spec.strategy.canary.stableService: Invalid value: \"invalid-stable\": service \"invalid-stable\" not found", condition["message"])
}

func TestCanaryRolloutWithPingPongServices(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	pingSvc := newService("ping-service", 80, nil, r)
	pongSvc := newService("pong-service", 80, nil, r)
	rs1 := newReplicaSetWithStatus(r, 1, 1)
	r.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: pingSvc.Name, PongService: pongSvc.Name}

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	f.kubeobjects = append(f.kubeobjects, pingSvc, pongSvc, rs1)
	f.serviceLister = append(f.serviceLister, pingSvc, pongSvc)

	_ = f.expectPatchServiceAction(pingSvc, r.Status.CurrentPodHash)
	_ = f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))
}

func TestCanaryRolloutWithInvalidPingServiceName(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 0, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	r.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping-service", PongService: "pong-service"}

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	patchIndex := f.expectPatchRolloutAction(r)
	f.runExpectError(getKey(r, t), true)

	patch := make(map[string]any)
	patchData := f.getPatchedRollout(patchIndex)
	err := json.Unmarshal([]byte(patchData), &patch)
	assert.NoError(t, err)

	c, ok, err := unstructured.NestedSlice(patch, "status", "conditions")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Len(t, c, 2)

	condition, ok := c[1].(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, conditions.InvalidSpecReason, condition["reason"])
	assert.Equal(t, "The Rollout \"foo\" is invalid: spec.strategy.canary.pingPong.pingService: Invalid value: \"ping-service\": service \"ping-service\" not found", condition["message"])
}

func TestCanaryRolloutWithInvalidPongServiceName(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 0, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	pingSvc := newService("ping-service", 80, nil, r)
	r.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: pingSvc.Name, PongService: "pong-service"}

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	f.kubeobjects = append(f.kubeobjects, pingSvc)
	f.serviceLister = append(f.serviceLister, pingSvc)

	patchIndex := f.expectPatchRolloutAction(r)
	f.runExpectError(getKey(r, t), true)

	patch := make(map[string]any)
	patchData := f.getPatchedRollout(patchIndex)
	err := json.Unmarshal([]byte(patchData), &patch)
	assert.NoError(t, err)

	c, ok, err := unstructured.NestedSlice(patch, "status", "conditions")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Len(t, c, 2)

	condition, ok := c[1].(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, conditions.InvalidSpecReason, condition["reason"])
	assert.Equal(t, "The Rollout \"foo\" is invalid: spec.strategy.canary.pingPong.pongService: Invalid value: \"pong-service\": service \"pong-service\" not found", condition["message"])
}

func TestCanaryRolloutScaleWhilePaused(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: ptr.To[int32](20),
		},
	}
	r1 := newCanaryRollout("foo", 5, nil, steps, ptr.To[int32](0), intstr.FromInt(1), intstr.FromInt(0))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 5, 5)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 0, 0)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 5, 0, 5, true)
	r2.Spec.Replicas = ptr.To[int32](10)
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	updatedIndex := f.expectPatchReplicaSetAction(rs1)
	patchIndex := f.expectPatchRolloutAction(r2)
	f.run(getKey(r2, t))

	updatedRS := f.getPatchedReplicaSet(updatedIndex)
	assert.Equal(t, int32(8), *updatedRS.Spec.Replicas)

	patch := f.getPatchedRolloutWithoutConditions(patchIndex)
	expectedPatch := calculatePatch(r2, OnlyObservedGenerationPatch)
	assert.JSONEq(t, expectedPatch, patch)
}

func TestResumeRolloutAfterPauseDuration(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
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
	}
	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(1))
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 1, 1, 1, true)
	overAMinuteAgo := metav1.Time{Time: time.Now().Add(-61 * time.Second)}
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	r2.Status.PauseConditions = []v1alpha1.PauseCondition{{
		Reason:    v1alpha1.PauseReasonCanaryPauseStep,
		StartTime: overAMinuteAgo,
	}}
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	f.expectPatchRolloutAction(r2)               // sync 1: this just sets a conditions. ignore for now
	f.expectGetRolloutAction(r2)                 // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r2) // sync 2: this patch should resume the rollout
	f.runWithSyncs(getKey(r2, t), 2)

	patch := f.getPatchedRollout(patchIndex)
	var patchObj map[string]any
	err := json.Unmarshal([]byte(patch), &patchObj)
	assert.NoError(t, err)

	status := patchObj["status"].(map[string]any)
	assert.Equal(t, float64(2), status["currentStepIndex"])
	controllerPause, ok := status["controllerPause"]
	assert.True(t, ok)
	assert.Nil(t, controllerPause)
}

func TestNoResumeAfterPauseDurationIfUserPaused(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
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
	}
	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(1))
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 0, 0)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 1, 1, 1, true)
	overAMinuteAgo := metav1.Time{Time: time.Now().Add(-63 * time.Second)}
	r2.Status.PauseConditions = []v1alpha1.PauseCondition{{
		Reason:    v1alpha1.PauseReasonCanaryPauseStep,
		StartTime: overAMinuteAgo,
	}}
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs1, "")
	conditions.SetRolloutCondition(&r1.Status, progressingCondition)
	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r1.Status, pausedCondition)
	r2.Spec.Paused = true
	f.kubeobjects = append(f.kubeobjects, rs1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	// The conditions patch (after which the controller exits early) now carries the "manually paused" message.
	patchIndex := f.expectPatchRolloutAction(r2)
	f.expectGetRolloutAction(r2) // second reconciliation
	f.expectPatchRolloutAction(r2)
	f.runWithSyncs(getKey(r2, t), 2)
	patch := f.getPatchedRolloutWithoutConditions(patchIndex)
	expectedPatch := `{
		"status": {
			"message": "manually paused",
			"duration": {
				"manualPauseStartedAt": "%s"
			}
		}
	}`
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatch = fmt.Sprintf(expectedPatch, now)
	assert.JSONEq(t, calculatePatch(r2, expectedPatch), patch)
}

func TestHandleNilNewRSOnScaleAndImageChange(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{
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
	}
	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(1))
	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2 := bumpVersion(r1)
	r2.Spec.Replicas = ptr.To[int32](3)
	r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 3, 0, 3, true)
	progressingCondition, _ := newProgressingCondition(conditions.RolloutPausedReason, rs1, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)

	pausedCondition, _ := newPausedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, pausedCondition)

	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)

	completedCondition, _ := newCompletedCondition(false)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)

	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)

	f.expectCreateReplicaSetAction(rs1)          // sync 1: create RS
	f.expectUpdateRolloutStatusAction(r2)        // sync 1: update status
	f.expectGetRolloutAction(r2)                 // re-seed between syncs
	patchIndex := f.expectPatchRolloutAction(r2) // sync 2: main patch
	f.expectPatchReplicaSetAction(rs1)           // sync 2: scale RS
	f.expectPatchReplicaSetAction(rs1)           // sync 2: scale RS

	f.runWithSyncs(getKey(r2, t), 2)
	patch := f.getPatchedRolloutWithoutConditions(patchIndex)
	assert.JSONEq(t, calculatePatch(r2, OnlyObservedGenerationPatch), patch)
}

func TestHandleCanaryAbort(t *testing.T) {
	t.Run("Scale up stable ReplicaSet", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		steps := []v1alpha1.CanaryStep{
			{SetWeight: int32Ptr(10)},
			{SetWeight: int32Ptr(20)},
			{SetWeight: int32Ptr(30)},
		}
		r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(1), intstr.FromInt(1), intstr.FromInt(0))
		rs1 := newReplicaSetWithStatus(r1, 9, 9)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		r2 := bumpVersion(r1)
		rs2 := newReplicaSetWithStatus(r2, 1, 1)

		f.kubeobjects = append(f.kubeobjects, rs1, rs2)
		f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

		r2 = updateCanaryRolloutStatus(r2, rs1PodHash, 10, 1, 10, false)
		r2.Status.Abort = true
		now := timeutil.MetaNow()
		r2.Status.AbortedAt = &now
		r2.Status.Duration.FinishedAt = &now
		r2.Status.Duration.CompletionStatus = ptr.To(v1alpha1.CompletionStatusAborted)
		f.rolloutLister = append(f.rolloutLister, r2)
		f.objects = append(f.objects, r2)

		rsIndex := f.expectPatchReplicaSetAction(rs2)
		patchIndex := f.expectPatchRolloutAction(r2)
		f.run(getKey(r2, t))

		updatedRS := f.getPatchedReplicaSet(rsIndex)
		assert.Equal(t, int32(10), *updatedRS.Spec.Replicas)

		patch := f.getPatchedRollout(patchIndex)
		expectedPatch := `{
			"status":{
				"currentStepIndex": 0,
				"conditions": %s,
				"phase": "Degraded",
				"message": "%s: %s"
			}
		}`
		errmsg := fmt.Sprintf(conditions.RolloutAbortedMessage, 2)
		newConditions := generateConditionsPatch(true, conditions.RolloutAbortedReason, r2, false, "", false)
		assert.JSONEq(t, calculatePatch(r2, fmt.Sprintf(expectedPatch, newConditions, conditions.RolloutAbortedReason, errmsg)), patch)
	})

	t.Run("Do not reset currentStepCount and reset abort if newRS is stableRS", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		steps := []v1alpha1.CanaryStep{
			{SetWeight: int32Ptr(10)},
			{SetWeight: int32Ptr(20)},
			{SetWeight: int32Ptr(30)},
		}
		r1 := newCanaryRollout("foo", 2, nil, steps, int32Ptr(3), intstr.FromInt(1), intstr.FromInt(0))
		r1.Status.Abort = true
		now := timeutil.MetaNow()
		r1.Status.AbortedAt = &now
		rs1 := newReplicaSetWithStatus(r1, 2, 2)
		rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		r1 = updateCanaryRolloutStatus(r1, rs1PodHash, 2, 2, 2, false)

		f.kubeobjects = append(f.kubeobjects, rs1)
		f.replicaSetLister = append(f.replicaSetLister, rs1)

		f.rolloutLister = append(f.rolloutLister, r1)
		f.objects = append(f.objects, r1)

		patchIndex := f.expectPatchRolloutAction(r1)
		f.run(getKey(r1, t))
		patch := f.getPatchedRollout(patchIndex)
		expectedPatch := `{
			"status":{
				"abort": null,
				"abortedAt": null,
				"conditions": %s,
				"duration": {
					"completionStatus": "Promoted",
					"finishedAt": "%s"
				}
			}
		}`
		newConditions := generateConditionsPatch(true, conditions.ReplicaSetUpdatedReason, r1, false, "", true)
		assert.JSONEq(t, calculatePatch(r1, fmt.Sprintf(expectedPatch, newConditions, now.UTC().Format(time.RFC3339))), patch)
		f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
	})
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
