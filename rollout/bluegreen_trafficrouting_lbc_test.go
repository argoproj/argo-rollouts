package rollout

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/record"
)

func lbcEvent(uid, reason string, count int32, last time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "ingress." + uid, Namespace: metav1.NamespaceDefault, UID: types.UID(uid)},
		InvolvedObject: corev1.ObjectReference{Kind: "Ingress", Name: "ingress", Namespace: metav1.NamespaceDefault},
		Reason:         reason,
		Message:        reason + " message",
		Count:          count,
		LastTimestamp:  metav1.NewTime(last),
	}
}

// The Load Balancer Controller's events are only used with the ALB router without
// --aws-verify-target-group.
func TestUseLBCSignals(t *testing.T) {
	defer defaults.SetVerifyTargetGroup(false)
	alb := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	plugin := newBlueGreenRollout("foo", 3, nil, "active", "preview")
	plugin.Spec.Strategy.BlueGreen.TrafficRouting = pluginTrafficRouting()
	for _, flag := range []bool{false, true} {
		defaults.SetVerifyTargetGroup(flag)
		assert.Equal(t, !flag, (&rolloutContext{rollout: alb}).useLBCSignals(), "alb, flag=%v", flag)
		assert.False(t, (&rolloutContext{rollout: plugin}).useLBCSignals(), "plugin, flag=%v", flag)
	}
}

// Without the flag, a weight change counts as applied once the Load Balancer Controller's
// "SuccessfullyReconciled" event changed after it; a newer failure event means it was not applied.
func TestBlueGreenIngressWeightsApplied(t *testing.T) {
	setAt := time.Now().Add(-10 * time.Second)
	for _, tc := range []struct {
		name     string
		baseline []v1alpha1.LoadBalancerReconcileMark
		events   []runtime.Object
		applied  bool
	}{
		{"same event, same count", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, setAt.Add(time.Second))}, false},
		{"same event, count increased", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, []runtime.Object{lbcEvent("e1", lbcReconciledReason, 4, setAt.Add(time.Second))}, true},
		{"new event object", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, []runtime.Object{lbcEvent("e2", lbcReconciledReason, 1, setAt.Add(time.Second))}, true},
		{"only an older event", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress"}}, []runtime.Object{lbcEvent("e1", lbcReconciledReason, 1, setAt.Add(-time.Minute))}, false},
		{"failure after the change", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, []runtime.Object{
			lbcEvent("e1", lbcReconciledReason, 3, setAt.Add(-time.Minute)),
			lbcEvent("f1", "FailedDeployModel", 1, setAt.Add(2*time.Second))}, false},
		{"reconciled after an earlier failure", []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, []runtime.Object{
			lbcEvent("f1", "FailedDeployModel", 1, setAt.Add(time.Second)),
			lbcEvent("e1", lbcReconciledReason, 4, setAt.Add(3*time.Second))}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &gateFixture{events: tc.events}
			c, _ := b.context(t)
			defer b.f.Close()
			at := metav1.NewTime(setAt)
			c.newStatus.BlueGreen.WeightsSetAt = &at
			c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = tc.baseline
			applied, err := c.ingressWeightsApplied()
			assert.NoError(t, err)
			assert.Equal(t, tc.applied, applied)
		})
	}
}

// A weight change records the controller's baseline; the shift completes (with a warning that AWS did not
// verify it) once the Load Balancer Controller reconciled the Ingress.
func TestBlueGreenShiftTrafficWithoutAWS(t *testing.T) {
	b := &gateFixture{events: []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, time.Now().Add(-time.Hour))}}
	c, _ := b.context(t)
	defer b.f.Close()
	pingSvc := newService("ping", 80, nil, nil)
	pongSvc := newService("pong", 80, nil, nil)
	c.blueGreenRouteStable, c.blueGreenRouteCanary = pingSvc, pongSvc

	shifted, err := c.shiftBlueGreenTraffic(100)
	assert.NoError(t, err)
	assert.False(t, shifted, "not applied yet")
	assert.Equal(t, []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}, c.newStatus.BlueGreen.LoadBalancerReconcileBaseline)
	assert.NotNil(t, c.newStatus.BlueGreen.WeightsSetAt)
	assert.False(t, *c.newStatus.BlueGreen.Weights.Verified)

	// the Load Balancer Controller reconciles the Ingress
	ev := lbcEvent("e1", lbcReconciledReason, 4, time.Now())
	_, err = b.f.kubeclient.CoreV1().Events(metav1.NamespaceDefault).Update(t.Context(), ev, metav1.UpdateOptions{})
	assert.NoError(t, err)
	shifted, err = c.shiftBlueGreenTraffic(100)
	assert.NoError(t, err)
	assert.False(t, shifted, "applied, now waiting --traffic-routing-propagation-delay")
	assert.Nil(t, c.newStatus.BlueGreen.Weights.Verified, "applied, not verified on AWS")
	assert.NotNil(t, c.newStatus.BlueGreen.WeightsVerifiedAt)
	assert.Contains(t, c.recorder.(*record.FakeEventRecorder).Events(), weightsNotVerifiedOnAWSReason)

	old := metav1.NewTime(time.Now().Add(-time.Minute))
	c.newStatus.BlueGreen.WeightsVerifiedAt = &old
	shifted, err = c.shiftBlueGreenTraffic(100)
	assert.NoError(t, err)
	assert.True(t, shifted)
}

// If the namespace has readiness gate injection enabled but the new pods have no gate,
// the webhook missed them (e.g. the AWS Load Balancer Controller was down): hold the promotion and
// recreate the idle pods - never the live/stable ones - once they are older than 30 s.
func TestBlueGreenUngatedIdlePodsRecreated(t *testing.T) {
	for _, tc := range []struct {
		name     string
		age      time.Duration
		evicted  int
		labelled bool
		healthy  bool
	}{
		{"labelled namespace, pods old enough", time.Minute, 3, true, false},
		{"labelled namespace, pods just created", 5 * time.Second, 0, true, false},
		// label removed on purpose: no gates expected, fall back to the time-based wait
		{"namespace not labelled", time.Minute, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pod := func(name, hash string, labels map[string]string, gate string, age time.Duration) *corev1.Pod {
				l := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}
				for k, v := range labels {
					l[k] = v
				}
				p := &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault, Labels: l,
						CreationTimestamp: metav1.NewTime(time.Now().Add(-age))},
					Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
				}
				if gate != "" {
					p.Spec.ReadinessGates = []corev1.PodReadinessGate{{ConditionType: corev1.PodConditionType(lbcReadinessGatePrefix + gate)}}
					p.Status.Conditions = append(p.Status.Conditions, corev1.PodCondition{Type: corev1.PodConditionType(lbcReadinessGatePrefix + gate), Status: corev1.ConditionTrue})
				}
				return p
			}
			b := &gateFixture{extra: func(rs1, rs2 string, labels map[string]string) []runtime.Object {
				var out []runtime.Object
				if tc.labelled {
					out = append(out, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: metav1.NamespaceDefault,
						Labels: map[string]string{lbcReadinessGateNamespaceLabel: "enabled"}}})
				}
				for i := 0; i < 3; i++ {
					out = append(out, pod(fmt.Sprintf("live-%d", i), rs1, labels, "ping", time.Hour))
					out = append(out, pod(fmt.Sprintf("new-%d", i), rs2, labels, "", tc.age)) // missed by the webhook
				}
				return out
			}}
			c, pong := b.context(t)
			defer b.f.Close()
			ping := newService("ping", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: b.rs1Hash}, nil)
			c.blueGreenRouteStable, c.blueGreenRouteCanary = ping, pong
			at := metav1.NewTime(time.Now().Add(-time.Hour))
			c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 0}, Verified: ptr.To(true)}
			c.newStatus.BlueGreen.WeightsVerifiedAt = &at

			healthy, why, err := c.serviceTargetsHealthy(pong)
			assert.NoError(t, err)
			assert.Equal(t, tc.healthy, healthy, why)
			if !tc.healthy {
				assert.Contains(t, why, "uses readiness gates")
			}
			evictions := 0
			for _, a := range b.f.kubeclient.Actions() {
				if a.GetVerb() == "create" && a.GetResource().Resource == "pods" && a.GetSubresource() == "eviction" {
					evictions++
				}
			}
			assert.Equal(t, tc.evicted, evictions)
		})
	}
}

// A failure in the same second as a success means not applied; without a new event the latest
// successful reconcile is accepted after a timeout.
func TestBlueGreenIngressWeightsAppliedEdgeCases(t *testing.T) {
	base := []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}
	for _, tc := range []struct {
		name    string
		setAgo  time.Duration
		events  func(setAt time.Time) []runtime.Object
		applied bool
	}{
		{"success and failure in the same second", 10 * time.Second, func(setAt time.Time) []runtime.Object {
			at := setAt.Add(2 * time.Second).Truncate(time.Second)
			return []runtime.Object{lbcEvent("e2", lbcReconciledReason, 1, at), lbcEvent("f1", "FailedDeployModel", 1, at)}
		}, false},
		{"no new event yet", 10 * time.Second, func(setAt time.Time) []runtime.Object {
			return []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, setAt.Add(-time.Minute))}
		}, false},
		{"no new event after the timeout, latest reconcile succeeded", 2 * time.Minute, func(setAt time.Time) []runtime.Object {
			return []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, setAt.Add(-time.Minute))}
		}, true},
		{"no new event after the timeout, latest reconcile failed", 2 * time.Minute, func(setAt time.Time) []runtime.Object {
			return []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, setAt.Add(-2*time.Minute)), lbcEvent("f1", "FailedBuildModel", 1, setAt.Add(-time.Minute))}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setAt := time.Now().Add(-tc.setAgo)
			b := &gateFixture{events: tc.events(setAt)}
			c, _ := b.context(t)
			defer b.f.Close()
			at := metav1.NewTime(setAt)
			c.newStatus.BlueGreen.WeightsSetAt = &at
			c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = base
			applied, err := c.ingressWeightsApplied()
			assert.NoError(t, err)
			assert.Equal(t, tc.applied, applied)
		})
	}
}

// With the ALB router and a plugin that verifies its weights, the Ingress must still be reconciled.
func TestBlueGreenALBAcknowledgementRequiredWithVerifyingPlugin(t *testing.T) {
	b := &gateFixture{events: []runtime.Object{lbcEvent("e1", lbcReconciledReason, 3, time.Now().Add(-time.Hour))}}
	c, _ := b.context(t)
	defer b.f.Close()
	at := metav1.NewTime(time.Now().Add(-5 * time.Second))
	c.newStatus.BlueGreen.WeightsSetAt = &at
	c.newStatus.BlueGreen.LoadBalancerReconcileBaseline = []v1alpha1.LoadBalancerReconcileMark{{Kind: "Ingress", Name: "ingress", EventUID: "e1", Count: 3}}
	applied, verified, err := c.blueGreenWeightAppliedUnverified(100, ptr.To(true))
	assert.NoError(t, err)
	assert.False(t, applied, "the plugin's verification does not cover the ALB")
	assert.True(t, *verified)
}
