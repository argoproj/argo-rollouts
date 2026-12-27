package experiments

import (
	"context"
	"errors"
	"fmt"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubetesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
)

func generateClusterAnalysisTemplates(names ...string) []v1alpha1.ClusterAnalysisTemplate {
	var templates []v1alpha1.ClusterAnalysisTemplate
	for _, name := range names {
		t := v1alpha1.ClusterAnalysisTemplate{
			ObjectMeta: metav1.ObjectMeta{
				Name: name,
			},
			Spec: v1alpha1.AnalysisTemplateSpec{
				Metrics: []v1alpha1.Metric{
					{
						Name: "job",
					},
				},
			},
		}
		templates = append(templates, t)
	}
	return templates
}

func generateAnalysisTemplates(names ...string) []v1alpha1.AnalysisTemplate {
	var templates []v1alpha1.AnalysisTemplate
	for _, name := range names {
		t := v1alpha1.AnalysisTemplate{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: v1alpha1.AnalysisTemplateSpec{
				Metrics: []v1alpha1.Metric{
					{
						Name: "job",
					},
				},
			},
		}
		templates = append(templates, t)
	}
	return templates
}

func analysisTemplateToRun(name string, ex *v1alpha1.Experiment, spec *v1alpha1.AnalysisTemplateSpec) *v1alpha1.AnalysisRun {
	ar := v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:            fmt.Sprintf("%s-%s", ex.Name, name),
			Namespace:       ex.Namespace,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(ex, controllerKind)},
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: spec.Metrics,
			Args:    spec.Args,
		},
	}
	return &ar
}

// TestDontStartAnalysisRunIfNotAvailable verifies we don't create runs unless we are available
func TestDontStartAnalysisRunIfNotAvailable(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	rs := templateToRS(e, templates[0], 0)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
}

// TestCreateAnalysisRunWhenAvailable ensures we create the AnalysisRun when we become available
func TestCreateAnalysisRunWhenAvailable(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)
}

// TestAnalysisRunMissingFromCacheFallsBackToAPI verifies that when an AnalysisRun already exists in the API
// but not in the informer cache, the controller falls back to the direct API get instead of erroring the analysis
func TestAnalysisRunMissingFromCacheFallsBackToAPI(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()

	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)
	ar.Status.Phase = v1alpha1.AnalysisPhaseSuccessful

	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        "success-rate",
			AnalysisRun: ar.Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
		},
	}

	exCtx := newTestContext(e)

	_, err := exCtx.argoProjClientset.ArgoprojV1alpha1().AnalysisRuns(e.Namespace).Create(context.TODO(), ar, metav1.CreateOptions{})
	assert.NoError(t, err)

	exCtx.reconcileAnalysisRun(e.Spec.Analyses[0], nil, nil, nil)

	status := experimentutil.GetAnalysisRunStatus(*exCtx.newStatus, "success-rate")
	assert.NotNil(t, status)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, status.Phase)
	assert.Empty(t, status.Message)
}

// TestCreateAnalysisRunWithInstanceID ensures we add an instance ID to the AnalysisRun
func TestCreateAnalysisRunWithInstanceID(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Labels = map[string]string{v1alpha1.LabelKeyControllerInstanceID: "my-instance-id"}
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	createIndex := f.expectCreateAnalysisRunAction(ar)
	f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	createdAr := f.getCreatedAnalysisRun(createIndex)
	assert.Equal(t, "my-instance-id", createdAr.Labels[v1alpha1.LabelKeyControllerInstanceID])
}

// TestAnalysisTemplateNotExists verifies we error the run the template does not exist (before availability)
func TestAnalysisTemplateNotExists(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: "does-not-exist",
		},
	}
	rs := templateToRS(e, templates[0], 1)

	f := newFixture(t, e, rs)
	defer f.Close()

	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, patchedEx.Status.AnalysisRuns[0].Phase)
	message := patchedEx.Status.AnalysisRuns[0].Message
	assert.Contains(t, message, "not found")
	assert.Contains(t, message, "analysistemplate")
}

// TestClusterAnalysisTemplateNotExists verifies we error the run the cluster template does not exist (before availability)
func TestClusterAnalysisTemplateNotExists(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			ClusterScope: ptr.To(true),
		},
	}
	rs := templateToRS(e, templates[0], 1)

	f := newFixture(t, e, rs)
	defer f.Close()

	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, patchedEx.Status.AnalysisRuns[0].Phase)
	message := patchedEx.Status.AnalysisRuns[0].Message
	assert.Contains(t, message, "not found")
	assert.Contains(t, message, "clusteranalysistemplate")
}

// TestCreateAnalysisRunWhenAvailable ensures we create the AnalysisRun when we become available
func TestCreateAnalysisRunWithArg(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
			Args: []v1alpha1.Argument{{
				Name:  "test",
				Value: ptr.To[string]("sss"),
			}},
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)
}

// TestCreateAnalysisRunWithClusterTemplate ensures we create the AnalysisRun when we become available
func TestCreateAnalysisRunWithClusterTemplate(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateClusterAnalysisTemplates("cluster-success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "cluster-success-rate",
			TemplateName: aTemplates[0].Name,
			ClusterScope: ptr.To(true),
			Args: []v1alpha1.Argument{{
				Name:  "test",
				Value: ptr.To[string]("sss"),
			}},
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("cluster-success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)
}

// TestAnalysisRunFailToResolveArg verifies we error the run if the controller can't resolve an arg to an analysis
func TestAnalysisRunFailToResolveArg(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
			Args: []v1alpha1.Argument{{

				Name:  "test",
				Value: ptr.To[string]("{{not a real substitution}}"),
			}},
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, patchedEx.Status.AnalysisRuns[0].Phase)
	assert.Contains(t, patchedEx.Status.AnalysisRuns[0].Message, "failed to resolve {{not a real substitution}}")
}

func TestAnalysisRunCreateError(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	f.client.PrependReactor("create", "*", func(action kubetesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, errors.New("intentional error")
	})

	f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, patchedEx.Status.AnalysisRuns[0].Phase)
	assert.Contains(t, patchedEx.Status.AnalysisRuns[0].Message, "intentional error")
}

// TestAnalysisRunCreateCollisionSemanticallyEqual verifies can claim an existing analysis run if it
// is semantically equal.
func TestAnalysisRunCreateCollisionSemanticallyEqual(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0], ar)
	defer f.Close()

	f.expectCreateAnalysisRunAction(ar) // fails do to AlreadyExists
	f.expectGetAnalysisRunAction(ar)    // verifies it is semantically equal
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)
}

func TestAnalysisRunSuccessful(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: "success-rate",
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseSuccessful,
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
			AnalysisRun: ar.Name,
		},
	}

	f := newFixture(t, e, rs, ar)
	defer f.Close()

	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, patchedEx.Status.AnalysisRuns[0].Phase)
}

func TestAssessAnalysisRunStatusesAfterTemplateSuccess(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:                  "success-rate",
			TemplateName:          "success-rate",
			RequiredForCompletion: true,
		},
		{
			Name:                  "latency",
			TemplateName:          "latency",
			RequiredForCompletion: true,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Spec.Duration = "60s"
	e.Status.AvailableAt = secondsAgo(61)
	rs := templateToRS(e, templates[0], 0)
	rs.Spec.Replicas = new(int32)
	ar1 := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar2 := analysisTemplateToRun("latency", e, &v1alpha1.AnalysisTemplateSpec{})

	e.Status.TemplateStatuses = []v1alpha1.TemplateStatus{
		{
			Name:   e.Spec.Templates[0].Name,
			Status: v1alpha1.TemplateStatusSuccessful,
		},
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			AnalysisRun: ar1.Name,
		},
		{
			Name:        e.Spec.Analyses[1].Name,
			AnalysisRun: ar2.Name,
		},
	}

	testCases := []struct {
		name     string
		first    v1alpha1.AnalysisPhase
		second   v1alpha1.AnalysisPhase
		expected v1alpha1.AnalysisPhase
	}{
		{
			name:     "all successful",
			first:    v1alpha1.AnalysisPhaseSuccessful,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: v1alpha1.AnalysisPhaseSuccessful,
		},
		{
			name:     "failed,successful",
			first:    v1alpha1.AnalysisPhaseFailed,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: v1alpha1.AnalysisPhaseFailed,
		},
		{
			name:     "successful,failed",
			first:    v1alpha1.AnalysisPhaseSuccessful,
			second:   v1alpha1.AnalysisPhaseFailed,
			expected: v1alpha1.AnalysisPhaseFailed,
		},
		{
			name:     "running,successful",
			first:    v1alpha1.AnalysisPhaseRunning,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: v1alpha1.AnalysisPhaseRunning,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			log.Info(test.name)
			ar1.Status.Phase = test.first
			e.Status.AnalysisRuns[0].Phase = test.first
			ar2.Status.Phase = test.second
			e.Status.AnalysisRuns[1].Phase = test.second
			f := newFixture(t, e, rs, ar1, ar2)
			f.expectPatchReplicaSetAction(rs) // Add scaleDownDelay annotation to RS
			f.expectGetReplicaSetAction(rs)   // Happens during scale down logic
			if test.expected != v1alpha1.AnalysisPhaseRunning {
				patchIdx := f.expectPatchExperimentAction(e)
				f.run(getKey(e, t))
				patchedEx := f.getPatchedExperimentAsObj(patchIdx)
				assert.Equal(t, test.expected, patchedEx.Status.Phase)
			} else {
				f.run(getKey(e, t))
			}
			f.Close()
		})
	}
}

// TestFailExperimentWhenAnalysisFails verifies that an failed analysis can cause the experiment to
// prematurely fail
func TestFailExperimentWhenAnalysisFails(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.ScaleDownDelaySeconds = ptr.To[int32](0)
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: "success-rate",
		},
		{
			Name:         "latency",
			TemplateName: "latency",
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Spec.Duration = "5m"
	e.Spec.ScaleDownDelaySeconds = ptr.To[int32](0)
	e.Status.AvailableAt = secondsAgo(60)
	rs := templateToRS(e, templates[0], 1)
	ar1 := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar2 := analysisTemplateToRun("latency", e, &v1alpha1.AnalysisTemplateSpec{})

	e.Status.TemplateStatuses = []v1alpha1.TemplateStatus{
		generateTemplatesStatus("bar", 1, 1, v1alpha1.TemplateStatusRunning, now()),
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			AnalysisRun: ar1.Name,
		},
		{
			Name:        e.Spec.Analyses[1].Name,
			AnalysisRun: ar2.Name,
		},
	}

	testCases := []struct {
		name     string
		first    v1alpha1.AnalysisPhase
		second   v1alpha1.AnalysisPhase
		expected v1alpha1.AnalysisPhase
	}{
		{
			name:     "all successful",
			first:    v1alpha1.AnalysisPhaseSuccessful,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: "", // empty string means patch did not update the experiment status
		},
		{
			name:     "failed,successful",
			first:    v1alpha1.AnalysisPhaseFailed,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: v1alpha1.AnalysisPhaseFailed,
		},
		{
			name:     "successful,failed",
			first:    v1alpha1.AnalysisPhaseSuccessful,
			second:   v1alpha1.AnalysisPhaseFailed,
			expected: v1alpha1.AnalysisPhaseFailed,
		},
		{
			name:     "running,successful",
			first:    v1alpha1.AnalysisPhaseRunning,
			second:   v1alpha1.AnalysisPhaseSuccessful,
			expected: "", // empty string means patch did not update the experiment status
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			log.Info(test.name)
			ar1.Status.Phase = test.first
			e.Status.AnalysisRuns[0].Phase = test.first
			ar2.Status.Phase = test.second
			e.Status.AnalysisRuns[1].Phase = test.second
			f := newFixture(t, e, rs, ar1, ar2)

			if test.expected == v1alpha1.AnalysisPhaseFailed {
				// No scale down delay actions since scaleDownDelay seconds is 0
				f.expectUpdateReplicaSetAction(rs)
			}
			patchIdx := f.expectPatchExperimentAction(e)
			f.run(getKey(e, t))
			patchedEx := f.getPatchedExperimentAsObj(patchIdx)
			assert.Equal(t, test.expected, patchedEx.Status.Phase)

			f.Close()
		})
	}
}

// TestTerminateExperimentOnSuccessfulAnalysisRun verifies the controller completes a experiment with an analysis
// with the RequiredForCompletion flag when the Analysis completes successfully
func TestCompleteExperimentOnSuccessfulRequiredAnalysisRun(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:                  "success-rate",
			TemplateName:          "success-rate",
			RequiredForCompletion: true,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = secondsAgo(60)
	rs := templateToRS(e, templates[0], 0)
	rs.Spec.Replicas = new(int32)
	ar := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseSuccessful,
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
			AnalysisRun: ar.Name,
		},
	}

	f := newFixture(t, e, rs, ar)
	defer f.Close()
	f.expectGetReplicaSetAction(rs)
	f.expectUpdateReplicaSetAction(rs)
	patchIndex := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIndex)
	assert.Equal(t, patchedEx.Status.Message, requiredAnalysisCompletedMessage)
	assert.Equal(t, patchedEx.Status.Phase, v1alpha1.AnalysisPhaseSuccessful)
}

func TestExperimentDurationWithRequiredAnalysis(t *testing.T) {
	for _, tt := range []struct {
		name         string
		elapsed      int
		runPhase     v1alpha1.AnalysisPhase
		wantPhase    v1alpha1.AnalysisPhase
		wantReplicas int32
		wantRequeue  bool
	}{
		{"analysis finishes first", 10, v1alpha1.AnalysisPhaseSuccessful, v1alpha1.AnalysisPhaseRunning, 1, true},
		{"duration elapses first", 90, v1alpha1.AnalysisPhaseRunning, v1alpha1.AnalysisPhaseRunning, 1, false},
		{"both complete", 90, v1alpha1.AnalysisPhaseSuccessful, v1alpha1.AnalysisPhaseSuccessful, 0, false},
		{"analysis fails early", 10, v1alpha1.AnalysisPhaseFailed, v1alpha1.AnalysisPhaseFailed, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ex := newExperiment("foo", generateTemplates("canary"), "1m")
			ex.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{{
				Name: "latency", TemplateName: "latency", RequiredForCompletion: true,
			}}
			ex.Status.Phase = v1alpha1.AnalysisPhaseRunning
			ex.Status.AvailableAt = secondsAgo(tt.elapsed)
			ex.Status.TemplateStatuses = []v1alpha1.TemplateStatus{
				generateTemplatesStatus("canary", 1, 1, v1alpha1.TemplateStatusRunning, now()),
			}
			run := analysisTemplateToRun("latency", ex, &v1alpha1.AnalysisTemplateSpec{})
			run.Status.Phase = tt.runPhase
			ex.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{{
				Name: "latency", AnalysisRun: run.Name, Phase: v1alpha1.AnalysisPhaseRunning,
			}}
			template := ex.Spec.Templates[0]
			rs := templateToRS(ex, template, 1)
			ec := newTestContext(ex, rs, run)
			ec.templateRSs[template.Name] = rs

			ex.Status = *ec.reconcile()
			assert.Equal(t, tt.wantPhase, ex.Status.Phase)
			assert.Equal(t, tt.wantReplicas, experimentutil.CalculateTemplateReplicasCount(ex, template))
			assert.Equal(t, tt.wantRequeue, calculateEnqueueDuration(ex, &ex.Status) != nil)
		})
	}
}

func TestExperimentDurationWithOptionalAnalysis(t *testing.T) {
	ex := newExperiment("foo", generateTemplates("canary"), "1m")
	ex.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{Name: "latency", RequiredForCompletion: true},
		{Name: "throughput"},
	}
	ex.Status.Phase = v1alpha1.AnalysisPhaseRunning
	ex.Status.AvailableAt = secondsAgo(90)
	ex.Status.TemplateStatuses = []v1alpha1.TemplateStatus{
		generateTemplatesStatus("canary", 1, 1, v1alpha1.TemplateStatusRunning, now()),
	}
	ex.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{Name: "latency", Phase: v1alpha1.AnalysisPhaseSuccessful},
		{Name: "throughput", Phase: v1alpha1.AnalysisPhaseRunning},
	}

	ec := newTestContext(ex)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, ec.calculateStatus().Phase)

	ex.Status.AnalysisRuns[1].Phase = v1alpha1.AnalysisPhaseFailed
	ec = newTestContext(ex)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, ec.calculateStatus().Phase)
}

func TestDoNotCompleteExperimentWithRemainingRequiredAnalysisRun(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:                  "success-rate",
			TemplateName:          "success-rate",
			RequiredForCompletion: true,
		},
		{
			Name:                  "success-rate-2",
			TemplateName:          "success-rate",
			RequiredForCompletion: true,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = secondsAgo(60)
	rs := templateToRS(e, templates[0], 0)
	rs.Spec.Replicas = new(int32)
	ar := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseSuccessful,
	}
	ar2 := analysisTemplateToRun("success-rate-2", e, &v1alpha1.AnalysisTemplateSpec{})
	ar2.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseRunning,
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			Phase:       v1alpha1.AnalysisPhaseSuccessful,
			AnalysisRun: ar.Name,
		},
		{
			Name:        e.Spec.Analyses[1].Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
			AnalysisRun: ar2.Name,
		},
	}

	f := newFixture(t, e, rs, ar, ar2)
	defer f.Close()
	f.expectGetReplicaSetAction(rs)
	f.expectUpdateReplicaSetAction(rs)
	patchIndex := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIndex)
	assert.NotEqual(t, patchedEx.Status.Phase, v1alpha1.AnalysisPhaseSuccessful)
}

func TestCompleteExperimentWithNoRequiredAnalysis(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "1m")
	e.Spec.ScaleDownDelaySeconds = ptr.To[int32](0)
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: "success-rate",
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = secondsAgo(61)
	rs := templateToRS(e, templates[0], 0)
	rs.Spec.Replicas = new(int32)
	ar := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseRunning,
	}
	e.Status.TemplateStatuses = []v1alpha1.TemplateStatus{{
		Name:   "bar",
		Status: v1alpha1.TemplateStatusSuccessful,
	}}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
			AnalysisRun: ar.Name,
		},
	}

	f := newFixture(t, e, rs, ar)
	defer f.Close()
	patchIndex := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))
	patchedEx := f.getPatchedExperimentAsObj(patchIndex)
	//assert.True(t, patchedEx.Spec.Terminate)
	assert.Equal(t, patchedEx.Status.Phase, v1alpha1.AnalysisPhaseSuccessful)
}

// TestTerminateAnalysisRuns verifies we terminate analysis runs when experiment is terminating
func TestTerminateAnalysisRuns(t *testing.T) {
	templates := generateTemplates("bar")
	e := newExperiment("foo", templates, "")
	e.Spec.ScaleDownDelaySeconds = ptr.To[int32](0)
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: "success-rate",
		},
	}
	e.Spec.Terminate = true
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = secondsAgo(60)
	rs := templateToRS(e, templates[0], 0)
	rs.Spec.Replicas = new(int32)
	ar := analysisTemplateToRun("success-rate", e, &v1alpha1.AnalysisTemplateSpec{})
	ar.Status = v1alpha1.AnalysisRunStatus{
		Phase: v1alpha1.AnalysisPhaseRunning,
	}
	e.Status.AnalysisRuns = []v1alpha1.ExperimentAnalysisRunStatus{
		{
			Name:        e.Spec.Analyses[0].Name,
			Phase:       v1alpha1.AnalysisPhaseRunning,
			AnalysisRun: ar.Name,
		},
	}

	f := newFixture(t, e, rs, ar)
	defer f.Close()

	arPatchIdx := f.expectPatchAnalysisRunAction(ar)
	f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedAr := f.getPatchedAnalysisRunAsObj(arPatchIdx)
	assert.True(t, patchedAr.Spec.Terminate)
}

// TestCreateAnalysisRunWithMetadataAndDryRun ensures we create the AnalysisRun with the appropriate labels, annotations, and dry-run options when provided in the experiment
func TestCreateAnalysisRunWithMetadataAndDryRun(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	e.Spec.AnalysisRunMetadata = v1alpha1.AnalysisRunMetadata{
		Labels: map[string]string{
			"foo":  "bar",
			"foo2": "bar2",
		},
		Annotations: map[string]string{
			"bar":  "foo",
			"bar2": "foo2",
		},
	}
	e.Spec.DryRun = []v1alpha1.DryRun{
		{
			MetricName: "someMetric",
		},
		{
			MetricName: "someOtherMetric",
		},
	}
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	analysisRunIdx := f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)

	analysisRun := f.getCreatedAnalysisRun(analysisRunIdx)
	assert.Len(t, analysisRun.ObjectMeta.Labels, 2)
	assert.Equal(t, analysisRun.ObjectMeta.Labels["foo"], "bar")
	assert.Equal(t, analysisRun.ObjectMeta.Labels["foo2"], "bar2")
	assert.Len(t, analysisRun.ObjectMeta.Annotations, 2)
	assert.Equal(t, analysisRun.ObjectMeta.Annotations["bar"], "foo")
	assert.Equal(t, analysisRun.ObjectMeta.Annotations["bar2"], "foo2")

	assert.Len(t, analysisRun.Spec.DryRun, 2)
	assert.Equal(t, analysisRun.Spec.DryRun[0].MetricName, "someMetric")
	assert.Equal(t, analysisRun.Spec.DryRun[1].MetricName, "someOtherMetric")
}

// TestCreateAnalysisRunWithMetadataAndDryRunWithClusterScope tests the same thing as TestCreateAnalysisRunWithMetadataAndDryRun, with a cluster scope analysis template
func TestCreateAnalysisRunWithMetadataAndDryRunWithClusterScope(t *testing.T) {
	templates := generateTemplates("bar")
	aTemplates := generateClusterAnalysisTemplates("success-rate")
	e := newExperiment("foo", templates, "")
	e.Spec.Analyses = []v1alpha1.ExperimentAnalysisTemplateRef{
		{
			Name:         "success-rate",
			TemplateName: aTemplates[0].Name,
			ClusterScope: ptr.To(true),
		},
	}
	e.Status.Phase = v1alpha1.AnalysisPhaseRunning
	e.Status.AvailableAt = now()
	e.Spec.AnalysisRunMetadata = v1alpha1.AnalysisRunMetadata{
		Labels: map[string]string{
			"foo":  "bar",
			"foo2": "bar2",
		},
		Annotations: map[string]string{
			"bar":  "foo",
			"bar2": "foo2",
		},
	}
	e.Spec.DryRun = []v1alpha1.DryRun{
		{
			MetricName: "someMetric",
		},
		{
			MetricName: "someOtherMetric",
		},
	}
	rs := templateToRS(e, templates[0], 1)
	ar := analysisTemplateToRun("success-rate", e, &aTemplates[0].Spec)

	f := newFixture(t, e, rs, &aTemplates[0])
	defer f.Close()

	analysisRunIdx := f.expectCreateAnalysisRunAction(ar)
	patchIdx := f.expectPatchExperimentAction(e)
	f.run(getKey(e, t))

	patchedEx := f.getPatchedExperimentAsObj(patchIdx)
	assert.Equal(t, v1alpha1.AnalysisPhasePending, patchedEx.Status.AnalysisRuns[0].Phase)

	analysisRun := f.getCreatedAnalysisRun(analysisRunIdx)
	assert.Len(t, analysisRun.ObjectMeta.Labels, 2)
	assert.Equal(t, analysisRun.ObjectMeta.Labels["foo"], "bar")
	assert.Equal(t, analysisRun.ObjectMeta.Labels["foo2"], "bar2")
	assert.Len(t, analysisRun.ObjectMeta.Annotations, 2)
	assert.Equal(t, analysisRun.ObjectMeta.Annotations["bar"], "foo")
	assert.Equal(t, analysisRun.ObjectMeta.Annotations["bar2"], "foo2")

	assert.Len(t, analysisRun.Spec.DryRun, 2)
	assert.Equal(t, analysisRun.Spec.DryRun[0].MetricName, "someMetric")
	assert.Equal(t, analysisRun.Spec.DryRun[1].MetricName, "someOtherMetric")
}
