package rollout

// Tests of what the Experiment of an experiment step looks like, by calling
// the function that builds it with plain values. None of them needs a
// clientset, a controller or a cluster. That the Experiment is created, and
// what becomes of it, is tested in test/e2e.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

// experimentStepRollout returns a canary Rollout at revision 2 whose step at
// stepIndex is the given experiment step, with its stable ReplicaSet (of
// revision 1) and its new one. The steps before it are pauses.
func experimentStepRollout(stepIndex int32, step v1alpha1.RolloutExperimentStep) (ro *v1alpha1.Rollout, stableRS, newRS *appsv1.ReplicaSet) {
	steps := make([]v1alpha1.CanaryStep, stepIndex+1)
	for i := range steps {
		steps[i] = v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}}
	}
	steps[stepIndex] = v1alpha1.CanaryStep{Experiment: &step}
	r1 := newCanaryRollout("foo", 1, nil, steps, ptr.To[int32](stepIndex), intstr.FromInt(0), intstr.FromInt(1))
	r2 := bumpVersion(r1)
	stableRS = newReplicaSetWithStatus(r1, 1, 1)
	newRS = newReplicaSetWithStatus(r2, 1, 1)
	r2.Status.StableRS = stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	return r2, stableRS, newRS
}

// TestExperimentOfAStep: every field of the Experiment that a Rollout makes
// for an experiment step, for one step that uses all of them.
func TestExperimentOfAStep(t *testing.T) {
	step := v1alpha1.RolloutExperimentStep{
		Duration:              "5m",
		ScaleDownDelaySeconds: ptr.To[int32](7),
		Templates: []v1alpha1.RolloutExperimentTemplate{
			{Name: "baseline", SpecRef: v1alpha1.StableSpecRef, Replicas: ptr.To[int32](3)},
			{Name: "canary", SpecRef: v1alpha1.CanarySpecRef, Weight: ptr.To[int32](5)},
			{Name: "named", SpecRef: v1alpha1.CanarySpecRef, Service: &v1alpha1.TemplateService{Name: "its-service"}},
			{Name: "weighted-and-named", SpecRef: v1alpha1.CanarySpecRef, Weight: ptr.To[int32](5), Service: &v1alpha1.TemplateService{Name: "another-service"}},
			{Name: "unnamed", SpecRef: v1alpha1.CanarySpecRef, Service: &v1alpha1.TemplateService{}},
		},
		Analyses: []v1alpha1.RolloutExperimentStepAnalysisTemplateRef{
			{
				Name:         "check",
				TemplateName: "a-template",
				Args: []v1alpha1.AnalysisRunArgument{
					{Name: "plain", Value: "as-it-is"},
					{Name: "stable-hash", ValueFrom: &v1alpha1.ArgumentValueFrom{PodTemplateHashValue: ptr.To(v1alpha1.Stable)}},
					{Name: "latest-hash", ValueFrom: &v1alpha1.ArgumentValueFrom{PodTemplateHashValue: ptr.To(v1alpha1.Latest)}},
				},
			},
			{Name: "cluster-check", TemplateName: "a-cluster-template", ClusterScope: ptr.To(true), RequiredForCompletion: true},
		},
		DryRun: []v1alpha1.DryRun{{MetricName: "someMetric"}, {MetricName: "someOtherMetric"}},
		AnalysisRunMetadata: v1alpha1.AnalysisRunMetadata{
			Labels:      map[string]string{"foo": "bar", "foo2": "bar2"},
			Annotations: map[string]string{"bar": "foo", "bar2": "foo2"},
		},
	}
	ro, stableRS, newRS := experimentStepRollout(2, step)
	ro.Spec.ProgressDeadlineSeconds = ptr.To[int32](30)
	stableRS.Spec.MinReadySeconds, newRS.Spec.MinReadySeconds = 11, 22
	stableHash := stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	newHash := newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	require.NotEqual(t, stableHash, newHash)

	ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
	require.NoError(t, err)

	// The name has the hash of the Rollout's pod template, its revision and
	// the index of the step.
	assert.Equal(t, "foo-"+newHash+"-2-2", ex.Name)
	assert.Equal(t, ro.Namespace, ex.Namespace)
	// The labels are those of the Rollout and the hash. This Rollout has no
	// instance ID.
	assert.Equal(t, map[string]string{"custom": "label", v1alpha1.DefaultRolloutUniqueLabelKey: newHash}, ex.Labels)
	assert.Equal(t, map[string]string{annotations.RevisionAnnotation: "2"}, ex.Annotations)
	if assert.Len(t, ex.OwnerReferences, 1) {
		owner := ex.OwnerReferences[0]
		assert.Equal(t, "Rollout", owner.Kind)
		assert.Equal(t, ro.Name, owner.Name)
		assert.Equal(t, ro.UID, owner.UID)
		assert.True(t, *owner.Controller)
	}

	assert.Equal(t, v1alpha1.DurationString("5m"), ex.Spec.Duration)
	assert.Equal(t, ptr.To[int32](30), ex.Spec.ProgressDeadlineSeconds)
	assert.Equal(t, ptr.To[int32](7), ex.Spec.ScaleDownDelaySeconds)
	assert.Equal(t, step.DryRun, ex.Spec.DryRun)
	assert.Equal(t, step.AnalysisRunMetadata, ex.Spec.AnalysisRunMetadata)
	assert.False(t, ex.Spec.Terminate)

	// One template per template of the step, each with the pod template and
	// the selector of the ReplicaSet it refers to. A template gets a Service
	// when the step gives it a weight or asks for one, and the Service has
	// the name the step gives it, if it gives one.
	require.Len(t, ex.Spec.Templates, 5)
	services := map[string]*v1alpha1.TemplateService{}
	for _, tmpl := range ex.Spec.Templates {
		services[tmpl.Name] = tmpl.Service
		from := newRS
		if tmpl.Name == "baseline" {
			from = stableRS
		}
		assert.Equal(t, from.Spec.Template, tmpl.Template, tmpl.Name)
		assert.Equal(t, from.Spec.Selector, tmpl.Selector, tmpl.Name)
		assert.Equal(t, from.Spec.MinReadySeconds, tmpl.MinReadySeconds, tmpl.Name)
	}
	assert.Equal(t, ptr.To[int32](3), ex.Spec.Templates[0].Replicas)
	assert.Nil(t, ex.Spec.Templates[1].Replicas)
	assert.Equal(t, map[string]*v1alpha1.TemplateService{
		"baseline":           nil,
		"canary":             {},
		"named":              {Name: "its-service"},
		"weighted-and-named": {Name: "another-service"},
		"unnamed":            {},
	}, services)

	// One analysis per analysis of the step, with the arguments resolved.
	assert.Equal(t, []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "check",
			TemplateName: "a-template",
			Args: []v1alpha1.Argument{
				{Name: "plain", Value: ptr.To("as-it-is")},
				{Name: "stable-hash", Value: ptr.To(stableHash)},
				{Name: "latest-hash", Value: ptr.To(newHash)},
			},
		},
		{Name: "cluster-check", TemplateName: "a-cluster-template", ClusterScope: ptr.To(true), RequiredForCompletion: true, Args: []v1alpha1.Argument{}},
	}, ex.Spec.Analyses)
}

// TestExperimentOfAStepVariants: what the Experiment takes from the Rollout
// besides its step.
func TestExperimentOfAStepVariants(t *testing.T) {
	step := v1alpha1.RolloutExperimentStep{
		Templates: []v1alpha1.RolloutExperimentTemplate{{Name: "baseline", SpecRef: v1alpha1.StableSpecRef}},
	}

	t.Run("the instance ID of the Rollout", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, step)
		ro.Labels = map[string]string{v1alpha1.LabelKeyControllerInstanceID: "instance-id-test"}
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			v1alpha1.LabelKeyControllerInstanceID: "instance-id-test",
			v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey],
		}, ex.Labels)
	})
	t.Run("a Rollout without labels and without a revision", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, step)
		ro.Labels = nil
		ro.Annotations = nil
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		require.NoError(t, err)
		hash := newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		assert.Equal(t, "foo-"+hash+"--0", ex.Name)
		assert.Equal(t, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash}, ex.Labels)
		assert.Equal(t, map[string]string{annotations.RevisionAnnotation: ""}, ex.Annotations)
	})
	t.Run("a Rollout whose status has no step index is at step 0", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, step)
		ro.Status.CurrentStepIndex = nil
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		require.NoError(t, err)
		assert.Equal(t, "foo-"+newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]+"-2-0", ex.Name)
	})
	t.Run("a step with no templates and no analyses", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, v1alpha1.RolloutExperimentStep{})
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		require.NoError(t, err)
		assert.Empty(t, ex.Spec.Templates)
		assert.Empty(t, ex.Spec.Analyses)
	})
	t.Run("a template that refers to neither ReplicaSet", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{{Name: "baseline", SpecRef: "test"}},
		})
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		assert.Nil(t, ex)
		assert.EqualError(t, err, "Invalid template step SpecRef: must be canary or stable")
	})
	t.Run("a selector and metadata of the step's own", func(t *testing.T) {
		ro, stableRS, newRS := experimentStepRollout(0, v1alpha1.RolloutExperimentStep{
			Templates: []v1alpha1.RolloutExperimentTemplate{{
				Name:     "baseline",
				SpecRef:  v1alpha1.StableSpecRef,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"its": "own"}},
				Metadata: v1alpha1.PodTemplateMetadata{
					Labels:      map[string]string{"123": "456"},
					Annotations: map[string]string{"abc": "def"},
				},
			}},
		})
		stableTemplate := stableRS.Spec.Template.DeepCopy()
		ex, err := GetExperimentFromTemplate(ro, stableRS, newRS)
		require.NoError(t, err)
		tmpl := ex.Spec.Templates[0]
		// The step's labels are on the pods and in the selector, which
		// started from the step's own.
		assert.Equal(t, map[string]string{"its": "own", "123": "456"}, tmpl.Selector.MatchLabels)
		wantLabels := map[string]string{"123": "456"}
		for k, v := range stableTemplate.Labels {
			wantLabels[k] = v
		}
		assert.Equal(t, wantLabels, tmpl.Template.Labels)
		assert.Equal(t, map[string]string{"abc": "def"}, tmpl.Template.Annotations)
		// The ReplicaSet that was referred to is as it was.
		assert.Equal(t, stableTemplate, &stableRS.Spec.Template)
	})
}
