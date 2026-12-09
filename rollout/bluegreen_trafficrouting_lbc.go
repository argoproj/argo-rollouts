package rollout

import (
	"context"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/record"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// AWS Load Balancer Controller signals for blue-green traffic routing without AWS API calls
//
// Without --aws-verify-target-group the ALB router cannot verify weights on the load balancer. With
// the ALB router, the controller then also uses what the AWS Load Balancer Controller reports in
// Kubernetes:
//
//   - "weights applied": every Ingress has a "SuccessfullyReconciled" event newer than the
//     controller's weight change (compared with a baseline taken just before the change, since events
//     are deduplicated and second-resolution). "FailedDeployModel"/"FailedBuildModel" means not
//     applied. Then --traffic-routing-propagation-delay applies, and a warning event records that the
//     weights were not verified on the load balancer itself. Needs "list" on events.
//   - pods without the readiness gate in a namespace that has gate injection enabled (the Load Balancer
//     Controller's pod webhook was unavailable when they were created) block the traffic shift, and
//     idle pods among them are recreated so they get the gate. Needs "get" on namespaces; without it
//     the time-based fallback applies.

const (
	lbcReconciledReason            = "SuccessfullyReconciled"
	weightsNotVerifiedOnAWSReason  = "TrafficWeightsNotVerifiedOnAWS"
	weightsNotAppliedReason        = "TrafficWeightsNotApplied"
	lbcReadinessGateNamespaceLabel = "elbv2.k8s.aws/pod-readiness-gate-inject"
	// ungatedPodRecreateAge is how old an ungated pod must be before it is recreated, so that pods that
	// come back without the gate (webhook still unavailable) are not recreated in a tight loop.
	ungatedPodRecreateAge = 30 * time.Second
)

var lbcFailureReasons = map[string]bool{"FailedDeployModel": true, "FailedBuildModel": true}

// useLBCSignals reports whether the AWS Load Balancer Controller's Ingress events stand in for weight
// verification: ALB router, without --aws-verify-target-group.
func (c *rolloutContext) useLBCSignals() bool {
	tr := blueGreenTrafficRouting(c.rollout)
	return tr != nil && tr.ALB != nil && !defaults.VerifyTargetGroup()
}

// lbcEvents returns the AWS Load Balancer Controller events of an Ingress, newest first.
func (c *rolloutContext) lbcEvents(ingress string) ([]corev1.Event, error) {
	list, err := c.kubeclientset.CoreV1().Events(c.rollout.Namespace).List(context.TODO(), metav1.ListOptions{
		FieldSelector: fields.Set{"involvedObject.kind": "Ingress", "involvedObject.name": ingress}.String(),
	})
	if err != nil {
		return nil, err
	}
	evs := list.Items
	sort.SliceStable(evs, func(i, j int) bool { return eventTime(evs[i]).After(eventTime(evs[j])) })
	return evs, nil
}

func eventTime(e corev1.Event) time.Time {
	if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
		return e.Series.LastObservedTime.Time
	}
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	return e.EventTime.Time
}

func eventCount(e corev1.Event) int32 {
	if e.Series != nil {
		return e.Series.Count
	}
	return e.Count
}

// ingressReconcileMarks records the latest "SuccessfullyReconciled" event of each Ingress.
func (c *rolloutContext) ingressReconcileMarks() ([]v1alpha1.LoadBalancerReconcileMark, error) {
	var marks []v1alpha1.LoadBalancerReconcileMark
	for _, ing := range c.blueGreenIngresses() {
		evs, err := c.lbcEvents(ing)
		if err != nil {
			return nil, err
		}
		mark := v1alpha1.LoadBalancerReconcileMark{Kind: "Ingress", Name: ing}
		for _, e := range evs {
			if e.Reason == lbcReconciledReason {
				mark.EventUID, mark.Count = string(e.UID), eventCount(e)
				break
			}
		}
		marks = append(marks, mark)
	}
	return marks, nil
}

// beforeBlueGreenWeightChange remembers the Load Balancer Controller's last reconcile before the
// weights are changed.
func (c *rolloutContext) beforeBlueGreenWeightChange() error {
	c.newStatus.BlueGreen.WeightsSetAt = nil
	c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = nil
	if !c.useLBCSignals() {
		return nil
	}
	marks, err := c.ingressReconcileMarks()
	if err != nil {
		return err
	}
	now := metav1.Now()
	c.newStatus.BlueGreen.WeightsSetAt = &now
	c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = marks
	return nil
}

// blueGreenWeightAppliedUnverified completes the routers' verification (verified: nil if no router
// could verify). With the ALB router without --aws-verify-target-group, the ALB router cannot verify,
// so the AWS Load Balancer Controller must also have reconciled every Ingress since the change, even
// if another router (e.g. a plugin) verified its own weights.
func (c *rolloutContext) blueGreenWeightAppliedUnverified(previewWeight int32, verified *bool) (bool, *bool, error) {
	if !c.useLBCSignals() {
		return true, verified, nil
	}
	applied, err := c.ingressWeightsApplied()
	if err != nil || !applied {
		return false, verified, err
	}
	if c.newStatus.BlueGreen.WeightsVerifiedAt == nil {
		c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: weightsNotVerifiedOnAWSReason},
			"Weights canary=%d stable=%d were applied by the AWS Load Balancer Controller (Ingress reconciled) but not verified on the load balancer: run the controller with --aws-verify-target-group to verify them",
			previewWeight, c.blueGreenFullWeight()-previewWeight)
	}
	return true, verified, nil
}

// ingressWeightsApplied reports whether the AWS Load Balancer Controller reconciled every Ingress after
// the last weight change: its "SuccessfullyReconciled" event changed since the recorded baseline (new
// event object, or a higher count) and is not older than the change. A newer failure event means the
// change was not applied.
func (c *rolloutContext) ingressWeightsApplied() (bool, error) {
	setAt := c.newStatus.BlueGreen.WeightsSetAt
	if setAt == nil {
		return false, nil
	}
	base := map[string]v1alpha1.LoadBalancerReconcileMark{}
	for _, m := range c.newStatus.BlueGreen.LoadBalancerReconcileBaseline {
		base[m.Name] = m
	}
	since := setAt.Time.Truncate(time.Second)
	for _, ing := range c.blueGreenIngresses() {
		evs, err := c.lbcEvents(ing)
		if err != nil {
			return false, err
		}
		applied := false
		for _, e := range evs {
			if eventTime(e).Before(since) {
				break // older than the weight change
			}
			if lbcFailureReasons[e.Reason] {
				c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: weightsNotAppliedReason},
					"AWS Load Balancer Controller could not apply Ingress '%s': %s", ing, e.Message)
				return false, nil
			}
			if e.Reason != lbcReconciledReason {
				continue
			}
			if failedAt(evs, eventTime(e)) {
				// a failure in the same second as the success: the order is unknown, assume not applied
				return false, nil
			}
			b, ok := base[ing]
			if !ok || b.EventUID == "" || string(e.UID) != b.EventUID || eventCount(e) > b.Count {
				applied = true
			}
			break
		}
		if !applied && time.Since(setAt.Time) > lbcAcknowledgeTimeout && latestReconcileSucceeded(evs) {
			// No new event: the Ingress may already have had these weights (e.g. the change was written
			// in a reconcile whose status was not persisted), so the controller had nothing to reconcile.
			// Its latest reconcile succeeded, so accept it.
			c.log.Infof("blue-green traffic routing: no new AWS Load Balancer Controller event for Ingress '%s' within %s; its latest reconcile succeeded", ing, lbcAcknowledgeTimeout)
			applied = true
		}
		if !applied {
			return false, nil
		}
	}
	return true, nil
}

// lbcAcknowledgeTimeout is how long to wait for a new "SuccessfullyReconciled" event after a weight
// change before accepting the latest successful reconcile.
const lbcAcknowledgeTimeout = time.Minute

// failedAt reports whether evs has a failure event at time t.
func failedAt(evs []corev1.Event, t time.Time) bool {
	for _, e := range evs {
		if lbcFailureReasons[e.Reason] && eventTime(e).Equal(t) {
			return true
		}
	}
	return false
}

// latestReconcileSucceeded reports whether the newest reconcile event (success or failure) is a success.
func latestReconcileSucceeded(evs []corev1.Event) bool {
	for _, e := range evs {
		if lbcFailureReasons[e.Reason] {
			return false
		}
		if e.Reason == lbcReconciledReason {
			return true
		}
	}
	return false
}

// carryBlueGreenTrafficStatusExtra carries the Load Balancer Controller baseline.
func (c *rolloutContext) carryBlueGreenTrafficStatusExtra() {
	if c.newStatus.BlueGreen.WeightsSetAt == nil && c.rollout.Status.BlueGreen.WeightsSetAt != nil {
		at := *c.rollout.Status.BlueGreen.WeightsSetAt
		c.newStatus.BlueGreen.WeightsSetAt = &at
	}
	if c.newStatus.BlueGreen.LoadBalancerReconcileBaseline == nil && c.rollout.Status.BlueGreen.LoadBalancerReconcileBaseline != nil {
		c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = append([]v1alpha1.LoadBalancerReconcileMark(nil), c.rollout.Status.BlueGreen.LoadBalancerReconcileBaseline...)
	}
}

// readinessGatesInUse reports whether the namespace has readiness gate injection enabled. If the
// namespace cannot be read (e.g. no RBAC for namespaces), it reports false: ungated pods then fall back
// to the time-based wait instead of being recreated.
func (c *rolloutContext) readinessGatesInUse(namespace string) bool {
	ns, err := c.kubeclientset.CoreV1().Namespaces().Get(context.TODO(), namespace, metav1.GetOptions{})
	if err != nil {
		c.log.Debugf("blue-green traffic routing: cannot read namespace %s: %v", namespace, err)
		return false
	}
	return ns.Labels[lbcReadinessGateNamespaceLabel] == "enabled"
}

// holdForUngatedPods decides whether pods without the readiness gate block the traffic shift. In a
// namespace that uses readiness gates the webhook missed them (typically: the AWS Load Balancer
// Controller was unavailable when they were created), so their registration and health are unknown: do
// not move traffic to them, and recreate them if they carry no traffic so they get the gate.
func (c *rolloutContext) holdForUngatedPods(svc *corev1.Service, hash string, ungated []corev1.Pod) (bool, string) {
	if !c.readinessGatesInUse(svc.Namespace) {
		return false, ""
	}
	c.recreateUngatedIdlePods(svc, hash, ungated)
	return true, "although namespace " + svc.Namespace + " uses readiness gates (webhook unavailable when it was created?)"
}

// recreateUngatedIdlePods evicts pods without the readiness gate, but only pods of the idle ping-pong
// service's new ReplicaSet while that service carries no traffic (never the stable or live version).
func (c *rolloutContext) recreateUngatedIdlePods(svc *corev1.Service, hash string, pods []corev1.Pod) {
	if c.blueGreenRouteCanary == nil || svc.Name != c.blueGreenRouteCanary.Name || hash == "" ||
		hash == c.rollout.Status.StableRS || hash == serviceutil.GetRolloutSelectorLabel(c.blueGreenRouteStable) ||
		!c.idlePingPongCarriesNoTraffic() {
		return
	}
	for _, pod := range pods {
		if time.Since(pod.CreationTimestamp.Time) < ungatedPodRecreateAge {
			continue
		}
		err := c.kubeclientset.CoreV1().Pods(pod.Namespace).Evict(context.TODO(), &policy.Eviction{
			ObjectMeta: metav1.ObjectMeta{Name: pod.Name, Namespace: pod.Namespace},
		})
		if err != nil {
			c.log.Warnf("blue-green traffic routing: could not recreate pod '%s' without readiness gate: %v", pod.Name, err)
			continue
		}
		c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: readinessGateMissingReason},
			"Recreating pod '%s' of idle service '%s': it has no readiness gate (AWS Load Balancer Controller webhook unavailable when it was created?)", pod.Name, svc.Name)
	}
}
