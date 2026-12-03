<!--
Written by a separate agent, from the tests and the code at `1b4fcc33`,
before any replacement was written. It is one of three surveys of the unit
tests of `rollout/`, this one of `controller_test.go` and the other test files of the package but `trafficrouting_test.go` (115 tests with a row each, and the 23 of `pause_test.go` and `stepplugin_test.go`);
the others are `survey-canary-bluegreen.md`, `survey-analysis-experiment.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
-->

# Survey: `rollout/` unit tests, agent c

Facts and a suggestion per test, from the tests and the code at `1b4fcc33`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `c-work` is clean again (`git status --short` prints nothing).

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test ./rollout/ -v` restricted to my 115 tests (all pass, 27 s), or in what `percover` recorded for the whole package: 282 tests run one by one, 0 failed on their own, 1701 blocks (2800 statements) executed. "Only this test" means that, of the 282 tests of the package, only this one executes the block.
- **[probe]**: seen in a throwaway change in my worktree, removed again.
  - P-C1: `newRolloutContext` wrapped to print what it returns.
  - P-C2: `createInvalidRolloutCondition` printing the validation error it was given.
  - P-B1: a probe test, `TestZZProbeEmptyActiveService`.
- **[gap]**: a unit test executes the block and the e2e profile `…/runs/full-ctl-1-coverage.out` does not. All 1701 unit-executed blocks have an entry in that profile, so the block coordinates match. 200 of them (299 statements) are not covered by it.

**Files I left behind**, all under `<scratch>/rollout-survey/c-out/`:
- `rollout.percover.json`, `percover.log`
- `tools/cov.py` (queries the two)
- `mytests.txt`, `mytests-run.log`
- `probe/P-C1-newRolloutContext.log`, `probe/P-C2-validationError.log`, `probe/P-B1-empty-active-service.log`, `probe/zz_probe_c_test.go.txt`

I did not write the survey itself to a file.

**Abbreviations.**
- Production files: `ctl.go` = `rollout/controller.go`, `svc.go` = `service.go`, `rs.go` = `replicaset.go`, `eph.go` = `ephemeralmetadata.go`, `rst.go` = `restart.go`, `tref.go` = `templateref.go`, `stg.go` = `stages.go`; `sync.go`, `canary.go`, `bluegreen.go`, `context.go` as they are.
- e2e files: `fn` = `test/e2e/functional_test.go`, `can` = `canary_test.go`, `bg` = `bluegreen_test.go`, `flt` = `controller_faults_test.go`, `aws` = `aws_test.go`.

**Columns.** How: R = return value or field, A = list of API calls ("absence" when the point is that there is none), P = content of a patch or of a created/updated object, Q = enqueue, E = event, L = a log line, none. "(is)" after PURE = uses no clientset, informer or lister today. Body lines = from the `func` line to its closing brace [ran: counted by script].

**The harness, as far as my files need it** [read].
- A `Fault` reaches every namespaced call of the controller (`test/fixtures/apicalls.go:139-196`). That includes `update rollouts/status`, `patch rollouts/status`, `update replicasets`, `update pods`, `create pods/eviction` and `update deployments`.
- What the controller reads from its informer caches cannot be failed. Reads are not recorded; `ControllerWrites` has writes only.
- `ControllerLog()` returns the controller's lines at info level and above for the namespace, with the level in each line (`test/fixtures/controller.go:404-421`).
- AWS target group verification is off and cannot be turned on per test. `defaults.SetVerifyTargetGroup` is called only from the binary's flag (`cmd/rollouts-controller/main.go:107`), there is no TargetGroupBinding CRD under `test/e2e/crds/`, and there is no AWS.
- Traffic-routed canaries in CI use ALB Ingresses as annotation-only objects (for example `functional/canary-scaledownonabort.yaml`). The SMI and App Mesh tests are on the skip list (`test/e2e/expected-skips.txt`).
- `MarkPodsReady` lets a test decide when pods become ready (readiness gates).

## Numbers

| File | Top-level tests | Subtests [ran] | Uses |
|---|---|---|---|
| controller_test.go | 25 | 34 | fixture |
| sync_test.go | 13 | 13 | fixture (3), literal context (10) |
| service_test.go | 11 | 13 | fixture (10), none (1) |
| ephemeralmetadata_test.go | 10 | 0 | fixture (7), literal context with kube fake (3) |
| replicaset_test.go | 9 | 44 | fixture (5), fakes without it (4) |
| restart_test.go | 7 | 28 | kube fake in the body (5), none (2) |
| templateref_test.go | 12 | 0 | dynamic fake, discovery fake, argoproj fake, informers (11), none (1) |
| stages_test.go | 4 | 2 | none (3), fixture with reactor (1) |
| scale_utils_test.go | 1 | 0 | kube fake |
| pause_test.go | 14 | 0 | none |
| stepplugin_test.go | 9 | 29 | no clientset of its own; see the one-liners |
| Total | 115 | 163 | |

## 1. Fixture facts (`rollout/controller_test.go:112-1382`)

1. **What `newFixture` sets up** (`:155-174`).
   - It freezes `timeutil.Now` at the moment of the call; `f.Close()` unfreezes it.
   - It builds a metrics mock on which six methods may or may not be called (`:180-189`).
   - It builds a traffic-routing mock that accepts every call (`trafficrouting_test.go:49-60`).
2. **What `f.newController` builds** (`:611-747`).
   - An argoproj fake from `f.objects` and a kube fake from `f.kubeobjects`.
   - A dynamic fake holding `f.objects` (+ `dynamicOnlyObjects`).
   - Informer factories with resync 0.
   - An `IngressWrapper` in **extensions/v1beta1 mode** (`:649`), an API no current cluster serves (general knowledge).
   - The real `NewController` with `record.NewFakeEventRecorder()` and a `FakeWorkloadRefResolver`.
3. **What it replaces on the controller.**
   - `enqueueRollout` becomes a counter that also adds to the queue (`:681-697`).
   - `enqueueRolloutAfter` becomes `enqueueRollout`; the duration is thrown away (`:698-700`).
   - `newTrafficRoutingReconciler` becomes the mock whenever the canary has `trafficRouting` (`:701-710`).
   - `FakeWorkloadRefResolver` resolves nothing; a `workloadRef` of kind `Error` is answered NotFound (`:85-106`).
4. **Two sources of state.** The `…Lister` slices are put straight into the informer indexers (`:712-744`); `f.objects` and `f.kubeobjects` are what the fake API has. A test can put an object in one and not the other. Several do, sometimes by accident (C1, C2).
5. **How a test runs.**
   - `f.run(key)`: starts the informers, waits for the ReplicaSet and Rollout caches only, calls `syncHandler` once, then compares (`:749-752, :851-869`).
   - `runExpectError`: the same, and the sync must return some error; which error is not looked at.
   - `runWithSyncs(key, n)`: n calls. Between calls the fixture GETs the Rollout from the fake and puts it into the indexer, forgets the version tracker, and re-lists ReplicaSets and Services into the indexers (`:798-849`). **That GET is recorded and has to be in the expected list** (`expectGetRolloutAction`, commented "re-seed between syncs"): the lists of such tests contain a call the fixture makes, not the controller.
   - No work queue, no worker and no retry is involved. The event handlers do run in the background once the informers are started.
6. **What the comparison checks** (`:871-927`): per clientset, the number of actions, their order, and for each one the verb, resource, subresource and Go type of the action.
7. **What it does not check.**
   - Namespace, name, the object, the patch body or the patch type. The expected objects are placeholders, often `&appsv1.ReplicaSet{}`; `expectPatchServiceAction` builds a merge patch where the code sends a strategic merge patch.
   - The order between the two clientsets.
   - Anything the dynamic client did.
   - `list`/`watch` of the informers' resources and `list pods`, which are filtered out (`:932-958`).
   - Events, unless the test calls `assertEvents`; 5 tests do, all in service_test.go.
   - Enqueues: `f.enqueuedObjects` is read by 2 tests of canary_test.go and by none of mine [ran: grep].
8. **Content is asserted through getters by index**: `getCreatedReplicaSet`, `getUpdatedReplicaSet`, `getUpdatedRollout`, `getPatchedRollout` (string), `getPatchedRolloutAsObject`, `getUpdatedPod`, `verifyPatchedReplicaSet` (deadline = frozen now + N s), `verifyPatchedService`. `calculatePatch(ro, patch)` adds `observedGeneration` to an expected status patch. The condition helpers (`newProgressingCondition` and so on) produce JSON with the frozen time.
9. **Builders.**
   - `newRollout`: generation 123, revision annotation "1", a Progressing condition `ReplicaSetUpdated`.
   - `newBlueGreenRollout` (`bluegreen_test.go:32`): selector `foo=bar`, `abortScaleDownDelaySeconds: 0`, `status.duration.rolloutStartedAt` = now − 10 s, `currentPodHash` set.
   - `newCanaryRollout` (`canary_test.go:35`).
   - `bumpVersion`: generation + 1, revision + 1, another image.
   - `newReplicaSet(WithStatus)`: name `<rollout>-<hash>`, **owner reference already set**, desired-replicas annotation.
   - `newService`: managed-by annotation when a Rollout is given.
   - `rs()` (`sync_test.go:36`): a bare ReplicaSet with an empty pod template.
10. **`newRolloutContext` writes.** When the cache has no ReplicaSet for the Rollout it creates one and updates the Rollout's status (`ctl.go:585-594`, `sync.go:135-270`). Tests that use the fixture only to get a context (K3, K13–K22, V1, V10, V11, R6, G4) therefore make API calls that have nothing to do with what they assert, and fail in `newRolloutContext` when the Rollout is not in `f.objects` (C1).
11. **Fakes without the fixture.**
    - `fake.Clientset{}` / `k8sfake.Clientset{}` as zero values (Y1, R3, R4, part of R7–R9): no tracker; every call returns an empty object and nil and is recorded.
    - `NewSimpleClientset(...)` with reactors: Y3, Y12, E5, E8–E10, R7, R9, U1, T2–T7.
    - Dynamic fake, discovery fake and running informers: R8, W1–W12.
12. **`record.NewFakeEventRecorder()` has a fake clientset inside**: it is a real recorder built on `k8sfake.NewSimpleClientset()` (`utils/record/record.go:173-213`). It is in the fixture, in Y1–Y4, R3, R4, R7, R8, U1, and in every context of stepplugin_test.go.
13. **Two clocks.** `requeueStuckRollout` and `checkEnqueueRollout` read `nowFn` (`sync.go:1078`, "used for unit testing"), which no test assigns [ran: grep]. Everything else reads `timeutil.Now`, which the fixture freezes.
14. **Never used** [ran: grep]: `expectGetReplicaSetAction`, `expectUpdateExperimentAction`, `getPatchedReplicaSet`, `getDeletedReplicaSet`.
15. **Callable today without a clientset, informer or lister.**
    - Plain functions: `shouldVerifyTargetGroup` (reads a process-wide flag), `hasEphemeralMetadataConfigured`, `isZeroReplicaReplicaSet`, `getIstioDestinationRuleSpec`, `subsetReferencesHash`, `generatePatch`, `remarshalRollout`, `removedKeys`, `remarshalMap`, `getAvailablePodCount`, `NewSortReplicaSetsByPriority` and its methods, `isIndefiniteStep`, `isWaitingForReplicaSetScaleDown`, `requiresManualAction`, `needsBlueGreenControllerPause`, `GetScaleDownRevisionLimit`.
    - Methods on a `rolloutContext` literal: `shouldFullPromote`, `isRollback`, `isFastRollback`, `isRollbackWithinWindow`, `runStages`, the pause context, and `checkEnqueueRollout` with a stub function.

## 2. One row per test

### `rollout/controller_test.go` (25)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| K1 | :1384 TestDontSyncRolloutsWithEmptyPodSelector (18) | A new blue-green Rollout with no ReplicaSet gets one created at 0, its status written, and in the next sync the ReplicaSet scaled up. The selector is `foo=bar`; nothing in the test has an empty selector (C3). | A | nothing | syncHandler, newRolloutContext, createDesiredReplicaSet, rolloutBlueGreen; no block of its own [ran] | TestBlueGreenUpdate (fn:698): exact event list with `NewReplicaSetCreated`, `ScalingReplicaSet` 0→3, `RolloutCompleted` | COVERED |
| K2 | :1403 TestAdoptReplicaSet (27) | A Rollout without a Progressing condition that already has its ReplicaSet gets `Progressing` with reason `FoundNewRS` and the ReplicaSet's name in the message, by a status update. Nothing is adopted: the ReplicaSet is already owned (C12). | A, P | a Rollout with a current ReplicaSet and no Progressing condition; the controller leaves that only between two of its own writes | syncReplicaSetRevision (sync.go:102-107, 111-113: only this test, [gap]) | no | SCENARIO SC-C4, which can show the adoption but not reliably the reason: a later sync replaces it. Else PURE (the condition) or DROP |
| K3 | :1431 TestRequeueStuckRollout (94; 6) | When a Rollout is looked at again for its progress deadline: never without a Progressing condition, when completed, timed out or paused; at once when the deadline is under a second away; later otherwise. | R | the real clock (`nowFn`); a reactor on every `rollouts` call only so that `newRolloutContext` survives (fact 10) | requeueStuckRollout (sync.go:1083-1126; 1086-1088 only this test [gap]; 1114-1119 only this test) | partly: TestBlueGreenProgressDeadlineExceededWithoutPause (bg:222) and …WithPause (bg:160) turn Degraded after `progressDeadlineSeconds: 5` with nothing else happening; by reading only this requeue triggers that sync | PURE after extraction, G-K1 |
| K4 | :1526 TestSetReplicaToDefault (19) | A Rollout without `spec.replicas` gets `spec.replicas: 1` written by an update, in a sync of its own, before it is reconciled. | A, P | nothing: the CRD has no default for `replicas` [read: manifests/crds/rollout-crd.yaml] | syncHandler (ctl.go:460-464, 467-468: only this test; in the e2e profile) | executed, not asserted: many e2e manifests omit `replicas` (`functional/rollout-basic.yaml`), but `ExpectReplicaCounts` reads it through `GetReplicasOrDefault` (`test/fixtures/then.go:75`) | SCENARIO SC-C5: one assertion in an existing test |
| K5 | :1546 TestSyncHandlerLogsUnderlyingErrorFromNewRolloutContext (70; 2) | When the status update inside `newRolloutContext` fails, the sync returns the error and logs "newRolloutContext returned nil: <error>", at warn for a conflict and at error otherwise. | R, L | injected error on `update rollouts/status`; a log hook | syncHandler (ctl.go:433-435 only this test [gap]), createDesiredReplicaSet (sync.go:259-261 only this test [gap]) | no | SCENARIO SC-C3 (fault; `ControllerLog` has the level). Else DROP as a test of a log level |
| K6 | :1618 TestSwitchInvalidSpecMessage (36) | A Rollout already marked InvalidSpec for one reason and now invalid for another gets the condition replaced with the new message, and the sync returns an error. | A, P, R | nothing: the CRD requires neither selector nor strategy [read] | createInvalidRolloutCondition (ctl.go:635-637 only this test [gap]), patchCondition | no. TestFixInvalidSpec (fn:788) waits for Degraded and for Healthy after the fix, without reading the message | SCENARIO SC-C2 |
| K7 | :1655 TestInvalidWorkloadRef (33) | A `workloadRef` that cannot be resolved: InvalidSpec condition `The Rollout "foo" is invalid: not found`, phase Degraded, and the sync returns **no** error (B2). | A, P | the resolver stub | syncHandler (ctl.go:440-448 only this test), newRolloutContext (563-565, 569 only this test); all in the e2e profile | TestWorkloadRef (fn:1264): Degraded while the Deployment is missing (:1298) and for `non-existent-deploy` (:1374), the Service left alone (:1301). The message is not read; TestWorkloadRefTemplate (fn:1209) reads one for another reason | COVERED; the message text would be a row of SC-C2 |
| K8 | :1691 TestPodTemplateHashEquivalence (49) | Two Rollouts whose resource quantities are written differently (`2000m`/`'2'`, `150m`/`0.15`) get a ReplicaSet of the same name, pinned to `guestbook-6f496f9f78`. | P | nothing | remarshalRollout, hash.ComputePodTemplateHash. By accident the only test that executes bluegreen.go:237-239 and stg.go:233-236: its `currentPodHash` is computed before the resources are set | partly: TestContainerResourceFormats (fn:438) checks that the pods have CPU `1m` for three spellings; no hash is compared | PURE: both functions exist and take values, G-K2 |
| K9 | :1741 TestNoReconcileForDeletedRollout (13) | A Rollout with a deletion timestamp is not touched, even though it has neither selector nor strategy. | A (absence) | nothing: a finalizer keeps such a Rollout around | syncHandler (ctl.go:420-423 only this test [gap]) | no | SCENARIO SC-C1 |
| K10 | :1757 TestComputeHashChangeTolerationBlueGreen (54) | A ReplicaSet whose name and hash label are not what the controller would compute today, but whose template equals the Rollout's after defaulting, is taken as the current one: no new ReplicaSet, only `observedGeneration` patched. | A, P | a ReplicaSet with a foreign hash, which is what an upgrade of the hash function leaves behind; a test can create one | FindNewReplicaSet (utils); no block of its own | no | SCENARIO SC-C4 |
| K11 | :1814 TestComputeHashChangeTolerationCanary (42) | The same for canary. | A, P | as K10 | as K10 | no | SCENARIO SC-C4 |
| K12 | :1857 TestSwitchBlueGreenToCanary (45) | A completed blue-green Rollout whose strategy is changed to canary with one step, template unchanged: the active selector is cleared, the step index goes straight to the end, the selector is the plain one, and no duration metric is emitted. | P, R (metric mock) | the metrics mock | syncRolloutStatusCanary, calculateStatusDuration; no block of its own | partly: TestBlueGreenToCanary (fn:735) changes the template in the same update, so the steps run; it asserts Paused, replica counts and the Service's selector | SCENARIO SC-C6 |
| K13 | :1925 TestGetReferencedAnalyses (90; 4) | A missing AnalysisTemplate is reported with the field path of where it is referenced: pre-promotion, post-promotion, background, step. | R (error text) | nothing | getReferencedRolloutAnalyses (ctl.go:828-830, 838-840 only this test [gap]; 849-851 only this test), getReferencedAnalysisTemplatesFromRef (906-909 only this test) | partly: TestFixInvalidSpec (fn:788) for a background template: Degraded, then Healthy once it exists | SCENARIO SC-C2 (four rows) + PURE G-K4 |
| K14 | :2022 TestNewRolloutContextALBStatusNotAliased (17) | The status being built does not share its ALB entries with the Rollout it was read from. | R | nothing | newRolloutContext (ctl.go:531-540) | no | PURE after extraction, G-K3 |
| K15 | :2040 TestGetReferencedClusterAnalysisTemplate (35; 2) | A missing ClusterAnalysisTemplate gives a field error naming it; an existing one gives none. | R | nothing | getReferencedAnalysisTemplatesFromRef (ctl.go:885-895 [gap]) | no | PURE after extraction, G-K4; a row of SC-C2 |
| K16 | :2076 TestGetInnerReferencedAnalysisTemplate (51; 3) | Templates referenced by a ClusterAnalysisTemplate are followed; a missing one at the first or second level is reported under `spec.templates`. | R | nothing | getReferencedAnalysisTemplatesFromRef (895-902 [gap]; 898-900 only this test) | no | PURE after extraction, G-K4 |
| K17 | :2128 TestGetReferencedIngressesALB (66; 2) | A missing ALB Ingress is an error (`…alb.ingress: Invalid value … not found` [probe P-C1]); with the Ingress there, one Ingress is returned. | R | nothing | getReferencedALBIngresses (981-983 only this test [gap]), handleCacheError (990-994 only this test [gap]) | no | PURE after extraction, G-K4; a row of SC-C2 |
| K18 | :2195 TestGetReferencedIngressesALBMultiIngress (155; 4) | Named for the first or the second of two ALB Ingresses missing. The three failing subtests fail on something else (C1); the fourth finds two Ingresses. | R (any error) | — | getReferencedALBIngresses (970-976 only this test, from the success subtest); the error branch 973-975 is executed by no test | no | PURE after extraction, G-K4, with the rows the names promise |
| K19 | :2351 TestGetReferencedIngressesNginx (76; 2) | Named for a missing nginx Ingress; the failing subtest fails on something else (C1). The success subtest finds the Ingress. | R (any error) | — | getReferencedNginxIngresses; error branch 957-959 executed by no test | no | PURE after extraction, G-K4 |
| K20 | :2427 TestGetReferencedIngressesNginxMultiIngress (151; 4) | As K18 for nginx. | R (any error) | — | getReferencedNginxIngresses (946-952 only this test [gap], success subtest); 949-951 executed by no test | no | PURE after extraction, G-K4 |
| K21 | :2579 TestGetReferencedAppMeshResources (129; 4) | Named for three App Mesh failures; all three fail on something else (C1). The success subtest gets the VirtualRouter. | R | a dynamic fake with App Mesh objects | getReferencedAppMeshResources (712-733 success path only this test [gap]); its error branches 715-717, 721-725, 728-732 are executed by no test | no (TestAppMeshCanaryRollout is skipped in CI) | PURE after extraction, G-K4 |
| K22 | :2709 TestGetAmbassadorMappings (27; 1) | "will get mappings successfully" asserts an error; the error is unrelated to mappings (C1). | R (any error) | — | no block of getAmbassadorMappings's ambassador branch [ran] | no | DROP; the behaviour becomes a row of G-K4 |
| K23 | :2737 TestRolloutStrategyNotSet (22) | A Rollout with neither canary nor blueGreen gets an InvalidSpec patch that names the missing field, and the sync returns an error. | A, P, R | nothing | getRolloutValidationErrors (607-609 [gap]), createInvalidRolloutCondition | no | SCENARIO SC-C2 |
| K24 | :2760 TestSyncHandlerStaleCacheGuard (16) | When the controller has written a newer version than the cache holds, the sync returns `StaleCacheError` and does nothing. | R | a cache older than the last write | syncHandler (ctl.go:408-410 only this test; in the e2e profile) | executed; cannot be asserted from outside | DROP: the decision is tested without a clientset in `utils/resourceversion/tracker_test.go:39`. What goes is the one call |
| K25 | :2777 TestRun (14) | `Run` returns after a second. No assertion. 1.1 s [ran]. | none | nothing | Run (ctl.go:364-387 only this test; in the e2e profile) | every e2e run | DROP |

### `rollout/sync_test.go` (13)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| Y1 | :59 TestReconcileRevisionHistoryLimit (169; 5) | Which old ReplicaSets are deleted: the oldest beyond the limit (default 10); none that still has replicas; none with a deletion timestamp; none within the limit. | A (delete names) | nothing | reconcileRevisionHistoryLimit (sync.go:642-693; 665-666 only this test [gap]) | no: `revisionHistoryLimit` appears in manifests only; no test counts ReplicaSets [ran: grep] | PURE after extraction, G-Y2. A scenario would be new coverage (SC-Y1, optional) |
| Y2 | :229 TestPersistWorkloadRefGeneration (48) | `status.workloadObservedGeneration` follows the workload-generation annotation while the template comes from a workloadRef, and is empty otherwise. Third row cannot fail (C8). | R | nothing | persistRolloutStatus (sync.go:1002-1010; 1005-1007 only this test) | TestWorkloadRef (fn:1264): "1" (:1326), "2" after the Deployment changes (:1348), "" after switching to an inline template (:1415) | COVERED; or PURE G-Y3 |
| Y3 | :282 TestPersistRolloutStatusDurationMetricEmittedAfterPatch (58; 2) | The duration metric of a completed rollout is not emitted when the status patch fails, and once when it succeeds. | R (metric mock) | injected error on `patch rollouts`; metric mock | persistRolloutStatus (1049-1052 only this test), emitPendingRolloutDuration | no | PURE after a seam (the patch as a function). A cluster version is in "Not determined" |
| Y4 | :341 TestPingPongCanaryPromoteStable (22) | Promoting with ping-pong flips `stablePingPong` from ping to pong. | R | nothing | promoteStable (sync.go:1339-1341 only this test) | TestALBPingPongUpdate (aws:71): the weights of ping and pong go 100/0 → 0/100 → 100/0 over two promotions | COVERED; or PURE once the recorder is not needed |
| Y5 | :365 TestCanaryPromoteFull (57) | With `promoteFull`, steps and background analysis are skipped: the new ReplicaSet is created at 0, scaled to 10, the step index set to the end, `promoteFull` cleared. | A, P | nothing | shouldFullPromote, promoteStable; no block of its own | TestCanaryPromoteFull (fn:116): full promotion at a pause, during analysis and after an abort ends Healthy with no new AnalysisRun | COVERED (the cleared flag is not read there) |
| Y6 | :424 TestBlueGreenPromoteFull (51) | With `promoteFull`, the active Service is switched and stable set in one sync, although auto-promotion is off and both analyses are configured. | A, P | nothing | isBlueGreenFastTracked (bluegreen.go:83-85), shouldFullPromote (1295-1297), promoteStable (1349-1351): only this test, all in the e2e profile | TestBlueGreenPromoteFull (fn:188): Healthy, one AnalysisRun | COVERED |
| Y7 | :477 TestSendStateChangeEvents (54) | `RolloutPaused` when pause conditions appear, `RolloutResumed` when they go, nothing when they go because of an abort. | E | nothing | sendStateChangeEvents | TestRolloutAbortRetryPromote (fn:35, exact list at :87-109): Paused, then Aborted with no Resumed in between, later Paused and Resumed | COVERED; or PURE if the function returned the event |
| Y8 | :533 TestRollbackWindow (96) | Whether a rollback is inside the window: counts the revisions between, leaves Experiment ReplicaSets out. | R | nothing | isRollbackWithinWindow (1227-1228 only this test [gap]; 1241, 1244 only this test) | TestRollbackAnalysisWithinWindow / …OutsideWindow (`rollback_window_test.go:21, :79`) show the effect | PURE (is) |
| Y9 | :630 Test_shouldFullPromote (57) | A rollback within the window promotes at once, for canary and blue-green. | R | nothing | shouldFullPromote (1269-1271, 1299-1301 only this test) | as Y8 | PURE (is) |
| Y10 | :688 TestShouldFullPromoteWithReplicaProgressThreshold (104; 3) | With a threshold of 90 %, 9 of 10 available promotes and 8 does not; without a threshold 9 does not. | R | nothing | shouldFullPromote | no [ran: grep] | PURE (is) |
| Y11 | :796 TestShouldFullPromoteCanaryAvailableVsDesired (67; 3) | Promotion waits while the canary has fewer available pods than desired, and goes ahead with as many or more. | R | nothing | shouldFullPromote | no | PURE (is) |
| Y12 | :864 TestScaleDownDeploymentOnSuccess (24) | With `scaleDown: onsuccess`, promoting revision 1 of a Healthy Rollout scales the referenced Deployment to 0; a missing Deployment is an error. | P, R | a workloadRef Deployment that does not exist while the Rollout is Healthy; by reading the resolver would fail first | promoteStable (1362-1367 only this test) | TestScaleDownOnSuccess (fn:1473): Deployment at 0; TestScaleDownOnSuccessUpdateConflict (flt:106): retried after conflicts | COVERED |
| Y13 | :893 TestIsScalingEventMissMatchedDesiredOldReplicas (59) | A stale desired-replicas annotation on a ReplicaSet that is neither new nor stable does not count as a scaling event: the full reconcile runs and `replicas`/`readyReplicas` are written. | A, P | nothing (a middle ReplicaSet of stacked updates) | isScalingEvent (sync.go:321-341) | no | PURE after extraction, G-Y4 |

### `rollout/service_test.go` (11)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| V1 | :54 TestGetPreviewAndActiveServices (53; 4) | Both Services are found; a missing preview or active Service is an error. The fourth subtest, "Invalid Spec: No Active Svc", passes on an unrelated error (C2, B1). | R | — | getPreviewAndActiveServices; createDesiredReplicaSet (sync.go:199-206 only this test, by accident; 204-206 [gap]) | no | PURE after extraction, G-K4 (Service rows) |
| V2 | :108 TestActiveServiceNotFound (28) | A blue-green Rollout whose active Service does not exist: InvalidSpec with the full message, phase Degraded, and the sync returns an error. | A, P, R | nothing | getReferencedService (ctl.go:809-812 [gap]), createInvalidRolloutCondition | no | SCENARIO SC-C2 |
| V3 | :137 TestPreviewServiceNotFound (28) | The same for the preview Service. | A, P, R | nothing | as V2 | no | SCENARIO SC-C2 |
| V4 | :235 TestBlueGreenAWSVerifyTargetGroupsNotYetReady (82) | After the active switch, while the target group lacks one of the endpoints, stable is not set; the message becomes "waiting for post-promotion verification to complete"; event `TargetGroupUnverified`. | A, P, E | the process-wide verify flag; a mocked AWS ELBv2 API; a TargetGroupBinding object | awsVerifyTargetGroups, shouldFullPromote (sync.go:1291-1294 only this test [gap]) | no, and not reachable on the e2e cluster (see the harness notes) | PURE after extraction, G-V1 |
| V5 | :320 TestBlueGreenAWSVerifyTargetGroupsReady (96) | With all endpoints registered, stable is set, phase Healthy, duration finished as Promoted, events `TargetGroupVerified` and `RolloutCompleted`, one duration metric. | A, P, E | as V4 | awsVerifyTargetGroups, promoteStable | no | PURE after extraction, G-V1 |
| V6 | :419 TestCanaryAWSVerifyTargetGroupsNotYetReady (103) | A fully promoted ALB canary does not annotate or scale down the old ReplicaSet while the stable target group is unverified. | A (absence of a ReplicaSet patch), E | as V4 | canProceedWithScaleDownAnnotation, scaleDownOldReplicaSetsForCanary (canary.go:118-120 only this test [gap]) | no | PURE after extraction, G-V1 |
| V7 | :525 TestCanaryAWSVerifyTargetGroupsReady (105) | Once verified, the old ReplicaSet gets its scale-down deadline, 30 s ahead. | A, P, E | as V4 | as V6, addScaleDownDelay | no | PURE after extraction, G-V1 |
| V8 | :633 TestCanaryAWSVerifyTargetGroupsSkip (62) | When every old ReplicaSet already has a deadline, nothing is verified: no API call, no event. | A (absence), E (absence) | the flag | canProceedWithScaleDownAnnotation (canary.go:206-213 only this test) | no | PURE after extraction, G-V1 |
| V9 | :697 TestShouldVerifyTargetGroups (66; 7) | When verification applies: ALB canary only once fully promoted; blue-green only between the active switch and stable, and not once post-promotion analysis has started. | R | the process-wide flag | shouldVerifyTargetGroup (svc.go:195-222 only this test [gap]) | no | PURE (is); pass the flag in to make it independent of a global |
| V10 | :766 TestDelayCanaryStableServiceLabelInjection (66) | Services not yet managed by the Rollout get the hash selector only when the ReplicaSet is fully available: not at 0 of 3, not at 1 of 3, yes at 3 of 3. | P (selector of the Service object in memory) | nothing; `MarkPodsReady` gives the three states | ensureSVCTargets (svc.go:300-341) | no. TestCanaryDynamicStableScale (can:636) and others read selectors after the fact | SCENARIO SC-V1; or PURE G-V2 |
| V11 | :835 TestDelayCanaryStableServiceDelayOnAdoptedService (55; 2) | Services already managed are switched as soon as one pod is available, and not at zero. | P | nothing | ensureSVCTargets (330-333 only this test) | no | SCENARIO SC-V1; or PURE G-V2 |

### `rollout/ephemeralmetadata_test.go` (10)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| E1 | :28 TestSyncCanaryEphemeralMetadataInitialRevision (33) | The first ReplicaSet of a canary Rollout is created with the stable metadata. | A, P | nothing | createDesiredReplicaSet (sync.go:170-190) | TestCanaryEphemeralMetadata (can:297; :378 "all pods have stable metadata") | COVERED |
| E2 | :64 TestSyncBlueGreenEphemeralMetadataInitialRevision (38) | The same with the active metadata. | A, P | nothing | as E1 | TestEphemeralMetadata (bg:22; :117) | COVERED |
| E3 | :106 TestSyncCanaryEphemeralMetadataSecondRevision (73) | The second ReplicaSet is created with the canary metadata; the first gets the stable metadata and so do its pods. | A, P | nothing | reconcileEphemeralMetadata, syncEphemeralMetadata | TestCanaryEphemeralMetadata (:384-385), on the pods | COVERED |
| E4 | :183 TestSyncBlueGreenEphemeralMetadataSecondRevision (80) | The same with preview and active. | A, P | nothing | as E3; createDesiredReplicaSet (sync.go:177-179 only this test) | TestEphemeralMetadata (:123-124) | COVERED |
| E5 | :264 TestReconcileEphemeralMetadata (44) | With empty metadata and ReplicaSets without pods, `reconcileEphemeralMetadata` returns no error, in the steady and the updating state. | R (no error) | nothing | reconcileEphemeralMetadata (eph.go:87-89 only this test) | — | DROP (C4); what it alone executes is a row of G-E1 |
| E6 | :311 TestSyncCanaryEphemeralMetadataReplicaSetAlreadyPatched (69) | When the ReplicaSet already has the metadata, it is not written again, a pod that has it is left alone and a pod that lacks it is updated. | A, P | a pod with the wrong label under a ReplicaSet with the right one; a test can make it | syncEphemeralMetadata, updatePodMetadataWithRetry | no | SCENARIO SC-E1 |
| E7 | :383 TestSyncBlueGreenEphemeralMetadataReplicaSetAlreadyPatched (75) | The same for blue-green. | A, P | as E6 | as E6 | no | SCENARIO SC-E1 |
| E8 | :461 TestSyncEphemeralMetadata (108) | A pod update that fails with a conflict is tried again with the pod re-read; the pod ends up labelled; two attempts. | R, P | injected conflict on `update pods` | updatePodMetadataWithRetry (eph.go:150-153, 168, 175-184 only this test [gap]) | no | SCENARIO SC-E1 (fault, `Hits` 1) |
| E9 | :570 TestReconcileEphemeralMetadataSkipsWhenNotConfigured (43) | Without ephemeral metadata in the spec, pods are not listed. | A (absence of `list pods`) | a reactor; a read cannot be seen on a cluster | hasEphemeralMetadataConfigured (eph.go:28-36), eph.go:50-52 | — | PURE: the function exists, G-E1 |
| E10 | :614 TestSyncEphemeralMetadataSkipsPodListOnZeroReplicaRS (44) | For a ReplicaSet scaled to 0, pods are not listed. | A (absence) | as E9 | isZeroReplicaReplicaSet (eph.go:38-46), eph.go:118-120 | — | PURE: the function exists, G-E1 |

### `rollout/replicaset_test.go` (9)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| R1 | :47 TestGetReplicaSetsForRollouts (87; 5) | Which ReplicaSets belong to a Rollout: its own; an orphan that matches the selector (adopted); not another Rollout's; not one with other labels. Only the names of the result are compared. | R | nothing | getReplicaSetsForRollouts (rs.go:74-108); the error branches 91-95 and 101 are executed by no test | no | SCENARIO SC-C4 |
| R2 | :139 TestGetReplicaSetsForRollouts_ReturnsCopy (23) | The ReplicaSets handed out are copies, not the objects in the informer cache. | R (pointer) | an informer cache | rs.go:103-106 | cannot be seen from outside | DROP, or keep with a hand-written lister: a decision |
| R3 | :163 TestReconcileNewReplicaSet (186; 7) | What happens to the new ReplicaSet: scaled to the Rollout's size; after an abort with a delay, to 0 once the deadline has passed, held before it, annotated with a deadline when it has none; a failed patch is an error. | R, A, P | a frozen clock for the deadlines; injected error on `patch replicasets` | reconcileNewReplicaSet (rs.go:185-188 only this test; 203-205 only this test [gap]), addScaleDownDelay (67-69), syncNewRSReplicasAnnotation (140-142) | partly: TestCanaryScaleDownOnAbort (can:566), TestCanaryUnScaleDownOnAbort (can:621), TestBlueGreenScaleDownOnAbort (fn:990), TestCanaryDynamicStableScaleAbortScaleDownDelay (can:688: no deadline until stable is fully available, pods kept, then 0) | PURE after extraction, G-R1 |
| R4 | :355 TestReconcileNewReplicaSetAbortDelaySyncsReplicasAnnotation (71; 2) | While an aborted ReplicaSet is held at its size, its desired-replicas annotation is still set to the Rollout's new size, before and after the deadline is added. | R, P | nothing | syncNewRSReplicasAnnotation, reconcileNewReplicaSet | no | PURE after extraction, G-R1 |
| R5 | :433 TestAbortScaleDownDelayDoesNotWedgeScalingEvent (52) | The same through one whole sync of an aborted traffic-routed canary whose size was changed: annotation updated, size kept, deadline added, status patched. | A, P | the traffic-routing mock | syncReplicasOnly, reconcileCanaryReplicaSets | no (no e2e test changes `replicas` during an abort delay) | SCENARIO SC-R1 |
| R6 | :486 TestReconcileOldReplicaSet (90; 3) | With `scaleDownDelayRevisionLimit: 0`, an old blue-green ReplicaSet with pods is scaled down and one without is not. Only a boolean is read (C6). | R | nothing | reconcileOtherReplicaSets, scaleDownOldReplicaSetsForBlueGreen, scaleDownDelayHelper | TestBlueGreenScaleDownDelay (fn:845): revisions beyond the limit have 0 pods, the others keep theirs (:897-915) | COVERED |
| R7 | :577 TestIsReplicaSetReferenced (178; 13) | A ReplicaSet counts as referenced when its hash is the stable, current, active or preview hash of the status, one of the traffic weights' hashes, or in the selector of one of the Rollout's Services; a Service that is missing does not count. | R | a Service lister | isReplicaSetReferenced (rs.go:389-444; 425-428 only this test [gap]; 432-434 only this test); the "other error" branch at 430 is executed by no test | no | PURE after extraction, G-R2 |
| R8 | :756 TestIsReplicaSetReferencedByIstioDestinationRule (223; 10) | …or when a subset of the Rollout's DestinationRule carries the hash; not without Istio, without a rule, with a missing rule, without subsets or labels. | R | a DestinationRule lister | isReplicaSetReferencedByIstioDestinationRule (rs.go:474-503, most blocks only this test, five [gap]), subsetReferencesHash, getIstioDestinationRuleSpec | no test reads this. TestIstioSubsetSplit (`istio_test.go:172`) runs the subset setup | PURE after extraction, G-R2 |
| R9 | :980 TestScaleDownProgressively (83; 4) | With `scaleDown: progressively` at revision 1: the Deployment is set to `replicas − readyReplicas` while the Rollout is not Healthy, to 0 when Healthy, and left alone at revision 2. | P | nothing | reconcileNewReplicaSet (rs.go:220-240 only this test; in the e2e profile) | partly: TestScaleDownProgressively (fn:1529) and …Completed (fn:1587) assert the final 0 and that it stays 0 | PURE after extraction, G-R3 |

### `rollout/restart_test.go` (7)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| T1 | :89 TestRestartCheckEnqueueRollout (61; 4) | A `restartAt` in the future is queued for that time only when it falls before the next resync; never without one or in the past. | Q (stub) | nothing | checkEnqueueRollout (rst.go:43-56; 49-55 only this test [gap]) | no | PURE (is) |
| T2 | :151 TestRestartReconcile (118; 6) | Nothing to do when already restarted; with no pods, `restartedAt` is set; a pod older than `restartAt` is evicted; an eviction error is returned; pods created at or after `restartAt` are left and `restartedAt` is set. | R, A | injected error on eviction | Reconcile (rst.go:63-138; 123 only this test [gap]) | partly: TestRolloutRestart (fn:241) | PURE after extraction, G-T1; the eviction error could join SC-T1 |
| T3 | :270 TestRestartReplicaSetPod (64; 4) | Pods with other labels are not found; a list error is returned and `restartedAt` stays unset. | R, A | injected error on `list pods` | Reconcile (74-76 only this test [gap]), getRolloutPods (159-161 only this test [gap]) | no | PURE after extraction, G-T1 |
| T4 | :336 TestRestartDoNotDeleteOtherPods (27) | Pods that match the selector but belong to a ReplicaSet that is not the Rollout's are not evicted. | R, A | nothing | getRolloutPods (162-174) | no | PURE after extraction, G-T1 |
| T5 | :364 TestRestartSortReplicaSetsByPriority (72; 7) | Order of restart: stable, then new, then by age. | R | nothing | SortReplicaSetsByPriority (rst.go:188-242, seven blocks only this test [gap]) | — | PURE (is) |
| T6 | :437 TestRestartMaxUnavailable (215; 7) | How many pods are evicted at once: up to `maxUnavailable`, at least one, fewer when pods are already unavailable, none at minimum availability; a requeue while pods remain. | R, A, Q | nothing | Reconcile (101-102 only this test), maxInt | partly: TestRolloutRestart (fn:241): with `maxUnavailable: 75%` of 4, one pod stays available after the restart | PURE after extraction, G-T1 |
| T7 | :653 TestRestartRespectPodDisruptionBudget (27) | An eviction refused with 429 is not an error; nothing is counted as restarted and the Rollout is queued again. | R, Q | a reactor; a real PodDisruptionBudget does the same | Reconcile (117-121 only this test; in the e2e profile) | TestRolloutPDBRestart (fn:292): with a budget all 4 stay available; after it is deleted the pods are restarted on the 30 s retry | COVERED |

### `rollout/templateref_test.go` (12)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| W1 | :79 TestResolve_NotSupportedGroup (24) | A workloadRef of an unsupported kind is an error. The text is not read. | R | nothing | Resolve (tref.go:142-144 only this test [gap]) | no | PURE after extraction, G-W1 |
| W2 | :104 TestResolve_NotSupportedKind (34) | When discovery does not list Deployments under apps/v1, resolving is NotFound. | R | a discovery answer no real cluster gives | newInformerForGVK (202-204 only this test [gap]) | — | DROP, or keep with the discovery fake: a decision |
| W3 | :139 TestResolve_UnknownAPIResource (25) | When discovery has no apps/v1 at all, the discovery error is returned. | R | as W2 | newInformerForGVK (192-194 only this test [gap]) | — | DROP, as W2 |
| W4 | :165 TestResolve_RefDoesNotExists (25) | A referenced Deployment that does not exist is NotFound. | R | nothing | Resolve (151-153 only this test) | TestWorkloadRef (fn:1296-1301): Degraded, Service untouched | COVERED |
| W5 | :191 TestResolve_DeploymentRef (43) | Template and selector are taken from the Deployment. | R | nothing | Resolve (169-174 only this test) | TestWorkloadRef (:1324-1333 Healthy with the Deployment's pods; :1386 the resolved template is not saved) | COVERED; also a row of G-W1 |
| W6 | :235 TestResolve_ReplicaSetRef (41) | The template is taken from a ReplicaSet. | R | nothing | Resolve | no (every e2e workloadRef is a Deployment [ran: grep]) | PURE after extraction, G-W1 |
| W7 | :277 TestResolveRefDeployment_PodTemplate (39) | The template is taken from a PodTemplate. | R | nothing | Resolve | no | PURE after extraction, G-W1 |
| W8 | :317 TestRequeueReferencedRollouts (82) | When the referenced Deployment changes, the Rollout's workload-generation annotation is patched to the new generation. 1.2 s [ran]. | P (read back from the fake) | nothing | updateRolloutsReferenceAnnotation (tref.go:228-280, ten blocks only this test; in the e2e profile) | TestWorkloadRef (:1335-1353): a Deployment change makes the Rollout Degraded and `workloadObservedGeneration` "2" | COVERED |
| W9 | :400 TestRequeueReferencedRollouts_InvalidMeta (8) | Calling the handler with nil does not panic. No assertion. | none | nothing | tref.go:230-232 only this test [gap] | — | DROP |
| W10 | :409 TestResolveNotRef (14) | A Rollout without workloadRef is left as it is. | R | nothing | Resolve (128-131 only this test; in the e2e profile) | every e2e Rollout without a workloadRef executes it | PURE after extraction, G-W1 |
| W11 | :424 TestRemashalMapFails (4) | `remarshalMap` into a non-pointer is an error. | R | nothing | remarshalMap | — | PURE (is); it tests `encoding/json` |
| W12 | :429 TestResolve_WorkloadWithTemplate (48) | A workloadRef together with a template is refused: "template must be empty for workload reference rollout". | R | nothing | Resolve (135-137 only this test) | TestWorkloadRefTemplate (fn:1209): Degraded with that text in the condition | COVERED |

### `rollout/stages_test.go` (4) and `rollout/scale_utils_test.go` (1)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| G1 | :19 TestCanaryStageTableMatchesLegacyOrder (22) | The canary stages are these 13 in this order. | R | nothing | `canaryStages` (no block) | — | PURE (is) |
| G2 | :44 TestBlueGreenStageTableMatchesLegacyOrder (18) | The blue-green stages are these 9 in this order. | R | nothing | `blueGreenStages` | — | PURE (is) |
| G3 | :66 TestStageErrorEndsPassWithoutStatusSync (37; 2) | A stage error stops the later stages, is returned, and skips the status sync; a normal stop does not skip it. | R | nothing (it swaps the package variable `canaryStages`) | rolloutCanary, runStages (stg.go:75-89) | — | PURE (is) |
| G4 | :108 TestCanaryStageSyncFailurePreservesNewRS (40) | When updating the ReplicaSet fails in either of the two sync stages, the stage ends the pass without a status sync and the context keeps its new ReplicaSet. | R | injected error on `update replicasets`; the stage functions called directly (B5) | canaryStageSyncRevisionOnChange (stg.go:96-104), canaryStageSyncReplicaSets (111-118): only this test, [gap]; syncReplicaSetRevision (sync.go:87-89), updateReplicaSet (ctl.go:1016-1018) only this test | no, and by reading not reachable in a real pass (B5) | PURE after a seam (the ReplicaSet sync as a function the stage receives), G-G1 |
| U1 | scale_utils_test.go:128 TestScaleDeployment (56; 5 rows, no subtests) | The referenced Deployment is scaled to the target; a negative target means 0; no update when already there; a missing Deployment and a failed update are errors. | P, R | injected error on `update deployments` | scaleDeployment (`scale_utils.go:9-36`; 19-21 only this test [gap]; 24-26, 31-34 only this test) | TestScaleDownOnSuccess (fn:1473) for 0; TestScaleDownOnSuccessUpdateConflict (flt:106) for the failed update, which is retried; TestNeverScaleDown (fn:1780) | COVERED; the clamp is a row of G-R3 |

### `rollout/pause_test.go` (14) and `rollout/stepplugin_test.go` (9)

- **pause_test.go: confirmed, no fake at all.** All 14 tests call methods of a `pauseContext` literal or `requiresManualAction` with values; no clientset, informer, lister, recorder or fixture [read: the whole file; imports at `:3-14`]. PURE as they are.
- **stepplugin_test.go: no fake clientset, informer or lister of its own, with one exception to decide on.**
  - Every `rolloutContext` it builds (7 construction sites) carries `record.NewFakeEventRecorder()`, which has a `k8sfake.NewSimpleClientset()` inside (fact 12).
  - No test reads events or actions [ran: grep for `Events()`, `Actions()`].
  - The plugin itself is a mockery mock of the `Resolver` and `StepPlugin` interfaces (`rollout/steps/plugin/mocks`), not a Kubernetes fake.
  - A recorder is needed because `stepplugin.go:149, :171, :173` record events.

## 3. Groups

### Scenario groups

**SC-C1, a Rollout that is being deleted is left alone** (K9).
- Create: a Healthy canary Rollout with the finalizer `e2e.argoproj.io/hold` (as `experiment_controller_test.go:508-529` does for an Experiment).
- Do: delete it; wait for the deletion timestamp; take `len(ControllerWrites())`; change the image and the replica count.
- Assert: `ExpectNoControllerWritesSince(count, 5s)`; still one ReplicaSet at its old size; `ControllerLog` has "No reconciliation as rollout marked for deletion", so the absence is not that of a controller that did not look.
- Then remove the finalizer.
- Cannot show: that the check comes before validation (K9's Rollout is also invalid). A second Rollout without a strategy and with the finalizer would: no InvalidSpec condition appears after the delete.

**SC-C2, an invalid spec is said in the status, follows its reason, and goes away** (K6, K13, K23, V2, V3; rows for K7, K15, K17).
- Create: one Rollout per row, `replicas: 0`.
- Rows: active Service missing; preview Service missing; AnalysisTemplate missing for pre-promotion, post-promotion, background and step; ClusterAnalysisTemplate missing; ALB Ingress missing; no strategy; no selector.
- Assert per row:
  - an `InvalidSpec` condition whose message is exactly the unit test's string (`The Rollout "<name>" is invalid: <field path>: Invalid value: …`);
  - `status.phase` Degraded and `status.message` `InvalidSpec: …`;
  - no ReplicaSet;
  - after the condition is there, `ExpectNoControllerWritesSince`: the retries do not rewrite it (`ctl.go:627-642`).
- For one row (K6), change the spec so that it is invalid for another reason: the message changes, with one more status patch.
- For one row, create the missing object: the condition goes and the Rollout is Healthy (TestFixInvalidSpec does this last step already).
- No fault.
- Cannot show: that the sync returns an error for these and none for K7. `ControllerLog` shows it ("syncHandler error").

**SC-C3, a failed status write on the first sync is retried** (K5).
- Do: `FailControllerCalls(Fault{update, rollouts, Subresource: status, 409, Times: 1})` before the Rollout is created.
- Assert: the Rollout becomes Healthy; `Hits() == 1`; exactly one ReplicaSet (the retry finds the one the failed pass created); `ControllerLog` has a line with "newRolloutContext returned nil" at warn level.
- A second Rollout with status 500: the same line at error level.

**SC-C4, a ReplicaSet the controller did not name is taken over, others are left** (K10, K11, R1, part of K2).
- Create first:
  - (a) a ReplicaSet `<rollout>-fakepodhash` with the label and selector `rollouts-pod-template-hash: fakepodhash`, the Rollout's labels and pod template, no owner;
  - (b) a ReplicaSet with the Rollout's labels and an owner reference (controller: true) to another object;
  - (c) a ReplicaSet with other labels.
- Then create the Rollout, canary in one test and blue-green in another.
- Assert:
  - Healthy; `status.currentPodHash == fakepodhash`;
  - (a) has a controller reference to the Rollout;
  - `ControllerWrites` has no `create replicasets`;
  - (b) and (c) keep their owner references and sizes.
- Rests on, by reading: `FindNewReplicaSet` comparing templates after defaulting, which is what K10/K11 imitate with `SetObjectDefaults_PodTemplate`. Not tried.
- Cannot show: the `FoundNewRS` reason of K2 (transient); that the Rollout is re-read from the API before adopting (`rs.go:88-97`).

**SC-C5, `spec.replicas` is written** (K4). One assertion in TestHealthyRolloutControllerQuiet (flt:81, `functional/rollout-basic.yaml` has no `replicas`): `r.Spec.Replicas != nil && *r.Spec.Replicas == 1`.

**SC-C6, blue-green to canary without a template change** (K12).
- Create: a Healthy blue-green Rollout, two replicas.
- Do: patch the strategy to canary with `setWeight: 50` and `pause: {}`; nothing else.
- Assert:
  - never Paused: `WaitForUnchanged` on phase Healthy for a few seconds;
  - `status.currentStepIndex == 2`;
  - `status.blueGreen.activeSelector` empty;
  - `status.selector` the plain selector;
  - no `create replicasets` among the writes after the patch; pods unchanged.
- Cannot show: that no duration metric is emitted (the metric mock of K12).

**SC-E1, ephemeral metadata is put back on a pod** (E6, E7, E8).
- Create: a canary Rollout with `stableMetadata` `role: stable`, two replicas, Healthy; the same as blue-green with `activeMetadata` in a second test.
- Do:
  - change `role` on one pod to `canary`;
  - `FailControllerCalls(Fault{update, pods, 409, Times: 1})`;
  - take the write count;
  - annotate the Rollout, since nothing else makes it reconcile (the controller has no pod handler, `ctl.go:245-338`).
- Assert:
  - the pod has `role: stable` again;
  - `Hits() == 1`;
  - among the writes since the count: no `update replicasets`, and `update pods` only for that pod.
- Cannot show: the back-off between attempts.

**SC-R1, a size change during an abort delay does not stall the rollout** (R5; rows of R3, R4).
- Create: `functional/canary-scaledownonabort.yaml` with `abortScaleDownDelaySeconds: 20`.
- Do: update; Paused; abort; Degraded; then `ScaleRollout` to another size.
- Assert within a few seconds:
  - the canary ReplicaSet's `rollout.argoproj.io/desired-replicas` is the new size;
  - its `spec.replicas` is unchanged;
  - it has a scale-down deadline;
  - the stable ReplicaSet has the new size.
- After the deadline: the canary is at 0, which TestCanaryScaleDownOnAbort already has.
- Cannot show: the requeue for the remaining time (`rs.go:176-183`).

**SC-V1, Services are not pointed at pods that are not ready** (V10, V11).
- Create: a canary Rollout with `canaryService` and `stableService`, no traffic routing, three replicas with a readiness gate (as `functional/canary-dynamic-stable-scale.yaml`); the Services without hash and without the managed-by annotation.
- Assert:
  - with no pod ready, after `WaitForControllerQuiet`: neither Service has the hash;
  - `MarkPodsReady("1", 1)`: still neither;
  - `MarkPodsReady("1", 2)` more: both have the hash and the annotation;
  - update to revision 2: the canary Service keeps the old hash while no revision-2 pod is ready, and has the new one once one is.
- No fault.

**SC-T1 (optional), restart at a set time and through an eviction error** (T1 "before next resync", T2 "Fails to delete Pod").
- A Healthy Rollout; set `spec.restartAt` to now + 8 s: no pod is replaced before, all after, and `status.restartedAt` equals it.
- With `Fault{create, pods, Subresource: eviction, 500, Times: 1}`: the restart still completes and `Hits() == 1`.

**SC-Y1 (optional), the revision history limit** (new coverage for Y1). `revisionHistoryLimit: 1`, three updates; in the end the two newest ReplicaSets exist and the older ones are gone.

### Pure groups

- **G-K1, when to look at a stuck Rollout again** (K3). `stuckRequeueAfter(rollout, newStatus, now) time.Duration` = `sync.go:1084-1114` without the two enqueue calls. Rows: K3's six, with `now` given.
- **G-K2, equivalent templates hash alike** (K8). `remarshalRollout` then `hash.ComputePodTemplateHash`; both exist. Rows: the two spellings; the pinned name if it is wanted.
- **G-K3, the status a pass starts from** (K14). `initialStatus(status) RolloutStatus` = `ctl.go:531-540`. Row: change the result's ALB entries, the input is unchanged.
- **G-K4, what a Rollout refers to** (K13, K15–K22, V1).
  - The lookups of `ctl.go:766-997` with their sources as parameters: getters for Service, AnalysisTemplate, ClusterAnalysisTemplate, Ingress (the 4-method `IngressWrapper`, `ctl.go:164-169`, can be written by hand) and the two dynamic GETs.
  - Rows that exist: the four analysis field paths; cluster template missing/present; nested templates at two levels; ALB single missing/present; Service missing.
  - Rows the names promise and nothing executes (B3): nginx single missing; ALB and nginx multi with the first or the second missing; App Mesh without virtual service, with a missing virtual service, with a missing router; Ambassador with no mapping and with a missing one.
- **G-Y2, which ReplicaSets the history limit removes** (Y1). `replicaSetsToClean(oldRSs, limit) []*ReplicaSet` = `sync.go:644-667`. Rows: Y1's five.
- **G-Y3, the observed workload generation** (Y2, if not COVERED). `sync.go:1002-1010` as a function of the Rollout and the current value. Rows: Y2's three, the third starting from "1".
- **G-Y4, is this a scaling event** (Y13). `sync.go:331-340` as `scalingEvent(specReplicas, newRS, stableRS) bool`. Rows: stale annotation on new; on stable; on neither (Y13); scaled-to-zero ReplicaSets ignored.
- **G-V1, target group verification** (V4–V8, V9).
  - (a) `shouldVerifyTargetGroup` exists (V9's seven rows).
  - (b) `shouldFullPromote` on a context literal with `targetsVerified` false/true (V4, V5), together with `rolloututil.CalculateRolloutPhase` for the message.
  - (c) the first half of `canProceedWithScaleDownAnnotation` (`canary.go:197-213`) as `needsTargetGroupVerification(rollout, oldRSs) bool` (V8 false; V6, V7 true).
  - Not kept: the events, the Endpoints GET and the AWS call of `awsVerifyTargetGroups` (`svc.go:133-185`); `utils/aws` has its own tests of the comparison (`TestVerifyTargetGroupBinding`).
- **G-V2, switch a Service or wait** (V10, V11, if not SC-V1). `svc.go:308-334` as a function of the Service, the ReplicaSet and the flag. Rows: unmanaged at 0, partial, full; managed at 0 and partial; already pointing there.
- **G-R1, what to do with the new ReplicaSet after an abort** (R3, R4). `rs.go:160-210` as a function of the Rollout, the two ReplicaSets, now and the resync period, returning: scale to N or hold; add a deadline or not; sync the annotation or not; requeue after. Rows: R3's seven (the last becomes "add a deadline"), R4's two.
- **G-R2, is a ReplicaSet still referenced** (R7, R8). `rs.go:389-444` with the Service hashes and the DestinationRule's subsets passed in; `subsetReferencesHash` and `getIstioDestinationRuleSpec` exist. Rows: R7's 13 and R8's 10.
- **G-R3, the size of a migrated Deployment** (R9, U1's clamp). `rs.go:220-245` plus `scale_utils.go:18-26` as a function of spec replicas, ready replicas, phase, revision, old and new size and the Deployment's size, returning the target or "leave". Rows: R9's four; negative becomes 0; already there.
- **G-T1, which pods to restart now** (T2, T3, T4, T6). `rst.go:79-128` without the eviction call, plus the filter of `getRolloutPods` (`:162-174`): a function of the Rollout, the sorted ReplicaSets, the pods and now, returning the pods to evict and how many still need it. Rows: the subtests of T2, T4 and T6, and T3's first three. T3's list error stays behind.
- **G-W1, a pod template from a workload** (W1, W5, W6, W7, W10). `tref.go:128-144` and `:159-186` as a function of the Rollout and the unstructured workload. Rows: no ref; template not empty; unsupported kind (with its text); Deployment (template, selector, generation annotation); ReplicaSet; PodTemplate (no selector).
- **G-E1, which metadata goes where** (E5, E9, E10). `hasEphemeralMetadataConfigured` and `isZeroReplicaReplicaSet` exist; `eph.go:54-93` as a plan function returning (ReplicaSet, metadata) pairs. Rows: not configured gives nothing; steady state; updating; other ReplicaSets get nil.
- **G-G1, the stage runner** (G1–G4). G1–G3 as they are. For G4 the stage needs the ReplicaSet sync as a function it is given.

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **A blue-green Rollout with `activeService: ""` and a preview Service is not reported as invalid.**
   - The CRD requires the key, not a value (`blueGreen.required: [activeService]`, type string, no minimum length [read]).
   - `ValidateRolloutStrategyBlueGreen` only refuses an active Service equal to the preview Service (`pkg/apis/rollouts/validation/validation.go:222-234`).
   - `getReferencedService("")` skips the lookup (`ctl.go:806-818`).
   - With a ReplicaSet in place: the sync returns `service "" not found`, makes no API call, sets no InvalidSpec condition and no phase. With a pending size change it returns nil and also does nothing, because `syncReplicasOnly` drops that error (`sync.go:284-287`, executed by no test) [probe P-B1].
   - By reading, on a cluster such a Rollout never gets a status and is retried with back-off for ever.
2. **An invalid spec is a sync error, except for an unresolvable workloadRef.**
   - `newRolloutContext` returns `(nil, field error)` for validation errors (`ctl.go:573-583`); `syncHandler` logs it at error level and returns it (`:432-438`).
   - The branch that requeues after 20 s and returns nil, with the comment about InvalidSpec (`:441-448`), is reached only for the workloadRef case, where the context is not nil [read].
   - [probe P-C1]: nil context with `*field.Error` in K6, K13, K23, V2, V3; a non-nil one in K7. K6, K23, V2, V3 use `runExpectError`; K7 uses `run`.
   - By reading, an invalid Rollout is retried through the rate limiter (1 ms to 10 s, `utils/queue`) for ever, each time with a "syncHandler error" line and an error count. TestFixInvalidSpec recovers through exactly that retry, since nothing else enqueues the Rollout when a template appears (`ctl.go:245-338`).
   - Which of the two is meant is not for this survey to say.
3. **Lookups that nothing executes** [ran: no unit test, not in the e2e profile].
   - A missing nginx Ingress (`ctl.go:949-951, 957-959`).
   - A missing Ingress of an ALB list (`973-975`).
   - Every App Mesh failure (`715-717, 721-725, 728-732`).
   - Every Ambassador failure (`746-748, 754-758`).
   - Lister errors other than NotFound (`813-815, 891, 994-996`).
   - The subtests named for the first four do not reach them (C1).
4. **Creating the ReplicaSet.**
   - "Already exists and it is ours" (`sync.go:213-216`) is executed by no unit test and is not in the e2e profile.
   - A create error other than AlreadyExists, with its `FailedRSCreate` event and condition (`233-242`), is executed by no test at all.
   - The collision counter (`221-232`) has no unit test; the e2e profile has it executed; no e2e test reads `collisionCount` [ran: grep].
5. **The ReplicaSet sync runs up to three times in one canary pass**: in `isScalingEvent` (`context.go:83`, `sync.go:323`), then in the first two stages (`stg.go:95, :110`). By reading, a write that fails persistently fails in the first of them and the pass ends there, so the error branches of the two stages (`stg.go:96-104, 111-118`, only G4, [gap]) need a write that failed moments after the same write succeeded or was not needed. G4 reaches them by calling the stage functions directly.
6. **Two clocks** (fact 13). `nowFn` is assigned nowhere but at its declaration. K3's "less than a second" and "more than a second" cases depend on the real time between building the table and the call.
7. **Ephemeral metadata.**
   - A pod that is gone when it is updated (`eph.go:168-171`) and retries that run out (`188-189`) are executed by no test at all.
   - A failed ReplicaSet update (`111-114`) has no unit test.
   - After a conflict, a failed re-read is logged and the stale copy is sent again (`176-181`) [read].
8. **Errors of scaling down old ReplicaSets are dropped.** `reconcileOtherReplicaSets` returns `false, nil` when either strategy's scale-down returns an error (`rs.go:292-295, 302-305`), and `scaleDownOldReplicaSetsForCanary` returns nil when the unhealthy-replica clean-up fails (`canary.go:103-106`) [read]. The two blocks in `rs.go` are executed in the e2e run and by no unit test [ran], so such an error did occur on the cluster and was swallowed. By reading the pass goes on to the status sync and nothing asks for a retry.
9. **Asserted by nothing in my files**, although executed: the content of most writes (fact 7); the events of a normal pass, outside V4–V8; the enqueue durations (the fixture drops them, fact 3).

## 5. C. Tests that look wrong or vacuous

1. **Eleven "fail" subtests never reach what they are named for.**
   - Affected: K18 (3), K19 (1), K20 (3), K21 (3), K22 (1).
   - In each, the Rollout has traffic routing and no canary/stable Service, so validation stops at `spec.strategy.stableService: Invalid value: "": Canary service and Stable service must to be set to use Traffic Routing` [probe P-C2].
   - What `newRolloutContext` then returns is `rollouts.argoproj.io "rollout" not found`: the status patch for that condition fails because the Rollout is not in the fake API [probe P-C1].
   - Each asserts only `assert.Error`. The `expectedErr` values of the tables in K18 and K20 are never compared (`:2257-2258`, "TODO: cleanup expectedErr").
2. **V1 "Invalid Spec: No Active Svc" passes on `replicaset.apps "foo-7fc44855c7" not found`** [probe P-C1]. The empty name passes validation (B1). `createDesiredReplicaSet` then gets AlreadyExists, because the first subtest created that ReplicaSet in the shared fake and the cache never saw it, and returns the lister's NotFound (`sync.go:199-206`).
3. **K1's name describes a test that is not there**: the selector is `foo=bar`, and the expectations are those of an ordinary first deploy.
4. **No assertion**: K25 (1.1 s), W9. E5 asserts only "no error" on objects with nothing to do.
5. **K22** is called "will get mappings successfully" and asserts an error; the lines that would look at mappings are commented out (`:2729-2733`).
6. **R6 reads only a boolean.** `expectedOldReplicas`, `readyPodsFromOldRS` and `readyPodsFromNewRS` are set in the table and never compared. "Clean up unhealthy pods" runs the blue-green path, which has no clean-up of unhealthy pods (that is `scaleDownOldReplicaSetsForCanary`), so it is the same case as the one after it.
7. **R3 looks at the wrong fake for absence.** `if scaled || len(fake.Actions()) > 0` (`:329`) reads the argoproj fake, which `reconcileNewReplicaSet` never calls. The rows "deadline not passed" and "add annotation" therefore do not notice the ReplicaSet update or patch the code makes; the patch is asserted only indirectly, by the last row's injected failure.
8. **Y2's third row cannot fail**: `currentObserved` is applied only inside the `if` (`:264-272`), so the row starts from "" and expects "".
9. **U1 carries a mock nothing uses**: the types at `scale_utils_test.go:21-63` and the `kubeClient` field. `scaleDeployment` reads `c.kubeclientset`. The table's `scaleToZero` is never read.
10. **Error texts are not compared**: `assert.Errorf(t, err, expectedErrMsg)` (T2 `:211`) and `assert.Error(t, err, expectedErrMsg)` (T3 `:331`) use the string as the failure message.
11. **The expected actions are placeholders** (fact 7). A wrong object, name, namespace, patch or patch type passes unless the test also reads the action by index.
12. **K2 adopts nothing**: `newReplicaSet` sets the owner reference (`:545`). In `runWithSyncs` tests one expected action is the fixture's own GET (fact 5).
13. **V6, V7, V8 swap the names**: `stableSvc := newService("canary", …)`, `canarySvc := newService("stable", …)` (`:485-486, :590-591, :661-662`). The success subtests of K19 and K20 give an nginx Rollout Ingresses of class `alb`.
14. **K8 pins a hash** that, by its own comment, "will fail on every k8s library upgrade".
15. **W11** tests `encoding/json`.

## 6. Tally (92 tests with rows, by the disposition named first)

| File | Tests | PURE (is / functions exist) | PURE (after extraction) | SCENARIO | COVERED | DROP |
|---|---|---|---|---|---|---|
| controller_test.go | 25 | 1 (K8) | 9 (K3, K14–K21) | 10 (K2, K4, K5, K6, K9–K13, K23) | 2 (K1, K7) | 3 (K22, K24, K25) |
| sync_test.go | 13 | 4 (Y8–Y11) | 3 (Y1, Y3, Y13) | 0 | 6 (Y2, Y4–Y7, Y12) | 0 |
| service_test.go | 11 | 1 (V9) | 6 (V1, V4–V8) | 4 (V2, V3, V10, V11) | 0 | 0 |
| ephemeralmetadata_test.go | 10 | 2 (E9, E10) | 0 | 3 (E6–E8) | 4 (E1–E4) | 1 (E5) |
| replicaset_test.go | 9 | 0 | 5 (R3, R4, R7–R9) | 2 (R1, R5) | 1 (R6) | 1 (R2) |
| restart_test.go | 7 | 2 (T1, T5) | 4 (T2, T3, T4, T6) | 0 | 1 (T7) | 0 |
| templateref_test.go | 12 | 1 (W11) | 4 (W1, W6, W7, W10) | 0 | 4 (W4, W5, W8, W12) | 3 (W2, W3, W9) |
| stages_test.go | 4 | 3 (G1–G3) | 1 (G4) | 0 | 0 | 0 |
| scale_utils_test.go | 1 | 0 | 0 | 0 | 1 (U1) | 0 |
| Total | 92 | 14 | 32 | 19 | 19 | 8 |

Not in the table: pause_test.go (14) and stepplugin_test.go (9), PURE as they are, the latter subject to the decision about the event recorder.

**Scenario groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| SC-C1 | K9 | 1 |
| SC-C2 | K6, K13, K23, V2, V3 (rows also for K7, K15, K17) | 5 |
| SC-C3 | K5 | 1 |
| SC-C4 | K2, K10, K11, R1 | 4 |
| SC-C5 | K4 (an assertion in an existing test) | 1 |
| SC-C6 | K12 | 1 |
| SC-E1 | E6, E7, E8 | 3 |
| SC-R1 | R5 | 1 |
| SC-V1 | V10, V11 | 2 |

Optional and new coverage: SC-T1, SC-Y1.

**Pure groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| G-K1 | K3 | 1 |
| G-K2 | K8 | 1 |
| G-K3 | K14 | 1 |
| G-K4 | K15–K21, V1 (rows for K13, K22) | 8 |
| G-Y2 | Y1 | 1 |
| G-Y4 | Y13 | 1 |
| G-V1 | V4–V9 | 6 |
| G-R1 | R3, R4 | 2 |
| G-R2 | R7, R8 | 2 |
| G-R3 | R9 (U1's clamp) | 1 |
| G-T1 | T2, T3, T4, T6 | 4 |
| G-W1 | W1, W6, W7, W10 | 4 |
| G-E1 | E9, E10 (E5's rows) | 2 |
| G-G1 | G1–G4 | 4 |
| as they are | Y8–Y11, T1, T5, W11 | 7 |
| a seam of its own | Y3 | 1 |

G-Y3 and G-V2 are the pure alternatives for Y2 and V10/V11.

## 7. Not determined

- **Whether `record.NewFakeEventRecorder()` counts as a fake** for the purpose of "pure" (fact 12). It decides whether the 9 stepplugin tests, and Y4 and Y7 as pure alternatives, are pure as they are or need the events returned or a recorder written by hand.
- **Whether SC-C4 works.** That a hand-made ReplicaSet is recognised as the Rollout's current one after the API server has defaulted its template is read from the code and from what K10/K11 imitate; it was not tried.
- **Whether a Rollout without selector or strategy, or with `activeService: ""`, is accepted by the API server.** The CRD schema has no `required` for them and no minimum length [read]; no admission was run.
- **Y3 on a cluster.** A fault on `patch rollouts/status` while a Rollout completes or is aborted, and then the count of the duration metric for that Rollout, would show "emitted once". I did not read the metric's name and labels, nor whether a fault can be placed on the completing patch and no other.
- **Every duration of a suggested scenario**, and whether the absence checks of SC-C1, SC-C2 and SC-C6 are stable under the parallel run.
- **What makes the Rollout reconcile in SC-E1.** By reading, a changed pod label does not (no pod handler) and an annotation on the Rollout does; not observed.
- **Whether the swallowed scale-down errors of B8 delay anything on a cluster.** The e2e profile shows the branch was executed; which call failed and what followed was not looked at.
- **Whether the AWS verification tests (V4–V8) should have a cluster form at all.** It would need the process-wide flag, a TargetGroupBinding CRD and a stand-in for the AWS API inside the test binary, serially. I suggest the pure split instead and did not design the other.
- **Which run produced the e2e profile.** I checked only that its blocks are those of my source (all 1701 unit-executed blocks have an entry).
