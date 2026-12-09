package rollout

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// managedFixture: rollout "foo" with blueGreen.trafficRouting.pingPong: {} (controller-managed ping and
// pong services "foo-ping"/"foo-pong"); rs1 stable and active, rs2 new.
type managedFixture struct {
	f                *fixture
	rs1Hash, rs2Hash string
	pingPong         *v1alpha1.PingPongSpec
	existing         []*corev1.Service
	ingressAction    string // alb.ingress.kubernetes.io/actions.root
	rs2Replicas      int32
	podLabels        map[string]string
}

const managedFixtureRolloutUID = "11111111-2222-3333-4444-555555555555"

// ownedByFoo is the controller reference of the fixture rollout.
func ownedByFoo() []metav1.OwnerReference {
	ro := &v1alpha1.Rollout{ObjectMeta: metav1.ObjectMeta{Name: "foo", UID: managedFixtureRolloutUID}}
	return []metav1.OwnerReference{*metav1.NewControllerRef(ro, controllerKind)}
}

// withHash is the rollout's pod selector plus rollouts-pod-template-hash.
func (b *managedFixture) withHash(hash string) map[string]string {
	sel := map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}
	for k, v := range b.podLabels {
		sel[k] = v
	}
	return sel
}

func (b *managedFixture) context(t *testing.T) (*rolloutContext, *corev1.Service) {
	r1 := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", ""))
	r1.Spec.Strategy.BlueGreen.PingPong = b.pingPong
	r1.UID = managedFixtureRolloutUID // ReplicaSets and services are owned via this UID
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, int(b.rs2Replicas), int(b.rs2Replicas))
	b.rs1Hash = rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	b.rs2Hash = rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	b.podLabels = map[string]string{}
	for k, v := range r1.Spec.Selector.MatchLabels {
		b.podLabels[k] = v
	}
	active := newService("active", 80, b.withHash(b.rs1Hash), r2)
	active.Spec.Type = corev1.ServiceTypeNodePort
	active.Spec.Ports = []corev1.ServicePort{{Name: "http", Protocol: "TCP", Port: 80, TargetPort: intstr.FromInt(8080), NodePort: 31000}}
	r2 = updateBlueGreenRolloutStatus(r2, "", b.rs1Hash, b.rs1Hash, 6, 3, 6, 3, false, true, false)

	f := newFixture(t)
	b.f = f
	ing := newIngress("ingress", nil, nil)
	if b.ingressAction != "" {
		ing.Annotations = map[string]string{"alb.ingress.kubernetes.io/actions.root": b.ingressAction}
	}
	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, active, ing)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)
	f.serviceLister = append(f.serviceLister, active)
	for _, svc := range b.existing {
		f.kubeobjects = append(f.kubeobjects, svc)
		f.serviceLister = append(f.serviceLister, svc)
	}
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))
	ctrl, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := ctrl.newRolloutContext(r2)
	assert.NoError(t, err)
	roCtx.blueGreenActiveSvc = active
	return roCtx, active
}

func getSvc(t *testing.T, f *fixture, name string) *corev1.Service {
	svc, err := f.kubeclient.CoreV1().Services(metav1.NamespaceDefault).Get(context.TODO(), name, metav1.GetOptions{})
	assert.NoError(t, err)
	return svc
}

// pingPong: {} creates <rollout>-ping and <rollout>-pong: owned by the rollout, ClusterIP, activeService's
// ports (without node ports) and selector, pinned to the live ReplicaSet from creation (never selecting
// every pod).
func TestBlueGreenManagedPingPongServicesCreated(t *testing.T) {
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, rs2Replicas: 0}
	c, _ := b.context(t)
	defer b.f.Close()

	created, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	assert.NoError(t, err)
	assert.True(t, created)
	for name, role := range map[string]string{"foo-ping": "ping", "foo-pong": "pong"} {
		svc := getSvc(t, b.f, name)
		assert.True(t, metav1.IsControlledBy(svc, c.rollout), "%s owned by the rollout", name)
		assert.Equal(t, role, svc.Labels[serviceutil.BlueGreenPingPongServiceLabel])
		assert.Equal(t, "foo", svc.Annotations[v1alpha1.ManagedByRolloutsKey])
		assert.Equal(t, corev1.ServiceTypeClusterIP, svc.Spec.Type)
		assert.Equal(t, b.withHash(b.rs1Hash), svc.Spec.Selector)
		assert.Equal(t, []corev1.ServicePort{{Name: "http", Protocol: "TCP", Port: 80, TargetPort: intstr.FromInt(8080)}}, svc.Spec.Ports)
	}
}

// Changes to activeService's ports and selector are followed; the pinned ReplicaSet is kept.
func TestBlueGreenManagedPingPongServicesSynced(t *testing.T) {
	ro := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", ""))
	stale := func(name, role, hash string) *corev1.Service {
		svc := newService(name, 81, map[string]string{"app": "old", v1alpha1.DefaultRolloutUniqueLabelKey: hash}, ro)
		svc.Labels = map[string]string{serviceutil.BlueGreenPingPongServiceLabel: role}
		return svc
	}
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}}
	c, _ := b.context(t)
	b.f.Close()
	// rebuild with existing, owned services (owner UID known only after the rollout object exists)
	ping, pong := stale("foo-ping", "ping", b.rs1Hash), stale("foo-pong", "pong", b.rs2Hash)
	for _, s := range []*corev1.Service{ping, pong} {
		s.OwnerReferences = ownedByFoo()
	}
	b2 := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, existing: []*corev1.Service{ping, pong}}
	c, _ = b2.context(t)
	defer b2.f.Close()

	created, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	assert.NoError(t, err)
	assert.False(t, created)
	got := getSvc(t, b2.f, "foo-pong")
	assert.Equal(t, b.withHash(b.rs2Hash), got.Spec.Selector, "selector follows activeService, pin kept")
	assert.Equal(t, int32(80), got.Spec.Ports[0].Port)
	assert.Equal(t, intstr.FromInt(8080), got.Spec.Ports[0].TargetPort)
	assert.Zero(t, got.Spec.Ports[0].NodePort)
}

// A service that this rollout already manages (formerly an explicit pingService) is adopted.
func TestBlueGreenManagedPingPongServiceAdopted(t *testing.T) {
	ro := withBlueGreenALB(newBlueGreenRollout("foo", 3, nil, "active", ""))
	prev := newService("foo-ping", 80, map[string]string{"app": "demo"}, ro) // managed-by annotation, no owner
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, existing: []*corev1.Service{prev}}
	c, _ := b.context(t)
	defer b.f.Close()

	_, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	assert.NoError(t, err)
	got := getSvc(t, b.f, "foo-ping")
	assert.True(t, metav1.IsControlledBy(got, c.rollout))
	assert.Equal(t, b.rs1Hash, serviceutil.GetRolloutSelectorLabel(got), "pinned on adoption")
}

// A Service with the managed name that this rollout does not manage is never touched.
func TestBlueGreenManagedPingPongServiceConflict(t *testing.T) {
	foreign := newService("foo-ping", 80, map[string]string{"app": "other"}, nil)
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, existing: []*corev1.Service{foreign}}
	c, _ := b.context(t)
	defer b.f.Close()

	_, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
	assert.ErrorContains(t, err, "not managed by this rollout")
	got := getSvc(t, b.f, "foo-ping")
	assert.Equal(t, map[string]string{"app": "other"}, got.Spec.Selector)
	assert.Empty(t, got.OwnerReferences)
}

// When the rollout stops using them (here: explicit services configured), owned ping/pong services are
// deleted - unless the Ingress action still forwards to them.
func TestBlueGreenManagedPingPongServicesDeleted(t *testing.T) {
	for _, tc := range []struct {
		name    string
		action  string
		deleted bool
	}{
		{"unreferenced", `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"ping","ServicePort":"80","Weight":100}]}}`, true},
		{"still in the Ingress action", `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"foo-ping","ServicePort":"80","Weight":100}]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}}
			c, _ := probe.context(t)
			probe.f.Close()
			owned := newService("foo-ping", 80, map[string]string{"app": "demo"}, c.rollout)
			owned.Labels = map[string]string{serviceutil.BlueGreenPingPongServiceLabel: "ping"}
			owned.OwnerReferences = ownedByFoo()
			b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"},
				existing: []*corev1.Service{owned}, ingressAction: tc.action}
			c, _ = b.context(t)
			defer b.f.Close()

			_, err := c.reconcileBlueGreenPingPongServices(c.blueGreenActiveSvc)
			assert.NoError(t, err)
			_, err = b.f.kubeclient.CoreV1().Services(metav1.NamespaceDefault).Get(context.TODO(), "foo-ping", metav1.GetOptions{})
			assert.Equal(t, tc.deleted, err != nil)
		})
	}
}

// The new version is registered in the idle ping-pong service before its ReplicaSet scales up (so its
// pods get the readiness gate of the idle target group), and the scale-up waits a moment.
func TestBlueGreenPingPongIdleServiceBeforeScaleUp(t *testing.T) {
	probe := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}}
	c, _ := probe.context(t)
	probe.f.Close()
	mk := func(name, role string) *corev1.Service {
		svc := newService(name, 80, probe.withHash(probe.rs1Hash), c.rollout)
		svc.Spec.Ports = []corev1.ServicePort{{Name: "http", Protocol: "TCP", Port: 80, TargetPort: intstr.FromInt(8080)}}
		svc.Labels = map[string]string{serviceutil.BlueGreenPingPongServiceLabel: role}
		svc.OwnerReferences = ownedByFoo()
		return svc
	}
	b := &managedFixture{pingPong: &v1alpha1.PingPongSpec{}, existing: []*corev1.Service{mk("foo-ping", "ping"), mk("foo-pong", "pong")}, rs2Replicas: 0}
	c, _ = b.context(t)
	defer b.f.Close()
	c.newStatus.BlueGreen.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 0}, Verified: ptr.To(true)}
	at := metav1.NewTime(time.Now().Add(-time.Hour))
	c.newStatus.BlueGreen.WeightsVerifiedAt = &at

	res := blueGreenStagePingPongServices(c)
	assert.NoError(t, res.err)
	assert.Equal(t, stageStop, res.outcome, "scale-up waits so the webhook sees the new selector")
	assert.Equal(t, b.rs2Hash, serviceutil.GetRolloutSelectorLabel(getSvc(t, b.f, "foo-pong")), "idle service selects the new ReplicaSet")
	assert.Equal(t, b.rs1Hash, serviceutil.GetRolloutSelectorLabel(getSvc(t, b.f, "foo-ping")), "live service untouched")
}

var _ runtime.Object = &corev1.Service{}
