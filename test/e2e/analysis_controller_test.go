//go:build e2e
// +build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jobprovider "github.com/argoproj/argo-rollouts/metricproviders/job"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
)

// These tests are about the analysis controller on its own: an AnalysisRun
// that no Rollout and no Experiment made. Most of them measure with a `web`
// metric against an HTTP server inside the test, which says what each
// measurement finds; no pod is needed for that. What they stand for among
// the unit tests of the analysis package is in test/migration-ledger.yaml.

// analysisRun is an AnalysisRun manifest. spec is the YAML of its spec.
// topLevel is more YAML for the object itself, such as a status: the
// AnalysisRun has no status subresource, so a run can be created with one.
func analysisRun(name, spec string, topLevel ...string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: AnalysisRun
metadata:
  name: %s
spec:%s
%s
`, name, indentLines(spec, 2), strings.Join(topLevel, "\n"))
}

// webMetric is one entry for spec.metrics: a `web` metric that requests the
// URL. fields are more fields of the metric, such as count and interval.
func webMetric(name, url, fields string) string {
	return fmt.Sprintf(`
- name: %s%s
  provider:
    web:
      url: %q`, name, indentLines(fields, 2), url)
}

// passCondition makes a measurement of a metricServer Successful when the
// answer is "pass" and Failed otherwise.
const passCondition = `successCondition: result == "pass"`

// jobMetric is one entry for spec.metrics: a Job that runs the shell script
// once.
func jobMetric(name, script string) string {
	return fmt.Sprintf(`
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
              command: [sh, -c, %q]`, name, script)
}

// secretArgument is one entry for spec.args: an argument whose value is a
// key of a Secret. fields are more fields of the reference.
func secretArgument(name, secret, key, fields string) string {
	return fmt.Sprintf(`
- name: %s
  valueFrom:
    secretKeyRef:
      name: %s
      key: %s%s`, name, secret, key, indentLines(fields, 6))
}

// secretManifest is a Secret with one key.
func secretManifest(name, key, value string) string {
	return fmt.Sprintf(`
---
apiVersion: v1
kind: Secret
metadata:
  name: %s
stringData:
  %s: %q
`, name, key, value)
}

// metricServer is an HTTP server inside the test for `web` metrics to
// measure. The controller of the e2e tests runs on the host of the tests,
// inside the test binary or as a process next to it, so it reaches the
// server.
//
// Each request is answered with the next of the replies, and with the last
// one again when they are used up; with no replies, with "pass". The reply
// "error" is an answer with status 500, which the provider takes for a
// measurement that could not be made.
type metricServer struct {
	*httptest.Server
	mu      sync.Mutex
	replies []string
	paths   []string
}

func newMetricServer(t *testing.T, replies ...string) *metricServer {
	m := &metricServer{replies: replies}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		reply := "pass"
		if len(m.replies) > 0 {
			reply = m.replies[min(len(m.paths), len(m.replies)-1)]
		}
		m.paths = append(m.paths, r.URL.Path)
		m.mu.Unlock()
		if reply == "error" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(reply))
	}))
	t.Cleanup(m.Close)
	return m
}

// Requests is how many requests the server has answered.
func (m *metricServer) Requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.paths)
}

// Paths are the paths of the requests the server has answered, in order.
func (m *metricServer) Paths() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.paths...)
}

func analysisRunPhase(phase rov1.AnalysisPhase) func(run *rov1.AnalysisRun) bool {
	return func(run *rov1.AnalysisRun) bool { return run.Status.Phase == phase }
}

func analysisRunCompleted(run *rov1.AnalysisRun) bool {
	return run.Status.Phase.Completed()
}

// metricResult returns what the run's status has for the metric, or an empty
// result.
func metricResult(run *rov1.AnalysisRun, metric string) rov1.MetricResult {
	if result := analysisutil.GetResult(run, metric); result != nil {
		return *result
	}
	return rov1.MetricResult{}
}

func measurementPhases(result rov1.MetricResult) []rov1.AnalysisPhase {
	var phases []rov1.AnalysisPhase
	for _, m := range result.Measurements {
		phases = append(phases, m.Phase)
	}
	return phases
}

// statusJSON is the status of the run as the API server has it.
func statusJSON(t *testing.T, run *rov1.AnalysisRun) string {
	t.Helper()
	status, err := json.Marshal(run.Status)
	require.NoError(t, err)
	return string(status)
}

// pokeAnalysisRun gives the controller a reason to reconcile the run: it
// changes an annotation.
func pokeAnalysisRun(w *fixtures.When, name string, count *int) {
	*count++
	w.PatchAnalysisRun(name, fmt.Sprintf(`{"metadata":{"annotations":{"e2e.argoproj.io/poke":"%d"}}}`, *count))
}

// completedStatus is a status for an AnalysisRun that is created as one that
// ended that long ago.
func completedStatus(phase rov1.AnalysisPhase, ago time.Duration) string {
	at := time.Now().Add(-ago).UTC().Format(time.RFC3339)
	return fmt.Sprintf("status:\n  phase: %s\n  startedAt: %q\n  completedAt: %q", phase, at, at)
}

// TestAnalysisRunMeasures: a metric is measured as often as its count says,
// a failed measurement within the failure limit does not fail it, and the
// status keeps the count of each result.
//
// The interval is two seconds and not one to leave room: the controller
// takes the next measurement from the run as its cache has it, and a cache
// that is a whole interval behind makes it measure the same one again.
func TestAnalysisRunMeasures(t *testing.T) {
	s := fixtures.New(t)
	const name = "measures"
	server := newMetricServer(t, "pass", "fail", "pass")
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, `
count: 3
interval: 2s
failureLimit: 1
`+passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase)
	assert.Empty(t, run.Status.Message)
	assert.NotNil(t, run.Status.StartedAt)
	assert.NotNil(t, run.Status.CompletedAt)
	assert.Equal(t, rov1.RunSummary{Count: 1, Successful: 1}, run.Status.RunSummary)

	result := metricResult(run, "check")
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, result.Phase)
	assert.Equal(t, []rov1.AnalysisPhase{rov1.AnalysisPhaseSuccessful, rov1.AnalysisPhaseFailed, rov1.AnalysisPhaseSuccessful}, measurementPhases(result))
	assert.EqualValues(t, 3, result.Count)
	assert.EqualValues(t, 2, result.Successful)
	assert.EqualValues(t, 1, result.Failed)
	assert.EqualValues(t, 1, result.ConsecutiveSuccess, "the failed measurement in between starts the count again")
	assert.False(t, result.DryRun)
	if len(result.Measurements) == 3 {
		assert.Equal(t, "fail", result.Measurements[1].Value)
		assert.NotNil(t, result.Measurements[2].FinishedAt)
	}
	assert.Equal(t, 3, server.Requests())

	// The controller says what happened in events, after the fact.
	w.WaitFor("the events of the metric and of the run", func(w *fixtures.When) bool {
		reasons := strings.Join(w.AnalysisRunEventReasons(run), " ")
		return strings.Contains(reasons, "MetricSuccessful") && strings.Contains(reasons, "AnalysisRunSuccessful")
	})
}

// TestAnalysisRunErrorMeasurementIsRetried: a measurement that could not be
// made is not a result. It is tried again, it does not count towards the
// count of the metric, and a result after it sets the count of consecutive
// errors back.
func TestAnalysisRunErrorMeasurementIsRetried(t *testing.T) {
	s := fixtures.New(t)
	const name = "error-retried"
	server := newMetricServer(t, "error", "pass")
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "a first measurement, in Error", func(run *rov1.AnalysisRun) bool {
		return len(metricResult(run, "check").Measurements) == 1
	})
	run := s.GetAnalysisRunByName(name)
	result := metricResult(run, "check")
	require.Len(t, result.Measurements, 1)
	assert.Equal(t, rov1.AnalysisPhaseError, result.Measurements[0].Phase)
	assert.Contains(t, result.Measurements[0].Message, "received non 2xx response code: 500")
	assert.EqualValues(t, 1, result.ConsecutiveError)
	assert.Equal(t, rov1.AnalysisPhaseRunning, run.Status.Phase, "one error is within the default limit of consecutive errors")

	// The retry comes after ten seconds.
	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run = s.GetAnalysisRunByName(name)
	result = metricResult(run, "check")
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase)
	assert.Equal(t, []rov1.AnalysisPhase{rov1.AnalysisPhaseError, rov1.AnalysisPhaseSuccessful}, measurementPhases(result))
	assert.EqualValues(t, 1, result.Count)
	assert.EqualValues(t, 1, result.Error)
	assert.EqualValues(t, 0, result.ConsecutiveError)
	assert.Equal(t, 2, server.Requests())
}

// TestAnalysisRunRefused: runs that the controller cannot start. Each ends
// in Error with a message that says why, and nothing is measured: none has a
// result, and the server that five of the eight would measure gets no
// request.
func TestAnalysisRunRefused(t *testing.T) {
	s := fixtures.New(t)
	server := newMetricServer(t)
	unlabelled := s.CreateSharedSecret("unlabelled", nil, map[string]string{"value": "x"})
	metrics := "\nmetrics:" + webMetric("check", server.URL, "")

	cases := []struct{ name, spec, message string }{
		{
			name:    "no-provider",
			spec:    "metrics:\n- name: check\n  provider: {}",
			message: "Analysis spec invalid: metrics[0]: no provider specified",
		},
		{
			name:    "placeholder-without-argument",
			spec:    "metrics:" + webMetric("check", "http://{{args.host}}/", ""),
			message: "Unable to resolve metric arguments: failed to resolve {{args.host}}",
		},
		{
			name:    "argument-without-value",
			spec:    "args:\n- name: host\nmetrics:" + webMetric("check", "http://{{args.host}}/", ""),
			message: `Unable to resolve metric arguments: argument "host" was not supplied`,
		},
		{
			name:    "dry-run-rule-matches-nothing",
			spec:    "dryRun:\n- metricName: other" + metrics,
			message: "Analysis spec invalid: dryRun[0]: Rule didn't match any metric name(s)",
		},
		{
			name:    "retention-rule-matches-nothing",
			spec:    "measurementRetention:\n- metricName: other\n  limit: 2" + metrics,
			message: "Analysis spec invalid: measurementRetention[0]: Rule didn't match any metric name(s)",
		},
		{
			name:    "secret-missing",
			spec:    "args:" + secretArgument("token", "no-such-secret", "value", "") + metrics,
			message: "Unable to resolve metric arguments: secret no-such-secret not found in namespace " + s.Namespace(),
		},
		{
			name:    "key-missing",
			spec:    "args:" + secretArgument("token", "token", "no-such-key", "") + metrics,
			message: "Unable to resolve metric arguments: key 'no-such-key' does not exist in secret 'token'",
		},
		{
			// A Secret in the namespace for shared Secrets is only read when
			// it carries the label that offers it to AnalysisRuns.
			name: "shared-secret-without-label",
			spec: "args:" + secretArgument("token", unlabelled, "value", "sharedSecret: true") + metrics,
			message: fmt.Sprintf(`Unable to resolve metric arguments: failed to resolve analysis argument "token": secret %q in shared secret namespace %q is not labeled for use by AnalysisRuns`,
				unlabelled, fixtures.SharedSecretNamespace),
		},
	}

	manifests := secretManifest("token", "value", "x")
	for _, c := range cases {
		manifests += analysisRun(c.name, c.spec)
	}
	g := s.Given()
	g.ApplyManifests(manifests)
	w := g.When()
	for _, c := range cases {
		w.WaitForAnalysisRun(c.name, "completed", analysisRunCompleted)
		run := s.GetAnalysisRunByName(c.name)
		assert.Equal(t, rov1.AnalysisPhaseError, run.Status.Phase, c.name)
		assert.Equal(t, c.message, run.Status.Message, c.name)
		assert.Empty(t, run.Status.MetricResults, c.name)
	}
	assert.Zero(t, server.Requests(), "a run that was refused was measured")
}

// TestAnalysisRunProviderCannotBeBuilt: the metric is one the controller
// cannot make a provider for. That is the error of a measurement, with what
// the provider's constructor said as its message: it counts towards the
// limit of consecutive errors like any other, and past the limit the metric
// and the run are in Error.
func TestAnalysisRunProviderCannotBeBuilt(t *testing.T) {
	s := fixtures.New(t)
	server := newMetricServer(t)
	const badPath, badAuth, retried = "bad-json-path", "bad-oauth2", "retried"
	g := s.Given()
	g.ApplyManifests(
		analysisRun(badPath, "metrics:"+webMetric("check", server.URL, "consecutiveErrorLimit: 0")+`
      jsonPath: "{"`) +
			analysisRun(badAuth, "metrics:"+webMetric("check", server.URL, "consecutiveErrorLimit: 0")+`
      authentication:
        oauth2:
          tokenUrl: http://127.0.0.1:1/token`) +
			// With the default limit the first error is not the end.
			analysisRun(retried, "metrics:"+webMetric("check", server.URL, "")+`
      jsonPath: "{"`))
	w := g.When()

	for name, reason := range map[string]string{
		badPath: "unclosed action",
		badAuth: "missing mandatory parameter in metric for OAuth2 setup",
	} {
		w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
		run := s.GetAnalysisRunByName(name)
		assert.Equal(t, rov1.AnalysisPhaseError, run.Status.Phase, name)
		assert.Equal(t, fmt.Sprintf(`Metric "check" assessed Error due to consecutiveErrors (1) > consecutiveErrorLimit (0): "Error Message: %s"`, reason), run.Status.Message, name)
		assert.Equal(t, rov1.RunSummary{Count: 1, Error: 1}, run.Status.RunSummary, name)
		assert.NotNil(t, run.Status.CompletedAt, name)
		result := metricResult(run, "check")
		assert.Equal(t, rov1.AnalysisPhaseError, result.Phase, name)
		assert.Equal(t, reason, result.Message, name)
		assert.EqualValues(t, 1, result.Error, name)
		assert.EqualValues(t, 0, result.Count, name)
		if assert.Len(t, result.Measurements, 1, name) {
			assert.Equal(t, rov1.AnalysisPhaseError, result.Measurements[0].Phase, name)
			assert.Equal(t, reason, result.Measurements[0].Message, name)
			assert.NotNil(t, result.Measurements[0].StartedAt, name)
			assert.NotNil(t, result.Measurements[0].FinishedAt, name)
		}
	}

	w.WaitForAnalysisRun(retried, "a first measurement", func(run *rov1.AnalysisRun) bool {
		return len(metricResult(run, "check").Measurements) > 0
	})
	run := s.GetAnalysisRunByName(retried)
	result := metricResult(run, "check")
	assert.Equal(t, rov1.AnalysisPhaseRunning, run.Status.Phase)
	assert.Equal(t, rov1.AnalysisPhaseRunning, result.Phase)
	assert.Equal(t, rov1.AnalysisPhaseError, result.Measurements[0].Phase)
	assert.Equal(t, "unclosed action", result.Measurements[0].Message)

	assert.Zero(t, server.Requests(), "a provider that could not be built made a request")

	bad := s.GetAnalysisRunByName(badPath)
	w.WaitFor("the events of the metric and of the run", func(w *fixtures.When) bool {
		reasons := strings.Join(w.AnalysisRunEventReasons(bad), " ")
		return strings.Contains(reasons, "MetricError") && strings.Contains(reasons, "AnalysisRunError")
	})
}

// TestAnalysisRunFailedMetricEndsTheOther: when one metric of a run fails,
// the run is over. The measurement of another metric that is still under way
// is ended, here by deleting its Job, and the run takes the worst of the two
// results.
func TestAnalysisRunFailedMetricEndsTheOther(t *testing.T) {
	s := fixtures.New(t)
	const name = "failed-ends-other"
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+jobMetric("sleeps", "sleep 600")+jobMetric("fails", "exit 1")))
	w := g.When()

	// The Job of the measurement that is under way, to look for later.
	w.WaitForAnalysisRun(name, "a measurement of each metric", func(run *rov1.AnalysisRun) bool {
		return len(metricResult(run, "sleeps").Measurements) == 1 && len(metricResult(run, "fails").Measurements) == 1
	})
	sleepsJob := metricResult(s.GetAnalysisRunByName(name), "sleeps").Measurements[0].Metadata[jobprovider.JobNameKey]
	require.NotEmpty(t, sleepsJob)

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseFailed, run.Status.Phase)
	assert.Equal(t, `Metric "fails" assessed Failed due to failed (1) > failureLimit (0)`, run.Status.Message)
	assert.Equal(t, rov1.RunSummary{Count: 2, Failed: 1, Inconclusive: 1}, run.Status.RunSummary)

	fails := metricResult(run, "fails")
	assert.Equal(t, rov1.AnalysisPhaseFailed, fails.Phase)
	assert.Equal(t, []rov1.AnalysisPhase{rov1.AnalysisPhaseFailed}, measurementPhases(fails))

	sleeps := metricResult(run, "sleeps")
	assert.Equal(t, rov1.AnalysisPhaseInconclusive, sleeps.Phase)
	if assert.Len(t, sleeps.Measurements, 1) {
		assert.Equal(t, rov1.AnalysisPhaseInconclusive, sleeps.Measurements[0].Phase)
		assert.Equal(t, "Metric Terminated", sleeps.Measurements[0].Message)
		assert.NotNil(t, sleeps.Measurements[0].FinishedAt)
	}
	w.WaitFor("the Job of the ended measurement to be gone", func(w *fixtures.When) bool {
		job := w.FindJob(sleepsJob)
		return job == nil || job.DeletionTimestamp != nil
	})
}

// TestAnalysisRunTerminatedBeforeFirstMeasurement: a run that is told to
// stop before it has measured anything ends Successful, says that it was
// terminated, and never measures.
func TestAnalysisRunTerminatedBeforeFirstMeasurement(t *testing.T) {
	s := fixtures.New(t)
	const name = "terminated-early"
	server := newMetricServer(t)
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, "initialDelay: 1h")))
	w := g.When()

	w.WaitForAnalysisRun(name, "phase Running", analysisRunPhase(rov1.AnalysisPhaseRunning))
	run := s.GetAnalysisRunByName(name)
	assert.NotNil(t, run.Status.StartedAt)
	assert.Empty(t, run.Status.MetricResults)

	w.PatchAnalysisRun(name, `{"spec":{"terminate":true}}`).
		WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run = s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase)
	assert.Equal(t, "Run Terminated", run.Status.Message)
	assert.NotNil(t, run.Status.CompletedAt)
	assert.Empty(t, run.Status.MetricResults)
	assert.Zero(t, server.Requests())
}

// TestAnalysisRunTTL: the controller deletes a run that has been over for
// longer than its ttlStrategy allows, and no other. The runs are created as
// runs that ended an hour ago.
func TestAnalysisRunTTL(t *testing.T) {
	s := fixtures.New(t)
	server := newMetricServer(t)
	metrics := "\nmetrics:" + webMetric("check", server.URL, "")
	hourAgo := func(phase rov1.AnalysisPhase) string { return completedStatus(phase, time.Hour) }

	// The ones that have to stay come first, so that the controller has them
	// before the ones it deletes.
	kept := map[string]string{
		"no-ttl":            analysisRun("no-ttl", strings.TrimPrefix(metrics, "\n"), hourAgo(rov1.AnalysisPhaseSuccessful)),
		"ttl-not-over":      analysisRun("ttl-not-over", "ttlStrategy:\n  secondsAfterCompletion: 86400"+metrics, hourAgo(rov1.AnalysisPhaseSuccessful)),
		"ttl-of-other-kind": analysisRun("ttl-of-other-kind", "ttlStrategy:\n  secondsAfterFailure: 1"+metrics, hourAgo(rov1.AnalysisPhaseSuccessful)),
		"ttl-of-its-kind":   analysisRun("ttl-of-its-kind", "ttlStrategy:\n  secondsAfterCompletion: 1\n  secondsAfterSuccess: 86400"+metrics, hourAgo(rov1.AnalysisPhaseSuccessful)),
	}
	g := s.Given()
	for _, manifest := range kept {
		g.ApplyManifests(manifest)
	}
	g.ApplyManifests(
		analysisRun("over", "ttlStrategy:\n  secondsAfterCompletion: 1"+metrics, hourAgo(rov1.AnalysisPhaseSuccessful)) +
			analysisRun("failed-over", "ttlStrategy:\n  secondsAfterFailure: 1\n  secondsAfterCompletion: 86400"+metrics, hourAgo(rov1.AnalysisPhaseFailed)) +
			analysisRun("error-over", "ttlStrategy:\n  secondsAfterCompletion: 1\n  secondsAfterSuccess: 86400\n  secondsAfterFailure: 86400"+metrics, hourAgo(rov1.AnalysisPhaseError)))
	w := g.When()
	w.WaitForAnalysisRunGone("over").
		WaitForAnalysisRunGone("failed-over").
		WaitForAnalysisRunGone("error-over")

	// Give the controller every reason to look at the ones that stay once
	// more, and then one more run to delete: when that one is gone, the
	// controller has been through what came before it.
	pokes := 0
	for name := range kept {
		pokeAnalysisRun(w, name, &pokes)
	}
	g.ApplyManifests(analysisRun("over-later", "ttlStrategy:\n  secondsAfterCompletion: 1"+metrics, hourAgo(rov1.AnalysisPhaseSuccessful)))
	w.WaitForAnalysisRunGone("over-later")
	for name := range kept {
		assert.NotNil(t, s.FindAnalysisRun(name), "%s was deleted", name)
	}
	assert.Zero(t, server.Requests(), "a run that was over was measured")
}

// TestAnalysisRunTTLDeleteError: the API server refuses the deletion of a
// run whose time is up. The controller tried, and the run goes the next time
// the controller looks at it and the deletion works.
func TestAnalysisRunTTLDeleteError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "over"
	server := newMetricServer(t)
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "delete", Resource: "analysisruns", Status: http.StatusInternalServerError})
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "ttlStrategy:\n  secondsAfterCompletion: 1\nmetrics:"+webMetric("check", server.URL, ""),
		completedStatus(rov1.AnalysisPhaseSuccessful, time.Hour)))
	w := g.When()

	// While the fault is there the run cannot go, whatever the controller
	// does: what shows the controller at work is that it tried.
	w.WaitFor("the controller to try the deletion", func(w *fixtures.When) bool { return failures.Hits() >= 1 })

	failures.Remove()
	pokes := 0
	pokeAnalysisRun(w, name, &pokes)
	w.WaitForAnalysisRunGone(name)
}

// TestAnalysisRunMarkedForDeletion: the controller leaves a run alone that
// is marked for deletion. A finalizer keeps the run around; from the moment
// it is deleted the controller takes no more measurements and does not write
// to it.
func TestAnalysisRunMarkedForDeletion(t *testing.T) {
	s := fixtures.New(t)
	const name = "deleting"
	server := newMetricServer(t)
	g := s.Given()
	g.ReleaseAnalysisRunOnCleanup(name)
	g.ApplyManifests(strings.Replace(
		// No count: the metric is measured every second until the run ends.
		analysisRun(name, "metrics:"+webMetric("check", server.URL, "interval: 1s")),
		"  name: "+name, "  name: "+name+"\n  finalizers: [e2e.argoproj.io/hold]", 1))
	w := g.When()

	w.WaitFor("two measurements", func(w *fixtures.When) bool { return server.Requests() >= 2 })
	require.Equal(t, []string{"e2e.argoproj.io/hold"}, s.GetAnalysisRunByName(name).Finalizers, "without the finalizer the run would just be gone")
	w.DeleteAnalysisRun(name).
		WaitForAnalysisRun(name, "marked for deletion", func(run *rov1.AnalysisRun) bool {
			return run.DeletionTimestamp != nil
		})

	// A measurement that was under way when the run was deleted may still
	// arrive. After that there is none: with a measurement every second,
	// five seconds without one is the end of them.
	requests, since := server.Requests(), time.Now()
	w.WaitFor("the measurements to stop", func(w *fixtures.When) bool {
		if now := server.Requests(); now != requests {
			requests, since = now, time.Now()
		}
		return time.Since(since) > 5*time.Second
	})
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseRunning, run.Status.Phase)
	w.Sleep(3 * time.Second)
	after := s.GetAnalysisRunByName(name)
	assert.Equal(t, run.ResourceVersion, after.ResourceVersion, "the run was written to after it was marked for deletion")
	assert.Equal(t, requests, server.Requests())
}

// TestAnalysisRunSecretArguments: the value of an argument that comes from a
// Secret, of the run's namespace or of the namespace for shared Secrets,
// reaches the provider, and is in neither the spec nor the status of the
// run.
func TestAnalysisRunSecretArguments(t *testing.T) {
	s := fixtures.New(t)
	const name = "secret-arguments"
	const own, shared = "OWN-o3kW9", "SHARED-x7Pq2"
	server := newMetricServer(t)
	sharedSecret := s.CreateSharedSecret("offered", map[string]string{"argo-rollouts.argoproj.io/shared-secret": "true"}, map[string]string{"value": shared})
	g := s.Given()
	g.ApplyManifests(secretManifest("token", "value", own) +
		analysisRun(name, "args:"+
			secretArgument("own", "token", "value", "")+
			secretArgument("shared", sharedSecret, "value", "sharedSecret: true")+
			"\nmetrics:"+webMetric("check", server.URL+"/{{args.own}}/{{args.shared}}", passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase, run.Status.Message)
	assert.Equal(t, []string{"/" + own + "/" + shared}, server.Paths())

	object, err := json.Marshal(run)
	require.NoError(t, err)
	assert.NotContains(t, string(object), own)
	assert.NotContains(t, string(object), shared)
	for _, arg := range run.Spec.Args {
		assert.Nil(t, arg.Value, "argument %s", arg.Name)
	}
}

// TestAnalysisRunSecretNotInMessages: the error of a measurement names the
// URL that was requested, and the URL has the value of a Secret in it. What
// is written to the status has the value blanked out, and the events about
// the run do not have it. The controller's log is not read here; the unit
// test TestSecretContentReferenceProviderError reads it.
func TestAnalysisRunSecretNotInMessages(t *testing.T) {
	s := fixtures.New(t)
	const name = "secret-in-url"
	const secret = "TOPSECRET-b1Zr8"
	g := s.Given()
	// Nothing listens on port 1.
	g.ApplyManifests(secretManifest("token", "value", secret) +
		analysisRun(name, "args:"+secretArgument("token", "token", "value", "")+
			"\nmetrics:"+webMetric("check", "http://127.0.0.1:1/{{args.token}}", "consecutiveErrorLimit: 0")))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseError, run.Status.Phase)
	result := metricResult(run, "check")
	if assert.Len(t, result.Measurements, 1) {
		assert.Contains(t, result.Measurements[0].Message, "http://127.0.0.1:1/*****")
	}
	assert.Contains(t, result.Message, "http://127.0.0.1:1/*****")
	assert.Contains(t, run.Status.Message, "http://127.0.0.1:1/*****")
	assert.NotContains(t, statusJSON(t, run), secret)

	// Nor do the events about the run have it. They come after the status;
	// the last of them is the one for the end of the run.
	w.WaitFor("the events of the metric and of the run", func(w *fixtures.When) bool {
		reasons := strings.Join(w.AnalysisRunEventReasons(run), " ")
		return strings.Contains(reasons, "MetricError") && strings.Contains(reasons, "AnalysisRunError")
	})
	for _, event := range s.AnalysisRunEvents(run) {
		assert.NotContains(t, event.Message, secret, "event %s", event.Reason)
	}
}

// TestAnalysisRunCompletedIsLeftAlone: the controller does not measure a run
// again that is over, and has nothing to write when it looks at it.
func TestAnalysisRunCompletedIsLeftAlone(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "completed"
	server := newMetricServer(t)
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "phase Successful", analysisRunPhase(rov1.AnalysisPhaseSuccessful))
	before := s.GetAnalysisRunByName(name)
	// The events of the run are writes of the controller too, and they come
	// after the status. Have both before the writes are counted.
	w.WaitFor("the events of the metric and of the run", func(w *fixtures.When) bool {
		reasons := strings.Join(w.AnalysisRunEventReasons(before), " ")
		return strings.Contains(reasons, "MetricSuccessful") && strings.Contains(reasons, "AnalysisRunSuccessful")
	}).WaitForControllerQuiet(3 * time.Second)
	// If none of the controller's writes was seen, seeing none from here on
	// would mean nothing.
	written := len(s.ControllerWrites())
	require.NotZero(t, written, "none of the controller's writes was recorded")

	// Nor would it mean anything if the controller did not look at the run
	// again. Its log says when it has.
	reconciles := func() int {
		n := 0
		for _, line := range s.ControllerLog() {
			if strings.Contains(line, "Reconciliation completed") && strings.Contains(line, "analysisrun="+name) {
				n++
			}
		}
		return n
	}
	reconciled := reconciles()
	require.NotZero(t, reconciled, "the controller's log has no reconcile of the run")
	pokes := 0
	pokeAnalysisRun(w, name, &pokes)
	w.WaitFor("the controller to reconcile the run again", func(w *fixtures.When) bool { return reconciles() > reconciled }).
		Then().
		ExpectNoControllerWritesSince(written, 3*time.Second)
	assert.Equal(t, before.Status, s.GetAnalysisRunByName(name).Status)
	assert.Equal(t, 1, server.Requests())
}

// TestAnalysisRunStatusWriteError: the write of the status after a
// measurement is refused once. The controller tries again and the run ends
// as it would have.
//
// The measurement is lost with the status that could not be written, so the
// controller measures again: the server sees two requests for a metric with
// a count of one. The test does not hold the controller to that.
func TestAnalysisRunStatusWriteError(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "status-write-error"
	server := newMetricServer(t)
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "patch", Resource: "analysisruns", Status: http.StatusInternalServerError, Times: 1})
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	assert.Equal(t, 1, failures.Hits(), "the fault was never hit: the test has shown nothing")
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase)
	result := metricResult(run, "check")
	assert.EqualValues(t, 1, result.Count)
	assert.Len(t, result.Measurements, 1)
	t.Logf("requests for one recorded measurement: %d", server.Requests())
}

// What follows are tests of what the controller should do and does not.
// They are skipped unless run by name; each has a plan for the fix.

// TestAnalysisRunRefusedExpires: a run that the controller refused is over,
// and its ttlStrategy applies to it: it is deleted when its time is up.
//
// The test does not say how. Today such a run has no completedAt, which is
// what the time to live is counted from; a fix may give it one, or count
// from something else.
func TestAnalysisRunRefusedExpires(t *testing.T) {
	fixtures.KnownFailure(t, "a run that the controller refuses gets no completedAt, so its ttlStrategy never applies (test/migration-reports/fix-plans/analysisrun-refused-run-never-expires.md)")
	s := fixtures.New(t)
	const name = "refused-expires"
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "ttlStrategy:\n  secondsAfterCompletion: 1\nmetrics:\n- name: check\n  provider: {}"))
	w := g.When()

	// Once this works the run may be gone before the test looks.
	w.WaitFor("the run to be refused, or gone", func(w *fixtures.When) bool {
		run := w.FindAnalysisRun(name)
		return run == nil || run.Status.Phase.Completed()
	})
	if run := s.FindAnalysisRun(name); run != nil {
		require.Equal(t, rov1.AnalysisPhaseError, run.Status.Phase)
		if run.Status.CompletedAt == nil {
			t.Log("the run is in Error and has no completedAt")
		}
	}
	// The time to live is counted in whole seconds and has to be exceeded.
	// Whether the controller comes back for the run on its own is the
	// subject of TestAnalysisRunDeletedWhenTTLPasses; here it is given a
	// reason.
	w.Sleep(2500 * time.Millisecond)
	pokes := 0
	if s.FindAnalysisRun(name) != nil {
		pokeAnalysisRun(w, name, &pokes)
	}
	w.WaitForAnalysisRunGone(name)
}

// TestAnalysisRunDeletedWhenTTLPasses: a run with a time to live is deleted
// when that time has passed, without anything else happening to it.
//
// Today the run goes at the next resync of the controller's informers, every
// 15 minutes by default. A run of this test that happens to span one passes.
func TestAnalysisRunDeletedWhenTTLPasses(t *testing.T) {
	fixtures.KnownFailure(t, "nothing brings the controller back to a run when its time to live has passed, before the next resync of its informers (test/migration-reports/fix-plans/analysisrun-not-deleted-when-ttl-passes.md)")
	s := fixtures.New(t)
	const name = "ttl-passes"
	server := newMetricServer(t)
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "ttlStrategy:\n  secondsAfterCompletion: 2\nmetrics:"+webMetric("check", server.URL, passCondition)))
	g.When().WaitForAnalysisRunGone(name)
	assert.Equal(t, 1, server.Requests())
}

// TestAnalysisRunSecretReadErrorIsRetried: the API server fails one read of
// the Secret that an argument comes from. That is not the end of the run:
// the controller reads again.
func TestAnalysisRunSecretReadErrorIsRetried(t *testing.T) {
	fixtures.KnownFailure(t, "one failed read of a Secret ends the run in Error (test/migration-reports/fix-plans/analysisrun-secret-read-error-ends-run.md)")
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const name = "secret-read-error"
	server := newMetricServer(t)
	failures := s.FailControllerCalls(fixtures.Fault{Verb: "get", Resource: "secrets", Name: "token", Status: http.StatusInternalServerError, Times: 1})
	g := s.Given()
	g.ApplyManifests(secretManifest("token", "value", "x") +
		analysisRun(name, "args:"+secretArgument("token", "token", "value", "")+
			"\nmetrics:"+webMetric("check", server.URL+"/{{args.token}}", passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	assert.Equal(t, 1, failures.Hits(), "the fault was never hit: the test has shown nothing")
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase, run.Status.Message)
	assert.Equal(t, []string{"/x"}, server.Paths())
}

// TestAnalysisRunSecretNotInMetricMetadata: a Prometheus metric keeps the
// query it ran in the status of the run. With the value of a Secret in the
// query, the status must not have that value.
func TestAnalysisRunSecretNotInMetricMetadata(t *testing.T) {
	fixtures.KnownFailure(t, "the query a Prometheus metric ran is stored in the status with the values of Secrets in it (test/migration-reports/fix-plans/analysisrun-secret-in-metric-metadata.md)")
	s := fixtures.New(t)
	const name = "secret-in-query"
	const secret = "TOPSECRET-q4Hn6"
	g := s.Given()
	// Nothing listens on port 1: the measurement is an error, and the
	// metadata of the metric is stored with the first measurement whatever
	// its result.
	g.ApplyManifests(secretManifest("token", "value", secret) +
		analysisRun(name, "args:"+secretArgument("token", "token", "value", "")+`
metrics:
- name: check
  consecutiveErrorLimit: 0
  provider:
    prometheus:
      address: http://127.0.0.1:1
      query: up{token="{{args.token}}"}`))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	require.Len(t, run.Status.MetricResults, 1)
	assert.NotContains(t, statusJSON(t, run), secret, "the status of the run has the value of the Secret")
}

// TestAnalysisRunDryRunWildcard: the API documents that a dryRun rule with
// the metric name "*" stands for all metrics. A run with that rule and a
// failing metric ends Successful, with the metric's result as a dry run.
func TestAnalysisRunDryRunWildcard(t *testing.T) {
	fixtures.KnownFailure(t, "the documented wildcard \"*\" of dryRun rules matches nothing (test/migration-reports/fix-plans/analysisrun-wildcard-rule-refused.md)")
	s := fixtures.New(t)
	const name = "dry-run-wildcard"
	server := newMetricServer(t, "fail")
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "dryRun:\n- metricName: \"*\"\nmetrics:"+webMetric("check", server.URL, passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	assert.Equal(t, rov1.AnalysisPhaseSuccessful, run.Status.Phase, run.Status.Message)
	result := metricResult(run, "check")
	assert.True(t, result.DryRun)
	assert.Equal(t, rov1.AnalysisPhaseFailed, result.Phase)
	if assert.NotNil(t, run.Status.DryRunSummary) {
		assert.Equal(t, rov1.RunSummary{Count: 1, Failed: 1}, *run.Status.DryRunSummary)
	}
}

// TestAnalysisRunConsecutiveSuccessLimitNotReached: a metric that has to
// succeed twice in a row, and has not when its count is reached, has failed.
// The run says so: in its message, and by counting the metric as failed.
func TestAnalysisRunConsecutiveSuccessLimitNotReached(t *testing.T) {
	fixtures.KnownFailure(t, "a run that fails by consecutiveSuccessLimit counts its metric as successful and has no message (test/migration-reports/fix-plans/analysisrun-consecutive-success-limit-summary.md)")
	s := fixtures.New(t)
	const name = "success-limit"
	server := newMetricServer(t, "fail", "pass")
	g := s.Given()
	g.ApplyManifests(analysisRun(name, "metrics:"+webMetric("check", server.URL, `
count: 2
interval: 2s
consecutiveSuccessLimit: 2
failureLimit: -1
`+passCondition)))
	w := g.When()

	w.WaitForAnalysisRun(name, "completed", analysisRunCompleted)
	run := s.GetAnalysisRunByName(name)
	require.Equal(t, rov1.AnalysisPhaseFailed, run.Status.Phase)
	assert.Equal(t, rov1.AnalysisPhaseFailed, metricResult(run, "check").Phase)
	assert.Equal(t, rov1.RunSummary{Count: 1, Failed: 1}, run.Status.RunSummary, "the summary of a run that failed because of its one metric")
	assert.NotEmpty(t, run.Status.Message, "a run that failed says why")
}
