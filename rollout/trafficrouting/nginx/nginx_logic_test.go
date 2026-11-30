package nginx

// Tests of what the nginx router decides, called with values: a Rollout, an
// Ingress as it would be read from the controller's cache, and what is asked
// for. None of them has a client, a lister or a cluster. What the router
// reads from and writes to a cluster is tested in test/e2e.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// TestWhatTheRouterAnswersWithoutAnIngress is about what the router is asked
// and answers without looking at anything: its type, and the four things an
// nginx Ingress has nothing for, header routes, mirror routes, their removal
// and the hashes of the ReplicaSets. A weight is never verified: the answer
// is "not known", which is no answer and no error. The router of this test
// has no way to an Ingress and no recorder: a read, a write or an event
// would be a call on nil.
func TestWhatTheRouterAnswersWithoutAnIngress(t *testing.T) {
	for name, ro := range map[string]*v1alpha1.Rollout{
		"a Rollout with one stable Ingress":       fakeRollout(stableService, canaryService, StableIngress, nil),
		"a Rollout with several stable Ingresses": fakeRollout(stableService, canaryService, "", []string{StableIngress, StableIngresses}),
	} {
		t.Run(name, func(t *testing.T) {
			r := NewReconciler(ReconcilerConfig{Rollout: ro})

			assert.Equal(t, "Nginx", r.Type())
			require.NotPanics(t, func() {
				assert.NoError(t, r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
					Name:  "header-route",
					Match: []v1alpha1.HeaderRoutingMatch{{HeaderName: "agent", HeaderValue: &v1alpha1.StringMatch{Exact: "firefox"}}},
				}))
				assert.NoError(t, r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
					Name:  "mirror-route",
					Match: []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: "GET"}}},
				}))
				assert.NoError(t, r.RemoveManagedRoutes())
				assert.NoError(t, r.UpdateHash("canary-hash", "stable-hash"))
				verified, err := r.VerifyWeight(10)
				assert.NoError(t, err)
				assert.Nil(t, verified)
			}, "the router reached for an Ingress or for its recorder")
		})
	}
}

const (
	canaryAnnotation = "nginx.ingress.kubernetes.io/canary"
	weightAnnotation = "nginx.ingress.kubernetes.io/canary-weight"
	// rolloutUID is the UID of the Rollout of these tests.
	rolloutUID = "4b712b69-5de9-11ea-a10a-0a9ba5899dd2"
)

// nginxRollout is the Rollout "rollout" with a UID, as one that is stored
// has, that routes with the stable Ingress "stable-ingress".
func nginxRollout(change func(ro *v1alpha1.Rollout)) *v1alpha1.Rollout {
	ro := fakeRollout(stableService, canaryService, StableIngress, nil)
	ro.UID = rolloutUID
	if change != nil {
		change(ro)
	}
	return ro
}

// nginxRouter is the router for a Rollout, with no way to an Ingress and no
// recorder.
func nginxRouter(ro *v1alpha1.Rollout) *Reconciler {
	return NewReconciler(ReconcilerConfig{Rollout: ro, ControllerKind: v1alpha1.SchemeGroupVersion.WithKind("Rollout")})
}

// ownedByTheRollout is the owner reference that says an object is
// controlled by the Rollout of nginxRollout.
func ownedByTheRollout() []metav1.OwnerReference {
	return []metav1.OwnerReference{{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "Rollout",
		Name:               "rollout",
		UID:                rolloutUID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}}
}

// pathTo is a path of an Ingress to port 80 of a Service.
func pathTo(path, service string) networkingv1.HTTPIngressPath {
	pathType := networkingv1.PathTypePrefix
	return networkingv1.HTTPIngressPath{
		Path:     path,
		PathType: &pathType,
		Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
			Name: service,
			Port: networkingv1.ServiceBackendPort{Number: 80},
		}},
	}
}

// ruleOf is a rule of an Ingress for a host with these paths.
func ruleOf(host string, paths ...networkingv1.HTTPIngressPath) networkingv1.IngressRule {
	return networkingv1.IngressRule{
		Host:             host,
		IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: paths}},
	}
}

// stableIngressOf is a stable Ingress "stable-ingress" as the controller's
// cache hands it over, with these rules.
func stableIngressOf(rules ...networkingv1.IngressRule) *networkingv1.Ingress {
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: StableIngress, Namespace: metav1.NamespaceDefault, ResourceVersion: "41", UID: "stable-uid"},
		Spec:       networkingv1.IngressSpec{Rules: rules},
	}
}

// TestCanaryIngressARolloutWants is the table of the canary Ingress that the
// router wants next to a stable Ingress of networking.k8s.io/v1: what it
// takes over from the stable Ingress, what it leaves, and what the Rollout
// adds. want is the whole object; a row may say how it differs from the one
// of the first row.
func TestCanaryIngressARolloutWants(t *testing.T) {
	const name = "rollout-stable-ingress-canary"
	// plain is the canary Ingress for a stable Ingress with one rule and one path to the stable Service, at
	// a weight of 10. It has no namespace: that is given when it is created.
	plain := func(change func(canary *networkingv1.Ingress)) *networkingv1.Ingress {
		canary := &networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:            name,
				Annotations:     map[string]string{canaryAnnotation: "true", weightAnnotation: "10"},
				OwnerReferences: ownedByTheRollout(),
			},
			Spec: networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{ruleOf("example.com", pathTo("/", canaryService))}},
		}
		if change != nil {
			change(canary)
		}
		return canary
	}
	stable := func(change func(stable *networkingv1.Ingress)) *networkingv1.Ingress {
		ing := stableIngressOf(ruleOf("example.com", pathTo("/", stableService)))
		if change != nil {
			change(ing)
		}
		return ing
	}
	toAResource := networkingv1.HTTPIngressPath{
		Path:     "/assets",
		PathType: ptr.To(networkingv1.PathTypePrefix),
		Backend:  networkingv1.IngressBackend{Resource: &corev1.TypedLocalObjectReference{APIGroup: ptr.To("example.com"), Kind: "Bucket", Name: "assets"}},
	}

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		stable  *networkingv1.Ingress
		weight  int32
		want    *networkingv1.Ingress
		wantErr string
		// wantPanic is for what the code does with an Ingress it cannot read.
		wantPanic bool
	}{
		{
			name:    "the rule of the stable Ingress with the canary Service in place of the stable one, the two canary annotations, and the Rollout as owner",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			weight:  10,
			want:    plain(nil),
		},
		{
			name:    "a weight of 0",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			weight:  0,
			want:    plain(func(canary *networkingv1.Ingress) { canary.Annotations[weightAnnotation] = "0" }),
		},
		{
			name:    "a weight of 100",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			weight:  100,
			want:    plain(func(canary *networkingv1.Ingress) { canary.Annotations[weightAnnotation] = "100" }),
		},

		// What is taken over from the stable Ingress.
		{
			name:    "the class of the stable Ingress, when it is given as ingressClassName",
			rollout: nginxRollout(nil),
			stable:  stable(func(stable *networkingv1.Ingress) { stable.Spec.IngressClassName = ptr.To("nginx-internal") }),
			weight:  10,
			want:    plain(func(canary *networkingv1.Ingress) { canary.Spec.IngressClassName = ptr.To("nginx-internal") }),
		},
		{
			name:    "the class of the stable Ingress, when it is given as the annotation",
			rollout: nginxRollout(nil),
			stable: stable(func(stable *networkingv1.Ingress) {
				stable.Annotations = map[string]string{"kubernetes.io/ingress.class": "nginx-foo"}
			}),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Annotations["kubernetes.io/ingress.class"] = "nginx-foo"
			}),
		},
		{
			name:    "the TLS entries of the stable Ingress",
			rollout: nginxRollout(nil),
			stable: stable(func(stable *networkingv1.Ingress) {
				stable.Spec.TLS = []networkingv1.IngressTLS{
					{Hosts: []string{"example.com"}, SecretName: "tls-secret-name"},
					{Hosts: []string{"bar.com", "baz.com"}, SecretName: "tls-secret-name-two"},
				}
			}),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Spec.TLS = []networkingv1.IngressTLS{
					{Hosts: []string{"example.com"}, SecretName: "tls-secret-name"},
					{Hosts: []string{"bar.com", "baz.com"}, SecretName: "tls-secret-name-two"},
				}
			}),
		},
		{
			name:    "nothing else: not the labels, the other annotations or the default backend of the stable Ingress",
			rollout: nginxRollout(nil),
			stable: stable(func(stable *networkingv1.Ingress) {
				stable.Labels = map[string]string{"team": "payments"}
				stable.Annotations = map[string]string{"nginx.ingress.kubernetes.io/rewrite-target": "/", "example.com/owner": "payments"}
				stable.Spec.DefaultBackend = &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
					Name: stableService,
					Port: networkingv1.ServiceBackendPort{Number: 80},
				}}
			}),
			weight: 10,
			want:   plain(nil),
		},
		{
			// A rule that is taken over is taken over whole: its paths to other Services are in the canary
			// Ingress too, and go where they went.
			name:    "of several rules, those with a path to the stable Service, each with all its paths",
			rollout: nginxRollout(nil),
			stable: stableIngressOf(
				ruleOf("elsewhere.example.com", pathTo("/", "another-service")),
				ruleOf("example.com", pathTo("/api", "another-service"), pathTo("/", stableService), pathTo("/v2", stableService)),
				ruleOf("docs.example.com", pathTo("/", "docs-service")),
				ruleOf("www.example.com", pathTo("/", stableService)),
			),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Spec.Rules = []networkingv1.IngressRule{
					ruleOf("example.com", pathTo("/api", "another-service"), pathTo("/", canaryService), pathTo("/v2", canaryService)),
					ruleOf("www.example.com", pathTo("/", canaryService)),
				}
			}),
		},
		{
			name:    "a stable Ingress without a path to the stable Service is an error",
			rollout: nginxRollout(nil),
			stable:  stableIngressOf(ruleOf("example.com", pathTo("/", "other-service"))),
			weight:  10,
			wantErr: "ingress `stable-ingress` has no rules using service stable-service backend",
		},
		{
			// What the code does. The error names the Ingress by the Rollout's stableIngress, which is empty
			// when the Rollout names its Ingresses in stableIngresses: the message then names no Ingress,
			// whichever of them it is about.
			name: "for a Rollout with several stable Ingresses that error names none of them",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngress = ""
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngresses = []string{StableIngress, StableIngresses}
			}),
			stable:  stableIngressOf(ruleOf("example.com", pathTo("/", "other-service"))),
			weight:  10,
			wantErr: "ingress `` has no rules using service stable-service backend",
		},

		// What the Rollout adds.
		{
			name: "additionalIngressAnnotations get the nginx prefix unless they have it; canaryIngressAnnotations are taken as they are",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{
					"canary-by-header": "X-Foo",
					"nginx.ingress.kubernetes.io/canary-by-header-value": "DoCanary",
				}
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations = map[string]string{"my.custom.annotation/hello": "world"}
			}),
			stable: stable(nil),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Annotations["nginx.ingress.kubernetes.io/canary-by-header"] = "X-Foo"
				canary.Annotations["nginx.ingress.kubernetes.io/canary-by-header-value"] = "DoCanary"
				canary.Annotations["my.custom.annotation/hello"] = "world"
			}),
		},
		{
			name: "of two annotations of the same name, the one of canaryIngressAnnotations is taken; neither can change that it is a canary, or the weight",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{
					"canary-by-header": "X-Foo",
					"canary":           "false",
				}
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations = map[string]string{
					"nginx.ingress.kubernetes.io/canary-by-header": "X-Bar",
					weightAnnotation: "99",
				}
			}),
			stable: stable(nil),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Annotations["nginx.ingress.kubernetes.io/canary-by-header"] = "X-Bar"
			}),
		},
		{
			name: "an annotation prefix of the Rollout is the prefix of the canary annotations and of additionalIngressAnnotations",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.AnnotationPrefix = "custom.nginx.example.com"
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{"canary-by-header": "X-Foo"}
			}),
			stable: stable(nil),
			weight: 10,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Annotations = map[string]string{
					"custom.nginx.example.com/canary":           "true",
					"custom.nginx.example.com/canary-weight":    "10",
					"custom.nginx.example.com/canary-by-header": "X-Foo",
				}
			}),
		},
		{
			name: "a maxTrafficWeight of the Rollout is the total the weight is a share of",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
			}),
			stable: stable(nil),
			weight: 15,
			want: plain(func(canary *networkingv1.Ingress) {
				canary.Annotations[weightAnnotation] = "15"
				canary.Annotations["nginx.ingress.kubernetes.io/canary-weight-total"] = "1000"
			}),
		},

		// Ingresses that the API server takes and the router cannot read.
		{
			// What the code does. A path may send to a resource in place of a Service. The router reads
			// the name of the Service of every path of every rule, and for such a path there is none: a
			// nil pointer, wherever the path stands.
			name:      "a path to a resource is a panic",
			rollout:   nginxRollout(nil),
			stable:    stableIngressOf(ruleOf("example.com", pathTo("/", stableService), toAResource)),
			weight:    10,
			wantPanic: true,
		},
		{
			// What the code does. A rule may have a host and no paths, which sends everything for the host
			// to the default backend. The router reads the paths of every rule: a nil pointer.
			name:      "a rule with a host and no paths is a panic",
			rollout:   nginxRollout(nil),
			stable:    stableIngressOf(ruleOf("example.com", pathTo("/", stableService)), networkingv1.IngressRule{Host: "only-a-host.example.com"}),
			weight:    10,
			wantPanic: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := nginxRouter(test.rollout)
			before := test.stable.DeepCopy()

			if test.wantPanic {
				assert.Panics(t, func() { _, _ = r.canaryIngress(ingressutil.NewIngress(test.stable), name, test.weight) })
				return
			}
			desired, err := r.canaryIngress(ingressutil.NewIngress(test.stable), name, test.weight)

			assert.Equal(t, before, test.stable, "the stable Ingress that was read was changed")
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				assert.Nil(t, desired)
				return
			}
			require.NoError(t, err)
			got, err := desired.GetNetworkingIngress()
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}

// TestCanaryIngressOfAnOldStableIngressWithoutTheStableService: for a stable
// Ingress of extensions/v1beta1 the canary Ingress is worked out by code of
// its own, and that code has the same error for a stable Ingress none of
// whose paths send to the stable Service.
func TestCanaryIngressOfAnOldStableIngressWithoutTheStableService(t *testing.T) {
	r := nginxRouter(nginxRollout(nil))
	stable := extensionsIngress(StableIngress, 80, "other-service")
	before := stable.DeepCopy()

	desired, err := r.canaryIngress(ingressutil.NewLegacyIngress(stable), "rollout-stable-ingress-canary", 10)

	require.EqualError(t, err, "ingress `stable-ingress` has no rules using service stable-service backend")
	assert.Nil(t, desired)
	assert.Equal(t, before, stable, "the stable Ingress that was read was changed")
}

// TestPatchOfACanaryIngress is the table of what setting a weight sends for
// a canary Ingress that exists: the merge patch that turns the Ingress as it
// was read into the one the Rollout wants (TestCanaryIngressARolloutWants),
// or the error when the Ingress is not the Rollout's to change. want is the
// whole patch; "{}" says that nothing is sent.
func TestPatchOfACanaryIngress(t *testing.T) {
	const name = "rollout-stable-ingress-canary"
	stable := func(change func(stable *networkingv1.Ingress)) *ingressutil.Ingress {
		ing := stableIngressOf(ruleOf("example.com", pathTo("/", stableService)))
		if change != nil {
			change(ing)
		}
		return ingressutil.NewIngress(ing)
	}
	// existing is the canary Ingress of that stable Ingress as the router made it, at a weight of 10, and as
	// the cache hands it over.
	existing := func(change func(canary *networkingv1.Ingress)) *ingressutil.Ingress {
		canary := &networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:            name,
				Namespace:       metav1.NamespaceDefault,
				ResourceVersion: "42",
				UID:             "canary-uid",
				Annotations:     map[string]string{canaryAnnotation: "true", weightAnnotation: "10"},
				OwnerReferences: ownedByTheRollout(),
			},
			Spec: networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{ruleOf("example.com", pathTo("/", canaryService))}},
		}
		if change != nil {
			change(canary)
		}
		return ingressutil.NewIngress(canary)
	}
	const notTheRollouts = "canary ingress `rollout-stable-ingress-canary` controlled by different object"

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		stable  *ingressutil.Ingress
		canary  *ingressutil.Ingress
		weight  int32
		want    string
		wantErr string
	}{
		{
			name:    "a canary Ingress that is as the Rollout wants it: nothing to send",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary:  existing(nil),
			weight:  10,
			want:    `{}`,
		},
		{
			name:    "another weight: the weight, and nothing else",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary:  existing(nil),
			weight:  15,
			want:    `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-weight":"15"}}}`,
		},
		{
			name:    "an annotation that someone else put on the canary Ingress stays",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.Annotations["field.cattle.io/publicEndpoints"] = "[]"
			}),
			weight: 15,
			want:   `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-weight":"15"}}}`,
		},
		{
			name:    "an annotation that says the canary Ingress is none is put right",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.Annotations[canaryAnnotation] = "false"
			}),
			weight: 10,
			want:   `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary":"true"}}}`,
		},
		{
			// What the code does. The annotations of the canary Ingress that the wanted one lacks are kept,
			// whoever wrote them: an annotation that the Rollout asked for and no longer asks for, here one
			// that sends by a header, is never taken off the canary Ingress.
			name:    "an annotation that the Rollout no longer asks for stays as well",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.Annotations["nginx.ingress.kubernetes.io/canary-by-header"] = "X-Foo"
				canary.Annotations["nginx.ingress.kubernetes.io/canary-weight-total"] = "1000"
			}),
			weight: 10,
			want:   `{}`,
		},
		{
			name: "an annotation that the Rollout asks for and the canary Ingress lacks is added",
			rollout: nginxRollout(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{"canary-by-header": "X-Foo"}
			}),
			stable: stable(nil),
			canary: existing(nil),
			weight: 10,
			want:   `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-by-header":"X-Foo"}}}`,
		},
		{
			// What the code does. The wanted canary Ingress has no labels, and the patch makes the labels of
			// the canary Ingress those of the wanted one: every label that anyone put on it is taken off,
			// and a canary Ingress with a label is patched for that alone. With annotations it is the other
			// way round.
			name:    "the labels of the canary Ingress are taken off",
			rollout: nginxRollout(nil),
			stable:  stable(func(stable *networkingv1.Ingress) { stable.Labels = map[string]string{"team": "payments"} }),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.Labels = map[string]string{"team": "payments", "app.kubernetes.io/managed-by": "someone"}
			}),
			weight: 10,
			want:   `{"metadata":{"labels":null}}`,
		},
		{
			name:    "a path that the stable Ingress got: the rules are sent whole",
			rollout: nginxRollout(nil),
			stable: stable(func(stable *networkingv1.Ingress) {
				stable.Spec.Rules = []networkingv1.IngressRule{ruleOf("example.com", pathTo("/", stableService), pathTo("/extra", stableService))}
			}),
			canary: existing(nil),
			weight: 10,
			want: `{"spec":{"rules":[{"host":"example.com","http":{"paths":[` +
				`{"backend":{"service":{"name":"canary-service","port":{"number":80}}},"path":"/","pathType":"Prefix"},` +
				`{"backend":{"service":{"name":"canary-service","port":{"number":80}}},"path":"/extra","pathType":"Prefix"}]}}]}}`,
		},
		{
			name:    "a class and a TLS entry that the stable Ingress got",
			rollout: nginxRollout(nil),
			stable: stable(func(stable *networkingv1.Ingress) {
				stable.Spec.IngressClassName = ptr.To("nginx-internal")
				stable.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"example.com"}, SecretName: "tls-secret-name"}}
			}),
			canary: existing(nil),
			weight: 10,
			want:   `{"spec":{"ingressClassName":"nginx-internal","tls":[{"hosts":["example.com"],"secretName":"tls-secret-name"}]}}`,
		},
		{
			name:    "what the canary Ingress has in its spec and the wanted one has not is taken out",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.Spec.IngressClassName = ptr.To("nginx-internal")
				canary.Spec.DefaultBackend = &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
					Name: canaryService,
					Port: networkingv1.ServiceBackendPort{Number: 80},
				}}
			}),
			weight: 10,
			want:   `{"spec":{"defaultBackend":null,"ingressClassName":null}}`,
		},
		{
			name:    "a canary Ingress of extensions/v1beta1 gets its weight the same way",
			rollout: nginxRollout(nil),
			stable:  ingressutil.NewLegacyIngress(extensionsIngress(StableIngress, 80, stableService)),
			canary: func() *ingressutil.Ingress {
				canary := extensionsIngress(name, 80, canaryService)
				canary.Annotations = map[string]string{canaryAnnotation: "true", weightAnnotation: "10"}
				canary.OwnerReferences = ownedByTheRollout()
				return ingressutil.NewLegacyIngress(canary)
			}(),
			weight: 15,
			want:   `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-weight":"15"}}}`,
		},

		// Whose the canary Ingress is.
		{
			name:    "a canary Ingress without an owner is not the Rollout's to change",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary:  existing(func(canary *networkingv1.Ingress) { canary.OwnerReferences = nil }),
			weight:  15,
			wantErr: notTheRollouts,
		},
		{
			name:    "nor is one that another Rollout controls",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.OwnerReferences[0].Name = "another-rollout"
				canary.OwnerReferences[0].UID = "another-uid"
			}),
			weight:  15,
			wantErr: notTheRollouts,
		},
		{
			// The owner is told by its UID: a Rollout that was deleted and made again is another one.
			name:    "nor one that a Rollout of the same name with another UID controls",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary:  existing(func(canary *networkingv1.Ingress) { canary.OwnerReferences[0].UID = "the-uid-it-had-before" }),
			weight:  15,
			wantErr: notTheRollouts,
		},
		{
			name:    "nor one that names the Rollout as an owner that does not control it",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary:  existing(func(canary *networkingv1.Ingress) { canary.OwnerReferences[0].Controller = nil }),
			weight:  15,
			wantErr: notTheRollouts,
		},
		{
			name:    "one that the Rollout controls and something else owns as well is the Rollout's",
			rollout: nginxRollout(nil),
			stable:  stable(nil),
			canary: existing(func(canary *networkingv1.Ingress) {
				canary.OwnerReferences = append([]metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "something", UID: "configmap-uid"}}, canary.OwnerReferences...)
			}),
			weight: 15,
			want:   `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-weight":"15"}}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := nginxRouter(test.rollout)
			wanted, err := r.canaryIngress(test.stable, name, test.weight)
			require.NoError(t, err)
			before := test.canary.DeepCopy()

			patch, modified, err := r.canaryIngressPatch(name, test.canary, wanted)

			assert.Equal(t, before, test.canary, "the canary Ingress that was read was changed")
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				assert.Nil(t, patch)
				assert.False(t, modified)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, string(patch))
			assert.Equal(t, test.want != "{}", modified, "whether there is something to send")
		})
	}
}
