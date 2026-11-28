//go:build e2e
// +build e2e

package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
)

// These tests are about the Experiment controller on its own: an Experiment
// that no Rollout made. They take the place of the tests of the experiments
// package that ran its reconcile against a fake clientset; which test stands
// for which is in test/migration-ledger.yaml.

// indentLines puts n spaces before every line of a YAML fragment.
func indentLines(fragment string, n int) string {
	fragment = strings.Trim(fragment, "\n")
	if fragment == "" {
		return ""
	}
	pad := strings.Repeat(" ", n)
	return "\n" + pad + strings.ReplaceAll(fragment, "\n", "\n"+pad)
}

// experimentTemplate is one entry for spec.templates of an Experiment: one
// nginx pod. templateFields are more fields of the entry, such as
// "service: {}"; containerFields are more fields of the container, such as
// its ports.
//
// The app label holds the names of the experiment and of the template, so
// that two experiments in one namespace do not select each other's pods.
func experimentTemplate(experiment, name, templateFields, containerFields string) string {
	app := experiment + "-" + name
	if name == "" {
		// A label value cannot end in a dash.
		app = experiment + "-unnamed"
	}
	return fmt.Sprintf(`
  - name: %[1]q
    replicas: 1%[3]s
    selector:
      matchLabels:
        app: %[2]s
    template:
      metadata:
        labels:
          app: %[2]s
      spec:
        containers:
        - name: main
          image: nginx:1.19-alpine
          resources:
            requests:
              memory: 16Mi
              cpu: 1m%[4]s`, name, app, indentLines(templateFields, 4), indentLines(containerFields, 10))
}

// jobMetrics is the spec.metrics of an AnalysisTemplate, or of an
// AnalysisRun, with one metric: a Job that runs the shell script once.
func jobMetrics(metric, script string) string {
	return fmt.Sprintf(`
  metrics:
  - name: %s
    provider:
      job:
        spec:
          backoffLimit: 0
          template:
            spec:
              restartPolicy: Never
              containers:
              - name: main
                image: alpine:3.8
                command: [sh, -c, %q]`, metric, script)
}

// jobTemplate is an AnalysisTemplate, or with kind ClusterAnalysisTemplate a
// cluster-scoped one, with the metric of jobMetrics. specFields are more
// fields of its spec, such as args or references to other templates.
func jobTemplate(kind, name, metric, script, specFields string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: %s
metadata:
  name: %s
spec:%s%s
`, kind, name, jobMetrics(metric, script), indentLines(specFields, 2))
}

// experiment is an Experiment manifest. specFields are the fields of its spec
// besides the templates.
func experiment(name, specFields string, templates ...string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Experiment
metadata:
  name: %s
spec:%s
  templates:%s
`, name, indentLines(specFields, 2), strings.Join(templates, ""))
}

func templateStatus(ex *rov1.Experiment, template string) rov1.TemplateStatus {
	if ts := experimentutil.GetTemplateStatus(ex.Status, template); ts != nil {
		return *ts
	}
	return rov1.TemplateStatus{}
}

// analysisRunStatus returns the status the Experiment keeps of the analysis
// of that name, or an empty one.
func analysisRunStatus(ex *rov1.Experiment, analysis string) rov1.ExperimentAnalysisRunStatus {
	if s := experimentutil.GetAnalysisRunStatus(ex.Status, analysis); s != nil {
		return *s
	}
	return rov1.ExperimentAnalysisRunStatus{}
}

// templateReplicaSet returns the ReplicaSet the Experiment has for the
// template, or nil. Unlike GetReplicaSetFromExperiment it does not fail the
// test when there is none.
func templateReplicaSet(s *fixtures.Test, ex *rov1.Experiment, template string) *appsv1.ReplicaSet {
	for _, rs := range s.GetExperimentReplicaSets(ex) {
		if rs.Annotations[rov1.ExperimentTemplateNameAnnotationKey] == template {
			return &rs
		}
	}
	return nil
}

func experimentPhase(phase rov1.AnalysisPhase) func(ex *rov1.Experiment) bool {
	return func(ex *rov1.Experiment) bool { return ex.Status.Phase == phase }
}

// TestExperimentTemplateNeverAvailable: the pod of the template never gets
// ready. The Experiment is Pending, with the template Progressing and no
// AnalysisRun started, until the progress deadline; then the template and the
// Experiment are Failed, and still no AnalysisRun was started.
func TestExperimentTemplateNeverAvailable(t *testing.T) {
	s := newExperimentTest(t)
	const name = "never-available"
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "pass", "pass", "exit 0", "") +
			experiment(name, `
progressDeadlineSeconds: 15
analyses:
- name: check
  templateName: pass`,
				experimentTemplate(name, "pod", "", `
readinessProbe:
  periodSeconds: 1
  exec:
    command: ["false"]`)))
	w := g.When()

	var pending *rov1.Experiment
	w.WaitForExperiment(name, "the pod exists", func(ex *rov1.Experiment) bool {
		pending = ex
		return templateStatus(ex, "pod").Replicas == 1
	})
	assert.Equal(t, rov1.AnalysisPhasePending, pending.Status.Phase)
	assert.Nil(t, pending.Status.AvailableAt)
	ts := templateStatus(pending, "pod")
	assert.Equal(t, rov1.TemplateStatusProgressing, ts.Status)
	assert.NotNil(t, ts.LastTransitionTime)
	assert.EqualValues(t, 0, ts.AvailableReplicas)
	progressing := conditions.GetExperimentCondition(pending.Status, rov1.ExperimentProgressing)
	if assert.NotNil(t, progressing) {
		assert.Equal(t, corev1.ConditionTrue, progressing.Status)
		assert.Equal(t, conditions.ReplicaSetUpdatedReason, progressing.Reason)
	}
	rs := s.GetReplicaSetFromExperiment(pending, "pod")
	assert.Equal(t, name+"-pod", rs.Name)
	assert.EqualValues(t, 1, *rs.Spec.Replicas)
	assert.Empty(t, s.GetExperimentAnalysisRuns(pending), "an AnalysisRun was started before the experiment was available")

	w.WaitForExperiment(name, "phase Failed", experimentPhase(rov1.AnalysisPhaseFailed))
	failed := s.GetExperimentByName(name)
	ts = templateStatus(failed, "pod")
	assert.Equal(t, rov1.TemplateStatusFailed, ts.Status)
	assert.Equal(t, "Template 'pod' exceeded its progressDeadlineSeconds (15)", ts.Message)
	assert.Equal(t, ts.Message, failed.Status.Message)
	assert.Empty(t, s.GetExperimentAnalysisRuns(failed), "an AnalysisRun was started although the experiment never was available")
}

// TestExperimentAnalysisRun checks the AnalysisRun an Experiment starts once
// it is available: its name, its owner, the controller's instance ID, the
// labels and annotations the Experiment asks for, the arguments and the
// dry-run list. Then the run succeeds, and with it the Experiment, whose
// analysis is required for completion.
func TestExperimentAnalysisRun(t *testing.T) {
	s := newExperimentTest(t)
	const name = "with-analysis"
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "pass", "pass", "exit 0", `
args:
- name: who`) +
			experiment(name, `
analysisRunMetadata:
  labels:
    team: checkout
  annotations:
    note: from-the-experiment
dryRun:
- metricName: other.*
analyses:
- name: check
  templateName: pass
  requiredForCompletion: true
  args:
  - name: who
    value: world`,
				experimentTemplate(name, "pod", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "an AnalysisRun is recorded", func(ex *rov1.Experiment) bool {
		return analysisRunStatus(ex, "check").AnalysisRun != ""
	})
	ex := s.GetExperimentByName(name)
	assert.NotNil(t, ex.Status.AvailableAt, "an AnalysisRun was started before the experiment was available")
	runs := s.GetExperimentAnalysisRuns(ex)
	require.Len(t, runs, 1)
	run := runs[0]
	assert.Equal(t, name+"-check", run.Name)
	assert.Equal(t, run.Name, analysisRunStatus(ex, "check").AnalysisRun)
	instanceID := ex.Labels[rov1.LabelKeyControllerInstanceID]
	if assert.NotEmpty(t, instanceID, "the test's Experiment has no instance ID, so nothing is said about the run's") {
		assert.Equal(t, instanceID, run.Labels[rov1.LabelKeyControllerInstanceID])
	}
	assert.Equal(t, "checkout", run.Labels["team"])
	assert.Equal(t, "from-the-experiment", run.Annotations["note"])
	assert.Equal(t, []rov1.DryRun{{MetricName: "other.*"}}, run.Spec.DryRun)
	if assert.Len(t, run.Spec.Args, 1) && assert.NotNil(t, run.Spec.Args[0].Value) {
		assert.Equal(t, "who", run.Spec.Args[0].Name)
		assert.Equal(t, "world", *run.Spec.Args[0].Value)
	}
	if assert.Len(t, run.Spec.Metrics, 1) {
		assert.Equal(t, "pass", run.Spec.Metrics[0].Name)
	}

	w.WaitForExperiment(name, "phase Successful", experimentPhase(rov1.AnalysisPhaseSuccessful))
	ex = s.GetExperimentByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, analysisRunStatus(ex, "check").Phase)
	assert.Equal(t, "Required AnalysisRuns completed", ex.Status.Message)
	runs = s.GetExperimentAnalysisRuns(ex)
	if assert.Len(t, runs, 1) {
		assert.Equal(t, rov1.AnalysisPhaseSuccessful, runs[0].Status.Phase)
	}
}

// TestExperimentClusterAnalysisTemplate is TestExperimentAnalysisRun with a
// ClusterAnalysisTemplate that refers to a second one: the AnalysisRun has
// the metrics of both, and the labels, annotations and dry-run list of the
// Experiment.
func TestExperimentClusterAnalysisTemplate(t *testing.T) {
	s := newExperimentTest(t)
	const name = "with-cluster-template"
	top, inner := s.ClusterScopedName("top"), s.ClusterScopedName("inner")
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("ClusterAnalysisTemplate", inner, "inner-metric", "exit 0", "") +
			jobTemplate("ClusterAnalysisTemplate", top, "top-metric", "exit 0", fmt.Sprintf(`
templates:
- templateName: %s
  clusterScope: true`, inner)) +
			experiment(name, fmt.Sprintf(`
analysisRunMetadata:
  labels:
    team: checkout
  annotations:
    note: from-the-experiment
dryRun:
- metricName: other.*
analyses:
- name: check
  templateName: %s
  clusterScope: true
  requiredForCompletion: true`, top),
				experimentTemplate(name, "pod", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "an AnalysisRun is recorded", func(ex *rov1.Experiment) bool {
		return analysisRunStatus(ex, "check").AnalysisRun != ""
	})
	ex := s.GetExperimentByName(name)
	runs := s.GetExperimentAnalysisRuns(ex)
	require.Len(t, runs, 1)
	run := runs[0]
	assert.Equal(t, name+"-check", run.Name)
	var metrics []string
	for _, m := range run.Spec.Metrics {
		metrics = append(metrics, m.Name)
	}
	assert.ElementsMatch(t, []string{"top-metric", "inner-metric"}, metrics)
	assert.Equal(t, ex.Labels[rov1.LabelKeyControllerInstanceID], run.Labels[rov1.LabelKeyControllerInstanceID])
	assert.Equal(t, "checkout", run.Labels["team"])
	assert.Equal(t, "from-the-experiment", run.Annotations["note"])
	assert.Equal(t, []rov1.DryRun{{MetricName: "other.*"}}, run.Spec.DryRun)

	w.WaitForExperiment(name, "phase Successful", experimentPhase(rov1.AnalysisPhaseSuccessful))
}

// TestExperimentAnalysisTemplateMissing: an Experiment whose analysis names a
// template that does not exist ends in Error, with a message that says which
// template, and starts no AnalysisRun. Three Experiments: the template is
// missing, the cluster-scoped template is missing, and the template exists
// but refers to one that is missing. The last is only found out when the run
// is to be created.
func TestExperimentAnalysisTemplateMissing(t *testing.T) {
	s := newExperimentTest(t)
	missingClusterTemplate := s.ClusterScopedName("does-not-exist")
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "outer", "outer-metric", "exit 0", `
templates:
- templateName: inner-does-not-exist`) +
			experiment("missing-template", `
analyses:
- name: check
  templateName: does-not-exist`,
				experimentTemplate("missing-template", "pod", "", "")) +
			experiment("missing-cluster-template", fmt.Sprintf(`
analyses:
- name: check
  templateName: %s
  clusterScope: true`, missingClusterTemplate),
				experimentTemplate("missing-cluster-template", "pod", "", "")) +
			experiment("missing-inner-template", `
analyses:
- name: check
  templateName: outer`,
				experimentTemplate("missing-inner-template", "pod", "", "")))
	w := g.When()

	for name, wantMessage := range map[string][]string{
		"missing-template":         {"AnalysisTemplate verification failed for analysis 'check'", `analysistemplate.argoproj.io "does-not-exist" not found`},
		"missing-cluster-template": {"ClusterAnalysisTemplate verification failed for analysis 'check'", fmt.Sprintf(`clusteranalysistemplate.argoproj.io %q not found`, missingClusterTemplate)},
		"missing-inner-template":   {"Failed to create AnalysisRun for analysis 'check'", `analysistemplate.argoproj.io "inner-does-not-exist" not found`},
	} {
		w.WaitForExperiment(name, "phase Error", experimentPhase(rov1.AnalysisPhaseError))
		ex := s.GetExperimentByName(name)
		status := analysisRunStatus(ex, "check")
		assert.Equal(t, rov1.AnalysisPhaseError, status.Phase, name)
		for _, part := range wantMessage {
			assert.Contains(t, status.Message, part, name)
		}
		assert.Equal(t, status.Message, ex.Status.Message, name)
		assert.Empty(t, s.GetExperimentAnalysisRuns(ex), name)
	}
	// The third one got as far as being available, the first two did not.
	assert.NotNil(t, s.GetExperimentByName("missing-inner-template").Status.AvailableAt)
}

// setTemplateName returns a change of an Experiment for UpdateResource: the
// name of the template at that index.
func setTemplateName(index int, name string) func(*unstructured.Unstructured) error {
	return func(un *unstructured.Unstructured) error {
		templates, _, err := unstructured.NestedSlice(un.Object, "spec", "templates")
		if err != nil {
			return err
		}
		templates[index].(map[string]any)["name"] = name
		return unstructured.SetNestedSlice(un.Object, templates, "spec", "templates")
	}
}

func invalidSpecCondition(ex *rov1.Experiment) *rov1.ExperimentCondition {
	return conditions.GetExperimentCondition(ex.Status, rov1.InvalidExperimentSpec)
}

// TestExperimentInvalidSpec follows an Experiment whose spec is invalid, then
// invalid for another reason, then valid. While it is invalid the controller
// says why in the InvalidSpec condition and creates nothing. Once it is valid
// the condition goes and the ReplicaSets are created.
func TestExperimentInvalidSpec(t *testing.T) {
	s := newExperimentTest(t)
	const name = "invalid-spec"
	g := s.Given()
	// The first template has no name.
	g.ApplyManifests(experiment(name, "",
		experimentTemplate(name, "", "", ""),
		experimentTemplate(name, "b", "", "")))
	w := g.When()

	const noName = "Experiment invalid-spec has empty template name at index 0"
	w.WaitForExperiment(name, "InvalidSpec: no template name", func(ex *rov1.Experiment) bool {
		cond := invalidSpecCondition(ex)
		return cond != nil && cond.Message == noName
	})
	ex := s.GetExperimentByName(name)
	cond := invalidSpecCondition(ex)
	assert.Equal(t, corev1.ConditionTrue, cond.Status)
	assert.Equal(t, conditions.InvalidSpecReason, cond.Reason)
	assert.Len(t, ex.Status.Conditions, 1)
	assert.Empty(t, ex.Status.Phase)
	assert.Empty(t, ex.Status.TemplateStatuses)
	assert.Empty(t, s.GetExperimentReplicaSets(ex))

	// Now both templates have the same name.
	const repeated = "Experiment invalid-spec has repeated template name 'b' in templates"
	w.UpdateResource(rov1.ExperimentGVR, name, setTemplateName(0, "b")).
		WaitForExperiment(name, "InvalidSpec: repeated template name", func(ex *rov1.Experiment) bool {
			cond := invalidSpecCondition(ex)
			return cond != nil && cond.Message == repeated
		})
	ex = s.GetExperimentByName(name)
	assert.Len(t, ex.Status.Conditions, 1, "the condition is replaced, not added to")
	assert.Empty(t, s.GetExperimentReplicaSets(ex))

	// Now it is valid.
	w.UpdateResource(rov1.ExperimentGVR, name, setTemplateName(0, "a")).
		WaitForExperiment(name, "no InvalidSpec condition, and two ReplicaSets", func(ex *rov1.Experiment) bool {
			return invalidSpecCondition(ex) == nil && len(s.GetExperimentReplicaSets(ex)) == 2
		})
	ex = s.GetExperimentByName(name)
	assert.NotNil(t, conditions.GetExperimentCondition(ex.Status, rov1.ExperimentProgressing))
	var names []string
	for _, rs := range s.GetExperimentReplicaSets(ex) {
		names = append(names, rs.Name)
	}
	assert.ElementsMatch(t, []string{name + "-a", name + "-b"}, names)
}

// TestExperimentControllerQuiet checks that the controller writes nothing
// when there is nothing to do, for three Experiments: one that is running,
// one whose spec is invalid, and one that is marked for deletion and has lost
// its ReplicaSet. The last must not get a new ReplicaSet.
func TestExperimentControllerQuiet(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const running, invalid, deleting = "quiet-running", "quiet-invalid", "quiet-deleting"
	g := s.Given()
	// A finalizer keeps the third one around after it is deleted.
	g.ReleaseExperimentOnCleanup(deleting)
	g.ApplyManifests(
		experiment(running, "", experimentTemplate(running, "pod", "", "")) +
			experiment(invalid, "", experimentTemplate(invalid, "", "", "")) +
			strings.Replace(
				experiment(deleting, "", experimentTemplate(deleting, "pod", "", "")),
				"  name: "+deleting, "  name: "+deleting+"\n  finalizers: [e2e.argoproj.io/hold]", 1))
	w := g.When()

	w.WaitForExperiment(running, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning)).
		WaitForExperiment(deleting, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning)).
		WaitForExperiment(invalid, "InvalidSpec", func(ex *rov1.Experiment) bool {
			return invalidSpecCondition(ex) != nil
		})

	ex := s.GetExperimentByName(deleting)
	require.Equal(t, []string{"e2e.argoproj.io/hold"}, ex.Finalizers, "without the finalizer the experiment would just be gone")
	rs := s.GetReplicaSetFromExperiment(ex, "pod")
	w.DeleteExperiment(deleting).
		WaitForExperiment(deleting, "marked for deletion", func(ex *rov1.Experiment) bool {
			return ex.DeletionTimestamp != nil
		}).
		DeleteObject("replicaset", rs.Name).
		WaitForControllerQuiet(3 * time.Second)

	// If none of the controller's writes was seen, seeing none below would
	// mean nothing.
	require.NotEmpty(t, s.ControllerWrites(), "none of the controller's writes was recorded")
	w.Then().ExpectControllerQuiet(10 * time.Second)
	assert.Empty(t, s.GetExperimentReplicaSets(ex), "the experiment is marked for deletion and got a new ReplicaSet")
	assert.Equal(t, rov1.AnalysisPhaseRunning, s.GetExperimentByName(running).Status.Phase)
}

// TestExperimentAnalysisRunCreateError: the API server refuses the creation
// of the AnalysisRun. The analysis and the Experiment are in Error, and the
// message has the reason.
func TestExperimentAnalysisRunCreateError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "run-create-error"
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "create", Resource: "analysisruns", Status: http.StatusInternalServerError})
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "pass", "pass", "exit 0", "") +
			experiment(name, `
analyses:
- name: check
  templateName: pass`,
				experimentTemplate(name, "pod", "", "")))

	g.When().WaitForExperiment(name, "phase Error", experimentPhase(rov1.AnalysisPhaseError))
	ex := s.GetExperimentByName(name)
	assert.GreaterOrEqual(t, failures.Hits(), 1, "the fault was never hit: the test has shown nothing")
	status := analysisRunStatus(ex, "check")
	assert.Equal(t, rov1.AnalysisPhaseError, status.Phase)
	assert.Contains(t, status.Message, "Failed to create AnalysisRun for analysis 'check'")
	assert.Contains(t, status.Message, "injected by the e2e test")
	assert.Equal(t, status.Message, ex.Status.Message)
	assert.Empty(t, s.GetExperimentAnalysisRuns(ex))
}

// TestExperimentReplicaSetCreateError: the API server refuses the creation of
// the ReplicaSet. The template and the Experiment are in Error, and the
// message has the reason.
func TestExperimentReplicaSetCreateError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "rs-create-error"
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "create", Resource: "replicasets", Status: http.StatusInternalServerError})
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "", "")))

	g.When().WaitForExperiment(name, "phase Error", experimentPhase(rov1.AnalysisPhaseError))
	ex := s.GetExperimentByName(name)
	assert.GreaterOrEqual(t, failures.Hits(), 1, "the fault was never hit: the test has shown nothing")
	ts := templateStatus(ex, "pod")
	assert.Equal(t, rov1.TemplateStatusError, ts.Status)
	assert.Contains(t, ts.Message, "Failed to create ReplicaSet for template 'pod'")
	assert.Contains(t, ts.Message, "injected by the e2e test")
	assert.Equal(t, ts.Message, ex.Status.Message)
	assert.Empty(t, s.GetExperimentReplicaSets(ex))
}

// TestExperimentServiceCreateError: the API server refuses the creation of
// the Service of a template. The template and the Experiment are in Error,
// and the message has the reason.
func TestExperimentServiceCreateError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "svc-create-error"
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "create", Resource: "services", Status: http.StatusInternalServerError})
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "service: {}", `
ports:
- containerPort: 8080`)))

	g.When().WaitForExperiment(name, "phase Error", experimentPhase(rov1.AnalysisPhaseError))
	ex := s.GetExperimentByName(name)
	assert.GreaterOrEqual(t, failures.Hits(), 1, "the fault was never hit: the test has shown nothing")
	ts := templateStatus(ex, "pod")
	assert.Equal(t, rov1.TemplateStatusError, ts.Status)
	assert.Contains(t, ts.Message, "Failed to create Service "+name+"-pod for template 'pod'")
	assert.Contains(t, ts.Message, "injected by the e2e test")
	assert.Empty(t, ts.ServiceName)
	assert.Equal(t, ts.Message, ex.Status.Message)
	assert.Empty(t, s.GetExperimentServices(ex))
}

// scaleDownError brings an Experiment to the point where the scale-down of
// its ReplicaSet, once its duration is over, has failed because the API
// server refused the update. It returns the fault, which is still in place.
func scaleDownError(t *testing.T, s *fixtures.Test, name string) (*fixtures.When, *fixtures.InjectedFault) {
	g := s.Given()
	g.ApplyManifests(experiment(name, `
duration: 10s
scaleDownDelaySeconds: 0`,
		experimentTemplate(name, "pod", "", "")))
	w := g.When()
	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	// From here on. The scale-up was an update of the ReplicaSet too.
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "update", Resource: "replicasets", Status: http.StatusInternalServerError})
	w.WaitForExperiment(name, "the template is in Error", func(ex *rov1.Experiment) bool {
		return templateStatus(ex, "pod").Status == rov1.TemplateStatusError
	})
	require.GreaterOrEqual(t, failures.Hits(), 1, "the fault was never hit: the test has shown nothing")
	return w, failures
}

// TestExperimentScaleDownError: the duration of the Experiment is over and
// the API server refuses the update that scales its ReplicaSet down. The
// template says so.
func TestExperimentScaleDownError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "scale-down-error"
	scaleDownError(t, s, name)

	ex := s.GetExperimentByName(name)
	ts := templateStatus(ex, "pod")
	assert.Contains(t, ts.Message, "Unable to scale ReplicaSet for template 'pod' to desired replica count '0'")
	assert.Contains(t, ts.Message, "injected by the e2e test")
	assert.EqualValues(t, 1, *s.GetReplicaSetFromExperiment(ex, "pod").Spec.Replicas)
}

// TestExperimentScaleDownRetriedAfterError goes on from where
// TestExperimentScaleDownError ends: the API server accepts updates again,
// and the ReplicaSet of the finished Experiment has to be scaled down.
func TestExperimentScaleDownRetriedAfterError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "scale-down-retried"
	w, failures := scaleDownError(t, s, name)

	// What the controller does after this, it does because the scale-down
	// failed, not because something else gave it a reason to look again.
	w.WaitForControllerQuiet(3 * time.Second)
	failures.Remove()
	w.WaitFor("the ReplicaSet to be scaled down", func(w *fixtures.When) bool {
		rs := templateReplicaSet(s, w.GetExperimentByName(name), "pod")
		return rs != nil && *rs.Spec.Replicas == 0
	})
}

// TestExperimentScaleUpConflict: the first update of the ReplicaSet, the one
// that scales it up, is answered with a conflict, as it is when something
// else changed the ReplicaSet in between. That is not an error of the
// template: the controller tries again and the Experiment gets to Running.
func TestExperimentScaleUpConflict(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "scale-up-conflict"
	conflict := s.FailControllerCalls(fixtures.Fault{Verb: "update", Resource: "replicasets", Status: http.StatusConflict, Times: 1})
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "", "")))

	g.When().WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	ex := s.GetExperimentByName(name)
	assert.Equal(t, 1, conflict.Hits(), "the fault was never hit: the test has shown nothing")
	ts := templateStatus(ex, "pod")
	assert.Equal(t, rov1.TemplateStatusRunning, ts.Status)
	assert.Empty(t, ts.Message)
	assert.Empty(t, ex.Status.Message)
}

// TestExperimentReplicaSetGetError: the read of the ReplicaSet that comes
// before the scale-up fails once. The controller has to get over it, without
// a panic, and bring the Experiment to Running.
//
// A panic the controller recovers from in a reconcile fails the test whose
// namespace the object is in; that is what would fail this one.
func TestExperimentReplicaSetGetError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "rs-get-error"
	failure := s.FailControllerCalls(fixtures.Fault{Verb: "get", Resource: "replicasets", Status: http.StatusInternalServerError, Times: 1})
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "", "")))

	g.When().WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	assert.Equal(t, 1, failure.Hits(), "the fault was never hit: the test has shown nothing")
}

// TestExperimentScaleDownDelay: when an Experiment is over, its ReplicaSet
// keeps running for scaleDownDelaySeconds, with the deadline in an
// annotation, and so does the Service of the template. When the delay is
// then set to zero, the annotation goes, the ReplicaSet is scaled down and
// the Service is deleted.
func TestExperimentScaleDownDelay(t *testing.T) {
	s := newExperimentTest(t)
	const name = "scale-down-delay"
	g := s.Given()
	g.ApplyManifests(experiment(name, `
duration: 5s
scaleDownDelaySeconds: 60`,
		experimentTemplate(name, "pod", "service: {}", `
ports:
- containerPort: 8080`)))
	w := g.When()

	var rs *appsv1.ReplicaSet
	w.WaitForExperiment(name, "phase Successful, and a scale-down deadline on the ReplicaSet", func(ex *rov1.Experiment) bool {
		rs = templateReplicaSet(s, ex, "pod")
		return ex.Status.Phase == rov1.AnalysisPhaseSuccessful && rs != nil && rs.Annotations[rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] != ""
	})
	deadline, err := time.Parse(time.RFC3339, rs.Annotations[rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey])
	if assert.NoError(t, err) {
		assert.Greater(t, time.Until(deadline), 30*time.Second, "the deadline is scaleDownDelaySeconds after the end")
		assert.LessOrEqual(t, time.Until(deadline), 60*time.Second)
	}
	assert.EqualValues(t, 1, *rs.Spec.Replicas, "the ReplicaSet was scaled down before its deadline")
	ex := s.GetExperimentByName(name)
	assert.Len(t, s.GetExperimentServices(ex), 1, "the Service was deleted while the ReplicaSet still runs")
	assert.Equal(t, name+"-pod", templateStatus(ex, "pod").ServiceName)

	w.PatchExperiment(name, `{"spec":{"scaleDownDelaySeconds":0}}`).
		WaitFor("the ReplicaSet to be scaled down and to lose the deadline", func(w *fixtures.When) bool {
			rs := templateReplicaSet(s, ex, "pod")
			if rs == nil {
				return false
			}
			_, hasDeadline := rs.Annotations[rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey]
			return *rs.Spec.Replicas == 0 && !hasDeadline
		}).
		WaitFor("the Service to be deleted", func(w *fixtures.When) bool {
			return len(s.GetExperimentServices(ex)) == 0
		}).
		WaitForExperiment(name, "no Service in the status", func(ex *rov1.Experiment) bool {
			return templateStatus(ex, "pod").ServiceName == ""
		})
}

// TestExperimentServices checks the Services of two templates: one named
// after the ReplicaSet, with the container's port and port name, and one
// with the name the template asks for. Both are recorded in the status with
// the pod template hash. When a template then no longer asks for a Service,
// its Service is deleted.
func TestExperimentServices(t *testing.T) {
	s := newExperimentTest(t)
	const name = "with-services"
	g := s.Given()
	g.ApplyManifests(experiment(name, "",
		experimentTemplate(name, "plain", "service: {}", `
ports:
- name: http
  containerPort: 8080`),
		experimentTemplate(name, "named", `
service:
  name: the-name-i-want`, `
ports:
- containerPort: 8081`)))
	w := g.When()

	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	ex := s.GetExperimentByName(name)
	assert.NotNil(t, ex.Status.AvailableAt)
	for _, template := range []string{"plain", "named"} {
		rs := s.GetReplicaSetFromExperiment(ex, template)
		assert.Equal(t, name+"-"+template, rs.Name)
		ts := templateStatus(ex, template)
		assert.Equal(t, rov1.TemplateStatusRunning, ts.Status, template)
		assert.EqualValues(t, 1, ts.AvailableReplicas, template)
		assert.Equal(t, rs.Labels[rov1.DefaultRolloutUniqueLabelKey], ts.PodTemplateHash, template)
	}
	assert.Equal(t, name+"-plain", templateStatus(ex, "plain").ServiceName)
	assert.Equal(t, "the-name-i-want", templateStatus(ex, "named").ServiceName)

	w.Then().ExpectExperimentServices("one Service per template, as the template asks", name, func(services map[string]*corev1.Service) bool {
		plain, named := services["plain"], services["named"]
		if !assert.Len(t, services, 2) || !assert.NotNil(t, plain) || !assert.NotNil(t, named) {
			return false
		}
		rs := s.GetReplicaSetFromExperiment(ex, "plain")
		ok := assert.Equal(t, rs.Name, plain.Name)
		ok = assert.Equal(t, rs.Labels, plain.Spec.Selector, "the Service selects the pods of the ReplicaSet") && ok
		if assert.Len(t, plain.Spec.Ports, 1) {
			port := plain.Spec.Ports[0]
			ok = assert.Equal(t, "http", port.Name) && ok
			ok = assert.EqualValues(t, 8080, port.Port) && ok
			ok = assert.Equal(t, 8080, port.TargetPort.IntValue()) && ok
			ok = assert.Equal(t, corev1.ProtocolTCP, port.Protocol) && ok
		} else {
			ok = false
		}
		ok = assert.Equal(t, "the-name-i-want", named.Name) && ok
		if assert.Len(t, named.Spec.Ports, 1) {
			ok = assert.EqualValues(t, 8081, named.Spec.Ports[0].Port) && ok
			ok = assert.Empty(t, named.Spec.Ports[0].Name) && ok
		} else {
			ok = false
		}
		return ok
	})

	// The template "plain" no longer asks for a Service.
	w.UpdateResource(rov1.ExperimentGVR, name, func(un *unstructured.Unstructured) error {
		templates, _, err := unstructured.NestedSlice(un.Object, "spec", "templates")
		if err != nil {
			return err
		}
		for _, template := range templates {
			if template.(map[string]any)["name"] == "plain" {
				delete(template.(map[string]any), "service")
			}
		}
		return unstructured.SetNestedSlice(un.Object, templates, "spec", "templates")
	}).
		WaitForExperiment(name, "the Service of the template is gone", func(ex *rov1.Experiment) bool {
			services := s.GetExperimentServices(ex)
			return templateStatus(ex, "plain").ServiceName == "" && len(services) == 1 && services[0].Name == "the-name-i-want"
		})
	ex = s.GetExperimentByName(name)
	assert.Equal(t, rov1.AnalysisPhaseRunning, ex.Status.Phase)
	assert.Equal(t, "the-name-i-want", templateStatus(ex, "named").ServiceName)
}

// TestExperimentTerminate sets spec.terminate on a running Experiment whose
// analysis would run for ten minutes. The AnalysisRun is told to terminate,
// the ReplicaSet is scaled down, and the Experiment comes to an end.
func TestExperimentTerminate(t *testing.T) {
	s := newExperimentTest(t)
	const name = "terminate"
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "long", "long", "sleep 600", "") +
			experiment(name, `
scaleDownDelaySeconds: 0
analyses:
- name: check
  templateName: long`,
				experimentTemplate(name, "pod", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "the analysis is running", func(ex *rov1.Experiment) bool {
		return ex.Status.Phase == rov1.AnalysisPhaseRunning && analysisRunStatus(ex, "check").Phase == rov1.AnalysisPhaseRunning
	})
	ex := s.GetExperimentByName(name)
	runs := s.GetExperimentAnalysisRuns(ex)
	require.Len(t, runs, 1)
	require.False(t, runs[0].Spec.Terminate)

	w.PatchExperiment(name, `{"spec":{"terminate":true}}`).
		WaitFor("the AnalysisRun to be told to terminate", func(w *fixtures.When) bool {
			runs := s.GetExperimentAnalysisRuns(ex)
			return len(runs) == 1 && runs[0].Spec.Terminate
		}).
		WaitFor("the ReplicaSet to be scaled down", func(w *fixtures.When) bool {
			rs := templateReplicaSet(s, ex, "pod")
			return rs != nil && *rs.Spec.Replicas == 0
		}).
		WaitForExperiment(name, "a final phase", func(ex *rov1.Experiment) bool {
			return ex.Status.Phase.Completed()
		})
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, s.GetExperimentByName(name).Status.Phase)
}

// TestExperimentFailedAnalysis: the analysis of a running Experiment fails.
// The Experiment is Failed with the message of the run, although the analysis
// is not required for completion, and its ReplicaSet is scaled down.
func TestExperimentFailedAnalysis(t *testing.T) {
	s := newExperimentTest(t)
	const name = "failed-analysis"
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "fail", "fail", "exit 1", "") +
			experiment(name, `
scaleDownDelaySeconds: 0
analyses:
- name: check
  templateName: fail`,
				experimentTemplate(name, "pod", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "phase Failed", experimentPhase(rov1.AnalysisPhaseFailed))
	ex := s.GetExperimentByName(name)
	status := analysisRunStatus(ex, "check")
	assert.Equal(t, rov1.AnalysisPhaseFailed, status.Phase)
	assert.NotEmpty(t, status.Message)
	assert.Equal(t, status.Message, ex.Status.Message)
	runs := s.GetExperimentAnalysisRuns(ex)
	if assert.Len(t, runs, 1) {
		assert.Equal(t, rov1.AnalysisPhaseFailed, runs[0].Status.Phase)
		assert.Equal(t, runs[0].Status.Message, status.Message)
	}
	w.WaitFor("the ReplicaSet to be scaled down", func(w *fixtures.When) bool {
		rs := templateReplicaSet(s, ex, "pod")
		return rs != nil && *rs.Spec.Replicas == 0
	})
}

// TestExperimentReplicaSetRecreated deletes the ReplicaSet of one of the two
// templates of a running Experiment. The controller creates it again and the
// Experiment gets back to Running; the other ReplicaSet is left as it is.
func TestExperimentReplicaSetRecreated(t *testing.T) {
	s := newExperimentTest(t)
	const name = "recreated"
	g := s.Given()
	g.ApplyManifests(experiment(name, "",
		experimentTemplate(name, "a", "", ""),
		experimentTemplate(name, "b", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	ex := s.GetExperimentByName(name)
	oldA, oldB := s.GetReplicaSetFromExperiment(ex, "a"), s.GetReplicaSetFromExperiment(ex, "b")

	w.DeleteObject("replicaset", oldA.Name).
		WaitFor("a new ReplicaSet for the template, with its pod available", func(w *fixtures.When) bool {
			rs := templateReplicaSet(s, ex, "a")
			return rs != nil && rs.UID != oldA.UID && rs.Status.AvailableReplicas == 1
		}).
		WaitForExperiment(name, "phase Running, both templates Running", func(ex *rov1.Experiment) bool {
			return ex.Status.Phase == rov1.AnalysisPhaseRunning &&
				templateStatus(ex, "a").Status == rov1.TemplateStatusRunning &&
				templateStatus(ex, "b").Status == rov1.TemplateStatusRunning
		})
	assert.Equal(t, oldA.Name, s.GetReplicaSetFromExperiment(ex, "a").Name)
	assert.Equal(t, oldB.UID, s.GetReplicaSetFromExperiment(ex, "b").UID, "the ReplicaSet that was not deleted was replaced too")
}

// TestExperimentAdoptsAnalysisRun: the AnalysisRun the Experiment is about to
// create exists already, as it does when the controller created it and then
// failed to write that into the Experiment's status. The controller takes
// the run that exists and does not start a second one.
func TestExperimentAdoptsAnalysisRun(t *testing.T) {
	s := newExperimentTest(t)
	const name = "adopts"
	g := s.Given()
	// minReadySeconds keeps the Experiment from being available, and so from
	// creating the run itself, until the test has created it.
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "slow", "slow", "sleep 45", "") +
			experiment(name, `
analyses:
- name: check
  templateName: slow`,
				experimentTemplate(name, "pod", "minReadySeconds: 15", "")))
	ex := s.GetExperimentByName(name)
	g.ApplyManifests(fmt.Sprintf(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisRun
metadata:
  name: %[1]s-check
  ownerReferences:
  - apiVersion: argoproj.io/v1alpha1
    kind: Experiment
    name: %[1]s
    uid: %[2]s
    controller: true
    blockOwnerDeletion: true
spec:%[3]s
`, name, ex.UID, jobMetrics("slow", "sleep 45")))
	existing := s.GetExperimentAnalysisRuns(ex)
	require.Len(t, existing, 1)
	require.Nil(t, s.GetExperimentByName(name).Status.AvailableAt,
		"the experiment was available before the test had created the AnalysisRun: the controller may have created it")

	g.When().WaitForExperiment(name, "an AnalysisRun is recorded", func(ex *rov1.Experiment) bool {
		return analysisRunStatus(ex, "check").AnalysisRun != ""
	})
	ex = s.GetExperimentByName(name)
	assert.Equal(t, name+"-check", analysisRunStatus(ex, "check").AnalysisRun)
	runs := s.GetExperimentAnalysisRuns(ex)
	if assert.Len(t, runs, 1, "the controller started a run of its own") {
		assert.Equal(t, existing[0].UID, runs[0].UID)
	}
}

// TestExperimentAnalysisRunMissingFromCache: the Experiment's status names an
// AnalysisRun that the controller's cache does not have, as it is when the
// cache is behind. The controller has to ask the API server before it calls
// the run lost: the Experiment follows the run, here to Successful.
//
// The test takes the run out of the cache by giving it the instance ID of
// another controller. Nothing reconciles the run after that, so the test
// also writes its result.
func TestExperimentAnalysisRunMissingFromCache(t *testing.T) {
	s := newExperimentTest(t)
	const name = "cache-miss"
	g := s.Given()
	g.ApplyManifests(
		jobTemplate("AnalysisTemplate", "long", "long", "sleep 600", "") +
			experiment(name, `
analyses:
- name: check
  templateName: long
  requiredForCompletion: true`,
				experimentTemplate(name, "pod", "", "")))
	w := g.When()

	w.WaitForExperiment(name, "the analysis is running", func(ex *rov1.Experiment) bool {
		return analysisRunStatus(ex, "check").Phase == rov1.AnalysisPhaseRunning
	})
	run := analysisRunStatus(s.GetExperimentByName(name), "check").AnalysisRun
	w.UpdateResource(rov1.AnalysisRunGVR, run, func(un *unstructured.Unstructured) error {
		labels := un.GetLabels()
		if labels == nil {
			labels = map[string]string{}
		}
		labels[rov1.LabelKeyControllerInstanceID] = "another-controller"
		un.SetLabels(labels)
		return unstructured.SetNestedField(un.Object, string(rov1.AnalysisPhaseSuccessful), "status", "phase")
	})

	// The controller has no reason to look at the Experiment again once the
	// run is out of its cache, and it may still have had the run in its cache
	// the first time it looked. So give it a reason until it has acted.
	pokes := 0
	w.WaitFor("the Experiment to come to an end", func(w *fixtures.When) bool {
		if w.GetExperimentByName(name).Status.Phase.Completed() {
			return true
		}
		pokeExperiment(w, name, &pokes)
		return false
	})
	ex := s.GetExperimentByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, ex.Status.Phase)
	status := analysisRunStatus(ex, "check")
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, status.Phase)
	assert.Empty(t, status.Message)
	assert.Equal(t, run, status.AnalysisRun)
}

// hideReplicaSetFromCache takes the ReplicaSet of the template "pod" of a
// running Experiment out of the controller's cache, as it is when the cache
// is behind: the controller only caches ReplicaSets that carry the pod
// template hash label, so the test removes it. The pods are not affected.
func hideReplicaSetFromCache(s *fixtures.Test, w *fixtures.When, name string) *appsv1.ReplicaSet {
	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	rs := s.GetReplicaSetFromExperiment(s.GetExperimentByName(name), "pod")
	w.UpdateResource(appsv1.SchemeGroupVersion.WithResource("replicasets"), rs.Name, func(un *unstructured.Unstructured) error {
		labels := un.GetLabels()
		delete(labels, rov1.DefaultRolloutUniqueLabelKey)
		un.SetLabels(labels)
		return nil
	})
	return rs
}

// pokeExperiment gives the controller a reason to reconcile the Experiment:
// it changes an annotation.
func pokeExperiment(w *fixtures.When, name string, count *int) {
	*count++
	w.PatchExperiment(name, fmt.Sprintf(`{"metadata":{"annotations":{"e2e.argoproj.io/poke":"%d"}}}`, *count))
}

// TestExperimentReplicaSetMissingFromCache: the ReplicaSet of a template
// exists and the controller's cache does not have it. The controller's
// attempt to create it is refused because it exists; the controller then has
// to ask the API server and find that the ReplicaSet is its own. The
// Experiment goes on running with it.
func TestExperimentReplicaSetMissingFromCache(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "rs-cache-miss"
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "", "")))
	w := g.When()
	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning)).
		WaitForControllerQuiet(2 * time.Second)
	before := len(s.ControllerWrites())
	rs := hideReplicaSetFromCache(s, w, name)

	// The sign that the controller reconciled without the ReplicaSet in its
	// cache: it tried to create it, and was told that it exists.
	pokes := 0
	w.WaitFor("the controller to try to create the ReplicaSet again", func(w *fixtures.When) bool {
		for _, call := range s.ControllerWrites()[before:] {
			if call.Verb == "create" && call.Resource == "replicasets" && call.Status == http.StatusConflict {
				return true
			}
		}
		pokeExperiment(w, name, &pokes)
		return false
	}).WaitForControllerQuiet(2 * time.Second)

	ex := s.GetExperimentByName(name)
	assert.Equal(t, rov1.AnalysisPhaseRunning, ex.Status.Phase)
	ts := templateStatus(ex, "pod")
	assert.Equal(t, rov1.TemplateStatusRunning, ts.Status)
	assert.Empty(t, ts.Message)
	assert.EqualValues(t, 1, ts.AvailableReplicas)
	owned := s.GetExperimentReplicaSets(ex)
	if assert.Len(t, owned, 1) {
		assert.Equal(t, rs.UID, owned[0].UID)
		assert.NotContains(t, owned[0].Labels, rov1.DefaultRolloutUniqueLabelKey, "the ReplicaSet was in the controller's cache after all")
	}
}

// TestExperimentReplicaSetMissingFromCacheGetError is
// TestExperimentReplicaSetMissingFromCache, except that the API server also
// refuses the read. The template and the Experiment are in Error, and the
// message has the reason.
func TestExperimentReplicaSetMissingFromCacheGetError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newExperimentTest(t)
	const name = "rs-cache-miss-error"
	g := s.Given()
	g.ApplyManifests(experiment(name, "", experimentTemplate(name, "pod", "", "")))
	w := g.When()
	w.WaitForExperiment(name, "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "get", Resource: "replicasets", Status: http.StatusInternalServerError})
	hideReplicaSetFromCache(s, w, name)

	pokes := 0
	w.WaitFor("the template to be in Error", func(w *fixtures.When) bool {
		if templateStatus(w.GetExperimentByName(name), "pod").Status == rov1.TemplateStatusError {
			return true
		}
		pokeExperiment(w, name, &pokes)
		return false
	})
	ex := s.GetExperimentByName(name)
	assert.GreaterOrEqual(t, failures.Hits(), 1, "the fault was never hit: the test has shown nothing")
	ts := templateStatus(ex, "pod")
	assert.Contains(t, ts.Message, "Failed to create ReplicaSet for template 'pod'")
	assert.Contains(t, ts.Message, "injected by the e2e test")
	assert.Equal(t, rov1.AnalysisPhaseError, ex.Status.Phase)
}

// TestExperimentReplicaSetNameCollision: two Experiments want a ReplicaSet of
// the same name, because the name is that of the experiment, a dash, and that
// of the template: "collide" with the template "a-b", and "collide-a" with
// the template "b". The one that comes second has to get a ReplicaSet of its
// own all the same, and the first one has to keep its.
func TestExperimentReplicaSetNameCollision(t *testing.T) {
	s := newExperimentTest(t)
	g := s.Given()
	g.ApplyManifests(experiment("collide", "", experimentTemplate("collide", "a-b", "", "")))
	w := g.When()
	w.WaitForExperiment("collide", "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	first := s.GetExperimentByName("collide")
	firstRS := s.GetReplicaSetFromExperiment(first, "a-b")
	require.Equal(t, "collide-a-b", firstRS.Name)

	g.ApplyManifests(experiment("collide-a", "", experimentTemplate("collide-a", "b", "", "")))
	w.WaitForExperiment("collide-a", "phase Running", experimentPhase(rov1.AnalysisPhaseRunning))
	second := s.GetExperimentByName("collide-a")
	secondRS := s.GetReplicaSetFromExperiment(second, "b")
	assert.NotEqual(t, firstRS.Name, secondRS.Name)
	assert.Equal(t, firstRS.UID, s.GetReplicaSetFromExperiment(first, "a-b").UID)
	assert.Equal(t, rov1.AnalysisPhaseRunning, s.GetExperimentByName("collide").Status.Phase)
}
