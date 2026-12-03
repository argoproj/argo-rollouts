<!--
Written by a separate agent, from the tests and the code at `29c30c96`,
before any replacement was written. It is one of five surveys for the
fifth step of the test migration, this one of the unit tests of `rollout/trafficrouting/alb`, `rollout/trafficrouting/nginx` and `rollout/trafficrouting/service_helper_test.go` (65 tests);
the others are `test/migration-reports/trafficrouting/survey-istio.md`, `test/migration-reports/trafficrouting/survey-small-routers.md`, `test/migration-reports/rollout/survey-fixture-tests.md`, `test/migration-reports/kubectl-plugin/survey.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: unit tests of the ALB and nginx traffic routers and of `service_helper`, agent b

Facts and a suggestion per test, from the tests and the code at `29c30c96`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code, from the Kubernetes 1.34.5 source in the module cache, or from running that source's validation functions locally, and is worded as such. The worktree `b-work` is clean again (`git status --short` prints nothing).

Files: `rollout/trafficrouting/alb/alb_test.go` (39 tests), `rollout/trafficrouting/nginx/nginx_test.go` (25), `rollout/trafficrouting/service_helper_test.go` (1). All three are done completely.

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test -v` of the three packages (65 top-level tests and 38 subtests, all pass), or in what `percover` recorded: the 65 tests run one by one, 0 failed on their own, with `-coverpkg` set to the three packages plus `utils/ingress` and `utils/aws`: 359 blocks (581 statements) executed. "Only this test" means that, of these 65 tests, only this one executes the block. I also took cover profiles of the own tests of `utils/ingress` (94.7%) and `utils/aws` (83.1%).
- **[probe]**: seen in a throwaway change in my worktree, removed again.
  - P-B1: print statements in `IngressWrap.Patch/Create/Get/GetCached`, in the recorder and around the reconcilers' methods; then all 64 reconciler tests run. It shows per test which error came back, which patches and creates were sent, which events were recorded.
  - P-B2 (ALB) and P-B3 (nginx): probe tests `TestZZProbe…`. They also run the API server's own validation (`k8s.io/kubernetes/pkg/apis/networking/validation`, `ValidateIngressCreate` and `ValidateIngressUpdate`, which is what the create and update strategies of Ingress call, `pkg/registry/networking/ingress/strategy.go:96-99, 122-124`) on the objects the tests build and on what the reconcilers send. In the update probes one more error is printed, `metadata.resourceVersion … must be specified`: that one is the probe's (its objects have no resourceVersion) and is ignored below.
  - P-B4: a probe test for an Ingress without annotations.
- **[gap]**: a unit test executes the block and the e2e profile `…/runs/full-final-2/coverage/e2e-1.37.cover.txt` does not. All 359 unit-executed blocks have an entry in that profile, so the coordinates match. 132 of them (204 statements) are not covered by it.

**Files I left behind**, all under `<scratch>/phase5-survey/b-out/`:
- `survey.md` (this text)
- `alb.percover.json`, `nginx.percover.json`, `helper.percover.json`, `percover-*.log`, `utils-ingress.unit.cover.txt`, `utils-aws.unit.cover.txt`
- `tools/tests.py` (the list of tests), `tools/cov.py` (queries the above and the e2e profile), `tools/utilscov.py`
- `mytests.txt`, `per-test-functions.txt`, `mytests-alb-nginx-run.log`, `mytests-helper-run.log`
- `probe/P-B1-prints.diff`, `P-B1-alb.log`, `P-B1-nginx.log`, `P-B1-vet-finding.log`, `P-B2-alb-zz_probe_b_test.go.txt`, `P-B2-alb.log`, `P-B3-nginx-zz_probe_b_test.go.txt`, `P-B3-nginx.log`, `P-B3-nginx-validate.log`, `P-B4-alb-zz_probe_b2_test.go.txt`, `P-B4-alb-no-annotations.log`

**Abbreviations.**
- Production files: `alb.go`, `nginx.go` are the two files in `rollout/trafficrouting/alb/` and `nginx/`; `wrap` = `utils/ingress/wrapper.go`; `ingu` = `utils/ingress/ingress.go`.
- e2e files: `aws` = `test/e2e/aws_test.go`, `ing` = `ingress_controller_test.go`, `rc` = `rollout_controller_test.go`, `can` = `canary_test.go`, `smii` = `smi_ingress_test.go`.
- F1 to F13 are the facts of section 1; B1…, C1… the entries of sections 4 and 5.

**Columns.** How: R = return value or field, A = list of API calls ("absence" when the point is that there is none), P = content of a patch or of a created object, E = an event, none. "(is)" after PURE = uses no clientset, informer or fake today. Body lines = from the `func` line to its closing brace [ran: counted by `tools/tests.py`].

## Numbers

| File | Top-level tests | Subtests [ran] | Uses |
|---|---|---|---|
| alb_test.go | 39 | 0 | kube fake + recorder on a fake: 34 (32 of them with an informer factory, 2 with reactors, 4 with the AWS mock); none: 5 |
| nginx_test.go | 25 | 38 | a `Reconciler` literal without client: 14; kube fake + recorder on a fake: 11 (10 with an informer factory, 2 with reactors) |
| service_helper_test.go | 1 | 0 | none |
| Total | 65 | 38 | 45 on a fake Kubernetes, 20 not |

Statements, by `tools/cov.py` and the e2e profile [ran]:

| File | Statements | My 65 tests | e2e | Unit only [gap] | e2e only | Neither |
|---|---|---|---|---|---|---|
| alb.go | 308 | 270 | 178 | 97 | 5 | 33 |
| nginx.go | 150 | 130 | 73 | 61 | 4 | 16 |
| service_helper.go | 9 | 8 | 9 | 0 | 1 | 0 |

- Of the 97 in alb.go, 86 are weight verification against AWS (`VerifyWeight` 13, `VerifyWeightPerIngress` 52, `updateLoadBalancerStatus` 6, `updateTargetGroupStatus` 14, `getShouldVerifyWeightCfg` 1). The other 11: the three error returns of `SetWeightPerIngress` (4), `upsertCondition` (3), the stickiness range check (2), `SetMirrorRoute` (1), the parse error of `modifyManagedAnnotation` (1).
- Of the 61 in nginx.go, 40 are the extensions/v1beta1 path (`buildLegacyCanaryIngress` 37, its branch in `canaryIngress` 3). The other 21: `SetWeightPerIngress` 11, `buildCanaryIngress` 8, `SetWeight` 1, `getDesiredAnnotations` 1.
- Every block of `utils/ingress` and `utils/aws` that my tests execute (130 blocks) is also executed by those packages' own tests or by e2e [ran: `tools/utilscov.py`]. Taking my tests away uncovers nothing there.

## 1. Facts about the set-up

**F1. What the reconcilers take** [read].
- `alb.NewReconciler(alb.ReconcilerConfig{Rollout, Client, Recorder, ControllerKind, IngressWrapper, Status, VerifyWeight}) (*Reconciler, error)` (`alb.go:37-71`). It calls `aws.NewClient()`, a package variable (`utils/aws/aws.go:100`), which loads the AWS SDK's default configuration; that needs no network [ran: the tests pass offline].
- `nginx.NewReconciler(nginx.ReconcilerConfig{Rollout, Client, Recorder, ControllerKind, IngressWrapper}) *Reconciler` (`nginx.go:29-56`).
- `Client` is stored and read by no line of either package. Only tests read it back, to add reactors (`alb_test.go:672`, `nginx_test.go:1080`). `ControllerKind` is read by nginx only, for the owner reference of the canary Ingress (`nginx.go:99, 185`).
- Every Kubernetes call goes through `IngressWrapper`: ALB uses `GetCached` and `Patch` (`alb.go:47-50`); nginx uses `GetCached`, `Get`, `Create`, `Patch` (`nginx.go:37-42`). Events go through `Recorder` (`record.EventRecorder`: `Eventf`, `Warnf`, `K8sRecorder`).
- The Rollout is a value. Neither reconciler reads or writes a Rollout through a client. The controller passes its one `*ingressutil.IngressWrap` and `&roCtx.newStatus` (`rollout/trafficrouting.go:53-75`).

**F2. The Ingress wrapper, `utils/ingress`** [read].
- `Ingress` (`wrap:26-51`) holds either a `networking.k8s.io/v1` Ingress or an `extensions/v1beta1` Ingress, and a mode. Its accessors, `HasRuleWithService`, `CreateAnnotationBasedPath`, `RemovePathByServiceName`, `SortHttpPaths` and `BuildIngressPatch` (a two-way JSON merge patch over annotations, labels and spec, as asked for) each have a branch per mode.
- `IngressWrap` (`wrap:346-377`) is a clientset, the mode, and the Ingress informer of that mode taken from a `SharedInformerFactory`. `GetCached` reads the informer's lister. `Get`, `Create`, `Patch`, `Update` call the clientset at `NetworkingV1()` or at `ExtensionsV1beta1()`.
- The mode is decided once, at `controller/options.go:272`, by `DetermineIngressMode` (`ingu:362-393`): the flag `--ingress-api-version` (`extensions/v1beta1` or `networking/v1`), else the server version: networking from 1.19 on. The controller of the e2e tests takes the default, so networking.

**F3. Which Ingress APIs a 1.34+ cluster serves.**
- In Kubernetes 1.34.5 `ingresses` and `ingresses/status` are stored for `networking.k8s.io/v1` only (`pkg/registry/networking/rest/storage_settings.go:69-77`); the v1beta1 map of that group holds `ipaddresses` and `servicecidrs` (`:110-131`); there is no REST storage for the group `extensions` at all (no `pkg/registry/extensions`) [read]. For 1.35 to 1.37 I have no source; general knowledge says the same (both older Ingress versions went in 1.22).
- So on the CI cluster only the networking mode can work. The extensions branches (`buildLegacyCanaryIngress`, `createLegacy`, `getLegacy`, `patchLegacy`, `getCachedLegacy`, `buildIngressPatchLegacy`) can be executed with values or fakes only. By reading, a controller started with `--ingress-api-version extensions/v1beta1` there could not list Ingresses.

**F4. `alb_test.go`: no fixture function; the same dozen lines in 32 tests** [read].
- `fake.NewSimpleClientset(…)`; `kubeinformers.NewSharedInformerFactory(client, 0)`; the Ingress put straight into the networking informer's indexer (`GetIndexer().Add`); `ingressutil.NewIngressWrapper(IngressModeNetworking, client, k8sI)`; `NewReconciler` with `record.NewFakeEventRecorder()` and `ControllerKind` `foo/v1 Bar`.
- The factory is never started (no `Start(` and no `WaitForCacheSync` in either file [ran: grep]). There are two sources of state: the indexer, which `GetCached` reads, and the fake's tracker, which `Patch` changes. A patch never reaches the indexer. A second call in the same test sees the Ingress as it was before the first (C2).
- Four tests (A6, A8, A38, A39) give the fake no objects while the indexer has them; they send no patch.
- `fakeRollout` (`:38`) and `fakeRolloutWithMultiIngress` (`:62`) build a Rollout named `rollout` with `alb.ingress` or `alb.ingresses`. `ingress(name, stable, canary, actionService, port, weight, managedBy, sticky)` (`:130-179`) builds an Ingress with the action annotation for `actionService`, the managed annotation, and one rule with one path to `actionService`, port name `use-annotation`.
- 16 pairs of tests are "X" and "XMultiIngress": the same body with two Ingresses. In 14 of the pairs the twin executes the blocks of the single test and, new, only the branch that picks `ingresses` over `ingress` (`alb.go:80-84, 137-141, 220-229, 563-567`) or the second branch of `hasValue` [ran]. The other two are A26/A27 (A27 has no unparsable ARNs) and A10/A11 (C1).

**F5. `nginx_test.go`** [read].
- 14 tests build `Reconciler{cfg: ReconcilerConfig{Rollout: …}}` and call `r.canaryIngress(stable, name, weight)`, `ingressutil.BuildIngressPatch` or `getDesiredAnnotations` with values. No client.
- 10 tests set up as F4, but 9 with the wrapper in **extensions mode** and extensions objects in the `Extensions().V1beta1()` indexer; one (N22) in networking mode.
- `generateMultiIngressTestData` (`:43`) gives two rows, `singleIngress` and `multiIngress`; 17 tests run both as subtests, one runs them twice.
- `checkIngressBackendService` and `checkBackendServiceLegacy` (`:192-213`) return after the first path of the first rule.

**F6. `record.NewFakeEventRecorder()`** is a real recorder adapter built on `k8sfake.NewSimpleClientset()`, with a notifications API factory on a second fake clientset and running informers (`utils/record/record.go:140-213`) [read]. 34 ALB tests and 11 nginx tests build one. None reads its events [ran: grep for `.Events()`].

**F7. The AWS mock**, `fakeAWSClient` (`alb_test.go:713-735`), implements `aws.Client` [read].
- `FindLoadBalancerByDNSName` looks the name up in a list; `GetTargetGroupMetadata` returns all its target groups whatever the load balancer; `GetTargetGroupHealth` is never called by this reconciler. No method returns an error.
- It is put in place by assigning the unexported field `r.aws` after `NewReconciler`.
- Its two methods `getAlbStatus` and `getAlbStatusMultiIngress` (`:737-801`) compute the expected status with the same string splitting as the production code (C6).

**F8. What the tests assert on** [read].
- ALB: 22 tests count the fake's actions; two of them (A28, A29) also read the verb of the first and one annotation of its patch. Nobody checks which Ingress was patched, the patch type, or the rest of a body. Errors: `assert.Errorf(t, err, "…")` (4) and `assert.Error(t, err, "…")` (2) use the string as the failure message, not as an expectation (C8).
- nginx: 6 tests count actions; 5 of them also check verb and group/version/resource. 3 assert only that an error is not nil (N16, N19, N20).

**F9. Would the API server take the objects?** [probe P-B2, P-B3; read `validation.go` of 1.34.5]
- `ingress()` of alb_test.go: **no**: `spec.rules[0].http.paths[0].pathType: Required value: pathType must be specified`. With `path: /*` and `pathType: ImplementationSpecific`, as the e2e manifests have it: 0 errors.
- `networkingIngress()` of nginx_test.go (`:61-116`): **no**, for four reasons, found one after the other: the default backend has a port name and a port number; the path has no `pathType`; the path's backend has a `service` and a `resource`; that backend's port has name and number. With all four put right: 0 errors.
- `extensionsIngress()` (`:118-145`): there is no such API (F3).
- The canary Ingress the nginx reconciler creates for the tests' Rollout: **no**: `metadata.ownerReferences.uid: Invalid value: "": must not be empty` (the Rollout has no UID); the owner's kind is `foo/v1 Bar`. For a Rollout with a UID and the kind `argoproj.io/v1alpha1 Rollout`: 0 errors.
- Status: a create drops `status` (`strategy.go:71-75` [read]). The four tests of `VerifyWeight` set `status.loadBalancer.ingress[].hostname` on the object; on a cluster that takes an update of `ingresses/status` by the test.
- The object of A36/A37 (a rule whose only path is the header route) is taken once it has a `pathType`, but the patch the reconciler sends for it is refused: `spec.rules[1].http.paths: Required value` [probe P-B2].
- The Rollouts are never stored. Two of them the product's own validation would refuse: a `prefix` header match with ALB (A32, A35; `pkg/apis/rollouts/validation/validation.go:519-527`).

**F10. What the controller does before it calls a reconciler** [read].
- `newRolloutContext` reads the Ingresses a Rollout names from the same cache (`rollout/controller.go:947-1015`) and validates them: a missing Ingress, or one without a rule for the stable or root Service (`validation_references.go:220-294`), makes the Rollout InvalidSpec, and no reconciler is built.
- Asserted today by TestRolloutInvalidSpec, row `rc-invalid-alb-ingress` (`rc:277-281`), and by `rollout/references_logic_test.go:208-229` (ALB and nginx, single and lists).
- So the reconcilers' own answers to these two states (`alb.go:94-96`, `102-104`; `nginx.go:274-277`, `121-123`/`207-209`, `294-297`) are reached through the controller only if the cache changes between two reads of one pass. A test reaches them by calling the reconciler directly.

**F11. The controller of the e2e tests and the objects of a component test** [read].
- It runs with instance ID `argo-rollouts-e2e` and its Rollout informer has that label selector (`test/fixtures/controller.go:133`, `controller/options.go:211-213`). A Rollout stored without that label, or with another (`ApplyManifestsOfAnotherInstance`, `test/fixtures/common.go:560`), is not reconciled by it.
- Its ingress controller sees every Ingress and acts on those of class `alb` or `nginx` (`ingress/ingress.go:177-185`). For an `alb` Ingress whose managed annotation names a Rollout that does not exist, it resets the action (`ingress/alb.go:34-64`; TestIngressALBResetWhenItsRolloutIsGone). The tests' Ingresses have no class (ALB) or the class `ingress-name` (nginx), which it leaves alone.
- The tests' own clients do not go through the transport that injects faults and records writes (`test/fixtures/controller.go:124-129`). `FailControllerCalls` and `ControllerWrites` reach the controller's calls only.
- A 409 injected on a `create` reaches the controller as AlreadyExists (`test/fixtures/apicalls.go:370-381`).

**F12. Two things Phase 4 did that bear on these files** [read].
- Pure tests take their events in a hand-written list that implements `record.EventRecorder` (`rollout/status_logic_test.go:38-52`).
- The 12 tests of `ingress/` stayed, on a store in memory that implements that controller's two-method `IngressWrapper` (`ingress/ingress_test.go:116-143`; ledger, `ingress:` comment). The two reconcilers here take the same kind of interface (2 and 4 methods).

**F13. Callable today without a clientset, informer or lister** [read].
- ALB: `getForwardActionString`, `getDesiredAnnotations`, `getDesiredHeaderAnnotations`, `modifyManagedAnnotation`, `getTrafficForwardActionString`, `getTrafficForwardConditionString`, `upsertCondition`, `updateLoadBalancerStatus`, `updateTargetGroupStatus`, `hasValue`, `removeValue`; on a reconciler without client: `Type`, `SetMirrorRoute`, `UpdateHash`, and `RemoveManagedRoutes` when the Rollout has no managed routes.
- nginx: `canaryIngress`, `buildCanaryIngress`, `buildLegacyCanaryIngress`, `getDesiredAnnotations`, and the five methods that do nothing.
- `utils/ingress`: `NewIngress`, `HasRuleWithService`, `BuildIngressPatch`, `NewIngressWithAnnotations`, `NewIngressWithSpecAndAnnotations` and the methods of `Ingress`.
- `trafficrouting.GetStableAndCanaryServices`, `IsStablePing`, `IsPingPongEnabled`.

## 2. One row per test

### `rollout/trafficrouting/alb/alb_test.go` (39)

Every row but A3 and A20–A23 uses the set-up of F4. "F9" in the needs column stands for: the Ingress as built is refused by the API server for want of a `pathType`.

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| A1 | :181 TestType (12) | The constructor succeeds and `Type()` is "ALB". | R | nothing; no Kubernetes call is made, the clientset and the recorder are passed and never used (F1) | NewReconciler, Type; no block of its own; all in e2e | executed by every ALB e2e test; `Type()` feeds a log line | PURE as it is once the two unused arguments are gone (G-A0). Else DROP |
| A2 | :194 TestTypeMultiIngress (12) | The same for a Rollout with `ingresses`. Executes the same blocks as A1 [ran]. | R | as A1 | as A1 | as A1 | DROP: it is A1 again |
| A3 | :207 TestAddManagedAnnotation (6) | Two keys added for a Rollout give `{"argo-rollouts":[k1,k2]}` in the managed annotation; an existing value that is not JSON is an error. | R | nothing | modifyManagedAnnotation, hasValue; alb.go:446-448 with A10 only [gap] | no | PURE (is) |
| A4 | :214 TestIngressNotFound (19) | `SetWeight` for an Ingress that is not in the cache returns the lister's NotFound. | R | nothing; but only a direct call gets here (F10) | SetWeightPerIngress alb.go:94-96 [gap], with A5, A6, A7, A11 | no for the reconciler. What the controller does about a missing Ingress: TestRolloutInvalidSpec (`rc:277`) and `references_logic_test.go:208` | COMPONENT CP-ALB1 step 1. If no component test is written: DROP, what a user sees is covered |
| A5 | :234 TestIngressNotFoundMultiIngress (19) | The same when the first of two Ingresses is missing. The blocks of A4 but for the branch that picks `ingresses` (`alb.go:80-84`) [ran]. | R | as A4 | as A4 | as A4 (`references_logic_test.go:213-217` for lists) | COMPONENT CP-ALB1 step 1 (its Rollout names two) |
| A6 | :254 TestServiceNotFoundInIngress (22) | Named for: an Ingress with no rule for the root Service is an error. Shown: the NotFound of A4, because the test puts the Ingress into the extensions indexer and the wrapper reads the networking one [probe P-B1]. It asserts only that there is an error (C1). | R | as named: an Ingress the Rollout validation refuses first (F10) | as run: alb.go:94-96. The branch it is named for, alb.go:102-104, is executed by no test and not by e2e [ran] | no | PURE G-A1: a new row for the named behaviour |
| A7 | :277 TestServiceNotFoundInMultiIngress (24) | Named as A6. Shown: NotFound for `stable-ingress`; the test's Ingresses are called `ingress` and `multi-ingress` [probe P-B1] (C1). | R | as A6 | as A5 | no | DROP: A5 as written, A6's row as named |
| A8 | :302 TestNoChanges (22) | An Ingress that already has the action for the weight and the managed annotation is not patched. | R, A (absence) | nothing; F9 | SetWeightPerIngress, getDesiredAnnotations, getForwardActionString, modifyManagedAnnotation; no block of its own | executed (alb.go:115-118 is in the profile), not asserted | PURE G-A1 (not modified). On a cluster: CP-ALB1 step 3 |
| A9 | :325 TestNoChangesMultiIngress (24) | Two Ingresses at the weight: no patch. The call returns after the first; the second is never read [probe P-B1: one cache read] (B1). | R, A (absence) | nothing; F9 | as A8 | no | COMPONENT CP-ALB1 step 4, which is about the loop over Ingresses; the content is A8's row |
| A10 | :350 TestErrorOnInvalidManagedBy (22) | A managed annotation that is not JSON makes `SetWeight` fail (`invalid character 'e' in literal true…` [probe P-B1]). Asserts only that there is an error. | R | nothing: the API server takes any annotation value; F9 | SetWeightPerIngress alb.go:107-109 (only this test [gap]) | no. TestIngressALBResetWhenItsRolloutIsGone (`ing:99`) has an Ingress `managed-not-json`, for the ingress controller, with no Rollout | PURE G-A1 row (A3 has the parse error already) |
| A11 | :373 TestErrorOnInvalidManagedByMultiIngress (24) | Named as A10. Shown: NotFound for `stable-ingress`; the Rollout names Ingresses the test does not build [probe P-B1] (C1). | R | — | as A5 | no | DROP: A5 as written, A10 as named |
| A12 | :398 TestSetInitialDesiredWeight (23) | An Ingress without annotations gets one patch. [probe P-B1: it adds the action canary 10 / stable 90 and `managed-alb-annotations: {"rollout":[<action key>]}`.] The count is all it asserts. | A | nothing; F9 | as A8 | The write: every ALB e2e Ingress starts without the action, and TestALBPingPongUpdate (`aws:71-77`) asserts 100/0 once Healthy. The managed annotation: no | PURE G-A1 (content). The write is COVERED |
| A13 | :422 TestSetInitialDesiredWeightMultiIngress (25) | Two Ingresses, one without annotations and one at another weight: two patches. | A | nothing; F9 | as A8 | TestALBPingPongUpdateMultiIngress (`aws:164`): both Ingresses 100/0 from no annotation, then 75/25 | COVERED |
| A14 | :448 TestSetWeightPingPong (27) | Ping-pong with a root Service: one patch. [probe P-B1: the action of `root-service` with ping 10 / pong 90, pong being stable.] Count only. | A | nothing; F9 | as A8 + IsStablePing | TestALBPingPongUpdate (`aws:71`): ping/pong weights in the root action 100/0, 75/25, 0/100, 25/75, 100/0 over two updates | COVERED (it asserts more) |
| A15 | :476 TestSetWeightPingPongMultiIngress (29) | The same for two Ingresses: two patches. | A | nothing; F9 | as A14 | TestALBPingPongUpdateMultiIngress (`aws:164`) | COVERED |
| A16 | :506 TestUpdateDesiredWeightWithStickyConfig (20) | An Ingress whose action has `TargetGroupStickinessConfig` and a Rollout without `stickinessConfig`: one patch. [probe P-B1: the new action has no stickiness.] Count only. The Rollout never has stickiness on, and the test executes exactly the blocks of A18 [ran] (C4, B3). | A | nothing; F9 | as A8 | no; no e2e manifest has `stickinessConfig` | PURE G-A1: this row, and the rows nobody has (stickiness on) |
| A17 | :527 TestUpdateDesiredWeightWithStickyConfigMultiIngress (22) | The same for two. Same blocks as A19 [ran]. | A | nothing; F9 | as A8 | no | DROP: A16's row and A19's loop |
| A18 | :550 TestUpdateDesiredWeight (22) | An Ingress at 5 asked for 10: one patch [probe P-B1: only the action annotation is in it]. | A | nothing; F9 | as A8 | TestALBPingPongUpdate (`aws:79-81`): 100/0 becomes 75/25 | PURE G-A1 (content). The write is COVERED |
| A19 | :573 TestUpdateDesiredWeightMultiIngress (24) | Two patches. | A | nothing; F9 | as A8 | TestALBPingPongUpdateMultiIngress (`aws:172-174`) | COVERED |
| A20 | :600 TestGetForwardActionStringMarshalsZeroCorrectly (8) | A weight of 0 is written as `"Weight":0` and not left out. | R | nothing | getForwardActionString | every ALB e2e test asserts a 0 weight (`aws:77`) | PURE (is) |
| A21 | :609 TestGetForwardActionStringMarshalsDisabledStickyConfigCorrectly (13) | With stickiness present and disabled the action still has `"Weight":0`. It does not look at whether stickiness is left out. | R | nothing | as A20 | no | PURE (is) |
| A22 | :623 TestGetForwardActionStringDetectsNegativeStickyConfigDuration (13) | Stickiness on with a duration of 0: an error with the exact text. | R | nothing | alb.go:389-394 [gap], with A23 | no | PURE (is) |
| A23 | :637 TestGetForwardActionStringDetectsTooLargeStickyConfigDuration (13) | A duration of 604801: the same error. | R | nothing | as A22 | no | PURE (is) |
| A24 | :651 TestErrorPatching (29) | When the patch fails `SetWeight` returns an error (``error patching alb ingress `ingress`: some error occurred`` [probe P-B1]; the text is not compared, C8), after one call. | R, A | an injected error on `patch ingresses` (reactor) | SetWeightPerIngress alb.go:124-127 and wrap:403-405 [gap], with A25 | no | SCENARIO SC-ALB1. Alternative: CP-ALB1 step 7 |
| A25 | :681 TestErrorPatchingMultiIngress (31) | The same with two Ingresses: the call ends at the first failure, one call. | R, A | as A24 | as A24 | no | SCENARIO SC-ALB1 |
| A26 | :803 TestVerifyWeight (243; 7 blocks in braces, no subtests) | With verification on. No load balancer for the hostname: not verified, the status entries exist. Status not yet set: goes on although the Rollout is not at a setWeight step. Status set and not at a step: nil, AWS is not asked. Canary target group at 11 for 10: false. At 10: true. At 100 for 100: true. ARNs without `/`: true. The status (names, ARNs, full names of the load balancer and both target groups) is compared with what a helper computes (C5, C6, C7). | R | a mock of AWS (`aws.Client`: `FindLoadBalancerByDNSName`, `GetTargetGroupMetadata`); `VerifyWeight: true` in the config; a hostname in the Ingress's status (F9) | VerifyWeight, VerifyWeightPerIngress, updateLoadBalancerStatus (322-325 only this test), updateTargetGroupStatus (334-337, 343-346 only this test); 74 of its 84 statements [gap] | no: verification is off in the e2e controller; TestALBCanaryUpdate (`aws:35`), written for it, needs AWS and is skipped | PURE after extraction, G-A4 |
| A27 | :1047 TestVerifyWeightMultiIngress (226; 6 blocks) | The same with two Ingresses and two load balancers; `status.ALBs` gets one entry per Ingress, also when it came with one. | R | as A26 | alb.go:220-224 with A31 [gap] | no | PURE G-A4 |
| A28 | :1274 TestSetWeightWithMultipleBackends (46) | With two extra destinations (2 and 3) and weight 10 the action lists canary 10, ex-svc-1 2, ex-svc-2 3, stable 85, in that order: the exact string. | A, P | nothing; F9 | as A8 | TestALBExperimentStepNoSetWeight (`aws:311-346`): the exact action with two experiment Services, 0/20/20/60; TestALBExperimentStep (`aws:239`): with one | PURE: `getForwardActionString` gives the string today (G-A1). It is COVERED as well |
| A29 | :1321 TestSetWeightWithMultipleBackendsMultiIngress (48) | Two patches; the first as A28. | A, P | nothing; F9 | as A8 | TestALBExperimentStepNoSetWeightMultiIngress (`aws:355`), TestALBExperimentStepMultiIngress (`aws:274`): the exact action on each Ingress | COVERED |
| A30 | :1370 TestVerifyWeightWithAdditionalDestinations (212; 3 blocks) | Verified only when the canary and each extra destination have a target group at their weight: destinations without target groups: false; at 100: false; at 2 and 3: true. | R | as A26 | alb.go:250-253, 299-308 with A31 [gap] | no | PURE G-A4 |
| A31 | :1583 TestVerifyWeightWithAdditionalDestinationsMultiIngress (298; 3 blocks) | The same for two Ingresses. The "all correct" block has target groups of the destinations for the first Ingress only, and is verified (B4). | R | as A26 | as A30 | no | PURE G-A4 |
| A32 | :1882 TestSetHeaderRoute (38) | `SetHeaderRoute` with a match sends one patch; `RemoveManagedRoutes` after it sends none. [probe P-B1: the patch adds the route's action (canary 100) and condition, both keys to the managed list, and a first path `/*` to a backend named like the route.] The match is a `prefix`, which the Rollout validation refuses for ALB; the condition gets `values:[""]`. "None" holds only because the cache still has the old Ingress (C2, C3). | A | a Rollout the product refuses; a cache that never changes; F9 | SetHeaderRoutePerIngress, getDesiredHeaderAnnotations, getTrafficForwardActionString, getTrafficForwardConditionString, upsertCondition, RemoveManagedRoutesPerIngress; all in e2e | partly: TestAlbHeaderRoute (`aws:391`): the route's action with canary 100 is there at the step and gone after the step without match. Not the condition, the path or the managed list | PURE G-A2 with an `exact` match. SC-ALB2 adds the three assertions to TestAlbHeaderRoute |
| A33 | :1921 TestSetHeaderRouteWithDifferentHeaderNames (50) | As A32 with exact matches on two headers [probe P-B1: two conditions]. | A | cache as A32; F9 | alb.go:524-525 [gap] | no | PURE: `getTrafficForwardConditionString` gives the value today (G-A2) |
| A34 | :1972 TestSetHeaderRouteWithDuplicateHeaderNameMatches (50) | Two exact matches on one header [probe P-B1: one condition with both values]. | A | as A33 | upsertCondition 525-528 only this test [gap] | no | PURE, as A33 |
| A35 | :2023 TestSetHeaderRouteMultiIngress (40) | As A32 for two Ingresses: two patches, then none. The second half reads one Ingress only [probe P-B1]. | A | as A32 | as A32 | TestAlbHeaderRouteMultiIngress (`aws:434`): what TestAlbHeaderRoute asserts, on both Ingresses | COVERED. SC-ALB2 for the rest |
| A36 | :2064 TestRemoveManagedRoutes (85) | For an Ingress that has the route's action, condition and path: `SetHeaderRoute` without match sends one patch and `RemoveManagedRoutes` another. [probe P-B1: the two patches are the same: both annotations removed, the managed list back to the weight action, the path removed.] The second exists only because the cache is stale (C2). The route's path is the only path of its rule; the patch leaves that rule without paths, which the API server refuses (F9). | A | an Ingress the product does not make; a stale cache | SetHeaderRoutePerIngress, RemoveManagedRoutesPerIngress, modifyManagedAnnotation, removeValue; all in e2e | partly: the last step of TestAlbHeaderRoute (`aws:424-431`): the action is gone | PURE G-A3. SC-ALB2 |
| A37 | :2150 TestRemoveManagedRoutesMultiIngress (131) | The same for two Ingresses: 2, then 4 patches. | A | as A36 | as A36 | the last step of TestAlbHeaderRouteMultiIngress (`aws:467-474`) | COVERED. SC-ALB2 |
| A38 | :2282 TestSetMirrorRoute (30) | `SetMirrorRoute` does nothing and returns nil; `RemoveManagedRoutes` for a Rollout without managed routes makes no call. | R, A (absence) | nothing; no call is made | SetMirrorRoute alb.go:554-556 [gap] with A39; RemoveManagedRoutes | no (TestIstioHostMirrorRoute is about Istio) | PURE once the unused set-up is gone (G-A0). Else DROP |
| A39 | :2313 TestSetMirrorRouteMultiIngress (32) | The same; same blocks as A38 [ran]. | R, A (absence) | as A38 | as A38 | no | DROP: it is A38 again |

### `rollout/trafficrouting/nginx/nginx_test.go` (25)

N1–N14 call `canaryIngress` on a reconciler without client (F5). "ext" = the objects are `extensions/v1beta1` values, which exist on no 1.34+ cluster (F3); as values that is no obstacle.

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| N1 | :257 TestCanaryIngressCreate (34; 2) | From a stable Ingress the desired canary Ingress has the canary Service as backend, `canary: "true"`, `canary-weight: "10"` and the stable's `ingressClassName`. | R | nothing; ext | canaryIngress, buildLegacyCanaryIngress (174-176 only this test); 29 of 30 statements [gap]: e2e never runs the extensions builder | In the networking form: `healthyNginxRollout` (`ing:222-239`) waits for the canary Ingress with weight "0"; TestIngressRepairedByItsRollout (`ing:269-273`) asserts the canary Service behind each path | PURE (is). N14 is the same on networking values |
| N2 | :292 TestCanaryIngressPatchWeight (33; 2) | Desired at 15 against a canary at 10: the patch is exactly `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/canary-weight":"15"}}}`. | R | nothing; ext | as N1, `ingu` buildIngressPatchLegacy | TestIngressRepairedByItsRollout (`ing:250-253`): a weight of 50 is put back to 0 | PURE (is) |
| N3 | :326 TestCanaryIngressUpdateRoute (35; 2) | The stable path changed to `/bar`: the patch replaces `spec.rules` with the canary Service at `/bar` (exact, in the extensions shape). | R | nothing; ext | as N2 | TestIngressRepairedByItsRollout (`ing:263-275`): a second path on the stable Ingress appears on the canary one with the canary Service | PURE (is) |
| N4 | :362 TestCanaryIngressRetainIngressClass (29; 2) | The annotation `kubernetes.io/ingress.class` of the stable Ingress is copied. | R | nothing; ext | 180-182 only this test [gap] | by its effect only: the repair in TestIngressRepairedByItsRollout happens only if the canary Ingress has the class `nginx` (`ingress/ingress.go:177-185`), which the manifest sets as this annotation on the stable one | PURE (is) |
| N5 | :392 TestCanaryIngressRetainTLS (30) | `spec.tls` of a networking stable Ingress (two entries) is copied. | R | nothing | buildCanaryIngress 80-84 [gap], with N6 | no | PURE (is) |
| N6 | :423 TestCanaryIngressRetainTLSWithMultipleStableIngresses (46) | Each stable Ingress's TLS goes to its own canary Ingress. | R | nothing | as N5 | no | PURE (is) |
| N7 | :470 TestCanaryIngressRetainLegacyTLS (30) | N5 for extensions. | R | nothing; ext | 166-170 only this test [gap] | no | PURE (is) |
| N8 | :501 TestCanaryIngressNotAddTLS (21) | No TLS on the stable Ingress, none on the canary one. | R | nothing | buildCanaryIngress | no | PURE (is) |
| N9 | :523 TestCanaryIngressNotAddLegacyTLS (21) | N8 for extensions. | R | nothing; ext | buildLegacyCanaryIngress | no | PURE (is) |
| N10 | :545 TestCanaryIngressAdditionalAnnotations (35; 2) | `additionalIngressAnnotations` get the nginx prefix; `canaryIngressAnnotations` are taken as they are. | R | nothing; ext | 212-216, 220-222 only this test [gap] | no; no e2e manifest has either field | PURE (is) |
| N11 | :581 TestCanaryIngressAdditionalAnnotationsNewIngress (35; 2) | N10 for networking. | R | nothing | 126-130, 134-136 only this test [gap] | no | PURE (is) |
| N12 | :617 TestCanaryIngressRetainCurrentAnnotations (30; 2) | `getDesiredAnnotations`: an annotation of the existing canary Ingress that the desired one lacks is kept; the desired values win (`canary: "false"` becomes "true"). | R | nothing | getDesiredAnnotations 382-384 only this test [gap] | no | PURE (is) |
| N13 | :648 TestCanaryIngressMaxWeightInTrafficRouting (45; 4) | With `maxTrafficWeight: 1000` the patch also sets `canary-weight-total: "1000"`; without it, not. | R | nothing; ext | 228-231 only this test [gap]; the networking twin 142-145 is executed by nothing | no; no e2e manifest has the field with nginx | PURE (is) |
| N14 | :694 TestReconciler_canaryIngress (35; 2) | N1 on networking values. | R | nothing | buildCanaryIngress | as N1 | PURE (is) |
| N15 | :730 TestType (11) | `Type()` is "Nginx". | R | nothing; the clientset and the recorder are unused | NewReconciler, Type (59-61 only this test) | executed | PURE once the unused arguments are gone (G-A0). Else DROP |
| N16 | :742 TestReconcileStableIngressNotFound (19) | `SetWeight` with no stable Ingress in the cache is an error (``error retrieving stableIngress `stable-ingress` from cache: … not found`` [probe P-B1]). Asserts only non-nil. | R | nothing; only a direct call gets here (F10) | SetWeightPerIngress 274-277 only this test [gap] | no for the reconciler; the controller's own answer: `references_logic_test.go:224-229` | COMPONENT CP-N1 step 1. Else DROP, as A4 |
| N17 | :762 TestReconcileStableIngressFound (36; 2) | With a stable Ingress and no canary one: one `create` per stable Ingress, on `extensions/v1beta1`. [probe P-B1: the object has the two canary annotations and an owner reference.] | A | the extensions API (F3); the owner reference of the tests' Rollout is refused (F9) | SetWeightPerIngress 302-303 only this test; `wrap` createLegacy | For one stable Ingress: `healthyNginxRollout` (`ing:222-239`) and TestIngressCanaryIngressRecreated (`ing:281`). For several (`stableIngresses`): no | SCENARIO SC-N3 for several. For one it is COVERED |
| N18 | :799 TestReconcileStableIngressFoundWrongBackend (29; 2) | A stable Ingress without the stable Service: an error containing "has no rules using service". In the second subtest the message names an Ingress with an empty name (B9). | R | only a direct call gets here (F10) | buildLegacyCanaryIngress 207-209, SetWeightPerIngress 294-297 only this test [gap]; the networking twin 121-123 is executed by nothing | no | PURE: `canaryIngress` returns it today, on a networking value (G-N1) |
| N19 | :829 TestReconcileStableAndCanaryIngressFoundNoOwner (29; 2) | A canary Ingress without owner is not touched: an error (``canary ingress `…` controlled by different object`` [probe P-B1]). Asserts only non-nil. Both subtests stop at the same first Ingress. | R | nothing: a test can create such an Ingress | SetWeightPerIngress 322-325 [gap], with N20 | no | SCENARIO SC-N1. Alternative: PURE G-N2 |
| N20 | :859 TestReconcileStableAndCanaryIngressFoundBadOwner (32; 2) | The same for a canary Ingress controlled by another Rollout. | R | nothing | as N19 | no | SCENARIO SC-N1 |
| N21 | :892 TestReconcileStableAndCanaryIngressFoundPatch (56; 2) | An owned canary Ingress at 15 asked for 10: one `patch` per Ingress, on extensions [probe P-B1: the weight only]. | A | the extensions API | `wrap` patchLegacy | TestIngressRepairedByItsRollout (`ing:250-253`), for one Ingress and the weight 0. A weight other than 0 is asserted only by TestSMIIngressCanaryStep (`smii:25`), which CI skips | COVERED. SC-N3 and SC-N4 add several Ingresses and a weight that is not 0 |
| N22 | :949 TestReconcileWillInvokeNetworkingIngress (60; 2) | With the wrapper in networking mode the patch goes to `networking.k8s.io/v1`. [probe P-B1: the patch also removes the canary Ingress's labels and default backend and rewrites its rules (B8).] The objects are refused by the API server (F9). | A | objects the API server refuses | `ingu` 329-332, `wrap` 158-159, 171-172 only this test, all in e2e | TestIngressRepairedByItsRollout: a 1.34+ cluster has no other Ingress API | COVERED |
| N23 | :1010 TestReconcileStableAndCanaryIngressFoundNoChange (44; 2) | An owned canary Ingress that is as desired: no call. | A (absence) | nothing | SetWeightPerIngress 336-338 only this test, in e2e | executed. `healthyNginxRollout` waits for the Ingresses to stay unchanged for a while (`ing:237`), which is not "a reconcile wrote nothing" | PURE after extraction, G-N2. On a cluster: CP-N1 step 3 |
| N24 | :1055 TestReconcileCanaryCreateError (45; 2) | A create that fails: ``error creating canary ingress `…`: fake error``, exact, after one call. | R, A | an injected error on `create ingresses` (reactor) | SetWeightPerIngress 305-308 only this test [gap] | no | SCENARIO SC-N2 |
| N25 | :1101 TestReconcileCanaryCreateErrorAlreadyExistsPatch (68; 2) | Create answers AlreadyExists: the canary Ingress is read from the API and patched: create, get, patch per Ingress. | A | reactors on create and get; an Ingress that the API has and the cache lacks | SetWeightPerIngress 312-313, `wrap` Get and getLegacy only this test [gap] | no | COMPONENT CP-N1 step 5. SC-N2 with a 409 shows only the branch in which the read fails |

### `rollout/trafficrouting/service_helper_test.go` (1)

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| H1 | :49 TestGetStableAndCanaryServices (35) | Which Services are stable and canary: the plain ones without ping-pong; ping and pong when ping-pong is preferred (ALB) or no plain Services are named; the plain ones when both exist and ping-pong is not preferred. Pong is stable in every case (C12). | R | nothing | GetStableAndCanaryServices (6 of 7 statements), IsStablePing, IsPingPongEnabled; all in e2e | TestALBPingPongUpdate (`aws:71`); TestALBMesh_PingPong_StableCanary_Update (`aws:102`): ALB takes ping and pong, the mesh the plain Services | PURE (is) |

## 3. Groups

### Pure groups

- **G-A0, the methods that do not depend on anything** (A1, A38, N15). `Type()` of both; ALB `SetMirrorRoute`, and `RemoveManagedRoutes` for a Rollout without managed routes; nginx `SetHeaderRoute`, `VerifyWeight`, `SetMirrorRoute`, `RemoveManagedRoutes`, `UpdateHash` (of these, `SetHeaderRoute` and `SetMirrorRoute` are executed by nothing today). On a reconciler built without client and recorder. Nothing to extract.

- **G-A1, the patch that sets the weight on one Ingress** (A6, A8, A10, A12, A16, A18, A28; the content of A13–A15, A19, A29).
  - Extract `alb.go:97-114`, the body of the loop between the cache read (`:93`) and the event (`:121`): `(r *Reconciler) weightPatch(ingress *ingressutil.Ingress, desiredWeight int32, dests ...v1alpha1.WeightDestination) (patch []byte, modified bool, err error)`.
  - Inputs: a Rollout value and `ingressutil.NewIngress(&networkingv1.Ingress{…})`. Its parts take values today: `ingressutil.HasRuleWithService`, `getDesiredAnnotations`, `getForwardActionString`, `modifyManagedAnnotation`, `ingressutil.BuildIngressPatch`.
  - Rows that exist: no annotations: the action and the managed annotation (A12); at 5, asked for 10: the action only (A18); at the weight: not modified (A8); the action has stickiness, the Rollout none: the new action has none (A16); ping-pong with a root Service, pong stable: the root Service's key, ping as canary (A14); two destinations: their order, and stable = 100 minus all (A28); managed annotation not JSON: error (A10).
  - Rows the names promise and nothing executes: the stable or root Service is in no rule: ``ingress does not have service `x` in rules`` (A6, A7).
  - Rows nobody has: stickiness on and valid: `TargetGroupStickinessConfig` in the action (`alb.go:395-399`); stickiness on with 0 or 604801 seconds: the error reaches the caller (`:410-412`); `annotationPrefix`; ping stable; the entry of another Rollout in the managed annotation is kept.

- **G-A2, the patch of a header route on one Ingress** (A32, A33, A34; the content of A35).
  - Extract `alb.go:150-174` without the cache read: `headerRoutePatch(ingress, route) (patch, modified, err)`. `getTrafficForwardConditionString` and `getTrafficForwardActionString` give the two annotation values today.
  - Rows: one exact match: action with canary 100, the condition, two more keys in the managed list, a first path `/*`, `ImplementationSpecific`, port `use-annotation`, to the route's name (A32 with `exact`); two headers: two conditions (A33); one header twice: one condition with both values (A34); no match on an Ingress that has the route: the two annotations and the path go (A36, first half); no match and nothing there: not modified (`:175-178`, executed by nothing today).
  - Rows nobody has: the order of the paths follows `managedRoutes` (`SortHttpPaths`); stickiness (`alb.go:505-515`).

- **G-A3, the patch that removes the managed routes** (A36). Extract `alb.go:581-604`: `removeManagedRoutesPatch(ingress) (patch, modified, err)`. Rows: the route is there (A36, second half, on an Ingress whose route shares its rule with another path); it is not there: not modified (what A32–A35 show by a stale cache); no managed routes: nothing (A38).

- **G-A4, are the weights at AWS what was asked for** (A26, A27, A30, A31).
  - Split `VerifyWeightPerIngress` at its cache read (`alb.go:240`): the method reads the Ingresses, a function `verifyWeights(ingresses []*ingressutil.Ingress, desiredWeight, dests)` does the rest on `cfg.Status`, `r.aws` and the recorder. The AWS mock stays (`fakeAWSClient`); the events go into a list (F12).
  - Rows: A26's seven, A27's six, A30's three, A31's three, with the expected statuses written out, and the events (`LoadBalancerNotFound`, `TargetGroupVerified`, `TargetGroupUnverified`), which no test reads today.
  - Rows nobody has: no hostname yet (`:256-258`); an error from either AWS call, with its `TargetGroupVerifyError` event (`:265-268, 280-283`); verification off: the status is cleared (`:200-204`, e2e only); two hostnames on one Ingress, and several Ingresses with destinations, as they are found (B4).

- **G-N1, the desired canary Ingress** (N1–N14 as they are; N18). `canaryIngress(stable, name, weight)` exists. N18's row: a networking stable Ingress without the stable Service: the error and its text.
  - If the extensions path is given up: N1 has N14, N7 has N5, N9 has N8, N10 has N11 as networking twins; N2, N3, N4 and N13 have none and would move to networking values (N13's networking branch `nginx.go:142-145` is executed by nothing today).

- **G-N2, what to do with an existing canary Ingress** (N23; rows for N19, N20, N21). Extract `nginx.go:321-339`: `canaryPatch(canary, desired *ingressutil.Ingress) (patch []byte, modified bool, err error)`, with the owner check. Rows: as desired: not modified (N23); another weight: the weight only (N21, which N2 has for extensions); no owner, another owner: the error (N19, N20); the merge of annotations (N12); what happens to labels, as it is found (B8).

### Cluster groups

**What a component test of these two reconcilers needs** [read].
- Constructors: `alb.NewReconciler(cfg)` and `nginx.NewReconciler(cfg)`, exported, as they are. The exception is AWS: the mock is put into the unexported `r.aws` today. From `test/e2e` that takes an exported field of `alb.ReconcilerConfig` (or an argument). The variable `aws.NewClient` is process-wide and `rollout/service.go:172` reads it too, so replacing it in a parallel test binary that runs the controller is no way.
- A client: one `kubernetes.Interface` for the test's namespace. The harness has it as the unexported `fixtures.Common.kubeClient`: an accessor, or the helper lives in `test/fixtures`.
- The wrapper: `ingressutil.NewIngressWrapper(ingressutil.IngressModeNetworking, client, kubeinformers.NewSharedInformerFactoryWithOptions(client, 0, kubeinformers.WithNamespace(ns)))`, then `wrapper.Informer()`, `factory.Start(stop)`, `cache.WaitForCacheSync(stop, wrapper.HasSynced)`; stopped with the test.
- The cache is real. After each write the test waits until `wrapper.GetCached` returns the new resourceVersion before it calls again. The unit tests never do (F4).
- A recorder: a list, hand-written (F12), or `record.NewEventRecorder(client, three counters, a histogram, nil, false)` and the Events read back.
- Objects: Ingresses the API server takes (F9), without the class `alb` or `nginx`, or else with a stored Rollout of another instance (F11). For nginx a stored Rollout in any case, for its UID, created with another instance ID so that the e2e controller leaves it alone; `ControllerKind` `argoproj.io/v1alpha1`, `Rollout`.
- CRDs: the argoproj ones, which are there. No AWS and no ingress controller.
- Failing calls: the tests' own clients do not go through the fault transport (F11). Either the harness hands out a client that does, or the test brings about a real refusal.

None of the cluster groups below needs a CRD beyond the argoproj ones, AWS, or anything the CI cluster lacks.

**CP-ALB1, the ALB reconciler on real Ingresses** (A4, A5, A9; steps for A8, A12, A24, A32, A36). One test, or one per step.
1. A Rollout value that names two Ingresses, none of which exists: `SetWeight(10)` is NotFound; the namespace has no Ingress and the recorder no event.
2. Create Ingress `a` as `ingress()` builds it, with `path: /*` and `pathType: ImplementationSpecific` and without annotations; wait for the cache. `SetWeight(10)` for a Rollout naming `a`: nil; `a` has the action 10/90 and the managed annotation; one `PatchingALBIngress` event.
3. Wait for the cache. `SetWeight(10)` again: nil and `a`'s resourceVersion is unchanged.
4. Add Ingress `b` at 5 and name both. `SetWeight(10)`: by reading and by [probe P-B2] `b` stays at 5, because the call returns at `a` (B1). This step fails today if it asserts that `b` gets the weight; it is the place for a `KnownFailure`.
5. `SetHeaderRoute` with an exact match on `a`: the Ingress has the two annotations and the first path. Wait. Again: unchanged. `RemoveManagedRoutes`: both gone, the path gone. Wait. Again: unchanged.
6. Not for this test without the AWS seam: `VerifyWeight`. It would need the seam, `VerifyWeight: true`, and an `UpdateStatus` of the Ingress with a hostname. G-A4 shows the same without a cluster.
7. A failing patch: either a client through the fault transport and `Fault{Verb: "patch", Resource: "ingresses", Status: 500, Times: 1}`, or the object of A36, whose removal patch the API server refuses by itself (F9): the error is ``error patching alb ingress `…`: …`` and the Ingress is unchanged.
- Cannot show: anything about AWS; what the controller does with the error.
- Not tried. Whether step 4 behaves as read is in section 7.

**CP-N1, the nginx reconciler on real Ingresses** (N16, N25; steps for N17, N19–N21, N23).
- Create: a Rollout of another instance with `stableIngress: s`, read back for its UID; the two Services are not needed.
1. Before `s` exists: `SetWeight(10)` is ``error retrieving stableIngress `s` from cache: …``; nothing is created.
2. Create `s` (one rule, `pathType: Prefix`, the stable Service, class by `ingressClassName` or the annotation, a TLS entry, a label); wait. `SetWeight(10)`: the canary Ingress `<rollout>-s-canary` exists with the owner reference (UID, controller), `canary: "true"`, `canary-weight: "10"`, the class, the TLS entry, and the canary Service behind the path.
3. Wait. `SetWeight(10)` again: the canary Ingress's resourceVersion is unchanged.
4. `SetWeight(25)`: the weight is 25; a foreign annotation put on the canary Ingress before is still there; what became of a foreign label is asserted as it is decided (B8).
5. The cache is behind: a second wrapper whose informer factory lists with the field selector `metadata.name=s` (`kubeinformers.WithTweakListOptions`), so that it never holds the canary Ingress. `SetWeight(40)` through it: the create is answered AlreadyExists by the real API server, the Ingress is read and patched: weight 40, and still one canary Ingress. This is N25 without a reactor.
6. Delete the canary Ingress, create one of that name without owner (and one owned by something else): `SetWeight` is ``canary ingress `…` controlled by different object`` and the Ingress is unchanged.
- Cannot show: a create that fails for another reason (N24), without the fault transport.
- Not tried.

**SC-ALB1, a patch of the Ingress that fails is tried again** (A24, A25). Needs the controller in the test binary.
- Create: `header-routing/alb-header-route.yaml` without its header steps, or any canary Rollout with an ALB Ingress and a `setWeight` step followed by a pause; Healthy.
- Do: `fault := FailControllerCalls(Fault{Verb: "patch", Resource: "ingresses", Status: 500, Times: 1})`; update the Rollout.
- Assert: Paused at the step; the action has the step's weight; `fault.Hits() == 1`; `ControllerLog()` has `error patching alb ingress`.
- Second half, for A25, with `header-routing/alb-header-route-multi-ingress.yaml` and `Name:` the second Ingress, `Times: 3`: both Ingresses have the step's weight in the end. By reading this fails today (B1): once the cache has the first Ingress at the new weight, the retry returns there and the second keeps the old weight. Not tried.

**SC-ALB2, what a header route does to the Ingress** (rows of A32, A35, A36, A37). Assertions added to TestAlbHeaderRoute and TestAlbHeaderRouteMultiIngress, no new test:
- at the route's step: the annotation `alb.ingress.kubernetes.io/conditions.header-route` is `[{"field":"http-header","httpHeaderConfig":{"httpHeaderName":"Custom-Header","values":["Mozilla*"]}}]`; the first path of the rule goes to `header-route` with port name `use-annotation`; the managed annotation lists the three keys;
- after the step without match: the condition and the path are gone and the managed annotation lists one key;
- optionally `PatchingALBIngress` among the Rollout's event reasons.

**SC-ALB3 (new coverage), an ALB Ingress that someone changed is put right, each of several** (B1; no unit test). As TestIngressRepairedByItsRollout, for ALB: a Rollout at rest with two Ingresses; patch the action of the second to another weight; it is put back. By reading the first Ingress is repaired and the second is not.

**SC-N1, an Ingress that has the canary Ingress's name and is not the Rollout's is left alone** (N19, N20).
- Create first: an Ingress named `<rollout>-<stable>-canary`, class nginx, without owner; in a second test owned (controller: true) by a ConfigMap. Then the Rollout of `nginxRollout()` (`ing:149`).
- Assert: the Ingress keeps its resourceVersion; `ControllerLog()` has `controlled by different object`.
- Then give the Ingress an owner reference to the Rollout: it gets `canary-weight: "0"` and the Rollout is Healthy.
- Cannot show by `ExpectNoControllerSyncErrors`: the pass fails by design. What the Rollout's status says meanwhile is in section 7.

**SC-N2, a canary Ingress that cannot be created is tried again** (N24; the unread branch of N25).
- `FailControllerCalls(Fault{Verb: "create", Resource: "ingresses", Status: 500, Times: 1})` before the Rollout of `nginxRollout()` is applied: `Hits() == 1`; the canary Ingress is there in the end with weight 0; the log has `error creating canary ingress`.
- The same with `Status: 409`: the controller gets AlreadyExists (F11), reads the Ingress, which is not there, and returns ``error retrieving canary ingress `…` from api`` (`nginx.go:313-316`, executed by nothing today); the next pass creates it.

**SC-N3, a Rollout with several stable Ingresses** (N17's second subtest; the second subtests of N21, N23). A manifest as `nginxRollout()` with `stableIngresses: [a, b]` and a `setWeight` step with a pause.
- Assert: two canary Ingresses with weight 0, each with the canary Service; at the step both have the step's weight; change the weight on the second by hand: it is put back.

**SC-N4, a weight that is not 0 on the canary Ingress** (N21). One assertion in TestCanarySetCanaryScale (`can:29`), which runs `functional/nginx-template.yaml` through `setWeight: 50` and looks at pod counts only: at the pause after that step the canary Ingress has `canary-weight: "50"`. Not tried; see section 7.

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **ALB: with several Ingresses, the first one that needs no change ends the call.**
   - `SetWeightPerIngress`, `SetHeaderRoutePerIngress` and `RemoveManagedRoutesPerIngress` `return nil` inside the loop when the patch is empty (`alb.go:115-118, 175-178, 605-608`) [read]. nginx `continue`s (`nginx.go:336-339`).
   - [probe P-B2]: two Ingresses, the first at 10 and the second at 5, `SetWeight(10)`: nil and no patch. The other way round: one patch.
   - [probe P-B1]: A9 and the second half of A35 read one Ingress only.
   - By reading, on a cluster: when the patch of the second Ingress fails after the first succeeded, or when someone changes the second, later passes return at the first and the second keeps a wrong weight until the desired weight changes. No e2e test has two ALB Ingresses in different states.
2. **ALB: an error from building the patch is dropped**: `if err != nil { return nil }` (`alb.go:112-114, 172-174, 602-604`) [read]; executed by no test and not by e2e [ran].
3. **ALB stickiness is written by nothing that is tested.** The block that puts `TargetGroupStickinessConfig` into the action (`alb.go:395-399`, and `511-515` for header routes) is executed by no test and not by e2e [ran]. A16 and A17 have the stickiness on the Ingress and not on the Rollout; A22 and A23 stop at the range check.
4. **ALB `VerifyWeight` counts.** It is verified when `numVerifiedWeights == len(ingresses)+len(additionalDestinations)` (`alb.go:314`) [read].
   - With two Ingresses and two destinations that is 4, where 6 target groups carry a weight to check. A31's "all correct" block has the destinations' target groups for the first Ingress only and gets `true` [ran].
   - With one Ingress that has two hostnames, both at the weight, the canary counts twice and the result is `false` [probe P-B2].
   - The stable target group's weight is not compared at all [read].
   - For several Ingresses `status.ALB` ends up as the last Ingress's [probe P-B1]; no test asserts it there.
5. **ALB: the event of a header route prints a pointer with `%d`** (`alb.go:180`): ``Updating Ingress `ingress` to headerRoute '&{%!d(string=header-route) [{%!d(string=Agent) 17899493619376}]}'`` [probe P-B1]. `go vet` reports the line as soon as it can see that `Eventf` is a printf wrapper (`probe/P-B1-vet-finding.log`). The same event is recorded when a route is removed.
6. **Ingress shapes the API server takes and the code dereferences** [probe P-B2, P-B3: 0 validation errors, then a nil pointer panic].
   - A path whose backend is a `resource`: ALB `SetWeight` panics when that path stands before the path of the stable Service (`HasRuleWithService`, `ingu:185`); nginx `SetWeight` panics wherever it stands (`buildCanaryIngress`, `nginx.go:109`).
   - A rule with a host and no `http`: nginx `SetWeight` panics (`nginx.go:108`); ALB `SetHeaderRoute` panics (by reading at `wrap:200`; `SortHttpPaths`, `wrap:249-252`, has the same dereference); ALB `SetWeight` does not.
   - By reading, the Rollout validation calls `HasRuleWithService` too (`validation_references.go:289`), so for the first shape the panic comes earlier in the pass. A panic in a pass is recovered and the Rollout tried again (`utils/controller/controller.go:168-175`); such a Rollout would not progress. Not tried on a cluster.
7. **ALB: an Ingress without any annotation and a Rollout with `managedRoutes`.** `RemoveManagedRoutes` and `SetHeaderRoute` with a match panic with `assignment to entry in nil map` [probe P-B4]; `SetWeight` does not, it has the nil check (`alb.go:413-415`). The controller calls `RemoveManagedRoutes` before `SetWeight` in a pass whenever the Rollout is fully promoted, aborted or has no available canary (`rollout/trafficrouting.go:199-248`) [read]. By reading, a new Rollout whose Ingress declares its class by `spec.ingressClassName` and has no annotation never gets its first weight. `kubectl apply` leaves an annotation of its own, which hides this. Not tried on a cluster.
8. **nginx: every patch removes the canary Ingress's labels and keeps its foreign annotations.** The patch is built with `WithLabels()` against a desired Ingress that has none (`nginx.go:329-330`) [read]: `{"metadata":{"annotations":{…},"labels":null}}` [probe P-B3]; a canary Ingress with a label and nothing else to change is patched for that alone. Annotations are merged first (`getDesiredAnnotations`). N22 executes it and checks the verb. Which of the two is meant I cannot say.
9. **nginx: the error for a stable Ingress without the stable Service names the wrong Ingress.** The message uses `nginx.stableIngress` (`nginx.go:64, 122`; `150, 208`), which is empty when `stableIngresses` is used: ``ingress `` has no rules using service stable-service backend`` [probe P-B1, P-B3]. The canary Ingresses of the Ingresses before it have been created by then.
10. **nginx: branches nothing executes** [ran]: a cache error other than NotFound (`nginx.go:283-287`); the read after AlreadyExists failing (`313-316`); the patch failing (`346-349`); `maxTrafficWeight` and the missing-Service error in the networking builder (`142-145`, `121-123`); `SetHeaderRoute` and `SetMirrorRoute`.
11. **ALB: branches nothing executes** [ran]: the root Service in no rule (`alb.go:102-104`); `SetHeaderRoute(nil)` (`133-135`); a header route with nothing to change (`175-178`); every error return of the header route and of the removal (`154-161, 183-186, 577-579, 591-593, 613-616`); in the verification: the cache read failing, no hostname, an empty hostname, both AWS errors (`241-243, 256-258, 261-262, 265-268, 280-283`); the constructor's error (`62-64`).
12. **Asserted by nothing in these files**, although executed: every event; the patch type; which Ingress a patch went to; the content of every ALB patch but one annotation in A28/A29; the content of the created canary Ingress in N17 and of the patch in N21/N22.

## 5. C. Tests that look wrong or vacuous

1. **Three tests never reach what they are named for** [probe P-B1; ran: `alb.go:102-104` executed by none, `107-109` by A10 only].
   - A6 puts its Ingress into the extensions indexer (`:260`) and reads through a networking wrapper.
   - A7 and A11 build Ingresses named `ingress` and `multi-ingress` for a Rollout that names `stable-ingress` and `multi-ingress`.
   - All three get NotFound and assert only that there is an error.
2. **Counts that are artefacts of a cache that never changes** (F4) [probe P-B2].
   - A32–A35: "no managed routes, no changes expected" after `SetHeaderRoute`. The Rollout does have a managed route. With the indexer refreshed from the fake, `RemoveManagedRoutes` sends a patch that takes the route out again.
   - A36, A37: the second patch (counts 2 and 4) is the first one again [probe P-B1]. With a refreshed cache the second call sends nothing.
   - On a cluster these second halves would turn round.
3. **A32 and A35 route by a header prefix**, which the Rollout validation refuses for ALB. The condition then has the value `""` [probe P-B1]. Nothing reads it.
4. **A16 and A17 are named for stickiness and have none on the Rollout.** They pass when the patch drops the stickiness from the action [probe P-B1].
5. **A26's last block asserts on the test's own helper.** `albStatus := *fakeClient.getAlbStatus("ingress")` and then three assertions on `albStatus` (`:1040-1043`); `status` is not looked at. The blocks it is there for (`alb.go:322-325, 334-337, 343-346`) are executed and asserted by nothing.
6. **The expected status is computed like the actual one** (F7): `getAlbStatus` splits the ARNs as the production code does.
7. **A26's block "at max weight, end of rollout" does not reach the end-of-rollout rule.** It sets `status.CurrentStepIndex = 2` on the status of the config (`:964`); `ShouldVerifyWeight` reads the Rollout's status, where the index is nil and the current step is the `setWeight` step [read `alb.go:206`, `utils/replicaset/canary.go:489-501`]. It shows that 100 against 100 is verified.
8. **Error texts are not compared.** `assert.Errorf(t, err, "…")` (A6, A7, A10, A11) and `assert.Error(t, err, "some error occurred")` (A24, A25) use the string as the failure message. The texts written there are not the ones that come back [probe P-B1]. N16, N19, N20 assert only non-nil.
9. **A22 and A23 start with an assertion that cannot fail**: `assert.NotNilf(t, forwardAction, …)` on a string.
10. **Duplicates** [ran]: A2 of A1, A39 of A38, A17 of A19 and A16 of A18 execute identical sets of blocks; A5 those of A4 but for the `ingresses` branch. In N1–N4 and N10–N14 the second subtest runs the same computation for a second name. In N19 and N20 both subtests stop at the same Ingress.
11. **A28 and A29 unmarshal a networking patch into `extensionsv1beta1.Ingress`** (`:1312, :1361`). It works because only annotations are read.
12. **H1 never has ping as the stable Service**: `status.canary.stablePingPong` is empty in all its cases, so `service_helper.go:22` is not executed [ran: 6 of 7 statements].
13. **The objects are not objects a cluster would hold** (F9): every Ingress of alb_test.go and every networking Ingress of nginx_test.go is refused by the API server; 9 of the 10 nginx tests that call `SetWeight` use an API that is gone.
14. **`checkIngressBackendService` checks one path** (F5): it returns inside the loops.

## 6. Tally (65 tests, by the disposition named first)

| File | Tests | PURE (is) | PURE (functions exist, or after extraction) | SCENARIO | COMPONENT | COVERED | DROP |
|---|---|---|---|---|---|---|---|
| alb_test.go | 39 | 5 (A3, A20–A23) | 17 (A1, A6, A8, A10, A12, A16, A18, A26, A27, A28, A30–A34, A36, A38) | 2 (A24, A25) | 3 (A4, A5, A9) | 7 (A13, A14, A15, A19, A29, A35, A37) | 5 (A2, A7, A11, A17, A39) |
| nginx_test.go | 25 | 14 (N1–N14) | 3 (N15, N18, N23) | 4 (N17, N19, N20, N24) | 2 (N16, N25) | 2 (N21, N22) | 0 |
| service_helper_test.go | 1 | 1 (H1) | 0 | 0 | 0 | 0 | 0 |
| Total | 65 | 20 | 20 | 6 | 5 | 9 | 5 |

Of the 20 in the fourth column: nothing to extract, only unused set-up to delete: A1, A38, N15; the function exists and takes values: A10, A28, A33, A34, N18; after extraction: A6, A8, A12, A16, A18, A32, A36 (G-A1 to G-A3), A26, A27, A30, A31 (G-A4), N23 (G-N2).

**Fake Kubernetes today.** 45 tests stand on one: 34 of alb_test.go (all but A3 and A20–A23) and 11 of nginx_test.go (N15–N25). 20 do not and are kept as they are: A3, A20, A21, A22, A23; N1–N14; H1. Of those, N1–N4, N7, N9, N10 and N13 are about the extensions path only (F3).

**Pure groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| G-A0 | A1, A38, N15 | 3 |
| G-A1 | A6, A8, A10, A12, A16, A18, A28 (rows also for A7, A11, A13–A15, A19, A29) | 7 |
| G-A2 | A32, A33, A34 (row for A35) | 3 |
| G-A3 | A36 (rows for A37, A38) | 1 |
| G-A4 | A26, A27, A30, A31 | 4 |
| G-N1 | N18 (N1–N14 are there already) | 1 |
| G-N2 | N23 (rows for N19–N21) | 1 |
| as they are | A3, A20–A23, N1–N14, H1 | 20 |

**Cluster groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| CP-ALB1 | A4, A5, A9 (steps also for A8, A12, A24, A32, A36) | 3 |
| CP-N1 | N16, N25 (steps also for N17, N19–N21, N23) | 2 |
| SC-ALB1 | A24, A25 | 2 |
| SC-N1 | N19, N20 | 2 |
| SC-N2 | N24 (a branch of N25) | 1 |
| SC-N3 | N17 (second subtests of N21, N23) | 1 |
| SC-ALB2, SC-N4 | assertions in existing tests, for A32, A35–A37 and N21 | 0 |
| SC-ALB3 | new coverage, for B1 | 0 |

If no component test is written: A4, A5 and N16 become DROP (F10), A9 becomes a row of G-A1 with B1 left to SC-ALB3, and N25 keeps only what SC-N2 shows with a 409.

## 7. Not determined

- **Anything on a cluster.** No scenario or component test above was run. In particular: whether B1 shows as read (it depends on the cache having the first Ingress's new state before the retry); whether the panics of B6 and B7 are reached as read; the durations of every wait.
- **Which Ingress APIs 1.35 to 1.37 serve.** The source in the module cache is 1.34.5. For the later versions F3 is general knowledge.
- **Whether the CI cluster changes an Ingress on create.** The admission plugin `DefaultIngressClass` is on by default in 1.34 (`pkg/kubeapiserver/options/plugins.go`); if the k3s of CI has a default IngressClass, an Ingress created without a class gets `spec.ingressClassName`. I did not look at how CI starts k3s. `OwnerReferencesPermissionEnforcement`, which would refuse an owner of a kind the server does not know, is off by default there; whether CI turns it on I did not look at.
- **Whether a store in memory behind the reconcilers' `IngressWrapper` counts as pure** (F12). It is what `ingress/` got in Phase 4. With it, nearly every test of the two files could stay as it is, loops and error injection included, on no fake clientset. I kept to the five dispositions of the brief and did not count on it.
- **Whether the extensions/v1beta1 path is to be kept.** 8 pure tests are about it alone, and 9 of the 10 `SetWeight` tests of nginx run through it. It cannot run on a supported cluster (F3). That is a decision about the product, not about the tests.
- **What a user sees while the nginx reconciler keeps failing** (SC-N1). A traffic routing error ends the canary pass without a status write (`rollout/stages.go:169-173`); what phase and conditions the Rollout has then I did not work out.
- **Which weight the canary Ingress has in TestCanarySetCanaryScale after `setWeight: 50`** (SC-N4). That test sets the canary's size apart from the weight, and the controller holds a weight back while the canary has too few available pods (`rollout/trafficrouting.go:248-262`); I did not work out which applies there.
- **A component test of `VerifyWeight`.** I named what it needs (the AWS seam, a status update of the Ingress, `VerifyWeight: true`) and suggest G-A4 instead; I did not design it.
- **Whether B4, B8 and the missing stable check in the verification are meant.** The code and the tests are consistent with either reading.
- **Which e2e test executes which block.** The profile is of a whole run. "Existing e2e" is from reading the tests and their manifests; "in e2e" and [gap] are from the profile.
- **The 16 tests of `utils/ingress/wrapper_test.go` and the rest of `utils/`** are not my files. One line there uses a fake clientset; I looked at that package only for its cover profile.
