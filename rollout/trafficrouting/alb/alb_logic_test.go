package alb

// Tests of what the ALB router decides, called with values: a Rollout, an
// Ingress as it would be read from the controller's cache, and what is asked
// for. None of them has a client, a lister or a cluster. What the router
// reads from and writes to a cluster is tested in test/e2e.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8srecord "k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/aws"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	"github.com/argoproj/argo-rollouts/utils/record"
)

// albRollout is a canary Rollout "rollout" in the namespace "default" that
// routes with the ALB Ingresses named, on port 443: with one name it has
// alb.ingress, with more or none alb.ingresses.
func albRollout(ingresses ...string) *v1alpha1.Rollout {
	alb := &v1alpha1.ALBTrafficRouting{ServicePort: 443}
	if len(ingresses) == 1 {
		alb.Ingress = ingresses[0]
	} else {
		alb.Ingresses = ingresses
	}
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "rollout", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService:  "stable-svc",
			CanaryService:  "canary-svc",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{ALB: alb},
		}}},
	}
}

// TestWhatTheRouterAnswersWithoutAnIngress is about what the router is asked
// and answers from the Rollout alone: its type, a mirror route and the hashes
// of the ReplicaSets, which mean nothing to an ALB, a header route step that
// is not there, and the removal of managed routes for a Rollout that has
// none. The router of these tests has no way to an Ingress and no recorder:
// a read, a write or an event would be a call on nil.
func TestWhatTheRouterAnswersWithoutAnIngress(t *testing.T) {
	for name, ro := range map[string]*v1alpha1.Rollout{
		"a Rollout with one Ingress":       albRollout("ingress"),
		"a Rollout with several Ingresses": albRollout("ingress", "multi-ingress"),
	} {
		t.Run(name, func(t *testing.T) {
			r, err := NewReconciler(ReconcilerConfig{Rollout: ro})
			require.NoError(t, err)

			assert.Equal(t, "ALB", r.Type())
			require.NotPanics(t, func() {
				assert.NoError(t, r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
					Name:  "mirror-route",
					Match: []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: "GET"}}},
				}))
				assert.NoError(t, r.UpdateHash("canary-hash", "stable-hash", v1alpha1.WeightDestination{ServiceName: "experiment", PodTemplateHash: "hash"}))
				assert.NoError(t, r.SetHeaderRoute(nil))
				assert.NoError(t, r.RemoveManagedRoutes())
			}, "the router reached for an Ingress or for its recorder")
		})
	}
}

const (
	// stableAction is the annotation with the forward action of a Rollout
	// whose stable Service is stable-svc.
	stableAction = "alb.ingress.kubernetes.io/actions.stable-svc"
	// managedAnnotation is the annotation that lists, per Rollout, the
	// annotations of the Ingress that the Rollout manages.
	managedAnnotation = "rollouts.argoproj.io/managed-alb-annotations"
	// managesStableAction is its value when the Rollout manages the forward
	// action and nothing else.
	managesStableAction = `{"rollout":["alb.ingress.kubernetes.io/actions.stable-svc"]}`
	// removed stands for an annotation that a patch removes.
	removed = "<removed>"
)

// forwardTo is the value of an action annotation that forwards to the
// Services named with the weights given, each on port 443:
//
//	forwardTo("canary-svc", 10, "stable-svc", 90)
func forwardTo(servicesAndWeights ...any) string {
	var groups []string
	for i := 0; i < len(servicesAndWeights); i += 2 {
		groups = append(groups, fmt.Sprintf(`{"ServiceName":%q,"ServicePort":"443","Weight":%d}`, servicesAndWeights[i], servicesAndWeights[i+1]))
	}
	return `{"Type":"forward","ForwardConfig":{"TargetGroups":[` + strings.Join(groups, ",") + `]}}`
}

// sticky is an action with stickiness of so many seconds.
func sticky(seconds int, action string) string {
	return strings.TrimSuffix(action, "}}") + fmt.Sprintf(`,"TargetGroupStickinessConfig":{"Enabled":true,"DurationSeconds":%d}}}`, seconds)
}

// albPath is a path of an Ingress for the AWS load balancer controller: "/*"
// to the port "use-annotation" of a Service, or of what an action annotation
// of that name says.
func albPath(service string) networkingv1.HTTPIngressPath {
	pathType := networkingv1.PathTypeImplementationSpecific
	return networkingv1.HTTPIngressPath{
		Path:     "/*",
		PathType: &pathType,
		Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
			Name: service,
			Port: networkingv1.ServiceBackendPort{Name: "use-annotation"},
		}},
	}
}

// albIngress is an Ingress as the controller's cache hands it over, with
// these annotations and with one rule whose paths go to the Services named,
// in that order.
func albIngress(name string, annotations map[string]string, services ...string) *ingressutil.Ingress {
	rule := networkingv1.IngressRule{IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{}}}
	for _, service := range services {
		rule.HTTP.Paths = append(rule.HTTP.Paths, albPath(service))
	}
	return ingressutil.NewIngress(&networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault, Annotations: annotations},
		Spec:       networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{rule}},
	})
}

// ingressPatch describes a merge patch for an Ingress, as far as the router
// sends one: the annotations it sets, with removed for one it takes away,
// and, when it replaces the rules, the rules it puts in their place, one
// text per rule with the rule's paths in their order:
//
//	"/* ImplementationSpecific to header-route:use-annotation, /* ImplementationSpecific to stable-svc:use-annotation"
//
// A patch that changes nothing is the empty description.
type ingressPatch struct {
	annotations map[string]string
	rules       []string
}

// describePatch reads a patch. A patch with anything in it that the
// description has no place for fails the test.
func describePatch(t *testing.T, patch []byte) ingressPatch {
	t.Helper()
	var read struct {
		Metadata *struct {
			Annotations map[string]*string `json:"annotations"`
		} `json:"metadata"`
		Spec *struct {
			Rules *[]networkingv1.IngressRule `json:"rules"`
		} `json:"spec"`
	}
	decoder := json.NewDecoder(bytes.NewReader(patch))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&read), "the patch has more in it than annotations and rules: %s", patch)

	var described ingressPatch
	if read.Metadata != nil {
		described.annotations = map[string]string{}
		for key, value := range read.Metadata.Annotations {
			described.annotations[key] = removed
			if value != nil {
				described.annotations[key] = *value
			}
		}
	}
	if read.Spec != nil {
		require.NotNil(t, read.Spec.Rules, "the patch has a spec without rules: %s", patch)
		described.rules = []string{}
		for _, rule := range *read.Spec.Rules {
			described.rules = append(described.rules, describeRule(rule))
		}
	}
	return described
}

func describeRule(rule networkingv1.IngressRule) string {
	text := ""
	if rule.Host != "" {
		text = "host " + rule.Host + ": "
	}
	if rule.HTTP == nil {
		return text + "no http"
	}
	if len(rule.HTTP.Paths) == 0 {
		return text + "no paths"
	}
	var paths []string
	for _, path := range rule.HTTP.Paths {
		pathType := "(no pathType)"
		if path.PathType != nil {
			pathType = string(*path.PathType)
		}
		backend := "(no service)"
		if service := path.Backend.Service; service != nil {
			backend = service.Name + ":" + service.Port.Name
			if service.Port.Number != 0 {
				backend = fmt.Sprintf("%s:%d", service.Name, service.Port.Number)
			}
		}
		if path.Backend.Resource != nil {
			backend += " and the resource " + path.Backend.Resource.Name
		}
		paths = append(paths, strings.TrimSpace(fmt.Sprintf("%s %s to %s", path.Path, pathType, backend)))
	}
	return text + strings.Join(paths, ", ")
}

// legacyALBIngress is albIngress for the API extensions/v1beta1.
func legacyALBIngress(name string, annotations map[string]string, services ...string) *ingressutil.Ingress {
	rule := extensionsv1beta1.IngressRule{IngressRuleValue: extensionsv1beta1.IngressRuleValue{HTTP: &extensionsv1beta1.HTTPIngressRuleValue{}}}
	for _, service := range services {
		rule.HTTP.Paths = append(rule.HTTP.Paths, extensionsv1beta1.HTTPIngressPath{
			Path:    "/*",
			Backend: extensionsv1beta1.IngressBackend{ServiceName: service, ServicePort: intstr.FromString("use-annotation")},
		})
	}
	return ingressutil.NewLegacyIngress(&extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault, Annotations: annotations},
		Spec:       extensionsv1beta1.IngressSpec{Rules: []extensionsv1beta1.IngressRule{rule}},
	})
}

// TestWeightPatchOfAnIngress is the table of what setting a weight sends for
// one Ingress: the forward action for the weight in the annotation named
// after the stable Service, or after the root Service when the Rollout has
// one, and that annotation listed among those the Rollout manages. want is
// the whole patch; an empty one says that nothing is sent.
func TestWeightPatchOfAnIngress(t *testing.T) {
	with := func(change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
		ro := albRollout("ingress")
		change(ro)
		return ro
	}
	pingPong := func(stable v1alpha1.PingPongType) *v1alpha1.Rollout {
		return with(func(ro *v1alpha1.Rollout) {
			ro.Spec.Strategy.Canary.StableService = ""
			ro.Spec.Strategy.Canary.CanaryService = ""
			ro.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping-service", PongService: "pong-service"}
			ro.Spec.Strategy.Canary.TrafficRouting.ALB.RootService = "root-service"
			ro.Status.Canary.StablePingPong = stable
		})
	}
	stickiness := func(enabled bool, seconds int64) *v1alpha1.Rollout {
		return with(func(ro *v1alpha1.Rollout) {
			ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: enabled, DurationSeconds: seconds}
		})
	}
	// at is the annotations of an Ingress that has the weight already, and an annotation that is nobody's
	// business here.
	at := func(weight int) map[string]string {
		return map[string]string{
			"alb.ingress.kubernetes.io/scheme": "internet-facing",
			stableAction:                       forwardTo("canary-svc", weight, "stable-svc", 100-weight),
			managedAnnotation:                  managesStableAction,
		}
	}
	const (
		rootAction         = "alb.ingress.kubernetes.io/actions.root-service"
		managesRootAction  = `{"rollout":["alb.ingress.kubernetes.io/actions.root-service"]}`
		durationOutOfRange = "TargetGroupStickinessConfig's duration must be between 1 and 604800 seconds (7 days)!"
	)

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		ingress *ingressutil.Ingress
		weight  int32
		extra   []v1alpha1.WeightDestination
		want    ingressPatch
		wantErr string
		// wantPanic is for what the code does with an Ingress it cannot read.
		wantPanic bool
	}{
		{
			name:    "an Ingress without annotations gets the action and is listed as managed",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", nil, "stable-svc"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				stableAction:      `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary-svc","ServicePort":"443","Weight":10},{"ServiceName":"stable-svc","ServicePort":"443","Weight":90}]}}`,
				managedAnnotation: managesStableAction,
			}},
		},
		{
			name:    "an Ingress at another weight gets the action for the weight, and nothing else",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(5), "stable-svc"),
			weight:  10,
			want:    ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},
		{
			name:    "an Ingress at the weight: nothing to send",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
		},
		{
			name:    "a weight of 0 is written, not left out",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  0,
			want:    ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 0, "stable-svc", 100)}},
		},
		{
			name:    "a weight of 100 leaves the stable Service in the action, with 0",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  100,
			want:    ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 100, "stable-svc", 0)}},
		},
		{
			// The action is compared as text: one that says the same with other spacing counts as another.
			name:    "an action that says the same in another notation is written again",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				stableAction:      `{"Type": "forward", "ForwardConfig": {"TargetGroups": [{"ServiceName": "canary-svc", "ServicePort": "443", "Weight": 10}, {"ServiceName": "stable-svc", "ServicePort": "443", "Weight": 90}]}}`,
				managedAnnotation: managesStableAction,
			}, "stable-svc"),
			weight: 10,
			want:   ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},
		{
			name:    "the port of the action is the Rollout's servicePort",
			rollout: with(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort = 8080 }),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				stableAction: `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary-svc","ServicePort":"8080","Weight":10},{"ServiceName":"stable-svc","ServicePort":"8080","Weight":90}]}}`,
			}},
		},
		{
			name:    "experiment Services come between the canary and the stable Service, which gets what is left",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(5), "stable-svc"),
			weight:  10,
			extra:   []v1alpha1.WeightDestination{{ServiceName: "ex-svc-1", PodTemplateHash: "abc123", Weight: 2}, {ServiceName: "ex-svc-2", PodTemplateHash: "def456", Weight: 3}},
			want: ingressPatch{annotations: map[string]string{
				stableAction: forwardTo("canary-svc", 10, "ex-svc-1", 2, "ex-svc-2", 3, "stable-svc", 85),
			}},
		},

		// Which annotation, and between which Services.
		{
			name:    "a root Service gives the action its name, and has to be in the rules in place of the stable Service",
			rollout: with(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.TrafficRouting.ALB.RootService = "root-service" }),
			ingress: albIngress("ingress", nil, "root-service"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				rootAction:        forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation: managesRootAction,
			}},
		},
		{
			name:    "ping and pong: while pong is the stable one, the weight goes to ping",
			rollout: pingPong(""),
			ingress: albIngress("ingress", nil, "root-service"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				rootAction:        forwardTo("ping-service", 10, "pong-service", 90),
				managedAnnotation: managesRootAction,
			}},
		},
		{
			name:    "ping and pong: while ping is the stable one, the weight goes to pong",
			rollout: pingPong(v1alpha1.PPPing),
			ingress: albIngress("ingress", nil, "root-service"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				rootAction:        forwardTo("pong-service", 10, "ping-service", 90),
				managedAnnotation: managesRootAction,
			}},
		},
		{
			name: "ping and pong next to a stable and a canary Service: the action is named after the stable Service and forwards to ping and pong",
			rollout: with(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping-service", PongService: "pong-service"}
			}),
			ingress: albIngress("ingress", nil, "stable-svc"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				stableAction:      forwardTo("ping-service", 10, "pong-service", 90),
				managedAnnotation: managesStableAction,
			}},
		},
		{
			name: "an annotation prefix of the Rollout is the prefix of the action, and not of the list of what is managed",
			rollout: with(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.AnnotationPrefix = "custom.example.com"
			}),
			ingress: albIngress("ingress", nil, "stable-svc"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				"custom.example.com/actions.stable-svc": forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation:                       `{"rollout":["custom.example.com/actions.stable-svc"]}`,
			}},
		},
		{
			name:    "an Ingress of extensions/v1beta1 gets the same patch",
			rollout: albRollout("ingress"),
			ingress: legacyALBIngress("ingress", nil, "stable-svc"),
			weight:  10,
			want: ingressPatch{annotations: map[string]string{
				stableAction:      forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation: managesStableAction,
			}},
		},

		// Stickiness.
		{
			name:    "stickiness of the Rollout is part of the action",
			rollout: stickiness(true, 300),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			want:    ingressPatch{annotations: map[string]string{stableAction: sticky(300, forwardTo("canary-svc", 10, "stable-svc", 90))}},
		},
		{
			name:    "stickiness of one second, the shortest there is",
			rollout: stickiness(true, 1),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			want:    ingressPatch{annotations: map[string]string{stableAction: sticky(1, forwardTo("canary-svc", 10, "stable-svc", 90))}},
		},
		{
			name:    "stickiness of seven days, the longest there is",
			rollout: stickiness(true, 604800),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			want:    ingressPatch{annotations: map[string]string{stableAction: sticky(604800, forwardTo("canary-svc", 10, "stable-svc", 90))}},
		},
		{
			name:    "stickiness of no time is an error",
			rollout: stickiness(true, 0),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			wantErr: durationOutOfRange,
		},
		{
			name:    "stickiness of a second more than seven days is an error",
			rollout: stickiness(true, 604801),
			ingress: albIngress("ingress", at(10), "stable-svc"),
			weight:  10,
			wantErr: durationOutOfRange,
		},
		{
			name:    "stickiness that is switched off is not looked at and not written",
			rollout: stickiness(false, 0),
			ingress: albIngress("ingress", at(5), "stable-svc"),
			weight:  10,
			want:    ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},
		{
			name:    "stickiness in the action of the Ingress that the Rollout does not ask for is taken out",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				stableAction:      sticky(300, forwardTo("canary-svc", 10, "stable-svc", 90)),
				managedAnnotation: managesStableAction,
			}, "stable-svc"),
			weight: 10,
			want:   ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},

		// The list of what the Rollout manages.
		{
			name:    "what another Rollout manages in the Ingress stays listed",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				"alb.ingress.kubernetes.io/actions.other-svc": forwardTo("other-canary", 50, "other-svc", 50),
				managedAnnotation: `{"other":["alb.ingress.kubernetes.io/actions.other-svc"]}`,
			}, "other-svc", "stable-svc"),
			weight: 10,
			want: ingressPatch{annotations: map[string]string{
				stableAction:      forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation: `{"other":["alb.ingress.kubernetes.io/actions.other-svc"],"rollout":["alb.ingress.kubernetes.io/actions.stable-svc"]}`,
			}},
		},
		{
			name:    "the action is added to what the Rollout is listed with, a header route for one",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				managedAnnotation: `{"rollout":["` + headerAction + `","` + headerCondition + `"]}`,
			}, "stable-svc"),
			weight: 10,
			want: ingressPatch{annotations: map[string]string{
				stableAction:      forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation: `{"rollout":["` + headerAction + `","` + headerCondition + `","` + stableAction + `"]}`,
			}},
		},
		{
			name:    "an action that is listed is not listed twice",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				stableAction:      forwardTo("canary-svc", 5, "stable-svc", 95),
				managedAnnotation: `{"rollout":["` + stableAction + `","` + headerAction + `","` + headerCondition + `"]}`,
			}, "stable-svc"),
			weight: 10,
			want:   ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},
		{
			name:    "a list of what is managed that is not JSON is an error",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", map[string]string{
				stableAction:      forwardTo("canary-svc", 5, "stable-svc", 95),
				managedAnnotation: "test",
			}, "stable-svc"),
			weight:  10,
			wantErr: "invalid character 'e' in literal true (expecting 'r')",
		},

		// The rules of the Ingress.
		{
			name:    "an Ingress that has the stable Service in no rule is an error",
			rollout: albRollout("ingress"),
			ingress: albIngress("ingress", at(5), "another-svc"),
			weight:  10,
			wantErr: "ingress does not have service `stable-svc` in rules",
		},
		{
			name:    "an Ingress that has the root Service in no rule is an error, whatever else it has",
			rollout: with(func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.TrafficRouting.ALB.RootService = "root-service" }),
			ingress: albIngress("ingress", at(5), "stable-svc", "canary-svc"),
			weight:  10,
			wantErr: "ingress does not have service `root-service` in rules",
		},
		{
			name:    "a rule without paths is passed over",
			rollout: albRollout("ingress"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", at(5), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				networking.Spec.Rules = append([]networkingv1.IngressRule{{Host: "only-a-host.example.com"}}, networking.Spec.Rules...)
				return ing
			}(),
			weight: 10,
			want:   ingressPatch{annotations: map[string]string{stableAction: forwardTo("canary-svc", 10, "stable-svc", 90)}},
		},
		{
			// What the code does. A path may send to a resource in place of a Service, and the API server
			// takes such an Ingress. Looking for the stable Service, the router reads the name of the
			// Service of every path it comes to, and for such a path there is none: a nil pointer. The
			// Rollout's validation does the same look-up before the router is asked.
			name:    "a path to a resource, before the path of the stable Service, is a panic",
			rollout: albRollout("ingress"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", at(5), "to-a-resource", "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				group := "example.com"
				networking.Spec.Rules[0].HTTP.Paths[0].Backend = networkingv1.IngressBackend{
					Resource: &corev1.TypedLocalObjectReference{APIGroup: &group, Kind: "Bucket", Name: "assets"},
				}
				return ing
			}(),
			weight:    10,
			wantPanic: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r, err := NewReconciler(ReconcilerConfig{Rollout: test.rollout})
			require.NoError(t, err)
			before := test.ingress.DeepCopy()

			if test.wantPanic {
				assert.Panics(t, func() { _, _, _ = r.weightPatch(test.ingress, test.weight, test.extra...) })
				return
			}
			patch, modified, err := r.weightPatch(test.ingress, test.weight, test.extra...)

			assert.Equal(t, before, test.ingress, "the Ingress that was read was changed")
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				assert.Nil(t, patch)
				assert.False(t, modified)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, describePatch(t, patch))
			assert.Equal(t, test.want.annotations != nil, modified, "whether there is something to send")
		})
	}
}

const (
	// headerAction and headerCondition are the two annotations of the
	// header route "header-route".
	headerAction    = "alb.ingress.kubernetes.io/actions.header-route"
	headerCondition = "alb.ingress.kubernetes.io/conditions.header-route"
	// toCanary is the action of a header route: everything to the canary
	// Service.
	toCanary = `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary-svc","ServicePort":"443","Weight":100}]}}`
	// managesStableActionAndHeaderRoute is the list of what the Rollout
	// manages once it has set a weight and the header route.
	managesStableActionAndHeaderRoute = `{"rollout":["alb.ingress.kubernetes.io/actions.stable-svc","alb.ingress.kubernetes.io/actions.header-route","alb.ingress.kubernetes.io/conditions.header-route"]}`
	// toStable and toHeaderRoute are the paths of an Ingress to the stable
	// Service and to the action of the header route, as describeRule writes
	// them.
	toStable      = "/* ImplementationSpecific to stable-svc:use-annotation"
	toHeaderRoute = "/* ImplementationSpecific to header-route:use-annotation"
)

// albRolloutWithRoutes is albRollout("ingress") with these managed routes.
func albRolloutWithRoutes(routes ...string) *v1alpha1.Rollout {
	ro := albRollout("ingress")
	for _, route := range routes {
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{Name: route})
	}
	return ro
}

// headerIs is a condition of a header route, as the annotation has it.
func headerIs(header string, values ...string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return fmt.Sprintf(`{"field":"http-header","httpHeaderConfig":{"httpHeaderName":%q,"values":[%s]}}`, header, strings.Join(quoted, ","))
}

// atWeight10 is the annotations of an Ingress on which the Rollout has set
// a weight of 10 and nothing else.
func atWeight10() map[string]string {
	return map[string]string{
		stableAction:      forwardTo("canary-svc", 10, "stable-svc", 90),
		managedAnnotation: managesStableAction,
	}
}

// withHeaderRoute is the annotations of an Ingress on which the Rollout has
// set a weight of 10 and the header route "header-route" for requests whose
// header Agent is Chrome.
func withHeaderRoute() map[string]string {
	return map[string]string{
		stableAction:      forwardTo("canary-svc", 10, "stable-svc", 90),
		headerAction:      toCanary,
		headerCondition:   "[" + headerIs("Agent", "Chrome") + "]",
		managedAnnotation: managesStableActionAndHeaderRoute,
	}
}

// TestHeaderRoutePatchOfAnIngress is the table of what a setHeaderRoute step
// sends for one Ingress. With a match: an action that forwards everything to
// the canary Service, a condition with the headers, both listed as managed,
// and in every rule a path to the action, before the paths that were there.
// Without a match all of it goes again. want is the whole patch; an empty
// one says that nothing is sent.
func TestHeaderRoutePatchOfAnIngress(t *testing.T) {
	exact := func(header, value string) v1alpha1.HeaderRoutingMatch {
		return v1alpha1.HeaderRoutingMatch{HeaderName: header, HeaderValue: &v1alpha1.StringMatch{Exact: value}}
	}
	route := func(name string, match ...v1alpha1.HeaderRoutingMatch) *v1alpha1.SetHeaderRoute {
		return &v1alpha1.SetHeaderRoute{Name: name, Match: match}
	}
	with := func(ro *v1alpha1.Rollout, change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
		change(ro)
		return ro
	}
	const durationOutOfRange = "TargetGroupStickinessConfig's duration must be between 1 and 604800 seconds (7 days)!"

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		ingress *ingressutil.Ingress
		step    *v1alpha1.SetHeaderRoute
		want    ingressPatch
		wantErr string
		// wantPanic is for what the code does with an Ingress it cannot handle.
		wantPanic bool
	}{
		// A step with a match.
		{
			name:    "a match on one header: the action, the condition, both listed, and a path to the action before the one that was there",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary-svc","ServicePort":"443","Weight":100}]}}`,
					headerCondition:   `[{"field":"http-header","httpHeaderConfig":{"httpHeaderName":"Agent","values":["Chrome"]}}]`,
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},
		{
			name:    "matches on two headers: a condition for each, in the order of the step",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("origin", "https://www.fake-origin1.com"), exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      toCanary,
					headerCondition:   "[" + headerIs("origin", "https://www.fake-origin1.com") + "," + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},
		{
			name:    "two matches on one header: one condition with both values",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("origin", "https://www.fake-origin1.com"), exact("Agent", "Chrome"), exact("origin", "https://www.fake-origin2.com")),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      toCanary,
					headerCondition:   "[" + headerIs("origin", "https://www.fake-origin1.com", "https://www.fake-origin2.com") + "," + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},
		{
			// What the code does. Only the exact value of a match is read. A match by prefix or by a regular
			// expression, which the Rollout's validation refuses for an ALB, gives a condition for the
			// header with one value that is empty.
			name:    "a match by prefix gives a condition with an empty value",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step: route("header-route", v1alpha1.HeaderRoutingMatch{
				HeaderName:  "Agent",
				HeaderValue: &v1alpha1.StringMatch{Prefix: "Chrome"},
			}),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      toCanary,
					headerCondition:   "[" + headerIs("Agent", "") + "]",
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},
		{
			name:    "the route is there with the same match: nothing to send",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
		},
		{
			name:    "the route is there with another match: the condition, and nothing else",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Firefox")),
			want:    ingressPatch{annotations: map[string]string{headerCondition: "[" + headerIs("Agent", "Firefox") + "]"}},
		},
		{
			name:    "the path goes into every rule of the Ingress",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", atWeight10(), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				second := networkingv1.IngressRule{Host: "second.example.com", IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
					Paths: []networkingv1.HTTPIngressPath{albPath("another-svc"), albPath("stable-svc")},
				}}}
				networking.Spec.Rules = append(networking.Spec.Rules, second)
				return ing
			}(),
			step: route("header-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      toCanary,
					headerCondition:   "[" + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{
					toHeaderRoute + ", " + toStable,
					"host second.example.com: " + toHeaderRoute + ", /* ImplementationSpecific to another-svc:use-annotation, " + toStable,
				},
			},
		},
		{
			name: "the action forwards to the canary of ping and pong, and has the Rollout's port and stickiness",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping-service", PongService: "pong-service"}
				ro.Status.Canary.StablePingPong = v1alpha1.PPPing
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort = 8080
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: true, DurationSeconds: 300}
			}),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      `{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"pong-service","ServicePort":"8080","Weight":100}],"TargetGroupStickinessConfig":{"Enabled":true,"DurationSeconds":300}}}`,
					headerCondition:   "[" + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: managesStableActionAndHeaderRoute,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},
		{
			name: "stickiness of one second",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: true, DurationSeconds: 1}
			}),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			want:    ingressPatch{annotations: map[string]string{headerAction: sticky(1, toCanary)}},
		},
		{
			name: "stickiness of seven days",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: true, DurationSeconds: 604800}
			}),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			want:    ingressPatch{annotations: map[string]string{headerAction: sticky(604800, toCanary)}},
		},
		{
			name: "stickiness of no time is an error",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: true}
			}),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			wantErr: durationOutOfRange,
		},
		{
			name: "stickiness of a second more than seven days is an error",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{Enabled: true, DurationSeconds: 604801}
			}),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			wantErr: durationOutOfRange,
		},
		{
			name: "stickiness that is switched off is not looked at and not written",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig = &v1alpha1.StickinessConfig{DurationSeconds: 0}
			}),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
		},
		{
			name: "an annotation prefix of the Rollout is the prefix of the action and of the condition",
			rollout: with(albRolloutWithRoutes("header-route"), func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.AnnotationPrefix = "custom.example.com"
			}),
			ingress: albIngress("ingress", map[string]string{
				"custom.example.com/actions.stable-svc": forwardTo("canary-svc", 10, "stable-svc", 90),
				managedAnnotation:                       `{"rollout":["custom.example.com/actions.stable-svc"]}`,
			}, "stable-svc"),
			step: route("header-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					"custom.example.com/actions.header-route":    toCanary,
					"custom.example.com/conditions.header-route": "[" + headerIs("Agent", "Chrome") + "]",
					managedAnnotation:                            `{"rollout":["custom.example.com/actions.stable-svc","custom.example.com/actions.header-route","custom.example.com/conditions.header-route"]}`,
				},
				rules: []string{toHeaderRoute + ", " + toStable},
			},
		},

		// The order of the paths.
		{
			name:    "a second route that comes first in managedRoutes: its path comes first",
			rollout: albRolloutWithRoutes("first-route", "header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("first-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					"alb.ingress.kubernetes.io/actions.first-route":    toCanary,
					"alb.ingress.kubernetes.io/conditions.first-route": "[" + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: `{"rollout":["alb.ingress.kubernetes.io/actions.stable-svc","alb.ingress.kubernetes.io/actions.header-route","alb.ingress.kubernetes.io/conditions.header-route","alb.ingress.kubernetes.io/actions.first-route","alb.ingress.kubernetes.io/conditions.first-route"]}`,
				},
				rules: []string{"/* ImplementationSpecific to first-route:use-annotation, " + toHeaderRoute + ", " + toStable},
			},
		},
		{
			name:    "a second route that comes later in managedRoutes: its path comes after that of the first",
			rollout: albRolloutWithRoutes("header-route", "later-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("later-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				annotations: map[string]string{
					"alb.ingress.kubernetes.io/actions.later-route":    toCanary,
					"alb.ingress.kubernetes.io/conditions.later-route": "[" + headerIs("Agent", "Chrome") + "]",
					managedAnnotation: `{"rollout":["alb.ingress.kubernetes.io/actions.stable-svc","alb.ingress.kubernetes.io/actions.header-route","alb.ingress.kubernetes.io/conditions.header-route","alb.ingress.kubernetes.io/actions.later-route","alb.ingress.kubernetes.io/conditions.later-route"]}`,
				},
				rules: []string{toHeaderRoute + ", /* ImplementationSpecific to later-route:use-annotation, " + toStable},
			},
		},
		{
			// The paths of an Ingress are sorted by where their Services stand in managedRoutes, with every
			// other path after them, each time a header route step is looked at: paths that someone put
			// before a route's path move behind it.
			name:    "paths that stand before the path of a managed route are put after it",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "another-svc", "header-route", "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			want: ingressPatch{
				rules: []string{toHeaderRoute + ", /* ImplementationSpecific to another-svc:use-annotation, " + toStable},
			},
		},

		// A step without a match.
		{
			name:    "no match, and the route is there: the action, the condition and the path go, and the two are no longer listed",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			step:    route("header-route"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable},
			},
		},
		{
			name:    "no match, and the route is not there: nothing to send",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
			step:    route("header-route"),
		},
		{
			// What the code does. The path of the route is taken out of its rule whatever else the rule
			// has. A rule that had that path only is left without paths, and the API server refuses an
			// Ingress with such a rule: the patch cannot be applied.
			name:    "no match, and the path of the route is the only one of a rule: the rule is left without paths",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", withHeaderRoute(), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				ofTheRoute := networkingv1.IngressRule{IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
					Paths: []networkingv1.HTTPIngressPath{albPath("header-route")},
				}}}
				networking.Spec.Rules = append(networking.Spec.Rules, ofTheRoute)
				return ing
			}(),
			step: route("header-route"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable, "no paths"},
			},
		},
		{
			// What the code does. The Rollout is put on the list of what is managed, with nothing, when it
			// was not on it: a step without a match writes to an Ingress that the Rollout has set no
			// weight on yet.
			name:    "no match, and the Ingress does not list the Rollout: it is listed, with nothing",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", map[string]string{"alb.ingress.kubernetes.io/scheme": "internet-facing"}, "stable-svc"),
			step:    route("header-route"),
			want:    ingressPatch{annotations: map[string]string{managedAnnotation: `{"rollout":[]}`}},
		},

		// Ingresses that the router cannot handle.
		{
			name:    "a list of what is managed that is not JSON is an error",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", map[string]string{managedAnnotation: "test"}, "stable-svc"),
			step:    route("header-route", exact("Agent", "Chrome")),
			wantErr: "invalid character 'e' in literal true (expecting 'r')",
		},
		{
			// What the code does. The annotations of the route are written into the map of the Ingress's
			// annotations, and an Ingress without any annotation has no map: "assignment to entry in nil
			// map". Setting a weight has a check for it; this has none.
			name:      "a match, and the Ingress has no annotation at all: a panic",
			rollout:   albRolloutWithRoutes("header-route"),
			ingress:   albIngress("ingress", nil, "stable-svc"),
			step:      route("header-route", exact("Agent", "Chrome")),
			wantPanic: true,
		},
		{
			// What the code does. The same for a step without a match, when the list of what is managed is
			// written.
			name:      "no match, and the Ingress has no annotation at all: a panic",
			rollout:   albRolloutWithRoutes("header-route"),
			ingress:   albIngress("ingress", nil, "stable-svc"),
			step:      route("header-route"),
			wantPanic: true,
		},
		{
			// What the code does. The new path is put before the first path of every rule, and a rule may
			// have a host and no paths, which the API server takes: a nil pointer.
			name:    "a match, and a rule of the Ingress has no paths: a panic",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", atWeight10(), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				networking.Spec.Rules = append(networking.Spec.Rules, networkingv1.IngressRule{Host: "only-a-host.example.com"})
				return ing
			}(),
			step:      route("header-route", exact("Agent", "Chrome")),
			wantPanic: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r, err := NewReconciler(ReconcilerConfig{Rollout: test.rollout})
			require.NoError(t, err)
			before := test.ingress.DeepCopy()

			if test.wantPanic {
				assert.Panics(t, func() { _, _, _ = r.headerRoutePatch(test.ingress, test.step) })
				return
			}
			patch, modified, err := r.headerRoutePatch(test.ingress, test.step)

			assert.Equal(t, before, test.ingress, "the Ingress that was read was changed")
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				assert.Nil(t, patch)
				assert.False(t, modified)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, describePatch(t, patch))
			assert.Equal(t, test.want.annotations != nil || test.want.rules != nil, modified, "whether there is something to send")
		})
	}
}

// TestManagedRoutesPatchOfAnIngress is the table of what the removal of the
// managed routes sends for one Ingress: for each route that the Rollout
// lists in managedRoutes, the action, the condition and the path go, and
// the two annotations go off the list of what the Rollout manages. want is
// the whole patch; an empty one says that nothing is sent.
func TestManagedRoutesPatchOfAnIngress(t *testing.T) {
	const (
		secondAction    = "alb.ingress.kubernetes.io/actions.second-route"
		secondCondition = "alb.ingress.kubernetes.io/conditions.second-route"
		toSecondRoute   = "/* ImplementationSpecific to second-route:use-annotation"
	)
	// withTwoRoutes is the annotations of an Ingress on which the Rollout has set a weight and two header
	// routes.
	withTwoRoutes := func() map[string]string {
		annotations := withHeaderRoute()
		annotations[secondAction] = toCanary
		annotations[secondCondition] = "[" + headerIs("Agent", "Firefox") + "]"
		annotations[managedAnnotation] = `{"rollout":["` + strings.Join([]string{stableAction, headerAction, headerCondition, secondAction, secondCondition}, `","`) + `"]}`
		return annotations
	}

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		ingress *ingressutil.Ingress
		want    ingressPatch
		wantErr string
		// wantPanic is for what the code does with an Ingress it cannot handle.
		wantPanic bool
	}{
		{
			name:    "a route that is there: its action, its condition and its path go, and the two are no longer listed",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable},
			},
		},
		{
			name:    "no route is there: nothing to send",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", atWeight10(), "stable-svc"),
		},
		{
			name:    "two routes that are there: both go",
			rollout: albRolloutWithRoutes("header-route", "second-route"),
			ingress: albIngress("ingress", withTwoRoutes(), "header-route", "second-route", "stable-svc"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					secondAction:      removed,
					secondCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable},
			},
		},
		{
			name:    "of two routes, the one that is there goes",
			rollout: albRolloutWithRoutes("second-route", "header-route"),
			ingress: albIngress("ingress", withHeaderRoute(), "header-route", "stable-svc"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable},
			},
		},
		{
			name:    "a route that the Rollout does not have in managedRoutes stays, whoever is listed with it",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", withTwoRoutes(), "header-route", "second-route", "stable-svc"),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: `{"rollout":["` + stableAction + `","` + secondAction + `","` + secondCondition + `"]}`,
				},
				rules: []string{toSecondRoute + ", " + toStable},
			},
		},
		{
			name: "an annotation prefix of the Rollout is the prefix of what goes",
			rollout: func() *v1alpha1.Rollout {
				ro := albRolloutWithRoutes("header-route")
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.AnnotationPrefix = "custom.example.com"
				return ro
			}(),
			ingress: albIngress("ingress", map[string]string{
				"custom.example.com/actions.stable-svc":      forwardTo("canary-svc", 10, "stable-svc", 90),
				"custom.example.com/actions.header-route":    toCanary,
				"custom.example.com/conditions.header-route": "[" + headerIs("Agent", "Chrome") + "]",
				headerAction:      toCanary,
				managedAnnotation: `{"rollout":["custom.example.com/actions.stable-svc","custom.example.com/actions.header-route","custom.example.com/conditions.header-route"]}`,
			}, "header-route", "stable-svc"),
			want: ingressPatch{
				annotations: map[string]string{
					"custom.example.com/actions.header-route":    removed,
					"custom.example.com/conditions.header-route": removed,
					managedAnnotation:                            `{"rollout":["custom.example.com/actions.stable-svc"]}`,
				},
				rules: []string{toStable},
			},
		},
		{
			// What the code does. As for a header route step without a match: a rule that had the path of
			// the route only is left without paths, and the API server refuses an Ingress with such a
			// rule.
			name:    "the path of a route is the only one of a rule: the rule is left without paths",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", withHeaderRoute(), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				ofTheRoute := networkingv1.IngressRule{IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
					Paths: []networkingv1.HTTPIngressPath{albPath("header-route")},
				}}}
				networking.Spec.Rules = append(networking.Spec.Rules, ofTheRoute)
				return ing
			}(),
			want: ingressPatch{
				annotations: map[string]string{
					headerAction:      removed,
					headerCondition:   removed,
					managedAnnotation: managesStableAction,
				},
				rules: []string{toStable, "no paths"},
			},
		},
		{
			// What the code does. The Rollout is put on the list of what is managed, with nothing, when it
			// was not on it: the removal writes to an Ingress that the Rollout has set no weight on yet.
			name:    "the Ingress does not list the Rollout: it is listed, with nothing",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", map[string]string{"alb.ingress.kubernetes.io/scheme": "internet-facing"}, "stable-svc"),
			want:    ingressPatch{annotations: map[string]string{managedAnnotation: `{"rollout":[]}`}},
		},
		{
			name:    "a list of what is managed that is not JSON is an error",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: albIngress("ingress", map[string]string{managedAnnotation: "test"}, "stable-svc"),
			wantErr: "invalid character 'e' in literal true (expecting 'r')",
		},
		{
			// What the code does. The list of what is managed is written into the map of the Ingress's
			// annotations, and an Ingress without any annotation has no map: "assignment to entry in nil
			// map". The controller asks for the removal before it sets a weight, in every pass over a
			// Rollout that is not in the middle of an update, so a Rollout with managedRoutes whose Ingress
			// has no annotation never gets as far as its first weight.
			name:      "the Ingress has no annotation at all: a panic",
			rollout:   albRolloutWithRoutes("header-route"),
			ingress:   albIngress("ingress", nil, "stable-svc"),
			wantPanic: true,
		},
		{
			// What the code does. The path of a route is looked for among the paths of every rule, and a
			// rule may have a host and no paths, which the API server takes: a nil pointer.
			name:    "a rule of the Ingress has no paths: a panic",
			rollout: albRolloutWithRoutes("header-route"),
			ingress: func() *ingressutil.Ingress {
				ing := albIngress("ingress", atWeight10(), "stable-svc")
				networking, _ := ing.GetNetworkingIngress()
				networking.Spec.Rules = append(networking.Spec.Rules, networkingv1.IngressRule{Host: "only-a-host.example.com"})
				return ing
			}(),
			wantPanic: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r, err := NewReconciler(ReconcilerConfig{Rollout: test.rollout})
			require.NoError(t, err)
			before := test.ingress.DeepCopy()

			if test.wantPanic {
				assert.Panics(t, func() { _, _, _ = r.removeManagedRoutesPatch(test.ingress) })
				return
			}
			patch, modified, err := r.removeManagedRoutesPatch(test.ingress)

			assert.Equal(t, before, test.ingress, "the Ingress that was read was changed")
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				assert.Nil(t, patch)
				assert.False(t, modified)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, describePatch(t, patch))
			assert.Equal(t, test.want.annotations != nil || test.want.rules != nil, modified, "whether there is something to send")
		})
	}
}

// TestWhenTheWeightsAreVerified is the table of whether the router asks AWS
// about the weights now, for which Ingresses, and what it does to the status
// it was given to write to before it asks: verification has to be switched
// on, and the Rollout has to be at a setWeight step of an update, or past
// its last step with the full weight asked for, or never have had its load
// balancer written into its status.
func TestWhenTheWeightsAreVerified(t *testing.T) {
	// updating is a Rollout in the middle of an update, at the step given, of the steps setWeight 10 and
	// pause.
	updating := func(step int32, change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
		ro := albRollout("ingress")
		ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}, {Pause: &v1alpha1.RolloutPause{}}}
		ro.Status.StableRS = "stable-hash"
		ro.Status.CurrentPodHash = "canary-hash"
		ro.Status.CurrentStepIndex = ptr.To(step)
		if change != nil {
			change(ro)
		}
		return ro
	}
	// found is what a status says about a load balancer once it was found.
	found := func(ingress string) v1alpha1.ALBStatus {
		return v1alpha1.ALBStatus{
			Ingress:           ingress,
			LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb-of-" + ingress, ARN: "arn:lb-of-" + ingress},
			CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary-tg-of-" + ingress},
			StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable-tg-of-" + ingress},
		}
	}
	// hasItsLoadBalancer says that the Rollout's own status has the load balancer already.
	hasItsLoadBalancer := func(ro *v1alpha1.Rollout) { ro.Status.ALB = ptr.To(found("ingress")) }
	on, off := ptr.To(true), ptr.To(false)

	tests := []struct {
		name    string
		verify  *bool
		rollout *v1alpha1.Rollout
		weight  int32
		// given is the status the router was given to write to, with its alb and its albs.
		givenALB  *v1alpha1.ALBStatus
		givenALBs []v1alpha1.ALBStatus
		// want is the Ingresses to ask AWS about; none says that AWS is not asked now.
		want     []string
		wantALB  *v1alpha1.ALBStatus
		wantALBs []v1alpha1.ALBStatus
	}{
		// Verification switched off.
		{
			name:      "switched off: AWS is not asked, and what the status says about load balancers is cleared",
			verify:    off,
			rollout:   updating(0, nil),
			weight:    10,
			givenALB:  ptr.To(found("ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress")},
		},
		{
			name:      "neither on nor off is off, as the controller's default is",
			rollout:   updating(0, nil),
			weight:    10,
			givenALB:  ptr.To(found("ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress")},
		},

		// Switched on: when.
		{
			name:     "at a setWeight step of an update: AWS is asked, and the status gets a place for what is found",
			verify:   on,
			rollout:  updating(0, nil),
			weight:   10,
			want:     []string{"ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:      "at a setWeight step of an update, for a Rollout that has its load balancer: asked again, and what the status has is kept",
			verify:    on,
			rollout:   updating(0, hasItsLoadBalancer),
			weight:    10,
			givenALB:  ptr.To(found("ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress")},
			want:      []string{"ingress"},
			wantALB:   ptr.To(found("ingress")),
			wantALBs:  []v1alpha1.ALBStatus{found("ingress")},
		},
		{
			name:      "at a pause step, for a Rollout that has its load balancer: not asked, and the status is left as it is",
			verify:    on,
			rollout:   updating(1, hasItsLoadBalancer),
			weight:    10,
			givenALB:  ptr.To(found("ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress")},
			wantALB:   ptr.To(found("ingress")),
			wantALBs:  []v1alpha1.ALBStatus{found("ingress")},
		},
		{
			name:   "at a pause step, for a Rollout that has its load balancers in albs only: not asked",
			verify: on,
			rollout: updating(1, func(ro *v1alpha1.Rollout) {
				ro.Status.ALBs = []v1alpha1.ALBStatus{found("ingress")}
			}),
			weight: 10,
		},
		{
			name:     "at a pause step, for a Rollout that never had its load balancer: asked, so that the status gets it",
			verify:   on,
			rollout:  updating(1, nil),
			weight:   10,
			want:     []string{"ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:   "a Rollout that is new and has no stable ReplicaSet yet: asked, so that the status gets its load balancer",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Status.StableRS = ""
			}),
			weight:   10,
			want:     []string{"ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:   "a Rollout without a stable ReplicaSet that has its load balancer: not asked",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Status.StableRS = ""
				hasItsLoadBalancer(ro)
			}),
			weight: 10,
		},
		{
			name:   "a Rollout that is not updating, although its step index is at a setWeight step: not asked",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Status.CurrentPodHash = ro.Status.StableRS
				hasItsLoadBalancer(ro)
			}),
			weight: 10,
		},
		{
			name:     "past the last step of an update with the full weight asked for: asked",
			verify:   on,
			rollout:  updating(2, hasItsLoadBalancer),
			weight:   100,
			givenALB: ptr.To(found("ingress")),
			want:     []string{"ingress"},
			wantALB:  ptr.To(found("ingress")),
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:    "past the last step of an update with less than the full weight asked for: not asked",
			verify:  on,
			rollout: updating(2, hasItsLoadBalancer),
			weight:  50,
		},
		{
			name:   "an update of a Rollout without steps, with the full weight asked for: asked",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.Steps = nil
				ro.Status.CurrentStepIndex = nil
				hasItsLoadBalancer(ro)
			}),
			weight:   100,
			want:     []string{"ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:   "the full weight is the Rollout's maxTrafficWeight: past the last step with it asked for, asked",
			verify: on,
			rollout: updating(2, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
				hasItsLoadBalancer(ro)
			}),
			weight:   1000,
			want:     []string{"ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:   "and with 100 of a maxTrafficWeight of 1000 asked for, not asked",
			verify: on,
			rollout: updating(2, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
				hasItsLoadBalancer(ro)
			}),
			weight: 100,
		},

		// Switched on: for which Ingresses, and the places in the status.
		{
			name:   "a Rollout with several Ingresses: all of them, and a place in albs for each",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress = ""
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses = []string{"ingress", "multi-ingress"}
			}),
			weight:   10,
			want:     []string{"ingress", "multi-ingress"},
			wantALB:  &v1alpha1.ALBStatus{},
			wantALBs: []v1alpha1.ALBStatus{{}, {}},
		},
		{
			name:   "several Ingresses, and albs has an entry for each: the entries are kept",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress = ""
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses = []string{"ingress", "multi-ingress"}
			}),
			weight:    10,
			givenALB:  ptr.To(found("multi-ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress"), found("multi-ingress")},
			want:      []string{"ingress", "multi-ingress"},
			wantALB:   ptr.To(found("multi-ingress")),
			wantALBs:  []v1alpha1.ALBStatus{found("ingress"), found("multi-ingress")},
		},
		{
			name:   "several Ingresses, and albs has fewer entries than that: albs is made anew, empty",
			verify: on,
			rollout: updating(0, func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress = ""
				ro.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses = []string{"ingress", "multi-ingress"}
			}),
			weight:    10,
			givenALB:  ptr.To(found("ingress")),
			givenALBs: []v1alpha1.ALBStatus{found("ingress")},
			want:      []string{"ingress", "multi-ingress"},
			wantALB:   ptr.To(found("ingress")),
			wantALBs:  []v1alpha1.ALBStatus{{}, {}},
		},
		{
			name:      "one Ingress, and albs has more than one entry: albs is made anew, empty",
			verify:    on,
			rollout:   updating(0, nil),
			weight:    10,
			givenALBs: []v1alpha1.ALBStatus{found("ingress"), found("multi-ingress")},
			want:      []string{"ingress"},
			wantALB:   &v1alpha1.ALBStatus{},
			wantALBs:  []v1alpha1.ALBStatus{{}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status := v1alpha1.RolloutStatus{ALB: test.givenALB, ALBs: test.givenALBs}
			r, err := NewReconciler(ReconcilerConfig{Rollout: test.rollout, VerifyWeight: test.verify, Status: &status})
			require.NoError(t, err)

			ingresses, verify := r.ingressesToVerify(test.weight)

			assert.Equal(t, test.want, ingresses)
			assert.Equal(t, test.want != nil, verify, "whether AWS is asked now")
			assert.Equal(t, v1alpha1.RolloutStatus{ALB: test.wantALB, ALBs: test.wantALBs}, status)
		})
	}
}

// eventList keeps the events the router records, each as "Type Reason:
// message", instead of sending them.
type eventList struct {
	events []string
}

func (e *eventList) Eventf(_ runtime.Object, opts record.EventOptions, format string, args ...any) {
	e.events = append(e.events, "Normal "+opts.EventReason+": "+fmt.Sprintf(format, args...))
}

func (e *eventList) Warnf(_ runtime.Object, opts record.EventOptions, format string, args ...any) {
	e.events = append(e.events, "Warning "+opts.EventReason+": "+fmt.Sprintf(format, args...))
}

func (e *eventList) K8sRecorder() k8srecord.EventRecorder {
	panic("the events of the router go through Eventf and Warnf")
}

// awsAnswers is AWS for these tests: the load balancers it has by DNS name,
// the target groups of each by the load balancer's ARN, and the error it
// answers a kind of question with, if any. asked is what it was asked.
type awsAnswers struct {
	loadBalancers   map[string]*elbv2types.LoadBalancer
	targetGroups    map[string][]aws.TargetGroupMeta
	findErr         error
	targetGroupsErr error
	asked           []string
}

func (a *awsAnswers) FindLoadBalancerByDNSName(_ context.Context, dnsName string) (*elbv2types.LoadBalancer, error) {
	a.asked = append(a.asked, "the load balancer "+dnsName)
	return a.loadBalancers[dnsName], a.findErr
}

func (a *awsAnswers) GetTargetGroupMetadata(_ context.Context, loadBalancerARN string) ([]aws.TargetGroupMeta, error) {
	a.asked = append(a.asked, "the target groups of "+loadBalancerARN)
	return a.targetGroups[loadBalancerARN], a.targetGroupsErr
}

func (a *awsAnswers) GetTargetGroupHealth(_ context.Context, targetGroupARN string) ([]elbv2types.TargetHealthDescription, error) {
	a.asked = append(a.asked, "the health of "+targetGroupARN)
	return nil, nil
}

const (
	// lbHostname is the hostname that the status of the Ingress of these
	// tests has, and lbARN the ARN of the load balancer behind it.
	lbHostname = "verify-weight-test-abc-123.us-west-2.elb.amazonaws.com"
	lbARN      = "arn:aws:elasticloadbalancing:us-east-2:123456789012:loadbalancer/app/lb-abc123-name/1234567890123456"
	canaryARN  = "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/canary-tg-abc123-name/1234567890123456"
	stableARN  = "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/stable-tg-abc123-name/1234567890123456"
)

// targetGroup is a target group as AWS describes it: name and ARN, the
// weight the listener of the load balancer forwards to it with, if any, and
// the tag by which the AWS load balancer controller says which Service of
// which Ingress it is for: "namespace/ingress-service:port".
func targetGroup(name, arn, resource string, weight *int32) aws.TargetGroupMeta {
	return aws.TargetGroupMeta{
		TargetGroup: elbv2types.TargetGroup{TargetGroupName: ptr.To(name), TargetGroupArn: ptr.To(arn)},
		Weight:      weight,
		Tags:        map[string]string{"ingress.k8s.aws/resource": resource},
	}
}

// ingressWithHostnames is albIngress with these hostnames in its status.
func ingressWithHostnames(name string, hostnames ...string) *ingressutil.Ingress {
	ing := albIngress(name, atWeight10(), "stable-svc")
	networking, _ := ing.GetNetworkingIngress()
	for _, hostname := range hostnames {
		networking.Status.LoadBalancer.Ingress = append(networking.Status.LoadBalancer.Ingress, networkingv1.IngressLoadBalancerIngress{Hostname: hostname})
	}
	return ing
}

// TestWeightsOfAnIngressAtAWS is the table of what verifying the weights
// does for one Ingress: what it asks AWS, what it writes into the status,
// which events it records, how many weights it counts as being what was
// asked for, and when it ends the verification as a whole.
func TestWeightsOfAnIngressAtAWS(t *testing.T) {
	theLoadBalancer := map[string]*elbv2types.LoadBalancer{lbHostname: {
		LoadBalancerName: ptr.To("lb-abc123-name"),
		LoadBalancerArn:  ptr.To(lbARN),
		DNSName:          ptr.To(lbHostname),
	}}
	// canaryAndStable is the two target groups of the Ingress "ingress", with these weights.
	canaryAndStable := func(canary, stable int32) []aws.TargetGroupMeta {
		return []aws.TargetGroupMeta{
			targetGroup("canary-tg-abc123-name", canaryARN, "default/ingress-canary-svc:443", ptr.To(canary)),
			targetGroup("stable-tg-abc123-name", stableARN, "default/ingress-stable-svc:443", ptr.To(stable)),
		}
	}
	// experiments is two more target groups, for the Services ex-svc-1 and ex-svc-2.
	experiments := func(weight1, weight2 int32) []aws.TargetGroupMeta {
		return []aws.TargetGroupMeta{
			targetGroup("ex-svc-1-tg-abc123-name", "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/ex-svc-1-tg-abc123-name/123456789012345", "default/ingress-ex-svc-1:443", ptr.To(weight1)),
			targetGroup("ex-svc-2-tg-abc123-name", "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/ex-svc-2-tg-abc123-name/123456789012345", "default/ingress-ex-svc-2:443", ptr.To(weight2)),
		}
	}
	twoExperiments := []v1alpha1.WeightDestination{{ServiceName: "ex-svc-1", PodTemplateHash: "abc123", Weight: 2}, {ServiceName: "ex-svc-2", PodTemplateHash: "def456", Weight: 3}}
	// found is what the status says about the load balancer and the two target groups once they are found. A
	// full name is the end of the ARN: for a load balancer what follows its second "/", which leaves out the
	// "app" that AWS has in a load balancer's full name; for a target group what follows its first.
	found := v1alpha1.ALBStatus{
		Ingress:           "ingress",
		LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb-abc123-name", ARN: lbARN, FullName: "lb-abc123-name/1234567890123456"},
		CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary-tg-abc123-name", ARN: canaryARN, FullName: "canary-tg-abc123-name/1234567890123456"},
		StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable-tg-abc123-name", ARN: stableARN, FullName: "stable-tg-abc123-name/1234567890123456"},
	}
	onlyTheLoadBalancer := v1alpha1.ALBStatus{Ingress: "ingress", LoadBalancer: found.LoadBalancer}
	askedBoth := []string{"the load balancer " + lbHostname, "the target groups of " + lbARN}
	const (
		canaryVerified = "Normal TargetGroupVerified: Service canary-svc (TargetGroup " + canaryARN + ") verified: canary weight 10 set"
		ex1ARN         = "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/ex-svc-1-tg-abc123-name/123456789012345"
		ex2ARN         = "arn:aws:elasticloadbalancing:us-east-2:123456789012:targetgroup/ex-svc-2-tg-abc123-name/123456789012345"
	)

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		// ingress is the Ingress as it was read, and index which of the Rollout's Ingresses it is.
		ingress *ingressutil.Ingress
		index   int
		weight  int32
		extra   []v1alpha1.WeightDestination
		aws     *awsAnswers
		// given is status.albs as the router was given it, with a place for each Ingress; status.alb is empty.
		given []v1alpha1.ALBStatus
		// want is how many weights are as asked for.
		want     int
		wantStop bool
		wantErr  string
		// wantALB and wantALBs are the status afterwards.
		wantALB    v1alpha1.ALBStatus
		wantALBs   []v1alpha1.ALBStatus
		wantEvents []string
		wantAsked  []string
	}{
		// The load balancer.
		{
			name:       "AWS has no load balancer for the hostname: the verification ends as not verified, with a warning and without an error",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     10,
			aws:        &awsAnswers{},
			given:      []v1alpha1.ALBStatus{{}},
			wantStop:   true,
			wantALBs:   []v1alpha1.ALBStatus{{}},
			wantEvents: []string{"Warning LoadBalancerNotFound: Failed to find load balancer: " + lbHostname},
			wantAsked:  []string{"the load balancer " + lbHostname},
		},
		{
			name:    "a load balancer without an ARN is as good as none",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{loadBalancers: map[string]*elbv2types.LoadBalancer{lbHostname: {
				LoadBalancerName: ptr.To("lb-abc123-name"),
				DNSName:          ptr.To(lbHostname),
			}}},
			given:      []v1alpha1.ALBStatus{{}},
			wantStop:   true,
			wantALBs:   []v1alpha1.ALBStatus{{}},
			wantEvents: []string{"Warning LoadBalancerNotFound: Failed to find load balancer: " + lbHostname},
			wantAsked:  []string{"the load balancer " + lbHostname},
		},
		{
			name:      "the Ingress has no hostname yet: AWS is not asked, nothing is counted, and the verification goes on",
			rollout:   albRollout("ingress"),
			ingress:   ingressWithHostnames("ingress"),
			weight:    10,
			aws:       &awsAnswers{loadBalancers: theLoadBalancer},
			given:     []v1alpha1.ALBStatus{{}},
			wantALBs:  []v1alpha1.ALBStatus{{}},
			wantAsked: nil,
		},
		{
			name:     "a load balancer entry of the Ingress without a hostname is passed over",
			rollout:  albRollout("ingress"),
			ingress:  ingressWithHostnames("ingress", ""),
			weight:   10,
			aws:      &awsAnswers{loadBalancers: theLoadBalancer},
			given:    []v1alpha1.ALBStatus{{}},
			wantALBs: []v1alpha1.ALBStatus{{}},
		},
		{
			name:       "AWS cannot be asked for the load balancer: the verification ends with the error and a warning",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     10,
			aws:        &awsAnswers{findErr: errors.New("AccessDenied: not authorized to perform elasticloadbalancing:DescribeLoadBalancers")},
			given:      []v1alpha1.ALBStatus{{}},
			wantStop:   true,
			wantErr:    "AccessDenied: not authorized to perform elasticloadbalancing:DescribeLoadBalancers",
			wantALBs:   []v1alpha1.ALBStatus{{}},
			wantEvents: []string{"Warning TargetGroupVerifyError: Failed to verify Service canary-svc (TargetGroup unknown): AccessDenied: not authorized to perform elasticloadbalancing:DescribeLoadBalancers"},
			wantAsked:  []string{"the load balancer " + lbHostname},
		},
		{
			name:    "AWS cannot be asked for the target groups: the same, and the status has the load balancer by then",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{
				loadBalancers:   theLoadBalancer,
				targetGroups:    map[string][]aws.TargetGroupMeta{lbARN: canaryAndStable(10, 90)},
				targetGroupsErr: errors.New("Throttling: Rate exceeded"),
			},
			given:      []v1alpha1.ALBStatus{{}},
			wantStop:   true,
			wantErr:    "Throttling: Rate exceeded",
			wantALB:    onlyTheLoadBalancer,
			wantALBs:   []v1alpha1.ALBStatus{onlyTheLoadBalancer},
			wantEvents: []string{"Warning TargetGroupVerifyError: Failed to verify Service canary-svc (TargetGroup unknown): Throttling: Rate exceeded"},
			wantAsked:  askedBoth,
		},

		// The weight of the canary.
		{
			name:       "the canary's target group has another weight than was asked for: not counted, a warning, and the status has what was found",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     10,
			aws:        &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: canaryAndStable(11, 89)}},
			given:      []v1alpha1.ALBStatus{{}},
			want:       0,
			wantALB:    found,
			wantALBs:   []v1alpha1.ALBStatus{found},
			wantEvents: []string{"Warning TargetGroupUnverified: Service canary-svc (TargetGroup " + canaryARN + ") not verified: canary weight 10 not yet set (current: 11)"},
			wantAsked:  askedBoth,
		},
		{
			// The weight of the stable Service's target group is not compared with anything: here it is 11
			// where 90 would be right.
			name:       "the canary's target group has the weight: counted, with an event; the weight of the stable one is not looked at",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     10,
			aws:        &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: canaryAndStable(10, 11)}},
			given:      []v1alpha1.ALBStatus{{}},
			want:       1,
			wantALB:    found,
			wantALBs:   []v1alpha1.ALBStatus{found},
			wantEvents: []string{canaryVerified},
			wantAsked:  askedBoth,
		},
		{
			name:       "the same for the full weight",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     100,
			aws:        &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: canaryAndStable(100, 0)}},
			given:      []v1alpha1.ALBStatus{{}},
			want:       1,
			wantALB:    found,
			wantALBs:   []v1alpha1.ALBStatus{found},
			wantEvents: []string{"Normal TargetGroupVerified: Service canary-svc (TargetGroup " + canaryARN + ") verified: canary weight 100 set"},
			wantAsked:  askedBoth,
		},
		{
			name:    "a target group that no listener forwards to has no weight: it is in the status, and nothing is counted or recorded",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: {
				targetGroup("canary-tg-abc123-name", canaryARN, "default/ingress-canary-svc:443", nil),
				targetGroup("stable-tg-abc123-name", stableARN, "default/ingress-stable-svc:443", nil),
			}}},
			given:     []v1alpha1.ALBStatus{{}},
			want:      0,
			wantALB:   found,
			wantALBs:  []v1alpha1.ALBStatus{found},
			wantAsked: askedBoth,
		},
		{
			name:    "target groups of another Ingress, of another port and of another namespace are not this Ingress's",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: {
				targetGroup("other-ingress", "arn:other/ingress/1", "default/multi-ingress-canary-svc:443", ptr.To[int32](10)),
				targetGroup("other-port", "arn:other/port/1", "default/ingress-canary-svc:80", ptr.To[int32](10)),
				targetGroup("other-namespace", "arn:other/namespace/1", "elsewhere/ingress-canary-svc:443", ptr.To[int32](10)),
				targetGroup("other-stable", "arn:other/stable/1", "default/multi-ingress-stable-svc:443", ptr.To[int32](90)),
			}}},
			given:     []v1alpha1.ALBStatus{{}},
			want:      0,
			wantALB:   onlyTheLoadBalancer,
			wantALBs:  []v1alpha1.ALBStatus{onlyTheLoadBalancer},
			wantAsked: askedBoth,
		},
		{
			name: "with ping and pong the canary is the one of the two that is not stable",
			rollout: func() *v1alpha1.Rollout {
				ro := albRollout("ingress")
				ro.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping-service", PongService: "pong-service"}
				ro.Status.Canary.StablePingPong = v1alpha1.PPPing
				return ro
			}(),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: {
				targetGroup("pong-tg", "arn:targetgroup/pong-tg/1", "default/ingress-pong-service:443", ptr.To[int32](10)),
				targetGroup("ping-tg", "arn:targetgroup/ping-tg/1", "default/ingress-ping-service:443", ptr.To[int32](90)),
				targetGroup("canary-tg-abc123-name", canaryARN, "default/ingress-canary-svc:443", ptr.To[int32](55)),
			}}},
			given: []v1alpha1.ALBStatus{{}},
			want:  1,
			wantALB: v1alpha1.ALBStatus{
				Ingress:           "ingress",
				LoadBalancer:      found.LoadBalancer,
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "pong-tg", ARN: "arn:targetgroup/pong-tg/1", FullName: "pong-tg/1"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "ping-tg", ARN: "arn:targetgroup/ping-tg/1", FullName: "ping-tg/1"},
			},
			wantALBs: []v1alpha1.ALBStatus{{
				Ingress:           "ingress",
				LoadBalancer:      found.LoadBalancer,
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "pong-tg", ARN: "arn:targetgroup/pong-tg/1", FullName: "pong-tg/1"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "ping-tg", ARN: "arn:targetgroup/ping-tg/1", FullName: "ping-tg/1"},
			}},
			wantEvents: []string{"Normal TargetGroupVerified: Service pong-service (TargetGroup arn:targetgroup/pong-tg/1) verified: canary weight 10 set"},
			wantAsked:  askedBoth,
		},

		// The full names in the status.
		{
			name:    "ARNs that are not of the form AWS gives them: the status has them, with no full name",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{
				loadBalancers: map[string]*elbv2types.LoadBalancer{lbHostname: {LoadBalancerName: ptr.To("lb-abc123-name"), LoadBalancerArn: ptr.To("lb-abc123-arn"), DNSName: ptr.To(lbHostname)}},
				targetGroups: map[string][]aws.TargetGroupMeta{"lb-abc123-arn": {
					targetGroup("canary-tg-abc123-name", "canary-tg-abc123-arn", "default/ingress-canary-svc:443", ptr.To[int32](10)),
					targetGroup("stable-tg-abc123-name", "stable-tg-abc123-arn", "default/ingress-stable-svc:443", ptr.To[int32](90)),
				}},
			},
			given: []v1alpha1.ALBStatus{{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "before", ARN: "before", FullName: "a/full-name/from-before"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "before", ARN: "before", FullName: "a/full-name/from-before"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "before", ARN: "before", FullName: "a/full-name/from-before"},
			}},
			want: 1,
			wantALB: v1alpha1.ALBStatus{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb-abc123-name", ARN: "lb-abc123-arn"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary-tg-abc123-name", ARN: "canary-tg-abc123-arn"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable-tg-abc123-name", ARN: "stable-tg-abc123-arn"},
			},
			wantALBs: []v1alpha1.ALBStatus{{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb-abc123-name", ARN: "lb-abc123-arn"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary-tg-abc123-name", ARN: "canary-tg-abc123-arn"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable-tg-abc123-name", ARN: "stable-tg-abc123-arn"},
			}},
			wantEvents: []string{"Normal TargetGroupVerified: Service canary-svc (TargetGroup canary-tg-abc123-arn) verified: canary weight 10 set"},
			wantAsked:  []string{"the load balancer " + lbHostname, "the target groups of lb-abc123-arn"},
		},
		{
			name:    "an ARN with one part after the first slash: a full name for a target group, none for a load balancer",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			aws: &awsAnswers{
				loadBalancers: map[string]*elbv2types.LoadBalancer{lbHostname: {LoadBalancerName: ptr.To("lb"), LoadBalancerArn: ptr.To("arn:loadbalancer/lb"), DNSName: ptr.To(lbHostname)}},
				targetGroups: map[string][]aws.TargetGroupMeta{"arn:loadbalancer/lb": {
					targetGroup("canary", "arn:targetgroup/canary", "default/ingress-canary-svc:443", ptr.To[int32](10)),
					targetGroup("stable", "arn:targetgroup/stable", "default/ingress-stable-svc:443", ptr.To[int32](90)),
				}},
			},
			given: []v1alpha1.ALBStatus{{}},
			want:  1,
			wantALB: v1alpha1.ALBStatus{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb", ARN: "arn:loadbalancer/lb"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary", ARN: "arn:targetgroup/canary", FullName: "canary"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable", ARN: "arn:targetgroup/stable", FullName: "stable"},
			},
			wantALBs: []v1alpha1.ALBStatus{{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "lb", ARN: "arn:loadbalancer/lb"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "canary", ARN: "arn:targetgroup/canary", FullName: "canary"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "stable", ARN: "arn:targetgroup/stable", FullName: "stable"},
			}},
			wantEvents: []string{"Normal TargetGroupVerified: Service canary-svc (TargetGroup arn:targetgroup/canary) verified: canary weight 10 set"},
			wantAsked:  []string{"the load balancer " + lbHostname, "the target groups of arn:loadbalancer/lb"},
		},

		// Experiment Services.
		{
			name:       "experiment Services that have no target group: the canary is counted, they are not, and nothing says so",
			rollout:    albRollout("ingress"),
			ingress:    ingressWithHostnames("ingress", lbHostname),
			weight:     10,
			extra:      twoExperiments,
			aws:        &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: canaryAndStable(10, 85)}},
			given:      []v1alpha1.ALBStatus{{}},
			want:       1,
			wantALB:    found,
			wantALBs:   []v1alpha1.ALBStatus{found},
			wantEvents: []string{canaryVerified},
			wantAsked:  askedBoth,
		},
		{
			name:    "experiment Services whose target groups have other weights than theirs: not counted, a warning for each",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			extra:   twoExperiments,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{
				lbARN: append(canaryAndStable(10, 85), experiments(100, 100)...),
			}},
			given:    []v1alpha1.ALBStatus{{}},
			want:     1,
			wantALB:  found,
			wantALBs: []v1alpha1.ALBStatus{found},
			wantEvents: []string{
				canaryVerified,
				"Warning TargetGroupUnverified: Service ex-svc-1 (TargetGroup " + ex1ARN + ") not verified: canary weight 2 not yet set (current: 100)",
				"Warning TargetGroupUnverified: Service ex-svc-2 (TargetGroup " + ex2ARN + ") not verified: canary weight 3 not yet set (current: 100)",
			},
			wantAsked: askedBoth,
		},
		{
			name:    "experiment Services whose target groups have their weights: each is counted, with an event",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname),
			weight:  10,
			extra:   twoExperiments,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{
				lbARN: append(experiments(2, 3), canaryAndStable(10, 85)...),
			}},
			given:    []v1alpha1.ALBStatus{{}},
			want:     3,
			wantALB:  found,
			wantALBs: []v1alpha1.ALBStatus{found},
			wantEvents: []string{
				"Normal TargetGroupVerified: Service ex-svc-1 (TargetGroup " + ex1ARN + ") verified: canary weight 2 set",
				"Normal TargetGroupVerified: Service ex-svc-2 (TargetGroup " + ex2ARN + ") verified: canary weight 3 set",
				canaryVerified,
			},
			wantAsked: askedBoth,
		},

		// More than one load balancer, more than one Ingress.
		{
			// What the code does. Each hostname of the Ingress is a load balancer of its own, and the canary
			// is counted once for each that has it at the weight: 2 here, for one Ingress, which the
			// verdict takes for "not verified" (TestWeightsVerified). The status has the load balancer that
			// came last.
			name:    "an Ingress with two hostnames, both load balancers at the weight: the canary is counted twice",
			rollout: albRollout("ingress"),
			ingress: ingressWithHostnames("ingress", lbHostname, "second-"+lbHostname),
			weight:  10,
			aws: &awsAnswers{
				loadBalancers: map[string]*elbv2types.LoadBalancer{
					lbHostname:             theLoadBalancer[lbHostname],
					"second-" + lbHostname: {LoadBalancerName: ptr.To("second-lb"), LoadBalancerArn: ptr.To("arn:loadbalancer/app/second-lb/1"), DNSName: ptr.To("second-" + lbHostname)},
				},
				targetGroups: map[string][]aws.TargetGroupMeta{
					lbARN: canaryAndStable(10, 90),
					"arn:loadbalancer/app/second-lb/1": {
						targetGroup("second-canary", "arn:targetgroup/second-canary/1", "default/ingress-canary-svc:443", ptr.To[int32](10)),
					},
				},
			},
			given: []v1alpha1.ALBStatus{{}},
			want:  2,
			wantALB: v1alpha1.ALBStatus{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "second-lb", ARN: "arn:loadbalancer/app/second-lb/1", FullName: "second-lb/1"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "second-canary", ARN: "arn:targetgroup/second-canary/1", FullName: "second-canary/1"},
				StableTargetGroup: found.StableTargetGroup,
			},
			wantALBs: []v1alpha1.ALBStatus{{
				Ingress:           "ingress",
				LoadBalancer:      v1alpha1.AwsResourceRef{Name: "second-lb", ARN: "arn:loadbalancer/app/second-lb/1", FullName: "second-lb/1"},
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "second-canary", ARN: "arn:targetgroup/second-canary/1", FullName: "second-canary/1"},
				StableTargetGroup: found.StableTargetGroup,
			}},
			wantEvents: []string{
				canaryVerified,
				"Normal TargetGroupVerified: Service canary-svc (TargetGroup arn:targetgroup/second-canary/1) verified: canary weight 10 set",
			},
			wantAsked: []string{
				"the load balancer " + lbHostname, "the target groups of " + lbARN,
				"the load balancer second-" + lbHostname, "the target groups of arn:loadbalancer/app/second-lb/1",
			},
		},
		{
			// status.alb, which has room for one load balancer, is written for every Ingress in turn: after
			// the last it is that one's.
			name:    "the second Ingress of a Rollout: its place in status.albs is written, the first one's is left, and status.alb is now the second's",
			rollout: albRollout("ingress", "multi-ingress"),
			ingress: ingressWithHostnames("multi-ingress", lbHostname),
			index:   1,
			weight:  10,
			aws: &awsAnswers{loadBalancers: theLoadBalancer, targetGroups: map[string][]aws.TargetGroupMeta{lbARN: {
				targetGroup("multi-ingress-canary-tg-abc123-name", "arn:targetgroup/multi-ingress-canary-tg-abc123-name/1", "default/multi-ingress-canary-svc:443", ptr.To[int32](10)),
				targetGroup("multi-ingress-stable-tg-abc123-name", "arn:targetgroup/multi-ingress-stable-tg-abc123-name/1", "default/multi-ingress-stable-svc:443", ptr.To[int32](90)),
				targetGroup("canary-tg-abc123-name", canaryARN, "default/ingress-canary-svc:443", ptr.To[int32](11)),
			}}},
			given: []v1alpha1.ALBStatus{found, {}},
			want:  1,
			wantALB: v1alpha1.ALBStatus{
				Ingress:           "multi-ingress",
				LoadBalancer:      found.LoadBalancer,
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "multi-ingress-canary-tg-abc123-name", ARN: "arn:targetgroup/multi-ingress-canary-tg-abc123-name/1", FullName: "multi-ingress-canary-tg-abc123-name/1"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "multi-ingress-stable-tg-abc123-name", ARN: "arn:targetgroup/multi-ingress-stable-tg-abc123-name/1", FullName: "multi-ingress-stable-tg-abc123-name/1"},
			},
			wantALBs: []v1alpha1.ALBStatus{found, {
				Ingress:           "multi-ingress",
				LoadBalancer:      found.LoadBalancer,
				CanaryTargetGroup: v1alpha1.AwsResourceRef{Name: "multi-ingress-canary-tg-abc123-name", ARN: "arn:targetgroup/multi-ingress-canary-tg-abc123-name/1", FullName: "multi-ingress-canary-tg-abc123-name/1"},
				StableTargetGroup: v1alpha1.AwsResourceRef{Name: "multi-ingress-stable-tg-abc123-name", ARN: "arn:targetgroup/multi-ingress-stable-tg-abc123-name/1", FullName: "multi-ingress-stable-tg-abc123-name/1"},
			}},
			wantEvents: []string{"Normal TargetGroupVerified: Service canary-svc (TargetGroup arn:targetgroup/multi-ingress-canary-tg-abc123-name/1) verified: canary weight 10 set"},
			wantAsked:  askedBoth,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events := &eventList{}
			status := v1alpha1.RolloutStatus{ALB: &v1alpha1.ALBStatus{}, ALBs: test.given}
			r, err := NewReconciler(ReconcilerConfig{Rollout: test.rollout, Recorder: events, Status: &status, VerifyWeight: ptr.To(true)})
			require.NoError(t, err)
			r.aws = test.aws
			before := test.ingress.DeepCopy()
			name := test.ingress.GetName()

			verified, stop, err := r.verifyWeightsOfIngress(context.Background(), test.index, name, test.ingress, test.weight, test.extra...)

			if test.wantErr != "" {
				assert.EqualError(t, err, test.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, test.wantStop, stop, "whether the verification ends here")
			if !test.wantStop {
				assert.Equal(t, test.want, verified, "how many weights are as asked for")
			}
			assert.Equal(t, v1alpha1.RolloutStatus{ALB: &test.wantALB, ALBs: test.wantALBs}, status)
			assert.Equal(t, test.wantEvents, events.events)
			assert.Equal(t, test.wantAsked, test.aws.asked)
			assert.Equal(t, before, test.ingress, "the Ingress that was read was changed")
		})
	}
}

// TestWeightsVerified is the table of the verdict over all Ingresses of a
// Rollout: from how many weights were counted as being what was asked for
// (TestWeightsOfAnIngressAtAWS), whether the weights are verified.
func TestWeightsVerified(t *testing.T) {
	tests := []struct {
		name         string
		counted      int
		ingresses    int
		destinations int
		want         bool
	}{
		{name: "one Ingress, its canary at the weight", counted: 1, ingresses: 1, want: true},
		{name: "one Ingress, its canary not at the weight", counted: 0, ingresses: 1, want: false},
		{name: "one Ingress and two experiment Services, all three at their weights", counted: 3, ingresses: 1, destinations: 2, want: true},
		{name: "one Ingress and two experiment Services, the canary alone at its weight", counted: 1, ingresses: 1, destinations: 2, want: false},
		{name: "two Ingresses, both canaries at the weight", counted: 2, ingresses: 2, want: true},
		{name: "two Ingresses, one canary at the weight", counted: 1, ingresses: 2, want: false},
		{
			// What the code does. Two Ingresses with two experiment Services have six target groups whose
			// weights are compared, three for each Ingress, and four of them at their weight are enough:
			// the canary and the experiments of one Ingress and the canary of the other, for one.
			name:    "two Ingresses and two experiment Services: four of the six weights are enough",
			counted: 4, ingresses: 2, destinations: 2, want: true,
		},
		{
			// What the code does. And when all six are at their weights the count is not the one that is
			// looked for: such a Rollout is not verified until two of them are off again.
			name:    "two Ingresses and two experiment Services: all six weights are too many",
			counted: 6, ingresses: 2, destinations: 2, want: false,
		},
		{
			// What the code does. An Ingress with two hostnames has two load balancers, and its canary is
			// counted for each: with both at the weight the count is 2 for one Ingress.
			name:    "one Ingress with two load balancers, both at the weight: too many",
			counted: 2, ingresses: 1, want: false,
		},
		{name: "no Ingress yet has a hostname: nothing counted, not verified", counted: 0, ingresses: 2, destinations: 1, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, weightsVerified(test.counted, test.ingresses, test.destinations))
		})
	}
}

// TestTheAWSClientOfTheRouter: a router that is given an AWS client asks AWS
// with it. One that is given none, as the controller's is, builds the client
// of the AWS SDK itself; building it needs no network and no credentials.
func TestTheAWSClientOfTheRouter(t *testing.T) {
	given := &awsAnswers{}
	r, err := NewReconciler(ReconcilerConfig{Rollout: albRollout("ingress"), AWS: given})
	require.NoError(t, err)
	assert.Same(t, given, r.aws)

	r, err = NewReconciler(ReconcilerConfig{Rollout: albRollout("ingress")})
	require.NoError(t, err)
	assert.IsType(t, &aws.ClientAdapter{}, r.aws)
}
