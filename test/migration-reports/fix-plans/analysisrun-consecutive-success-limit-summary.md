# Fix plan: a run that fails by consecutiveSuccessLimit says it was successful

**Status:** fixed, in the commit that changed this line, with option A
below. The summary of a run, and of its dry-run metrics, counts each metric
by the phase the metric has, and a metric that did not reach its
`consecutiveSuccessLimit` has a message that says so, which the run takes
over. `TestAnalysisRunConsecutiveSuccessLimitNotReached` runs by default
now; the unit tests are `TestRunSummaryCountsAMetricByItsPhase` and
`TestConsecutiveSuccessLimitNotReachedMessage` in `analysis/summary_test.go`.
Nothing else changes in the summary: for the three other limits the phase of
a metric and the count came from the same function already.

## The defect

A metric with `consecutiveSuccessLimit` has to succeed that many times in a
row. If it has not when its `count` is reached, the metric is `Failed` (with
`failureLimit: -1`) or `Inconclusive` (with a failure limit that was kept),
and so is the run.

The rest of the run's status does not follow:

- `status.message` is empty. A run that fails for any other reason says
  which metric failed and why.
- `status.runSummary` counts the metric as successful:
  `{count: 1, successful: 1}` for a run whose phase is `Failed`.

With more than one metric the message can be wrong instead of empty: if an
`Inconclusive` metric comes before the failed one in the spec, the run is
`Failed` and its message is the one of the inconclusive metric.

The message is what a Rollout adds to its own when the analysis fails
(`rollout/analysis.go`), so a rollout that is aborted this way does not say
why either.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunConsecutiveSuccessLimitNotReached`. The job ran the test three times, reruns off;
it failed the same way each time.
The metric has `count: 2`, `interval: 1s`, `consecutiveSuccessLimit: 2` and
`failureLimit: -1`; the first measurement fails and the second succeeds. The
status of the run:

```yaml
status:
  phase: Failed
  metricResults:
  - name: check
    phase: Failed
    count: 2
    failed: 1
    successful: 1
    consecutiveSuccess: 1
    measurements:
    - {phase: Failed, value: fail}
    - {phase: Successful, value: pass}
  runSummary:
    count: 1
    successful: 1
```

There is no `message`.

The case with an inconclusive metric in front was not run on a cluster. It
follows from the code below: the message of the first completed metric that
has one is kept when a later metric without a message makes the run worse.

## Root cause

`assessMetricStatus` in `analysis/analysis.go` decides the phase of a
metric. It knows `consecutiveSuccessLimit`.

`assessRunStatus` then asks `assessMetricFailureInconclusiveOrError` for a
phase and a message of each completed metric, for the summary and the run's
message. That function only knows `failureLimit`, `inconclusiveLimit` and
`consecutiveErrorLimit`. For a metric that failed by the success limit it
returns an empty phase and an empty message, and:

```go
if message != "" {
    worstMessage = fmt.Sprintf("Metric \"%s\" assessed %s due to %s", …)
}
…
switch phase {
…
default:
    // We'll mark the status as success by default if it doesn't match anything.
    runSummary.Successful++
}
```

The dry-run summary goes the same way.

## Options

**A. Count by the phase the metric has.** In `assessRunStatus`, use
`metricStatus` (the result of `assessMetricStatus`) for the summary instead
of the phase from `assessMetricFailureInconclusiveOrError`, and give a
metric without a message from that function one of its own, such as
`consecutiveSuccess (1) < consecutiveSuccessLimit (2)`.

**B. Teach `assessMetricFailureInconclusiveOrError` the success limit.** It
would then return `Failed` or `Inconclusive` with that message, and
`assessMetricStatus` could lose its own copy of the rule. Cleaner, and it
touches the function that every assessment goes through.

Either way the message of a run is taken from the metric that decided its
phase, not from the first metric that has a message.

## Risks and what to check

- Something that reads `runSummary` to decide anything would see different
  numbers. Nothing in the tree does; the Rollout and Experiment controllers
  read the phase.
- The unit tests of `consecutiveSuccessLimit`
  (`TestAssessMetricStatusConsecutiveSuccessLimit` and the one with both
  limits) assert phases only and stay as they are.

## Tests

- **Written, disabled:** `TestAnalysisRunConsecutiveSuccessLimitNotReached`
  in `test/e2e/analysis_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunConsecutiveSuccessLimitNotReached"
  ```

- **Passing today:** `TestAnalysisRunMeasures` (summary of a successful run),
  `TestAnalysisRunFailedMetricEndsTheOther` (summary and message of a run
  with a failed and an inconclusive metric).
- **To add with the fix:** a unit test of `assessRunStatus` for a metric
  that failed by the success limit, alone and after an inconclusive metric.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
