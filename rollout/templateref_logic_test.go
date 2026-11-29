package rollout

// Tests of how a Rollout with a workloadRef gets its pod template, by
// calling the two functions that check the reference and apply the workload
// with plain values. None of them needs a clientset, an informer or a
// cluster. That the workload is found, and that a change to it reaches the
// Rollout, is tested in test/e2e.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

func rolloutWithWorkloadRef(apiVersion, kind string) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{}
	ro.Name, ro.Namespace = "foo", metav1.NamespaceDefault
	ro.Spec.WorkloadRef = &v1alpha1.ObjectRef{APIVersion: apiVersion, Kind: kind, Name: "workload"}
	return ro
}

// TestWorkloadRefKind: the check of a workloadRef before the workload is
// read.
func TestWorkloadRefKind(t *testing.T) {
	t.Run("no workloadRef", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		ro.Spec.WorkloadRef = nil
		ro.Spec.Template.Labels = map[string]string{"app": "x"}
		ro.Annotations = map[string]string{annotations.WorkloadGenerationAnnotation: "7", "other": "stays"}
		_, _, ok, err := workloadRefKind(ro)
		require.NoError(t, err)
		assert.False(t, ok)
		// A Rollout that had a workloadRef once has the annotation of its
		// workload's generation taken off.
		assert.Equal(t, map[string]string{"other": "stays"}, ro.Annotations)
		assert.Equal(t, map[string]string{"app": "x"}, ro.Spec.Template.Labels)
	})

	kinds := []struct {
		apiVersion, kind string
		selector         bool
		templatePath     []string
	}{
		{"apps/v1", "Deployment", true, []string{"spec", "template"}},
		{"apps/v1", "ReplicaSet", true, []string{"spec", "template"}},
		{"v1", "PodTemplate", false, []string{"template"}},
		// The version is not looked at.
		{"apps/v1beta2", "Deployment", true, []string{"spec", "template"}},
	}
	for _, k := range kinds {
		t.Run(k.apiVersion+" "+k.kind, func(t *testing.T) {
			ro := rolloutWithWorkloadRef(k.apiVersion, k.kind)
			gvk, info, ok, err := workloadRefKind(ro)
			require.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, schema.FromAPIVersionAndKind(k.apiVersion, k.kind), gvk)
			assert.Equal(t, k.templatePath, info.TemplatePath)
			assert.Equal(t, k.selector, info.SelectorPath != nil)
		})
	}

	unsupported := []struct{ apiVersion, kind, message string }{
		{"apps/v1", "StatefulSet", "workload of type apps/StatefulSet is not supported"},
		{"apps/v1", "DaemonSet", "workload of type apps/DaemonSet is not supported"},
		{"batch/v1", "Job", "workload of type batch/Job is not supported"},
		{"v1", "Pod", "workload of type /Pod is not supported"},
		// A Deployment of another group is not a Deployment.
		{"extensions/v1beta1", "Deployment", "workload of type extensions/Deployment is not supported"},
		{"apps/v1", "PodTemplate", "workload of type apps/PodTemplate is not supported"},
	}
	for _, k := range unsupported {
		t.Run("unsupported: "+k.apiVersion+" "+k.kind, func(t *testing.T) {
			_, _, ok, err := workloadRefKind(rolloutWithWorkloadRef(k.apiVersion, k.kind))
			assert.False(t, ok)
			assert.EqualError(t, err, k.message)
		})
	}

	t.Run("a template of the Rollout's own next to a workloadRef", func(t *testing.T) {
		for _, set := range []func(ro *v1alpha1.Rollout){
			func(ro *v1alpha1.Rollout) { ro.Spec.Template.Labels = map[string]string{"app": "x"} },
			func(ro *v1alpha1.Rollout) { ro.Spec.Template.Annotations = map[string]string{"note": "x"} },
		} {
			ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
			set(ro)
			_, _, ok, err := workloadRefKind(ro)
			assert.False(t, ok)
			assert.EqualError(t, err, "template must be empty for workload reference rollout")
		}
	})
	t.Run("a template that was resolved from the workload before", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		ro.Spec.SetResolvedTemplate(corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "x"}}})
		_, _, ok, err := workloadRefKind(ro)
		require.NoError(t, err)
		assert.True(t, ok)
	})
}

// TestResolveFromWorkload: what a Rollout takes from the workload it refers
// to.
func TestResolveFromWorkload(t *testing.T) {
	podTemplate := map[string]any{
		"metadata": map[string]any{"labels": map[string]any{"app": "from-the-workload"}, "annotations": map[string]any{"note": "kept"}},
		"spec":     map[string]any{"containers": []any{map[string]any{"name": "main", "image": "nginx:1.19"}}},
	}
	selector := map[string]any{"matchLabels": map[string]any{"app": "from-the-workload"}}
	workload := func(kind string, generation int64, body map[string]any) *unstructured.Unstructured {
		un := &unstructured.Unstructured{Object: body}
		un.SetKind(kind)
		un.SetName("workload")
		un.SetNamespace(metav1.NamespaceDefault)
		un.SetGeneration(generation)
		return un
	}
	wantTemplate := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "from-the-workload"}, Annotations: map[string]string{"note": "kept"}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: "nginx:1.19"}}},
	}
	wantSelector := &metav1.LabelSelector{MatchLabels: map[string]string{"app": "from-the-workload"}}
	resolve := func(t *testing.T, ro *v1alpha1.Rollout, un *unstructured.Unstructured) {
		t.Helper()
		_, info, ok, err := workloadRefKind(ro)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, resolveFromWorkload(ro, un, info))
	}

	for _, kind := range []string{"Deployment", "ReplicaSet"} {
		t.Run(kind, func(t *testing.T) {
			ro := rolloutWithWorkloadRef("apps/v1", kind)
			resolve(t, ro, workload(kind, 4, map[string]any{"spec": map[string]any{"replicas": int64(3), "selector": selector, "template": podTemplate}}))
			assert.Equal(t, wantTemplate, ro.Spec.Template)
			assert.True(t, ro.Spec.TemplateResolvedFromRef)
			assert.Equal(t, wantSelector, ro.Spec.Selector)
			assert.True(t, ro.Spec.SelectorResolvedFromRef)
			assert.Equal(t, "4", ro.Annotations[annotations.WorkloadGenerationAnnotation])
			// The replicas of the workload are not the Rollout's.
			assert.Nil(t, ro.Spec.Replicas)
		})
	}
	t.Run("PodTemplate", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("v1", "PodTemplate")
		resolve(t, ro, workload("PodTemplate", 0, map[string]any{"template": podTemplate}))
		assert.Equal(t, wantTemplate, ro.Spec.Template)
		assert.True(t, ro.Spec.TemplateResolvedFromRef)
		// A PodTemplate has no selector.
		assert.Nil(t, ro.Spec.Selector)
		assert.False(t, ro.Spec.SelectorResolvedFromRef)
		assert.Equal(t, "0", ro.Annotations[annotations.WorkloadGenerationAnnotation])
	})
	t.Run("a Rollout with a selector of its own keeps it", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		own := &metav1.LabelSelector{MatchLabels: map[string]string{"app": "its-own"}}
		ro.Spec.Selector = own
		resolve(t, ro, workload("Deployment", 1, map[string]any{"spec": map[string]any{"selector": selector, "template": podTemplate}}))
		assert.Same(t, own, ro.Spec.Selector)
		assert.False(t, ro.Spec.SelectorResolvedFromRef)
		assert.Equal(t, wantTemplate, ro.Spec.Template)
	})
	t.Run("the workload changed: template and generation follow", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		resolve(t, ro, workload("Deployment", 1, map[string]any{"spec": map[string]any{"selector": selector, "template": podTemplate}}))
		changed := map[string]any{
			"metadata": map[string]any{"labels": map[string]any{"app": "from-the-workload"}},
			"spec":     map[string]any{"containers": []any{map[string]any{"name": "main", "image": "nginx:1.20"}}},
		}
		resolve(t, ro, workload("Deployment", 12, map[string]any{"spec": map[string]any{"selector": selector, "template": changed}}))
		assert.Equal(t, "nginx:1.20", ro.Spec.Template.Spec.Containers[0].Image)
		assert.Nil(t, ro.Spec.Template.Annotations)
		// The generation is written in base ten.
		assert.Equal(t, "12", ro.Annotations[annotations.WorkloadGenerationAnnotation])
	})
	t.Run("a workload without a template", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		resolve(t, ro, workload("Deployment", 5, map[string]any{"spec": map[string]any{"replicas": int64(1)}}))
		assert.Equal(t, corev1.PodTemplateSpec{}, ro.Spec.Template)
		assert.False(t, ro.Spec.TemplateResolvedFromRef)
		assert.Nil(t, ro.Spec.Selector)
		assert.Equal(t, "5", ro.Annotations[annotations.WorkloadGenerationAnnotation])
	})
	t.Run("a template that is not a pod template", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		_, info, _, _ := workloadRefKind(ro)
		bad := map[string]any{"spec": map[string]any{"containers": "not-a-list"}}
		err := resolveFromWorkload(ro, workload("Deployment", 1, map[string]any{"spec": map[string]any{"template": bad}}), info)
		assert.Error(t, err)
		assert.False(t, ro.Spec.TemplateResolvedFromRef)
		assert.Empty(t, ro.Annotations)
	})
	t.Run("a selector that is not a selector", func(t *testing.T) {
		ro := rolloutWithWorkloadRef("apps/v1", "Deployment")
		_, info, _, _ := workloadRefKind(ro)
		bad := map[string]any{"matchLabels": "not-a-map"}
		err := resolveFromWorkload(ro, workload("Deployment", 1, map[string]any{"spec": map[string]any{"selector": bad, "template": podTemplate}}), info)
		assert.Error(t, err)
		assert.Nil(t, ro.Spec.Selector)
		assert.Empty(t, ro.Annotations)
	})
}

// TestWorkloadChangeOfSomethingThatIsNoObject: a change that is reported for
// something without metadata is passed over, before anything else is looked
// at: the resolver here has no cache and no client.
func TestWorkloadChangeOfSomethingThatIsNoObject(t *testing.T) {
	resolver := &informerBasedTemplateResolver{}
	assert.NotPanics(t, func() {
		resolver.updateRolloutsReferenceAnnotation(nil, schema.GroupVersionKind{})
		resolver.updateRolloutsReferenceAnnotation("not an object", schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"})
	})
}
