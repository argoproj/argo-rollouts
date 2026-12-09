package rollout

import (
	"fmt"
	"testing"
	"time"

	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	routermocks "github.com/argoproj/argo-rollouts/rollout/mocks"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/aws/mocks"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

func withBlueGreenALB(r *v1alpha1.Rollout) *v1alpha1.Rollout {
	r.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		ALB: &v1alpha1.ALBTrafficRouting{Ingress: "ingress", ServicePort: 80, RootService: "root"},
	}
	return r
}

func targetHealth(state elbv2types.TargetHealthStateEnum, ips ...string) *elbv2.DescribeTargetHealthOutput {
	out := elbv2.DescribeTargetHealthOutput{}
	for _, ip := range ips {
		out.TargetHealthDescriptions = append(out.TargetHealthDescriptions, elbv2types.TargetHealthDescription{
			Target:       &elbv2types.TargetDescription{Id: ptr.To(ip), Port: ptr.To[int32](80)},
			TargetHealth: &elbv2types.TargetHealth{State: state},
		})
	}
	return &out
}

// blueGreenTrafficFixture builds a promotion-pending blue-green rollout with trafficRouting:
// rs1 is active/stable, rs2 is fully available behind the preview service.
type blueGreenTrafficFixture struct {
	f                      *fixture
	r2                     *v1alpha1.Rollout
	rs1Hash, rs2Hash       string
	activeSvc, previewSvc  *corev1.Service
	previewEp, activeEp    *corev1.Endpoints
	activeSelector         string
	previewSelector        string
	statusTrafficPreview   *int32
	statusTargetsHealthyAt *metav1.Time
	manualPromotion        bool
	statusPromotingNewRS   bool
	// the active Endpoints still list the rs1 pods (endpoints controller lagging a selector switch)
	staleActiveEndpoints bool
	// trafficRouting other than the default ALB one, served by fakeRouter (nil: the real factory)
	trafficRouting *v1alpha1.RolloutTrafficRouting
	fakeRouter     *routermocks.TrafficRoutingReconciler
	// no TargetGroupBindings: the services are not registered in a load balancer target group
	noTargetGroups bool
}

// pod IPs per ReplicaSet in the fixture
var blueGreenFixtureIPs = map[string][]string{
	"rs1": {"10.0.1.1", "10.0.1.2", "10.0.1.3"},
	"rs2": {"10.0.0.1", "10.0.0.2", "10.0.0.3"},
}

func fixturePods(rsName, hash string) []runtime.Object {
	var pods []runtime.Object
	for i, ip := range blueGreenFixtureIPs[rsName] {
		pods = append(pods, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("%s-%d", rsName, i),
				Namespace: metav1.NamespaceDefault,
				Labels:    map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash},
			},
			Status: corev1.PodStatus{PodIP: ip},
		})
	}
	return pods
}

func (b *blueGreenTrafficFixture) context(t *testing.T) *rolloutContext {
	// these tests cover the --aws-verify-target-group path (DescribeTargetHealth / DescribeRules)
	defaults.SetVerifyTargetGroup(true)
	t.Cleanup(func() { defaults.SetVerifyTargetGroup(false) })
	r1 := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	if b.trafficRouting != nil {
		r1.Spec.Strategy.BlueGreen.TrafficRouting = b.trafficRouting
	}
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
	pick := func(sel string) map[string]string {
		switch sel {
		case "rs1":
			return map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: b.rs1Hash}
		case "rs2":
			return map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: b.rs2Hash}
		}
		return map[string]string{}
	}
	b.activeSvc = newService("active", 80, pick(b.activeSelector), r2)
	b.previewSvc = newService("preview", 80, pick(b.previewSelector), r2)
	epIPs := func(sel string) []string {
		if ips, ok := blueGreenFixtureIPs[sel]; ok {
			return ips
		}
		return blueGreenFixtureIPs["rs2"]
	}
	b.previewEp = newEndpoints("preview", epIPs(b.previewSelector)...)
	activeEpSel := b.activeSelector
	if b.staleActiveEndpoints {
		activeEpSel = "rs1"
	}
	b.activeEp = newEndpoints("active", epIPs(activeEpSel)...)
	r2 = updateBlueGreenRolloutStatus(r2, b.rs2Hash, b.rs1Hash, b.rs1Hash, 6, 3, 6, 3, false, true, false)
	if b.statusTrafficPreview != nil {
		r2.Status.BlueGreen.Weights = &v1alpha1.TrafficWeights{
			Canary: v1alpha1.WeightDestination{Weight: *b.statusTrafficPreview, ServiceName: "preview"},
			Stable: v1alpha1.WeightDestination{Weight: 100 - *b.statusTrafficPreview, ServiceName: "active"},
		}
	}
	r2.Status.BlueGreen.TargetsHealthySince = b.statusTargetsHealthyAt
	if b.statusPromotingNewRS {
		r2.Status.BlueGreen.PromotingPodTemplateHash = b.rs2Hash
	}
	b.r2 = r2

	f := newFixture(t)
	b.f = f
	// the real traffic router factory: the ALB reconciler writes the Ingress action and verifies on AWS
	f.fakeTrafficRouting = b.fakeRouter
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	if !b.noTargetGroups {
		f.objects = append(f.objects, newTargetGroupBinding("preview"), newTargetGroupBinding("active"))
	}
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, b.activeSvc, b.previewSvc, b.previewEp, b.activeEp)
	f.kubeobjects = append(f.kubeobjects, fixturePods("rs1", b.rs1Hash)...)
	f.kubeobjects = append(f.kubeobjects, fixturePods("rs2", b.rs2Hash)...)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, b.activeSvc, b.previewSvc)
	ing := newIngress("ingress", nil, nil)
	f.kubeobjects = append(f.kubeobjects, ing)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))
	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := ctrl.newRolloutContext(r2)
	assert.NoError(t, err)
	roCtx.blueGreenActiveSvc = b.activeSvc
	roCtx.blueGreenPreviewSvc = b.previewSvc
	roCtx.carryBlueGreenTrafficStatus()
	return roCtx
}

func fakeTargetHealth(t *testing.T, out *elbv2.DescribeTargetHealthOutput) func() {
	fakeELB := mocks.ELBv2APIClient{}
	fakeELB.On("DescribeTargetHealth", mock.Anything, mock.Anything).Return(out, nil)
	aws.NewClient = aws.FakeNewClientFunc(&fakeELB)
	return func() { aws.NewClient = aws.DefaultNewClientFunc }
}

// minReadySeconds applies to load balancer target health.
func TestBlueGreenTargetsSettle(t *testing.T) {
	r := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	assert.Equal(t, time.Duration(0), blueGreenTargetsSettle(r))
	r.Spec.MinReadySeconds = 25
	assert.Equal(t, 25*time.Second, blueGreenTargetsSettle(r))
}

// The active switch is held while the preview target group is not healthy: traffic must never be
// moved to it, and the active target group must keep its targets.
func TestBlueGreenTrafficToPreviewHoldsSwitchWhilePreviewUnhealthy(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2"}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(roCtx)
	assert.Equal(t, stageContinue, res.outcome)
	assert.NoError(t, res.err)
	assert.True(t, roCtx.holdActiveServiceSwitch)
	assert.Nil(t, roCtx.newStatus.BlueGreen.TargetsHealthySince)
	assert.Equal(t, int32(0), roCtx.blueGreenPreviewWeight())

	// reconcileActiveService honours the hold
	assert.NoError(t, roCtx.reconcileActiveService(b.activeSvc))
	assert.Equal(t, b.rs1Hash, b.activeSvc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey])
}

// Once the preview targets are healthy, the controller starts the settle period but still holds.
func TestBlueGreenTrafficToPreviewStartsSettlePeriod(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2"}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(roCtx)
	assert.Equal(t, stageContinue, res.outcome)
	assert.True(t, roCtx.holdActiveServiceSwitch)
	assert.NotNil(t, roCtx.newStatus.BlueGreen.TargetsHealthySince)
	assert.Equal(t, int32(0), roCtx.blueGreenPreviewWeight())
}

// Rollback/abort to a ReplicaSet the preview service does not serve: no hold (nothing to pre-warm).
func TestBlueGreenTrafficToPreviewNoHoldWhenPreviewDoesNotServeTarget(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs1"}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(roCtx)
	assert.Equal(t, stageContinue, res.outcome)
	assert.False(t, roCtx.holdActiveServiceSwitch)
}

// First deployment: the active service selects nothing yet, so there is no traffic to protect.
func TestBlueGreenTrafficToPreviewNoHoldOnFirstDeployment(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1"))()
	b := &blueGreenTrafficFixture{activeSelector: "", previewSelector: "rs2"}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToPreview(roCtx)
	assert.Equal(t, stageContinue, res.outcome)
	assert.False(t, roCtx.holdActiveServiceSwitch)
}

// After the active switch, while traffic is still on the preview target group, completion (stable
// promotion, old ReplicaSet scale-down) is blocked until the active target group is healthy.
func TestBlueGreenTrafficToActiveBlocksCompletionWhileActiveUnhealthy(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs2", previewSelector: "rs2", statusTrafficPreview: ptr.To[int32](100)}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToActive(roCtx)
	assert.Equal(t, stageStop, res.outcome)
	assert.NoError(t, res.err)
	assert.False(t, roCtx.areTargetsVerified())
	assert.Equal(t, int32(100), roCtx.blueGreenPreviewWeight(), "traffic stays on preview")
	assert.Nil(t, roCtx.newStatus.BlueGreen.TargetsHealthySince)
}

// Healthy but still within the settle period: still blocked.
func TestBlueGreenTrafficToActiveWaitsForSettle(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.0.1", "10.0.0.2", "10.0.0.3"))()
	justNow := metav1.NewTime(time.Now().Add(-2 * time.Second))
	b := &blueGreenTrafficFixture{activeSelector: "rs2", previewSelector: "rs2",
		statusTrafficPreview: ptr.To[int32](100), statusTargetsHealthyAt: &justNow}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToActive(roCtx)
	assert.Equal(t, stageStop, res.outcome)
	assert.False(t, roCtx.areTargetsVerified())
	assert.Equal(t, justNow.Unix(), roCtx.newStatus.BlueGreen.TargetsHealthySince.Unix())
}

// Right after the active switch the Endpoints object can still list the previous pods, which are
// healthy in the active target group. That must not count as "active target group healthy": it
// would start the settle period (and could move traffic back) before the new pods are registered.
func TestBlueGreenTrafficToActiveIgnoresStaleEndpoints(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumHealthy, "10.0.1.1", "10.0.1.2", "10.0.1.3"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs2", previewSelector: "rs2",
		statusTrafficPreview: ptr.To[int32](100), staleActiveEndpoints: true}
	roCtx := b.context(t)
	defer b.f.Close()

	res := blueGreenStageTrafficToActive(roCtx)
	assert.Equal(t, stageStop, res.outcome)
	assert.NoError(t, res.err)
	assert.False(t, roCtx.areTargetsVerified())
	assert.Nil(t, roCtx.newStatus.BlueGreen.TargetsHealthySince, "settle period must not start")
	assert.Equal(t, int32(100), roCtx.blueGreenPreviewWeight(), "traffic stays on preview")
}

// Regression: with manual promotion, the promote signal (controllerPause + no pause condition) is
// consumed by the reconcile that holds the active switch. While the traffic-routed promotion is in
// progress the rollout must not be paused again and must keep targeting the new ReplicaSet.
func TestBlueGreenPromotionInProgressIsNotPausedAgain(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", manualPromotion: true, statusPromotingNewRS: true}
	roCtx := b.context(t)
	defer b.f.Close()
	// the user already promoted: no pause condition, and controllerPause was reset by a previous sync
	roCtx.rollout.Status.PauseConditions = nil
	roCtx.rollout.Status.ControllerPause = false

	assert.True(t, roCtx.blueGreenPromotionInProgress())
	roCtx.reconcileBlueGreenPause(b.activeSvc, b.previewSvc)
	assert.False(t, roCtx.pauseContext.HasAddPause(), "must not pause again during the traffic-routed promotion")
	assert.Equal(t, b.rs2Hash, roCtx.desiredActiveServiceSelector(b.activeSvc))

	target, pending := roCtx.activeServiceSwitchPending(b.activeSvc)
	assert.True(t, pending)
	assert.Equal(t, b.rs2Hash, target)
}

// The promotion marker is dropped once the new ReplicaSet is stable or the rollout is aborted.
func TestBlueGreenPromotionMarkerClearedOnAbort(t *testing.T) {
	defer fakeTargetHealth(t, targetHealth(elbv2types.TargetHealthStateEnumInitial, "10.0.0.1"))()
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", statusPromotingNewRS: true}
	roCtx := b.context(t)
	defer b.f.Close()
	roCtx.rollout.Status.Abort = true
	roCtx.newStatus.BlueGreen.PromotingPodTemplateHash = ""
	roCtx.carryBlueGreenTrafficStatus()
	assert.Empty(t, roCtx.newStatus.BlueGreen.PromotingPodTemplateHash)
	assert.False(t, roCtx.blueGreenPromotionInProgress())
}

// A weight shift counts as complete only once verified on the ALB and given time to propagate.
func TestBlueGreenTrafficShiftComplete(t *testing.T) {
	r := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	c := &rolloutContext{rollout: r}
	assert.False(t, c.blueGreenTrafficShiftComplete(0), "no weights recorded yet")

	c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 0}, Verified: ptr.To(false)}
	assert.False(t, c.blueGreenTrafficShiftComplete(0), "not verified")

	c.newStatus.BlueGreen.Weights.Verified = ptr.To(true)
	recent := metav1.NewTime(time.Now().Add(-5 * time.Second))
	c.newStatus.BlueGreen.WeightsVerifiedAt = &recent
	assert.False(t, c.blueGreenTrafficShiftComplete(0), "verified but still propagating (default 15s)")

	old := metav1.NewTime(time.Now().Add(-20 * time.Second))
	c.newStatus.BlueGreen.WeightsVerifiedAt = &old
	assert.True(t, c.blueGreenTrafficShiftComplete(0))
	assert.False(t, c.blueGreenTrafficShiftComplete(100), "different weight")

	defaults.SetTrafficRoutingPropagationDelay(0)
	defer defaults.SetTrafficRoutingPropagationDelay(defaults.DefaultTrafficRoutingPropagationDelay)
	c.newStatus.BlueGreen.WeightsVerifiedAt = &recent
	assert.True(t, c.blueGreenTrafficShiftComplete(0), "--traffic-routing-propagation-delay=0")
}

// After an abort with traffic on the preview target group, the preview ReplicaSet's abort
// scale-down delay must not start until traffic is back on the active target group.
func TestBlueGreenTrafficOnPreview(t *testing.T) {
	r := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	c := &rolloutContext{rollout: r}
	c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 100}, Verified: ptr.To(true)}
	assert.True(t, c.blueGreenTrafficOnPreview())

	old := metav1.NewTime(time.Now().Add(-time.Minute))
	c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 0}, Verified: ptr.To(true)}
	c.newStatus.BlueGreen.WeightsVerifiedAt = &old
	assert.False(t, c.blueGreenTrafficOnPreview())

	plain := newBlueGreenRollout("foo", 3, nil, "active", "preview")
	assert.False(t, (&rolloutContext{rollout: plain}).blueGreenTrafficOnPreview(), "no traffic routing")
}
