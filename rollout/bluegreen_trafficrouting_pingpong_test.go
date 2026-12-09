package rollout

import (
	"testing"
	"time"

	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// pingPongFixture: rs1 is stable, rs2 is the new, fully available ReplicaSet. Selectors are "rs1"/"rs2".
type pingPongFixture struct {
	f                           *fixture
	rs1Hash, rs2Hash            string
	pingSel, pongSel            string
	activeSel                   string
	live                        v1alpha1.PingPongType
	idleWeight                  *int32 // status.blueGreen.trafficWeights.canary.weight (idle ping-pong service)
	verifiedAgo                 time.Duration
	manualPromotion             bool
	promoting                   bool
	abort                       bool
	activeSvc, pingSvc, pongSvc *corev1.Service
}

func (b *pingPongFixture) context(t *testing.T) *rolloutContext {
	// these tests cover the --aws-verify-target-group path (DescribeTargetHealth / DescribeRules)
	defaults.SetVerifyTargetGroup(true)
	t.Cleanup(func() { defaults.SetVerifyTargetGroup(false) })
	r1 := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	r1.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
	// targets must be healthy for minReadySeconds before traffic moves to them
	r1.Spec.MinReadySeconds = 10
	if b.manualPromotion {
		r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)
	}
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)
	b.rs1Hash = rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	b.rs2Hash = rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	hash := map[string]string{"rs1": b.rs1Hash, "rs2": b.rs2Hash, "": ""}
	sel := func(s string) map[string]string {
		if s == "" {
			return map[string]string{}
		}
		return map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash[s]}
	}
	ips := func(s string) []string {
		if s == "" {
			return nil
		}
		return blueGreenFixtureIPs[s]
	}
	b.activeSvc = newService("active", 80, sel(b.activeSel), r2)
	previewSvc := newService("preview", 80, sel("rs2"), r2)
	b.pingSvc = newService("ping", 80, sel(b.pingSel), r2)
	b.pongSvc = newService("pong", 80, sel(b.pongSel), r2)

	r2 = updateBlueGreenRolloutStatus(r2, b.rs2Hash, hash[b.activeSel], b.rs1Hash, 6, 3, 6, 3, false, true, false)
	r2.Status.BlueGreen.ActivePingPong = b.live
	if b.idleWeight != nil {
		idle, live := "pong", "ping"
		if b.live == v1alpha1.PPPong {
			idle, live = "ping", "pong"
		}
		at := metav1.NewTime(time.Now().Add(-b.verifiedAgo))
		r2.Status.BlueGreen.Weights = &v1alpha1.TrafficWeights{
			Canary:   v1alpha1.WeightDestination{Weight: *b.idleWeight, ServiceName: idle},
			Stable:   v1alpha1.WeightDestination{Weight: 100 - *b.idleWeight, ServiceName: live},
			Verified: ptr.To(true),
		}
		r2.Status.BlueGreen.WeightsVerifiedAt = &at
	}
	if b.promoting {
		r2.Status.BlueGreen.PromotingPodTemplateHash = b.rs2Hash
	}
	r2.Status.Abort = b.abort

	f := newFixture(t)
	b.f = f
	// the real traffic router factory: the ALB reconciler writes the Ingress action and verifies on AWS
	f.fakeTrafficRouting = nil
	ing := newIngress("ingress", nil, nil)
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, newTargetGroupBinding("ping"), newTargetGroupBinding("pong"))
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, b.activeSvc, previewSvc, b.pingSvc, b.pongSvc, ing,
		newEndpoints("ping", ips(b.pingSel)...), newEndpoints("pong", ips(b.pongSel)...))
	f.kubeobjects = append(f.kubeobjects, fixturePods("rs1", b.rs1Hash)...)
	f.kubeobjects = append(f.kubeobjects, fixturePods("rs2", b.rs2Hash)...)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, b.activeSvc, previewSvc, b.pingSvc, b.pongSvc)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))
	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := ctrl.newRolloutContext(r2)
	assert.NoError(t, err)
	roCtx.blueGreenActiveSvc = b.activeSvc
	roCtx.blueGreenPreviewSvc = previewSvc
	roCtx.carryBlueGreenTrafficStatus()
	return roCtx
}

func pingPongSelector(t *testing.T, c *rolloutContext, name string) string {
	svc, err := c.servicesLister.Services(metav1.NamespaceDefault).Get(name)
	assert.NoError(t, err)
	return serviceutil.GetRolloutSelectorLabel(svc)
}

// A new version is registered in the idle ping-pong service only; the live ping-pong service keeps serving the stable version.
func TestBlueGreenPingPongRegistersNewVersionInIdleService(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1", "10.0.1.2", "10.0.1.3"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs1", activeSel: "rs1", manualPromotion: true,
		idleWeight: ptr.To[int32](0), verifiedAgo: time.Hour}
	c := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(c)
	assert.Equal(t, stageContinue, res.outcome)
	assert.NoError(t, res.err)
	assert.Equal(t, b.rs1Hash, pingPongSelector(t, c, "ping"), "live ping-pong service untouched")
	assert.Equal(t, b.rs2Hash, pingPongSelector(t, c, "pong"), "new version registered in the idle ping-pong service")
	assert.False(t, c.holdActiveServiceSwitch, "not promoted yet: nothing to hold")
}

// The idle ping-pong service's selector is never changed while it carries traffic.
func TestBlueGreenPingPongIdleNotRepointedWhileCarryingTraffic(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs1", activeSel: "rs1", manualPromotion: true,
		idleWeight: ptr.To[int32](100), verifiedAgo: time.Hour}
	c := b.context(t)
	defer b.f.Close()

	blueGreenStageTrafficToPreview(c)
	assert.Equal(t, b.rs1Hash, pingPongSelector(t, c, "pong"))
}

// On promotion the active switch is held, and no weight moves, until the idle ping-pong service is healthy.
func TestBlueGreenPingPongPromotionWaitsForIdleService(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs1", idleWeight: ptr.To[int32](0), verifiedAgo: time.Hour}
	c := b.context(t)
	defer b.f.Close()

	blueGreenStageTrafficToPreview(c)
	assert.True(t, c.holdActiveServiceSwitch)
	assert.Equal(t, v1alpha1.PPPing, c.livePingPong(), "ping/pong not swapped")
	assert.Equal(t, int32(0), c.blueGreenPreviewWeight())
	assert.Nil(t, c.newStatus.BlueGreen.TargetsHealthySince)
	assert.Equal(t, b.rs2Hash, c.newStatus.BlueGreen.PromotingPodTemplateHash)
}

// Healthy idle ping-pong service: the settle period starts, still no weight change.
func TestBlueGreenPingPongPromotionSettlesIdleService(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs1", idleWeight: ptr.To[int32](0), verifiedAgo: time.Hour}
	c := b.context(t)
	defer b.f.Close()

	blueGreenStageTrafficToPreview(c)
	assert.True(t, c.holdActiveServiceSwitch)
	assert.NotNil(t, c.newStatus.BlueGreen.TargetsHealthySince)
	assert.Equal(t, int32(0), c.blueGreenPreviewWeight())
}

// After the shift ping and pong swap roles; the load balancer weights are only re-expressed.
func TestBlueGreenPingPongSwap(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs1", idleWeight: ptr.To[int32](100), verifiedAgo: time.Minute}
	c := b.context(t)
	defer b.f.Close()
	at := c.newStatus.BlueGreen.WeightsVerifiedAt

	c.swapPingPong(b.pingSvc, b.pongSvc)
	assert.Equal(t, v1alpha1.PPPong, c.livePingPong())
	w := c.newStatus.BlueGreen.Weights
	assert.Equal(t, int32(0), w.Canary.Weight)
	assert.Equal(t, "ping", w.Canary.ServiceName)
	assert.Equal(t, "pong", w.Stable.ServiceName)
	assert.Equal(t, int32(100), w.Stable.Weight)
	assert.True(t, *w.Verified)
	assert.Equal(t, at, c.newStatus.BlueGreen.WeightsVerifiedAt, "traffic did not move again")
	assert.True(t, c.blueGreenTrafficShiftComplete(0))
}

// After the swap the new ReplicaSet is marked stable only once the weight on the new ping-pong service
// has propagated; the previous version stays registered in its service until it is scaled down.
func TestBlueGreenPingPongCompletesOnceTrafficPropagated(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1"))()
	for _, tc := range []struct {
		name string
		ago  time.Duration
		hold bool
	}{{"propagating", 5 * time.Second, true}, {"propagated", time.Hour, false}} {
		t.Run(tc.name, func(t *testing.T) {
			b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs2", live: v1alpha1.PPPong,
				idleWeight: ptr.To[int32](0), verifiedAgo: tc.ago}
			c := b.context(t)
			defer b.f.Close()

			assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
			res := blueGreenStageTrafficToActive(c)
			assert.NoError(t, res.err)
			assert.Equal(t, stageContinue, res.outcome, "post-promotion analysis keeps running")
			assert.Equal(t, tc.hold, c.holdBlueGreenCompletion)
			assert.Equal(t, b.rs1Hash, pingPongSelector(t, c, "ping"), "previous version stays registered")
		})
	}
}

// Abort after the swap (e.g. a failed postPromotionAnalysis): traffic goes back to the previous ping-pong
// service right away (no minReadySeconds wait - its targets never left), and the active service waits for it.
func TestBlueGreenPingPongAbortAfterSwapMovesTrafficBack(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1", "10.0.1.2", "10.0.1.3"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs2", live: v1alpha1.PPPong,
		idleWeight: ptr.To[int32](0), verifiedAgo: 30 * time.Second, abort: true}
	c := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(c)
	assert.NoError(t, res.err)
	assert.True(t, c.holdActiveServiceSwitch, "active service waits until the load balancer is back on the stable ping-pong service")
	assert.Nil(t, c.newStatus.BlueGreen.TargetsHealthySince, "no settle period on the way back")
	w := c.newStatus.BlueGreen.Weights
	assert.Equal(t, int32(100), w.Canary.Weight, "weight moved to the previous ping-pong service")
	assert.Equal(t, "ping", w.Canary.ServiceName)
	assert.True(t, c.blueGreenPingPongTrafficOnNewRS(), "aborted ReplicaSet must not be scaled down yet")

	res = blueGreenStageTrafficToActive(c)
	assert.NoError(t, res.err)
	assert.True(t, c.holdBlueGreenCompletion)
}

// The aborted ReplicaSet may be scaled down once the load balancer no longer sends it traffic.
func TestBlueGreenPingPongTrafficOnNewRS(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs2", activeSel: "rs1", live: v1alpha1.PPPing,
		idleWeight: ptr.To[int32](0), verifiedAgo: time.Hour, abort: true}
	c := b.context(t)
	defer b.f.Close()
	assert.False(t, c.blueGreenPingPongTrafficOnNewRS())
}

// Weights recorded for other services (e.g. the rollout ran in generic mode before pingPong was added)
// are re-applied to the ping-pong services instead of waiting forever for a verification that cannot pass.
func TestBlueGreenPingPongReappliesWeightsRecordedForOtherServices(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1", "10.0.1.2", "10.0.1.3"))()
	b := &pingPongFixture{pingSel: "rs1", pongSel: "rs1", activeSel: "rs1", live: v1alpha1.PPPing,
		idleWeight: ptr.To[int32](0), verifiedAgo: time.Hour}
	c := b.context(t)
	defer b.f.Close()
	c.newStatus.BlueGreen.Weights.Canary.ServiceName = "preview"
	c.newStatus.BlueGreen.Weights.Stable.ServiceName = "active"

	assert.Equal(t, stageContinue, blueGreenStageTrafficToPreview(c).outcome)
	res := blueGreenStageTrafficToActive(c)
	assert.NoError(t, res.err)
	w := c.newStatus.BlueGreen.Weights
	assert.Equal(t, []string{"ping", "pong"}, []string{w.Stable.ServiceName, w.Canary.ServiceName})
	ing, err := c.kubeclientset.ExtensionsV1beta1().Ingresses(metav1.NamespaceDefault).Get(t.Context(), "ingress", metav1.GetOptions{})
	assert.NoError(t, err)
	action := ing.Annotations["alb.ingress.kubernetes.io/actions.root"]
	assert.Contains(t, action, `"ServiceName":"ping"`)
	assert.Contains(t, action, `"ServiceName":"pong"`)
	assert.NotContains(t, action, `"ServiceName":"preview"`)
}
