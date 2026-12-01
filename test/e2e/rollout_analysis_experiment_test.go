//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// These tests are about what the rollout controller does with the
// AnalysisRuns and the Experiments of a Rollout: which it creates and under
// which name, which it tells to end, which it deletes, and what their outcome
// means for the Rollout. They take the place of tests of the rollout package
// that ran one reconcile against a fake clientset and compared the calls it
// made.
//
// Most analyses here measure with a `web` metric against an HTTP server
// inside the test, which says what each measurement finds; no pod is needed
// for that.

// webAnalysisTemplate is an AnalysisTemplate, or with kind
// ClusterAnalysisTemplate a cluster-scoped one. spec is the YAML of its spec.
func webAnalysisTemplate(kind, name, spec string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: %s
metadata:
  name: %s
spec:%s
`, kind, name, indentLines(spec, 2))
}

// verdictConditions make a measurement of a metricServer Successful for the
// answer "pass", Failed for "fail" and Inconclusive for any other answer.
const verdictConditions = `successCondition: result == "pass"
failureCondition: result == "fail"`

// rolloutForAnalysis is a Rollout of nginx pods. specFields are more fields
// of its spec, strategy is the YAML of spec.strategy.
func rolloutForAnalysis(name string, replicas int, specFields, strategy string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: %[2]d%[3]s
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
  strategy:%[4]s
`, name, replicas, indentLines(specFields, 2), indentLines(strategy, 4))
}

// ownedByRollout is the metadata of an object that the Rollout controls: its
// name, a pod hash label as the rollout controller gives one to everything
// it makes for a ReplicaSet, and the owner. more is more YAML for the
// metadata.
func ownedByRollout(ro *rov1.Rollout, name, hash, more string) string {
	return fmt.Sprintf(`metadata:
  name: %s%s
  labels:
    %s: %s
  ownerReferences:
  - apiVersion: argoproj.io/v1alpha1
    kind: Rollout
    name: %s
    uid: %s
    controller: true
    blockOwnerDeletion: true`, name, indentLines(more, 2), rov1.DefaultRolloutUniqueLabelKey, hash, ro.Name, ro.UID)
}

// updateToNewPodHash changes the pod template of the Rollout and returns the
// pod hash of the new version, once the status of the Rollout has it.
func updateToNewPodHash(w *fixtures.When) string {
	before := w.GetRollout().Status.CurrentPodHash
	w.UpdateSpec()
	var hash string
	w.WaitFor("the status to have the pod hash of the new version", func(w *fixtures.When) bool {
		hash = w.GetRollout().Status.CurrentPodHash
		return hash != "" && hash != before
	})
	return hash
}

// experimentOfRollout returns the Experiment of that name among those the
// Rollout controls, or nil when there is none.
func experimentOfRollout(w *fixtures.When, name string) *rov1.Experiment {
	experiments := w.GetRolloutExperiments().Items
	for i := range experiments {
		if experiments[i].Name == name {
			return &experiments[i]
		}
	}
	return nil
}

// analysisRunIs is a condition for WaitFor: the AnalysisRun of that name
// exists and is as the check says.
func analysisRunIs(name string, check func(run *rov1.AnalysisRun) bool) func(w *fixtures.When) bool {
	return func(w *fixtures.When) bool {
		run := w.FindAnalysisRun(name)
		return run != nil && check(run)
	}
}

// experimentIs is a condition for WaitFor: the Rollout controls an Experiment
// of that name and it is as the check says.
func experimentIs(name string, check func(ex *rov1.Experiment) bool) func(w *fixtures.When) bool {
	return func(w *fixtures.When) bool {
		ex := experimentOfRollout(w, name)
		return ex != nil && check(ex)
	}
}

// allOf is a condition for WaitFor that holds when every one of the
// conditions does.
func allOf(conditions ...func(w *fixtures.When) bool) func(w *fixtures.When) bool {
	return func(w *fixtures.When) bool {
		for _, condition := range conditions {
			if !condition(w) {
				return false
			}
		}
		return true
	}
}

// toldToEndAndEnded says that the run was told to terminate and has ended.
func toldToEndAndEnded(run *rov1.AnalysisRun) bool {
	return run.Spec.Terminate && run.Status.Phase.Completed()
}

// nameOfRun is the name of the run a status names, or "" when it names none.
func nameOfRun(status *rov1.RolloutAnalysisRunStatus) string {
	if status == nil {
		return ""
	}
	return status.Name
}

func pauseReasonsOf(ro *rov1.Rollout) []rov1.PauseReason {
	var reasons []rov1.PauseReason
	for _, cond := range ro.Status.PauseConditions {
		reasons = append(reasons, cond.Reason)
	}
	return reasons
}

func analysisRunMetricNames(run *rov1.AnalysisRun) []string {
	var names []string
	for _, metric := range run.Spec.Metrics {
		names = append(names, metric.Name)
	}
	return names
}

// controllerCalls counts the calls of that kind among the writes the
// controller has made in the namespace of the test. status is the HTTP
// status of the answer; 0 counts every answer.
func controllerCalls(s *fixtures.Test, verb, resource, name string, status int) int {
	count := 0
	for _, call := range s.ControllerWrites() {
		if call.Verb == verb && call.Resource == resource && call.Subresource == "" && call.Name == name && (status == 0 || call.Status == status) {
			count++
		}
	}
	return count
}

// TestRolloutAnalysisFromClusterAndNestedTemplates: the runs of a canary are
// made of the templates the Rollout names and of the templates those refer
// to, cluster-scoped ones and namespaced ones, each metric once. The
// background run and the run of an analysis step have the name, the labels,
// the annotations and the owner that the controller finds them by.
func TestRolloutAnalysisFromClusterAndNestedTemplates(t *testing.T) {
	s := fixtures.New(t)
	const name = "nested-templates"
	server := newMetricServer(t)
	top, inner := s.ClusterScopedName("top"), s.ClusterScopedName("inner")
	metric := func(metric string) string { return "metrics:" + webMetric(metric, server.URL, passCondition) }
	refersTo := func(template string, clusterScope bool) string {
		return fmt.Sprintf("templates:\n- templateName: %s\n  clusterScope: %t", template, clusterScope)
	}
	g := s.Given()
	// top refers to inner; ns-top has no metric of its own and refers to
	// ns-inner, which refers to the cluster-scoped inner.
	g.RolloutObjects(
		webAnalysisTemplate("ClusterAnalysisTemplate", inner, metric("inner-metric")) +
			webAnalysisTemplate("ClusterAnalysisTemplate", top, metric("top-metric")+"\n"+refersTo(inner, true)) +
			webAnalysisTemplate("AnalysisTemplate", "ns-inner", metric("ns-inner-metric")+"\n"+refersTo(inner, true)) +
			webAnalysisTemplate("AnalysisTemplate", "ns-top", refersTo("ns-inner", false)) +
			rolloutForAnalysis(name, 1, "", fmt.Sprintf(`
canary:
  analysis:
    templates:
    - templateName: %s
      clusterScope: true
    - templateName: ns-top
    analysisRunMetadata:
      labels:
        team: checkout
      annotations:
        note: from-the-rollout
  steps:
  - analysis:
      templates:
      - templateName: ns-top
  - pause: {}`, top)))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	require.Empty(t, w.GetRolloutAnalysisRuns().Items, "the first version of a Rollout is not analysed")

	hash := updateToNewPodHash(w)
	// The pause after the analysis step: the run of the step has passed.
	w.WaitForRolloutCanaryStepIndex(1)
	ro := w.GetRollout()
	backgroundName := fmt.Sprintf("%s-%s-2", name, hash)
	stepName := backgroundName + "-0"
	require.Len(t, w.GetRolloutAnalysisRuns().Items, 2)

	background := w.GetAnalysisRunByName(backgroundName)
	wantLabels := map[string]string{
		rov1.RolloutTypeLabel:             rov1.RolloutTypeBackgroundRunLabel,
		rov1.DefaultRolloutUniqueLabelKey: hash,
		"app":                             name,
		"team":                            "checkout",
	}
	// The controller of the e2e tests may run with an instance ID, which the
	// Rollout then has as a label, and with it everything made for it.
	instanceID := ro.Labels[rov1.LabelKeyControllerInstanceID]
	if instanceID != "" {
		wantLabels[rov1.LabelKeyControllerInstanceID] = instanceID
	}
	assert.Equal(t, wantLabels, background.Labels)
	assert.Equal(t, map[string]string{annotations.RevisionAnnotation: "2", "note": "from-the-rollout"}, background.Annotations)
	if owner := metav1.GetControllerOf(background); assert.NotNil(t, owner) {
		assert.Equal(t, "Rollout", owner.Kind)
		assert.Equal(t, ro.UID, owner.UID)
	}
	assert.ElementsMatch(t, []string{"top-metric", "inner-metric", "ns-inner-metric"}, analysisRunMetricNames(background))
	assert.Equal(t, backgroundName, nameOfRun(ro.Status.Canary.CurrentBackgroundAnalysisRunStatus))

	step := w.GetAnalysisRunByName(stepName)
	wantLabels = map[string]string{
		rov1.RolloutTypeLabel:             rov1.RolloutTypeStepLabel,
		rov1.RolloutCanaryStepIndexLabel:  "0",
		rov1.DefaultRolloutUniqueLabelKey: hash,
		"app":                             name,
	}
	if instanceID != "" {
		wantLabels[rov1.LabelKeyControllerInstanceID] = instanceID
	}
	assert.Equal(t, wantLabels, step.Labels)
	assert.Equal(t, map[string]string{annotations.RevisionAnnotation: "2"}, step.Annotations)
	if owner := metav1.GetControllerOf(step); assert.NotNil(t, owner) {
		assert.Equal(t, ro.UID, owner.UID)
	}
	assert.ElementsMatch(t, []string{"ns-inner-metric", "inner-metric"}, analysisRunMetricNames(step))
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, step.Status.Phase)
	assert.False(t, step.Spec.Terminate, "a run that had ended by itself was told to end")
}

// TestRolloutWithAnalysisTemplatesThatReferToEachOther: two AnalysisTemplates
// name each other in spec.templates, and a Rollout names one of them for its
// background analysis. Whatever the controller makes of that Rollout, it
// goes on working: a Rollout that is made afterwards gets its pod.
func TestRolloutWithAnalysisTemplatesThatReferToEachOther(t *testing.T) {
	// It fails today, and takes the test binary with it: the controller
	// follows the references of a template without remembering where it has
	// been, in the validation of every reconcile, and a cycle ends its
	// process with a stack overflow. Fork run 46320971061 has the stack.
	fixtures.OnlyByName(t, "AnalysisTemplates that refer to each other end the controller's process, and every other test with it (test/migration-reports/fix-plans/rollout-analysis-template-cycle-ends-the-controller.md)")
	s := fixtures.New(t)
	server := newMetricServer(t)
	template := func(name, other string) string {
		return webAnalysisTemplate("AnalysisTemplate", name,
			"metrics:"+webMetric(name+"-metric", server.URL, passCondition)+"\ntemplates:\n- templateName: "+other)
	}
	g := s.Given()
	g.RolloutObjects(template("cycle-a", "cycle-b") + template("cycle-b", "cycle-a") +
		rolloutForAnalysis("template-cycle", 1, "", `
canary:
  analysis:
    templates:
    - templateName: cycle-a`))
	g.When().
		ApplyManifests().
		WaitFor("the controller to have looked at the Rollout", func(w *fixtures.When) bool {
			return w.GetRollout().Status.ObservedGeneration != ""
		})

	s.Given().
		RolloutObjects(rolloutForAnalysis("after-the-cycle", 1, "", "canary: {}")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
}

// TestRolloutInvalidAnalysisReference: a Rollout whose analysis cannot be put
// together is Degraded, with an InvalidSpec condition that names the field
// and says why. Two Rollouts: one names a ClusterAnalysisTemplate that does
// not exist, and is Healthy once the template is there; the other names two
// templates that each have a metric of the same name.
func TestRolloutInvalidAnalysisReference(t *testing.T) {
	s := fixtures.New(t)
	server := newMetricServer(t)
	metric := func(metric string) string { return "metrics:" + webMetric(metric, server.URL, passCondition) }
	invalidSpec := func(ro *rov1.Rollout) string {
		if cond := conditions.GetRolloutCondition(ro.Status, rov1.InvalidSpec); cond != nil {
			return cond.Message
		}
		return ""
	}

	const first = "cluster-template-missing"
	notThereYet := s.ClusterScopedName("not-there-yet")
	g := s.Given()
	g.RolloutObjects(rolloutForAnalysis(first, 0, "", fmt.Sprintf(`
canary:
  analysis:
    templates:
    - templateName: %s
      clusterScope: true`, notThereYet)))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Degraded")
	ro := w.GetRollout()
	want := fmt.Sprintf(`The Rollout %q is invalid: spec.strategy.canary.analysis.templates: Invalid value: %q: ClusterAnalysisTemplate '%s' not found`, first, notThereYet, notThereYet)
	assert.Equal(t, want, invalidSpec(ro))
	assert.Equal(t, "InvalidSpec: "+want, ro.Status.Message)

	// The controller comes back to an invalid Rollout by itself.
	w.ApplyManifests(webAnalysisTemplate("ClusterAnalysisTemplate", notThereYet, metric("check")))
	w.WaitForRolloutStatus("Healthy")
	assert.Empty(t, invalidSpec(w.GetRollout()))

	const second = "one-metric-name-twice"
	g = s.Given()
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "one", metric("same")) +
			webAnalysisTemplate("AnalysisTemplate", "two", metric("same")) +
			rolloutForAnalysis(second, 0, "", `
canary:
  steps:
  - analysis:
      templates:
      - templateName: one
      - templateName: two`))
	w = g.When()
	w.ApplyManifests().WaitForRolloutStatus("Degraded")
	ro = w.GetRollout()
	want = fmt.Sprintf(`The Rollout %q is invalid: spec.strategy.canary.steps[0].analysis.templates: Invalid value: "templateNames: [one two]": two metrics have the same name 'same'`, second)
	assert.Equal(t, want, invalidSpec(ro))
	assert.Equal(t, "InvalidSpec: "+want, ro.Status.Message)
}

// TestRolloutAnalysisRunsFollowTheCanary takes a canary with two analysis
// steps and a background analysis, none of which ends by itself, through an
// update, a second update, a promotion, an abort, a retry, the removal of the
// background analysis and a full promotion. At every point the runs that are
// no longer wanted are told to end, the runs that are wanted exist once, and
// the status names the current ones.
func TestRolloutAnalysisRunsFollowTheCanary(t *testing.T) {
	s := fixtures.New(t)
	const name = "runs-follow"
	server := newMetricServer(t)
	g := s.Given()
	// The analysis of a step has to have a count: a thousand measurements
	// five seconds apart do not end within the test. The limits of the run
	// history are raised so that none of the seven runs of this test is
	// deleted for them.
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "of-a-step", "metrics:"+webMetric("step", server.URL, "interval: 5s\ncount: 1000\n"+passCondition)) +
			webAnalysisTemplate("AnalysisTemplate", "in-the-background", "metrics:"+webMetric("background", server.URL, "interval: 5s\n"+passCondition)) +
			rolloutForAnalysis(name, 1, `
analysis:
  successfulRunHistoryLimit: 10
  unsuccessfulRunHistoryLimit: 10`, `
canary:
  analysis:
    startingStep: 0
    templates:
    - templateName: in-the-background
  steps:
  - analysis:
      templates:
      - templateName: of-a-step
  - analysis:
      templates:
      - templateName: of-a-step
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")

	running := analysisRunPhase(rov1.AnalysisPhaseRunning)
	statusNames := func(step, background string) func(w *fixtures.When) bool {
		return func(w *fixtures.When) bool {
			canary := w.GetRollout().Status.Canary
			return nameOfRun(canary.CurrentStepAnalysisRunStatus) == step && nameOfRun(canary.CurrentBackgroundAnalysisRunStatus) == background
		}
	}

	// 1. An update: the run of the first step and the background run.
	hash := updateToNewPodHash(w)
	background2 := fmt.Sprintf("%s-%s-2", name, hash)
	step2 := background2 + "-0"
	w.WaitFor("the runs of revision 2 to be running and named by the status", allOf(
		analysisRunIs(step2, running), analysisRunIs(background2, running), statusNames(step2, background2)))

	// 2. A second update: the runs of the version that is no longer wanted
	// are told to end, and the new version gets its own.
	hash = updateToNewPodHash(w)
	background3 := fmt.Sprintf("%s-%s-3", name, hash)
	step3 := background3 + "-0"
	w.WaitFor("the runs of revision 2 to have been told to end, and those of revision 3 to be running", allOf(
		analysisRunIs(step2, toldToEndAndEnded), analysisRunIs(background2, toldToEndAndEnded),
		analysisRunIs(step3, running), analysisRunIs(background3, running), statusNames(step3, background3)))

	// 3. A promotion while the analysis of the first step runs: that run is
	// told to end, and the second step, an analysis too, gets a run.
	w.PromoteRollout()
	nextStep3 := background3 + "-1"
	w.WaitFor("the run of the first step to have been told to end and the run of the second to be running", allOf(
		analysisRunIs(step3, toldToEndAndEnded), analysisRunIs(nextStep3, running), statusNames(nextStep3, background3)))
	assert.Equal(t, "1", w.GetAnalysisRunByName(nextStep3).Labels[rov1.RolloutCanaryStepIndexLabel])
	assert.False(t, w.GetAnalysisRunByName(background3).Spec.Terminate, "the background run goes on")

	// 4. An abort: both current runs are told to end, and the status names
	// none.
	w.AbortRollout()
	w.WaitFor("both runs to have been told to end and the status to name none", allOf(
		analysisRunIs(nextStep3, toldToEndAndEnded), analysisRunIs(background3, toldToEndAndEnded), statusNames("", "")))
	w.WaitForRolloutStatus("Degraded")

	// 5. A retry, after the runs of the aborted attempt have ended: the
	// canary starts again at its first step. The names the runs of that
	// step and of the background analysis had are taken by runs that have
	// ended, so the new ones get a number after their name.
	w.RetryRollout()
	retriedStep, retriedBackground := step3+".1", background3+".1"
	w.WaitFor("a new run of the first step and a new background run to be running", allOf(
		analysisRunIs(retriedStep, running), analysisRunIs(retriedBackground, running), statusNames(retriedStep, retriedBackground)))
	assert.Equal(t, "0", w.GetAnalysisRunByName(retriedStep).Labels[rov1.RolloutCanaryStepIndexLabel])

	// 6. The background analysis loses its templates: its run is told to
	// end and the status no longer names one. The run of the step goes on.
	w.UpdateSpec(`{"spec":{"strategy":{"canary":{"analysis":{"templates":null}}}}}`)
	w.WaitFor("the background run to have been told to end and the status to name the run of the step only", allOf(
		analysisRunIs(retriedBackground, toldToEndAndEnded), statusNames(retriedStep, "")))
	assert.False(t, w.GetAnalysisRunByName(retriedStep).Spec.Terminate, "the run of the step goes on")

	// 7. A full promotion: no run is left running.
	w.PromoteRolloutFull().WaitForRolloutStatus("Healthy")
	w.WaitFor("every run of the Rollout to have ended, and the status to name none", allOf(statusNames("", ""), func(w *fixtures.When) bool {
		for _, run := range w.GetRolloutAnalysisRuns().Items {
			if !run.Status.Phase.Completed() {
				return false
			}
		}
		return true
	}))
	assert.True(t, w.GetAnalysisRunByName(retriedStep).Spec.Terminate)
	var names []string
	for _, run := range w.GetRolloutAnalysisRuns().Items {
		names = append(names, run.Name)
	}
	assert.ElementsMatch(t, []string{step2, background2, step3, background3, nextStep3, retriedStep, retriedBackground}, names,
		"every run that was wanted was made once, and no other")
}

// blueGreenWithAnalysis is a blue-green Rollout of one pod with an active and
// a preview Service and, as the field named, an analysis with the template
// "undecided", whose one measurement is neither a success nor a failure.
func blueGreenWithAnalysis(name, field, url string) string {
	return newService(name+"-active", name) + "\n---" + newService(name+"-preview", name) +
		webAnalysisTemplate("AnalysisTemplate", "undecided", "metrics:"+webMetric("check", url, verdictConditions)) +
		rolloutForAnalysis(name, 1, "", fmt.Sprintf(`
blueGreen:
  activeService: %[1]s-active
  previewService: %[1]s-preview
  %[2]s:
    templates:
    - templateName: undecided`, name, field))
}

// TestRolloutInconclusivePrePromotionAnalysis: the analysis before the
// promotion of a blue-green Rollout ends without a verdict. The Rollout is
// paused for it, the active Service stays where it is, and the controller
// does not start another run while the pause lasts.
func TestRolloutInconclusivePrePromotionAnalysis(t *testing.T) {
	s := fixtures.New(t)
	const name = "inconclusive-pre"
	server := newMetricServer(t, "maybe")
	g := s.Given()
	g.RolloutObjects(blueGreenWithAnalysis(name, "prePromotionAnalysis", server.URL))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	require.Empty(t, w.GetRolloutAnalysisRuns().Items)

	hash := updateToNewPodHash(w)
	runName := fmt.Sprintf("%s-%s-2-pre", name, hash)
	w.WaitFor("the run before the promotion to be inconclusive, and the Rollout to be paused for it", allOf(
		analysisRunIs(runName, analysisRunPhase(rov1.AnalysisPhaseInconclusive)),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.Phase == rov1.RolloutPhasePaused && status.BlueGreen.PrePromotionAnalysisRunStatus != nil &&
				status.BlueGreen.PrePromotionAnalysisRunStatus.Status == rov1.AnalysisPhaseInconclusive
		}))
	ro := w.GetRollout()
	assert.Equal(t, string(rov1.PauseReasonInconclusiveAnalysis), ro.Status.Message)
	assert.Equal(t, []rov1.PauseReason{rov1.PauseReasonInconclusiveAnalysis}, pauseReasonsOf(ro))
	assert.True(t, ro.Status.ControllerPause)
	if len(ro.Status.PauseConditions) == 1 {
		assert.WithinDuration(t, time.Now(), ro.Status.PauseConditions[0].StartTime.Time, 2*time.Minute)
	}
	assert.Equal(t, runName, nameOfRun(ro.Status.BlueGreen.PrePromotionAnalysisRunStatus))
	assert.Equal(t, rov1.RolloutTypePrePromotionLabel, w.GetAnalysisRunByName(runName).Labels[rov1.RolloutTypeLabel])
	w.Then().
		ExpectActiveRevision("1").
		ExpectPreviewRevision("2").
		ExpectStableRevision("1")

	// The Rollout stays as it is: no second run, no promotion.
	w.WaitForUnchanged("the runs of the Rollout and its active Service", 5*time.Second, func(w *fixtures.When) string {
		var state []string
		for _, run := range w.GetRolloutAnalysisRuns().Items {
			state = append(state, run.Name)
		}
		return strings.Join(state, " ") + " active:" + w.GetRollout().Status.BlueGreen.ActiveSelector
	})
	assert.Len(t, w.GetRolloutAnalysisRuns().Items, 1)
	w.Then().ExpectActiveRevision("1")
	assert.Equal(t, rov1.RolloutPhasePaused, w.GetRollout().Status.Phase)
}

// TestRolloutInconclusivePostPromotionAnalysis: the analysis after the
// promotion of a blue-green Rollout ends without a verdict. The active
// Service is on the new version by then; the Rollout is paused, the version
// before stays the stable one and keeps its pods, and an abort brings the
// active Service back to it.
func TestRolloutInconclusivePostPromotionAnalysis(t *testing.T) {
	s := fixtures.New(t)
	const name = "inconclusive-post"
	server := newMetricServer(t, "maybe")
	g := s.Given()
	g.RolloutObjects(blueGreenWithAnalysis(name, "postPromotionAnalysis", server.URL))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")

	hash := updateToNewPodHash(w)
	runName := fmt.Sprintf("%s-%s-2-post", name, hash)
	w.WaitFor("the run after the promotion to be inconclusive, and the Rollout to be paused for it", allOf(
		analysisRunIs(runName, analysisRunPhase(rov1.AnalysisPhaseInconclusive)),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.Phase == rov1.RolloutPhasePaused && status.BlueGreen.PostPromotionAnalysisRunStatus != nil &&
				status.BlueGreen.PostPromotionAnalysisRunStatus.Status == rov1.AnalysisPhaseInconclusive
		}))
	ro := w.GetRollout()
	assert.Equal(t, string(rov1.PauseReasonInconclusiveAnalysis), ro.Status.Message)
	assert.Equal(t, []rov1.PauseReason{rov1.PauseReasonInconclusiveAnalysis}, pauseReasonsOf(ro))
	assert.Equal(t, runName, nameOfRun(ro.Status.BlueGreen.PostPromotionAnalysisRunStatus))
	assert.Equal(t, rov1.RolloutTypePostPromotionLabel, w.GetAnalysisRunByName(runName).Labels[rov1.RolloutTypeLabel])
	w.Then().
		ExpectActiveRevision("2").
		ExpectStableRevision("1")

	// Nothing more happens while the pause lasts: the version before keeps
	// its pod, and there is no second run.
	w.WaitForUnchanged("the pods of revision 1 and the runs of the Rollout", 5*time.Second, func(w *fixtures.When) string {
		return fmt.Sprintf("%d pods, %d runs", len(w.GetPodsByRevision("1").Items), len(w.GetRolloutAnalysisRuns().Items))
	})
	w.Then().
		ExpectRevisionPodCount("1", 1).
		ExpectStableRevision("1")
	assert.Len(t, w.GetRolloutAnalysisRuns().Items, 1)

	w.AbortRollout().
		WaitForActiveRevision("1").
		WaitForRolloutStatus("Degraded")
	w.Then().ExpectStableRevision("1")
}

// TestRolloutPromotedPastAnInconclusiveAnalysisStep: the analysis of a canary
// step ends without a verdict and the Rollout is paused for it; the step
// after it is a pause. A promotion, as the kubectl plugin makes it, takes the
// Rollout to that pause and no further: it is paused there for the step, and
// no longer for the run. A second promotion ends the update.
//
// For a Rollout in this state the plugin sends more than it sends for any
// other pause: it takes the pause conditions away, takes back
// controllerPause and moves the step on by one. With the pause conditions
// alone the controller pauses the Rollout for the same run again; with the
// step moved on and controllerPause left, it takes the pause that follows
// for one that was promoted already and goes through it.
func TestRolloutPromotedPastAnInconclusiveAnalysisStep(t *testing.T) {
	s := fixtures.New(t)
	const name = "inconclusive-step"
	server := newMetricServer(t, "maybe")
	g := s.Given()
	g.RolloutObjects(webAnalysisTemplate("AnalysisTemplate", "undecided", "metrics:"+webMetric("check", server.URL, verdictConditions)) +
		rolloutForAnalysis(name, 1, "", `
canary:
  steps:
  - analysis:
      templates:
      - templateName: undecided
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")

	hash := updateToNewPodHash(w)
	runName := fmt.Sprintf("%s-%s-2-0", name, hash)
	// state is where the Rollout is: its step, what it is paused for, and its phase.
	state := func(w *fixtures.When) string {
		ro := w.GetRollout()
		return fmt.Sprintf("step %d, paused for %v, %s", stepIndexOf(ro), pauseReasonsOf(ro), ro.Status.Phase)
	}
	// The plugin reads the outcome of the run from the status of the Rollout, so that is waited for
	// as well.
	w.WaitFor("the run of the step to be inconclusive, and the Rollout to be paused for it", allOf(
		analysisRunIs(runName, analysisRunPhase(rov1.AnalysisPhaseInconclusive)),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.ControllerPause && status.Canary.CurrentStepAnalysisRunStatus != nil &&
				status.Canary.CurrentStepAnalysisRunStatus.Status == rov1.AnalysisPhaseInconclusive &&
				state(w) == "step 0, paused for [InconclusiveAnalysisRun], Paused"
		}))
	assert.Equal(t, string(rov1.PauseReasonInconclusiveAnalysis), w.GetRollout().Status.Message)

	w.PromoteRollout()
	const atThePause = "step 1, paused for [CanaryPauseStep], Paused"
	w.WaitFor("the Rollout to be paused at the step after the analysis", func(w *fixtures.When) bool { return state(w) == atThePause })
	// It stays there: the pause is not gone through, and no second run is made for the step before.
	w.WaitForUnchanged("the step, the pause and the runs of the Rollout", 5*time.Second, func(w *fixtures.When) string {
		return fmt.Sprintf("%s, %d runs", state(w), len(w.GetRolloutAnalysisRuns().Items))
	})
	assert.Equal(t, atThePause, state(w))
	ro := w.GetRollout()
	assert.Equal(t, string(rov1.PauseReasonCanaryPauseStep), ro.Status.Message)
	assert.True(t, ro.Status.ControllerPause)
	assert.Len(t, w.GetRolloutAnalysisRuns().Items, 1)
	w.Then().ExpectStableRevision("1")

	w.PromoteRollout().WaitForRolloutStatus("Healthy")
	w.Then().ExpectStableRevision("2")
}

// TestRolloutHistoryLimitTakesRunsAndExperiments: with revisionHistoryLimit
// 1, a ReplicaSet that falls out of the history is deleted, and with it the
// AnalysisRun and the Experiment that were made for it. Those of the
// ReplicaSets that stay are kept.
func TestRolloutHistoryLimitTakesRunsAndExperiments(t *testing.T) {
	s := fixtures.New(t)
	const name = "history-limit"
	server := newMetricServer(t)
	g := s.Given()
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "quick", "metrics:"+webMetric("check", server.URL, passCondition)) +
			rolloutForAnalysis(name, 1, "revisionHistoryLimit: 1", `
canary:
  steps:
  - experiment:
      duration: 2s
      templates:
      - name: baseline
        specRef: stable
  - analysis:
      templates:
      - templateName: quick`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")

	// hashes[n] is the pod hash of revision n.
	hashes := []string{"", w.GetRollout().Status.CurrentPodHash}
	replicaSet := func(revision int) string { return name + "-" + hashes[revision] }
	experimentOf := func(revision int) string { return fmt.Sprintf("%s-%s-%d-0", name, hashes[revision], revision) }
	runOf := func(revision int) string { return fmt.Sprintf("%s-%s-%d-1", name, hashes[revision], revision) }
	gone := func(revision int, withRunAndExperiment bool) func(w *fixtures.When) bool {
		return func(w *fixtures.When) bool {
			if w.FindReplicaSetByName(replicaSet(revision)) != nil {
				return false
			}
			return !withRunAndExperiment || w.FindAnalysisRun(runOf(revision)) == nil && experimentOfRollout(w, experimentOf(revision)) == nil
		}
	}
	expectKept := func(revision int) {
		t.Helper()
		assert.NotNil(t, w.FindReplicaSetByName(replicaSet(revision)), "the ReplicaSet of revision %d", revision)
		assert.NotNil(t, w.FindAnalysisRun(runOf(revision)), "the AnalysisRun of revision %d", revision)
		assert.NotNil(t, experimentOfRollout(w, experimentOf(revision)), "the Experiment of revision %d", revision)
	}

	// Revision 2, then revision 3: revision 1, which had neither a run nor
	// an Experiment, falls out of the history.
	for revision := 2; revision <= 3; revision++ {
		hashes = append(hashes, updateToNewPodHash(w))
		w.WaitForRolloutStatus("Healthy")
	}
	w.WaitFor("the ReplicaSet of revision 1 to be gone", gone(1, false))
	expectKept(2)
	expectKept(3)

	// Revision 4: revision 2 falls out, with its run and its Experiment.
	hashes = append(hashes, updateToNewPodHash(w))
	w.WaitForRolloutStatus("Healthy")
	w.WaitFor("the ReplicaSet of revision 2, its AnalysisRun and its Experiment to be gone", gone(2, true))
	expectKept(3)
	expectKept(4)
}

// TestRolloutDeletesRunsAndExperimentsOfNoReplicaSet: an AnalysisRun and an
// Experiment that the Rollout controls and whose pod hash is that of none of
// its ReplicaSets are deleted. One that is marked for deletion already is
// not deleted again, and a delete that fails is tried again.
func TestRolloutDeletesRunsAndExperimentsOfNoReplicaSet(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "of-no-replicaset"
	server := newMetricServer(t)
	g := s.Given()
	g.RolloutObjects(rolloutForAnalysis(name, 1, "", "canary: {}"))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	ro := w.GetRollout()

	// Both are made as ones that have ended, so that their own controllers
	// have nothing to do with them.
	const hold = "finalizers: [e2e.argoproj.io/hold]"
	run := func(runName, metadata string) string {
		return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: AnalysisRun
%s
spec:
  metrics:%s
%s
`, ownedByRollout(ro, runName, "of-no-replicaset", metadata), indentLines(webMetric("check", server.URL, passCondition), 2), completedStatus(rov1.AnalysisPhaseSuccessful, time.Minute))
	}
	experimentOwned := func(experimentName, metadata string) string {
		return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Experiment
%s
spec:
  templates:%s
status:
  phase: Successful
`, ownedByRollout(ro, experimentName, "of-no-replicaset", metadata), experimentTemplate(experimentName, "pod", "", ""))
	}

	// 1. They are deleted, and by the rollout controller.
	w.ApplyManifests(run("orphan-run", "") + experimentOwned("orphan-experiment", ""))
	w.WaitFor("the run and the Experiment to be gone", func(w *fixtures.When) bool {
		return w.FindAnalysisRun("orphan-run") == nil && experimentOfRollout(w, "orphan-experiment") == nil
	})
	assert.GreaterOrEqual(t, controllerCalls(s, "delete", "analysisruns", "orphan-run", http.StatusOK), 1)
	assert.GreaterOrEqual(t, controllerCalls(s, "delete", "experiments", "orphan-experiment", http.StatusOK), 1)

	// 2. A pair with a finalizer stays, marked for deletion, and is not
	// deleted again in a later pass.
	s.ReleaseAnalysisRunOnCleanup("held-run")
	s.ReleaseExperimentOnCleanup("held-experiment")
	w.ApplyManifests(run("held-run", hold) + experimentOwned("held-experiment", hold))
	w.WaitFor("the run and the Experiment with a finalizer to be marked for deletion", func(w *fixtures.When) bool {
		heldRun, heldExperiment := w.FindAnalysisRun("held-run"), experimentOfRollout(w, "held-experiment")
		return heldRun != nil && heldRun.DeletionTimestamp != nil && heldExperiment != nil && heldExperiment.DeletionTimestamp != nil
	})
	// A pass that began before the controller's cache had the marks may
	// delete once more: count the deletes once they have stopped coming.
	w.WaitForUnchanged("the deletes of the run and the Experiment with a finalizer", 3*time.Second, func(*fixtures.When) string {
		return fmt.Sprintf("%d of the run, %d of the Experiment",
			controllerCalls(s, "delete", "analysisruns", "held-run", 0), controllerCalls(s, "delete", "experiments", "held-experiment", 0))
	})
	runDeletes := controllerCalls(s, "delete", "analysisruns", "held-run", 0)
	experimentDeletes := controllerCalls(s, "delete", "experiments", "held-experiment", 0)
	assert.GreaterOrEqual(t, runDeletes, 1)
	assert.GreaterOrEqual(t, experimentDeletes, 1)
	// A change of the spec that needs no pod: the controller has gone over
	// the Rollout again once it has observed the new generation.
	w.UpdateSpec(`{"spec":{"progressDeadlineSeconds":601}}`)
	w.WaitFor("the controller to have reconciled the Rollout again", func(w *fixtures.When) bool {
		ro := w.GetRollout()
		return ro.Spec.ProgressDeadlineSeconds != nil && *ro.Spec.ProgressDeadlineSeconds == 601 &&
			ro.Status.ObservedGeneration == strconv.FormatInt(ro.Generation, 10)
	})
	assert.Equal(t, runDeletes, controllerCalls(s, "delete", "analysisruns", "held-run", 0), "a run that is marked for deletion is not deleted again")
	assert.Equal(t, experimentDeletes, controllerCalls(s, "delete", "experiments", "held-experiment", 0), "an Experiment that is marked for deletion is not deleted again")
	assert.NotNil(t, w.FindAnalysisRun("held-run"))
	assert.NotNil(t, experimentOfRollout(w, "held-experiment"))

	// 3. A delete that the API server refuses is tried again.
	refused := s.FailControllerCalls(fixtures.Fault{Verb: "delete", Resource: "analysisruns", Name: "refused-once", Status: http.StatusInternalServerError, Times: 1})
	w.ApplyManifests(run("refused-once", ""))
	w.WaitForAnalysisRunGone("refused-once")
	assert.Equal(t, 1, refused.Hits(), "the fault was never hit: the test has shown nothing")
	// A call is recorded when its answer has come back to the controller. The run can be seen to be
	// gone a moment before that.
	w.WaitFor("the delete that went through to be recorded", func(*fixtures.When) bool {
		return controllerCalls(s, "delete", "analysisruns", "refused-once", http.StatusOK) >= 1
	})
}

// TestRolloutTakesBackWhatItCreatedWhenItsStatusWriteFailed: the controller
// creates the Experiment of a step and the background run and then cannot
// write its status, which is where it keeps their names. In its next pass it
// asks for both again, is told that they exist, and takes them for its own:
// it makes no second Experiment and no second run, and it tells neither to
// end.
func TestRolloutTakesBackWhatItCreatedWhenItsStatusWriteFailed(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "status-write-failed"
	server := newMetricServer(t)
	g := s.Given()
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "in-the-background", "metrics:"+webMetric("background", server.URL, "interval: 5s\n"+passCondition)) +
			rolloutForAnalysis(name, 1, "", `
canary:
  analysis:
    startingStep: 1
    templates:
    - templateName: in-the-background
  steps:
  - pause: {}
  - experiment:
      templates:
      - name: baseline
        specRef: stable
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")

	// The pause of the first step is where the Rollout is at rest with the
	// status of the new version written: nothing is created before it ends.
	hash := updateToNewPodHash(w)
	w.WaitForRolloutCanaryStepIndex(0).
		WaitForControllerQuiet(3 * time.Second)
	require.Empty(t, w.GetRolloutExperiments().Items)
	require.Empty(t, w.GetRolloutAnalysisRuns().Items)

	// The test ends the pause and moves the Rollout to the experiment step
	// itself, with what the controller writes when a pause step is over. The
	// controller then writes the status twice: first, in a pass of its own,
	// the conditions that say the Rollout was resumed, and then, in the pass
	// that creates the Experiment and the run, their names. The first write
	// goes through, and from the second on the controller cannot write the
	// status of the Rollout: with the first one failing it never got as far
	// as creating anything (fork run 46310553749).
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "patch", Resource: "rollouts", Subresource: "status", Name: name, Status: http.StatusInternalServerError, Skip: 1})
	w.PatchRolloutStatus(`{"status":{"pauseConditions":null,"controllerPause":false,"currentStepIndex":1}}`)

	experimentName := fmt.Sprintf("%s-%s-2-1", name, hash)
	runName := fmt.Sprintf("%s-%s-2", name, hash)
	w.WaitFor("the Experiment and the background run to exist, and the controller to have come back to them", func(w *fixtures.When) bool {
		return experimentOfRollout(w, experimentName) != nil && w.FindAnalysisRun(runName) != nil &&
			failures.Hits() >= 2 &&
			controllerCalls(s, "create", "experiments", "", http.StatusConflict) >= 1 &&
			controllerCalls(s, "create", "analysisruns", "", http.StatusConflict) >= 1
	})
	canary := w.GetRollout().Status.Canary
	require.Empty(t, canary.CurrentExperiment, "the status was written although the write was made to fail")
	require.Nil(t, canary.CurrentBackgroundAnalysisRunStatus, "the status was written although the write was made to fail")

	failures.Remove()
	// The controller is in the back-off of its failed passes: give it a
	// reason to come back now.
	w.UpdateSpec(`{"metadata":{"annotations":{"e2e.argoproj.io/poke":"1"}}}`)
	w.WaitFor("the status to name the Experiment and the background run", func(w *fixtures.When) bool {
		canary := w.GetRollout().Status.Canary
		return canary.CurrentExperiment == experimentName && nameOfRun(canary.CurrentBackgroundAnalysisRunStatus) == runName
	})

	experiments := w.GetRolloutExperiments().Items
	if assert.Len(t, experiments, 1, "one Experiment, and no second one under another name") {
		assert.Equal(t, experimentName, experiments[0].Name)
		assert.False(t, experiments[0].Spec.Terminate, "the Experiment was told to end as if it were not the Rollout's current one")
	}
	runs := w.GetRolloutAnalysisRuns().Items
	if assert.Len(t, runs, 1, "one background run, and no second one under another name") {
		assert.Equal(t, runName, runs[0].Name)
		assert.Equal(t, rov1.RolloutTypeBackgroundRunLabel, runs[0].Labels[rov1.RolloutTypeLabel])
		assert.False(t, runs[0].Spec.Terminate, "the run was told to end as if it were not the Rollout's current one")
	}
	assert.Equal(t, 1, controllerCalls(s, "create", "experiments", "", http.StatusCreated), "the Experiment was created once")
	assert.Equal(t, 1, controllerCalls(s, "create", "analysisruns", "", http.StatusCreated), "the run was created once")
}

// emptyAnalysisDefect is why the three tests that follow are known failures.
const emptyAnalysisDefect = "an analysis that is set and has no templates creates no run and then holds the Rollout: " +
	"test/migration-reports/fix-plans/rollout-analysis-without-templates-holds-rollout.md"

// updatesToHealthy updates the Rollout and waits for the new version to be
// the stable one of a Healthy Rollout, without any AnalysisRun.
func updatesToHealthy(t *testing.T, w *fixtures.When) {
	t.Helper()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	hash := updateToNewPodHash(w)
	w.WaitFor("the new version to be the stable one of a Healthy Rollout", func(w *fixtures.When) bool {
		status := w.GetRollout().Status
		return status.StableRS == hash && status.Phase == rov1.RolloutPhaseHealthy
	})
	assert.Empty(t, w.GetRolloutAnalysisRuns().Items, "an analysis without templates has no run")
}

// TestBlueGreenEmptyPrePromotionAnalysisDoesNotHoldTheRollout: a blue-green
// Rollout whose prePromotionAnalysis names no template is promoted as one
// without the field is.
func TestBlueGreenEmptyPrePromotionAnalysisDoesNotHoldTheRollout(t *testing.T) {
	fixtures.KnownFailure(t, emptyAnalysisDefect)
	s := fixtures.New(t)
	const name = "empty-pre-promotion"
	g := s.Given()
	g.RolloutObjects(newService(name+"-active", name)).
		RolloutObjects(rolloutForAnalysis(name, 1, "", fmt.Sprintf(`
blueGreen:
  activeService: %s-active
  prePromotionAnalysis: {}`, name)))
	w := g.When()
	updatesToHealthy(t, w)
	w.Then().ExpectActiveRevision("2")
}

// TestBlueGreenEmptyPostPromotionAnalysisDoesNotHoldTheRollout: the same for
// postPromotionAnalysis: the new version becomes the stable one once the
// active Service is on it.
func TestBlueGreenEmptyPostPromotionAnalysisDoesNotHoldTheRollout(t *testing.T) {
	fixtures.KnownFailure(t, emptyAnalysisDefect)
	s := fixtures.New(t)
	const name = "empty-post-promotion"
	g := s.Given()
	g.RolloutObjects(newService(name+"-active", name)).
		RolloutObjects(rolloutForAnalysis(name, 1, "", fmt.Sprintf(`
blueGreen:
  activeService: %s-active
  postPromotionAnalysis: {}`, name)))
	w := g.When()
	updatesToHealthy(t, w)
	w.Then().ExpectActiveRevision("2")
}

// TestCanaryEmptyAnalysisStepDoesNotHoldTheRollout: a canary gets past a step
// whose analysis names no template.
func TestCanaryEmptyAnalysisStepDoesNotHoldTheRollout(t *testing.T) {
	fixtures.KnownFailure(t, emptyAnalysisDefect)
	s := fixtures.New(t)
	const name = "empty-analysis-step"
	g := s.Given()
	g.RolloutObjects(rolloutForAnalysis(name, 1, "", `
canary:
  steps:
  - analysis: {}`))
	updatesToHealthy(t, g.When())
}

// TestRolloutExperimentOutcomeDecidesTheCanary: the Experiment of an
// experiment step fails, and the Rollout is aborted with a message that says
// so. After a retry the step gets a second Experiment, named after the first
// with a number; that one ends without a verdict, and the Rollout is paused
// for it.
func TestRolloutExperimentOutcomeDecidesTheCanary(t *testing.T) {
	s := fixtures.New(t)
	const name = "experiment-outcome"
	server := newMetricServer(t, "fail")
	g := s.Given()
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "verdict", "metrics:"+webMetric("check", server.URL, verdictConditions)) +
			rolloutForAnalysis(name, 1, "", `
canary:
  steps:
  - experiment:
      templates:
      - name: baseline
        specRef: stable
      analyses:
      - name: check
        templateName: verdict
        requiredForCompletion: true
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	experimentInPhase := func(phase rov1.AnalysisPhase) func(ex *rov1.Experiment) bool {
		return func(ex *rov1.Experiment) bool { return ex.Status.Phase == phase }
	}

	// The analysis of the Experiment fails.
	hash := updateToNewPodHash(w)
	first := fmt.Sprintf("%s-%s-2-0", name, hash)
	w.WaitFor("the Experiment of the step to have failed, and the Rollout to be aborted for it", allOf(
		experimentIs(first, experimentInPhase(rov1.AnalysisPhaseFailed)),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.Abort && status.Phase == rov1.RolloutPhaseDegraded && status.Canary.CurrentExperiment == ""
		}))
	ro := w.GetRollout()
	assert.Contains(t, ro.Status.Message, "Experiment analysis phase is error/failed")
	assert.NotNil(t, ro.Status.AbortedAt)
	assert.Len(t, w.GetRolloutExperiments().Items, 1)

	// From now on a measurement is neither a success nor a failure.
	server.mu.Lock()
	server.replies = []string{"maybe"}
	server.mu.Unlock()
	w.RetryRollout()
	second := first + "-1"
	w.WaitFor("a second Experiment to end without a verdict, and the Rollout to be paused for it", allOf(
		experimentIs(second, experimentInPhase(rov1.AnalysisPhaseInconclusive)),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return !status.Abort && status.Phase == rov1.RolloutPhasePaused && status.Message == string(rov1.PauseReasonInconclusiveExperiment)
		}))
	ro = w.GetRollout()
	if reasons := pauseReasonsOf(ro); assert.NotEmpty(t, reasons) {
		assert.Equal(t, rov1.PauseReasonInconclusiveExperiment, reasons[0])
	}
	assert.Equal(t, rov1.AnalysisPhaseFailed, experimentOfRollout(w, first).Status.Phase, "the first Experiment is left as it ended")
	assert.False(t, experimentOfRollout(w, first).Spec.Terminate, "an Experiment that had ended by itself was told to end")
	// How many Experiments there are from here on is the subject of
	// TestRolloutPausedForAnInconclusiveExperimentStartsNoOther.
}

// TestRolloutPausedForAnInconclusiveExperimentStartsNoOther: a Rollout that
// is paused because the Experiment of its step ended without a verdict waits
// for a person. It does not start the Experiment of the step again by
// itself.
func TestRolloutPausedForAnInconclusiveExperimentStartsNoOther(t *testing.T) {
	// It fails today: the pass after the pause has no current Experiment,
	// the status no longer naming one, and creates the next. In fork run
	// 46313346937 the controller made 126 to 146 Experiments in the 90
	// seconds this test waited.
	fixtures.KnownFailure(t, "a Rollout paused for an inconclusive Experiment starts new Experiments without end (test/migration-reports/fix-plans/rollout-inconclusive-experiment-starts-experiments-without-end.md)")
	s := fixtures.New(t)
	const name = "experiment-inconclusive"
	server := newMetricServer(t, "maybe")
	g := s.Given()
	g.RolloutObjects(
		webAnalysisTemplate("AnalysisTemplate", "verdict", "metrics:"+webMetric("check", server.URL, verdictConditions)) +
			rolloutForAnalysis(name, 1, "", `
canary:
  steps:
  - experiment:
      templates:
      - name: baseline
        specRef: stable
      analyses:
      - name: check
        templateName: verdict
        requiredForCompletion: true
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	hash := updateToNewPodHash(w)
	first := fmt.Sprintf("%s-%s-2-0", name, hash)
	w.WaitFor("the Experiment of the step to end without a verdict, and the Rollout to be paused for it", allOf(
		experimentIs(first, func(ex *rov1.Experiment) bool { return ex.Status.Phase == rov1.AnalysisPhaseInconclusive }),
		func(w *fixtures.When) bool {
			status := w.GetRollout().Status
			return status.Phase == rov1.RolloutPhasePaused && status.Message == string(rov1.PauseReasonInconclusiveExperiment)
		}))
	experimentNames := func(w *fixtures.When) string {
		var names []string
		for _, ex := range w.GetRolloutExperiments().Items {
			names = append(names, ex.Name)
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	// The pause, its events and the end of the Experiment each bring the
	// controller back to the Rollout; five seconds without a change are many
	// passes.
	w.WaitForUnchanged("the Experiments of the Rollout", 5*time.Second, experimentNames)
	assert.Equal(t, first, experimentNames(w), "the paused Rollout started the Experiment of its step again")
}

// TestRolloutExperimentsEndWhenTheCanaryMovesOn: the Experiment of the step
// the canary is at runs, and every other Experiment of the Rollout is told to
// end. When the canary leaves the step, by a promotion or by an abort, the
// Experiment of the step is told to end too, and the status no longer names
// it.
func TestRolloutExperimentsEndWhenTheCanaryMovesOn(t *testing.T) {
	s := fixtures.New(t)
	const name = "experiments-end"
	g := s.Given()
	g.RolloutObjects(rolloutForAnalysis(name, 1, "", `
canary:
  steps:
  - experiment:
      templates:
      - name: canary
        specRef: canary
  - pause: {}`))
	w := g.When()
	w.ApplyManifests().WaitForRolloutStatus("Healthy")
	runningAndNamed := func(experimentName string) func(w *fixtures.When) bool {
		return allOf(
			experimentIs(experimentName, func(ex *rov1.Experiment) bool { return ex.Status.Phase == rov1.AnalysisPhaseRunning }),
			func(w *fixtures.When) bool { return w.GetRollout().Status.Canary.CurrentExperiment == experimentName })
	}
	toldToEnd := func(ex *rov1.Experiment) bool { return ex.Spec.Terminate }

	hash := updateToNewPodHash(w)
	first := fmt.Sprintf("%s-%s-2-0", name, hash)
	w.WaitFor("the Experiment of the step to be running and named by the status", runningAndNamed(first))

	// Another Experiment that the Rollout controls, for the same ReplicaSet,
	// is told to end; the one of the step is not. The controller may delete
	// the other Experiment a moment after it told it to end, sooner than a
	// poll looks (fork run 46602831552): a watch sees each state it was in,
	// and the object of its deletion is the last of them.
	others, err := s.RolloutsClient().ArgoprojV1alpha1().Experiments(s.Namespace()).Watch(s.Context, metav1.ListOptions{FieldSelector: "metadata.name=another"})
	require.NoError(t, err)
	defer others.Stop()
	w.ApplyManifests(fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Experiment
%s
spec:
  templates:%s
`, ownedByRollout(w.GetRollout(), "another", hash, ""), experimentTemplate("another", "pod", "", "")))
	deadline := time.After(fixtures.E2EWaitTimeout)
	for told := false; !told; {
		select {
		case event, open := <-others.ResultChan():
			require.True(t, open, "the watch of the other Experiment ended")
			if ex, ok := event.Object.(*rov1.Experiment); ok {
				told = toldToEnd(ex)
			}
		case <-deadline:
			t.Fatalf("timeout after %s waiting for the other Experiment to be told to end", fixtures.E2EWaitTimeout)
		}
	}
	assert.False(t, experimentOfRollout(w, first).Spec.Terminate, "the Experiment of the step was told to end")
	assert.Equal(t, first, w.GetRollout().Status.Canary.CurrentExperiment)

	// A promotion while the Experiment runs: the canary is at the pause
	// after it, and the Experiment is told to end.
	w.PromoteRollout()
	w.WaitFor("the Experiment of the step to be told to end and the status to name none", allOf(
		experimentIs(first, toldToEnd),
		func(w *fixtures.When) bool { return w.GetRollout().Status.Canary.CurrentExperiment == "" }))
	w.WaitForRolloutCanaryStepIndex(1)

	// A new version gets an Experiment of its own, which an abort ends.
	hash = updateToNewPodHash(w)
	second := fmt.Sprintf("%s-%s-3-0", name, hash)
	w.WaitFor("the Experiment of the new version to be running and named by the status", runningAndNamed(second))
	w.AbortRollout()
	w.WaitFor("the Experiment to be told to end and the status to name none", allOf(
		experimentIs(second, toldToEnd),
		func(w *fixtures.When) bool { return w.GetRollout().Status.Canary.CurrentExperiment == "" }))
	w.WaitForRolloutStatus("Degraded")
}
