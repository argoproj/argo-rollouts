<!--
Written by a separate agent, from the tests and the code at `3f27d1dc` (the
merge of upstream `c31a846d`, which brought the RolloutPlugin feature),
before any replacement was written. It is one of two surveys for the seventh
step of the test migration, this one of the unit tests of the RolloutPlugin reconciler, `rolloutplugin/controller_test.go` (22 tests); the other is
`test/migration-reports/rolloutplugin/survey-statefulset.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: unit tests of the RolloutPlugin reconciler (`rolloutplugin/controller_test.go`, `rolloutplugin/events_test.go`), agent a

Facts and a suggestion per test, from the tests and the code at `3f27d1dc`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `a-work` is clean again (`git status --short` prints nothing).

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test -v -count=1 ./rolloutplugin/` (22 top-level tests of `controller_test.go` and their 23 subtests pass, the package in 0.24 s), in `-count=2 -shuffle=on` and in `-race` (both pass), or in what `percover` recorded, each test run on its own: 28 tests of the package (my 22, plus 6 of `plugin_manager_test.go` and `rpc_wrapper_test.go`), 475 blocks (839 statements) of `rolloutplugin`, 0 tests failing on their own. "Only this test" means: of the 28 tests of the package, only this one executes the block. Blocks no test executes come from a cover profile of my 22 tests (`percover/unexecuted-by-controller-tests.txt`).
- **[probe]**: seen in a throwaway test or change in my worktree, reverted with `git checkout`. Only the logs are kept.
  - P1: through the fake controller-runtime client, add a finalizer to a RolloutPlugin that is being deleted; read `metadata.generation` before and after a spec update.
  - P2: the event reasons of a reconcile whose SetWeight returns a conflict, then of the retries.
  - P3: list AnalysisRuns through the fake controller-runtime client while the fake argoproj clientset has two; drop the run references from status and call `getAnalysisRunsForRolloutPlugin` again; read the workload object the harness seeds.
  - P4: `getAnalysisRunsForRolloutPlugin` changed to list the runs the argoproj fake holds (what an informer on a cluster would list), then all tests of the package.
- **[e2e?]**: whether the e2e suite executes a block, judged by reading `test/e2e/rolloutplugin_test.go` and `rolloutplugin_rpc_test.go`; there is no e2e cover profile with this code, and these e2e tests have not been run on this branch.

**Files I left behind**, all under `<scratch>/p7-survey/a-out/`:
- `survey.md` (this text)
- `percover/rolloutplugin.json`, `percover/percover.log`, `percover/cov.txt` (per test: functions, only-this-test blocks), `percover/controller-only.cover`, `percover/controller-only.func.txt`, `percover/unexecuted-by-controller-tests.txt`, `percover/all.cover`
- `tools/cov.py`, `tools/tests.py` (line, body lines, `t.Run` calls)
- `run-rolloutplugin.log`, `run-count2-shuffle.log`, `run-race.log`
- `probe/P1-P3.log`, `probe/P4.log`; `events_test.go.orig` (copy taken before the probe was appended to that file and reverted)

**Abbreviations.**
- `c.go` = `rolloutplugin/controller.go`; `a.go` = `rolloutplugin/analysis.go`; `p.go` = `rolloutplugin/pause.go`; `sts.go` = `rolloutplugin/plugins/statefulset/plugin.go`; `wiring` = `controller/rolloutplugin.go`; `rp_test` = `test/e2e/rolloutplugin_test.go`. A line number without a file in a row is of `controller_test.go` for the test, of `c.go` for production code.
- "stand-in" = `canaryWorkloadPlugin` (`controller_test.go:86-199`); "stub manager" = `stubPluginManager` (`:52-66`); "harness" = `reconcileHarness` (`:201-303`, `:770-781`).

**Columns.** How: R = return value or field, A = list of API calls or objects created ("absence" when the point is that there is none), P = content of a patch or of a created or updated object, S = status written, Q = a requeue, E = an event, M = a metric, Pl = the calls the stand-in plugin received (counts, weights), none. Body lines = from the `func` line to its closing brace [ran: `tools/tests.py`]; subtests = `t.Run` cases below the test [ran: `=== RUN` lines].

**A count that differs from the brief.** The brief says 25 top-level tests in `controller_test.go`. There are 22 [ran: `grep -c '^func Test'`, `-test.list`, percover], and upstream `c31a846d` has 22 as well [ran: `git show c31a846d:rolloutplugin/controller_test.go`]. The only change of this branch to the file is the recorder (`record.NewFakeEventRecorder()` → `newEventLog()` in 7 places) [ran: `git diff c31a846d HEAD -- rolloutplugin/`].

## Numbers

| File | Top-level tests | Subtests [ran] | Stands on |
|---|---|---|---|
| `controller_test.go` | 22 | 23 | the fake controller-runtime client and the fake argoproj clientset, through the harness (21); one of them also a `k8stesting` reactor (1); nothing (1: `TestShouldReconcileOnDeletion`) |
| `events_test.go` | 0 | 0 | a hand-written recorder (`eventLog`), used by 7 of the tests; no fake of Kubernetes |

Tests with subtests: TestTimedPauseAdvances 2, TestTimeoutAbort 2, TestInvalidSpecReportedOnce 3, TestPluginViewFence 5, TestWorkloadRef 2, TestDeletionCleanupFinalizer 7, TestBackgroundAnalysisCancelledWhenNotNeeded 2. Counting each subtest once and each test without subtests once gives 38 units; the tally (section 6) is in these units.

## 1. Facts about the set-up

### What the code under test takes [read]

- `RolloutPluginReconciler` (`c.go:47-65`): `client.Client` (embedded, controller-runtime), `Scheme`, `KubeClientset`, `ArgoProjClientset`, `DynamicClientset`, `PluginManager`, `MetricsServer`, `Recorder` (`utils/record.EventRecorder`), `InstanceID`, and two lazily built members (`workloadKinds`, filled only by `SetupWithManager`; the resource-version tracker). `Scheme`, `KubeClientset` and `DynamicClientset` are set by the wiring (`wiring:192-202`) and read by nothing in `rolloutplugin/` [read: grep].
- The tests call the lower-case `reconcile(ctx, rp, logCtx)` (`c.go:376`) directly, with the RolloutPlugin the harness has just read back; only `TestDeletionCleanupFinalizer` goes through `Reconcile(ctx, req)` (`c.go:270`), the entry point that adds the finalizer, handles deletion, checks the cache is not behind the controller's own writes, and records metrics. So 21 of the 22 tests never execute `Reconcile` [ran: `c.go:270-321` only that test].
- The calls to the API server the reconciler makes, by client, in 13 kinds [read]:

  | Call | Where | Client | On a cluster served from |
  |---|---|---|---|
  | get RolloutPlugin | `c.go:277` | controller-runtime | manager cache |
  | patch RolloutPlugin (finalizers, optimistic lock) | `c.go:368` | controller-runtime | API server |
  | patch RolloutPlugin (`spec.paused=false` on promoteFull) | `c.go:499` | controller-runtime | API server |
  | patch status (optimistic lock) | `c.go:1496` | controller-runtime | API server |
  | get workload metadata (`PartialObjectMetadata`) | `c.go:1558` | controller-runtime | manager metadata cache |
  | list RolloutPlugins (workload → RolloutPlugin mapping) | `c.go:1718` | controller-runtime | manager cache; not reached by unit tests |
  | get AnalysisTemplate / ClusterAnalysisTemplate (validation) | `c.go:1450, :1456` | argoproj clientset | API server, on every reconcile |
  | list AnalysisRuns | `a.go:53` | controller-runtime | manager cache |
  | get AnalysisRun (status-referenced run missing from the list) | `a.go:79` | argoproj clientset | API server |
  | get AnalysisTemplate / ClusterAnalysisTemplate (creating a run) | `a.go:403, :410` | controller-runtime | manager cache |
  | create AnalysisRun (`CreateWithCollisionCounter`) | `a.go:473-474` | argoproj clientset | API server |
  | patch AnalysisRun (`spec.terminate`) | `a.go:503` | argoproj clientset | API server |
  | delete AnalysisRun | `a.go:528` | argoproj clientset | API server |

- The plugin is reached only through the `PluginManager` and `ResourcePlugin` interfaces (`c.go:67-127`). The clock is `utils/time` (`timeutil.Now`/`MetaNow`), process-wide and settable, except `time.Since(startTime)` for the reconcile-duration metric (`c.go:297`), which mixes the stepped clock with the real one [read].

### The two fakes and what they give [read; probe]

- **Fake controller-runtime client** (`sigs.k8s.io/controller-runtime@v0.22.5/pkg/client/fake`), built at `:219-223` with the scheme of `v1alpha1` and `apps/v1`, the RolloutPlugin, the workload `my-sts` and the templates of the test, and `WithStatusSubresource(&RolloutPlugin{}, &AnalysisRun{})`.
  - Status subresource: honoured for RolloutPlugin. A status patch keeps the rest of the stored object, a main-resource update keeps the stored status (`fake/client.go:547-560`). The AnalysisRun entry is never used: no run is ever in this client (below).
  - resourceVersion: starts at `999` for seeded objects (`:355, :381`), increases by one per write, and an update or patch that carries a resourceVersion other than the stored one is a Conflict (`:589-592`). The optimistic-lock patches of the reconciler (`c.go:366, :1493`) carry one. No test asserts a conflict from the client.
  - Deletion: a delete of an object with finalizers sets `deletionTimestamp` (with `metav1.Now()`, the real clock, not the harness clock) and the object is removed when its last finalizer goes (`:1416-1428, :607-609`). That is what the API server does.
  - Not done as the API server does: `metadata.generation` is never set or bumped (stays 0 through a spec update) [probe P1], so `status.observedGeneration` is always 0 in these tests; a finalizer **is** accepted on an object that is being deleted [probe P1], which the API server refuses for a custom resource (`apimachinery@v0.34.5/pkg/api/validation/objectmeta.go:233-239`, used by `apiextensions-apiserver/.../customresource/validator.go:68`); nothing is validated against the CRD: the seeded StatefulSet has no `spec` at all (no selector, no template, no replicas) [probe P3], which the API server would refuse. The reconciler reads only its resourceVersion.
  - The NotFound text of a missing workload is `statefulsets.apps "missing" not found`. The manager's cache answers `StatefulSet.apps "missing" not found` (it puts the Kind where the resource goes, `controller-runtime@v0.22.5/pkg/cache/internal/cache_reader.go:74-78`), so the status message on a cluster differs by reading (C2).
- **Fake argoproj clientset** (`pkg/client/clientset/versioned/fake`, `NewSimpleClientset`), seeded with copies of the templates (`:225-229`). An object tracker without resourceVersion checks (`client-go@v0.34.5/testing/fixture.go`). It holds every AnalysisRun the reconciler creates. Runs are created, read back by name, patched (`spec.terminate`) and deleted here; `setAnalysisRunPhase` (`:295-303`) writes a run's `status.phase` with a plain update. The AnalysisRun CRD has no status subresource (`manifests/crds/analysis-run-crd.yaml:8130`), so a plain update writes status on a cluster too; but on a cluster the analysis controller owns that status and would overwrite a phase set by hand.
- **The two stores are separate.** A run created through the argoproj fake is never in the controller-runtime fake, so the list at `a.go:53` always returns nothing and every run the reconciler sees comes from the fallback get of the runs named in status (`a.go:69-84`): with both runs in the argoproj fake, the list finds 0 and the function finds 2; once status no longer names them, it finds 0 [probe P3]. On a cluster the list is served from the manager's cache and would contain every run the RolloutPlugin owns (inference). Consequence: the "other runs" path (runs no longer referenced: cancelled, kept or deleted by history limit, `a.go:193-227, :522-534`) is executed by no test [ran]. With the list changed to see what the argoproj fake holds, all tests still pass [probe P4]: the tests' expectations agree with what a cluster-like list gives.
- **Interceptors** (`interceptor.Funcs`): none. **Reactors**: one, `TestAnalysisRunCreateErrorResumesAtStep` makes `create analysisruns` fail on the argoproj fake (`:1014-1019`). No kube fake, no dynamic fake [read: grep].

### Stand-ins that are not Kubernetes [read]

- **`canaryWorkloadPlugin`** (`:86-199`), a `ResourcePlugin` that keeps a workload in fields: 10 replicas, a stable and an update revision, a weight. It embeds `fakeResourcePlugin` from `plugin_manager_test.go:17-54` (agent b's file) for `Init` and `WatchedGVK` (apps/v1 StatefulSet): the two test files depend on each other.
  - `deploy(rev)` sets a new update revision and weight 0; `SetWeight` sets the weight at once and records it; `VerifyWeight` is `weight >= asked` unless `weightStuck`; `GetResourceStatus` reports `replicas*weight/100` updated pods while the revisions differ, `unready` pods not Ready, and `observedRV`; `PromoteFull` sets weight 100 and makes the update revision stable only when `unready == 0`; `Abort` sets weight 0 (or fails with `abortErr`), so an abort completes in one reconcile; `Restart` sets weight 0; `DeletionCleanup` returns `deletionCleanupErr`.
  - Compared with the StatefulSet plugin and controller on a cluster: pods move instantly; the stable revision moves only through `PromoteFull` or by hand, where the StatefulSet controller makes the update revision current as soon as every pod is updated and Ready (`kubernetes@v1.34.5/pkg/controller/statefulset/stateful_set_utils.go:642-650`); an abort takes one pod per reconcile with the real plugin (`sts.go:681-728`).
- **`stubPluginManager`** (`:50-66`): `GetPlugin` returns the stand-in or a set error; `IsBuiltinEnabled` and `EnabledPlugins` are not reached (only `SetupWithManager` calls them).
- **`eventLog`** (`events_test.go`): see the end of this section.

### The harness [read]

- `newReconcileHarness` (`:212-247`) builds both fakes, the stand-in and the stub manager, and sets `timeutil` to `h.now` = 2025-01-01T00:00:00Z, restored by `t.Cleanup`. `advance(d)` steps it. No test is parallel; the clock, `defaults.SetMetricCleanupDelaySeconds` (`:869`) and the prometheus vectors are process-wide.
- `reconcile()` re-reads the RolloutPlugin from the fake before each pass (immediately consistent: the stale-cache requeue `c.go:289-292` is executed by no test [ran]), calls `reconcile`, requires no error, and reads it back. Requeues are returned and read, never acted on: the tests call `reconcile` by hand as often as they need.
- `updateSpec` / `updateStatus` stand for the user (`kubectl` / the plugin CLI): spec through a main-resource update, status (`abort`, `restart`, `promoteFull`, `pauseConditions: null`) through the status subresource, as `When.AbortRolloutPlugin` and friends do on a cluster (`test/fixtures/when.go:1256-1334`).
- Recorder: `eventLog` in 7 tests; nil in the other 14 harness tests, which therefore cannot see events. MetricsServer: nil except in one subtest of `TestDeletionCleanupFinalizer`. InstanceID: empty.

### The e2e harness for this controller [read]

- **The controller-runtime client of the RolloutPlugin controller goes through the fault transport.** The chain: `test/fixtures/controller.go:129-130` wraps the config with `calls.wrap`; `controller/options.go:171, :176` copies it and chains the metrics wrapper after it (`argoproj/pkg@v0.13.6/kubeclientmetrics/metric.go:176-187`); `options.go:377` passes it to `newRolloutPluginController`; `wiring:126` builds the manager with it, and controller-runtime builds the HTTP client of the manager's cache and client from it (`controller-runtime@v0.22.5/pkg/cluster/cluster.go:183-202, :252-254`). The built-in StatefulSet plugin is built from the same config (`wiring:140`) and builds its cache, client and API reader from it (`sts.go:423, :440, :447`). The e2e RPC plugin `resource/e2e-test` is a process of its own with `ctrl.GetConfig()` (`test/cmd/resource-plugin-e2e/internal/plugin/plugin.go:37-50`): its calls are not seen.
- **What a `Fault` can reach** of this controller: only calls whose path names the test's namespace (`test/fixtures/apicalls.go`, `Fault` doc). That is: the patches of the RolloutPlugin and of its status; create, patch, delete and the fallback get of AnalysisRuns; the live gets of AnalysisTemplates in validation (`c.go:1450`); the StatefulSet plugin's server-side-apply patches of the StatefulSet, its pod deletions and its two live gets of the StatefulSet (`sts.go:184` when the partition was overridden, `:772` in `DeletionCleanup`). Not reachable: everything read through the caches (the RolloutPlugin, the AnalysisRun list, the workload metadata, the templates when a run is created, the plugin's StatefulSet and pod reads), because informers list and watch across all namespaces.
- `ControllerWrites()` records the writes above, including the StatefulSet plugin's partition patches and the events the recorder creates. `ControllerLog()` keeps lines with a `namespace` field: the reconciler's lines have one (`c.go:272`).
- **Blind spots of the harness for this controller.** The manager logs through `NullLogSink` (`wiring:62`), and controller-runtime recovers a panic of a reconciler by default and hands it to klog (`controller-runtime@v0.22.5/pkg/internal/controller/controller.go:191-207`). The e2e panic hook looks for "Recovered from panic" on the shared logrus logger (`test/fixtures/controller.go:331-345`) and `ExpectNoControllerSyncErrors` for "syncHandler error" (`test/fixtures/env.go:552-566`); neither sees a RolloutPlugin reconcile that panics or returns an error. A scenario has to look for the reconciler's own lines ("Failed to process rollout", "Failed to update status", …) in `ControllerLog()`.
- The RolloutPlugin cache of the manager is filtered by the instance-id label (`wiring:89-90`): an object labelled with `InstanceIDOfNoController()` (`test/fixtures/component_plugin.go`) is left alone by the e2e controller.
- What the CI cluster runs, by reading: the built-in plugin `argoproj/statefulset` and `resource/e2e-test` (`test/e2e/rolloutplugin/argo-rollouts-config.yaml:11-15`). The e2e plugin's `Validate` accepts any spec, its `WatchedGVK` is StatefulSet, its `Abort` and `Restart` do nothing, `VerifyWeight` is always true.
- Five of the e2e tests named below use templates whose web metric asks `https://dns.google` (`rp_test:119-205`): `BackgroundAnalysisSuccess`, `BackgroundAnalysisFail`, `AnalysisRunOwnership`, `InlineAnalysisInconclusive`, `AbortTerminatesAnalysis`. With the controller in the test binary, that request leaves the CI runner.

### `events_test.go`: is `eventLog` enough? [read]

- It implements `utils/record.EventRecorder`: `Eventf` and `Warnf` append `opts.EventReason` to a list under a mutex; `Events()` returns a copy; `K8sRecorder()` returns client-go's `FakeRecorder(1000)`, an in-memory channel with no API behind it. It is not a fake of Kubernetes. Nothing in `rolloutplugin/` calls `K8sRecorder()` [read: grep].
- **Enough for what the tests read.** The tests read only reasons and their counts (`countEvents`, `Contains`), which is all the deleted `record.FakeEventRecorder` gave them too (`git show c31a846d:utils/record/record.go:111-138, :206-210`).
- **What it lacks**, compared with the old recorder and with the hand-written recorders of earlier phases (`rollout/status_logic_test.go:37-52`, `analysis/fixture_test.go:297-330`, `test/fixtures/component.go` `RecordedEvents`):
  - the event type: Normal and Warning are not told apart (e.g. that `AbortIgnored` or `InvalidSpec` are warnings cannot be asserted);
  - the message, formatted: the old recorder ran the real `defaultEventf`, which formats with `fmt.Sprintf` (`utils/record/record.go:120-126`); the formatted text, and the defect in B3, cannot be seen;
  - the object the event is about (the analysis recorder panics on a nil object);
  - the old recorder also counted `rolloutplugin_events_total` and sent notifications; no test asserted either.
  - `K8sRecorder()` returns a working recorder where a panic or nil (as in the earlier phases) would show that nothing uses it.
- Suggested: KEEP it, preferably recording `"Type Reason: message"` as `rollout/status_logic_test.go` does. It goes with whatever G-RP1 becomes.

## 2. One row per test

All in `rolloutplugin/controller_test.go`. "Only this test" blocks are of `c.go` unless a file is named; every harness test also executes the common path (`reconcile`, `updateStatus`, `calculateFinalRolloutPluginConditions`, `checkPausedConditions`, the analysis reconcile, `pauseContext`) [ran: `percover/cov.txt`].

| # | Test (line, body lines; subtests) | Fake? | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only this test [ran] | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|---|
| R1 | :349 TestTimedPauseAdvances (44; 2: string duration `10s`, numeric duration `10`) | yes | At a timed pause step the rollout adds a CanaryPauseStep pause condition, is Paused (phase and Progressing reason) and requeues for the remaining 6 s after 4 s; after 11 s it advances without a promote and clears the pause, and the rollout completes Healthy with weights 50 then 100. A numeric duration works as a string one. | Q, S, Pl | time stepped by hand (4 s, 7 s); stand-in | processCanaryRollout pause branch, CompletedCanaryPauseStep; :1218-1221, :1228-1232 (remaining-time requeue), `p.go:120-125` (duration elapsed) | partly: TestRolloutPluginTimedPause (`rp_test:1845`), `pause: {duration: 5s}` between setWeight 50 and 100, asserts only that it ends Healthy without a promote. Not: Paused while waiting, the requeue, a numeric duration (no e2e step has one) | PURE, G-RP1, body kept |
| R2 | :398 TestIndefinitePausePromote (32) | yes | An indefinite pause with timeoutSeconds 30 holds its step for an hour without timing out (reason Paused, weights [20]); clearing `pauseConditions` advances it, and the resume restarts the timeout clock (reason Progressing, not TimedOut). | S, Pl | time stepped (1 h); stand-in | CompletedCanaryPauseStep, checkPausedConditions, RolloutPluginTimedOut; `p.go:117-120` (resumed by the user) | partly: TestRolloutPluginBasicCanary (`rp_test:211`), StepPauseAndPromote (`:370`), CanaryMultipleSteps (`:275`): Paused at the pause step, promote → next step / Healthy. None has timeoutSeconds with a pause step | PURE, G-RP1 |
| R3 | :434 TestManualPauseHoldsRollout (43) | yes | `spec.paused` mid-rollout holds step 1 for 30 min with timeoutSeconds 30 and timeoutAbort: phase Paused, reason Paused, no SetWeight, no abort, no promote, no Resumed event. Unpausing gives exactly one Resumed event, goes on from step 1 (weights [20, 50]) with reason Progressing, and the rollout completes without an abort. | S, E, Pl | time stepped (3 × 10 min); stand-in | reconcile :505-527, pausedHoldMessage; :511-515 (Paused event), :521-525 (Resumed event), :1042-1046 (Completed event: the only test with a recorder at completion) | partly: TestRolloutPluginManualPause (`rp_test:338`): `spec.paused` at a timed pause step → Paused; resume → Healthy, `spec.paused` false. ObservedGeneration (`:1813`), PauseResumeDuringRollout (`:398`). Not: step and partition held over time, no timeout while paused, the Resumed event | PURE, G-RP1 |
| R4 | :480 TestAbortWhileManuallyPaused (20) | yes | `spec.paused` does not block a user abort: one Abort, Aborted, AbortedRevision `rev-2`, phase Degraded, no further SetWeight. | S, Pl | stand-in (the abort completes in one call) | reconcile :529-535, reconcileAbort, abortRollback, markAborted; none | no. TestRolloutPluginAbort (`rp_test:428`) aborts without `spec.paused`: Degraded, Aborted, AbortedRevision, AbortedAt, partition blocked | PURE, G-RP1. A cluster variant is TestRolloutPluginAbort with `PauseRolloutPlugin()` before the abort |
| R5 | :503 TestTimeoutAbort (34; 2: NoAbort, Abort) | yes | A setWeight step that never verifies, timeoutSeconds 30: still Progressing at 20 s; past 30 s, without timeoutAbort, reason TimedOut, not aborted, no Abort, Degraded; with it, aborted, Degraded. | S, Pl | time stepped (2 × 20 s); stand-in stuck | reconcile :547-585; :571-575, :578 (abort on timeout) | yes: TestRolloutPluginTimeoutNoAbort (`rp_test:724`): timeoutSeconds 5, a step that cannot converge in time (30 s grace), waits for reason TimedOut, asserts not Aborted and Degraded. TestRolloutPluginTimeoutAbort (`:796`): Degraded, then Aborted. The 20-s boundary is in `utils/conditions` TestRolloutPluginTimedOut_UsesTimeoutSeconds (no fake) | COVERED (both subtests). PURE G-RP1 costs nothing if the in-process Abort counts are wanted |
| R6 | :541 TestRestartRerunsAnalysis (35) | yes | After an abort caused by a failed step AnalysisRun, `status.restart` calls Restart once, clears Aborted, AbortedAt and the step-run reference and returns to step 0; the analysis step gets a new run (another name; 2 runs) instead of re-aborting on the old one, and the rollout completes Healthy (weights [20, 20]). | S, A, Pl | run phases set by hand (Failed, Successful); stand-in | processRestart, clearAbortedState, reconcileStepBasedAnalysisRun, createAnalysisRun; `a.go:281-283`, :241-245, :459-461, :1060-1070, :1279-1282, :1297, :1307-1342 | partly: TestRolloutPluginRestartAfterAbort (`rp_test:510`), MultipleRestarts (`:567`): restart after a user abort, RestartCount, RestartedAt, not aborted, step 1, Healthy. InlineAnalysisFail (`:1358`): a failed step run aborts. No restart after an analysis abort | PURE, G-RP1 |
| R7 | :580 TestPluginValidationRejectsSpec (33) | yes | When the plugin's Validate rejects the spec: InvalidSpec True with "Plugin 'argoproj/statefulset' rejected the spec: …", the same text in `status.message`, the condition's LastTransitionTime unchanged a minute later, no SetWeight, no promote; once Validate passes, InvalidSpec is removed and the pending revision runs from step 0 to step 1. | S, Pl | rejection set by hand on the stand-in (C5); time stepped (1 min) | reconcile :415-433, setInvalidSpec; :427-433 | partly: TestRolloutPluginInvalidSpecRejectedByPlugin (`rp_test:1064`): `plugin.config` → InvalidSpec, reason and both texts, not Healthy; `config: null` → condition gone, Healthy. Only on a first deploy: nothing to hold, no timestamp check | PURE, G-RP1 |
| R8 | :616 TestInvalidSpecReportedOnce (50; 3: plugin rejects the spec, plugin not enabled, missing analysis template) | yes | Each of the three causes sets InvalidSpec with the cause in its message and gives one InvalidSpec event over three reconciles; a changed rejection is reported again (2 events). | S, E | plugin rejection / not-enabled error set by hand; time stepped (not needed for the assertions) | setInvalidSpec, validateReferencedResources, fetchAnalysisTemplates; :390-392, :411-412, :1405-1410, :1451-1453, :1748-1750 | partly: InvalidSpecRejectedByPlugin (`rp_test:1064`, condition and message), InvalidSpecPluginNotFound (`:926`, condition present only). No event count; no missing template | PURE, G-RP1 (all three) |
| R9 | :669 TestAbortFailureReported (24) | yes | While Abort fails, the rollout is not aborted, Progressing reason ReconciliationError, "Failed to abort rollout: connection refused" in the message, one ReconciliationError event over three attempts; once Abort works the abort completes (Aborted, Degraded). | S, E, Pl | Abort error from the stand-in | reconcileAbort, abortRollback, setReconciliationError, markAborted; :141-143, :190-195, :232-236, :1207-1211 | no | PURE, G-RP1. Cluster alternative SC-RPERR (c) |
| R10 | :697 TestPluginViewFence (40; 5: older, equal, newer, not reported, not comparable) | yes | When the plugin reports a workload resourceVersion older than the one the controller read, the pass requeues after StaleCacheRequeueDelay, writes no status and does not SetWeight, and goes on once the plugin catches up; an equal, newer, empty or non-numeric version never holds the rollout. | Q, S (absence: resourceVersion unchanged), Pl | plugin-reported version set by hand; the fake's numeric `999` | pluginViewIsBehind, reconcile :451-457; :451-457, :1571-1572 | no; informer lag cannot be provoked on demand | PURE: G-FENCE rows for all five outcomes (the function exists); `older` keeps its body in G-RP1 for the requeue and the absent write |
| R11 | :740 TestWorkloadRef (23; 2) | yes | (1) :741 a workloadRef to a missing StatefulSet: Progressing ReconciliationError `Failed to get workload: statefulsets.apps "missing" not found`, requeue 1 s, the plugin not asked for status. (2) :752 a workloadRef of kind Deployment with a plugin that manages StatefulSets: InvalidSpec "… must reference a StatefulSet.apps, the kind the plugin manages, got apps/v1 Deployment", plugin not asked for status. | Q, S, Pl (absence) | (1) the fake's NotFound text (C2); (2) a plugin whose Validate accepts the kind (C3) | getWorkload, workloadKindFor; :436-446, :1539-1541, :1558-1560 | no | (1) SCENARIO SC-RPREF: the real text, and recovery when the StatefulSet appears through the workload watch, which no unit test executes. (2) PURE G-KIND (the function exists) |
| R12 | :816 TestDeletionCleanupFinalizer (132; 7, listed below) | yes | See below. | P, Q, E, M, Pl | the fake's deletion semantics; a finalizer rule the fake does not enforce (C4); MetricCleanupDelay 0 (process-wide); plugin and manager errors set by hand | Reconcile, handleDeletion, setFinalizers: 33 blocks, all only this test (:270-321, :326-360, :365-372) | partly: TestRolloutPluginDeletionReleasesPartition (`rp_test:1926`): the finalizer is on the RolloutPlugin mid-rollout (`:1938`); delete → object gone, partition 0, no field owned by the plugin, the StatefulSet finishes its own rolling update. DeletionKeepsSharedPartition (`:1957`). Not: another controller's finalizer, the event, a failing cleanup, a plugin not enabled or unavailable, metrics, deletion before the finalizer | rows 1, 2, 4, 5, 6, 7 COMPONENT CP-RPDEL; row 3 PURE G-RP1. Without a component test: rows 1, 2, 5 SCENARIO SC-RPDEL and the rest PURE |
| R13 | :953 TestPromoteFullCancelsInconclusiveAnalysis (46) | yes | Paused by an Inconclusive background run, promoteFull clears the pause, cancels the running step run (`spec.terminate`), drops both run references, creates no run and skips the remaining steps; it stays set, without a re-pause, while pods converge ("Waiting for all pods to be updated"); it is cleared once they have, then Healthy and Completed. | S, P, A, Pl | run phase set by hand (Inconclusive); 5 pods kept unready | reconcileAnalysisRuns promoteFull branch, reconcileBackgroundAnalysisRun, cancelAnalysisRuns; `a.go:342-343`, :1072-1075 | partly: InlineAnalysisInconclusive (`rp_test:1508`): an Inconclusive step run pauses with InconclusiveAnalysis and ControllerPause. PromoteFull (`:607`): promoteFull at a pause step → Healthy, PromoteFull false. Not together; nothing on cancelling runs or promoteFull staying set | PURE, G-RP1 |
| R14 | :1003 TestAnalysisRunCreateErrorResumesAtStep (53) | yes, + reactor | When creating the step run is refused, the rollout stays at the analysis step, Progressing False ReconciliationError "Failed to reconcile AnalysisRuns: …", Degraded, requeue 1 s; a repeat keeps LastTransitionTime and gives no second event; once creation works it resumes at that step (weights [20, 40], then 60), not from step 0. | Q, S, E, Pl | injected error on `create analysisruns` (reactor on the argoproj fake); time stepped (1 min); run phase set by hand | createAnalysisRun error path, setReconciliationError, the stale-error clear (:604-615); `a.go:129-132, :170-172, :475-478, :555-566` (run status events: the only test with a recorder and runs), :976-981 | no | PURE, G-RP1 (the reactor becomes an error of the harness's create). Cluster alternative SC-RPERR (d) |
| R15 | :1059 TestTimeoutCancelsAnalysisRuns (24) | yes | A rollout that times out without timeoutAbort cancels its running background run (`spec.terminate`) and keeps the reference, creates no other run, is not aborted. | S, P, A | time stepped (40 s); stand-in stuck | reconcile :704-713, reconcileAnalysisRuns not-progressing branch; none | no. AbortTerminatesAnalysis (`rp_test:2168`) is about an abort | PURE, G-RP1 |
| R16 | :1087 TestPodProgressRefreshesTimeout (27) | yes | Pods becoming Ready while a step does not verify reset the timeout clock (LastUpdateTime = now): 40 s after the step began but 20 s after the last progress it has not timed out; 31 s without progress it times out at step 0. | S | time stepped; unready counts set by hand | calculateFinalRolloutPluginConditions → RolloutPluginMadeProgress; none | no | PURE, G-RP1 |
| R17 | :1117 TestTransientPluginErrorRetries (28) | yes | A plugin manager error other than not-enabled gives Progressing ReconciliationError "Failed to get plugin: plugin process exited", no InvalidSpec, Degraded, requeue 1 s; when the plugin is back the rollout goes on at step 1 (weights [20, 60]) with reason Progressing. | Q, S, Pl | manager error set by hand | reconcile :396-410, :604-611; :399-410 | no; cannot be produced on demand on a cluster (the built-in plugin is always there; the e2e RPC plugin cannot be stopped by a test) | PURE, G-RP1 |
| R18 | :1148 TestPromoteFullClearedOnNewRevision (28) | yes | A promoteFull still waiting for pods is dropped when a new revision appears; the new revision starts at step 0 and pauses at its pause step, without a second PromoteFull (weights [20, 20]). | S, Pl | stand-in (unready pods; revision changed by hand) | reconcile :628-691; :652-655 | no. NewRevisionMidRollout (`rp_test:659`) changes the revision while paused, without promoteFull | PURE, G-RP1 |
| R19 | :1180 TestAbortIgnoredWhenUpdatedPodsNotReady (22) | yes | A user abort when every pod runs the updated revision but none is Ready is ignored: `status.abort` cleared, not aborted, no Abort, `status.message` "Abort ignored: nothing to roll back: all pods already run revision rev-2", an AbortIgnored event. | S, E, Pl | a workload with current = update revision and no pod Ready (C6) | reconcileAbort :159-175; :161-174 | partly: TestRolloutPluginAbortIgnoredWhenFullyUpdated (`rp_test:2056`): setWeight 100, waits for currentRevision = updateRevision (all updated and Ready), abort → cleared, not Aborted, Paused, event AbortIgnored. Not the not-Ready case, not the message | PURE, G-RP1 |
| R20 | :1205 TestShouldReconcileOnDeletion (14) | no | The update predicate fires when a deletionTimestamp appears and not when only a finalizer was added. | R | nothing (C7 on the object it builds) | shouldReconcileRolloutPluginUpdate: 7 blocks, all only this test | executed by every e2e RolloutPlugin test, asserted by none | KEEP (optionally with the four untested outcomes as rows, B7) |
| R21 | :1224 TestSetWeightErrorReported (37) | yes | A conflict from SetWeight writes nothing (no step index) and gives no ReconciliationError event. Another SetWeight error is written to `status.message` ("Failed to set weight: …"), keeps phase and reason Progressing at step 0, requeues after 30 s and gives a ReconciliationError event on every attempt (2), without repeating the rollout-start event; once SetWeight works the rollout goes on (weights [20, 60], step 2). | R (error), Q, S, E, Pl | SetWeight errors from the stand-in (a conflict, a plain error) | reconcile :794-817; :796-816, :1101-1105 | no | PURE, G-RP1. Cluster alternative SC-RPERR (a), (b) |
| R22 | :1265 TestBackgroundAnalysisCancelledWhenNotNeeded (34; 2: every pod runs the updated revision, background analysis removed) | yes | A running background run is cancelled (`spec.terminate`) and its reference dropped (1) when every pod runs the updated revision mid-rollout (setWeight 100), (2) when the background analysis is removed from the spec; in (2) the rollout stays Paused at its pause step. | S, P | (1) the stand-in's stable revision moved by hand | reconcileBackgroundAnalysisRun `cancelCurrent`; `a.go:306-309` | no | PURE, G-RP1 (both) |

R12's subtests:
1. :840 "finalizer added once, other finalizers kept": two `Reconcile`s leave `[example.com/keep, rolloutplugin.argoproj.io/deletion-cleanup]`.
2. :849 "cleanup runs, then only its finalizer is removed": after a delete, one `Reconcile` calls DeletionCleanup once, removes only its own finalizer (the other stays, `deletionTimestamp` set) and records `RolloutPluginDeleted`; the next `Reconcile` does not clean up again.
3. :868 "deleted once cleaned up, then its metrics are removed": with a MetricsServer and the cleanup delay set to 0, the object is gone after the cleanup and the next `Reconcile` (NotFound) removes its `rolloutplugin_reconcile` series.
4. :888 "failed cleanup keeps the finalizer and is retried": two failing attempts each return RequeueAfter 30 s, keep the finalizer and record `RolloutPluginDeletionCleanupFailed` (2); the third succeeds and the object is gone.
5. :910 "plugin not enabled skips cleanup": no DeletionCleanup; the object is gone.
6. :923 "plugin unavailable keeps the finalizer": RequeueAfter 30 s, no DeletionCleanup, finalizer kept, `RolloutPluginDeletionCleanupFailed`.
7. :938 "deleted before the finalizer was added": no DeletionCleanup; the finalizers stay `[example.com/keep]`.

## 3. Groups

### Pure groups

**G-RP1, the reconciler over a seam instead of the two fakes** (R1–R4, R6–R9, R13–R19, R21, R22; R10 `older`; R12 row 3; R5 if not COVERED).
- **Production change, extraction only.** Replace the calls of 12 of the 13 kinds in the table of section 1 (all but the list of RolloutPlugins, which no unit test reaches) by unexported function fields on `RolloutPluginReconciler`, defaulted on first use from `Client` and `ArgoProjClientset` (with a `sync.Once`, as `getVersionTracker` does, so that the struct literal of the wiring, `wiring:192-202`, stays as it is). This is the pattern of `analysis/controller.go:82-88` (`getSecret`, `deleteAnalysisRun`, `patchAnalysisRun`) and its fixture. Suggested fields and their call sites:
  - `getRolloutPlugin(ctx, key)` — `c.go:277`
  - `patchRolloutPlugin(ctx, rp, base, optimisticLock bool)` — `c.go:368`, `:499` (production keeps building the merge patch)
  - `patchStatus(ctx, rp, base)` — `c.go:1496`
  - `getWorkloadMetadata(ctx, key, gvk)` — `c.go:1558`
  - `getTemplate(ctx, ns, name)`, `getClusterTemplate(ctx, name)` — `c.go:1450, :1456` (live)
  - `getCachedTemplate`, `getCachedClusterTemplate` — `a.go:403, :410` (kept apart from the live ones, so that what is read where does not change)
  - `listAnalysisRuns(ctx, ns)` — `a.go:53`
  - `getAnalysisRun(ctx, ns, name)` — `a.go:79`
  - `createAnalysisRun(ctx, run)` — `a.go:474`; `utils/analysis.createWithCollisionCounter(logCtx, create, get, run)` already takes the create and get as functions (`utils/analysis/helpers.go:274-276`), so the collision counter stays in production code and is exercised
  - `patchAnalysisRun(ctx, ns, name, patch)` — `a.go:503`; `deleteAnalysisRun(ctx, ns, name)` — `a.go:528`
  - `findRolloutPluginsForWorkload`'s list (`c.go:1718`) stays on the client: no unit test reaches it.
- **Harness** (replacing `:201-303`, `:770-781`): the stored RolloutPlugin (status replaced by `patchStatus`, finalizers by `patchRolloutPlugin`, a resourceVersion counter so that `recordWrite` and the stale check have something to compare, and `generation` bumped by `updateSpec`, which the fake does not do); the workload's resourceVersion; the templates; the runs by name (with `createErr` for R14); a list of writes. Deletion for R12 row 3: `delete()` sets `deletionTimestamp` while finalizers remain; `getRolloutPlugin` answers NotFound once the written finalizer list is empty. The stand-in plugin, the stub manager, `eventLog` and the stepped clock stay as they are.
- **Bodies.** 19 of the 22 bodies use only harness methods and stay as they are [read]. Three change a few lines: R10 reads the workload's version from the harness instead of `h.r.Get` (`:713-716`); R12 row 3 uses the harness's delete and "gone" (`:828-838`); R14 sets `h.createErr` instead of `h.argo.PrependReactor` (`:1014-1019`).
- **Lost against today**: the fake's JSON round trip (times truncated to seconds: `h.now` has no sub-second part, no assertion depends on it [read]), its status-subresource separation and resourceVersion conflicts (asserted by no test [read]). Nothing a test asserts.
- Size: 23 units.

**G-FENCE, the plugin-view fence** (R10, five rows). `pluginViewIsBehind(status *ResourceStatus, workload metav1.Object) bool` (`c.go:1567-1573`) is a plain function today. Rows, workload at `999`: observed `998` → true; `999`, `1000`, `""`, `not-a-number` → false. Rows nothing has today: nil status → false; workload version not numeric, observed `1` → false. No production change.

**G-KIND, the workload kind the plugin manages** (R11 row 2). `(&RolloutPluginReconciler{}).workloadKindFor(rp, plugin)` (`c.go:1529-1543`) needs only a plugin that reports its kind (`fakeResourcePlugin`). Rows: `apps/v1 StatefulSet` → apps/v1 StatefulSet; `apps/v1 Deployment` → the error text of R11; `apps/v1beta2 StatefulSet` → accepted, since only group and kind are compared (`:1539`); an apiVersion that does not parse → error; an entry in `workloadKinds` is used instead of `WatchedGVK` (a plugin whose `WatchedGVK` fails). No production change.

**KEEP** R20 as it is. The four outcomes of the predicate no test asserts (same resourceVersion, generation change, a status command, a change in the number of pause conditions) would be four more rows of the same table (B7).

### Component group

**CP-RPDEL, deletion and the finalizer against the API server** (R12 rows 1, 2, 4, 5, 6, 7).
- Why a component test: these rows are about what the API server does with finalizers and deletion, which the fake imitates and in one point does not (C4); the errors come from the plugin and the plugin manager, which a component test can stand in for, so no fault and no wait of 30 s is needed.
- Needs in `test/fixtures`: a controller-runtime client for the test's namespace (there is none: `KubeClient`, `DynamicClient`, `RolloutsClient` [read `component.go`]), built from the shared rest config with a scheme of `v1alpha1`, `apps/v1`, `core/v1`, ideally recording its writes as `RecordingKubeClient` does. In the test file: a stand-in `ResourcePlugin` that counts `DeletionCleanup` and returns a set error, and a stub `PluginManager` (neither is Kubernetes). `RecordedEvents` exists.
- Create: a StatefulSet with `replicas: 0` (a valid object, no pods) and RolloutPlugins labelled with `InstanceIDOfNoController()` (`ApplyManifestsOfAnotherInstance`), so that the e2e controller leaves them alone [read `wiring:89-90`]. Build `&rolloutplugin.RolloutPluginReconciler{Client: <that client>, ArgoProjClientset: RolloutsClient(), PluginManager: stub, Recorder: &RecordedEvents{}}` and call `Reconcile(ctx, req)` by hand.
- Rows and assertions:
  - row 1: RolloutPlugin with `finalizers: [e2e.argoproj.io/keep]`; `Reconcile` twice → finalizers `[e2e.argoproj.io/keep, rolloutplugin.argoproj.io/deletion-cleanup]`; one `patch rolloutplugins/<name>` among the recorded writes.
  - row 2: delete it with the test's client; `Reconcile` → `deletionTimestamp` set, finalizers `[e2e.argoproj.io/keep]`, one DeletionCleanup, event `Normal RolloutPluginDeleted: RolloutPlugin '<name>' deleted`; `Reconcile` again → no second call, no write. Remove the other finalizer → NotFound.
  - row 4: the stand-in fails twice → each `Reconcile` returns RequeueAfter 30 s, the finalizer stays, two `Warning RolloutPluginDeletionCleanupFailed`; then succeeds → NotFound.
  - row 5: stub answers `ErrPluginNotEnabled` → no DeletionCleanup, NotFound.
  - row 6: stub answers another error → RequeueAfter 30 s, finalizer kept, one warning event.
  - row 7: RolloutPlugin with only `e2e.argoproj.io/keep`, deleted before any `Reconcile`; `Reconcile` → no call, finalizers `[e2e.argoproj.io/keep]`, no write. Had the code added its finalizer first, the API server would refuse it (the fake does not, C4), and `Reconcile` would return that error.
- Cannot show: the real StatefulSet plugin's cleanup (the e2e Deletion tests do); the controller's watch bringing the deletion to the reconciler (any e2e deletion test does); the metrics row (PURE: its cleanup delay is process-wide and would change the in-process controller's too).
- One test, six rows, no pods, no faults. Duration not determined.

### Scenario groups

**SC-RPREF, a RolloutPlugin whose StatefulSet does not exist yet** (R11 row 1).
- Create the RolloutPlugin alone (`argoproj/statefulset`, a setWeight step), its `workloadRef` naming a StatefulSet that is not there. `RolloutPluginObjects` renames both objects to the test's unique name and `ApplyManifests` applies them together, so the StatefulSet has to be applied afterwards from a manifest that carries that name (a small helper, or a template with `RolloutPluginObj().GetName()`).
- Wait for phase Degraded; assert the Progressing condition is False with reason ReconciliationError and a message that starts with `Failed to get workload:` and says not found (by reading, `StatefulSet.apps "<name>" not found` from the manager's cache); assert the RolloutPlugin has the deletion-cleanup finalizer (added before the workload is read, `c.go:307-312`).
- Then apply the StatefulSet (1 replica); wait for Healthy. That shows the workload watch mapping the new StatefulSet to the RolloutPlugin (`SetupWithManager`, `findRolloutPluginsForWorkload`, 0 % in unit tests [ran]).
- Faults: none. Cannot show: the 1-s requeue value; that the plugin was not asked for status.

**SC-RPDEL, deletion with the real controller** — only if CP-RPDEL is not wanted.
- (a) A new test: `rpCanary2Replicas` with `metadata.finalizers: [e2e.argoproj.io/keep]`, steps setWeight 50, pause; StartEventWatch; Healthy; assert the two finalizers and, after `WaitForControllerQuiet`, one `patch rolloutplugins/<name>` without subresource in `ControllerWrites()`. Update the image, wait for step 1; delete with `RolloutsClient()` (not `DeleteRolloutPlugin`, which waits for NotFound); wait for finalizers `[e2e.argoproj.io/keep]`; assert the event `RolloutPluginDeleted` (read before the object is gone: `GetRolloutPluginEventReasons` gets the object first), `pluginOwnsStatefulSetFields` false, partition 0; remove the other finalizer → NotFound. Replaces rows 1 and 2.
- (b) Extend TestRolloutPluginInvalidSpecPluginNotFound (`rp_test:926`): after the InvalidSpec check, assert the finalizer is there, then `DeleteRolloutPlugin()`. Replaces row 5.
- The test environment releases finalizers of RolloutPlugins at cleanup (`test/fixtures/env.go:396-406`).

**SC-RPERR, the controller when a write of its own or of the plugin fails** — alternatives, not my first suggestion; and (e) would show B1. All need the in-process controller (`FailControllerCalls`).
- (a) SetWeight fails: `Fault{Verb: "patch", Resource: "statefulsets", Name: <sts>, Status: 500}` before the image update (the controller's first partition patch after the image update is SetWeight's, `sts.go:521-545`); wait for `status.message` "Failed to set weight: failed to update StatefulSet partition: …" with phase Progressing; a ReconciliationError event; `Hits() >= 1`; `Remove()`; wait for step 1. A second attempt comes only after `errorRetryDelay`, 30 s (`c.go:135`). For R21.
- (b) A conflict: the same with `Status: 409, Times: 1`: `Hits() == 1`; in `ControllerWrites()` no `patch rolloutplugins/status` between the injected answer and the next `patch statefulsets`; no ReconciliationError event. The plugin wraps the error with `%w` and `IsConflict` unwraps (`apimachinery@v0.34.5/pkg/api/errors/errors.go:816-818`). For R21.
- (c) Abort fails: at the pause step, the same fault, then `AbortRolloutPlugin()`; Progressing reason ReconciliationError, "Failed to abort rollout: failed to update StatefulSet during abort: …", exactly one such event while `Hits()` grows (requeue 1 s); `Remove()` → Aborted, Degraded, partition blocked. For R9.
- (d) Creating the step run fails: `Fault{create, analysisruns, 500}`, steps setWeight 20, setWeight 40, analysis (`rp-sleep-job`, exit 0), setWeight 60 (a Job pod per run); Degraded with "Failed to reconcile AnalysisRuns: …" at step 2, one event, `Hits() >= 2`; `Remove()` → step 3 and Healthy; the partition patches in `ControllerWrites()` never go back to the step-0 value. For R14.
- (e) A template cannot be read once: `Fault{get, analysistemplates, 500, Times: 1}` on a RolloutPlugin with an analysis step; by reading it becomes InvalidSpec (B1). No unit test has it.
- Cannot show: the exact requeue values (only by timing), the stepped-time parts.

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **A transient error reading an AnalysisTemplate marks the RolloutPlugin InvalidSpec and does not retry.** `fetchAnalysisTemplates` turns any error of its live get into "AnalysisTemplate '%s' not found: %w" (`c.go:1450-1452, :1456-1458`); `validateReferencedResources` sets InvalidSpec with a warning event (`:1404-1410`); `reconcile` returns `ctrl.Result{}` with no error (`:390-392`), so nothing is requeued [read]. The next pass comes from a watched change (spec, a user status command, a run's phase, a workload change) or the manager's resync, 10 h by default and not set by the wiring (`controller-runtime@v0.22.5/pkg/cache/cache.go:46`, `wiring:84-108`) [read]; a rollout paused at a step with settled pods could stay InvalidSpec until then (inference). Only the NotFound case is tested (R8 row 3). Reachable with SC-RPERR (e) (inference). These live gets are also made on every pass of every RolloutPlugin with analysis, including the 1-s requeues [read].
2. **The rollout-start event is recorded twice when the first attempt for a revision ends in a conflict.** "RolloutPlugin updated to revision …" (reason `RolloutPluginProgressing`, `c.go:739-743`) is recorded before the status write; a conflict returns without writing (`:798-800`), so the retry starts the rollout again and records it again: `[RolloutPluginProgressing RolloutPluginProgressing RolloutPluginCompleted]` for one revision [probe P2]. R21's arithmetic (`:1241, :1254`) accepts it either way (C9).
3. **Event messages are passed as format strings.** `Warnf(rp, opts, msg)` with a message built from user or error text at `c.go:170-172` (`newStatus.Message`), `:233-235` (the abort message), `:344` (the cleanup error), `:1749` (the InvalidSpec message, which carries the plugin's error, e.g. the StatefulSet plugin quotes `spec.plugin.config`, `sts.go:134`). The recorder formats with `fmt.Sprintf(messageFmt, args...)` (`utils/record/record.go:125`, `client-go@v0.34.5/tools/record/event.go:476-477`), so a `%` in it (a config value `"25%"`) gives `%!…(NOVERB)` in the event [read]. `go vet` does not flag it [ran]. `eventLog` keeps no message, so no unit test could see it.
4. **`RolloutPluginDeleted` is recorded when the plugin's finalizer is removed, also while another finalizer keeps the object** [ran: R12 row 2 asserts the event with `deletionTimestamp` set and `example.com/keep` still there]. The message says "RolloutPlugin '<name>' deleted" (`c.go:355-359`).
5. **Runs no longer named in status: their cancelling, keeping and deleting by history limit are executed by no unit test** (`a.go:60-66, :193-227, :522-534` [ran]), because the fakes keep runs where the list does not look [probe P3]. No e2e test asserts a run being deleted or a history limit [read: the e2e tests count 1 or 2 runs]. With a cluster-like list, no existing test changes outcome [probe P4].
6. **Decisions executed by no unit test** [ran: `unexecuted-by-controller-tests.txt`], with what the e2e tests assert of them [read]:
   - promoteFull overriding an abort or a timeout (`c.go:480-489`): e2e PromoteFullAfterAbort (`rp_test:2023`) for the abort; nothing for a timeout;
   - promoteFull clearing `spec.paused` (`:495-503`): nothing;
   - restart rejected or deferred without an abort (`:463-472`): e2e RestartRejectedWithoutAbort (`:543`) for the rejection;
   - a new revision clearing an abort or a timeout (`:635-644`): e2e NewRevisionClearsAbort (`:689`) for the abort;
   - a revert to the stable revision (`:674-689`): e2e RevertToStable (`:1989`);
   - steps changed mid-rollout (`:765-774`): e2e StepsChangedMidRollout (`:2098`);
   - promoteFull with nothing to promote (`:780-788`, event `RolloutPluginPromoteFullNoOp`): nothing;
   - the spec failing `ValidateRolloutPlugin` (`:384-388`): e2e InvalidSpecMissingStrategy (`:869`), InvalidSpecFix (`:986`);
   - a background template missing (`:1417-1422`), referenced resources invalid (`:1434-1439`), GetResourceStatus failing (`:589-599`), PromoteFull failing (`:1009-1013`), SetWeight failing at a pause or analysis step (`:1090-1094`), a status patch failing or conflicting (`:1496-1503`), an unknown step type (`:1243-1249`), the stale-cache requeue (`:289-292`), the 3-s requeue while the workload converges (`:851-853`): nothing;
   - `SetupWithManager` and `findRolloutPluginsForWorkload` (0 %): every e2e RolloutPlugin test depends on the workload watch they set up, none asserts it directly.
7. **The update predicate.** Of `shouldReconcileRolloutPluginUpdate`'s six outcomes two are asserted (R20); same resourceVersion, a generation change, a status command, a changed number of pause conditions are executed by no test [ran]. On a real API server, marking a custom resource as deleting bumps `metadata.generation` (`apiserver@v0.34.5/pkg/registry/generic/registry/store.go:1016-1021`), so the generation rule fires before the deletion rule is reached; the deletion rule is redundant there (by reading).
8. **Errors are reported three ways** [read]: a failed plugin lookup, workload read or GetResourceStatus writes status and records no event (`c.go:397-410, :436-446, :589-599`); a failed run reconcile or abort records an event once while the message is the same (`setReconciliationError`, `:933-948`); a failed step (SetWeight, VerifyWeight, PromoteFull) and a failed cleanup record one on every attempt (`:804-807`, `:343-345`). The tests that cover the first kind (R11, R17) have no recorder, so "no event" is asserted by nothing.
9. **The e2e harness does not see this controller's errors and panics** (section 1, blind spots) [read]. A scenario that asserts the controller left a RolloutPlugin alone cannot rely on `ExpectNoControllerSyncErrors`.

## 5. C. Tests that look wrong or vacuous

None asserts nothing, none passes only after another test: each passes on its own [ran: percover, 0 failing alone] and in a shuffled double run [ran: `-count=2 -shuffle=on`].

1. **The count**: 22 top-level tests, not 25 (see "How to read this").
2. **R11 row 1 asserts the fake's error text.** `statefulsets.apps "missing" not found` is what the fake client says; the manager's cache says `StatefulSet.apps "missing" not found` (`cache_reader.go:74-78`), which is what `status.message` would carry on a cluster [read].
3. **R11 row 2 is unreachable with the built-in plugin.** The StatefulSet plugin's `Validate` rejects any kind but `apps/v1 StatefulSet` first, with another message (`sts.go:127-139`), so `workloadKindFor`'s check (`c.go:1539-1541`) is reached only with a plugin whose `Validate` accepts the kind, such as the e2e RPC plugin (`test/cmd/resource-plugin-e2e/internal/plugin/plugin.go:161-163`) [read].
4. **R12 row 7 guards an order the API server guards too.** The fake accepts a new finalizer on an object being deleted [probe P1]; the API server refuses it [read, section 1]. The row would catch an order change; on a cluster the same change would show as a refused write repeated, not as an extra finalizer.
5. **R7's fix is done by hand.** The test edits `spec.plugin.config`, but the stand-in ignores config; what lifts the rejection is `h.plugin.validateErr = nil` (`:606`). The spec edit does not drive the outcome [read].
6. **R19's workload state comes about only after pods lost readiness.** The StatefulSet controller makes the update revision current only when every pod is updated and Ready (`stateful_set_utils.go:642-650`); current = update with no pod Ready is a later loss of readiness (the test's comment says crash-looping) [read].
7. **R20's deleting object keeps generation 1.** The API server bumps the generation of a custom resource when it marks it deleting (B7); the row tests a combination the API server does not produce, for a rule the generation rule already covers [read].
8. **The workload of every harness test has no spec** and is accepted by the fake only [probe P3]; `observedGeneration` is always 0 because the fake never sets a generation [probe P1]. Only the workload's resourceVersion is read [read].
9. **R21 accepts the duplicate event of B2.** `startEventsBefore` (`:1241`) is taken after the conflict attempt already recorded the start once; "+1" passes with and without the duplicate [read; probe P2].
10. **R5 duplicates two e2e tests** (row R5).
11. **The stubs `IsBuiltinEnabled` and `EnabledPlugins` are reached by no test** (only `SetupWithManager` calls them) [read]; `eventLog.K8sRecorder()` returns a working recorder nothing uses (section 1).

## 6. Tally

Units: 15 tests without subtests count once, 7 tests count their 23 subtests: 38.

| Disposition | Units | Which |
|---|---|---|
| KEEP (no fake) | 1 | R20 |
| PURE, seam G-RP1 | 23 | R2, R3, R4, R6, R7, R9, R13, R14, R15, R16, R17, R18, R19, R21 (14); R1 ×2; R8 ×3; R22 ×2; R10 `older`; R12 row 3 |
| PURE, function exists, G-FENCE | 4 | R10 `equal`, `newer`, `not reported`, `not comparable` (and a row for `older`) |
| PURE, function exists, G-KIND | 1 | R11 row 2 |
| COMPONENT CP-RPDEL | 6 | R12 rows 1, 2, 4, 5, 6, 7 |
| SCENARIO SC-RPREF | 1 | R11 row 1 |
| COVERED | 2 | R5 ×2 (TestRolloutPluginTimeoutNoAbort `rp_test:724`, TestRolloutPluginTimeoutAbort `:796`) |
| DROP | 0 | |
| Total | 38 | |

By top-level test (disposition named first): KEEP 1, PURE 18 (17 G-RP1, R10 G-FENCE/G-RP1), split 2 (R11: SC-RPREF + G-KIND; R12: CP-RPDEL + G-RP1), COVERED 1.

**Groups and the tests they take.**

| Group | Tests named first | Rows of other tests |
|---|---|---|
| G-RP1 | R1–R4, R6–R9, R13–R19, R21, R22 (17 tests, 21 units) | R10 `older`, R12 row 3; R5 if not COVERED |
| G-FENCE | R10 (5 rows) | |
| G-KIND | R11 row 2 | |
| CP-RPDEL | R12 rows 1, 2, 4, 5, 6, 7 | |
| SC-RPREF | R11 row 1 | |
| SC-RPDEL (if no CP) | R12 rows 1, 2, 5 | |
| SC-RPERR (alternatives) | | R9, R14, R21; shows B1 |

**Fake Kubernetes today.** 21 of 22 top-level tests (37 of 38 units) stand on the fake controller-runtime client and the fake argoproj clientset through `newReconcileHarness`; one of them also on a `k8stesting` reactor (R14). R20 uses none. No interceptor, no kube fake, no dynamic fake. `events_test.go` has no fake of Kubernetes.

## 7. Not determined

- **Whether the e2e tests named as covering a row pass on this branch.** They have not been run here (no cluster); what they assert is read from their source. Five of them need `https://dns.google` from the CI runner (section 1).
- **The 25 of the brief.** I count 22 here and upstream; I could not tell what else was counted.
- **The status text of a missing workload on a cluster** (`StatefulSet.apps "…" not found`): read from controller-runtime's cache reader, not seen.
- **Whether B1 stalls a rollout in practice**: it depends on whether a watched change reaches the RolloutPlugin before the 10-h resync; not tried.
- **Whether CP-RPDEL is acceptable with a stand-in plugin in a component test.** The brief allows a stand-in `ResourcePlugin` for pure tests and does not say for component tests; I assumed it is. Also not tried: a controller-runtime client built in `test/fixtures` from the shared config.
- **How to produce R19's state on a cluster** (all pods updated, then none Ready): a readiness probe the test can turn off would do it by reading; not tried, so R19 stays PURE.
- **The durations** of CP-RPDEL, SC-RPREF and the SC-RPERR alternatives, and whether SC-RPERR (a)–(d) are stable with requeues of 1 s and 30 s.
- **The harness of G-RP1** is a design, not written: its size and whether the 19 bodies really stay byte-for-byte were judged by reading which harness methods each body calls.
