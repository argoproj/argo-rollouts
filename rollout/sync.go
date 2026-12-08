package rollout

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	patchtypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/kubernetes/pkg/controller"
	labelsutil "k8s.io/kubernetes/pkg/util/labels"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/validation"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/diff"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
	"github.com/argoproj/argo-rollouts/utils/hash"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// getAllReplicaSetsAndSyncRevision returns all the replica sets for the provided rollout (new and all old), with new RS's and rollout's revision updated.
//
//  1. Get all old RSes this rollout targets, and calculate the max revision number among them (maxOldV).
//  2. Get new RS this rollout targets (whose pod template matches rollout's), and update new RS's revision number to (maxOldV + 1),
//     only if its revision number is smaller than (maxOldV + 1). If this step failed, we'll update it in the next rollout sync loop.
//  3. Copy new RS's revision number to rollout (update rollout's revision). If this step failed, we'll update it in the next rollout sync loop.
//  4. If there's no existing new RS and createIfNotExisted is true, create one with appropriate revision number (maxOldRevision + 1) and replicas.
//     Note that the pod-template-hash will be added to adopted RSes and pods.
//
// Note that currently the rollout controller is using caches to avoid querying the server for reads.
// This may lead to stale reads of replica sets, thus incorrect  v status.
func (c *rolloutContext) getAllReplicaSetsAndSyncRevision() (*appsv1.ReplicaSet, error) {
	// Get new replica set with the updated revision number
	newRS, err := c.syncReplicaSetRevision()
	if err != nil {
		return nil, err
	}

	return newRS, nil
}

// Returns a replica set that matches the intent of the given rollout. Returns nil if the new replica set doesn't exist yet.
// 1. Get existing new RS (the RS that the given rollout targets, whose pod template is the same as rollout's).
// 2. If there's existing new RS, update its revision number if it's smaller than (maxOldRevision + 1), where maxOldRevision is the max revision number among all old RSes.
func (c *rolloutContext) syncReplicaSetRevision() (*appsv1.ReplicaSet, error) {
	if c.newRS == nil {
		return nil, nil
	}
	ctx := context.TODO()

	// Calculate the max revision number among all old RSes
	maxOldRevision := replicasetutil.MaxRevision(c.olderRSs)
	// Calculate revision number for this new replica set
	newRevision := strconv.FormatInt(maxOldRevision+1, 10)

	// Latest replica set exists. We need to sync its annotations (includes copying all but
	// annotationsToSkip from the parent rollout, and update revision and desiredReplicas)
	// and also update the revision annotation in the rollout with the
	// latest revision.
	// The change is a function so that it can be applied again to the live ReplicaSet if the Update conflicts.
	change := func(rs *appsv1.ReplicaSet) (*appsv1.ReplicaSet, bool) {
		rsCopy := rs.DeepCopy()

		// Set existing new replica set's annotation
		annotationsUpdated := annotations.SetNewReplicaSetAnnotations(c.rollout, rsCopy, newRevision, true)
		minReadySecondsNeedsUpdate := rsCopy.Spec.MinReadySeconds != c.rollout.Spec.MinReadySeconds
		affinityNeedsUpdate := replicasetutil.IfInjectedAntiAffinityRuleNeedsUpdate(rsCopy.Spec.Template.Spec.Affinity, *c.rollout)
		if !annotationsUpdated && !minReadySecondsNeedsUpdate && !affinityNeedsUpdate {
			return rsCopy, false
		}

		rsCopy.Spec.MinReadySeconds = c.rollout.Spec.MinReadySeconds
		rsCopy.Spec.Template.Spec.Affinity = replicasetutil.GenerateReplicaSetAffinity(*c.rollout)
		return rsCopy, true
	}
	rsCopy, changed := change(c.newRS)

	if changed {
		rs, err := c.updateReplicaSet(ctx, rsCopy)
		if errors.IsConflict(err) {
			rs, err = c.patchReplicaSetAfterConflict(ctx, c.newRS, change, err)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to update replicaset revision on %s: %w", rsCopy.Name, err)
		}
		return rs, nil
	}

	// Should use the revision in existingNewRS's annotation, since it set by before
	if err := c.setRolloutRevision(rsCopy.Annotations[annotations.RevisionAnnotation]); err != nil {
		return nil, err
	}

	// If no other Progressing condition has been recorded and we need to estimate the progress
	// of this rollout then it is likely that old users started caring about progress. In that
	// case we need to take into account the first time we noticed their new replica set.
	cond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutProgressing)
	if cond == nil {
		msg := fmt.Sprintf(conditions.FoundNewRSMessage, rsCopy.Name)
		condition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, conditions.FoundNewRSReason, msg)
		conditions.SetRolloutCondition(&c.rollout.Status, *condition)
		updatedRollout, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(c.rollout.Namespace).UpdateStatus(ctx, c.rollout, metav1.UpdateOptions{})
		if err != nil {
			c.log.WithError(err).Error("Error: updating rollout status in syncReplicaSetRevision")
			return nil, err
		}
		c.rollout = updatedRollout
		c.newRollout = updatedRollout.DeepCopy()
		c.log.Infof("Initialized Progressing condition: %v", condition)
	}
	return rsCopy, nil
}

func (c *rolloutContext) setRolloutRevision(revision string) error {
	if annotations.SetRolloutRevision(c.rollout, revision) {
		updatedRollout, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(c.rollout.Namespace).Update(context.TODO(), c.rollout, metav1.UpdateOptions{})
		if err != nil {
			c.log.WithError(err).Error("Error: updating rollout revision")
			return err
		}
		c.newRollout = updatedRollout.DeepCopy()
		c.rollout = updatedRollout
		if err := c.refResolver.Resolve(c.rollout); err != nil {
			return err
		}
		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.RolloutUpdatedReason}, conditions.RolloutUpdatedMessage, revision)
	}
	return nil
}

func (c *rolloutContext) createDesiredReplicaSet() (*appsv1.ReplicaSet, error) {
	ctx := context.TODO()
	// Calculate the max revision number among all old RSes
	maxOldRevision := replicasetutil.MaxRevision(c.olderRSs)
	// Calculate revision number for this new replica set
	newRevision := strconv.FormatInt(maxOldRevision+1, 10)

	// new ReplicaSet does not exist, create one.
	newRSTemplate := *c.rollout.Spec.Template.DeepCopy()
	// Add default anti-affinity rule if antiAffinity bool set and RSTemplate meets requirements
	newRSTemplate.Spec.Affinity = replicasetutil.GenerateReplicaSetAffinity(*c.rollout)
	podTemplateSpecHash := hash.ComputePodTemplateHash(&c.rollout.Spec.Template, c.rollout.Status.CollisionCount)
	newRSTemplate.Labels = labelsutil.CloneAndAddLabel(c.rollout.Spec.Template.Labels, v1alpha1.DefaultRolloutUniqueLabelKey, podTemplateSpecHash)
	// Add podTemplateHash label to selector.
	newRSSelector := labelsutil.CloneSelectorAndAddLabel(c.rollout.Spec.Selector, v1alpha1.DefaultRolloutUniqueLabelKey, podTemplateSpecHash)

	// Create new ReplicaSet
	newRS := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            c.rollout.Name + "-" + podTemplateSpecHash,
			Namespace:       c.rollout.Namespace,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(c.rollout, controllerKind)},
			Labels:          newRSTemplate.Labels,
		},
		Spec: appsv1.ReplicaSetSpec{
			Replicas:        new(int32),
			MinReadySeconds: c.rollout.Spec.MinReadySeconds,
			Selector:        newRSSelector,
			Template:        newRSTemplate,
		},
	}
	newRS.Spec.Replicas = ptr.To[int32](0)
	// Set new replica set's annotation
	annotations.SetNewReplicaSetAnnotations(c.rollout, newRS, newRevision, false)

	if c.rollout.Spec.Strategy.Canary != nil || c.rollout.Spec.Strategy.BlueGreen != nil {
		var ephemeralMetadata *v1alpha1.PodTemplateMetadata
		if c.stableRS != nil && c.stableRS != c.newRS {
			// If this is a canary rollout, with ephemeral *canary* metadata, and there is a stable RS,
			// then inject the canary metadata so that all the RS's new pods get the canary labels/annotation
			if c.rollout.Spec.Strategy.Canary != nil {
				ephemeralMetadata = c.rollout.Spec.Strategy.Canary.CanaryMetadata
			} else {
				ephemeralMetadata = c.rollout.Spec.Strategy.BlueGreen.PreviewMetadata
			}
		} else {
			// Otherwise, if stableRS is nil, we are in a brand-new rollout and then this replicaset
			// will eventually become the stableRS, so we should inject the stable labels/annotation
			if c.rollout.Spec.Strategy.Canary != nil {
				ephemeralMetadata = c.rollout.Spec.Strategy.Canary.StableMetadata
			} else {
				ephemeralMetadata = c.rollout.Spec.Strategy.BlueGreen.ActiveMetadata
			}
		}
		newRS, _ = replicasetutil.SyncReplicaSetEphemeralPodMetadata(newRS, ephemeralMetadata)
	}

	// Create the new ReplicaSet. If it already exists, then we need to check for possible
	// hash collisions. If there is any other error, we need to report it in the status of
	// the Rollout.
	alreadyExists := false
	createdRS, err := c.kubeclientset.AppsV1().ReplicaSets(c.rollout.Namespace).Create(ctx, newRS, metav1.CreateOptions{})
	switch {
	// We may end up hitting this due to a slow cache or a fast resync of the Rollout.
	case errors.IsAlreadyExists(err):
		alreadyExists = true

		// Fetch a copy of the ReplicaSet.
		rs, rsErr := c.replicaSetLister.ReplicaSets(newRS.Namespace).Get(newRS.Name)
		if rsErr != nil {
			return nil, rsErr
		}

		// If the Rollout owns the ReplicaSet and the ReplicaSet's PodTemplateSpec is semantically
		// deep equal to the PodTemplateSpec of the Rollout, it's the Rollout's new ReplicaSet.
		// Otherwise, this is a hash collision and we need to increment the collisionCount field in
		// the status of the Rollout and requeue to try the creation in the next sync.
		controllerRef := metav1.GetControllerOf(rs)
		if controllerRef != nil && controllerRef.UID == c.rollout.UID && replicasetutil.PodTemplateEqualIgnoreHash(&rs.Spec.Template, &c.rollout.Spec.Template) {
			createdRS = rs
			err = nil
			break
		}

		// Matching ReplicaSet is not equal - increment the collisionCount in the RolloutStatus
		// and requeue the Rollout.
		if c.rollout.Status.CollisionCount == nil {
			c.rollout.Status.CollisionCount = new(int32)
		}
		preCollisionCount := *c.rollout.Status.CollisionCount
		*c.rollout.Status.CollisionCount++
		// Update the collisionCount for the Rollout and let it requeue by returning the original
		// error.
		_, roErr := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(c.rollout.Namespace).UpdateStatus(ctx, c.rollout, metav1.UpdateOptions{})
		if roErr == nil {
			c.log.Warnf("Found a hash collision - bumped collisionCount (%d->%d) to resolve it", preCollisionCount, *c.rollout.Status.CollisionCount)
		}
		return nil, err
	case err != nil:
		msg := fmt.Sprintf(conditions.FailedRSCreateMessage, newRS.Name, err)
		c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.FailedRSCreateReason}, msg)
		newStatus := c.rollout.Status.DeepCopy()
		cond := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.FailedRSCreateReason, msg)
		patchErr := c.patchCondition(c.rollout, newStatus, cond)
		if patchErr != nil {
			c.log.Warnf("Error Patching Rollout Conditions: %s", patchErr.Error())
		}
		return nil, err
	default:
		c.log.Infof("Created ReplicaSet %s", createdRS.Name)
	}

	if err := c.setRolloutRevision(newRevision); err != nil {
		return nil, err
	}

	if !alreadyExists {
		revision, _ := replicasetutil.Revision(createdRS)
		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.NewReplicaSetReason}, conditions.NewReplicaSetDetailedMessage, createdRS.Name, revision)

		msg := fmt.Sprintf(conditions.NewReplicaSetMessage, createdRS.Name)
		condition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, conditions.NewReplicaSetReason, msg)
		conditions.SetRolloutCondition(&c.rollout.Status, *condition)
		updatedRollout, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(c.rollout.Namespace).UpdateStatus(ctx, c.rollout, metav1.UpdateOptions{})
		if err != nil {
			return nil, err
		}
		c.newRollout = updatedRollout.DeepCopy()
		c.rollout = updatedRollout
		if err := c.refResolver.Resolve(c.rollout); err != nil {
			return nil, err
		}
		c.log.Infof("Set rollout condition: %v", condition)
	}
	return createdRS, err
}

// syncReplicasOnly is responsible for reconciling rollouts on scaling events.
func (c *rolloutContext) syncReplicasOnly() error {
	c.log.Infof("Syncing replicas only due to scaling event")
	var err error
	c.newRS, err = c.getAllReplicaSetsAndSyncRevision()
	if err != nil {
		return fmt.Errorf("failed to getAllReplicaSetsAndSyncRevision in syncReplicasOnly: %w", err)
	}
	newStatus := c.rollout.Status.DeepCopy()

	// NOTE: it is possible for newRS to be nil (e.g. when template and replicas changed at same time)
	if c.rollout.Spec.Strategy.BlueGreen != nil {
		_, activeSvc, err := c.getPreviewAndActiveServices()
		if err != nil {
			return nil
		}
		if err := c.reconcileBlueGreenReplicaSets(activeSvc); err != nil {
			// If we get an error while trying to scale, the rollout will be requeued
			// so we can abort this resync
			return fmt.Errorf("failed to reconcileBlueGreenReplicaSets in syncReplicasOnly: %w", err)
		}
		activeRS, _ := replicasetutil.GetReplicaSetByTemplateHash(c.allRSs, newStatus.BlueGreen.ActiveSelector)
		if activeRS != nil {
			newStatus.HPAReplicas = activeRS.Status.Replicas
			newStatus.AvailableReplicas = activeRS.Status.AvailableReplicas
		} else {
			// when we do not have an active replicaset, accounting is done on the default rollout selector
			newStatus.HPAReplicas = replicasetutil.GetActualReplicaCountForReplicaSets(c.allRSs)
			newStatus.AvailableReplicas = replicasetutil.GetAvailableReplicaCountForReplicaSets(c.allRSs)
		}
	}
	// The controller wants to use the rolloutCanary method to reconcile the rollout if the rollout is not paused.
	// If there are no scaling events, the rollout should only sync its status
	if c.rollout.Spec.Strategy.Canary != nil {
		if _, err := c.reconcileCanaryReplicaSets(); err != nil {
			// If we get an error while trying to scale, the rollout will be requeued
			// so we can abort this resync
			return fmt.Errorf("failed to reconcileCanaryReplicaSets in syncReplicasOnly: %w", err)
		}
		newStatus.AvailableReplicas = replicasetutil.GetAvailableReplicaCountForReplicaSets(c.allRSs)
		newStatus.HPAReplicas = replicasetutil.GetActualReplicaCountForReplicaSets(c.allRSs)
	}
	return c.persistRolloutStatus(newStatus)
}

// isScalingEvent checks whether the provided rollout has been updated with a scaling event
// by looking at the desired-replicas annotation in the active replica sets of the rollout.
//
// rsList should come from getReplicaSetsForRollout(r).
func (c *rolloutContext) isScalingEvent() (bool, error) {
	var err error
	c.newRS, err = c.getAllReplicaSetsAndSyncRevision()
	if err != nil {
		return false, fmt.Errorf("failed to getAllReplicaSetsAndSyncRevision in isScalingEvent: %w", err)
	}

	// We only care about scaling events on the newRS and stableRS because these are the only replicasets that we ever
	// adjust the replicas counts on as well as the desired annotation. When we have stacked rollouts going the middle
	// replicasets will never have the desired annotation updated this can cause a tight loop of isScalingEvent -> syncReplicasOnly -> isScalingEvent
	for _, rs := range controller.FilterActiveReplicaSets([]*appsv1.ReplicaSet{c.newRS, c.stableRS}) {
		desired, ok := annotations.GetDesiredReplicasAnnotation(rs)
		if !ok {
			continue
		}
		if desired != defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas) {
			return true, nil
		}
	}
	return false, nil
}

func (c *rolloutContext) scaleReplicaSetAndRecordEvent(rs *appsv1.ReplicaSet, newScale int32) (bool, *appsv1.ReplicaSet, error) {
	// No need to scale
	if *(rs.Spec.Replicas) == newScale && !annotations.ReplicasAnnotationsNeedUpdate(rs, defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas)) {
		return false, rs, nil
	}
	var scalingOperation string
	if *(rs.Spec.Replicas) < newScale {
		scalingOperation = "up"
	} else {
		scalingOperation = "down"
	}
	scaled, newRS, err := c.scaleReplicaSet(rs, newScale, c.rollout, scalingOperation)
	if err != nil {
		return scaled, newRS, fmt.Errorf("failed to scaleReplicaSet in scaleReplicaSetAndRecordEvent: %w", err)
	}
	return scaled, newRS, err
}

func (c *rolloutContext) scaleReplicaSet(rs *appsv1.ReplicaSet, newScale int32, rollout *v1alpha1.Rollout, scalingOperation string) (bool, *appsv1.ReplicaSet, error) {
	ctx := context.TODO()
	sizeNeedsUpdate := *(rs.Spec.Replicas) != newScale
	fullScaleDown := newScale == int32(0)
	rolloutReplicas := defaults.GetReplicasOrDefault(rollout.Spec.Replicas)
	annotationsNeedUpdate := annotations.ReplicasAnnotationsNeedUpdate(rs, rolloutReplicas)

	var err error
	scaled := false
	if sizeNeedsUpdate || annotationsNeedUpdate {
		rsCopy := rs.DeepCopy()
		oldScale := defaults.GetReplicasOrDefault(rs.Spec.Replicas)
		*(rsCopy.Spec.Replicas) = newScale
		annotations.SetReplicasAnnotations(rsCopy, rolloutReplicas)
		removeScaleDownDeadline := fullScaleDown && !c.shouldDelayScaleDownOnAbort()
		if removeScaleDownDeadline {
			// This bypasses the normal call to removeScaleDownDelay and then depends on the removal via an update in updateReplicaSet
			delete(rsCopy.Annotations, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
		}

		cachedRS := rs
		rs, err = c.updateReplicaSet(ctx, rsCopy)
		if errors.IsConflict(err) {
			// The ReplicaSet was written to after we read it. If only its status or metadata changed, the scale can
			// still be applied with a patch instead of failing this reconcile.
			rs, err = c.patchReplicaSetScaleAfterConflict(ctx, cachedRS, newScale, rolloutReplicas, removeScaleDownDeadline, err)
		}
		if err != nil {
			return scaled, rs, fmt.Errorf("failed to updateReplicaSet in scaleReplicaSet: %w", err)
		}

		if sizeNeedsUpdate {
			scaled = true
			revision, _ := replicasetutil.Revision(rs)
			c.recorder.Eventf(rollout, record.EventOptions{EventReason: conditions.ScalingReplicaSetReason}, conditions.ScalingReplicaSetMessage, scalingOperation, rs.Name, revision, oldScale, newScale)
		}
	}
	return scaled, rs, err
}

// patchReplicaSetScaleAfterConflict applies the scale that scaleReplicaSet could not Update because of a conflict.
//
// The Update carries the resourceVersion of the ReplicaSet that was read at the start of the reconcile, so it is
// rejected if anything wrote to the ReplicaSet since then. That includes the status updates the ReplicaSet
// controller makes each time one of its pods changes readiness. On a large ReplicaSet those can be frequent enough
// that the Update is rejected on every reconcile, and the Rollout stops progressing.
//
// A JSON merge patch carries no resourceVersion and cannot conflict, so it is only sent after checking that the live
// ReplicaSet is the one the scale was computed for (same UID) and that its spec is unchanged (same generation, which
// the API server increments on every spec change and on nothing else). Otherwise the conflict is returned and the
// Rollout is reconciled again, as it would be without the patch.
//
// The patch sets only what the Update would have changed: spec.replicas, the desired-replicas annotation and, when
// removeScaleDownDeadline is set, the removal of the scale-down-deadline annotation.
func (c *rolloutContext) patchReplicaSetScaleAfterConflict(ctx context.Context, rs *appsv1.ReplicaSet, newScale, rolloutReplicas int32, removeScaleDownDeadline bool, conflictErr error) (*appsv1.ReplicaSet, error) {
	client := c.kubeclientset.AppsV1().ReplicaSets(rs.Namespace)

	live, err := client.Get(ctx, rs.Name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("error getting replicaset %s after an update conflict: %w", rs.Name, err)
	}
	if live.UID != rs.UID || live.Generation != rs.Generation {
		c.log.Infof("Conflict updating ReplicaSet '%s' and its spec has changed (generation %d, was %d): not patching the scale", rs.Name, live.Generation, rs.Generation)
		return nil, conflictErr
	}

	patch, err := replicaSetScalePatch(rs.UID, newScale, rolloutReplicas, removeScaleDownDeadline)
	if err != nil {
		return nil, fmt.Errorf("error creating the scale patch for replicaset %s: %w", rs.Name, err)
	}
	patched, err := client.Patch(ctx, rs.Name, patchtypes.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, fmt.Errorf("error patching the scale of replicaset %s after an update conflict: %w", rs.Name, err)
	}
	c.log.Infof("Conflict updating ReplicaSet '%s' with an unchanged spec (generation %d): patched replicas to %d", rs.Name, rs.Generation, newScale)
	return patched, nil
}

// replicaSetScalePatch returns the JSON merge patch that scales a ReplicaSet.
//
// The UID is a precondition: the API server rejects the patch if the ReplicaSet was deleted and recreated under the
// same name. A null annotation value removes the annotation and is ignored if the annotation is absent.
func replicaSetScalePatch(uid patchtypes.UID, newScale, rolloutReplicas int32, removeScaleDownDeadline bool) ([]byte, error) {
	annots := map[string]any{
		annotations.DesiredReplicasAnnotation: strconv.Itoa(int(rolloutReplicas)),
	}
	if removeScaleDownDeadline {
		annots[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = nil
	}
	meta := map[string]any{"annotations": annots}
	if uid != "" {
		meta["uid"] = string(uid)
	}
	return json.Marshal(map[string]any{
		"metadata": meta,
		"spec":     map[string]any{"replicas": newScale},
	})
}

// calculateStatus calculates the common fields for all rollouts by looking into the provided replica sets.
// errUnsupportedReplicaSetChange is returned for a change that replicaSetChangePatch cannot express.
var errUnsupportedReplicaSetChange = stderrors.New("the change is not limited to annotations, minReadySeconds and the pod template's labels, annotations and affinity")

// patchReplicaSetAfterConflict applies a change to a ReplicaSet whose Update was rejected with a conflict. It is used
// for the two Updates other than the scale: the revision sync and the ephemeral metadata sync.
//
// change is the function that produced the rejected Update: it returns a changed copy of a ReplicaSet and whether
// the copy differs. It is run again on the live ReplicaSet, so the result does not depend on how old the cached copy
// was, and the difference is sent as a JSON merge patch. The patch carries no resourceVersion, so status updates
// cannot reject it, and it names only the fields that change, so everything else on the ReplicaSet is left as it is.
//
// The patch is sent only if the live ReplicaSet is the one that was read (same UID) and the change is one that
// replicaSetChangePatch can express. Otherwise the conflict is returned and the Rollout is reconciled again, as it
// would be without the patch. If the live ReplicaSet already has the change, nothing is sent.
//
// Unlike the scale, these changes do not depend on the status or the replica count of the cached copy, so the
// generation of the live ReplicaSet is not compared.
func (c *rolloutContext) patchReplicaSetAfterConflict(ctx context.Context, cached *appsv1.ReplicaSet, change func(*appsv1.ReplicaSet) (*appsv1.ReplicaSet, bool), conflictErr error) (*appsv1.ReplicaSet, error) {
	client := c.kubeclientset.AppsV1().ReplicaSets(cached.Namespace)

	live, err := client.Get(ctx, cached.Name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("error getting replicaset %s after an update conflict: %w", cached.Name, err)
	}
	if live.UID != cached.UID {
		c.log.Infof("Conflict updating ReplicaSet '%s' and it has been replaced: not patching it", cached.Name)
		return nil, conflictErr
	}

	desired, changed := change(live)
	if !changed {
		c.log.Infof("Conflict updating ReplicaSet '%s' and it already has the change: nothing to patch", cached.Name)
		return live, nil
	}
	patch, err := replicaSetChangePatch(live, desired)
	if stderrors.Is(err, errUnsupportedReplicaSetChange) {
		c.log.Warnf("Conflict updating ReplicaSet '%s': not patching it: %v", cached.Name, err)
		return nil, conflictErr
	}
	if err != nil {
		return nil, fmt.Errorf("error creating the patch for replicaset %s: %w", cached.Name, err)
	}
	if patch == nil {
		return live, nil
	}
	patched, err := client.Patch(ctx, cached.Name, patchtypes.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, fmt.Errorf("error patching replicaset %s after an update conflict: %w", cached.Name, err)
	}
	c.log.Infof("Conflict updating ReplicaSet '%s': applied the change as a patch: %s", cached.Name, patch)
	return patched, nil
}

// replicaSetChangePatch returns the JSON merge patch that changes live into desired, or nil if there is nothing to
// change.
//
// It carries only what the revision sync and the ephemeral metadata sync change: the annotations, minReadySeconds,
// and the labels, annotations and affinity of the pod template. If desired differs from live in anything else, it
// returns errUnsupportedReplicaSetChange, so that a change is never applied in part.
//
// Labels and annotations are patched key by key: a key that is not named keeps the value it has on the server, and a
// null value removes the key. The UID is a precondition: the API server rejects the patch if the ReplicaSet was
// deleted and recreated under the same name.
func replicaSetChangePatch(live, desired *appsv1.ReplicaSet) ([]byte, error) {
	// rest is desired with the fields this patch carries taken from live, so it equals live unless something else
	// was changed.
	rest := desired.DeepCopy()
	rest.Annotations = live.Annotations
	rest.Spec.MinReadySeconds = live.Spec.MinReadySeconds
	rest.Spec.Template.Labels = live.Spec.Template.Labels
	rest.Spec.Template.Annotations = live.Spec.Template.Annotations
	rest.Spec.Template.Spec.Affinity = live.Spec.Template.Spec.Affinity
	if !apiequality.Semantic.DeepEqual(rest, live) {
		return nil, errUnsupportedReplicaSetChange
	}

	meta := map[string]any{}
	if annots := stringMapPatch(live.Annotations, desired.Annotations); annots != nil {
		meta["annotations"] = annots
	}

	templateMeta := map[string]any{}
	if labels := stringMapPatch(live.Spec.Template.Labels, desired.Spec.Template.Labels); labels != nil {
		templateMeta["labels"] = labels
	}
	if annots := stringMapPatch(live.Spec.Template.Annotations, desired.Spec.Template.Annotations); annots != nil {
		templateMeta["annotations"] = annots
	}
	template := map[string]any{}
	if len(templateMeta) > 0 {
		template["metadata"] = templateMeta
	}
	if !apiequality.Semantic.DeepEqual(live.Spec.Template.Spec.Affinity, desired.Spec.Template.Spec.Affinity) {
		affinity, err := affinityPatch(live.Spec.Template.Spec.Affinity, desired.Spec.Template.Spec.Affinity)
		if err != nil {
			return nil, err
		}
		template["spec"] = map[string]any{"affinity": affinity}
	}

	spec := map[string]any{}
	if live.Spec.MinReadySeconds != desired.Spec.MinReadySeconds {
		spec["minReadySeconds"] = desired.Spec.MinReadySeconds
	}
	if len(template) > 0 {
		spec["template"] = template
	}

	if len(meta) == 0 && len(spec) == 0 {
		// change reported a difference that is not one, for example an empty map instead of no map.
		return nil, nil
	}
	if live.UID != "" {
		meta["uid"] = string(live.UID)
	}
	patch := map[string]any{"metadata": meta}
	if len(spec) > 0 {
		patch["spec"] = spec
	}
	return json.Marshal(patch)
}

// stringMapPatch returns the JSON merge patch that changes the map from into the map to, or nil if they have the
// same entries: the entries of to that from does not have, and a null for each key that only from has.
func stringMapPatch(from, to map[string]string) map[string]any {
	patch := map[string]any{}
	for key, value := range to {
		if old, ok := from[key]; !ok || old != value {
			patch[key] = value
		}
	}
	for key := range from {
		if _, ok := to[key]; !ok {
			patch[key] = nil
		}
	}
	if len(patch) == 0 {
		return nil
	}
	return patch
}

// affinityPatch returns the JSON merge patch value that changes the affinity live into desired. A merge patch merges
// objects key by key, so removing a rule needs a null for it: jsonpatch.CreateMergePatch produces those. Lists are
// replaced as a whole.
func affinityPatch(live, desired *corev1.Affinity) (any, error) {
	if desired == nil {
		// A null removes the affinity.
		return nil, nil
	}
	desiredJSON, err := json.Marshal(desired)
	if err != nil {
		return nil, err
	}
	if live == nil {
		return json.RawMessage(desiredJSON), nil
	}
	liveJSON, err := json.Marshal(live)
	if err != nil {
		return nil, err
	}
	patch, err := jsonpatch.CreateMergePatch(liveJSON, desiredJSON)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(patch), nil
}

func (c *rolloutContext) calculateBaseStatus() v1alpha1.RolloutStatus {
	prevStatus := c.rollout.Status

	prevCond := conditions.GetRolloutCondition(prevStatus, v1alpha1.InvalidSpec)
	err := c.getRolloutValidationErrors()
	if err == nil && prevCond != nil {
		conditions.RemoveRolloutCondition(&prevStatus, v1alpha1.InvalidSpec)
	}

	var currentPodHash string
	if c.newRS == nil {
		// newRS potentially might be nil when called by syncReplicasOnly(). For this
		// to happen, the user would have had to simultaneously change the number of replicas, and
		// the pod template spec at the same time.
		currentPodHash = hash.ComputePodTemplateHash(&c.rollout.Spec.Template, c.rollout.Status.CollisionCount)
		c.log.Infof("Assuming %s for new replicaset pod hash", currentPodHash)
	} else {
		currentPodHash = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	}

	newStatus := c.newStatus
	newStatus.CurrentPodHash = currentPodHash
	newStatus.Replicas = replicasetutil.GetActualReplicaCountForReplicaSets(c.allRSs)
	newStatus.UpdatedReplicas = replicasetutil.GetActualReplicaCountForReplicaSets([]*appsv1.ReplicaSet{c.newRS})
	newStatus.ReadyReplicas = replicasetutil.GetReadyReplicaCountForReplicaSets(c.allRSs)
	newStatus.CollisionCount = c.rollout.Status.CollisionCount
	newStatus.Conditions = prevStatus.Conditions
	newStatus.RestartedAt = c.newStatus.RestartedAt
	newStatus.PromoteFull = (newStatus.CurrentPodHash != newStatus.StableRS) && prevStatus.PromoteFull

	return newStatus
}

// calculateStatusDuration handles all duration tracking state transitions.
// This includes: new rollout detection, superseded rollout handling, abort detection,
// completion detection, manual pause tracking, and retry detection.
// Returns the updated status with duration field calculated.
// When a completion transition is detected, the duration metric is stashed on
// c.pendingDurationMetric and emitted by emitPendingRolloutDuration only after
// the corresponding status change has been persisted.
//
// Transition Detection Strategy:
// - prevStatus = Status currently persisted in Kubernetes (the "before" state)
// - newStatus = Status being calculated in this reconciliation (the "after" state)
// Most duration tracking involves detecting state transitions (events), not just states.
// For example: "rollout just started" requires comparing old (completed) vs new (in-progress).
//
// NOTE: this function is reachable from two paths: persistRolloutStatus (full
// reconcile, after getAllReplicaSetsAndSyncRevision has found or created
// c.newRS) and patchCondition via checkPausedConditions (before RS sync).
// The generation gate in checkPausedConditions guarantees the spec has NOT
// changed when we run on the patchCondition path. This matters because:
//  1. isRollback() path would misclassify a rollback as superseded.
//  2. patchCondition path would re-fire the superseded transition
//     (and re-emit its metric) on the next reconcile.
func (c *rolloutContext) calculateStatusDuration(newStatus *v1alpha1.RolloutStatus) *v1alpha1.RolloutDurationStatus {
	if newStatus == nil {
		return nil
	}
	if conditions.GetRolloutCondition(*newStatus, v1alpha1.InvalidSpec) != nil {
		// Do not update duration tracking when the rollout spec is invalid.
		return newStatus.Duration
	}
	durationStatus := newStatus.Duration.DeepCopy()
	prevStatus := c.rollout.Status
	now := timeutil.MetaNow()

	// Determine if spec changed (for superseded rollout detection) or if it's the initial rollout
	// CurrentPodHash == "" allows use to know that it is the initial rollout
	podSpecChanged := c.rollout.Status.CurrentPodHash == ""
	if c.rollout.Spec.Strategy.Canary != nil {
		podSpecChanged = podSpecChanged || replicasetutil.PodTemplateOrStepsChanged(c.rollout, c.newRS)
	} else if c.rollout.Spec.Strategy.BlueGreen != nil {
		podSpecChanged = podSpecChanged || replicasetutil.CheckPodSpecChange(c.rollout, c.newRS)
	}

	isPromoted := newStatus.StableRS == newStatus.CurrentPodHash
	hasReachedDesiredReplicas := c.newRS != nil && c.newRS.Status.AvailableReplicas >= defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas)
	isCompleted := isPromoted && hasReachedDesiredReplicas
	isAborted := c.pauseContext.IsAborted()

	progCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutProgressing)
	wasAborted := progCond != nil && progCond.Reason == conditions.RolloutAbortedReason
	isRetry := !isAborted && wasAborted

	durationPaused := prevStatus.Duration != nil && prevStatus.Duration.ManualPauseStartedAt != nil
	durationInProgress := prevStatus.Duration != nil && prevStatus.Duration.RolloutStartedAt != nil && !prevStatus.Duration.IsCompleted()

	if durationInProgress {
		// Rollout is in progress
		if podSpecChanged {
			// First rollout or Rollout was interrupted mid-execution
			if c.isRollback() {
				// If the rollout is a rollback, we keep the current duration
				// The user explicitly reverted the rollout to the previous pod spec
				status := v1alpha1.CompletionStatusRolledBack
				if c.isFastRollback() {
					status = v1alpha1.CompletionStatusFastRolledBack
				}
				durationStatus.CompletionStatus = &status
				c.log.WithField("event", "rollout_rollback").
					WithField("reason", "reverted to previous revision causing "+status+" rollout").
					Info("Rollout rollback")

			} else {
				// Rollout was interrupted mid-execution
				durationStatus.CompleteRollout(now, v1alpha1.CompletionStatusSuperseded)
				c.pendingDurationMetric = durationStatus.DeepCopy()

				completionReason := "Pod template changed mid-rollout"
				if c.rollout.Spec.Strategy.Canary != nil {
					completionReason = "Pod template or steps changed mid-rollout"
				}

				// Log superseded with duration fields
				c.log.WithFields(durationStatus.GetCompletionLogFields()).
					WithField("event", "rollout_completed").
					WithField("completion_reason", completionReason).
					Info("Rollout completed")
			}
		}
		if isCompleted && !durationStatus.IsCompleted() {
			// Rollout is now completed
			completionStatus := durationStatus.GetCompletionStatus()
			if completionStatus == "" {
				completionStatus = v1alpha1.CompletionStatusPromoted
			}
			durationStatus.CompleteRollout(now, completionStatus)
			c.pendingDurationMetric = durationStatus.DeepCopy()
			c.log.WithFields(durationStatus.GetCompletionLogFields()).
				WithField("event", "rollout_completed").
				WithField("reason", "rollout reached desired replicas").
				Info("Rollout completed")
			// We can return immediately because we know that we are not starting a new rollout
			// if we just reached desired replicas.
			return durationStatus
		} else if isAborted && !durationStatus.IsCompleted() {
			// Rollout was just aborted. The IsCompleted check avoids recording the
			// completion twice when the rollout was already completed as superseded
			// in this same reconciliation.
			completionStatus := durationStatus.GetCompletionStatus()
			if completionStatus == "" {
				completionStatus = v1alpha1.CompletionStatusAborted
			}
			durationStatus.CompleteRollout(now, completionStatus)
			c.pendingDurationMetric = durationStatus.DeepCopy()
			c.log.WithFields(durationStatus.GetCompletionLogFields()).
				WithField("event", "rollout_completed").
				WithField("completion_reason", c.pauseContext.abortMessage).
				Warn("Rollout completed")
		}
	}

	if durationStatus == nil || (durationStatus.IsCompleted() && !isCompleted) {
		// First rollout or Starting new rollout from a completed state
		durationPaused = false

		// If the rollout is already at its stable target nothing is actually rolling out
		// This can happen when changing between strategies (e.g. from blue-green to canary)
		alreadyAtStableTarget := isPromoted && hasReachedDesiredReplicas
		if podSpecChanged && !alreadyAtStableTarget {
			durationStatus = &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &now,
			}
			c.log.WithField("event", "rollout_started").
				WithField("reason", "new revision detected").
				Info("Rollout started")
		} else if isRetry {
			// Rollout retried after being aborted, start a new rollout
			durationStatus = &v1alpha1.RolloutDurationStatus{
				RolloutStartedAt: &now,
			}
			c.log.WithField("event", "rollout_started").
				WithField("reason", "retry after abort").
				Info("Rollout retried")
		}
	}

	if durationStatus == nil {
		// This might happen if the CRD is not up to date and duration cannot be persisted
		c.log.Debug("Duration is nil, skipping duration tracking")
		return nil
	}

	if durationStatus.IsCompleted() {
		// Usual no-op during a completed rollout reconciliation
		return durationStatus
	}

	// To correctly know if the current rollout is paused or not, and for which reason
	// we assume that c.pauseContext.CalculatePauseConditions() has been called before this function
	// and the pause conditions are already calculated for the current rollout spec

	// Check if the rollout was manually pause or for a specific reason
	// requiring a manual resume action
	isManualPause := c.rollout.Spec.Paused
	for _, pauseCondition := range newStatus.PauseConditions {
		if requiresManualAction(pauseCondition.Reason, c.rollout) {
			isManualPause = true
			break
		}
	}

	if durationPaused && !isManualPause {
		// end manual pause tracking
		if durationStatus.ManualPauseStartedAt != nil {
			pauseDuration := now.Sub(durationStatus.ManualPauseStartedAt.Time)
			accumulated := int64(0)
			if durationStatus.TotalManualPauseDurationSeconds != nil {
				accumulated = *durationStatus.TotalManualPauseDurationSeconds
			}
			accumulated += int64(pauseDuration.Seconds())
			durationStatus.TotalManualPauseDurationSeconds = &accumulated
			durationStatus.ManualPauseStartedAt = nil
			c.log.WithField("pause_duration_seconds", pauseDuration.Seconds()).
				WithField("event", "rollout_resumed").
				Infof("Rollout resumed")
		}
	} else if !durationPaused && isManualPause {
		// start manual pause tracking
		if durationStatus.ManualPauseStartedAt == nil {
			durationStatus.ManualPauseStartedAt = &now
			c.log.WithField("event", "rollout_paused").
				Info("Rollout paused")
		}
	}

	return durationStatus
}

// emitPendingRolloutDuration emits the rollout duration metric stashed by
// calculateStatusDuration. It must only be called once the status recording the
// completion transition has been persisted (or when the computed status did not
// differ from the persisted one). Emitting before persisting would double-count
// the completion if the status patch fails and the same transition is
// re-detected on the next reconcile.
func (c *rolloutContext) emitPendingRolloutDuration() {
	if c.pendingDurationMetric == nil {
		return
	}
	c.metricsServer.EmitRolloutDuration(c.pendingDurationMetric)
	c.pendingDurationMetric = nil
}

// reconcileRevisionHistoryLimit is responsible for cleaning up a rollout ie. retains all but the latest N old replica sets
// where N=r.Spec.RevisionHistoryLimit. Old replica sets are older versions of the podtemplate of a rollout kept
// around by default 1) for historical reasons.
func (c *rolloutContext) reconcileRevisionHistoryLimit(oldRSs []*appsv1.ReplicaSet) error {
	ctx := context.TODO()
	revHistoryLimit := defaults.GetRevisionHistoryLimitOrDefault(c.rollout)

	// Avoid deleting replica set with deletion timestamp set
	aliveFilter := func(rs *appsv1.ReplicaSet) bool {
		return rs != nil && rs.ObjectMeta.DeletionTimestamp == nil
	}
	cleanableRSes := controller.FilterReplicaSets(oldRSs, aliveFilter)

	diff := int32(len(cleanableRSes)) - revHistoryLimit
	if diff <= 0 {
		return nil
	}
	c.log.Infof("Cleaning up %d old replicasets from revision history limit %d", len(cleanableRSes), revHistoryLimit)

	sort.Sort(controller.ReplicaSetsByCreationTimestamp(cleanableRSes))
	podHashToArList := analysisutil.SortAnalysisRunByPodHash(c.otherArs)
	podHashToExList := experimentutil.SortExperimentsByPodHash(c.otherExs)
	c.log.Info("Looking to cleanup old replica sets")
	for i := int32(0); i < diff; i++ {
		rs := cleanableRSes[i]
		// Avoid delete replica set with non-zero replica counts
		if rs.Status.Replicas != 0 || *(rs.Spec.Replicas) != 0 || rs.Generation > rs.Status.ObservedGeneration || rs.DeletionTimestamp != nil {
			continue
		}
		c.log.Infof("Trying to cleanup replica set %q", rs.Name)
		if err := c.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Delete(ctx, rs.Name, metav1.DeleteOptions{}); err != nil && !errors.IsNotFound(err) {
			// Return error instead of aggregating and continuing DELETEs on the theory
			// that we may be overloading the api server.
			return err
		}
		if podHash, ok := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]; ok {
			if ars, ok := podHashToArList[podHash]; ok {
				c.log.Infof("Cleaning up associated analysis runs with ReplicaSet '%s'", rs.Name)
				err := c.deleteAnalysisRuns(ars)
				if err != nil {
					return err
				}
			}
			if exs, ok := podHashToExList[podHash]; ok {
				c.log.Infof("Cleaning up associated experiments with ReplicaSet '%s'", rs.Name)
				err := c.deleteExperiments(exs)
				if err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// checkPausedConditions checks if the given rollout is paused or not and adds an appropriate condition.
// These conditions are needed so that we won't accidentally report lack of progress for resumed rollouts
// that were paused for longer than progressDeadlineSeconds.
func (c *rolloutContext) checkPausedConditions() error {

	if strconv.Itoa(int(c.rollout.Generation)) != c.rollout.Status.ObservedGeneration {
		// If the generation has changed, we need to reconcile the full rollout status
		// so the status is consistent with the conditions.
		// Do not remove this gate: duration tracking relies on spec-change
		// transitions being evaluated only in the full reconcile. See the NOTE in
		// calculateStatusDuration.
		c.log.Infof("Rollout generation has changed, skipping checkPausedConditions")
		return nil
	}

	// TODO: The code below should be refactored so the current reconciliation does not update the conditions
	// before reconciling the status, but during the same update.
	// For instance, the reconciliation should use c.rollout.Status.Abort or c.spec.paused rather than the
	// conditions to determine what to do during the reconciliation, then update the conditions.

	// Progressing condition
	progCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutProgressing)
	progCondPaused := progCond != nil && progCond.Reason == conditions.RolloutPausedReason

	isPaused := len(c.rollout.Status.PauseConditions) > 0 || c.rollout.Spec.Paused
	abortCondExists := progCond != nil && progCond.Reason == conditions.RolloutAbortedReason

	var updatedConditions []*v1alpha1.RolloutCondition

	if (isPaused != progCondPaused) && !abortCondExists && !conditions.RolloutCompleted(&c.rollout.Status) {
		if isPaused {
			updatedConditions = append(updatedConditions, conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionUnknown, conditions.RolloutPausedReason, conditions.RolloutPausedMessage))
		} else {
			updatedConditions = append(updatedConditions, conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionUnknown, conditions.RolloutResumedReason, conditions.RolloutResumedMessage))
		}
	}

	if !c.rollout.Status.Abort && abortCondExists {
		updatedConditions = append(updatedConditions, conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionUnknown, conditions.RolloutRetryReason, conditions.RolloutRetryMessage))
	}

	pauseCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutPaused)
	pausedCondTrue := pauseCond != nil && pauseCond.Status == corev1.ConditionTrue

	if (isPaused != pausedCondTrue) && !abortCondExists {
		condStatus := corev1.ConditionFalse
		if isPaused {
			condStatus = corev1.ConditionTrue
		}
		updatedConditions = append(updatedConditions, conditions.NewRolloutCondition(v1alpha1.RolloutPaused, condStatus, conditions.RolloutPausedReason, conditions.RolloutPausedMessage))
	}

	if len(updatedConditions) == 0 {
		return nil
	}

	newStatus := c.rollout.Status.DeepCopy()
	err := c.patchCondition(c.rollout, newStatus, updatedConditions...)
	return err
}

func (c *rolloutContext) patchCondition(r *v1alpha1.Rollout, newStatus *v1alpha1.RolloutStatus, conditionList ...*v1alpha1.RolloutCondition) error {
	ctx := context.TODO()
	for _, condition := range conditionList {
		conditions.SetRolloutCondition(newStatus, *condition)
	}

	// While this function is called "PatchConditions", it also calculate the phase and
	// all other status fields that need to be consistent with the conditions.
	// This should most likely be replaced by persistRolloutStatus to avoid discrepancies.
	newStatus.ObservedGeneration = strconv.Itoa(int(c.rollout.Generation))
	newStatus.Phase, newStatus.Message = rolloututil.CalculateRolloutPhase(r.Spec, *newStatus)
	newStatus.Duration = c.calculateStatusDuration(newStatus)

	logCtx := logutil.WithVersionFields(c.log, r)
	patch, modified, err := diff.CreateTwoWayMergePatch(
		&v1alpha1.Rollout{
			Status: r.Status,
		},
		&v1alpha1.Rollout{
			Status: *newStatus,
		}, v1alpha1.Rollout{})
	if err != nil {
		logCtx.Errorf("Error constructing app status patch: %v", err)
		return err
	}
	if !modified {
		logCtx.Info("No status changes. Skipping patch conditions")
		c.emitPendingRolloutDuration()
		return nil
	}
	newRollout, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(r.Namespace).Patch(ctx, r.Name, patchtypes.MergePatchType, patch, metav1.PatchOptions{}, "status")
	if err != nil {
		logCtx.Warnf("Error patching rollout: %v", err)
		return err
	}
	logCtx.Infof("Patched conditions: %s", string(patch))
	c.newRollout = newRollout
	c.emitPendingRolloutDuration()
	return nil
}

// isIndefiniteStep returns whether or not the rollout is at an Experiment or Analysis or Pause step which should
// not affect the progressDeadlineSeconds
func isIndefiniteStep(r *v1alpha1.Rollout) bool {
	currentStep, _ := replicasetutil.GetCurrentCanaryStep(r)
	if currentStep != nil && (currentStep.Experiment != nil || currentStep.Analysis != nil || currentStep.Pause != nil) {
		return true
	}
	// also check the pause condition to cover blueGreen
	pauseCond := conditions.GetRolloutCondition(r.Status, v1alpha1.RolloutPaused)
	pausedCondTrue := pauseCond != nil && pauseCond.Status == corev1.ConditionTrue
	return pausedCondTrue
}

// isWaitingForReplicaSetScaleDown returns whether or not the rollout still has other replica sets with a scale down deadline annotation
func isWaitingForReplicaSetScaleDown(r *v1alpha1.Rollout, newRS, stableRS *appsv1.ReplicaSet, allRSs []*appsv1.ReplicaSet) bool {
	otherRSs := replicasetutil.GetOtherRSs(r, newRS, stableRS, allRSs)

	for _, rs := range otherRSs {
		if replicasetutil.HasScaleDownDeadline(rs) {
			return true
		}
	}

	return false
}

// evaluateProgressDeadlineAbort aborts the rollout (via the pause context) when an in-flight
// update has exceeded its progress deadline and spec.progressDeadlineAbort is set.
func (c *rolloutContext) evaluateProgressDeadlineAbort(newStatus *v1alpha1.RolloutStatus) {
	if !c.rollout.Spec.ProgressDeadlineAbort {
		return
	}
	if c.pauseContext == nil || c.pauseContext.IsAborted() {
		return
	}
	// Progress-deadline abort only applies to an in-flight update. Once the rollout is fully
	// promoted, the update already succeeded; a later availability drop should not abort
	// a rollout that already completed.
	if conditions.RolloutCompleted(newStatus) {
		return
	}
	// Don't abort an update that is still making progress during this reconciliation
	if conditions.RolloutProgressing(c.rollout, newStatus) {
		return
	}
	// Some steps do not count against the lack of progress
	if isIndefiniteStep(c.rollout) || isWaitingForReplicaSetScaleDown(c.rollout, c.newRS, c.stableRS, c.allRSs) {
		return
	}
	// Check if the existing Progressing condition has timed out
	if !conditions.RolloutTimedOut(c.rollout, &c.rollout.Status) {
		return
	}

	msg := fmt.Sprintf(conditions.RolloutTimeOutMessage, c.rollout.Name)
	if c.newRS != nil {
		msg = fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, c.newRS.Name)
	}
	c.pauseContext.AddAbort(msg)
	c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.RolloutAbortedReason}, msg)
}

func (c *rolloutContext) calculateRolloutConditions(newStatus *v1alpha1.RolloutStatus) {
	isPaused := len(newStatus.PauseConditions) > 0 || c.rollout.Spec.Paused
	isAborted := c.pauseContext.IsAborted()

	var becameUnhealthy bool // remember if we transitioned from healthy to unhealthy
	currentHealthyCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutHealthy)
	if !isPaused && conditions.RolloutHealthy(c.rollout, newStatus) {
		updateHealthyCond := conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionTrue, conditions.RolloutHealthyReason, conditions.RolloutHealthyMessage)
		conditions.SetRolloutCondition(newStatus, *updateHealthyCond)
		// If we ever wanted to emit a healthy event here it would be noisy and somewhat unpredictable for tests and so should probably be skipped
		// when checking in e2e and unit tests.
		//c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.RolloutHealthyReason}, conditions.RolloutHealthyMessage)
	} else {
		if currentHealthyCond != nil {
			updateHealthyCond := conditions.NewRolloutCondition(v1alpha1.RolloutHealthy, corev1.ConditionFalse, conditions.RolloutHealthyReason, conditions.RolloutNotHealthyMessage)
			becameUnhealthy = conditions.SetRolloutCondition(newStatus, *updateHealthyCond)
			//c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.RolloutHealthyReason}, conditions.RolloutNotHealthyMessage)
		}
	}

	if isAborted {
		revision, _ := replicasetutil.Revision(c.rollout)
		message := fmt.Sprintf(conditions.RolloutAbortedMessage, revision)
		if c.pauseContext.abortMessage != "" {
			message = fmt.Sprintf("%s: %s", message, c.pauseContext.abortMessage)
		}
		condition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.RolloutAbortedReason, message)
		if conditions.SetRolloutCondition(newStatus, *condition) {
			c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.RolloutAbortedReason}, message)
		}
	}

	// If there is only one replica set that is active then that means we are not running
	// a new rollout and this is a resync where we don't need to estimate any progress.
	// In such a case, we should simply not estimate any progress for this rollout.
	currentCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutProgressing)

	isHealthyRollout := newStatus.Replicas == newStatus.AvailableReplicas && currentCond != nil && currentCond.Reason == conditions.NewRSAvailableReason && currentCond.Type != v1alpha1.RolloutProgressing
	// Check for progress. Only do this if the latest rollout hasn't completed yet and it is not aborted
	if !isHealthyRollout && !isAborted {
		switch {
		case conditions.RolloutHealthy(c.rollout, newStatus):
			// Update the rollout conditions with a message for the new replica set that
			// was successfully deployed. If the condition already exists, we ignore this update.
			rsName := ""
			if c.newRS != nil {
				rsName = c.newRS.Name
			}
			msg := fmt.Sprintf(conditions.ReplicaSetCompletedMessage, rsName)
			progressingCondition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, conditions.NewRSAvailableReason, msg)
			conditions.SetRolloutCondition(newStatus, *progressingCondition)
		case conditions.RolloutProgressing(c.rollout, newStatus) || becameUnhealthy:
			// If there is any progress made, continue by not checking if the rollout failed. This
			// behavior emulates the rolling updater progressDeadline check.
			msg := fmt.Sprintf(conditions.RolloutProgressingMessage, c.rollout.Name)
			if c.newRS != nil {
				msg = fmt.Sprintf(conditions.ReplicaSetProgressingMessage, c.newRS.Name)
			}

			var reason string
			if newStatus.StableRS == newStatus.CurrentPodHash && becameUnhealthy {
				// When a fully promoted rollout becomes Incomplete, e.g., due to the ReplicaSet status changes like
				// pod restarts, evicted -> recreated, we'll need to reset the rollout's condition to `PROGRESSING` to
				// avoid any timeouts.
				reason = conditions.ReplicaSetNotAvailableReason
				msg = conditions.NotAvailableMessage
			} else {
				reason = conditions.ReplicaSetUpdatedReason
			}
			condition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, reason, msg)

			// Update the current Progressing condition or add a new one if it doesn't exist.
			// If a Progressing condition with status=true already exists, we should update
			// everything but lastTransitionTime. SetRolloutCondition already does that but
			// it also is not updating conditions when the reason of the new condition is the
			// same as the old. The Progressing condition is a special case because we want to
			// update with the same reason and change just lastUpdateTime if we notice any
			// progress. That's why we handle it here.
			if currentCond != nil {
				if currentCond.Status == corev1.ConditionTrue {
					condition.LastTransitionTime = currentCond.LastTransitionTime
				}
				conditions.RemoveRolloutCondition(newStatus, v1alpha1.RolloutProgressing)
			}
			conditions.SetRolloutCondition(newStatus, *condition)
		case !isIndefiniteStep(c.rollout) && !isWaitingForReplicaSetScaleDown(c.rollout, c.newRS, c.stableRS, c.allRSs) && conditions.RolloutTimedOut(c.rollout, newStatus):

			// Update the rollout with a timeout condition. If the condition already exists,
			// we ignore this update.
			msg := fmt.Sprintf(conditions.RolloutTimeOutMessage, c.rollout.Name)
			if c.newRS != nil {
				msg = fmt.Sprintf(conditions.ReplicaSetTimeOutMessage, c.newRS.Name)
			}

			condition := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, msg)
			conditions.SetRolloutCondition(newStatus, *condition)
		}
	}

	activeRS, _ := replicasetutil.GetReplicaSetByTemplateHash(c.allRSs, newStatus.BlueGreen.ActiveSelector)
	if c.rollout.Spec.Strategy.BlueGreen != nil && activeRS != nil && annotations.IsSaturated(c.rollout, activeRS) {
		availability := conditions.NewRolloutCondition(v1alpha1.RolloutAvailable, corev1.ConditionTrue, conditions.AvailableReason, conditions.AvailableMessage)
		conditions.SetRolloutCondition(newStatus, *availability)
	} else if c.rollout.Spec.Strategy.Canary != nil && replicasetutil.GetAvailableReplicaCountForReplicaSets(c.allRSs) >= defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas) {
		availability := conditions.NewRolloutCondition(v1alpha1.RolloutAvailable, corev1.ConditionTrue, conditions.AvailableReason, conditions.AvailableMessage)
		conditions.SetRolloutCondition(newStatus, *availability)
	} else {
		noAvailability := conditions.NewRolloutCondition(v1alpha1.RolloutAvailable, corev1.ConditionFalse, conditions.AvailableReason, conditions.NotAvailableMessage)
		conditions.SetRolloutCondition(newStatus, *noAvailability)
	}

	// Move failure conditions of all replica sets in rollout conditions. For now,
	// only one failure condition is returned from getReplicaFailures.
	if replicaFailureCond := c.getReplicaFailures(c.allRSs, c.newRS); len(replicaFailureCond) > 0 {
		// There will be only one ReplicaFailure condition on the replica set.
		conditions.SetRolloutCondition(newStatus, replicaFailureCond[0])
	} else {
		conditions.RemoveRolloutCondition(newStatus, v1alpha1.RolloutReplicaFailure)
	}

	if conditions.RolloutCompleted(newStatus) {
		// The event gets triggered in function promoteStable
		updateCompletedCond := conditions.NewRolloutCondition(v1alpha1.RolloutCompleted, corev1.ConditionTrue,
			conditions.RolloutCompletedReason, conditions.RolloutCompletedReason)
		conditions.SetRolloutCondition(newStatus, *updateCompletedCond)
	} else {
		updateCompletedCond := conditions.NewRolloutCondition(v1alpha1.RolloutCompleted, corev1.ConditionFalse,
			conditions.RolloutCompletedReason, conditions.RolloutCompletedReason)
		if conditions.SetRolloutCondition(newStatus, *updateCompletedCond) {
			revision, _ := replicasetutil.Revision(c.rollout)
			c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.RolloutNotCompletedReason},
				conditions.RolloutNotCompletedMessage, revision, newStatus.CurrentPodHash)
		}
	}
}

// persistRolloutStatus persists updates to rollout status. If no changes were made, it is a no-op
func (c *rolloutContext) persistRolloutStatus(newStatus *v1alpha1.RolloutStatus) error {
	ctx := context.TODO()
	logCtx := logutil.WithVersionFields(c.log, c.rollout)

	// First resolve the observed generation since we are "done" updating the status
	newStatus.ObservedGeneration = strconv.Itoa(int(c.rollout.Generation))
	if c.rollout.Spec.TemplateResolvedFromRef {
		workloadRefObservation, _ := annotations.GetWorkloadGenerationAnnotation(c.rollout)
		currentWorkloadObservedGeneration, _ := strconv.ParseInt(newStatus.WorkloadObservedGeneration, 10, 32)
		if workloadRefObservation != int32(currentWorkloadObservedGeneration) {
			newStatus.WorkloadObservedGeneration = strconv.Itoa(int(workloadRefObservation))
		}
	} else {
		newStatus.WorkloadObservedGeneration = ""
	}

	// Evaluate the progress-deadline abort first so that any resulting abort is reflected in
	// the abort/pause fields below and persisted in this same reconcile.
	c.evaluateProgressDeadlineAbort(newStatus)

	// Then calculate the abort/pause fields based on the pause context
	c.pauseContext.CalculatePauseStatus(newStatus)

	// After that, calculate the rollout conditions, which requires the abort/pause fields to be evaluated
	c.calculateRolloutConditions(newStatus)

	// Calculate the phase. This requires the conditions to be calculated first
	newStatus.Phase, newStatus.Message = rolloututil.CalculateRolloutPhase(c.rollout.Spec, *newStatus)

	// Calculate duration status - handles all duration tracking state transitions.
	// Completion metrics are stashed here and emitted only after the patch succeeds.
	newStatus.Duration = c.calculateStatusDuration(newStatus)

	prevStatus := c.rollout.Status
	patch, modified, err := diff.CreateTwoWayMergePatch(
		&v1alpha1.Rollout{
			Status: prevStatus,
		},
		&v1alpha1.Rollout{
			Status: *newStatus,
		}, v1alpha1.Rollout{})
	if err != nil {
		logCtx.Errorf("Error constructing app status patch: %v", err)
		return err
	}
	if !modified {
		logCtx.Info("No status changes. Skipping patch")
		c.emitPendingRolloutDuration()
		c.requeueStuckRollout(*newStatus)
		return nil
	}

	newRollout, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(c.rollout.Namespace).Patch(ctx, c.rollout.Name, patchtypes.MergePatchType, patch, metav1.PatchOptions{}, "status")
	if err != nil {
		logCtx.Warningf("Error updating rollout: %v", err)
		return err
	}

	c.sendStateChangeEvents(&prevStatus, newStatus)
	// Emit spec warnings only on the reconcile that persists a new observedGeneration, so they are emitted once per spec change
	if prevStatus.ObservedGeneration != newStatus.ObservedGeneration {
		for _, w := range validation.GetRolloutWarnings(c.rollout) {
			c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.DuplicateEphemeralMetadataReason}, "%s", w)
		}
	}
	logCtx.Infof("Patched: %s", patch)
	c.newRollout = newRollout
	c.emitPendingRolloutDuration()
	return nil
}

// sendStateChangeEvents emit rollout events on significant state changes
func (c *rolloutContext) sendStateChangeEvents(prevStatus, newStatus *v1alpha1.RolloutStatus) {
	prevPaused := len(prevStatus.PauseConditions) > 0
	currPaused := len(newStatus.PauseConditions) > 0
	currAborted := newStatus.AbortedAt != nil
	if prevPaused != currPaused {
		if currPaused {
			c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.RolloutPausedReason}, conditions.RolloutPausedMessage+fmt.Sprintf(" (%s)", newStatus.PauseConditions[0].Reason))
		} else if !currAborted {
			// we check currAborted, because an abort will also clear status.pauseConditions
			// which should not be mistaken as a RolloutResumed
			c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.RolloutResumedReason}, conditions.RolloutResumedMessage)
		}
	}
}

// used for unit testing
var nowFn = func() time.Time { return time.Now() }

// requeueStuckRollout checks whether the provided rollout needs to be synced for a progress
// check. It returns the time after the rollout will be requeued for the progress check, 0 if it
// will be requeued now, or -1 if it does not need to be requeued.
func (c *rolloutContext) requeueStuckRollout(newStatus v1alpha1.RolloutStatus) time.Duration {
	currentCond := conditions.GetRolloutCondition(c.rollout.Status, v1alpha1.RolloutProgressing)
	// Can't estimate progress if there is no deadline in the spec or progressing condition in the current status.
	if currentCond == nil {
		return time.Duration(-1)
	}
	// No need to estimate progress if the rollout is complete or already timed out.
	isPaused := len(c.rollout.Status.PauseConditions) > 0 || c.rollout.Spec.Paused
	if conditions.RolloutHealthy(c.rollout, &newStatus) || currentCond.Reason == conditions.TimedOutReason || isPaused || c.rollout.Status.Abort || isIndefiniteStep(c.rollout) {
		return time.Duration(-1)
	}
	// If there is no sign of progress at this point then there is a high chance that the
	// rollout is stuck. We should resync this rollout at some point in the future[1]
	// and check whether it has timed out. We definitely need this, otherwise we depend on the
	// controller resync interval. See https://github.com/kubernetes/kubernetes/issues/34458.
	//
	// [1] ProgressingCondition.LastUpdatedTime + progressDeadlineSeconds - time.Now()
	//
	// For example, if a Rollout updated its Progressing condition 3 minutes ago and has a
	// deadline of 10 minutes, it would need to be resynced for a progress check after 7 minutes.
	//
	// lastUpdated: 			00:00:00
	// now: 					00:03:00
	// progressDeadlineSeconds: 600 (10 minutes)
	//
	// lastUpdated + progressDeadlineSeconds - now => 00:00:00 + 00:10:00 - 00:03:00 => 07:00
	progressDeadlineSeconds := defaults.GetProgressDeadlineSecondsOrDefault(c.rollout)
	after := currentCond.LastUpdateTime.Time.Add(time.Duration(progressDeadlineSeconds) * time.Second).Sub(nowFn())
	// If the remaining time is less than a second, then requeue the deployment immediately.
	// Make it ratelimited so we stay on the safe side, eventually the Deployment should
	// transition either to a Complete or to a TimedOut condition.
	if after < time.Second {
		logCtx := logutil.WithRollout(c.rollout)
		logCtx.Info("rollout enqueue due to stuck event")
		c.enqueueRollout(c.rollout)
		return time.Duration(0)
	}
	logCtx := logutil.WithRollout(c.rollout)
	logCtx.Infof("Queueing up rollout for a progress after %ds", int(after.Seconds()))
	// Add a second to avoid milliseconds skew in AddAfter.
	// See https://github.com/kubernetes/kubernetes/issues/39785#issuecomment-279959133 for more info.
	c.enqueueRolloutAfter(c.rollout, after+time.Second)
	return after
}

// getReplicaFailures will convert replica failure conditions from replica sets
// to rollout conditions.
func (c *rolloutContext) getReplicaFailures(allRSs []*appsv1.ReplicaSet, newRS *appsv1.ReplicaSet) []v1alpha1.RolloutCondition {
	var errorConditions []v1alpha1.RolloutCondition
	if newRS != nil {
		for _, c := range newRS.Status.Conditions {
			if c.Type != appsv1.ReplicaSetReplicaFailure {
				continue
			}
			errorConditions = append(errorConditions, conditions.ReplicaSetToRolloutCondition(c))
		}
	}

	// Return failures for the new replica set over failures from old replica sets.
	if len(errorConditions) > 0 {
		return errorConditions
	}

	for i := range allRSs {
		rs := allRSs[i]
		if rs == nil {
			continue
		}

		for _, c := range rs.Status.Conditions {
			if c.Type != appsv1.ReplicaSetReplicaFailure {
				continue
			}
			errorConditions = append(errorConditions, conditions.ReplicaSetToRolloutCondition(c))
		}
	}
	return errorConditions
}

// resetRolloutStatus will reset the rollout status as if it is in a beginning of a new update
func (c *rolloutContext) resetRolloutStatus(newStatus *v1alpha1.RolloutStatus) {
	c.pauseContext.ClearPauseConditions()
	c.pauseContext.RemoveAbort()
	c.SetRestartedAt()
	newStatus.PromoteFull = false
	newStatus.BlueGreen.PrePromotionAnalysisRunStatus = nil
	newStatus.BlueGreen.PostPromotionAnalysisRunStatus = nil
	newStatus.BlueGreen.ScaleUpPreviewCheckPoint = false
	newStatus.Canary.CurrentStepAnalysisRunStatus = nil
	newStatus.Canary.CurrentBackgroundAnalysisRunStatus = nil
	newStatus.Canary.StepPluginStatuses = nil
	newStatus.CurrentStepIndex = replicasetutil.ResetCurrentStepIndex(c.rollout)
}

// isRollback reports whether the desired pod template is consistent with a
// rollback: it matches either the stable ReplicaSet or a ReplicaSet older than
// stable. This is a state check, not an event check — it also returns true on
// every reconcile of an already-promoted rollout (newRS == stableRS), because
// that end state is indistinguishable from a completed rollback. Only rely on
// the result while an update is in flight (e.g. a spec change was just
// detected); on an idle rollout a true result is meaningless.
func (c *rolloutContext) isRollback() bool {
	if c.newRS == nil || c.stableRS == nil {
		return false
	}
	newRSHash := replicasetutil.GetPodTemplateHash(c.newRS)

	// rollbackToStable is also true when the rollout is already promoted
	// since newRS is the stable RS. After it is completed, we cannot know if the rollout reached
	// the stable state via a rollback or via a normal promotion.
	rollbackToStable := c.rollout.Status.StableRS == newRSHash

	rollbackToPreviousRevision := c.newRS.CreationTimestamp.Before(&c.stableRS.CreationTimestamp)
	return rollbackToStable || rollbackToPreviousRevision
}

// isFastRollback returns true if we are fast-rolling back to a previous
// revision, in which case steps may be skipped to accelerate the rollback.
// It inherits isRollback's caveat: a fully promoted rollout always returns
// true, which is relied upon (e.g. to skip the blue-green pause after
// promotion) — see isBlueGreenFastTracked.
func (c *rolloutContext) isFastRollback() bool {
	if !c.isRollback() {
		return false
	}
	newRSHash := replicasetutil.GetPodTemplateHash(c.newRS)
	isWithinScaleDownDelay := c.newRSWithinDelay && c.rollout.Spec.Strategy.BlueGreen != nil
	isWithinWindow := c.isRollbackWithinWindow()
	rollbackToStable := c.rollout.Status.StableRS == newRSHash
	return isWithinWindow || isWithinScaleDownDelay || rollbackToStable

}

func (c *rolloutContext) isRollbackWithinWindow() bool {
	if c.newRS == nil || c.stableRS == nil {
		return false
	}
	if !c.newRS.CreationTimestamp.Before(&c.stableRS.CreationTimestamp) {
		return false
	}
	if c.rollout.Spec.RollbackWindow != nil {
		if c.rollout.Spec.RollbackWindow.Revisions > 0 {
			var windowSize int32
			for _, rs := range c.allRSs {
				if rs.Annotations != nil && rs.Annotations[v1alpha1.ExperimentNameAnnotationKey] != "" {
					continue
				}

				// is newRS < rs < stableRS ? then it's part of the window
				if rs.CreationTimestamp.Before(&c.stableRS.CreationTimestamp) &&
					c.newRS.CreationTimestamp.Before(&rs.CreationTimestamp) {
					windowSize = windowSize + 1
				}
			}
			if windowSize < c.rollout.Spec.RollbackWindow.Revisions {
				c.log.Infof("Rollback within the window: %d (%v)", windowSize, c.rollout.Spec.RollbackWindow.Revisions)
				return true
			}
			c.log.Infof("Rollback outside the window: %d (%v)", windowSize, c.rollout.Spec.RollbackWindow.Revisions)
		}
	}
	return false
}

// shouldFullPromote returns a reason string explaining why a rollout should fully promote, marking
// the desired ReplicaSet as stable. Returns empty string if the rollout is in middle of update
func (c *rolloutContext) shouldFullPromote(newStatus v1alpha1.RolloutStatus) string {
	// NOTE: the order of these checks are significant
	if c.stableRS == nil {
		return "Initial deploy"
	} else if c.rollout.Spec.Strategy.Canary != nil {
		if c.pauseContext.IsAborted() {
			return ""
		}
		// Block promotion only when canary has fewer available than desired (e.g. still scaling up).
		// When canary has >= desired (e.g. HPA scaled rollout down so desired=1 but canary still has 2),
		// allow promotion so rollout can complete and then scale down to desired.
		if c.newRS == nil ||
			(c.newRS.Status.AvailableReplicas < defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas) &&
				!replicasetutil.ReplicaProgressThresholdMet(c.rollout.Spec.Strategy.Canary.ReplicaProgressThreshold, c.newRS, defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas))) {
			return ""
		}
		if c.rollout.Status.PromoteFull {
			return "Full promotion requested"
		}
		if c.isFastRollback() {
			if c.isRollbackWithinWindow() {
				return "Rollback within window"
			}
			return "Fast rollback"
		}
		_, currentStepIndex := replicasetutil.GetCurrentCanaryStep(c.rollout)
		stepCount := len(c.rollout.Spec.Strategy.Canary.Steps)
		completedAllSteps := stepCount == 0 || (currentStepIndex != nil && *currentStepIndex == int32(stepCount))
		if completedAllSteps {
			return fmt.Sprintf("Completed all %d canary steps", stepCount)
		}
	} else if c.rollout.Spec.Strategy.BlueGreen != nil {
		if newStatus.BlueGreen.ActiveSelector == "" {
			// corner case - initial deployments won't update the active selector until stable is set.
			// We must allow current to be marked stable, so that active can be marked to current, and
			// subsequently stable marked to current too. (chicken and egg problem)
			return "Initial deploy"
		}
		if newStatus.BlueGreen.ActiveSelector != newStatus.CurrentPodHash {
			// active selector still pointing to previous RS, don't update stable yet
			return ""
		}
		if !c.areTargetsVerified() {
			// active selector is pointing to desired RS, but we have not verify the target group yet
			return ""
		}
		if c.rollout.Status.PromoteFull {
			return "Full promotion requested"
		}
		if c.isFastRollback() {
			if c.isRollbackWithinWindow() {
				return "Rollback within window"
			}
			return "Fast rollback"
		}
		if c.pauseContext.IsAborted() {
			return ""
		}
		if c.rollout.Spec.Strategy.BlueGreen.PostPromotionAnalysis != nil {
			currentPostPromotionAnalysisRun := c.currentArs.BlueGreenPostPromotion
			if currentPostPromotionAnalysisRun == nil || currentPostPromotionAnalysisRun.Status.Phase != v1alpha1.AnalysisPhaseSuccessful {
				// we have yet to start post-promotion analysis or post-promotion was not successful
				return ""
			}
		}
		return "Completed blue-green update"
	}
	return ""
}

// promoteStable will take appropriate action once we have promoted the current ReplicaSet as stable
// e.g. reset status conditions, emit Kubernetes events, start scaleDownDelay, etc...
func (c *rolloutContext) promoteStable(newStatus *v1alpha1.RolloutStatus, reason string) error {
	c.pauseContext.ClearPauseConditions()
	c.pauseContext.RemoveAbort()
	newStatus.PromoteFull = false
	newStatus.BlueGreen.ScaleUpPreviewCheckPoint = false
	if c.rollout.Spec.Strategy.Canary != nil {
		stepCount := int32(len(c.rollout.Spec.Strategy.Canary.Steps))
		if stepCount > 0 {
			newStatus.CurrentStepIndex = &stepCount
		} else {
			newStatus.CurrentStepIndex = nil
		}
	}
	previousStableHash := newStatus.StableRS
	revision, _ := replicasetutil.Revision(c.rollout)
	if previousStableHash != newStatus.CurrentPodHash {
		// only emit this event when we switched stable
		if trafficrouting.IsPingPongEnabled(c.rollout) {
			if trafficrouting.IsStablePing(c.rollout) {
				newStatus.Canary.StablePingPong = v1alpha1.PPPong
			} else {
				newStatus.Canary.StablePingPong = v1alpha1.PPPing
			}
		}

		// Set CompletionStatus for duration tracking (metrics will be emitted when stable)
		if newStatus.Duration != nil && newStatus.Duration.CompletionStatus == nil {
			completionStatus := v1alpha1.CompletionStatusPromoted
			if c.rollout.Status.PromoteFull {
				completionStatus = v1alpha1.CompletionStatusFastPromoted
			}
			newStatus.Duration.CompletionStatus = &completionStatus
			// FinishedAt remains nil until rollout is stable
		}

		newStatus.StableRS = newStatus.CurrentPodHash

		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.RolloutCompletedReason},
			conditions.RolloutCompletedMessage, revision, newStatus.CurrentPodHash, reason)
	}

	if revision == 1 && c.rollout.Status.Phase == v1alpha1.RolloutPhaseHealthy && c.rollout.Spec.WorkloadRef != nil && c.rollout.Spec.WorkloadRef.ScaleDown == v1alpha1.ScaleDownOnSuccess {
		var targetScale int32 = 0
		err := c.scaleDeployment(&targetScale)
		if err != nil {
			return err
		}
	}

	return nil
}
