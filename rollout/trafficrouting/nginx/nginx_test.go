package nginx

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

const StableIngress string = "stable-ingress"
const CanaryIngress string = "rollout-stable-ingress-canary"
const StableIngresses string = "additional-stable-ingress"
const stableService string = "stable-service"
const canaryService string = "canary-service"

type multiIngressTestData struct {
	name            string
	singleIngress   string
	canaryIngresses []string
	multiIngress    []string
	ingresses       []string
}

func generateMultiIngressTestData() []multiIngressTestData {

	return []multiIngressTestData{{
		"singleIngress",
		StableIngress,
		[]string{CanaryIngress},
		nil,
		[]string{StableIngress},
	},
		{
			"multiIngress",
			"",
			[]string{CanaryIngress, "rollout-additional-stable-ingress-canary"},
			[]string{StableIngress, StableIngresses},
			[]string{StableIngress, StableIngresses},
		}}
}

func networkingIngress(name string, port int, serviceName string) *networkingv1.Ingress {
	ingressClassName := "ingress-name"
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
			Annotations: map[string]string{
				"annotation-key1": "annotation-value1",
			},
			Labels: map[string]string{
				"label-key1": "label-value1",
				"label-key2": "label-value2",
			},
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &ingressClassName,
			DefaultBackend: &networkingv1.IngressBackend{
				Service: &networkingv1.IngressServiceBackend{
					Name: serviceName,
					Port: networkingv1.ServiceBackendPort{
						Name:   "http",
						Number: int32(port),
					},
				},
			},
			Rules: []networkingv1.IngressRule{
				{
					Host: "fakehost.example.com",
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path: "/foo",
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: serviceName,
											Port: networkingv1.ServiceBackendPort{
												Name:   "http",
												Number: int32(port),
											},
										},
										Resource: &corev1.TypedLocalObjectReference{
											APIGroup: new(string),
											Kind:     "",
											Name:     name,
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func extensionsIngress(name string, port int, serviceName string) *extensionsv1beta1.Ingress {
	return &extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: extensionsv1beta1.IngressSpec{
			Rules: []extensionsv1beta1.IngressRule{
				{
					Host: "fakehost.example.com",
					IngressRuleValue: extensionsv1beta1.IngressRuleValue{
						HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
							Paths: []extensionsv1beta1.HTTPIngressPath{
								{
									Path: "/foo",
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: serviceName,
										ServicePort: intstr.FromInt(port),
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func fakeRollout(stableSvc, canarySvc, stableIng string, addStableIngs []string) *v1alpha1.Rollout {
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
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Nginx: &v1alpha1.NginxTrafficRouting{
							StableIngress:   stableIng,
							StableIngresses: addStableIngs,
						},
					},
				},
			},
		},
	}
}

func checkBackendService(t *testing.T, ing *ingressutil.Ingress, serviceName string) {
	t.Helper()
	switch ing.Mode() {
	case ingressutil.IngressModeNetworking:
		networkingIngress, err := ing.GetNetworkingIngress()
		if err != nil {
			t.Error(err)
		}
		checkIngressBackendService(t, networkingIngress, serviceName)
	case ingressutil.IngressModeExtensions:
		extensionsIngress, err := ing.GetExtensionsIngress()
		if err != nil {
			t.Error(err)
		}
		checkBackendServiceLegacy(t, extensionsIngress, serviceName)
	}
}

func checkIngressBackendService(t *testing.T, ing *networkingv1.Ingress, serviceName string) {
	t.Helper()
	for ir := 0; ir < len(ing.Spec.Rules); ir++ {
		for ip := 0; ip < len(ing.Spec.Rules[ir].HTTP.Paths); ip++ {
			assert.Equal(t, serviceName, ing.Spec.Rules[ir].HTTP.Paths[ip].Backend.Service.Name)
			return
		}
	}
	msg := fmt.Sprintf("Service '%s' not found within backends of ingress '%s'", serviceName, ing.Name)
	assert.Fail(t, msg)
}
func checkBackendServiceLegacy(t *testing.T, ing *extensionsv1beta1.Ingress, serviceName string) {
	t.Helper()
	for ir := 0; ir < len(ing.Spec.Rules); ir++ {
		for ip := 0; ip < len(ing.Spec.Rules[ir].HTTP.Paths); ip++ {
			assert.Equal(t, serviceName, ing.Spec.Rules[ir].HTTP.Paths[ip].Backend.ServiceName)
			return
		}
	}
	msg := fmt.Sprintf("Service '%s' not found within backends of ingress '%s'", serviceName, ing.Name)
	assert.Fail(t, msg)
}

func checkTLS(t *testing.T, ing *ingressutil.Ingress, hosts [][]string, secretNames []string) {
	t.Helper()
	switch ing.Mode() {
	case ingressutil.IngressModeNetworking:
		networkingIngress, err := ing.GetNetworkingIngress()
		if err != nil {
			t.Error(err)
		}
		checkIngressTLS(t, networkingIngress, hosts, secretNames)
	case ingressutil.IngressModeExtensions:
		extensionsIngress, err := ing.GetExtensionsIngress()
		if err != nil {
			t.Error(err)
		}
		checkTLSLegacy(t, extensionsIngress, hosts, secretNames)
	}
}

func checkIngressTLS(t *testing.T, ing *networkingv1.Ingress, hosts [][]string, secretNames []string) {
	t.Helper()
	assert.Equal(t, len(hosts), len(ing.Spec.TLS), "Count of TLS rules differs")
	for it := 0; it < len(ing.Spec.TLS); it++ {
		assert.Equal(t, secretNames[it], ing.Spec.TLS[it].SecretName, "Secret name differs")
		assert.Equal(t, len(hosts[it]), len(ing.Spec.TLS[it].Hosts), "Count of hosts differs")
		for ih := 0; ih < len(ing.Spec.TLS[it].Hosts); ih++ {
			assert.Equal(t, hosts[it][ih], ing.Spec.TLS[it].Hosts[ih])
		}
	}
}

func checkTLSLegacy(t *testing.T, ing *extensionsv1beta1.Ingress, hosts [][]string, secretNames []string) {
	t.Helper()
	assert.Equal(t, len(hosts), len(ing.Spec.TLS), "Count of TLS rules differs")
	for it := 0; it < len(ing.Spec.TLS); it++ {
		assert.Equal(t, secretNames[it], ing.Spec.TLS[it].SecretName, "Secret name differs")
		assert.Equal(t, len(hosts[it]), len(ing.Spec.TLS[it].Hosts), "Count of hosts differs")
		for ih := 0; ih < len(ing.Spec.TLS[it].Hosts); ih++ {
			assert.Equal(t, hosts[it][ih], ing.Spec.TLS[it].Hosts[ih])
		}
	}
}

func TestCanaryIngressCreate(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := Reconciler{
				cfg: ReconcilerConfig{
					Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
				},
			}
			for _, ing := range test.ingresses {

				stableIngress := extensionsIngress(ing, 80, stableService)
				stableIngress.Spec.IngressClassName = ptr.To[string]("nginx-ext")
				i := ingressutil.NewLegacyIngress(stableIngress)

				desiredCanaryIngress, err := r.canaryIngress(i, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 10)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)
				desired, err := desiredCanaryIngress.GetExtensionsIngress()
				if err != nil {
					t.Error(err)
					t.FailNow()
				}

				assert.Equal(t, "true", desired.Annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "10", desired.Annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.NotNil(t, desired.Spec.IngressClassName)
				assert.Equal(t, "nginx-ext", *desired.Spec.IngressClassName)
			}

		})
	}
}

func TestCanaryIngressPatchWeight(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := Reconciler{
				cfg: ReconcilerConfig{
					Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
				},
			}
			for _, ing := range test.ingresses {
				stable := extensionsIngress(ing, 80, stableService)
				canary := extensionsIngress("canary-ingress", 80, canaryService)
				canary.SetAnnotations(map[string]string{
					"nginx.ingress.kubernetes.io/canary":        "true",
					"nginx.ingress.kubernetes.io/canary-weight": "10",
				})
				stableIngress := ingressutil.NewLegacyIngress(stable)
				canaryIngress := ingressutil.NewLegacyIngress(canary)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)

				patch, modified, err := ingressutil.BuildIngressPatch(canaryIngress.Mode(), canaryIngress, desiredCanaryIngress,
					ingressutil.WithAnnotations(), ingressutil.WithLabels(), ingressutil.WithSpec())
				assert.Nil(t, err, "compareCanaryIngresses returns no error")
				assert.True(t, modified, "compareCanaryIngresses returns modified=true")
				assert.Equal(t, "{\"metadata\":{\"annotations\":{\"nginx.ingress.kubernetes.io/canary-weight\":\"15\"}}}", string(patch), "compareCanaryIngresses returns expected patch")
			}
		})
	}
}

func TestCanaryIngressUpdateRoute(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := Reconciler{
				cfg: ReconcilerConfig{
					Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
				},
			}

			for i, ing := range test.ingresses {
				stable := extensionsIngress(ing, 80, stableService)
				stable.Spec.Rules[0].HTTP.Paths[0].Path = "/bar"
				canary := extensionsIngress(test.canaryIngresses[i], 80, canaryService)
				canary.SetAnnotations(map[string]string{
					"nginx.ingress.kubernetes.io/canary":        "true",
					"nginx.ingress.kubernetes.io/canary-weight": "15",
				})
				stableIngress := ingressutil.NewLegacyIngress(stable)
				canaryIngress := ingressutil.NewLegacyIngress(canary)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)

				patch, modified, err := ingressutil.BuildIngressPatch(canaryIngress.Mode(), canaryIngress, desiredCanaryIngress,
					ingressutil.WithAnnotations(), ingressutil.WithLabels(), ingressutil.WithSpec())
				assert.Nil(t, err, "compareCanaryIngresses returns no error")
				assert.True(t, modified, "compareCanaryIngresses returns modified=true")
				assert.Equal(t, "{\"spec\":{\"rules\":[{\"host\":\"fakehost.example.com\",\"http\":{\"paths\":[{\"backend\":{\"serviceName\":\"canary-service\",\"servicePort\":80},\"path\":\"/bar\"}]}}]}}", string(patch), "compareCanaryIngresses returns expected patch")
			}
		})
	}
}

func TestCanaryIngressRetainIngressClass(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := Reconciler{
				cfg: ReconcilerConfig{
					Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
				},
			}
			for _, ing := range test.ingresses {
				stable := extensionsIngress(ing, 80, stableService)
				stable.SetAnnotations(map[string]string{
					"kubernetes.io/ingress.class": "nginx-foo",
				})
				stableIngress := ingressutil.NewLegacyIngress(stable)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)

				annotations := desiredCanaryIngress.GetAnnotations()
				assert.Equal(t, "true", annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "15", annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.Equal(t, "nginx-foo", annotations["kubernetes.io/ingress.class"], "ingress-class annotation retained")
			}
		})
	}
}

func TestCanaryIngressRetainTLS(t *testing.T) {
	r := Reconciler{
		cfg: ReconcilerConfig{
			Rollout: fakeRollout(stableService, canaryService, StableIngress, nil),
		},
	}
	stable := networkingIngress(StableIngress, 80, stableService)
	stable.Spec.TLS = []networkingv1.IngressTLS{
		{
			Hosts:      []string{"fakehost.example.com"},
			SecretName: "tls-secret-name",
		},
		{
			Hosts:      []string{"fakehost.example.com", "*.example.com"},
			SecretName: "tls-secret-name-two",
		},
	}
	stableIngress := ingressutil.NewIngress(stable)

	desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngress), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	checkTLS(t, desiredCanaryIngress, [][]string{
		{"fakehost.example.com"},
		{"fakehost.example.com", "*.example.com"},
	}, []string{
		"tls-secret-name",
		"tls-secret-name-two",
	})
}

func TestCanaryIngressRetainTLSWithMultipleStableIngresses(t *testing.T) {
	r := Reconciler{
		cfg: ReconcilerConfig{
			Rollout: fakeRollout(stableService, canaryService, StableIngress, []string{StableIngresses}),
		},
	}

	// main
	stable := networkingIngress(StableIngress, 80, stableService)
	stable.Spec.TLS = []networkingv1.IngressTLS{
		{
			Hosts:      []string{"fakehost.example.com"},
			SecretName: "tls-secret-name",
		},
	}
	stableIngress := ingressutil.NewIngress(stable)

	desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngress), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	checkTLS(t, desiredCanaryIngress, [][]string{
		{"fakehost.example.com"},
	}, []string{
		"tls-secret-name",
	})

	// additional
	stableAdditional := networkingIngress(StableIngresses, 80, stableService)
	stableAdditional.Spec.TLS = []networkingv1.IngressTLS{
		{
			Hosts:      []string{"fakehost-additional.example.com"},
			SecretName: "tls-secret-name-additional",
		},
	}
	stableAdditionalIngress := ingressutil.NewIngress(stableAdditional)

	desiredAdditionalCanaryIngress, err := r.canaryIngress(stableAdditionalIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngresses), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	checkTLS(t, desiredAdditionalCanaryIngress, [][]string{
		{"fakehost-additional.example.com"},
	}, []string{
		"tls-secret-name-additional",
	})

}

func TestCanaryIngressRetainLegacyTLS(t *testing.T) {
	r := Reconciler{
		cfg: ReconcilerConfig{
			Rollout: fakeRollout(stableService, canaryService, StableIngress, nil),
		},
	}
	stable := extensionsIngress(StableIngress, 80, stableService)
	stable.Spec.TLS = []extensionsv1beta1.IngressTLS{
		{
			Hosts:      []string{"fakehost.example.com"},
			SecretName: "tls-secret-name",
		},
		{
			Hosts:      []string{"fakehost.example.com", "*.example.com"},
			SecretName: "tls-secret-name-two",
		},
	}
	stableIngress := ingressutil.NewLegacyIngress(stable)

	desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngress), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	checkTLS(t, desiredCanaryIngress, [][]string{
		{"fakehost.example.com"},
		{"fakehost.example.com", "*.example.com"},
	}, []string{
		"tls-secret-name",
		"tls-secret-name-two",
	})
}

func TestCanaryIngressNotAddTLS(t *testing.T) {
	r := Reconciler{
		cfg: ReconcilerConfig{
			Rollout: fakeRollout(stableService, canaryService, StableIngress, nil),
		},
	}
	stable := networkingIngress(StableIngress, 80, stableService)

	stableIngress := ingressutil.NewIngress(stable)

	desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngress), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	desired, err := desiredCanaryIngress.GetNetworkingIngress()

	if err != nil {
		t.Fatal(err)
	}

	assert.Nil(t, desired.Spec.TLS, "No TLS in the the canary ingress should be present")
}

func TestCanaryIngressNotAddLegacyTLS(t *testing.T) {
	r := Reconciler{
		cfg: ReconcilerConfig{
			Rollout: fakeRollout(stableService, canaryService, StableIngress, nil),
		},
	}
	stable := extensionsIngress(StableIngress, 80, stableService)

	stableIngress := ingressutil.NewLegacyIngress(stable)

	desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), StableIngress), 15)
	assert.Nil(t, err, "No error returned when calling canaryIngress")

	desired, err := desiredCanaryIngress.GetExtensionsIngress()

	if err != nil {
		t.Fatal(err)
	}

	assert.Nil(t, desired.Spec.TLS, "No TLS in the the canary ingress should be present")
}

func TestCanaryIngressAdditionalAnnotations(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, ing := range test.ingresses {
				r := Reconciler{
					cfg: ReconcilerConfig{
						Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
					},
				}
				r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{
					"canary-by-header":       "X-Foo",
					"canary-by-header-value": "DoCanary",
				}
				r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations = map[string]string{
					"annotation-prefix.some.group/some-key": "some-value",
				}
				stable := extensionsIngress(ing, 80, stableService)
				stableIngress := ingressutil.NewLegacyIngress(stable)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)

				annotations := desiredCanaryIngress.GetAnnotations()
				assert.Equal(t, "true", annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "15", annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.Equal(t, "X-Foo", annotations["nginx.ingress.kubernetes.io/canary-by-header"], "canary-by-header annotation set")
				assert.Equal(t, "DoCanary", annotations["nginx.ingress.kubernetes.io/canary-by-header-value"], "canary-by-header-value annotation set")
				assert.Equal(t, "some-value", annotations["annotation-prefix.some.group/some-key"], "custom full annotation set without default prefix")
			}
		})
	}
}

func TestCanaryIngressAdditionalAnnotationsNewIngress(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, ing := range test.ingresses {
				r := Reconciler{
					cfg: ReconcilerConfig{
						Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
					},
				}
				r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations = map[string]string{
					"canary-by-header":       "X-Foo",
					"canary-by-header-value": "DoCanary",
				}
				r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations = map[string]string{
					"annotation-prefix.some.group/some-key": "some-value",
				}
				stable := networkingIngress(StableIngress, 80, stableService)
				stableIngress := ingressutil.NewIngress(stable)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				checkBackendService(t, desiredCanaryIngress, canaryService)

				annotations := desiredCanaryIngress.GetAnnotations()
				assert.Equal(t, "true", annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "15", annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.Equal(t, "X-Foo", annotations["nginx.ingress.kubernetes.io/canary-by-header"], "canary-by-header annotation set")
				assert.Equal(t, "DoCanary", annotations["nginx.ingress.kubernetes.io/canary-by-header-value"], "canary-by-header-value annotation set")
				assert.Equal(t, "some-value", annotations["annotation-prefix.some.group/some-key"], "custom full annotation set without default prefix")
			}
		})
	}
}

func TestCanaryIngressRetainCurrentAnnotations(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, ing := range test.ingresses {
				r := Reconciler{
					cfg: ReconcilerConfig{
						Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
					},
				}
				stable := networkingIngress(StableIngress, 80, stableService)
				stableIngress := ingressutil.NewIngress(stable)
				canary := networkingIngress(ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 80, canaryService)
				canary.SetAnnotations(map[string]string{
					"nginx.ingress.kubernetes.io/canary":    "false",
					"annotation-prefix.some.group/some-key": "some-value",
				})
				canaryIngress := ingressutil.NewIngress(canary)

				desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
				assert.Nil(t, err, "No error returned when calling canaryIngress")

				annotations := getDesiredAnnotations(canaryIngress, desiredCanaryIngress)
				assert.Equal(t, "true", annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "15", annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.Equal(t, "some-value", annotations["annotation-prefix.some.group/some-key"], "existing canary annotation is retained")
			}
		})
	}
}

func TestCanaryIngressMaxWeightInTrafficRouting(t *testing.T) {
	maxWeights := []*int32{nil, ptr.To[int32](1000)}
	for _, maxWeight := range maxWeights {
		tests := generateMultiIngressTestData()
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				r := Reconciler{
					cfg: ReconcilerConfig{
						Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
					},
				}
				r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = maxWeight
				for _, ing := range test.ingresses {
					stable := extensionsIngress(ing, 80, stableService)
					canary := extensionsIngress("canary-ingress", 80, canaryService)
					canary.SetAnnotations(map[string]string{
						"nginx.ingress.kubernetes.io/canary":        "true",
						"nginx.ingress.kubernetes.io/canary-weight": "10",
					})
					stableIngress := ingressutil.NewLegacyIngress(stable)
					canaryIngress := ingressutil.NewLegacyIngress(canary)

					desiredCanaryIngress, err := r.canaryIngress(stableIngress, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 15)
					assert.Nil(t, err, "No error returned when calling canaryIngress")

					checkBackendService(t, desiredCanaryIngress, canaryService)

					patch, modified, err := ingressutil.BuildIngressPatch(canaryIngress.Mode(), canaryIngress, desiredCanaryIngress,
						ingressutil.WithAnnotations(), ingressutil.WithLabels(), ingressutil.WithSpec())
					assert.Nil(t, err, "compareCanaryIngresses returns no error")
					assert.True(t, modified, "compareCanaryIngresses returns modified=true")
					if maxWeight == nil {
						assert.Equal(t,
							"{\"metadata\":{\"annotations\":{\"nginx.ingress.kubernetes.io/canary-weight\":\"15\"}}}", string(patch), "compareCanaryIngresses returns expected patch")
					} else {
						assert.Equal(t,
							fmt.Sprintf("{\"metadata\":{\"annotations\":{\"nginx.ingress.kubernetes.io/canary-weight\":\"15\",\"nginx.ingress.kubernetes.io/canary-weight-total\":\"%d\"}}}", *maxWeight),
							string(patch), "compareCanaryIngresses returns expected patch")
					}
				}
			})
		}
	}

}

func TestReconciler_canaryIngress(t *testing.T) {
	tests := generateMultiIngressTestData()
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// given
			r := Reconciler{
				cfg: ReconcilerConfig{
					Rollout: fakeRollout(stableService, canaryService, test.singleIngress, test.multiIngress),
				},
			}
			for _, ing := range test.ingresses {
				stableIngress := networkingIngress(ing, 80, stableService)
				stableIngress.Spec.IngressClassName = ptr.To[string]("nginx-ext")
				i := ingressutil.NewIngress(stableIngress)

				// when
				desiredCanaryIngress, err := r.canaryIngress(i, ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), ing), 10)

				// then
				assert.Nil(t, err, "No error returned when calling canaryIngress")
				checkBackendService(t, desiredCanaryIngress, canaryService)
				desired, err := desiredCanaryIngress.GetNetworkingIngress()
				if err != nil {
					t.Fatal(err)
				}
				assert.Equal(t, "true", desired.Annotations["nginx.ingress.kubernetes.io/canary"], "canary annotation set to true")
				assert.Equal(t, "10", desired.Annotations["nginx.ingress.kubernetes.io/canary-weight"], "canary-weight annotation set to expected value")
				assert.NotNil(t, desired.Spec.IngressClassName)
				assert.Equal(t, "nginx-ext", *desired.Spec.IngressClassName)
			}
		})
	}
}
