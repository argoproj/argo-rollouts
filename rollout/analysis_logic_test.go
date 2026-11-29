package rollout

// Tests of the decisions the rollout controller makes about AnalysisRuns,
// called directly with plain values. None of them needs a clientset, a
// controller or a cluster: a lister here reads from a store in memory. What
// the controller does with these decisions on a cluster is tested in
// test/e2e.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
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
