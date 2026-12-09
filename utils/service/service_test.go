package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestGetRolloutSelectorLabel(t *testing.T) {
	selector := GetRolloutSelectorLabel(nil)
	assert.Empty(t, selector)

	svc := &corev1.Service{}
	selector = GetRolloutSelectorLabel(svc)
	assert.Empty(t, selector)

	testSelectorValue := "abcdef"
	svc = &corev1.Service{
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				v1alpha1.DefaultRolloutUniqueLabelKey: testSelectorValue,
			},
		},
	}
	selector = GetRolloutSelectorLabel(svc)
	assert.Equal(t, selector, testSelectorValue)
}

func TestGetRolloutServiceKeysForNilRollout(t *testing.T) {
	keys := GetRolloutServiceKeys(nil)
	assert.Nil(t, keys)
}

func TestGetRolloutServiceKeysForCanary(t *testing.T) {
	keys := GetRolloutServiceKeys(&v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{},
			},
		},
	})
	assert.Empty(t, keys)
}

func TestGetRolloutServiceKeysForCanaryWithCanaryService(t *testing.T) {
	keys := GetRolloutServiceKeys(&v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					CanaryService: "canary-service",
					StableService: "stable-service",
				},
			},
		},
	})
	assert.Equal(t, keys, []string{"default/canary-service", "default/stable-service"})
}

func TestGetRolloutServiceKeysForPingPongCanaryService(t *testing.T) {
	keys := GetRolloutServiceKeys(&v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					PingPong: &v1alpha1.PingPongSpec{
						PingService: "ping-service",
						PongService: "pong-service",
					},
				},
			},
		},
	})
	assert.Equal(t, keys, []string{"default/ping-service", "default/pong-service"})
}

func TestGetRolloutServiceKeysForBlueGreen(t *testing.T) {
	keys := GetRolloutServiceKeys(&v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{
					PreviewService: "preview-service",
					ActiveService:  "active-service",
				},
			},
		},
	})
	assert.Equal(t, keys, []string{"default/active-service", "default/preview-service"})
}

func TestHasManagedByAnnotation(t *testing.T) {
	service := &corev1.Service{}
	managedBy, exists := HasManagedByAnnotation(service)
	assert.False(t, exists)
	assert.Equal(t, "", managedBy)

	service.Annotations = map[string]string{
		v1alpha1.ManagedByRolloutsKey: "test",
	}
	managedBy, exists = HasManagedByAnnotation(service)
	assert.True(t, exists)
	assert.Equal(t, "test", managedBy)

}

func TestCheckRolloutForService(t *testing.T) {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{
					PreviewService: "preview-service",
					ActiveService:  "active-service",
				},
			},
		},
	}

	t.Run("Rollout does not reference service", func(t *testing.T) {
		service := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: metav1.NamespaceDefault,
				Name:      "no-existing-service",
			},
		}
		assert.False(t, CheckRolloutForService(ro, service))
	})
	t.Run("Rollout references Service", func(t *testing.T) {
		service := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: metav1.NamespaceDefault,
				Name:      "active-service",
			},
		}
		assert.True(t, CheckRolloutForService(ro, service))
	})
}

func TestGetRolloutServiceKeysBlueGreenPingPong(t *testing.T) {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "ro", Namespace: "ns"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{
			ActiveService: "active", PreviewService: "preview",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{
				ALB: &v1alpha1.ALBTrafficRouting{Ingress: "ing", ServicePort: 80},
			},
			PingPong: &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"},
		}}},
	}
	assert.ElementsMatch(t, []string{"ns/active", "ns/preview", "ns/ping", "ns/pong"}, GetRolloutServiceKeys(ro))
}

func TestManagedPingPongServiceName(t *testing.T) {
	assert.Equal(t, "demo-ping", ManagedPingPongServiceName("demo", "ping"))
	// normalized names carry a hash of the rollout name, so "my.app" and "my-app" do not collide
	assert.Regexp(t, `^my-app-[0-9a-f]{8}-pong$`, ManagedPingPongServiceName("my.app", "pong"))
	assert.NotEqual(t, ManagedPingPongServiceName("my-app", "pong"), ManagedPingPongServiceName("my.app", "pong"))
	assert.Equal(t, "my-app-pong", ManagedPingPongServiceName("my-app", "pong"))
	assert.Regexp(t, `^ro-1app-[0-9a-f]{8}-ping$`, ManagedPingPongServiceName("1app", "ping"), "Service names must start with a letter")
	long1 := strings.Repeat("a", 60) + "-one"
	long2 := strings.Repeat("a", 60) + "-two"
	n1, n2 := ManagedPingPongServiceName(long1, "ping"), ManagedPingPongServiceName(long2, "ping")
	assert.LessOrEqual(t, len(n1), 63)
	assert.True(t, strings.HasSuffix(n1, "-ping"))
	assert.NotEqual(t, n1, n2, "truncated names stay unique")
	assert.NotContains(t, n1, "--")
}

func TestBlueGreenPingPongServiceNames(t *testing.T) {
	ro := &v1alpha1.Rollout{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{
			ActiveService:  "active",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: "ing", ServicePort: 80}},
			PingPong:       &v1alpha1.PingPongSpec{},
		}}}}
	ping, pong, managed := BlueGreenPingPongServiceNames(ro)
	assert.Equal(t, []any{"demo-ping", "demo-pong", true}, []any{ping, pong, managed})
	assert.ElementsMatch(t, []string{"ns/active", "ns/demo-ping", "ns/demo-pong"}, GetRolloutServiceKeys(ro))
	ro.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{PingService: "a", PongService: "b"}
	ping, pong, managed = BlueGreenPingPongServiceNames(ro)
	assert.Equal(t, []any{"a", "b", false}, []any{ping, pong, managed})
}
