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

**The report file was not written.** The Write tool refused `report-1.md` ("subagents should return findings as text, not write report files"), and I did not work around the refusal through the shell. The full report is below; please save it to `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-rollout/report-1.md` yourself.

# Review 1: `rollout/analysis_test.go` and `rollout/experiment_test.go` (64 old tests)

Reviewed at `edb51dba` in my own worktree (`work-1`). All line numbers are those of `edb51dba`.

While I was reading, the main checkout moved to `61d50c5a`. That commit adds one cluster test (`TestRolloutPausedForAnInconclusiveExperimentStartsNoOther`, a known failure) and shifts the lines of `test/e2e/rollout_analysis_experiment_test.go`. It does not change the ledger, and I did not use it.

Cluster tests are judged **by reading** only. "ran" means I broke the production line in my worktree and ran `go test ./rollout/` (whole package, 63 s, green before each change) or the named tests. The mutations are listed at the end. Nothing in the repository checkout was touched.

## Verdict words

- **equivalent**: all of it is asserted by the tests the row names.
- **partial / row**: all of it is asserted, part of it only by tests the row does **not** name. The row is incomplete; nothing is lost.
- **partial / gap**: something the old test asserted is asserted by **no** remaining test I could find.
- **not covered**: the named tests do not assert it.

## Things many old tests asserted in passing

The old tests compared the whole status patch. The rows seldom name the tests that now assert its generic parts. The table refers to these by letter.

- **[N] The status names the run or the Experiment.** Asserted on the cluster in `test/e2e/rollout_analysis_experiment_test.go` (`SC` below): background `SC:270`, step and background `SC:388-400`, pre-promotion `SC:508`, post-promotion `SC:554`, Experiment `SC:975`, `SC:989`.
- **[M] The status repeats the phase and message of the current run** (`status.canary.current{Step,Background}AnalysisRunStatus.status/.message`, `context.go:116-153`). For blue-green it is asserted (`SC:498-499`, `SC:548-549`). **For a canary it is asserted nowhere** (ran, M2/M2b).
- **[A] What an abort writes** (`abort`, `abortedAt`, `Progressing=False/RolloutAborted`, phase `Degraded`, message `RolloutAborted: …: <reason>`): `rollout/status_logic_test.go` (`SL`) `:395-408`, `:736-750`; `SC:914-922`. None of my rows names `TestCanaryStatus` or `TestBlueGreenStatus`. The wording "Rollout aborted update to revision N" is asserted verbatim by nothing that stays.
- **[P] What a pause writes** (`pauseConditions`, `controllerPause`, phase `Paused`, message = reason): `rollout/pause_test.go:52-72`, `SL:267-282`, `SC:502-506`.
- **[D] `status.duration` and one `EmitRolloutDuration`**: `rollout/duration_logic_test.go` (`DL`) `:94-98`, `:276-281`, `:297-303`; `SL:143-147`, `SL:654-656`; on the cluster `test/e2e/duration_test.go:198-223`, `:582-603` and `rollout_controller_test.go:1042` (the last has not passed since its last change). No row of mine names any of them.

Other abbreviations: `AL` = `rollout/analysis_logic_test.go`, `EL` = `rollout/experiment_logic_test.go`, `EA` = `test/e2e/analysis_test.go`, `EF` = `test/e2e/functional_test.go`, `EE` = `test/e2e/experiment_test.go`, `EC` = `test/e2e/canary_test.go`, `RC` = `test/e2e/rollout_controller_test.go`.

## 1. Table

### rollout/analysis_test.go

| # | old test | what it asserts | where that is asserted now | verdict | how |
|---|---|---|---|---|---|
| 1 | TestCreateBackgroundAnalysisRun | Canary in an update, background analysis, no run: a run `<ro>-<hash>-<rev>` is created; status names it; nothing else changes | Name `AL:105`; a background run exists and is Running after the update `EA:64-65`. [N] only at `SC:270`, `SC:399` (not named) | partial / row | reading |
| 2 | TestCreateBackgroundAnalysisRunWithTemplates | The same body as #1 (the note is right) | As #1, plus the decision `AL:587` | partial / row | reading |
| 3 | TestCreateBackgroundAnalysisRunWithClusterTemplates | Same with a ClusterAnalysisTemplate: run created, named, status names it | `AL:169`; `SC:247-270` | equivalent | reading |
| 4 | TestInvalidSpecMissingClusterTemplatesBackgroundAnalysis | Missing cluster template: sync fails; the only write is status with InvalidSpec=True/InvalidSpec and the exact message, phase Degraded, `message: InvalidSpec: …` | Message `AL:924-926`; Degraded, condition message, status message, recovery `SC:317-326`. Condition status/reason and "no ReplicaSet, not rewritten" only in `TestRolloutInvalidSpec` `RC:270-274`, `RC:338-356` (not named) | partial / row | reading |
| 5 | TestCreateBackgroundAnalysisRunWithClusterTemplatesAndTemplate | Cluster and namespaced template: one run with both metrics; name; status | `AL:170-174`; `SC:269-270` | equivalent | reading |
| 6 | …ClusterTemplatesAndTemplateAndInnerTemplates | Nested templates in both scopes: one run, 6 metrics (a template reached twice counted once); name; status | Metrics `AL:176-183`. Creation, name and [N] only in `SC:247-270` (not named by this row) | partial / row | reading |
| 7 | TestCreateBackgroundAnalysisRunWithTemplatesAndNoMetrics | A template with references and no metrics: 5 metrics; name; status | Metrics `AL:184-191`. Rest as #6 (`SC:220`, `SC:287` also has such a template) | partial / row | reading |
| 8 | TestCreateAnalysisRunWithCollision | A Failed run already has the name: a new run `<name>.1` is created and named by the status; the old run is not written to | `SC:431-435`. Nowhere: that the ended run gets no terminate patch (gap 7) | partial / gap (minor) | ran M33 |
| 9 | TestCreateAnalysisRunWithCollisionAndSemanticEquality | A running, equal run of the Rollout has the name and the status does not name it: no second run, it is not ended, status names it | `SC:780-811` | equivalent | reading; the scenario needs the in-process controller and has not passed since its last change |
| 10 | TestCreateAnalysisRunOnAnalysisStep | At an analysis step: run `<ro>-<hash>-<rev>-<step>` created; status names it | A step run exists `EA:106-110`, `EF:172-176`; infix `AL:131-135`. Name on the cluster and [N] only `SC:272-288`, `SC:399` (not named) | partial / row | reading |
| 11 | TestCreateAnalysisRunOnPromotedAnalysisStepIfPreviousStepWasAnalysisToo | Despite its name: at step 1 with the run of step 0 still named, that run is told to terminate and the status names none. No create is asserted (commented out) | `AL:493-502`; `SC:413-418` (also asserts the new run, which the old test did not) | equivalent | reading |
| 12 | TestFailCreateStepAnalysisRunIfInvalidTemplateRef | Step template with one metric name twice: InvalidSpec status as in #4 with `steps[0].analysis.templates … two metrics have the same name` | Message `AL:946-948`. That it becomes an InvalidSpec condition, Degraded, `InvalidSpec: The Rollout … is invalid: …`: `SC:341-345` (not named by this row) | partial / row | reading |
| 13 | TestFailCreateBackgroundAnalysisRunIfInvalidTemplateRef | Same for the background analysis | `AL:950-952`; condition as #12/#4 (not named) | partial / row | reading |
| 14 | TestFailCreateBackgroundAnalysisRunIfMetricRepeated | Two templates: message lists both template names | `AL:954-956`; condition as #12 (not named) | partial / row | reading |
| 15 | TestDoNothingWithAnalysisRunsWhileBackgroundAnalysisRunRunning | Background run Running and named with `Running`: no run created or ended; status unchanged | No new run `AL:233`, `EA:64-65` (sharper, not named: `AL:589`). Status keeping the run's phase: nowhere [M] | partial / gap | ran M2 (this test fails, no staying test does) |
| 16 | TestDoNothingWhileStepBasedAnalysisRunRunning | Same for a step run | `AL:233`, `EF:172-176` (sharper: `AL:459`). [M] nowhere | partial / gap | ran M2b |
| 17 | TestCancelOlderAnalysisRuns | A background run still named though the spec has no background analysis, and another step run: both told to terminate, status forgets the background run, the current step run is left | `AL:613-617`; `SC:407-410`, `SC:439-442` | equivalent | reading |
| 18 | TestDeleteAnalysisRunsWithNoMatchingRS | A Successful run whose pod hash matches no ReplicaSet is deleted (and not patched); current run kept | `SC:682-686`, kept ones `SC:616-618`. "Not patched before": nowhere (gap 7) | partial / gap (minor) | ran M33; scenario in-process only |
| 19 | TestDeleteAnalysisRunsAfterRSDelete | History limit deletes a ReplicaSet and with it its run; a run already being deleted is not deleted again | `SC:633-636`, `SC:716` | equivalent | reading |
| 20 | TestIncrementStepAfterSuccessfulAnalysisRun | Step run Successful: step index +1 **and** status no longer names the step run | Step moves on `EA:106-114` (unit, not named: `canary_logic_test.go:352`). Clearing of `currentStepAnalysisRunStatus` (`canary.go:376`): nowhere | partial / gap | ran M1 (only this test fails) |
| 21 | TestPausedOnInconclusiveBackgroundAnalysisRun | Background run Inconclusive: status `Inconclusive`, pause condition InconclusiveAnalysisRun, controllerPause, Paused, message, `duration.manualPauseStartedAt` | Paused and message `EA:88-92`. Not named: reason `AL:591`, [P], [D] `DL:276-281`. [M] nowhere | partial / gap | ran M2 |
| 22 | TestPausedStepAfterInconclusiveAnalysisRun | Same for a step run | Paused once the run is Inconclusive `EA:918-921`. Not named: reason `AL:461`, [P], [D]. [M] nowhere | partial / gap | ran M2b |
| 23 | TestErrorConditionAfterErrorAnalysisRunStep | Step run Error with message: status `Error` and message, abort, abortedAt, Degraded, `RolloutAborted: … Step-based analysis phase error/failed: Error`, duration Aborted, one duration metric | Abort and its reason `AL:462-469`; Degraded `EA:158-161`, `EA:818-822`, `EC:288-291`. Not named: [A], [D]. [M] nowhere | partial / gap | ran M2b |
| 24 | TestErrorConditionAfterErrorAnalysisRunBackground | Same for the background run | `AL:593-599`; `EA:850-854`. Not named: [A], [D]. [M] nowhere | partial / gap | ran M2 |
| 25 | TestCancelAnalysisRunsWhenAborted | Aborted Rollout: current and other step run told to terminate; status names none; aborted condition/message; duration Aborted; one metric | `SC:422-425`, other runs `SC:407-410`. Not named: [A], [D] | partial / row | reading |
| 26 | TestCancelBackgroundAnalysisRunWhenRolloutIsCompleted | Fully promoted Rollout whose status still names a background run: run told to terminate, status forgets it | Run ends after Healthy `EA:67-69`, `EA:887-889`. Status forgetting it: only in pieces, `AL:396` (promoted = skip) and `SC:423-425` (the same branch, for an abort); never read for a promoted Rollout | partial / row | reading |
| 27 | TestDoNotCreateBackgroundAnalysisRunAfterInconclusiveRun | Paused for an inconclusive analysis, no background run named: none is created, **no ReplicaSet is scaled**, status unchanged | No run `AL:601`, `AL:424-429`. No scaling of a canary while paused for an inconclusive analysis (`canary.go:387`): nowhere | partial / gap | ran M5 (of the canary tests only this one fails) |
| 28 | TestDoNotCreateBackgroundAnalysisRunOnNewCanaryRollout | New Rollout with background analysis, two passes: ReplicaSet and status written, no run | `EA:56-59` (also `SC:240`) | equivalent | reading |
| 29 | …OnNewCanaryRolloutStableRSEmpty | Same with `stableRS` empty | `AL:633-634`; `EA:56-59` | equivalent | reading |
| 30 | TestDoNotCreateBackgroundAnalysisRunWhenWithinRollbackWindow | Rollback to an older ReplicaSet inside the rollback window: canary scaled, status written, **no background run** | The named `TestRollbackAnalysisWithinWindow` has a step analysis only (`functional/rollout-rollback-window.yaml`) and cannot fail for this. Asserted by `AL:411-417` (`TestAnalysisIsSkipped`), which the row does not name | not covered (row wrong, nothing lost) | ran M14 (old test and `AL:411` fail) |
| 31 | TestCreatePrePromotionAnalysisRun | Blue-green paused before promotion, new ReplicaSet ready: run `…-pre` created; status names it | `AL:131-135`; a run exists `EA:230-235`, with the pre-promotion label `EF:239-240`. Name on the cluster and [N] only `SC:493-509` (not named) | partial / row | reading |
| 32 | TestDoNotCreatePrePromotionAnalysisAfterPromotionRollout | Promoted blue-green with pre-promotion analysis: no run, only conditions written | `EA:246-259` | equivalent | reading |
| 33 | TestDoNotCreatePrePromotionAnalysisRunOnNewRollout | New blue-green Rollout: no run | `EA:212-214` | equivalent | reading |
| 34 | TestDoNotCreatePrePromotionAnalysisRunOnNotReadyReplicaSet | New ReplicaSet 1 of 2 available: no run, status unchanged | `rollout/analysis_test.go:3064-3077` (stays), `AL:719` | equivalent | reading |
| 35 | TestRolloutPrePromotionAnalysisBecomesInconclusive | Manual promotion, paused (BlueGreenPause), pre run Inconclusive: status `Inconclusive`; pause conditions are **BlueGreenPause and InconclusiveAnalysisRun** | `AL:305`; `SC:494-513`. The scenario's Rollout promotes by itself, so it has one reason (`SC:503`). That a pause condition already there stays when another is added: nowhere | partial / gap | ran M40 (only this test fails) |
| 36 | TestRolloutPrePromotionAnalysisSwitchServiceAfterSuccess | Pre run Successful: active Service switched, new version stable, pause gone, Healthy, duration Promoted, one metric | `EA:336-342`, `EA:578-582`. Not named: [D], `SL:645-657`, `service_logic_test.go:224` | partial / row | reading |
| 37 | TestRolloutPrePromotionAnalysisHonorAutoPromotionSeconds | autoPromotionSeconds over and pre run Successful: switched and promoted | `EA:570-578`. Not named: [D], `service_logic_test.go:240` | partial / row | reading |
| 38 | TestRolloutPrePromotionAnalysisDoNothingOnInconclusiveAnalysis | Already paused for the inconclusive pre run: one status write whose content is **not** checked, no Service switch, no run created or ended | `SC:516-525`; `AL:688-707` | equivalent | reading |
| 39 | TestAbortRolloutOnErrorPrePromotionAnalysis | Pre run Error while paused: abort, **pause conditions and controllerPause gone**, status `Error`, message `…Blue/green pre-promotion analysis phase error/failed`, duration Aborted with the pause counted, one metric | Reason `AL:308`; Degraded and active Service stays `EA:312-317`. Not named: [A], [D]. Nowhere: (a) the abort drops the pause conditions; (b) that the Rollout's message says **pre**-promotion (the caller passes that, `analysis.go:133`) | partial / gap | ran M16, M36 (each time only this test fails) |
| 40 | TestCreatePostPromotionAnalysisRun | Active Service on the new ReplicaSet, not stable yet: run `…-post` created; status names it | `AL:131-135`; a second run after the cut-over `EA:238-244`. Name on the cluster and [N] only `SC:544-555` (not named) | partial / row | reading |
| 41 | TestRolloutPostPromotionAnalysisSuccess | Post run Successful: new version stable, status `Successful`, Healthy, duration Promoted, one metric | `EA:244-250`. Not named: [D], `SL:691-708` | partial / row | reading |
| 42 | TestPostPromotionAnalysisRunHandleInconclusive | Paused for an inconclusive post run: status `Inconclusive`, Paused, message; old ReplicaSet not scaled down, not promoted; `duration.manualPauseStartedAt` | `SC:544-568`. Not named: [D] `DL:276-281` | partial / row | reading |
| 43 | TestAbortRolloutOnErrorPostPromotionAnalysis | Post run Error: abort, status `Error`, message `…Blue/green post-promotion analysis phase error/failed`, duration Aborted, one metric | Reason `AL:310`; Degraded, active Service back `EA:405-411`, `EA:588-592`. Not named: [A], [D]. Nowhere: that the Rollout's message says **post**-promotion (`analysis.go:140`) | partial / gap | ran M36b (only this test fails) |
| 44 | TestCreateAnalysisRunWithCustomAnalysisRunMetadataAndROCopyLabels | Run has the labels/annotations of `analysisRunMetadata` and the labels of the Rollout's selector | `AL:110-111`; `SC:251-264` | equivalent | reading |
| 45 | TestCancelBackgroundAnalysisRunWhenRolloutAnalysisHasNoTemplate | Background analysis without templates while a run is named: run told to terminate (patch body not checked), status forgets it | `AL:619-622`; `SC:439-442` | equivalent | ran M10c |
| 46 | TestDoNotCreatePrePromotionAnalysisRunWithEmptyTemplates | prePromotionAnalysis without templates: no run, status names none. Its comment says the Rollout "proceeds normally"; it does not assert that | `AL:715-717` | equivalent | ran M10a |
| 47 | TestDoNotCreatePostPromotionAnalysisRunWithEmptyTemplates | Same for postPromotionAnalysis | `AL:801-803` | equivalent | ran M10b |
| 48 | TestDoNotCreateStepAnalysisRunWithEmptyTemplates | **Not what its name says**: its Rollout is fully promoted, so no analysis is looked at; it passes with the empty-templates check removed. It asserts that a promoted canary gets no step run | That: `AL:396`. What the name says: `AL:518-529` (new, and it does fail) | equivalent | ran M9 |

### rollout/experiment_test.go

| # | old test | what it asserts | where that is asserted now | verdict | how |
|---|---|---|---|---|---|
| E1 | TestRolloutCreateExperiment | At an experiment step: Experiment created with the name, labels and analysis of the step; status names it | `EL:83-88`, `EL:131-142`; one Experiment for the revision `EE:40-43`. [N] only `SC:975` (not named) | partial / row | reading |
| E2 | TestRolloutCreateClusterTemplateExperiment | Same with a cluster-scoped analysis: `clusterScope` carried over; status names it | `EL:141`. Creation and [N]: `EE:40-43`, `SC:975` (the row names a unit test only) | partial / row | reading |
| E3 | TestCreateExperimentWithCollision | A Failed Experiment has the name: a new one `<name>-1` is created and named; the old one is not written to | `SC:929-941`. "The ended Experiment gets no terminate patch": nowhere (gap 7; `SC:941` reads its phase only) | partial / gap (minor) | ran M34 |
| E4 | TestCreateExperimentWithCollisionAndSemanticEquality | A running, equal Experiment of the Rollout has the name: no second one; status names it | `SC:780-811` | equivalent | reading; in-process only, not passed since its last change |
| E5 | TestRolloutExperimentProcessingDoNothing | Current Experiment under way: nothing created, ended or changed | `EL:256`, `EL:331`, `EL:412`; `EE:42` | equivalent | reading |
| E6 | TestAbortRolloutAfterFailedExperiment | Experiment Failed: abort, status names none, Degraded with the reason, duration Aborted, one metric | `SC:914-923`. Not named: [D] | partial / row | reading |
| E7 | TestPauseRolloutAfterInconclusiveExperiment | Experiment Inconclusive: first pause reason and message InconclusiveExperiment (one pass) | `SC:931-940` | equivalent | reading; see "Wrong or weak" 1 |
| E8 | TestRolloutExperimentScaleDownExperimentFromPreviousStep | Canary past the experiment step, Experiment still named: told to terminate | `EL:417-420`; `SC:993-996` | equivalent | reading |
| E9 | TestRolloutExperimentScaleDownExtraExperiment | Another Experiment of the Rollout beside the current one: told to terminate | `EL:412`; `SC:979-989` | equivalent | reading |
| E10 | TestRolloutExperimentFinishedIncrementStep | Experiment Successful: step index +1, status names none | Step moves on `EE:40-43`. Status naming none: `EL:334` (`TestExperimentOutcome`, not named by this row) | partial / row | reading |
| E11 | TestRolloutDoNotCreateExperimentWithoutStableRS | No stable ReplicaSet: ReplicaSet and status written in two passes, no Experiment | `EE:35-37` (sharper, not named: `EL:251-255`) | equivalent | reading |
| E12 | TestDeleteExperimentWithNoMatchingRS | Experiment whose pod hash matches no ReplicaSet is deleted (not patched); one already being deleted is not deleted again | `SC:682-687`, `SC:717`. "Not patched before": nowhere (gap 7) | partial / gap (minor) | ran M34; scenario in-process only |
| E13 | TestDeleteExperimentsAfterRSDelete | History limit deletes a ReplicaSet and its Experiment | `SC:633-636` | equivalent | reading |
| E14 | TestCancelExperimentWhenAborted | Aborted Rollout: its running Experiment is patched (body not checked) | `SC:1002-1007` (sharper, not named: `EL:277-287`) | equivalent | reading |
| E15 | TestRolloutCreateExperimentWithInstanceID | Experiment carries the instance-id label of the Rollout | `EL:152-161` | equivalent | reading |
| E16 | TestRolloutCreateExperimentWithDryRunAndMetadata | dryRun and analysisRunMetadata of the step are in the Experiment's spec | `EL:100-101` | equivalent | reading |

## 2. Gaps

### Asserted by nothing that stays

1. **[M] A canary's status repeats the phase and message of its step run and its background run** (#15, #16, #21, #22, #23, #24).
   - `SetCurrentAnalysisRuns` (`context.go:123-125`, `:131-133`) has no test; the cluster tests read this only for blue-green.
   - With the two fields dropped from the canary branch, exactly these six old tests fail and no other test of the package.
   - Smallest fix: a unit test of `SetCurrentAnalysisRuns` (four kinds of run, each with a phase and a message; and no run). Or one assertion each in `TestCanaryInconclusiveBackgroundAnalysis` (after `EA:89`) and `TestCanaryInlineAnalysisInvalidImageJob` (after `EA:921`) that the status says `Inconclusive`.
2. **A canary that is paused for an inconclusive analysis scales nothing** (#27; `canary.go:387`, `context.go:163-165`).
   - With that reason taken out of `haltProgress`, `TestActiveServiceTarget` and `TestBlueGreenPause` fail, so blue-green is covered. For the canary only #27 fails.
   - Smallest fix: a unit test that `reconcileCanaryReplicaSets` returns `false, nil` for a context with that pause condition and ReplicaSets not at their sizes. It has no client, so a write would panic.
3. **The status stops naming the step run when the analysis step is completed** (#20; `canary.go:376`).
   - Only #20 fails without the line.
   - Smallest fix: a row in `TestCanaryStatus` (an analysis step whose run is Successful: index +1 and `Canary.CurrentStepAnalysisRunStatus == nil`), or `assert.Nil` on that field after `SC:244`.
4. **An abort drops the pause conditions and `controllerPause`** (#39; `pause.go:63-65`).
   - With the early return removed only #39 fails. No cluster test reads `pauseConditions` after an abort; `TestBlueGreenPrePromotionFail` aborts a Rollout that was never paused.
   - Smallest fix: a case in `rollout/pause_test.go`: a context with a pause condition and `AddAbort("why")` leaves `PauseConditions` empty and `ControllerPause` false.
5. **Which analysis the abort message of a blue-green Rollout names** (#39, #43; `analysis.go:133`, `:140`).
   - `TestPauseOrAbortForBlueGreenAnalysis` tests the helper with the flag given. That the pre-promotion run is passed as "pre" and the post-promotion run as "post" is asserted nowhere.
   - With either flag flipped only #39 or #43 fails. `TestBlueGreenPrePromotionFail` and `TestBlueGreenPostPromotionFail` do not read the message.
   - Smallest fix: after `EA:312` and `EA:406`, assert that `status.message` contains `pre-promotion analysis phase error/failed` and `post-promotion …` respectively.
6. **A pause condition that is there stays when the analysis adds another** (#35; `pause.go:102-107`).
   - Only #35 fails when the existing condition is dropped. `TestCalculatePauseStatus` starts from none, and the pre-promotion scenario uses a Rollout that promotes by itself.
   - Smallest fix: a case in `rollout/pause_test.go` (BlueGreenPause there, InconclusiveAnalysisRun added: both, in that order, the first with its old start time). Or `autoPromotionEnabled: false` in the pre-promotion scenario and both reasons at `SC:503`.
7. **(minor) A run or an Experiment that has ended is not told to terminate** (#8, #18, E3, E12; `analysis.go:534-535`, `experiment.go:316`).
   - With both conditions removed, #8 and E3 fail in a whole-package run. #18 and E12 fail when run; they panic in the old fixture, so I skipped them, #19 and E13 in the whole-package run. #19 and E13 are not checked.
   - No staying unit test fails, and no cluster test reads `spec.terminate` of an ended object. The cost is one needless write per ended object.
   - Smallest fix: `assert.False(t, step.Spec.Terminate)` after `SC:288` and `assert.False(t, experimentOfRollout(w, first).Spec.Terminate)` after `SC:941`.

### Asserted, but not by the tests the row names (fix the row)

- **#30**: name `rollout:TestAnalysisIsSkipped`; the cluster test named cannot fail for it.
- **[N]**:
  - #1, #2, #10 → `TestRolloutAnalysisFromClusterAndNestedTemplates` / `TestRolloutAnalysisRunsFollowTheCanary`
  - #6, #7 → `TestRolloutAnalysisFromClusterAndNestedTemplates`
  - #31, #40 → `TestRolloutInconclusivePrePromotionAnalysis` / `…PostPromotionAnalysis`
  - E1, E2 → `TestRolloutExperimentsEndWhenTheCanaryMovesOn`
- **InvalidSpec condition**: #12, #13, #14 → `TestRolloutInvalidAnalysisReference`. #4 and these → `TestRolloutInvalidSpec` for the condition's status/reason and "no ReplicaSet".
- **[A]/[D]**: #23, #24, #25, #36, #37, #39, #41, #42, #43, E6 → `rollout:TestStatusDuration`, `TestCanaryStatus` or `TestBlueGreenStatus`, and for the metric `TestRolloutDurationMetricFollowsTheStatusWrite`.
- **#26**: no test reads the status of a *promoted* Rollout for a forgotten background run. Cheapest: add `statusNames("", "")` to the wait at `SC:446` and name that test in the row.
- **E10** → `rollout:TestExperimentOutcome`.

## 3. Wrong or weak

1. **A replacement row describes a state the controller does not reach, and hides a defect.**
   - `TestExperimentsAction`, "paused for an inconclusive Experiment" (`EL:295-302`), sets the pause condition *and* `currentEx`, and expects `followExperiments`.
   - After the pass that pauses, the status names no Experiment (`EL:335`). The next pass therefore has `currentEx == nil` and decides `createExperiment` (`EL:250`).
   - I ran that next pass with the old fixture in my worktree (temporary test, removed). The calls are: create experiments (conflict), get, **create experiments** (new name), patch status. So a Rollout paused for an inconclusive Experiment starts another Experiment on its next pass, and by reading on every pass after.
   - The old test E7 ran one pass and did not see it. `SC:942-944` says the number of Experiments "is not looked at".
   - Nothing is lost by the migration. But the row at `EL:295` should be the real state (`currentEx` nil), and the defect needs a fix plan. `61d50c5a` adds a known-failure cluster test for it; I did not review that.
2. **#30's row names a test that cannot fail for it.** `TestRollbackAnalysisWithinWindow` has no background analysis. Its only analysis is at step 1, which a rollback inside the window never reaches: step 0 is a setWeight and the step index then jumps past the steps, whatever `skipsAnalysis` answers (by reading).
3. **`SC:346` cannot fail.** It asserts no AnalysisRun for the invalid Rollout, but that Rollout is at its first version with 0 replicas, and a first version is never analysed (`SC:240` asserts exactly that).
4. **Rows #9 and E4 rest on one cluster test only**, `TestRolloutTakesBackWhatItCreatedWhenItsStatusWriteFailed`.
   - It needs the in-process controller (skipped in the other CI job) and has not passed since its last change.
   - No unit test asserts "an equal run or Experiment of ours is taken back". Until that test has passed, these two are unproven.
   - The same in-process limit holds for the "not deleted twice" halves of #19 and E12 (`SC:716-717`).
5. **Rows that name the five analysis-action tests wholesale** (#11, #17, #23, #24, #27, #38, #45–#48) say little: each old test is about one or two of them. #15 and #16 name `TestNeedsNewAnalysisRun`, where `TestBackgroundAnalysisRunAction` / `TestStepAnalysisRunAction` ("the run is running") are the real assertion.
6. **Old tests that were weaker than their names:**
   - #48 does not test empty templates (ran M9).
   - #11 asserts no create.
   - #38, #28–#30, #33, E11, E14 assert the call list only; #38's "…WithPatch" helper does not compare the patch.
   - #1 and #2 are identical.
7. **The three known failures about an analysis without templates** (`SC:834`, `:852`, `:869`) are the only tests of what the comments of #46–#48 claimed ("the rollout proceeds normally"). The unit rows `AL:715`, `AL:801`, `AL:518` state `cancelAndForgetAnalysisRun`, which is right for the run and says nothing about the Rollout being held. Not a loss, but nothing passing asserts it either.
8. **Stated as intended, looks accidental:** `AL:136-141` pins the run name `foo-abc-` (trailing dash) and `EL:162-172` the Experiment name `foo-<hash>--0` for a Rollout without a revision annotation.
9. **The step from a decision to what is done is not unit-tested at all** (`reconcile…AnalysisRun`, `reconcileAnalysisRuns`, `reconcileExperiments`). Example: making `cancelAndKeepAnalysisRun` forget the run (`analysis.go:299`, `:389`) fails no test of the package, old or new (ran M41). Not a loss of this migration, but it is why gaps 1, 3 and 5 exist.
10. **Housekeeping for the deletion.** The two files cannot be deleted whole:
    - `TestSkipPrePromotionAnalysisRun`, which row #34 says stays, lives in `rollout/analysis_test.go:3005`.
    - The helpers the new unit tests use (`analysisTemplate…` at `:28-206`, `concatMultipleSlices`) live there too.
    - `newCanaryRollout`, `bumpVersion` and `newBlueGreenRollout` live in `canary_test.go` and `bluegreen_test.go`.

## 4. Counts

| verdict | count | tests |
|---|---|---|
| equivalent | 27 | #3, #5, #9, #11, #17, #19, #28, #29, #32, #33, #34, #38, #44–#48, E4, E5, E7, E8, E9, E11, E13–E16 |
| partial / row (row incomplete, nothing lost) | 21 | #1, #2, #4, #6, #7, #10, #12–#14, #25, #26, #31, #36, #37, #40–#42, E1, E2, E6, E10 |
| partial / gap (something lost) | 15 | #8, #15, #16, #18, #20–#24, #27, #35, #39, #43, E3, E12 (of these #8, #18, E3, E12 only for the minor gap 7) |
| not covered (row wrong, nothing lost) | 1 | #30 |
| nothing to cover | 0 | #48 comes closest: it did not test what its name says |
| not reviewed | 0 | |

All 64 tests were read. For #9 and E4, which rest on `TestRolloutTakesBackWhatItCreatedWhenItsStatusWriteFailed`, I can only say that the test asserts it as written.

## What I ran

Worktree `work-1`; production code changed and restored each time. Whole package unless noted.

| id | change | tests that fail |
|---|---|---|
| M1 | `canary.go:376` removed | only old #20 |
| M2 | `context.go:123-125` background: name only | only old #15, #21, #24 |
| M2b | `context.go:131-133` step: name only | only old #16, #22, #23 |
| M5 | `haltProgress` without the inconclusive reason | `TestActiveServiceTarget`, `TestBlueGreenPause`, old #27 |
| M9 | step: `len(Templates)==0` removed (named tests) | `TestStepAnalysisRunAction` (2 rows); old #48 passes |
| M10a/b/c | pre / post / background: `len(Templates)==0` removed (named tests) | the action test and old #46 / #47 / #45 |
| M14 | `skipsAnalysis` without `isFastRollback` (named tests) | `TestAnalysisIsSkipped` (rollback-window row), old #30 |
| M16 | `CalculatePauseStatus` goes on after an abort | only old #39 |
| M33+M34 | terminate also sent to ended runs and Experiments | old #8, E3 (whole package, four delete tests skipped); #18, E12 when run; none of the staying unit tests run by name |
| M36 / M36b | pre run passed as post / post as pre | only old #39 / only old #43 |
| M40 | existing pause conditions dropped when one is added | only old #35 |
| M41 | `cancelAndKeepAnalysisRun` returns no run (pre and post) | none |
| probe | one pass on a Rollout paused for an inconclusive Experiment whose status names none | creates a second Experiment |

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `edb51dba`. What was changed for it is in `231e82ca` (unit tests),
`29131ed0` (cluster tests) and the commit that adds this file (the rows of
the ledger).

| Point of the review | What was done |
|---|---|
| Gap 1, a canary's status repeats the phase and the message of its runs | `TestCurrentAnalysisRunsInTheStatus`, for all four kinds of run and for none (12 of 12 seeded mistakes) |
| Gap 2, a canary paused for an inconclusive analysis scales nothing | `TestHaltProgress` and `TestHaltedCanaryScalesNothing`, on a context without a client (6 of 6) |
| Gap 3, the status stops naming the step run when the step is done | A case of `TestCanaryStatus` (1 of 1) |
| Gap 4, an abort drops the pauses; gap 6, a pause that is there stays when another is added | `TestPauseStatus`, six cases (7 of 7) |
| Gap 5, which analysis the abort message of a blue-green Rollout names | One expectation each in the upstream tests `TestBlueGreenPrePromotionFail` and `TestBlueGreenPostPromotionFail`, listed in `test/e2e/body-exceptions.yaml` |
| Gap 7, a run or an Experiment that has ended is not told to end | Asserted for a step run in `TestRolloutAnalysisFromClusterAndNestedTemplates` and for an Experiment in `TestRolloutExperimentOutcomeDecidesTheCanary` |
| Rows that do not name the test that asserts the behaviour | Each named test is added to its row; 30 names `TestAnalysisIsSkipped` |
| 26, the status of a promoted Rollout forgets its runs | `TestRolloutAnalysisRunsFollowTheCanary` waits for a status that names none after its full promotion |
| Wrong or weak 1, the row of `TestExperimentsAction` with a state no pass has | The row has the real state now, and states what the code decides: create another Experiment. On a cluster that goes on without end (fork run 46313346937); the plan is `../fix-plans/rollout-inconclusive-experiment-starts-experiments-without-end.md` |
| 3, an assertion that cannot fail | Taken out |
| 4, rows 9 and E4 rest on one in-process cluster test | That test has passed since (5 of 5, fork run 46313020518). It is still the only one |
| 5, rows that name the five analysis-action tests wholesale | Left as they are, as for the other files |
| 7, nothing that passes asserts that an analysis without templates lets the Rollout go on | So it is: the three cluster tests are known failures of a defect with a plan (`../fix-plans/rollout-analysis-without-templates-holds-rollout.md`) |
| 8, names with a trailing dash | Listed in `results.md`; the tests state what the controller does |
| 9, the step from a decision to what is done has no unit test | So it is, by design: what is done is calls to the API server, and those are the cluster tests'. The review's example, a run that is forgotten where it should be kept, is not caught by a test of either kind; `results.md` says so |
| 10, what the deletion has to leave | The deletion keeps `TestSkipPrePromotionAnalysisRun` and the helpers |

The cluster tests that are new or changed ran three times on the fork with
reruns off: all 19 pass 3 of 3 (fork run 46319089405, commit `29131ed0`, Kubernetes 1.37, controller inside the test binary).
