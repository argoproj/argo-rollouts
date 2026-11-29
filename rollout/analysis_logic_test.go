package rollout

// Tests of the decisions the rollout controller makes about AnalysisRuns,
// called directly with plain values. None of them needs a clientset, a
// controller or a cluster: a lister here reads from a store in memory. What
// the controller does with these decisions on a cluster is tested in
// test/e2e.

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/validation"
	listers "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/hash"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// analysisLogicContext returns a context for the Rollout that can look
// templates up and note a pause or an abort, and nothing else: it has no
// client. The templates are AnalysisTemplates and ClusterAnalysisTemplates.
func analysisLogicContext(t *testing.T, ro *v1alpha1.Rollout, templates ...any) *rolloutContext {
	t.Helper()
	namespaced := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	cluster := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, template := range templates {
		switch template := template.(type) {
		case *v1alpha1.AnalysisTemplate:
			require.NoError(t, namespaced.Add(template))
		case *v1alpha1.ClusterAnalysisTemplate:
			require.NoError(t, cluster.Add(template))
		default:
			t.Fatalf("not a template: %T", template)
		}
	}
	logCtx := logutil.WithRollout(ro)
	return &rolloutContext{
		reconcilerBase: reconcilerBase{
			analysisTemplateLister:        listers.NewAnalysisTemplateLister(namespaced),
			clusterAnalysisTemplateLister: listers.NewClusterAnalysisTemplateLister(cluster),
		},
		rollout:      ro,
		log:          logCtx,
		pauseContext: &pauseContext{rollout: ro, log: logCtx},
	}
}

// analysisLogicRollout is a canary Rollout at revision 2.
func analysisLogicRollout() *v1alpha1.Rollout {
	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}}
	return bumpVersion(newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt(0), intstr.FromInt(1)))
}

func runMetricNames(run *v1alpha1.AnalysisRun) []string {
	var names []string
	for _, m := range run.Spec.Metrics {
		names = append(names, m.Name)
	}
	return names
}

func templateRefs(names ...string) []v1alpha1.AnalysisTemplateRef {
	var refs []v1alpha1.AnalysisTemplateRef
	for _, name := range names {
		refs = append(refs, v1alpha1.AnalysisTemplateRef{TemplateName: name})
	}
	return refs
}

// TestAnalysisRunOfARollout: what the AnalysisRun looks like that a Rollout
// makes from an analysis of its spec.
func TestAnalysisRunOfARollout(t *testing.T) {
	t.Run("name, labels, annotations, owner and content", func(t *testing.T) {
		ro := analysisLogicRollout()
		podHash := hash.ComputePodTemplateHash(&ro.Spec.Template, ro.Status.CollisionCount)
		at := analysisTemplate("bar")
		at.Spec.Args = []v1alpha1.Argument{{Name: "from-the-template", Value: ptr.To("default")}, {Name: "given"}}
		c := analysisLogicContext(t, ro, at)
		analysis := &v1alpha1.RolloutAnalysis{
			Templates:            templateRefs("bar"),
			DryRun:               []v1alpha1.DryRun{{MetricName: "of-the-rollout"}},
			MeasurementRetention: []v1alpha1.MeasurementRetention{{MetricName: "of-the-rollout", Limit: 3}},
			AnalysisRunMetadata: &v1alpha1.AnalysisRunMetadata{
				Labels:      map[string]string{"team": "checkout"},
				Annotations: map[string]string{"note": "from-the-rollout"},
			},
		}
		args := []v1alpha1.Argument{{Name: "given", Value: ptr.To("value")}}

		run, err := c.newAnalysisRunFromRollout(analysis, args, podHash, "", map[string]string{"kind": "of-run"})
		require.NoError(t, err)

		assert.Equal(t, "foo-"+podHash+"-2", run.Name)
		assert.Empty(t, run.GenerateName)
		assert.Equal(t, ro.Namespace, run.Namespace)
		// The labels it was given, those of analysisRunMetadata, and the
		// labels of the Rollout's selector. Not the Rollout's own labels.
		assert.Equal(t, map[string]string{"kind": "of-run", "team": "checkout", "foo": "bar"}, run.Labels)
		assert.Equal(t, map[string]string{annotations.RevisionAnnotation: "2", "note": "from-the-rollout"}, run.Annotations)
		if assert.Len(t, run.OwnerReferences, 1) {
			owner := run.OwnerReferences[0]
			assert.Equal(t, "Rollout", owner.Kind)
			assert.Equal(t, ro.UID, owner.UID)
			assert.True(t, *owner.Controller)
		}
		assert.Equal(t, []string{"example"}, runMetricNames(run))
		assert.Equal(t, []v1alpha1.Argument{{Name: "from-the-template", Value: ptr.To("default")}, {Name: "given", Value: ptr.To("value")}}, run.Spec.Args)
		// The rules of the Rollout's analysis come first, then those of the
		// template.
		assert.Equal(t, []v1alpha1.DryRun{{MetricName: "of-the-rollout"}, {MetricName: "example"}}, run.Spec.DryRun)
		assert.Equal(t, []v1alpha1.MeasurementRetention{{MetricName: "of-the-rollout", Limit: 3}, {MetricName: "example"}}, run.Spec.MeasurementRetention)
		assert.False(t, run.Spec.Terminate)
	})

	t.Run("the name says which analysis of the Rollout the run is", func(t *testing.T) {
		ro := analysisLogicRollout()
		c := analysisLogicContext(t, ro, analysisTemplate("bar"))
		analysis := &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
		for infix, want := range map[string]string{"": "foo-abc-2", "1": "foo-abc-2-1", "pre": "foo-abc-2-pre", "post": "foo-abc-2-post"} {
			run, err := c.newAnalysisRunFromRollout(analysis, nil, "abc", infix, map[string]string{})
			require.NoError(t, err)
			assert.Equal(t, want, run.Name)
		}
		// A Rollout without a revision.
		ro.Annotations = nil
		run, err := c.newAnalysisRunFromRollout(analysis, nil, "abc", "", map[string]string{})
		require.NoError(t, err)
		assert.Equal(t, "foo-abc-", run.Name)
		assert.Equal(t, map[string]string{annotations.RevisionAnnotation: ""}, run.Annotations)
	})

	// The templates of the tests that follow. A template named cluster… is a
	// ClusterAnalysisTemplate.
	nested := []any{
		analysisTemplateWithNamespacedAnalysisRefs("bar", "bar2"),
		analysisTemplateWithClusterAnalysisRefs("bar2", "clusterbar2", "clusterbar4"),
		analysisTemplateWithOnlyNamespacedAnalysisRefs("only-refs", "bar2"),
		clusterAnalysisTemplateWithAnalysisRefs("clusterbar", "clusterbar2", "clusterbar3"),
		clusterAnalysisTemplate("clusterbar2", "clusterexample-clusterbar2"),
		clusterAnalysisTemplate("clusterbar3", "clusterexample-clusterbar3"),
		clusterAnalysisTemplate("clusterbar4", "clusterexample-clusterbar4"),
		analysisTemplate("plain"),
		analysisTemplate("plain-again"),
		analysisTemplateWithNamespacedAnalysisRefs("refers-to-nothing", "missing"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-refers-to-nothing", "missing"),
		// Two levels down: a cluster template that refers to one that
		// refers to one that is missing, and the same with all of them
		// there.
		clusterAnalysisTemplateWithAnalysisRefs("cluster-two-above-nothing", "cluster-refers-to-nothing"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-above-good", "cluster-good"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-two-above-good", "cluster-above-good"),
	}
	clusterRef := func(name string) v1alpha1.AnalysisTemplateRef {
		return v1alpha1.AnalysisTemplateRef{TemplateName: name, ClusterScope: ptr.To(true)}
	}
	metricsTests := []struct {
		name    string
		refs    []v1alpha1.AnalysisTemplateRef
		metrics []string
		err     string
	}{
		{name: "a template", refs: templateRefs("plain"), metrics: []string{"example"}},
		{name: "a cluster template", refs: []v1alpha1.AnalysisTemplateRef{clusterRef("clusterbar2")}, metrics: []string{"clusterexample-clusterbar2"}},
		{
			name:    "a cluster template and a template",
			refs:    []v1alpha1.AnalysisTemplateRef{clusterRef("clusterbar2"), {TemplateName: "plain"}},
			metrics: []string{"example", "clusterexample-clusterbar2"},
		},
		{
			// clusterbar2 is reached three times and is in the run once.
			name: "templates that refer to templates, in both scopes",
			refs: []v1alpha1.AnalysisTemplateRef{clusterRef("clusterbar"), {TemplateName: "bar"}},
			metrics: []string{
				"example-bar", "example-bar2",
				"clusterexample-clusterbar", "clusterexample-clusterbar2", "clusterexample-clusterbar3", "clusterexample-clusterbar4",
			},
		},
		{
			name: "a template that has references and no metrics",
			refs: []v1alpha1.AnalysisTemplateRef{clusterRef("clusterbar"), {TemplateName: "only-refs"}},
			metrics: []string{
				"example-bar2",
				"clusterexample-clusterbar", "clusterexample-clusterbar2", "clusterexample-clusterbar3", "clusterexample-clusterbar4",
			},
		},
		{name: "no templates", refs: nil, metrics: nil},
		{name: "a template that does not exist", refs: templateRefs("missing"), err: `analysistemplate.argoproj.io "missing" not found`},
		{name: "a cluster template that does not exist", refs: []v1alpha1.AnalysisTemplateRef{clusterRef("missing")}, err: `clusteranalysistemplate.argoproj.io "missing" not found`},
		{name: "a template that refers to one that does not exist", refs: templateRefs("refers-to-nothing"), err: `analysistemplate.argoproj.io "missing" not found`},
		{name: "a cluster template that refers to one that does not exist", refs: []v1alpha1.AnalysisTemplateRef{clusterRef("cluster-refers-to-nothing")}, err: `clusteranalysistemplate.argoproj.io "missing" not found`},
		{name: "two templates with a metric of the same name", refs: templateRefs("plain", "plain-again"), err: "two metrics have the same name 'example'"},
	}
	for _, test := range metricsTests {
		t.Run(test.name, func(t *testing.T) {
			c := analysisLogicContext(t, analysisLogicRollout(), nested...)
			run, err := c.newAnalysisRunFromRollout(&v1alpha1.RolloutAnalysis{Templates: test.refs}, nil, "abc", "", map[string]string{})
			if test.err != "" {
				assert.Nil(t, run)
				assert.EqualError(t, err, test.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.metrics, runMetricNames(run))
		})
	}
}

// TestNeedsNewAnalysisRun: when the controller starts a run of an analysis
// whose current run, if it has one, is given. The callers do not ask while
// the Rollout is paused for an inconclusive run; the row for that state
// says what the function answers, not what the controller does.
func TestNeedsNewAnalysisRun(t *testing.T) {
	run := func(phase v1alpha1.AnalysisPhase) *v1alpha1.AnalysisRun {
		return &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: phase}}
	}
	now := timeutil.MetaNow()
	tests := []struct {
		name            string
		run             *v1alpha1.AnalysisRun
		controllerPause bool
		pausedFor       []v1alpha1.PauseReason
		abortedAt       *metav1.Time
		want            bool
	}{
		{name: "there is no run", want: true},
		{name: "there is no run, and the Rollout is paused", controllerPause: true, pausedFor: []v1alpha1.PauseReason{v1alpha1.PauseReasonCanaryPauseStep}, want: true},
		{name: "the run is running", run: run(v1alpha1.AnalysisPhaseRunning)},
		{name: "the run is successful", run: run(v1alpha1.AnalysisPhaseSuccessful)},
		{name: "the run has failed, and the abort is not recorded yet", run: run(v1alpha1.AnalysisPhaseFailed)},
		{name: "the run is inconclusive, and the pause for it is not recorded yet", run: run(v1alpha1.AnalysisPhaseInconclusive)},
		{
			// controllerPause stays set when someone resumes a Rollout that
			// the controller has paused; the pause conditions are gone.
			name: "the run is inconclusive, and the Rollout was resumed", run: run(v1alpha1.AnalysisPhaseInconclusive),
			controllerPause: true, want: true,
		},
		{
			name: "the run is inconclusive, and the Rollout is paused for it", run: run(v1alpha1.AnalysisPhaseInconclusive),
			controllerPause: true, pausedFor: []v1alpha1.PauseReason{v1alpha1.PauseReasonInconclusiveAnalysis}, want: true,
		},
		{
			name: "the run is inconclusive, and the Rollout is paused before a blue-green promotion", run: run(v1alpha1.AnalysisPhaseInconclusive),
			controllerPause: true, pausedFor: []v1alpha1.PauseReason{v1alpha1.PauseReasonBlueGreenPause, v1alpha1.PauseReasonInconclusiveAnalysis},
		},
		{
			name: "the run is inconclusive, and the Rollout is paused at a pause step", run: run(v1alpha1.AnalysisPhaseInconclusive),
			controllerPause: true, pausedFor: []v1alpha1.PauseReason{v1alpha1.PauseReasonCanaryPauseStep},
		},
		{name: "the run is running, and the Rollout was resumed", run: run(v1alpha1.AnalysisPhaseRunning), controllerPause: true},
		{name: "the run is successful, and the Rollout was resumed", run: run(v1alpha1.AnalysisPhaseSuccessful), controllerPause: true},
		{
			// A retry takes status.abort away and leaves status.abortedAt.
			name: "the run has failed, and the Rollout was aborted", run: run(v1alpha1.AnalysisPhaseFailed),
			abortedAt: &now, want: true,
		},
		{name: "the run is running, and the Rollout was aborted", run: run(v1alpha1.AnalysisPhaseRunning), abortedAt: &now, want: true},
		{
			name: "the run is running, and the Rollout was aborted and is paused before a blue-green promotion", run: run(v1alpha1.AnalysisPhaseRunning),
			controllerPause: true, pausedFor: []v1alpha1.PauseReason{v1alpha1.PauseReasonBlueGreenPause}, abortedAt: &now, want: true,
		},
		{
			name: "the run has failed, and the Rollout was aborted and then resumed", run: run(v1alpha1.AnalysisPhaseFailed),
			controllerPause: true, abortedAt: &now,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro := analysisLogicRollout()
			ro.Status.ControllerPause = test.controllerPause
			ro.Status.AbortedAt = test.abortedAt
			for _, reason := range test.pausedFor {
				ro.Status.PauseConditions = append(ro.Status.PauseConditions, v1alpha1.PauseCondition{Reason: reason, StartTime: now})
			}
			assert.Equal(t, test.want, needsNewAnalysisRun(test.run, ro))
		})
	}
}

// TestPauseOrAbortForBlueGreenAnalysis: what the outcome of a pre-promotion
// or a post-promotion run does to a blue-green Rollout: an inconclusive run
// pauses it, a run that failed or ended in an error aborts it, with a
// message that says which analysis it was and has the message of the run.
func TestPauseOrAbortForBlueGreenAnalysis(t *testing.T) {
	run := func(phase v1alpha1.AnalysisPhase, message string) *v1alpha1.AnalysisRun {
		return &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: phase, Message: message}}
	}
	tests := []struct {
		name          string
		run           *v1alpha1.AnalysisRun
		postPromotion bool
		pause         bool
		abort         string
	}{
		{name: "no run"},
		{name: "no phase yet", run: run("", "")},
		{name: "pending", run: run(v1alpha1.AnalysisPhasePending, "")},
		{name: "running", run: run(v1alpha1.AnalysisPhaseRunning, "")},
		{name: "successful", run: run(v1alpha1.AnalysisPhaseSuccessful, "")},
		{name: "inconclusive before promotion", run: run(v1alpha1.AnalysisPhaseInconclusive, "not sure"), pause: true},
		{name: "inconclusive after promotion", run: run(v1alpha1.AnalysisPhaseInconclusive, ""), postPromotion: true, pause: true},
		{name: "failed before promotion", run: run(v1alpha1.AnalysisPhaseFailed, ""), abort: "Blue/green pre-promotion analysis phase error/failed"},
		{name: "error before promotion", run: run(v1alpha1.AnalysisPhaseError, ""), abort: "Blue/green pre-promotion analysis phase error/failed"},
		{name: "failed after promotion", run: run(v1alpha1.AnalysisPhaseFailed, ""), postPromotion: true, abort: "Blue/green post-promotion analysis phase error/failed"},
		{name: "error after promotion", run: run(v1alpha1.AnalysisPhaseError, ""), postPromotion: true, abort: "Blue/green post-promotion analysis phase error/failed"},
		{
			name: "failed before promotion, with a message", run: run(v1alpha1.AnalysisPhaseFailed, "metric \"latency\" assessed Failed"),
			abort: "Blue/green pre-promotion analysis phase error/failed: metric \"latency\" assessed Failed",
		},
		{
			name: "error after promotion, with a message", run: run(v1alpha1.AnalysisPhaseError, "no such host"), postPromotion: true,
			abort: "Blue/green post-promotion analysis phase error/failed: no such host",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := analysisLogicContext(t, newBlueGreenRollout("foo", 1, nil, "active", "preview"))
			c.setPauseOrAbortForBlueGreen(test.run, test.postPromotion)
			if test.pause {
				assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonInconclusiveAnalysis}, c.pauseContext.addPauseReasons)
			} else {
				assert.Empty(t, c.pauseContext.addPauseReasons)
			}
			assert.Equal(t, test.abort != "", c.pauseContext.addAbort)
			assert.Equal(t, test.abort, c.pauseContext.abortMessage)
			assert.Empty(t, c.pauseContext.removePauseReasons)
			assert.False(t, c.pauseContext.removeAbort)
			assert.False(t, c.pauseContext.clearPauseConditions)
		})
	}
}

// stepRun returns an AnalysisRun in the given phase with the label the
// controller gives the run of that step.
func stepRun(stepIndex int32, phase v1alpha1.AnalysisPhase, message string) *v1alpha1.AnalysisRun {
	return &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: "run", Labels: map[string]string{v1alpha1.RolloutCanaryStepIndexLabel: strconv.Itoa(int(stepIndex))}},
		Status:     v1alpha1.AnalysisRunStatus{Phase: phase, Message: message},
	}
}

func runIn(phase v1alpha1.AnalysisPhase, message string) *v1alpha1.AnalysisRun {
	return &v1alpha1.AnalysisRun{ObjectMeta: metav1.ObjectMeta{Name: "run"}, Status: v1alpha1.AnalysisRunStatus{Phase: phase, Message: message}}
}

// analysisActionTest is one row of the tables that follow: a change to the
// state the table starts from, and what the controller decides then.
type analysisActionTest struct {
	name   string
	change func(c *rolloutContext)
	want   analysisRunAction
	// pause is whether the pause for an inconclusive run is noted, abort
	// the message of the abort that is noted.
	pause bool
	abort string
}

func (test analysisActionTest) check(t *testing.T, c *rolloutContext, decide func() analysisRunAction) {
	t.Helper()
	if test.change != nil {
		test.change(c)
	}
	assert.Equal(t, test.want, decide())
	if test.pause {
		assert.Equal(t, []v1alpha1.PauseReason{v1alpha1.PauseReasonInconclusiveAnalysis}, c.pauseContext.addPauseReasons)
	} else {
		assert.Empty(t, c.pauseContext.addPauseReasons)
	}
	assert.Equal(t, test.abort != "", c.pauseContext.addAbort)
	assert.Equal(t, test.abort, c.pauseContext.abortMessage)
	assert.Empty(t, c.pauseContext.removePauseReasons)
}

// resumed is the state of a Rollout that the controller had paused and that
// someone has resumed: controllerPause is still set, the conditions are
// gone.
func resumed(c *rolloutContext) {
	c.rollout.Status.ControllerPause = true
	c.rollout.Status.PauseConditions = nil
}

// TestAnalysisIsSkipped: the states of a Rollout in which it does no
// analysis at all, and tells the runs it has to terminate.
func TestAnalysisIsSkipped(t *testing.T) {
	tests := []struct {
		name   string
		change func(c *rolloutContext)
		want   bool
	}{
		{name: "in the middle of an update"},
		{name: "fully promoted", want: true, change: func(c *rolloutContext) { c.rollout.Status.StableRS = c.rollout.Status.CurrentPodHash }},
		{
			// Fully promoted is also what a rollback to the stable
			// ReplicaSet looks like; without the new ReplicaSet at hand only
			// the status says it.
			name: "fully promoted, by the status alone", want: true,
			change: func(c *rolloutContext) {
				c.rollout.Status.StableRS = c.rollout.Status.CurrentPodHash
				c.newRS = nil
			},
		},
		{name: "a new Rollout, with no stable ReplicaSet yet", want: true, change: func(c *rolloutContext) { c.rollout.Status.StableRS = "" }},
		{name: "aborted", want: true, change: func(c *rolloutContext) { c.rollout.Status.Abort = true }},
		{name: "aborted in this pass", want: true, change: func(c *rolloutContext) { c.pauseContext.AddAbort("why") }},
		{name: "a full promotion", want: true, change: func(c *rolloutContext) { c.rollout.Status.PromoteFull = true }},
		{
			name: "a rollback to an older ReplicaSet within the rollback window", want: true,
			change: func(c *rolloutContext) {
				c.rollout.Spec.RollbackWindow = &v1alpha1.RollbackWindowSpec{Revisions: 1}
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
			},
		},
		{
			name: "a rollback to an older ReplicaSet without a rollback window",
			change: func(c *rolloutContext) {
				c.newRS.CreationTimestamp.Time = c.stableRS.CreationTimestamp.Add(-time.Hour)
			},
		},
		{
			name: "paused for an inconclusive run",
			change: func(c *rolloutContext) {
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			c.allRSs = []*appsv1.ReplicaSet{stableRS, newRS}
			if test.change != nil {
				test.change(c)
			}
			assert.Equal(t, test.want, c.skipsAnalysis())
		})
	}
}

// TestStepAnalysisRunAction: what the controller does about the run of the
// analysis step a canary is at. The canary here is at step 0, an analysis
// step, and step 1 is a pause.
func TestStepAnalysisRunAction(t *testing.T) {
	withRun := func(run *v1alpha1.AnalysisRun, more ...func(c *rolloutContext)) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentArs.CanaryStep = run
			for _, change := range more {
				change(c)
			}
		}
	}
	tests := []analysisActionTest{
		{name: "no run yet", want: startAnalysisRun},
		{name: "the run has no phase yet", change: withRun(stepRun(0, "", "")), want: keepAnalysisRun},
		{name: "the run is running", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseRunning, "")), want: keepAnalysisRun},
		{name: "the run is successful", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseSuccessful, "")), want: keepAnalysisRun},
		{name: "the run is inconclusive", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseInconclusive, "")), want: keepAnalysisRun, pause: true},
		{
			name: "the run has failed", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseFailed, "")), want: keepAnalysisRun,
			abort: "Step-based analysis phase error/failed",
		},
		{
			name: "the run ended in an error, with a message", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseError, "no such host")), want: keepAnalysisRun,
			abort: "Step-based analysis phase error/failed: no such host",
		},
		{
			name: "the run is inconclusive, and the Rollout is paused for it",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseInconclusive, ""), func(c *rolloutContext) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			}),
			want: keepAnalysisRun,
		},
		{name: "the run is inconclusive, and the Rollout was resumed", change: withRun(stepRun(0, v1alpha1.AnalysisPhaseInconclusive, ""), resumed), want: startAnalysisRun},
		{
			name:   "the run has failed, and the Rollout is aborted",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseFailed, ""), func(c *rolloutContext) { c.rollout.Status.Abort = true }),
			want:   keepAnalysisRun,
		},
		{
			// A retry takes status.abort away and leaves status.abortedAt.
			name: "the run has failed, and the Rollout is retried",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseFailed, ""), func(c *rolloutContext) {
				now := timeutil.MetaNow()
				c.rollout.Status.AbortedAt = &now
			}),
			want: startAnalysisRun,
		},
		{
			// What a promotion during an analysis step leaves: the step
			// index has moved on, the status still names the run.
			name: "the run is that of an earlier step, and this step is an analysis too",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.Steps[1] = c.rollout.Spec.Strategy.Canary.Steps[0]
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](1)
			}),
			want: cancelAndForgetAnalysisRun,
		},
		{
			name: "the step is not an analysis, and a run is still named",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) {
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](1)
				c.rollout.Status.PauseConditions = nil
			}),
			want: cancelAndForgetAnalysisRun,
		},
		{
			name: "the step is not an analysis, and there is no run",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.Steps[0] = v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)}
			},
			want: cancelAndForgetAnalysisRun,
		},
		{
			name:   "the analysis of the step has no templates",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Steps[0].Analysis.Templates = nil },
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name: "the analysis of the step has no templates, and a run is named",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.Steps[0].Analysis.Templates = nil
			}),
			want: cancelAndForgetAnalysisRun,
		},
		{
			name:   "all steps are done",
			change: withRun(stepRun(1, v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Status.CurrentStepIndex = ptr.To[int32](2) }),
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "no steps",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Steps = nil },
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name: "paused for any reason, with no run",
			change: func(c *rolloutContext) {
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, time.Now())
			},
			want: keepAnalysisRun,
		},
		{
			name: "paused for any reason, with a run of an earlier step that has failed",
			change: withRun(stepRun(0, v1alpha1.AnalysisPhaseFailed, ""), func(c *rolloutContext) {
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](1)
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, time.Now())
			}),
			want: keepAnalysisRun,
		},
		{
			name:   "aborted, with no run",
			change: func(c *rolloutContext) { c.rollout.Status.Abort = true },
			want:   keepAnalysisRun,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}})
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			test.check(t, c, c.stepAnalysisRunAction)
		})
	}
}

// TestBackgroundAnalysisRunAction: what the controller does about the run
// of the background analysis of a canary that is in the middle of an
// update.
func TestBackgroundAnalysisRunAction(t *testing.T) {
	withRun := func(run *v1alpha1.AnalysisRun, more ...func(c *rolloutContext)) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentArs.CanaryBackground = run
			for _, change := range more {
				change(c)
			}
		}
	}
	pausedForInconclusive := func(c *rolloutContext) {
		c.rollout.Status.ControllerPause = true
		c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
	}
	tests := []analysisActionTest{
		{name: "no run yet", want: startAnalysisRun},
		{name: "the run has no phase yet", change: withRun(runIn("", "")), want: keepAnalysisRun},
		{name: "the run is running", change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, "")), want: keepAnalysisRun},
		{name: "the run is successful", change: withRun(runIn(v1alpha1.AnalysisPhaseSuccessful, "")), want: keepAnalysisRun},
		{name: "the run is inconclusive", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, "")), want: keepAnalysisRun, pause: true},
		{
			name: "the run has failed", change: withRun(runIn(v1alpha1.AnalysisPhaseFailed, "")), want: keepAnalysisRun,
			abort: "Background analysis phase error/failed",
		},
		{
			name: "the run ended in an error, with a message", change: withRun(runIn(v1alpha1.AnalysisPhaseError, "no such host")), want: keepAnalysisRun,
			abort: "Background analysis phase error/failed: no such host",
		},
		{name: "the run is inconclusive, and the Rollout is paused for it", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), pausedForInconclusive), want: keepAnalysisRun},
		{name: "paused for an inconclusive run of another analysis, with no background run", change: pausedForInconclusive, want: keepAnalysisRun},
		{name: "the run is inconclusive, and the Rollout was resumed", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), resumed), want: startAnalysisRun},
		{
			// Unlike the run of a step, the background run is looked at
			// while the Rollout is paused at a pause step.
			name: "the run has failed while the Rollout is paused at a pause step",
			change: withRun(runIn(v1alpha1.AnalysisPhaseFailed, ""), func(c *rolloutContext) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, time.Now())
			}),
			want: keepAnalysisRun, abort: "Background analysis phase error/failed",
		},
		{
			name:   "the spec has no background analysis, and a run is still named",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Analysis = nil }),
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "the background analysis has no templates, and a run is still named",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Analysis.Templates = nil }),
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "the background analysis has no templates",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Analysis.Templates = nil },
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "fully promoted",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Status.StableRS = c.rollout.Status.CurrentPodHash }),
			want:   forgetAnalysisRun,
		},
		{name: "a new Rollout, with no stable ReplicaSet yet", change: func(c *rolloutContext) { c.rollout.Status.StableRS = "" }, want: forgetAnalysisRun},
		{name: "a status without the current pod hash", change: func(c *rolloutContext) { c.rollout.Status.CurrentPodHash = "" }, want: forgetAnalysisRun},
		{
			name:   "before the step the analysis starts at",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.Analysis.StartingStep = ptr.To[int32](1) },
			want:   forgetAnalysisRun,
		},
		{
			name: "at the step the analysis starts at",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.Analysis.StartingStep = ptr.To[int32](1)
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](1)
			},
			want: startAnalysisRun,
		},
		{
			name: "after all steps, with a starting step",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Strategy.Canary.Analysis.StartingStep = ptr.To[int32](1)
				c.rollout.Status.CurrentStepIndex = ptr.To[int32](2)
			},
			want: startAnalysisRun,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro, newRS, stableRS := canaryAtStep(v1alpha1.CanaryStep{SetWeight: ptr.To[int32](10)})
			ro.Spec.Strategy.Canary.Analysis = &v1alpha1.RolloutAnalysisBackground{
				RolloutAnalysis: v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")},
			}
			c, _ := canaryLogicContext(ro, newRS, stableRS)
			test.check(t, c, c.backgroundAnalysisRunAction)
		})
	}
}

// TestPrePromotionAnalysisRunAction: what the controller does about the run
// of the analysis before a blue-green promotion. The Rollout here has its
// new ReplicaSet ready and its active Service still on the stable one.
func TestPrePromotionAnalysisRunAction(t *testing.T) {
	withRun := func(run *v1alpha1.AnalysisRun, more ...func(c *rolloutContext)) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentArs.BlueGreenPrePromotion = run
			for _, change := range more {
				change(c)
			}
		}
	}
	notAvailable := func(c *rolloutContext) { c.newRS.Status.AvailableReplicas = 0 }
	tests := []analysisActionTest{
		{name: "no run yet", want: startAnalysisRun},
		{name: "the run is running", change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, "")), want: keepAnalysisRun},
		{name: "the run is successful", change: withRun(runIn(v1alpha1.AnalysisPhaseSuccessful, "")), want: keepAnalysisRun},
		// The pause and the abort for the outcome of this run are noted by
		// the caller: see TestPauseOrAbortForBlueGreenAnalysis.
		{name: "the run is inconclusive", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, "")), want: keepAnalysisRun},
		{name: "the run has failed", change: withRun(runIn(v1alpha1.AnalysisPhaseFailed, "")), want: keepAnalysisRun},
		{
			name: "the run is inconclusive, and the Rollout is paused for it",
			change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), func(c *rolloutContext) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = append(pausedSince(v1alpha1.PauseReasonBlueGreenPause, time.Now()),
					pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())...)
			}),
			want: keepAnalysisRun,
		},
		{
			name: "the run is inconclusive, and a Rollout that promotes by itself is paused for it",
			change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), func(c *rolloutContext) {
				c.rollout.Spec.Strategy.BlueGreen.AutoPromotionEnabled = nil
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			}),
			want: keepAnalysisRun,
		},
		{name: "the run is inconclusive, and the Rollout was resumed", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), resumed), want: startAnalysisRun},
		{
			name:   "the spec has no pre-promotion analysis, and a run is still named",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = nil }),
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "the pre-promotion analysis has no templates",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis.Templates = nil },
			want:   cancelAndForgetAnalysisRun,
		},
		{name: "the new ReplicaSet is not available yet", change: notAvailable, want: cancelAndKeepAnalysisRun},
		{name: "the new ReplicaSet is not available any more, and a run is running", change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), notAvailable), want: keepAnalysisRun},
		{
			name: "the active Service is on the new ReplicaSet already",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) {
				c.rollout.Status.BlueGreen.ActiveSelector = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			}),
			want: cancelAndKeepAnalysisRun,
		},
		{
			name: "the new ReplicaSet is the stable one",
			change: func(c *rolloutContext) {
				c.rollout.Status.StableRS = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			},
			want: cancelAndKeepAnalysisRun,
		},
		{
			name:   "a new Rollout, whose active Service selects nothing yet",
			change: func(c *rolloutContext) { c.rollout.Status.BlueGreen.ActiveSelector = "" },
			want:   cancelAndKeepAnalysisRun,
		},
		{
			name: "with previewReplicaCount, and that many pods available",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Replicas = ptr.To[int32](3)
				c.rollout.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
			},
			want: startAnalysisRun,
		},
		{
			name: "with previewReplicaCount, and fewer pods available",
			change: func(c *rolloutContext) {
				c.rollout.Spec.Replicas = ptr.To[int32](3)
				c.rollout.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
				notAvailable(c)
			},
			want: cancelAndKeepAnalysisRun,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _, _ := blueGreenBeforePromotion()
			c.rollout.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
			test.check(t, c, c.prePromotionAnalysisRunAction)
		})
	}
}

// TestPostPromotionAnalysisRunAction: what the controller does about the
// run of the analysis after a blue-green promotion. The Rollout here has
// its active Service on the new ReplicaSet, which is not the stable one
// yet.
func TestPostPromotionAnalysisRunAction(t *testing.T) {
	withRun := func(run *v1alpha1.AnalysisRun, more ...func(c *rolloutContext)) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			c.currentArs.BlueGreenPostPromotion = run
			for _, change := range more {
				change(c)
			}
		}
	}
	notAvailable := func(c *rolloutContext) { c.newRS.Status.AvailableReplicas = 0 }
	tests := []analysisActionTest{
		{name: "no run yet", want: startAnalysisRun},
		{name: "the run is running", change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, "")), want: keepAnalysisRun},
		{name: "the run is successful", change: withRun(runIn(v1alpha1.AnalysisPhaseSuccessful, "")), want: keepAnalysisRun},
		{name: "the run has failed", change: withRun(runIn(v1alpha1.AnalysisPhaseFailed, "")), want: keepAnalysisRun},
		{
			name: "the run is inconclusive, and the Rollout is paused for it",
			change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), func(c *rolloutContext) {
				c.rollout.Status.ControllerPause = true
				c.rollout.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, time.Now())
			}),
			want: keepAnalysisRun,
		},
		{name: "the run is inconclusive, and the Rollout was resumed", change: withRun(runIn(v1alpha1.AnalysisPhaseInconclusive, ""), resumed), want: startAnalysisRun},
		{
			name:   "the spec has no post-promotion analysis, and a run is still named",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.rollout.Spec.Strategy.BlueGreen.PostPromotionAnalysis = nil }),
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "the post-promotion analysis has no templates",
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.BlueGreen.PostPromotionAnalysis.Templates = nil },
			want:   cancelAndForgetAnalysisRun,
		},
		{
			name:   "the active Service is not on the new ReplicaSet",
			change: func(c *rolloutContext) { c.rollout.Status.BlueGreen.ActiveSelector = c.rollout.Status.StableRS },
			want:   cancelAndKeepAnalysisRun,
		},
		{
			name:   "the new ReplicaSet is the stable one",
			change: withRun(runIn(v1alpha1.AnalysisPhaseSuccessful, ""), func(c *rolloutContext) { c.rollout.Status.StableRS = c.rollout.Status.BlueGreen.ActiveSelector }),
			want:   cancelAndKeepAnalysisRun,
		},
		{name: "the new ReplicaSet is not available", change: notAvailable, want: cancelAndKeepAnalysisRun},
		{name: "the new ReplicaSet is not available any more, and a run is running", change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), notAvailable), want: keepAnalysisRun},
		{name: "the targets of the load balancer are not verified yet", change: func(c *rolloutContext) { c.targetsVerified = ptr.To(false) }, want: cancelAndKeepAnalysisRun},
		{
			name:   "the targets of the load balancer are not verified, and a run is running",
			change: withRun(runIn(v1alpha1.AnalysisPhaseRunning, ""), func(c *rolloutContext) { c.targetsVerified = ptr.To(false) }),
			want:   cancelAndKeepAnalysisRun,
		},
		{name: "the targets of the load balancer are verified", change: func(c *rolloutContext) { c.targetsVerified = ptr.To(true) }, want: startAnalysisRun},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _, _ := blueGreenBeforePromotion()
			c.rollout.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}
			c.rollout.Status.BlueGreen.ActiveSelector = c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			test.check(t, c, c.postPromotionAnalysisRunAction)
		})
	}
}

// analysisReferenceError is the validation of the analyses a Rollout refers
// to, as a reconcile runs it before anything else: the templates are looked
// up, and what is found is checked. It returns the first error.
func analysisReferenceError(c *rolloutContext) error {
	refs, err := c.getReferencedRolloutAnalyses()
	if err != nil {
		return err
	}
	errs := validation.ValidateRolloutReferencedResources(c.rollout, validation.ReferencedResources{AnalysisTemplatesWithType: *refs})
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// TestInvalidAnalysisReferences: what makes a Rollout invalid by the
// analysis templates it refers to, and the message, which ends up in the
// InvalidSpec condition of the Rollout: the field that refers to the
// template, and what is wrong with it.
func TestInvalidAnalysisReferences(t *testing.T) {
	twice := analysisTemplate("bad-template")
	twice.Spec.Metrics = append(twice.Spec.Metrics, twice.Spec.Metrics[0])
	templates := []any{
		analysisTemplate("good"),
		analysisTemplate("good-too"),
		twice,
		analysisTemplateWithNamespacedAnalysisRefs("refers-to-nothing", "missing"),
		analysisTemplateWithNamespacedAnalysisRefs("refers-to-good", "good"),
		clusterAnalysisTemplate("cluster-good", "cluster-metric"),
		clusterAnalysisTemplate("cluster-example", "example"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-refers-to-nothing", "missing"),
		// Two levels down: a cluster template that refers to one that
		// refers to one that is missing, and the same with all of them
		// there.
		clusterAnalysisTemplateWithAnalysisRefs("cluster-two-above-nothing", "cluster-refers-to-nothing"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-above-good", "cluster-good"),
		clusterAnalysisTemplateWithAnalysisRefs("cluster-two-above-good", "cluster-above-good"),
	}
	clusterRef := func(name string) v1alpha1.AnalysisTemplateRef {
		return v1alpha1.AnalysisTemplateRef{TemplateName: name, ClusterScope: ptr.To(true)}
	}
	canary := func(change func(strategy *v1alpha1.CanaryStrategy)) *v1alpha1.Rollout {
		ro := analysisLogicRollout()
		change(ro.Spec.Strategy.Canary)
		return ro
	}
	stepAnalysis := func(refs ...v1alpha1.AnalysisTemplateRef) *v1alpha1.Rollout {
		return canary(func(strategy *v1alpha1.CanaryStrategy) {
			strategy.Steps = append(strategy.Steps, v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{Templates: refs}})
		})
	}
	background := func(refs ...v1alpha1.AnalysisTemplateRef) *v1alpha1.Rollout {
		return canary(func(strategy *v1alpha1.CanaryStrategy) {
			strategy.Analysis = &v1alpha1.RolloutAnalysisBackground{RolloutAnalysis: v1alpha1.RolloutAnalysis{Templates: refs}}
		})
	}
	blueGreen := func(pre, post []v1alpha1.AnalysisTemplateRef) *v1alpha1.Rollout {
		ro := newBlueGreenRollout("foo", 1, nil, "active", "preview")
		if pre != nil {
			ro.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: pre}
		}
		if post != nil {
			ro.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: post}
		}
		return ro
	}
	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		want    string
	}{
		{name: "no analysis", rollout: analysisLogicRollout()},
		{name: "templates that are there, in every place of a canary", rollout: canary(func(strategy *v1alpha1.CanaryStrategy) {
			strategy.Steps = append(strategy.Steps, v1alpha1.CanaryStep{Analysis: &v1alpha1.RolloutAnalysis{Templates: templateRefs("good", "refers-to-good")}})
			strategy.Analysis = &v1alpha1.RolloutAnalysisBackground{RolloutAnalysis: v1alpha1.RolloutAnalysis{
				Templates: []v1alpha1.AnalysisTemplateRef{{TemplateName: "good"}, clusterRef("cluster-good")},
			}}
		})},
		{name: "templates that are there, before and after a blue-green promotion", rollout: blueGreen(templateRefs("good"), []v1alpha1.AnalysisTemplateRef{clusterRef("cluster-good")})},

		{
			// The Rollout of these tests has one step before the analysis
			// step, so the analysis is step 1.
			name: "a step's template is missing", rollout: stepAnalysis(templateRefs("missing")...),
			want: `spec.strategy.canary.steps[1].analysis.templates: Invalid value: "missing": AnalysisTemplate 'missing' not found`,
		},
		{
			name: "a step's cluster template is missing", rollout: stepAnalysis(clusterRef("missing")),
			want: `spec.strategy.canary.steps[1].analysis.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`,
		},
		{
			name: "the background analysis's template is missing", rollout: background(templateRefs("good", "missing")...),
			want: `spec.strategy.canary.analysis.templates: Invalid value: "missing": AnalysisTemplate 'missing' not found`,
		},
		{
			name: "the background analysis's cluster template is missing", rollout: background(clusterRef("missing")),
			want: `spec.strategy.canary.analysis.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`,
		},
		{
			name: "the pre-promotion template is missing", rollout: blueGreen(templateRefs("missing"), nil),
			want: `spec.strategy.blueGreen.prePromotionAnalysis.templates: Invalid value: "missing": AnalysisTemplate 'missing' not found`,
		},
		{
			name: "the post-promotion cluster template is missing", rollout: blueGreen(templateRefs("good"), []v1alpha1.AnalysisTemplateRef{clusterRef("missing")}),
			want: `spec.strategy.blueGreen.postPromotionAnalysis.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`,
		},
		{
			// The field is that of the template that has the reference.
			name: "a template refers to one that is missing", rollout: background(templateRefs("refers-to-nothing")...),
			want: `spec.templates: Invalid value: "missing": AnalysisTemplate 'missing' not found`,
		},
		{
			name: "a cluster template refers to one that is missing", rollout: background(clusterRef("cluster-refers-to-nothing")),
			want: `spec.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`,
		},
		{
			name: "a cluster template refers to one that refers to one that is missing", rollout: background(clusterRef("cluster-two-above-nothing")),
			want: `spec.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`,
		},
		{name: "cluster templates that refer to each other two levels down, all there", rollout: background(clusterRef("cluster-two-above-good"))},

		{
			name: "a step's template has two metrics of one name", rollout: stepAnalysis(templateRefs("bad-template")...),
			want: `spec.strategy.canary.steps[1].analysis.templates: Invalid value: "templateNames: [bad-template]": two metrics have the same name 'example'`,
		},
		{
			name: "the background analysis's template has two metrics of one name", rollout: background(templateRefs("bad-template")...),
			want: `spec.strategy.canary.analysis.templates: Invalid value: "templateNames: [bad-template]": two metrics have the same name 'example'`,
		},
		{
			name: "two templates of the background analysis have a metric of one name", rollout: background(templateRefs("good", "good-too")...),
			want: `spec.strategy.canary.analysis.templates: Invalid value: "templateNames: [good good-too]": two metrics have the same name 'example'`,
		},
		{
			name: "the same template twice", rollout: background(templateRefs("good", "good")...),
		},
		{
			name: "a template and a cluster template have a metric of one name", rollout: background(templateRefs("good")[0], clusterRef("cluster-example")),
			want: `spec.strategy.canary.analysis.templates: Invalid value: "templateNames: [good cluster-example]": two metrics have the same name 'example'`,
		},
		{
			name: "two templates before a blue-green promotion have a metric of one name", rollout: blueGreen(templateRefs("good", "good-too"), nil),
			want: `spec.strategy.blueGreen.prePromotionAnalysis.templates: Invalid value: "templateNames: [good good-too]": two metrics have the same name 'example'`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := analysisLogicContext(t, test.rollout, templates...)
			err := analysisReferenceError(c)
			if test.want == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, test.want)
		})
	}
}
