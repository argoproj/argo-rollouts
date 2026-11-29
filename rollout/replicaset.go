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
	_, err := c.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, patchtypes.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("error removing scale-down-deadline annotation from RS '%s': %w", rs.Name, err)
	}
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
	c.log.Infof("Set '%s' annotation on '%s' to %s (%s)", v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, rs.Name, deadline, scaleDownDelaySeconds)
	return err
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

// newReplicaSetPlan is what a reconcile does with the new ReplicaSet of a Rollout.
type newReplicaSetPlan struct {
	// replicas is the size the ReplicaSet is scaled to, unless it is held.
	replicas int32
	// hold: the ReplicaSet keeps the size it has in this pass, and its desired-replicas annotation is brought
	// up to date. That is for a ReplicaSet that an aborted Rollout keeps for a while (abortScaleDownDelay).
	hold bool
	// addDeadline: a ReplicaSet that is held gets a scale-down deadline this far ahead.
	addDeadline *time.Duration
	// requeueAfter: the Rollout is looked at again after this time, when the deadline of a ReplicaSet that is
	// held is up.
	requeueAfter *time.Duration
}

// newReplicaSetPlan decides what this pass does with the new ReplicaSet, which would be scaled to
// newReplicasCount if the Rollout were not aborted. After an abort with a scale-down delay the ReplicaSet is
// held: it gets a deadline once the stable ReplicaSet has all its pods, and is scaled to zero when the deadline
// is past.
func (c *rolloutContext) newReplicaSetPlan(newReplicasCount int32) newReplicaSetPlan {
	plan := newReplicaSetPlan{replicas: newReplicasCount}
	if !c.shouldDelayScaleDownOnAbort() {
		return plan
	}
	abortScaleDownDelaySeconds, _ := defaults.GetAbortScaleDownDelaySecondsOrDefault(c.rollout)
	c.log.Infof("Scale down new rs '%s' on abort (%v)", c.newRS.Name, abortScaleDownDelaySeconds)

	// if the newRS has scale down annotation, check if it should be scaled down now
	if scaleDownAtStr, ok := c.newRS.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey]; ok {
		c.log.Infof("New rs '%s' has scaledown deadline annotation: %s", c.newRS.Name, scaleDownAtStr)
		scaleDownAtTime, err := time.Parse(time.RFC3339, scaleDownAtStr)
		if err != nil {
			c.log.Warnf("Unable to read scaleDownAt label on rs '%s'", c.newRS.Name)
			return plan
		}
		now := timeutil.MetaNow()
		scaleDownAt := metav1.NewTime(scaleDownAtTime)
		if scaleDownAt.After(now.Time) {
			c.log.Infof("RS '%s' has not reached the scaleDownTime", c.newRS.Name)
			remainingTime := scaleDownAt.Sub(now.Time)
			if remainingTime < c.resyncPeriod {
				plan.hold = true
				plan.requeueAfter = &remainingTime
			}
			return plan
		}
		c.log.Infof("RS '%s' has reached the scaleDownTime", c.newRS.Name)
		plan.replicas = int32(0)
		return plan
	}
	if abortScaleDownDelaySeconds != nil {
		plan.hold = true
		// Don't annotate until the stable RS is fully scaled, i.e. able to serve 100%
		// of traffic, since the deadline scales the canary to zero unconditionally.
		// With dynamicStableScale this holds once the abort weight has stepped down to
		// zero (see GetDesiredCanaryWeight). >= tolerates stable transiently exceeding
		// spec.Replicas (e.g. HPA scale-in).
		if c.stableRS.Status.AvailableReplicas >= *c.rollout.Spec.Replicas {
			plan.addDeadline = abortScaleDownDelaySeconds
		}
	}
	return plan
}

func (c *rolloutContext) reconcileNewReplicaSet() (bool, error) {
	if c.newRS == nil {
		return false, nil
	}
	newReplicasCount, err := replicasetutil.NewRSNewReplicas(c.rollout, c.allRSs, c.newRS, c.newStatus.Canary.Weights)
	if err != nil {
		return false, err
	}

	plan := c.newReplicaSetPlan(newReplicasCount)
	if plan.hold {
		if plan.requeueAfter != nil {
			logCtx := logutil.WithRollout(c.rollout)
			logCtx.Info("rollout enqueue due to scaleDownDelay")
			c.enqueueRolloutAfter(c.rollout, *plan.requeueAfter)
			if err := c.syncNewRSReplicasAnnotation(); err != nil {
				return false, fmt.Errorf("failed to sync newRS desired-replicas annotation while waiting for abort scale-down deadline: %w", err)
			}
			return false, nil
		}
		// Sync annotations before addScaleDownDelay's patch so a subsequent update of the
		// stale newRS object cannot clobber the scale-down-deadline annotation.
		if err := c.syncNewRSReplicasAnnotation(); err != nil {
			return false, fmt.Errorf("failed to sync newRS desired-replicas annotation before adding abort scale-down delay: %w", err)
		}
		if plan.addDeadline != nil {
			err = c.addScaleDownDelay(c.newRS, *plan.addDeadline)
			if err != nil {
				return false, err
			}
		}
		// leave newRS scaled up until we annotate
		return false, nil
	}
	newReplicasCount = plan.replicas

	scaled, _, err := c.scaleReplicaSetAndRecordEvent(c.newRS, newReplicasCount)

	if err != nil {
		return scaled, fmt.Errorf("failed to scaleReplicaSetAndRecordEvent in reconcileNewReplicaSet: %w", err)
	}

	if targetScale, ok := c.migratedDeploymentScale(newReplicasCount); ok {
		err = c.scaleDeployment(&targetScale)
		if err != nil {
			if c.rollout.Status.Phase == v1alpha1.RolloutPhaseHealthy {
				c.log.Errorf("Failed to scale deployment to 0 during progressive migration: %v", err)
			} else {
				c.log.Errorf("Failed to scale deployment during progressive migration: %v", err)
			}
		}
	}

	return scaled, err
}

// migratedDeploymentScale is the number of replicas that the Deployment of a workloadRef with scaleDown:
// progressively is to be scaled to, after the new ReplicaSet was sized for newReplicasCount. ok is false when
// the Deployment is to be left as it is. A number below zero means zero. It reads the context and changes
// nothing.
func (c *rolloutContext) migratedDeploymentScale(newReplicasCount int32) (targetScale int32, ok bool) {
	revision, _ := replicasetutil.Revision(c.newRS)

	if revision == 1 && c.rollout.Spec.WorkloadRef != nil && c.rollout.Spec.WorkloadRef.ScaleDown == v1alpha1.ScaleDownProgressively {
		// NOTE: Progressive deployment scaling is designed for one-time migration from Deployment to Rollout.
		// It only triggers on revision == 1, which has a limitation: if the initial rollout (revision 1) fails
		// and users fix the issue causing a new revision (revision 2+), the deployment will never be scaled down.
		// This matches the behavior of scaleDown: onSuccess and may need to be addressed in a future enhancement.
		//
		// When healthy: Scale deployment to 0 to prevent external controllers (HPA/KEDA) from interfering
		// When not healthy: Scale deployment based on rollout's ready replicas to maintain availability
		if c.rollout.Status.Phase == v1alpha1.RolloutPhaseHealthy {
			return 0, true
		}
		// scale down the deployment when the rollout has ready replicas or scale up the deployment if rollout fails
		oldScale := defaults.GetReplicasOrDefault(c.newRS.Spec.Replicas)
		if c.rollout.Spec.Replicas != nil && (c.rollout.Status.ReadyReplicas > 0 || oldScale > newReplicasCount) {
			return *c.rollout.Spec.Replicas - c.rollout.Status.ReadyReplicas, true
		}
	}
	return 0, false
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

// scaleDownDelayPlan is what the scale-down delay means for one old ReplicaSet in one pass.
type scaleDownDelayPlan struct {
	// replicas is what the ReplicaSet is to have.
	replicas int32
	// counted says that the ReplicaSet counts against scaleDownDelayRevisionLimit.
	counted bool
	// addDeadline, if set, is the delay after which the ReplicaSet is to be scaled down: it is written on the
	// ReplicaSet as its deadline and the Rollout is looked at again after it.
	addDeadline *time.Duration
	// requeueAfter, if set, is the time after which the Rollout is looked at again, because the deadline of
	// the ReplicaSet passes before the next resync.
	requeueAfter *time.Duration
}

// scaleDownDelayPlan decides what to do with an old ReplicaSet that is scaled up or has a deadline.
// annotationedRSs is the number of ReplicaSets before it that count against scaleDownDelayRevisionLimit, and
// rolloutReplicas what a ReplicaSet inside its delay is to have. It reads the Rollout and the ReplicaSet and
// changes nothing.
func (c *rolloutContext) scaleDownDelayPlan(rs *appsv1.ReplicaSet, annotationedRSs int32, rolloutReplicas int32) scaleDownDelayPlan {
	plan := scaleDownDelayPlan{}
	scaleDownRevisionLimit := GetScaleDownRevisionLimit(c.rollout)
	if !replicasetutil.HasScaleDownDeadline(rs) && *rs.Spec.Replicas > 0 {
		// This ReplicaSet is scaled up but does not have a scale down deadline. Add one.
		if annotationedRSs < scaleDownRevisionLimit {
			plan.counted = true
			plan.replicas = *rs.Spec.Replicas
			scaleDownDelaySeconds := defaults.GetScaleDownDelaySecondsOrDefault(c.rollout)
			plan.addDeadline = &scaleDownDelaySeconds
		}
	} else if replicasetutil.HasScaleDownDeadline(rs) {
		plan.counted = true
		if annotationedRSs+1 > scaleDownRevisionLimit {
			c.log.Infof("At ScaleDownDelayRevisionLimit (%d) and scaling down the rest", scaleDownRevisionLimit)
		} else {
			remainingTime, err := replicasetutil.GetTimeRemainingBeforeScaleDownDeadline(rs)
			if err != nil {
				c.log.Warnf("%v", err)
			} else if remainingTime != nil {
				c.log.Infof("RS '%s' has not reached the scaleDownTime", rs.Name)
				if *remainingTime < c.resyncPeriod {
					plan.requeueAfter = remainingTime
				}
				plan.replicas = rolloutReplicas
			}
		}
	}
	return plan
}

// carryOutScaleDownDelay writes the deadline a scaleDownDelayPlan asks for on the ReplicaSet and asks for the
// Rollout to be looked at again when the plan says so.
func (c *rolloutContext) carryOutScaleDownDelay(rs *appsv1.ReplicaSet, plan scaleDownDelayPlan) error {
	if plan.addDeadline != nil {
		err := c.addScaleDownDelay(rs, *plan.addDeadline)
		if err != nil {
			return err
		}
		logCtx := logutil.WithRollout(c.rollout)
		logCtx.Info("rollout enqueue due to scaleDownDelay v2")
		c.enqueueRolloutAfter(c.rollout, *plan.addDeadline)
	}
	if plan.requeueAfter != nil {
		logCtx := logutil.WithRollout(c.rollout)
		logCtx.Info("rollout enqueue due to scaleDownDelay v3")
		c.enqueueRolloutAfter(c.rollout, *plan.requeueAfter)
	}
	return nil
}

func (c *rolloutContext) scaleDownDelayHelper(rs *appsv1.ReplicaSet, annotationedRSs int32, rolloutReplicas int32) (int32, int32, error) {
	plan := c.scaleDownDelayPlan(rs, annotationedRSs, rolloutReplicas)
	if plan.counted {
		annotationedRSs++
	}
	return annotationedRSs, plan.replicas, c.carryOutScaleDownDelay(rs, plan)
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
