package rollout

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	patchtypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	rolloututils "github.com/argoproj/argo-rollouts/utils/rollout"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

const (
	switchSelectorPatch = `{
	"spec": {
		"selector": {
			"` + v1alpha1.DefaultRolloutUniqueLabelKey + `": "%s"
		}
	}
}`
	switchSelectorAndAddManagedByPatch = `{
	"metadata": {
		"annotations": {
			"` + v1alpha1.ManagedByRolloutsKey + `": "%s"
		}
	},
	"spec": {
		"selector": {
			"` + v1alpha1.DefaultRolloutUniqueLabelKey + `": "%s"
		}
	}
}`
)

func generatePatch(service *corev1.Service, newRolloutUniqueLabelValue string, r *v1alpha1.Rollout) string {
	if _, ok := service.Annotations[v1alpha1.ManagedByRolloutsKey]; !ok {
		return fmt.Sprintf(switchSelectorAndAddManagedByPatch, r.Name, newRolloutUniqueLabelValue)
	}
	return fmt.Sprintf(switchSelectorPatch, newRolloutUniqueLabelValue)
}

// switchSelector switch the selector on an existing service to a new value
func (c rolloutContext) switchServiceSelector(service *corev1.Service, newRolloutUniqueLabelValue string, r *v1alpha1.Rollout) error {
	ctx := context.TODO()
	if service.Spec.Selector == nil {
		service.Spec.Selector = make(map[string]string)
	}
	_, hasManagedRollout := serviceutil.HasManagedByAnnotation(service)
	oldPodHash, ok := service.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]
	if ok && oldPodHash == newRolloutUniqueLabelValue && hasManagedRollout {
		return nil
	}
	patch := generatePatch(service, newRolloutUniqueLabelValue, r)
	_, err := c.kubeclientset.CoreV1().Services(service.Namespace).Patch(ctx, service.Name, patchtypes.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("Switched selector for service '%s' from '%s' to '%s'", service.Name, oldPodHash, newRolloutUniqueLabelValue)
	c.recorder.Eventf(r, record.EventOptions{EventReason: "SwitchService"}, msg)
	service.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = newRolloutUniqueLabelValue
	return err
}

func (c *rolloutContext) reconcilePreviewService(previewSvc *corev1.Service) error {
	if previewSvc == nil {
		return nil
	}
	if haltReason := c.haltProgress(); haltReason != "" {
		c.log.Infof("Skipping preview service reconciliation: %s", haltReason)
		return nil
	}
	newPodHash := c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	err := c.switchServiceSelector(previewSvc, newPodHash, c.rollout)
	if err != nil {
		return err
	}

	return nil
}

// activeServiceTarget returns the pod template hash that the active Service of a blue-green Rollout is to
// select after this pass. ok is false when the Service is to be left alone: the Rollout is paused by its spec
// or for an inconclusive analysis, or the new ReplicaSet is not ready yet. The hash is the one the Service has
// already, unless the update is fast-tracked or its pause and its pre-promotion analysis are over, in which
// case it is that of the new ReplicaSet; for an aborted Rollout it is that of the stable ReplicaSet.
func (c *rolloutContext) activeServiceTarget(activeSvc *corev1.Service) (hash string, ok bool) {
	if haltReason := c.haltProgress(); haltReason != "" {
		c.log.Infof("Skipping active service reconciliation: %s", haltReason)
		return "", false
	}
	if !replicasetutil.ReadyForPause(c.rollout, c.newRS, c.allRSs) || !annotations.IsSaturated(c.rollout, c.newRS) {
		c.log.Infof("skipping active service switch: New RS '%s' is not fully saturated", c.newRS.Name)
		return "", false
	}

	newPodHash := activeSvc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]
	if c.isBlueGreenFastTracked(activeSvc) {
		newPodHash = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	}
	if c.pauseContext.CompletedBlueGreenPause() && c.completedPrePromotionAnalysis() {
		newPodHash = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	}

	if c.rollout.Status.Abort {
		newPodHash = c.rollout.Status.StableRS
	}
	return newPodHash, true
}

func (c *rolloutContext) reconcileActiveService(activeSvc *corev1.Service) error {
	newPodHash, ok := c.activeServiceTarget(activeSvc)
	if !ok {
		return nil
	}

	err := c.switchServiceSelector(activeSvc, newPodHash, c.rollout)
	if err != nil {
		return err
	}
	return nil
}

// areTargetsVerified is a convenience to determine if the pod targets have been verified with
// underlying load balancer. If check was not performed or unnecessary, returns true.
func (c *rolloutContext) areTargetsVerified() bool {
	return c.targetsVerified == nil || *c.targetsVerified
}

// awsVerifyTargetGroups examines a Service and verifies that the underlying AWS TargetGroup has all
// of the Service's Endpoint IPs and ports registered. Only valid for services which are reachable
// by an ALB Ingress, which can be determined if there exists a TargetGroupBinding object in the
// namespace that references the given service
func (c *rolloutContext) awsVerifyTargetGroups(svc *corev1.Service) error {
	if !shouldVerifyTargetGroup(c.rollout, c.newRS, svc) {
		return nil
	}
	logCtx := c.log.WithField(logutil.ServiceKey, svc.Name)
	logCtx.Infof("Verifying target group")

	ctx := context.TODO()
	// find all TargetGroupBindings in the namespace which reference the service name + port
	tgBindings, err := c.targetGroupBindingsOf(ctx, *svc)
	if err != nil {
		return err
	}
	if len(tgBindings) == 0 {
		// no TargetGroupBinding for the service found (e.g. it is in-cluster blue-green). nothing to verify
		return nil
	}

	c.targetsVerified = ptr.To[bool](false)

	// get endpoints of service
	endpoints, err := c.endpointsOf(ctx, svc)
	if err != nil {
		return err
	}

	awsClnt, err := aws.NewClient()
	if err != nil {
		return err
	}

	return c.noteTargetGroupVerification(svc, tgBindings, func(tgb aws.TargetGroupBinding) (*aws.TargetGroupVerifyResult, error) {
		return aws.VerifyTargetGroupBinding(ctx, c.log, awsClnt, tgb, endpoints, svc)
	})
}

// noteTargetGroupVerification asks verify about each TargetGroupBinding of the Service in turn and notes what
// it says: an event for each answer, the request to look at the Rollout again when a target group does not have
// all the endpoints yet, and, when every one has them, that the targets are verified. It stops at the first
// binding that is not verified or cannot be verified.
func (c *rolloutContext) noteTargetGroupVerification(svc *corev1.Service, tgBindings []aws.TargetGroupBinding, verify func(aws.TargetGroupBinding) (*aws.TargetGroupVerifyResult, error)) error {
	for _, tgb := range tgBindings {
		verifyRes, err := verify(tgb)
		if err != nil {
			c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifyErrorReason}, conditions.TargetGroupVerifyErrorMessage, svc.Name, tgb.Spec.TargetGroupARN, err)
			return err
		}
		if verifyRes == nil {
			// verification not applicable
			continue
		}
		if !verifyRes.Verified {
			c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: conditions.TargetGroupUnverifiedReason}, conditions.TargetGroupUnverifiedRegistrationMessage, svc.Name, tgb.Spec.TargetGroupARN, verifyRes.EndpointsRegistered, verifyRes.EndpointsTotal)
			logCtx := logutil.WithRollout(c.rollout)
			logCtx.Info("rollout enqueue due to awsVerifyTargetGroups")
			c.enqueueRolloutAfter(c.rollout, defaults.GetRolloutVerifyRetryInterval())
			return nil
		}
		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifiedReason}, conditions.TargetGroupVerifiedRegistrationMessage, svc.Name, tgb.Spec.TargetGroupARN, verifyRes.EndpointsRegistered)
	}
	c.targetsVerified = ptr.To[bool](true)
	return nil
}

// shouldVerifyTargetGroup returns whether or not we should verify the target group
func shouldVerifyTargetGroup(rollout *v1alpha1.Rollout, newRS *appsv1.ReplicaSet, svc *corev1.Service) bool {
	if !defaults.VerifyTargetGroup() {
		// feature is disabled
		return false
	}
	desiredPodHash := newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	if rollout.Spec.Strategy.BlueGreen != nil {
		if rollout.Status.StableRS == desiredPodHash {
			// for blue-green, we only verify targets right after switching active service. So if
			// we are fully promoted, then there is no need to verify targets.
			// NOTE: this is the opposite of canary, where we only verify targets if stable == desired
			return false
		}
		svcPodHash := svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]
		if svcPodHash != desiredPodHash {
			// we have not yet switched service selector
			return false
		}
		if rollout.Status.BlueGreen.PostPromotionAnalysisRunStatus != nil {
			// we already started post-promotion analysis, so verification already occurred
			return false
		}
		return true
	} else if rollout.Spec.Strategy.Canary != nil {
		if rollout.Spec.Strategy.Canary.TrafficRouting == nil || rollout.Spec.Strategy.Canary.TrafficRouting.ALB == nil {
			// not ALB canary, so no need to verify targets
			return false
		}
		if rollout.Status.StableRS != desiredPodHash {
			// for canary, we only verify targets right after switching stable service, which happens
			// after the update. So if stable != desired, we are still in the middle of an update
			// and there is no need to verify targets.
			// NOTE: this is the opposite of blue-green, where we only verify targets if stable != active
			return false
		}
		return true
	}
	// should not get here
	return false
}

func (c *rolloutContext) getPreviewAndActiveServices() (*corev1.Service, *corev1.Service, error) {
	var previewSvc *corev1.Service
	var activeSvc *corev1.Service
	var err error

	if c.rollout.Spec.Strategy.BlueGreen.PreviewService != "" {
		previewSvc, err = c.servicesLister.Services(c.rollout.Namespace).Get(c.rollout.Spec.Strategy.BlueGreen.PreviewService)
		if err != nil {
			return nil, nil, err
		}
	}
	activeSvc, err = c.servicesLister.Services(c.rollout.Namespace).Get(c.rollout.Spec.Strategy.BlueGreen.ActiveService)
	if err != nil {
		return nil, nil, err
	}
	return previewSvc, activeSvc, nil
}

func (c *rolloutContext) reconcilePingAndPongService() error {
	if trafficrouting.IsPingPongEnabled(c.rollout) && !rolloututils.IsFullyPromoted(c.rollout) {
		_, canaryService := trafficrouting.GetStableAndCanaryServices(c.rollout, true)
		return c.ensureSVCTargets(canaryService, c.newRS, false)
	}
	return nil
}

func (c *rolloutContext) reconcileStableAndCanaryService() error {
	if c.rollout.Spec.Strategy.Canary == nil {
		return nil
	}
	err := c.ensureSVCTargets(c.rollout.Spec.Strategy.Canary.StableService, c.stableRS, true)
	if err != nil {
		return err
	}

	err = c.ensureSVCTargets(c.rollout.Spec.Strategy.Canary.CanaryService, c.canaryServiceTarget(), true)
	if err != nil {
		return err
	}
	return nil
}

// canaryServiceTarget returns the ReplicaSet that the canary Service of the Rollout is to select, or nil when
// the Service is to be left as it is in this pass.
func (c *rolloutContext) canaryServiceTarget() *appsv1.ReplicaSet {
	if c.pauseContext != nil && c.pauseContext.IsAborted() {
		if c.rollout.Spec.Strategy.Canary.TrafficRouting == nil {
			// Without traffic routing this is the only place that moves the canary Service back
			// to stable.
			return c.stableRS
		}
		// With traffic routing, reconcileTrafficRouting moves the canary Service back to stable:
		// at once, or with dynamicStableScale when the abort weight has reached zero. Pointing
		// it at the canary ReplicaSet here would undo that on every reconcile for as long as the
		// canary has pods, and the Service would flap between the two.
		return nil
	}

	if dynamicallyRollingBackToStable, currSelector := rolloututils.IsDynamicallyRollingBackToStable(c.rollout, c.newRS); dynamicallyRollingBackToStable {
		// User may have interrupted an update in order go back to stableRS, and is using dynamic
		// stable scaling. If that is the case, the stableRS might be undersized and if we blindly
		// switch service selector we could overwhelm stableRS pods.
		// If we get here, we detected that the canary service needs to be pointed back to
		// stable, but stable is not fully available. Skip the service switch for now.
		c.log.Infof("delaying fully promoted service switch of '%s' from %s to %s: ReplicaSet '%s' not fully available",
			c.rollout.Spec.Strategy.Canary.CanaryService, currSelector, replicasetutil.GetPodTemplateHash(c.newRS), c.newRS.Name)
		return nil
	}
	return c.newRS
}

// ensureSVCTargets updates the service with the given name to point to the given ReplicaSet,
// but only if that ReplicaSet has proper availability. There is still an edge case with this function if
// in the small window of time between a rollout being completed, and we try to update the service selector, we lose 100%
// of the pods availability. We will not switch service selector but still go and reconcile the traffic router, setting the
// stable weight to zero. This really only affects dynamic stable scale.
func (c *rolloutContext) ensureSVCTargets(svcName string, rs *appsv1.ReplicaSet, checkRsAvailability bool) error {
	planned, err := c.plannedServiceSwitch(svcName, rs, checkRsAvailability)
	if err != nil {
		return err
	}
	return c.carryOutServiceSwitch(planned)
}

// serviceSwitch is a switch of the selector of a Service that a pass has decided on: the Service, and the pod
// template hash it is to select.
type serviceSwitch struct {
	service *corev1.Service
	hash    string
}

// plannedServiceSwitch returns the switch of the Service with the given name to the given ReplicaSet when it is
// due now, and nil when the Service is to be left as it is: for no ReplicaSet or no name, and when the switch is
// not due (see serviceSwitchIsDue). It reads the Service and writes nothing.
func (c *rolloutContext) plannedServiceSwitch(svcName string, rs *appsv1.ReplicaSet, checkRsAvailability bool) (*serviceSwitch, error) {
	if rs == nil || svcName == "" {
		return nil, nil
	}
	svc, err := c.servicesLister.Services(c.rollout.Namespace).Get(svcName)
	if err != nil {
		return nil, err
	}
	if c.serviceSwitchIsDue(svc, rs, checkRsAvailability) {
		return &serviceSwitch{service: svc, hash: rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, nil
	}
	return nil, nil
}

// carryOutServiceSwitch makes the switch that was decided on, if there is one.
func (c *rolloutContext) carryOutServiceSwitch(planned *serviceSwitch) error {
	if planned == nil {
		return nil
	}
	return c.switchServiceSelector(planned.service, planned.hash, c.rollout)
}

// serviceSwitchIsDue says whether the Service is to be switched to the ReplicaSet now: it does not select the
// ReplicaSet yet, and, when the availability of the ReplicaSet is to be looked at, the ReplicaSet has what it
// takes: all its pods available for a Service that the Rollout does not manage yet, one pod for a Service that
// it manages.
func (c *rolloutContext) serviceSwitchIsDue(svc *corev1.Service, rs *appsv1.ReplicaSet, checkRsAvailability bool) bool {
	currSelector := svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]
	desiredSelector := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	logCtx := c.log.WithField(logutil.ServiceKey, svc.Name)

	if currSelector == desiredSelector {
		return false
	}
	if _, ok := svc.Annotations[v1alpha1.ManagedByRolloutsKey]; !ok {
		// This block will be entered only when adopting a service that already exists, because the current annotation
		// will be empty at that point. When we are adopting a service, we want to make sure that the replicaset is fully
		// available before we start routing traffic to it, so we do not overload it.
		// See PR: https://github.com/argoproj/argo-rollouts/pull/1777

		// ensure ReplicaSet is fully available, otherwise we will point the service to nothing or an underprovisioned ReplicaSet
		if checkRsAvailability && !replicasetutil.IsReplicaSetAvailable(rs) {
			logCtx.Infof("delaying service switch from %s to %s: ReplicaSet not fully available", currSelector, desiredSelector)
			return false
		}
		logCtx.Infof("adopting service %s", svc.Name)
	}

	// When we are at the end of a rollout we generally will have enough capacity to handle the traffic, so we do not
	// need to check the full availability of the ReplicaSet. We do still want to make sure we have at least one pod
	// available, so we do not point the service to nothing, but losing a pod or two should be tolerable to still switch service selectors.
	if checkRsAvailability && !replicasetutil.IsReplicaSetPartiallyAvailable(rs) {
		logCtx.Infof("delaying service switch from %s to %s: ReplicaSet has zero availability", currSelector, desiredSelector)
		return false
	}
	return true
}
