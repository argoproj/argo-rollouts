# Fix plan: nothing deletes an AnalysisRun when its time to live passes

**Status:** fixed, in the commit that changed this line, with option A
below. A run that is over and has a time to live that is not yet up is put
back into the work queue for the moment it is. `TestAnalysisRunDeletedWhenTTLPasses`
runs by default now; the unit tests are `TestTimeUntilAnalysisRunTtlExceeded`
and `TestCompletedRunComesBackWhenItsTtlIsUp` in `analysis/ttl_test.go`.
Options B (the error of a failed deletion) and C (`>=`) are not done.

## The defect

`spec.ttlStrategy` says how long a run is kept after it is over. The
controller checks that when it reconciles the run, and nothing makes it
reconcile the run when the time is up. A run that ends with ten minutes to
live is still there after ten minutes. It goes when something else makes the
controller look at it: a change of the run, or the resync of the
controller's informers, which is 15 minutes by default. So a time to live
below the resync period is not kept, and with a long resync period a run can
outlive its time by that much.

Two things in the same code make it worse:

- A deletion that the API server refuses is logged and not tried again, so
  the run waits for the next resync as well.
- The time to live has to be exceeded by a whole second: a run with
  `secondsAfterCompletion: 2` is deleted from 3 seconds on.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunDeletedWhenTTLPasses`. The job ran the test three times, reruns off;
it failed the same way each time.
The run has `ttlStrategy: {secondsAfterCompletion: 2}` and one `web` metric
that is measured once.

| Time | What happened |
|---|---|
| 00:49:21 | the measurement; the run is `Successful` with `completedAt: 00:49:21` |
| 00:50:21 | the test gives up after the 60 seconds it was set to wait: `timeout after 1m0s waiting for: AnalysisRun ttl-passes to be gone`. The run is as it was |

`TestAnalysisRunTTL` in the same job shows the other half: a run that is
past its time when the controller looks at it is deleted at once.

## Root cause

`reconcileAnalysisRun` in `analysis/analysis.go`, for a run that is over:

```go
if origRun.Status.Phase.Completed() {
    err := c.maybeGarbageCollectAnalysisRun(origRun, logger)
    if err != nil {
        // TODO(jessesuen): surface errors to controller so they can be retried
        logger.Warnf("Failed to garbage collect analysis run: %v", err)
    }
    return origRun
}
```

`maybeGarbageCollectAnalysisRun` deletes the run when
`isAnalysisRunTtlExceeded` says so, and otherwise returns. There is no
`enqueueAnalysisAfter` for the time that is left, as there is for the next
measurement of a run that is under way.

`Controller.resyncPeriod` is assigned in `NewController` and never read.

The comparison in `isAnalysisRunTtlExceeded` is
`int32(secondsCompleted) > *ttlSeconds`.

## Options

**A. Ask for a reconcile when the time is up.** Have the TTL check return
how long is left, and call `c.enqueueAnalysisAfter(run, left)` for a
completed run that is not yet due. The controller's work queue holds one
entry per run for that time, in memory; after a restart the initial list
reconciles every run and sets the timers again.

**B. Return the error of a failed deletion from the sync.** That is what
the TODO asks for. The work queue then retries with its back-off.
`reconcileAnalysisRun` returns a run today, not an error, so this needs a
second return value or a field the sync handler reads.

**C. `>=` instead of `>`.** Makes `secondsAfterCompletion: 0` mean "at
once", as the name suggests, instead of "after a second".

A is the fix for the test. B and C are separate decisions; B is small once
A is there.

## Risks and what to check

- A cluster with very many completed runs with long times to live holds as
  many delayed entries in the work queue. They are small.
- With C, runs are deleted up to a second earlier than today.
- The unit test `TestExceededTtlChecked` asserts the boundary of today
  (86400 seconds old with a time to live of 86400: kept). C changes that
  row.

## Tests

- **Written, disabled:** `TestAnalysisRunDeletedWhenTTLPasses` in
  `test/e2e/analysis_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunDeletedWhenTTLPasses"
  ```

  Without the fix it passes when a resync of the informers happens to fall
  into the time it waits, which is 90 seconds of every 15 minutes.

- **Passing today:** `TestAnalysisRunTTL` (runs that are created past their
  time are deleted, others are kept) and `TestAnalysisRunTTLDeleteError`
  (a refused deletion leaves the run; it goes at the next reconcile after
  the deletion works). With option B the second test can drop the change it
  makes to the run to get that reconcile.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
