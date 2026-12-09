package rollout

import (
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// Blue-green traffic routing with ping-pong services (spec.strategy.blueGreen.pingPong)
//
// The traffic router sends to the ping and the pong service, each with its own load balancer target
// group. A new version is only ever registered in the idle one of the two (weight 0). A promotion moves
// the weight to it and ping and pong swap roles; the previous version stays registered in its service
// (weight 0) until it is scaled down, so moving traffic back never registers targets. activeService
// and previewService keep their blue-green meaning for in-cluster clients and are not used by the
// traffic router.
//
//	steady state:  live service -> stable RS (weight 100); idle service -> previous RS (scaled down) or stable RS
//	update:        idle service -> new RS (registers while it carries no traffic)
//	promotion:     idle targets healthy (+ minReadySeconds) -> idle 100 (applied, propagated) -> swap ping/pong
//	               -> activeService -> new RS -> postPromotionAnalysis (abort -> weight back to the previous service)
//	complete:      new RS stable; previous RS scaled down after scaleDownDelaySeconds (its target group
//	               empties). An undo before that moves the weight back without registering targets.

func blueGreenPingPong(ro *v1alpha1.Rollout) *v1alpha1.PingPongSpec {
	bg := ro.Spec.Strategy.BlueGreen
	if bg == nil || bg.TrafficRouting == nil {
		return nil
	}
	return bg.PingPong
}

func otherPingPong(p v1alpha1.PingPongType) v1alpha1.PingPongType {
	if p == v1alpha1.PPPong {
		return v1alpha1.PPPing
	}
	return v1alpha1.PPPong
}

// livePingPong is the ping-pong service that receives the load balancer traffic.
func (c *rolloutContext) livePingPong() v1alpha1.PingPongType {
	if c.newStatus.BlueGreen.ActivePingPong == v1alpha1.PPPong {
		return v1alpha1.PPPong
	}
	return v1alpha1.PPPing
}

func (c *rolloutContext) pingPongServiceName(p v1alpha1.PingPongType) string {
	ping, pong, _ := serviceutil.BlueGreenPingPongServiceNames(c.rollout)
	if p == v1alpha1.PPPong {
		return pong
	}
	return ping
}

// getPingPongServices returns the live and the idle ping-pong service service.
func (c *rolloutContext) getPingPongServices() (*corev1.Service, *corev1.Service, error) {
	live, err := c.servicesLister.Services(c.rollout.Namespace).Get(c.pingPongServiceName(c.livePingPong()))
	if err != nil {
		return nil, nil, err
	}
	idle, err := c.servicesLister.Services(c.rollout.Namespace).Get(c.pingPongServiceName(otherPingPong(c.livePingPong())))
	if err != nil {
		return nil, nil, err
	}
	return live, idle, nil
}

// idlePingPongCarriesNoTraffic reports whether the idle ping-pong service has weight 0 on the load
// balancer (and that weight has propagated), i.e. its selector can be changed without affecting requests.
func (c *rolloutContext) idlePingPongCarriesNoTraffic() bool {
	if c.newStatus.BlueGreen.Weights == nil {
		// the forward action was never written: the ALB does not send anything to ping or pong yet
		return true
	}
	return c.blueGreenPreviewWeight() == 0 && c.blueGreenTrafficShiftComplete(0)
}

// blueGreenPingPongTrafficOnNewRS reports whether the new ReplicaSet may still receive load balancer
// traffic: it is in the live ping-pong service, or the weight is not (yet) fully back on the live ping-pong service.
func (c *rolloutContext) blueGreenPingPongTrafficOnNewRS() bool {
	if c.newRS == nil {
		return false
	}
	newHash := c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	live, idle, err := c.getPingPongServices()
	if err != nil {
		return true // be conservative: do not scale down
	}
	if serviceutil.GetRolloutSelectorLabel(live) == newHash {
		return true
	}
	return serviceutil.GetRolloutSelectorLabel(idle) == newHash && !c.idlePingPongCarriesNoTraffic()
}

// swapPingPong records that the idle ping-pong service now receives the traffic. The weights on the load
// balancer do not change: they are re-expressed relative to the new live service (live 100 / idle 0).
func (c *rolloutContext) swapPingPong(live, idle *corev1.Service) {
	c.newStatus.BlueGreen.ActivePingPong = otherPingPong(c.livePingPong())
	c.blueGreenRouteStable, c.blueGreenRouteCanary = idle, live
	verifiedAt := c.newStatus.BlueGreen.WeightsVerifiedAt
	var verified *bool
	if w := c.newStatus.BlueGreen.Weights; w != nil {
		verified = w.Verified
	}
	c.setBlueGreenTrafficWeights(0, verified)
	c.newStatus.BlueGreen.WeightsVerifiedAt = verifiedAt
	c.newStatus.BlueGreen.TargetsHealthySince = nil
}

// pinAndPreparePingPong pins ping and pong to a ReplicaSet if they have none, and registers a new
// version in the idle ping-pong service (only while it carries no traffic, and unless it is the only one
// holding the ReplicaSet the load balancer is about to move to). It returns the resulting selectors, the
// ReplicaSet the active service selects or is about to select, and whether the idle service was changed.
func (c *rolloutContext) pinAndPreparePingPong(live, idle *corev1.Service) (liveHash, idleHash, target string, pending, prepared bool, err error) {
	newHash := c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	stable := c.rollout.Status.StableRS
	liveHash = serviceutil.GetRolloutSelectorLabel(live)
	idleHash = serviceutil.GetRolloutSelectorLabel(idle)

	// first deployment (or adoption): pin both ping and pong to a ReplicaSet
	if liveHash == "" {
		liveHash = stable
		if liveHash == "" {
			liveHash = newHash
		}
		if err = c.switchServiceSelector(live, liveHash, c.rollout); err != nil {
			return
		}
	}
	if idleHash == "" {
		idleHash = liveHash
		if err = c.switchServiceSelector(idle, idleHash, c.rollout); err != nil {
			return
		}
	}

	activeSvc := c.blueGreenActiveSvc
	target, pending = c.activeServiceSwitchPending(activeSvc)
	if !pending {
		target = serviceutil.GetRolloutSelectorLabel(activeSvc)
	}

	idleNeededForTarget := target == idleHash && target != liveHash
	if newHash != liveHash && newHash != idleHash && !idleNeededForTarget && !c.rollout.Status.Abort &&
		c.haltProgress() == "" && c.idlePingPongCarriesNoTraffic() {
		c.log.Infof("blue-green traffic routing: registering new ReplicaSet '%s' in idle ping-pong service '%s'", newHash, idle.Name)
		if err = c.switchServiceSelector(idle, newHash, c.rollout); err != nil {
			return
		}
		idleHash = newHash
		prepared = true
		c.newStatus.BlueGreen.TargetsHealthySince = nil
	}
	return
}

// blueGreenPingPongStageBeforeActive runs before the active service switch. It keeps ping and pong
// pinned to a ReplicaSet, prepares a new version in the idle ping-pong service, and - before the
// active service is switched - moves the load balancer traffic to the ping-pong service that holds the
// ReplicaSet the active service is about to select (the new one on promotion, the stable one on abort).
func blueGreenPingPongStageBeforeActive(c *rolloutContext) stageResult {
	c.holdActiveServiceSwitch = false
	live, idle, err := c.getPingPongServices()
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	c.blueGreenRouteStable, c.blueGreenRouteCanary = live, idle
	if c.newRS == nil {
		return stageResult{outcome: stageContinue}
	}
	stable := c.rollout.Status.StableRS
	liveHash, idleHash, target, pending, _, err := c.pinAndPreparePingPong(live, idle)
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	newHash := c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	if target == "" || target == liveHash {
		// the load balancer serves what the active service selects (or will select). If the weight is
		// not fully on the live ping-pong service (abort before ping and pong were swapped), move it back.
		if c.newStatus.BlueGreen.Weights != nil && !c.blueGreenTrafficShiftComplete(0) {
			if _, err := c.shiftBlueGreenTraffic(0); err != nil {
				return stageResult{outcome: stageStopNoStatus, err: err}
			}
		}
		return stageResult{outcome: stageContinue}
	}

	// the active service is about to select a ReplicaSet the live ping-pong service does not serve
	c.holdActiveServiceSwitch = pending
	if idleHash != target {
		// neither ping nor pong serves it yet (e.g. edited by hand): register it in the idle service first
		if c.idlePingPongCarriesNoTraffic() {
			if err := c.switchServiceSelector(idle, target, c.rollout); err != nil {
				return stageResult{outcome: stageStopNoStatus, err: err}
			}
			c.newStatus.BlueGreen.TargetsHealthySince = nil
		}
		c.enqueueRolloutAfter(c.rollout, blueGreenTrafficRequeueInterval)
		return stageResult{outcome: stageContinue}
	}
	if target == newHash && target != stable {
		c.newStatus.BlueGreen.PromotingPodTemplateHash = target
	}
	if c.blueGreenPreviewWeight() < c.blueGreenFullWeight() {
		if target == stable && stable != "" {
			// back to the stable ReplicaSet: its pods stayed registered (and health checked by every
			// load balancer node) in that ping-pong service, so no settle period is needed
			healthy, why, err := c.serviceTargetsHealthy(idle)
			if err != nil {
				return stageResult{outcome: stageStopNoStatus, err: err}
			}
			if !healthy {
				c.log.Infof("blue-green traffic routing: waiting for healthy targets: %s", why)
				c.enqueueRolloutAfter(c.rollout, blueGreenTrafficRequeueInterval)
				return stageResult{outcome: stageContinue}
			}
			if c.blueGreenSettleExtra > 0 {
				// pods without readiness gate: their target health is unknown, so apply the timed wait
				settled, err := c.waitTargetsSettled(idle)
				if err != nil {
					return stageResult{outcome: stageStopNoStatus, err: err}
				}
				if !settled {
					return stageResult{outcome: stageContinue}
				}
			}
		} else {
			settled, err := c.waitTargetsSettled(idle)
			if err != nil {
				return stageResult{outcome: stageStopNoStatus, err: err}
			}
			if !settled {
				return stageResult{outcome: stageContinue}
			}
		}
	}
	shifted, err := c.shiftBlueGreenTraffic(c.blueGreenFullWeight())
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if !shifted {
		return stageResult{outcome: stageContinue}
	}
	c.log.Infof("blue-green traffic routing: traffic is on ping-pong service '%s' (ReplicaSet '%s'); '%s' keeps '%s' registered with weight 0",
		idle.Name, target, live.Name, liveHash)
	c.swapPingPong(live, idle)
	c.holdActiveServiceSwitch = false
	return stageResult{outcome: stageContinue}
}

// blueGreenPingPongStageAfterActive runs after the active service switch. It keeps the traffic routers
// at live 100 / idle 0, and holds completion while a shift is in progress. Once it completes, the
// previous version stays registered in the idle service until it is scaled down: an abort during
// postPromotionAnalysis, or an undo within scaleDownDelaySeconds, moves the weight back to it.
func blueGreenPingPongStageAfterActive(c *rolloutContext) stageResult {
	if c.blueGreenRouteStable == nil || c.newRS == nil {
		return stageResult{outcome: stageContinue}
	}
	stable := c.rollout.Status.StableRS
	if c.blueGreenPreviewWeight() != 0 {
		// traffic is (partly) on the idle ping-pong service: a shift is in progress
		c.holdBlueGreenCompletion = true
		return stageResult{outcome: stageContinue}
	}
	if !c.blueGreenTrafficShiftComplete(0) || c.blueGreenWeightsChange(0) {
		// first reconciles: set the weights and verify them, a shift back is propagating, or the recorded
		// weights refer to other services (e.g. the rollout switched from generic to ping-pong mode)
		shifted, err := c.shiftBlueGreenTraffic(0)
		if err != nil {
			return stageResult{outcome: stageStopNoStatus, err: err}
		}
		if !shifted && stable != "" {
			c.holdBlueGreenCompletion = true
		}
		return stageResult{outcome: stageContinue}
	}
	if err := c.keepBlueGreenRouterWeight(0); err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	return stageResult{outcome: stageContinue}
}

// pingPongGateInjectionDelay is how long the controller waits after pointing the idle ping-pong service
// at a new ReplicaSet before scaling that ReplicaSet up, so that the AWS Load Balancer Controller's pod
// webhook sees the new selector and injects the readiness gate of the idle target group.
const pingPongGateInjectionDelay = 2 * time.Second

// blueGreenStagePingPongServices runs before the ReplicaSets are scaled. With
// blueGreen.pingPong it creates and syncs the controller-managed ping and pong services,
// and points the idle one at the new ReplicaSet before that ReplicaSet has pods.
func blueGreenStagePingPongServices(c *rolloutContext) stageResult {
	if c.rollout.Spec.Strategy.BlueGreen == nil {
		return stageResult{outcome: stageContinue}
	}
	created, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if blueGreenPingPong(c.rollout) == nil || c.newRS == nil {
		return stageResult{outcome: stageContinue}
	}
	if created {
		// let the services lister see the new service(s) before the traffic routing stages use them
		c.enqueueRolloutAfter(c.rollout, time.Second)
		return stageResult{outcome: stageStop}
	}
	live, idle, err := c.getPingPongServices()
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	_, _, _, _, prepared, err := c.pinAndPreparePingPong(live, idle)
	if err != nil {
		return stageResult{outcome: stageStopNoStatus, err: err}
	}
	if c.newRS.Spec.Replicas != nil && *c.newRS.Spec.Replicas == 0 {
		// Wait on the pass that pointed the idle service at the new ReplicaSet, and also while the
		// ReplicaSet is younger than the delay, in case another event triggers a reconcile right after
		// that pass. Pods created without the gate fall back to the timed health check.
		wait := time.Duration(0)
		if prepared {
			wait = pingPongGateInjectionDelay
		} else if serviceutil.GetRolloutSelectorLabel(idle) == c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] {
			wait = pingPongGateInjectionDelay - time.Since(c.newRS.CreationTimestamp.Time)
		}
		if wait > 0 {
			c.log.Infof("blue-green traffic routing: waiting %s before scaling up '%s' so its pods get the readiness gate of service '%s'",
				wait.Round(time.Millisecond), c.newRS.Name, idle.Name)
			c.enqueueRolloutAfter(c.rollout, wait)
			return stageResult{outcome: stageStop}
		}
	}
	return stageResult{outcome: stageContinue}
}
