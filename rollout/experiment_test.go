package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestGetExperimentFromTemplate(t *testing.T) {
	steps := []v1alpha1.CanaryStep{{
		Experiment: &v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{{
				Name:     "stable-template",
				SpecRef:  v1alpha1.StableSpecRef,
				Replicas: ptr.To[int32](1),
			}},
		},
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.CurrentStepIndex = ptr.To[int32](0)
	r2.Status.StableRS = rs1PodHash

	stable, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, rs1.Spec.Template, stable.Spec.Templates[0].Template)
	assert.Equal(t, rs1.Spec.Selector, stable.Spec.Templates[0].Selector)

	newSelector := metav1.LabelSelector{
		MatchLabels: map[string]string{
			"foo": "bar",
		},
	}
	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].Selector = &newSelector
	modifiedSelector, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, newSelector, *modifiedSelector.Spec.Templates[0].Selector)

	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].SpecRef = v1alpha1.CanarySpecRef
	canary, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, rs2.Spec.Template, canary.Spec.Templates[0].Template)

	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].Metadata.Annotations = map[string]string{"abc": "def"}
	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].Metadata.Labels = map[string]string{"123": "456"}
	modifiedLabelAndAnnotations, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, modifiedLabelAndAnnotations.Spec.Templates[0].Template.ObjectMeta.Annotations["abc"], "def")
	assert.Equal(t, modifiedLabelAndAnnotations.Spec.Templates[0].Template.ObjectMeta.Labels["123"], "456")

	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].SpecRef = v1alpha1.ReplicaSetSpecRef("test")
	invalidRef, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, invalidRef)
	assert.NotNil(t, err)
	assert.Error(t, err, "Invalid template step SpecRef: must be canary or stable")

	r2.Spec.Strategy.Canary.Steps[0].Experiment = nil
	noStep, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, noStep)
	assert.Nil(t, err)
}

func TestGetExperimentFromTemplateModifiedLabelsDoesntChangeRefReplicatSet(t *testing.T) {
	steps := []v1alpha1.CanaryStep{{
		Experiment: &v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{{
				Name:     "stable-template",
				SpecRef:  v1alpha1.StableSpecRef,
				Replicas: ptr.To[int32](1),
			}},
		},
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)
	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].Metadata.Annotations = map[string]string{"abc": "def"}
	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].Metadata.Labels = map[string]string{"123": "456"}

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	stableRsTemplate := rs1.Spec.Template.DeepCopy()
	canaryRsTemplate := rs2.Spec.Template.DeepCopy()
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.CurrentStepIndex = ptr.To[int32](0)
	r2.Status.StableRS = rs1PodHash

	_, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, stableRsTemplate, &rs1.Spec.Template)

	r2.Spec.Strategy.Canary.Steps[0].Experiment.Templates[0].SpecRef = v1alpha1.CanarySpecRef
	_, err = GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)
	assert.Equal(t, canaryRsTemplate, &rs2.Spec.Template)
}

// TestRolloutCreateExperimentWithService verifies the controller sets CreateService for Experiment Template as expected.
// CreateService is true when Weight is set in RolloutExperimentStep for template, otherwise false.
func TestRolloutCreateExperimentWithService(t *testing.T) {
	steps := []v1alpha1.CanaryStep{{
		Experiment: &v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{
				// Service should be created for "stable-template"
				{
					Name:     "stable-template",
					SpecRef:  v1alpha1.StableSpecRef,
					Replicas: ptr.To[int32](1),
					Weight:   ptr.To[int32](5),
				},
				// Service should NOT be created for "canary-template"
				{
					Name:     "canary-template",
					SpecRef:  v1alpha1.CanarySpecRef,
					Replicas: ptr.To[int32](1),
				},
			},
		},
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.CurrentStepIndex = ptr.To[int32](0)
	r2.Status.StableRS = rs1PodHash

	ex, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)

	assert.Equal(t, "stable-template", ex.Spec.Templates[0].Name)
	assert.NotNil(t, ex.Spec.Templates[0].Service)

	assert.Equal(t, "canary-template", ex.Spec.Templates[1].Name)
	assert.Nil(t, ex.Spec.Templates[1].Service)
}

// TestRolloutCreateWeightlessExperimentWithService does the same as TestRolloutCreateExperimentWithService, but when weight is not set.
// CreateService is true when Service is set, even when Weight isn't, otherwise false.
func TestRolloutCreateWeightlessExperimentWithServiceAndName(t *testing.T) {
	steps := []v1alpha1.CanaryStep{{
		Experiment: &v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{
				// Service should be created for "stable-weightless-named-template"
				{
					Name:     "stable-weightless-named-template",
					SpecRef:  v1alpha1.StableSpecRef,
					Replicas: ptr.To[int32](1),
					Service: &v1alpha1.TemplateService{
						Name: "test-service",
					},
				},
				// Service should NOT be created for "canary-weightless-named-template"
				{
					Name:     "canary-weightless-named-template",
					SpecRef:  v1alpha1.CanarySpecRef,
					Replicas: ptr.To[int32](1),
				},
			},
		},
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.CurrentStepIndex = ptr.To[int32](0)
	r2.Status.StableRS = rs1PodHash

	ex, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)

	assert.Equal(t, "stable-weightless-named-template", ex.Spec.Templates[0].Name)
	assert.NotNil(t, ex.Spec.Templates[0].Service)

	assert.Equal(t, "canary-weightless-named-template", ex.Spec.Templates[1].Name)
	assert.Nil(t, ex.Spec.Templates[1].Service)
}

// TestRolloutCreateWeightlessExperimentWithService does the same as TestRolloutCreateWeightlessExperimentWithServiceAndName, but when Name is not set.
func TestRolloutCreateWeightlessExperimentWithService(t *testing.T) {
	steps := []v1alpha1.CanaryStep{{
		Experiment: &v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{
				// Service should be created for "stable-weightless-template"
				{
					Name:     "stable-weightless-template",
					SpecRef:  v1alpha1.StableSpecRef,
					Replicas: ptr.To[int32](1),
					Service:  &v1alpha1.TemplateService{},
				},
				// Service should NOT be created for "canary-weightless-template"
				{
					Name:     "canary-weightless-template",
					SpecRef:  v1alpha1.CanarySpecRef,
					Replicas: ptr.To[int32](1),
				},
			},
		},
	}}

	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	r2.Status.CurrentStepIndex = ptr.To[int32](0)
	r2.Status.StableRS = rs1PodHash

	ex, err := GetExperimentFromTemplate(r2, rs1, rs2)
	assert.Nil(t, err)

	assert.Equal(t, "stable-weightless-template", ex.Spec.Templates[0].Name)
	assert.NotNil(t, ex.Spec.Templates[0].Service)

	assert.Equal(t, "canary-weightless-template", ex.Spec.Templates[1].Name)
	assert.Nil(t, ex.Spec.Templates[1].Service)
}
