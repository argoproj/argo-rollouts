package analysis

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

func TestBuildArgumentsForRolloutAnalysisRun(t *testing.T) {
	new := v1alpha1.Latest
	stable := v1alpha1.Stable
	annotationPath := fmt.Sprintf("metadata.annotations['%s']", annotations.RevisionAnnotation)
	rolloutAnalysis := &v1alpha1.RolloutAnalysis{
		Args: []v1alpha1.AnalysisRunArgument{
			{
				Name:  "hard-coded-value-key",
				Value: "hard-coded-value",
			},
			{
				Name: "stable-key",
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					PodTemplateHashValue: &stable,
				},
			},
			{
				Name: "new-key",
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					PodTemplateHashValue: &new,
				},
			},
			{
				Name: "metadata.labels['app']",
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					FieldRef: &v1alpha1.FieldRef{FieldPath: "metadata.labels['app']"},
				},
			},
			{
				Name: "metadata.labels['env']",
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					FieldRef: &v1alpha1.FieldRef{FieldPath: "metadata.labels['env']"},
				},
			},
			{
				Name: annotationPath,
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					FieldRef: &v1alpha1.FieldRef{FieldPath: annotationPath},
				},
			},
			{
				Name: "status.pauseConditions[0].reason",
				ValueFrom: &v1alpha1.ArgumentValueFrom{
					FieldRef: &v1alpha1.FieldRef{FieldPath: "status.pauseConditions[0].reason"},
				},
			},
		},
	}
	stableRS := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "stable-rs",
			Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abcdef"},
		},
	}
	newRS := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "new-rs",
			Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "123456"},
		},
	}
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			UID:       uuid.NewUUID(),
			Name:      "test",
			Namespace: metav1.NamespaceDefault,
			Annotations: map[string]string{
				annotations.RevisionAnnotation: "1",
			},
			Labels: map[string]string{
				"app": "app",
				"env": "test",
			},
		},
		Spec: v1alpha1.RolloutSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "app",
						"env": "test",
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "container-name",
							Image: "foo/bar",
						},
					},
				},
			},
			RevisionHistoryLimit: nil,
			Replicas:             func() *int32 { i := int32(1); return &i }(),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{
				"app": "app",
				"env": "test",
			}},
		},
		Status: v1alpha1.RolloutStatus{
			PauseConditions: []v1alpha1.PauseCondition{
				{
					Reason: "test-reason",
				},
			},
		},
	}

	args, err := BuildArgumentsForRolloutAnalysisRun(rolloutAnalysis.Args, stableRS, newRS, ro)
	assert.NoError(t, err)
	assert.Contains(t, args, v1alpha1.Argument{Name: "hard-coded-value-key", Value: ptr.To[string]("hard-coded-value")})
	assert.Contains(t, args, v1alpha1.Argument{Name: "stable-key", Value: ptr.To[string]("abcdef")})
	assert.Contains(t, args, v1alpha1.Argument{Name: "new-key", Value: ptr.To[string]("123456")})
	assert.Contains(t, args, v1alpha1.Argument{Name: "metadata.labels['app']", Value: ptr.To[string]("app")})
	assert.Contains(t, args, v1alpha1.Argument{Name: "metadata.labels['env']", Value: ptr.To[string]("test")})
	assert.Contains(t, args, v1alpha1.Argument{Name: annotationPath, Value: ptr.To[string]("1")})
	assert.Contains(t, args, v1alpha1.Argument{Name: "status.pauseConditions[0].reason", Value: ptr.To[string]("test-reason")})
}

func TestPrePromotionLabels(t *testing.T) {
	podHash := "abcd123"
	expected := map[string]string{
		v1alpha1.LabelKeyControllerInstanceID: "test",
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypePrePromotionLabel,
		v1alpha1.DefaultRolloutUniqueLabelKey: podHash,
	}
	generated := PrePromotionLabels(podHash, "test")
	assert.Equal(t, expected, generated)
}

func TestPostPromotionLabels(t *testing.T) {
	podHash := "abcd123"
	expected := map[string]string{
		v1alpha1.LabelKeyControllerInstanceID: "test",
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypePostPromotionLabel,
		v1alpha1.DefaultRolloutUniqueLabelKey: podHash,
	}
	generated := PostPromotionLabels(podHash, "test")
	assert.Equal(t, expected, generated)
}

func TestStepLabels(t *testing.T) {
	podHash := "abcd123"
	expected := map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: podHash,
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypeStepLabel,
		v1alpha1.RolloutCanaryStepIndexLabel:  "1",
		v1alpha1.LabelKeyControllerInstanceID: "test",
	}
	generated := StepLabels(1, podHash, "test")
	assert.Equal(t, expected, generated)
}

func TestBackgroundLabels(t *testing.T) {
	podHash := "abcd123"
	expected := map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: podHash,
		v1alpha1.RolloutTypeLabel:             v1alpha1.RolloutTypeBackgroundRunLabel,
		v1alpha1.LabelKeyControllerInstanceID: "test",
	}
	generated := BackgroundLabels(podHash, "test")
	assert.Equal(t, expected, generated)
}

func TestValidateMetrics(t *testing.T) {
	t.Run("Ensure count >= failureLimit + consecutiveSuccessLimit", func(t *testing.T) {
		failureLimit := intstr.FromInt(2)
		count := intstr.FromInt(1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					Count:        &count,
					FailureLimit: &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: count (1) must be >= failureLimit + consecutiveSuccessLimit (2 + 0) if both >= 0")
		count = intstr.FromInt(0)
		spec.Metrics[0].Count = &count
		err = ValidateMetrics(spec.Metrics)
		assert.NoError(t, err)
	})
	t.Run("Ensure count must be >= inconclusiveLimit", func(t *testing.T) {
		inconclusiveLimit := intstr.FromInt(2)
		count := intstr.FromInt(1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:              "success-rate",
					Count:             &count,
					InconclusiveLimit: &inconclusiveLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: count must be >= inconclusiveLimit")
		count = intstr.FromInt(0)
		spec.Metrics[0].Count = &count
		err = ValidateMetrics(spec.Metrics)
		assert.NoError(t, err)
	})
	t.Run("Validate metric", func(t *testing.T) {
		failureLimit := intstr.FromInt(2)
		count := intstr.FromInt(2)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					Count:        &count,
					Interval:     "60s",
					FailureLimit: &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.NoError(t, err)
	})
	t.Run("Ensure valid internal string", func(t *testing.T) {
		failureLimit := intstr.FromInt(2)
		count := intstr.FromInt(2)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					Count:        &count,
					Interval:     "60s-typo",
					FailureLimit: &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.Regexp(t, `metrics\[0\]: invalid interval string: time: unknown unit (")?s-typo(")? in duration (")?60s-typo(")?`, err)
	})
	t.Run("Ensure valid initialDelay string", func(t *testing.T) {
		failureLimit := intstr.FromInt(2)
		count := intstr.FromInt(2)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					Count:        &count,
					Interval:     "60s",
					InitialDelay: "60s-typo",
					FailureLimit: &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.Regexp(t, `metrics\[0\]: invalid startDelay string: time: unknown unit (")?s-typo(")? in duration (")?60s-typo(")?`, err)
	})
	t.Run("Ensure metric provider listed", func(t *testing.T) {
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "no metrics specified")
	})
	t.Run("Ensure interval set when count > 1", func(t *testing.T) {
		count := intstr.FromInt(2)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:  "success-rate",
					Count: &count,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: interval must be specified when count > 1")
	})
	t.Run("Ensure no duplicate metric names", func(t *testing.T) {
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "success-rate",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
				{
					Name: "success-rate",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[1]: duplicate name 'success-rate'")
	})
	t.Run("Ensure failureLimit >= -1", func(t *testing.T) {
		failureLimit := intstr.FromInt(-2)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:         "success-rate",
					FailureLimit: &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: failureLimit must be >= 0, or -1 to be disabled")
	})
	t.Run("Ensure inconclusiveLimit >= 0", func(t *testing.T) {
		inconclusiveLimit := intstr.FromInt(-1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:              "success-rate",
					InconclusiveLimit: &inconclusiveLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: inconclusiveLimit must be >= 0")
	})
	t.Run("Ensure consecutiveErrorLimit >= 0", func(t *testing.T) {
		errorLimit := intstr.FromInt(-1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:                  "success-rate",
					ConsecutiveErrorLimit: &errorLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: consecutiveErrorLimit must be >= 0")
	})
	t.Run("Ensure metric has provider", func(t *testing.T) {
		count := intstr.FromInt(1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:  "success-rate",
					Count: &count,
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: no provider specified")
	})
	t.Run("Ensure metric does not have more than 1 provider", func(t *testing.T) {
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "success-rate",
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
						Job:        &v1alpha1.JobMetric{},
						Wavefront:  &v1alpha1.WavefrontMetric{},
						Kayenta:    &v1alpha1.KayentaMetric{},
						Web:        &v1alpha1.WebMetric{},
						Datadog:    &v1alpha1.DatadogMetric{},
						NewRelic:   &v1alpha1.NewRelicMetric{},
						CloudWatch: &v1alpha1.CloudWatchMetric{},
						Graphite:   &v1alpha1.GraphiteMetric{},
						Influxdb:   &v1alpha1.InfluxdbMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: multiple providers specified")
	})
	t.Run("Ensure consecutiveSuccessLimit >= 0", func(t *testing.T) {
		consecutiveSuccessLimit := intstr.FromInt(-1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:                    "success-rate",
					ConsecutiveSuccessLimit: &consecutiveSuccessLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: consecutiveSuccessLimit must be >= 0")
	})
	t.Run("Ensure consecutiveSuccessLimit and failureLimit are not both disabled", func(t *testing.T) {
		consecutiveSuccessLimit := intstr.FromInt(0)
		failureLimit := intstr.FromInt(-1)
		spec := v1alpha1.AnalysisTemplateSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name:                    "success-rate",
					ConsecutiveSuccessLimit: &consecutiveSuccessLimit,
					FailureLimit:            &failureLimit,
					Provider: v1alpha1.MetricProvider{
						Prometheus: &v1alpha1.PrometheusMetric{},
					},
				},
			},
		}
		err := ValidateMetrics(spec.Metrics)
		assert.EqualError(t, err, "metrics[0]: failureLimit and consecutiveSuccessLimit cannot both be disabled")
	})

	consecutiveFailureMetric := func(consecutiveFailureLimit, failureLimit, consecutiveSuccessLimit, count int) []v1alpha1.Metric {
		return []v1alpha1.Metric{{
			Name:                    "success-rate",
			Interval:                "60s",
			ConsecutiveFailureLimit: ptr.To(intstr.FromInt(consecutiveFailureLimit)),
			FailureLimit:            ptr.To(intstr.FromInt(failureLimit)),
			ConsecutiveSuccessLimit: ptr.To(intstr.FromInt(consecutiveSuccessLimit)),
			Count:                   ptr.To(intstr.FromInt(count)),
			Provider: v1alpha1.MetricProvider{
				Prometheus: &v1alpha1.PrometheusMetric{},
			},
		}}
	}
	t.Run("Ensure consecutiveFailureLimit >= 0", func(t *testing.T) {
		err := ValidateMetrics(consecutiveFailureMetric(-1, 0, 0, 0))
		assert.EqualError(t, err, "metrics[0]: consecutiveFailureLimit must be >= 0")
	})
	t.Run("Ensure failureLimit can be disabled when consecutiveFailureLimit is set", func(t *testing.T) {
		assert.NoError(t, ValidateMetrics(consecutiveFailureMetric(2, -1, 0, 0)))
	})
	t.Run("Ensure consecutiveFailureLimit fits in an int32", func(t *testing.T) {
		metrics := consecutiveFailureMetric(0, -1, 0, 0)
		metrics[0].ConsecutiveFailureLimit = ptr.To(intstr.FromString("2147483648"))
		assert.EqualError(t, ValidateMetrics(metrics), "metrics[0]: consecutiveFailureLimit must be <= 2147483647")

		metrics[0].ConsecutiveFailureLimit = ptr.To(intstr.FromString("2147483647"))
		assert.NoError(t, ValidateMetrics(metrics))
	})
	t.Run("Ensure an out of range negative failureLimit is not wrapped", func(t *testing.T) {
		metrics := consecutiveFailureMetric(2, 0, 0, 0)
		metrics[0].FailureLimit = ptr.To(intstr.FromString("-4294967296"))
		assert.EqualError(t, ValidateMetrics(metrics), "metrics[0]: failureLimit must be >= 0, or -1 to be disabled")
	})
	t.Run("Ensure count >= consecutiveFailureLimit", func(t *testing.T) {
		err := ValidateMetrics(consecutiveFailureMetric(5, -1, 0, 4))
		assert.EqualError(t, err, "metrics[0]: count must be >= consecutiveFailureLimit")
		assert.NoError(t, ValidateMetrics(consecutiveFailureMetric(5, -1, 0, 5)))
	})
	t.Run("Ensure an unset failureLimit does not add to the required count", func(t *testing.T) {
		metrics := consecutiveFailureMetric(2, 0, 5, 5)
		metrics[0].FailureLimit = nil
		assert.NoError(t, ValidateMetrics(metrics))
	})
}

// TestResolveMetricArgs verifies that metric arguments are resolved
func TestResolveMetricArgs(t *testing.T) {
	arg1, arg2 := "success-rate", "success-rate2"
	args := []v1alpha1.Argument{
		{
			Name:  "metric-name",
			Value: &arg1,
		},
		{
			Name:  "metric-name2",
			Value: &arg2,
		},
	}
	metric1 := v1alpha1.Metric{Name: "metric-name", SuccessCondition: "result > {{args.metric-name}}"}
	metric2 := v1alpha1.Metric{Name: "metric-name2", SuccessCondition: "result < {{args.metric-name2}}"}
	newMetric1, _ := ResolveMetricArgs(metric1, args)
	newMetric2, _ := ResolveMetricArgs(metric2, args)
	assert.Equal(t, fmt.Sprintf("result > %s", arg1), newMetric1.SuccessCondition)
	assert.Equal(t, fmt.Sprintf("result < %s", arg2), newMetric2.SuccessCondition)
}

// TestResolveMetricArgsWithQuotes verifies that metric arguments with quotes are resolved
func TestResolveMetricArgsWithQuotes(t *testing.T) {
	arg := "foo \"bar\" baz"

	arguments := []v1alpha1.Argument{{
		Name:  "rate",
		Value: &arg,
	}}
	metric := v1alpha1.Metric{
		Name:             "rate",
		SuccessCondition: "{{args.rate}}",
	}
	newMetric, err := ResolveMetricArgs(metric, arguments)
	assert.NoError(t, err)
	assert.Equal(t, arg, newMetric.SuccessCondition)
}

func Test_ExtractValueFromObject(t *testing.T) {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name: "test",
			Labels: map[string]string{
				"app": "app",
			},
		},
		Status: v1alpha1.RolloutStatus{
			PauseConditions: []v1alpha1.PauseCondition{
				{
					Reason: "test-reason",
				},
			},
		},
		Spec: v1alpha1.RolloutSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"version": "v1",
					},
				},
			},
		},
	}
	tests := map[string]struct {
		path    string
		want    string
		wantErr string
	}{
		"should return a simple metadata value": {
			path: "metadata.name",
			want: "test",
		},
		"should return a label using dot notation": {
			path: "metadata.labels.app",
			want: "app",
		},
		"should fail returning a label using accessor notation": {
			path:    "metadata.labels['app']",
			wantErr: "invalid path metadata.labels['app'] in rollout",
		},
		"should return a status value": {
			path: "status.pauseConditions[0].reason",
			want: "test-reason",
		},
		"should fail when array indexer is not an int": {
			path:    "status.pauseConditions[blah].reason",
			wantErr: "invalid index 'blah'",
		},
		"should fail when array indexer is out of range": {
			path:    "status.pauseConditions[12].reason",
			wantErr: "index 12 out of range",
		},
		"should fail when path references an empty field": {
			path:    "status.pauseConditions[0].startTime",
			wantErr: "invalid path status.pauseConditions[0].startTime in rollout",
		},
		"should fail when path is inavlid": {
			path:    "some.invalid[2].non.existing.path",
			wantErr: "invalid path some.invalid[2].non.existing.path in rollout",
		},
		"should fail when path references a non-primitive value": {
			path:    "status.pauseConditions[0]",
			wantErr: "path status.pauseConditions[0] in rollout must terminate in a primitive value",
		},
		"should return a pod template label using dot notation": {
			path: "spec.template.metadata.labels.version",
			want: "v1",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ExtractValueFromObject(ro, tt.path)
			if err != nil {
				if tt.wantErr != "" {
					assert.EqualError(t, err, tt.wantErr)
				} else {
					t.Errorf("ExtractValueFromObject() error = %v", err)
				}

				return
			}

			if got != tt.want {
				t.Errorf("ExtractValueFromObject() = %v, want %v", got, tt.want)
			}
		})
	}
}
