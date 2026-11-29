# The `analysis` package: unit tests without a fake clientset, and tests of the controller on a cluster

The second package of Phase 4. It went differently from `experiments`:
nothing was replaced. The 70 unit tests are all still there, under their
names, 54 of them with the bodies they have upstream. What changed is what
they stand on: no fake clientset, no informer. And the analysis controller
has tests on a real cluster of its own now, which it did not have.

Nothing of this package waits to be deleted, and nothing is proposed as
dropped.

## What changed

| | |
|---|---|
| Unit tests before | 70 tests in `analysis/analysis_test.go` and `analysis/controller_test.go`. 22 call functions of the package with plain values. The other 48 used a fixture that built the Controller with `NewController` on two fake clientsets with informers; 44 of them then call the reconcile or one of its parts with a mocked metric provider, and 4 run a sync or the workers |
| Unit tests now | The same 70. The 48 use a Controller that has no clientset and no informer (`analysis/fixture_test.go`). 54 bodies are unchanged; 16 changed, each with its reason in `body-exceptions.yaml`. One test is new, `TestNewControllerSharedSecretMode`. `go test ./analysis` takes 1 second, where it took 6 |
| Production code | The three calls to the API server that a sync makes, the read of a Secret, the status patch and the deletion of a run, are functions of the Controller that `NewController` sets to what they were. The normalisation of the shared-secret mode is a function. No change in behaviour |
| Tests on a cluster | 19 new tests in `test/e2e/analysis_controller_test.go`, of AnalysisRuns that no Rollout and no Experiment made. 13 ran by default when this was written and 6 were skipped as known failures of the controller; since the fixes all 19 run by default (see the section on defects). 3 of the 13 fail calls of the controller or look at what it writes or logs, and need the controller inside the test binary. Most measure with a `web` metric against an HTTP server inside the test, so they need no pod: the slowest takes 11 seconds |

`test/migration-ledger.yaml` has a row per test, and CI checks it: all 70
stay as unit tests; 21 of the rows also name a cluster test that asserts the
same behaviour as far as it shows from outside.

## How it got here

The first version (`00ac12ef`) took 66 tests off the fake clientsets and
kept the four that run a sync on them; two of those were to be replaced by
cluster tests and two dropped. An independent review (`behaviour-analysis.md`)
found that this lost assertions that need no clientset, and that the new
fixture was weaker than the old one in ways no test body shows: events no
longer reached the log that one test reads for Secret values, and a requeue
or an event without an object went unnoticed. All of that is put back
(`66a3f651`), and the four tests stay. The review's 18 findings and what was
done about each are at the end of that file.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 70 rows for 70 tests, none dropped; the tests the rows name exist | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No test body changed without a reason | 54 identical to upstream, 16 listed | `body-exceptions.yaml`, `bodydiff -dir analysis` in CI |
| Seeded bugs, unit tests before and after | 30 patches. The unit tests on fake clientsets catch 27; the unit tests now catch 24: 23 with the same tests as before, and one with the new test. The three they no longer catch are mistakes inside the calls to the API server, which a test without a clientset cannot run | `seeded-bugs.md` |
| Seeded bugs, on a cluster | Tests on a cluster catch 26 of the 30, each with a test of `analysis_controller_test.go`; the three that the unit tests no longer catch are among them. The four they do not catch are caught by a unit test: what one sync returns or writes for a run that is gone or marked for deletion, and a setting the controller of the e2e tests is never started with | `seeded-bugs.md` |
| Code the unit tests execute and the e2e tests do not | Before the new cluster tests: 46 blocks (85 statements) of the 287 the unit tests executed. Now: 18 blocks (27 statements) of 292 | `coverage-gap-before.txt`, `coverage-gap-after.txt` |
| Independent review | 18 findings, 16 acted on, 2 left as they are with the reason | `behaviour-analysis.md` |
| The new cluster tests, repeated | The 19 by name, five times, reruns off: the 13 passed every time, in about a minute per run; the 6 known failures failed every time. The same in three runs of the first version | fork runs 46213347174 and 46207858620 |
| The whole suite | Passes on Kubernetes 1.34 to 1.37 in 338 to 536 seconds per version, 196 tests; with the first version of the cluster tests, 313 to 496. In the two runs before these tests: 301 to 501. The target is 600. Five tests passed at their second attempt (below) | fork runs 46214337360 and 46209838493; before: 46197999412 and 46201260729 |

Statement coverage of `analysis/`:

| Tests | Statements executed |
|---|---|
| Unit tests upstream, on fake clientsets | 499 of 569, 87.7% |
| Unit tests now | 505 of 577, 87.5% |
| The e2e tests before the new ones (run 46197999412) | 446 of 569, 78.4% |
| The e2e tests now (run 46214337360) | 524 of 577, 90.8% |
| The e2e tests and the unit tests | 551 of 577, 95.5% |

Tests that needed a second attempt in the two full runs, all on the 1.34 and
1.35 jobs: `TestCanaryBackgroundAnalysisInvalidImageJob` in both runs,
`TestRolloutAbortRetryPromote` and `TestRolloutRestart` in the first,
`TestCanaryDuration_RollbackOutsideWindow` and
`TestRolloutPauseDurationGreaterThanProgressDeadlineSeconds` in the second.
None is a test of this package, and none was looked into here.

## Defects of the analysis controller that the cluster tests show

**All of these are fixed since.** The tests named here run by default now and pass; what was done, and the runs that show it, are in `../e2e/controller-fixes-validation-2.md`. The rest of this section is as it was written when the defects were found.

None of these was visible in the unit tests. Each has a test that is skipped
as a known failure, and a plan under `../fix-plans/`. Nothing in the
controller was changed for them.

| Defect | Plan | Test |
|---|---|---|
| A Prometheus metric stores the query it ran in the status of the run, with the values of Secrets in it. Whoever may read AnalysisRuns reads the value | `analysisrun-secret-in-metric-metadata.md` | `TestAnalysisRunSecretNotInMetricMetadata` |
| A run that the controller refuses (invalid spec, an argument or a Secret that does not resolve) gets no `completedAt`, so its `ttlStrategy` never applies | `analysisrun-refused-run-never-expires.md` | `TestAnalysisRunRefusedExpires` |
| Nothing deletes a run when its time to live passes. It goes at the next change or resync, 15 minutes by default | `analysisrun-not-deleted-when-ttl-passes.md` | `TestAnalysisRunDeletedWhenTTLPasses` |
| One failed read of a Secret ends a run in Error, and with it the rollout it belongs to. Nothing is tried again | `analysisrun-secret-read-error-ends-run.md` | `TestAnalysisRunSecretReadErrorIsRetried` |
| The wildcard `*` that the API documents for `dryRun` rules is refused; `.*` is what works | `analysisrun-wildcard-rule-refused.md` | `TestAnalysisRunDryRunWildcard` |
| A run that fails by `consecutiveSuccessLimit` has no message and counts its metric as successful | `analysisrun-consecutive-success-limit-summary.md` | `TestAnalysisRunConsecutiveSuccessLimitNotReached` |

Behaviour that looks questionable and is only written down:

- A status write that fails loses the measurement, so the provider is asked
  again. `TestAnalysisRunStatusWriteError` asserts that the run ends as it
  should and does not hold the controller to one request.
- The same when the controller's cache is behind: a sync that works on a run
  as it was before the last status write measures again and overwrites the
  last measurement. Seen by the review in a simulation, not on a cluster. A
  metric with an interval as short as the cache is slow is exposed to it.
- The value and the metadata of a measurement are not redacted (in the plan
  for the Prometheus query).
- The `AllSecrets` mode of shared Secrets has no test anywhere; the
  controller of the e2e tests runs in the other mode.
- An error of a provider's clean-up of old measurements lets the history grow
  past its limit (`survey.md`, section B).

## What the unit tests do not cover any more, and what does

The three API calls are one line each in `NewController`. A unit test
without a clientset replaces them, so it cannot see a mistake in them: the
wrong namespace, a call that is not sent. That is what `ana-22` to `ana-24`
are, for the Secret read and the deletion; on a cluster each is caught by
two tests or more (`seeded-bugs.md`). There is no such patch for the status
patch: a controller that does not write the status fails every test there
is.

## Changes to the harness that came with this

- Getters and a wait for an AnalysisRun by name that look at the run as it
  is, a Job lookup, and the events about a run.
- A Secret in the namespace the controller reads shared Secrets from, under a
  name no other test uses, that is deleted with the test.
- Finalizers on AnalysisRuns are taken off at the end of a test that sets
  them, and in the sweep before a run, as for Experiments. The sweep also
  removes the tests' Secrets from the shared namespace.
- A failed test prints the AnalysisRuns of its namespace that nothing owns,
  with their events; and an object that the test holds with a finalizer is
  printed before the finalizer is taken off.
- `Test.ControllerLog`: the controller's log lines about the test's
  namespace, for a test that has to show that the controller looked at an
  object before it asserts that nothing was written.

## Files

| File | What |
|---|---|
| `survey.md` | The 70 tests, one row each, and what looked like a defect, before anything was written. By a separate agent |
| `body-exceptions.yaml` | The 16 unit tests whose bodies changed, with the reason for each |
| `coverage-gap-before.txt`, `coverage-gap-after.txt` | Blocks the unit tests execute and the e2e tests do not |
| `seeded-bugs.md` | The 30 patches against the unit tests, before and after, and the tests on a cluster |
| `behaviour-analysis.md` | The independent review, with the resolution of each point |
| `results.md` | This page |
