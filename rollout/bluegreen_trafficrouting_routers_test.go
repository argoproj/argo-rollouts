package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	corev1 "k8s.io/api/core/v1"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	routermocks "github.com/argoproj/argo-rollouts/rollout/mocks"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
)

// pluginTrafficRouting is a blueGreen.trafficRouting served by a traffic router plugin.
func pluginTrafficRouting() *v1alpha1.RolloutTrafficRouting {
	return &v1alpha1.RolloutTrafficRouting{
		Plugins: map[string]json.RawMessage{"argoproj-labs/gatewayAPI": json.RawMessage(`{"httpRoute":"demo"}`)},
	}
}

// fakeRouter returns a traffic router that cannot verify weights (VerifyWeight returns nil), like the
// in-cluster routers (Istio, Nginx, SMI, ...), or one whose VerifyWeight returns verified.
func fakeRouter(verified *bool) *routermocks.TrafficRoutingReconciler {
	r := routermocks.TrafficRoutingReconciler{}
	r.On("Type").Return("fake")
	r.On("UpdateHash", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	r.On("SetWeight", mock.Anything, mock.Anything).Return(nil)
	r.On("VerifyWeight", mock.Anything).Return(verified, nil)
	return &r
}

// The same promotion sequence drives any traffic router: the "canary" (preview) service gets the
// weight only once its endpoints are the new pods and minReadySeconds passed, and the active service
// switches only after the weight was applied and propagated.
func TestBlueGreenTrafficRoutingWithAnyRouter(t *testing.T) {
	for _, tc := range []struct {
		name     string
		verified *bool
	}{{"router cannot verify (in-cluster proxy)", nil}, {"router verifies", ptr.To(true)}} {
		t.Run(tc.name, func(t *testing.T) {
			router := fakeRouter(tc.verified)
			b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", trafficRouting: pluginTrafficRouting(),
				fakeRouter: router, noTargetGroups: true, statusPromotingNewRS: true}
			c := b.context(t)
			defer b.f.Close()

			// endpoints are the new pods (no load balancer target group): minReadySeconds starts
			assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
			assert.True(t, c.holdActiveServiceSwitch)
			assert.NotNil(t, c.newStatus.BlueGreen.TargetsHealthySince)
			router.AssertNotCalled(t, "SetWeight", mock.Anything, mock.Anything)

			// minReadySeconds passed: weight moves to the preview service
			past := metav1.NewTime(time.Now().Add(-time.Minute))
			c.newStatus.BlueGreen.TargetsHealthySince = &past
			assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
			router.AssertCalled(t, "UpdateHash", b.rs2Hash, b.rs1Hash, mock.Anything)
			router.AssertCalled(t, "SetWeight", int32(100), mock.Anything)
			w := c.newStatus.BlueGreen.Weights
			assert.Equal(t, int32(100), w.Canary.Weight)
			assert.Equal(t, "preview", w.Canary.ServiceName)
			assert.Equal(t, tc.verified, w.Verified, "Verified is nil when no router can verify")
			assert.NotNil(t, c.newStatus.BlueGreen.WeightsVerifiedAt)
			assert.True(t, c.holdActiveServiceSwitch, "the new weight is still propagating")

			// propagated: the active service may switch
			c.newStatus.BlueGreen.WeightsVerifiedAt = &past
			assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
			assert.False(t, c.holdActiveServiceSwitch)
		})
	}
}

// A router that reports the weight as not applied holds the active service switch.
func TestBlueGreenTrafficRoutingWeightNotVerified(t *testing.T) {
	router := fakeRouter(ptr.To(false))
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", trafficRouting: pluginTrafficRouting(),
		fakeRouter: router, noTargetGroups: true, statusPromotingNewRS: true}
	c := b.context(t)
	defer b.f.Close()
	past := metav1.NewTime(time.Now().Add(-time.Minute))
	c.newStatus.BlueGreen.TargetsHealthySince = &past

	assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
	router.AssertCalled(t, "SetWeight", int32(100), mock.Anything)
	assert.True(t, c.holdActiveServiceSwitch)
	assert.Nil(t, c.newStatus.BlueGreen.WeightsVerifiedAt)
	assert.False(t, *c.newStatus.BlueGreen.Weights.Verified)
}

// Without a load balancer target group, "targets healthy" means the service's endpoints are the pods
// of the ReplicaSet its selector points to (an in-cluster proxy routes to the endpoints).
func TestBlueGreenTargetsHealthyWithoutTargetGroup(t *testing.T) {
	b := &blueGreenTrafficFixture{activeSelector: "rs2", previewSelector: "rs2", staleActiveEndpoints: true,
		trafficRouting: pluginTrafficRouting(), fakeRouter: fakeRouter(nil), noTargetGroups: true}
	c := b.context(t)
	defer b.f.Close()
	healthy, why, err := c.serviceTargetsHealthy(b.activeSvc)
	assert.NoError(t, err)
	assert.False(t, healthy, "active endpoints still list the previous pods")
	assert.Contains(t, why, "do not match")

	healthy, _, err = c.serviceTargetsHealthy(b.previewSvc)
	assert.NoError(t, err)
	assert.True(t, healthy)
}

// The routers are built from the ping-pong roles of the current reconcile, and the context's rollout
// is left untouched.
func TestNewBlueGreenTrafficReconcilersUsesCurrentPingPongRoles(t *testing.T) {
	r := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", ""))
	r.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{}
	r.Status.BlueGreen.ActivePingPong = v1alpha1.PPPing
	c := &rolloutContext{rollout: r}
	c.newStatus.BlueGreen.ActivePingPong = v1alpha1.PPPong // swapped in this reconcile
	var seen *v1alpha1.Rollout
	c.newTrafficRoutingReconciler = func(roCtx *rolloutContext) ([]trafficrouting.TrafficRoutingReconciler, error) {
		seen = roCtx.rollout
		return []trafficrouting.TrafficRoutingReconciler{fakeRouter(nil)}, nil
	}
	reconcilers, err := c.newBlueGreenTrafficReconcilers()
	assert.NoError(t, err)
	assert.Len(t, reconcilers, 1)
	assert.Equal(t, v1alpha1.PPPong, seen.Status.BlueGreen.ActivePingPong)
	stable, canary := trafficrouting.GetStableAndCanaryServices(seen, true)
	assert.Equal(t, []string{"foo-pong", "foo-ping"}, []string{stable, canary})
	assert.Same(t, r, c.rollout)
	assert.Equal(t, v1alpha1.PPPing, r.Status.BlueGreen.ActivePingPong, "persisted status is not modified")

	c.newTrafficRoutingReconciler = func(*rolloutContext) ([]trafficrouting.TrafficRoutingReconciler, error) { return nil, nil }
	_, err = c.newBlueGreenTrafficReconcilers()
	assert.Error(t, err, "no router available")
}

// An in-cluster router through the real factory: Nginx gets "stable" = activeService and "canary" =
// previewService from the shared helper and writes its canary Ingress for the preview service.
func TestBlueGreenNginxThroughFactory(t *testing.T) {
	r1 := newBlueGreenRollout("foo", 3, nil, "active", "preview")
	r1.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "stable-ingress"}}
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)
	rs1Hash, rs2Hash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey], rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	active := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1Hash}, r2)
	preview := newService("preview", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2Hash}, r2)
	stableIng := newIngress("stable-ingress", nil, nil)
	stableIng.Spec.Rules[0].HTTP.Paths[0].Backend = extensionsv1beta1.IngressBackend{ServiceName: "active", ServicePort: intstr.FromInt(80)}
	r2 = updateBlueGreenRolloutStatus(r2, rs2Hash, rs1Hash, rs1Hash, 6, 3, 6, 3, false, true, false)

	f := newFixture(t)
	defer f.Close()
	f.fakeTrafficRouting = nil
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, active, preview, stableIng)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, active, preview)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(stableIng))
	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	c, err := ctrl.newRolloutContext(r2)
	assert.NoError(t, err)
	c.blueGreenActiveSvc, c.blueGreenPreviewSvc = active, preview

	reconcilers, err := c.newBlueGreenTrafficReconcilers()
	assert.NoError(t, err)
	assert.Len(t, reconcilers, 1)
	assert.Equal(t, "Nginx", reconcilers[0].Type())
	assert.NoError(t, c.setBlueGreenRouterWeight(reconcilers, 100))

	canaryIng, err := c.kubeclientset.ExtensionsV1beta1().Ingresses(metav1.NamespaceDefault).Get(context.TODO(),
		ingressutil.GetCanaryIngressName("foo", "stable-ingress"), metav1.GetOptions{})
	assert.NoError(t, err)
	assert.Equal(t, "preview", canaryIng.Spec.Rules[0].HTTP.Paths[0].Backend.ServiceName)
	assert.Equal(t, "100", canaryIng.Annotations["nginx.ingress.kubernetes.io/canary-weight"])
}

// gateFixture: blue-green ping-pong rollout (explicit "ping"/"pong" services, a TargetGroupBinding named
// "pong"), pods of rs2 behind "pong", without --aws-verify-target-group.
type gateFixture struct {
	f        *fixture
	pods     func(hash string) []runtime.Object
	ingAnnot map[string]string
	events   []runtime.Object
	// extra builds additional objects once the ReplicaSet hashes and pod labels are known
	extra            func(rs1Hash, rs2Hash string, podLabels map[string]string) []runtime.Object
	rs1Hash, rs2Hash string
}

func (b *gateFixture) context(t *testing.T) (*rolloutContext, *corev1.Service) {
	defaults.SetVerifyTargetGroup(false)
	r1 := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", ""))
	r1.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)
	rs2Hash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	b.rs1Hash, b.rs2Hash = rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey], rs2Hash
	pong := newService("pong", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2Hash}, r2)
	active := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, r2)
	ing := newIngress("ingress", nil, nil)
	ing.Annotations = b.ingAnnot

	f := newFixture(t)
	b.f = f
	f.fakeTrafficRouting = nil // the real ALB reconciler (cannot verify without the flag)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, newTargetGroupBinding("pong"))
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, active, pong, ing)
	if b.pods != nil {
		f.kubeobjects = append(f.kubeobjects, b.pods(rs2Hash)...)
	}
	f.kubeobjects = append(f.kubeobjects, b.events...)
	if b.extra != nil {
		f.kubeobjects = append(f.kubeobjects, b.extra(b.rs1Hash, b.rs2Hash, r1.Spec.Selector.MatchLabels)...)
	}
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, active, pong)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))
	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := ctrl.newRolloutContext(r2)
	assert.NoError(t, err)
	return roCtx, pong
}

func gatedPods(gated bool, gateStatus corev1.ConditionStatus) func(string) []runtime.Object {
	return func(hash string) []runtime.Object {
		var out []runtime.Object
		for i := 0; i < 3; i++ {
			pod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("p%d", i), Namespace: metav1.NamespaceDefault,
					Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}},
				Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
			}
			if gated {
				gate := corev1.PodConditionType(lbcReadinessGatePrefix + "pong")
				pod.Spec.ReadinessGates = []corev1.PodReadinessGate{{ConditionType: gate}}
				pod.Status.Conditions = append(pod.Status.Conditions, corev1.PodCondition{Type: gate, Status: gateStatus})
			}
			out = append(out, pod)
		}
		return out
	}
}

func withFinishedPod(pods func(string) []runtime.Object) func(string) []runtime.Object {
	return func(hash string) []runtime.Object {
		finished := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "p-finished", Namespace: metav1.NamespaceDefault,
				Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}},
			Spec:   corev1.PodSpec{ReadinessGates: []corev1.PodReadinessGate{{ConditionType: lbcReadinessGatePrefix + "pong"}}},
			Status: corev1.PodStatus{Phase: corev1.PodSucceeded},
		}
		return append(pods(hash), finished)
	}
}

// Without --aws-verify-target-group, "targets healthy" = every pod carries the target group's
// readiness gate and the gate is True. With the flag the AWS path is used (see the other tests).
func TestBlueGreenTargetsReadyViaReadinessGates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pods    func(string) []runtime.Object
		healthy bool
		extra   time.Duration
	}{
		{"gated and healthy", gatedPods(true, corev1.ConditionTrue), true, 0},
		{"gated, not healthy yet", gatedPods(true, corev1.ConditionFalse), false, 0},
		// no gate (namespace not labelled, or webhook unavailable): Ready + health check time (5 s x 2)
		{"not gated", gatedPods(false, ""), true, 10 * time.Second},
		// a finished pod object left behind by a node shutdown (phase Succeeded) is not a target
		{"gated and healthy, plus a finished pod", withFinishedPod(gatedPods(true, corev1.ConditionTrue)), true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &gateFixture{pods: tc.pods, ingAnnot: map[string]string{
				"alb.ingress.kubernetes.io/healthcheck-interval-seconds": "5",
				"alb.ingress.kubernetes.io/healthy-threshold-count":      "2",
			}}
			c, pong := b.context(t)
			defer b.f.Close()
			healthy, why, err := c.serviceTargetsHealthy(pong) // flag off: readiness gate check
			assert.NoError(t, err)
			assert.Equal(t, tc.healthy, healthy, why)
			assert.Equal(t, tc.extra, c.blueGreenSettleExtra)
		})
	}
}

// Plain blue-green (no trafficRouting) gets a warning event when it switches an active service that is
// registered with IP targets in a load balancer target group; nothing else changes.
func TestWarnSelectorSwitchInTargetGroup(t *testing.T) {
	for _, tc := range []struct {
		name           string
		trafficRouting bool
		tgb            string
		warn           bool
	}{
		{"IP target group", false, "ip", true},
		{"instance target group", false, "instance", false},
		{"no target group", false, "", false},
		{"with trafficRouting", true, "ip", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newBlueGreenRollout("foo", 3, nil, "active", "preview")
			if tc.trafficRouting {
				r = withBlueGreenALB(r)
			}
			active := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc"}, r)
			f := newFixture(t)
			defer f.Close()
			f.rolloutLister = append(f.rolloutLister, r)
			f.objects = append(f.objects, r)
			if tc.tgb != "" {
				tgb := newTargetGroupBinding("active")
				assert.NoError(t, unstructuredSetTargetType(tgb.Object, tc.tgb))
				f.objects = append(f.objects, tgb)
			}
			ctrl, _, _ := f.newController(noResyncPeriodFunc)
			recorder := record.NewFakeEventRecorder()
			c := &rolloutContext{rollout: r, reconcilerBase: ctrl.reconcilerBase, log: logutil.WithRollout(r)}
			c.recorder = recorder
			c.warnSelectorSwitchInTargetGroup(active)
			reasons := recorder.Events()
			if tc.warn {
				assert.Contains(t, reasons, selectorSwitchInTargetGroupReason)
			} else {
				assert.NotContains(t, reasons, selectorSwitchInTargetGroupReason)
			}
		})
	}
}

func unstructuredSetTargetType(obj map[string]any, targetType string) error {
	spec, ok := obj["spec"].(map[string]any)
	if !ok {
		return fmt.Errorf("no spec")
	}
	spec["targetType"] = targetType
	return nil
}
