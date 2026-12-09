package validation

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

const (
	errTrafficRoutingWithExperimentSupport = "Experiment template weight is only available for TrafficRouting with SMI, ALB, Istio and Plugins at this time"
)

func TestValidateRollout(t *testing.T) {
	selector := &metav1.LabelSelector{
		MatchLabels: map[string]string{"key": "value"},
	}
	ro := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Selector: selector,
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector.MatchLabels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Resources: corev1.ResourceRequirements{},
						Image:     "foo",
						Name:      "image-name",
					}},
				},
			},
		},
	}
	t.Run("missing selector", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Selector = nil
		allErrs := ValidateRollout(invalidRo)
		message := fmt.Sprintf(MissingFieldMessage, ".spec.selector")
		assert.Equal(t, message, allErrs[0].Detail)
	})

	t.Run("empty selector", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Selector = &metav1.LabelSelector{}
		allErrs := ValidateRollout(invalidRo)
		assert.Equal(t, "empty selector is invalid for deployment", allErrs[0].Detail)
	})

	t.Run("invalid progressDeadlineSeconds", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.MinReadySeconds = defaults.GetProgressDeadlineSecondsOrDefault(invalidRo) + 1
		allErrs := ValidateRollout(invalidRo)
		assert.Equal(t, "spec.progressDeadlineSeconds", allErrs[0].Field)
		assert.Equal(t, "must be greater than minReadySeconds", allErrs[0].Detail)

	})

	t.Run("successful run", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary = nil
		invalidRo.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{
			ActiveService:  "active",
			PreviewService: "preview",
		}
		allErrs := ValidateRollout(invalidRo)
		assert.Empty(t, allErrs)
	})

	t.Run("privileged container", func(t *testing.T) {
		ro := ro.DeepCopy()
		ro.Spec.Template.Spec.Containers[0].SecurityContext = &corev1.SecurityContext{
			Privileged: ptr.To[bool](true),
		}
		allErrs := ValidateRollout(ro)
		assert.Empty(t, allErrs)
	})

	// Regression test for https://github.com/argoproj/argo-rollouts/issues/3130:
	// a privileged container with a Bidirectional mountPropagation must validate
	// the same way it does in a Deployment.
	t.Run("privileged container with bidirectional mount propagation", func(t *testing.T) {
		ro := ro.DeepCopy()
		bidirectional := corev1.MountPropagationBidirectional
		ro.Spec.Template.Spec.Volumes = []corev1.Volume{{
			Name: "a-dir-to-mount",
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		}}
		ro.Spec.Template.Spec.Containers[0].SecurityContext = &corev1.SecurityContext{
			Privileged: ptr.To[bool](true),
		}
		ro.Spec.Template.Spec.Containers[0].VolumeMounts = []corev1.VolumeMount{{
			Name:             "a-dir-to-mount",
			MountPath:        "/tmp",
			MountPropagation: &bidirectional,
		}}
		allErrs := ValidateRollout(ro)
		assert.Empty(t, allErrs)
	})

	// Negative counterpart of the test above: a non-privileged container with
	// Bidirectional mountPropagation must still be rejected, matching the
	// kube-apiserver behaviour for Deployments. Guards against accidentally
	// weakening the upstream cross-field rule.
	t.Run("non-privileged container with bidirectional mount propagation is rejected", func(t *testing.T) {
		ro := ro.DeepCopy()
		bidirectional := corev1.MountPropagationBidirectional
		ro.Spec.Template.Spec.Volumes = []corev1.Volume{{
			Name: "a-dir-to-mount",
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		}}
		ro.Spec.Template.Spec.Containers[0].VolumeMounts = []corev1.VolumeMount{{
			Name:             "a-dir-to-mount",
			MountPath:        "/tmp",
			MountPropagation: &bidirectional,
		}}
		allErrs := ValidateRollout(ro)
		assert.NotEmpty(t, allErrs)
		found := false
		for _, e := range allErrs {
			if strings.Contains(e.Error(), "Bidirectional mount propagation") {
				found = true
				break
			}
		}
		assert.True(t, found, "expected Bidirectional mount propagation error, got: %v", allErrs)
	})

}

func TestValidateRolloutStrategy(t *testing.T) {
	rollout := v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{},
		},
	}

	allErrs := ValidateRolloutStrategy(&rollout, field.NewPath(""))
	message := fmt.Sprintf(MissingFieldMessage, ".spec.strategy.canary or .spec.strategy.blueGreen")
	assert.Equal(t, message, allErrs[0].Detail)

	rollout.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{}
	rollout.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{}
	allErrs = ValidateRolloutStrategy(&rollout, field.NewPath(""))
	assert.Equal(t, InvalidStrategyMessage, allErrs[0].Detail)
}

func TestValidateRolloutStrategyBlueGreen(t *testing.T) {
	scaleDownDelayRevisionLimit := defaults.DefaultRevisionHistoryLimit + 1
	autoPromotionSeconds := int32(30)
	rollout := v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{
					PreviewService:              "service-name",
					ActiveService:               "service-name",
					ScaleDownDelayRevisionLimit: &scaleDownDelayRevisionLimit,
					AutoPromotionSeconds:        autoPromotionSeconds,
				},
			},
		},
	}

	allErrs := ValidateRolloutStrategyBlueGreen(&rollout, field.NewPath("spec", "strategy", "blueGreen"))
	assert.Len(t, allErrs, 2)
	assert.Equal(t, DuplicatedServicesBlueGreenMessage, allErrs[0].Detail)
	assert.Equal(t, ScaleDownLimitLargerThanRevisionLimit, allErrs[1].Detail)
}

func TestValidateRolloutStrategyCanaryMissingServiceNames(t *testing.T) {
	tests := []struct {
		name           string
		trafficRouting *v1alpha1.RolloutTrafficRouting
	}{
		{
			name: "ALB",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				ALB: &v1alpha1.ALBTrafficRouting{RootService: "root-service"},
			},
		},
		{
			name: "Istio",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Istio: &v1alpha1.IstioTrafficRouting{},
			},
		},
		{
			name: "SMI",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				SMI: &v1alpha1.SMITrafficRouting{},
			},
		},
		{
			name: "Apisix",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Apisix: &v1alpha1.ApisixTrafficRouting{},
			},
		},
		{
			name: "Ambassador",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Ambassador: &v1alpha1.AmbassadorTrafficRouting{},
			},
		},
		{
			name: "Nginx",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Nginx: &v1alpha1.NginxTrafficRouting{},
			},
		},
		{
			name: "AppMesh",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				AppMesh: &v1alpha1.AppMeshTrafficRouting{},
			},
		},
		{
			name: "Traefik",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Traefik: &v1alpha1.TraefikTrafficRouting{},
			},
		},
		{
			name: "Traefik and Istio Subset Routing",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Traefik: &v1alpha1.TraefikTrafficRouting{},
				Istio:   &v1alpha1.IstioTrafficRouting{DestinationRule: &v1alpha1.IstioDestinationRule{Name: "destination-rule"}},
			},
		},
		{
			name: "AppMesh and external plugin(doesnt require service names)",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				AppMesh: &v1alpha1.AppMeshTrafficRouting{},
				Plugins: map[string]json.RawMessage{"some-plugin": []byte(`{"key": "value"}`)},
			},
		},
		{
			name: "Apisix, Istio Subset Routing and external plugin(doesnt require service names)",
			trafficRouting: &v1alpha1.RolloutTrafficRouting{
				Apisix:  &v1alpha1.ApisixTrafficRouting{},
				Istio:   &v1alpha1.IstioTrafficRouting{DestinationRule: &v1alpha1.IstioDestinationRule{Name: "destination-rule"}},
				Plugins: map[string]json.RawMessage{"some-plugin": []byte(`{"key": "value"}`)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a table of test cases
			canaryStrategy := &v1alpha1.CanaryStrategy{
				Steps: []v1alpha1.CanaryStep{{
					SetWeight: ptr.To[int32](10),
				}},
			}
			ro := &v1alpha1.Rollout{}
			ro.Spec.Strategy.Canary = canaryStrategy

			// Set the traffic route we will be testing
			ro.Spec.Strategy.Canary.TrafficRouting = tt.trafficRouting
			allErrs := ValidateRolloutStrategyCanary(ro, field.NewPath(""))
			assert.Equal(t, InvalidTrafficRoutingMessage, allErrs[0].Detail)
		})
	}
}

func TestValidateRolloutStrategyCanary(t *testing.T) {
	canaryStrategy := &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
		TrafficRouting: &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{RootService: "root-service"},
		},
		Steps: []v1alpha1.CanaryStep{{}},
	}
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = canaryStrategy

	invalidArgs := []v1alpha1.AnalysisRunArgument{
		{
			Name: "metadata.labels['app']",
			ValueFrom: &v1alpha1.ArgumentValueFrom{
				FieldRef: &v1alpha1.FieldRef{FieldPath: "metadata.label['app']"},
			},
		},
		{
			Name:  "value-key",
			Value: "hardcoded-value",
		},
	}
	rolloutAnalysisStep := &v1alpha1.RolloutAnalysis{
		Args: invalidArgs,
	}

	rolloutExperimentStep := &v1alpha1.RolloutExperimentStep{
		Analyses: []v1alpha1.RolloutExperimentStepAnalysisTemplateRef{
			{
				Args: invalidArgs,
			},
		},
	}

	t.Run("valid rollout", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("valid plugin missing canary and stable service", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.TrafficRouting.ALB = nil
		validRo.Spec.Strategy.Canary.TrafficRouting.Plugins = map[string]json.RawMessage{"some-plugin": []byte(`{"key": "value"}`)}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("valid Istio missing canary and stable service", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.TrafficRouting.Istio = &v1alpha1.IstioTrafficRouting{DestinationRule: &v1alpha1.IstioDestinationRule{Name: "destination-rule"}}
		validRo.Spec.Strategy.Canary.TrafficRouting.ALB = nil
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("valid Istio with ping pong", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{
			PingService: "ping",
			PongService: "pong",
		}
		validRo.Spec.Strategy.Canary.TrafficRouting.Istio = &v1alpha1.IstioTrafficRouting{DestinationRule: &v1alpha1.IstioDestinationRule{Name: "destination-rule"}}
		validRo.Spec.Strategy.Canary.TrafficRouting.ALB = nil
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("valid PingPong missing canary and stable service", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("valid two plugins missing canary and stable service", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
		validRo.Spec.Strategy.Canary.TrafficRouting.Istio = &v1alpha1.IstioTrafficRouting{DestinationRule: &v1alpha1.IstioDestinationRule{Name: "destination-rule"}}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("invalid two plugins missing canary and stable service", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.CanaryService = ""
		validRo.Spec.Strategy.Canary.StableService = ""
		validRo.Spec.Strategy.Canary.TrafficRouting.ALB = nil
		validRo.Spec.Strategy.Canary.TrafficRouting.Istio = &v1alpha1.IstioTrafficRouting{}
		validRo.Spec.Strategy.Canary.TrafficRouting.Plugins = map[string]json.RawMessage{"some-plugin": []byte(`{"key": "value"}`)}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Equal(t, InvalidTrafficRoutingMessage, allErrs[0].Detail)
	})

	t.Run("duplicate services", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.CanaryService = "stable"
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, DuplicatedServicesCanaryMessage, allErrs[0].Detail)
	})

	t.Run("duplicate ping pong services", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "ping"}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, DuplicatedPingPongServicesMessage, allErrs[0].Detail)
	})

	t.Run("ping services using only", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: ""}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidPingPongProvidedMessage, allErrs[0].Detail)
	})

	t.Run("pong service using only", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "", PongService: "pong"}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidPingPongProvidedMessage, allErrs[0].Detail)
	})

	t.Run("missed ALB root service for the ping-pong feature", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{RootService: ""},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, MissedAlbRootServiceMessage, allErrs[0].Detail)
	})

	t.Run("ping-pong feature without the ALB traffic routing", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "stable-ingress"},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, PingPongWithRouterOnlyMessage, allErrs[0].Detail)
	})

	t.Run("ping-pong feature with plugin-based traffic routing is valid", func(t *testing.T) {
		validRo := ro.DeepCopy()
		validRo.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](10)
		validRo.Spec.Strategy.Canary.PingPong = &v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}
		validRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Plugins: map[string]json.RawMessage{
				"my-org/my-plugin": []byte(`{}`),
			},
		}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Empty(t, allErrs)
	})

	t.Run("invalid traffic routing", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.CanaryService = ""
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidTrafficRoutingMessage, allErrs[0].Detail)
	})

	t.Run("invalid setCanaryScale without trafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps[0].SetCanaryScale = &v1alpha1.SetCanaryScale{}
		invalidRo.Spec.Strategy.Canary.TrafficRouting = nil
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetCanaryScaleTrafficPolicy, allErrs[0].Detail)
	})

	t.Run("invalid canary step", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStepMessage, allErrs[0].Detail)
	})

	t.Run("invalid set weight value", func(t *testing.T) {
		setWeight := int32(101)
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps[0].SetWeight = &setWeight
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, fmt.Sprintf(InvalidSetWeightMessage, 100), allErrs[0].Detail)
	})

	t.Run("invalid max traffic weight value", func(t *testing.T) {
		for _, maxTrafficWeight := range []int32{0, -1} {
			invalidRo := ro.DeepCopy()
			invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
				Nginx:            &v1alpha1.NginxTrafficRouting{StableIngress: "some-ingress"},
				MaxTrafficWeight: &maxTrafficWeight,
			}
			allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
			assert.Equal(t, InvalidMaxTrafficWeightMessage, allErrs[0].Detail)
		}
	})

	t.Run("only nginx/plugins support max weight value", func(t *testing.T) {
		anyWeight := int32(1)

		type testCases struct {
			trafficRouting *v1alpha1.RolloutTrafficRouting
			expectError    bool
			expectedError  string
		}

		testCasesList := []testCases{
			{
				trafficRouting: &v1alpha1.RolloutTrafficRouting{
					ALB:              &v1alpha1.ALBTrafficRouting{RootService: "root-service"},
					MaxTrafficWeight: &anyWeight,
				},
				expectError:   true,
				expectedError: InvalidCanaryMaxWeightOnlySupportInNginxAndPlugins,
			},
			{
				trafficRouting: &v1alpha1.RolloutTrafficRouting{
					Nginx: &v1alpha1.NginxTrafficRouting{
						StableIngress: "stable-ingress",
					},
					MaxTrafficWeight: &anyWeight,
				},
				expectError: false,
			},
			{
				trafficRouting: &v1alpha1.RolloutTrafficRouting{
					Plugins: map[string]json.RawMessage{
						"anyplugin": []byte(`{"key": "value"}`),
					},
					MaxTrafficWeight: &anyWeight,
				},
				expectError: false,
			},
		}

		for _, testCase := range testCasesList {
			invalidRo := ro.DeepCopy()
			invalidRo.Spec.Strategy.Canary.Steps[0].SetWeight = &anyWeight
			invalidRo.Spec.Strategy.Canary.TrafficRouting = testCase.trafficRouting
			allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
			if !testCase.expectError {
				assert.Empty(t, allErrs)
				continue
			}

			assert.Equal(t, testCase.expectedError, allErrs[0].Detail)
		}
	})

	t.Run("invalid duration set in paused step", func(t *testing.T) {
		pauseDuration := intstr.FromInt(-1)
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps[0].Pause = &v1alpha1.RolloutPause{
			Duration: &pauseDuration,
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidDurationMessage, allErrs[0].Detail)
	})
	t.Run("invalid metadata references in analysis step", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps[0].Analysis = rolloutAnalysisStep
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidAnalysisArgsMessage, allErrs[0].Detail)
	})
	t.Run("invalid metadata references in experiment step", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps[0].Experiment = rolloutExperimentStep
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidAnalysisArgsMessage, allErrs[0].Detail)
	})
}

func TestValidateRolloutStrategyAntiAffinity(t *testing.T) {
	antiAffinity := v1alpha1.AntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: nil,
		RequiredDuringSchedulingIgnoredDuringExecution:  nil,
	}
	allErrs := ValidateRolloutStrategyAntiAffinity(&antiAffinity, field.NewPath("antiAffinity"))
	assert.Equal(t, InvalidAntiAffinityStrategyMessage, allErrs[0].Detail)

	antiAffinity = v1alpha1.AntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: &v1alpha1.PreferredDuringSchedulingIgnoredDuringExecution{
			Weight: 101,
		},
	}
	allErrs = ValidateRolloutStrategyAntiAffinity(&antiAffinity, field.NewPath("antiAffinity"))
	assert.Equal(t, InvalidAntiAffinityWeightMessage, allErrs[0].Detail)
}

func TestValidateRolloutStrategyCanarySetHeaderRoute(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
	}

	t.Run("using SetHeaderRoute step without the traffic routing", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName:  "agent",
						HeaderValue: &v1alpha1.StringMatch{Exact: "chrome"},
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetHeaderRouteTrafficPolicy, allErrs[0].Detail)
	})
}

func TestValidateRolloutStrategyCanarySetHeaderRoutePlugins(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
	}

	t.Run("using SetHeaderRoute step with plugins", func(t *testing.T) {
		validRo := ro.DeepCopy()
		routeName := "test"
		validRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name: routeName,
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName:  "agent",
						HeaderValue: &v1alpha1.StringMatch{Exact: "chrome"},
					},
				},
			},
		}}
		validRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ManagedRoutes: []v1alpha1.MangedRoutes{
				{
					Name: routeName,
				},
			},
			Plugins: map[string]json.RawMessage{
				"anyplugin": []byte(`{"key": "value"}`),
			},
		}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})
}

func TestValidateRolloutStrategyCanarySetMirrorRoute(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
	}

	t.Run("using SetMirrorRoute step without the traffic routing", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name:       "test-mirror-1",
				Match:      nil,
				Percentage: nil,
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetMirrorRouteTrafficPolicy, allErrs[0].Detail)
	})
}

func TestValidateRolloutStrategyCanarySetMirrorRoutePlugins(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
	}

	t.Run("using SetMirrorRoute step with plugins", func(t *testing.T) {
		validRo := ro.DeepCopy()
		routeName := "test-mirror-1"
		validRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: routeName,
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{
						Exact: "GET",
					},
					Path: &v1alpha1.StringMatch{
						Prefix: "/api",
					},
				}},
				Percentage: ptr.To[int32](50),
			},
		}}
		validRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ManagedRoutes: []v1alpha1.MangedRoutes{
				{
					Name: routeName,
				},
			},
			Plugins: map[string]json.RawMessage{
				"anyplugin": []byte(`{"key": "value"}`),
			},
		}
		allErrs := ValidateRolloutStrategyCanary(validRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})
}

func TestValidateRolloutStrategyCanarySetHeaderRouteIstio(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
		TrafficRouting: &v1alpha1.RolloutTrafficRouting{
			Istio: &v1alpha1.IstioTrafficRouting{
				VirtualService: &v1alpha1.IstioVirtualService{Name: "virtual-service"},
			},
		},
	}

	t.Run("using SetHeaderRoute step with multiple values", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "agent",
						HeaderValue: &v1alpha1.StringMatch{
							Exact: "chrome",
							Regex: "chrome(.*)",
						},
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStringMatchMultipleValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetHeaderRoute step with missed values", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "agent",
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStringMatchMissedValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetHeaderRoute step without managedRoutes defined but missing route", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName:  "agent",
						HeaderValue: &v1alpha1.StringMatch{Exact: "exact"},
					},
				},
			},
		}}
		invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{
			Name: "not-in-steps",
		})
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalideStepRouteNameNotFoundInManagedRoutes, allErrs[0].Detail)
	})
}

func TestValidateRolloutStrategyCanarySetHeaderRoutingALB(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
		TrafficRouting: &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{
				RootService: "action_name",
			},
		},
	}

	t.Run("using SetHeaderRouting step with multiple values", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "agent",
						HeaderValue: &v1alpha1.StringMatch{
							Exact: "chrome",
							Regex: "chrome(.*)",
						},
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetHeaderRouteALBValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetHeaderRouting step with missed values", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "agent",
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStringMatchMissedValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetHeaderRouting step with invalid ALB match value", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "agent",
						HeaderValue: &v1alpha1.StringMatch{
							Prefix: "chrome",
						},
					},
				},
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetHeaderRouteALBValuePolicy, allErrs[0].Detail)
	})
}

func TestValidateRolloutStrategyCanarySetMirrorRouteIstio(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
		TrafficRouting: &v1alpha1.RolloutTrafficRouting{
			Istio: &v1alpha1.IstioTrafficRouting{
				VirtualService: &v1alpha1.IstioVirtualService{Name: "virtual-service"},
			},
		},
	}

	t.Run("using SetMirrorRoute step without the traffic routing", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = nil
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name:       "test-mirror-1",
				Match:      nil,
				Percentage: nil,
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidSetMirrorRouteTrafficPolicy, allErrs[0].Detail)
	})

	t.Run("using SetMirrorRoute step with multiple values", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{
						Exact:  "test",
						Prefix: "test",
					},
					Path:    nil,
					Headers: nil,
				}},
				Percentage: nil,
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStringMatchMultipleValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetMirrorRoute step with missed match and no kind", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{{
					Method:  &v1alpha1.StringMatch{},
					Path:    nil,
					Headers: nil,
				}},
				Percentage: nil,
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalidStringMatchMissedValuePolicy, allErrs[0].Detail)
	})

	t.Run("using SetMirrorRoute step without managedRoutes not defined", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{
						Exact: "exact",
					},
				}},
				Percentage: nil,
			},
		}}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, fmt.Sprintf(MissingFieldMessage, "spec.strategy.canary.trafficRouting.managedRoutes"), allErrs[0].Detail)
	})

	t.Run("using SetMirrorRoute step without managedRoutes defined but missing route", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{
						Exact: "GET",
					},
					Path: &v1alpha1.StringMatch{
						Prefix: "/",
					},
				}},
				Percentage: nil,
			},
		}}
		invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{
			Name: "not-in-steps",
		})
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, InvalideStepRouteNameNotFoundInManagedRoutes, allErrs[0].Detail)
	})

	t.Run("using SetMirrorRoute step with managedRoutes defined", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{{
					Method: &v1alpha1.StringMatch{
						Exact: "GET",
					},
					Path: &v1alpha1.StringMatch{
						Prefix: "/",
					},
				}},
				Percentage: nil,
			},
		}}
		invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(invalidRo.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{
			Name: "test-mirror-1",
		})
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Len(t, allErrs, 0)
	})
}

func TestInvalidMaxSurgeMaxUnavailable(t *testing.T) {
	r := func(maxSurge, maxUnavailable intstr.IntOrString) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						MaxSurge:       &maxSurge,
						MaxUnavailable: &maxUnavailable,
					},
				},
			},
		}
	}
	path := &field.Path{}
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromInt(0), intstr.FromInt(0)), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromString("0"), intstr.FromInt(0)), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromString("0%"), intstr.FromInt(0)), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromInt(0), intstr.FromString("0")), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromInt(0), intstr.FromString("0%")), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromString("0"), intstr.FromString("0")), path)[0].Detail)
	assert.Equal(t, InvalidMaxSurgeMaxUnavailable, invalidMaxSurgeMaxUnavailable(r(intstr.FromString("0%"), intstr.FromString("0%")), path)[0].Detail)
}

func TestHasMultipleStepsType(t *testing.T) {
	setWeight := int32(1)
	pauseDuration := intstr.FromInt(1)
	step := v1alpha1.CanaryStep{
		SetWeight: &setWeight,
	}

	allErrs := hasMultipleStepsType(step, field.NewPath(""))
	assert.Empty(t, allErrs)

	step.Pause = &v1alpha1.RolloutPause{
		Duration: &pauseDuration,
	}
	allErrs = hasMultipleStepsType(step, field.NewPath(""))
	assert.Equal(t, InvalidStepMessage, allErrs[0].Detail)
}

func TestCanaryScaleDownDelaySeconds(t *testing.T) {
	selector := &metav1.LabelSelector{
		MatchLabels: map[string]string{"key": "value"},
	}
	ro := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Selector: selector,
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService:         "stable",
					CanaryService:         "canary",
					ScaleDownDelaySeconds: ptr.To[int32](60),
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector.MatchLabels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Resources: corev1.ResourceRequirements{},
						Image:     "foo",
						Name:      "image-name",
					}},
				},
			},
		},
	}
	t.Run("scaleDownDelaySeconds with basic canary", func(t *testing.T) {
		ro := ro.DeepCopy()
		allErrs := ValidateRollout(ro)
		assert.EqualError(t, allErrs[0], fmt.Sprintf("spec.strategy.scaleDownDelaySeconds: Invalid value: 60: %s", InvalidCanaryScaleDownDelay))
	})
	t.Run("scaleDownDelaySeconds with traffic weight canary", func(t *testing.T) {
		ro := ro.DeepCopy()
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			SMI: &v1alpha1.SMITrafficRouting{},
		}
		allErrs := ValidateRollout(ro)
		assert.Empty(t, allErrs)
	})
}

func TestCanaryDynamicStableScale(t *testing.T) {
	selector := &metav1.LabelSelector{
		MatchLabels: map[string]string{"key": "value"},
	}
	ro := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Selector: selector,
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService:      "stable",
					CanaryService:      "canary",
					DynamicStableScale: true,
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector.MatchLabels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Resources: corev1.ResourceRequirements{},
						Image:     "foo",
						Name:      "image-name",
					}},
				},
			},
		},
	}
	t.Run("dynamicStableScale with basic canary", func(t *testing.T) {
		ro := ro.DeepCopy()
		allErrs := ValidateRollout(ro)
		assert.EqualError(t, allErrs[0], fmt.Sprintf("spec.strategy.dynamicStableScale: Invalid value: true: %s", InvalidCanaryDynamicStableScale))
	})
	t.Run("dynamicStableScale with scaleDownDelaySeconds", func(t *testing.T) {
		ro := ro.DeepCopy()
		ro.Spec.Strategy.Canary.ScaleDownDelaySeconds = ptr.To[int32](60)
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			SMI: &v1alpha1.SMITrafficRouting{},
		}
		allErrs := ValidateRollout(ro)
		assert.EqualError(t, allErrs[0], fmt.Sprintf("spec.strategy.dynamicStableScale: Invalid value: true: %s", InvalidCanaryDynamicStableScaleWithScaleDownDelay))
	})

}

func TestWorkloadRefWithTemplate(t *testing.T) {
	selector := &metav1.LabelSelector{
		MatchLabels: map[string]string{"key": "value"},
	}
	ro := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			WorkloadRef: &v1alpha1.ObjectRef{
				Name:       "my-deployment",
				Kind:       "Deployment",
				APIVersion: "apps/v1",
			},
			Selector: selector,
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: "stable",
					CanaryService: "canary",
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector.MatchLabels,
				},
			},
		},
	}
	t.Run("workload reference with template", func(t *testing.T) {
		ro := ro.DeepCopy()
		allErrs := ValidateRollout(ro)
		assert.Equal(t, 1, len(allErrs))
		assert.EqualError(t, allErrs[0], "spec.template: Internal error: template must be empty for workload reference rollout")
	})
	t.Run("valid workload reference with selector", func(t *testing.T) {
		ro := ro.DeepCopy()
		ro.Spec.Template = corev1.PodTemplateSpec{}
		allErrs := ValidateRollout(ro)
		assert.Equal(t, 0, len(allErrs))
	})
	t.Run("valid workload reference without selector", func(t *testing.T) {
		ro := ro.DeepCopy()
		ro.Spec.Selector = nil
		ro.Spec.Template = corev1.PodTemplateSpec{}
		allErrs := ValidateRollout(ro)
		assert.Equal(t, 0, len(allErrs))
	})
}

func TestCanaryExperimentStepWithWeight(t *testing.T) {
	canaryStrategy := &v1alpha1.CanaryStrategy{
		CanaryService: "canary",
		StableService: "stable",
		Steps: []v1alpha1.CanaryStep{{
			Experiment: &v1alpha1.RolloutExperimentStep{
				Templates: []v1alpha1.RolloutExperimentTemplate{{
					Name:   "template",
					Weight: ptr.To[int32](20),
				}},
			},
		}},
	}
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = canaryStrategy

	t.Run("invalid - no TrafficRouting set", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 1, len(allErrs))
		assert.Equal(t, "Experiment template weight cannot be set unless TrafficRouting is enabled", allErrs[0].Detail)
	})

	t.Run("invalid - empty TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 1, len(allErrs))
		assert.Equal(t, errTrafficRoutingWithExperimentSupport, allErrs[0].Detail)
	})

	t.Run("unsupported - Nginx TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Nginx: &v1alpha1.NginxTrafficRouting{
				StableIngress: "nginx-ingress",
			},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 1, len(allErrs))
		assert.Equal(t, errTrafficRoutingWithExperimentSupport, allErrs[0].Detail)
	})

	t.Run("unsupported - Ambassador TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Ambassador: &v1alpha1.AmbassadorTrafficRouting{
				Mappings: []string{"stable-mapping"},
			},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 1, len(allErrs))
		assert.Equal(t, errTrafficRoutingWithExperimentSupport, allErrs[0].Detail)
	})

	t.Run("unsupported - Istio TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Istio: &v1alpha1.IstioTrafficRouting{
				VirtualService: &v1alpha1.IstioVirtualService{
					Name: "virtualSvc",
				},
			},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})

	t.Run("success - SMI TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			SMI: &v1alpha1.SMITrafficRouting{},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})

	t.Run("success - ALB TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})

	t.Run("unsupported - AppMesh TrafficRouting", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			AppMesh: &v1alpha1.AppMeshTrafficRouting{},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 1, len(allErrs))
		assert.Equal(t, errTrafficRoutingWithExperimentSupport, allErrs[0].Detail)
	})

	t.Run("success - Plugins", func(t *testing.T) {
		invalidRo := ro.DeepCopy()
		invalidRo.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Plugins: map[string]json.RawMessage{
				"any/plugin": {},
			},
		}
		allErrs := ValidateRolloutStrategyCanary(invalidRo, field.NewPath(""))
		assert.Equal(t, 0, len(allErrs))
	})
}

func TestGetRolloutWarnings(t *testing.T) {
	newRollout := func(labels, annotations map[string]string) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{Name: "my-rollout"},
			Spec: v1alpha1.RolloutSpec{
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations},
				},
			},
		}
	}
	canary := func(canaryMd, stableMd *v1alpha1.PodTemplateMetadata) v1alpha1.RolloutStrategy {
		return v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{CanaryMetadata: canaryMd, StableMetadata: stableMd}}
	}
	blueGreen := func(previewMd, activeMd *v1alpha1.PodTemplateMetadata) v1alpha1.RolloutStrategy {
		return v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{PreviewMetadata: previewMd, ActiveMetadata: activeMd}}
	}
	labels := func(kv ...string) *v1alpha1.PodTemplateMetadata {
		md := &v1alpha1.PodTemplateMetadata{Labels: map[string]string{}}
		for i := 0; i < len(kv); i += 2 {
			md.Labels[kv[i]] = kv[i+1]
		}
		return md
	}

	tests := []struct {
		name        string
		labels      map[string]string
		annotations map[string]string
		strategy    v1alpha1.RolloutStrategy
		expected    []string
	}{
		{
			name:     "no ephemeral metadata",
			labels:   map[string]string{"app": "foo"},
			strategy: canary(nil, nil),
			expected: nil,
		},
		{
			name:     "canary stableMetadata label overrides template label",
			labels:   map[string]string{"app": "foo", "role": "stable"},
			strategy: canary(nil, labels("role", "stable")),
			expected: []string{
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "role", "labels", "spec.strategy.canary.stableMetadata", "labels"),
			},
		},
		{
			name:        "canary canaryMetadata annotation overrides template annotation",
			annotations: map[string]string{"note": "base"},
			strategy:    canary(&v1alpha1.PodTemplateMetadata{Annotations: map[string]string{"note": "canary"}}, nil),
			expected: []string{
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "annotation", "note", "annotations", "spec.strategy.canary.canaryMetadata", "annotations"),
			},
		},
		{
			name:     "blueGreen preview and active metadata override template label",
			labels:   map[string]string{"role": "base"},
			strategy: blueGreen(labels("role", "preview"), labels("role", "active")),
			expected: []string{
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "role", "labels", "spec.strategy.blueGreen.previewMetadata", "labels"),
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "role", "labels", "spec.strategy.blueGreen.activeMetadata", "labels"),
			},
		},
		{
			name:     "different keys",
			labels:   map[string]string{"app": "foo"},
			strategy: canary(labels("role", "canary"), labels("role", "stable")),
			expected: nil,
		},
		{
			name:        "same key as label in one place and annotation in the other",
			annotations: map[string]string{"role": "base"},
			strategy:    canary(labels("role", "canary"), nil),
			expected:    nil,
		},
		{
			name:     "issue 4755 example",
			labels:   map[string]string{"test": "test"},
			strategy: canary(labels("test", "canary"), labels("test", "stable")),
			expected: []string{
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "test", "labels", "spec.strategy.canary.canaryMetadata", "labels"),
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "test", "labels", "spec.strategy.canary.stableMetadata", "labels"),
			},
		},
		{
			name:     "multiple keys are reported in sorted order",
			labels:   map[string]string{"c": "1", "a": "1", "b": "1"},
			strategy: canary(nil, labels("c", "2", "a", "2", "b", "2")),
			expected: []string{
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "a", "labels", "spec.strategy.canary.stableMetadata", "labels"),
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "b", "labels", "spec.strategy.canary.stableMetadata", "labels"),
				fmt.Sprintf(DuplicateEphemeralMetadataWarning, "my-rollout", "label", "c", "labels", "spec.strategy.canary.stableMetadata", "labels"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ro := newRollout(tt.labels, tt.annotations)
			ro.Spec.Strategy = tt.strategy
			assert.Equal(t, tt.expected, GetRolloutWarnings(ro))
		})
	}
}

func bgFields(errs field.ErrorList) []string {
	out := []string{}
	for _, e := range errs {
		out = append(out, e.Field)
	}
	return out
}

func TestValidateRolloutStrategyBlueGreenTrafficRouting(t *testing.T) {
	newRollout := func(tr *v1alpha1.RolloutTrafficRouting, preview string) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "active", PreviewService: preview, TrafficRouting: tr},
		}}}
	}
	path := field.NewPath("spec", "strategy") // as passed by ValidateRolloutStrategy
	alb := &v1alpha1.ALBTrafficRouting{Ingress: "ingress", ServicePort: 80}

	// every traffic router of canary.trafficRouting except AppMesh
	for name, tr := range map[string]*v1alpha1.RolloutTrafficRouting{
		"alb":        {ALB: alb},
		"istio":      {Istio: &v1alpha1.IstioTrafficRouting{VirtualService: &v1alpha1.IstioVirtualService{Name: "vs"}}},
		"nginx":      {Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "ingress"}},
		"smi":        {SMI: &v1alpha1.SMITrafficRouting{}},
		"ambassador": {Ambassador: &v1alpha1.AmbassadorTrafficRouting{Mappings: []string{"m"}}},
		"traefik":    {Traefik: &v1alpha1.TraefikTrafficRouting{WeightedTraefikServiceName: "ts"}},
		"apisix":     {Apisix: &v1alpha1.ApisixTrafficRouting{Route: &v1alpha1.ApisixRoute{Name: "r"}}},
		"plugin":     {Plugins: map[string]json.RawMessage{"argoproj-labs/gatewayAPI": json.RawMessage(`{"httpRoute":"r"}`)}},
	} {
		assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(tr, "preview"), path), name)
	}

	// rejected combinations
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{}, "preview"), path)), "no router")
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.appMesh"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{AppMesh: &v1alpha1.AppMeshTrafficRouting{}}, "preview"), path)))
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.managedRoutes"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{ALB: alb, ManagedRoutes: []v1alpha1.MangedRoutes{{Name: "h"}}}, "preview"), path)))
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.maxTrafficWeight"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{ALB: alb, MaxTrafficWeight: ptr.To[int32](1000)}, "preview"), path)), "maxTrafficWeight: nginx and plugins only, as for canary")
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "i"}, MaxTrafficWeight: ptr.To[int32](1000)}, "preview"), path))
	assert.Equal(t, []string{"spec.strategy.blueGreen.previewService"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{ALB: alb}, ""), path)), "generic mode moves traffic to the preview service")
	assert.ElementsMatch(t, []string{
		"spec.strategy.blueGreen.trafficRouting.alb.ingress",
		"spec.strategy.blueGreen.trafficRouting.alb.servicePort",
	}, bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{}}, "preview"), path)))

	// APISIX needs a route
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.apisix.route.name"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.RolloutTrafficRouting{Apisix: &v1alpha1.ApisixTrafficRouting{}}, "preview"), path)))

	// pingPong without trafficRouting
	ro := newRollout(nil, "preview")
	ro.Spec.Strategy.BlueGreen.PingPong = &v1alpha1.PingPongSpec{}
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
	// no traffic routing: unchanged
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(nil, ""), path))
}

func TestValidateRolloutStrategyBlueGreenPingPong(t *testing.T) {
	path := field.NewPath("spec", "strategy") // as passed by ValidateRolloutStrategy
	alb := &v1alpha1.ALBTrafficRouting{Ingress: "ingress", ServicePort: 80, RootService: "root"}
	newRollout := func(pp *v1alpha1.PingPongSpec, preview string) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "active", PreviewService: preview,
				TrafficRouting: &v1alpha1.RolloutTrafficRouting{ALB: alb.DeepCopy()},
				PingPong:       pp,
			},
		}}}
	}
	// previewService is optional with pingPong
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}, ""), path))
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PingService: "ping", PongService: "pong"}, "preview"), path))

	// pingPong: {} = controller-managed ping and pong services
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{}, ""), path))
	// explicit names: both or none
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong.pongService"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PingService: "ping"}, ""), path)))
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong.pingService"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PongService: "pong"}, ""), path)))
	// a managed name must not be the active service ("<rollout>-ping")
	ro := newRollout(&v1alpha1.PingPongSpec{}, "")
	ro.Name = "demo"
	ro.Spec.Strategy.BlueGreen.ActiveService = "demo-ping"
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong.pongService"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PingService: "ping", PongService: "ping"}, ""), path)))
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong"},
		bgFields(ValidateRolloutStrategyBlueGreen(newRollout(&v1alpha1.PingPongSpec{PingService: "active", PongService: "pong"}, ""), path)))

	// ALB ping-pong needs a rootService (as for canary)
	ro = newRollout(&v1alpha1.PingPongSpec{}, "")
	ro.Spec.Strategy.BlueGreen.TrafficRouting.ALB.RootService = ""
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.alb.rootService"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
	// ping-pong: ALB, Istio and plugins only (as for canary)
	ro = newRollout(&v1alpha1.PingPongSpec{}, "")
	ro.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: "i"}}
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
	ro.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Plugins: map[string]json.RawMessage{"p": json.RawMessage(`{}`)}}
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(ro, path))
	ro.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{VirtualService: &v1alpha1.IstioVirtualService{Name: "vs"}}}
	assert.Empty(t, ValidateRolloutStrategyBlueGreen(ro, path))
	// every configured router must support ping-pong
	ro.Spec.Strategy.BlueGreen.TrafficRouting.Nginx = &v1alpha1.NginxTrafficRouting{StableIngress: "i"}
	assert.Equal(t, []string{"spec.strategy.blueGreen.pingPong"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
	// Istio subset-level routing does not need ping-pong
	ro.Spec.Strategy.BlueGreen.TrafficRouting = &v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{
		VirtualService: &v1alpha1.IstioVirtualService{Name: "vs"}, DestinationRule: &v1alpha1.IstioDestinationRule{Name: "dr"}}}
	assert.Equal(t, []string{"spec.strategy.blueGreen.trafficRouting.istio.destinationRule"}, bgFields(ValidateRolloutStrategyBlueGreen(ro, path)))
}

func TestValidateRolloutStrategyCanaryPingPongStillNeedsNames(t *testing.T) {
	ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
		PingPong:       &v1alpha1.PingPongSpec{},
		TrafficRouting: &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: "i", ServicePort: 80, RootService: "root"}},
	}}}}
	errs := ValidateRolloutStrategyCanary(ro, field.NewPath("spec", "strategy", "canary"))
	assert.Contains(t, bgFields(errs), "spec.strategy.canary.pingPong.pingService")
	assert.Contains(t, bgFields(errs), "spec.strategy.canary.pingPong.pongService")
}
