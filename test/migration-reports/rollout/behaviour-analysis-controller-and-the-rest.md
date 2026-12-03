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

The report file was not written: the Write tool refused it ("subagents should return findings as text"), and I did not work around that. The full report is below; save it to `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-rollout/report-3.md` if you want it there.

The main checkout `/home/user/argo-rollouts` is no longer at `edb51dba` (it is at `5a14d9a3` with uncommitted changes, none of them mine). This review is of `edb51dba`, in my own worktree `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-rollout/work-3/wt`, which is clean.

---

# Review 3: old unit tests of `rollout/` (71 tests)

Files: `controller_test.go` (25), `ephemeralmetadata_test.go` (10), `replicaset_test.go` (9), `restart_test.go` (5), `scale_utils_test.go` (1), `stages_test.go` (1), `sync_test.go` (9), `templateref_test.go` (11). All 71 were read.

**Result: 45 equivalent, 20 partial, 3 not covered, 3 nothing to cover.** Of the 20 partial ones, 5 lose nothing (the missing part is asserted by a test the row does not name) and 15 have something that no remaining test asserts.

How I worked:
- Old tests, the named tests and the production code were read at `edb51dba`.
- Unit tests were run in my own worktree; the named unit tests pass there.
- "ran Mn" means: I broke the production line in the worktree, ran the named unit test and/or the old test, and reverted (list at the end).
- Cluster tests are judged by reading only.
- Paths: `e2e/…` is `test/e2e/…`, `rc:` is `test/e2e/rollout_controller_test.go`, `fn:` is `test/e2e/functional_test.go`; other files are in `rollout/`.

One slip: a `grep` of mine over `test/` printed four lines of `test/migration-reports/rollout/survey-*.md` (two table rows and one sentence about `isScalingEvent`). I did not open the files. The two findings they touch (rows 51 and 60) I had from `context.go:83-86` and `sync.go:336`, and both are confirmed by a mutation below.

## 1. Table

Verdicts: **E** equivalent, **P** partial, **N** not covered, **0** nothing to cover.

### controller_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 1 | TestDontSyncRolloutsWithEmptyPodSelector | Not what its name says: the Rollout has a selector. Two passes over a new blue-green Rollout: ReplicaSet created, status written, ReplicaSet scaled. Only the verbs of the calls are checked. | fn:721-748 (replicas 3/3/3/3/3, events `NewReplicaSetCreated`, `ScalingReplicaSet`) | E | reading |
| 2 | TestAdoptReplicaSet | A blue-green Rollout without a Progressing condition finds the ReplicaSet of its template (already its own): none is created, and the status gets Progressing=True, reason `FoundNewReplicaSet`, message `Found new replica set "<name>"`. | No ReplicaSet created: rc:475. The condition (`sync.go:101-113`): nowhere | P | ran M26: in the whole package only this old test fails; scenario by reading |
| 3 | TestRequeueStuckRollout | When a Rollout is looked at again for its progress deadline: never without a Progressing condition, when done, timed out or paused; at once when less than a second is left; later otherwise. | progress_logic_test.go:56-137, 152-153 | E | ran M3, M3b |
| 4 | TestSetReplicaToDefault | A Rollout without `spec.replicas` gets `spec.replicas: 1` written. | rc:533-540 | E | reading |
| 5 | TestSyncHandlerLogsUnderlyingErrorFromNewRolloutContext | The first status write of a new Rollout fails: the pass returns the error, and the log line `newRolloutContext returned nil: <the error>` is a warning for a conflict and an error otherwise, and contains the text of the error. | Level and beginning of the line: rc:405, 414-416; the retry: rc:417-429. That the line carries the error: nowhere | P | reading |
| 6 | TestSwitchInvalidSpecMessage | An InvalidSpec condition whose reason changes is replaced, not added to; `status.message` follows; message for a missing selector. | rc:358-375, rc:288-291 | E | reading |
| 7 | TestInvalidWorkloadRef | A workloadRef that cannot be resolved (not found): InvalidSpec with `The Rollout "foo" is invalid: … not found`, phase Degraded, the pass returns no error. | rc:293-313, 331-342 | E | reading |
| 8 | TestPodTemplateHashEquivalence | Two pod templates that say the same in other words (`2000m`/`2`) give a ReplicaSet of the same, pinned name. | sync_logic_test.go:267, 272 | E | ran M25 |
| 9 | TestNoReconcileForDeletedRollout | A Rollout with a deletion timestamp (and no strategy) gets no call at all. | rc:166-202 | E | reading |
| 10 | TestComputeHashChangeTolerationBlueGreen | A ReplicaSet with the Rollout's template under a hash the controller would not compute is the Rollout's ReplicaSet: none is created, the status keeps that hash, only `observedGeneration` is patched. | rc:472-475, 483, 511-514 | E | reading |
| 11 | TestComputeHashChangeTolerationCanary | The same for canary. | rc:472-475, 483, 501-503 | E | reading |
| 12 | TestSwitchBlueGreenToCanary | A finished blue-green Rollout whose strategy becomes canary with a step: one status patch with activeSelector removed, selector without hash, `currentStepIndex` = number of steps, `currentStepHash` of the new steps, conditions Available/Completed True and Progressing `ReplicaSetUpdated`; no duration metric. | Step index, selectors, phase, nothing rolled out: rc:592-609. No metric: duration_logic_test.go:173-184 (not named). `currentStepHash` and the conditions: nowhere | P | reading |
| 13 | TestGetReferencedAnalyses | A missing AnalysisTemplate in each of four places gives the field and `AnalysisTemplate '…' not found`. | analysis_logic_test.go:912-934; rc:246-268 | E | ran M24 |
| 14 | TestNewRolloutContextALBStatusNotAliased | The status of a pass does not share `alb`/`albs` with the Rollout. | status_logic_test.go:920-926 | E | ran M4, M4b |
| 15 | TestGetReferencedClusterAnalysisTemplate | Missing ClusterAnalysisTemplate: field and message; present: no error. | analysis_logic_test.go:907, 916-917, 924-925, 932-933; rc:269-274 | E | ran (named test) + reading |
| 16 | TestGetInnerReferencedAnalysisTemplate | A cluster template that refers to templates: one missing at the first level of nesting, one missing at the second level (`first → third → fourth`), all there. | First level: analysis_logic_test.go:936-943. Two levels deep: nowhere | P | ran M14: named tests pass, old "second level" subtest fails |
| 17 | TestGetReferencedIngressesALB | Missing ALB Ingress: an error; present: found. | references_logic_test.go:205-209; rc:275-281 | E | ran M20 |
| 18 | TestGetReferencedIngressesALBMultiIngress | Several ALB Ingresses: both found. (The three failure rows assert "some error" for a Rollout that is not in the fake clientset; see 21.) | references_logic_test.go:210-219 | E | ran |
| 19 | TestGetReferencedIngressesNginx | As 17 for NGINX. | references_logic_test.go:221-225 | E | ran |
| 20 | TestGetReferencedIngressesNginxMultiIngress | As 18 for NGINX. | references_logic_test.go:226-231 | E | ran |
| 21 | TestGetReferencedAppMeshResources | Only the last subtest asserts the lookup: VirtualService and its VirtualRouter are there → one referenced resource, a VirtualRouter. The three "should return error" subtests pass with the lookup removed: the error they see is `rollouts.argoproj.io "rollout" not found`, the failed status patch of a Rollout that is not in the fake clientset. | "No virtualService in the spec": references_logic_test.go:301-306. VirtualService/VirtualRouter found or missing (`controller.go:737-751`): nowhere; `TestAppMeshCanaryRollout` is in `expected-skips.txt` | P | ran M1, M1b, probe |
| 22 | TestGetAmbassadorMappings | Only that `newRolloutContext` returns some error. It still passes when a missing Mapping is no error at all (same failed status patch as in 21). | (references_logic_test.go:295-300 asserts the "no mapping named" error, which the old test did not) | 0 | ran M2, probe |
| 23 | TestRolloutStrategyNotSet | No strategy: status message with `missing field '.spec.strategy.canary or .spec.strategy.blueGreen'`. | rc:282-286, 336-341 | E | reading |
| 24 | TestSyncHandlerStaleCacheGuard | A Rollout that the cache has in an older version than the controller last wrote: `StaleCacheError`. | controller_logic_test.go:41-44 | E | ran M5 |
| 25 | TestRun | Nothing: starts the controller and stops it. | — | 0 | reading |

### ephemeralmetadata_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 26 | TestSyncCanaryEphemeralMetadataInitialRevision | The first ReplicaSet of a canary is created with `stableMetadata` in its pod template. | The pods have it: e2e/canary_test.go:378. The ReplicaSet as created: sync_logic_test.go:166, 219 (not named) | E | reading |
| 27 | TestSyncBlueGreenEphemeralMetadataInitialRevision | The same with `activeMetadata`. | e2e/bluegreen_test.go:117; sync_logic_test.go:168, 219 (not named) | E | reading |
| 28 | TestSyncCanaryEphemeralMetadataSecondRevision | Second revision: the new ReplicaSet is created with `canaryMetadata`; the stable ReplicaSet, which has none, **is updated** (pod template gets `role: stable`) and so are its two pods. | Pods: e2e/canary_test.go:384-417. That the ReplicaSet's template is written (`ephemeralmetadata.go:116-123`): nowhere | P | ran M27: in the whole package only the two old tests fail; e2e by reading |
| 29 | TestSyncBlueGreenEphemeralMetadataSecondRevision | The same for preview/active. | Pods: e2e/bluegreen_test.go:123-157. ReplicaSet template: nowhere | P | as 28 |
| 30 | TestReconcileEphemeralMetadata | Only `err == nil`, twice, for a Rollout that **has** canary and stable metadata (both empty), on ReplicaSets without pods. | — (the plans of both states are at ephemeralmetadata_logic_test.go:58-69) | 0 | reading; ran M6 |
| 31 | TestSyncCanaryEphemeralMetadataReplicaSetAlreadyPatched | The ReplicaSet has the metadata, one pod does not: that pod is updated, the ReplicaSet and the other pod are not. | rc:641-678 | E | reading |
| 32 | TestSyncBlueGreenEphemeralMetadataReplicaSetAlreadyPatched | The same for blue-green. | rc:641-678, 689-694 | E | reading |
| 33 | TestSyncEphemeralMetadata | A pod update that fails with a conflict is tried again and the pod gets the label. | rc:643, 653-677 | E | reading |
| 34 | TestReconcileEphemeralMetadataSkipsWhenNotConfigured | No ephemeral metadata: no pods are listed. | Empty plan: ephemeralmetadata_logic_test.go:56-57; 154-155 | E | ran M6 |
| 35 | TestSyncEphemeralMetadataSkipsPodListOnZeroReplicaRS | A ReplicaSet scaled to zero: its pods are not listed. | The predicate: ephemeralmetadata_logic_test.go:174-187. That the sync uses it (`ephemeralmetadata.go:125`): nowhere | P | ran M7: named tests pass, old test fails |

Rows 31-33 rest on `TestRolloutEphemeralMetadataPutBackCanary/BlueGreen`; per the brief the Canary one has not passed since its last change, and both share one helper.

### replicaset_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 36 | TestGetReplicaSetsForRollouts | Own ReplicaSet returned; one of another owner with the same labels not; an orphan with the labels adopted; others left. | rc:477-495 | E | reading |
| 37 | TestGetReplicaSetsForRollouts_ReturnsCopy | The ReplicaSets of a pass are copies of the cached ones. | replicaset_logic_test.go:676-681 | E | ran M8 |
| 38 | TestReconcileNewReplicaSet | (a) the new ReplicaSet is updated to the Rollout's size (12→10, 8→10, nothing at 10); (b) after an abort with a delay: to 0 when the deadline is past, held before it, held and given a deadline when it has none; (c) the deadline cannot be written → error. | (b): replicaset_logic_test.go:92-104, 144-175. (a): only by tests not named (e2e/rollout_canary_bluegreen_test.go:513-518, e2e/canary_test.go:103-111). (c): nowhere | P | ran M23 + reading |
| 39 | TestReconcileNewReplicaSetAbortDelaySyncsReplicasAnnotation | While the ReplicaSet is held, its desired-replicas annotation follows `spec.replicas` and its size stays; in two states: no deadline yet, and waiting for the deadline. | Named tests assert `hold` only (replicaset_logic_test.go:144-165). Waiting state: rc:718-730 (not named). No-deadline state (`replicaset.go:236`): nowhere | P | ran M9, M9b: named tests pass both; each fails its subtest of the old test |
| 40 | TestAbortScaleDownDelayDoesNotWedgeScalingEvent | Aborted canary with traffic routing whose replicas change **while the canary has no deadline yet**: annotation synced, size kept, deadline added, status written. | rc:717-743, for a canary that already has its deadline (set in the pass after the abort, before `Degraded` shows) | P | ran: old test passes M9 and fails M9b, so it is the no-deadline branch; scenario by reading |
| 41 | TestReconcileOldReplicaSet | Only the returned bool: an old blue-green ReplicaSet with pods is scaled down, one at zero is not. | fn:913-933 | E | reading |
| 42 | TestIsReplicaSetReferenced | 13 cases of status hashes and Service selectors. | replicaset_logic_test.go:471-503 | E | ran M15 |
| 43 | TestIsReplicaSetReferencedByIstioDestinationRule | 10 cases. | 9 of them: replicaset_logic_test.go:515-538. "Traffic routing that is not Istio": nowhere in the table | P | ran M10: named test passes without the nil check, old test panics |
| 44 | TestScaleDownProgressively | With `scaleDown: progressively` the Deployment is scaled to replicas − ready, to 0 when Healthy, left at revision 2. | The number: replicaset_logic_test.go:599-623, 646-648. That the Deployment is written: fn:1548-1602 (not named; the final 0 only) | P | ran M13: named test passes, old test fails |

### restart_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 45 | TestRestartReconcile | No restart when already restarted; older pod evicted; eviction error returned; `restartedAt` set when no pod is older (also at equal times, also with no pods). | rc:870-900; restart_logic_test.go:46-47, 69-70 | E | reading + ran units |
| 46 | TestRestartReplicaSetPod | (i) older pod evicted and `restartedAt` set; (ii) nothing to evict → `restartedAt` = `restartAt`; (iii) pods cannot be listed → error and `restartedAt` not set; (iv) a pod outside the selector is not evicted. | Named tests: candidates only (restart_logic_test.go:46-75). (i), (ii): rc:890-900 (not named). (iii) (`restart.go:74-77`): nowhere. (iv) cannot arise on a cluster | P | ran M11, M12 + reading |
| 47 | TestRestartDoNotDeleteOtherPods | A pod of another ReplicaSet with the same labels is not evicted. | restart_logic_test.go:150-162 | E | ran M12 |
| 48 | TestRestartMaxUnavailable | How many pods one pass evicts for `maxUnavailable`; `restartedAt` only when none is left; a requeue otherwise. | Allowance and candidates: restart_logic_test.go:46-75. What the controller evicts, `restartedAt`, the retry: fn:247-306 and rc:890-900 (not named) | P | ran M11: named tests pass, old test fails |
| 49 | TestRestartRespectPodDisruptionBudget | An eviction refused for a PodDisruptionBudget is no error and is tried again. | fn:363-369 | E | reading |

### scale_utils_test.go, stages_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 50 | TestScaleDeployment | To 0; negative → 0; same size → unchanged; Deployment cannot be read → error; update fails → error. | fn:1545; replicaset_logic_test.go:646-648; e2e/controller_faults_test.go:106-173. Read error (`scale_utils.go:12-16`): nowhere | P | reading |
| 51 | TestCanaryStageSyncFailurePreservesNewRS | The two canary stages that sync the ReplicaSet: when the sync fails they end the pass without a status sync, with the error, and leave `c.newRS` as it was. | What a failed ReplicaSet update does on a cluster: rc:967-998. But there the error is returned by `isScalingEvent` (`context.go:83-86`) before any stage runs. The stages' own branches (`stages.go:95-104, 110-118`): nowhere | P | ran M19: in the whole package only this old test fails; scenario by reading |

### sync_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 52 | TestReconcileRevisionHistoryLimit | Which old ReplicaSets are deleted for the limit. | replicaset_logic_test.go:223-266; rc:928-932 | E | ran M16 |
| 53 | TestPersistWorkloadRefGeneration | `status.workloadObservedGeneration` follows the annotation, and is empty for a template of the Rollout's own. | status_logic_test.go:563-589; fn:1345, 1367, 1434 | E | ran M17 |
| 54 | TestPersistRolloutStatusDurationMetricEmittedAfterPatch | The duration metric is not emitted when the status patch fails, and once when it works; the status says Aborted. | rc:1058-1073; duration_logic_test.go:87-98 | E | reading; per the brief the scenario has not passed since its last change |
| 55 | TestPingPongCanaryPromoteStable | Promotion flips ping to pong. | e2e/aws_test.go:77-94 (both directions) | E | reading |
| 56 | TestCanaryPromoteFull | Full promotion of a canary: no pause, no AnalysisRun, new ReplicaSet at full size; `currentStepIndex` = number of steps, `promoteFull` false. | fn:187-190 (Healthy out of a pause and an abort, no new run). Step index and `promoteFull`: status_logic_test.go:491-506 (not named) | P | reading |
| 57 | TestBlueGreenPromoteFull | Full promotion of a blue-green Rollout: active Service switched, stable = new, no run, `promoteFull` false. | fn:241-244. `promoteFull`: status_logic_test.go:848-854 (not named) | P | reading |
| 58 | TestSendStateChangeEvents | `RolloutPaused` when a pause begins, `RolloutResumed` when it ends, neither when it ends by an abort. | fn:93-115 (the exact list) | E | reading |
| 59 | TestScaleDownDeploymentOnSuccess | Promotion with `scaleDown: onsuccess` scales the Deployment to 0; an error of that fails the pass. | fn:1545; e2e/controller_faults_test.go:168-172 | E | reading |
| 60 | TestIsScalingEventMissMatchedDesiredOldReplicas | A stale desired-replicas annotation on a ReplicaSet that is neither new nor stable is no scaling event: the full pass runs (status replicas 13/13/0, new ReplicaSet scaled to 1). | Nowhere. The row meant for it (replicaset_logic_test.go:354-365) cannot fail: `replicasChanged` is never given that ReplicaSet | N | ran M18: named test passes, old test fails |

### templateref_test.go

| # | Old test | What it asserts | Asserted now | V | How |
|---|---|---|---|---|---|
| 61 | TestResolve_NotSupportedGroup | A workloadRef of an unsupported kind: an error. | templateref_logic_test.go:70-85 | E | ran |
| 62 | TestResolve_NotSupportedKind | Not what its name says: an `apps/v1` Deployment (a supported kind) when discovery lists `apps/v1` without it → NotFound. | Nowhere (`templateref.go:219-221`). `TestWorkloadRefKind` asserts the table of kinds, another branch | N | reading |
| 63 | TestResolve_UnknownAPIResource | A group/version that discovery does not know → that error. | Nowhere (dropped) | N | reading |
| 64 | TestResolve_RefDoesNotExists | The Deployment is not there → NotFound. | fn:1317, 1393 say only "Degraded", which a Rollout without a template is in any case. The message: rc:293-313, 332-334 (not named) | P | reading |
| 65 | TestResolve_DeploymentRef | Template and selector of the Deployment. | templateref_logic_test.go:137-149; fn:1343-1352 | E | ran M22 + reading |
| 66 | TestResolve_ReplicaSetRef | Template of the ReplicaSet. | templateref_logic_test.go:53, 137-149 | E | ran |
| 67 | TestResolveRefDeployment_PodTemplate | Template of the PodTemplate. | templateref_logic_test.go:54, 150-159 | E | ran |
| 68 | TestRequeueReferencedRollouts | A change of the Deployment reaches the Rollout's generation annotation. | fn:1345-1372 | E | reading |
| 69 | TestRequeueReferencedRollouts_InvalidMeta | No panic for something that is no object. | templateref_logic_test.go:213-219 | E | ran |
| 70 | TestResolveNotRef | Without a workloadRef nothing is resolved. | templateref_logic_test.go:33-45 | E | ran |
| 71 | TestResolve_WorkloadWithTemplate | A template next to a workloadRef: `template must be empty for workload reference rollout`. | fn:1276-1280; templateref_logic_test.go:87-98 | E | reading; ran M21 |

For 66 and 67 the lookup through the informer is asserted on a cluster for a Deployment only (fn:1343); the lookup has no code that depends on the kind.

## 2. Gaps

### Asserted nowhere

| # | What is missing | Smallest thing that closes it |
|---|---|---|
| 60 | A stale desired-replicas annotation on a third ReplicaSet must not count as a scaling event. `isScalingEvent` passes only the new and the stable ReplicaSet (`sync.go:336`); nothing asserts that. | A unit test of `isScalingEvent` itself. It needs no client when the new ReplicaSet's annotations are current: I ran such a test (context from `canaryLogicContext` with a third ReplicaSet annotated `5`, `allRSs` filled); it passes, and fails under M18. About 15 lines in `replicaset_logic_test.go`. |
| 51 | The error branches of `canaryStageSyncRevisionOnChange` and `canaryStageSyncReplicaSets`: no status sync, `c.newRS` kept. A failure that lasts is caught in `isScalingEvent` first, so no cluster test can get there. | Keep this one old test until the ReplicaSet write is behind something a test can make fail without a clientset; or write `dropped:` with that reason. The present note says the scenario "asserts what the stages are for", which it cannot. |
| 28, 29 | The controller writes ephemeral metadata into the pod template of an existing ReplicaSet. With that write removed (M27) the pods are still patched and both cluster tests, which look at pods only, would pass (walked through by reading: the stale annotation on the ReplicaSet still removes `role`, and `role2` is never checked to be gone). | In `TestCanaryEphemeralMetadata` and `TestEphemeralMetadata`, after each step, assert `spec.template.metadata.labels` of the ReplicaSet of that revision (`ExpectRS`), e.g. `role2: canary2` and no `role` after the first patch. |
| 39, 40, 38c | (39/40) The annotation sync for a held ReplicaSet that has **no deadline yet** (`replicaset.go:236`). (38c) An error from writing the deadline ends the pass with that error. | One addition to `TestRolloutScaledDuringAbortDelay` or a sibling: `FailControllerCalls{Verb: "patch", Resource: "replicasets"}` before the abort; after the abort assert the canary has no deadline and the fault is hit more than once (38c); scale the Rollout and assert the canary's annotation has the new number and its size is unchanged (39/40); remove the fault and assert the deadline appears. |
| 2 | Progressing condition `FoundNewReplicaSet` / `Found new replica set "<name>"` when a Rollout without a Progressing condition finds its ReplicaSet. | Either wait for that condition in `rcAdoption` between `ApplyManifests` and `WaitForRolloutStatus("Healthy")` (it is written with its own status update, so a watch sees it), or take the building of the condition out into a function and assert it in a unit test. |
| 16 | Validation of templates nested two levels deep (`controller.go:912-920`). | One row in `TestInvalidAnalysisReferences`: a cluster template that refers to `cluster-refers-to-nothing`, want `spec.templates: Invalid value: "missing": ClusterAnalysisTemplate 'missing' not found`; and one with a two-level chain that is all there. |
| 21 | App Mesh: VirtualService or its VirtualRouter missing → InvalidSpec; both there → the VirtualRouter is what is validated. No CI job has the CRDs. | At least a `note:` on the row like the one on `TestGetAmbassadorMappings`. To close it: the two App Mesh CRDs in `test/e2e/crds` and two rows in `TestRolloutInvalidSpec`. |
| 63 | The error for a group/version the server does not serve. The reason given for dropping it does not hold: `workloadRefKind` does not look at the version (`templateref_logic_test.go:55-56` says so), so `apiVersion: apps/v1beta2, kind: Deployment` reaches `ServerResourcesForGroupVersion` (`templateref.go:208`) on every cluster. | A row in `TestRolloutInvalidSpec` with that workloadRef, message matched loosely as for `rc-invalid-workload`. |
| 62 | NotFound when the server's group/version does not list the kind. Cannot happen on a real API server for the three supported kinds. | Change the row to `dropped:` with that reason; it names a test that asserts something else. |
| 12 | `status.currentStepHash` after the switch to canary; conditions Completed=True and Progressing. | In `TestRolloutBlueGreenToCanarySameTemplate`: `assert.Equal(conditions.ComputeStepHash(after), after.Status.CurrentStepHash)` and the Completed condition. Name `rollout:TestStatusDuration` for the metric. |
| 5 | The log line contains the error. | In `TestRolloutFirstStatusWriteFails` look for a line that has both `newRolloutContext returned nil: ` and `injected by the e2e test`. |
| 35 | Pods of a ReplicaSet at zero are not listed. A read, not a write; the fixtures record writes only. | Let `ephemeralMetadataPlan` say for each ReplicaSet whether its pods are gone through, and assert that in `TestEphemeralMetadataPlan`; or accept and say so in the row. |
| 43 | `getIstioDestinationRuleSpec` for traffic routing that is not Istio (`replicaset.go:539`). A panic there would show on a cluster for any canary with another router (`canary.go:123`), by reading. | One row in `TestReplicaSetIsReferenced`: `TrafficRouting: &v1alpha1.RolloutTrafficRouting{}` → false. |
| 46(iii) | A failed pod list ends the restart with an error and without `restartedAt`. | `Fault{Verb: "list", Resource: "pods", Times: 1}` in `TestRolloutRestartAtASetTime`, or `dropped:` with a reason. |
| 50 | An unreadable Deployment is an error of `scaleDeployment`. | A `get deployments` fault in a copy of `TestScaleDownOnSuccessUpdateConflict`, or `dropped:` with a reason. |

### Asserted, but by a test the row does not name (the row is wrong, nothing is lost)

| # | Add to the row |
|---|---|
| 44 | `covered: test/e2e:TestScaleDownProgressively` (it asserts the final 0 only, no size in between) |
| 48 | `covered: test/e2e:TestRolloutRestart`, `scenario: test/e2e:TestRolloutRestartAtASetTime` |
| 46(i, ii) | `scenario: test/e2e:TestRolloutRestartAtASetTime` |
| 56 | `unit: rollout:TestCanaryStatus` |
| 57 | `unit: rollout:TestBlueGreenStatus` |
| 64 | `scenario: test/e2e:TestRolloutInvalidSpec` |
| 39 (waiting state) | `scenario: test/e2e:TestRolloutScaledDuringAbortDelay` |
| 38a | `scenario: test/e2e:TestBlueGreenScaledWhileItWaitsForPromotion`, `covered: test/e2e:TestRolloutScalingWhenPaused` |
| 12 (metric) | `unit: rollout:TestStatusDuration` |
| 26, 27 | `unit: rollout:TestDesiredReplicaSet` (the old assertion exactly; verdict is E without it) |

## 3. Wrong or weak

Ledger rows and notes:

- **TestResolve_UnknownAPIResource** (`dropped`): "no cluster gets there" is wrong; see gap 63.
- **TestCanaryStageSyncFailurePreservesNewRS** (`note`): the scenario does not run the stages' error branches; see gap 51.
- **TestReconcileEphemeralMetadata** (`note`): "a Rollout without ephemeral metadata; the plan for that Rollout is empty" is not the old test. Its Rollout has `CanaryMetadata` and `StableMetadata` set (empty), so `hasEphemeralMetadataConfigured` is true and the plan is not empty (four entries in its first state, three in its second).
- **TestGetAmbassadorMappings** (`note`): the old test did not assert what the note says; it passes with the Mapping lookup neutralised (M2). What the note says is uncovered was uncovered before as well.
- **TestGetReferencedAppMeshResources**: no note, although its one real assertion is covered by nothing (gap 21).
- **TestResolve_NotSupportedKind**: names `TestWorkloadRefKind`, which is about another branch (gap 62).
- **TestIsScalingEventMissMatchedDesiredOldReplicas**: names `TestReplicasChanged`, whose row for it cannot fail (gap 60).
- The eight rows from TestGetReferencedAnalyses to TestGetReferencedAppMeshResources all name the same four unit tests; for each, one of the four is about it.

Named tests that could not fail for the behaviour in question:

- `TestReplicasChanged` / "another ReplicaSet was sized for another number" (replicaset_logic_test.go:354-365): it changes `c.otherRSs` and `c.allRSs` and then calls `replicasChanged(c.rollout, c.newRS, c.stableRS)`.
- `TestPlanPodRestart`: the number "evicted in this pass" is worked out in the test (restart_logic_test.go:119-126) from `plan.canRestart` and `len(plan.candidates)`, repeating the controller's loop instead of running it. With the loop ignoring the allowance (M11) the test passes.
- `TestWorkloadRef` for row 64: `Degraded` at fn:1317 and fn:1393 holds whether or not the missing workload is reported, because the Rollout then has no selector and no template.
- `TestRolloutScaledDuringAbortDelay` (rc:727-732): "held at its size" is asserted only when the read comes more than two seconds before the deadline; otherwise the test logs and goes on. With a delay of 30 seconds that should not happen, but when it does the test passes without its central assertion.
- `TestCanaryEphemeralMetadata` / `TestEphemeralMetadata` for rows 28, 29: pods only (gap 28).

Replacement tests that state as intended something that looks like a defect (their own comments say so):

- `TestNewReplicaSetPlan` / "aborted, the deadline 31 minutes ahead" (replicaset_logic_test.go:183-191): a deadline further away than the informers' resync does not hold the ReplicaSet; the row expects the normal scaling.
- `TestCanaryStatus` / "a full promotion asked of a Rollout that is on its stable version" (status_logic_test.go:522-543): the request stays while pods are missing, "what the code does and not what it says".
- `TestBlueGreenStatus` / "previewReplicaCount: the pod template changes after the checkpoint was passed" (status_logic_test.go:797-814): the checkpoint is not reset with the template.
- `TestBlueGreenStatus` / "the active Service has no hash in its selector, in the middle of an update" (status_logic_test.go:816-832): the new version is made stable although it waits for a promotion.
- `TestReferencedIngresses` (references_logic_test.go:229) pins the field path `…nginx.StableIngresses` with a capital S, and `TestRolloutInvalidSpec` (rc:285) pins `spec.strategy.strategy: Required value`. The old tests did not assert either string in full. Both look like slips in the messages.

Other:

- The scenarios that rows 5, 9, 31-33, 45, 51 and 54 rest on need the controller inside the test binary and are skipped in the other CI job (`expected-skips-external.txt`).
- The new `*_logic_test.go` files use helpers that live in the old files. Deleting the old tests must leave them:
  - `canary_test.go`: `newCanaryRollout`, `bumpVersion`
  - `bluegreen_test.go`: `newBlueGreenRollout`
  - `controller_test.go`: `newReplicaSet`, `newReplicaSetWithStatus`, `updateCanaryRolloutStatus`, `updateBlueGreenRolloutStatus`
  - `service_test.go`: `newService`
  - `analysis_test.go`: `analysisTemplate` and its relatives

## 4. Counts

| Verdict | Count | Tests (numbers of the table) |
|---|---|---|
| equivalent | 45 | 1, 3, 4, 6-11, 13-15, 17-20, 23, 24, 26, 27, 31-34, 36, 37, 41, 42, 45, 47, 49, 52-55, 58, 59, 61, 65-71 |
| partial | 20 | 2, 5, 12, 16, 21, 28, 29, 35, 38, 39, 40, 43, 44, 46, 48, 50, 51, 56, 57, 64 |
| not covered | 3 | 60, 62, 63 |
| nothing to cover | 3 | 22, 25, 30 |
| not reviewed | 0 | |

- Partial with nothing lost (row to be corrected only): 44, 48, 56, 57, 64.
- Partial or not covered with something asserted nowhere: 2, 5, 12, 16, 21, 28, 29, 35, 38, 39, 40, 43, 46, 50, 51, 60, 62, 63.
- Of those I would not delete the old test before the gap is closed for 60, 51, 28/29, 39/40 and 2. The rest are an error path, one table row, or a line of a log.

## What I ran

All in `work-3/wt`, each change reverted afterwards (`git status` clean at the end).

| | Change to production code | Named new test(s) | Old test(s) |
|---|---|---|---|
| M1 | `getReferencedAppMeshResources` looks nothing up | "App Mesh without a virtual service" fails | success subtest fails; the three error subtests pass |
| M1b | the VirtualRouter found is not returned | pass | success subtest fails |
| M2 | a missing Ambassador Mapping is no error | pass | TestGetAmbassadorMappings passes |
| probe | print the error of the old failure subtests (Ambassador, App Mesh, NGINX, ALB several) | | all: `rollouts.argoproj.io "rollout" not found` |
| M3, M3b | `requeueStuckRollout`: threshold; pause ignored | fail | |
| M4, M4b | `alb` / `albs` shared with the Rollout | fail | |
| M5 | stale-cache guard off | fails (nil pointer) | |
| M6 | `hasEphemeralMetadataConfigured` always true | fail | |
| M7 | no early return for a ReplicaSet at zero | pass | TestSyncEphemeralMetadataSkipsPodListOnZeroReplicaRS fails |
| M8 | own ReplicaSets not copied | fails | |
| M9 | no annotation sync while waiting for the deadline | pass | SyncsReplicasAnnotation fails; DoesNotWedge passes |
| M9b | no annotation sync before the deadline is added | pass | both fail |
| M10 | no nil check for Istio in `getIstioDestinationRuleSpec` | TestReplicaSetIsReferenced passes | panics |
| M11 | the restart loop ignores the allowance | pass | TestRestartMaxUnavailable fails |
| M12 | `podsOfReplicaSets` returns every pod | fails | |
| M13 | `reconcileNewReplicaSet` never scales the Deployment | TestMigratedDeploymentScale passes | TestScaleDownProgressively fails |
| M14 | nested cluster templates looked up one level deep | pass | "second level - fail" fails |
| M15 | preview selector is no reference | fails | |
| M16 | old ReplicaSets with pods are deleted | fails | |
| M17 | `workloadObservedGeneration` not cleared | fails | |
| M18 | `isScalingEvent` looks at every ReplicaSet | TestReplicasChanged passes | TestIsScalingEventMissMatchedDesiredOldReplicas fails; so does my probe test of `isScalingEvent` |
| M19 | `canaryStageSyncReplicaSets` on error: `newRS = nil`, go on to the status sync | whole package: nothing new fails | only TestCanaryStageSyncFailurePreservesNewRS |
| M20-M25 | missing Ingress no error; template next to a workloadRef accepted; workload selector not taken; past deadline does not scale down; missing AnalysisTemplate no error; hash of the struct in memory | each fails its named test | |
| M26 | another reason for the found-ReplicaSet condition | whole package: nothing new fails | only TestAdoptReplicaSet |
| M27 | ephemeral metadata never written to the ReplicaSet | whole package: nothing new fails | only the two SecondRevision tests |

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `edb51dba`. What was changed for it is in `3435fdd1`, `231e82ca`
(unit tests), `29131ed0` (cluster tests) and the commit that adds this file
(the rows of the ledger).

| Point of the review | What was done |
|---|---|
| 60, a ReplicaSet in between with an old annotation is no scaling event | `TestScalingEventIsAboutTheNewAndTheStableReplicaSet` calls `isScalingEvent` itself (3 of 3 seeded mistakes). The row of `TestReplicasChanged` that could not fail is gone |
| 51, what the two stages do when the sync of the ReplicaSet fails | The old test stays, on its fake clientset: nothing else reaches those branches, and the note on its row was wrong about the scenario |
| 28, 29, ephemeral metadata in the pod template of a ReplicaSet that exists | A new scenario, `TestRolloutEphemeralMetadataIsInThePodTemplates`: the template of each ReplicaSet at an update and after the promotion, when it is rewritten |
| 39, 40, 38c, a held ReplicaSet that has no deadline yet, and a deadline that cannot be written | A new scenario, `TestRolloutAbortedCanaryWhoseDeadlineCannotBeWritten`, as the review proposed: the patch fails, the controller tries again, the ReplicaSet is told a new size and keeps its own, and gets its deadline once the patch works |
| 2, the condition "Found new replica set" | `TestRolloutNotesItsReplicaSetInTheProgressingCondition`, with the status patches failing so that the condition can be read |
| 16, templates nested two levels down | Two rows of `TestInvalidAnalysisReferences` |
| 21, App Mesh lookups | The old test stays, on the fixture, until the traffic routers are done: its last case is the only test of the lookup, and no cluster of the CI has the CRDs. The note on its row says what its other three cases really see |
| 63, a group and version the server does not serve | A row of `TestRolloutInvalidSpec`, a Deployment in `apps/v1beta2`. The row of the ledger is no longer `dropped` |
| 62, a kind the server's group does not list | `dropped` on its row, with the review's reason. The test itself is still there, like `TestRun`, until the dropped rows are accepted |
| 12, the step hash and Completed after the switch to canary | Asserted in `TestRolloutBlueGreenToCanarySameTemplate` |
| 5, the log line carries the error | `TestRolloutFirstStatusWriteFails` looks for the line with the error of the fault in it |
| 35, the pods of a ReplicaSet at zero are not listed | `TestSyncEphemeralMetadataOfAReplicaSetThatHasIt` calls the sync on a context without a client: for a ReplicaSet at zero it returns, for one with a pod it goes for the pods (3 of 3 seeded mistakes) |
| 43, traffic routing that is not Istio's | A row of `TestReplicaSetIsReferenced` |
| 46 (iii), a failed list of the pods | `TestRolloutRestartAtASetTime` has the first two lists fail |
| 50, a Deployment that cannot be read | A new test next to its twin, `TestScaleDownOnSuccessWaitsForAReadableDeployment` |
| Rows that do not name the test that asserts the behaviour | Each named test is added to its row |
| Notes that were wrong (TestReconcileEphemeralMetadata, TestGetAmbassadorMappings, TestCanaryStageSyncFailurePreservesNewRS) and the reason of TestResolve_UnknownAPIResource | Rewritten |
| `TestPlanPodRestart` works out the number of evictions itself | Left. The loop spends its allowance only on evictions that worked, so the number depends on the answers of the API server; `TestRolloutRestart` on a cluster is what fails when the loop ignores the allowance (seeded bug 18), and the row names it |
| `TestRolloutScaledDuringAbortDelay` passes without its main assertion when the deadline is read late | It fails then |
| The two messages that look like slips (`nginx.StableIngresses`, `spec.strategy.strategy`) | Listed in `results.md`; the tests state what the controller says |
| Helpers the new tests use live in the old files | The deletion keeps them |

The cluster tests that are new or changed ran three times on the fork with
reruns off: all 19 pass 3 of 3 (fork run 46319089405, commit `29131ed0`, Kubernetes 1.37, controller inside the test binary).
