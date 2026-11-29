<!--
This review was written by a separate agent that had the code, the old tests
(the baseline commit), the new tests and the files they come with, and not
the author's reasoning. It is committed as it was written. The paths under
"scratchpad" in it are the review's own working files, which are not in the
repository. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added. The review is of the tree at
`dce45286`; several things it describes are no longer so.
-->

# Phase 4 review: the test migration of `analysis/` — behaviour

Independent review. Nothing in the repository was edited or committed.

## 0. What was reviewed and how

- Baseline `b8d4cc3e`. The review started at `dce45286`. While it ran, three more commits
  arrived (`3973bf9d` ledger rows and six fix plans, `e0932f88` twenty seeded-bug patches,
  `16dacc8f` `coverage-gap-after.txt`); HEAD is `16dacc8f` now. `git diff --name-only
  dce45286..16dacc8f` touches nothing under `analysis/`, `test/fixtures/`, `test/e2e/*.go`,
  `utils/`, `metricproviders/`, `controller/` (observed), so what is said about code holds
  for both. The seeded-bug patches were not reviewed.
- Run: `go test ./analysis/ -count=1` (passes, 70 tests, at HEAD and at the baseline);
  coverage of the 66 tests and of all 70 at both commits, with and without
  `-coverpkg=github.com/argoproj/argo-rollouts/...`; `go vet -tags e2e ./test/e2e/` and
  `go test -tags e2e -c` (both build); `bodydiff` (50 identical, 20 accepted);
  `ledger-check` (passes).
- Mutants. Each is one small change to production code, applied with `go test -overlay`
  (no file of the repository is changed), at HEAD and, where it applies, the same change
  at the baseline. IDs M1…M12 and S1…S6 are listed in section 8.
- Simulation of the 19 cluster tests. There is no cluster, so none of the 19 was run.
  Instead a test file added by overlay to package `analysis` builds the manifests with the
  helper functions of `test/e2e/analysis_controller_test.go` (copied by a tool; the calls
  that put a test's manifests together were copied by hand, and a second tool confirmed
  that every string literal of the test bodies that goes into a manifest occurs verbatim
  in the copy, except the name `over-later`, whose manifest is that of `over`), checks
  each AnalysisRun against the CRD schema (`manifests/crds/analysis-run-crd.yaml`,
  kube-openapi validator) and against the Go types with unknown fields refused, and drives
  the real `syncHandler` (NewController on fake clientsets, real provider factory, real
  HTTP to an `httptest` server, real requeue delays). It is called "the simulation" below.
  It is not a cluster: no API server, no kubectl, no event sink, no Job controller (Job
  results are set by hand), no informer lag, no parallel load.
- Marking: **(observed)** = I ran it; **(read)** = from the code; **(inferred)** = a
  conclusion that was not run.

Two numbers in the brief do not match the tree (observed, by parsing the test files):

- 44 tests construct the fixture of `analysis/fixture_test.go`, not 66. 22 tests construct
  no fixture at all (pure functions), 4 construct `fakeClientsetFixture`.
- 50 test bodies are unchanged, not 46: 28 of them call `f.newController`, 22 use no fixture.
  (20 changed = 16 on the new fixture + the 4 whose constructor was renamed.)

## 1. Summary

| Part | Tests | Verdicts |
|---|---|---|
| 1. Changed bodies | 20 | weaker 8 · different 3 · equivalent 9 · stronger 0. Reasons in `body-exceptions.yaml`: 3 have a wrong or overstated part, 17 are accurate as far as they go (7 of those do not mention what the test no longer runs). |
| 2. Unchanged bodies | 50 | 22 use no fixture: unaffected. 28 use the new fixture: equivalent in what they assert; none vacuous, none changed in what it exercises. Two incidental checks of the old fixture are gone for all of them (M10, M12). `analysis/analysis.go`: no statement executed before and not after. |
| 3. Replacements and drops | 4 | not covered 1 (TestNoReconcileForNotFoundAnalysisRun) · partial 1 (TestNoReconcileForAnalysisRunWithDeletionTimestamp) · stronger 1, on a cluster only (TestFailedToCreateProviderError) · equivalent 1, on a cluster with the in-process controller only (TestRun). Ledger reasons: 1 wrong (TestRun), 1 overstated (not-found). |
| 4. Cluster tests | 19 | 13 enabled: all expectations agree with the controller code in the simulation; 3 have a named flake path, 2 contain assertions that cannot fail, 2 can pass without the controller having done the thing. 6 known failures: all 6 fail today for the stated reason in the simulation; 4 would pass after any reasonable fix, 2 only after one particular fix. |

Coverage of package `analysis` (observed): all 70 tests 87.7 % at the baseline, 87.5 % at
HEAD. The 66 alone: 78.7 % at the baseline, 76.5 % at HEAD. When the four fake-clientset
tests go, as the ledger proposes, `go test ./analysis/` is at 76.5 %.

## 2. Part 1 — the 20 changed bodies

Line numbers are HEAD unless marked "base".

| # | Test | Old body asserted through the fake clientset | New body asserts instead | Verdict | Reason in body-exceptions.yaml | Evidence |
|---|---|---|---|---|---|---|
| 1 | TestSecretContentReferenceSuccess (`analysis_test.go:1470`) | Secret created in the fake kube clientset (base `:1486`); the reconcile read it with `CoreV1().Secrets(ns).Get(name)` (base `analysis.go:307`); run ends Successful | `f.addSecret` (`:1483`); the read is answered by the fixture's own closure (`fixture_test.go:101-106`); same assertion | weaker | Accurate. Does not say that the production read (`controller.go:138`) is no longer run by the test. | M2 (namespace and name swapped in the read): killed by this test at the baseline, survives all 70 at HEAD (observed) |
| 2 | TestSecretContentReferenceProviderError (`:1519`) | As 1; and the log buffer it scans for the secret value (`:1583`) received everything the event recorder logged (`utils/record/record.go:229-263`) | `f.addSecret`; the recorder is `noEvents` (`fixture_test.go:92,115-125`), so event messages never reach the buffer | weaker, in two ways | Accurate for the body ("became f.addSecret"). Silent on the fixture's effect on the log this test reads. | M2 as above. M9 (an event carries the unredacted measurement message): killed by this test at the baseline, survives all 70 at HEAD (observed) |
| 3 | TestSecretContentReferenceAndMultipleArgResolutionSuccess (`:1588`) | As 1 | As 1 | weaker | Accurate, same omission | M2 |
| 4 | TestKeyNotInSecret (`:1671`) | Secret without the key in the fake clientset (base `:1684`); `resolveArgs` error text | `f.addSecret`; same error text | weaker | Accurate, same omission | M2: killed at the baseline, not at HEAD |
| 5 | TestSecretResolution (`:1703`) | As 4, with the key; resolved value and redaction list | Same | weaker | Accurate, same omission | M2 |
| 6 | TestResolveArgsUsesSharedSecretNamespaceWhenEnabled (`:2593`) | Secret created in the shared namespace, `require.NoError` on the create (base `:2630`) | `f.addSecret(sharedNamespace, …)` | weaker | Accurate, same omission | M2. M2'' (shared namespace ignored at the call site) is killed before and after |
| 7 | TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled (`:2648`) | As 6, unlabelled | Same | weaker | Accurate, same omission | M2 |
| 8 | TestResolveArgsDefaultsEmptyModeToLabelFilter (`:2698`) | Controller built by `NewController` with mode `""`; `c.sharedSecretMode == LabelFilter` (base `controller.go:98-107`) and the refusal of an unlabelled Secret | The fixture calls `normalizeSharedSecretMode` itself (`fixture_test.go:95`); `NewController` is not involved. The comment at `:2714` still says "NewController should normalize it" | weaker | **Wrong:** "The mode still goes through the normalisation that NewController applies". It goes through the same function, not through NewController; the test cannot fail when NewController stops normalising. | M1 (`sharedSecretMode := cfg.SharedSecretMode` in NewController): killed by this test at the baseline, survives all 70 at HEAD (observed). No cluster test passes an empty mode (`controller/options.go:149`, `test/fixtures/controller.go:131-135`; the author's `coverage-gap-after.txt` lists `controller.go:108-110` as executed by no cluster profile) |
| 9 | TestExceededTtlChecked (`:2197`) | Action 0 on the argoproj clientset is a delete of `default/expired-run…` (base `:2236-2237`), and there is exactly one action (base `:2239`) | `f.deleted == ["default/expired-run…"]` (`:2234`) | different | **Partly wrong:** "A call other than a deletion would have been a second action then; now it dereferences a clientset that is nil and fails the test." See finding 8. | Lost: M3c (delete with namespace and name swapped in the real call) killed by this test at the baseline, survives at HEAD; M3b likewise. Gained: M6 (stray Job delete through the kube clientset) survives at the baseline, panics at HEAD. Changed: at the baseline every deletion in this test was answered NotFound by the fake tracker, the run was never added to it (observed); now every deletion succeeds. Neither version asserts on that. |
| 10 | TestTtlNotGCInProgressAnalysisRun (`:2347`) | No action on the argoproj clientset (base `:2394`) | `f.deleted` empty (`:2388`) | equivalent | **Overstated:** "any other call would dereference nil". True for calls through the two clientset fields only. | M4 (stray status patch in the reconcile) killed before and after; M5 (stray `getSecret`) survives before and after |
| 11 | TestReconcileAnalysisRunOnRunNotFound (`:2434`) | Reactor answers NotFound; exactly one action, verb `delete`, resource `analysisruns` (base `:2472-2474`); the name is not looked at | `f.deleteErr`; `f.deleted == [ns/name]` (`:2463`) | different | Accurate | Stronger on the name: M7 (wrong name deleted) not killed by this test at the baseline, killed at HEAD. Weaker on the call: M3 (the deletion deletes an Experiment) killed by this test at the baseline, survives at HEAD |
| 12 | TestReconcileAnalysisRunOnOtherRunErrors (`:2466`) | As 11 with "some error" (base `:2508-2510`) | `:2494` | different | Accurate | As 11 |
| 13 | TestMaybeGarbageCollectAnalysisRunNoGCIfNotCompleted (`:2497`) | `assert.Empty(f.client.Fake.Actions())` (base `:2531`) | `assert.Empty(f.deleted)` (`:2515`) | equivalent | Accurate | `maybeGarbageCollectAnalysisRun` (`analysis.go:850-861`) makes no other call (read) |
| 14 | TestMaybeGarbageCollectAnalysisRunNoGCIfNoTTLStrategy (`:2518`) | Same (base `:2552`) | `:2536` | equivalent | Accurate | Same |
| 15 | TestMaybeGarbageCollectAnalysisRunNoGCIfWithDeletionTimestamp (`:2539`) | Same (base `:2580`) | `:2564` | equivalent | Accurate | M8 (deletion timestamp not checked) killed by this test before and after |
| 16 | TestMaybeGarbageCollectAnalysisRunNoGCIfNoCompletedAt (`:2567`) | Same (base `:2606`) | `:2590` | equivalent | Accurate | Same as 13 |
| 17 | TestNoReconcileForNotFoundAnalysisRun (`controller_test.go:325`) | Unchanged | Only the constructor's name | equivalent | Accurate | Diff of `controller_test.go` is renames only (read); S3 killed by it |
| 18 | TestNoReconcileForAnalysisRunWithDeletionTimestamp (`:338`) | Unchanged | Same | equivalent | Accurate | S1, S2, S4 killed by it |
| 19 | TestFailedToCreateProviderError (`:357`) | Unchanged | Same | equivalent | Accurate | S5 killed by it |
| 20 | TestRun (`:395`) | Unchanged | Same | equivalent | Accurate | S6 makes it time out |

"Weaker" for rows 1-8 means one thing, the same for all: the call the controller makes in
production is not run by the test any more. The decision around the call is still
asserted: M2' (arguments swapped at the call site, `analysis.go:306`) is killed at HEAD by
the same 8 tests that killed M2 at the baseline. On a cluster, `TestAnalysisRunSecretArguments`
and `TestAnalysisRunTTL` go through the real calls (inferred: they would fail under M2 and
M3). Rows 2 and 8 lose something that no cluster test gives back.

## 3. Part 2 — the 50 unchanged bodies

### What the old fixture gave a test, and what became of it

| Old fixture | New fixture | Did a test of this group assert on it |
|---|---|---|
| `record.NewFakeEventRecorder()`: records reasons, logs every event through the shared logger, looks up notifications | `noEvents`: drops everything, `K8sRecorder()` is nil (`fixture_test.go:115-125`) | No test read the recorded events, before or after (read: no use of `Events()` in the baseline tests). Three tests read the log; they are among the 20 changed (Part 1, row 2). |
| `enqueueAnalysis`/`enqueueAnalysisAfter` counted per key and added to a real work queue | no-ops (`fixture_test.go:96-97`) | No test read `enqueuedObjects`, before or after (read). M11 (no requeue asked for at all) survives before and after (observed). |
| Fake clientsets with object tracker, informers, listers, metrics server | none | Only through Secrets and deletions, which are the 16 changed bodies. |
| Time frozen at `f.now` | same (`fixture_test.go:59-66`) | TestCompletedTimeFilled; unchanged. |
| `NewController` | bare struct | Only TestResolveArgsDefaultsEmptyModeToLabelFilter (Part 1, row 8). |

Two checks the old fixture made without any test asking for them are gone (observed):

- M10, the requeue is asked for with a nil object: at the baseline the first reconcile test
  panics (the old `enqueueAnalysis` computed the key). At HEAD only
  TestFailedToCreateProviderError notices; the 66 alone pass.
- M12, the completion event is recorded about a nil object: panic at the baseline,
  passes at HEAD.

### Coverage, the 66 tests, baseline against HEAD (observed)

- `analysis/analysis.go`: the same 27 blocks are not executed before and after. **No
  statement of analysis.go is executed before and not after.**
- Executed before, and the counterpart is not executed after:
  - the read of the Secret, base `analysis/analysis.go:307`; its counterpart is the body
    of the closure at HEAD `analysis/controller.go:138`. Not executed by any of the 70.
  - the deletion of the run, base `analysis/analysis.go:857`; counterpart HEAD
    `analysis/controller.go:141`. Not executed by any of the 70.
  - `NewController`, base `analysis/controller.go:98-166` (13 statements, including the
    empty-mode branch at base `:102-104`); at HEAD `analysis/controller.go:119-186` is
    executed only by the four fake-clientset tests.
- Outside the package (`-coverpkg`): `utils/record/record.go` 74 statements before, 1
  after (`Eventf`, `defaultEventf` `:229-263`, notification lookup `:265-275`, `:394-416`);
  `utils/log/log.go` 27 before, 7 after (`WithObject`, `KindNamespaceName`);
  `controller/metrics` 33 before, 0 after.
- Not executed before or after by the 66: `analysis.go:126-133` (a failed argument
  resolution ends the run), `:311` (a Secret read that fails other than NotFound),
  `:379-388` and `:423-426` (provider cannot be built).

### One row per test

"Probe" is what the test's path sends to the recorder and to the requeue at HEAD,
counted by a fixture that prints instead of dropping (observed). None of it is asserted,
before or after.

| Test | Calls | Probe at HEAD | Depended on the old fixture for | Verdict |
|---|---|---|---|---|
| TestGenerateMetricTasksInterval | `generateMetricTasks` | – | nothing: no fixture before or after | unaffected |
| TestGenerateMetricTasksFailing | same | – | nothing | unaffected |
| TestGenerateMetricTasksNoIntervalOrCount | same | – | nothing | unaffected |
| TestGenerateMetricTasksIncomplete | same | – | nothing | unaffected |
| TestGenerateMetricTasksHonorInitialDelay | same | – | nothing | unaffected |
| TestGenerateMetricTasksHonorResumeAt | same | – | nothing | unaffected |
| TestGenerateMetricTasksError | same | – | nothing | unaffected |
| TestAssessMetricStatusNoMeasurements | `assessMetricStatus` | – | nothing | unaffected |
| TestAssessMetricStatusInFlightMeasurement | same | – | nothing | unaffected |
| TestAssessMetricStatusFailureLimit | same | – | nothing | unaffected |
| TestAssessMetricStatusConsecutiveSuccessLimit | same | – | nothing | unaffected |
| TestAssessMetricStatusFailureLimitAndConsecutiveSuccessLimit | same | – | nothing | unaffected |
| TestAssessMetricStatusInconclusiveLimit | same | – | nothing | unaffected |
| TestAssessMetricStatusConsecutiveErrors | same | – | nothing | unaffected |
| TestAssessMetricStatusCountReached | same | – | nothing | unaffected |
| TestAssessMetricFailureInconclusiveOrError | `assessMetricFailureInconclusiveOrError` | – | nothing | unaffected |
| TestCalculateNextReconcileTimeInterval | `calculateNextReconcileTime` | – | nothing | unaffected |
| TestCalculateNextReconcileTimeInitialDelay | same | – | nothing | unaffected |
| TestCalculateNextReconcileTimeNoInterval | same | – | nothing | unaffected |
| TestCalculateNextReconcileEarliestMetric | same | – | nothing | unaffected |
| TestCalculateNextReconcileHonorResumeAt | same | – | nothing | unaffected |
| TestCalculateNextReconcileUponError | same | – | nothing | unaffected |
| TestAssessRunStatus | `c.assessRunStatus` | no event | a Controller value | equivalent |
| TestAssessRunStatusUpdateResult | same | event MetricFailed | a Controller value; the event went to the fake recorder, now nowhere | equivalent |
| TestAssessRunStatusErrorMessageAnalysisPhaseFail | same | no event | a Controller value | equivalent |
| TestAssessRunStatusErrorMessageAnalysisPhaseFailInDryRunMode | same | no event | same | equivalent |
| TestAssessRunStatusErrorMessageFromProvider | same | no event | same | equivalent |
| TestAssessRunStatusErrorMessageFromProviderInDryRunMode | same | no event | same | equivalent |
| TestAssessRunStatusMultipleFailures | same | no event | same | equivalent |
| TestAssessRunStatusMultipleFailuresInDryRunMode | same | no event | same | equivalent |
| TestReconcileAnalysisRunInitial | `c.reconcileAnalysisRun`, mock provider | MetricSuccessful ×2, AnalysisRunSuccessful ×2; requeue 1m | mock provider (kept); events and requeue unasserted | equivalent |
| TestReconcileAnalysisRunInvalid | same | AnalysisRunError | same | equivalent |
| TestReconcileAnalysisRunTerminateSiblingAfterFail | same | MetricInconclusive ×3, AnalysisRunFailed, AnalysisRunInconclusive, AnalysisRunError | same | equivalent |
| TestReconcileAnalysisRunResumeInProgress | same | MetricSuccessful, AnalysisRunSuccessful | same | equivalent |
| TestRunMeasurementsResetConsecutiveErrorCounter | same | MetricError, AnalysisRunError | same. (Unrelated to the migration: only the Error case runs, the loop over the other phases is commented out at `:1220-1221`, so the test does not show a reset.) | equivalent |
| TestResolveMetricArgsUnableToSubstitute | same | AnalysisRunError ×3 | same | equivalent |
| TestGetMetadataIsCalled | same | MetricSuccessful, AnalysisRunSuccessful | same | equivalent |
| TestAssessRunStatusWithOnlyDryRunMetrics | same | AnalysisRunSuccessful | same | equivalent |
| TestAssessRunStatusWithMixedMetrics | same | MetricInconclusive, AnalysisRunInconclusive | same | equivalent |
| TestAssessRunStatusWorstMessageInReconcileAnalysisRun | same | AnalysisRunFailed | same | equivalent |
| TestAssessRunStatusWorstMessageInReconcileAnalysisRunInDryRunMode | same | AnalysisRunSuccessful | same | equivalent |
| TestTerminateAnalysisRun | same | AnalysisRunSuccessful; requeue 20s | same | equivalent |
| TestTerminateAnalysisRunInDryRunMode | same | AnalysisRunSuccessful; requeue 20s | same | equivalent |
| TestInvalidDryRunConfigThrowsError | same | AnalysisRunError | same | equivalent |
| TestInvalidMeasurementsRetentionConfigThrowsError | same | AnalysisRunError | same | equivalent |
| TestCompletedTimeFilled | same | AnalysisRunSuccessful | the frozen clock `f.now` (`:2431`), kept | equivalent |
| TestTrimMeasurementHistory | `c.garbageCollectMeasurements` | – | mock provider | equivalent |
| TestGarbageCollectArgResolution | same, own `newProvider` | – | same | equivalent |
| TestSecretNotFound | `c.resolveArgs` | one Secret read | the NotFound came from the fake clientset's tracker; it now comes from the fixture's closure (`fixture_test.go:105`). The assertion is on the controller's wording of it, which can still fail. | equivalent |
| TestResolveArgsRejectsSharedSecretWhenNamespaceUnset | same | no read | nothing | equivalent |

## 4. Part 3 — the two replacements and the two drops

| Old test (`analysis/controller_test.go`) | Behaviour it asserts, in plain words | Where it is asserted now, or what is lost | Verdict | Ledger text |
|---|---|---|---|---|
| TestNoReconcileForNotFoundAnalysisRun (`:325`) — drop | A sync for a key whose run does not exist ends without an error and makes no write to the argoproj API | Nowhere. The lines (`controller.go:216-219`) run on a cluster whenever a run is deleted (inferred), and nothing looks at the outcome. S3 (return the NotFound error instead of nil) is killed by this test and by nothing else (observed for the unit tests, read for the cluster tests). A panic there would be caught: the e2e harness fails on a recovered panic (`test/fixtures/env.go:176-186`, `test/fixtures/controller.go:244-246`). | not covered | Mostly accurate. "There is nothing to see of that from outside" is overstated: the worker logs `syncHandler error` and increments the reconcile-error counter, then forgets a NotFound (`utils/controller/controller.go:185-194`). It is not a retry loop, which is why no cluster object shows it. |
| TestRun (`:395`) — drop | `Controller.Run` returns once its queue is shut down and its context is cancelled | `InProcessController.Stop` waits for the manager and fails the run when it does not stop within a minute (`test/fixtures/controller.go:223-233`, `test/e2e/main_test.go:55-61`); the manager waits for the analysis workers (`controller/controller.go:694-701`). Only with the controller inside the test binary; not with `E2E_CONTROLLER=external`. | equivalent, on a cluster with the in-process controller | **Wrong:** "It asserts nothing". S6 (`Run` never returns) makes the test fail by timeout (observed: `panic: test timed out`, `TestRun`). |
| TestNoReconcileForAnalysisRunWithDeletionTimestamp (`:338`) → TestAnalysisRunMarkedForDeletion | For a run marked for deletion the sync returns no error and writes nothing, where a reconcile would have written (the run has no metrics and would go to Error) | `test/e2e/analysis_controller_test.go:573-579` (measurements stop), `:581` (phase still Running), `:582-584` (no write during 3 s, starting at least 5 s after the mark), `:585` (no request) | partial | The note is accurate about what the scenario does. It does not say what is not carried over: S2 (the sync returns an error for such a run; 13 sync errors in 8 s in the emulation) and S4 (one status write at the mark, phase kept) are killed by the old test and pass the steps of the new one (observed in the simulation with a worker loop; the baseline for "no write" is read at `:580`, after the 5 s of quiet). S1 (mark ignored) fails the new steps by timeout (observed). |
| TestFailedToCreateProviderError (`:357`) → TestAnalysisRunProviderCannotBeBuilt | When no provider can be made for a metric, the sync returns no error and patches the run once with a measurement in Error whose message is the constructor's error | `:366-387` for two real constructors (phase `:382`, message `:383`, plus the metric, the run, its summary and message), `:389-397` with the default error limit, `:401-405` events | stronger, on a cluster only | Accurate. Not said: this is a decision of the reconcile that needs no clientset, and it loses its only unit test. `analysis.go:379-388` and `:423-426` are executed by this test alone among the 70 (observed); S5 (the constructor's text dropped) and M10 survive the 66. |

After the four are gone, `go test ./analysis/` executes none of `sync.go`, `syncHandler`,
`Run`, `NewController`, nor `analysis.go:379-388, 423-426` (observed, from the profile of
the 66).

## 5. Part 4 — the 19 cluster tests

Not run. Column (d) is from the simulation and from reading; (b) is inferred unless it
says otherwise. Lines are `test/e2e/analysis_controller_test.go`.

All manifests the 19 tests build parse, pass the CRD schema and decode into the Go types
without unknown fields (observed). No mistake was found in the YAML that `analysisRun`,
`webMetric`, `jobMetric`, `secretArgument`, `secretManifest` and `completedStatus` build,
nor in the `strings.Replace` that adds the finalizer (`:557-560`).

### The 13 that are enabled

| Test | (a) Can the assertions fail | (b) Timing | (c) Cleanup | (d) Against the code | Verdict |
|---|---|---|---|---|---|
| TestAnalysisRunMeasures (`:202`) | Yes, all of them | `:224-234` need every measurement to be taken once. The requeue for the next one (`analysis.go:154-162`) fires one interval (1 s) after a measurement. If the informer has not delivered the controller's own status write by then, the sync works on the old run, measures again and overwrites the last measurement. Observed in the simulation with a lister held back: 3 requests, 2 measurements recorded, the "fail" gone. A refused status patch does the same (`:676-678` says so). | namespace only | agrees | sound; flake path named |
| TestAnalysisRunErrorMeasurementIsRetried (`:247`) | Yes | `:255-264` hold for the 10 s between the error and the retry (requeue observed: 9.99 s). Wide margin. | namespace only | agrees | sound |
| TestAnalysisRunRefused (`:280`) | Yes. `:341` says nothing about the two cases whose metric does not point at the server (`:288-296`); `:339` covers them. | none | a Secret in `argo-rollouts`, removed at the end (`test/fixtures/analysisrun.go:186-197`) and by the sweep (`env.go:325-329`) | agrees, all seven messages | sound |
| TestAnalysisRunProviderCannotBeBuilt (`:349`) | Yes | `:392-397` hold until the fifth consecutive error, about 40 s after the run is created. Wide margin. | namespace only | agrees ("unclosed action", "missing mandatory parameter in metric for OAuth2 setup", events MetricError and AnalysisRunError) | sound |
| TestAnalysisRunFailedMetricEndsTheOther (`:412`) | Yes | (1) The Job provider sets `ResumeAt` to now when it creates the Job (`metricproviders/job/job.go:200`), so the next sync resumes at once and reads the Job from the informer (`job.go:211-213`). If the Job has not reached that informer yet, the measurement becomes Error and a second Job follows 10 s later; `:434` and `:438` then fail. Interleaving: create Job → patch status → run informer delivers → sync → Job informer has not delivered. (2) A pod in ErrImagePull makes the measurement Inconclusive (`job.go:274-278`); CI pulls `alpine:3.8` beforehand (`.github/workflows/testing.yaml`). | Jobs and pods go with the namespace; the pod of `sleep 600` takes its grace period | agrees (Job result set by hand) | sound; two environment-dependent paths |
| TestAnalysisRunTerminatedBeforeFirstMeasurement (`:452`) | Yes | none | namespace only | agrees | sound |
| TestAnalysisRunTTL (`:478`) | Yes | `:505-513`: "when that one is gone, the controller has been through what came before it" assumes one worker; there are 30 (`controller/controller.go:79`). This can only make `:514-516` less strict, not flaky; each kept run was also reconciled when it was created. | namespace only | agrees, all seven runs | sound |
| TestAnalysisRunTTLDeleteError (`:523`) | `:534` and `:544` yes. `:536-539` hardly: while the fault is in place the controller cannot delete the run, so "the run is still there" is the fault's doing, not the controller's. | none | namespace only | agrees. A refused deletion is not retried and the sync returns no error (observed). | sound; `:536-539` say little |
| TestAnalysisRunMarkedForDeletion (`:551`) | S1 fails it. S2 and S4 do not (Part 3). | `:573-579` and `:582-585` also pass for a controller that still measures but is stalled for more than 8 s. Not a flake. | Finalizer removed by `ReleaseAnalysisRunOnCleanup` (`analysisrun.go:88-104`) and by the sweep (`env.go:302-305`). The release is registered after `New`, so it runs before the failure dump (`env.go:112-113`): when the test fails after `:565`, the run is already gone from what is printed. | agrees | sound; partial as a replacement |
| TestAnalysisRunSecretArguments (`:592`) | Yes | none | Secret in `argo-rollouts`, as above | agrees | sound |
| TestAnalysisRunSecretNotInMessages (`:623`) | Yes | needs port 1 on 127.0.0.1 to refuse; loopback is never proxied | namespace only | agrees. Events and the controller log are not looked at. | sound |
| TestAnalysisRunCompletedIsLeftAlone (`:648`) | `:667-669` cannot tell "the reconcile wrote nothing" from "no reconcile happened within 5 s" | **`:657-662` and `:667`.** The count of writes is taken after 3 s without a write. Events are writes in the namespace, sent by one goroutine through the kube client's rate limiter (`utils/record/record.go:94-96`); the fixture's own constant for this is 5 s (`test/fixtures/then.go:559-564`). Interleaving: status patch → 3 s pass while the event sink is behind → `written` taken → the two events arrive → `:667` fails with "the controller made 2 writes". Also `waitForControllerQuiet` returns at once when no write is recorded yet (`common.go:858`). | namespace only | agrees (no write, no requeue, one request) | sound when quiet; flake path named |
| TestAnalysisRunStatusWriteError (`:679`) | `:690-695` yes. `:696` cannot fail once `:695` has passed. | none | namespace only | agrees (two requests for one recorded measurement, one sync error) | sound; one empty assertion |

### The 6 marked KnownFailure

"Fails today" is from the simulation. The committed plans cite fork workflow run
46207858620 for the same result on a cluster; I did not open that run. The statuses the
plans quote are the ones the simulation produced.

| Test | Fails today, for the stated reason | After a fix | Other |
|---|---|---|---|
| TestAnalysisRunRefusedExpires (`:705`) | Yes. The refused run has phase and message and no `completedAt`; `:716` fails (observed). | **One particular fix.** Passes when refused runs get `completedAt` (observed with that change). With the plan's option B alone, counting from the creation time, the run is deleted and the test still fails at `:716` (observed). | `:713` waits with `GetAnalysisRunByName`, which fails the test when the run is gone. Once this fix and the one below are both in, the run deletes itself two to three seconds after it is created; a first poll later than that fails. `:714` guards the next read, not this one. |
| TestAnalysisRunDeletedWhenTTLPasses (`:732`) | Yes. After completion the reconcile asks for no requeue and the run stays; one more sync after the time is up deletes it (observed). | Any fix that deletes within `E2E_WAIT_TIMEOUT` of the time passing (observed with a requeue for the time left). | The reason string "nothing brings the controller back" is inexact: the informers' resync, 15 minutes by default, does (`analysis/controller.go:174-176`, `controller/controller.go:64`); the plan says so. Run in a long process with `E2E_RUN_KNOWN_FAILURES=true`, the test passes whenever a resync falls into its wait (inferred). |
| TestAnalysisRunSecretReadErrorIsRetried (`:746`) | Yes. Run in Error, "Unable to resolve metric arguments: …", no request (observed; `analysis.go:306-312`, `:126-133`). | Either fix of the plan that retries (A or B). Not checked by running. | – |
| TestAnalysisRunSecretNotInMetricMetadata (`:769`) | Yes. `metadata.ResolvedPrometheusQuery` is `up{token="TOPSECRET-q4Hn6"}` (observed; `metricproviders/prometheus/prometheus.go:55-61`). | Any fix that keeps the value out of the status. | – |
| TestAnalysisRunDryRunWildcard (`:798`) | Yes. "dryRun[0]: Rule didn't match any metric name(s)" (observed; `utils/analysis/helpers.go:135`). With `.*` in place of `*` every other expectation of the test holds today (observed). | **One particular fix:** `*` has to be made to work. If the decision is the plan's option B (the name is a regular expression, fix the API comment), the test has to go. | The reason names `measurementRetention` too; the test does not cover it. |
| TestAnalysisRunConsecutiveSuccessLimitNotReached (`:821`) | Yes. Phase Failed, summary `{count 1, successful 1}`, no message; `:839` and `:840` fail (observed). | Any fix that counts the metric as failed and gives the run a message. | Interval 1 s: same stale-cache path as TestAnalysisRunMeasures. |

## 6. Findings, most serious first

1. **TestResolveArgsDefaultsEmptyModeToLabelFilter no longer tests NewController; its
   recorded reason is wrong.** (weaker, wrong reason) The fail-closed default of the
   shared-secret mode can be removed from `NewController` (`analysis/controller.go:120`)
   and every test passes (M1); at the baseline this test failed. Nothing on a cluster
   passes an empty mode. *Change:* build the controller of this test with
   `NewController` (the fake-clientset fixture does), or add a test of `NewController`
   that asserts `c.sharedSecretMode` for `""` and for an unknown value
   (`controller.go:111-114` is executed by no test, before or after). Correct the entry
   in `body-exceptions.yaml`.

2. **The check that Secret values stay out of the log no longer sees events.** (weaker)
   `TestSecretContentReferenceProviderError` scans the log for the value. With the old
   recorder every event message was logged there; with `noEvents` none is. M9 puts the
   unredacted measurement message into an event: caught at the baseline, by nothing now.
   The real recorder writes that message to the cluster as an Event and to the
   controller log (`utils/record/record.go:94-96, 258-262`), and no cluster test reads
   either (`TestAnalysisRunSecretNotInMessages` reads the status). *Change:* give the
   fixture a recorder that keeps reason and message and logs them as the real one does,
   and let this test scan them; on a cluster, assert that the events of the run in
   `TestAnalysisRunSecretNotInMessages` do not contain the value.

3. **The provider-cannot-be-built branch loses its only unit test.** (not covered at
   unit level) `analysis.go:379-388, 423-426` run only in `TestFailedToCreateProviderError`,
   which the ledger replaces by a cluster test. The assertion is on the result of a
   reconcile with a failing `newProvider`; it needs no clientset. S5 survives the 66.
   *Change:* keep a unit test on the new fixture (`c.newProvider` returns an error; assert
   phase and message of the measurement in the run that `reconcileAnalysisRun` returns),
   and name it in the ledger row next to the scenario.

4. **TestAnalysisRunMarkedForDeletion replaces half of the old test.** (partial) A sync
   error for a run marked for deletion (S2) and a single write at the mark (S4) pass the
   new steps. *Change:* keep a unit test of the sync handler for this case. It needs a
   lister on an indexer and no clientset: with nil clientsets any write panics, and the
   returned error can be asserted. Or say in the ledger note what is not carried over.

5. **"A sync for a missing run is not an error" is asserted nowhere after the drop.**
   (not covered) S3. *Change:* the same unit test as in 4 covers it (the not-found path
   returns before the metrics server is touched), or record the loss in the ledger and
   drop the phrase "There is nothing to see of that from outside": an error log line and
   the reconcile-error counter are.

6. **The two production API calls are run by no unit test.** (weaker, eight secret
   tests and three TTL tests) `analysis/controller.go:137-142`. M2, M2b, M3, M3b, M3c
   survive all 70 tests; at the baseline their counterparts were killed by 8 and by 3
   tests. Compensated on a cluster by `TestAnalysisRunSecretArguments`,
   `TestAnalysisRunRefused` and `TestAnalysisRunTTL` (inferred), not by
   `go test ./analysis/`. *Change:* one unit test that builds the controller with
   `NewController` on fake clientsets, calls `c.getSecret` and `c.deleteAnalysisRun`, and
   asserts verb, resource, namespace and name of the recorded action; or state in
   `body-exceptions.yaml` that these calls are covered on a cluster only.

7. **The ledger's reason for dropping TestRun is wrong.** (wrong reason) It does not
   "assert nothing": it fails when `Run` does not return (S6). The behaviour is covered
   by the stop of the in-process controller, and not at all with
   `E2E_CONTROLLER=external`. *Change:* the ledger text.

8. **"Any other call would dereference a nil clientset and fail the test" is true for
   two fields only.** (overstated reason; `body-exceptions.yaml` for TestExceededTtlChecked
   and TestTtlNotGCInProgressAnalysisRun, and the comment at `fixture_test.go:33-34`)
   - True for a call through `c.kubeclientset` or `c.argoProjClientset`: M4 and M6 end in
     a nil-pointer panic. The panic ends the test binary: under M6, 54 of the 70 tests
     ran, the other 16 were not run.
   - Not true for a call through the two function fields: a stray `c.getSecret` is
     answered by the fixture and nothing notices (M5). The old tests did not notice it
     either, so nothing was lost; the sentence claims more than the fixture does.
   - Not true for events and requeues: they are swallowed (M10, M11, M12).
   - The first half, "would have been a second action then", is wrong for a call on the
     kube clientset: the old tests looked at the argoproj clientset only (M6 survives at
     the baseline).
   *Change:* the wording; and, to make it true, let the fixture record every call to
   `getSecret` and let the TTL tests assert that there was none.

9. **TestAnalysisRunCompletedIsLeftAlone can fail on a late event.** (flaky)
   `test/e2e/analysis_controller_test.go:657-667`: 3 s of quiet, where the fixture's own
   settle time for events is 5 s, and `waitForControllerQuiet` treats "no write recorded
   yet" as quiet (`test/fixtures/common.go:858`). *Change:* wait for the two events of
   the run (`AnalysisRunEventReasons`, as `TestAnalysisRunMeasures` does at `:237-240`)
   before taking the count, or count only writes to `analysisruns`.

10. **Tests with `interval: 1s` and exact counts depend on the informer being less than
    one interval behind.** (flaky; `TestAnalysisRunMeasures:224-234`,
    `TestAnalysisRunConsecutiveSuccessLimitNotReached`) Shown in the simulation: a sync
    on a stale run measures again and overwrites the last recorded measurement. This is
    also a behaviour of the controller that none of the six plans covers. *Change:* a
    longer interval in these tests, or assert on the recorded status and on
    `server.Requests() >= 3`; consider a plan for the stale-cache case.

11. **TestAnalysisRunFailedMetricEndsTheOther depends on the Job informer being ahead of
    the first resume.** (flaky, inferred, low) `metricproviders/job/job.go:200, 211-213`.
    Existing e2e tests with Job metrics share it. *Change:* none in the test; accept
    `Error` followed by `Failed` for the failing metric, or note the dependency.

12. **Two known-failure tests prescribe the fix.** `TestAnalysisRunRefusedExpires`
    requires `completedAt` (`:716`) and fails under the plan's own option B;
    `TestAnalysisRunDryRunWildcard` requires `*` to work. *Change:* say so in the plans
    ("the test asserts option A"), and replace the wait at `:713` by one that accepts a
    run that is already gone.

13. **TestAnalysisRunDeletedWhenTTLPasses: the reason string is inexact and the test can
    pass by accident.** The resync brings every run back every 15 minutes. *Change:* the
    string ("…before the next resync of the informers"); nothing else while it is skipped.

14. **Assertions that cannot fail, or that pass without the controller having acted.**
    (vacuous) `TestAnalysisRunStatusWriteError:696`; `TestAnalysisRunTTLDeleteError:536-539`
    (the fault keeps the run, not the controller); `TestAnalysisRunCompletedIsLeftAlone:667-669`
    and `TestAnalysisRunMarkedForDeletion:573-585` pass when the controller is merely
    slow. *Change:* drop `:696` or assert `== 2` if that is the contract; for the "nothing
    happens" tests, first show that the reconcile ran (the controller's log line for the
    run is in the fixture's hook, `test/fixtures/controller.go:331-365`).

15. **Two ledger rows name a scenario that asserts something else.** (loose)
    `TestResolveMetricArgsUnableToSubstitute` → `TestAnalysisRunRefused`: the unit test
    is about a placeholder no argument supplies ("failed to resolve {{args.metric-name}}"),
    the scenario about an argument without a value (`:292-296`). `TestSecretContentReferenceProviderError`
    → `TestAnalysisRunSecretNotInMessages`: the unit test is about the log, the scenario
    about the status. Both unit tests stay, so nothing is lost; the header's "has that
    behaviour asserted on a cluster as well" does not hold for these two rows.
    *Change:* add the placeholder case to `TestAnalysisRunRefused`, or reword the rows.

16. **TestAnalysisRunMarkedForDeletion: the failure dump is printed after the finalizer
    is released.** (diagnostics) The run that the failure is about is gone from the dump.
    *Change:* print the run in the release function before patching, when the test failed.

17. **TestExceededTtlChecked exercises a different answer than before.** (different,
    minor) Before, each deletion was answered NotFound; now each succeeds. Both paths are
    covered by other tests. No change needed; the entry in `body-exceptions.yaml` could
    say it.

18. **Counts in the brief.** 44 tests use the new fixture, not 66; 50 bodies are
    unchanged, not 46. The header of `body-exceptions.yaml` ("50 bodies are unchanged")
    is right.

## 7. What I could not check, and why

- None of the 19 cluster tests was run: no cluster. Everything in Part 4 about what
  happens on a cluster is from reading and from the simulation, which has no API server,
  no kubectl, no event sink, no Job controller, no informer lag and no parallel load.
- The fork workflow runs the plans and commit messages cite (46207858620, 46209838493)
  were not opened. I did not verify that the six tests failed there or that the 13 passed.
- How often the flake paths in findings 9, 10 and 11 occur was not measured. They are
  mechanisms, each with the lines involved; three passing runs on a fork say little
  about them.
- Whether `TestAnalysisRunSecretArguments` and `TestAnalysisRunTTL` kill M2 and M3 on a
  cluster is inferred from their assertions.
- The post-fix behaviour of the six known-failure tests was run in the simulation for
  two of them (three fixes); for the other four it is from reading.
- `E2E_CONTROLLER=external` was looked at only where a test or the harness mentions it.
- `test/migration-reports/analysis/survey.md` was not reviewed. The 20 seeded-bug
  patches of `e0932f88` were not reviewed.

## 8. Evidence

### Mutants (all observed; `-overlay`, no file of the repository changed)

| ID | Change | Baseline | HEAD |
|---|---|---|---|
| M1 | `NewController` does not normalise the shared-secret mode | killed: TestResolveArgsDefaultsEmptyModeToLabelFilter | survives all 70 |
| M2 | The Secret read swaps namespace and name (base `analysis.go:307`, HEAD `controller.go:138`) | killed by the 8 tests of Part 1 rows 1-8 | survives all 70 |
| M2b | The read closure returns an empty Secret | – | survives all 70 |
| M2' | The same swap at the call site (`analysis.go:306`) | – | killed by the same 8 |
| M2'' | The shared namespace is ignored at the call site | killed by 3 | killed by the same 3 |
| M3 | The deletion deletes an Experiment of that name | killed: TestReconcileAnalysisRunOnRunNotFound, …OnOtherRunErrors | survives all 70 |
| M3b | No deletion is made | killed: TestExceededTtlChecked and the two above | (closure returns nil) survives all 70 |
| M3c | The deletion swaps namespace and name | killed: TestExceededTtlChecked | survives all 70 |
| M4 | A status patch from inside the reconcile | killed (unexpected action) | killed (nil-pointer panic) |
| M5 | A stray Secret read before the deletion | survives | survives |
| M6 | A stray Job deletion through the kube clientset | survives | killed (nil-pointer panic; 54 of 70 tests ran) |
| M7 | The wrong name is deleted (call site) | killed by TestExceededTtlChecked only | killed by it and by the two OnRun… tests |
| M8 | The deletion timestamp is not checked before the TTL deletion | killed: …NoGCIfWithDeletionTimestamp | same |
| M9 | An event carries the unredacted measurement message | killed: TestSecretContentReferenceProviderError | survives all 70 |
| M10 | The requeue is asked for with a nil object | killed (panic in the first reconcile test) | killed only by TestFailedToCreateProviderError; survives the 66 |
| M11 | No requeue is asked for | survives | survives |
| M12 | The completion event is about a nil object | killed (panic) | survives all 70 |
| S1 | `syncHandler` ignores the deletion mark | – | killed: TestNoReconcileForAnalysisRunWithDeletionTimestamp. Steps of TestAnalysisRunMarkedForDeletion in the simulation: fail (timeout) |
| S2 | `syncHandler` returns an error at the deletion mark | – | killed by the same unit test. Simulated steps: pass |
| S3 | `syncHandler` returns the NotFound error for a missing run | – | killed: TestNoReconcileForNotFoundAnalysisRun only |
| S4 | One status write at the deletion mark, phase kept | – | killed by the unit test of S1. Simulated steps: pass |
| S5 | The provider error's text is replaced | – | killed only by TestFailedToCreateProviderError; survives the 66 |
| S6 | `Run` never returns | – | TestRun fails by timeout |

### Simulation results (observed)

- The 13 enabled scenarios: every assertion of the e2e test body holds against the code.
- The 6 known failures: each fails at the assertion its reason names (table in section 5).
- With a fix: RefusedExpires passes with `completedAt` set, fails at `completedAt` with
  the TTL counted from creation; DeletedWhenTTLPasses passes with a requeue for the time
  left, and the TTL unit tests and scenarios still pass with it.
- A stale lister: 3 requests, measurements recorded `[Successful Successful]`, count 2.

### Where the review's files are

All under `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-work/`:
`mut/run.sh` and `mut/pertest.sh` (mutants), `sim/zz_review_sim_test.go` with
`sim/overlay.json` (simulation; run with
`go test ./analysis/ -overlay <overlay.json> -run 'TestZZSim_|TestZZKnown_' -v`),
`fix/*.json` (overlays with a candidate fix or a sync-handler mutant plus the
simulation), `probe/` (the fixture that prints events and requeues), `*.cov` and
`*.blocks` (coverage profiles and their blocks with source text), `classify/` and
`extract/` (the two small tools). The baseline checkout is the worktree
`/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-base`;
it is still registered (`git worktree remove` takes it away).

## Resolution

Added by the author of the tests, after the review. The review is of the tree
as it was before the changes listed here (`66a3f651` for the unit tests,
`0d4cb5bc` for the cluster tests and plans, `da0753d6` for the patches).

The main consequence is of findings 3, 4, 5 and 7 together. The plan under
review replaced two of the four tests that go through the sync handler by
tests on a cluster and dropped two. The review showed that this lost
assertions which need no clientset. So the four stay, with the bodies they
have upstream, on the fixture without clientsets: the status patch became a
function of the Controller like the Secret read and the deletion, and the
fixture looks a run up in its own list. No test of the package uses a fake
clientset, none is dropped, and 54 of the 70 bodies are identical to
upstream, where the review counted 50.

Ten of the review's mutants are patches now, `ana-21` to `ana-30` in
`test/e2e/seeded-bugs/`; `seeded-bugs.md` has what catches each, before and
after.

| # | Finding | What was done |
|---|---|---|
| 1 | `TestResolveArgsDefaultsEmptyModeToLabelFilter` no longer tests `NewController` | `TestNewControllerSharedSecretMode` is new: it calls `NewController`, with informers that have no client and are never started, for an empty mode, an unknown one and the two known ones. The review's M1 (`ana-21`) is caught by it. The entry in `body-exceptions.yaml` says what the old test no longer shows. |
| 2 | The check that Secret values stay out of the log no longer sees events | The fixture's recorder logs each event as the controller's recorder does, so the log that `TestSecretContentReferenceProviderError` reads has them again; M9 (`ana-25`) is caught by that test, as at the baseline. On a cluster `TestAnalysisRunSecretNotInMessages` reads the events of the run. The controller's log is not read on a cluster. |
| 3 | The provider-cannot-be-built branch loses its only unit test | `TestFailedToCreateProviderError` stays. |
| 4 | `TestAnalysisRunMarkedForDeletion` replaces half of the old test | `TestNoReconcileForAnalysisRunWithDeletionTimestamp` stays; S2 and S4 (`ana-26`, `ana-28`) are caught by it. The cluster test is an addition, not a replacement, and the ledger says so. |
| 5 | "A sync for a missing run is not an error" is asserted nowhere after the drop | `TestNoReconcileForNotFoundAnalysisRun` stays; S3 (`ana-27`) is caught by it. |
| 6 | The production API calls are run by no unit test | Not changed, and now true of three calls: the Secret read, the deletion and the status patch are one line each in `NewController`, and a unit test without a clientset cannot run them. The header of `body-exceptions.yaml` says so. M2, M3b and M3c (`ana-22` to `ana-24`) are caught by the unit tests at the baseline and by none now; what catches them on a cluster is in `seeded-bugs.md`. |
| 7 | The ledger's reason for dropping `TestRun` is wrong | `TestRun` stays. |
| 8 | "Any other call would dereference a nil clientset" is true for two fields only | The sentence is gone from `body-exceptions.yaml` and from the fixture, which now say what holds: a call through a clientset field ends the test binary; a status patch that comes from a reconcile a test called directly fails the test (M4 again fails as an unexpected write); a Secret read that nobody expected is not noticed, as it was not before. The fixture counts requeues under the key of the run and refuses an event without an object, so M10 and M12 (`ana-29`, `ana-30`) are caught by the tests that caught them at the baseline. |
| 9 | `TestAnalysisRunCompletedIsLeftAlone` can fail on a late event | It waits for the two events of the run before it waits for quiet and counts the writes. |
| 10 | Tests with `interval: 1s` and exact counts depend on the informer being less than one interval behind | The interval is two seconds in `TestAnalysisRunMeasures` and `TestAnalysisRunConsecutiveSuccessLimitNotReached`, which halves the exposure and does not remove it. The behaviour behind it, a sync on a stale run that measures again and overwrites the last measurement, is written down in `results.md`. There is no plan for it. |
| 11 | `TestAnalysisRunFailedMetricEndsTheOther` depends on the Job informer being ahead of the first resume | Not changed. Every e2e test with a Job metric shares it. |
| 12 | Two known-failure tests prescribe the fix | `TestAnalysisRunRefusedExpires` asks only that the run is deleted when its time is up, and waits in a way that accepts a run that is already gone. `TestAnalysisRunDryRunWildcard` still asserts that `*` works; its plan says that this is option A and what becomes of the test with option B. |
| 13 | `TestAnalysisRunDeletedWhenTTLPasses`: the reason is inexact and the test can pass by accident | The reason names the resync. The test and the plan say when the test passes without a fix. |
| 14 | Assertions that cannot fail, or that pass without the controller having acted | Dropped: the one in `TestAnalysisRunStatusWriteError` and the three in `TestAnalysisRunTTLDeleteError`. `TestAnalysisRunCompletedIsLeftAlone` now waits until the controller's log has one more reconcile of the run before it asserts that nothing was written (`Test.ControllerLog` is new). `TestAnalysisRunMarkedForDeletion` is as it was: it also passes for a controller that is stalled for more than eight seconds, which the unit test of finding 4 does not. |
| 15 | Two ledger rows name a scenario that asserts something else | `TestAnalysisRunRefused` has the case of `TestResolveMetricArgsUnableToSubstitute`: a placeholder that no argument supplies. The row of `TestSecretContentReferenceProviderError` has a note on what the scenario reads; the header of the section says "as far as it shows from outside". |
| 16 | The failure dump is printed after the finalizer is released | A test that failed prints the run, or the Experiment, before its finalizer is taken off. |
| 17 | `TestExceededTtlChecked` exercises a different answer than before | Said in its entry in `body-exceptions.yaml`. |
| 18 | Counts in the brief | The brief was the author's. The ledger and `results.md` have the counts of the tree: 22 tests call functions of the package with plain values; 48 use the fixture. |

Not acted on, from the parts of the review that are not numbered findings:

- M11, no requeue is asked for at all, survives the unit tests before and
  after. On a cluster every test that needs a second measurement fails
  without the requeue (`ana-29` is the nearest patch).
- M5, a stray read of a Secret, survives before and after.
