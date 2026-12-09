package rollout

import (
	"context"
	"fmt"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/record"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// Target health for blue-green traffic routing
//
// Before traffic is moved to a service, every pod it selects must be a healthy target of the load
// balancer, not just Ready:
//
//   - The service is bound to load balancer target groups (an AWS Load Balancer Controller
//     TargetGroupBinding, created for an ALB/NLB Ingress, Gateway or Service):
//   - with --aws-verify-target-group: every endpoint is registered and healthy in every IP target
//     group (DescribeTargetHealth, the same read-only call as target group verification);
//   - without it: every pod carries the Load Balancer Controller readiness gate of each target group
//     (target-health.elbv2.k8s.aws/<binding>, injected in namespaces labelled
//     elbv2.k8s.aws/pod-readiness-gate-inject=enabled) and the gate is True. Pods without the gate
//     fall back to "Ready for the load balancer health check time", with a warning event.
//   - Otherwise (in-cluster proxies and meshes): the service's endpoints are the Ready pods of the
//     ReplicaSet its selector points to.
//
// spec.minReadySeconds then applies from the moment all targets were first seen healthy.

const (
	lbcReadinessGatePrefix          = "target-health.elbv2.k8s.aws/"
	readinessGateMissingReason      = "ReadinessGateMissing"
	defaultALBHealthCheckInterval   = 15
	defaultALBHealthyThresholdCount = 5
)

// blueGreenTargetGroupBindings returns the TargetGroupBindings of svc. Clusters without the
// TargetGroupBinding CRD have none.
func (c *rolloutContext) blueGreenTargetGroupBindings(svc *corev1.Service) ([]aws.TargetGroupBinding, error) {
	tgbs, err := aws.GetTargetGroupBindingsByService(context.TODO(), c.dynamicclientset, *svc)
	if err != nil && (k8serrors.IsNotFound(err) || meta.IsNoMatchError(err)) {
		return nil, nil
	}
	return tgbs, err
}

// serviceTargetsHealthy reports whether every pod selected by svc is a healthy target of the load
// balancer (see above).
func (c *rolloutContext) serviceTargetsHealthy(svc *corev1.Service) (bool, string, error) {
	c.blueGreenSettleExtra = 0
	tgbs, err := c.blueGreenTargetGroupBindings(svc)
	if err != nil {
		return false, "", err
	}
	if len(tgbs) == 0 {
		if tr := blueGreenTrafficRouting(c.rollout); tr != nil && tr.ALB != nil {
			// the AWS Load Balancer Controller has not created the target group for the Ingress yet
			return false, fmt.Sprintf("no TargetGroupBinding for service '%s' yet", svc.Name), nil
		}
		return c.serviceEndpointsReady(svc)
	}
	if !defaults.VerifyTargetGroup() {
		return c.serviceTargetsReadyViaGates(svc, tgbs)
	}
	ctx := context.TODO()
	endpoints, err := c.kubeclientset.CoreV1().Endpoints(svc.Namespace).Get(ctx, svc.Name, metav1.GetOptions{})
	if err != nil {
		return false, "", err
	}
	current, err := c.endpointsMatchSelector(ctx, svc, endpoints)
	if err != nil {
		return false, "", err
	}
	if !current {
		return false, fmt.Sprintf("endpoints of service '%s' do not match its selector yet", svc.Name), nil
	}
	awsClnt, err := aws.NewClient()
	if err != nil {
		return false, "", err
	}
	for _, tgb := range tgbs {
		res, err := aws.VerifyTargetGroupBinding(ctx, c.log, awsClnt, tgb, endpoints, svc)
		if err != nil {
			return false, "", err
		}
		if res == nil {
			if tgb.Spec.TargetType != nil && *tgb.Spec.TargetType == aws.TargetTypeIP {
				// an IP target group whose target port could not be resolved: fall back to its
				// readiness gates instead of treating it as healthy
				ok, why, err := c.serviceTargetsReadyViaGates(svc, []aws.TargetGroupBinding{tgb})
				if err != nil || !ok {
					return false, why, err
				}
			}
			// not an IP target group: nothing is (de)registered on a selector change
			continue
		}
		if !res.Healthy {
			return false, fmt.Sprintf("service '%s' target group %s: %d/%d endpoints registered, %d healthy",
				svc.Name, tgb.Spec.TargetGroupARN, res.EndpointsRegistered, res.EndpointsTotal, res.EndpointsHealthy), nil
		}
	}
	return true, "", nil
}

// serviceEndpointsReady reports whether svc has ready endpoints and all of them are pods of the
// ReplicaSet its selector points to (an in-cluster proxy routes to exactly those).
func (c *rolloutContext) serviceEndpointsReady(svc *corev1.Service) (bool, string, error) {
	ctx := context.TODO()
	endpoints, err := c.kubeclientset.CoreV1().Endpoints(svc.Namespace).Get(ctx, svc.Name, metav1.GetOptions{})
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return false, fmt.Sprintf("service '%s' has no endpoints yet", svc.Name), nil
		}
		return false, "", err
	}
	current, err := c.endpointsMatchSelector(ctx, svc, endpoints)
	if err != nil {
		return false, "", err
	}
	if !current {
		return false, fmt.Sprintf("endpoints of service '%s' do not match its selector yet", svc.Name), nil
	}
	return true, "", nil
}

// endpointsMatchSelector reports whether svc has ready endpoints and all of them belong to pods of
// the ReplicaSet its selector points to. Right after a selector switch the Endpoints object can
// still list the previous pods, which are registered and healthy in the target group; their health
// says nothing about the pods the target group is about to serve.
func (c *rolloutContext) endpointsMatchSelector(ctx context.Context, svc *corev1.Service, endpoints *corev1.Endpoints) (bool, error) {
	hash := serviceutil.GetRolloutSelectorLabel(svc)
	if hash == "" {
		return true, nil
	}
	pods, err := c.kubeclientset.CoreV1().Pods(svc.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.Set{v1alpha1.DefaultRolloutUniqueLabelKey: hash}.String(),
	})
	if err != nil {
		return false, err
	}
	ips := make(map[string]bool, len(pods.Items))
	for _, pod := range pods.Items {
		for _, ip := range pod.Status.PodIPs {
			ips[ip.IP] = true
		}
		if pod.Status.PodIP != "" {
			ips[pod.Status.PodIP] = true
		}
	}
	n := 0
	for _, subset := range endpoints.Subsets {
		for _, addr := range subset.Addresses {
			if !ips[addr.IP] {
				return false, nil
			}
			n++
		}
	}
	return n > 0, nil
}

// serviceTargetsReadyViaGates is the variant of serviceTargetsHealthy without AWS API calls.
func (c *rolloutContext) serviceTargetsReadyViaGates(svc *corev1.Service, tgbs []aws.TargetGroupBinding) (bool, string, error) {
	hash := serviceutil.GetRolloutSelectorLabel(svc)
	pods, err := c.kubeclientset.CoreV1().Pods(svc.Namespace).List(context.TODO(), metav1.ListOptions{
		LabelSelector: labels.Set{v1alpha1.DefaultRolloutUniqueLabelKey: hash}.String(),
	})
	if err != nil {
		return false, "", err
	}
	running := 0
	missingGate := ""
	var ungated []corev1.Pod
	for _, pod := range pods.Items {
		if pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			// terminating, or a finished pod object left behind (e.g. node shutdown): not a target
			continue
		}
		running++
		if !podConditionTrue(&pod, corev1.PodReady) {
			return false, fmt.Sprintf("pod '%s' of service '%s' is not ready", pod.Name, svc.Name), nil
		}
		for _, tgb := range tgbs {
			gate := corev1.PodConditionType(lbcReadinessGatePrefix + tgb.Name)
			if !podHasReadinessGate(&pod, gate) {
				missingGate = fmt.Sprintf("pod '%s' has no readiness gate %s", pod.Name, gate)
				ungated = append(ungated, pod)
				continue
			}
			if !podConditionTrue(&pod, gate) {
				return false, fmt.Sprintf("pod '%s' is not healthy in target group binding '%s' yet", pod.Name, tgb.Name), nil
			}
		}
	}
	if running == 0 {
		return false, fmt.Sprintf("service '%s' selects no running pods", svc.Name), nil
	}
	if missingGate != "" {
		if hold, why := c.holdForUngatedPods(svc, hash, ungated); hold {
			return false, fmt.Sprintf("%s: %s", missingGate, why), nil
		}
		// Ready but not gated: the target group health is unknown. Wait at least as long as the load
		// balancer needs to mark a new target healthy, on top of minReadySeconds.
		c.blueGreenSettleExtra = c.loadBalancerHealthCheckDuration()
		c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: readinessGateMissingReason},
			"%s (label namespace %s with elbv2.k8s.aws/pod-readiness-gate-inject=enabled, or run the controller with --aws-verify-target-group): waiting an extra %s instead of checking target health",
			missingGate, svc.Namespace, c.blueGreenSettleExtra)
	}
	return true, "", nil
}

// holdForUngatedPods decides whether pods without the readiness gate block the traffic shift. They
// don't: the caller falls back to a time-based wait.
func (c *rolloutContext) holdForUngatedPods(_ *corev1.Service, _ string, _ []corev1.Pod) (bool, string) {
	return false, ""
}

func podHasReadinessGate(pod *corev1.Pod, gate corev1.PodConditionType) bool {
	for _, g := range pod.Spec.ReadinessGates {
		if g.ConditionType == gate {
			return true
		}
	}
	return false
}

func podConditionTrue(pod *corev1.Pod, t corev1.PodConditionType) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == t {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

// loadBalancerHealthCheckDuration is the minimum time an ALB needs to mark a new target healthy, from
// the Ingress health check annotations (interval x healthy threshold; ALB defaults 15 s x 5).
// With several Ingresses it is the longest of them. An Ingress that cannot be read, or has no such
// annotations, counts with the ALB defaults.
func (c *rolloutContext) loadBalancerHealthCheckDuration() time.Duration {
	longest := time.Duration(0)
	for _, name := range c.blueGreenIngresses() {
		interval, threshold := defaultALBHealthCheckInterval, defaultALBHealthyThresholdCount
		if ing, err := c.ingressWrapper.GetCached(c.rollout.Namespace, name); err == nil {
			ann := ing.GetAnnotations()
			if v, err := strconv.Atoi(ann["alb.ingress.kubernetes.io/healthcheck-interval-seconds"]); err == nil && v > 0 {
				interval = v
			}
			if v, err := strconv.Atoi(ann["alb.ingress.kubernetes.io/healthy-threshold-count"]); err == nil && v > 0 {
				threshold = v
			}
		}
		longest = max(longest, time.Duration(interval*threshold)*time.Second)
	}
	if longest == 0 {
		longest = time.Duration(defaultALBHealthCheckInterval*defaultALBHealthyThresholdCount) * time.Second
	}
	return longest
}

// blueGreenIngresses returns the ALB Ingresses of blueGreen.trafficRouting.
func (c *rolloutContext) blueGreenIngresses() []string {
	tr := blueGreenTrafficRouting(c.rollout)
	if tr == nil || tr.ALB == nil {
		return nil
	}
	if len(tr.ALB.Ingresses) > 0 {
		return tr.ALB.Ingresses
	}
	return []string{tr.ALB.Ingress}
}
