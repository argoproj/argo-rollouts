<!--
The review below was written by a separate agent that had the code, the old
tests at upstream c31a846d, the tests at 5a373f2d, and the rows of the ledger
for rolloutplugin and rolloutplugin/plugins/statefulset, and not the surveys,
the work agents' reports, the body exceptions or the commit messages. It was
asked first whether the 31 tests that stay are as strong as they were on the
fake clients, then whether the seams change what the product does, and then
whether the 3 tests that go are replaced. It is committed as it was written.
Paths under `<scratch>` in it are its own working files, which are not in
the repository. What was done about each of its points is in "Resolution" at
the end, which the author of the tests added.
-->

## Review of 5a373f2d: RolloutPlugin unit tests after removing the fake clients

**Verdict: claims 2 and 4 hold; claims 1 and 3 are partly false.** Of the 31 tests that stay, 8 got weaker and 3 are mixed. Two of the 3 tests that go are only partly replaced. One behaviour is now tested nowhere: a background AnalysisRun dropped from status without being cancelled (M3).

**How I checked:** I made a worktree at 5a373f2d and another at c31a846d, both under `<scratch>/review-p7/`. I ran baseline tests in both, then put the same production mistake into both trees, ran the whole package with `-p 2 -count=1`, and reverted with `git checkout`. Both trees are clean now. The helpers are in `<scratch>/review-p7/scripts/` (`mutate.py`, `run.sh`). I ran no e2e tests.

### Mutations run (old = c31a846d, new = 5a373f2d)
| ID | Mistake put into the product | Old: tests that fail | New: tests that fail |
|---|---|---|---|
| M1 | `getAnalysisRunsForRolloutPlugin` never reads a run directly when it is in status but missing from the list | TestRestartRerunsAnalysis, TestPromoteFullCancelsInconclusiveAnalysis, TestAnalysisRunCreateErrorResumesAtStep, TestTimeoutCancelsAnalysisRuns, TestBackgroundAnalysisCancelledWhenNotNeeded (2 subtests) | only the new `TestRunsNoLongerInStatus/a_run_the_cache_has_not_seen…` |
| M2 | promoteFull does not cancel the current runs | TestPromoteFullCancelsInconclusiveAnalysis | only the new TestPromoteFullCancelsTheRunsAtOnce |
| **M3** | background run dropped from status but not cancelled (`cancelCurrent` cancels nothing) | TestBackgroundAnalysisCancelledWhenNotNeeded (both subtests) | **nothing (package passes)** |
| M5 | runs no longer named in status are not cancelled | nothing | TestRunsNoLongerInStatus (3 rows) |
| M4 | no-op status patch not skipped | nothing | 2 new tests |
| M7 / M8 | ownership filter accepts any owner / list result ignored | nothing / nothing | TestRunsNoLongerInStatus |
| M9 | `workloadKindFor` error ignored | TestWorkloadRef row 2 | **only TestWorkloadRef row 2 (which goes)** |
| M10 | any GetPlugin error during deletion skips cleanup | TestDeletionCleanupFinalizer row 6 | only row 6 (which goes) |
| M11 | finalizer added before the deletion check | rows 2 and 7 | rows 2 and 7 + TestDeletedEventWhileAnotherFinalizerRemains |
| N1–N3 | optimistic lock dropped from the finalizer patch / from the status patch; stale-cache check removed | N3: nothing | new tests catch each |
| S1 | release applied by another field manager (new: in `clients.apply`) | TestDeletionCleanup (2 rows) | **nothing** |
| S1b | partition applied by another field manager | TestDeletionCleanup (3 rows) | **nothing** |
| S2 | partition apply not forced (new: in `clients.apply`) | TestSetWeight (2 rows), TestSetWeight_Warns…, TestPromoteFull_SetsPartitionToZero, TestRestart_BlocksPartition | only TestSetWeight_Warns… (which goes); **nothing** with it skipped |
| S2b | `patchPartition` passes `force=false` | (same mistake as S2 in old code) | only TestPartitionOverrideWarning |
| S3 | partition apply sent with kind `Statefulset` | 7 tests | only TestPartitionOverrideWarning + TestSetWeight_Warns… |
| S4 | DeletionCleanup reads the cache, not the live object | nothing | TestDeletionCleanup, TestDeletionCleanupRecordsItsWrite |
| S5 | Abort deletes pods in the same call that patches | nothing | TestAbort_Patches…, TestAbort |
| S8 | warns when the annotation is missing | TestSetWeight (panic on nil `apiReader`) | TestPartitionOverrideWarning |
| S11b | every canary pod counted, ready or not | TestVerifyWeight (minReadySeconds row only) | TestVerifyWeight ("not ready" row too) |

### 1. The 31 that stay

**What changed in the reconciler package.** The old harness created AnalysisRuns through the fake argoproj clientset but listed them through the fake controller-runtime client, which never held them. So the old list was always empty, and every run was found by the direct read of runs named in status. The new harness's list returns every run in the namespace (`harness_test.go:326`).

Other differences from the fake:
- The harness bumps the generation on a spec change and on the start of a deletion.
- A no-op patch does not bump the resourceVersion (the fake bumped it on every patch). `updateStatus` skips no-op writes anyway, so no stay test depends on it.
- The harness refuses a new finalizer on an object being deleted (the fake allowed it).
- The old `record.NewFakeEventRecorder` ran the real `EventRecorderAdapter` (event counter, notifications) on a fake clientset. `newEventLog` runs none of that. Minor: none of the stay tests asserts it.

| Test | Asserts | What answers now; difference that matters | Verdict | How |
|---|---|---|---|---|
| TestTimedPauseAdvances | timed pause requeue, then advance | harness, status merge patch; same | as strong | reading |
| TestIndefinitePausePromote | indefinite pause holds, promote resumes | same | as strong | reading |
| TestManualPauseHoldsRollout | spec.paused holds, resumed event | harness + eventLog | as strong | reading |
| TestAbortWhileManuallyPaused | abort while paused | same | as strong | reading |
| TestTimeoutAbort | timeout, with and without abort | same | as strong | reading |
| TestRestartRerunsAnalysis | restart re-runs the analysis, 2 runs | runs now listed | **mixed**: misses M1 (covered by a new row); its `Len(2)` now also sees history-limit deletes | ran |
| TestPluginValidationRejectsSpec | InvalidSpec from the plugin, stable condition | same | as strong | reading |
| TestInvalidSpecReportedOnce | one event per problem | eventLog | as strong | reading |
| TestAbortFailureReported | failed abort reported once | eventLog | as strong | reading |
| TestPluginViewFence | stale plugin view: requeue, no write | workload RV from the harness; a no-op patch would not bump the RV (as on a real API server) | as strong | reading |
| TestPromoteFullCancelsInconclusiveAnalysis | promoteFull cancels the runs and drops them | runs listed; a missed cancel happens a reconcile later as an "other" run | **weaker**: misses M2 and M1 (both covered by new tests) | ran |
| TestAnalysisRunCreateErrorResumesAtStep | create error reported once, resumes at the step | `createAnalysisRunErr` instead of a reactor | **weaker**: misses M1 (covered) | ran |
| TestTimeoutCancelsAnalysisRuns | timeout cancels runs, keeps the reference | runs listed | **weaker**: misses M1 (covered) | ran |
| TestPodProgressRefreshesTimeout | pod progress resets the timer | same | as strong | reading |
| TestTransientPluginErrorRetries | plugin error is retried, not InvalidSpec | same | as strong | reading |
| TestPromoteFullClearedOnNewRevision | promoteFull cleared on a new revision | same | as strong | reading |
| TestAbortIgnoredWhenUpdatedPodsNotReady | abort ignored, event | eventLog | as strong | reading |
| TestShouldReconcileOnDeletion | predicate (never used a fake) | unchanged | as strong | reading |
| TestSetWeightErrorReported | SetWeight error, events, retry | eventLog | as strong | reading |
| TestBackgroundAnalysisCancelledWhenNotNeeded | the run is "cancelled, not just dropped" | runs listed; with `reconcileN(2)` the dropped run is cancelled in reconcile 2 as "other" | **weaker: misses M3, and nothing else catches it** (no e2e checks this cancel either) | ran |
| TestSetWeight | partition per weight, no patch when unchanged | `apiValues` records the apply and does not merge it | **weaker**: misses a non-forced apply (S2/S2b) and a malformed apply (S3) | ran |
| TestVerifyWeight | verification table | maps of objects; row fix (CurrentRevision) | **stronger** (S11b) | ran |
| TestPromoteFull_SetsPartitionToZero | applies 0 | `apiValues` | **weaker**: S2/S2b, S3 | ran |
| TestGetResourceStatus | 4 status fields | maps | as strong | reading |
| TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch | not Ready until the cache has the own write | the test supplies the apply's UID and RV | **weaker (incidental)**: misses S3 | ran |
| TestRestart_BlocksPartition | applies the blocked partition | `apiValues` | **weaker**: S2/S2b, S3 | ran |
| TestDeletionCleanup | release (rows 1–2 changed from outcome to apply shape) | `apiValues`; `managedFields` as values | **mixed**: catches S4 and the force flag; misses S1, S1b, S3 | ran |
| TestAbort_PatchesPartitionBeforeDeletingPods | patch first, then one delete | the test fills the cache itself | **mixed**: catches S5; misses S3 | ran |
| TestNewPlugin / TestNewPlugin_RejectsInvalidArgs / TestValidate | args, validation | no fake before or after | as strong (3 tests) | reading |

### 2. The seams
None found. I compared every call in `apicalls.go`, the analysis.go call sites and `clients` against c31a846d. Each is the same call, with the same options in the same order (MergePatchType, empty Get/Create/Delete options, `ForceOwnership` then `FieldOwner(FieldManager)`, `Preconditions{UID}`), the same error wrapping and the same early returns. `analysisRunCreator` sends only Create and Get, the only two methods `CreateWithCollisionCounter` calls. `getPod` returns nil instead of an empty pod on error, but no caller reads it then.

One consequence rather than a change: `clients` (`plugin.go:83–122`) is executed only by TestSetWeight_WarnsWhenPartitionOverridden. Once that test goes, the force and field-owner mapping in `clients.apply` has no unit coverage (S1, S1b, S2).

### 3. The 3 that go
| Test | Asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestWorkloadRef | row 1: missing workload gives ReconciliationError, 1 s requeue, plugin not asked. Row 2: wrong kind gives InvalidSpec "Plugin '…' rejected the spec: …", plugin not asked | Row 1: `controller_paths_test.go:919-941` and e2e `rolloutplugin_controller_test.go:329-375`. Row 2: only `controller_logic_test.go:79-80` (the function, not what reconcile does with its error) | **partial**: M9 caught only by row 2 itself | ran |
| TestDeletionCleanupFinalizer | rows 1–7 | Row 1: `controller_paths_test.go:226-232`. Row 2: `:186-210`. Row 3: `:121-140`. Row 4: `:630-642`. Row 5: `:985-997`. All rows except 3: e2e `rolloutplugin_controller_test.go:239-320`. Row 6 only in that e2e | **equivalent** (M10, M11) | ran + reading |
| TestSetWeight_WarnsWhenPartitionOverridden | own changes not warned; one warning naming the manager and both partitions; partition restored by a forced apply; fresh Plugin instance | `plugin_calls_test.go:588-610, 680-683`; e2e `rolloutplugin_statefulset_test.go:97-165` (`RequireInProcessController` at :98, has not finished a run) | **partial**: S2 (force dropped in `clients.apply`) is caught only by that e2e, which is skipped where the controller runs outside the test binary | ran |

### 4. Gaps, each with the smallest fix
1. **M3, TestBackgroundAnalysisCancelledWhenNotNeeded.** Change `reconcileN(2)` to `reconcileN(1)` at `controller_test.go:1323` and `:1331`. I checked it: unmutated it passes, with M3 both subtests fail.
2. **M2, TestPromoteFullCancelsInconclusiveAnalysis.** Already closed by TestPromoteFullCancelsTheRunsAtOnce (`controller_paths_test.go:859`).
3. **M1, the four weaker analysis tests and TestRestartRerunsAnalysis.** Already closed by `controller_paths_test.go:757`. The ledger rows should name that test.
4. **S2b and S3 on TestSetWeight, PromoteFull, Restart and NotReady.** Closed at package level by TestPartitionOverrideWarning (`plugin_calls_test.go:680-683`). **S2 in `clients.apply`** is open unless the in-process e2e runs. Smallest fix: an e2e without `RequireInProcessController` that force-applies another manager's partition mid-rollout, then asserts the partition comes back and `rpPartitionOwners == [FieldManager]`.
5. **S1 and S1b on TestDeletionCleanup.** Closed by e2e `rolloutplugin_test.go:1928` (`pluginOwnsStatefulSetFields` at :1985), which needs no in-process controller.
6. **TestWorkloadRef row 2 (M9).** Keep row 2. It already runs on the harness with no fake.
7. **TestSetWeight_WarnsWhenPartitionOverridden.** Same fix as gap 4.

### 5. Wrong or weak
**Ledger rows**
- The TestBackgroundAnalysisCancelledWhenNotNeeded row names TestRunsNoLongerInStatus. That test covers the mechanism that hides M3; neither test catches M3.
- The TestWorkloadRef row names TestWorkloadKindFor for row 2. It cannot fail for M9.
- The TestSetWeight_WarnsWhenPartitionOverridden row's scenario is in-process only and has not finished a run.
- The rows of TestRestartRerunsAnalysis, TestAnalysisRunCreateErrorResumesAtStep, TestTimeoutCancelsAnalysisRuns, TestSetWeight, TestPromoteFull_SetsPartitionToZero and TestRestart_BlocksPartition do not say that coverage moved, or name the tests that now hold it.
- TestWorkloadRef and TestDeletionCleanupFinalizer are listed to go although neither uses a fake any more. Deleting TestWorkloadRef loses M9 coverage for nothing.

**Weak row:** TestDeletionCleanup "shared owner releases its fields the same way" (`plugin_test.go:661`) cannot fail for anything about sharing. On `apiValues` it takes the same path as the sole-owner row.

**New tests that pin something that looks like a defect.** Each is labelled "What the code does", but a fix would now fail a test:
- TestEventMessageIsUsedAsAFormat (`controller_paths_test.go:169`): the event text contains `%!"(MISSING)`, a format-string bug.
- TestStartEventRecordedAgainAfterAConflict (`:145`): two start events for one revision.
- TestDeletedEventWhileAnotherFinalizerRemains (`:202`): a "deleted" event while the object still exists.
- TestTemplateReadErrorIsAnInvalidSpec (`:946`): one failed template read becomes InvalidSpec with no retry. This contradicts the e2e `KnownFailure` at `rolloutplugin_controller_test.go:383`.
- TestPromoteFullClearsSpecPaused (`:390`): observedGeneration lags the reconcile's own patch.
- TestOnlyGetResourceStatusRefusesOnDelete (`plugin_calls_test.go:831-842`): SetWeight applies a partition to an OnDelete StatefulSet.
- `plugin_calls_test.go:383`: an unwrapped error. `:648-653`: an override to the desired value is not reported.

**Fakes left (claim 4)**
- One library fake: `fake.NewClientBuilder` at `plugin_test.go:347`, in a test that goes. TestWorkloadRef and TestDeletionCleanupFinalizer already run without a fake.
- No other test in the two packages uses a Kubernetes fake.
- `harness_test.go` (434 lines) is a hand-written fake API server in substance: JSON merge patch, optimistic-lock conflicts, status subresource, generation, refusal of new finalizers during deletion, NotFound and AlreadyExists texts. Whether that counts as "a fake" is a question of definition.

### 6. Counts
- **31 that stay:** stronger 1, as strong 19, weaker 8, mixed 3.
  - 12 of the 34 verdicts were checked by running a mutation; the rest by reading.
  - Not caught by any unit test: M3 (anywhere), S2 (e2e in-process only), S1/S1b (e2e only).
- **Seams:** no behaviour change found.
- **3 that go:** equivalent 1, partial 2, not covered 0.
- **Not reviewed:**
  - the `controller/rolloutplugin.go` merge change (excluded by the brief);
  - most new tests beyond the mutations above (for example TestSyncPodsToPartition, TestPromoteFull, TestAbort, TestErrorsAreReturned, TestGetResourceStatusReportsTheStatefulSet, TestVerifyWeightWithOneThingMissing, TestRequeueWhileTheWorkloadConverges, TestResourceStatusErrorRetried);
  - the `covered:` e2e tests other than the two deletion tests;
  - the `rolloutplugin/plugin` directory.
- **Not run:** any e2e test.
## Resolution

| Point of the review | What was done | Commit |
|---|---|---|
| M3: a background run dropped from status without being cancelled is caught by nothing | `TestBackgroundAnalysisCancelledWhenNotNeeded` reconciles once in both subtests; both fail for M3 (checked) and pass without it. Body exception recorded | `a0b29d3b` |
| M1: four tests and `TestRestartRerunsAnalysis` no longer fail when a run named in status is not read from the API server | Already caught by `TestRunsNoLongerInStatus` ("a run the cache has not seen"); the five ledger rows now name it and say why | `c25e53f3` |
| M2: `TestPromoteFullCancelsInconclusiveAnalysis` no longer fails when promoteFull does not cancel the current runs | Already caught by `TestPromoteFullCancelsTheRunsAtOnce`, which its row named; the row now also says M1 | `c25e53f3` |
| S1, S1b, S2, S3: once `TestSetWeight_WarnsWhenPartitionOverridden` goes, the plugin's own clients (force, field manager, shape of the apply, the release) are run by no unit test, and the scenario that shows them needs the controller in the test process | New component test `TestStatefulSetPluginAppliesItsPartitionAsItsOwnFieldManager`: the plugin built and Init-ed on a config for the test's namespace applies its partition over another manager's with force, as its own field manager, in one write, and DeletionCleanup releases it; it needs no controller. Named on the rows of `TestSetWeight`, `TestPromoteFull_SetsPartitionToZero`, `TestRestart_BlocksPartition`, `TestDeletionCleanup` and `TestSetWeight_WarnsWhenPartitionOverridden` | `c25e53f3` |
| M9: `TestWorkloadRef` row 2 is the only test that fails when reconcile ignores the error of `workloadKindFor`; deleting it loses that for nothing | `TestWorkloadRef` stays (it runs on the harness without a fake, body as it was); its row says why | `c25e53f3` |
| Weak row: `TestDeletionCleanup` "shared owner" cannot fail for anything about sharing on values | Its ledger row says so and names what holds it: `TestRolloutPluginDeletionKeepsSharedPartition` on a cluster (both jobs) and the component test for the field manager | `c25e53f3` |
| New tests that pin what looks like a defect (`What the code does.`) | As in every earlier step: behaviour that looks wrong is pinned, not fixed, and a fix turns the pin round. The one confirmed on a cluster, `TestTemplateReadErrorIsAnInvalidSpec`, has the fix plan `fix-plans/rolloutplugin-template-read-error-is-invalid-spec.md`, which says to turn the pin round. The others are listed on the results page for the maintainer | `5a373f2d` |
| `harness_test.go` is a hand-written fake API server in substance | Said plainly on the results page: the reconciler's tests answer its calls from a harness of about 430 lines that does merge patches, optimistic locking, the status subresource, generations and finalizers. It is a stand-in behind a seam of functions, not a Kubernetes client, and its list of runs is closer to a cluster's than the fakes' were (M3 shows both sides of that). Whether that is the kind of test the maintainer wants to keep is a decision for them | |
| Claim 2 (the seams change nothing) and claim 4 (no fake left apart from the test that goes) hold | Nothing to do; `TestSetWeight_WarnsWhenPartitionOverridden` goes in the deletion commit | |
