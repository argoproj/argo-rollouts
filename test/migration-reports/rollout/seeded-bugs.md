# Seeded bugs: the unit tests of `rollout/` that went against what remains

Each patch puts one mistake into the rollout controller. The question they
answer: is a mistake that the deleted tests would have caught still caught?

There are three groups of patches.

| Group | Patches | Where the mistakes come from |
|---|---|---|
| Numbered | the 32 of `test/e2e/seeded-bugs/01-…` to `48-…` that change a file of `rollout/` | Written in the earlier phases, each for a behaviour that a cluster test asserts. They say little about what goes with the unit tests: a cluster test was there for each before it was written |
| Sample | `ro-01` to `ro-45`, 42 patches | 45 blocks of code drawn at random from the 1554 blocks of `rollout/*.go`, without `trafficrouting.go`, that the 212 tests execute which were to be deleted when the draw was made, and one mistake written into each. Three blocks gave none: a log line and two returns at the end of a function |
| Replay | `ro-46` | The fix that the old test of the duration metric came with, taken back |

`test/e2e/seeded-bugs/README.md` says what each patch breaks.

Each patch was run against these sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 202 tests that the deletion removes | `go test ./rollout`, locally, before the deletion: the numbered patches at `4aec1228`, the sample at `61d50c5a`. A test counts here if it is one of the 202 and failed in that run |
| Unit tests that remain, without a fake | the 111 tests of `rollout/` that use no fake clientset, and the tests of `utils/annotations`, `utils/replicaset` and `utils/rollout` | locally, at `784efa20`, after the last change to a unit test |
| Unit tests that remain, on the fixture | the 35 tests that stay on fake clientsets until the traffic routers are done | the same run |
| Tests on a cluster | the whole e2e suite | Numbered: the kill data of the earlier phases, `hack/testmigration/baseline/seeded-bugs/`, which `killmatrix` compares every converted suite with. Sample and replay: fork runs 46320265743 (commit `93649992`) and 46323539602 (commit `ce034d91`), Kubernetes 1.37, controller inside the test binary, reruns off. Only the patches that no unit test without a fake caught were run there: 11 in the first run, and in the second the 6 that no unit test caught at all, old or new. Three patches were run once more with two tests by name, five passes each: fork run 46326251697, commit `8c24f3bc` |

A set of unit tests was run in one go. Where a patch made the test binary
die, the tests of the set were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed with reruns off.

## Result

**The sample, 42 patches.** Each is a mistake in a line that the deleted
tests execute.

- The unit tests that go catch **32**.
- Of those 32, unit tests that remain and use no fake clientset catch **23**.
  The other **9** are caught on a cluster: `ro-01`, `ro-02`, `ro-03`,
  `ro-10`, `ro-17`, `ro-23`, `ro-35`, `ro-41`, `ro-42`. Two of the nine,
  `ro-35` and `ro-42`, are also caught by a test that stays on the fixture.
  None of the 32 is caught by nothing.
- The other 10 the unit tests that go execute and do not catch. Of these,
  3 are caught by a unit test that remains (`ro-11`, `ro-19`, `ro-36`), 1
  only by the fixture tests that stay (`ro-30`, the AWS target groups), and
  2 only on a cluster (`ro-33`, `ro-44`).
- **4 are caught by nothing, before or after:** `ro-18`, `ro-20`, `ro-24`,
  `ro-32`. They are listed below.

**The numbered patches, 32.**

- The unit tests that go catch **20**. Unit tests that remain and use no
  fake clientset catch 14 of those. The other **6** are caught on a cluster
  and by no unit test that remains: `04`, `18`, `28`, `29`, `34`, `39`.
- Of the 12 that the tests that go do not catch, 8 are caught by a unit
  test that remains (`01`, `03`, `13`, `14`, `16`, `19`, `21`, `31`), 3 by
  the fixture tests that stay (`22`, `23`, `43`), and `07` only on a
  cluster.
- The kill data has a failing cluster test for 31 of the 32. For `42`, an
  abort that is not undone on a fully promoted Rollout, it has none; the
  unit test `TestCanaryStatus` catches it.

**The replay, `ro-46`.** With the fix taken back, the old test
`TestPersistRolloutStatusDurationMetricEmittedAfterPatch` fails. No unit
test that remains does. On a cluster
`TestRolloutDurationMetricFollowsTheStatusWrite` fails: "expected: 0,
actual: 7, counted before the status was written".

## What to keep in mind

- **What only a cluster catches now.** The 9 mistakes of the sample, the 6
  numbered ones and the replay that the deleted tests catch and no unit
  test without a fake does are in the functions that make the API calls or
  run a whole pass: whether analysis runs at all, which runs of a Rollout
  are found, when a scale-down deadline is taken off, whether a failed
  revision stops the pass. A mistake there used to fail `go test ./rollout`
  in a minute. It now fails the e2e suite, which takes about ten minutes
  and a cluster.
- **Two of them need the controller inside the test binary.** `ro-41` and
  `ro-46` are caught by tests that read the controller's log or its
  metrics. In the one CI job that runs the controller as a process of its
  own, the test for `ro-46` skips and the assertion that catches `ro-41`
  checks nothing.
- **`ro-41` was caught by nothing at first.** The mistake makes the pass
  that scales a blue-green Rollout end in an error after it has scaled; the
  retry finds nothing left to do, so the cluster ends in the same state and
  only the log differs. The whole suite passed with it (run 46320265743).
  `TestBlueGreenScaledWhileItWaitsForPromotion` now asserts that no sync
  ended in an error other than a write conflict, and fails with the patch
  in 5 of 5 passes (run 46326251697).
- **Four mistakes that no test catches, old or new.** The deleted tests
  executed these lines and asserted nothing that depends on them, and
  neither does anything else:

  | Patch | The mistake |
  |---|---|
  | `ro-18` | The InvalidSpec condition is written only when the generation and the message have both changed |
  | `ro-20` | The second attempt to update a pod's ephemeral metadata does not wait |
  | `ro-24` | Unhealthy pods of old ReplicaSets are cleaned up newest ReplicaSet first |
  | `ro-32` | A Service that selects the right hash and lacks the managed-by annotation is left without it |

- **Two failures in the cluster runs are not counted**, because the failure
  text shows another cause. Under `ro-24`,
  `TestBlueGreenScaledWhileItWaitsForPromotion` failed on a write conflict
  of the controller while the second version was rolled out, before the
  assertion left conflicts out. Under `ro-32`,
  `TestSpecAndReplicaChangeSameTime` timed out waiting for `Healthy` with
  one pod in `ContainerCreating` for 73 seconds; its Rollout has no Service.
  Run again by name with the patch in, both tests pass 5 of 5 under either patch (run 46326251697).
- **A cluster run of the sample is one run of the whole suite with reruns
  off**, so a test that fails for another reason looks like a catch. For
  every patch with three or fewer failing tests the assertion messages were
  read: all are what the patch breaks, except the two above. The patches
  with ten or more failing tests break analysis or the pass for most
  Rollouts.
- **`ro-45` passes the whole suite.** It was run on a cluster because no
  unit test caught it at the time. `TestCanaryStatus` and
  `TestBlueGreenStatus` assert the message of the Progressing condition
  since, and catch it.
- **The sample is 42 mistakes, not a mutation run.** One mistake was
  written by hand into each block drawn; another mistake in the same block
  could go the other way.

## The tables

A cell has the number of tests that fail and the first two names.

### The sample

| Patch | Unit tests that go and fail with it (of 202) | Unit tests that remain and fail with it: without a fake (of 111) | on the fixture (of 35) | On a cluster |
|---|---|---|---|---|
| `ro-01-analysis-skip-inverted` | 30: `TestAbortRolloutOnErrorPostPromotionAnalysis`, `TestAbortRolloutOnErrorPrePromotionAnalysis` and 28 more | none | none | 33: `TestAnalysisWithArgs`, `TestAnalysisWithSecret` and 31 more |
| `ro-02-bluegreen-analysis-never-reconciled` | 9: `TestAbortRolloutOnErrorPostPromotionAnalysis`, `TestAbortRolloutOnErrorPrePromotionAnalysis` and 7 more | none | none | 10: `TestBlueGreenAbortAndUpdate`, `TestBlueGreenAnalysis` and 8 more |
| `ro-03-current-runs-not-remembered` | 26: `TestAbortRolloutOnErrorPostPromotionAnalysis`, `TestAbortRolloutOnErrorPrePromotionAnalysis` and 24 more | none | none | 27: `TestAnalysisWithArgs`, `TestAnalysisWithSecret` and 25 more |
| `ro-04-prepromotion-run-restarted-while-inconclusive` | 2: `TestBlueGreenHandlePause`, `TestRolloutPrePromotionAnalysisDoNothingOnInconclusiveAnalysis` | 1: `TestPrePromotionAnalysisRunAction` | none | not run |
| `ro-05-prepromotion-needs-new-run-inverted` | 5: `TestAbortRolloutOnErrorPrePromotionAnalysis`, `TestCreatePrePromotionAnalysisRun` and 3 more | 1: `TestPrePromotionAnalysisRunAction` | none | not run |
| `ro-07-failed-background-run-does-not-abort` | 1: `TestErrorConditionAfterErrorAnalysisRunBackground` | 1: `TestBackgroundAnalysisRunAction` | none | not run |
| `ro-08-step-run-of-previous-step-kept` | 1: `TestCreateAnalysisRunOnPromotedAnalysisStepIfPreviousStepWasAnalysisToo` | 1: `TestStepAnalysisRunAction` | none | not run |
| `ro-09-failed-step-run-does-not-abort` | 1: `TestErrorConditionAfterErrorAnalysisRunStep` | 1: `TestStepAnalysisRunAction` | none | not run |
| `ro-10-runs-of-rollout-not-returned` | 21: `TestAbortRolloutOnErrorPostPromotionAnalysis`, `TestAbortRolloutOnErrorPrePromotionAnalysis` and 19 more | none | none | 30: `TestAnalysisWithArgs`, `TestAnalysisWithSecret` and 28 more |
| `ro-11-bluegreen-pause-never-removed` | none | 1: `TestBlueGreenPause` | none | not run |
| `ro-12-pause-step-completion-inverted` | 8: `TestCanaryRolloutEnterPauseState`, `TestCanaryRolloutIncrementStepAfterUnPaused` and 6 more | 2: `TestCanaryStatus`, `TestCompletedCurrentCanaryStep` | none | not run |
| `ro-13-status-goes-on-after-promotion` | 1: `TestCanaryRolloutCreateFirstReplicasetWithSteps` | 1: `TestCanaryStatus` | none | not run |
| `ro-14-abort-step-index-one` | 5: `TestAbortRolloutAfterFailedExperiment`, `TestCancelAnalysisRunsWhenAborted` and 3 more | 1: `TestCanaryStatus` | none | not run |
| `ro-15-remarshal-returns-empty-rollout` | 151: `TestAbortRolloutAfterFailedExperiment`, `TestAbortRolloutOnErrorPostPromotionAnalysis` and 149 more | 1: `TestEquivalentPodTemplatesGetOneReplicaSetName` | 30: `TestBlueGreenAWSVerifyTargetGroupsNotYetReady`, `TestBlueGreenAWSVerifyTargetGroupsReady` and 28 more | not run |
| `ro-16-referenced-resources-error-inverted` | 13: `TestActiveServiceNotFound`, `TestCanaryRolloutWithInvalidCanaryServiceName` and 11 more | 2: `TestBlueGreenStatus`, `TestCanaryStatus` | none | not run |
| `ro-17-one-reference-error-ignored` | 3: `TestFailCreateBackgroundAnalysisRunIfInvalidTemplateRef`, `TestFailCreateBackgroundAnalysisRunIfMetricRepeated` and 1 more | none | none | 1: `TestRolloutInvalidAnalysisReference` |
| `ro-18-invalid-spec-written-only-when-both-changed` | none | none | none | none |
| `ro-19-nginx-stable-ingress-not-collected` | none | 1: `TestReferencedIngresses` | none | not run |
| `ro-20-ephemeral-metadata-retry-without-wait` | none | none | none | none |
| `ro-21-pause-step-always-over` | 5: `TestCanaryRolloutEnterPauseState`, `TestCanaryRolloutStatusHPAStatusFields` and 3 more | 3: `TestCanaryStatus`, `TestCompletedCanaryPauseStepInProgress` and 1 more | none | not run |
| `ro-22-replicasets-of-the-cache-not-copied` | 1: `TestGetReplicaSetsForRollouts_ReturnsCopy` | 1: `TestOwnReplicaSetsAreReturnedAsCopies` | none | not run |
| `ro-23-scaledown-deadline-never-removed` | 1: `TestFastRollback` | none | none | 2: `TestBlueGreenScaleDownDelayAndRollbackInsideIt`, `TestCanaryScaleDownDelay` |
| `ro-24-unhealthy-cleanup-newest-first` | none | none | none | none |
| `ro-25-scaledown-delay-count-inverted` | 1: `TestBlueGreenScaleDownLimit` | 2: `TestScaleDownDelayHelperWithoutAWrite`, `TestScaleDownDelayOfZeroKeepsTheReplicaSet` | none | not run |
| `ro-26-replicaset-reference-check-inverted` | 6: `TestBlueGreenAddScaleDownDelay`, `TestBlueGreenReadyToScaleDownOldReplica` and 4 more | 2: `TestCanaryOldReplicaSetPlans`, `TestReplicaSetIsReferenced` | 4: `TestCanaryAWSVerifyTargetGroupsReady`, `TestCanaryWithTrafficRoutingAddScaleDownDelay` and 2 more | not run |
| `ro-27-restart-requeue-for-past-times` | 4: `TestRestartDoNotDeleteOtherPods`, `TestRestartMaxUnavailable` and 2 more | 1: `TestRestartCheckEnqueueRollout` | none | not run |
| `ro-28-deployment-scale-zero-for-positive` | 2: `TestScaleDeployment`, `TestScaleDownProgressively` | 1: `TestMigratedDeploymentScale` | none | not run |
| `ro-29-deployment-scale-floor-one` | 1: `TestScaleDeployment` | 1: `TestMigratedDeploymentScale` | none | not run |
| `ro-30-target-group-verification-skipped` | none | none | 4: `TestBlueGreenAWSVerifyTargetGroupsNotYetReady`, `TestBlueGreenAWSVerifyTargetGroupsReady` and 2 more | not run |
| `ro-32-service-patched-without-annotation-check` | none | none | none | none |
| `ro-33-pause-stage-always-stops` | none | none | none | 11: `TestRolloutAbortStepsWhenAborted`, `TestRolloutAbortWhenStepFails` and 9 more |
| `ro-35-revision-sync-inverted` | 68: `TestAbortRolloutAfterFailedExperiment`, `TestCanaryPromoteFull` and 66 more | none | 23: `TestCanaryAWSVerifyTargetGroupsNotYetReady`, `TestCanaryAWSVerifyTargetGroupsReady` and 21 more | 114: `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress` and 112 more |
| `ro-36-rollback-window-reason-inverted` | none | 1: `Test_shouldFullPromote` | none | not run |
| `ro-37-target-verification-inverted` | 8: `TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet`, `TestBlueGreenHandlePause` and 6 more | 2: `TestBlueGreenStatus`, `Test_shouldFullPromote` | 2: `TestBlueGreenAWSVerifyTargetGroupsNotYetReady`, `TestBlueGreenAWSVerifyTargetGroupsReady` | not run |
| `ro-38-bluegreen-full-promotion-ignored` | 1: `TestBlueGreenPromoteFull` | 1: `TestBlueGreenStatus` | none | not run |
| `ro-39-bluegreen-never-completed` | 7: `TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet`, `TestBlueGreenHandlePause` and 5 more | 1: `TestBlueGreenStatus` | 1: `TestBlueGreenAWSVerifyTargetGroupsReady` | not run |
| `ro-40-completion-status-only-overwritten` | 2: `TestBlueGreenCompletedRolloutRestart`, `TestBlueGreenCreatesReplicaSet` | 2: `TestBlueGreenStatus`, `TestCanaryStatus` | none | not run |
| `ro-41-bluegreen-scaling-error-inverted` | 3: `TestBlueGreenRolloutIgnoringScalingUsePreviewRSCount`, `TestBlueGreenRolloutScaleUpdateActiveRS` and 1 more | none | none | 1: `TestBlueGreenScaledWhileItWaitsForPromotion` (since an assertion was added to it; before that the whole suite passed with the patch) |
| `ro-42-scaledown-deadline-kept-on-full-scaledown` | 1: `TestBlueGreenReadyToScaleDownOldReplica` | none | 1: `TestCanaryWithTrafficRoutingScaleDownLimit` | 3: `TestBlueGreenOldReplicaSetWithAnUnreadableDeadline`, `TestBlueGreenScaleDownDelayAndRollbackInsideIt` and 1 more |
| `ro-43-duration-tracking-skipped` | 75: `TestAbortRolloutAfterFailedExperiment`, `TestAbortRolloutOnErrorPostPromotionAnalysis` and 73 more | 4: `TestBlueGreenStatus`, `TestCanaryStatus` and 2 more | 4: `TestBlueGreenAWSVerifyTargetGroupsNotYetReady`, `TestCanaryAWSVerifyTargetGroupsNotYetReady` and 2 more | not run |
| `ro-44-waiting-for-scaledown-inverted` | none | none | none | 2: `TestCanaryScaleDownDelayWithProgressDeadline`, `TestRolloutGoodToBadUpdate` |
| `ro-45-progressing-message-inverted` | 19: `TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet`, `TestBlueGreenCompletedRolloutRestart` and 17 more | 2: `TestBlueGreenStatus`, `TestCanaryStatus` | none | none |

### The replay

| Patch | Unit tests that go and fail with it (of 202) | Unit tests that remain and fail with it: without a fake (of 111) | on the fixture (of 35) | On a cluster |
|---|---|---|---|---|
| `ro-46-duration-metric-counted-before-the-status-write` | 1: `TestPersistRolloutStatusDurationMetricEmittedAfterPatch` | none | none | 1: `TestRolloutDurationMetricFollowsTheStatusWrite` |

### The numbered patches

| Patch | Unit tests that go and fail with it (of 202) | Unit tests that remain and fail with it: without a fake (of 111) | on the fixture (of 35) | On a cluster |
|---|---|---|---|---|
| `01-setweight-step-ignores-progress-deadline` | none | 1: `TestStuckRolloutIsLookedAtAgain` | none | 2: `TestBlueGreenDuration_SupersededRollback`, `TestCanaryProgressDeadlineExceededWithPause` |
| `03-spec-paused-progressing-condition-flap` | none | 1: `TestPausedConditions` | none | 3: `TestBlueGreenAnalysis`, `TestBlueGreenDuration_SupersededRollback` and 1 more |
| `04-canary-scaling-ignored-while-paused` | 2: `TestCanaryRolloutScaleWhilePaused`, `TestHandleNilNewRSOnScaleAndImageChange` | none | none | 2: `TestRolloutScalingWhenPaused`, `TestSpecAndReplicaChangeSameTime` |
| `06-ephemeral-metadata-not-switched-to-stable` | 4: `TestSyncBlueGreenEphemeralMetadataInitialRevision`, `TestSyncBlueGreenEphemeralMetadataReplicaSetAlreadyPatched` and 2 more | 1: `TestEphemeralMetadataPlan` | none | 2: `TestEphemeralMetadata`, `TestScaleDownOnSuccess` |
| `07-progress-deadline-ignores-pending-scaledown` | none | none | none | 1: `TestCanaryScaleDownDelayWithProgressDeadline` |
| `08-scaledown-delay-revision-limit-off-by-one` | 1: `TestBlueGreenScaleDownLimit` | 1: `TestScaleDownDelayPlan` | 1: `TestCanaryWithTrafficRoutingScaleDownLimit` | 2: `TestBlueGreenScaleDownDelay`, `TestCanaryScaleDownDelay` |
| `09-abort-canary-service-reset-inverted` | 1: `TestCanarySVCSelectorsBasicCanaryAbortServiceSwitchBack` | 1: `TestCanaryServiceTarget` | 2: `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted`, `TestDynamicScalingDecreaseWeightAccordingToStepWeightsAvailabilityWhenAborted` | 3: `TestBlueGreenDuration_SupersededRollback`, `TestCanaryDynamicStableScale` and 1 more |
| `10-abort-scaledown-deadline-guard-inverted` | 2: `TestAbortScaleDownDelayDoesNotWedgeScalingEvent`, `TestReconcileNewReplicaSet` | 1: `TestNewReplicaSetPlan` | none | 7: `TestBlueGreenAnalysis`, `TestBlueGreenDuration_SupersededRollback` and 5 more |
| `11-bluegreen-autopromotion-seconds-not-awaited` | 3: `TestBlueGreenHandlePause`, `TestBlueGreenHandlePauseAutoPromoteWithConditions` and 1 more | 2: `TestActiveServiceTarget`, `TestBlueGreenPause` | none | 1: `TestBlueGreenKitchenSink` |
| `12-bluegreen-abort-keeps-active-on-new-rs` | 1: `TestBlueGreenAbort` | 1: `TestActiveServiceTarget` | none | 4: `TestBlueGreenAbortAndUpdate`, `TestBlueGreenDuration_Retry` and 2 more |
| `13-bluegreen-promoted-before-postpromotion-analysis` | none | 1: `TestBlueGreenStatus` | none | 5: `TestBlueGreenAbortAndUpdate`, `TestBlueGreenAnalysis` and 3 more |
| `14-failed-step-analysis-does-not-abort` | none | 1: `TestStepAnalysisRunAction` | none | 5: `TestBlueGreenDuration_SupersededRollback`, `TestCanaryFailInlineMultipleAnalysis` and 3 more |
| `15-inconclusive-background-analysis-does-not-pause` | 1: `TestPausedOnInconclusiveBackgroundAnalysisRun` | 1: `TestBackgroundAnalysisRunAction` | none | 2: `TestCanaryBackgroundAnalysisInvalidImageJob`, `TestCanaryInconclusiveBackgroundAnalysis` |
| `16-experiment-step-analysis-hash-args-swapped` | none | 1: `TestExperimentOfAStep` | none | 2: `TestBlueGreenDuration_SupersededRollback`, `TestRolloutWithExperimentAndAnalysis` |
| `18-restart-ignores-max-unavailable` | 1: `TestRestartMaxUnavailable` | none | none | 3: `TestBlueGreenAnalysis`, `TestBlueGreenDuration_SupersededRollback` and 1 more |
| `19-rollback-window-off-by-one` | none | 1: `TestRollbackWindow` | none | 3: `TestBlueGreenDuration_RollbackOutsideWindow`, `TestCanaryDuration_RollbackOutsideWindow` and 1 more |
| `21-pingpong-stable-not-flipped-on-promotion` | none | 1: `TestPingPongCanaryPromoteStable` | none | 5: `TestALBMesh_PingPong_StableCanary_Update`, `TestALBPingPongUpdate` and 3 more |
| `22-experiment-template-weights-not-routed` | none | none | 1: `TestRolloutWithExperimentStep` | 4: `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress` and 2 more |
| `23-header-mirror-route-steps-skipped-on-first-update` | none | none | 1: `TestRolloutReplicaIsAvailableAndGenerationNotBeModifiedShouldModifyVirtualServiceSHeaderRoute` | 7: `TestAPISIXCanarySetHeaderStep`, `TestAlbHeaderRoute` and 5 more |
| `25-duration-never-finished` | 8: `TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet`, `TestBlueGreenHandlePause` and 6 more | 3: `TestBlueGreenStatus`, `TestCanaryStatus` and 1 more | 1: `TestBlueGreenAWSVerifyTargetGroupsReady` | 19: `TestBlueGreenDuration_AutoPromotion`, `TestBlueGreenDuration_FullyPromoted` and 17 more |
| `26-duration-abort-not-completed` | 7: `TestAbortRolloutAfterFailedExperiment`, `TestAbortRolloutOnErrorPostPromotionAnalysis` and 5 more | 1: `TestStatusDuration` | none | 5: `TestBlueGreenDuration_Abort`, `TestBlueGreenDuration_Retry` and 3 more |
| `27-duration-restarted-by-scaling` | 9: `TestAbortRolloutAfterFailedExperiment`, `TestAbortRolloutOnErrorPostPromotionAnalysis` and 7 more | 1: `TestStatusDuration` | none | 9: `TestBlueGreenDuration_Abort`, `TestBlueGreenDuration_Retry` and 7 more |
| `28-workloadref-deployment-never-scaled-down` | 3: `TestScaleDeployment`, `TestScaleDownDeploymentOnSuccess` and 1 more | none | none | 4: `TestScaleDownOnSuccess`, `TestScaleDownProgressively` and 2 more |
| `29-invalid-spec-not-reported-degraded` | 9: `TestActiveServiceNotFound`, `TestCanaryRolloutResetProgressDeadlineOnRetry` and 7 more | none | none | 3: `TestFixInvalidSpec`, `TestWorkloadRef` and 1 more |
| `31-promote-full-not-carried-across-reconciles` | none | 2: `TestBlueGreenStatus`, `TestCanaryStatus` | none | 2: `TestBlueGreenPreviewReplicaCountPromoteFull`, `TestCanaryPromoteFull` |
| `33-progress-deadline-check-requeued-in-minutes` | 1: `TestRequeueStuckRollout` | 1: `TestStuckRolloutIsLookedAtAgain` | none | 9: `TestBlueGreenProgressDeadlineExceededWithPause`, `TestBlueGreenProgressDeadlineExceededWithoutPause` and 7 more |
| `34-restart-never-marked-complete` | 4: `TestRestartDoNotDeleteOtherPods`, `TestRestartMaxUnavailable` and 2 more | none | none | 1: `TestCompleteRolloutRestart` |
| `39-running-analysisruns-never-cancelled` | 7: `TestCancelAnalysisRunsWhenAborted`, `TestCancelBackgroundAnalysisRunWhenRolloutAnalysisHasNoTemplate` and 5 more | none | none | 3: `TestBackgroundAnalysisWithArgs`, `TestCanaryBackgroundAnalysis` and 1 more |
| `42-abort-not-cleared-on-fully-promoted-rollout` | 1: `TestHandleCanaryAbort` | 1: `TestCanaryStatus` | none | none |
| `43-dynamic-stable-scale-abort-weight-never-lowered` | none | none | 3: `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAbortedAndResetService` and 1 more | 4: `TestBlueGreenDuration_SupersededRollback`, `TestCanaryDynamicStableScale` and 2 more |
| `44-bluegreen-preview-never-scaled-up-after-resume` | 1: `TestPreviewReplicaCountHandleScaleUpPreviewCheckPoint` | 1: `TestScaleUpPreviewCheckPoint` | none | 4: `TestBlueGreenDuration_SupersededRollback`, `TestBlueGreenKitchenSink` and 2 more |
| `45-bluegreen-promote-full-waits-for-post-promotion-analysis` | 1: `TestBlueGreenPromoteFull` | 1: `TestBlueGreenStatus` | none | 2: `TestBlueGreenPromoteFull`, `TestRolloutWithMaxSurgeScalingDuringUpdate` |

