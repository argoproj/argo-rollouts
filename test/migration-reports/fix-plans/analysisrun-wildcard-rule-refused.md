# Fix plan: the documented wildcard `*` of dryRun rules is refused

**Status:** fixed, in the commit that changed this line, with option A
below. A `metricName` that is exactly `*` names every metric, in `dryRun`
rules and in `measurementRetention` rules. `TestAnalysisRunDryRunWildcard`
runs by default now; the unit tests are `TestMetricNameRuleMatches` and
`TestWildcardRuleNamesEveryMetric` in `utils/analysis/helpers_test.go`. The
better error of option B and the anchoring of option C are not done: any
other rule that is not a regular expression still matches nothing and is
reported as a rule that matched no metric.

## The defect

The API says of `dryRun[].metricName`: "Wildcard '*' is supported and
denotes all the available metrics" (`pkg/apis/rollouts/v1alpha1/analysis_types.go`,
and from there the CRDs and the schema under `docs/`). A run with

```yaml
dryRun:
- metricName: "*"
```

ends in `Error` before it measures anything:
`Analysis spec invalid: dryRun[0]: Rule didn't match any metric name(s)`.
The same happens for `measurementRetention[].metricName`.

What works is `.*`: the name is used as a regular expression, and
`docs/features/analysis.md` uses `.*` and `test.*` in its examples. So the
two descriptions of the field disagree and the code follows the second.

Because the expression is not anchored, a rule also matches more than it
says: `metricName: rate` puts `success-rate` and `error-rate` in dry-run
mode.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunDryRunWildcard`. The job ran the test three times, reruns off;
it failed the same way each time.
The run has one metric, `check`, and `dryRun: [{metricName: "*"}]`. Its
status:

```yaml
status:
  message: 'Analysis spec invalid: dryRun[0]: Rule didn''t match any metric name(s)'
  phase: Error
  runSummary: {}
```

## Root cause

`GetDryRunMetrics` and `GetMeasurementRetentionMetrics` in
`utils/analysis/helpers.go`:

```go
if matched, _ := regexp.MatchString(dryRunObject.MetricName, metric.Name); matched {
```

`*` alone is not a valid regular expression. The error of `MatchString` is
dropped, the rule matches nothing, and the run is refused with the message
for a rule that matches no metric.

## Options

**A. Make `*` mean what the API says.** Treat a rule that is exactly `*` as
"every metric", before it is used as an expression. One line in each of the
two functions. Nothing that works today changes: `*` is refused today.

**B. Change the API comment to say that the name is a regular expression**,
and regenerate the CRD and the docs. Then say so in the error as well:
report the compile error instead of "didn't match".

**C. Anchor the expression** (`^(?:…)$`), so that a rule names metrics and
not parts of names. This changes what existing rules match and needs a
release note.

A and the better error of B go together well. C is a behaviour change and a
separate decision.

## Risks and what to check

- With A, nothing known. A metric cannot be named `*`.
- With C, a rule like `test` that relied on matching `test-1` stops
  matching, and the run is then refused ("didn't match"), which is at least
  loud.

## Tests

- **Written, disabled:** `TestAnalysisRunDryRunWildcard` in
  `test/e2e/analysis_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunDryRunWildcard"
  ```

  The test asserts option A: `*` works. If the decision is option B alone,
  the test goes, and a row for `*` in `TestAnalysisRunRefused` takes its
  place. It covers `dryRun` only; `measurementRetention` goes through the
  same lines of another function.

- **Passing today:** `TestAnalysisRunRefused` asserts that a rule which
  matches no metric is refused, for both kinds of rule.
- **To add with the fix:** rows for `*` in the unit tests of
  `utils/analysis` (`GetDryRunMetrics`, `GetMeasurementRetentionMetrics`),
  and for an expression that does not compile.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
