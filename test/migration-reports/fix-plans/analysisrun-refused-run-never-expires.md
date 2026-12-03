# Fix plan: an AnalysisRun that is refused has no completion time and never expires

**Status:** fixed, in the commit that changed this line, with option A
below. The five ways out for a refused run are one function, which also sets
`completedAt`; a refused run then expires like any other run that ended in
`Error`. `TestAnalysisRunRefusedExpires` runs by default now; the unit test
is `TestRefusedRunIsCompleted` in `analysis/ttl_test.go`. Option B, for
refused runs that are in clusters already, is not done: such a run keeps
lying there until its owner deletes it.

## The defect

A run that the controller cannot start ends in `Error` at once: its spec is
invalid, an argument does not resolve, a `dryRun` or `measurementRetention`
rule matches no metric, or a Secret it refers to cannot be read. Such a run
gets a phase and a message and nothing else: no `status.completedAt` and no
`status.startedAt`.

The time to live of a run (`spec.ttlStrategy`) is counted from
`completedAt`. Without it the controller never deletes the run. Runs that
were refused pile up until something else removes them, which for a run
made by a Rollout is the history limit of the Rollout, and for a run of its
own is nobody.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunRefusedExpires`. The job ran the test three times, reruns off;
it failed the same way each time.
The run has `ttlStrategy: {secondsAfterCompletion: 1}` and a metric without a
provider. The whole of its status:

```yaml
status:
  message: 'Analysis spec invalid: metrics[0]: no provider specified'
  phase: Error
  runSummary: {}
```

The test stops there, at the missing `completedAt`. That such a run is then
never deleted follows from the code below; the same reconcile run in a unit
test, with the clock a day on, asks for no deletion.

## Root cause

`reconcileAnalysisRun` in `analysis/analysis.go` has five early returns for
a run it refuses. Each sets the phase and the message and records the event:

```go
run.Status.Phase = v1alpha1.AnalysisPhaseError
run.Status.Message = message
c.recordAnalysisRunCompletionEvent(run)
return run
```

`completedAt` is set only on the path that goes through `assessRunStatus`:

```go
if newStatus.Completed() {
    c.recordAnalysisRunCompletionEvent(run)
    if run.Status.CompletedAt == nil {
        now := timeutil.MetaNow()
        run.Status.CompletedAt = &now
    }
}
```

and `isAnalysisRunTtlExceeded` answers false for a run without it:

```go
// Cannot determine TTL if run has no completion time.
if run.Status.CompletedAt == nil {
    return false
}
```

## Options

**A. One way out for a refused run.** A helper that sets phase, message and
`completedAt` and records the event, used by the five early returns. The
run then expires like any other run in `Error`
(`secondsAfterCompletion`).

**B. Also fall back in the TTL check.** For a completed run without
`completedAt`, count from the creation time. That covers the runs that are
in clusters today, which A does not reach: the controller does not
reconcile a completed run except to delete it.

A is the fix; B is for what is already there, and can be dropped if those
runs are left to their owners.

Whether `startedAt` should be set for a run that never started is a
separate question. Leaving it unset says what happened.

## Risks and what to check

- With B, a refused run that has been lying around for longer than its time
  to live is deleted at the first reconcile after the upgrade. That is what
  the `ttlStrategy` asked for, and it is sudden.
- The Rollout and Experiment controllers read the phase of a run, not
  `completedAt`; nothing was found that depends on it being unset.

## Tests

- **Written, disabled:** `TestAnalysisRunRefusedExpires` in
  `test/e2e/analysis_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunRefusedExpires"
  ```

  The test gives the controller a reason to look at the run after its time
  is up, so it does not depend on
  `analysisrun-not-deleted-when-ttl-passes.md`.

  In the run cited above the test failed at the missing `completedAt`. It
  has since been changed to ask only that the run is deleted when its time
  is up, so that it passes with option A, with option B, or with both.

- **Passing today:** `TestAnalysisRunRefused` asserts phase and message of
  seven kinds of refused run; `TestAnalysisRunTTL` the deletion of runs
  that have a `completedAt`.
- **To add with the fix:** rows in the unit tests of the refused runs
  (`TestReconcileAnalysisRunInvalid` and the others) for `completedAt`.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
