package rollout

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
	"github.com/argoproj/argo-rollouts/utils/weightutil"
)

// Blue-green traffic routing (spec.strategy.blueGreen.trafficRouting)
//
// Plain blue-green switches the active service selector. With a load balancer that registers pod IPs
// in a target group per service (AWS ALB or NLB in IP mode, GKE NEG), that deregisters the old pods and
// registers the new ones in the target group that serves all the traffic, so for a few seconds it can
// have no routable targets (HTTP 502/503).
//
// With trafficRouting the controller drives the same traffic routers and plugins as canary
// (spec.strategy.canary.trafficRouting), with "stable" = the active service and "canary" = the preview
// service (or the live and the idle ping-pong service, see bluegreen_trafficrouting_pingpong.go). It
// never moves traffic to a service whose targets are not healthy yet, and never switches the active
// service while it carries traffic:
//
//	steady state:   active 100 / preview 0
//	promotion:      preview targets healthy (+ minReadySeconds) -> preview 100 (verified, propagated)
//	                -> switch active selector -> active targets healthy -> active 100 -> mark stable
//	abort/rollback: active selector -> stable -> active targets healthy -> active 100

const blueGreenTrafficRequeueInterval = 5 * time.Second

// blueGreenTrafficRouting returns spec.strategy.blueGreen.trafficRouting, or nil.
func blueGreenTrafficRouting(ro *v1alpha1.Rollout) *v1alpha1.RolloutTrafficRouting {
	if ro.Spec.Strategy.BlueGreen == nil {
		return nil
	}
	return ro.Spec.Strategy.BlueGreen.TrafficRouting
}

// blueGreenWeightPropagation is how long a verified (or applied) weight change needs to reach every
// load balancer node before the controller relies on it.
func blueGreenWeightPropagation() time.Duration {
	return defaults.GetTrafficRoutingPropagationDelay()
}

// blueGreenTargetsSettle applies spec.minReadySeconds to load balancer target health: targets must
// have been healthy for that long before traffic is moved to them.
func blueGreenTargetsSettle(ro *v1alpha1.Rollout) time.Duration {
	return time.Duration(ro.Spec.MinReadySeconds) * time.Second
}

// blueGreenFullWeight is the weight that sends all traffic to the "canary" service.
func (c *rolloutContext) blueGreenFullWeight() int32 {
	return weightutil.MaxTrafficWeight(c.rollout)
}

// newBlueGreenTrafficReconcilers builds the traffic routers of blueGreen.trafficRouting with the same
// factory as canary. The routers resolve the "stable" and "canary" services with
// trafficrouting.GetStableAndCanaryServices, which reads status.blueGreen.activePingPong; they are
// built from a copy of the rollout with the ping-pong roles of this reconcile (newStatus), which differ
// from the persisted status right after ping and pong swapped.
func (c *rolloutContext) newBlueGreenTrafficReconcilers() ([]trafficrouting.TrafficRoutingReconciler, error) {
	view := c.rollout.DeepCopy()
	view.Status.BlueGreen.ActivePingPong = c.newStatus.BlueGreen.ActivePingPong
	orig := c.rollout
	c.rollout = view
	defer func() { c.rollout = orig }()
	reconcilers, err := c.newTrafficRoutingReconciler(c)
	if err != nil {
		return nil, err
	}
	if len(reconcilers) == 0 {
		return nil, fmt.Errorf("blueGreen.trafficRouting: no traffic router available")
	}
	return reconcilers, nil
}

// blueGreenRoute returns the services the traffic router sends to: the "stable" one (active service,
// or the live ping-pong service) and the "canary" one (preview service, or the idle ping-pong service).
func (c *rolloutContext) blueGreenRoute() (stable, canary *corev1.Service, stableName, canaryName string) {
	if c.blueGreenRouteStable != nil && c.blueGreenRouteCanary != nil {
		return c.blueGreenRouteStable, c.blueGreenRouteCanary, c.blueGreenRouteStable.Name, c.blueGreenRouteCanary.Name
	}
	bg := c.rollout.Spec.Strategy.BlueGreen
	return c.blueGreenActiveSvc, c.blueGreenPreviewSvc, bg.ActiveService, bg.PreviewService
}

// activeServiceSwitchPending mirrors the decision of reconcileActiveService: it returns the selector
// value the active service should point to and whether that differs from its current value.
func (c *rolloutContext) activeServiceSwitchPending(activeSvc *corev1.Service) (string, bool) {
	current := serviceutil.GetRolloutSelectorLabel(activeSvc)
	if c.haltProgress() != "" {
		return current, false
	}
	if !replicasetutil.ReadyForPause(c.rollout, c.newRS, c.allRSs) || !annotations.IsSaturated(c.rollout, c.newRS) {
		return current, false
	}
	target := c.desiredActiveServiceSelector(activeSvc)
	return target, target != "" && target != current
}

// blueGreenPreviewWeight returns the "canary" weight currently recorded in status.
func (c *rolloutContext) blueGreenPreviewWeight() int32 {
	if w := c.newStatus.BlueGreen.Weights; w != nil {
		return w.Canary.Weight
	}
	return 0
}

func (c *rolloutContext) setBlueGreenTrafficWeights(previewWeight int32, verified *bool) {
	stableSvc, canarySvc, stableName, canaryName := c.blueGreenRoute()
	c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{
		Canary: v1alpha1.WeightDestination{
			Weight:          previewWeight,
			ServiceName:     canaryName,
			PodTemplateHash: serviceutil.GetRolloutSelectorLabel(canarySvc),
		},
		Stable: v1alpha1.WeightDestination{
			Weight:          c.blueGreenFullWeight() - previewWeight,
			ServiceName:     stableName,
			PodTemplateHash: serviceutil.GetRolloutSelectorLabel(stableSvc),
		},
		Verified: verified,
	}
}

// waitTargetsSettled returns true once svc's targets have been healthy for minReadySeconds.
// TargetsHealthySince always refers to the destination traffic is about to be moved to; it is
// cleared whenever the weights change.
func (c *rolloutContext) waitTargetsSettled(svc *corev1.Service) (bool, error) {
	healthy, why, err := c.serviceTargetsHealthy(svc)
	if err != nil {
		return false, err
	}
	if !healthy {
		c.log.Infof("blue-green traffic routing: waiting for healthy targets: %s", why)
		c.newStatus.BlueGreen.TargetsHealthySince = nil
		c.enqueueRolloutAfter(c.rollout, blueGreenTrafficRequeueInterval)
		return false, nil
	}
	settle := blueGreenTargetsSettle(c.rollout) + c.blueGreenSettleExtra
	since := c.newStatus.BlueGreen.TargetsHealthySince
	if since != nil {
		// observed for an older ReplicaSet behind this service (e.g. a new revision replaced the preview)
		hash := serviceutil.GetRolloutSelectorLabel(svc)
		for _, rs := range c.allRSs {
			if rs != nil && rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] == hash && since.Time.Before(rs.CreationTimestamp.Time) {
				since = nil
			}
		}
	}
	if since == nil {
		now := metav1.Now()
		c.newStatus.BlueGreen.TargetsHealthySince = &now
		since = &now
	}
	if remaining := settle - time.Since(since.Time); remaining > 0 {
		c.log.Infof("blue-green traffic routing: targets of service '%s' healthy, waiting %s (minReadySeconds)", svc.Name, remaining.Round(time.Second))
		c.enqueueRolloutAfter(c.rollout, remaining)
		return false, nil
	}
	return true, nil
}

// setBlueGreenRouterWeight sets the "canary" weight on every traffic router.
func (c *rolloutContext) setBlueGreenRouterWeight(reconcilers []trafficrouting.TrafficRoutingReconciler, previewWeight int32) error {
	stableSvc, canarySvc, _, _ := c.blueGreenRoute()
	canaryHash, stableHash := serviceutil.GetRolloutSelectorLabel(canarySvc), serviceutil.GetRolloutSelectorLabel(stableSvc)
	for _, r := range reconcilers {
		// routers that route by pod template hash (e.g. Istio DestinationRule subsets) follow the services
		if err := r.UpdateHash(canaryHash, stableHash); err != nil {
			return err
		}
		if err := r.SetWeight(previewWeight); err != nil {
			return err
		}
	}
	return nil
}

// shiftBlueGreenTraffic sets the "canary" weight and returns true once every traffic router applied
// it and it has had the propagation delay to reach every load balancer node.
func (c *rolloutContext) shiftBlueGreenTraffic(previewWeight int32) (bool, error) {
	reconcilers, err := c.newBlueGreenTrafficReconcilers()
	if err != nil {
		return false, err
	}
	if c.blueGreenWeightsChange(previewWeight) {
		if err := c.beforeBlueGreenWeightChange(); err != nil {
			return false, err
		}
		// Record the attempted weight first: a router can apply it even if the call or the
		// verification fails, and the idle ping-pong service must then count as carrying traffic.
		c.setBlueGreenTrafficWeights(previewWeight, ptr.To(false))
		c.newStatus.BlueGreen.TargetsHealthySince = nil
		c.newStatus.BlueGreen.WeightsVerifiedAt = nil
		if err := c.setBlueGreenRouterWeight(reconcilers, previewWeight); err != nil {
			return false, c.persistAttemptedWeight(err)
		}
		c.log.Infof("blue-green traffic routing: set weights canary=%d stable=%d", previewWeight, c.blueGreenFullWeight()-previewWeight)
	} else if err := c.setBlueGreenRouterWeight(reconcilers, previewWeight); err != nil {
		// re-apply (routers only change their resources if they differ), e.g. after the routing object
		// was reset by hand or by a GitOps sync while the shift was in progress
		return false, c.persistAttemptedWeight(err)
	}
	applied, verified, err := c.verifyBlueGreenWeight(reconcilers, previewWeight)
	if err != nil {
		c.newStatus.BlueGreen.WeightsVerifiedAt = nil
		return false, c.persistAttemptedWeight(err)
	}
	if !applied {
		// not (or no longer) applied: the propagation delay starts again once it is
		c.newStatus.BlueGreen.WeightsVerifiedAt = nil
		c.log.Infof("blue-green traffic routing: waiting for the traffic router to apply weight %d", previewWeight)
		c.enqueueRolloutAfter(c.rollout, blueGreenTrafficRequeueInterval)
		return false, nil
	}
	c.setBlueGreenTrafficWeights(previewWeight, verified)
	// A load balancer API reflects a new weight before every load balancer node applies it. Do not rely
	// on the new weight (switch selectors / complete) before that.
	at := c.newStatus.BlueGreen.WeightsVerifiedAt
	if at == nil {
		now := metav1.Now()
		c.newStatus.BlueGreen.WeightsVerifiedAt = &now
		at = &now
	}
	if remaining := blueGreenWeightPropagation() - time.Since(at.Time); remaining > 0 {
		c.log.Infof("blue-green traffic routing: weight %d applied, waiting %s for it to propagate", previewWeight, remaining.Round(time.Second))
		c.enqueueRolloutAfter(c.rollout, remaining)
		return false, nil
	}
	return true, nil
}

// persistAttemptedWeight logs a traffic router error and requeues the rollout, so that the stage
// continues and the recorded weights (the attempted weight, not verified) are persisted.
func (c *rolloutContext) persistAttemptedWeight(err error) error {
	c.log.Warnf("blue-green traffic routing: %v", err)
	c.enqueueRolloutAfter(c.rollout, blueGreenTrafficRequeueInterval)
	return nil
}

// blueGreenWeightsChange reports whether setting previewWeight changes the recorded traffic split: a
// different weight, or different services (e.g. the rollout switched between generic and ping-pong mode).
func (c *rolloutContext) blueGreenWeightsChange(previewWeight int32) bool {
	w := c.newStatus.BlueGreen.Weights
	if w == nil || w.Canary.Weight != previewWeight {
		return true
	}
	_, _, stableName, canaryName := c.blueGreenRoute()
	return w.Canary.ServiceName != canaryName || w.Stable.ServiceName != stableName
}

// verifyBlueGreenWeight asks every traffic router whether it applied previewWeight. Routers that cannot
// verify weights (VerifyWeight returns nil) count as applied once SetWeight succeeded. verified is nil
// if no router could verify.
func (c *rolloutContext) verifyBlueGreenWeight(reconcilers []trafficrouting.TrafficRoutingReconciler, previewWeight int32) (applied bool, verified *bool, err error) {
	for _, r := range reconcilers {
		v, err := r.VerifyWeight(previewWeight)
		if err != nil {
			return false, nil, err
		}
		if v == nil {
			continue
		}
		if !*v {
			return false, ptr.To(false), nil
		}
		verified = ptr.To(true)
	}
	if verified == nil {
		return c.blueGreenWeightAppliedUnverified(previewWeight)
	}
	return true, verified, nil
}

// blueGreenWeightAppliedUnverified decides whether a weight that no traffic router can verify was
// applied: SetWeight succeeded.
func (c *rolloutContext) blueGreenWeightAppliedUnverified(_ int32) (bool, *bool, error) {
	return true, nil, nil
}

// beforeBlueGreenWeightChange runs before the weights are changed.
func (c *rolloutContext) beforeBlueGreenWeightChange() error {
	return nil
}

// blueGreenTrafficOnPreview reports whether the preview service may still receive traffic: its
// weight is not zero, or the shift back to the active service is not complete yet.
func (c *rolloutContext) blueGreenTrafficOnPreview() bool {
	if blueGreenTrafficRouting(c.rollout) == nil {
		return false
	}
	// also called outside the blue-green stages (e.g. the scaling-only reconcile)
	c.carryBlueGreenTrafficStatus()
	if blueGreenPingPong(c.rollout) != nil {
		return c.blueGreenPingPongTrafficOnNewRS()
	}
	return c.blueGreenPreviewWeight() != 0 || !c.blueGreenTrafficShiftComplete(0)
}

// blueGreenTrafficShiftComplete reports whether previewWeight is recorded, applied by the traffic
// routers and has had the propagation delay to reach every load balancer node.
func (c *rolloutContext) blueGreenTrafficShiftComplete(previewWeight int32) bool {
	w := c.newStatus.BlueGreen.Weights
	at := c.newStatus.BlueGreen.WeightsVerifiedAt
	return w != nil && w.Canary.Weight == previewWeight && at != nil && time.Since(at.Time) >= blueGreenWeightPropagation()
}

// carryBlueGreenTrafficStatus copies the persisted traffic routing status into newStatus, which is
// rebuilt on every reconcile.
func (c *rolloutContext) carryBlueGreenTrafficStatus() {
	if c.newStatus.BlueGreen.Weights == nil && c.rollout.Status.BlueGreen.Weights != nil {
		c.newStatus.BlueGreen.Weights = c.rollout.Status.BlueGreen.Weights.DeepCopy()
	}
	if c.newStatus.BlueGreen.TargetsHealthySince == nil && c.rollout.Status.BlueGreen.TargetsHealthySince != nil {
		since := *c.rollout.Status.BlueGreen.TargetsHealthySince
		c.newStatus.BlueGreen.TargetsHealthySince = &since
	}
	if c.newStatus.BlueGreen.WeightsVerifiedAt == nil && c.rollout.Status.BlueGreen.WeightsVerifiedAt != nil {
		at := *c.rollout.Status.BlueGreen.WeightsVerifiedAt
		c.newStatus.BlueGreen.WeightsVerifiedAt = &at
	}
	if c.newStatus.BlueGreen.ActivePingPong == "" {
		c.newStatus.BlueGreen.ActivePingPong = c.rollout.Status.BlueGreen.ActivePingPong
	}
	if c.newStatus.BlueGreen.PromotingPodTemplateHash == "" {
		promoting := c.rollout.Status.BlueGreen.PromotingPodTemplateHash
		// keep it only while it is still the promotion in progress
		if promoting != "" && c.newRS != nil &&
			promoting == c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] &&
			promoting != c.rollout.Status.StableRS && !c.rollout.Status.Abort {
			c.newStatus.BlueGreen.PromotingPodTemplateHash = promoting
		}
	}
	c.carryBlueGreenTrafficStatusExtra()
}

// carryBlueGreenTrafficStatusExtra carries status fields of optional traffic routing signals.
func (c *rolloutContext) carryBlueGreenTrafficStatusExtra() {}

// blueGreenPromotionInProgress returns true while an accepted promotion of the new ReplicaSet is
// being carried out by the traffic routing switch (see PromotingPodTemplateHash).
func (c *rolloutContext) blueGreenPromotionInProgress() bool {
	if blueGreenTrafficRouting(c.rollout) == nil || c.newRS == nil || c.rollout.Status.Abort {
		return false
	}
	promoting := c.newStatus.BlueGreen.PromotingPodTemplateHash
	return promoting != "" && promoting == c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
}

// blueGreenStageTrafficToPreview runs before the active service switch. When a switch is pending and
// the preview service already serves the target ReplicaSet, it moves traffic to the preview target
// group first and holds the active service switch until the ALB applied it.
func blueGreenStageTrafficToPreview(c *rolloutContext) stageResult {
	if blueGreenTrafficRouting(c.rollout) == nil {
		return stageResult{outcome: stageContinue}
	}
	c.carryBlueGreenTrafficStatus()
	if blueGreenPingPong(c.rollout) != nil {
		return blueGreenPingPongStageBeforeActive(c)
	}
	c.holdActiveServiceSwitch = false

	activeSvc, previewSvc := c.blueGreenActiveSvc, c.blueGreenPreviewSvc
	current := serviceutil.GetRolloutSelectorLabel(activeSvc)
	target, pending := c.activeServiceSwitchPending(activeSvc)
	if !pending || current == "" || previewSvc == nil {
		// nothing to switch, or the first deployment (no traffic to protect yet)
		return stageResult{outcome: stageContinue}
	}
	if serviceutil.GetRolloutSelectorLabel(previewSvc) != target {
		// e.g. abort/rollback to the stable ReplicaSet, which the preview service does not serve.
		// The active service is switched directly; if traffic is currently on the preview target
		// group it stays there until the active target group is healthy again (see
		// blueGreenStageTrafficToActive).
		return stageResult{outcome: stageContinue}
	}

	c.holdActiveServiceSwitch = true
	if c.newRS != nil && target == c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] {
		// remember that the promotion was accepted: the pause/promote signal is consumed by this
		// reconcile, but the active switch happens only after the traffic shift
		c.newStatus.BlueGreen.PromotingPodTemplateHash = target
	}
	if c.blueGreenPreviewWeight() < c.blueGreenFullWeight() {
		settled, err := c.waitTargetsSettled(previewSvc)
		if err != nil {
			return stageResult{outcome: stageStopNoStatus, err: err}
		}
		if !settled {
			return stageResult{outcome: stageContinue}
		}
	}
	shifted, err := c.shiftBlueGreenTraffic(c.blueGreenFullWeight())
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if shifted {
		c.log.Infof("blue-green traffic routing: traffic is on the preview service, switching active service to '%s'", target)
		c.holdActiveServiceSwitch = false
	}
	return stageResult{outcome: stageContinue}
}

// blueGreenStageTrafficToActive runs after the active service switch. While traffic is on the
// preview target group it waits for the active target group to become healthy and settled, moves
// traffic back, and blocks completion (stable promotion and old ReplicaSet scale-down) until the ALB
// applied the weight. In steady state it keeps the ingress action at active 100 / preview 0.
func blueGreenStageTrafficToActive(c *rolloutContext) stageResult {
	if blueGreenTrafficRouting(c.rollout) == nil {
		return stageResult{outcome: stageContinue}
	}
	if blueGreenPingPong(c.rollout) != nil {
		return blueGreenPingPongStageAfterActive(c)
	}
	activeSvc := c.blueGreenActiveSvc
	if c.blueGreenPreviewWeight() == 0 {
		if !c.blueGreenTrafficShiftComplete(0) || c.blueGreenWeightsChange(0) {
			// Either the first reconciles with traffic routing (create the forward action so that the
			// preview service gets its own warm target group, e.g. before the load balancer exists), or
			// the end of a promotion whose shift back to active is not yet verified and propagated.
			shifted, err := c.shiftBlueGreenTraffic(0)
			if err != nil {
				return stageResult{outcome: stageStopNoStatus, err: err}
			}
			if !shifted && serviceutil.GetRolloutSelectorLabel(activeSvc) != c.rollout.Status.StableRS {
				// a promotion is finishing: do not complete it before the ALB uses the active TG
				c.targetsVerified = ptr.To(false)
				return stageResult{outcome: stageStop}
			}
			return stageResult{outcome: stageContinue}
		}
		// steady state: keep the routers at active 100 / preview 0 (e.g. after a GitOps sync reset
		// them). Routers only patch their resources when they differ.
		if err := c.keepBlueGreenRouterWeight(0); err != nil {
			return stageResult{outcome: stageStopNoStatus, err: err}
		}
		return stageResult{outcome: stageContinue}
	}
	if _, pending := c.activeServiceSwitchPending(activeSvc); pending || c.holdActiveServiceSwitch {
		// traffic is on preview and the active switch has not happened yet
		c.targetsVerified = ptr.To(false)
		return stageResult{outcome: stageStop}
	}
	settled, err := c.waitTargetsSettled(activeSvc)
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if !settled {
		c.targetsVerified = ptr.To(false)
		return stageResult{outcome: stageStop}
	}
	shifted, err := c.shiftBlueGreenTraffic(0)
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if !shifted {
		c.targetsVerified = ptr.To(false)
		return stageResult{outcome: stageStop}
	}
	c.log.Infof("blue-green traffic routing: traffic is back on the active service")
	c.newStatus.BlueGreen.TargetsHealthySince = nil
	return stageResult{outcome: stageContinue}
}

// keepBlueGreenRouterWeight re-applies the recorded weight to every traffic router.
func (c *rolloutContext) keepBlueGreenRouterWeight(previewWeight int32) error {
	reconcilers, err := c.newBlueGreenTrafficReconcilers()
	if err != nil {
		return err
	}
	return c.setBlueGreenRouterWeight(reconcilers, previewWeight)
}
