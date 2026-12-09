package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func GetRolloutSelectorLabel(svc *corev1.Service) string {
	if svc == nil || svc.Spec.Selector == nil {
		return ""
	}
	return svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]
}

// GetRolloutServiceKeys returns services keys (namespace/serviceName) which are referenced by specified rollout
func GetRolloutServiceKeys(rollout *v1alpha1.Rollout) []string {
	if rollout == nil {
		return nil
	}
	var services []string
	if rollout.Spec.Strategy.BlueGreen != nil {
		if rollout.Spec.Strategy.BlueGreen.ActiveService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.BlueGreen.ActiveService))
		}
		if rollout.Spec.Strategy.BlueGreen.PreviewService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.BlueGreen.PreviewService))
		}
		// ping/pong services of blueGreen.trafficRouting.pingPong (explicit or controller-managed)
		if ping, pong, _ := BlueGreenPingPongServiceNames(rollout); ping != "" && pong != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, ping), fmt.Sprintf("%s/%s", rollout.Namespace, pong))
		}
	} else if rollout.Spec.Strategy.Canary != nil {
		if rollout.Spec.Strategy.Canary.CanaryService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.Canary.CanaryService))
		}
		if rollout.Spec.Strategy.Canary.StableService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.Canary.StableService))
		}
		if rollout.Spec.Strategy.Canary.PingPong != nil && rollout.Spec.Strategy.Canary.PingPong.PingService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.Canary.PingPong.PingService))
		}
		if rollout.Spec.Strategy.Canary.PingPong != nil && rollout.Spec.Strategy.Canary.PingPong.PongService != "" {
			services = append(services, fmt.Sprintf("%s/%s", rollout.Namespace, rollout.Spec.Strategy.Canary.PingPong.PongService))
		}
	}
	return services
}

func HasManagedByAnnotation(service *corev1.Service) (string, bool) {
	if service.Annotations == nil {
		return "", false
	}
	annotation, exists := service.Annotations[v1alpha1.ManagedByRolloutsKey]
	return annotation, exists
}

// CheckRolloutForService Checks to if the Rollout references that service
func CheckRolloutForService(rollout *v1alpha1.Rollout, svc *corev1.Service) bool {
	for _, service := range GetRolloutServiceKeys(rollout) {
		if service == fmt.Sprintf("%s/%s", svc.Namespace, svc.Name) {
			return true
		}
	}
	return false
}

// BlueGreenPingPongServiceLabel is set on the ping and pong services the controller creates for
// spec.strategy.blueGreen.trafficRouting.pingPong. The value is "ping" or "pong".
const BlueGreenPingPongServiceLabel = "rollouts.argoproj.io/blue-green-ping-pong"

const dns1035LabelMaxLength = 63

// BlueGreenPingPongServiceNames returns the ping and pong service names of a blue-green rollout
// with trafficRouting and pingPong, and whether the controller creates and owns them (pingPong: {}).
func BlueGreenPingPongServiceNames(ro *v1alpha1.Rollout) (ping, pong string, managed bool) {
	if ro == nil || ro.Spec.Strategy.BlueGreen == nil || ro.Spec.Strategy.BlueGreen.TrafficRouting == nil ||
		ro.Spec.Strategy.BlueGreen.PingPong == nil {
		return "", "", false
	}
	pp := ro.Spec.Strategy.BlueGreen.PingPong
	if pp.PingService != "" || pp.PongService != "" {
		return pp.PingService, pp.PongService, false
	}
	return ManagedPingPongServiceName(ro.Name, "ping"), ManagedPingPongServiceName(ro.Name, "pong"), true
}

// ManagedPingPongServiceName returns "<rollout>-<suffix>" as a valid Service name (DNS-1035 label).
// If the rollout name is not a valid Service name prefix as is (it has dots, starts with a digit) or the
// result is longer than 63 characters, it returns "<normalized rollout>-<hash>-<suffix>": dots become
// "-", a leading digit gets an "ro-" prefix, the name is truncated, and the hash of the rollout name
// keeps e.g. "my.app" and "my-app" apart.
func ManagedPingPongServiceName(rolloutName, suffix string) string {
	base := strings.ReplaceAll(rolloutName, ".", "-")
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "ro-" + base
	}
	name := base + "-" + suffix
	if len(name) <= dns1035LabelMaxLength && base == rolloutName {
		return name
	}
	sum := sha256.Sum256([]byte(rolloutName))
	hash := hex.EncodeToString(sum[:])[:8]
	if keep := dns1035LabelMaxLength - len(suffix) - len(hash) - 2; len(base) > keep {
		base = strings.TrimRight(base[:keep], "-")
	}
	return base + "-" + hash + "-" + suffix
}
