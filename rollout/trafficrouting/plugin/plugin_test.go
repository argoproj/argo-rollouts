package plugin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
)

func blueGreenPluginRollout() *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{
			ActiveService: "active", PreviewService: "preview",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{
				Plugins: map[string]json.RawMessage{"argoproj-labs/gatewayAPI": json.RawMessage(`{"httpRoute":"demo"}`)},
			},
		}}},
	}
}

// Plugins read spec.strategy.canary: a blue-green rollout is sent with an equivalent canary view, so
// that existing plugins resolve the same services as the controller.
func TestRolloutForPluginBlueGreen(t *testing.T) {
	ro := blueGreenPluginRollout()
	view := RolloutForPlugin(ro)
	assert.NotSame(t, ro, view)
	assert.Nil(t, ro.Spec.Strategy.Canary, "the rollout itself is not modified")
	assert.NotNil(t, view.Spec.Strategy.BlueGreen, "plugins can still tell the strategy apart")
	assert.Equal(t, ro.Spec.Strategy.BlueGreen.TrafficRouting.Plugins, view.Spec.Strategy.Canary.TrafficRouting.Plugins)
	assert.Empty(t, view.Spec.Strategy.Canary.Steps)
	// what a plugin built against an older argo-rollouts computes: canary-only helper semantics
	assert.Equal(t, "active", view.Spec.Strategy.Canary.StableService)
	assert.Equal(t, "preview", view.Spec.Strategy.Canary.CanaryService)
	stable, canary := trafficrouting.GetStableAndCanaryServices(ro, true)
	assert.Equal(t, []string{"active", "preview"}, []string{stable, canary})

	// ping-pong: canary.pingPong + status.canary.stablePingPong mirror the live ping-pong service
	for _, live := range []v1alpha1.PingPongType{"", v1alpha1.PPPing, v1alpha1.PPPong} {
		ro.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{}
		ro.Status.BlueGreen.ActivePingPong = live
		view = RolloutForPlugin(ro)
		assert.Equal(t, &v1alpha1.PingPongSpec{PingService: "demo-ping", PongService: "demo-pong"}, view.Spec.Strategy.Canary.PingPong)
		assert.Empty(t, view.Spec.Strategy.Canary.StableService)
		wantStable := "demo-ping"
		if live == v1alpha1.PPPong {
			wantStable = "demo-pong"
		}
		pluginStable := view.Spec.Strategy.Canary.PingPong.PongService
		if view.Status.Canary.StablePingPong == v1alpha1.PPPing {
			pluginStable = view.Spec.Strategy.Canary.PingPong.PingService
		}
		controllerStable, _ := trafficrouting.GetStableAndCanaryServices(ro, true)
		assert.Equal(t, wantStable, pluginStable, "live=%q", live)
		assert.Equal(t, controllerStable, pluginStable, "plugin and controller agree, live=%q", live)
	}
}

func TestRolloutForPluginUnchangedOtherwise(t *testing.T) {
	canary := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{StableService: "s"}}}}
	assert.Same(t, canary, RolloutForPlugin(canary))
	plain := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "a"}}}}
	assert.Same(t, plain, RolloutForPlugin(plain))
	assert.Nil(t, RolloutForPlugin(nil))
}
