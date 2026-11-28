<!--
This review was written by a separate agent that had the old tests, the new
tests and the code, and not the ledger, the survey or any of the author's
notes. It is committed as it was written. "snap/" and "scratch/" in it are
directories next to the review's working copy, which are not in the
repository. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added.
-->

# Phase 4 — `experiments/`: is what the old tests asserted still asserted?

Independent review. Reviewed state: the working tree as of 2026-11-28 22:13:53 UTC
(copy in `snap/` next to this file), re-compared with the live files at 22:34 UTC: no difference.
The files changed while I was reading: at 22:09:44 `experiments/experiment.go`
(`scaleTemplateRS` no longer dereferences the empty ReplicaSet after a failed read),
`test/e2e/experiment_controller_test.go` (two tests became `fixtures.KnownFailure`) and
`test/e2e/expected-skips*.txt` were rewritten. Everything below is about the later state.

Not read, as asked: `test/migration-ledger.yaml`, `test/migration-reports/`, `/root/.claude/`, git history.

## Summary

- 62 old tests: **stronger 35, equivalent 16, partial 10** (4 of them minor), **not covered 1**.
- Most important gaps: (1) the ReplicaSet name collision (rows 57, 58) is asserted only by a
  known-failure test that is skipped by default and expects the opposite outcome; (2) "a reconcile
  with nothing to do writes nothing" (rows 25, 35, 23) — the cluster test observes a window in which
  no reconcile happens; (3) an argument that cannot be resolved (row 9) is asserted for the function
  only, not for what the controller then does.
- Most important problems in the new tests: (1) `TestExperimentControllerQuiet` cannot see a write
  that does not keep the controller going; (2) `TestExperimentTerminateWithRequiredAnalysis` cannot
  pass with the present controller and is not marked as a known failure (reproduced with the fake
  clientset, not established on a cluster); (3) the one-shot read fault of
  `TestExperimentReplicaSetGetError` can be taken by another read, and the two known-failure tests
  are shaped so that a reasonable fix would still fail them.

## What I did

- Read the five old test files and their fixture, `experiments/*.go`, `utils/experiment`,
  `utils/conditions/experiments.go`, `utils/analysis/helpers.go`, `experiments/logic_test.go`,
  `test/e2e/experiment_controller_test.go`, `test/e2e/experiment_test.go`, `test/fixtures/*`,
  `controller/options.go`, `utils/controller/controller.go`.
- Ran, without touching the repository:
  - `go test ./experiments/ -count=1` — passes (90.4 % of statements).
  - the same with the five old files removed through `go test -overlay`: `logic_test.go` compiles
    on its own and passes; 32.9 % of statements. `reconcileTemplate`, `reconcileAnalysisRun`,
    `createReplicaSet`, the scale and Service functions, `syncHandler`, `persistExperimentStatus`
    are at 0 %: after the deletion they are run by cluster tests only.
  - `go vet -tags e2e ./test/e2e/` — clean (compile check; nothing ran against a cluster).
  - eight scratch tests (S1–S8) and one mutation (M1) through `-overlay`, where reading did not
    settle what a test or the controller does. Sources and overlay files are in `scratch/`.
    They use the old fake-clientset fixture; results are quoted where used.
- Cluster tests were not run. Everything said about them is from reading; where a prediction
  about a cluster run matters it is marked "not established on a cluster".

## What the old fixture compares

- `f.run` compares, per client, the list of calls with the expected list **by verb, resource,
  subresource and Go type of the action only** (`checkAction`). The object or patch handed to an
  `expect…Action` helper is never compared. An extra or a missing call fails the test, so "exactly
  these calls, in this order" is what every fixture test asserts first.
- Content is compared only where a test fetches it back: `getPatchedExperiment…`,
  `getCreated…`, `getUpdatedReplicaSet`, `verifyPatchedReplicaSet…`.
- `calculatePatch` + `assert.JSONEq`/`assert.Equal` is a real, whole-patch comparison (time is frozen).
- `validatePatch` compares phase, `availableAt` set/unset, the template statuses (exact structs),
  and the **number** of conditions. Its condition loop reads `actualCond := conditions[j]`: the
  expected list, not the patch, so each expected condition is compared with itself. Condition
  content is never checked by `validatePatch`. (M1: with the kept `lastTransitionTime` removed from
  `calculateExperimentConditions`, `TestUpdateProgressingLastUpdateTime` still passes.)
- Tests built on `newTestContext` call `reconcile()`/`createReplicaSet` directly with a fake
  clientset whose listers are never filled.

## Conventions of the table

- U = `experiments/logic_test.go`; E = `test/e2e/experiment_controller_test.go`;
  E0 = `test/e2e/experiment_test.go` (existed before).
- A verdict is about behaviour. Asserting the call list of one reconcile is not counted.
  A behaviour is taken as asserted by two tests together only if each half is asserted and the
  code that joins them is run with that outcome by one of them.
- Three kinds of literal values that old tests compared and no replacement compares are marked
  **L1–L3** on the rows and listed once at the end of section A. They do not change a verdict;
  if you count them, the marked rows become `partial`.
- "minor" after `partial` is my weighting, not a fifth verdict.

## `experiments/analysisrun_test.go` (20)

| # | Old test | What it really asserts | Where it is asserted now | Verdict | No longer asserted |
|---|---|---|---|---|---|
| 1 | TestDontStartAnalysisRunIfNotAvailable | Template not available: the reconcile makes one call, a status patch; no `create analysisruns`. Patch content not compared. | E `TestExperimentTemplateNeverAvailable`: `assert.Empty(t, s.GetExperimentAnalysisRuns(pending), "an AnalysisRun was started before the experiment was available")` with `assert.Nil(t, pending.Status.AvailableAt)`, and again after Failed. Pod has a readiness probe that always fails, so `availableAt` is never set and `reconcileAnalysisRun` returns before creating. | stronger | |
| 2 | TestCreateAnalysisRunWhenAvailable | Available experiment: one `create analysisruns`, then a patch with `analysisRuns[0].phase == Pending`. The expected run object is not compared. | E `TestExperimentAnalysisRun`: `require.Len(t, runs, 1)`, `assert.Equal(t, name+"-check", run.Name)`, `assert.Equal(t, run.Name, analysisRunStatus(ex, "check").AnalysisRun)`. | stronger (L1) | |
| 3 | TestAnalysisRunMissingFromCacheFallsBackToAPI | `reconcileAnalysisRun` called directly, lister empty, run Successful in the fake API: status phase Successful, message empty. | E `TestExperimentAnalysisRunMissingFromCache`: the run is given another instance ID (the informers are filtered by it) and phase Successful in one update; `assert.Equal(t, rov1.AnalysisPhaseSuccessful, status.Phase)`, `assert.Empty(t, status.Message)`, `assert.Equal(t, run, status.AnalysisRun)`, experiment Successful. Without the fallback the status would be Error with "not found". | stronger | |
| 4 | TestCreateAnalysisRunWithInstanceID | Created run has the experiment's instance-ID label. | U `TestNewAnalysisRunCarriesTheExperiment`: `assert.Equal(t, map[string]string{v1alpha1.LabelKeyControllerInstanceID: "instance-1", "label-1": "x"}, run.Labels)`; E `TestExperimentAnalysisRun`: `assert.Equal(t, instanceID, run.Labels[rov1.LabelKeyControllerInstanceID])`. | stronger | |
| 5 | TestAnalysisTemplateNotExists | Before availability, template missing: `analysisRuns[0]` Error, message contains "not found" and "analysistemplate"; one patch, no create. | E `TestExperimentAnalysisTemplateMissing` "missing-template": `assert.Equal(t, rov1.AnalysisPhaseError, status.Phase, name)`, message contains "AnalysisTemplate verification failed for analysis 'check'" and `analysistemplate.argoproj.io "does-not-exist" not found`, `assert.Equal(t, status.Message, ex.Status.Message, name)`, `assert.Empty(t, s.GetExperimentAnalysisRuns(ex), name)`. | stronger | |
| 6 | TestClusterAnalysisTemplateNotExists | Same for a cluster-scoped reference ("clusteranalysistemplate"). | Same test, "missing-cluster-template": "ClusterAnalysisTemplate verification failed for analysis 'check'" and `clusteranalysistemplate.argoproj.io %q not found`. | stronger | |
| 7 | TestCreateAnalysisRunWithArg | Looks like: the argument reaches the run. Compares only: a run is created and `analysisRuns[0].phase == Pending`. The template declares no argument, so `MergeArgs` drops it; the run's args are never looked at. | E `TestExperimentAnalysisRun`: `assert.Equal(t, "who", run.Spec.Args[0].Name)`, `assert.Equal(t, "world", *run.Spec.Args[0].Value)`; U `TestResolveAnalysisRunArgs`: `assert.Equal(t, "sss", *resolved[0].Value)`. | stronger (L1) | |
| 8 | TestCreateAnalysisRunWithClusterTemplate | Cluster-scoped template: a run is created, phase Pending. Nothing of the run compared. | E `TestExperimentClusterAnalysisTemplate`: `require.Len(t, runs, 1)`, `assert.ElementsMatch(t, []string{"top-metric", "inner-metric"}, metrics)`, then phase Successful; U `TestNewAnalysisRunResolvesTemplates` "a cluster template with metrics". | stronger (L1) | |
| 9 | TestAnalysisRunFailToResolveArg | Argument `{{not a real substitution}}`: no run is created (one call, the patch); `analysisRuns[0]` Error, message contains "failed to resolve {{not a real substitution}}". | U `TestResolveAnalysisRunArgs`: `assert.Contains(t, err.Error(), "failed to resolve {{not a real substitution}}")` — the function alone. That an error of `createAnalysisRun` becomes Error + message + no run is asserted for other errors (E `TestExperimentAnalysisRunCreateError`, "missing-inner-template"). | partial | That `createAnalysisRun` stops on this error: the `if err != nil { return nil, err }` after `ResolveAnalysisRunArgs` is run with an error by no test. End to end: "unresolvable argument → analysis Error with that message, no AnalysisRun". |
| 10 | TestAnalysisRunCreateError | Every create fails: the create is attempted, `analysisRuns[0]` Error, message contains the error. | E `TestExperimentAnalysisRunCreateError`: `assert.GreaterOrEqual(t, failures.Hits(), 1, …)`, `assert.Contains(t, status.Message, "Failed to create AnalysisRun for analysis 'check'")`, `"injected by the e2e test"`, `assert.Equal(t, status.Message, ex.Status.Message)`, no runs. | stronger | |
| 11 | TestAnalysisRunCreateCollisionSemanticallyEqual | Create is answered AlreadyExists, one get follows, no second create (it would be an unexpected call); phase Pending. Which run is recorded is not compared. | E `TestExperimentAdoptsAnalysisRun`: `assert.Equal(t, name+"-check", analysisRunStatus(ex, "check").AnalysisRun)`, `assert.Len(t, runs, 1, "the controller started a run of its own")`, `assert.Equal(t, existing[0].UID, runs[0].UID)`; guarded by `require.Nil(t, …Status.AvailableAt, …)`. (Timing: B5.) | stronger (L1) | |
| 12 | TestAnalysisRunSuccessful | Run Successful in the lister: `analysisRuns[0].phase` becomes Successful. | E `TestExperimentAnalysisRun`: `assert.Equal(t, rov1.AnalysisPhaseSuccessful, analysisRunStatus(ex, "check").Phase)` and the run's own phase; E `TestExperimentFailedAnalysis`: `assert.Equal(t, runs[0].Status.Message, status.Message)`. | stronger | |
| 13 | TestAssessAnalysisRunStatusesAfterTemplateSuccess | Templates Successful, two required analyses: (S,S)→Successful; (F,S)→Failed; (S,F)→Failed; (Running,S)→no experiment patch at all. Each reconcile: `patch replicasets`, `get replicasets` (deadline annotation; content not compared). | U `TestCalculateStatusPhase` rows "templates successful, required analyses successful: Successful, and the message says so", "templates successful, one analysis failed: Failed with that run's message", "templates successful, a required analysis still running: the experiment keeps Running" (`assert.Equal(t, tt.wantPhase, got.Phase)`, `assert.Equal(t, tt.wantMessage, got.Message)`). No row lists a failed analysis before a successful one; order independence rests on `IsWorse` (`utils/analysis` `TestIsWorst`). Annotation: E `TestExperimentScaleDownDelay`. | equivalent | |
| 14 | TestFailExperimentWhenAnalysisFails | Templates Running, two analyses not required: (S,S) and (Running,S) → the patch leaves the phase alone and there is no ReplicaSet call; (F,S), (S,F) → phase Failed and one `update replicasets` (content not compared). | U rows "templates running, an analysis failed: Failed", "templates running, analyses successful or running and none required: Running", "templates running, all analyses successful and none required: Running until the duration is over"; E `TestExperimentFailedAnalysis`: `experimentPhase(rov1.AnalysisPhaseFailed)`, `assert.Equal(t, status.Message, ex.Status.Message)`, WaitFor `rs != nil && *rs.Spec.Replicas == 0`. | stronger | |
| 15 | TestCompleteExperimentOnSuccessfulRequiredAnalysisRun | Required analysis Successful: phase Successful, message "Required AnalysisRuns completed". The `get`+`update replicasets` it expects is a scale-**up** 0→1 caused by the fixture (S4), in the reconcile that completes the experiment. | U row "templates running, the one required analysis successful: Successful" (`wantMessage: "Required AnalysisRuns completed"`); E `TestExperimentAnalysisRun`: `assert.Equal(t, "Required AnalysisRuns completed", ex.Status.Message)`. | stronger | |
| 16 | TestDoNotCompleteExperimentWithRemainingRequiredAnalysisRun | Only `assert.NotEqual(… Successful)`. The phase actually patched is Pending (Running→Pending, again the fixture's ReplicaSet at 0; S6). | U rows "templates running, one of two required analyses still running: Running", "templates successful, a required analysis still running: the experiment keeps Running". | stronger | |
| 17 | TestCompleteExperimentWithNoRequiredAnalysis | Duration over, template Successful, a run that is not required still Running: phase Successful; the patch is the only call. | U row "templates successful, an analysis that is not required still running: Successful". | equivalent | |
| 18 | TestTerminateAnalysisRuns | `spec.terminate`: a `patch analysisruns` whose body sets `spec.terminate`, then the status patch. | E `TestExperimentTerminate` (`terminateExperiment`): `require.False(t, runs[0].Spec.Terminate)` before, WaitFor `len(runs) == 1 && runs[0].Spec.Terminate`, ReplicaSet to 0, `assert.Equal(t, rov1.AnalysisPhaseSuccessful, s.GetExperimentByName(name).Status.Phase)`. | stronger | |
| 19 | TestCreateAnalysisRunWithMetadataAndDryRun | Created run has exactly the two labels and two annotations of `analysisRunMetadata` and the two `dryRun` entries; phase Pending. | U `TestNewAnalysisRunCarriesTheExperiment/top`: exact `run.Labels`, `assert.Equal(t, map[string]string{"annotation-1": "y"}, run.Annotations)`, `assert.Equal(t, dryRun, run.Spec.DryRun)`, and "without an instance ID and without metadata the run has neither"; E `TestExperimentAnalysisRun`: `run.Labels["team"]`, `run.Annotations["note"]`, `assert.Equal(t, []rov1.DryRun{{MetricName: "other.*"}}, run.Spec.DryRun)`. | stronger (L1) | |
| 20 | TestCreateAnalysisRunWithMetadataAndDryRunWithClusterScope | Same with a ClusterAnalysisTemplate. | U same test, subtest "cluster-top"; E `TestExperimentClusterAnalysisTemplate`: labels, annotation, dry-run list. | stronger (L1) | |

## `experiments/conditions_test.go` (2)

| # | Old test | What it really asserts | Where it is asserted now | Verdict | No longer asserted |
|---|---|---|---|---|---|
| 21 | TestUpdateProgressingLastUpdateTime | Looks like: the Progressing condition gets a new `lastUpdateTime` and keeps `lastTransitionTime`. Compares: phase not patched, `availableAt` unset, template status `{1,1,1,1, Progressing, lastTransitionTime now}`, and that the patch has one condition. The condition itself is compared with itself (see fixture; M1). | U `TestCalculateExperimentConditions` "progress on a condition that is already true updates the time of the update only": `assert.Equal(t, earlier, cond.LastTransitionTime, "the transition time is kept")`, `assert.Equal(t, nowTime, cond.LastUpdateTime, "the update time is now")` — fails under M1. Counts taken from the ReplicaSet: E `TestExperimentTemplateNeverAvailable` (`templateStatus(ex, "pod").Replicas == 1`, `assert.EqualValues(t, 0, ts.AvailableReplicas)`), E `TestExperimentServices` (`assert.EqualValues(t, 1, ts.AvailableReplicas, template)`). | stronger (L2) | |
| 22 | TestEnterTimeoutDegradedState | Progressing longer than `progressDeadlineSeconds`: template Failed with "Template 'bar' exceeded its progressDeadlineSeconds (30)", its `lastTransitionTime` kept, phase Failed, no condition in the patch, `availableAt` unset. | E `TestExperimentTemplateNeverAvailable`: `assert.Equal(t, rov1.TemplateStatusFailed, ts.Status)`, `assert.Equal(t, "Template 'pod' exceeded its progressDeadlineSeconds (15)", ts.Message)`, `assert.Equal(t, ts.Message, failed.Status.Message)`; U row "a failed template fails the experiment with the template's message"; U `TestCalculateEnqueueDuration` "progressDeadlineSeconds 30, progressing for 10s: again in 20s". | stronger (L2) | |

## `experiments/controller_test.go` (6)

| # | Old test | What it really asserts | Where it is asserted now | Verdict | No longer asserted |
|---|---|---|---|---|---|
| 23 | TestNoReconcileForDeletedExperiment | Experiment with a deletion timestamp: no API call. (By reading: without the check the fixture's experiment, which has no templates, would be patched to Successful, so the test can fail.) | E `TestExperimentControllerQuiet` "quiet-deleting": its ReplicaSet is deleted after `ex.DeletionTimestamp != nil`; `assert.Empty(t, s.GetExperimentReplicaSets(ex), "the experiment is marked for deletion and got a new ReplicaSet")`. The deletion does make the controller reconcile it (`DeleteFunc` of the ReplicaSet informer). | partial (minor) | Any write other than a new ReplicaSet (a status patch, say) by that reconcile: it would fall before the window that `ExpectControllerQuiet` observes (B1). |
| 24 | TestAddInvalidSpec | Whole patch: only `status.conditions` = one InvalidSpec condition (True, InvalidSpec, "…has empty template name at index 0", both times now). No other call. | E `TestExperimentInvalidSpec`: wait `cond != nil && cond.Message == noName`; `assert.Equal(t, corev1.ConditionTrue, cond.Status)`, `assert.Equal(t, conditions.InvalidSpecReason, cond.Reason)`, `assert.Len(t, ex.Status.Conditions, 1)`, `assert.Empty(t, ex.Status.Phase)`, `assert.Empty(t, ex.Status.TemplateStatuses)`, `assert.Empty(t, s.GetExperimentReplicaSets(ex))`. | equivalent (L3) | |
| 25 | TestKeepInvalidSpec | The same InvalidSpec condition is already there: no API call. | E `TestExperimentControllerQuiet` "quiet-invalid": `require.NotEmpty(t, s.ControllerWrites(), …)`, `w.Then().ExpectControllerQuiet(10 * time.Second)`. U "an InvalidSpec condition stays while the spec is invalid" is about `calculateExperimentConditions`, which the controller does not reach for an invalid spec. | partial | That a reconcile of the still-invalid experiment writes nothing. Nothing makes the controller reconcile it inside the 10 s; the one such reconcile (after the controller's own patch) lies before the window. A write that leaves the object as it is, or that only differs when the clock has moved on (`lastUpdateTime`), is not seen (B1). |
| 26 | TestUpdateInvalidSpec | Condition with another message: whole patch replaces `conditions` by one InvalidSpec condition with the new message, both times now. | E `TestExperimentInvalidSpec`, second step: wait `cond.Message == repeated`; `assert.Len(t, ex.Status.Conditions, 1, "the condition is replaced, not added to")`; `assert.Empty(t, s.GetExperimentReplicaSets(ex))`. | equivalent (L3) | |
| 27 | TestRemoveInvalidSpec | Spec valid again: two `create replicasets`, names `foo-bar`, `foo-baz`; whole patch: both templates Progressing (zero counts, time now) and `conditions` = the Progressing condition only. | E `TestExperimentInvalidSpec`, third step: wait `invalidSpecCondition(ex) == nil && len(s.GetExperimentReplicaSets(ex)) == 2`; `assert.NotNil(t, conditions.GetExperimentCondition(ex.Status, rov1.ExperimentProgressing))`; `assert.ElementsMatch(t, []string{name + "-a", name + "-b"}, names)`; U "an InvalidSpec condition goes when the spec is valid again". | equivalent (L2) | |
| 28 | TestRun | No assertion: `Run` returns after the queue is shut down and the context cancelled. | The e2e harness, in-process mode only: `fixtures.StartController` waits for "Started controller"; `ctrl.Stop()` in `main_test.go` returns an error ("did not stop within", "stopped with an error", recovered panics) that fails the run. `Manager.Run` waits for `experimentController.Run`. | equivalent | |

## `experiments/experiment_test.go` (25)

| # | Old test | What it really asserts | Where it is asserted now | Verdict | No longer asserted |
|---|---|---|---|---|---|
| 29 | TestSetExperimentToPending | New experiment: a `create replicasets`; whole patch: phase Pending, template Progressing with zero counts and time now, Progressing condition (True, ReplicaSetUpdated, message, times now). | U `TestCalculateStatusPhase` "a new experiment is Pending"; U `TestCalculateExperimentConditions` "a template status that is new counts as progress" (status, reason, message, `assert.Equal(t, nowTime, cond.LastTransitionTime)`); E `TestExperimentTemplateNeverAvailable`: `assert.Equal(t, rov1.AnalysisPhasePending, pending.Status.Phase)`, `assert.Equal(t, rov1.TemplateStatusProgressing, ts.Status)`, condition status and reason, `assert.Equal(t, name+"-pod", rs.Name)`. | stronger (L2) | |
| 30 | TestAddScaleDownDelayToRS | Template done, default delay: a JSON patch on the ReplicaSet that adds `scale-down-deadline` = now+30 s exactly; a get; no update, so not scaled down in that reconcile. | E `TestExperimentScaleDownDelay` (`scaleDownDelaySeconds: 60`): `assert.Greater(t, time.Until(deadline), 30*time.Second, …)`, `assert.LessOrEqual(t, time.Until(deadline), 60*time.Second)`, `assert.EqualValues(t, 1, *rs.Spec.Replicas, "the ReplicaSet was scaled down before its deadline")`. The default of 30: `utils/defaults` `TestGetExperimentScaleDownDelaySecondsOrDefault`. (Loose bound: B6.) | equivalent | |
| 31 | TestRemoveScaleDownDelayFromRS | Delay 0, ReplicaSet with a deadline: a JSON patch that removes the annotation (exact), a get, then an `update replicasets` (content not compared). | E `TestExperimentScaleDownDelay`, second half: `PatchExperiment(name, …"scaleDownDelaySeconds":0…)`, WaitFor `*rs.Spec.Replicas == 0 && !hasDeadline`, Service gone, `templateStatus(ex, "pod").ServiceName == ""`. | stronger | |
| 32 | TestScaleDownRSAfterFinish | Comment says the annotation is added; in fact the deadlines are already in the past: two ReplicaSet updates with replicas 0, phase Successful, and no `delete services` in that reconcile. The second half builds a fixture, expects a `delete services` and never runs it: it asserts nothing. | E0 `TestExperimentWithServiceAndScaleDownDelay` (after Successful `…Status.Replicas == 0`, then `ExpectExperimentServiceCount("experiment-with-service", 0)`); E `TestExperimentScaleDownDelay`: `assert.Len(t, s.GetExperimentServices(ex), 1, "the Service was deleted while the ReplicaSet still runs")`, later gone; U row "templates successful, no analyses: Successful". | stronger | |
| 33 | TestScaleDownRSWhenSvcNotDeleted | As 32 with `spec.terminate`: both ReplicaSets updated to 0, phase Successful, no `delete services` while replicas are available. | E `TestExperimentTerminate`: WaitFor `*rs.Spec.Replicas == 0`, phase Successful. Service kept while the pods run: E `TestExperimentScaleDownDelay` as in 32 (same line of `reconcileTemplate`). | equivalent | |
| 34 | TestSetAvailableAt | All templates available: phase Running, `availableAt` set, both templates Running 1/1; conditions: the count only. | U row "all templates running: Running" with `assert.Equal(t, nowTime, *got.AvailableAt, "availableAt is set to now")`; E `TestExperimentServices`: `assert.NotNil(t, ex.Status.AvailableAt)`, `assert.Equal(t, rov1.TemplateStatusRunning, ts.Status, template)`, `assert.EqualValues(t, 1, ts.AvailableReplicas, template)`. | stronger (L2) | |
| 35 | TestNoPatch | Experiment that is Running and unchanged: no API call. | E `TestExperimentControllerQuiet` "quiet-running": `ExpectControllerQuiet(10 * time.Second)`, `assert.Equal(t, rov1.AnalysisPhaseRunning, s.GetExperimentByName(running).Status.Phase)`; U "no change in the replica counts leaves the conditions alone": `assert.Equal(t, []v1alpha1.ExperimentCondition{old}, got.Conditions)`. | partial | As 25: that one reconcile of the unchanged experiment makes no call (B1). |
| 36 | TestSuccessAfterDurationPasses | Duration over: whole patch: phase Successful, both templates Successful, condition Progressing False / ExperimentCompleted / message / times now. No ReplicaSet call in that reconcile. | U row "templates successful, no analyses: Successful"; U conditions "a successful experiment is no longer progressing" (status, reason, message); E `TestExperimentScaleDownDelay` (`duration: 5s`) waits for `ex.Status.Phase == rov1.AnalysisPhaseSuccessful`, which needs every template Successful. | equivalent (L2, L3) | |
| 37 | TestDontRequeueWithoutDuration | `reconcile()` does not call `enqueueExperimentAfter`; phase Running. | U `TestCalculateEnqueueDuration` "no duration and every template at its replicas: nothing to wait for": `assert.Nil(t, got)`; phase: U "all templates running: Running". (`reconcile()` calling the function is run on a cluster only; a hot loop of reconciles that write nothing would not be noticed there.) | equivalent | |
| 38 | TestRequeueAfterDuration | Requeue after about 20 s (±150 ms). | U "duration 30s, available for 10s: again in 20s": `assert.Equal(t, *tt.want, *got)`. The requeue happening: every e2e test with a duration. | equivalent | |
| 39 | TestRequeueAfterProgressDeadlineSeconds | Requeue after about 600 s. | U "a template progressing since now, default deadline: again in 600s". | equivalent | |
| 40 | TestFailReplicaSetCreation | Two templates, the second create fails: `templateStatuses[1]` Error, phase Error. Message not compared. | E `TestExperimentReplicaSetCreateError`: `assert.Equal(t, rov1.TemplateStatusError, ts.Status)`, message contains "Failed to create ReplicaSet for template 'pod'" and "injected by the e2e test", `assert.Equal(t, ts.Message, ex.Status.Message)`, `assert.GreaterOrEqual(t, failures.Hits(), 1, …)`; U row "a template in error puts the experiment in Error". | stronger | |
| 41 | TestFailServiceCreation | Service create fails: template Error, "Failed to create Service foo-bad for template 'bad'", phase Error. | E `TestExperimentServiceCreateError`: the same message with the test's names, `"injected by the e2e test"`, `assert.Empty(t, ts.ServiceName)`, `assert.Empty(t, s.GetExperimentServices(ex))`, phase Error. | stronger | |
| 42 | TestFailAddScaleDownDelay | Looks like: adding the scale-down annotation fails. The `patch` reactor is never called (delay 0, no annotation; S2 counts 0 patch calls). The ReplicaSet is simply missing from the fake clientset, so the scale-down `update` fails NotFound: template Error, "Unable to scale ReplicaSet for template 'bar' to desired replica count '0'", phase Error. | E `TestExperimentScaleDownError`: wait `templateStatus(ex, "pod").Status == rov1.TemplateStatusError`, `assert.Contains(t, ts.Message, "Unable to scale ReplicaSet for template 'pod' to desired replica count '0'")`, `require.GreaterOrEqual(t, failures.Hits(), 1, …)`; template Error → phase Error: U row "a template in error puts the experiment in Error". | equivalent | |
| 43 | TestFailAddScaleDownDelayIsConflict | Looks like: a conflict while adding the annotation. The fixture's ReplicaSet has `spec.replicas` 0, so the conflicting update is a scale-**up**. Asserts: update was called, template Running without message, phase Running. The requeue is not observed. | E `TestExperimentScaleUpConflict`: `assert.Equal(t, 1, conflict.Hits(), …)`, `assert.Equal(t, rov1.TemplateStatusRunning, ts.Status)`, `assert.Empty(t, ts.Message)`, `assert.Empty(t, ex.Status.Message)`, and Running is reached, which needs another attempt. | stronger | |
| 44 | TestDeleteOutdatedService | Name and comment say the outdated Service is deleted. Nothing is deleted: the only call is `create services` (S3). Asserts: with a Service of another name associated with the template, a Service named after the ReplicaSet is created and recorded. `assert.NotContains(t, exCtx.templateServices, wrongService.Name)` looks for a Service name among template names and cannot fail. | Service named after the ReplicaSet and recorded: E `TestExperimentServices` (`assert.Equal(t, name+"-plain", templateStatus(ex, "plain").ServiceName)`, `assert.Equal(t, rs.Name, plain.Name)`); U `TestServiceRecordedFromExistingService` (Service of the same name exists). | partial | The case the test sets up: a Service of another name is already associated with the template (in `templateServices` / `status.serviceName`), and the one named after the ReplicaSet is created and recorded in its place. |
| 45 | TestDeleteServiceIfServiceFieldNil | Template without `service`, a Service associated: status `serviceName` cleared, map entry nil. (The delete goes to a fake that does not have the Service.) | E `TestExperimentServices`, last step: wait `templateStatus(ex, "plain").ServiceName == "" && len(services) == 1 && services[0].Name == "the-name-i-want"`. | stronger | |
| 46 | TestServiceInheritPortsFromRS | Service `foo-bar` with port 80 and port name from the container. | E `TestExperimentServices`: `assert.Equal(t, "http", port.Name)`, `assert.EqualValues(t, 8080, port.Port)`, `assert.Equal(t, 8080, port.TargetPort.IntValue())`, protocol, `assert.Equal(t, rs.Labels, plain.Spec.Selector, …)`. | stronger | |
| 47 | TestServiceNameSet | `service.name` is the Service's name. | E `TestExperimentServices`: `assert.Equal(t, "the-name-i-want", named.Name)`, `assert.Equal(t, "the-name-i-want", templateStatus(ex, "named").ServiceName)`. | stronger | |
| 48 | TestCreatenalysisRunWithClusterTemplatesAndTemplateAndInnerTemplates | Two analyses, one namespaced with nested references, one cluster-scoped: two creates, names `foo-exp-bar`, `foo-exp-bar-2`, 5 and 1 metrics (counts only); whole patch: phase Pending (from Running), template Progressing, condition, both `analysisRuns` Pending with their run names. The expected run objects are not compared. | U `TestNewAnalysisRunResolvesTemplates` "templates that refer to templates, namespaced and cluster-scoped, one of them twice": `assert.ElementsMatch(t, tt.wantMetrics, metricNames(run))` (names, not a count); name: U `TestNewAnalysisRunCarriesTheExperiment` `assert.Equal(t, "exp-check", run.Name)`; E `TestExperimentClusterAnalysisTemplate`; Running→Pending: U row "a template that progresses again takes a Running experiment back to Pending". | partial (minor) (L1) | An experiment with two analyses gets two runs, each recorded under its analysis. Every new scenario that creates a run has one analysis. |
| 49 | TestCreatenalysisRunWithTemplatesAndNoMetricsAtRoot | As 48 with a root template that has only references: 4 and 1 metrics. | U "a template that has only references". | partial (minor) (L1) | As 48. |
| 50 | TestAnalysisTemplateNotFoundShouldFailTheExperiment | Experiment already available, template missing: whole patch: phase Error, message and `analysisRuns[0]` = Error, "Failed to create AnalysisRun for analysis 'exp-bar': analysistemplate.argoproj.io \"bar\" not found". | U `TestNewAnalysisRunResolvesTemplates` "the template does not exist": `assert.Contains(t, err.Error(), tt.wantErr)`. An error of `newAnalysisRun` becoming analysis and experiment Error with "Failed to create AnalysisRun for analysis 'check'": E `TestExperimentAnalysisTemplateMissing` "missing-inner-template", `assert.Equal(t, status.Message, ex.Status.Message, name)`. | equivalent | |
| 51 | TestClusterAnalysisTemplateNotFoundShouldFailTheExperiment | Same, cluster-scoped. | U "the cluster template does not exist"; same e2e case for the rest. | equivalent | |
| 52 | TestInnerAnalysisTemplateNotFoundShouldFailTheExperiment | A referenced template is missing: same patch with `"bar2" not found`. | E "missing-inner-template": "Failed to create AnalysisRun for analysis 'check'", `analysistemplate.argoproj.io "inner-does-not-exist" not found`, no runs, `assert.NotNil(t, …("missing-inner-template").Status.AvailableAt)`; U "a template that the template refers to does not exist". | stronger | |
| 53 | TestInnerClusterAnalysisTemplateNotFoundShouldFailTheExperiment | A cluster template two levels down is missing. | U "a cluster template further down does not exist"; same e2e case for the rest. | equivalent | |

## `experiments/replicaset_test.go` (9)

| # | Old test | What it really asserts | Where it is asserted now | Verdict | No longer asserted |
|---|---|---|---|---|---|
| 54 | TestCreateMultipleRS | Two templates: two creates named `foo-bar`, `foo-baz`; whole patch with both templates Progressing and the Progressing condition. | E `TestExperimentInvalidSpec`: `assert.ElementsMatch(t, []string{name + "-a", name + "-b"}, names)`; E `TestExperimentServices`: `assert.Equal(t, name+"-"+template, rs.Name)` for both templates; U `TestNewReplicaSetFromTemplateFields`. | stronger (L2) | |
| 55 | TestCreateMissingRS | One ReplicaSet exists: only the other is created (one create), named `foo-baz`; whole patch. | E `TestExperimentReplicaSetRecreated`: WaitFor `rs != nil && rs.UID != oldA.UID && rs.Status.AvailableReplicas == 1`, `assert.Equal(t, oldA.Name, s.GetReplicaSetFromExperiment(ex, "a").Name)`, `assert.Equal(t, oldB.UID, s.GetReplicaSetFromExperiment(ex, "b").UID, …)`. | stronger (L2) | |
| 56 | TestTemplateHasMultipleRS | Two ReplicaSets for one template: `syncHandler` returns an error; no API call. | U `TestReplicaSetsByTemplate` "two ReplicaSets for one template is an error": `assert.EqualError(t, err, "multiple ReplicaSets match single experiment template: a")`. | partial (minor) | That the reconcile stops there: `syncHandler` returning the error and writing nothing. |
| 57 | TestNameCollision | A ReplicaSet of the wanted name exists under another controller: the create (AlreadyExists), then two experiment patches. First: `templateStatuses[bar].collisionCount == 1`. Second: template Progressing **without** `collisionCount` and without `lastTransitionTime` (S5): the test pins that the count is dropped again. Conditions: count only. The template is not put in Error. | Decision: U `TestReplicaSetSemanticallyEqual` "controlled by something else". Handling: E `TestExperimentReplicaSetNameCollision`, which is `fixtures.KnownFailure` — skipped unless named with `-run` or `E2E_RUN_KNOWN_FAILURES=true` — and expects the opposite outcome (`assert.NotEqual(t, firstRS.Name, secondRS.Name)`, second experiment Running). | partial | By any test that runs by default: what the controller does on a collision — the count patched into the status, the template left Progressing and not in Error, the other ReplicaSet untouched. |
| 58 | TestNameCollisionWithEquivalentPodTemplateAndControllerUID | Same calls and patches when the existing ReplicaSet is the experiment's own but annotated for another template. | U `TestReplicaSetSemanticallyEqual` "annotated for another template"; U `TestReplicaSetsByTemplate` (`unknownTemplate` is left alone). Handling as 57. | partial | As 57. |
| 59 | TestReplicaSetAlreadyExistsMissingFromCacheFallsBackToAPI | `createReplicaSet` called directly, ReplicaSet in the fake API and not in the lister: returns it, no error. | E `TestExperimentReplicaSetMissingFromCache`: the hash label is removed so the label-filtered informer drops the ReplicaSet; wait for `call.Verb == "create" && call.Resource == "replicasets" && call.Status == http.StatusConflict`; then `assert.Equal(t, rov1.TemplateStatusRunning, ts.Status)`, `assert.Empty(t, ts.Message)`, `assert.Equal(t, rs.UID, owned[0].UID)`, `assert.NotContains(t, owned[0].Labels, rov1.DefaultRolloutUniqueLabelKey, …)`. Without the fallback the template would be in Error. | stronger | |
| 60 | TestReplicaSetAlreadyExistsListerNonNotFoundError | A hand-written lister returns "indexer failure": `createReplicaSet` returns that error and no ReplicaSet. | Nothing. A lister backed by an informer only returns NotFound, so no cluster scenario reaches the branch. | not covered | The branch `if !errors.IsNotFound(rsErr) { return nil, rsErr }` of `createReplicaSet`. |
| 61 | TestReplicaSetAlreadyExistsAPIGetFailure | Lister miss and the API read fails: error returned, contains "API server unavailable". | E `TestExperimentReplicaSetMissingFromCacheGetError`: `assert.GreaterOrEqual(t, failures.Hits(), 1, …)`, message contains "Failed to create ReplicaSet for template 'pod'" and "injected by the e2e test", `assert.Equal(t, rov1.AnalysisPhaseError, ex.Status.Phase)`. In the Running state no other `get replicasets` is made, so the fault is hit where intended. | stronger | |
| 62 | TestNewReplicaSetFromTemplate | Name, namespace, the two annotations, the template's label copied, container name and image. The four `assert.NotNil` on label values are on strings and cannot fail. | U `TestNewReplicaSetFromTemplateFields`: `require.NotEmpty(t, podHash)`, exact maps for `rs.Labels`, `rs.Spec.Selector.MatchLabels`, `rs.Spec.Template.Labels`, owner, `assert.Equal(t, template.Template.Spec, rs.Spec.Template.Spec)`, `minReadySeconds`, replicas 0, hash stable and different for another pod template. | stronger | |

**Counts:** stronger 35, equivalent 16, partial 10 (4 of them minor), not covered 1. Total 62.
Sixteen rows that are not `partial` carry a literal marker — L1 on 2, 7, 8, 11, 19, 20; L2 on 21, 22,
27, 29, 34, 36, 54, 55; L3 on 24, 26, 36 — see the list at the end of A.

## A. Gaps, most important first

1. **Rows 57, 58 — name collision of ReplicaSets.** The only scenario test is a known failure that
   is skipped by default and asserts the outcome the product does not have. Between now and the fix
   nothing that runs guards what must hold either way.
   *Smallest addition:* move the part of `TestExperimentReplicaSetNameCollision` that holds today
   into a test that runs: after the second Experiment is applied and the controller has reconciled
   it (`ControllerWrites` shows a `create replicasets` answered 409), assert
   `firstRS.UID` unchanged, the first Experiment still Running, and no template of the second in
   Error. Pinning the `collisionCount` patch itself would need a fake; given S5 (the next patch
   drops it) I would not pin it.
2. **Rows 25, 35, 23 — "a reconcile with nothing to do writes nothing".** One change closes all
   three, in `TestExperimentControllerQuiet`: after the controller has settled take
   `before := len(s.ControllerWrites())`, then give each Experiment a reconcile inside the observed
   time (`pokeExperiment` for the running and the invalid one; for the deleting one take `before`
   ahead of `DeleteObject("replicaset", …)`), and assert that `s.ControllerWrites()[before:]` stays
   empty for a few seconds. As written, the window contains no reconcile (B1).
3. **Row 9 — argument that cannot be resolved.** *Smallest addition:* a fourth Experiment in
   `TestExperimentAnalysisTemplateMissing` whose analysis has
   `args: [{name: x, value: "{{not a real substitution}}"}]` on an existing template; expect phase
   Error, message containing "Failed to create AnalysisRun for analysis 'check'" and
   "failed to resolve {{not a real substitution}}", and no AnalysisRun.
4. **Row 44 — a Service of another name is associated with the template.** Would need a fake
   (`CreateService` needs a clientset) to pin what the code does. A cluster scenario exists (change
   `service.name` of a running template), but by reading it ends with two Services for one
   template and `getServicesForExperiment` failing every reconcile with "multiple Services match
   single experiment template" (not established on a cluster). Decide what the behaviour should be
   before pinning it; the old test's name promised a deletion that never happened.
5. **Rows 48, 49 — two analyses in one Experiment.** *Smallest addition:* a second analysis (for
   example a namespaced one next to the cluster-scoped one in
   `TestExperimentClusterAnalysisTemplate`), `require.Len(t, runs, 2)` and both names in
   `analysisRunStatus(ex, …).AnalysisRun`.
6. **Row 56 — two ReplicaSets for one template.** The decision is asserted; that the reconcile
   stops is not. On a cluster: apply a copy of the Experiment's ReplicaSet under another name
   (same owner reference, annotations and hash label), then assert `s.ControllerWrites()` gets no
   new entry and there are still two ReplicaSets. Otherwise would need a fake. Low.
7. **Row 60 — lister error that is not NotFound.** Would need a fake (a lister stub and a
   clientset), or the AlreadyExists branch of `createReplicaSet` as a function of its own. Cannot
   happen with the informer's lister. Lowest.

Literal values that old tests compared and no replacement compares (no verdict changed):

- **L1** — `status.analysisRuns[].phase == "Pending"` in the patch of the reconcile that creates or
  adopts the run (rows 2, 7, 8, 11, 19, 20 by `assert.Equal(t, v1alpha1.AnalysisPhasePending, …)`;
  48, 49 by patch equality). U only feeds Pending in; E waits for the run name or for Running. On a
  cluster the value lasts until the next reconcile, which copies the run's own phase (by reading,
  possibly an empty one). Would need a fake, or a stub of the AnalysisRun client.
- **L2** — the value of `templateStatuses[].lastTransitionTime`: now when the ReplicaSet is created
  or scaled or its counts change, kept otherwise (rows 21, 22, 27, 29, 34, 36, 54, 55, by patch
  equality or `assert.Contains`). Now: `assert.NotNil(t, ts.LastTransitionTime)` once, and the 15 s
  deadline of `TestExperimentTemplateNeverAvailable` indirectly. *Addition without a clientset:*
  a unit table over `reconcileTemplate` for a ReplicaSet that exists at its desired size (it then
  makes no client call; it needs only a recorder): counts, Running / Progressing / Successful after
  the duration / Failed after the deadline, and the transition time.
- **L3** — the times of the InvalidSpec condition (both now when added; transition time new when
  the message changes; rows 24, 26) and of the ExperimentCompleted condition (row 36). U asserts
  times for the ReplicaSetUpdated condition only. Two `assert.Equal(t, nowTime, …)` lines in
  "a successful experiment is no longer progressing" cover row 36; rows 24, 26 would need a fake
  (the condition is set in `syncHandler`).

## B. Problems in the new tests

1. **`TestExperimentControllerQuiet` observes a window in which nothing is reconciled.**
   `w.Then().ExpectControllerQuiet(10 * time.Second)` first waits for 5 s without a write, then
   counts writes for 10 s. Nothing makes the controller reconcile the running or the invalid
   Experiment in that time: no requeue (`calculateEnqueueDuration` is nil; the invalid one returns
   before `reconcile`), no event, and the resync period is `controller.DefaultOptions()`'s 15
   minutes. The reconcile "with nothing to do" is the one the controller's own last patch
   triggered, before the window; a write it made is noticed only if it changes the object again
   and so keeps the controller going. A patch or update that leaves the object as it is, or one
   that differs only once the clock's second has changed, ends the chain and is inside the settle
   time. For the deleting Experiment the reconcile is provoked (ReplicaSet deleted) but also before
   the window; only `assert.Empty(t, s.GetExperimentReplicaSets(ex), …)` checks it. The comment
   ("checks that the controller writes nothing when there is nothing to do, for three Experiments")
   says more than that. Fix: A2.
2. **`TestExperimentTerminateWithRequiredAnalysis` cannot pass with the present controller, and is
   not marked.** `reconcileAnalysisRun` returns at `if ec.isTerminating { … return }` before
   `newStatus.Phase = run.Status.Phase`, so once `spec.terminate` is set the status of the analysis
   stays Running; with a required analysis `calculateStatus` then keeps the phase Running for good.
   S1 (fake clientset, run Successful in the API, three reconciles): `phase="Running"
   runPhase="Running"` each time; with `required=false` the phase is Successful at once. The test's
   last wait (`ex.Status.Phase.Completed()`) would time out. It has no `fixtures.KnownFailure` and
   is not in `expected-skips.txt`. Not established on a cluster.
3. **`TestExperimentReplicaSetGetError`: the single `get replicasets` fault can be used up by
   another read.** `Fault{Verb: "get", Resource: "replicasets", …, Times: 1}` is meant for the read
   before the scale-up. If the reconcile that follows the first status patch runs before the
   ReplicaSet informer has the new ReplicaSet, `createReplicaSet` tries to create it again, gets
   AlreadyExists, misses in the lister and reads from the API: that read takes the fault, the
   template goes to Error ("Failed to create ReplicaSet…") and stays there, and the wait for
   Running times out. A false failure, not a false pass; likelihood not established. Also: the
   test body (`Running`, `failure.Hits() == 1`) passes with or without the panic it is about; only
   the fixture's cleanup (`dumpOnFailure`: "the controller recovered from a panic") fails it. The
   comment says so; it holds for the in-process controller only.
4. **The two known-failure tests assert nothing by default, and each is shaped for one fix.**
   `TestExperimentScaleDownRetriedAfterError`: `w.WaitForControllerQuiet(3 * time.Second)` is
   called while the fault is still in place, and a write that a fault made fail counts as a write.
   A fix that retries at a fixed short interval — the controller's own idiom,
   `ec.enqueueExperimentAfter(ec.ex, time.Second)` — never gives 3 quiet seconds, and the test
   fails at that wait although the product would be right. (A rate-limited retry reaches 4 s gaps
   after about twelve failures and would pass.) `TestExperimentReplicaSetNameCollision`:
   `assert.NotEqual(t, firstRS.Name, secondRS.Name)` and the wait for the second Experiment to be
   Running accept only a fix that renames; refusing the collision with an Error would fail it.
   Whether any CI job sets `E2E_RUN_KNOWN_FAILURES=true`: not established.
5. **`TestExperimentAdoptsAnalysisRun` depends on a race it does not control.** The hand-made run
   (`sleep 45`) has to be still running when the Experiment becomes available (pod ready plus
   `minReadySeconds: 15`). If the pod takes about 30 s longer to start than the run's Job,
   `CreateWithCollisionCounter` finds a completed run and creates `adopts-check.1`; the test fails
   with "the controller started a run of its own". False failure on a slow node.
6. **`TestExperimentScaleDownDelay` says "keeps running for scaleDownDelaySeconds"** and checks
   `*rs.Spec.Replicas == 1` and the Service once, at the moment the annotation is first seen; the
   delay is then set to 0. The deadline is accepted anywhere in (30 s, 60 s] for a delay of 60 s
   (`assert.Greater(t, time.Until(deadline), 30*time.Second, …)`); the old test compared the exact
   value. A bound of 50 s would do.
7. **Instance ID.** In `TestExperimentAnalysisRun`,
   `if assert.NotEmpty(t, instanceID, "the test's Experiment has no instance ID, so nothing is said about the run's")`
   fails the test when the suite runs with `E2E_INSTANCE_ID=""` (allowed by `settings.go`), where
   the message suggests it only says nothing. In `TestExperimentClusterAnalysisTemplate`,
   `assert.Equal(t, ex.Labels[…], run.Labels[…])` cannot fail in that setting (both empty).
8. **State read after the controller may have moved on.** `TestExperimentAnalysisRun`:
   `assert.NotNil(t, ex.Status.AvailableAt, "an AnalysisRun was started before the experiment was available")`
   reads the Experiment again after the wait returned; a controller that started the run too early
   may have become available by then. The property is properly checked in
   `TestExperimentTemplateNeverAvailable`. There, the last
   `assert.Empty(t, s.GetExperimentAnalysisRuns(failed), …)` is read when Failed is first seen,
   before the reconcile that the Failed patch triggers.
9. **Cleanup.**
   - `quiet-deleting` carries the finalizer `e2e.argoproj.io/hold`, removed only by
     `ReleaseExperimentOnCleanup` (a `t.Cleanup`). If the test process dies first (a `-timeout`
     panic, a kill), the namespace can never finish deleting: `SweepTestNamespaces` deletes
     namespaces, removes no finalizer, and skips namespaces that are already terminating.
   - ClusterAnalysisTemplates (`ClusterScopedName`) are deleted only by
     `deleteClusterScopedOnCleanup`, which does nothing with `E2E_DEBUG=true`, and nothing sweeps
     cluster-scoped leftovers at the start of a run. The names are unique per namespace, so they
     do not collide; they accumulate.
   - `ReleaseExperimentOnCleanup` does not look at `E2E_DEBUG`: the Experiment one wanted to keep
     is gone.
10. **Comments that say more than the code checks.**
    - U `TestNewAnalysisRunCarriesTheExperiment`: the comment lists "the arguments". `args` is
      passed, the template declares none, `MergeArgs` drops it, and nothing is asserted about
      `run.Spec.Args`.
    - E `TestExperimentAnalysisTemplateMissing`: "The third one got as far as being available, the
      first two did not." Only the third is asserted (`assert.NotNil`).
    - B1 and B6 above.
11. **`TestExperimentReplicaSetMissingFromCache` waits for an implementation detail**, a
    `create replicasets` answered 409, as its sign that the cache was empty. A controller that
    looked the ReplicaSet up before creating would make the wait time out though it behaves well.
12. **`ExpectExperimentServices` sorts Services by template with `experiments.GetServiceForExperiment`**,
    the controller's own function; `TestExperimentServices` takes `services["plain"]` and
    `services["named"]` from it. The count check by owner UID (`GetExperimentServices`) is independent.
13. **`waitForControllerQuiet` returns at once when no write was recorded yet** (`len(writes) == 0`),
    and "no write for N seconds" is not "done": a retry waiting longer than N is not seen. The
    callers here guard against the first (`require.NotEmpty(t, s.ControllerWrites(), …)`, or a
    wait for Running before).
14. **Order of creation.** By reading, an analysis whose template is not yet in the controller's
    cache at the first reconcile is put in Error and stays there (`newStatus` starts as a copy of
    the previous status). The tests apply the template and the Experiment with separate `kubectl`
    calls, so the window is small. Not established on a cluster.

## C. Behaviour the new tests pin down that looks wrong or questionable

1. U `TestCalculateStatusPhase` "templates running, the required analysis successful, another
   still running: Running" (the author's comment already asks). What follows, S8 with the fake
   clientset: the next reconcile scales the ReplicaSet to 0 and terminates the other run; the phase
   then stays Running in every later reconcile, because the status of the terminated run is never
   read again (same cause as B2).
2. U "a template that progresses again takes a Running experiment back to Pending": the phase goes
   backwards while `availableAt` stays. `TestExperimentReplicaSetRecreated` passes through it.
3. E `TestExperimentScaleDownError`: the template of a finished Experiment goes from Successful to
   Error when the scale-down fails, although `reconcileTemplate` says "Don't allow template
   statuses to transition out of completed statuses". By reading the Experiment's phase stays
   Successful and its pods keep running (the known failure in B4).
4. E `TestExperimentReplicaSetCreateError`, `…ServiceCreateError`, `…AnalysisRunCreateError`: one
   refused create ends the Experiment in Error for good; a conflict on an update is retried.
5. E `TestExperimentInvalidSpec`: `assert.Empty(t, ex.Status.Phase)` — an Experiment with an
   invalid spec has no phase at all.
6. E `TestExperimentAnalysisTemplateMissing`: a missing template stops the Experiment before any
   pod runs; a missing template that another template refers to is found only once the pods are
   available (`assert.NotNil(t, …AvailableAt)`).
7. U `TestCalculateEnqueueDuration` "a template without a transition time is not waited for": a
   Progressing template without `lastTransitionTime` never meets its progress deadline
   (`reconcileTemplate` then measures from now). That is the state a name collision leaves (S5).
8. U `TestNewReplicaSetFromTemplateFields`: `assert.Equal(t, "exp-a", rs.Name)` — the name has
   neither the hash nor the collision count, so `collisionCount` cannot resolve a collision.
9. U `TestReplicaSetsByTemplate`, `unknownTemplate`: a ReplicaSet the Experiment controls for a
   template name it no longer has is left alone, so never scaled down while the Experiment lives.

Seen while reading, pinned by no test: after `spec.terminate` the status of every analysis is
frozen (S1; with an analysis that is not required the Experiment is Successful with the analysis
still shown as Running); for a template with `service.name` every reconcile makes a create that is
refused and a get (`createTemplateService` compares the Service's name with the ReplicaSet's).

## Scratch runs

All through `go test -overlay <file> ./experiments/ -run … -count=1 -v`; the repository was not
written to. Files: `scratch/zz_scratch_test.go` (S1–S7), `scratch/zz_scratch2_test.go` (S8),
`scratch/conditions_m1.go` (M1), `scratch/overlay*.json`.

| Run | Question | Result |
|---|---|---|
| S1 | `spec.terminate`, run ended: does the Experiment end? | required: `phase="Running" runPhase="Running"` in three reconciles. Not required: `phase="Successful" runPhase="Running"`. |
| S2 | Old `TestFailAddScaleDownDelay`: is the patch reactor hit? | `patchCalls=0 kubeActions=[update replicasets]`, message "…: replicasets.apps \"foo-bar\" not found". |
| S3 | Old `TestDeleteOutdatedService`: is anything deleted? | `kubeActions=[create services]`. |
| S4 | Old `TestCompleteExperimentOnSuccessfulRequiredAnalysisRun`: what is the update? | `updated RS replicas=1`; the same patch sets phase Successful with the template Progressing. |
| S5 | Old `TestNameCollision`: the second patch | `templateStatuses":[{"availableReplicas":0,"name":"bar","readyReplicas":0,"replicas":0,"status":"Progressing","updatedReplicas":0}]` — no `collisionCount`, no `lastTransitionTime`. |
| S6 | Old `TestDoNotComplete…`: the phase patched | `"phase":"Pending"`, `updated RS replicas=1`. |
| S7 | Old `TestUpdateProgressingLastUpdateTime`: the patch | one Progressing condition and the template status. |
| S8 | Required analysis done, another still running | reconcile 2: `rsSpecReplicas=0 optionalRunTerminate=true`; `phase="Running"` through reconcile 6 with the other run Successful in the API. |
| M1 | `calculateExperimentConditions` without `condition.LastTransitionTime = currentCond.LastTransitionTime` | old `TestUpdateProgressingLastUpdateTime` passes; U "progress on a condition that is already true updates the time of the update only" fails. |

## Resolution

Added by the author of the replacements, after the review. The review is of
the tree as it was before the changes listed here.

Two of its predictions were then seen on a cluster (fork runs 46195532654 and
46195535620): `TestExperimentTerminateWithRequiredAnalysis` failed on every
attempt, as B2 says, and the read fault of B3 is no longer placed where
another read can take it.

### A. Gaps

| # | Gap | What was done |
|---|---|---|
| 1 | Name collision asserted only by a skipped test | `TestExperimentReplicaSetNameCollisionLeavesTheFirstAlone` runs by default: the Experiment that had the ReplicaSet keeps it and goes on running, and the second does not control it. |
| 2 | "A reconcile with nothing to do writes nothing" | `TestExperimentControllerQuiet` now takes the number of writes, gives each of the three Experiments a reason to be reconciled, and fails on any write after that (`ExpectNoControllerWritesSince`). |
| 3 | An argument that cannot be resolved | A fourth Experiment in `TestExperimentAnalysisTemplateMissing`: phase Error, the message, no AnalysisRun. |
| 4 | A Service of another name for the template | Not done. `TestDeleteOutdatedService` is a dropped row of the ledger; what the product should do when `service.name` changes is an open question. |
| 5 | Two analyses in one Experiment | `TestExperimentClusterAnalysisTemplate` has two analyses, one from a ClusterAnalysisTemplate and one from an AnalysisTemplate, and asserts both runs. |
| 6 | Two ReplicaSets for one template: the reconcile stops | Not done. The decision is asserted by `TestReplicaSetsByTemplate`. |
| 7 | A lister error that is not "not found" | Not done; cannot happen with the lister the controller has. A dropped row of the ledger. |
| L1 | `Pending` in the status right after the run is created | Not done. It lasts until the next reconcile. |
| L2 | The values of `templateStatuses[].lastTransitionTime` | Not done beyond what the review lists. A unit table over `reconcileTemplate` for a ReplicaSet that exists would cover it without a clientset. |
| L3 | Times of the conditions | The unit test asserts both times of the ExperimentCompleted condition now. The times of the InvalidSpec condition are not asserted. |

### B. Problems in the new tests

| # | Problem | What was done |
|---|---|---|
| 1 | The quiet test watched a window without a reconcile | Fixed, see A2. |
| 2 | `TestExperimentTerminateWithRequiredAnalysis` cannot pass | Confirmed on a cluster. The test is a known failure now, with `fix-plans/experiment-analysis-status-stale.md`. |
| 3 | The one read fault can be taken by another read | The fault is now set once the Experiment runs, and the scale-up it hits is from one replica to two. |
| 4 | The known-failure tests accept one fix only | `TestExperimentScaleDownRetriedAfterError` goes on when the controller is quiet or has shown that it retries. `TestExperimentReplicaSetNameCollision` accepts a second Experiment that runs with a ReplicaSet of its own or one that ends with a message. No CI job sets `E2E_RUN_KNOWN_FAILURES`. |
| 5 | `TestExperimentAdoptsAnalysisRun` depends on the run outlasting the pod's start | The run now sleeps five minutes. |
| 6 | The scale-down deadline was accepted anywhere in (30 s, 60 s] | The bound is 50 s. The comment no longer says the ReplicaSet "keeps running for" the delay; the test checks it once. |
| 7 | Instance ID with `E2E_INSTANCE_ID=""` | `TestExperimentAnalysisRun` asserts the label when the Experiment has one and its absence when it has none. In `TestExperimentClusterAnalysisTemplate` the comparison still says nothing without an instance ID. |
| 8 | State read after the controller may have moved on | The read of `availableAt` in `TestExperimentAnalysisRun` is gone; `TestExperimentTemplateNeverAvailable` is where that is checked. Its last read of the AnalysisRuns is unchanged. |
| 9 | Cleanup | The sweep at the start of a run takes the finalizers off the Experiments of leftover namespaces, terminating ones included, and deletes the ClusterAnalysisTemplates that tests applied. `ReleaseExperimentOnCleanup` leaves the Experiment alone with `E2E_DEBUG=true`. |
| 10 | Comments that say more than the code | The unit test asserts the arguments of the run. `TestExperimentAnalysisTemplateMissing` asserts for each of its Experiments whether it got to be available. |
| 11 | `TestExperimentReplicaSetMissingFromCache` waits for a refused creation | Unchanged. It is the one sign there is that the controller reconciled without the ReplicaSet in its cache. |
| 12 | Services sorted with the controller's own function | `TestExperimentServices` sorts them by their annotation itself. |
| 13 | `waitForControllerQuiet` returns at once when nothing was written yet | Unchanged; the callers make sure something was written. |
| 14 | A template not yet in the cache when the Experiment is first reconciled | Unchanged in the tests. Whether an Experiment should end in Error for it is a question about the product. |

### C. Questionable behaviour

Not changed. C1 and the note under the list are in
`fix-plans/experiment-analysis-status-stale.md`, C3 in
`fix-plans/experiment-scale-down-not-retried-after-error.md`, C7 and C8 in
`fix-plans/experiment-replicaset-name-collision-loop.md`. The others are
listed for the maintainers to decide.

One more was found on a cluster after the review: a running analysis whose
phase the Experiment's status does not show (the second half of
`fix-plans/experiment-analysis-status-stale.md`).
