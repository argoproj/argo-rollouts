package rollout

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	routermocks "github.com/argoproj/argo-rollouts/rollout/mocks"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// Services that are no longer used (explicit names now set) are not deleted automatically.
func TestBlueGreenExplicitPingPongServicesKept(t *testing.T) {
	probe := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}}
	c, _ := probe.context(t)
	probe.f.Close()
	owned := func(name, role string) *corev1.Service {
		svc := newService(name, 80, map[string]string{"app": "demo"}, c.rollout)
		svc.Labels = map[string]string{serviceutil.BlueGreenPingPongServiceLabel: role}
		svc.OwnerReferences = ownedByFoo()
		return svc
	}
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{PingService: "foo-ping", PongService: "foo-pong"},
		existing: []*corev1.Service{owned("foo-ping", "ping"), owned("foo-pong", "pong")}}
	c, _ = b.context(t)
	defer b.f.Close()

	_, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	assert.NoError(t, err)
	getSvc(t, b.f, "foo-ping")
	getSvc(t, b.f, "foo-pong")
}

// The attempted weight is recorded even if the router call or the verification fails, so the idle
// ping-pong service is not repointed while it may carry traffic.
func TestBlueGreenAttemptedWeightRecordedOnRouterError(t *testing.T) {
	for _, tc := range []struct {
		name              string
		setErr, verifyErr error
	}{{"SetWeight fails", errors.New("boom"), nil}, {"VerifyWeight fails", nil, errors.New("aws unavailable")}} {
		t.Run(tc.name, func(t *testing.T) {
			r := routermocks.TrafficRoutingReconciler{}
			r.On("Type").Return("fake")
			r.On("UpdateHash", mock.Anything, mock.Anything, mock.Anything).Return(nil)
			r.On("SetWeight", mock.Anything, mock.Anything).Return(tc.setErr)
			r.On("VerifyWeight", mock.Anything).Return(ptr.To(true), tc.verifyErr)
			b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", trafficRouting: pluginTrafficRouting(),
				fakeRouter: &r, noTargetGroups: true}
			c := b.context(t)
			defer b.f.Close()
			shifted, err := c.shiftBlueGreenTraffic(100)
			assert.NoError(t, err, "logged and retried, so the status is persisted")
			assert.False(t, shifted)
			assert.Equal(t, int32(100), c.newStatus.BlueGreen.Weights.Canary.Weight)
			assert.False(t, *c.newStatus.BlueGreen.Weights.Verified)
			assert.Nil(t, c.newStatus.BlueGreen.WeightsVerifiedAt)
		})
	}
}

// A weight that is no longer applied (e.g. reset by a GitOps sync) restarts the propagation delay.
func TestBlueGreenPropagationRestartsWhenWeightNotApplied(t *testing.T) {
	router := fakeRouter(ptr.To(false))
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", trafficRouting: pluginTrafficRouting(),
		fakeRouter: router, noTargetGroups: true, statusTrafficPreview: ptr.To[int32](100)}
	c := b.context(t)
	defer b.f.Close()
	old := metav1.NewTime(time.Now().Add(-time.Hour))
	c.newStatus.BlueGreen.WeightsVerifiedAt = &old
	shifted, err := c.shiftBlueGreenTraffic(100)
	assert.NoError(t, err)
	assert.False(t, shifted)
	assert.Nil(t, c.newStatus.BlueGreen.WeightsVerifiedAt)
	router.AssertCalled(t, "SetWeight", int32(100), mock.Anything)
}

// A target health observation made before the ReplicaSet behind the service existed does not count.
func TestBlueGreenTargetsHealthySinceIgnoresOlderObservation(t *testing.T) {
	b := &blueGreenTrafficFixture{activeSelector: "rs1", previewSelector: "rs2", trafficRouting: pluginTrafficRouting(),
		fakeRouter: fakeRouter(nil), noTargetGroups: true}
	c := b.context(t)
	defer b.f.Close()
	for _, rs := range c.allRSs {
		if rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] == b.rs2Hash {
			rs.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Minute))
		}
	}
	before := metav1.NewTime(time.Now().Add(-time.Hour))
	c.newStatus.BlueGreen.TargetsHealthySince = &before
	settled, err := c.waitTargetsSettled(b.previewSvc)
	assert.NoError(t, err)
	assert.False(t, settled, "minReadySeconds starts again for the new ReplicaSet")
	assert.True(t, c.newStatus.BlueGreen.TargetsHealthySince.After(before.Time))
}

// The health check wait without readiness gates is the longest of the Ingresses.
func TestLoadBalancerHealthCheckDurationLongestIngress(t *testing.T) {
	b := &gateFixture{ingAnnot: map[string]string{
		"alb.ingress.kubernetes.io/healthcheck-interval-seconds": "5",
		"alb.ingress.kubernetes.io/healthy-threshold-count":      "2",
	}}
	c, _ := b.context(t)
	defer b.f.Close()
	assert.Equal(t, 10*time.Second, c.loadBalancerHealthCheckDuration())
	c.rollout.Spec.Strategy.BlueGreen.TrafficRouting.ALB.Ingresses = []string{"ingress", "unreadable"}
	assert.Equal(t, 75*time.Second, c.loadBalancerHealthCheckDuration(), "an unreadable Ingress counts with the ALB defaults")
}

// The traffic status is carried for callers outside the blue-green stages (scaling-only reconcile).
func TestBlueGreenTrafficOnPreviewCarriesStatus(t *testing.T) {
	r := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", "preview"))
	r.Status.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 100}, Verified: ptr.To(true)}
	c := &rolloutContext{rollout: r}
	assert.True(t, c.blueGreenTrafficOnPreview())
}

// The readiness gate wait also holds on a reconcile that did not repoint the idle service itself.
func TestBlueGreenPingPongGateWaitHoldsForYoungReplicaSet(t *testing.T) {
	defaults.SetVerifyTargetGroup(false)
	probe := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}}
	c, _ := probe.context(t)
	probe.f.Close()
	mk := func(name, role, hash string) *corev1.Service {
		svc := newService(name, 80, probe.withHash(hash), c.rollout)
		svc.Labels = map[string]string{serviceutil.BlueGreenPingPongServiceLabel: role}
		svc.OwnerReferences = ownedByFoo()
		return svc
	}
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, rs2Replicas: 0}
	c, _ = b.context(t)
	b.f.Close()
	b2 := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, rs2Replicas: 0,
		existing: []*corev1.Service{mk("foo-ping", "ping", b.rs1Hash), mk("foo-pong", "pong", b.rs2Hash)}}
	c, _ = b2.context(t)
	defer b2.f.Close()
	c.newRS.CreationTimestamp = metav1.Now()
	res := blueGreenStagePingPongServices(c)
	assert.NoError(t, res.err)
	assert.Equal(t, stageStop, res.outcome, "idle service already selects the new ReplicaSet, which is younger than the delay")
}
