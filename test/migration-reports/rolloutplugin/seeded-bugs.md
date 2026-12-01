# Seeded bugs: the RolloutPlugin controller and its StatefulSet plugin

What the unit tests of the RolloutPlugin controller and of its built-in
StatefulSet plugin catch, before and after they moved off fake clients,
and what the cluster tests catch.

## How the bugs were made

Thirty blocks of production code were drawn at random (seed 20261201) from
the 565 blocks that the 34 old tests on fake clients executed at the merge
of upstream `c31a846d` (`3f27d1dc`: 22 tests of `rolloutplugin/controller_test.go`,
12 of `rolloutplugin/plugins/statefulset/plugin_test.go`; per-test blocks by
`hack/testmigration percover`). An agent that was given the blocks and not
the tests wrote one mistake into each, as a programmer could make it; none
was skipped. The patches are `test/e2e/seeded-bugs/rpl-*.patch`; each applies
to the code before the tests moved and to the code now, which differ only in
the seams (the calls to the API server as functions).

## How they were run

- **Old tests**: the 34 tests as they were at `3f27d1dc`, on the fake
  clients, against each patch applied to that tree.
- **Remaining unit tests**: every test of `rolloutplugin/...` at `4fe5250b`
  but the three that were then to go (`TestWorkloadRef`, which then stayed,
  `TestDeletionCleanupFinalizer`, `TestSetWeight_WarnsWhenPartitionOverridden`),
  against each patch applied to that tree.
- **Cluster**: the RolloutPlugin e2e tests (`-run '^(TestRolloutPlugin)'`, 53
  tests) once per patch, Kubernetes 1.37, controller in the test process,
  reruns off: fork run 46643354729 at `4fe5250b`.

A test counts when it failed with the patch; every one of them passes
without it (the runs of the same tests without a patch: the unit tests in
the same runs, the cluster tests in fork run 46640007674).

## Results

| | Caught |
|---|---|
| Old tests on fake clients | 17 of 30 |
| Remaining unit tests | 23 of 30: all 17, and 6 more (`rpl-04`, `05`, `06`, `08`, `11`, `23`) |
| Cluster tests | 16 of 30; 2 of them by no unit test (`rpl-14`: steps edited mid-rollout do not restart it; `rpl-17`: the Paused condition turned round) |
| Remaining unit tests or cluster | 25 of 30 |
| Nothing | 5: `rpl-01`, `02`, `03`, `13`, `22`, which the old tests missed too. A unit test was written for each (`27be3b1f`) and checked: it fails with its patch and passes without, and each patch fails only its own new test |

No mistake that the old tests caught is lost: each of the 17 is caught by a
remaining unit test.

## Each patch

| Patch | File | What it breaks | Old tests (fake clients) | Remaining unit tests | Cluster | Added after |
|---|---|---|---|---|---|---|
| `rpl-01-stale-ar-refs-when-idle` | `analysis.go` | When no rollout is in progress (completed, aborted or timed out), the step and background AnalysisRun references in status are no longer refreshed, so they keep reporting the old phase (e.g. Running) after the runs are cancelled, and keep naming runs that no longer exist. | none | none | none | added: `TestRunReferencesFollowTheRunsWhileNoRolloutIsInProgress` |
| `rpl-02-success-history-limit` | `analysis.go` | Without spec.analysis.successfulRunHistoryLimit, up to 10 old successful AnalysisRuns are kept instead of the default 5. | none | none | none | added: `TestFiveSuccessfulRunsAreKeptByDefault` |
| `rpl-03-bg-create-error-dropped` | `analysis.go` | A background AnalysisRun that cannot be created (missing template, rejected by the API server) is silently not created: the rollout goes on without background analysis and no reconciliation error is reported. | none | none | none | added: `TestBackgroundRunThatCannotBeCreatedHoldsTheRollout` |
| `rpl-04-ar-owner-kind` | `analysis.go` | AnalysisRuns created by a RolloutPlugin name a Rollout (not the RolloutPlugin) as their controlling owner, so tools following the owner find nothing and the Kubernetes garbage collector deletes them as orphans. | none | `TestAnalysisRunsOfARolloutPlugin` | `TestRolloutPluginAbortTerminatesAnalysis`, `TestRolloutPluginAnalysisRunOwnership`, `TestRolloutPluginBackgroundAnalysisFail` and 5 more |  |
| `rpl-05-gc-skips-last-ar` | `analysis.go` | Garbage collection of old AnalysisRuns never deletes the last run it selected, so one more run than the history limit is kept (a single run over the limit is never deleted). | none | `TestRunsNoLongerInStatus` | none |  |
| `rpl-06-ar-event-previous-phase` | `analysis.go` | The event emitted when an AnalysisRun changes phase reports the new phase as the previous one ("New: 'Successful' Previous: 'Successful'"). | none | `TestAnalysisRunsOfARolloutPlugin` | none |  |
| `rpl-07-metrics-remove-args-swapped` | `controller.go` | The metrics of a deleted RolloutPlugin are never removed, because the removal looks them up with namespace and name swapped. | `TestDeletionCleanupFinalizer` | `TestMetricsRemovedOnceTheRolloutPluginIsGone` | none |  |
| `rpl-08-stale-cache-wrong-key` | `controller.go` | Reconcile never waits for its cache to catch up with the controller's own last write, so it can act on a stale RolloutPlugin and repeat side effects such as creating a duplicate AnalysisRun or re-running a step. | none | `TestReconcileWaitsForTheCache`, `TestReconcileWaitsForTheCacheAfterItsFinalizer` | none |  |
| `rpl-09-finalizer-replaces-others` | `controller.go` | When the controller adds its deletion-cleanup finalizer it removes every other finalizer the RolloutPlugin already had. | `TestDeletionCleanupFinalizer` | `TestDeletedEventWhileAnotherFinalizerRemains`, `TestFinalizerPatchFromAStaleReadIsRefused` | `TestRolloutPluginDeletionCleanupFinalizer` |  |
| `rpl-10-deleted-event-nil-check` | `controller.go` | The RolloutPluginDeleted event is never emitted when a RolloutPlugin's deletion cleanup completes, and a reconciler without an event recorder panics there. | `TestDeletionCleanupFinalizer` | `TestDeletedEventWhileAnotherFinalizerRemains`, `TestDeletionSkipsAPluginThatIsNotEnabled`, `TestMetricsRemovedOnceTheRolloutPluginIsGone` | `TestRolloutPluginDeletionCleanupFinalizer` |  |
| `rpl-11-deleted-event-warning` | `controller.go` | The RolloutPluginDeleted event is emitted as a Warning instead of a Normal event. | none | `TestDeletedEventWhileAnotherFinalizerRemains` | `TestRolloutPluginDeletionCleanupFinalizer` |  |
| `rpl-12-unknown-plugin-not-invalid` | `controller.go` | A RolloutPlugin that names a plugin not enabled in the ConfigMap is never marked InvalidSpec; the reconcile fails and is retried with backoff instead, with no status change. | `TestInvalidSpecReportedOnce` | `TestInvalidSpecReportedOnce` | `TestRolloutPluginInvalidSpecPluginNotFound` |  |
| `rpl-13-manual-pause-event-inverted` | `controller.go` | Setting spec.paused emits no RolloutPluginPaused event when the rollout pauses; instead the event is emitted again on every later reconcile while it stays paused. | none | none | none | added: `TestManualPauseReportedWhenTheRolloutPauses` |
| `rpl-14-step-edit-restart-inverted` | `controller.go` | Editing the canary steps in the middle of a rollout no longer restarts it from step 0: the step index is kept, so it may point at a different step or past the end and promote fully. | none | none | `TestRolloutPluginStepsChangedMidRollout` |  |
| `rpl-15-conflict-check-inverted` | `controller.go` | An error while processing the rollout is returned to the work queue without persisting the status, message or warning event, and is retried with fast backoff instead of after 30 seconds; a write conflict is instead handled as a processing error. | `TestSetWeightErrorReported` | `TestErrorsAreReportedThreeWays`, `TestPromoteFullErrorReported`, `TestSetWeightErrorAtAPauseOrAnalysisStep` and 2 more | none |  |
| `rpl-16-resume-progressing-unknown` | `controller.go` | Resuming a paused rollout leaves the Progressing condition Unknown, so the rollout is no longer seen as in progress and is started again from step 0. | `TestIndefinitePausePromote`, `TestManualPauseHoldsRollout`, `TestTimedPauseAdvances` | `TestInconclusiveStepRunWhilePaused`, `TestIndefinitePausePromote`, `TestManualPauseHoldsRollout` and 2 more | `TestRolloutPluginBackgroundAnalysisSuccess`, `TestRolloutPluginBasicCanary`, `TestRolloutPluginCanaryMultipleSteps` and 14 more |  |
| `rpl-17-paused-condition-inverted` | `controller.go` | The Paused condition never turns True while the rollout is paused (manually or at a pause step), and a Paused=True condition is kept after a resume. | none | none | `TestRolloutPluginConditions` |  |
| `rpl-18-canary-nil-check-inverted` | `controller.go` | Every canary rollout is treated as having no canary strategy: no step is run and the Progressing condition is dropped, so the update never rolls out. | `TestAbortIgnoredWhenUpdatedPodsNotReady`, `TestAbortWhileManuallyPaused`, `TestAnalysisRunCreateErrorResumesAtStep` and 14 more | `TestAbortIgnoredWhenUpdatedPodsNotReady`, `TestAbortWhileManuallyPaused`, `TestAnalysisRunCreateErrorResumesAtStep` and 31 more | `TestRolloutPluginAbort`, `TestRolloutPluginAbortBeforePause`, `TestRolloutPluginAbortEvent` and 38 more |  |
| `rpl-19-pause-step-completion-inverted` | `controller.go` | Pause steps do not pause: a pause step that has not completed is advanced past at once, while a completed one is not. | `TestBackgroundAnalysisCancelledWhenNotNeeded`, `TestIndefinitePausePromote`, `TestPromoteFullClearedOnNewRevision` and 1 more | `TestAnalysisRunsOfARolloutPlugin`, `TestBackgroundAnalysisCancelledWhenNotNeeded`, `TestIndefinitePausePromote` and 5 more | `TestRolloutPluginAbort`, `TestRolloutPluginAbortBeforePause`, `TestRolloutPluginAbortEvent` and 32 more |  |
| `rpl-20-pause-duration-intval` | `controller.go` | A pause step whose duration is written as a string such as "30s" or "1m" gets no timed requeue (its remaining time is negative), so the rollout stays paused past the duration until some other event triggers a reconcile. | `TestTimedPauseAdvances` | `TestTimedPauseAdvances` | `TestRolloutPluginPauseResumeDuringRollout` |  |
| `rpl-21-restart-checks-abort-flag` | `controller.go` | Restarting an aborted rollout is always rejected with "Cannot restart: rollout has not been aborted", since the abort request flag is already cleared once the abort completes. | `TestRestartRerunsAnalysis` | `TestRestartRerunsAnalysis` | `TestRolloutPluginMultipleRestarts`, `TestRolloutPluginRestartAfterAbort` |  |
| `rpl-22-healthy-or-instead-of-and` | `controller.go` | A RolloutPlugin that is not paused reports Healthy=True even in the middle of a rollout, aborted, or with pods not available, and a paused one whose pods are healthy reports Healthy=True too. | none | none | none | added: `TestHealthyOnlyWhileConvergedAndNotPaused` |
| `rpl-23-record-write-uid-key` | `controller.go` | After its own writes the controller no longer waits for its cache to catch up, so the next reconcile can act on a stale RolloutPlugin and repeat side effects such as creating a duplicate AnalysisRun. | none | `TestReconcileWaitsForTheCache`, `TestReconcileWaitsForTheCacheAfterItsFinalizer` | none |  |
| `rpl-24-pause-conditions-dropped` | `pause.go` | Existing pause conditions are dropped on every reconcile, so a pause step or an inconclusive-analysis pause does not stay paused: the condition disappears on the next reconcile, which reads as the user resuming. | `TestIndefinitePausePromote`, `TestTimedPauseAdvances` | `TestIndefinitePausePromote`, `TestRunsNoLongerInStatus`, `TestTimedPauseAdvances` | `TestRolloutPluginBackgroundAnalysisSuccess`, `TestRolloutPluginBasicCanary`, `TestRolloutPluginConditions` and 3 more |  |
| `rpl-25-override-warning-no-namespace` | `plugins/statefulset/plugin.go` | The warning logged when another field manager changed the partition never names the managers that own it, because the live StatefulSet is read without its namespace. | `TestSetWeight_WarnsWhenPartitionOverridden` | `TestPartitionOverrideWarning` | `TestRolloutPluginStatefulSetPartitionOverridden` |  |
| `rpl-26-sts-write-recorded-by-name` | `plugins/statefulset/plugin.go` | Right after a partition patch the plugin can report the StatefulSet Ready from a cached copy that predates the patch, e.g. taking an abort as complete before its rollback has started. | `TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch` | `TestDeletionCleanupRecordsItsWrite`, `TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch` | none |  |
| `rpl-27-partition-off-by-one` | `plugins/statefulset/plugin.go` | Every setWeight step updates one pod more than its weight asks for, and setWeight: 100 asks for partition -1, which the API server rejects. | `TestSetWeight`, `TestSetWeight_WarnsWhenPartitionOverridden`, `TestVerifyWeight` | `TestErrorsAreReturned`, `TestOnlyGetResourceStatusRefusesOnDelete`, `TestPartitionOverrideWarning` and 4 more | `TestRolloutPluginAbortIgnoredWhenFullyUpdated`, `TestRolloutPluginAbortRollsBackOnePodAtATime`, `TestRolloutPluginDeletionKeepsSharedPartition` and 7 more |  |
| `rpl-28-verify-weight-updated-not-available` | `plugins/statefulset/plugin.go` | A setWeight step is taken as verified once the StatefulSet reports enough updated pods, even if they are not Ready/Available (e.g. crash-looping), and pods left on the update revision below the partition count towards it. | `TestVerifyWeight` | `TestVerifyWeight`, `TestVerifyWeightWithOneThingMissing` | none |  |
| `rpl-29-restart-error-check-inverted` | `plugins/statefulset/plugin.go` | Restarting an aborted rollout fails with "failed to restart StatefulSet" whenever blocking the partition succeeds, so a restart never happens, while a failed partition patch is reported as success. | `TestRestart_BlocksPartition` | `TestRestart`, `TestRestart_BlocksPartition` | `TestRolloutPluginMultipleRestarts`, `TestRolloutPluginRestartAfterAbort` |  |
| `rpl-30-release-error-dropped` | `plugins/statefulset/plugin.go` | If releasing the partition fails, deletion cleanup still reports success, so the RolloutPlugin is deleted while its blocking partition stays on the StatefulSet. | `TestDeletionCleanup` | `TestDeletionCleanup` | none |  |

Three patches ended the unit-test process of the package (a panic, or the
timeout of a test that waits for a rollout that never goes on): `rpl-18` on
both trees, `rpl-10` (a reconciler without an event recorder panics when it
deletes a RolloutPlugin) and `rpl-16` on the tree now. The runner then ran
the package's tests one by one; the counts above are of those runs.
`rpl-24` makes the pause conditions change on every status write, which
starts a new reconcile each time.
