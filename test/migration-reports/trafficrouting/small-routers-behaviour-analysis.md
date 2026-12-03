<!--
This review was written by a separate agent that had the code, the old tests,
the tests named for them in test/migration-ledger.yaml and the rows of the
ledger, and not the author's survey or reasoning. It is committed as it was
written. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added. The review is of the tree at
`99d97d7d`; several things it describes are no longer so.
-->

# Review of the 26 old router unit tests marked for deletion (commit `99d97d7d`)

**Result:** 19 of the 26 are equivalent, 6 are partial, 1 has nothing to cover, 0 are not covered. The partials are two gaps: the SMI calls at v1alpha2 and v1alpha3 (five rows), and how App Mesh `SetWeight` handles a malformed router (one row).

**How I checked**
- I worked only in my own worktree at `99d97d7d`; it is clean again.
- Unit parts were checked by mutation. I broke a production line and ran the named unit tests and the old test separately with `go test -p 2 ./rollout/trafficrouting/<pkg>/ -run '^…$' -count=1`.
- Cluster tests were judged by reading only.
- The only file that differs between `313184db` (the commit of the brief's CI facts) and `99d97d7d` is `test/e2e/rollout_controller_test.go`.
- `git worktree add` printed the subject line of HEAD; I read no other commit message.

**Abbreviations:** `U-x` is `rollout/trafficrouting/x/x_logic_test.go`; `E-x` is `test/e2e/x_router_test.go`.

## 1. Table

| test | what it asserts | where that is asserted now | verdict | by reading / ran |
|---|---|---|---|---|
| **smi** | | | | |
| `TestReconcileCreateNewTrafficSplit` | No TrafficSplit: `SetWeight(10)` reads, then creates. v1alpha1: named after the Rollout, root is the stable Service, canary 10, stable 90. v1alpha2 and v1alpha3: a named split with a named root, sent through that version's client and compared with the output of the function that built it. | Object at three versions: U-smi:99-113, asserted 157-172. Create at v1alpha1: E-smi:150-164. Read and create through the v1alpha2 or v1alpha3 client: nowhere. | partial | ran (unit part; create made a no-op at v1alpha2 passes the named tests and fails the old one); cluster part by reading |
| `TestReconcilePatchExistingTrafficSplit` | Owned split at 10: `SetWeight(50)` reads, then patches; the patch has canary 50 and stable 50. Three versions. | Patch text: U-smi:255-265, asserted 356-357. Patch at v1alpha1: E-smi:167-171, 179-182. Patch call at v1alpha2 and v1alpha3: nowhere. | partial | ran (patch not sent at v1alpha2 passes the named tests, fails the old one); reading |
| `TestReconcilePatchExistingTrafficSplitNoChange` | Owned split at 10: `SetWeight(10)` returns nil and logs ``Traffic Split `…` was not modified``. Three versions. It does not look at the calls. | "Nothing to send": U-smi:267-276 (356-357). No write at v1alpha1: E-smi:173-176, 266-269. Early return of the v1alpha2 and v1alpha3 patch closures: nowhere. The log line: nowhere (not behaviour in the brief's sense). | partial | ran (early return removed at v1alpha3 passes the named tests, fails the old one); reading |
| `TestReconcileGetTrafficSplitError` | The read fails with ServerTimeout: `SetWeight` returns that error. v1alpha1 only. It does not check that nothing is created. | E-smi:283-292 (read refused with 403, returned, nothing sent, no event), 294-296. | equivalent | by reading (I ran one mutation, swallowing the error: the old test fails, and no unit test is named) |
| `TestReconcileRolloutDoesNotOwnTrafficSplitError` | A split without an owner: ``Rollout does not own TrafficSplit `traffic-split-name` ``. Three versions. | v1alpha1: E-smi:219-230 (nobody's and another Rollout's, nothing sent, objects unchanged). Ownership check at v1alpha2 and v1alpha3: nowhere. | partial | ran (ownership always true at v1alpha3 passes the named tests, fails the old one); reading |
| `TestCreateTrafficSplitForMultipleBackends` | No split: `SetWeight(10, 5+5)` creates canary 10, ex-svc-1 5, ex-svc-2 5, stable 80 in that order. Three versions. | Object: U-smi:131-138 (172), as JSON 185-204. v1alpha1 create: E-smi:150-152 (two backends); four backends reach the server by patch, 167-170. Create at v1alpha2 and v1alpha3: nowhere. | partial | ran; reading |
| **appmesh** | | | | |
| `TestSetWeightWithMissingVsvc` | No virtual service: `Virtual-service is missing`, only the read. | E-appmesh:264, 269-271 (error, Warning, no write). | equivalent | by reading |
| `TestSetWeightVsvcWithVnodeProvider` | The provider is a virtual node: `Virtual-service is not associated with virtual-router`, only the read. | U-appmesh:101-108 (154); E-appmesh:265, 269-271. | equivalent | ran (unit); reading |
| `TestSetWeightForVsvcWithMissingVrouter` | The router named is not there: `Virtual-router is missing`, no write. | E-appmesh:266, 269-271. | equivalent | by reading |
| `TestSetWeightForVsvcWithVrouter` | Four route types. Weight 55: one update with canary 55 and stable 45. Weight 0 (already there): no update. | U-appmesh:316-366 (633-637). E-appmesh:241-245 (http and grpc routes as stored, one update); 247-249 and 391-392 (no update). | equivalent | ran (unit catches a wrong weight; "update although nothing changed" passes the unit test, so that part rests on the cluster test); reading |
| `TestSetWeightWithUpdateVirtualRouterError` | The update fails: the error comes back. | E-appmesh:387-389. | equivalent | by reading |
| `TestSetWeightWithInvalidRoutes` | Five malformed routers: `SetWeight` returns a field error with the given path, and no update is sent. | Error texts on `virtualRouterWithWeight`: U-appmesh:512, 540, 547, 554, 562 (627-629). That `SetWeight` returns the error and sends nothing: nowhere. | partial | ran (`reconcileVirtualRouter` returning nil for the error: named test passes, all five old subtests fail) |
| `TestSetWeightForRolloutWithRouteFilter` | Routes `[primary]`: update. `[unknown]`: no update, no error. `[unknown, primary]`: update. | U-appmesh:396-419 (633-634); E-appmesh:251-256. | equivalent | ran (unit); reading |
| `TestUpdateHash` | Four cases (new hashes, replaced, empty gives the defaults, equal gives the canary default). The stable node is updated first, then the canary node. | U-appmesh:654-656 (670-671), 701-726 (821). E-appmesh:299-305, 313-320. | equivalent | ran (unit catches the default rule; hashes swapped in `UpdateHash` passes the unit tests, so order and wiring rest on the cluster test); reading |
| `TestUpdateHashWhenGetStableVirtualNodeFails` | Stable node missing: `Virtual-node is missing`, nothing written. | E-appmesh:331-334. | equivalent | by reading |
| `TestUpdateHashWhenGetCanaryVirtualNodeFails` | Canary node missing: the error, after the stable node has its hash. | E-appmesh:337-342. | equivalent | by reading |
| `TestUpdateHashWhenUpdateStableVirtualNodeFails` | Update of the stable node fails: the error, and the canary node is not tried. | E-appmesh:394-395. | equivalent | by reading |
| `TestUpdateHashWhenUpdateCanaryVirtualNodeFails` | Stable node updated, update of the canary node fails: the error. | E-appmesh:403-408. | equivalent | by reading |
| `TestUpdateHashWithVirtualNodeMissingMatchLabels` | Both nodes have `podSelector: {}`: both get the label. | U-appmesh:740-748 (821); E-appmesh:323-328 (one such node). | equivalent | ran (unit); reading |
| **ambassador** | | | | |
| `TestReconciler_SetWeight` (13 subtests) | (1-3) No canary mapping: one create at weight 13 that sends to the canary Service, with a port, without one, and for an `AmbassadorMapping`. (4) Canary exists: one update. (5) Weight 0: update and delete. (6) Base with a weight: an error, nothing written. (7) Base missing: an error. (8) A 253-character name is cut to 246 plus `-canary`. (9) Three mappings: three updates at 13. (10) Three read errors: `3 errors found`, nothing written. (11-13) `Type`, `VerifyWeight` nil/nil, `UpdateHash` nil. | (1-3) U-ambassador:48-121 (264); E-ambassador:143-146. (4) E:148-151. (5) E:160-165. (6) E:192-195. (7) E:197-202. (8) U:282-284 (292). (9) E:212-218 (three creates), 222-229. (10) U:306-307; E:301-311. (11-13) U:376-382. | equivalent | ran (unit catches the Service not replaced, the name not cut, the joined text, `Type`; "base with a weight accepted" and "no delete at 0" pass the unit tests and rest on the cluster tests); reading |
| **apisix** | | | | |
| `TestSetWeight` | Route at stable 100, canary 0: `SetWeight(30)` gives 70 and 30, read from the object the mock handed out. Five error subtests (read fails, no `spec.http`, stable or canary backend missing, update fails) accept any error. | U-apisix:142-159 (351), 258, 298, 312 (346-347). E-apisix:232-236, 249-260, 429-431, 461. `test/e2e/apisix_test.go`:36-74. | equivalent | ran (unit); reading |
| `TestSetHeaderRoute` (14 subtests) | (1, 2) A read fails: an error. (3) A route of that name that is not the Rollout's: `duplicate ApisixRoute`. (4) No match, no route: nil. (5) No match, route exists: delete. (6, 7) Priority 1 on a new route, unchanged on an existing one. (8, 9) Expressions for exact, regex and prefix; the loop passes with none. (10-12) Delete, create or update fails: an error. (13) Removal with a failing delete: an error. (14) No managed routes: nil. | (1) E-apisix:376-382, 462. (2) E:453-457. (3) E:353-356. (4) E:337-339. (5) E:333-336. (6, 7) U-apisix:546, 595 (930); E:298, 323. (8, 9) U:616, 652; E:318-323. (10) E:440-442. (11) E:446-449. (12) E:437-439. (13) E:443-445. (14) U:94-98. New route object: U:450-453. | equivalent | ran (unit catches priority, prefix, empty expressions, the owner, a read without managed routes; "duplicate not refused" passes the unit tests and rests on the cluster test); reading |
| `TestSetMirrorRoute` | `SetMirrorRoute` returns nil; then `RemoveManagedRoutes` returns nil. | U-apisix:89-92; E-apisix:363-369. | equivalent | ran (alone the old test panics on a nil object, as the ledger says); reading |
| `TestRemoveManagedRoutes` | Owned managed route: deleted. Read error: an error, no delete. Not found: nil, no delete. | E-apisix:363-372; 455-456. | equivalent | by reading (ran: with the ownership check removed the old tests still pass; E-apisix:357-358 and 373 assert it) |
| **traefik** | | | | |
| `TestNewDynamicClient` | Calls `NewDynamicClient` on a mock and looks at nothing. It can only fail by panicking. | What its name says: U-traefik:258; E-traefik:64, 130. | nothing to cover | ran (old test passes with the resource name changed; the unit test fails) |
| `TestSetWeight` | Stable 100, canary 0: `SetWeight(30)` gives 70 and 30 in the mock's object. Five error subtests accept any error. | U-traefik:67-83 (246), 125-177 (241-242). E-traefik:128-132, 143-158, 181-189, 192-199. | equivalent | ran (unit); reading |

## 2. Gaps

**SMI at v1alpha2 and v1alpha3 (five rows: CreateNew, PatchExisting, NoChange, DoesNotOwn, MultipleBackends).**
- What is missing: everything `NewReconciler` builds for those two versions, `smi.go`:90-145. That is the read, the create, the patch with its early return, and the ownership check, each through that version's client.
- After the deletion no test executes those lines:
  - The unit tests that remain call only `desiredTrafficSplits` and the three patch functions (coverage run).
  - The cluster tests use v1alpha1 only.
  - `test/e2e/crds/split.yaml` has `served: false` for v1alpha3 (line 66) and v1alpha2 (line 115).
- Four mutations there pass every remaining unit test and each fails an old test: the create made a no-op, the patch not sent, the ownership check always true, the early return removed.
- Smallest fixes, in rising order:
  1. Enter it as `dropped:` on all five rows. Three rows say it only in `note:`; NoChange and MultipleBackends do not say it at all.
  2. Keep the v1alpha2 and v1alpha3 subtests of the five old tests until fix 3 exists.
  3. To close it on a cluster, three changes are needed:
     - Make the version a value of the router; `SetWeight` reads the process setting again at `smi.go`:164 and must use the same value.
     - Serve v1alpha2 and v1alpha3 in `split.yaml`.
     - Run the three SMI component tests once per version.

**App Mesh `TestSetWeightWithInvalidRoutes`.**
- What is missing: that `SetWeight` (through `reconcileVirtualRouter`, `appmesh.go`:162-165) returns the error of a malformed router and sends no update. The named table calls `virtualRouterWithWeight` directly, and no cluster test has a malformed router.
- The e2e case in `rollout_controller_test.go`:389-447 is the controller's validation, which stops before the router is called.
- Smallest fix: one line after U-appmesh:629, `assert.EqualError(t, r.reconcileVirtualRouter(context.Background(), tc.routes, router, tc.weight), tc.wantErr)`. The router there has no client, so an update would be a nil dereference. I tried it: it passes on the code as it is and fails under the mutation.
- Alternative: a malformed-router case in the table at E-appmesh:259-272.

## 3. Wrong or weak

**Ledger rows**
- **SMI: a loss recorded as a note.** See the first gap.
- **`apisix:TestSetWeight` and `traefik:TestSetWeight`: "it passed with the update taken out of the code" is not true of the test as a whole.** With the `Update` call removed, the old test fails in `ApisixUpdateError` and `TraefikUpdateError` respectively (ran). It is true only of the subtest that reads the weights.
- **`smi:TestCreateTrafficSplitForMultipleBackends`** names the component test for a create with several backends. That test creates with two backends and reaches four by patch (E-smi:150-152, 167-170). Nothing is lost at v1alpha1.
- **`appmesh:TestSetWeightWithInvalidRoutes`** says "the old test read the field path" and leaves out that it read it from `SetWeight`. See the second gap.
- Ledger claims I checked and found true:
  - The APISIX expression loop passes with none (ran).
  - `apisix:TestSetMirrorRoute` panics alone (ran).
  - `ambassador:TestGetMappingGVR` fails at `-count=2` (ran).
  - The Ambassador subtest named for three creates asserts three updates.
  - The old App Mesh router had one route.

**Extractions:** I found no change in behaviour.
- `smi.go`: name and object are computed in one function from the same inputs; the three patch helpers are the same calls.
- `appmesh.go`:
  - `UpdateHash` now computes both hashes before the first update. The values are the same, and nothing in between depends on them.
  - `reconcileVirtualRouter` and `updateVirtualNodeWithHash` keep the same order and the same error returns.
- `resource_client.go`: same errors; the panic on a reference without a name is still there.
- `apisix.go`: seven lines moved.
- `traefik.go`: same order and returns.
- The bodies of the 26 old tests are unchanged from `b8d4cc3e`, and they pass on the refactored code (ran).

**The 17 tests that stay with lines removed**
- **Four lost an assertion, not only lines that built a fake.** `assert.Len(t, actions, 0)` went from `smi:TestReconcileSetHeaderRoute`, `smi:TestReconcileSetMirrorRoute`, `appmesh:TestSetHeaderRoute` and `appmesh:TestSetMirrorRoute`.
  - `body-exceptions.yaml` says so; the brief's "and nothing else" does not.
  - The replacement holds: with no client and no recorder, a call I injected into each method fails the test (ran, four mutations).
  - It fails as a panic, which ends the package's run rather than failing one assertion.
- The other 13 lost only setup. In `traefik:TestGetService` a struct of the mock package became a local struct, with the same assertions.
- **All 23 tests that stay are free of a fake or mock client, lister, informer or recorder.**
  - Every remaining use of the fakes and of `mocks.` is inside a to-delete test or its helpers (checked by line ranges).
  - Run by name together with the new unit tests, they pass in each package, shuffled, three times (ran).
- **`ambassador:TestGetMappingGVR` stays as it is and leaves the process setting changed;** it fails when run twice. Nothing else in the package reads the setting today.

**Replacement tests that pin something that looks like a defect.** All are marked "What the code does", so none is claimed as intended, but a fix will have to change them.
- App Mesh:
  - The managed-by annotation is set on a copy and never written: U-appmesh:776-791, E-appmesh:302-303.
  - A router reference without a name panics, asserted with `PanicsWithError`: U-appmesh:126-143.
  - A named route that is not there is no error: U-appmesh:414-419.
  - A node in another namespace changes only the other target: U-appmesh:460-495.
- SMI:
  - A negative stable weight: U-smi:143-150.
  - A failed creation recorded as a Normal event: E-smi:271-279.
- Ambassador:
  - A refused delete at weight 0 returns success: E-ambassador:313-323.
  - The stable name is replaced as a substring: U-ambassador:190-209.
  - A weight of 20.5 or "20" reads as 0: U-ambassador:324-325.
  - A five-second hold is asserted as a minimum: E-ambassador:160-162.
- APISIX:
  - An empty match list gives a create the API server refuses with 422: U-apisix:794-809, E-apisix:341-349.
  - The header route copies finalizers, managedFields, the last-applied annotation and status: U-apisix:403-447.
  - Rules that are not the Rollout's are duplicated: U-apisix:691-712.

**Other**
- **Housekeeping the list does not cover.**
  - With only the 26 functions removed, all five test files fail to compile on unused imports (I simulated it, then reverted).
  - The `fakeClient` type in `ambassador_test.go` becomes dead code.
  - `apisix/mocks` and `traefik/mocks` are still imported by `rollout/trafficrouting_test.go`; `utils/apisix/apisix_test.go` imports one of them as well.
- **Much now rests on tests I could only read.** Unit statement coverage of the five packages with only the staying and new tests (ran):

  | package | all tests | staying + new only |
  |---|---|---|
  | smi | 95.2% | 41.9% |
  | appmesh | 90.4% | 60.3% |
  | ambassador | 91.5% | 38.8% |
  | apisix | 95.2% | 63.3% |
  | traefik | 95.7% | 71.4% |

  What drops out is exactly the methods that call a client.
  - The component tests skip when their kind is not served.
  - CI checks skips against `test/e2e/expected-skips.txt`, and none of the 14 is listed there.
  - A local run without the CRDs skips them silently.
- I found no named test that could not fail for the behaviour it is named for.

## 4. Counts

| verdict | count |
|---|---|
| equivalent | 19 |
| partial | 6 (five SMI, one App Mesh) |
| not covered | 0 |
| nothing to cover | 1 (`traefik:TestNewDynamicClient`) |
| not reviewed | 0 |

By package, equivalent: smi 1, appmesh 12, ambassador 1, apisix 4, traefik 1. All 26 were read, as were both multi-subtest tests (13 and 14 subtests).

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `99d97d7d`. What was changed for it is in `a4265ff4`.

| Point of the review | What was done |
|---|---|
| Gap: SMI at v1alpha2 and v1alpha3 (five rows). Nothing runs the read, the create, the patch with its early return and the ownership check of those versions | Closed on a cluster, the third of the fixes the review lists. `smi.ReconcilerConfig` has an optional `APIVersion`: the controller leaves it empty, and the router then asks the setting of the process at each call, as before (`TestVersionOfTheAPIAReconcilerSpeaks`; 5 of 5 one-line mistakes caught). `test/e2e/crds/split.yaml` serves the two versions. `TestSMIRouterAtTheOtherVersionsOfTheAPI` builds the router for each of them and has it create a TrafficSplit with the backends of an experiment, patch it, send nothing for the weights it has, and refuse one that nobody owns and one of another Rollout; it also reads from the object at which version of the API each write came in. Fork run 46445173883 (`a4265ff4`): 3 of 3 passes on four Kubernetes versions. Three of the seeded bugs are mistakes in those lines (`smi-03`, `smi-04`, `smi-06`): that test catches each, and no other test does (`small-routers-seeded-bugs.md`). The five rows name the test |
| Gap: App Mesh `TestSetWeightWithInvalidRoutes`. Nothing asserts that the method which sends the router returns the error of a malformed one and sends nothing | The line the review proposes is in `TestWeightsOfAVirtualRouter`, for each of its rows with an error: `reconcileVirtualRouter` returns that error, on a router without a client. 2 of 2 one-line mistakes caught. The row says so |
| Rows of `apisix:TestSetWeight` and `traefik:TestSetWeight`: "it passed with the update taken out of the code" is true of one subtest only | Corrected: the rows say which subtest passed and which did not |
| Row of `smi:TestCreateTrafficSplitForMultipleBackends`: the component test creates with two backends and reaches four by a patch | The row says what reaches a cluster at which version. At v1alpha2 and v1alpha3 the new test creates the TrafficSplit with the two backends of an experiment; at v1alpha1 it is as the review says |
| Row of `appmesh:TestSetWeightWithInvalidRoutes` leaves out that the old test read the error from `SetWeight` | Corrected, with the gap above |
| Four tests that stay lost `assert.Len(t, actions, 0)` with the lines that built the fake | So it is, and `body-exceptions.yaml` says it. What stands in for the assertion is that the router has no client: a call ends the run of the package in a panic, where the old line failed one test. Left so |
| `ambassador:TestGetMappingGVR` leaves the setting of the process changed and fails when it is run twice | It is as upstream has it and was not touched |
| Replacement tests that pin something that looks like a defect | None is changed and none has a fix plan. They are listed on the results page of these packages, among the behaviour the maintainer may want changed |
| Housekeeping for the deletion: unused imports, the `fakeClient` type of `ambassador_test.go`, the `mocks` packages of APISIX and Traefik | Done with the deletion: the commit that deletes the 26 tests takes the imports and the helpers that only they used with them. What becomes of the two `mocks` packages is said there |
| Much rests on tests the review could only read; the component tests skip when their kind is not served | The 14 component tests and the three scenarios that had been skipping ran on the fork before the review was read: 3 of 3 passes on four Kubernetes versions (run 46435303390, `313184db`). The seeded bugs were then run on a cluster with these tests: 35 of the 37 are caught there (run 46446170485). In CI a test that skips and is not on the list of expected skips fails the run; on a cluster of one's own without the CRDs they skip, as the Istio tests do |
