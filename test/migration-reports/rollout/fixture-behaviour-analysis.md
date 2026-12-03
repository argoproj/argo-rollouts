<!--
This review was written by a separate agent that had the code, the old tests,
the tests named for them in test/migration-ledger.yaml and the rows of the
ledger, and not the author's survey, fix plans or reasoning. It is committed
as it was written. Paths under "scratchpad" in it are the review's own
working files, which are not in the repository. What was done about each of
its points is in "Resolution" at the end, which the author of the tests
added. The review is of the tree at `b47ba327`; several things it describes
are no longer so.
-->

# Review of the 33 `rollout/` fixture tests to be deleted at `b47ba327`

**Result:** 18 equivalent, 15 partial (5 of them only for an in-passing ReplicaSet update the old test never inspected), 0 not covered, 0 nothing to cover, 0 not reviewed. The extractions change no behaviour that I could find. Nothing was edited, committed or pushed in `/home/user/argo-rollouts`.

**How I checked:**
- I read every old test and the tests its row names.
- I instrumented the traffic stage in my worktree and ran the 33 old tests once to see what each really asks of its router.
- I applied 53 one-line mutations to production code, one at a time, each followed by the whole of `./rollout/` (`go test -p 2 ./rollout/ -count=1`). The baseline is 165 top-level tests, all passing.
- Cluster tests, and unit tests outside `./rollout/` (`utils/replicaset`, `rollout/trafficrouting/istio`), are judged by reading.
- The old fixture tests are slightly flaky: one failed once for a reason unrelated to the mutation (`service "stable" not found`, during m05), because the fixture does not wait for the Services informer.

**File keys** (line numbers are those of commit `b47ba327`):

| key | file |
|---|---|
| TL | `/home/user/argo-rollouts/rollout/trafficrouting_logic_test.go` |
| TW | `/home/user/argo-rollouts/rollout/trafficweights_logic_test.go` |
| TR | `/home/user/argo-rollouts/rollout/trafficrouters_logic_test.go` |
| AS | `/home/user/argo-rollouts/rollout/abortedservice_logic_test.go` |
| TG | `/home/user/argo-rollouts/rollout/targetgroup_logic_test.go` |
| SG | `/home/user/argo-rollouts/rollout/stages_logic_test.go` |
| AM | `/home/user/argo-rollouts/rollout/appmesh_logic_test.go` |
| SD | `/home/user/argo-rollouts/rollout/scaledown_logic_test.go` |
| SL | `/home/user/argo-rollouts/rollout/status_logic_test.go` |
| SY | `/home/user/argo-rollouts/rollout/sync_logic_test.go` |
| MW | `/home/user/argo-rollouts/utils/replicaset/maxweight_test.go` |
| IS | `/home/user/argo-rollouts/rollout/trafficrouting/istio/istio_logic_test.go` |
| E-RC | `/home/user/argo-rollouts/test/e2e/rollout_controller_test.go` |
| E-CA | `/home/user/argo-rollouts/test/e2e/canary_test.go` |
| E-HR | `/home/user/argo-rollouts/test/e2e/header_route_test.go` |
| E-IS | `/home/user/argo-rollouts/test/e2e/istio_test.go` |
| E-AW | `/home/user/argo-rollouts/test/e2e/aws_test.go` |
| P-TR | `/home/user/argo-rollouts/rollout/trafficrouting.go` |
| P-CT | `/home/user/argo-rollouts/rollout/controller.go` |
| P-SV | `/home/user/argo-rollouts/rollout/service.go` |
| P-ST | `/home/user/argo-rollouts/rollout/stages.go` |
| P-RS | `/home/user/argo-rollouts/rollout/replicaset.go` |
| P-SY | `/home/user/argo-rollouts/rollout/sync.go` |

## 1. Table

"Every call" in the table means TL:862-873, which compares the calls, the stage result, the status weights, the events and the requeues of each row. Mutation ids (m01…) are explained in section 5.

| # | test | what it asserts | where that is asserted now | verdict | by reading / ran |
|---|---|---|---|---|---|
| 1 | TestCanaryRolloutWithMaxWeightInTrafficRouting | Two passes over an Nginx-routed canary without a new ReplicaSet (setWeight 10 of 100, and 200 of maxTrafficWeight 1000): it is created with 0 pods, the first status has Progressing True/NewReplicaSetCreated naming it, and the second pass scales it to 1, resp. 2. The status names a stable ReplicaSet that does not exist, so the router is only asked to remove routes. | 0 pods at creation: SY:64. Condition: E-RC:556-560 (cluster, canary without routing). 1 and 2 as a calculation: MW:30-31, 67. That the controller scales the ReplicaSet to that number: nowhere. | partial | ran m56, m39/m39b, m41, m40; cluster and `utils` test by reading |
| 2 | TestGetReferencedAppMeshResources | Fourth case only: with VirtualService and VirtualRouter in the fake dynamic client, the context is built without error and the referenced resources hold one VirtualRouter. The three error cases assert "some error"; the log shows it is "Canary service and Stable service must to be set…" plus a failed status patch, not the lookup. | Lookup with both objects, whole VirtualRouter: AM:121, 195-196. That the result reaches the validation (P-CT:729) and that the reads go through the dynamic client: nowhere. | partial | ran m33, m34/m34b |
| 3 | TestBlueGreenAWSVerifyTargetGroupsNotYetReady | Blue-green, active Service switched, one pod missing in the target group: the status patch is exactly the message "waiting for post-promotion verification to complete" (stable not set), the only event is TargetGroupUnverified, and the Endpoints are read. | TG:440-455, SL:744-753, TG:334-342. That TargetGroupBindings and Endpoints are read through what `NewController` wires (P-CT:247-252): nowhere. | partial | ran m27, m28, m25, m26 |
| 4 | TestBlueGreenAWSVerifyTargetGroupsReady | Same, every pod registered: the patch sets stableRS, phase Healthy, clears the message, duration Promoted/finishedAt; events TargetGroupVerified and RolloutCompleted; the duration metric is emitted exactly once. | TG:457-476. Metric: only "noted as pending" (TG:470); that it is emitted, once: nowhere in the named tests. Reads: nowhere. | partial | ran m25, m26, m42 |
| 5 | TestCanaryAWSVerifyTargetGroupsNotYetReady | Fully promoted ALB canary, old ReplicaSet with pods, stable target group lacks a pod: nothing is written (no deadline, no status patch), the only event is TargetGroupUnverified, Endpoints are read. | TG:517-532, SD:574. Reads: nowhere. | partial | ran m46a/b, m27, m28, m25, m26 |
| 6 | TestCanaryAWSVerifyTargetGroupsReady | Same, every pod registered: the old ReplicaSet is patched with scale-down-deadline = now+30s (patch body compared), event TargetGroupVerified, no other write. | May proceed, with the event: TG:545-558. 30s as a plan: SD:459, SD:94. A deadline exists (no verification on the cluster): E-CA:516-518. The value written, and the reads: nowhere. | partial | ran m29, m30, m25, m26; cluster by reading |
| 7 | TestCanaryStageSyncFailurePreservesNewRS | With ReplicaSet updates failing, each of the first two canary stages returns stop-without-status with an error and keeps `c.newRS`. | As a function of the sync's result: SG:76-86, 100-110, 125-135; SG:159-183. Cluster: E-RC:1260-1277 (the failure is met in `isScalingEvent`, P-SY:331, before the stages). That the stage hands its own sync's error on (P-ST:96, 117): nowhere. | partial | ran m36/m36b, m37, m38; cluster by reading |
| 8 | TestCanaryWithTrafficRoutingAddScaleDownDelay | Promoted routed canary, old ReplicaSet without deadline: the only write is a patch of that ReplicaSet with scale-down-deadline = now+30s (body compared). | 30s and "keeps its pods" as a plan: SD:459, SD:94. A deadline exists and the pod stays: E-CA:516-518. The value written: nowhere. | partial | ran m29, m30; cluster by reading |
| 9 | TestCanaryWithTrafficRoutingScaleDownLimit | Promoted at revision 3 with limit 1, both old ReplicaSets inside their delay: one is updated to 0 replicas with its deadline annotation gone. | Decision: SD:139, SD:126, SD:488. Replicas 0, annotation gone, and the newer one keeps pod and deadline: E-CA:532-538. | equivalent | ran m31, m32 (annotation is cluster-only); cluster by reading |
| 10 | TestCheckReplicaSetAvailable | dynamicStableScale Rollout taken back while stable has 1 pod of 10: the router is not asked for hash, weight or verification (unmocked, would panic). In passing: stable revision 1→3 and scaled 1→10 by the log, a Rollout update, a status patch. | No call at all: TL:612 with TL:862. Stable scaled up in full, Services and weights untouched: E-CA:813-828. | equivalent | ran m01, m17a; cluster by reading |
| 11 | TestDontWeightOrHaveManagedRoutesDuringInterruptedUpdate | v3 without a pod replaces a canary without traffic: RemoveManagedRoutes is called (the two status assertions read what the test wrote itself). Pass 1 scales nothing while the weights name v2; pass 2 updates one ReplicaSet (v2 5→0 by the log). | TL:557-564 (routes, 0, new hash, status weights). SD:426, SD:430. | equivalent | ran m20, m44, m45 |
| 12 | TestDontWeightToZeroWhenDynamicallyRollingBackToStable | As it ran: the router is never asked (stable has 1 of the 9 pods the weight needs), and the stable ReplicaSet is scaled to 10. The hash and weight checks in its mock never run. | As it ran: TL:607, E-CA:813. What the name says: TL:617, TW:176, E-CA:823-828. | equivalent | ran m01, m19 (old test passes with weight 0 and the wrong hash; TL:617 fails) |
| 13 | TestDynamicScalingAbortWithZeroReplicas | Aborted, dynamicStableScale, replicas 0: no panic, SetWeight(0), a Service patch (body not compared), a status patch. | TW:223, TL:677, AS:77 (decision). The write: E-CA:678. | equivalent | ran m14, m43, m13; cluster by reading |
| 14 | TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted | Aborted, no setWeight step, stable 1 of 5, status 100: SetWeight(80). | TL:655, TW:85. | equivalent | ran m54 |
| 15 | TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAbortedAndResetService | Aborted, stable 5/5, canary 0, status 20: every SetWeight is 0, a Service patch, a status patch. | TL:661 (0 set before the hash), TW:73, AS:72. The write: E-CA:669, 678. | equivalent | ran m16, m14, m13; cluster by reading |
| 16 | TestDynamicScalingDecreaseWeightAccordingToStepWeightsAvailabilityWhenAborted | Aborted, stable 3 of 5, status 100, step 50: SetWeight(50). In passing one ReplicaSet update (the stable one, 5→3, by the log). | TL:649, TW:63. The ReplicaSet update: nowhere in the named tests. | partial (in passing only) | ran m55 |
| 17 | TestDynamicScalingDontIncreaseWeightWhenAborted | As it ran: aborted at weight 0 with stable 4 of 5: routes removed, nothing else asked, a Service patch. Its SetWeight assertion never runs. | TL:672, TW:80, AS:77. The write: E-CA:678. | equivalent | ran m01, m15, m14, m13; cluster by reading |
| 18 | TestDynamicStableScaleNewCanarySupersedeShouldNotOverloadStable | v3 (0 pods) replaces a canary with 90 of the traffic while stable has 1 pod of 10: SetWeight and UpdateHash are not called. In passing one ReplicaSet update (v3 0→9 by the log). | TL:599 (only RemoveManagedRoutes; status weights unchanged). The ReplicaSet update: nowhere. | partial (in passing only) | ran m01, m17b |
| 19 | TestNewRolloutResetsWeightBeforeUpdatingHash | v3 (0 pods) replaces a canary with 5: SetWeight(0) before UpdateHash(v3). In passing one ReplicaSet update (v3 0→1). | TL:566. The ReplicaSet update: nowhere. | partial (in passing only) | ran m16 |
| 20 | TestNewTrafficRoutingReconciler | nil for no or empty trafficRouting. For Istio (informer not synced, and synced), Nginx, ALB, SMI, App Mesh, Traefik, APISIX: what is returned has that type (asserted inside a loop over the result). Order Nginx, SMI and Nginx, ALB, SMI. | List: TR:66-108. Built, type and order: TR:164-212. The Istio router once the informer has synced (P-TR:115): nowhere (the row says "not kept"). | partial | ran m24, m23 |
| 21 | TestReconcileTrafficRoutingSetWeightErr | SetWeight fails: the sync returns an error and writes nothing. | TL:739 (error text, event, no verify, stop without status). | equivalent | ran m02 |
| 22 | TestReconcileTrafficRoutingVerifyWeightEndOfRollout | All steps done, weight not verified: SetWeight(100), an error, nothing written. | TL:760. | equivalent | ran m05, m07 |
| 23 | TestReconcileTrafficRoutingVerifyWeightErr | VerifyWeight fails: no error, the status is patched. | TL:783 (no error, verified false, both events). | equivalent | ran m03 |
| 24 | TestReconcileTrafficRoutingVerifyWeightFalse | Not verified: the Rollout is requeued, the status is patched. | TL:751 (10s, verified false). Step held back: TL:886-893. | equivalent | ran m04 |
| 25 | TestRollbackDestinationRuleBeforeSetWeight | A real Istio router built by the controller (subset-only DestinationRule), rollback to a ReplicaSet with 2 of 10 pods: pass 2 logs "delaying destination rule switch" naming it, with no "Updated VirtualService" event and no weight. Pass 1, in passing: a ReplicaSet update, a Rollout update, a status patch. | Router refuses with that error: IS:439, 519. No weight after a failed UpdateHash: TL:729, TL:734. That the controller builds the Istio router with the Rollout's ReplicaSets (P-TR:115, 117), and pass 1's writes: nowhere. | partial | ran m21, m22; Istio test by reading |
| 26 | TestRolloutReplicaIsAvailableAndGenerationNotBeModifiedShouldModifyVirtualServiceSHeaderRoute | At a setHeaderRoute step of revision 2 the router gets exactly that route, once. | TL:491 (whole route, before the other calls). E-HR:45-46. | equivalent | ran m18; cluster by reading |
| 27 | TestRolloutSetWeightToZeroWhenFullyRolledOut | Fully promoted: SetWeight(0). | TL:526. E-IS:90-91. | equivalent | ran m12; cluster by reading |
| 28 | TestRolloutUseDesiredWeight | At the pause after setWeight 10: SetWeight(10). | TL:382. E-IS:70-71. | equivalent | ran m06; cluster by reading |
| 29 | TestRolloutUseDesiredWeight100 | All steps done: SetWeight(100). | TL:389. | equivalent | ran m07 |
| 30 | TestRolloutUseDynamicWeightOnPromoteFull | Full promotion with dynamicStableScale, canary 5 of 10 pods: SetWeight(50). Without dynamicStableScale, as it ran, only routes are removed (the assertion "5" never runs). In passing one ReplicaSet update per case (stable 5→10 by the log). | TL:688; TL:717 (as it ran); TL:706 (what was meant). The ReplicaSet update: nowhere. | partial (in passing only) | ran m11, m50 (old test passes, TL:706 fails), m01 |
| 31 | TestRolloutUsePreviousSetWeight | Canary lacks the pods for setWeight 20: SetWeight(10). In passing one ReplicaSet update (canary 1→2). | TL:395. The ReplicaSet update: nowhere. | partial (in passing only) | ran m08 |
| 32 | TestRolloutWithExperimentStep | Experiment Running: SetWeight(10) plus one destination (weight 5, Service and hash of the template status). Pending: no destination. | TL:442, TL:453 (in every call); TW:258. E-AW:263-264. | equivalent | ran m09, m10; cluster by reading |
| 33 | TestTrafficRoutingErrorsWhenNewCanaryHasNoReplicas | Canary without pods: an error of the SetWeight that resets, or of RemoveManagedRoutes, ends the sync with an error and no write. | TL:572, TL:578. | equivalent | ran m53a/b, m20 |

## 2. Gaps

1. **Rows 3, 4, 5, 6: the two cluster reads of the target-group verification.**
   - Missing: the functions `NewController` sets (P-CT:247-252), called at P-SV:155 and P-SV:167, are run by no test once these four are gone. Reading the Endpoints of another name (m25) or never finding a TargetGroupBinding (m26) fails only the four old tests. The ledger notes say as much.
   - Smallest fix: one unit test that calls the two functions on client-go clients whose transport records the request and answers with an error. It asserts the resource of the list and the namespace and name of the Endpoints get. No fake clientset is needed.

2. **Rows 6, 8: the deadline that is written.**
   - Missing: the plan says 30s (SD:94, SD:459) and the cluster says "not empty" (E-CA:518). That the annotation is now + delay (P-RS:64) is asserted nowhere; writing twice the delay (m29) fails only the two old tests.
   - Smallest fix: in `TestCanaryScaleDownDelay`, parse the annotation and assert it is no more than 30s (plus slack) after the promotion.

3. **Row 4: the duration metric.**
   - Missing: that the pending duration is emitted, once. Removing the emission (m42, P-SY:650) fails only the old test in `./rollout/`.
   - Smallest fix: add `scenario: test/e2e:TestRolloutDurationMetricFollowsTheStatusWrite` to the row. It is in the note only, and it ends an update by an abort, not a promotion; say so in the note.

4. **Row 7: the stage handing its sync's error on.**
   - Missing: a stage that drops the error of its own sync (m37, m38) fails only the old test. The cluster scenario cannot see it either, because the same sync fails earlier in `isScalingEvent`.
   - Smallest fix: run the two real stages on a context with a client-go clientset for an address nothing listens at (as TR:142 does) and a new ReplicaSet whose revision is behind. Assert stop-without-status, the error, and `c.newRS` kept.

5. **Row 1: scaling to the count.**
   - Missing: that the controller scales the new ReplicaSet to what was worked out. Scaling to count+1 (m39b) and using the basic-canary count (m41) fail no kept test of `./rollout/`. With maxTrafficWeight no cluster test exists either, as the row says.
   - Smallest fix: one cluster scenario with `maxTrafficWeight: 1000`, `setWeight: 200`, 10 replicas, asserting 2 canary pods. Otherwise turn that part of the row into an explicit `dropped:`.

6. **Row 2: App Mesh.**
   - Missing: (a) that the looked-up VirtualRouter reaches the validation; removing P-CT:729 (m34b) fails no kept test. (b) The reads through the dynamic client. No test of `./rollout/` that survives runs them; whether `rollout/trafficrouting/appmesh/appmesh_test.go` does I did not check, and the row names nothing for it.
   - Smallest fix: for (a) there is none without a client or a recording transport; otherwise write (a) into the row as dropped. For (b), name the router's own test in the row once it is confirmed to run those reads.

7. **Row 20: Istio router after the informer has synced.**
   - Missing: returning another router in that branch (m23) fails only the old test.
   - Smallest fix: a subtest of `TestRoutersBuiltForARollout` with an informer that reports synced; or name an Istio cluster test under `covered:`.

8. **Row 25: the ReplicaSets handed to the Istio router.**
   - Missing: building it with `nil` instead of `roCtx.allRSs` (m22) fails only the old test. The first pass's rollback writes are not named either.
   - Smallest fix: in `TestRoutersBuiltForARollout`, build the Istio router for a subset-only Rollout with a canary ReplicaSet lacking a pod in `allRSs`, and assert that `UpdateHash` returns "delaying destination rule switch…". It answers before it reads anything (IS:519).

9. **Rows 16, 18, 19, 30, 31: the in-passing ReplicaSet update.**
   - Missing: each old test expected one ReplicaSet update without looking at which ReplicaSet or which size; the named tests are about the router only.
   - Smallest fix: name in each row the count table (`utils/replicaset/canary_test.go:887`, `:895`, or MW) and a cluster test for the write; or say in the row that it is not carried over.
   - The stable ReplicaSet going 5→3 in row 16 is an artefact of that fixture's state; I would not carry it over.

## 3. Wrong or weak

**Ledger rows**
- TestBlueGreenAWSVerifyTargetGroupsReady names the metric's cluster test in the note but not as a key (gap 3).
- TestCheckReplicaSetAvailable cites the weight row "the status has 70" (TW:181). The old test's state was status 10 with step 60, which has no row in that table. The stage row TL:612 is exact, so nothing is lost.
- TestCanaryRolloutWithMaxWeightInTrafficRouting names `TestWhatAPassAsksOfItsTrafficRouter`. That is harmless but not a replacement: the old test never asked its router for a weight.
- `rollout:TestRun` (`/home/user/argo-rollouts/rollout/controller_test.go:1197`) still calls `newFixture`, has a `dropped:` row and is not in `to-delete.txt`. The fixture cannot go while it stays.

**Named tests that cannot fail for the behaviour in question**
- Rows 13, 15, 17: no unit test fails when the planned Service switch is not carried out (m13, P-TR:256). Every stage row has the Service on stable already. Only the cluster test (E-CA:678) can fail.
- Row 9: no unit test fails when the deadline annotation stays on a ReplicaSet scaled to 0 (m32). Only E-CA:534 can.
- Rows 7, 20, 25, 3–6: see gaps 4, 7, 8, 1.

**Replacement tests that pin something that looks like a defect** (each says "what the code does"; each fails the day it is fixed)
- TL:948-964: `assert.PanicsWithError` on a nil-pointer panic. A stepless Rollout with promoteFull and dynamicStableScale whose router says "not verified" dereferences a missing step index (P-TR:392).
- TL:886-903 and TL:829: with two routers only the last one's answer counts (P-TR:368). A setWeight step completes although ALB said the weight is not in effect when another router follows it.
- TL:915-939: the status weights alias the Rollout's own (P-CT:569). A weight that only becomes verified is never saved as verified.
- TR:115-126: asserts that two plugins come in both orders within 200 tries. A deterministic order would fail the test.
- AM:213-234: a VirtualService without a VirtualRouter ends every pass with an error and no InvalidSpec condition.
- Smaller ones:
  - TW:468: a negative stable weight in the status.
  - TW:535 and TL:557: the event text "Traffic weight updated " with a trailing blank.
  - TL:808: the event is recorded once per router.
  - TL:599: managed routes are removed before the stable-capacity check.
  - TL:783: no requeue after a VerifyWeight error.

**Extractions: no behaviour change found**
- Calls, their order, error objects and early returns are the same in `NewTrafficRoutingReconciler`, `ensureSVCTargets`, the abort branch, the two stages and the App Mesh lookup.
- One difference in which variable: in the abort branch the function-level `err` is no longer assigned, because P-TR:252 declares a block-scoped one. That variable is reassigned before every later read (P-TR:324, 329, 349, 354; P-TR:367 declares its own), so nothing observable changes.
- The two new read functions capture `cfg.DynamicClientSet` and `cfg.KubeClientSet` instead of reading the context's fields at call time. They are the same objects (P-CT:196-198).
- New hazard: a context whose base was not built by `NewController` has both functions nil and panics in `awsVerifyTargetGroups` when verification is on. No production code builds one.

**Fakes in the new unit tests**
- None of the seven new files has a fake clientset, a fake dynamic client or `record.NewFakeEventRecorder`.
- "No hand-written mock of a Kubernetes client" does not strictly hold in two places:
  - `appMeshObjects` (AM:31-47) stands in for the reader of App Mesh objects.
  - TG:210-224 replaces the TargetGroupBinding list and the Endpoints get.
- Both sit behind seams the extraction added, and they are exactly where gaps 1 and 6 are.
- `passContext` also uses the hand-written `ingressesInMemory` and `eventLog`, which were there before this step.

**`TestRoutersBuiltForARollout`**
- It is honest for what it asserts: types, order and the three build errors, on real client-go objects that are never used (TR:142, TR:147).
- "Building asks nothing of the cluster" is assumed, not asserted. A constructor that made a request and ignored the refusal would still pass. A transport that fails the test on any request would make it an assertion.
- It depends on package globals: `aws.NewClient`, the SMI API version, and the plugin config being uninitialized. The last gives a three-layer exact error text. No test in `rollout/` initializes that config today.
- It does not replace the old test's synced-informer case, and it cannot see what each router is built with (gaps 7, 8).

## 4. Counts

| verdict | count | rows |
|---|---|---|
| equivalent | 18 | 9, 10, 11, 12, 13, 14, 15, 17, 21, 22, 23, 24, 26, 27, 28, 29, 32, 33 |
| partial | 15 | 1, 2, 3, 4, 5, 6, 7, 8, 16, 18, 19, 20, 25, 30, 31 |
| — of which in passing only | 5 | 16, 18, 19, 30, 31 |
| not covered | 0 | |
| nothing to cover | 0 | |
| not reviewed | 0 | |

## 5. What I ran

- **Trace:** all 33 old tests once with a logging wrapper around the router. It confirms the ledger's claims that tests 12 and 17, the second case of 30, and test 1 never asked their router for a weight.
- **Mutations:** each line gives the change, then the old tests that failed, then the kept tests that failed. "Stage table" is `TestWhatAPassAsksOfItsTrafficRouter`.

| id | change | old tests failing | kept tests failing |
|---|---|---|---|
| m01 | capacity early return becomes an error | 1, 10, 12, 17, 18, 30 | stage table |
| m02 | SetWeight error swallowed | 21 | stage table |
| m03 | VerifyWeight error returned | 23 | stage table |
| m04 | no requeue when not verified | 24 | stage table |
| m05 | no end-of-rollout error | 22 (and 14 once, spuriously) | stage table |
| m06 | step weight 0 | 28, 32 | stage table, TestWeightsThatOnlyTheVerificationChanges |
| m07 | all-steps-done weight 0 | 22, 29 | same |
| m08 | previous step weight +1 | 31 | stage table |
| m09 | Experiment destinations in any phase | 32 | stage table, TestDestinationsOfAnExperiment |
| m10 | Experiment weight +1 | 32 | same |
| m11 | full promotion with dynamicStableScale gets all traffic | 30 | stage table |
| m12 | fully promoted weight 10 | 27 (and 5, 6, 8 by extra writes) | stage table |
| m13 | abort Service switch not carried out | 13, 15, 17 | none |
| m14 | never switch with dynamicStableScale | 13, 15, 17 | TestCanaryServiceSwitchOfAnAbortedRollout, stage table |
| m15 | abort weight raised | 17 | TestWeightWhileTrafficGoesBackToStable, stage table |
| m16 | reset weight not 0 | 19, 15 | stage table |
| m17a/b | stable always has the pods | 10 (panic on unmocked UpdateHash), 18 | stage table, the two TestCheckReplicasAvailableWith… |
| m18 | no SetHeaderRoute | 26 | stage table |
| m19 | rollback weight 0 and own hash | none | stage table (TL:617) |
| m20 | no RemoveManagedRoutes without a canary pod | 11, 33 | stage table |
| m21 | UpdateHash error swallowed | 25 | stage table |
| m22 | Istio router built without ReplicaSets | 25 | none |
| m23 | synced Istio branch returns another router | 20 | none |
| m24 | ALB before Nginx | 20 | TestTrafficRoutersOfARollout, TestRoutersBuiltForARollout |
| m25 | Endpoints of another name | 3, 4, 5, 6 | none |
| m26 | no TargetGroupBindings | 3, 4, 5, 6 | none |
| m27 | targets always verified | 3, 5 | seven tests, incl. the four of TG and TestBlueGreenStatus |
| m28 | no Unverified event | 3, 5 | four tests of TG |
| m29 | deadline written twice as far | 6, 8 | none |
| m30 | plan asks twice the delay | 6, 8 | TestScaleDownDelayPlan, TestCanaryOldReplicaSetPlans |
| m31 | revision limit not applied | 9 | same two |
| m32 | deadline kept at 0 replicas | 9 | none |
| m33 | App Mesh lookup empty | 2 (fourth case only) | TestReferencedAppMeshResources |
| m34/m34b | App Mesh result not handed over | 2 | none |
| m36/m36b | failed sync clobbers newRS | 7 | TestCanaryStagesAfterTheRevisionSync, TestAFailedRevisionSyncEndsThePassWithoutAStatus |
| m37, m38 | stage drops its sync's error | 7 | none |
| m39/m39b | new ReplicaSet scaled to count+1 | 1 and eleven others | none |
| m40 | other reason on the created-ReplicaSet condition | 1 | none in `./rollout/` |
| m41 | basic count for a routed canary (in `utils`) | 1, 31, 19 and three others | none in `./rollout/` |
| m42 | duration never emitted | 4 | none |
| m43 | abort switch waits for stable pods | 13 | TestCanaryServiceSwitchOfAnAbortedRollout |
| m44, m45 | intermediate ReplicaSet left alone / referenced one scaled down | 11 | TestCanaryOldReplicaSetPlans |
| m46a/b | deadline without verification | 5 | TestCanaryKeepsItsOldReplicaSets… (nil pointer on the write) |
| m50 | full promotion without dynamicStableScale, weight +1 | none | stage table |
| m53a/b | reset SetWeight error swallowed | 33 | stage table |
| m54 | stable share off by one | 14 | TestWeightWhileTrafficGoesBackToStable, stage table |
| m55 | abort weight not lowered | 16 | same |
| m56 | new ReplicaSet made with 1 pod | 1 | TestDesiredReplicaSet |

My worktree is left in place and clean at `b47ba327`: `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/work`.

Run logs:
- `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/runs/trace-old.txt`
- `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/runs/batch1.log`
- `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/runs/batch2.log`
- `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/runs/batch3.log`
- `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-fixture/runs/batch4.log`

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `b47ba327`. What was changed for it is in `2034a3fd`, `98386309` and
`99d97d7d`.
The cluster scenario that was written for it ran on the fork, three passes
with reruns off on four Kubernetes versions, and passed every time (run
46433144365).

| Point of the review | What was done |
|---|---|
| Gap 1, rows 3 to 6: the two reads of the target-group verification are run by no test | `TestTargetGroupReadsAskTheCluster`: the two functions, which the controller was built with inline and are named now, are called with clients of client-go whose transport keeps the request and answers with an error. The list goes to the TargetGroupBindings of the Service's namespace, the get to the Endpoints of the Service, and the error of each comes back. 3 of 3 mistakes caught. Still asserted by nothing: the two lines of `NewController` that hand the functions to the controller. Every cluster test runs them; none has target-group verification, which takes AWS |
| Gap 2, rows 6 and 8: the deadline that is written | The two rows name `TestBlueGreenScaleDownDelayAndRollbackInsideIt`, which asserts that the deadline is the delay after the promotion, no earlier and no later than the moment the test saw it allows. A deadline is written by one function for either strategy; writing twice the delay there fails that scenario. Nothing was added to `TestCanaryScaleDownDelay`, whose body is upstream's |
| Gap 3, row 4: the duration metric | `TestRolloutDurationMetricFollowsTheStatusWrite` is a key of the row, and the note says that it ends its update by an abort |
| Gap 4, row 7: a stage that drops the error of its own sync | `TestCanaryStagesHandOnTheErrorOfTheirSync`: the two real stages, for a ReplicaSet whose revision is behind, on a client without a cluster. The update is asked for, the stage ends the pass with its error and without a status, and the context keeps its new ReplicaSet. 3 of 3 |
| Gap 5, row 1: that the controller scales the canary to the count | A cluster scenario, `TestNginxRolloutWithAMaxTrafficWeight`: 5 replicas at `setWeight: 200` of `maxTrafficWeight: 1000` give one canary pod, a stable ReplicaSet that keeps its five, weights of 200 and 800 in the status and a canary Ingress asked for 200 of 1000 |
| Gap 6, row 2: App Mesh | The cluster of the tests got the App Mesh kinds with the tests of the App Mesh router. `TestRolloutInvalidSpec` has two rows for them (`99d97d7d`): a VirtualService that is missing, and one whose VirtualRouter has a route with three targets, which is InvalidSpec with the message of the validation. The second shows that the router the controller looks up, through a client, is what the validation is given. Both passed on the fork, three passes with reruns off (run 46436060233). `TestAppMeshCanaryRollout`, which was there before and skipped, runs the lookup for a Rollout whose objects are in order. The old test goes with the others |
| Gap 7, row 20: the Istio router once its informer has synced | The row names `TestIstioHostSplit` under `covered`: every Istio test on a cluster builds that router and fails when another one is built in its place |
| Gap 8, row 25: the ReplicaSets handed to the Istio router | A case of `TestRoutersBuiltForARollout`: the router that the controller builds for a Rollout that splits by subsets refuses the switch for a canary ReplicaSet without pods, which it knows only from what it was built with. 1 of 1. The writes of the old test's first pass were counted, not looked at, and are not carried over; the row says so |
| Gap 9, rows 16, 18, 19, 30, 31: the ReplicaSet update in passing | The five rows say that it is not carried over as such, and where the sizes (the tables of `utils/replicaset`) and the writes (the cluster tests of the canary with dynamicStableScale) are asserted |
| The note of `TestCheckReplicaSetAvailable` cites a weight row that is not the old test's state | Corrected: the row of the stage table is the old test's own state, the weight table has the states next to it |
| `TestCanaryRolloutWithMaxWeightInTrafficRouting` names a test that replaces nothing of it | Left as it is: the rows of that table with maxTrafficWeight are new and the note says so. The row now has the scenario of gap 5 |
| `TestRun` still stands on the fixture | It is proposed as dropped and stays until the maintainer accepts that. The fixture stays for it alone |
| Rows 13, 15, 17 and 9: only a cluster test fails when the Service switch is not carried out, or when the deadline stays on a ReplicaSet at 0 | So it is. The rows name those cluster tests: `TestCanaryDynamicStableScale`, `TestCanaryScaleDownDelay` |
| Replacement tests that pin what looks like a defect | They are on the results page among the behaviour the maintainer may want changed. None has a fix plan: each was seen in a unit test only |
| The extractions | Nothing to do. The hazard the review names, a context that was not built by `NewController`, exists in tests only, which set the two functions themselves |
| Stand-ins behind the two seams (`appMeshObjects`, the reads of the target-group tests) | They stay. Each answers a read of the controller's own, one level above a Kubernetes client; the clients below them are what gaps 1 and 6 are about |
| `TestRoutersBuiltForARollout` assumes that building a router asks nothing of the cluster | It asserts it now: its client keeps every request, and the test fails when there is one |
