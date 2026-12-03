<!--
This review was written by a separate agent that had the code, the old tests,
the tests named for them in test/migration-ledger.yaml and the rows of the
ledger, and not the author's surveys or reasoning. It is committed as it was
written; its first paragraph is about a file it could not write. Paths under
"scratchpad" in it are the review's own working files, which are not in the
repository. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added. The review is of the tree at
`edb51dba`; several things it describes are no longer so.
-->

**Report file not written.** The Write tool refused `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-rollout/report-2.md` ("Subagents should return findings as text, not write report files"), and I did not work around the refusal. The full report is below; please save it from here.

# Review 2: old tests of `rollout/canary_test.go`, `bluegreen_test.go`, `service_test.go` (77 tests)

All 77 were read. Line numbers refer to commit `edb51dba`, in my worktree `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-rollout/work-2/wt`.

**The main checkout moved while I worked.** `/home/user/argo-rollouts` went from `edb51dba` to `98ebec24` (three commits). They add one line to `TestScaleUpPreviewCheckPoint`, a known-failure probe `TestBlueGreenNextVersionWaitsForItsOwnPromotion`, and two skip entries. None changes a verdict below.

**How I checked.** All 77 old tests pass at `edb51dba`. "ran" means I broke the production line in my worktree, ran the tests that remain (every test of `rollout/*_logic_test.go`, plus `TestShouldVerifyTargetGroups`, `TestIsDynamicallyRollingBackToStable` and `TestPingPongCanaryPromoteStable` where relevant) and the old tests, then reverted. Cluster tests are judged by reading.

Shared gap labels used in the table (details in section 2):

- **G1** the `Available` condition.
- **G2** `Progressing` = True/ReplicaSetUpdated with the message naming the ReplicaSet, written when a pass makes progress.
- **G3** `Progressing` = True/NewReplicaSetCreated, written when the ReplicaSet is created.
- **G4** the call of `EmitRolloutDuration` itself.
- **G5** the `revision-history` annotation.
- **G6** the AWS target-group verification glue.

File abbreviations: SL `rollout/status_logic_test.go`, CL `canary_logic_test.go`, BL `bluegreen_logic_test.go`, DL `duration_logic_test.go`, SD `scaledown_logic_test.go`, SV `service_logic_test.go`, RF `references_logic_test.go`, CO `conditions_logic_test.go`, SY `sync_logic_test.go` (all in `rollout/`); RCB `test/e2e/rollout_canary_bluegreen_test.go`, RC `test/e2e/rollout_controller_test.go`, F `test/e2e/functional_test.go`, C `test/e2e/canary_test.go`, D `test/e2e/duration_test.go`, A `test/e2e/analysis_test.go`. "unnamed" means the row does not name that test.

## 1. Table

### rollout/canary_test.go

| # | test | what it asserts | where asserted now | verdict | how |
|---|---|---|---|---|---|
| 1 | TestCanaryRolloutBumpVersion | Canary, no steps, template changed: ReplicaSet created with 0 replicas and revision 2, Rollout revision annotation "2", Progressing=NewReplicaSetCreated with message, then scaled to 1 | SY:64, :87-93; F:544, :556-558; event reasons F:95-101. Rollout annotation value only RC:918 (unnamed). G3 nowhere | partial | reading; ran G3 |
| 2 | TestReconcileCanaryStepsHandleBaseCases | `reconcileCanaryPause` is false with no steps and with the index past the last step; no client call | CL:118-124 (context has no client) | equivalent | ran (base case inverted: TestCanaryPauseStep fails) |
| 3 | TestCanaryRolloutEnterPauseState | Reaching a pause step: pauseCondition with start time, controllerPause, phase Paused, message, manualPauseStartedAt; conditions incl. Available=True | SL:267-282; CL:107; RCB:177-195. G1 nowhere | partial (G1 only) | reading; ran G1 |
| 4 | TestCanaryRolloutNoProgressWhilePaused | Paused canary: one status patch (content unchecked), no ReplicaSet write | RCB:196-206 | equivalent | reading |
| 5 | TestCanaryRolloutUpdatePauseConditionWhilePaused | Paused canary with all conditions: the patch is observedGeneration only | RCB:198-206 | equivalent | reading |
| 6 | TestCanaryRolloutResetProgressDeadlineOnRetry | Abort taken back: Progressing becomes Unknown/RolloutRetry; phase Progressing in the same write | CO:114-118; write happens CO:165-170; phase leaves Degraded F:76-78 | equivalent | reading |
| 7 | TestCanaryRolloutIncrementStepAfterUnPaused | Resumed pause step: step index 1, controllerPause cleared; conditions | SL:200-211; CL:128, :328; C:57-58. G1, G2 nowhere | partial (G1, G2 only) | reading; ran |
| 8 | TestCanaryRolloutUpdateStatusWhenAtEndOfSteps | Steps done, new ReplicaSet full: stableRS, Healthy, Completed, duration Promoted with finishedAt; metric emitted once | SL:131-149; DL:68-72; D:121-128. G1, G2 nowhere; G4 | partial (G1, G2; G4) | reading; ran |
| 9 | TestResetCurrentStepIndexOnStepChange | Template and steps change after steps were done: index 0, new pod and step hash, rolloutStartedAt now; metric once | SL:284-312; D:295. Superseded metric only DL:102-108 (unnamed). G1, G2 nowhere; G4 | partial | reading; ran |
| 10 | TestResetCurrentStepIndexOnPodSpecChange | Same without the step change | SL:284-301; DL:102-108; D:295; C:612-618. G1, G2 nowhere; G4 | partial (G1, G2; G4) | reading; ran |
| 11 | TestCanaryRolloutCreateFirstReplicasetNoSteps | New Rollout, no steps: ReplicaSet created (NewReplicaSetCreated), stableRS = currentPodHash, no step index, rolloutStartedAt, Available=False, no metric | Named F:35-116 gives Healthy and the event list only. Status fields SL:450-473 (unnamed). G1, G2, G3 nowhere | partial | reading; ran |
| 12 | TestCanaryRolloutCreateFirstReplicasetWithSteps | Same with steps: currentStepIndex = number of steps | Named D:44-65 gives Healthy and duration only. Step index SL:474-489 (unnamed); F:93-115 event list (unnamed). G1, G2, G3 nowhere | partial | reading; ran |
| 13 | TestCanaryRolloutWithMaxWeightInTrafficRouting | maxTrafficWeight 100/1000: ReplicaSet created at 0, scaled to 1 / 2; NewReplicaSetCreated | Arithmetic `utils/replicaset/maxweight_test.go:30-31`. No test drives the controller with maxTrafficWeight. G3 nowhere | partial | reading |
| 14 | TestCanaryRolloutCreateNewReplicaWithCorrectWeight | setWeight 10 of 10: created at 0, scaled to 1; NewReplicaSetCreated | C:101; `utils/replicaset/canary_test.go:73` table. G3 nowhere | partial (G3 only) | reading |
| 15 | TestCanaryRolloutScaleUpNewReplicaWithCorrectWeight | setWeight 40 of 5: new ReplicaSet 1 → 2 | C:101-111; utils table | equivalent | reading |
| 16 | TestCanaryRolloutScaleDownStableToMatchWeight | maxSurge 0, maxUnavailable 1: stable goes 10 → 9 first | Named C:88-112 has no maxSurge 0. Asserted `utils/replicaset/canary_test.go:184` (unnamed) | partial (row wrong) | reading |
| 17 | TestCanaryRolloutScaleDownOldRs | Third version while the second is canary: intermediate ReplicaSet → 0 | C:616-618; F:557 | equivalent | reading |
| 18 | TestCanaryRolloutScaleDownOldRsDontScaleDownTooMuch | Budget of 6 over two old ReplicaSets of 5: one → 0, one → 4 | SD:310; SD:380-383 | equivalent | reading |
| 19 | TestCanaryDontScaleDownOldRsDuringInterruptedUpdate | Traffic-routed, old ReplicaSet still named by the weights: not scaled | SD:426-428, :435-437 | equivalent | ran (check removed: TestCanaryOldReplicaSetPlans fails) |
| 20 | TestCanaryScaleDownOldRsDuringInterruptedUpdate | Same, nothing names it: → 0 | SD:430-432 | equivalent | reading |
| 21 | TestRollBackToStable | Template set back to stable: ReplicaSet revision 3 and revision-history "1"; steps skipped, FastRolledBack, no metric yet | Outcome D:327-336; revision 3 C:813. Status of that pass SL:314-330, DL:117-125 (unnamed). G5, G1, G2 nowhere | partial | reading; ran G5 |
| 22 | TestRollBackToActiveReplicaSetWithinWindow | Rollback to an older active ReplicaSet inside the window: currentPodHash, steps skipped | SL:363-376 | equivalent | reading |
| 23 | TestGradualShiftToNewStable | Steps done, new 4/10, maxSurge 3: stable 9 → 6, nothing promoted | Surge honoured C:284, :293. "Nothing promoted" SL:151-162 (unnamed); arithmetic utils table (unnamed). G1 nowhere | partial | reading; ran G1 |
| 24 | TestRollBackToStableAndStepChange | As 21 plus new step hash | SL:332-345; DL:117-125. Revision 3 only C:813, RCB:440 (unnamed). G5, G1, G2 nowhere | partial | reading; ran G5 |
| 25 | TestCanaryRolloutIncrementStepIfSetWeightsAreCorrect | setWeight met: index 1; conditions | SL:180-188; CL:244; F:104. G1, G2 nowhere | partial (G1, G2 only) | ran |
| 26 | TestSyncRolloutWaitAddToQueue | Timed pause, 10 s left: Rollout enqueued again | CL:139-145 (asserts the delay too) | equivalent | ran (requeue removed: TestCanaryPauseStep fails) |
| 27 | TestSyncRolloutIgnoreWaitOutsideOfReconciliationPeriod | Pause ends after the resync: not enqueued | CL:164-169 | equivalent | reading |
| 28 | TestSyncRolloutWaitIncrementStepIndex | Timed pause over: index +1, pauseConditions and controllerPause cleared | F:111-112; D:121. controllerPause only SL:213-225 (unnamed) | partial (row incomplete) | reading |
| 29 | TestCanaryRolloutStatusHPAStatusFields | HPAReplicas and selector of a paused canary | SL:164-178; RCB:189-190 | equivalent | reading |
| 30 | TestCanaryRolloutWithCanaryService | Canary Service pointed at the ReplicaSet | C:819-821, :837-839 | equivalent | reading |
| 31 | TestCanarySVCSelectors | Unmanaged canary Service switched only when the new ReplicaSet is fully available | SV:55-60, :128 | equivalent | ran (availability check removed: TestServiceSwitchIsDue fails) |
| 32 | TestCanarySVCSelectorsBasicCanaryAbortServiceSwitchBack | Basic canary: canary Service on new; after abort on stable | SV:128-131; C:595 | equivalent | ran (TestCanaryServiceTarget fails) |
| 33 | TestCanaryRolloutWithInvalidCanaryServiceName | Missing canary Service: InvalidSpec with exact message; sync errors | RCB:353-376 | equivalent | reading |
| 34 | TestCanaryRolloutWithStableService | Stable Service pointed at the stable ReplicaSet | C:821, :839 | equivalent | reading |
| 35 | TestCanaryRolloutWithInvalidStableServiceName | Missing stable Service: InvalidSpec message | RF:119-121; RCB:353-360 | equivalent | reading |
| 36 | TestCanaryRolloutWithPingPongServices | pingPong: one Service is patched to the new ReplicaSet | Named `aws_test.go:71-96` asserts Ingress weights only (`assertWeights` :191-212). Service selector nowhere | **not covered** | ran (ping/pong switch removed: every remaining unit test passes); e2e by reading |
| 37 | TestCanaryRolloutWithInvalidPingServiceName | Ping Service missing: InvalidSpec condition with message | Error text RF:131-133. That it becomes an InvalidSpec condition only RCB:353-360, RC:331-344 (unnamed). Order with both missing not asserted | partial (row incomplete) | reading |
| 38 | TestCanaryRolloutWithInvalidPongServiceName | Same for pong | RF:135-137; same remark | partial (row incomplete) | reading |
| 39 | TestCanaryRolloutScaleWhilePaused | Scaled 5 → 10 while paused: stable → 8, pause kept | C:103-111 | equivalent | reading |
| 40 | TestResumeRolloutAfterPauseDuration | 60 s pause over: index 2, controllerPause cleared | F:111-114; D:121. controllerPause only SL:223 (unnamed) | partial (row incomplete) | reading |
| 41 | TestNoResumeAfterPauseDurationIfUserPaused | spec.paused holds an expired timed pause; "manually paused", manualPauseStartedAt | RCB:274-290 | equivalent | reading |
| 42 | TestHandleNilNewRSOnScaleAndImageChange | Replicas and template change together: no crash, converges | F:1892-1914 | equivalent | reading |
| 43 | TestHandleCanaryAbort | (a) Abort mid-update: stable scaled up, index 0, Degraded, RolloutAborted message. (b) Abort on a promoted Rollout taken off, duration Promoted, metric once | (a) F:75-76, :106-110; C:661-664. (b) `istio_test.go:294-318`. Message, abortedAt, duration only SL:395-439 (unnamed). G1 nowhere; G4 | partial | reading; ran G1 |

### rollout/bluegreen_test.go

| # | test | what it asserts | where asserted now | verdict | how |
|---|---|---|---|---|---|
| 44 | TestBlueGreenCompletedRolloutRestart | First ReplicaSet of a blue-green: created (NewReplicaSetCreated), preview Service switched, scaled, stableRS, selector, previewSelector, Available=False, no metric | SL:874-888, :628-643; SY:47-85; F:724, :736-741; D:463-480. G1, G2, G3 nowhere | partial (G1-G3 only) | ran |
| 45 | TestBlueGreenCreatesReplicaSet | Same from an empty condition list | Named F:715-749, D:463-480 give outcome and events. First-pass status SL:874-888 (unnamed). G1, G2, G3 nowhere | partial | ran |
| 46 | TestBlueGreenSetPreviewService | Preview Service patched to the desired ReplicaSet | A:235 (`ExpectPreviewRevision`) | equivalent | reading |
| 47 | TestBlueGreenProgressDeadlineAbort | Deadline passed with progressDeadlineAbort: abort, Degraded, "has timed out progressing" | F:1002-1005 (abort, pods gone). Message and event only SL:736-766 (unnamed) | partial (row incomplete) | reading |
| 48 | TestSetServiceManagedBy | Body identical to 46; asserts the patch has no managed-by, not what its name says | A:235; annotation `service_controller_test.go:154-178` | equivalent | reading |
| 49 | TestBlueGreenHandlePause (11 subtests) | Pause added or not, status while paused, auto-promotion after the delay, spec.paused holds it, first deploy not paused, resume: Resumed condition, pause seconds, active switch, promoted status, metric | Decisions BL:80-224; SV:204-311; RCB:214-250, :304-337. Promoted status SL:645-670, selector BL:387, Paused/Resumed CO:58, :69-72, pause seconds DL:296-303 (all unnamed here). G1, G2 nowhere; G4 | partial | ran (fast-track mutation: TestBlueGreenPause fails; G1, G2) |
| 50 | TestBlueGreenAddScaleDownDelayToPreviousActiveReplicaSet | Promotion pass without pause: active switched, stableRS, selector, Healthy, duration, metric once; old ReplicaSet untouched in that pass | F:726-748. Selector BL:387, duration SL:645-657 (unnamed). G1, G2 nowhere; G4 | partial | ran |
| 51 | TestBlueGreenRolloutStatusHPAStatusFieldsActiveSelectorSet | Paused blue-green: HPA/ready/available/selector of the active ReplicaSet, replicas 2, updated 1 | BL:383-385; RCB:513-522. replicas/updatedReplicas only F:730 (unnamed) | partial (row incomplete) | reading |
| 52 | TestBlueGreenRolloutStatusHPAStatusFieldsNoActiveSelector | No active ReplicaSet: counts over all, selector "foo=bar", Available=False | BL:397-399. Base counts only SL:172-175 (unnamed). G1, G2 nowhere | partial | ran G2 |
| 53 | TestBlueGreenRolloutScaleUpdateActiveRS | Scaled mid-update: both ReplicaSets updated | RCB:513-518 | equivalent | reading |
| 54 | TestBlueGreenRolloutScaleUpdateStableRS | Scaled while old is stable and new is active: both updated | RCB:610-621 | equivalent | reading |
| 55 | TestBlueGreenStableRSReconciliationShouldNotScaleOnFirstTimeRollout | First deploy: the action sequence and a log line (its patch was compared with nothing) | F:736-741 (one ScalingReplicaSet for revision 1). The log line is asserted nowhere and is not behaviour | equivalent | reading |
| 56 | TestPreviewReplicaCountHandleScaleUpPreviewCheckPoint | (a) Checkpoint true once preview pods are there. (b) Checkpoint reset once the active Service is switched. (c) Preview scaled to full after the checkpoint | (a) BL:277-280. (b) nowhere. (c) only RCB:571-575, `bluegreen_test.go:283-333` (unnamed) | partial; (b) lost | ran (promoteStable keeps the flag: every remaining unit test passes) |
| 57 | TestBlueGreenRolloutIgnoringScalingUsePreviewRSCount | Scaled while waiting: preview stays at previewReplicaCount, its desired-replicas annotation follows | RCB:555-565 | equivalent | reading |
| 58 | TestBlueGreenRolloutCompleted | Promoted and available: Healthy=True, Progressing=NewReplicaSetAvailable | Healthy=True F:1220-1224. Progressing reason only SL:666 (unnamed); message nowhere; G1 | partial | ran G1 |
| 59 | TestBlueGreenRolloutCompletedFalse | Waiting for promotion: Healthy=False, Completed=False | F:1213-1217; F:744 | equivalent | reading |
| 60 | TestBlueGreenUnableToReadScaleDownAt | Unreadable deadline: scaled to 0 at once | SD:181-184; RCB:471-495 | equivalent | reading |
| 61 | TestBlueGreenNotReadyToScaleDownOldReplica | Deadline ahead: kept | RCB:408-416 | equivalent | reading |
| 62 | TestBlueGreenReadyToScaleDownOldReplica | Deadline past: scaled to 0, annotation removed | RCB:415-419 | equivalent | reading |
| 63 | TestFastRollback | Rollback inside the delay: deadline removed, nothing else | RCB:434-460 | equivalent | reading |
| 64 | TestBlueGreenScaleDownLimit | scaleDownDelayRevisionLimit 1: the oldest goes to 0 | SD:135-141; F:913-933 | equivalent | reading |
| 65 | TestBlueGreenAbort | Abort after the switch: active Service back on stable, selector, Degraded, message | A:406-411, :588-592. Selector BL:383, message SL:710-722 (unnamed). G1 nowhere | partial | ran G1 |
| 66 | TestBlueGreenHandlePauseAutoPromoteWithConditions | 49's auto-promotion from a status that says Completed | BL:139; SL:645-670. Service target SV:240-248, selector BL:387 (unnamed). G1, G2 nowhere | partial | ran |
| 67 | TestBlueGreenAddScaleDownDelay | After promotion: old ReplicaSet gets a deadline 30 s ahead (default); no Rollout write | RCB:408-411 (explicit 10 s). Default 30 s only SD:66-69 (unnamed) | partial (row incomplete) | reading |

### rollout/service_test.go

| # | test | what it asserts | where asserted now | verdict | how |
|---|---|---|---|---|---|
| 68 | TestGetPreviewAndActiveServices | Both Services returned; preview or active missing gives an error; "No Active Svc" gives an error | Missing ones RF:97-108. `getPreviewAndActiveServices` has no unit test left (every blue-green cluster test goes through it). Subtest 4 asserts nothing about its name | partial (row incomplete) | ran a probe (see section 3) |
| 69 | TestActiveServiceNotFound | InvalidSpec, Degraded, exact message | RC:236-240, :331-344 | equivalent | reading |
| 70 | TestPreviewServiceNotFound | Same for preview | RC:241-245, :331-344 | equivalent | reading |
| 71 | TestBlueGreenAWSVerifyTargetGroupsNotYetReady | Targets not all registered: not promoted, message "waiting for post-promotion verification", event TargetGroupUnverified | Status given the flag SL:672-682. That the flag follows the verification, and the event: nowhere (G6) | partial | ran G6 |
| 72 | TestBlueGreenAWSVerifyTargetGroupsReady | All registered: promoted, events TargetGroupVerified and RolloutCompleted, metric once | SL:685-688, :645-657. Event TargetGroupVerified nowhere (G6); G4 | partial | ran |
| 73 | TestCanaryAWSVerifyTargetGroupsNotYetReady | ALB canary promoted, not verified: old ReplicaSet gets no deadline; event | "Verification needed" SD:574. The gate and the event nowhere (G6) | partial | ran G6 |
| 74 | TestCanaryAWSVerifyTargetGroupsReady | Verified: old ReplicaSet gets its deadline; event | SD:574; deadline plan SD:459-461. Gate and event nowhere (G6) | partial | reading |
| 75 | TestCanaryAWSVerifyTargetGroupsSkip | Old ReplicaSet already has a deadline: no verification, no call, no event | SD:577-579 | equivalent | reading |
| 76 | TestDelayCanaryStableServiceLabelInjection | Unmanaged Services get the hash only when all pods are available | SV:55-58; RC:791-819 | equivalent | ran |
| 77 | TestDelayCanaryStableServiceDelayOnAdoptedService | Managed Services follow with one pod, not with none | SV:64-65; RC:821-846 | equivalent | reading |

## 2. Gaps

**Asserted nowhere after the deletion (seven losses):**

- **Ping/pong Service selector (36, not covered).** Nothing asserts that the Service in the canary role gets the new ReplicaSet's hash. No remaining test calls `reconcilePingAndPongService`; the three ping-pong cluster tests assert weights only.
  - Close: in `TestALBPingPongUpdate`, after `WaitForRolloutCanaryStepIndex(1)`, assert `pong-service` selects `status.currentPodHash`, and `ping-service` after the second update.
- **G6, target-group verification glue (71-74).** After the deletion nothing calls `awsVerifyTargetGroups` or `canProceedWithScaleDownAnnotation`; `rollout/service_test.go` is the only test file that turns verification on. With "an unverified target group counts as verified", every remaining test passes, `utils/aws` included.
  - Lost: that `targetsVerified` follows the registration result; the events TargetGroupUnverified and TargetGroupVerified; the requeue; for canary, that the old ReplicaSet gets no deadline until verification passes.
  - Close: keep these four tests (no cluster test can stand in without AWS), or split the function so that "bindings, endpoints, result → flag, events, requeue" and the canary gate take plain values.
- **Checkpoint reset on promotion (56b).** With `promoteStable` no longer clearing `scaleUpPreviewCheckPoint`, every remaining unit test passes. No cluster test does two promoted updates with `previewReplicaCount`. Because SL:797-814 pins that the flag is not reset on a template change, this reset is the only thing that clears it.
  - Close: in SL:645, set `PreviewReplicaCount` and the flag true, and assert it false after promotion.
- **G5, `revision-history` annotation (21, 24).** With the write removed, `utils/annotations` tests and all logic tests pass.
  - Close: one case in `utils/annotations` (revision 1 → 3 gives history "1"), or one assertion next to RCB:440.
- **G1, `Available` condition.** With it forced to False, every remaining unit test passes; 29 of the 77 old tests fail. No cluster test reads it.
  - Tests that asserted it explicitly: 3, 7-12, 21, 23-25, 43-45, 49, 50, 52, 58, 65, 66.
  - Close: assert it in SL:164 (False), SL:131 (True), SL:628 (True) and SL:874 (False).
- **G2, `Progressing` = ReplicaSetUpdated on progress.** With the write removed, every remaining unit test passes; 15 old tests fail (7-12, 21, 24, 25, 44, 45, 49, 50, 52, 66).
  - Close: in SL:180, assert "True ReplicaSetUpdated" and the message with `newRS.Name`.
- **G3, `Progressing` = NewReplicaSetCreated at creation (1, 11-14, 44, 45).** Only the event of the same reason is asserted, by reason (F:96, :101, :738, :743). It lives in `createDesiredReplicaSet`, which no unit test reaches, and on a cluster it lasts one pass.
  - Close: build the condition in a function that takes the ReplicaSet name and test that, or record it as `dropped:` with that reason.

**Weakly held:**

- **G4, metric emission (8, 9, 10, 43, 49, 50, 72).** The named unit tests assert `c.pendingDurationMetric` only. With `EmitRolloutDuration` never called, every remaining unit test passes and these 7 old tests fail. The call is asserted only by `TestRolloutDurationMetricFollowsTheStatusWrite` (RC:1042): abort case only, in-process only, not yet passed, and named in none of these rows.
  - Close: name it in the rows and get it green.

**Not lost, but the row does not name the test that asserts it:**

| # | add to the row |
|---|---|
| 1 | TestRolloutRevisionHistoryLimit |
| 9, 43, 45, 47 | TestStatusDuration (9); TestCanaryStatus (43); TestBlueGreenStatus (45, 47) |
| 11, 12, 21, 23, 28, 40 | TestCanaryStatus (and TestStatusDuration for 21) |
| 16, 23 | `utils/replicaset:TestCalculateReplicaCountsForCanary` |
| 24 | TestCanaryDynamicStableScaleRollbackToStable |
| 37, 38 | TestCanaryWithAMissingServiceIsInvalidUntilItExists |
| 49 | TestBlueGreenStatus, TestBlueGreenScaleStatus, TestPausedConditions, TestStatusDuration |
| 50, 65, 66 | TestBlueGreenStatus (50, 65), TestBlueGreenScaleStatus (all three), TestActiveServiceTarget (66) |
| 51, 52 | TestBlueGreenUpdate (51); TestCanaryStatus (52) |
| 56 | TestBlueGreenPreviewReplicaCountScaledWhileItWaits, TestBlueGreenPreviewReplicaCount |
| 58 | TestBlueGreenStatus (its message stays unasserted) |
| 67 | TestScaleDownDelayPlan |
| 68 | any blue-green cluster test |

## 3. Wrong or weak

**Named tests that could not fail for the behaviour in question:**

- **36:** `TestALBPingPongUpdate` reads the Ingress annotation only.
- **12:** `TestCanaryDuration_InitialRollout` has steps "setWeight 50, pause 1s" and a 10 s wait; it reaches Healthy whether or not the first deploy skips its steps.
- **11:** `TestRolloutAbortRetryPromote` has steps; the no-steps status is not in it.
- **16:** `TestRolloutScalingWhenPaused` uses the default maxSurge.
- **23:** `TestRolloutBadToGoodUpdate` asserts the end state only.
- **47:** `TestBlueGreenExceedProgressDeadlineAbort` checks `len(Conditions) == 4`, not what they say.
- **4, 5 and 49d-f, h:** `ExpectControllerQuiet` waits for 5 s without writes and then watches 5 s in which nothing makes the controller reconcile. It shows that there is no write loop and that the final state is as asserted. It does not show that a reconcile of a paused Rollout writes nothing, which is what the old "patch is observedGeneration only" tests showed.
  - Close: take the write count, call `PokeRollout()` (`test/fixtures/rollout_scenarios_c.go:56`), then `ExpectNoControllerWritesSince`, as `TestRolloutBeingDeletedIsLeftAlone` does.
  - Both tests are skipped when the controller is a separate process.

**Rows that name whole groups.** Several named tests have nothing to do with the old test:

- `TestStatusDurationBlueGreen` for canary tests 8, 10, 22, 24.
- `TestBlueGreenStatus` for canary AWS tests 73-75, and `TestNeedsTargetGroupVerification` for blue-green 71, 72.
- `TestScaleUpPreviewCheckPoint` and `TestBlueGreenPauseIsOverOncePreviewCheckPointIsPassed` for 51, 52.
- `TestReferencedIngresses`, `TestInvalidAnalysisReferences`, `TestReferencedMappingsAndMeshesWithoutACluster` for 68.

**Old tests that assert something other than their name:**

- **68, subtest "Invalid Spec: No Active Svc":** its error is not about the active Service. With a fresh fixture, a blue-green Rollout with an empty `activeService` gives no error from `newRolloutContext` (ran a probe). In the old test the error is most likely the "already exists" of the ReplicaSet the first subtest created, with informers not started. Nothing to carry over; but an empty `activeService` is not rejected at this point, if anyone thought it was.
- **48:** body is that of 46 (the ledger says so).
- **50:** the name says a scale-down delay is added; the body asserts the promotion pass, in which the old ReplicaSet is not touched.
- **55:** asserts a log line.
- **18, 43a, 60, 62:** the variable names say one ReplicaSet and the assertion is on whichever update came first; outcomes are as in the table.

**Replacement tests that state as intended something that looks like a defect** (each says so in a comment):

- SL:797-814: `scaleUpPreviewCheckPoint` is not reset when the pod template changes, so the next version's pause counts as over. Together with the 56b gap, nothing guards the flag's life cycle.
- SL:816-832: an active Service without a hash mid-update makes the waiting version stable (upstream 4750).
- SL:522-543: `promoteFull` stays set on a stable Rollout while pods are missing.
- SD:79-92 and SD:253-270: `scaleDownDelaySeconds: 0` keeps the old ReplicaSet and requeues at once, every pass (upstream 1992).
- CL:249-262: a setWeight step counts as done on a ReplicaSet status older than its last change.

**Not a defect, but a difference.** SL:448-473 says a first deploy takes two passes; old tests 11 and 12 saw one, because their fixture already had the step hash in the status. The unit test starts from an empty status, as a cluster does.

## 4. Counts

| verdict | count | tests |
|---|---|---|
| equivalent | 39 | 2, 4, 5, 6, 15, 17-20, 22, 26, 27, 29-35, 39, 41, 42, 46, 48, 53-55, 57, 59-64, 69, 70, 75-77 |
| partial | 37 | see split below |
| not covered | 1 | 36 |
| nothing to cover | 0 | (one subtest of 68 only) |
| not reviewed | 0 | |

Split of the 37 partial:

- **28 where something is asserted nowhere:**
  - only conditions G1-G3 (21 tests): 1, 3, 7-14, 23, 25, 43-45, 49, 50, 52, 58, 65, 66;
  - more than that (7 tests): 21, 24 (G5), 56 (checkpoint), 71-74 (G6).
- **9 where the behaviour is asserted but by a test the row does not name:** 16, 28, 37, 38, 40, 47, 51, 67, 68.

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `edb51dba`. What was changed for it is in `3435fdd1` (the
target-group split, the conditions, the ping and pong scenario), `231e82ca`
(unit tests), `29131ed0` (cluster tests) and the commit that adds this file
(the rows of the ledger).

| Point of the review | What was done |
|---|---|
| 36, the Service a ping-pong canary gives its new version to: asserted nowhere | A new scenario, `TestPingPongServicesFollowTheVersions`: which of the two Services selects the new version, over two updates and a promotion |
| G6, what the controller makes of the verification of AWS target groups (71 to 74) | `awsVerifyTargetGroups` is split, without a change of behaviour: the three calls stay, and what is made of the answers is `noteTargetGroupVerification`, with `TestNoteTargetGroupVerification` (9 rows; 14 of 14 seeded mistakes) and `TestAreTargetsVerified`. The four old tests stay as well, until the traffic routers are done: in them AWS's answer decides what the controller does next, and no cluster of the CI has target groups. 75 goes, as the review found it equivalent |
| 56b, the preview checkpoint goes at the promotion | A case of `TestBlueGreenStatus`. The review's mutant, `promoteStable` no longer clearing the field, changes nothing: the status of a pass starts without the field, and the line repeats that. The new case fails when the field is worked out at a promotion too |
| G5, the `revision-history` annotation | `TestRevisionOfTheNewReplicaSet` in `utils/annotations` (8 rows; 8 of 8) |
| G1, the `Available` condition; G2, `Progressing` when a pass moved something | Asserted with their messages in twelve cases of `TestCanaryStatus` and `TestBlueGreenStatus` (12 of 13 seeded mistakes; the one left is the line of 56b) |
| G3, `Progressing` = NewReplicaSetCreated when the ReplicaSet is made | A new scenario, `TestRolloutNotesItsReplicaSetInTheProgressingCondition`. The condition lasts one status write; the test has the later status patches fail and reads what the update left. It needs the controller inside the test binary |
| G4, the call that emits the duration metric | The rows name `TestRolloutDurationMetricFollowsTheStatusWrite`, which has passed since (5 of 5, fork run 46313020518). It is the abort only, and in-process only, as the review says |
| Rows that do not name the test that asserts the behaviour (the table of section 2) | Each named test is added to its row |
| 13, maxTrafficWeight | The old test stays, on the fixture, until the traffic routers are done: it is the only one that runs the controller on a Rollout with maxTrafficWeight |
| 4, 5 and 49: a quiet controller is not a reconcile that writes nothing | Both scenarios now give the Rollout a label, wait until the controller has begun a reconcile of that version, and fail on any write after it (`reconciledWithoutAWrite`) |
| Named tests that cannot fail for the behaviour (11, 12, 16, 23, 47) | The rows keep them and also name the test that can. A row lists what asserts the old test's behaviour taken together; the names that add little were not taken out |
| Rows that name whole groups of tests | Left as they are. The rows come from the groups the tests were written in, and a group's tests are named on every row of the group |
| 68, the subtest "No Active Svc" | The row has a note |
| Replacement tests that state as intended what looks like a defect | The checkpoint that outlives a change of the pod template was run on a cluster and is a defect: a version goes to production without a promotion (`../fix-plans/bluegreen-next-version-promoted-without-asking.md`). The others are listed in `results.md` |

The cluster tests that are new or changed ran three times on the fork with
reruns off: all 19 pass 3 of 3 (fork run 46319089405, commit `29131ed0`, Kubernetes 1.37, controller inside the test binary).
