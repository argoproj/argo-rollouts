package rollout

import (
	"context"
	"fmt"
	"sort"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	patchtypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/kubernetes/pkg/controller"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

var controllerKind = v1alpha1.SchemeGroupVersion.WithKind("Rollout")

// podTerminationPollInterval is how often a gradual scale-down that waits for pod termination
// checks again whether the pods of the previous batch are gone.
const podTerminationPollInterval = 5 * time.Second

const (
	addScaleDownAtAnnotationsPatch    = `[{ "op": "add", "path": "/metadata/annotations/%s", "value": "%s"}]`
	removeScaleDownAtAnnotationsPatch = `[{ "op": "remove", "path": "/metadata/annotations/%s"}]`
)

// removeScaleDownDelay removes the `scale-down-deadline` annotation from the ReplicaSet (if it exists)
func (c *rolloutContext) removeScaleDownDelay(rs *appsv1.ReplicaSet) error {
	ctx := context.TODO()
	if !replicasetutil.HasScaleDownDeadline(rs) {
		return nil
	}
	patch := fmt.Sprintf(removeScaleDownAtAnnotationsPatch, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
	patchedRS, err := c.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, patchtypes.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("error removing scale-down-deadline annotation from RS '%s': %w", rs.Name, err)
	}
	c.recordReplicaSetWrite(patchedRS)
	c.log.Infof("Removed '%s' annotation from RS '%s'", v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, rs.Name)
	delete(rs.Annotations, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
	return nil
}

// addScaleDownDelay injects the `scale-down-deadline` annotation to the ReplicaSet, or if
// scaleDownDelaySeconds is zero, removes the annotation if it exists
func (c *rolloutContext) addScaleDownDelay(rs *appsv1.ReplicaSet, scaleDownDelaySeconds time.Duration) error {
	if rs == nil {
		return nil
	}
	ctx := context.TODO()
	if scaleDownDelaySeconds == 0 {
		// If scaledown deadline is zero, it means we need to remove any replicasets with the delay
		// This might happen if we switch from canary with traffic routing to basic canary
		if replicasetutil.HasScaleDownDeadline(rs) {
			return c.removeScaleDownDelay(rs)
		}
		return nil
	}
	deadline := timeutil.MetaNow().Add(scaleDownDelaySeconds).UTC().Format(time.RFC3339)
	patch := fmt.Sprintf(addScaleDownAtAnnotationsPatch, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, deadline)
	rs, err := c.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, patchtypes.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("error adding scale-down-deadline annotation to RS '%s': %w", rs.Name, err)
	}
	c.recordReplicaSetWrite(rs)
	c.log.Infof("Set '%s' annotation on '%s' to %s (%s)", v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, rs.Name, deadline, scaleDownDelaySeconds)
	return err
}

// recordReplicaSetWrite remembers the ResourceVersion the API server returned for a write to rs. Every write that
// a later write is computed from has to be recorded: the scale, the ephemeral metadata, the scale-down-deadline and
// the full Updates. See staleReplicaSet.
//
// The patches with which the ControllerRefManager adopts and releases a ReplicaSet are not recorded, and do not
// have to be. They change only the ownerReferences, which none of our patches names or is computed from. A
// reconcile that starts before the informer has delivered one of them sends it a second time at most, and the
// second one changes nothing. RSControlInterface also returns no object to take a resourceVersion from.
func (c *reconcilerBase) recordReplicaSetWrite(rs *appsv1.ReplicaSet) {
	if c.replicaSetVersionTracker == nil || rs == nil {
		return
	}
	c.replicaSetVersionTracker.Record(rs.Namespace+"/"+rs.Name, rs.ResourceVersion)
}

// forgetReplicaSet drops the record of our last write to a ReplicaSet that has been deleted. staleReplicaSet drops
// a record once the informer has caught up with the write, which never happens if the ReplicaSet is deleted first.
func (c *reconcilerBase) forgetReplicaSet(rs *appsv1.ReplicaSet) {
	if c.replicaSetVersionTracker == nil || rs == nil {
		return
	}
	c.replicaSetVersionTracker.Forget(rs.Namespace + "/" + rs.Name)
}

// staleReplicaSet returns the first of the given ReplicaSets, as read from the informer, that is older than this
// controller's last write to it, or nil if the informer has observed all of our writes.
//
// The scale, the ephemeral metadata and the scale-down-deadline annotation are written with patches that carry no
// resourceVersion, so the API server does not reject them when they are computed from an outdated ReplicaSet. This
// check takes the place of
// that rejection for the one kind of outdated read the controller can detect itself: a reconcile that starts before
// the informer has delivered the controller's own previous write. Changes made by others, such as the status
// updates of the ReplicaSet controller, are not covered and do not need to be: they do not change what the patches
// write.
//
// Only ReplicaSets that are in the informer are compared. A ReplicaSet that was written to and is not in the list is
// not treated as stale, because that cannot be told apart from a ReplicaSet that has since been deleted.
//
// The record of a write is dropped as soon as the informer is seen to have caught up with it, so the tracker holds
// only the writes that the informer has not delivered yet.
func (c *reconcilerBase) staleReplicaSet(rsList []*appsv1.ReplicaSet) *appsv1.ReplicaSet {
	if c.replicaSetVersionTracker == nil {
		return nil
	}
	for _, rs := range rsList {
		if !c.replicaSetVersionTracker.Observed(rs.Namespace+"/"+rs.Name, rs.ResourceVersion) {
			return rs
		}
	}
	return nil
}

// stringMapPatch returns the JSON merge patch that changes the labels or annotations from into to, or nil if they
// have the same entries. It names the keys whose value changes and, with a null value, the keys that only from has.
// A key it does not name keeps the value it has on the server.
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

func (c *Controller) getReplicaSetsForRollouts(r *v1alpha1.Rollout) ([]*appsv1.ReplicaSet, error) {
	ctx := context.TODO()
	// List all ReplicaSets to find those we own but that no longer match our
	// selector. They will be orphaned by ClaimReplicaSets().
	rsList, err := c.replicaSetLister.ReplicaSets(r.Namespace).List(labels.Everything())
	if err != nil {
		return nil, err
	}
	replicaSetSelector, err := metav1.LabelSelectorAsSelector(r.Spec.Selector)
	if err != nil {
		return nil, fmt.Errorf("rollout %s/%s has invalid label selector: %v", r.Namespace, r.Name, err)
	}
	// If any adoptions are attempted, we should first recheck for deletion with
	// an uncached quorum read sometime after listing ReplicaSets (see #42639).
	canAdoptFunc := controller.RecheckDeletionTimestamp(func(ctx context.Context) (metav1.Object, error) {
		fresh, err := c.argoprojclientset.ArgoprojV1alpha1().Rollouts(r.Namespace).Get(ctx, r.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		if fresh.UID != r.UID {
			return nil, fmt.Errorf("original Rollout %v/%v is gone: got uid %v, wanted %v", r.Namespace, r.Name, fresh.UID, r.UID)
		}
		return fresh, nil
	})
	cm := controller.NewReplicaSetControllerRefManager(c.replicaSetControl, r, replicaSetSelector, controllerKind, canAdoptFunc)
	rsList, err = cm.ClaimReplicaSets(ctx, rsList)
	if err != nil {
		return nil, err
	}
	// Create a copy of the object in the informer since Rollout may modify them during the reconciliation
	for i := range rsList {
		rsList[i] = rsList[i].DeepCopy()
	}
	return rsList, nil
}

// removeScaleDownDeadlines removes the scale-down-deadline annotation from the new/stable ReplicaSets,
// in the event that we moved back to an older revision that is still within its scaleDownDelay.
func (c *rolloutContext) removeScaleDownDeadlines() error {
	var toRemove []*appsv1.ReplicaSet
	if c.newRS != nil && !c.shouldDelayScaleDownOnAbort() {
		toRemove = append(toRemove, c.newRS)
	}
	if c.stableRS != nil {
		if len(toRemove) == 0 || c.stableRS.Name != c.newRS.Name {
			toRemove = append(toRemove, c.stableRS)
		}
	}
	for _, rs := range toRemove {
		err := c.removeScaleDownDelay(rs)
		if err != nil {
			return err
		}
	}
	return nil
}

// syncNewRSReplicasAnnotation updates the newRS desired-replicas annotation to spec.replicas
// without changing its scale. It is a no-op when the annotation already matches spec.replicas
// (ReplicasAnnotationsNeedUpdate returns false). The paths that intentionally hold the newRS at
// size during an abort scale-down delay must still call this: isScalingEvent() treats a stale
// desired-replicas annotation on the newRS as an in-progress scaling event and short-circuits
// every reconcile to syncReplicasOnly(), which never reconciles traffic routing or services.
// Without the annotation sync, a spec.replicas change (e.g. HPA) mid-abort freezes traffic
// reconciliation until the scale-down deadline elapses.
func (c *rolloutContext) syncNewRSReplicasAnnotation() error {
	if !annotations.ReplicasAnnotationsNeedUpdate(c.newRS, defaults.GetReplicasOrDefault(c.rollout.Spec.Replicas)) {
		return nil
	}
	_, newRS, err := c.scaleReplicaSetAndRecordEvent(c.newRS, *c.newRS.Spec.Replicas)
	if err != nil {
		return fmt.Errorf("failed to sync replicas annotations in syncNewRSReplicasAnnotation: %w", err)
	}
	c.newRS = newRS
	return nil
}

func (c *rolloutContext) reconcileNewReplicaSet() (bool, error) {
	if c.newRS == nil {
		return false, nil
	}
	newReplicasCount, err := replicasetutil.NewRSNewReplicas(c.rollout, c.allRSs, c.newRS, c.newStatus.Canary.Weights)
	if err != nil {
		return false, err
	}

	if c.shouldDelayScaleDownOnAbort() {
		abortScaleDownDelaySeconds, _ := defaults.GetAbortScaleDownDelaySecondsOrDefault(c.rollout)
		c.log.Infof("Scale down new rs '%s' on abort (%v)", c.newRS.Name, abortScaleDownDelaySeconds)

		// if the newRS has scale down annotation, check if it should be scaled down now
		if scaleDownAtStr, ok := c.newRS.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey]; ok {
			c.log.Infof("New rs '%s' has scaledown deadline annotation: %s", c.newRS.Name, scaleDownAtStr)
			scaleDownAtTime, err := time.Parse(time.RFC3339, scaleDownAtStr)
			if err != nil {
				c.log.Warnf("Unable to read scaleDownAt label on rs '%s'", c.newRS.Name)
			} else {
				now := timeutil.MetaNow()
				scaleDownAt := metav1.NewTime(scaleDownAtTime)
				if scaleDownAt.After(now.Time) {
					c.log.Infof("RS '%s' has not reached the scaleDownTime", c.newRS.Name)
					remainingTime := scaleDownAt.Sub(now.Time)
					if remainingTime < c.resyncPeriod {
						logCtx := logutil.WithRollout(c.rollout)
						logCtx.Info("rollout enqueue due to scaleDownDelay")
						c.enqueueRolloutAfter(c.rollout, remainingTime)
						if err := c.syncNewRSReplicasAnnotation(); err != nil {
							return false, fmt.Errorf("failed to sync newRS desired-replicas annotation while waiting for abort scale-down deadline: %w", err)
						}
						return false, nil
					}
				} else {
					c.log.Infof("RS '%s' has reached the scaleDownTime", c.newRS.Name)
					newReplicasCount = int32(0)
				}
			}
		} else if abortScaleDownDelaySeconds != nil {
			// Sync annotations before addScaleDownDelay's patch so a subsequent update of the
			// stale newRS object cannot clobber the scale-down-deadline annotation.
			if err := c.syncNewRSReplicasAnnotation(); err != nil {
				return false, fmt.Errorf("failed to sync newRS desired-replicas annotation before adding abort scale-down delay: %w", err)
			}
			// Don't annotate until the stable RS is fully scaled, i.e. able to serve 100%
			// of traffic, since the deadline scales the canary to zero unconditionally.
			// With dynamicStableScale this holds once the abort weight has stepped down to
			// zero (see GetDesiredCanaryWeight). >= tolerates stable transiently exceeding
			// spec.Replicas (e.g. HPA scale-in).
			if c.stableRS.Status.AvailableReplicas >= *c.rollout.Spec.Replicas {
				err = c.addScaleDownDelay(c.newRS, *abortScaleDownDelaySeconds)
				if err != nil {
					return false, err
				}
			}
			// leave newRS scaled up until we annotate
			return false, nil
		}
	}

	scaled, _, err := c.scaleReplicaSetAndRecordEvent(c.newRS, newReplicasCount)

	if err != nil {
		return scaled, fmt.Errorf("failed to scaleReplicaSetAndRecordEvent in reconcileNewReplicaSet: %w", err)
	}

	revision, _ := replicasetutil.Revision(c.newRS)

	if c.rollout.Spec.WorkloadRef != nil && c.rollout.Spec.WorkloadRef.ScaleDown == v1alpha1.ScaleDownProgressively {
		// When healthy: Scale deployment to 0 to prevent external controllers (HPA/KEDA) from interfering.
		// This is not limited to revision 1: anything that scales the referenced Deployment back up after
		// the migration (most commonly a GitOps controller re-applying the Deployment manifest with its
		// original replica count) would otherwise never be scaled down again, leaving the Rollout and the
		// Deployment both at full size indefinitely. It also covers the case where revision 1 failed and
		// the fix landed in revision 2+.
		//
		// When not healthy: only during the initial migration (revision 1) is the Deployment used to make up
		// the capacity the Rollout has not taken over yet. On later revisions the stable ReplicaSet already
		// serves that capacity, so scaling the Deployment up would add capacity instead of preserving it.
		if c.rollout.Status.Phase == v1alpha1.RolloutPhaseHealthy {
			var targetScale int32 = 0
			err = c.scaleDeployment(&targetScale)
			if err != nil {
				c.log.Errorf("Failed to scale deployment to 0 during progressive migration: %v", err)
			}
		} else if revision == 1 {
			// scale down the deployment when the rollout has ready replicas or scale up the deployment if rollout fails
			oldScale := defaults.GetReplicasOrDefault(c.newRS.Spec.Replicas)
			if c.rollout.Spec.Replicas != nil && (c.rollout.Status.ReadyReplicas > 0 || oldScale > newReplicasCount) {
				targetScale := *c.rollout.Spec.Replicas - c.rollout.Status.ReadyReplicas
				err = c.scaleDeployment(&targetScale)
				if err != nil {
					c.log.Errorf("Failed to scale deployment during progressive migration: %v", err)
				}
			}
		}
	}

	return scaled, err
}

// shouldDelayScaleDownOnAbort returns if we are aborted and we should delay scaledown of canary or preview
func (c *rolloutContext) shouldDelayScaleDownOnAbort() bool {
	if !c.pauseContext.IsAborted() {
		// only applicable to aborted rollouts
		return false
	}
	if c.stableRS == nil {
		// if there is no stable, don't scale down
		return false
	}
	if c.rollout.Spec.Strategy.Canary != nil && c.rollout.Spec.Strategy.Canary.TrafficRouting == nil {
		// basic canary should not use this
		return false
	}
	abortDelay, _ := defaults.GetAbortScaleDownDelaySecondsOrDefault(c.rollout)
	if abortDelay == nil {
		// user explicitly set abortScaleDownDelaySeconds: 0, and wishes to leave canary/preview up indefinitely
		return false
	}
	usesDynamicStableScaling := c.rollout.Spec.Strategy.Canary != nil && c.rollout.Spec.Strategy.Canary.DynamicStableScale
	if usesDynamicStableScaling && !defaults.HasExplicitAbortScaleDownDelay(c.rollout) {
		// we are using dynamic stable/canary scaling and user did not explicitly set abortScaleDownDelay
		return false
	}
	return true
}

// reconcileOtherReplicaSets reconciles "other" ReplicaSets.
// Other ReplicaSets are ReplicaSets are neither the new or stable (allRSs - newRS - stableRS)
func (c *rolloutContext) reconcileOtherReplicaSets() (bool, error) {
	otherRSs := controller.FilterActiveReplicaSets(c.otherRSs)
	oldPodsCount := replicasetutil.GetReplicaCountForReplicaSets(otherRSs)
	if oldPodsCount == 0 {
		// Can't scale down further
		return false, nil
	}
	c.log.Infof("Reconciling %d old ReplicaSets (total pods: %d)", len(otherRSs), oldPodsCount)

	var err error
	hasScaled := false
	if c.rollout.Spec.Strategy.Canary != nil {
		// Scale down old replica sets, need check replicasToKeep to ensure we can scale down
		scaledDownCount, err := c.scaleDownOldReplicaSetsForCanary(otherRSs)
		if err != nil {
			return false, nil
		}
		//hasScaled = hasScaled || scaledDownCount > 0
		hasScaled = scaledDownCount > 0
	}

	// Scale down old replica sets
	if c.rollout.Spec.Strategy.BlueGreen != nil {
		hasScaled, err = c.scaleDownOldReplicaSetsForBlueGreen(otherRSs)
		if err != nil {
			return false, nil
		}
	}
	if hasScaled {
		c.log.Infof("Scaled down old RSes")
	}
	return hasScaled, nil
}

// cleanupUnhealthyReplicas will scale down old replica sets with unhealthy replicas, so that all unhealthy replicas will be deleted.
func (c *rolloutContext) cleanupUnhealthyReplicas(oldRSs []*appsv1.ReplicaSet) ([]*appsv1.ReplicaSet, int32, error) {
	sort.Sort(controller.ReplicaSetsByCreationTimestamp(oldRSs))
	// Safely scale down all old replica sets with unhealthy replicas. Replica set will sort the pods in the order
	// such that not-ready < ready, unscheduled < scheduled, and pending < running. This ensures that unhealthy replicas will
	// been deleted first and won't increase unavailability.
	totalScaledDown := int32(0)
	for i, targetRS := range oldRSs {
		if *(targetRS.Spec.Replicas) == 0 {
			// cannot scale down this replica set.
			continue
		}
		c.log.Infof("Found %d available pods in old RS %s/%s", targetRS.Status.AvailableReplicas, targetRS.Namespace, targetRS.Name)
		if *(targetRS.Spec.Replicas) == targetRS.Status.AvailableReplicas {
			// no unhealthy replicas found, no scaling required.
			continue
		}

		scaledDownCount := *(targetRS.Spec.Replicas) - targetRS.Status.AvailableReplicas
		newReplicasCount := targetRS.Status.AvailableReplicas
		if newReplicasCount > *(targetRS.Spec.Replicas) {
			return nil, 0, fmt.Errorf("when cleaning up unhealthy replicas, got invalid request to scale down %s/%s %d -> %d", targetRS.Namespace, targetRS.Name, *(targetRS.Spec.Replicas), newReplicasCount)
		}
		_, updatedOldRS, err := c.scaleReplicaSetAndRecordEvent(targetRS, newReplicasCount)
		if err != nil {
			return nil, totalScaledDown, fmt.Errorf("failed to scaleReplicaSetAndRecordEvent in cleanupUnhealthyReplicas: %w", err)
		}
		totalScaledDown += scaledDownCount
		oldRSs[i] = updatedOldRS
	}
	return oldRSs, totalScaledDown, nil
}

func (c *rolloutContext) scaleDownDelayHelper(rs *appsv1.ReplicaSet, annotationedRSs int32, rolloutReplicas int32) (int32, int32, error) {
	desiredReplicaCount := int32(0)
	scaleDownRevisionLimit := GetScaleDownRevisionLimit(c.rollout)
	if !replicasetutil.HasScaleDownDeadline(rs) && *rs.Spec.Replicas > 0 {
		// This ReplicaSet is scaled up but does not have a scale down deadline. Add one.
		if annotationedRSs < scaleDownRevisionLimit {
			annotationedRSs++
			desiredReplicaCount = *rs.Spec.Replicas
			scaleDownDelaySeconds := defaults.GetScaleDownDelaySecondsOrDefault(c.rollout)
			err := c.addScaleDownDelay(rs, scaleDownDelaySeconds)
			if err != nil {
				return annotationedRSs, desiredReplicaCount, err
			}
			logCtx := logutil.WithRollout(c.rollout)
			logCtx.Info("rollout enqueue due to scaleDownDelay v2")
			c.enqueueRolloutAfter(c.rollout, scaleDownDelaySeconds)
		}
	} else if replicasetutil.HasScaleDownDeadline(rs) {
		annotationedRSs++
		if annotationedRSs > scaleDownRevisionLimit {
			c.log.Infof("At ScaleDownDelayRevisionLimit (%d) and scaling down the rest", scaleDownRevisionLimit)
		} else {
			remainingTime, err := replicasetutil.GetTimeRemainingBeforeScaleDownDeadline(rs)
			if err != nil {
				c.log.Warnf("%v", err)
			} else if remainingTime != nil {
				c.log.Infof("RS '%s' has not reached the scaleDownTime", rs.Name)
				if *remainingTime < c.resyncPeriod {
					logCtx := logutil.WithRollout(c.rollout)
					logCtx.Info("rollout enqueue due to scaleDownDelay v3")
					c.enqueueRolloutAfter(c.rollout, *remainingTime)
				}
				desiredReplicaCount = rolloutReplicas
			} else if c.rollout.Spec.Strategy.Canary != nil && c.rollout.Spec.Strategy.Canary.OldReplicaSetScaleDown != nil {
				desiredReplicaCount = c.nextScaleDownBatch(rs)
			}
		}
	}

	return annotationedRSs, desiredReplicaCount, nil
}

// isReplicaSetReferenced returns if the given ReplicaSet is still being referenced by any of
// the current, stable, blue-green services. Used to determine if the ReplicaSet can
// safely be scaled to zero, or deleted.
func (c *rolloutContext) isReplicaSetReferenced(rs *appsv1.ReplicaSet) bool {
	rsPodHash := replicasetutil.GetPodTemplateHash(rs)
	if rsPodHash == "" {
		return false
	}
	ro := c.rollout
	referencesToCheck := []string{
		ro.Status.StableRS,
		ro.Status.CurrentPodHash,
		ro.Status.BlueGreen.ActiveSelector,
		ro.Status.BlueGreen.PreviewSelector,
	}
	if ro.Status.Canary.Weights != nil {
		referencesToCheck = append(referencesToCheck, ro.Status.Canary.Weights.Canary.PodTemplateHash, ro.Status.Canary.Weights.Stable.PodTemplateHash)
	}
	for _, ref := range referencesToCheck {
		if ref == rsPodHash {
			return true
		}
	}

	// The above are static, lightweight checks to see if the selectors we record in our status are
	// still referencing the ReplicaSet in question. Those checks aren't always enough. Next, we do
	// a deeper check to look up the actual service objects, and see if they are still referencing
	// the ReplicaSet. If so, we cannot scale it down.
	var servicesToCheck []string
	if ro.Spec.Strategy.Canary != nil {
		servicesToCheck = []string{ro.Spec.Strategy.Canary.CanaryService, ro.Spec.Strategy.Canary.StableService}
	} else {
		servicesToCheck = []string{ro.Spec.Strategy.BlueGreen.ActiveService, ro.Spec.Strategy.BlueGreen.PreviewService}
	}
	for _, svcName := range servicesToCheck {
		if svcName == "" {
			continue
		}
		svc, err := c.servicesLister.Services(c.rollout.Namespace).Get(svcName)
		if err != nil {
			if k8serrors.IsNotFound(err) {
				// service doesn't exist
				continue
			}
			return true
		}
		if serviceutil.GetRolloutSelectorLabel(svc) == rsPodHash {
			return true
		}
	}

	// Check if the ReplicaSet is still referenced by Istio DestinationRule subsets.
	// This is important for subset-level traffic splitting where we don't use services.
	if c.isReplicaSetReferencedByIstioDestinationRule(rsPodHash) {
		return true
	}

	return false
}

// getIstioDestinationRuleSpec returns the Istio DestinationRule spec from the rollout if configured,
// or nil if Istio traffic routing with a DestinationRule is not configured.
func getIstioDestinationRuleSpec(ro *v1alpha1.Rollout) *v1alpha1.IstioDestinationRule {
	if ro.Spec.Strategy.Canary == nil {
		return nil
	}
	if ro.Spec.Strategy.Canary.TrafficRouting == nil {
		return nil
	}
	if ro.Spec.Strategy.Canary.TrafficRouting.Istio == nil {
		return nil
	}
	return ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule
}

// subsetReferencesHash checks if a single subset's labels contain the given pod template hash.
func subsetReferencesHash(subset map[string]interface{}, rsPodHash string) bool {
	labels, found, err := unstructured.NestedStringMap(subset, "labels")
	if err != nil || !found {
		return false
	}
	hash, ok := labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	return ok && hash == rsPodHash
}

// isReplicaSetReferencedByIstioDestinationRule checks if the given pod template hash is still
// referenced by any subset in the Istio DestinationRule. This prevents scaling down a ReplicaSet
// that is still receiving traffic via Istio subset-level routing.
func (c *rolloutContext) isReplicaSetReferencedByIstioDestinationRule(rsPodHash string) bool {
	dRuleSpec := getIstioDestinationRuleSpec(c.rollout)
	if dRuleSpec == nil || c.IstioController == nil || c.IstioController.DestinationRuleLister == nil {
		return false
	}

	dRuleUn, err := c.IstioController.DestinationRuleLister.Namespace(c.rollout.Namespace).Get(dRuleSpec.Name)
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return false
		}
		// For unexpected errors, err on the side of caution and assume it's still referenced.
		c.log.Warnf("Failed to get DestinationRule %s: %v", dRuleSpec.Name, err)
		return true
	}

	subsets, found, err := unstructured.NestedSlice(dRuleUn.UnstructuredContent(), "spec", "subsets")
	if err != nil || !found {
		return false
	}

	for _, subsetObj := range subsets {
		subset, ok := subsetObj.(map[string]interface{})
		if ok && subsetReferencesHash(subset, rsPodHash) {
			c.log.Infof("ReplicaSet with hash %s is still referenced by DestinationRule %s", rsPodHash, dRuleSpec.Name)
			return true
		}
	}
	return false
}

// hasTerminatingPods returns whether pods of the ReplicaSet removed by the previous scale-down batch are still
// terminating. Pods that started terminating before that batch, e.g. deleted by hand, are not waited for.
func (c *rolloutContext) hasTerminatingPods(rs *appsv1.ReplicaSet) (bool, error) {
	var lastBatchTime time.Time
	if lastBatch, ok := rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownBatchAnnotationKey]; ok {
		// An unparsable time leaves lastBatchTime zero, so every terminating pod is waited for.
		lastBatchTime, _ = time.Parse(time.RFC3339Nano, lastBatch)
	}
	selector, err := metav1.LabelSelectorAsSelector(rs.Spec.Selector)
	if err != nil {
		return false, err
	}
	pods, err := c.kubeclientset.CoreV1().Pods(rs.Namespace).List(context.TODO(), metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		return false, err
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.DeletionTimestamp != nil && !pod.DeletionTimestamp.Time.Before(lastBatchTime) && metav1.IsControlledBy(pod, rs) {
			return true, nil
		}
	}
	return false, nil
}

// nextScaleDownBatch returns the replicas to keep for an old stable ReplicaSet whose scale-down deadline has
// passed, when the canary strategy rate-limits its scale-down. The ReplicaSet keeps its replicas until the
// interval since the previous batch has passed and, if requested, until the pods of that batch are gone.
func (c *rolloutContext) nextScaleDownBatch(rs *appsv1.ReplicaSet) int32 {
	policy := c.rollout.Spec.Strategy.Canary.OldReplicaSetScaleDown
	current := *rs.Spec.Replicas
	if policy.WaitForPodTermination {
		if rs.Status.Replicas > current {
			// The ReplicaSet's status update when the pods are deleted requeues the rollout.
			c.log.Infof("Waiting for pods of RS '%s' to be deleted before the next scale-down batch", rs.Name)
			return current
		}
		// status.replicas doesn't count terminating pods, so pods with a long termination grace
		// period are looked up directly. Their removal doesn't update the ReplicaSet, so requeue.
		terminating, err := c.hasTerminatingPods(rs)
		if err != nil {
			c.log.Warnf("Unable to list pods of RS '%s': %v", rs.Name, err)
		}
		if terminating || err != nil {
			c.log.Infof("Waiting for pods of RS '%s' to terminate before the next scale-down batch", rs.Name)
			c.enqueueRolloutAfter(c.rollout, podTerminationPollInterval)
			return current
		}
	}
	if policy.IntervalSeconds != nil && *policy.IntervalSeconds > 0 {
		if lastBatch, ok := rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownBatchAnnotationKey]; ok {
			lastBatchTime, err := time.Parse(time.RFC3339Nano, lastBatch)
			if err != nil {
				c.log.Warnf("Unable to parse '%s' annotation of RS '%s': %v", v1alpha1.DefaultReplicaSetScaleDownBatchAnnotationKey, rs.Name, err)
			} else if remaining := lastBatchTime.Add(time.Duration(*policy.IntervalSeconds) * time.Second).Sub(timeutil.Now()); remaining > 0 {
				c.enqueueRolloutAfter(c.rollout, remaining)
				return current
			}
		}
	}
	batch := defaults.GetOldReplicaSetScaleDownBatchSize(c.rollout)
	target := current - batch
	if target <= 0 {
		return 0
	}
	c.log.Infof("Scaling down RS '%s' gradually: %d -> %d", rs.Name, current, target)
	if policy.IntervalSeconds != nil && *policy.IntervalSeconds > 0 {
		c.enqueueRolloutAfter(c.rollout, time.Duration(*policy.IntervalSeconds)*time.Second)
	}
	return target
}
