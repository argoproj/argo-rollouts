<!--
Written by a separate agent, from the tests and the code at `3f27d1dc` (the
merge of upstream `c31a846d`, which brought the RolloutPlugin feature),
before any replacement was written. It is one of two surveys for the seventh
step of the test migration, this one of the unit tests of the built-in StatefulSet plugin, `rolloutplugin/plugins/statefulset/plugin_test.go` (12 tests, and 25 tests of the feature that use no fake); the other is
`test/migration-reports/rolloutplugin/survey-controller.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: unit tests of the built-in StatefulSet plugin of RolloutPlugin, and the feature's other test files without a fake, agent b

Facts and a suggestion per test, from the tests and the code at `3f27d1dc`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `b-work` is clean again (`git status --short` prints nothing).

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in a test run or in what `percover` recorded:
  - `go test -v -count=1 ./rolloutplugin/plugins/statefulset/`: 12 top-level tests, 48 subtests, all pass, 0.17 s. Also passes with `-count=3 -shuffle=on` and with `-race`.
  - `percover -pkg ./rolloutplugin/plugins/statefulset`: 12 tests run one by one, none fails alone; together they execute 140 of the package's 225 blocks (213 of 313 statements, 68.1 %). "Only this test" means: of the 12 tests, only this one executes the block.
  - The other six files: `go test -v -count=1` of the 25 tests (with `-run` for the files that share a package with other tests), all pass; `plugin/client` takes 8.1 s.
- **[probe]**: seen in a throwaway test appended to `plugin_test.go`, or a throwaway change of `plugin.go`, undone with `git checkout`. Only the texts and logs are kept.
  - P1: `availableUpdatedPods` counts every pod on the update revision, available or not (`if true || podutil.IsPodAvailable(...)`); then `TestVerifyWeight`.
  - P1b: the "not ready" row of `TestVerifyWeight` with `currentRevision: stable` added, under P1's change; and `podsBelowPartitionPending` for the original row.
  - P2: `Abort` goes on after blocking the partition instead of returning; then `TestAbort_PatchesPartitionBeforeDeletingPods` and `TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch`.
  - P3, P3b: what the fake client stores after an apply of partition 0 (from 3, and on a StatefulSet without a partition), and for `newSts()` without replicas or update strategy.
  - P4: `GetResourceStatus` without the version-tracker condition; then all tests.
- **[e2e?]**: whether the e2e suite executes a block, judged by reading `test/e2e/rolloutplugin_test.go` and the code; there is no e2e cover profile with this code. "Not determined" where reading cannot tell.

**Files I left behind**, all under `<scratch>/p7-survey/b-out/`:
- `survey.md` (this text)
- `percover/statefulset.json`, `statefulset.log`, `statefulset-all.cover` (one `go test -coverprofile` of the package), `statefulset-analysis.txt` (per test: functions, only-this-test blocks; blocks no test executes)
- `tools/cov.py` (that analysis), `tools/tests.py` (line and body lines per test), `tests.tsv`
- `logs/run-*.log` (the test runs)
- `probe/P1.log`, `P1-plugin_test.go.txt`, `P2.diff`, `P2.log`, `P3.log`, `P4.diff`, `P4.log`, `probe-tests.go.txt`

**Abbreviations.** `pt` = `rolloutplugin/plugins/statefulset/plugin_test.go`; line numbers without a file are of `rolloutplugin/plugins/statefulset/plugin.go`; `rpt` = `test/e2e/rolloutplugin_test.go`; `ctl` = `rolloutplugin/controller.go`; `crp` = `controller/rolloutplugin.go`; "the fake" = `sigs.k8s.io/controller-runtime@v0.22.5/pkg/client/fake`.

**Columns.** How: R = return value or field, A = API calls made ("absence" when the point is that there is none), P = content of an apply or of the object read back, L = a log entry, S/Q/E/M = status written, requeue, event, metric (none of these four occurs in this file). Body lines = from the `func` line to its closing brace [ran: counted by script]; subtests = `--- PASS` lines below the test [ran].

## Numbers

| File | Top-level tests | Subtests [ran] | Stands on |
|---|---|---|---|
| `rolloutplugin/plugins/statefulset/plugin_test.go` | 12 | 48 | the fake controller-runtime client (9 tests), of which 7 with interceptors and 2 with `WithReturnManagedFields`; nothing (3) |
| `rolloutplugin/plugin_manager_test.go` | 4 | 0 | a hand-written `ResourcePlugin`; a stubbed package variable |
| `rolloutplugin/rpc_wrapper_test.go` | 2 | 2 | a hand-written `types.RpcResourcePlugin` |
| `rolloutplugin/plugin/client/client_test.go` | 13 | 0 | go-plugin in the test process, or a plugin binary built by the test |
| `rolloutplugin/plugin/rpc/rpc_test.go` | 1 | 0 | go-plugin's in-process RPC connection |
| `pkg/apis/rollouts/validation/validation_rolloutplugin_test.go` | 2 | 8 | nothing |
| `utils/conditions/rolloutplugin_test.go` | 3 | 24 | the process-wide clock of `utils/time` |
| Total | 37 | 82 | |

The brief gives 13 top-level tests for `plugin_test.go`; there are 12 [read: `grep '^func Test'`; ran: 12 `--- PASS` lines, and percover's 12].

## 1. Facts about the set-up

### What the plugin takes and does [read]

- **Construction.** `NewPlugin(logCtx, restConfig, args)` (`:72-104`) parses `--loglevel` and `--logformat` and stores the controller's rest config; it creates no client. `Init(ctx, namespace)` (`:395-455`) builds a controller-runtime cache on that config (scoped to `namespace` unless it is all namespaces; a transform drops pod specs and managedFields), a client that reads typed objects from that cache and writes to the API server, and an `apiReader` that reads the API server directly. The plugin takes no recorder, no metrics server, no plugin manager and no clock; `availableUpdatedPods` reads the real clock (`metav1.Now()`, `:609`).
- **Who calls it.** The controller registers it from a `resourcePlugins` entry `builtin://statefulset` (`crp:136-147`) and calls `Init` once it leads (`crp:237` → `rolloutplugin/plugin_manager.go:139-158`). Then, per reconcile: `Validate` (`ctl:415`), `GetResourceStatus` (`ctl:451, :588`, and in `reconcileAbort` `ctl:160`), `SetWeight` on every pass of a step, also on pause and analysis steps with the weight of the last `setWeight` (`ctl:1088-1104`), `VerifyWeight` on a `setWeight` step (`ctl:1107`), `PromoteFull` after the last step on every pass until converged (`ctl:1009`), `Abort` through `abortRollback` (`ctl:140-149`), `Restart` only on an aborted rollout (`ctl:459`, `:1279-1297`), `DeletionCleanup` from the finalizer (`ctl:334`).
- **Methods take** `ctx` and the `*v1alpha1.RolloutPlugin`, of which they read the namespace and `spec.workloadRef.name`; `Validate` and `DeletionCleanup` also `apiVersion`/`kind`, `Validate` `spec.plugin.config`, `PromoteFull` `status.updatedRevision`.
- **Reads and writes.** StatefulSets and pods are read from the cache (`:232`, `:309`); the live StatefulSet only for its managedFields (`:184`, `:772`). Writes are server-side applies as `argo-rollouts-statefulset-plugin` of the partition and the annotation `rolloutplugin.argoproj.io/partition` together (`:142-167`, forced), an empty apply that releases them (`:781-793`, not forced), and pod deletes with a UID precondition (`:321-328`).
- **Version tracker.** After each apply the plugin records the answer's resourceVersion per StatefulSet UID (`:221-223`); `GetResourceStatus` reports Ready only once the cached StatefulSet is at least that version (`:491`). `SetWeight`, `VerifyWeight`, `PromoteFull` and `Abort` do not consult it.

### What the tests stand on [read]

- **`newPlugin(t, objs...)`** (`pt:102-111`): `fake.NewClientBuilder()` with a scheme of apps/v1 and core/v1, the objects, and the interceptor of `partitionRecorder`; returns `&Plugin{logCtx, client}`. No `apiReader`, no rest config, no `Init`. Used by `TestSetWeight`, `TestVerifyWeight`, `TestPromoteFull_SetsPartitionToZero`, `TestGetResourceStatus`, `TestRestart_BlocksPartition`.
- **`partitionRecorder`** (`pt:73-99`): a Patch interceptor that records the `int32` partition of each unstructured patch and passes the call on unchanged. It records; it injects nothing.
- **Fakes built in the test body**: `TestSetWeight_WarnsWhenPartitionOverridden` (`pt:238-244`, `WithReturnManagedFields`, the same client as `apiReader`, a logrus test hook); `TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch` (`pt:495-517`, Get and Patch interceptors that rewrite the resourceVersion); `TestDeletionCleanup` (`pt:629-650`, `WithReturnManagedFields`, Get and Patch interceptors that inject "connection refused" and record patch types); `TestAbort_PatchesPartitionBeforeDeletingPods` (`pt:728`, plain).
- **Object builders**: `newSts` with options (`pt:32-66`) builds a StatefulSet `default/sts` with only the fields given; `readyPod`, `podsOnRevision`, `notReady`, `readySince`, `terminating` (`pt:204-231, :702-713`) build pods with a revision label and a Ready condition. `testRP` (`pt:113-124`) is a RolloutPlugin `default/rp` whose workloadRef has only a name.
- **Time**: no fake clock. The minReadySeconds rows set `LastTransitionTime` to `time.Now()` minus 5 s or 60 s against 30 s (`pt:336, :344`); the plugin compares with the real clock.

### The fake client against the API server

- **Server-side apply is real merge logic**: the fake's tracker is `NewFieldManagedObjectTracker` with client-go's type converter (`fake/client.go:295-312`) [read], so ownership and removal of fields follow structured-merge-diff as on the API server; managedFields are returned only with `WithReturnManagedFields` (`:262-264`) [read].
- **No defaulting**: `newSts()` stays without `spec.replicas`, with an empty update-strategy type and no pod management policy [probe P3]. The API server sets replicas 1, type RollingUpdate with partition 0, and OrderedReady (`k8s.io/kubernetes@v1.34.5/pkg/apis/apps/v1/defaults.go:100-142`) [read].
- **No generation**: the fake never sets `metadata.generation` [read: no `Generation` in `fake/client.go`]; seeded objects have generation 0 and keep it after an apply. On the API server a partition change bumps it and the StatefulSet controller's `observedGeneration` lags.
- **Delete preconditions**: only a resourceVersion precondition is checked (`fake/client.go:937-957`) [read]; the plugin's UID precondition is ignored.
- **System fields**: UID empty unless the test sets it; resourceVersion 999 for seeded objects [probe P3; read `fake/client.go:355`]. The API server would not create a pod that is already terminating: the create handler clears `deletionTimestamp` (`k8s.io/apiserver@v0.34.5/pkg/endpoints/handlers/create.go:171`, `registry/rest/meta.go:30-35`) [read].
- **No validation**: nothing refuses, for example, a partition on an OnDelete StatefulSet; no test tries.
- **No cache**: every read sees the last write at once. The plugin reads through a cache in production, so "the second call sees the first call's write" is a property of the fake.
- **Status**: StatefulSet and pod status are whatever the test seeds; on a cluster the StatefulSet controller writes `currentRevision`, `updateRevision`, the replica counts and `observedGeneration`, and kubelet writes pod conditions.

### The e2e harness, as far as this plugin needs it [read]

- **Faults reach the plugin's writes and live reads, not its cached reads.** The plugin's config is `crp:140` `statefulset.NewPlugin(logCtx, config, args)`, the same `config` that `ctrl.NewManager` gets (`crp:126`). It is `rest.CopyConfig(opts.RESTConfig)` plus a metrics wrapper (`controller/options.go:171, :176`); `opts.RESTConfig` carries `calls.wrap` (`test/fixtures/controller.go:130, :133`). `CopyConfig` keeps `WrapTransport` (`client-go@v0.34.5/rest/config.go:692`), and controller-runtime builds both the client and the cache with `rest.HTTPClientFor(config)` (`client/client.go:125-127`, `cache/cache.go:537-539`, `cluster/cluster.go:254`), which applies it. So the RolloutPlugin manager's client and the plugin's clients both go through the fault transport. But the in-process controller runs with `Namespace: metav1.NamespaceAll` (`controller/options.go:141`), so the plugin's cache lists and watches across namespaces; such calls have no namespace and pass the transport untouched (`test/fixtures/apicalls.go:337`). Hence a `Fault` can fail the plugin's applies (`patch statefulsets`), pod deletes (`delete pods`) and `apiReader` GETs (`get statefulsets`, which may also hit other live GETs of the controller in the namespace), and `ControllerWrites()` lists the applies and deletes (verb, resource, name, status, time; no body). Reads of StatefulSets and pods by `p.client` cannot be failed.
- **`ControllerLog()`** keeps a line only when its entry has a `namespace` field (`test/fixtures/controller.go:352-355`). The plugin's base entry has only `plugin` (`rolloutplugin/plugin_manager.go:194`); lines with `namespace` are the override warning (`:177-193`), `PromoteFull`'s (`:635`), `Restart`'s first (`:747-750`) and `DeletionCleanup`'s last (`:795`). The pod-deletion line (`:322`), "Successfully set partition" and `VerifyWeight`'s lines do not reach `ControllerLog`.
- **Helpers**: `ApplyStatefulSetPartition(partition, manager)` applies without force and fails if another manager owns the partition with another value (`test/fixtures/when.go:1044-1056`); `WaitForStatefulSetPartition`, `ScaleStatefulSet`, `UpdateStatefulSetImage`, `DeleteRolloutPlugin` (waits until the finalizer has run). `ExpectStatefulSetPartition` reads an unset partition as 0 (`then.go:660-674`).
- **Component harness**: `NewPlugin` needs a `*rest.Config`. `test/fixtures/component.go` exports clients only; the recording config is unexported (`recordingConfig`, `:108-117`) and there is no config for an impersonated user. A component test of this plugin needs a harness addition.
- **The e2e config** enables the plugin without args (`test/e2e/rolloutplugin/argo-rollouts-config.yaml`), applied by `make setup-e2e` in CI (`Makefile:309`, `.github/workflows/testing.yaml:347`). `TestRolloutPluginRpcBasicCanary` uses `resource/e2e-test`, a separate implementation (`test/cmd/resource-plugin-e2e/internal/plugin/plugin.go`) that executes nothing of `plugin.go`. No RolloutPlugin test is on an expected-skip list.

### What the e2e suite executes of `plugin.go` [e2e?, by reading]

- Every run: `NewPlugin` without args, `Init`, `WatchedGVK`, `Validate` (accepting), `GetResourceStatus`, `SetWeight`, `VerifyWeight`, `PromoteFull` (patch to 0, then the blocking apply once converged), `patchPartition`, the tracker.
- `Abort` with exactly one canary pod (every e2e abort; B3); its waits for a missing and a not-Ready pod: likely, not determined.
- `syncPodsToPartition`'s rollback of a pod below the partition: `TestRolloutPluginScaleDuringCanary` (rpt:2134) cannot reach its assertion without it [inference: 50 % of 4 puts pods 2 and 3 on the new revision; at 6 replicas the partition is 3 and pod 2 must go back, which the StatefulSet controller does not do for a pod below the partition].
- `DeletionCleanup` with the plugin as sole and as shared owner (rpt:1926, rpt:1957).
- `Validate` refusing a config (rpt:1064).
- Never, by reading: `NewPlugin` with args or bad args, `Validate` refusing a kind, `rejectOnDelete`'s error, `ordinalStart` other than 0, minReadySeconds, the not-Ready deletion in `syncPodsToPartition`, any error path of the plugin (no RolloutPlugin test injects a fault).

## 2. One row per test

### `rolloutplugin/plugins/statefulset/plugin_test.go` (12)

| # | Test (line, body lines; subtests) | Fake? | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|---|
| F1 | pt:126 TestSetWeight (77; 8) | yes: `newPlugin` | SetWeight applies the partition `replicas − ceil(replicas × weight / 100)`: 50 % of 4 → 2, 10 % of 3 → 2 (rounded up so one pod moves), 100 % → 0, weight 0 → MaxInt32; not offset by `spec.ordinals.start`. Nothing is applied when the partition already has that value, an unset partition counting as 0. | A (partition of each apply; absence in rows 4, 5) | the record-only interceptor; objects the API server stores otherwise: no `updateStrategy.type` in every row (defaulted to RollingUpdate, partition 0), no `spec.replicas` in row 7 (defaulted to 1), generation 0 | SetWeight, getStatefulSet, desiredPartition, updatedCountForWeight, ceilDiv, partitionOf, replicasOf, patchPartition, recordWrite; warnIfPartitionOverridden returns at the missing annotation; syncPodsToPartition returns at its first check (no revisions). Only this test: `:290` (replicasOf of nil = 1, row 7) | partly. TestRolloutPluginStatefulSetPartition (rpt:1866) asserts partition 2 at 50 % of 4; TestRolloutPluginStepsChangedMidRollout (rpt:2098) waits for 2, then 1 at 75 % of 4; TestRolloutPluginScaleDuringCanary (rpt:2134) 2, then 3 at 50 % of 6; TestRolloutPluginAbortIgnoredWhenFullyUpdated (rpt:2056) asserts current = update revision after `setWeight: 100` of 2 (needs partition 0). Missing: rounding up (no e2e weight leaves a remainder), ordinal start, weight 0, the absence of an apply | PURE G-STS-SEAM, rows 1-6 and 8, body as it is. DROP row 7 (C3). A table over `desiredPartition` would also do for rows 1-3, 6, 8; the seam keeps rows 4, 5 as assertions on calls |
| F2 | pt:237 TestSetWeight_WarnsWhenPartitionOverridden (46) | yes: built in the body, `WithReturnManagedFields`, as client and `apiReader` | The plugin's own step change (50 → 75) is not reported. After another manager (`argocd-controller`) force-applies partition 0, a new Plugin instance warns once, naming that manager, the applied partition 1 and the found 0, and applies 1 again; the annotation holds "1". | L, P | the fake's server-side apply and managedFields; a logrus test hook; a second Plugin instance. No error, no clock. On a cluster the plugin reads through its cache, so the "once" depends on timing (C7) | warnIfPartitionOverridden (`:177-193` only this test), ownsPartition (`:197-209` only this test), SetWeight, patchPartition, desiredPartition, syncPodsToPartition (first check) | no. TestRolloutPluginDeletionKeepsSharedPartition (rpt:1957) has a second manager apply the same value; no override, no warning | SCENARIO SC-STS-OVERRIDE. PURE G-STS-SEAM (managedFields given as values) is the smaller change; I would pick the scenario: the test is about what the API server records as ownership after a forced apply, which a seam has to be told, and the scenario also shows B1 |
| F3 | pt:284 TestVerifyWeight (105; 11) | yes: `newPlugin` | A weight counts as reached only when: the partition is the one SetWeight applies; the StatefulSet controller has observed the latest generation; no pod below the partition is missing, terminating or off the current revision; and at least `ceil(replicas × weight / 100)` pods at or above the partition are on the update revision, not terminating, and available (Ready for minReadySeconds). Ordinal start only shifts pod names. Weight 0 is reached once the partition is blocked and the pods are on the current revision. | R | status seeded by the test: rows 2 and 5 have an update revision without a current revision, which the StatefulSet controller does not write [inference]; generation 0 elsewhere. Pods seeded with revision labels and Ready conditions (kubelet and the StatefulSet controller write those); a pod seeded already terminating (refused as such on create, set-up facts). Real-clock offsets. The record-only interceptor | VerifyWeight, podsBelowPartitionPending, availableUpdatedPods, getPod, ordinalStart, desiredPartition. Only this test: `:549-551, :555-565, :569-575, :579-581, :583-586, :590-599` (VerifyWeight), `:373-389` without its three early returns `:374-376, :379-381, :382-384` (podsBelowPartitionPending), `:604-623` without its two error returns (availableUpdatedPods), `:250-252` (ordinalStart) | partly. Every e2e that passes a `setWeight` step shows VerifyWeight reaching true once the canary pods are available, e.g. TestRolloutPluginStatefulSetPartition (rpt:1866) reaches step 1 at partition 2. None has a not-Ready, terminating or minReadySeconds canary, a pod left below the partition at a verified step, or ordinals; none asserts that a step waits | PURE G-STS-SEAM, body as it is; row 5 needs `currentRevision: stable` (C1) |
| F4 | pt:390 TestPromoteFull_SetsPartitionToZero (5) | yes: `newPlugin` | With partition 3 and the StatefulSet not converged, PromoteFull applies partition 0. | A | the record-only interceptor; an all-zero status, so that `updateRevision == rp.status.updatedRevision` holds as `"" == ""` | PromoteFull (`:630-639, :645, :652-655, :664-670` only this test), patchPartition | yes. TestRolloutPluginPromoteFullAfterAbort (rpt:2023): from a blocked partition, promote-full ends with updatedReplicas 2, current = update revision, the new image, then partition MaxInt32; the pods move only after an apply of 0 [inference]. TestRolloutPluginPromoteFull (rpt:607): promote-full at 25 % of 4 → Healthy, stable = updated | COVERED by TestRolloutPluginPromoteFullAfterAbort. If G-STS-SEAM is built, this is the first row of a PromoteFull table where B2 would go |
| F5 | pt:396 TestGetResourceStatus (88; 7) | yes: `newPlugin` | The status reports the desired replicas (nil → 1) and updated replicas clamped to that count, and Ready only when the status describes the latest generation, every replica is ready, and every pod is on the current or the update revision (pods left on an earlier canary revision make it not Ready). | R | status seeded by the test, including updatedReplicas 5 for 2 replicas (a StatefulSet controller may report that during a scale-down [inference]); no `spec.replicas` in row 5; the record-only interceptor | GetResourceStatus, rejectOnDelete (nil), the tracker (nothing recorded → observed). No block of its own | partly. Every wait for Healthy depends on Ready, e.g. TestRolloutPluginNoStepsBlocksPartition (rpt:1898) asserts updatedReplicas 2 and current = update at Healthy. TestRolloutPluginNewRevisionMidRollout (rpt:659) passes through the earlier-canary-revision state [inference] and asserts phases only. Nothing asserts Ready false | PURE G-STS-SEAM, rows 1-4, 6, 7; DROP row 5 (C3); drop the unused field (C4). Or extract `:468-504` as `resourceStatusOf(sts, observed bool)`: the same rows |
| F6 | pt:489 TestGetResourceStatus_NotReadyUntilCacheObservesOwnPatch (43) | yes: built in the body, Get and Patch interceptors | After the plugin's own apply (Abort blocking the partition) was answered with resourceVersion 2, a cached StatefulSet at 1 that otherwise looks converged is not Ready and reports ObservedResourceVersion 1; once the cache serves 2, Ready and 2. | R | interceptors that play a cache lagging the API server by a chosen amount; a UID set by hand. On a cluster the lag cannot be chosen | GetResourceStatus (tracker branch), recordWrite, getVersionTracker, Abort → blockPartition → patchPartition. Only this test: `:474-476` (the partition for the debug log). The only test that fails without the tracker condition [probe P4] | no; nothing asserts it, and whether an e2e run meets the lag is not determined | PURE G-STS-SEAM (the seam's apply answers with a UID and resourceVersion; the test sets the cached resourceVersion) |
| F7 | pt:533 TestRestart_BlocksPartition (6) | yes: `newPlugin` | Restart applies partition MaxInt32 when it is not already blocked. | A | the record-only interceptor; partition 1 at a restart: the controller restarts only an aborted rollout, whose partition Abort has blocked (`ctl:459`, `:1279-1297`), so it takes another manager's change after the abort [read] | Restart (`:742-757` without its two error returns, only this test), blockPartition | no. TestRolloutPluginRestartAfterAbort (rpt:510) and TestRolloutPluginMultipleRestarts (rpt:567) restart with the partition already blocked and assert restartCount, restartedAt, not aborted; not the partition | PURE G-STS-SEAM |
| F8 | pt:544 TestDeletionCleanup (149; 7) | yes: built per subtest, `WithReturnManagedFields`, Get and Patch interceptors | On deletion the plugin releases what it applied with one non-forced apply that sets no field: as only owner the partition and the annotation disappear and the plugin owns no field (row 1); a partition another manager also applied stays at 2 and that manager keeps its entry (row 2). No apply when the plugin owns nothing (3), when workloadRef is not an apps/v1 StatefulSet (4), when the StatefulSet is gone (5). A read error (6) and an apply error (7) are returned wrapped. | A (patch types; absence in 3-5), P (partition, annotation, managedFields), R | the fake's server-side apply and managedFields; interceptors that inject "connection refused" on the read (6) and the apply (7); row 1 expects an unset partition where the API server defaults 0 (C6) | DeletionCleanup (`:766-796`, all of it only this test); patchPartition for the set-up | rows 1, 2 partly: TestRolloutPluginDeletionReleasesPartition (rpt:1926) asserts partition 0 after deletion, no entry of the plugin in managedFields, and the rolling update finishing (updatedReplicas 4); TestRolloutPluginDeletionKeepsSharedPartition (rpt:1957) asserts partition 2 kept, no entry of the plugin, updatedReplicas 2, and that the other manager then applies 0 without conflict. Neither asserts that the annotation is gone. Rows 3-7: no | rows 1, 2 COVERED, once both e2e tests assert `NotContains(sts.Annotations, statefulset.PartitionAnnotation)`; rows 3-7 PURE G-STS-SEAM (live StatefulSet with managedFields given as values; errors from the seam). Rows 1, 2 can also stay as seam rows on what is applied (no spec, no annotations, not forced) |
| F9 | pt:715 TestAbort_PatchesPartitionBeforeDeletingPods (39) | yes: built in the body | The first Abort blocks the partition; the second deletes sts-1 (on the new revision) and leaves sts-0 (on the current one). That the first call deletes nothing is not asserted (C2). | P (partition read back), A (pod gone, pod kept) | status with a current revision and no update revision; pod revision labels by hand; the fake's read-your-writes between the two calls | Abort (`:694-695, :702-704, :707, :712, :719, :723`), deletePod (`:321-327`), blockPartition (`:296-298`), all only this test | partly. TestRolloutPluginAbort (rpt:428) ends with aborted, Degraded and partition MaxInt32; aborted is written only once the rollback is done (`ctl:188-201`), so the one canary pod came back on the current revision [inference]. Every e2e abort has one canary pod (B3); none looks at the order of writes | SCENARIO SC-STS-ABORT. PURE G-STS-SEAM (two rows, with "no delete in the first call") is the smaller change; I would pick the scenario: ControllerWrites shows the order of the apply and the deletes for real, and no e2e aborts more than one pod |
| F10 | pt:757 TestNewPlugin (51; 4) | no | Without args the plugin keeps the controller's log entry and rest config. `--loglevel` / `--logformat` (any case, one or two dashes, `=`) give it a logger of its own with that level or format, the other setting and the entry's fields from the controller's; the controller's logger is unchanged. | R | nothing | NewPlugin (`:83-85, :95-99, :103` only this test), withLogger (`:108-119` only this test) | partly: the e2e config has no args, so only the no-args path runs [read] | KEEP |
| F11 | pt:809 TestNewPlugin_RejectsInvalidArgs (22; 5) | no | An unknown flag, an unknown level, an unknown format, a flag without value and a positional argument are refused with "invalid args for statefulset plugin: …" and no plugin. | R | nothing | NewPlugin (`:77-82, :89-91, :100-101` only this test) | no | KEEP |
| F12 | pt:832 TestValidate (29; 6) | no | An apps/v1 StatefulSet with no, `{}` or `null` config passes; another kind or apiVersion, and any other config, are refused with the texts given. | R | nothing | Validate (`:127-136` only this test) | partly: TestRolloutPluginInvalidSpecRejectedByPlugin (rpt:1064) asserts InvalidSpec with "Plugin 'argoproj/statefulset' rejected the spec" and "spec.plugin.config is not supported by the statefulset plugin" for `config: {maxSurge: 2}`, then Healthy after `config: null`. No e2e has another kind | KEEP |

### The other test files of the feature (25 tests): none uses a fake Kubernetes

Evidence for each file: its imports [read], and `grep -E 'fake|k8stesting|interceptor|NewSimpleClientset|NewClientBuilder|testutil\.|dynamicfake|Reactor'`, whose only hits are the names of the hand-written plugins below [read]. All 25 pass [ran].

**`rolloutplugin/plugin_manager_test.go`** (4 tests). Imports: context, testing, logrus, testify, `k8s.io/api/apps/v1` (for a GVK value), `runtime/schema`, v1alpha1, `utils/plugin/types` (`:3-15`). Stands on `fakeResourcePlugin`, a hand-written `ResourcePlugin` that records `Init` (`:17-53`), and on a stub of the package variable `newRpcPlugin` restored with `t.Cleanup` (`:98-117`).

| # | Test (line, body lines) | Asserts | Suggested |
|---|---|---|---|
| O1 | :71 TestRegisterBuiltinPlugins_RegistersBuiltinUnderConfigMapName (14) | a `builtin://` entry is registered under its ConfigMap name and not initialized | KEEP |
| O2 | :86 TestRegisterBuiltinPlugins_ErrorsOnUnknownBuiltinID (10) | an unknown built-in id is an error naming it | KEEP |
| O3 | :122 TestStart_InitializesPlugins (26) | `Start` initializes built-ins with the manager's namespace and external plugins; external plugins connected later are initialized | KEEP |
| O4 | :151 TestGetPlugin_ExternalUsesManagerNamespace (13) | an external plugin gets the manager's namespace | KEEP |

**`rolloutplugin/rpc_wrapper_test.go`** (2 tests). Imports: context, errors, testing, testify, v1alpha1, `utils/plugin/types` (`:3-13`). Stands on `fakeRpcResourcePlugin`, a hand-written `types.RpcResourcePlugin` returning fixed values (`:15-51`): a mock of the plugin RPC, not of Kubernetes.

| # | Test (line, body lines; subtests) | Asserts | Suggested |
|---|---|---|---|
| O5 | :53 TestAsError (13) | an empty RpcError is nil; another is wrapped as "failed to …" and recoverable with `errors.As` | KEEP |
| O6 | :67 TestRpcPluginWrapper_PropagatesErrors (41; 2) | each method wraps the plugin's error with its verb, `Validate` unprefixed; values pass through | KEEP |

**`rolloutplugin/plugin/client/client_test.go`** (13 tests, 8.1 s). Imports: context, net/rpc, os, os/exec, path/filepath, runtime, sync, testing, time, go-plugin, testify, v1alpha1, `rolloutplugin/plugin/rpc`, `utils/plugin/types` (`:3-20`). Five tests serve a test plugin with go-plugin inside the test process (`setupTestPlugin`, `:59-99`); six build `testdata/main.go` with `go build` (`:118-128`); most reset the package's registry singleton (`:101-105`) and override `getPluginInfo` (`:130-136`).

| # | Test (line, body lines) | Suggested |
|---|---|---|
| O7-O19 | :138 TestGetResourcePlugin_NotConfigured (7), :146 TestStartPlugin_ExistingPluginPingSuccess (21), :168 …ExistingPluginPingFailure (28), :197 …ReinitializeWhenRpcClientNil (17), :215 …NewPluginFullFlow (17), :233 …FullInitFlow (25), :259 …InitPluginHasError (28), :290 …DeferredInit (19), :310 …GetPluginClientError (22), :333 …DispenseError (19), :353 …PingFailure (27), :391 …TypeAssertionFailure (19), :411 TestGetResourcePlugin_WithExistingPlugin (21): the plugin registry's start, reuse, ping, deferred and failed initialization, and the error texts of each failure | KEEP all 13 |

**`rolloutplugin/plugin/rpc/rpc_test.go`** (1 test). Imports: testing, go-plugin, testify, metav1, v1alpha1, `utils/plugin/types` (`:3-13`).

| # | Test | Asserts | Suggested |
|---|---|---|---|
| O20 | :68 TestRolloutPluginCrossesRPC (48) | over go-plugin's in-process RPC connection, every method receives the whole RolloutPlugin (namespace, name, workloadRef, `spec.plugin.config`), and results and errors come back | KEEP |

**`pkg/apis/rollouts/validation/validation_rolloutplugin_test.go`** (2 tests). Imports: testing, testify, metav1, intstr, v1alpha1 (`:3-11`).

| # | Test (line, body lines; subtests) | Asserts | Suggested |
|---|---|---|---|
| O21 | :29 TestValidateRolloutPlugin_TimeoutSeconds (33; 5) | positive, absent: valid; 0 and negative: refused; plugin config is not looked at | KEEP |
| O22 | :63 TestValidateAnalysisTemplateForRolloutPlugin_Args (38; 3) | a required arg is satisfied by a value or `valueFrom`; missing is refused | KEEP |

**`utils/conditions/rolloutplugin_test.go`** (3 tests). Imports: testing, time, testify, core/v1, metav1, v1alpha1, `utils/time` (`:3-13`).

| # | Test (line, body lines; subtests) | Asserts | Suggested |
|---|---|---|---|
| O23 | :17 TestRolloutPluginTimedOut_UsesTimeoutSeconds (42; 3) | timed out after `timeoutSeconds`, 600 s by default. Sets the process-wide clock with `timeutil.SetNowTimeFunc` and restores it with `defer`: a fake clock, not a fake Kubernetes; not safe in parallel with another test of the package that reads the clock | KEEP |
| O24 | :63 TestRolloutPluginMadeProgress (41; 14) | which status changes count as progress | KEEP |
| O25 | :107 TestRolloutPluginIsHealthy (31; 7) | when a RolloutPlugin is healthy | KEEP |

## 3. Groups

### Pure groups

**G-STS-SEAM, the plugin's API calls behind a small interface** (F1 rows 1-6, 8; F3; F5 rows 1-4, 6, 7; F6; F7; F8 rows 3-7, and rows 1-2 as "what is applied").
- **Production change, extraction only.** In `plugin.go`, an unexported interface with what the plugin asks of the API server, and a field of that type on `Plugin`:
  - `statefulSet(ctx, key) (*appsv1.StatefulSet, error)`: today `p.client.Get` (`:232`), from the cache;
  - `pod(ctx, key) (*corev1.Pod, error)`: `p.client.Get` (`:309`); `getPod` keeps its NotFound handling;
  - `liveStatefulSet(ctx, key) (*appsv1.StatefulSet, error)`: `p.apiReader.Get` (`:184`, `:772`), with managedFields;
  - `apply(ctx, obj *unstructured.Unstructured, force bool) error`: `p.client.Patch(obj, client.Apply, [client.ForceOwnership], client.FieldOwner(FieldManager))` (`:161`, `:791`); the answer stays in `obj`, so `recordWrite` reads UID and resourceVersion as today;
  - `deletePod(ctx, pod) error`: `p.client.Delete(pod, client.Preconditions{UID})` (`:324`).
  `Init` sets it from the two clients it builds (`:440-452`). Seven call sites change; nothing else.
- **Test double**, in `plugin_test.go`: maps of cached StatefulSets, live StatefulSets and pods; the list of applies (partition if any, annotations, whether `spec` is present, force) and of deleted pod names; an error per method; the UID and resourceVersion an apply answers with. It does not merge an apply into the stored object; a row that needs an earlier call's effect seeds it. This is a set of values the test fills, not an API server: it knows nothing of ownership, defaulting or caches.
- **Rows**, keeping the bodies: F1's seven (the recorder becomes the list of applies); F3's eleven, with row 5's status fixed (C1); F5's six; F6 (the cached resourceVersion is a field of the double the test changes); F7; F8 rows 3-7 (live StatefulSet with `ManagedFields: [{Manager: "argocd-controller"}]`, a Deployment ref, NotFound, a read error, an apply error) and rows 1-2 as "an entry of the plugin → one apply of apiVersion, kind, name and namespace only, not forced".
- **Rows nothing has today** (section 4): `syncPodsToPartition` (B1: a pod below the partition off the current revision is deleted, highest first, one per call; a not-Ready pod on an outdated revision at or above the partition is deleted under OrderedReady and not under Parallel; it waits while a pod is missing, terminating or not Ready); `PromoteFull`'s branches (B2); `Abort`'s waits and completion (B3); `GetResourceStatus` on OnDelete (B4); each method's error text (B6).
- **Cannot show**: what the API server makes of an apply (ownership, removal, defaulting), the cache, the StatefulSet controller. Those are the e2e tests named in F4, F8 and the two scenarios below.
- **Alternative**, not picked: extract decision functions over `(sts, pods []*corev1.Pod)` for `syncPodsToPartition`, `podsBelowPartitionPending`, `availableUpdatedPods` and `Abort`. Those loops read pods one at a time and stop early; reading them all first is a larger change than the seam, and the tests would be rewritten rather than kept.

**Kept as they are**: F10, F11, F12; O1-O25.

### Scenario groups

**SC-STS-OVERRIDE, another manager changes the partition mid-rollout** (F2; also shows B1 and an apply error of B6).
- Create: `HealthyRolloutPlugin(rpCanary4Replicas, "- setWeight: 25\n- pause: {}\n- setWeight: 50\n- pause: {}")`.
- Do and wait:
  1. `UpdateStatefulSetImage(glibc)`, `WaitForRolloutPluginCanaryStepIndex(1)`, `PromoteRolloutPlugin()`, `WaitForRolloutPluginCanaryStepIndex(3)`, `WaitForStatefulSetPartition(2)`. Assert that no `ControllerLog()` line contains "Partition was changed by another field manager": 3 → 2 was the plugin's own change.
  2. `fault := FailControllerCalls(Fault{Verb: "patch", Resource: "statefulsets", Name: <sts>})`, so that the plugin cannot restore at once.
  3. A **forced** server-side apply of partition 1 as `argocd-controller`. Harness addition: `ApplyStatefulSetPartition` does not force (`when.go:1044-1056`) and would conflict with the plugin's ownership of the value 2.
  4. Wait until the StatefulSet reports updatedReplicas 3 and readyReplicas 4: the StatefulSet controller has moved pod `-1` to the update revision. Partition 1, not 0, so that pod `-0` stays and the current revision does not become the update revision. Assert `fault.Hits() > 0`.
  5. `fault.Remove()`; `WaitForStatefulSetPartition(2)`; wait until updatedReplicas 2, readyReplicas 4, and pod `-1`'s `controller-revision-hash` is the StatefulSet's `currentRevision`.
- Assert:
  - `ControllerLog()` has the warning line with `appliedPartition=2 managers=[argocd-controller] … partition=1`.
  - `ControllerWrites()` has a 2xx `delete pods/<sts>-1` and no delete of `-0`, `-2`, `-3`.
  - The plugin's managedFields entry owns the partition again and `argocd-controller`'s does not [inference: a forced apply moves ownership of a conflicting field].
  - The RolloutPlugin is still Paused at step 3 with stable ≠ updated. Then `PromoteRolloutPlugin()` → Healthy.
- Faults: `patch statefulsets` by name.
- Replaces F2. Also shows the rollback of a pod below the partition, which no unit test executes (B1), and SetWeight's apply error (B6).
- Cannot show: that the plugin warns once (it warns on every pass while the fault holds, and again on a pass that reads a stale cache); detection by a second Plugin instance (one per controller process).

**SC-STS-ABORT, an abort with three canary pods** (F9; also shows B3).
- Create: `HealthyRolloutPlugin(rpCanary4Replicas, "- setWeight: 75\n- pause: {}")`.
- Do and wait: `UpdateStatefulSetImage(glibc)`, `WaitForRolloutPluginCanaryStepIndex(1)` (partition 1: pods `-1`, `-2`, `-3` on the update revision); `n := len(ControllerWrites())`; `AbortRolloutPlugin()`; `WaitForRolloutPluginCondition(aborted)`.
- Assert, on `ControllerWrites()[n:]` restricted to `statefulsets` and `pods` with a 2xx status:
  - first `patch statefulsets/<sts>`, then `delete pods/<sts>-3`, `-2`, `-1` in this order;
  - nothing for `<sts>-0`;
  - partition MaxInt32; every pod's `controller-revision-hash` equals the StatefulSet's `currentRevision`; Degraded.
- Faults: none.
- Replaces F9.
- Cannot show: that each call does one unit of work (only the order of writes is seen); the waits for a missing, terminating or not-Ready pod, beyond the deletes coming one after the other. A pass that reads a stale cache can repeat a delete, answered 404 or 409 because of the UID precondition; that is why the assertion is on 2xx writes.

### Component groups

None suggested. What the tests of this file assert is either a decision over objects (G-STS-SEAM) or a result the controller already produces on a cluster (F4, F8 rows 1-2, the two scenarios). A component test of this plugin would also need a harness addition: an exported rest config, recording and for an impersonated user (set-up facts), because `NewPlugin` takes a `*rest.Config`. If F8's error rows were wanted against a real API server, that would be **CP-STS-CLEANUP**: `NewPlugin` + `Init(ctx, <namespace>)` on a config for a user allowed nothing (row 6, "failed to get StatefulSet: … forbidden") or allowed `get` and not `patch` on statefulsets (row 7, "failed to release partition: … forbidden"). I would not build it for these two rows.

### Additions to existing e2e tests, for the COVERED rows

- TestRolloutPluginDeletionReleasesPartition (rpt:1926) and TestRolloutPluginDeletionKeepsSharedPartition (rpt:1957): assert that the StatefulSet no longer has the annotation `statefulset.PartitionAnnotation` after deletion. With that, F8 rows 1 and 2 are COVERED in full.

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **`syncPodsToPartition` is executed by no unit test past its first check** (`:347-368`, 12 blocks) [ran].
   - What is unexecuted: the deletion of a pod below the partition that is not on the current revision (after a lower weight, a scale-up, or an earlier canary), and the deletion of a not-Ready pod on an outdated revision at or above the partition under OrderedReady (the "stuck canary" case, `:358-359`).
   - Every unit test that reaches it gives a status without revisions or one where `observedGeneration` differs, so it returns at `:344-346` [read].
   - E2E: the rollback below the partition is needed for TestRolloutPluginScaleDuringCanary (rpt:2134) to pass [e2e? inference]. The stuck-canary deletion is in no e2e test: no e2e image fails readiness [read]. SC-STS-OVERRIDE would assert the rollback; the stuck case would need a scenario with a canary that never becomes Ready, then a new template.
2. **`PromoteFull`: four of its five outcomes are executed by no unit test** [ran: `:639-641, :645-649, :655-661, :672` unexecuted]. These are: waiting for `observedGeneration`, holding a newer revision behind a blocked partition, blocking the partition once converged, and syncing pods when the partition is already 0.
   - E2E: "converged → blocked" is asserted by `ExpectStatefulSetPartition(MaxInt32)` after Healthy in rpt:1866, 1898, 1989, 2023, 2134. The "newer revision" branch is probably executed by TestRolloutPluginRevertToStable (rpt:1989) [e2e? inference, see 9] and asserted by nothing.
3. **`Abort`'s waits and its completion are executed by no unit test** [ran: `:695-699, :707-710, :712-716, :719-721, :726-727` unexecuted]. These are an unknown current revision, a missing pod, a recreated pod not yet Ready, and a pod being deleted. Every e2e abort has exactly one canary pod [read]:
   - 2 replicas at 50 %: rpt:428, 474, 510, 567, 689, 796, 1220, 1358, 1750, 2023, 2168;
   - 4 replicas at 25 %: rpt:451.
   So "one pod at a time, highest first, stable pods untouched" is shown nowhere. SC-STS-ABORT would show it.
4. **OnDelete is refused only in `GetResourceStatus`** (`:241-246`, `:464-466`), and that path is executed by no test [ran] and in no e2e test [read: no manifest sets `updateStrategy`]. By reading, the controller calls `GetResourceStatus` before `SetWeight` (`ctl:588`), so a RolloutPlugin on an OnDelete StatefulSet shows a ReconciliationError with the plugin's message. A pure two-row table over `rejectOnDelete` would assert the text; a scenario would assert the condition.
5. **The UID precondition of `deletePod`** (`:323-324`), which keeps a stale cache from deleting a pod's replacement, is not honoured by the fake (set-up facts), so no unit test can show it. On a cluster it needs a stale cache at the moment of a delete, which a test cannot arrange. The 409 it gives is ignored like a 404 (`:324`) [read].
6. **Error paths executed by no test** [ran]:
   - `getStatefulSet` `:227-229, :232-234`; `getPod` `:310-315`; `deletePod` `:324-326`; `patchPartition` `:161-163`; `blockPartition` `:299-301`;
   - `SetWeight` `:523-525, :540-542`; `VerifyWeight` `:551-553, :586-588`; `availableUpdatedPods` `:606-608, :613-615`;
   - `PromoteFull` `:632-634, :646-648, :656-658, :666-668`; `Abort` `:683-685, :688-690, :704-706`; `Restart` `:744-746, :752-754`; `GetResourceStatus` `:460-462`;
   - `ownsPartition` with bad JSON `:199-201`.
   On a cluster the applies and pod deletes can be failed with a `Fault`; the cached reads cannot (set-up facts). The namespace check `:227-229` cannot be reached through the controller: a RolloutPlugin always has a namespace [read].
7. **`SetWeight` does not consult the version tracker** (`:521-546`) [read].
   - A pass that reads a cache older than the plugin's own last apply sees the old partition and applies the same value again; after an override it warns again.
   - The controller requeues when the plugin's view is behind its own (`ctl:451-457`), which narrows this window and does not close it, since the two caches lag independently [read].
   - No test asserts either way.
   - F1 row 5's comment says a redundant apply "would bump resourceVersion" (`pt:163`); whether the API server stores an apply that changes nothing is not determined (section 7).
8. **`Init` is executed by no unit test** [ran: 24 blocks]. In e2e it runs at controller start with namespace "" (all namespaces) [read]. Nothing asserts its namespace scoping or that its transform drops pod specs and managedFields.
9. **`PromoteFull` compares with the stored `status.updatedRevision`, not the one the controller is computing in the same pass** (`:645`; `ctl:620-690, :999-1013`) [read]. On the pass that detects a reverted template, or a new revision with no steps, it blocks the partition and returns. The next pass, with the status written, applies 0. By reading, this costs one pass and nothing else; no test asserts it.

## 5. C. Tests that look wrong or vacuous

1. **F3 row 5, "canary pod created but not ready is not counted", passes for another reason** [probe P1, P1b].
   - Its status has an update revision and no current revision (`pt:326-327`), so `podsBelowPartitionPending` finds pods 0-2 labelled "stable" ≠ "" and VerifyWeight returns false there; availability is never looked at.
   - With availability ignored (P1), the row still passes; only the minReadySeconds row fails.
   - With `currentRevision: stable` (P1b), the row fails under the same change, so it would then test what it is named for.
2. **F9 does not assert "before"** [probe P2]. With `Abort` going on after the apply and deleting sts-1 in the same call, F9 passes, and so does F6. After the first call the test reads only the partition, not that sts-1 still exists.
3. **"nil replicas defaults to 1"**: F1 row 7 (`pt:176-181`) and F5 row 5 (`pt:444-451`).
   - The API server always stores `spec.replicas` (defaults to 1, `defaults.go:139-142`) [read], and the plugin reads stored objects, so this state never reaches it.
   - F1 row 7 is the only executor of `:290` [ran].
4. **F5 has a struct field `expected func() *appsv1.StatefulSetStatus // unused marker`** (`pt:400`) that no row sets and nothing reads [read].
5. **The premise of `partitionRecorder`'s comment is wrong** (`pt:68-72`). It says the fake "prunes a zero partition". The fake keeps an applied 0, from 3 and from unset [probe P3, P3b]. The recorder is still the right way to tell "applied 0" from "applied nothing", because an unset partition reads as 0 anyway.
6. **F8 row 1 expects an unset partition after the release** (`pt:574-578` with `pt:675-679`). On the API server the removed field is defaulted to 0 (`defaults.go:114-119`) [read]; the e2e test asserts 0 (rpt:1944). The assertion holds for the fake only; for the plugin, unset and 0 are the same (`:279-284`).
7. **F2's "warned once" holds because the fake has no cache** (`pt:275-277`). Through the plugin's cache, the second call can still see partition 0 and warn again (B7) [read].
8. **States the product does not have**, harmless except for item 1:
   - generation 0 and partial statuses throughout;
   - F9's status has a current revision and no update revision (`pt:721`);
   - `testRP` has no apiVersion or kind, so the controller would mark it InvalidSpec in `Validate` (`ctl:415-424`) before calling any of these methods; the methods do not read those fields [read].
9. **No test depends on another.** Each builds its own client, and `testRP` is shared and never written [read]. All pass alone [ran: percover, 0 failed], shuffled three times and under `-race` [ran].

## 6. Tally (12 tests of `plugin_test.go` by the disposition named first; 25 others)

| Disposition | Tests | Rows (where a test's subtests go different ways) |
|---|---|---|
| KEEP (no fake) | 3: F10, F11, F12 | 15 subtests |
| PURE with a seam, G-STS-SEAM | 6: F1, F3, F5, F6, F7, F8 | F1 7 of 8, F3 11, F5 6 of 7, F6, F7, F8 5 of 7 |
| PURE after extraction | 0 | |
| SCENARIO | 2: F2 (SC-STS-OVERRIDE), F9 (SC-STS-ABORT) | |
| COMPONENT | 0 | |
| COVERED | 1: F4 (TestRolloutPluginPromoteFullAfterAbort) | F8 rows 1, 2 (rpt:1926, rpt:1957, once the annotation is asserted) |
| DROP | 0 | F1 row 7, F5 row 5 (C3) |
| Total | 12 | |

**Groups and the tests each takes.**

| Group | Tests named first | Rows of other tests |
|---|---|---|
| G-STS-SEAM | F1, F3, F5, F6, F7, F8 (6) | optionally F2 (the decision), F4, F9 (two rows each) |
| SC-STS-OVERRIDE | F2 (1) | |
| SC-STS-ABORT | F9 (1) | |

**Fake Kubernetes today.**
- **9 of the 12 tests in `plugin_test.go` use the fake controller-runtime client**: F1-F9.
  - With an interceptor, 7: the record-only one of `newPlugin` in F1, F3, F4, F5, F7; result-changing ones in F6 (resourceVersion) and F8 (errors).
  - With `WithReturnManagedFields`, 2: F2, F8.
- **3 use none**: F10, F11, F12.
- **The other 25 tests use no fake Kubernetes**: KEEP. Their stand-ins are a hand-written `ResourcePlugin` and `RpcResourcePlugin`, go-plugin in the test process or a built binary, and the process clock.
- After G-STS-SEAM and the scenarios, `plugin_test.go` would import neither `client/fake` nor `client/interceptor`.

## 7. Not determined

- **Whether the e2e RolloutPlugin tests pass on this branch.** No cluster; they have not been run here.
- **Which branches the e2e suite executes**: `PromoteFull`'s newer-revision branch in TestRolloutPluginRevertToStable, its wait for `observedGeneration`, and `Abort`'s waits. There is no e2e cover profile with this code; I read the code and the tests.
- **Whether a forced apply by another manager leaves that manager without ownership of the partition once the plugin re-applies with force**, as SC-STS-OVERRIDE asserts. That is my understanding of server-side apply; I neither read it in the API server's code nor tried it.
- **Whether the API server stores, and bumps the resourceVersion for, an apply that changes nothing** (the premise of `pt:163`). I believe it does not; not verified.
- **What the RolloutPlugin's status shows while `SetWeight` fails under a fault** in SC-STS-OVERRIDE, and how soon the controller retries after the fault is removed (`ctl:132-135` mentions a fixed 30 s delay for errors). This is the reconciler's code, surveyed by agent a.
- **Whether a StatefulSet controller on k3s 1.34-1.37 reports updatedReplicas above spec.replicas during a scale-down**, the state of F5 row 4. Inference from how it counts pods; not read in its code.
- **The duration of the two scenarios.** They start and replace four pods of busybox, each with terminationGracePeriodSeconds 0. I estimate one to two minutes each, by comparison with rpt:2134; not measured.
- **The brief's count of 13 tests for `plugin_test.go`.** There are 12; I did not find which thirteenth was meant.
