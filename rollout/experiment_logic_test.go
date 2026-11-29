package rollout

// Tests of what the Experiment of an experiment step looks like, by calling
// the function that builds it with plain values. None of them needs a
// clientset, a controller or a cluster. That the Experiment is created, and
// what becomes of it, is tested in test/e2e.

import (
	"testing"
	"time"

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

// experimentInPhase is an Experiment of the given name and phase.
func experimentInPhase(name string, phase v1alpha1.AnalysisPhase, message string) *v1alpha1.Experiment {
	return &v1alpha1.Experiment{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status:     v1alpha1.ExperimentStatus{Phase: phase, Message: message},
	}
}

// experimentLogicContext is a context for a canary at revision 2 that is at
// an experiment step, step 0; step 1 is a pause.
func experimentLogicContext() *rolloutContext {
	ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{Experiment: &v1alpha1.RolloutExperimentStep{}})
	c, _ := canaryLogicContext(ro, newRS, stableRS)
	return c
}

// TestExperimentsAction: what a reconcile does about the Experiments of a
// canary before it looks at any one of them.
func TestExperimentsAction(t *testing.T) {
	running := experimentInPhase("current", v1alpha1.AnalysisPhaseRunning, "")
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   experimentsAction
	}{
		{name: "at an experiment step, with no Experiment yet", want: createExperiment},
		{
			name:   "at an experiment step, with no Experiment and no stable ReplicaSet",
			change: func(c *rolloutContext) { c.stableRS = nil },
			want:   leaveExperiments,
		},
		{name: "at an experiment step, with its Experiment", change: func(c *rolloutContext) { c.currentEx = running }, want: followExperiments},
		{
			name:   "at an experiment step, with an Experiment that has failed",
			change: func(c *rolloutContext) { c.currentEx = experimentInPhase("current", v1alpha1.AnalysisPhaseFailed, "") },
			want:   followExperiments,
		},
		{
			name:   "not at an experiment step",
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](1) },
			want:   followExperiments,
		},
		{
			name: "not at an experiment step, without a stable ReplicaSet",
			change: func(c *rolloutContext) {
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](1)
				c.stableRS = nil
			},
			want: followExperiments,
		},
		{name: "all steps are done", change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](2) }, want: followExperiments},
		{name: "no steps", change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Steps = nil }, want: followExperiments},
		{name: "aborted", change: func(c *rolloutContext) { c.rollout.Status.Abort = true }, want: cancelAllExperiments},
		{
			name: "aborted, with its Experiment",
			change: func(c *rolloutContext) {
				c.rollout.Status.Abort = true
				c.currentEx = running
			},
			want: cancelAllExperiments,
		},
		{name: "aborted in this pass", change: func(c *rolloutContext) { c.pauseContext.AddAbort("why") }, want: cancelAllExperiments},
		{name: "a full promotion", change: func(c *rolloutContext) { c.rollout.Status.PromoteFull = true }, want: cancelAllExperiments},
		{
			name: "paused for an inconclusive analysis run",
			change: func(c *rolloutContext) {
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			},
			want: leaveExperiments,
		},
		{
			// The pass in which the Experiment is found inconclusive: the
			// status still names it.
			name: "the Experiment of the step has ended without a verdict",
			change: func(c *rolloutContext) {
				c.currentEx = experimentInPhase("current", v1alpha1.AnalysisPhaseInconclusive, "")
			},
			want: followExperiments,
		},
		{
			// The passes after it. The status names no Experiment any more
			// (TestExperimentOutcome), and the pause for an inconclusive
			// Experiment is not asked about here as the one for an
			// inconclusive analysis run is: the Rollout that waits for a
			// person gets another Experiment. This is what the code does and
			// a defect; on a cluster it goes on without end
			// (test/migration-reports/fix-plans/rollout-inconclusive-experiment-starts-experiments-without-end.md).
			name: "paused for an inconclusive Experiment",
			change: func(c *rolloutContext) {
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveExperiment, time.Now())
			},
			want: createExperiment,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := experimentLogicContext()
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.experimentsAction())
			assert.Empty(t, c.pauseContext.addPauseReasons)
		})
	}
}

// TestExperimentOutcome: what the Experiment of the step the canary is at
// means for the canary: whether the status goes on naming it, and the pause
// or the abort that is noted.
func TestExperimentOutcome(t *testing.T) {
	tests := []struct {
		name string
		// phase and message of the Experiment
		phase   v1alpha1.AnalysisPhase
		message string
		change  func(c *rolloutContext)
		// named is whether the status names the Experiment afterwards
		named bool
		pause bool
		abort string
	}{
		{name: "no phase yet", phase: "", named: true},
		{name: "pending", phase: v1alpha1.AnalysisPhasePending, named: true},
		{name: "running", phase: v1alpha1.AnalysisPhaseRunning, named: true},
		{name: "successful", phase: v1alpha1.AnalysisPhaseSuccessful},
		{name: "inconclusive", phase: v1alpha1.AnalysisPhaseInconclusive, pause: true},
		{name: "failed", phase: v1alpha1.AnalysisPhaseFailed, abort: "Experiment analysis phase is error/failed"},
		{name: "error", phase: v1alpha1.AnalysisPhaseError, abort: "Experiment analysis phase is error/failed"},
		{
			name: "failed, with a message", phase: v1alpha1.AnalysisPhaseFailed, message: "Template 'baseline' exceeded its progressDeadlineSeconds (600)",
			abort: "Experiment analysis phase is error/failed: Template 'baseline' exceeded its progressDeadlineSeconds (600)",
		},
		{
			name: "running, when the canary is not at an experiment step", phase: v1alpha1.AnalysisPhaseRunning,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](1) },
		},
		{
			name: "failed, when the canary is not at an experiment step", phase: v1alpha1.AnalysisPhaseFailed,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](1) },
		},
		{
			name: "inconclusive, when all steps are done", phase: v1alpha1.AnalysisPhaseInconclusive,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](2) },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := experimentLogicContext()
			if test.change != nil {
				test.change(c)
			}
			ex := experimentInPhase("the-experiment", test.phase, test.message)
			c.noteExperimentOutcome(ex)
			if test.named {
				assert.Equal(t, "the-experiment", c.newStatus.Canary.CurrentExperiment)
				assert.Same(t, ex, c.currentEx)
			} else {
				assert.Empty(t, c.newStatus.Canary.CurrentExperiment)
				assert.Nil(t, c.currentEx)
			}
			if test.pause {
				assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonInconclusiveExperiment}, c.pauseContext.addPauseReasons)
			} else {
				assert.Empty(t, c.pauseContext.addPauseReasons)
			}
			assert.Equal(t, test.abort != "", c.pauseContext.addAbort)
			assert.Equal(t, test.abort, c.pauseContext.abortMessage)
		})
	}

	// An Experiment that the status did not name, and that is the one of the
	// step all the same, is not among the others any more: the others are
	// told to terminate.
	t.Run("an Experiment that was counted among the others", func(t *testing.T) {
		c := experimentLogicContext()
		ex := experimentInPhase("the-experiment", v1alpha1.AnalysisPhaseRunning, "")
		other := experimentInPhase("another", v1alpha1.AnalysisPhaseRunning, "")
		c.otherExs = []*v1alpha1.Experiment{other, ex}
		c.noteExperimentOutcome(ex)
		assert.Equal(t, []*v1alpha1.Experiment{other}, c.otherExs)
		assert.Equal(t, []*v1alpha1.Experiment{other}, c.supersededExperiments(ex))
	})
}

// TestSupersededExperiments: the Experiments of a Rollout that are told to
// terminate because the canary is not at their step.
func TestSupersededExperiments(t *testing.T) {
	current := experimentInPhase("current", v1alpha1.AnalysisPhaseRunning, "")
	other := experimentInPhase("other", v1alpha1.AnalysisPhasePending, "")
	names := func(exs []*v1alpha1.Experiment) []string {
		var out []string
		for _, ex := range exs {
			out = append(out, ex.Name)
		}
		return out
	}
	tests := []struct {
		name    string
		current *v1alpha1.Experiment
		change  func(c *rolloutContext)
		want    []string
	}{
		{name: "at an experiment step, with its Experiment", current: current, want: []string{"other"}},
		{name: "at an experiment step, with no Experiment", want: []string{"other"}},
		{
			// What a promotion during an experiment step leaves: the step
			// index has moved on, the status still names the Experiment.
			name: "at a step that is no experiment, with the Experiment of an earlier step", current: current,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](1) },
			want:   []string{"other", "current"},
		},
		{
			name:   "at a step that is no experiment, with no Experiment named",
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](1) },
			want:   []string{"other"},
		},
		{
			name: "all steps are done", current: current,
			change: func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](2) },
			want:   []string{"other", "current"},
		},
		{
			name: "no steps", current: current,
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Steps = nil },
			want:   []string{"other", "current"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := experimentLogicContext()
			c.otherExs = []*v1alpha1.Experiment{other}
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, names(c.supersededExperiments(test.current)))
		})
	}
}
