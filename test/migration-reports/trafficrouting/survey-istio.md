<!--
Written by a separate agent, from the tests and the code at `29c30c96`,
before any replacement was written. It is one of five surveys for the
fifth step of the test migration, this one of the unit tests of `rollout/trafficrouting/istio` (85 tests);
the others are `test/migration-reports/trafficrouting/survey-alb-nginx.md`, `test/migration-reports/trafficrouting/survey-small-routers.md`, `test/migration-reports/rollout/survey-fixture-tests.md`, `test/migration-reports/kubectl-plugin/survey.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: `rollout/trafficrouting/istio/` unit tests, agent a

Facts and a suggestion per test, from the tests and the code at `29c30c96`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `a-work` is clean again (`git status --short` prints nothing). Both files are done completely: 85 tests, a row each.

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test ./rollout/trafficrouting/istio/ -count=1 -v` (85 tests and 14 subtests pass, 13.5 s), in what `percover` recorded (85 tests run one by one, 0 failed on their own, 549 blocks / 861 statements executed of the 674 / 994 of the package), or in a grep or script whose output is among the files below. "Only this test" means that, of the 85 tests, only this one executes the block.
- **[probe]**: seen in a throwaway change or test in my worktree, removed again.
  - P-A1: `testutil.NewFakeDynamicClient` given a reactor that writes down every action, the object of every update, and the test that asked.
  - P-A2: `getVirtualService` made to return a deep copy of the lister's object; then each of the 85 tests run on its own.
  - P-A3 … P-A10: probe tests (`zz_probe_a_test.go`): the lister's object after a failed update; the abort flag in `UpdateHash`; `RemoveManagedRoutes` with nothing to remove; one named route with a managed route; an experiment subset without labels; the errors and events behind loose assertions; `TestUpdateHashReadyReplicaSets` with an unavailable ReplicaSet; `GetReferencedVirtualServices` through the lister.
  - P-A11: what can be called on a `Reconciler` that has no client, lister or recorder.
  - P-A12: `RemoveManagedRoutes` over two VirtualServices, the first without `http`.
- **[gap]**: a unit test executes the block and the e2e profile `…/runs/full-final-2/coverage/e2e-1.37.cover.txt` does not. The profile has an entry for all 674 blocks of the package, so the coordinates match; it covers 464 of them (752 statements). 111 unit-executed blocks (137 statements) are not covered by it. 125 blocks (133 statements) are executed by no unit test; 26 of those (28 statements) are in the e2e profile.

**CRD check [ran].** `tools/crdcheck.py` applies the v1alpha3 schema of `test/e2e/crds/istio.yaml` (types, `required`, `enum`, `oneOf`/`anyOf`/`not`, int32 range) to the 44 Istio objects written as YAML in the two test files and to the 59 objects the tests send in an update (from P-A1), and lists fields outside the schema, which an API server drops. It is a script, not the API server. The two CRDs serve v1alpha3 (stored) and v1beta1, have a `status` subresource, no CEL rules, no defaults and nothing `required` outside `oneOf` blocks.

**Files I left behind**, all under `<scratch>/phase5-survey/a-out/`:
- `survey.md` (this text)
- `istio.percover.json`, `percover.log`, `unit.cover.txt`, `unit-run.log`
- `tests.json`, `classify.json`, `cov-all.txt`, `cov-gap.txt`, `cov-unexec.txt`, `crdcheck-inputs.txt`
- `tools/`: `tests.py`, `classify.py`, `cov.py`, `crd.py`, `crdcheck.py`, `actions.py`
- `probe/`: `P-A1-patch.py`, `P-A1-util.go.diff`, `P-A1-actions.jsonl`, `P-A1-summary.txt`, `P-A2-istio.go.diff`, `P-A2-each.txt`, `P-A2-run.log`, `P-A3-A10-lines.txt`, `P-A3-A10-run.log`, `P-A11-lines.txt`, `P-A12-lines.txt`, and the probe tests as `zz_probe_a_test.go.txt`, `zz_probe_a2_test.go.txt`, `zz_probe_a3_test.go.txt`

**Abbreviations.**
- Production files: `i:` = `rollout/trafficrouting/istio/istio.go`, `c:` = `rollout/trafficrouting/istio/controller.go`.
- e2e files: `ist` = `test/e2e/istio_test.go`, `hdr` = `header_route_test.go`, `mir` = `mirror_route_test.go`, `flt` = `controller_faults_test.go`, `rc` = `rollout_controller_test.go`.
- VS = VirtualService, DR = DestinationRule.

**Columns.** How: R = return value or field, A = list of API calls ("absence" when the point is that there is none), P = content of a created or updated object, Q = enqueue, none. No test of these files reads an event or printed output [ran: grep]. Body lines = from the `func` line to its closing brace [ran: `tools/tests.py`]. "PURE (is)" = uses no clientset, informer, lister or fake today.

## Numbers

| File | Top-level tests | Subtests [ran] | Stands on [ran: `tools/classify.py`] |
|---|---|---|---|
| controller_test.go | 4 | 2 | `NewFakeIstioController`: argoproj fake + dynamic fake (4) |
| istio_test.go | 81 | 12 | dynamic fake (62: 48 with both listers, 3 with the DR lister only, 11 without listers); a `Reconciler` literal without client (11); nothing (8) |
| Total | 85 | 14 | 66 use a fake Kubernetes, 19 do not |

Statements of the package: `istio.go` 866 (unit 778, e2e 649, either 783); `controller.go` 128 (unit 83, e2e 103, either 106) [ran].

## 1. Facts about the test set-up

1. **`testutil.NewFakeDynamicClient`** (`test/util/util.go:39-60`): `dynamicfake` with list kinds for VS, DR and six other resources. It stores what it is given. It has no schema, drops no field, keeps Go number types as the code put them (`int64` from `routeDestination`, `float64` from YAML), and does not compare `resourceVersion`: an update never conflicts [read].
2. **`record.NewFakeEventRecorder()`** is passed to every `NewReconciler` call (62 tests). It is a real recorder on `k8sfake.NewSimpleClientset()` (`utils/record/record.go:173-213`). No test reads `Events()` [ran: grep].
3. **`getIstioListers`** (`istio_test.go:36-49`) starts a dynamic informer factory on the fake, waits for the first sync and **closes the stop channel**. The listers it returns are a snapshot: nothing the test or the reconciler writes later reaches them [read].
   - Tests that write and then call the reconciler again nevertheless see the earlier write, because `SetHeaderRoute`, `SetMirrorRoute` and `RemoveManagedRoutes` change the lister's object in place before they send it (B1).
   - With the object copied first, I5, I57, I60 and I62 fail; I64 and the second half of I3 still pass but no longer test what they say [probe P-A2].
   - `client.ClearActions()` after `getIstioListers` hides the informers' `list`/`watch`. Tests without listers do not clear and count the reconciler's `get`.
4. **Three ways the reconciler is built.**
   - `NewReconciler(ro, client, recorder, vsvcLister, druleLister, replicaSets)`: reads through the listers, writes through the client (48 tests).
   - The same with `nil` listers: every read is a `get` on the client (11 tests; 3 more pass only the DR lister).
   - `&Reconciler{rollout: ro}`: no client at all; only `reconcileVirtualService` is called (11 tests).
5. **Five tests build a fake they never use**: I2, I18, I19, I36, I69 ask nothing of the client or the listers [probe P-A1: no action recorded for them; ran: their function lists].
6. **`NewFakeIstioController`** (`controller_test.go:25-54`): an argoproj fake, a dynamic fake, informer factories with resync 0 that are **never started** (only C4 starts two informers), and `EnqueueRollout` as an empty function. C3 puts the DR into the indexer by hand and replaces `EnqueueRollout` with a flag.
   - Because the VS informer has not synced, C1 and C2 read through the dynamic client (c:209-211), not through the lister a running controller uses (c:207-209, e2e profile only) [ran]. The error text is the same either way [probe P-A10].
7. **Reactors**: two tests. I80 fails every `get` with "boom"; I81 fails every `update`.
8. **What the tests feed.** All objects are in namespace `default`; the Rollout is called `rollout`. Of the 44 YAML objects, the CRD schema refuses 5, all on purpose: `tls: [invalid]` (I23), `tcp: [invalid]` (I24), `http: [not-a-route]` (I76, I79), `http: invalid` (I78). The other 39 are accepted and nothing in them is outside the schema. All 59 objects the tests write are accepted and nothing in them would be dropped [ran: crdcheck].
9. **Production constructors** [read].
   - `NewReconciler(r *v1alpha1.Rollout, client dynamic.Interface, recorder record.EventRecorder, virtualServiceLister, destinationRuleLister dynamiclister.Lister, replicaSets []*appsv1.ReplicaSet)` (i:41). The rollout controller passes its listers once the VS informer has synced and `nil, nil` before that (`rollout/trafficrouting.go:47-51`). The Rollout and the ReplicaSets are only read from memory; the recorder gets the Rollout as the object of its events.
   - `NewIstioController(IstioControllerConfig{ArgoprojClientSet, DynamicClientSet, EnqueueRollout func(any), RolloutsInformer, VirtualServiceInformer, DestinationRuleInformer})` (c:60). It adds two indexes to the Rollout informer (a failure there ends the process through `util.CheckErr`) and event handlers to the two Istio informers.
   - `record.EventRecorder` is three methods (`utils/record/record.go:66-70`); one written by hand needs no Kubernetes.
10. **Callable today without a client** [probe P-A11].
    - Plain functions: `ValidateHTTPRoutes`, `ValidateTlsRoutes`, `ValidateTcpRoutes`, `validateVirtualServiceRouteDestinations`, `getHttpRouteIndexesToPatch`, `patchVirtualService`, `GetHttpRoutesI` and its siblings.
    - On `&Reconciler{rollout: ro}`: `reconcileVirtualService`, `orderRoutes`, `shouldDelayDestinationRuleUpdate`, `Type`; and, when the Rollout has no `destinationRule`, `reconcileVirtualServiceHeaderRoutes` and `reconcileVirtualServiceMirrorRoutes`.
    - With a logger added: an `UpdateHash` that delays (it returns before the client is touched).
    - Not: `RemoveManagedRoutes`, the header and mirror methods with a `destinationRule`, any `UpdateHash` that goes on (nil pointer).
11. **What the controller in this package does that a cluster test could see** [read].
    - A VS is added, changed or deleted: every Rollout in the controller's cache that names it is enqueued (c:87-98, 167-181). On a cluster: a weight changed by hand is put back.
    - A DR is added, changed or deleted, or a Rollout that named one is changed or deleted (`rollout/controller.go:272-273, 292-293`): the DR is synced (c:233-297). No managed-by annotation: left alone. The Rollout named in the annotation is gone or no longer names the rule: annotation and hash labels are removed with an update. Otherwise the Rollout is enqueued, so a label removed by hand is put back.
    - The Rollout is read for this with a GET through the clientset (c:254), not from the informer: a Rollout of another instance ID is found too.
    - `GetReferencedVirtualServices` (c:183-225): a VS that is missing becomes the Rollout's `InvalidSpec` condition (`rollout/controller.go:623-656, 702-705`).
    - `Run` (c:118-157): when the cluster has no Istio it looks again every 10 minutes and starts the informers itself once it is there. With the CRDs installed before the controller starts, as in CI, this branch cannot be reached.
12. **The harness** [read].
    - Every Istio e2e test skips unless `IstioEnabled`, a list of VirtualServices that succeeds (`test/fixtures/shared.go:87`). CI installs `test/e2e/crds` (`.github/workflows/testing.yaml:305-309`).
    - A `Fault` reaches the controller's Istio calls: its dynamic client is built from the wrapped config (`test/fixtures/controller.go:128-129`; flt:54-59 fails `update destinationrules`).
    - The controller reads VS and DR from informers that are not filtered by instance ID (`controller/options.go:244`); its Rollout informer is (`:211-233`). `ApplyManifestsOfAnotherInstance` (`test/fixtures/common.go:560`) creates a Rollout the controller does not reconcile.
    - The tests' own dynamic client is an unexported field (`common.go:64`); `GetVirtualService` and `GetDestinationRule` take the name from the test's Rollout (`:710, :760`) and know one VS only. The in-process controller uses v1alpha3 and a resync of 15 minutes (`controller/options.go:134-137`).
13. **No e2e manifest has** `virtualServices` (a list), a TCP route, `additionalSubsetNames`, a header or mirror route together with a `destinationRule`, a destination with a port, or a route with fields other than `name`, `route` and `match` [ran: a script over the 14 VirtualServices and their Rollouts under `test/e2e`].

## 2. One row per test

### `rollout/trafficrouting/istio/controller_test.go` (4)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| C1 | :56 TestGetReferencedVirtualServices (24; 1) | A Rollout that names a VS which is not there gets a field error: path `spec.strategy.canary.trafficRouting.istio.virtualService.name`, the name as the invalid value, the API's not-found text. | R (exact text) | nothing (fact 6: here the read is a GET) | GetReferencedVirtualServices (c:183-224); c:197-200 only this test | executed, not asserted: c:213-215 is in the e2e profile. TestRolloutInvalidSpec (rc:211) has rows for a missing Service, AnalysisTemplate and ALB Ingress and none for a VS | SCENARIO SC-I1: a row in an existing test |
| C2 | :101 TestGetReferencedMultipleVirtualServices (27; 1) | With `virtualServices` of two, the first there and the second not: the error names the second, with the path `…istio.virtualServices.name`. | R (exact text) | as C1 | c:194-197 only this test [gap]; c:216, c:220 only this test | no (fact 13) | SCENARIO SC-I1 |
| C3 | :129 TestSyncDestinationRule (105; three blocks, no subtests) | A DR with the managed-by annotation: (1) while its Rollout still names it, nothing is written and the Rollout is enqueued; (2) when the Rollout no longer names it, one update and no enqueue; (3) when the Rollout does not exist, the same. What the update contains is not read. | A, Q (a flag) | nothing | syncDestinationRule (c:233-296), getManagingRolloutName: 21 blocks only this test, all in the e2e profile. Its error branches c:256-258 and c:271-273 are executed by no test; the not-managed branch c:246-249 and the failed update c:285-287 by the e2e run only | (2) TestIstioSubsetSplit (ist:172): after `trafficRouting: null` the annotation and both subsets' hash labels are gone (:222-239). (3) TestIstioDestinationRuleCleanupConflict (flt:28): the Rollout is deleted, two updates are made to conflict, the rule ends without annotation and labels, `Hits() == 2`. (1) no | COVERED for (2) and (3); SCENARIO SC-I2 for (1) |
| C4 | :235 TestRun (14) | `Run` returns once its context is cancelled. 1.0 s. No assertion. | none | nothing | Run (c:118-121, 136-156 only this test; all in the e2e profile). The wait-for-Istio branch c:121-135 is executed by no test | every e2e run on a cluster with the Istio CRDs runs these blocks, and the harness fails a run whose manager does not start or does not stop cleanly (`test/fixtures/controller.go:188-248`) | DROP. This is the run `test/migration-ledger.yaml:621-626` asks to keep; the e2e run is that run |

### `rollout/trafficrouting/istio/istio_test.go` (81)

**:834 – :1164**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I1 | :834 TestHttpReconcileWeightsBaseCase (23) | Of two named HTTP routes, the one the Rollout names gets canary 10 / stable 90 and the other stays 0/100; also on a VS that has a TLS route too. | R | nothing | reconcileVirtualService, processRoutes, patchVirtualService; no block of its own | TestIstioHostSplit (ist:25): 90/10 on the one named route (:70-71). A second route left alone: no | PURE (is), G-I1 |
| I2 | :858 TestHttpReconcileMultipleDestRule (60) | By subset, with `additionalSubsetNames`: the destination of an additional subset keeps its 20, stable gets 100 − 10 − 20 = 70, canary 10. The client, listers and two DRs it builds are not read (fact 5). | R | nothing | generateVirtualServicePatches (i:161-165 only this test: the only unit test that sets weights by subset), processRoutes (i:234-240, 261-263 only this test [gap]) | no (fact 13) | PURE: `reconcileVirtualService` exists; without the unused set-up. G-I1 |
| I3 | :919 TestHttpReconcileHeaderRouteHostBased (55) | `SetHeaderRoute` with a match puts a route of that name first, with one destination, the canary Service at 100; `primary` and `secondary` follow unchanged. Without a match the route is taken away. | P (read back) | nothing | reconcileVirtualServiceHeaderRoutes (i:826-832 only this test: the removal), createHeaderRoute, orderRoutes | TestIstioHostHeaderRoute (hdr:26): `set-header-1` first with canary 100, the primary at 80/20 behind it (:45-48); after the step without a match the primary is first again (:62-63) | PURE: the two methods are callable on a literal (fact 10). G-I3. The plumbing is COVERED |
| I4 | :975 TestHttpReconcileHeaderRouteSubsetBased (59) | With a `destinationRule` in the Rollout, the header route's destination is the DR's `spec.host` with the canary subset. | P | nothing | i:818-820, 822-824, 969-971 only this test [gap]; getDestinationRuleHost i:892-899 [gap] | no (fact 13) | PURE after extraction (the host as an input), G-I3; the read of the host is a row of CP-I1 |
| I5 | :1035 TestHttpReconcileHeaderRouteWithExtra (94) | The header route takes the port (8443) of the primary route's first destination; `retries` and `corsPolicy` of the other routes are still there after `SetHeaderRoute` and after `RemoveManagedRoutes`. | P | nothing. The two port assertions compare Go types of the fake's store (C10). Fails when the lister's object is copied [probe P-A2] | routeDestination (i:966-968), getVirtualServiceCanaryPort (i:1574-1576): only this test [gap] | no (fact 13) | PURE after extraction, G-I3 and G-I4; a row of CP-I1 for the round trip through an API server |
| I6 | :1130 TestReconcileUpdateHeader (7; helper :1138, 27) | `SetHeaderRoute` makes exactly one API call, an update. The object is not read. | A | nothing | SetHeaderRoute; no block of its own | TestIstioHostHeaderRoute shows the route written | COVERED |

**:1166 – :1803**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I7 | :1166 TestTlsReconcileWeightsBaseCase (29) | The TLS route for port 3000 gets 30/70, the one for 3001 stays; on a TLS-only and a mixed VS. | R | nothing | searchTlsRoute, ValidateTlsRoutes | TestIstioHostSplitOnlyTls (ist:108) and TestIstioHostSplit: one TLS route, chosen by port and SNI host, 90/10 (:142-143, :73-74). A second TLS route left alone: no | PURE (is), G-I1 |
| I8 | :1196 TestTlsSniReconcileWeightsBaseCase (27) | A TLS route is chosen by SNI hosts alone: the hosts of all its match blocks together have to be the Rollout's list. | R | nothing | searchTlsRoute | no | PURE (is), G-I1 |
| I9 | :1224 TestTlsPortAndSniReconcileWeightsBaseCase (28) | …chosen by port and SNI hosts together. | R | nothing | searchTlsRoute | as I7 | PURE (is), G-I1 |
| I10 | :1253 TestTcpReconcileWeightsBaseCase (29) | The TCP route for port 3000 gets 30/70, the other stays; TCP-only and mixed. | R | nothing | searchTcpRoute, getTcpRouteIndexesToPatch, ValidateTcpRoutes, GetTcpRoutes: the whole TCP path is [gap] | no (fact 13) | PURE (is), G-I1 |
| I11 | :1283 TestReconcileWeightsBaseCase (44) | HTTP, TLS and TCP routes of one VS are set to 20/80 in one pass, each chosen by its own selector; the others stay. | R | nothing | as I1, I7, I10 | partly: HTTP with TLS in TestIstioHostSplit | PURE (is), G-I1 |
| I12 | :1328 TestReconcileWeightsPingPongBaseCase (50) | With ping-pong and `stablePingPong: ping`, ping is the stable side (80) and pong the canary (20), for HTTP, TLS and TCP. | R | nothing | GetStableAndCanaryServices | TestIstioPingPongUpdate (ist:499): 100/0, 75/25, 0/100, 25/75, 100/0 over two updates, HTTP only | PURE (is), G-I1 |
| I13 | :1379 TestReconcileUpdateVirtualService (4; helper :1406, 13) | `SetWeight(10)` through listers makes exactly one call, an update. The object is not read. | A | nothing | SetWeight; no block of its own | TestIstioHostSplit shows the weights written | PURE: `reconcileVirtualService` returns `modified == true`, which the base-case tests throw away. G-I1 |
| I14 | :1384 TestTlsReconcileUpdateVirtualService (10) | The same for a TLS route. | A | nothing | as I13 | TestIstioHostSplitOnlyTls | PURE, G-I1 |
| I15 | :1395 TestTcpReconcileUpdateVirtualService (10) | The same for a TCP route. | A | nothing | as I13 | no | PURE, G-I1 |
| I16 | :1420 TestReconcileNoChanges (10) | `SetWeight(0)` on a VS already at 100/0, without listers: one `get` and no update. | A (absence of an update) | nothing | SetWeight (i:768-770), getVirtualService (i:799-801 [gap]: the GET) | no test asserts that an unchanged VS is not written | PURE: `modified == false`, G-I1; the absence of a write is a row of CP-I1 |
| I17 | :1431 TestReconcileVirtualServiceExperimentStep (32) | With an extra (experiment) destination, with its weight changed, and without it again: each time a `get` and an update. Contents not read. | A | nothing | processRoutes (i:258-261 only this test: the weight of an extra destination that is already there) | TestIstioHostSplitExperimentStep (ist:370): 70/10/20 with the experiment's Service as third destination (:397-406); after promotion 100/0 on the first two, the number of destinations is not read | PURE: three rows chained on one object, G-I1 |
| I18 | :1464 TestHostSplitExperimentStep (27) | An extra destination of 20 is appended and stable becomes 70. The half called "delete" starts again from the original object, which never had the destination (C9). The client is not used (fact 5). | R | nothing | as I17 | as I17 | PURE: function exists, G-I1 |
| I19 | :1497 TestHostSplitExperimentStepMultipleServicesRemoved (34) | Two extra destinations (50/10/20/20) are both removed when no longer asked for, leaving stable 90 and canary 10. Client not used. | R | nothing | patchVirtualService (i:104-106 only this test [gap]: two deletions sorted from the highest index down) | no (one experiment template in e2e) | PURE: function exists, G-I1 |
| I20 | :1532 TestTlsReconcileNoChanges (16) | As I16 for a TLS route. | A (absence) | nothing | as I16 | no | PURE, G-I1; CP-I1 row |
| I21 | :1549 TestTcpReconcileNoChanges (16) | As I16 for a TCP route. | A (absence) | nothing | as I16 | no | PURE, G-I1; CP-I1 row |
| I22 | :1566 TestHttpReconcileInvalidVsvc (12) | Some error. It is `HTTP Route 'primary' is not found…` [probe P-A8]: the VS has one unnamed route and the Rollout asks for `primary` (C5). | R (any error) | nothing | ValidateHTTPRoutes (i:1130-1132 [gap], shared) | no | PURE (is) |
| I23 | :1579 TestTlsReconcileInvalidVsvc (18) | `tls: [invalid]` is an error (`json: cannot unmarshal string…` [probe P-A8]); the text is not read. | R (any error) | an object the CRD refuses (fact 8) | reconcileVirtualService (i:331-333), GetTlsRoutes (i:721-723): only this test [gap] | — | PURE (is) |
| I24 | :1598 TestTcpReconcileInvalidVsvc (18) | The same for `tcp: [invalid]`. | R (any error) | an object the CRD refuses | i:344-346, i:736-738 only this test [gap] | — | PURE (is) |
| I25 | :1617 TestReconcileInvalidValidation (10) | `SetWeight` returns `HTTP Route 'route-not-found' is not found in the defined Virtual Service.` | R (exact text) | nothing | reconcileVirtualService (i:321-323 [gap], shared), ValidateHTTPRoutes | no. In a running controller the same text reaches the Rollout as `InvalidSpec` through `ValidateVirtualService` (`pkg/apis/rollouts/validation/validation_references.go:414-417`) before a reconciler is built [read] | PURE: the error of `reconcileVirtualService`, which is I38's. G-I1. Optional row of SC-I1 |
| I26 | :1628 TestTlsReconcileInvalidValidation (16) | …`No matching TLS routes found in the defined Virtual Service.` | R (exact text) | nothing | i:1034-1036, 1167-1169 [gap], shared with I39; i:334-336 [gap], shared with I30 | no | PURE, G-I1 |
| I27 | :1645 TestTcpReconcileInvalidValidation (16) | …`No matching TCP routes found in the defined Virtual Service.` | R (exact text) | nothing | i:1091-1093, 1188-1190 [gap], shared with I40; i:347-349 [gap], shared with I31 | no | PURE, G-I1 |
| I28 | :1662 TestReconcileVirtualServiceNotFound (10) | `SetWeight` for a VS that is not there returns NotFound. The Warning event `VirtualServiceNotFound` it also records [probe P-A8] is not read. | R | nothing | SetWeight (i:761-763), getVirtualService (i:802-806): [gap], shared | no. In a running controller the missing VS is the InvalidSpec of C1, which comes first [read] | COMPONENT CP-I1 |
| I29 | :1674 TestReconcileAmbiguousRoutes (10) | Two HTTP routes and none named in the Rollout: `spec.http[] should be set in VirtualService and it must have exactly one route when omitting …virtualService.routes`. | R (exact text) | nothing | ValidateHTTPRoutes (i:1156-1158 [gap], shared with I55) | no | PURE, G-I1 |
| I30 | :1685 TestTlsReconcileAmbiguousRoutes (10) | The same for two TLS routes (`…tlsRoutes`). | R (exact text) | nothing | ValidateTlsRoutes (i:1177-1179 only this test [gap]) | no | PURE, G-I1 |
| I31 | :1696 TestTcpReconcileAmbiguousRoutes (10) | The same for two TCP routes (`…tcpRoutes`). | R (exact text) | nothing | ValidateTcpRoutes (i:1198-1200 only this test [gap]) | no | PURE, G-I1 |
| I32 | :1708 TestHttpReconcileInferredSingleRoute (16) | With one unnamed HTTP route and none named in the Rollout, `SetWeight(10)` makes one update and the stored route has 90/10. | A, P | nothing | getHttpRouteIndexesToPatch (i:989-991) | TestIstioSubsetSplitSingleRoute (ist:243): one unnamed route, by subset, 90/10 (:267-268) | PURE, G-I1; COVERED for HTTP |
| I33 | :1725 TestTlsReconcileInferredSingleRoute (16) | The same for one TLS route and no `tlsRoutes`. | A, P | nothing | getTlsRouteIndexesToPatch (i:1023-1025) | no (the TLS e2e names port and SNI host) | PURE, G-I1 |
| I34 | :1742 TestTcpReconcileInferredSingleRoute (16) | The same for one TCP route. | A, P | nothing | getTcpRouteIndexesToPatch (i:1080-1082) | no | PURE, G-I1 |
| I35 | :1759 TestReconcileInferredSingleRoute (38) | The same for one route of each kind in one VS: one update, all three at 90/10. | A, P | nothing | as I32–I34 | no | PURE, G-I1 |
| I36 | :1798 TestType (6) | `Type()` is "Istio". The client is not used. | R | nothing | Type (i:744-746 only this test; in the e2e profile) | — | PURE: on a literal; or DROP |

**:1805 – :2116**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I37 | :1805 TestInvalidPatches (40) | `patchVirtualService` returns an error when a route is not a map, its `route` not a list, or a destination not a map. The texts are passed as failure messages and not compared (C6); they are `Invalid casting: field 'http[]' is not of type 'map[string]interface'` and so on [probe P-A8]. | R (any error) | nothing (values no VS the CRD accepts can hold) | patchVirtualService (i:119-121, 123-125, 128-130 only this test [gap]) | — | PURE (is), G-I2 |
| I38 | :1846 TestValidateHTTPRoutes (43) | A named route with a stable and a canary destination is valid; a name that is not there is `HTTP Route 'not-found-route' is not found…`. | R | nothing | ValidateHTTPRoutes | — | PURE (is), G-I2 |
| I39 | :1890 TestValidateTLSRoutes (64) | A TLS route found by port is valid; no route for the port is `No matching TLS routes…`. | R | nothing | ValidateTlsRoutes, searchTlsRoute | — | PURE (is), G-I2 |
| I40 | :1955 TestValidateTCPRoutes (64) | The same for TCP. | R | nothing | ValidateTcpRoutes, searchTcpRoute | — | PURE (is), G-I2 |
| I41 | :2020 TestValidateHosts (35) | The stable and the canary Service have to be among the destinations (`Stable Service '…' not found in route`, `Canary Service '…'…`); a host written `stable.namespace` counts as `stable`. | R | nothing | getHost (i:287-289), validateDestinationRule (i:1241-1246): only this test [gap] | — | PURE (is), G-I2 |
| I42 | :2056 TestValidateHTTPRoutesSubsets (61) | With a `destinationRule`, both subsets have to be among the destinations (`Stable DestinationRule subset '…' not found in route`, `Canary …`). | R | nothing | ValidateHTTPRoutes (i:1136-1138), validateDestinationRule (i:1234-1239): only this test [gap] | — | PURE (is), G-I2 |

**:2147 – :2398**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I43 | :2147 TestUpdateHashAdditionalFieldsWithListers (54) | `UpdateHash` writes the managed-by annotation and the two hash labels and leaves the rest as it was: the top-level `trafficPolicy`, a subset's other label, a subset's own `trafficPolicy`. One update; the stored object is compared as a whole. | P (exact JSON), A | nothing | destinationRuleReplaceExtraMarshal (i:502-510), UnmarshalJson (i:646-648): only this test [gap] | no: TestIstioSubsetSplit reads only the hash labels | PURE after extraction, G-I5; a row of CP-I2 for what an API server keeps |
| I44 | :2203 TestUpdateHashWithListers (32) | Through the lister: one update; annotation and hash labels on both subsets. | A, P | nothing | UpdateHash, updateDestinationRule | TestIstioSubsetSplit (ist:172): the labels of both subsets at three points (:187-188, :202-203, :217-218). TestIstioDestinationRuleCleanupConflict waits for the annotation (flt:41-52) | COVERED |
| I45 | :2237 TestUpdateHashNoChange (30) | A DR that already has the annotation and the labels is not written: no call at all. | A (absence) | nothing | updateDestinationRule (i:533-535) | no test asserts it | PURE after extraction (`changed == false`), G-I5; a row of CP-I2 |
| I46 | :2269 TestUpdateHashWithoutListers (32) | Without listers: a `get`, then the update; same content. | A, P | nothing | getDestinationRule (i:909-911 only this test [gap]) | no: the controller has listers once its informer has synced | COMPONENT CP-I2 (built without listers it takes this path) |
| I47 | :2302 TestUpdateHashDestinationRuleNotFound (12) | A DR that is not there: the error `destinationrules.networking.istio.io "istio-destrule" not found`, and no call. The Warning event `DestinationRuleNotFound` [probe P-A8] is not read. | R, A (absence) | nothing | UpdateHash (i:422-424), getDestinationRule (i:912-916): [gap], shared with I70 | no | COMPONENT CP-I2 (B6 for what a controller makes of it) |
| I48 | :2315 TestUpdateHashWithAdditionalDestinations (84) | An extra (experiment) destination becomes a third subset named after its Service and labelled with its hash; a second one a fourth; when only the second is still given, the first one's subset is removed. | P | nothing (three fakes, each seeded with the previous result) | UpdateHash (i:431-433, 454-462, 468-473 only this test; in the e2e profile) | TestIstioSubsetSplitExperimentStep (ist:437): two subsets, three with the experiment's hash on the third (:473-476), two again after promotion (:490) | PURE after extraction, G-I5; COVERED for one experiment |

**:2564 – :2710**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I49 | :2564 TestMultipleVirtualServiceConfigured (13) | `istioutil.MultipleVirtualServiceConfigured` is true with `virtualServices` and false with `virtualService`. | R | nothing | a function of `utils/istio`; executes no block of this package [ran] | — | PURE (is), G-I2 |
| I50 | :2579 TestMultipleVirtualServiceReconcileWeightsBaseCase (33) | One entry of `virtualServices` with route `secondary`, TLS 3000 and TCP 3000: `secondary` gets 20/80, `primary` stays, TLS 3000 gets 20/80. TCP is not read. Nothing in it is multiple (C13). | R | nothing | as I11 | no | PURE (is), G-I1 |
| I51 | :2613 TestMultipleVirtualServiceReconcileNoChanges (13) | Two VirtualServices already at 100/0: two `get`s, no update. | A (absence) | nothing | getVirtualServices (i:787-789 [gap], shared) | no | PURE: `modified == false` for each, G-I1; the loop over two is a row of CP-I1 |
| I52 | :2627 TestMultipleVirtualServiceReconcileUpdateVirtualServices (16) | `SetWeight(10)` with two VirtualServices: two updates. Contents not read. | A | nothing | i:787-789 [gap] | no (fact 13) | COMPONENT CP-I1 |
| I53 | :2644 TestMultipleVirtualServiceReconcileInvalidValidation (12) | As I25, with two VirtualServices. | R (exact text) | nothing | as I25 | no | PURE: the error is I38's. G-I1 |
| I54 | :2657 TestMultipleVirtualServiceReconcileVirtualServiceNotFound (12) | The second of two VirtualServices is missing: NotFound. By then the first has been updated [probe P-A1]; that is not read (B5). | R | nothing | as I28 | no | COMPONENT CP-I1 |
| I55 | :2671 TestMultipleVirtualServiceReconcileAmbiguousRoutes (12) | As I29, with two VirtualServices. | R (exact text) | nothing | as I29 | no | PURE, G-I1 |
| I56 | :2685 TestMultipleVirtualServiceReconcileInferredSingleRoute (26) | Two VirtualServices with one unnamed route each: two updates, both stored with 10/90. | A, P | nothing | as I32, i:787-789 [gap] | no | COMPONENT CP-I1 (one row with I52) |

**:2712 – :3215**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I57 | :2712 TestHttpReconcileMirrorRoute (87) | `SetMirrorRoute` puts a route of that name first: the primary route's two destinations with their weights, `mirror` = the canary Service without subset, 100 %. Without a match it is removed. Two mirror routes, the second with 90 %, then `RemoveManagedRoutes` (its error is not read): two routes are left. | P | nothing. Fails when the lister's object is copied [probe P-A2] | reconcileVirtualServiceMirrorRoutes, createMirrorRoute (i:1362-1364 [gap], shared: 100 % when no percentage is given) | TestIstioHostMirrorRoute (mir:25): names, order, 100 and 80 %, the mirror routes' destinations at 80/20 (:44-54), one removed (:68-73), one route at the end (:82-84). `mirror` itself is not read there | PURE: methods callable on a literal, G-I3; the last step is a row of G-I4. The plumbing is COVERED |
| I58 | :2800 TestSingleTlsRouteReconcile (27) | A TLS-only VS gets 70/30; `RemoveManagedRoutes` on a VS without `http` returns no error. The empty extra destination passed in and the last `get` assert nothing (C12). | R, P | nothing | RemoveManagedRoutes (i:1612-1617 only this test; in the e2e profile) | TestIstioHostSplitOnlyTls (ist:108): TLS-only, 90/10 at the pause and 100/0 after a promotion, which goes through `RemoveManagedRoutes` | COVERED |
| I59 | :2828 TestHttpReconcileMirrorRouteWithExtraFields (51) | The mirror route's copied destinations keep their ports; the other routes keep `retries` and `corsPolicy`. The port of the `mirror` destination, which only this test makes the code set, is not read (C15). | P | nothing | createMirrorRoute (i:1386-1389 only this test [gap]) | no (fact 13) | PURE, G-I3; a row of CP-I1 |
| I60 | :2880 TestHttpReconcileMirrorRouteOrder (87) | Managed routes come first, in the order of `managedRoutes` (2, 3, 1) and not of creation (1, 2, 3); `SetWeight(40)` also sets the destinations of the mirror routes (40/60); removing one keeps the order; `RemoveManagedRoutes` leaves the two original routes. | P | nothing. Fails when the lister's object is copied [probe P-A2] | orderRoutes, getOrderedVirtualServiceRoutes, generateVirtualServicePatches (i:169-180) | partly: in TestIstioHostMirrorRoute the mirror routes follow the weight (:68-73); its `managedRoutes` order is the order of creation | PURE, G-I3 with G-I1 |
| I61 | :2968 TestHttpReconcileMirrorRouteOrderSingleRouteNoName (97) | The same with one unnamed route and none named in the Rollout: the unnamed route stays last and stays the one whose weights are set. It reads the VS with a `get` each time, so it does not rest on fact 3. | P | nothing | getHttpRouteIndexesToPatch (i:993-996 [gap]), removeRoute (i:1445-1447 [gap]) | no | PURE, G-I3 with G-I1. The same with a named route does not work (B3) |
| I62 | :3066 TestHttpReconcileMirrorRouteSubset (76) | With a `destinationRule`: `mirror` is the DR's host with the canary subset, the copied destinations keep their subsets, the original route is untouched and survives `RemoveManagedRoutes`. | P | nothing. Fails when the lister's object is copied [probe P-A2] | reconcileVirtualServiceMirrorRoutes (i:1294-1300 only this test [gap]) | no (fact 13) | PURE after extraction, G-I3; a row of CP-I1 |
| I63 | :3143 TestReconcileUpdateMirror (7; helper :3150, 23) | `SetMirrorRoute` makes exactly one call, an update. | A | nothing | no block of its own | TestIstioHostMirrorRoute | COVERED |
| I64 | :3174 TestReconcileHeaderRouteAvoidDuplicates (42) | The same header route set twice is there once. With the snapshot lister this is tested only because the first call changed the lister's object (fact 3). | P | nothing | removeRoute | TestIstioHostHeaderRoute: the step is reconciled more than once and index 1 is the primary (:47-48) | PURE: twice on one object, G-I3 |

**:3218 – :3609**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I65 | :3218 TestUpdateHashNoReadyReplicaSets (46) | While the canary's ReplicaSet (1 wanted, 0 available) is not fully available and the Rollout has no canary or stable Service, `UpdateHash` returns an error containing "delaying destination rule switch" and makes no call. | R, A (absence) | nothing | shouldDelayDestinationRuleUpdate, UpdateHash (i:409-412) | no test asserts the delay; the subset tests pass through it | PURE: on a literal with a logger (fact 10), G-I6 |
| I66 | :3266 TestUpdateHashReadyReplicaSets (49) | Named for "rules are changed once the ReplicaSets are Ready". Its ReplicaSet has no hash label, so it is not looked at, and the DR is already current: no error, no call. It passes unchanged with the ReplicaSet unavailable [probe P-A9] (C2). | R, A (absence) | nothing | no block of its own | — | PURE, G-I6, with the row the name promises |
| I67 | :3316 TestGetHttpRouteIndexesToPatch (43; 4) | Which routes get the weights: the first unnamed one when none is named; the named ones in order; the only one; an unknown name is an error. | R | nothing | getHttpRouteIndexesToPatch, searchHttpRoute | — | PURE (is), G-I2 |
| I68 | :3361 TestUpdateHashAbortScenarios (138; 3) | (1) An unavailable canary ReplicaSet delays; an unavailable ReplicaSet of another hash does not count. (2) With stable and canary available the DR is updated. (3) "abort": with an empty canary hash it is updated. (3) gives the same without the abort flag [probe P-A4]; what the flag changes, that an unavailable canary no longer delays, is asserted by no unit test: i:398-399 is executed by the e2e run only [ran] (C3). | R, A | nothing | UpdateHash (i:442-444 only this test [gap]: the label is deleted for an empty hash; not read) | TestIstioSubsetSplitInStableDownscaleAfterCanaryAbort (ist:551) runs the abort branch and reads only the weights | PURE, G-I6 (three rows and the abort row); the content in G-I5 |
| I69 | :3502 TestShouldDelayDestinationRuleUpdate (84; 5) | Only ReplicaSets with the canary or the stable hash can delay; an unavailable one of either does; never when the Rollout has a canary or stable Service; a ReplicaSet scaled to 0 is skipped. Client and recorder are not used. | R | nothing | shouldDelayDestinationRuleUpdate (i:386-388, 391-392 only this test) | no | PURE: on a literal, G-I6 |
| I70 | :3587 TestUpdateHashInvalidDestinationRule (23) | The DR named in the Rollout does not exist: an error that mentions its name. The same 14 blocks as I47 [ran]; "invalid" is "not found" (C7). | R | nothing | as I47 | no | DROP: a duplicate of I47 |

**:3611 – :4145**

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| I71 | :3611 TestRemoveManagedRoutesWithHeaderRoutes (132) | Routes named by a `setHeaderRoute` step and routes named in `managedRoutes` are removed; the route the Rollout names for weights and a route of the user stay, in order. | P | nothing. Its step routes are not in `managedRoutes`, which the Rollout validation refuses (C18) | RemoveManagedRoutes (i:1660-1667 [gap], shared: a managed route that no step has removed) | TestIstioHostHeaderRoute and TestIstioHostMirrorRoute end with the managed routes gone (hdr:72-73, mir:82-84). There every managed route is named by a step | PURE after extraction, G-I4 |
| I72 | :3744 TestRemoveManagedRoutesVirtualServiceNotFound (27) | A VS that is not there (read with a `get`) is skipped: no error, no update. | R, A (absence) | nothing | RemoveManagedRoutes (i:1599-1603 [gap]) | no | COMPONENT CP-I1 |
| I73 | :3772 TestRemoveManagedRoutesMultipleVirtualServicesWithOneNotFound (58) | Of three VirtualServices the second is missing: no error, and three `get`s, so the third is still looked at. "At most two updates" holds with none: neither VS has the managed route [probe P-A1] (C4). | R, A | nothing | as I72 | no | COMPONENT CP-I1, with a managed route in the third |
| I74 | :3831 TestRemoveManagedRoutesWithHeaderRoutesAndNoManagedRoutes (67) | A route named by a `setHeaderRoute` step is removed although `managedRoutes` is empty; one update. | P, A | nothing; such a Rollout is refused by the validation (C18) | RemoveManagedRoutes (i:1621-1631) | as I71 | PURE after extraction, G-I4 |
| I75 | :3899 TestRemoveManagedRoutesWithMirrorRoutesAndNoManagedRoutes (67) | The same for a `setMirrorRoute` step. | P, A | as I74 | i:1636-1639 only this test (in the e2e profile) | as I71 | PURE after extraction, G-I4 |
| I76 | :3967 TestRemoveManagedRoutesWithInvalidStepRouteEntriesAndNoManagedRoutes (51) | `http: [not-a-route]`: the step routes cannot be removed, which is logged and is no error; nothing is written. | R, A (absence) | an object the CRD refuses (fact 8) | removeRoute (i:1441-1443), RemoveManagedRoutes (i:1625-1627, 1634-1636): only this test [gap] | — | PURE after extraction, G-I4 (as a value, not as a state of a cluster) |
| I77 | :4019 TestRemoveManagedRoutesWithoutManagedRoutesOrStepRoutes (20) | No step route and no managed route: no update. | A (absence) | nothing | RemoveManagedRoutes (i:1646-1648) | no | PURE after extraction (`modified == false`), G-I4 |
| I78 | :4040 TestRemoveManagedRoutesWithInvalidHTTPRoutes (23) | `http: invalid`: an error containing "failed to get http routes from virtual service". | R | an object the CRD refuses | i:1609-1611 only this test [gap] | — | PURE after extraction, G-I4 |
| I79 | :4064 TestRemoveManagedRoutesWithInvalidManagedRouteEntries (27) | `http: [not-a-route]` with a managed route: an error containing "failed to split managed and non-managed routes". | R | an object the CRD refuses | splitManagedRoutesAndNonManagedRoutes (i:1502-1504), i:1656-1658: only this test [gap] | — | PURE after extraction, G-I4 |
| I80 | :4092 TestRemoveManagedRoutesReturnsGetError (13) | A `get` that fails with anything but NotFound is returned, wrapped with "failed to get virtual service". | R | injected error on `get virtualservices` | i:1605 only this test [gap] | no | DROP. A running controller reads its lister, which answers NotFound or nothing; the `get` exists only before the informer has synced (fact 9), and a Fault cannot reach a read that is not made. What goes is one line that wraps an error. Else PURE with the read as a function passed in |
| I81 | :4106 TestRemoveManagedRoutesReturnsUpdateError (40) | A failed update is returned, wrapped with "failed to update kubernetes virtual service". | R | injected error on `update virtualservices` | i:1676-1678 only this test [gap] | no | SCENARIO SC-I3 |

## 3. Groups

### Pure groups

- **G-I1, the weights of a VirtualService** (I1, I7–I12, I22–I24, I50 as they are; I2, I13–I21, I25–I27, I29–I35, I51, I53, I55).
  - Function: `(*Reconciler).reconcileVirtualService(obj, routes, tlsRoutes, tcpRoutes, weight, extra...)` on `&Reconciler{rollout: ro}`. It reads `r.rollout` and nothing else, so it could as well take the Rollout.
  - Inputs: the Rollout (Services or ping-pong, `destinationRule` subsets, `managedRoutes`), the VS as unstructured, the selectors of one `virtualService` entry, the weight, the extra destinations.
  - Outputs: the new object, `modified`, the error. Today's eleven tests of it throw `modified` away.
  - Rows from the tests that go through `SetWeight` today: changed (I13–I15) and unchanged (I16, I20, I21, I51); the six error texts (I25–I27, I29–I31; I53 and I55 are the same rows); one route of a kind and no selector (I32–I35); an extra destination added, re-weighted, removed, and two removed (I17–I19); an additional subset (I2).
  - Rows nothing has today: a destination that is none of stable, canary, extra or additional subset is deleted (i:263-265); the stable weight never goes below 0 (i:245-247, executed by no test at all).
- **G-I2, route validation and the small functions** (I37–I42, I49, I67): as they are. I37 with the texts compared.
- **G-I3, header and mirror routes** (I3, I57, I59, I60, I61, I64; after extraction I4, I5, I62).
  - Functions: `reconcileVirtualServiceHeaderRoutes(vs, obj, step)`, `reconcileVirtualServiceMirrorRoutes(vs, obj, step)`, then `orderRoutes(obj)`; on a literal they work today when the Rollout has no `destinationRule` [probe P-A11].
  - To extract: the host of the DR as an argument in place of `r.getDestinationRuleHost()` (i:812, 1289).
  - Inputs: the Rollout (canary Service, canary subset, `managedRoutes`), the VS, the step, the DR's host. Output: the `http` routes of the VS.
  - Rows: header route by host, added and removed (I3); by subset (I4); the port taken over and other fields kept (I5, I59); set twice (I64); mirror route added, removed, two with percentages (I57); by subset (I62); order by `managedRoutes`, mirror routes following a weight, one unnamed route (I60, I61, chained with G-I1 on one object).
  - A row that fails today: one named route, no route named in the Rollout, a managed route present (B3).
- **G-I4, what `RemoveManagedRoutes` takes away** (I71, I74–I79; the last steps of I5, I57, I60, I61, I62; I58's VS without `http`).
  - To extract: i:1608-1669 as `removeManagedRoutes(ro, obj) (modified bool, err error)`.
  - Rows: step routes and managed routes removed, others kept in order (I71); a step route without `managedRoutes`, header and mirror (I74, I75); nothing to do (I77); no `http` (I58); the three malformed values (I76, I78, I79).
  - A row that shows B2: a step route that is not in the VS makes `modified` true.
- **G-I5, the DestinationRule the Rollout wants** (I43, I45, I48; content rows for I44, I46, I68).
  - To extract: i:425-473 as a function of the DR, the Rollout's `destinationRule`, the Rollout's name, the two hashes and the extra destinations; and `updateDestinationRule` (i:521-551) without its client call, returning the object to send and whether there is anything to send.
  - Rows: annotation and labels added, the rest kept, as exact JSON (I43); already current (I45); one extra destination, a second, the first dropped (I48); an empty canary hash removes the label (I68, not read today).
  - A row that panics today: a subset named like an extra destination that has no labels (B4).
- **G-I6, wait for the ReplicaSets before the DestinationRule is switched** (I65, I66, I68, I69).
  - Function: `shouldDelayDestinationRuleUpdate(canaryHash, stableHash)` on a literal with `rollout` and `replicaSets`; for the error text, `UpdateHash` on a literal with a logger.
  - Rows: I69's five; I65; I68's first two; a labelled, available ReplicaSet (what I66 is named for); an aborted Rollout with an unavailable canary and a canary hash (what I68's third subtest is named for).
- **On its own**: I36 (`Type()` on a literal).

### Component groups

Nothing of this shape exists. Both groups need the same things.
- **Constructor**: `istio.NewReconciler(ro, client, recorder, nil, nil, replicaSets)`.
- **Rollout and ReplicaSets**: values in memory, with the test's namespace. They need not exist in the cluster.
- **Client**: the tests' dynamic client. The harness has to hand it out (fact 12), or to offer a constructor for the reconciler. Its calls are not the controller's: they are not in `ControllerWrites()` and a `Fault` does not reach them.
- **Recorder**: one written by hand for the three-method interface that keeps reason and message, so that events can be asserted. `record.NewFakeEventRecorder()` works too and has a kube fake inside.
- **Listers**: `nil`. Every read is then a GET, which is also the path the e2e profile lacks (i:799-801, 909-911). With real informers, by reading, a second call that follows a first before the watch has delivered it sends the old `resourceVersion` and gets a conflict, and the lister's object is changed in place (B1).
- **CRDs**: VS and DR, both in `test/e2e/crds/istio.yaml`. No new CRD.
- **Getters**: by name, for more than one VS (fact 12).
- **Number of calls**: cannot be counted; the object's `resourceVersion` before and after stands in for "no write".

**CP-I1, the reconciler against real VirtualServices** (I28, I52, I54, I56, I72, I73; rows for I4, I5, I16, I20, I21, I51, I59, I62).
- The running controller, by reading, takes no notice: it reacts to a VS only through Rollouts in its own cache (c:167-181), and there is none.
- Rows:
  1. Two VirtualServices in `virtualServices`, one unnamed route each. `SetWeight(10)`: no error; both read back 90/10; two events `Updated VirtualService` naming them (I52, I56). `SetWeight(10)` again: both `resourceVersion`s unchanged, no further event (I16, I20, I21, I51).
  2. `virtualServices: [there, missing]`, `SetWeight(20)`: `IsNotFound`; a Warning `VirtualServiceNotFound`; the first VS has 80/20 (I54; whether that is asserted or reported is a decision, B5).
  3. The only VS missing: `SetWeight` returns NotFound with the Warning (I28); `RemoveManagedRoutes` returns nil and creates nothing (I72).
  4. Three VirtualServices, the middle one missing, a managed route in the first and the third: `RemoveManagedRoutes` returns nil and both have lost that route and kept the others (I73).
  5. A DR with a host and two subsets, a VS by subset, the Rollout with a `destinationRule`: after `SetHeaderRoute` the first route goes to the DR's host with the canary subset; after `SetMirrorRoute` so does `mirror` (I4, I62). The DR is only read; without the annotation the controller leaves it alone (c:246-249).
  6. A VS with ports, `retries` and `corsPolicy` (I5's object, which the CRD accepts [ran]): after `SetHeaderRoute`, `SetMirrorRoute` and `RemoveManagedRoutes` the fields are still there as the API server returns them, and the port is 8443 (I5, I59).
- Cannot show: a failing `get` (I80) or update (I81); that exactly one call was made (I6, I13–I15, I63).

**CP-I2, `UpdateHash` against a real DestinationRule** (I46, I47; rows for I43, I44, I45, I48, I70).
- The running controller does take notice: once the rule carries the annotation, its DR worker looks for the Rollout named there with a GET and strips annotation and labels again if there is none or it does not name the rule (c:254-292). By reading, the test has to create that Rollout for real, with `ApplyManifestsOfAnotherInstance`, under the name of the Rollout in memory and with the same `destinationRule`. The controller then finds it, leaves the rule, and enqueues a key its own lister does not have (`rollout/controller.go:400-402`). Not tried.
- Rows:
  1. I43's DR. `UpdateHash("abc123", "def456")`: no error; annotation = the Rollout's name; both hash labels; `version: v3` and both `trafficPolicy` blocks still there; one event `UpdatedDestinationRule` (I43, I44, I46).
  2. Again: `resourceVersion` unchanged, no further event (I45).
  3. With one extra destination, with two, with the second only: 3, 4, 3 subsets (I48; optional, G-I5 has it).
  4. The Rollout names a DR that is not there: the error text of I47 and a Warning `DestinationRuleNotFound` (I47, I70).
- Cannot show: "no call at all" for rows 2 and 4; the read through a lister, which every e2e subset test goes through.

### Scenario groups

**SC-I1, a Rollout that names a VirtualService that is not there says so** (C1, C2; optionally I25, I29 as the product reports them).
- Where: rows of TestRolloutInvalidSpec (rc:211), which already checks the exact message, the phase, that there is no ReplicaSet and that the condition is not rewritten. The rows need the Istio CRDs (`IstioEnabled`).
- Rows:
  - `trafficRouting.istio.virtualService.name: missing-vsvc`, with the stable and canary Services there: `spec.strategy.canary.trafficRouting.istio.virtualService.name: Invalid value: "missing-vsvc": virtualservices.networking.istio.io "missing-vsvc" not found`.
  - `virtualServices: [{name: <one that exists>}, {name: missing-vsvc}]`: the same with `…istio.virtualServices.name`.
  - Optional: a VS that exists and lacks the named route: `…virtualService.name: Invalid value: "<vs>": Istio VirtualService has invalid HTTP routes. Error: HTTP Route 'route-not-found' is not found in the defined Virtual Service.` (text from `validation_references.go:414-417` [read]).
- Cannot show: whether the lister or a GET answered. The text is the same [probe P-A10].

**SC-I2, what is changed by hand is put back, and what is not the Rollout's is left alone** (the first block of C3; otherwise new: c:167-181 has no unit test and no assertion anywhere).
- Create: `@istio/istio-subset-split.yaml`; update; wait for Paused (90/10, the subsets labelled); `WaitForControllerQuiet`. Also a second DR with a `rollouts-pod-template-hash` label on a subset and no annotation.
- Do, with the tests' client: set the VS weights to 50/50. Then remove the hash label from the canary subset of the Rollout's DR.
- Assert: within seconds the VS is at 90/10 again and the label is back, with the annotation still there; `ControllerWrites` has an `update virtualservices` and an `update destinationrules`; the second DR is unchanged. Nothing else reconciles a paused Rollout before the 15-minute resync, so the repair is the work of the two event handlers.
- It could be three steps added to TestIstioSubsetSplit at its pause. Not tried.

**SC-I3, a VirtualService update that fails is tried again** (I81; it would also be the only test of the failed-update branches of `SetHeaderRoute` i:884-886 and `SetMirrorRoute` i:1280-1282, which nothing executes).
- Create: `@mirror-route/istio-mirror-host.yaml`, taken to its last pause as TestIstioHostMirrorRoute does (a managed route is in the VS).
- Do: `FailControllerCalls(Fault{Verb: "update", Resource: "virtualservices", Status: 500, Times: 2})`, then `PromoteRolloutFull()`.
- Assert: Healthy; `Hits() == 2`; the VS has one route at 100/0; `ControllerLog()` has a line with "failed to update kubernetes virtual service".
- By reading, the first update after the promotion is the one of `RemoveManagedRoutes` (`rollout/trafficrouting.go:234-246`). Not tried; if another update comes first the log line names another call.
- Cannot show: the error as a return value.

**Optional, new coverage that would fail today** (each a candidate for `KnownFailure`; none tried):
- SC-I4: a Healthy Rollout from `@header-routing/istio-hr-host.yaml`, made to reconcile once more by an annotation, makes no `update virtualservices` and records no `Updated VirtualService` (B2).
- SC-I5: a Rollout without `routes`, a VS with one named route, a `setHeaderRoute` step and a later `setWeight`: the weights follow the later step (B3).

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **The reconciler changes the informer's objects in place.**
   - `getVirtualService` hands out the lister's own object (i:797-799; `dynamiclister` returns the cached pointer). `SetHeaderRoute`, `SetMirrorRoute` and `RemoveManagedRoutes` change it and then send it (i:872-880, 1268-1276, 1624-1672). `SetWeight` copies first (i:311).
   - [probe P-A3]: with an update that fails with a conflict, the lister's object afterwards has the header route, the mirror route, or lacks the managed route; the API has not. Same pointer before and after.
   - Four tests pass only because of it, and two more only test what they say because of it (fact 3) [probe P-A2].
   - By reading: after a failed update the cache disagrees with the API server until the next event for that VS; and two workers that hold Rollouts naming the same VS read and write one map.
2. **`RemoveManagedRoutes` writes and records an event on every call when the Rollout has a `setHeaderRoute` or `setMirrorRoute` step**, whether or not a route was there: `modified = true` whenever `removeRoute` returns no error (i:1624-1640).
   - [probe P-A5]: three calls on a VS without the route: three updates, three events `Updated VirtualService`. With the route named in `managedRoutes` only: none.
   - By reading, every reconcile of a fully promoted or aborted Rollout with such a step sends an update (`rollout/trafficrouting.go:199-246`).
   - `SetHeaderRoute` and `SetMirrorRoute` likewise send an update on every call without comparing (i:880, 1276) [probe P-A1: I64 two updates for one route]; the controller calls them on every reconcile while the step is the current one (`trafficrouting.go:281, 286`).
3. **One named route, no `routes` in the Rollout, and a managed route.**
   - `getHttpRouteIndexesToPatch(nil, routes)` knows "the only route" and "the first unnamed route" (i:988-998). With a header or mirror route added there are two routes and none unnamed: it returns no index and no error. `ValidateHTTPRoutes` counts the routes that are not managed and accepts (i:1151-1158).
   - [probe P-A6]: `SetWeight(20)` gives 80/20; after `SetHeaderRoute`, `SetWeight(50)` returns nil, makes no update and leaves 80/20. `SetMirrorRoute` then panics with "index out of range [0] with length 0" at i:1386, where the guard is `len(route) >= 0`.
   - I61 has the same with an unnamed route, which works.
4. **`UpdateHash` panics on a subset that is named like an extra destination and has no labels**: "assignment to entry in nil map" [probe P-A7]. The canary and stable branches make the map first (i:437-439, 446-448); the extra-destination branch does not (i:454-456).
5. **Several VirtualServices are not treated alike.**
   - `SetWeight` updates them one after the other; when the second is missing the first has been written [probe P-A1, I54].
   - `RemoveManagedRoutes` ends at the first VS without `http` (`return nil` at i:1616) or with nothing to do (i:1646-1648), and skips a missing one (i:1600-1603). [probe P-A12]: with `[tls-only, with-http]` the second keeps its managed route; in the other order it loses it.
6. **A DestinationRule that is not there is not an invalid spec.** Nothing validates the reference (`pkg/apis/rollouts/validation` has no DR lookup [ran: grep]). `UpdateHash` returns NotFound and records the Warning `DestinationRuleNotFound` on each pass [probe P-A8]; by reading the pass ends there, before `SetWeight`, with a sync error (`trafficrouting.go:306-309`).
7. **Asserted by nothing.**
   - Every event of the reconciler: `Updated VirtualService` (one reason, with a space in it, for four different messages), `UpdatedDestinationRule`, `VirtualServiceNotFound`, `DestinationRuleNotFound` [probe P-A8; ran: grep over unit and e2e tests of this package's reasons].
   - That a VS event reconciles the Rollout (c:167-181: no unit test; in the e2e profile).
   - That a DR without the annotation is left alone (c:246-249: e2e profile only).
   - The content of what C3, I6, I13–I15, I17, I52 and I63 see written.
8. **Executed by no test at all** [ran]: the wait for Istio in `Run` (c:121-135); the error branches of `syncDestinationRule` (c:256-258, 271-273); `ShutDownWithDrain` (c:308-310; C4 shuts the queue down itself); the failed update in `SetHeaderRoute` and `SetMirrorRoute` (i:884-886, 1280-1282); the clamp of a negative stable weight (i:245-247); an empty stable hash and an extra destination without a hash in `UpdateHash` (i:451-453, 458-460). In the e2e profile only: the abort branch of the delay (i:398-399), a Rollout without `destinationRule` in `UpdateHash` (i:415-417), failed updates in `SetWeight` (i:779-781) and of a DR (i:546-548), `VerifyWeight` (i:979-981, always nil).
9. **Unreachable error branches.** `GetHttpRoutesI`, `GetTlsRoutesI` and `GetTcpRoutesI` test "not found" before the error (i:666-673, 677-684, 688-695); `NestedSlice` reports a wrong type as not found together with the error, so the error branches are never executed [ran] and `http: invalid` reads as "spec.http not found". `GetTlsRoutesI` says "spec.http not found" for TLS (i:679).
10. **A destination that is neither stable, canary, an extra destination nor an additional subset is deleted by `SetWeight`** (i:263-265). That is how experiment destinations go; it is also what happens to the third destination of `invalidVsvc` once its route is found. No test asserts it for a destination the user added.

## 5. C. Tests that look wrong or vacuous

1. **C4 asserts nothing** and takes 1.0 s.
2. **I66 does not test readiness.** Its ReplicaSet has no `rollouts-pod-template-hash` label and is skipped (i:394-397); the DR is already current. With `AvailableReplicas: 0` it passes the same [probe P-A9]. The name says rules are changed; it asserts no call.
3. **I68's third subtest does not test abort.** With an empty canary hash the canary ReplicaSet is filtered out before the abort check (i:395). `Status.Abort` true or false: no error, one update [probe P-A4]. With a canary hash, abort makes the difference (delayed without, updated with); no unit test has that row.
4. **I73 asserts "at most two updates"** where there are none [probe P-A1]; its comment says two were updated.
5. **I22 asserts some error and gets one about something else**: the route name, not the VS (`invalidVsvc`) [probe P-A8]. With the route found, the error is `Canary Service 'canary' not found in route`. I23 and I24 assert only that there is an error.
6. **I37 does not compare its texts**: `assert.Error(t, err, invalidCasting, "http[]", …)` uses them as the failure message.
7. **I70** likewise (`assert.Error(t, err, "expected destination rule not found")`), and is I47 under another name.
8. **I2 builds two DestinationRules, a client and listers that nothing reads**; its `else` branch (:909-912) cannot run and expects 10/90.
9. **I18's "delete" half** calls `reconcileVirtualService` on the original object, which has no experiment destination; I19 does it on the modified one.
10. **I5 compares types of the fake's store**: the port is `int64(8443)` at :1095 and `float64(8443)` at :1120, as the code and a JSON round trip left it (fact 1). Five tests ignore what `RemoveManagedRoutes` returns (:1107, :2791, :2960, :3058, :3136).
11. **Tests that rest on fact 3**: I5, I57, I60, I62 fail and I3 (second half), I64 lose their point once the lister's object is copied [probe P-A2].
12. **I58**: the last `get` asserts only that there is no error; the empty `WeightDestination{}` changes nothing.
13. **I50 is named for multiple VirtualServices and has one entry**; its TCP result is not read. I49 tests a function of another package.
14. **I30 builds its Rollout with the HTTP helper** for the TLS case (no effect).
15. **I59 does not read what only it executes**: the port of the `mirror` destination (i:1386-1389).
16. **C3 does not read the update it counts**, and is three cases in one function.
17. **"Exactly one update" tests do not read the object**: I6, I13, I14, I15, I52, I63.
18. **Rollouts the validation refuses**: I71's step routes are not in `managedRoutes`; I74 and I75 have such steps and no `managedRoutes` (`pkg/apis/rollouts/validation/validation.go:382-397`).
19. **Objects the CRD refuses**: I23, I24, I76, I78, I79 (fact 8).
20. **C1 and C2 take a path a running controller leaves after start-up** (fact 6).

## 6. Tally (85 tests, by the disposition named first)

| File | Tests | PURE (is) | PURE (function exists) | PURE (after extraction) | COMPONENT | SCENARIO | COVERED | DROP |
|---|---|---|---|---|---|---|---|---|
| controller_test.go | 4 | 0 | 0 | 0 | 0 | 2 (C1, C2) | 1 (C3) | 1 (C4) |
| istio_test.go | 81 | 19 | 34 | 13 | 8 | 1 (I81) | 4 (I6, I44, I58, I63) | 2 (I70, I80) |
| Total | 85 | 19 | 34 | 13 | 8 | 3 | 5 | 3 |

- PURE (is), 19: I1, I7–I12, I22–I24, I37–I42, I49, I50, I67.
- PURE (function exists), 34: I2, I3, I13–I21, I25–I27, I29–I36, I51, I53, I55, I57, I59, I60, I61, I64, I65, I66, I68, I69.
- PURE (after extraction), 13: I4, I5, I43, I45, I48, I62, I71, I74–I79.
- COMPONENT, 8: I28, I46, I47, I52, I54, I56, I72, I73.

**Fake Kubernetes today.**
- 66 tests use one: C1–C4 and the 62 of istio_test.go that call `testutil.NewFakeDynamicClient`.
- 19 do not and are kept as they are: the PURE (is) list above. Eleven call `reconcileVirtualService` on a `Reconciler` literal (I1, I7–I12, I22–I24, I50); eight call plain functions (I37–I42, I49, I67). What section 5 says about I22–I24, I37 and I50 stands.

**Pure groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| G-I1 | as they are: I1, I7–I12, I22–I24, I50; new rows: I2, I13–I21, I25–I27, I29–I35, I51, I53, I55 | 11 + 23 |
| G-I2 | I37–I42, I49, I67 (as they are) | 8 |
| G-I3 | I3, I57, I59, I60, I61, I64; after extraction I4, I5, I62 | 9 |
| G-I4 | I71, I74–I79 (rows also from I5, I57, I58, I60, I61, I62) | 7 |
| G-I5 | I43, I45, I48 (rows also for I44, I46, I68) | 3 |
| G-I6 | I65, I66, I68, I69 | 4 |
| on its own | I36 | 1 |

**Cluster groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| CP-I1 | I28, I52, I54, I56, I72, I73 (rows also for I4, I5, I16, I20, I21, I51, I59, I62) | 6 |
| CP-I2 | I46, I47 (rows also for I43, I44, I45, I48, I70) | 2 |
| SC-I1 | C1, C2 (rows in TestRolloutInvalidSpec) | 2 |
| SC-I2 | the first block of C3; otherwise new coverage | 0 |
| SC-I3 | I81 | 1 |
| COVERED by | TestIstioSubsetSplit and TestIstioDestinationRuleCleanupConflict (C3), TestIstioSubsetSplit (I44), TestIstioHostHeaderRoute (I6), TestIstioHostMirrorRoute (I63), TestIstioHostSplitOnlyTls (I58) | 5 |

Optional and new: SC-I4, SC-I5.

## 7. Not determined

- **Anything on a cluster.** Whether the API server accepts what `crdcheck.py` accepts; the script applies the schema and nothing else. CI has no Istio and so no admission webhook; I did not look for another.
- **Whether the controller's DestinationRule worker undoes a component test's `UpdateHash`, and whether a Rollout of another instance stops it** (CP-I2). Both are read from c:254-292 and `controller/options.go:211-244`.
- **Whether SC-I2 works and how fast**: that a hand-made change of a VS or DR is put back at a pause is read from c:87-111 and `rollout/trafficrouting.go`; not observed.
- **Which update SC-I3's fault hits first.**
- **Whether calls through real listers conflict** in a component test. The e2e profile has the failed-update branch of `SetWeight` (i:779-781) executed; I did not look at which test, which status, or how often.
- **B2 and B3 on a cluster.** Both are seen in probes on the fake; that a controller run shows them (SC-I4, SC-I5) is inference.
- **What follows from B1 in a running controller.** That the lister's object is changed is observed; the consequences are read.
- **Why `ShutDownWithDrain` (c:308-310) is not in the e2e profile**, although `rollout/controller.go:381` calls it when the controller stops. It may be that the profile is written before that, or that the stop does not get there.
- **Whether a hand-written event recorder is wanted** for component tests, or `record.NewFakeEventRecorder()` with its kube fake is acceptable there. The pure groups need no recorder.
- **`TestALBMesh_PingPong_StableCanary_Update`** (`test/e2e/aws_test.go:102`) reads a VS too; I did not read it through and name it nowhere as cover.
- **Which run produced the e2e profile.** I checked only that it has the 674 blocks of my source.
- **Durations** of every suggested cluster test, and whether the absence checks of SC-I2 are stable when tests run in parallel.
