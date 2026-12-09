package trafficrouting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

const PING_SVC = "ping-service"
const PONG_SVC = "pong-service"

func fakeRollout(stableSvc, canarySvc string, pingPong *v1alpha1.PingPongSpec, stableIng string, port int32) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					PingPong:      pingPong,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						ALB: &v1alpha1.ALBTrafficRouting{
							Ingress:     stableIng,
							ServicePort: port,
						},
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualService: &v1alpha1.IstioVirtualService{
								Name: "istio-vsvc",
							},
							DestinationRule: &v1alpha1.IstioDestinationRule{
								Name:             "istio-destrule",
								CanarySubsetName: "canary",
								StableSubsetName: "stable",
							},
						},
					},
				},
			},
		},
	}
}

func TestGetStableAndCanaryServices(t *testing.T) {
	// Rollout has no pingPong
	rollout := fakeRollout("stable-service", "canary-service", nil, "stable-ingress", 443)

	stableService, canaryService := GetStableAndCanaryServices(rollout, true)
	assert.Equal(t, "stable-service", stableService)
	assert.Equal(t, "canary-service", canaryService)

	stableService, canaryService = GetStableAndCanaryServices(rollout, false)
	assert.Equal(t, "stable-service", stableService)
	assert.Equal(t, "canary-service", canaryService)

	// Rollout has pingPong and stable/canary
	pp := &v1alpha1.PingPongSpec{PingService: PING_SVC, PongService: PONG_SVC}
	rollout = fakeRollout("stable-service", "canary-service", pp, "stable-ingress", 443)

	stableService, canaryService = GetStableAndCanaryServices(rollout, true)
	assert.Equal(t, PONG_SVC, stableService)
	assert.Equal(t, PING_SVC, canaryService)

	stableService, canaryService = GetStableAndCanaryServices(rollout, false)
	assert.Equal(t, "stable-service", stableService)
	assert.Equal(t, "canary-service", canaryService)

	// Rollout has pingPong, no stable/canary
	rollout = fakeRollout("", "", pp, "stable-ingress", 443)

	stableService, canaryService = GetStableAndCanaryServices(rollout, true)
	assert.Equal(t, PONG_SVC, stableService)
	assert.Equal(t, PING_SVC, canaryService)

	stableService, canaryService = GetStableAndCanaryServices(rollout, false)
	assert.Equal(t, PONG_SVC, stableService)
	assert.Equal(t, PING_SVC, canaryService)
}

func TestGetStableAndCanaryServicesBlueGreen(t *testing.T) {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{
			ActiveService: "active", PreviewService: "preview",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: "i", ServicePort: 80}},
		}}},
	}
	// generic mode: stable = activeService, canary = previewService (isPingpongPreferred is irrelevant)
	for _, preferred := range []bool{true, false} {
		stable, canary := GetStableAndCanaryServices(ro, preferred)
		assert.Equal(t, []string{"active", "preview"}, []string{stable, canary})
	}
	// ping-pong: stable = the live ping-pong service (status.blueGreen.activePingPong, empty = ping)
	ro.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{}
	stable, canary := GetStableAndCanaryServices(ro, true)
	assert.Equal(t, []string{"demo-ping", "demo-pong"}, []string{stable, canary})
	ro.Status.BlueGreen.ActivePingPong = v1alpha1.PPPong
	stable, canary = GetStableAndCanaryServices(ro, false)
	assert.Equal(t, []string{"demo-pong", "demo-ping"}, []string{stable, canary})
	ro.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{PingService: PING_SVC, PongService: PONG_SVC}
	stable, canary = GetStableAndCanaryServices(ro, true)
	assert.Equal(t, []string{PONG_SVC, PING_SVC}, []string{stable, canary})
	// plain blue-green without traffic routing is never asked, but must not panic
	plain := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "a"}}}}
	stable, canary = GetStableAndCanaryServices(plain, true)
	assert.Equal(t, []string{"a", ""}, []string{stable, canary})
}
