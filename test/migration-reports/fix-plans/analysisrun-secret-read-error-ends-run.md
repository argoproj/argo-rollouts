# Fix plan: one failed read of a Secret ends an AnalysisRun

**Status:** fixed, in the commit that changed this line, with option A
below. A read of a Secret that fails is an error of the reconcile and not of
the run: the run is left as it was, a warning event (`SecretReadFailed`) is
recorded on it, and the work queue tries the reconcile again with its
back-off. A Secret or a key that is not there, a shared Secret without its
label and shared Secrets that are switched off end the run as before.
`TestAnalysisRunSecretReadErrorIsRetried` runs by default now; the unit test
is `TestSecretReadErrorIsRetried` in `analysis/secretread_test.go`. Options B
and C are not done: the Secrets are still read at every reconcile of a run
that is under way.

## The defect

A run with an argument from a Secret reads that Secret from the API server
in every reconcile, for as long as the run is not over. If one of those
reads fails, for any reason, the run ends in `Error` at that moment:

- a `500` or a timeout from the API server,
- the Secret being deleted and created again by whatever manages it.

Nothing is tried again. For a run that belongs to a Rollout that aborts the
rollout. A measurement that fails is treated with more patience: it may fail
`consecutiveErrorLimit` times in a row, four by default, ten seconds apart.

The read happens whether or not a measurement is due, so a run that measures
once an hour is exposed to this every time anything makes the controller
reconcile it.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunSecretReadErrorIsRetried`. The job ran the test three times, reruns off;
it failed the same way each time.
The test makes the controller's first read of the Secret `token` fail with a
500. The status of the run about a second later:

```yaml
status:
  message: 'Unable to resolve metric arguments: injected by the e2e test: get secrets "token" fails with 500'
  phase: Error
  runSummary: {}
```

The HTTP server that the metric was to measure received no request.

## Root cause

`runMeasurements` in `analysis/analysis.go` resolves the arguments first,
for all tasks of this reconcile, also when there are none:

```go
tasks, secrets, err := c.resolveArgs(tasks, run.Spec.Args, run.Namespace)
if err != nil {
    return err
}
```

`resolveArgs` reads each Secret with a GET (`c.getSecret`, which is the
clientset; there is no informer for Secrets) and returns any error. Back in
`reconcileAnalysisRun`:

```go
err = c.runMeasurements(run, tasks, dryRunMetricsMap)
if err != nil {
    message := fmt.Sprintf("Unable to resolve metric arguments: %v", err)
    logger.Warn(message)
    run.Status.Phase = v1alpha1.AnalysisPhaseError
    run.Status.Message = message
    c.recordAnalysisRunCompletionEvent(run)
    return run
}
```

The same lines end the run when the Secret is missing, a key is missing, or
a shared Secret lacks its label. Those are errors of the run. A failed read
is not.

## Options

**A. Tell the two kinds apart.** Let `resolveArgs` mark what the run can do
nothing about (the Secret or the key is not there, the label is missing,
shared Secrets are switched off) and treat every other error as one of the
reconcile: leave the status as it is and return the error from the sync, so
that the work queue tries again with its back-off. `reconcileAnalysisRun`
returns a run today, so this needs a way to report the error to
`syncHandler`.

**B. Count it like a failed measurement.** Give each task of the reconcile
a measurement in `Error` with the read error as its message. The existing
`consecutiveErrorLimit` and the ten-second retry then apply, and the status
shows what happened. It needs a task to hang the error on, so a reconcile
with no measurement due has to skip the read, which is option C.

**C. Read only when a measurement is due.** Skip `resolveArgs` when the
reconcile has no task. Fewer reads of Secrets, and less exposure. It can be
done on its own.

A is the least surprising. Whether "not found" should also be retried for a
while is a question for A: a Secret that is replaced is briefly not there.

## Risks and what to check

- With A, a read that keeps failing leaves the run `Running` with nothing in
  its status to say why; only the controller's log and the sync error
  metric show it. An event on the run would help.
- A run whose Secret is missing ends in `Error` at once today, and tests
  rely on that (`TestAnalysisRunRefused`, `TestSecretNotFound`).

## Tests

- **Written, disabled:** `TestAnalysisRunSecretReadErrorIsRetried` in
  `test/e2e/analysis_controller_test.go`. It fails the controller's first
  read of the Secret with a 500 and expects the run to end `Successful`. It
  needs the controller inside the test binary. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunSecretReadErrorIsRetried"
  ```

- **Passing today:** `TestAnalysisRunRefused` (a Secret or key that is not
  there, a shared Secret without the label: `Error` with the reason).
- **To add with the fix:** a unit test in `analysis/` with `getSecret`
  answering an error once.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
