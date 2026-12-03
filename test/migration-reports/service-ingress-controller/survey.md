<!--
Written by a separate agent, from the tests and the code at `e0932f88`,
before any replacement was written. It was asked for facts per test and for
a suggestion, not for the decision; the decisions will be in
`test/migration-ledger.yaml`. The text is as the agent wrote it. The e2e
cover profile it used for [gap] is that of fork run 46197999412. The paths
it gives for its probes, logs and gap lists are outside the repository;
those files are not kept here.
-->

# Phase 4 survey: the unit tests of `service/`, `ingress/` and `controller/`

Facts per test and a suggestion per test, written from the tests and the code at `e0932f88` before any replacement exists. The decision is not made here. One section per package; each has its numbers, fixture facts, one row per test, groups, behaviour that looks like a defect or that no test asserts (B), and tests that look wrong or vacuous (C).

## How to read this

**Provenance.** Each claim about behaviour carries one of these tags. A sentence without a tag describes the text of a test or of the code at the cited lines.
- **[read]**: read from the source at the cited lines. Nothing was executed for it.
- **[ran]**: seen in `go test ./<pkg>/ -count=1 -v -cover` (all tests of the three packages pass) or in what `go run ./hack/testmigration percover` recorded (each test run on its own; all pass on their own). "Only this test" means: of the package's tests, only this one executes the block.
- **[probe]**: seen in a throwaway test compiled into the package in a git worktree of my own and removed again. Sources and output: `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/sic-out/probe/` (`*_zz_probe*_test.go.txt`) and `…/sic-out/*.probe*.log`. The probe names (P-S1, P-I3, P-C6, …) are the names of the test functions in those files.
- **[gap]**: a unit test executes the block and the e2e cover profile `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/phase4/e2e.out` does not. I did not make that profile. An earlier step left it (dated 28 Nov 23:19); for these three packages its blocks are the blocks of the current source (compared), and its content is that of a run with the controller inside the test binary (it has `controller/controller.go:715-717` and `:720-721`, the path without leader election, and none of `:725-784`). It predates the e2e tests of the analysis controller, which do not touch these packages. The lists are in `…/sic-out/<pkg>.gap-vs-e2e.txt`.

Nothing was run against a cluster: every statement about what happens on a real cluster is inference from code and is worded as such. The repository was not modified; both the main checkout and the worktree are clean.

**One limit of [gap] for `controller/`.** A Go test binary writes its cover profile before `m.Run()` returns [probe: a two-function package whose `TestMain` calls one function after `m.Run()`; that function is not in the profile, with `-coverprofile` and with `-test.gocoverdir`]. The e2e harness stops its controller after `m.Run()` (`test/e2e/main_test.go:59-60`). So the Manager's shutdown (`controller/controller.go:687-703`, the deferred log at `:663-665`, the two log lines for a server that ended at `:670-672` and `:677-679`, and the `wg.Done()` after each `wait.Until`) runs in every in-process e2e run and can never be in its profile. Those lines are in the gap list for that reason only.

**Files.** `svc.go` = `service/service.go`, `ing.go` = `ingress/ingress.go`, `alb.go` = `ingress/alb.go`, `ctl.go` = `controller/controller.go`, `opt.go` = `controller/options.go`. Line numbers are those of the main checkout.

**Columns.** How: R = return value (or a field of the returned object), A = the list of API calls the fake clientset recorded (its length, or "absence" when the assertion is that there is none), P = content of a patch or of an updated object, Q = the record of the stubbed `enqueueRollout` function, none = no assertion. Body lines = from the `func` line to its closing brace. "(is)" after PURE = the test uses no clientset, informer or lister already.

**The e2e harness, as far as it matters for these packages** [read].
- There is one controller, with fixed options (`test/fixtures/controller.go:131-135`): instance ID `argo-rollouts-e2e`, leader election off, shared-secret namespace `argo-rollouts`, and otherwise `controller.DefaultOptions()`: all namespaces, all controllers, ingress classes `alb` and `nginx`, self-service notifications off, ingress API version taken from the server (networking/v1 on any current cluster). Not reachable: leader election, analysis-only mode, namespaced mode, other classes, the extensions/v1beta1 ingress mode, a second instance ID.
- The Service and Ingress informers are not filtered by instance ID; the Rollout informer is (`opt.go:193-196` against `:211-214, :233`). The service and ingress controllers therefore see every Service and Ingress of the cluster and only the Rollouts that carry the label. `applyObject` always adds the label (`test/fixtures/common.go:559-560`); a Rollout created without it is, for the controller under test, a Rollout of another instance.
- What a `Fault` can fail in a test's namespace: for the service controller `get rollouts` (`svc.go:183`) and `patch services` (`svc.go:207`); for the ingress controller `update ingresses` (`alb.go:70`). Everything else these two read comes from caches. `get rollouts` is also sent by the rollout controller before it adopts a ReplicaSet (`rollout/replicaset.go:89`), by the Istio controller and by the Experiment controller (`experiments/experiment.go:438`): a fault on it should name the Rollout and be set once the controller is quiet.
- `ControllerWrites()` shows `patch services/<name>` and `update ingresses/<name>` with their status.
- An enqueue of a Rollout cannot be seen on a cluster. Its effect can: the Rollout repairs what the test changed on a Service or an Ingress. The rollout controller has no event handler for Services or Ingresses: its handlers are for Rollouts, ReplicaSets and AnalysisRuns (`rollout/controller.go:245, :300, :319`) and for referenced workloads (`rollout/templateref.go:212`). Without the enqueue the repair waits for the next event of the Rollout or the informers' resync, 15 minutes by default (`ctl.go:64`, `opt.go:137`).
- Neither controller talks to anything but the Kubernetes API: no AWS or nginx ingress controller has to be installed.
- Helpers: `UpdateResource(gvr, name, fn)` (`when.go:325`) edits any object; `Common.ApplyManifests` applies any manifest. Nothing reads a Service or an Ingress by name: `GetServices`, `GetALBIngress`, `GetNginxIngressStable/Canary` go through the test's Rollout, and `ExpectServiceSelector` (`then.go:415`) reads once and compares the whole selector. A few getters are missing.

## Numbers

| Package | Tests (top level) | Statement coverage by its own tests [ran] | `percover` [ran] | The e2e profile covers [gap file] |
|---|---|---|---|---|
| `service/` | 8 | 86.5 % (64 of 74) | 8 tests run one by one; together 41 blocks (64 statements); 0 did not pass on their own | 61 of 74 statements; 7 blocks (8 statements) that the unit tests execute are not in it |
| `ingress/` | 12 (7 in `alb_test.go`, 5 in `ingress_test.go`; 3 have 2 subtests each) | 90.6 % (106 of 117) | 12 tests; 62 blocks (106 statements); 0 failed | 68 of 117; 22 blocks (42 statements) not in it |
| `controller/` | 12 (6 in `controller_test.go`, 1 in `healthz_test.go`, 5 in `options_test.go`; 15 subtests) | 83.2 % (227 of 273) | 12 tests; 119 blocks (227 statements); 0 failed | 151 of 273; 48 blocks (84 statements) not in it |

The `percover` JSON files are `…/sic-out/{service,ingress,controller}.percover.json`. The `controller/` tests take 13.2 s, of which 10.6 s are two tests that sleep 5 s each [ran].

---

## 1. `service/` (8 tests)

### Fixture facts

1. `newFakeServiceController(svc, rollout)` (`service_test.go:61-111`) builds the argoproj fake clientset and the kube fake clientset, an informer factory for each (never started), two real rate-limited work queues and a metrics server (not listening), and calls `NewController`. It then replaces `c.enqueueRollout` by a function that counts per key (`:90-102`) and puts the Service and the Rollout straight into the informers' indexers (`:104-109`).
2. Every test calls `syncService` directly, except test 1 (a pure function) and test 8 (`Run`). The event handlers (`svc.go:115-123`) and the real `enqueueRollout` (`:125-127`) are executed by no unit test [ran]; the e2e profile has them.
3. What is compared: the error; the number of calls the kube fake recorded; in two tests the body of the patch, against the constant the code itself sends (`removeSelectorPatch`, `removeSelectorAndManagedByPatch`); in two tests the number of calls of the argoproj fake; in one test the enqueue count. The Service after the patch is never read.
4. No helper is unused. Of the four return values, the enqueue map is read by one test (7) and the argoproj fake by two (5, 6).
5. `syncService` needs a lister, an indexer and two clientsets (`svc.go:161, :183, :194, :207`). Nothing but `generateRemovePatch` can be called without them as the code is today.

### Per-test records (`service/service_test.go`)

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| S1 | :44 TestGenerateRemovePatch (16) | Which patch a Service gets: none when it has neither the hash key in its selector nor the managed-by annotation; `removeSelectorPatch` with the hash key; `removeSelectorAndManagedByPatch` with the annotation as well. | R, against the package's own constants | nothing | generateRemovePatch (svc.go:221-229; :228 only this test [ran], and not reachable from syncService, B6) | no | PURE (is). Compare with the JSON text instead of the constant (C2) |
| S2 | :113 TestSyncMissingService (6) | A key whose Service is not in the cache: no error. | R | nothing | syncService (156-164) | the lines are executed; there is nothing to observe | DROP |
| S3 | :122 TestSyncMissingServiceInCache (9) | A Service (hash key, no annotation) that is in the cache and not in the API server: the patch is answered NotFound and syncService returns no error. That a patch was sent is not asserted. | R | a Service in the cache and gone from the API: on a cluster a race, or an injected 404. Made here by swapping the clientset after the fixture is built (`:127`) | syncService (156-216; 208-211 [gap], only this test), getRolloutsByService | no | SCENARIO with fault, in SV-2: `Fault{patch, services, 404, Times: 1}`; one attempt, `Hits` stays 1. Or DROP: it differs from the 500 case (B5) only in "not retried" |
| S4 | :132 TestSyncServiceNotReferencedByRollout (15) | A Service with the hash key, no annotation, and no Rollout that names it: exactly one API call, a patch whose body is `removeSelectorPatch`. That body sets the absent annotation to null and leaves the selector as it is (B1). | A, P (against the constant) | nothing: the Service of an Experiment template is such a Service | syncService (156-216), generateRemovePatch (225-227), getRolloutsByService (232-243) | partly: TestExperimentServices (`test/e2e/experiment_controller_test.go:810-886`; `:851`, `:860`) asserts the outcome for the two Services of an Experiment: the selector is still the ReplicaSet's labels, hash included. The patch is not looked at | PURE: a row of G-S2, after an extraction. The outcome is COVERED (TestExperimentServices); a line in SV-2 would add the patch that changes nothing |
| S5 | :150 TestSyncServiceWithNoManagedBy (28) | A Service with the hash key and no annotation that a blue-green Rollout in the cache names as active Service: no kube call and no argoproj call. That the Rollout is enqueued is not asserted (C4). | A (absence) | a state the rollout controller does not leave behind: it writes annotation and selector in one patch (`rollout/service.go:34-45, :48-53` [read]). A user, or a test, can make it | syncService (190-200), getRolloutsByService (238-241): 196-200 and 238-241 are [gap] and only this test | no | SCENARIO SV-1 (second half) + PURE row in G-S2 |
| S6 | :182 TestSyncServiceWithManagedByWithNoRolloutReference (26) | The annotation names Rollout `test`, which exists and names no Service: one live GET of the Rollout (only the count of argoproj calls is asserted) and one patch with `removeSelectorAndManagedByPatch`. | A, P (against the constant) | nothing | syncService (182-185, 205-216), generateRemovePatch (222-224) | partly: TestBlueGreenToCanary (`test/e2e/functional_test.go:735-785`; `:784`): once the Rollout no longer names the Service, its selector is exactly `{app: …}`. The annotation is not read. No e2e test covers a Rollout that is gone | SCENARIO SV-2 (no pods needed) + PURE row in G-S2. COVERED for the selector half |
| S7 | :209 TestSyncServiceReferencedByRollout (30) | The annotation names a Rollout that names the Service: no kube call; the Rollout is enqueued once. | A (absence), Q | the stubbed `enqueueRollout` | syncService (175-188; 185-188 only this test) | no. The lines are executed; no e2e test changes a Service and waits for the Rollout | SCENARIO SV-1 (first half) + PURE row in G-S2 |
| S8 | :240 TestRun (12) | `Run` with one worker returns after the queue is shut down and the context is cancelled. No assertion; 1.0 s [ran]. | none | nothing | Run (133-150) | every e2e run runs the controller | DROP |

### A. Groups

Tally, by the disposition named first: PURE 2 (S1 is; S4 after an extraction), SCENARIO 4 (S5, S6, S7; S3 with a fault), DROP 2 (S2, S8). S3 could also be dropped; S4 and S6 are partly asserted by existing e2e tests.

- **G-S1, which patch** (S1): `generateRemovePatch`. Exists.
- **G-S2, what to do with a Service** (S4, S5, S6, S7, and what B2, B3, B4 describe): a function of the Service, the Rollout its annotation names or the error of reading it, and the Rollouts the index returns, that answers "enqueue this Rollout", "send this patch" or "nothing". It is `svc.go:168-205` without the two client calls. It does not exist.
- **SV-1, a changed Service is repaired by its Rollout** (S7, S5). A canary Rollout with `stableService` and `canaryService`, one replica, no traffic routing, Healthy. (a) The test sets the hash in the stable Service's selector to a wrong value: it is the stable hash again within seconds. (b) The test removes the annotation and sets a wrong hash: both are back. By reading, the repair is `ensureSVCTargets` (`rollout/service.go:300-341`), which every canary reconcile reaches (`rollout/stages.go:163`), and only the service controller triggers that reconcile. No fault. 20 to 30 s, nearly all of it the Rollout becoming Healthy (estimate).
- **SV-2, Services nobody manages** (S6, S4, S3). No Rollout, no pods; all in one namespace. Service A with the hash key and an annotation that names a Rollout that does not exist: the hash key and the annotation are removed. Service B with the hash key and no annotation: it keeps the hash key, and `ControllerWrites` has a `patch services/B` (this pins what B1 describes; how many such patches a real cluster produces was not observed). Service C without the hash key: no write names it. With faults: `Fault{patch, services, Name: D, 500, Times: 2}`, D is cleaned and `Hits` is 2 (`svc.go:212`, which no test executes); `Fault{patch, services, Name: E, 404, Times: 1}`, `Hits` stays 1 (S3). 3 to 8 s (estimate).

### B. Behaviour that looks like a defect, or that no test asserts

1. **The "remove selector" patch removes no selector.** `removeSelectorPatch` (`svc.go:36-41`) only sets the managed-by annotation to null; `generateRemovePatch` returns it for a Service that has the hash key and no annotation (`:225-227`). The comments say the hash selector is removed (`:153-155`, `:191-193`) [read]. A Service with selector `{app: x, rollouts-pod-template-hash: abc}`, no annotation and no Rollout keeps its selector after `syncService`; the one call sent is `{"metadata":{"annotations":{"…managed-by-rollouts":null}}}`; a JSON merge of that patch changes only an empty `annotations` map, while the other constant does remove the key [probe P-S1]. Two consequences, by reading:
   - If the patch did what its name says, the Services of Experiments would lose their selector: they are created with the ReplicaSet's labels as selector, hash included, and without the annotation (`experiments/experiment.go:315`, `experiments/service.go:62-77`), and no Rollout names them. TestExperimentServices asserts that they keep it.
   - The service controller sends this patch for every such Service on every event and on every resync. That it is a write that changes nothing on a real API server is inference; it was not run.
   Which of the two the code is meant to do is not for this survey to say. S4 pins the constant, not the effect.
2. **An error of the live GET of the Rollout is treated as "the Rollout does not name this Service".** `svc.go:183-189` enqueues the Rollout only when the GET succeeds and the Rollout names the Service; any other outcome, an error of any kind included, falls through to the patch at `:205-207` [read]. With the GET answered 500, for a Service whose annotation names a Rollout that exists and names it: `syncService` returns nil and sends the patch that removes the hash key and the annotation; the Rollout is not enqueued. A second sync of the Service as it then is does nothing and enqueues nothing [probe P-S2]. By reading, the Rollout puts the selector back only at its next reconcile, which nothing here triggers; until then the Service selects every pod that matches the rest of its selector. On a cluster: a Healthy Rollout, `Fault{get, rollouts, Name: <rollout>, 500, Times: 1}`, then a label change on the Service; the hash key is gone from the selector.
3. **A Service that has lost its hash key is ignored.** `svc.go:169-171` returns before any Rollout is looked up. No unit test executes the line [ran]; the e2e profile has it. For a Service without the hash key that a Rollout names, with and without the annotation: no call, no enqueue [probe P-S4]. By reading, a selector whose hash key someone removed is repaired only at the Rollout's next reconcile; SV-1 with "remove the key" instead of "change the value" would wait for it.
4. **With an annotation, only the Rollout it names counts.** The index is not consulted in that branch (`svc.go:182-189`). Annotation names Rollout `a`, which is gone; Rollout `b`, in the cache, names the Service: the hash key and the annotation are removed and `b` is not enqueued [probe P-S6]. By reading, a Service that passes from one Rollout to another is stripped when the first is deleted and re-adopted at the second's next reconcile.
5. **Executed by no test of the package** [ran]: a patch error other than NotFound (`:212`; it is returned, so the key is retried [probe P-S5]); a lister error (`:165-167`); a malformed key (`:158-160`); an index error (`:234-236`); an object in the index that is not a Rollout (`:110`); the event handlers and the real enqueue (`:115-127`).
6. **Dead or unused** [read]: `generateRemovePatch` cannot return `""` when called from `syncService` (the Service has the hash key by `:169`), so `if patch != ""` (`:206`) is always true and `:228` is reachable from S1 only. The fields `rolloutSynced`, `serviceSynced`, `rolloutWorkqueue` and `resyncPeriod` of the Controller are assigned (`:95, :97, :99, :101`) and never read.
7. **The comment at `svc.go:173-174`** (the live GET is there for Rollouts of another instance ID) is covered by no test that has a Rollout in the API and not in the index: in S7 the Rollout is in both.

### C. Tests that look wrong or vacuous

1. **S8** asserts nothing and takes a second. **S2** can fail only if a missing key returned an error.
2. **S4 and S6 compare the patch with the constant the code sends.** They hold whatever the constants contain, B1 included. The Service after the patch is not read.
3. **S3's name contradicts its body.** The Service is in the cache; it is the API server that does not have it. The clientset that receives the patch is created inline and not kept, so the test cannot say that a patch was sent.
4. **S5 cannot tell "the Rollout was enqueued" from "nothing happened".** It discards the enqueue map and asserts that neither fake was called; the same holds for a Service without the hash key, where the controller does nothing at all [probe P-S4]. Its comment says "a Rollout without a managed-by"; it is the Service.
5. **S6** indexes `actions[0]` before it asserts the length, and S4 calls `patch.GetPatch()` after a failed type assertion would have left `patch` nil: where they should fail they panic. S6 asserts that the argoproj fake saw one call without looking at what it was.
6. **S1** is the only test of `""`, a result the controller cannot produce (B6).

---

## 2. `ingress/` (12 tests)

### Fixture facts

1. `underlyingControllerBuilder` (`ingress_test.go:110-179`; `newFakeIngressController` and `newFakeIngressControllerMultiIngress` are aliases) builds both fake clientsets, their informer factories (never started), an `IngressWrap` in mode `IngressModeExtensions` (`:128`), two work queues, a metrics server, and calls `NewController` with classes `alb` and `nginx`. It replaces `c.enqueueRollout` by a counter (`:152-166`) and puts the Ingresses and the Rollout into the indexers (`:168-177`). The argoproj fake is not returned.
2. **Every Ingress in the package is an `extensions/v1beta1` Ingress**, an API no current cluster serves (removed in Kubernetes 1.22; general knowledge, not checked here); on a cluster the controller runs in networking/v1 mode (`opt.go:272`, `utils/ingress/ingress.go:362-393`). The package's tests never execute the networking branch of the wrapper [read].
3. All tests but one call `syncIngress` directly. What is compared: the error; the number of calls of the kube fake; the enqueue counter; in two tests (I6, I7) the annotations of the object in the update call. Log lines are not read.
4. `newNginxIngressWithAnnotation` (`:70-100`) is used by one test (I11), which deletes the annotation it adds. No other helper is unused.
5. **What can be called without a clientset, informer, lister or indexer as the code is today:**
   - `getResetALBActionStr(ingress, key)` takes an `*ingressutil.Ingress`, a plain wrapper of the object [probe P-I8, with a networking/v1 Ingress].
   - `syncALBIngress(ingress, rollouts)` and `syncNginxIngress(name, namespace, rollouts)` run on `&Controller{ingressWrapper: stub, enqueueRollout: record}`; `IngressWrapper` is a two-method interface (`ing.go:59-62`) [probe P-I7].
   - `hasClass` (`ing.go:160-167`).
   - `syncIngress` needs the rollouts indexer (`ing.go:179`), a `cache.Indexer`: an in-memory store of client-go, not an informer or a lister in the strict sense. Whether that counts is for whoever decides.

### Per-test records

#### `ingress/alb_test.go`

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I1 | :127 TestInvalidManagedALBActions (12) | An ALB Ingress whose `managed-alb-annotations` value is not JSON, named by a Rollout: no error, no API call, and the Rollout is not enqueued. | R, A (absence), Q (absence) | nothing: the API server does not check annotation values | syncIngress (ing.go:127-152), syncALBIngress (alb.go:18-24; 22-24 [gap]) | no | PURE: `syncALBIngress` on a Controller literal, G-I2. By absence in IG-2 |
| I2 | :140 TestInvalidPreviousALBActionAnnotationValue (11) | The managed entry names a Rollout that is not there, and the action annotation is `{`: no error, no API call; the Ingress stays as it is. | R, A (absence) | nothing | syncALBIngress (25-51), getResetALBActionStr (74-87; 85-87 only this test) | no | PURE: G-I1 (the error text, "unable to unmarshal previous ALB action") and G-I2 |
| I3 | :152 TestInvalidPreviousALBActionAnnotationKey (10) | Sets `managed-alb-annotations` to `invalid-action-key`, which is not JSON: the case of I1 without a Rollout. | R, A (absence) | nothing | the same blocks of alb.go as I1 (18-22, 22-24) [ran] | no | DROP: a duplicate of I1 (C1). The case its name describes (alb.go:76-78) becomes a row of G-I1 |
| I4 | :163 TestResetActionFailureFindNoPort (11) | The action annotation is `{}`: no target group for the service, so no port; no error, no API call. | R, A (absence) | nothing | getResetALBActionStr (89-97; 95-97 only this test) | no | PURE: G-I1 ("unable to reset annotation due to missing port") and G-I2 |
| I5 | :175 TestALBIngressNoModifications (11) | The Rollout exists, names the Ingress and has an entry in the managed annotation: no API call; one Rollout is enqueued. | A (absence), Q | stubbed `enqueueRollout` | syncALBIngress (18-36, 58-60; 26-31 and 58-60 only this test) | no. The e2e profile has these lines, from the ALB tests (`test/e2e/aws_test.go`). They could not notice a wrong reset: all their manifests set a `rootService`, with which a reset changes nothing (B2). The enqueue is asserted nowhere | PURE: G-I2 |
| I6 | :187 TestALBIngressResetAction (23) | The managed entry names a Rollout that is not in the cache: one update of the Ingress, in which the managed annotation is gone and the action is `forward`, weight 100, to `stable-service` on port 80. | A, P | nothing | syncALBIngress (33-71), getResetALBActionStr (74-120): all of 36-120 is [gap] | no | SCENARIO IG-2 + PURE rows in G-I1 and G-I2 |
| I7 | :211 TestALBIngressResetActionWithStickyConfig (23) | The same; the reset action keeps `TargetGroupStickinessConfig {Enabled: true, DurationSeconds: 300}`. | A, P | nothing | getResetALBActionStr (112-117 only this test) | no | PURE: G-I1. A second Ingress in IG-2 |

#### `ingress/ingress_test.go`

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I8 | :181 TestSyncMissingIngress (6) | A key whose Ingress is not in the cache, with no Rollout at all: no error. The warning that is logged is not read. | R | nothing | syncIngress (127-143; 133-143 only this test) | the lines are executed; nothing to observe | DROP. The case that matters, a Rollout that names the missing Ingress, is not in it (B1) |
| I9 | :188 TestSyncIngressNotReferencedByRollout (41; 2 subtests) | nginx-class Ingresses that no Rollout names: no error and no API call. The nginx branch has no API call to make (C4). | R, A (absence) | nothing | syncIngress (145-154), syncNginxIngress (169-174) | executed; nothing to observe | DROP |
| I10 | :230 TestSyncIngressReferencedByRollout (67; 2 subtests) | Each sync of an nginx Ingress that a Rollout names, as `stableIngress` or in `stableIngresses`, enqueues the Rollout once. No API call. | Q, A (absence) | stubbed `enqueueRollout`; a Rollout that sets both `stableIngress` and `stableIngresses`, which the Rollout's validation refuses (C3) | syncIngress, syncNginxIngress (170-173 only this test), getRolloutsByIngress (184-187) | no. The e2e profile has the lines. TestCanarySetCanaryScale (`test/e2e/canary_test.go:29-85`), which uses an nginx Rollout, looks at pods only; TestSMIIngressCanaryStep (`test/e2e/smi_ingress_test.go:25-145`) reads the canary Ingress and is skipped in CI (`test/e2e/expected-skips.txt`); no test edits an Ingress | SCENARIO IG-1 + PURE row (`syncNginxIngress` on a Controller literal, G-I2) |
| I11 | :298 TestSkipIngressWithNoClass (70; 2 subtests) | An Ingress with neither the class annotation nor `ingressClassName`, named by an nginx Rollout: no error, no API call, nothing enqueued. | Q (absence), A (absence) | as I10 | syncIngress (149-156; 155-156 [gap], only this test), hasClass (160-166) | no | PURE: `hasClass` exists; the choice of branch (ing.go:149-157) after it is extracted. G-I3 |
| I12 | :369 TestRun (12) | `Run` returns after shutdown. No assertion; 1.0 s [ran]. | none | nothing | Run (106-124) | every e2e run | DROP |

### A. Groups

Tally, by the disposition named first: PURE 6 (I1, I2, I4, I5, I7, I11: all callable today except the dispatch of I11), SCENARIO 2 (I6, I10), DROP 4 (I3, I8, I9, I12).

- **G-I1, the reset action** (I2, I4, I6, I7): `getResetALBActionStr`. Exists. Rows seen in [probe P-I8]: two target groups; with stickiness; not JSON; no group for the service; the annotation absent ("unable to unmarshal previous ALB action"); a key with `/actions.` twice ("unable to parse action to get the service …", alb.go:76-78, which no test executes); a custom annotation prefix.
- **G-I2, one sync of an ALB Ingress** (I1, I2, I4, I5, I6, I7, and I10 for nginx): `syncALBIngress` and `syncNginxIngress` on a Controller literal with a stub of `IngressWrapper`. Rows no test has today: two Rollouts in the managed annotation of which one is gone (alb.go:64-66, executed by no test; the remaining entry is written back, the reset action's condition annotation stays, the deprecated `managed-alb-actions` annotation is deleted [probe P-I5]); a `rootService` and a header route (B2); a failed update, which is the only error the function returns [probe P-I6].
- **G-I3, which Ingress is whose** (I11, I9): `hasClass` and the switch at ing.go:149-157.
- **IG-1, a changed nginx Ingress is repaired by its Rollout** (I10). An nginx Rollout (`functional/nginx-template.yaml`, fewer replicas would do), Healthy. (a) The test sets `nginx.ingress.kubernetes.io/canary-weight` on the canary Ingress to another value: it is `0` again within seconds. (b) The test adds a rule with the stable Service as backend to the stable Ingress: the canary Ingress gets it, with the canary Service as backend (`nginx.go:101-119` of the rollout package). By reading, the repair is `SetWeightPerIngress` (`rollout/trafficrouting/nginx/nginx.go:266-353`), which every reconcile with traffic routing reaches (`rollout/stages.go:170`); that a Healthy Rollout's canary Ingress carries weight 0 is taken from TestSMIIngressCanaryStep (`smi_ingress_test.go:131`), not checked further. No fault. 20 to 30 s (estimate).
- **IG-2, ALB Ingresses whose Rollout is gone** (I6, I7; I1, I2, I4 by absence). No Rollout, no pods. Ingress A, class `alb`, an action for `stable-svc` with two weighted target groups and a managed annotation that names a Rollout that does not exist: the action becomes forward 100 to `stable-svc` on its port and the managed annotation is removed. Ingress B the same with stickiness, which is kept. Ingresses C (managed annotation not JSON), D (action `{`), E (action `{}`): after A and B are done and two quiet seconds, no write names them. The action name has to be the name of a target group: with a `rootService`, as in every ALB manifest of `test/e2e`, nothing is reset (B2), so the manifests that exist cannot be reused for this. With `Fault{update, ingresses, Name: A, 500, Times: 2}`: A is reset and `Hits` is 2. 3 to 6 s (estimate). The absence rows need the in-process controller.

### B. Behaviour that looks like a defect, or that no test asserts

1. **A deleted canary Ingress does not make its Rollout reconcile.** `syncIngress` returns nil for every Ingress that is not in the cache; the suffix check only decides whether a warning is logged (`ing.go:132-144`) [read]. For a Rollout whose index keys are `default/test-stable-ingress` and `default/rollout-test-stable-ingress-canary`, a sync of either key with the Ingress absent enqueues nothing; with the canary Ingress present the Rollout is enqueued [probe P-I1]. History [read: `git show` of the three commits]: the first version (`1240d1b7`) returned early for a deleted stable Ingress only and enqueued the Rollouts of a deleted canary Ingress, with the comment "reconciling the Rollout will ensure the canaryIngress is updated or created"; `7a76fcae` made the code after it use the Ingress object, which is nil in that case; `83e600ed` ("Fix panic in metrics package") moved the `return nil` out of the `if`. By reading, a canary Ingress that is deleted comes back only at the Rollout's next reconcile for another reason (`nginx.go:279-303` would create it). On a cluster: IG-1, then delete the canary Ingress.
2. **The ALB reset is all or nothing, and gives up without an error.** The reset looks, in the action being reset, for the target group whose service is the name after `/actions.` (`alb.go:75-97`); when one managed action cannot be reset the function logs and returns nil before anything is written (`alb.go:44-51`) [read].
   - With a `rootService` the action is named after it and its target groups are the canary and the stable Service (`rollout/trafficrouting/alb/alb.go:350-404`, `utils/ingress/ingress.go:260-263`): no group matches. An Ingress with such an action and a managed entry of a Rollout that is gone: no update, no error [probe P-I3]. Every manifest in `test/e2e` that uses ALB traffic routing, 16 files, sets `rootService`.
   - A header route adds an action that forwards to the canary Service only (`alb.go` of the rollout package `:485-520`). An Ingress with a resettable root action and such a header action: no update at all, in five runs of five [probe P-I4]; the root action keeps its weights and the managed annotation stays.
   - Nothing retries: the key is not requeued. The next event of the Ingress ends the same way.
3. **"Not in this controller's cache" is taken for "gone".** The ALB branch gets its Rollouts from the index of an informer that is filtered by instance ID (`ing.go:178-190`, `opt.go:211-214, :233`) and resets every managed entry whose Rollout is not among them (`alb.go:25-56`). By reading, a controller resets the ALB action of an Ingress whose Rollout belongs to another instance ID and removes its managed annotation; the service controller has a live GET for that situation (`svc.go:173-189`), the ingress controller has none. At unit level this is I6 itself. Not run. It can be checked on the cluster without a second controller: an ALB Ingress as in IG-2 whose managed annotation names a Rollout that exists without the instance-id label.
4. **A Rollout is enqueued by its ALB Ingress only while it has an entry in the managed annotation** (`alb.go:26-32`) [read]. An ALB Ingress whose managed annotation was removed, or is not JSON (I1 asserts exactly that the Rollout is not enqueued), does not make the Rollout reconcile. No test has a Rollout that names the Ingress and has no entry.
5. **Executed by no test of the package** [ran]: `alb.go:64-66` and `:76-78` (see G-I2, G-I1); a lister error other than NotFound (`ing.go:134-137`); an index error, which is swallowed (`ing.go:146-148`); a malformed key (`:129-131`); the event handlers and the real enqueue (`:88-100`); the whole networking/v1 path (fixture fact 2).
6. **After a reset** the `…/conditions.<name>` annotations of the entry stay on the Ingress and are no longer tracked, and the deprecated `rollouts.argoproj.io/managed-alb-actions` annotation is deleted only then; an Ingress that has only the deprecated annotation is left alone [probe P-I5, P-I6]. Asserted by nothing.
7. **Unused** [read]: the Controller's `client` field (`ing.go:48, :68`) is never read; `syncNginxIngress` ignores its `name` and `namespace`.

### C. Tests that look wrong or vacuous

1. **I3 does not test what its name says.** It replaces the managed annotation by a string that is not JSON and so takes the branch of I1; the two execute the same blocks of `alb.go` [ran]. The branch for a key that cannot be parsed (`alb.go:76-78`) is executed by no test.
2. **I11, subtest "Multi Ingress", second key.** The Rollout lists `test-stable-ingress` both as `stableIngress` and in `stableIngresses`; nothing names `test-stable-ingress-additional`. With class `nginx` left on both Ingresses, a sync of that key still enqueues nothing [probe P-I2]: that half passes whatever the class. The test also builds its Ingresses with the class annotation and then deletes all annotations.
3. **I10 and I11 use Rollouts the controller refuses.** `ValidateRolloutNginxIngressesConfig` answers "Either StableIngress or StableIngresses must be configured. Both are configured." for all four, the two "Single Ingress" cases included, where `stableIngresses` is an empty list that is not nil [probe P-I2].
4. **"No API call" cannot fail in I9, I10, I11.** The nginx branch has no client call (`ing.go:169-175`). I9 is left with "no error".
5. **I8** asserts "no error" for a key nobody names. **I12** asserts nothing and takes a second.
6. **I6 and I7** index `actions[0]` after a length assertion that does not stop the test, and call `updateAction.GetObject()` inside the branch where the type assertion failed: where they should fail they panic.
7. **Every test runs in a mode no supported cluster uses** (fixture fact 2).

---

## 3. `controller/` (12 tests)

### Fixture facts

1. `fixture` (`controller_test.go:47-61`) holds the argoproj and the kube fake clientsets. Its field `t` is written and never read.
2. `f.newManager` (`:63-220`) fills a `Manager` struct by hand: a healthz server on `0.0.0.0:8080` and a metrics server on `0.0.0.0:8090`, five work queues, all twelve `…Synced` fields set to a function that returns true (`:43, :73-84`), a fake dynamic client, and the five controllers and a notifications controller built on the fakes. The argoproj informer factory (`:103`) is not one of the factories the Manager starts, so the Rollout, Experiment and AnalysisRun informers never run; `replicaSetInformerFactory` stays nil. Used by tests C4, C5, C10, C11, C12.
3. `newTestAPIServer` (`options_test.go:25-41`) is an `httptest` server that answers `/version`, a chosen status for one path, and 404 for the rest. Tests C8 and C9 give `NewManagerFromOptions` a `rest.Config` for it: **no fake clientset, but real clientsets and informer factories (never started) are built.** They are neither of the two kinds of test the project keeps.
4. Tests C2, C6, C7 use no clientset of any kind.
5. What is compared: the error `Run` or `NewManagerFromOptions` returns (C9 to C12); fields of the returned Manager (C1, C8); whether the two HTTP servers were shut down (C10, C11); nothing (C4, C5). No test looks at API calls, at the Lease, or at what a controller did.
6. `NewManager` and `NewAnalysisManager` are called by C1 and C3 and by nothing else in the repository [read: grep]. The binary and the e2e harness build their Manager with `NewManagerFromOptions` (`cmd/rollouts-controller/main.go:167`, `test/fixtures/controller.go:171`).
7. `runManager` (`options_test.go:119-132`) fails a test whose `Run` has not returned after 30 s.

### Per-test records

#### `controller/controller_test.go`

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| C1 | :222 TestNewManager (73; 2 subtests) | `NewManager`, with self-service notifications off and on, returns a Manager that has a notifications controller and the instance ID `test`. | R (fields) | five fakes (kube, argoproj, dynamic, SMI, discovery); nil for five of the informer factories | NewManager (ctl.go:373-419 [gap]), newManager (464-637; 496-498 [gap], only this test) | partly: the harness builds its Manager through `newManager`, with self-service off | DROP: the function has no other caller, two of the three assertions cannot fail (C2), and the Manager cannot run (B2). What it alone executes is in B3 |
| C2 | :296 TestObjectToUnstructured (12) | A typed Rollout becomes an unstructured object with its kind, name, namespace and label. | R | nothing | objectToUnstructured (642-652 [gap]) | no | PURE (is) |
| C3 | :309 TestNewAnalysisManager (36) | `NewAnalysisManager` returns something that is not nil. | R | fakes; nil for three informer factories | NewAnalysisManager (212-237 [gap]), newAnalysisManager (262-327) | no | DROP: no other caller; it cannot fail (C2); the Manager it builds panics when started [probe P-C4]. C8 builds the same through the function the binary uses |
| C4 | :346 TestPrimaryController (12) | `Run` with leader election, cancelled after 5 s. No assertion; the result of `Run` is discarded. 5.3 s [ran]. | none | the kube fake as Lease API; the `…Synced` stubs; ports 8080 and 8090 | Run (661-704), lead (709-785), startLeading (789-881) | no: the in-process harness turns leader election off | DROP. What it runs would be asserted by SC-LE |
| C5 | :359 TestPrimaryControllerSingleInstanceWithShutdown (13) | The same without leader election. No assertion. 5.3 s [ran]. | none | as C4 | Run, lead (715-721; 720-721 only this test), startLeading | same or stronger, by the harness and not by a test: `fixtures.StartController` (`test/fixtures/controller.go:105-205`) builds and runs a Manager without leader election and fails the run when it has not logged "Started controller" after two minutes; `Stop` (`:223-248`) fails it when `Run` returns an error or has not returned after a minute. Called from `test/e2e/main_test.go:54-65`. With `E2E_CONTROLLER=external` nothing checks it | COVERED (harness) |
| C6 | :373 TestLeaseLockName (23; 2 subtests) | The Lease is named `argo-rollouts-controller-lock`, with `-<instance ID>` appended when there is one. | R | nothing | leaseLockName (116-122 [gap]) | no | PURE (is) |

#### `controller/healthz_test.go`

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| C7 | :14 TestHealthzServer (24) | GET `/healthz` answers 200 with `ok`; another path answers 404. | R (httptest recorder; no network) | nothing | healthzHandler.ServeHTTP (healthz.go:15-21 [gap]), NewHealthzServer (23-31) | no. TestControllerMetrics (`test/e2e/functional_test.go:1424-1429`) reads the metrics port, not this one | PURE (is) |

#### `controller/options_test.go`

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| C8 | :43 TestNewManagerFromOptions (21; 2 subtests) | From the default options and a REST config, for all controllers and for the analysis controller alone: a Manager is built; it is in analysis-only mode as asked; it has an analysis controller; it has a rollout controller only when not analysis-only; the caller's `rest.Config` is as it was. | R (fields) | no fake: real clients against `newTestAPIServer` | DefaultOptions (opt.go:134-152), NewManagerFromOptions (157-347; 282-305 [gap], only this test), newManager, newAnalysisManager | partly: the harness builds its Manager with this function for all controllers, and the run fails if it returns an error (`test/fixtures/controller.go:171-175`). Not the analysis-only build, not the untouched config | COVERED for the default build. The other two assertions can live only in a test like this one, which uses no fake and is not pure (fixture fact 3): a decision |
| C9 | :65 TestNewManagerFromOptionsReturnsErrors (52; 5 subtests) | `NewManagerFromOptions` returns an error and no Manager, instead of exiting: no REST config; namespaced mode without a namespace; an instance ID that is not a label value; an API server that cannot be reached ("connection refused"); a controller ConfigMap whose read is answered 500 ("Failed to init config"). | R | a closed port; an `httptest` server that answers 500 for one path | NewManagerFromOptions (158-163, 208-210, 273-275: [gap], only this test), newManager (627-630, only this test) | no | PURE after an extraction, for the first three: they depend on the options alone, but the third is checked at opt.go:208, after five clients and two informer factories are built. The last two need a server: keep as they are (no fake), or DROP |
| C10 | :134 TestRunReturnsLeaderElectionErrors (36; 2 subtests) | `Run` returns, without the context being cancelled, "Error LeaderElectionNamespace is empty" or "…leaseDuration must be greater than renewDeadline", and has shut down the health and the metrics server. | R | the fixture's Manager; the first case uses none of its fakes | Run, lead (730-732 and 776-778 only this test) | no | PURE. The first case runs today on a Manager literal with two servers and five queues and no clientset [probe P-C6]. The second panics there, because the lock is built from `c.kubeClientSet.CoordinationV1()` (ctl.go:749) before the durations are checked; with a real clientset for an address nothing listens on it returns the error at once [probe P-C6]. Pure once the lock is built behind a function |
| C11 | :171 TestRunReturnsErrorWhenCachesDoNotSync (30; 2 subtests) | When the caches are not synced before the context is done, `Run` returns "failed to wait for caches to sync" wrapping `context.Canceled`, with and without leader election, and has shut down both servers. With leader election it waits for `startLeading` although the election is already over. | R | a `rolloutSynced` stub that cancels the context and sleeps 200 ms; the fakes; with leader election the fake Lease API | lead (717-719, 762-765), startLeading (838-840): only this test | no | PURE after seams: the informer start and the lock behind functions. Not a cluster scenario: the harness's controller is already running and synced. Without leader election the behaviour shows with no fake at all: a Manager from `NewManagerFromOptions` for a server that only knows `/version`, cancelled, returns "failed to wait for configmap/secret caches to sync: context canceled" (ctl.go:827-829, which no test executes) [probe P-C7] |
| C12 | :202 TestRunReturnsNilWhenLeaseIsLost (26) | A leader that can no longer renew its Lease: `Run` returns nil although the context is never cancelled. | R | an injected error on every `update leases` once the caches are synced (a reactor and a `clusterAnalysisTemplateSynced` stub); Lease times of 1 s, 500 ms, 100 ms | lead (735-784), startLeading | no | SCENARIO SC-LE, with its hazards. Or PURE with a hand-written `resourcelock.Interface`, after the lock is built behind a function |

### A. Groups

Tally, by the disposition named first: PURE 6 (C2, C6, C7 are; C9, C10, C11 need a change), COVERED 2 (C5, C8; both by the harness, C8 in part), SCENARIO 1 (C12), DROP 3 (C1, C3, C4).

- **Pure as they are**: C2, C6, C7.
- **G-C1, the options** (C9, first three cases): one function that checks an `Options` value. With it, the choice of namespace for the notification informers (opt.go:246-251) could be a function too (B3).
- **G-C2, how `Run` starts and stops** (C10, C11, and C12 as an alternative): two seams, one for "start the informers and wait for them", one for "build the lock". With them `Run`, `lead` and `startLeading` take stubs and no clientset. They do not exist. C10's first case needs neither.
- **SC-LE, leader election on a real API server** (C12, C4; not C10, C11). The test builds a second Manager with `controller.NewManagerFromOptions` and runs it: an instance ID of its own, `Namespace` and `LeaderElectionNamespace` set to the test's namespace, `Namespaced: true`, a free health and metrics port, a Lease duration of a few seconds. It waits for the Lease `argo-rollouts-controller-lock-<id>` to have a holder, then writes another holder into the Lease; `RunWithOptions` returns nil within the renew deadline and the health port is closed. About 15 s (estimate). Nothing of this was tried. Hazards, by reading:
  - The second Manager must not see other tests' objects. Its Service and Ingress informers are not filtered by instance ID (see "How to read this"); without `Namespace` it would reset every ALB Ingress of the tests running beside it (section 2, B3).
  - `Run` calls `goPlugin.CleanupClients()` when it stops (ctl.go:685), which kills the plugin processes of the whole process, the harness's controller's included; they are started again at the next use (`rollout/steps/plugin/client/client.go:55`). The test should not run beside the plugin tests: `fixtures.Serial`.
  - `InitializeConfig` (ctl.go:627) replaces the process-wide controller config with the same content.
  - `applyObject` labels everything with the harness's instance ID, so the test cannot hand a Rollout to the second Manager with the usual helpers. Waiting for the Lease and the health port avoids that.

### B. Behaviour that looks like a defect, or that no test asserts

1. **The analysis-only mode is never run.** The branch of `startLeading` for it (ctl.go:807-822) is executed by no unit test [ran] and is not in the e2e profile. Managers for it are built (C3, C8) and not started. With fakes and all its factories such a Manager runs and stops [probe P-C3]. The harness's options cannot reach it.
2. **The Managers of C1 and C3 cannot be started.** C3 passes nil for the dynamic, the kube and the job informer factory (`controller_test.go:334-338`): `startLeading` on it panics with a nil dereference at ctl.go:796 [probe P-C4]. C1 passes nil for the cluster dynamic factory and four others (`:275-281`); by reading it panics at ctl.go:798. Both tests only look at the returned pointer.
3. **Self-service notifications are asserted by nothing.** Which notification controller is built (ctl.go:495-498) is executed by C1 alone, which checks that the result is not nil; both constructors return one. The namespace the notification informers watch in that mode (opt.go:247-249) is executed by no test [ran]. The harness has it off.
4. **The health and metrics servers.**
   - A port that is taken is only logged: with 8080 and 8090 held by another listener, `Run` logs "Healthz Server Error: listen tcp 0.0.0.0:8080: bind: address already in use" and the same for metrics, runs, and returns nil [probe P-C1]. The harness checks the ports itself before it starts (`test/fixtures/controller.go:139-146`).
   - Every clean stop logs "Healthz Server Error: http: Server closed" and "Metric Server Error: http: Server closed" at error level [probe: the log of P-C2, P-C3] (ctl.go:669-672, 677-679 log any non-nil result of `ListenAndServe`).
   - The shutdown context is derived from the context that has just been cancelled (ctl.go:696), so on a normal stop `Shutdown` does not wait for requests in flight; the comment says ten seconds, the code five [read].
   - The handler answers any method; the path must be exactly `/healthz` [probe P-C5]. No e2e test requests it.
5. **Leader election through `Run`.**
   - That `Run` takes the Lease `leaseLockName(instanceID)` in `LeaderElectionNamespace` is asserted by no test; C6 tests the function. It does [probe P-C2: `lease-ns/argo-rollouts-controller-lock` and `…-my-instance`].
   - When the Lease is lost `Run` returns nil (C12), and the binary then returns from its command without an error (`cmd/rollouts-controller/main.go:169-172`) [read]. `OnStoppedLeading` only logs (ctl.go:768-770).
   - No e2e test runs with leader election when the controller is in the test binary; with `make start-e2e` the binary's default has it on and nothing asserts anything about it.
6. **Executed by no test** [ran]: `NewPProfServer` (`profiling.go:9-21`); the two `log.Fatal` branches (ctl.go:234-236, 416-418); the error returns of the client constructors, of the job clientset and of the ingress wrapper in opt.go (174-192, 216-218, 277-279); a hostname error (ctl.go:726-728); a ReplicaSet informer factory that is set (ctl.go:801-803: the fixture leaves it nil, the real wiring sets it); the failures to sync the ConfigMap and Secret caches (827-829) and the cluster-scoped cache (843-845).

### C. Tests that look wrong or vacuous

1. **C4 and C5 assert nothing.** They start a Manager, sleep five seconds, cancel, and discard what `Run` returns. They are 10.6 of the package's 13.2 s [ran].
2. **C1 and C3 assert what cannot be false.** `NewManager` and `NewAnalysisManager` either return a Manager or end the process with `log.Fatal`, so `assert.NotNil(cm)` cannot fail. `cm.notificationsController` is not nil for either constructor. The instance ID in C1 is the one assertion that could fail.
3. **C1 and C3 test functions nothing else calls** (fixture fact 6), on Managers that cannot run (B2).
4. **The "servers were shut down" check of C10 and C11** is `ListenAndServe() == http.ErrServerClosed`, which holds for any server `Shutdown` was called on, whether or not it ever listened [read: `net/http`; the check also holds in probe P-C6, where `Run` returned at once]. It shows that `Shutdown` was called; it does not show that a server was ever up.
5. **C4, C5, C10, C11, C12 listen on 0.0.0.0:8080 and :8090.** They pass when the ports are taken [probe P-C1].
6. **C9** gives two of its cases (namespaced mode, instance ID) the address of a closed server although they return before any request.
7. **C7** calls `t.Helper()` in a test function, loops over the one line of `ok`, and passes expected and actual to `assert.Equal` the other way round. None of it changes the result.
8. **C8 and C9 are not unit tests of pure logic and not fake-clientset tests** (fixture fact 3). They were added on this branch with `opt.go` (`95a9155d`).

---

## Tally over the three packages

| Package | Tests | PURE | SCENARIO | COVERED | DROP |
|---|---|---|---|---|---|
| `service/` | 8 | 2 (S1 is; S4 after an extraction) | 4 (S5, S6, S7; S3 with a fault) | 0 | 2 (S2, S8) |
| `ingress/` | 12 | 6 (I1, I2, I4, I5, I7, I11) | 2 (I6, I10) | 0 | 4 (I3, I8, I9, I12) |
| `controller/` | 12 | 6 (C2, C6, C7 are; C9, C10, C11 need a change) | 1 (C12) | 2 (C5, C8: by the harness) | 3 (C1, C3, C4) |
| Total | 32 | 14 | 7 | 2 | 9 |

Rows are counted by the disposition named first. Second halves: S4 and S6 are partly asserted by TestExperimentServices and TestBlueGreenToCanary; S5, S6, S7, I6, I10 also name a pure row; S3 and C9's last two cases could be dropped; C12 has a pure alternative.

New cluster tests this would mean: SV-1, SV-2, IG-1, IG-2, and SC-LE if it is wanted. SV-2 and IG-2 need no pods. Five of the B items describe a cluster test that, by reading, would fail today if it asserted what the comments and names promise: section 1 B2 (a failed GET of the Rollout strips the Service) and B3 (a removed hash key is not put back until the Rollout's next reconcile); section 2 B1 (a deleted canary Ingress stays away), B2 (no reset with a `rootService` or a header route) and B3 (the ALB Ingress of a Rollout of another instance ID is reset). What the controller does in each case is seen at unit level (probes P-S2, P-S4, P-I1, P-I3, P-I4; test I6 for section 2 B3); what follows from it on a cluster is inference.

## Not determined

- Which run produced the e2e profile used for [gap], and at which commit. Only its content was checked (see "How to read this").
- Whether the patch of section 1 B1 costs anything on a real API server beyond the request, and whether it shows up as a change of the Service. Not run.
- Whether a Healthy nginx Rollout has a canary Ingress with weight 0 from its first reconcile on (IG-1 assumes it). The one e2e test that reads it does so after a promotion and is skipped in CI.
- Every duration of a suggested scenario. They are estimates from the code and from the sizes of existing tests, not measurements.
- Whether SC-LE works. Its parts were read, not tried; the way the Lease is taken away relies on how client-go's leader election treats a Lease held by someone else, which was not read here.
- Whether the two-instance case of section 2 B3 happens as described. The unit-level half is test I6; the rest is reading.
- What on a cluster, other than the service controller, could make a Rollout reconcile soon after a Service changed. The reading found the Rollout's own events and the resync; it was not observed.
