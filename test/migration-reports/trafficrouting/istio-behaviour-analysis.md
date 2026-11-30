<!--
This review was written by a separate agent that had the code, the old tests,
the tests named for them in test/migration-ledger.yaml and the rows of the
ledger, and not the author's survey, fix plans or reasoning. It is committed
as it was written. Paths under "scratchpad" in it are the review's own
working files, which are not in the repository. What was done about each of
its points is in "Resolution" at the end, which the author of the tests
added. The review is of the tree at `5fc66f05`; several things it describes
are no longer so.
-->

# Review: Istio router unit tests to be deleted (commit `5fc66f05`)

**Bottom line.** Of the 66 tests to delete, 46 are equivalent, 19 are partial, 1 (`TestRun`) has nothing to cover, and none is uncovered or unreviewed. Seven of the 19 partials are only incomplete ledger rows, because the behaviour is asserted by a cluster test the row does not name. The other twelve assert something no remaining test asserts:

- **Eight rows:** that `SetWeight` returns the error the weight logic finds.
- **Two rows:** that each VirtualService gets the routes of its own entry.
- **Two rows:** one `return err` in `RemoveManagedRoutes`.

The first group and four of the row-incomplete ones share one cause: the two weight tables call `reconcileVirtualService`, not `applyWeight`, the function that was extracted for them. A two-line change to the tables closes most of it; I ran that change.

The extractions change no behaviour. The 19 tests that stay are free of fakes.

**How I worked.**
- Worktree at `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-istio/work`, detached at `5fc66f05`; all line numbers are of that commit.
- The package passes unmutated.
- "ran" means I broke the production line in the worktree and ran the old test and the named unit tests, each in its own process (51 mutations). Both failed unless the row says otherwise.
- "by reading" covers every cluster test.
- The main checkout moved to `1e874d4d` during the review (more rows in `TestWeightsOfAVirtualService`, `defer s.ReportPanic()` in the router tests). I reviewed `5fc66f05`. The later commit touches none of the gaps: the tables still call `reconcileVirtualService`, and the ledger section is unchanged.

**File legend.**
- L = `rollout/trafficrouting/istio/istio_logic_test.go`
- M = `rollout/trafficrouting/istio/istio_managed_routes_logic_test.go`
- R = `test/e2e/istio_router_test.go`
- C = `test/e2e/istio_controller_test.go`
- V = `test/e2e/rollout_controller_test.go`
- I = `test/e2e/istio_test.go`
- H = `test/e2e/header_route_test.go`
- X = `test/e2e/mirror_route_test.go`
- F = `test/e2e/controller_faults_test.go`

## 1. Table

| # | test | what it asserts | asserted now | verdict | how |
|---|---|---|---|---|---|
| 1 | TestGetReferencedVirtualServices | The one VirtualService a Rollout names is missing: the error is `…istio.virtualService.name: Invalid value: "<name>": virtualservices.networking.istio.io "<name>" not found`. | V:368-372, whole condition message at V:412 | equivalent | by reading; ran on old: another text fails it |
| 2 | TestGetReferencedMultipleVirtualServices | Two named, the second missing: the same error under `virtualServices.name`. | V:373-377, V:412 | equivalent | by reading; ran on old: wrong field path fails it |
| 3 | TestSyncDestinationRule | (a) Rule managed by a Rollout that still names it: no write, Rollout enqueued. (b) Rollout no longer names it, (c) Rollout gone: one update (content not looked at), not enqueued. | (a) left as written R:636-638; reconcile shown by the hash put back C:104-111. (b) annotation and both hashes gone I:221-239. (c) F:61-75 | equivalent on outcomes | by reading; ran on old (see below) |
| 4 | TestRun | No assertion. Fails only if `Run` never returns. | nowhere | nothing to cover (see 3.1) | ran: a worker that never reports stopping times it out; no workers at all passes |
| 5 | TestHttpReconcileMultipleDestRule | By subset, with an additional subset at 20: stable 70, canary 10, the additional one stays 20. | L:213, L:300-301 | equivalent | ran |
| 6 | TestHttpReconcileHeaderRouteHostBased | Header route goes first with the canary alone at 100; primary and secondary follow; a step without a match takes it out. | M:193 (M:570); written and removed by the controller H:43-49, H:60-64 | equivalent | ran |
| 7 | TestHttpReconcileHeaderRouteSubsetBased | With a DestinationRule the header route goes to the rule's host and canary subset. | M:226; host read from the cluster R:398-402 | equivalent | ran |
| 8 | TestHttpReconcileHeaderRouteWithExtra | Header route takes port 8443; retries and corsPolicy of the other routes stay, also after RemoveManagedRoutes. | M:238; R:430-435, R:453-458 | equivalent | ran |
| 9 | TestReconcileUpdateHeader | SetHeaderRoute writes the VirtualService (one update, object not read). | R:398-413, R:430-435, R:459-464; H:43-49 | equivalent | by reading |
| 10 | TestReconcileUpdateVirtualService | SetWeight(10) on a named HTTP route writes (object not read). | L:145; R:229-235 | equivalent | by reading |
| 11 | TestTlsReconcileUpdateVirtualService | SetWeight(10) writes a VirtualService that has only tls routes. | L:150 gives the weights and "something to write". That SetWeight goes on when there are no http routes is not in the named test; it is in I:136-143 (TestIstioHostSplitOnlyTls). | partial (row incomplete) | ran: old fails, all new unit tests pass |
| 12 | TestTcpReconcileUpdateVirtualService | The same for tcp only. | L:155; the same line as #11, exercised for tls-only at I:136-143. No test writes to a tcp-only VirtualService. | partial (row incomplete) | ran, as #11 |
| 13 | TestReconcileNoChanges | SetWeight at the weight it has: a read, no write. | L:162; no event R:237-241 | equivalent | ran: old fails, L passes, M fails (M:541, M:564); cluster by reading |
| 14 | TestReconcileVirtualServiceExperimentStep | SetWeight with an experiment destination, with its weight changed, and without it: a write each time (object not read). | Decisions L:329-334 (L:341-343). That SetWeight passes the destinations on is not in the named test; it is in I:395-406 (TestIstioHostSplitExperimentStep). | partial (row incomplete) | ran: destinations dropped in applyWeight, old fails, all new unit tests pass |
| 15 | TestHostSplitExperimentStep | Experiment Service becomes a destination at 20 off stable (70/10/20); without it 90/10. | L:329, L:333 | equivalent | by reading (old and new call the same function) |
| 16 | TestHostSplitExperimentStepMultipleServicesRemoved | Two experiment destinations added, both removed, 90/10 left. | L:332-333 (L:341) | equivalent | ran |
| 17 | TestTlsReconcileNoChanges | TLS route at the weight: no write. | L:166; the no-write step is generic, M:541/564 and R:237-241 | equivalent | ran, as #13 |
| 18 | TestTcpReconcileNoChanges | The same for TCP. | L:170 | equivalent | ran, as #13 |
| 19 | TestReconcileInvalidValidation | SetWeight returns `HTTP Route 'route-not-found' is not found in the defined Virtual Service.` | L:240 asserts it of `reconcileVirtualService`; V:378-386 asserts the text as an InvalidSpec condition (validation, not SetWeight). That SetWeight returns it: nowhere. | partial | ran (see G1) |
| 20 | TestTlsReconcileInvalidValidation | The same for the TLS port. | L:250; SetWeight: nowhere | partial | ran |
| 21 | TestTcpReconcileInvalidValidation | The same for the TCP port. | L:255; SetWeight: nowhere | partial | ran |
| 22 | TestReconcileVirtualServiceNotFound | SetWeight on a missing VirtualService: NotFound. | R:256-262, R:245-249; Warning event R:264-267 | equivalent | by reading |
| 23 | TestReconcileAmbiguousRoutes | SetWeight returns the "exactly one route" error for http. | L:260; SetWeight: nowhere | partial | ran |
| 24 | TestTlsReconcileAmbiguousRoutes | The same for tls. | L:270; SetWeight: nowhere | partial | ran |
| 25 | TestTcpReconcileAmbiguousRoutes | The same for tcp. | L:275; SetWeight: nowhere | partial | ran |
| 26 | TestHttpReconcileInferredSingleRoute | One unnamed route, none named: SetWeight(10) writes 90/10. | L:184; R:229-231 | equivalent | by reading |
| 27 | TestTlsReconcileInferredSingleRoute | The only TLS route, no port named: written 90/10. | L:194; the write on a tls-only VirtualService is not in the named test, it is in I:136-143 | partial (row incomplete) | ran, as #11 |
| 28 | TestTcpReconcileInferredSingleRoute | The same for TCP. | L:199; as #12 | partial (row incomplete) | ran, as #11 |
| 29 | TestReconcileInferredSingleRoute | One route of each kind, none named: all three 90/10. | L:204 | equivalent | ran |
| 30 | TestType | `Type()` equals the constant `Type`. | L:673-675 (the literal "Istio") | equivalent, new is stronger | ran: another name passes old, fails new |
| 31 | TestUpdateHashAdditionalFieldsWithListers | Hashes and annotation written; trafficPolicy of rule and subset and other labels kept; exact JSON of the object. | L:645-668 (same JSON), L:593; R:615-634 | equivalent | ran |
| 32 | TestUpdateHashWithListers | Bare rule gets annotation and both hashes. | L:552; I:185-203, F:41-52 | equivalent | ran |
| 33 | TestUpdateHashNoChange | Rule that has them: nothing written. | L:557; R:653-656 | equivalent | by reading |
| 34 | TestUpdateHashWithoutListers | The same write, read with a GET. | R:620-624, R:649-652 (router built without listers) | equivalent | by reading; ran on old |
| 35 | TestUpdateHashDestinationRuleNotFound | Error `destinationrules… "x" not found`, nothing written. | R:658-663 (NotFound and Warning). The exact text is not asserted there; the same return path is asserted unwrapped at R:749. | equivalent | by reading |
| 36 | TestUpdateHashWithAdditionalDestinations | Subset per experiment destination: one added, a second added, the first removed. | L:599, L:605, L:612 for what the rule becomes. That UpdateHash passes the destinations on is not in the named test; it is in I:470-476 (TestIstioSubsetSplitExperimentStep). | partial (row incomplete) | ran: destinations dropped in UpdateHash, old fails, all new unit tests pass |
| 37 | TestMultipleVirtualServiceReconcileNoChanges | Two VirtualServices, each with its own named routes, at the weight: no error, no write. | L:174, L:178 (entry chosen by the test); R:237-241 (two entries that name nothing). That each gets its own entry's routes: nowhere. | partial (minor) | ran: every VirtualService given the first entry, old fails, new unit tests pass; cluster by reading |
| 38 | TestMultipleVirtualServiceReconcileUpdateVirtualServices | The same two at weight 10: both updated. | R:229-235 (identical entries); pairing: nowhere | partial (minor) | ran, as #37 |
| 39 | TestMultipleVirtualServiceReconcileInvalidValidation | SetWeight returns the route-not-found error with two VirtualServices. | L:245; SetWeight: nowhere | partial | ran |
| 40 | TestMultipleVirtualServiceReconcileVirtualServiceNotFound | Second VirtualService missing: NotFound. | R:243-254 | equivalent | by reading |
| 41 | TestMultipleVirtualServiceReconcileAmbiguousRoutes | SetWeight returns the ambiguous error with two VirtualServices. | L:265; SetWeight: nowhere | partial | ran |
| 42 | TestMultipleVirtualServiceReconcileInferredSingleRoute | Two VirtualServices with one unnamed route each: both written 90/10. | R:224-235 | equivalent | by reading |
| 43 | TestHttpReconcileMirrorRoute | Mirror route first with the weighted destinations, mirror to canary at 100%; removed without a match; a second at 90%; RemoveManagedRoutes leaves two. | M:254; X:42-55, X:80-85 | equivalent | ran |
| 44 | TestSingleTlsRouteReconcile | tls-only VirtualService: SetWeight(30) gives 70/30; RemoveManagedRoutes returns no error. | L:150, I:136-143; M:731, I:152-159 | equivalent | ran; cluster by reading |
| 45 | TestHttpReconcileMirrorRouteWithExtraFields | Mirror route's destinations keep port 8443; other routes keep retries and corsPolicy. | M:286; R:437-443 | equivalent, new also has the mirror's port | ran: mirror without port passes old, fails new |
| 46 | TestHttpReconcileMirrorRouteOrder | Three mirror routes come in managedRoutes order; weight 40 set in them; one removed; all removed. | M:313 | equivalent | ran |
| 47 | TestHttpReconcileMirrorRouteOrderSingleRouteNoName | The same chain with one unnamed route and none named. | M:419; it also pins that the unnamed route stays 70/30 after weight 40, which the old test did not look at | equivalent | ran |
| 48 | TestHttpReconcileMirrorRouteSubset | With a DestinationRule: mirror is the rule's host and canary subset; copied destinations keep subsets. | M:298; R:404-409 | equivalent | ran |
| 49 | TestReconcileUpdateMirror | SetMirrorRoute writes (one update). | R:404-413, R:437-443, R:459-464; X:42-55 | equivalent | by reading |
| 50 | TestReconcileHeaderRouteAvoidDuplicates | The same header route set twice is there once. | M:209 | equivalent | ran |
| 51 | TestUpdateHashNoReadyReplicaSets | Canary ReplicaSet not available: error "delaying destination rule switch", nothing read or written. | L:376, L:457-462 (no client in the router) | equivalent | ran |
| 52 | TestUpdateHashReadyReplicaSets | Rule already current, ReplicaSet available: no error, nothing written. | Named test only says "does not wait" (L:372, L:395). "Nothing to send" is L:557 and R:653-656. | partial (row incomplete) | by reading |
| 53 | TestUpdateHashAbortScenarios | (a) Canary unavailable: delay. (b) Only another ReplicaSet unavailable: written. (c) Aborted, empty canary hash: written. | (a) L:376, L:461. (b) L:391, L:552. (c) L:403, L:413, L:583 | equivalent, new is stronger on abort | ran |
| 54 | TestShouldDelayDestinationRuleUpdate | Five cases of when the switch waits, and for which ReplicaSet. | L:372-418 (L:455-456) | equivalent | ran |
| 55 | TestUpdateHashInvalidDestinationRule | The rule the Rollout names is missing: error that names it. | R:658-663 | equivalent | by reading |
| 56 | TestRemoveManagedRoutesWithHeaderRoutes | Header-step routes and managedRoutes go; primary and the user's route stay. | M:683 | equivalent | ran |
| 57 | TestRemoveManagedRoutesVirtualServiceNotFound | Missing VirtualService: no error, nothing written. | R:256-269 | equivalent | by reading |
| 58 | TestRemoveManagedRoutesMultipleVirtualServicesWithOneNotFound | Three named, the middle one missing: no error, the third is still looked at. | R:274-300 (first and third cleaned, events in order) | equivalent, new is stronger | by reading |
| 59 | …WithHeaderRoutesAndNoManagedRoutes | Header-step route goes although managedRoutes is empty. | M:697 | equivalent | ran |
| 60 | …WithMirrorRoutesAndNoManagedRoutes | The same for a mirror step. | M:704 | equivalent | ran |
| 61 | …WithInvalidStepRouteEntriesAndNoManagedRoutes | http entry that is no route, with steps: no error, nothing written. | M:737 (M:770-773) | equivalent | ran |
| 62 | …WithoutManagedRoutesOrStepRoutes | Nothing to remove: no write. | M:724 | equivalent | by reading |
| 63 | …WithInvalidHTTPRoutes | RemoveManagedRoutes returns "failed to get http routes…". | M:749 asserts it of `removeManagedRoutesFrom`; that RemoveManagedRoutes returns it: nowhere | partial (one `return err`) | ran: error passed over, old fails, new unit tests pass |
| 64 | …WithInvalidManagedRouteEntries | RemoveManagedRoutes returns "failed to split…". | M:743; as #63 | partial (one `return err`) | ran |
| 65 | TestRemoveManagedRoutesReturnsGetError | A read that fails other than NotFound: error "failed to get virtual service". | R:746-747 | equivalent | by reading |
| 66 | TestRemoveManagedRoutesReturnsUpdateError | A refused update: error "failed to update kubernetes virtual service". | R:733-734; C:140-158 | equivalent | by reading |

Notes on rows 1–3:
- **Rows 1 and 2.** The old tests ran the branch for an informer that has not synced, which reads with a GET (`rollout/trafficrouting/istio/controller.go:210`). The cluster test runs the lister branch. The asserted text is the same, but none of the named tests runs line 210 any more.
- **Row 3.** The old test fails when the controller cleans a rule that is still named, never enqueues, or enqueues after a clean. It passes when the clean leaves the hash labels or the annotation; the cluster tests assert both are gone. "Not enqueued after a clean" is asserted nowhere; it is a flag with no outcome of its own.

## 2. Gaps

**G1 — rows 19, 20, 21, 23, 24, 25, 39, 41 (asserted nowhere).** Missing: that `SetWeight` returns the error the weight logic finds.
- `TestWeightsOfAVirtualService` calls `reconcileVirtualService` (L:287). `SetWeight` calls `applyWeight`, which calls that. No test calls `applyWeight` or `SetWeight` with a failing case.
- Ran: an error wrapped in `applyWeight`, swallowed in `applyWeight`, or passed over in `SetWeight` fails all eight old tests and no new unit test.
- No cluster test has such a VirtualService at SetWeight time. V:378-386 is validation.
- Smallest closure:
  - At L:287 call `r.applyWeight(entry, before, tt.weight, tt.extra...)`, and when `err == nil && !modified` assert the object is nil and use `before`. I ran this: the table passes as it stands and then fails for the wrap and the swallow.
  - For `SetWeight`'s own `return err`, add one block after R:241: a Rollout whose entry names a route `vsvc-a` does not have, `assert.EqualError(router.SetWeight(10), "HTTP Route 'route-not-found' is not found in the defined Virtual Service.")`, routes unchanged, no event. Not run.

**G2 — rows 11, 12, 27, 28 (row incomplete).** Missing in the named test: that a weight is written to a VirtualService without http routes. `applyWeight` passes over "spec.http not found" from `orderRoutes`.
- Ran: without that, the four old tests and `TestSingleTlsRouteReconcile` fail, and all four new tables pass.
- Asserted for tls-only by `TestIstioHostSplitOnlyTls` (I:136-143). For tcp-only by no test, though the line does not tell the two apart.
- Closure: the L:287 change above (ran: the table then fails for this). Add `covered: test/e2e:TestIstioHostSplitOnlyTls` to rows 11 and 27.

**G3 — rows 37, 38 (asserted nowhere, minor).** Missing: that each VirtualService is set with the routes of its own entry.
- The old tests used `vsvc1: [primary, secondary]` and `vsvc2: [blue-green]`. Ran: giving every VirtualService the first entry fails both.
- R:226 uses two entries that name nothing; L:174/178 lets the test choose the entry.
- Closure: in R:224-227 give `vsvc-a` and `vsvc-b` differently named routes and name them in the entries.

**G4 — rows 63, 64 (asserted nowhere, one line).** Missing: that `RemoveManagedRoutes` returns the error of `removeManagedRoutesFrom`.
- It cannot be closed in a cluster test: the CRD of the tests types `spec.http` as a list of objects (`test/e2e/crds/istio.yaml:4268`), so the API server refuses such a VirtualService.
- Closure: none without a fake. Say so in the two rows' `note:`.

**G5 — rows 14, 36 (row incomplete).** Missing in the named tests: that `SetWeight` and `UpdateHash` pass the experiment's destinations on.
- Closure for 14: add `covered: test/e2e:TestIstioHostSplitExperimentStep`. Or at L:338 call `r.applyWeight(virtualServiceOf(ro, 0), vsvc, 10, step.extra...)` and keep `vsvc` when not modified (ran: passes as is, fails when the destinations are dropped).
- Closure for 36: add `covered: test/e2e:TestIstioSubsetSplitExperimentStep`.

**G6 — row 52 (row incomplete).** `TestDestinationRuleSwitchWaitsForItsReplicaSets` calls `UpdateHash` only when it waits. Add `TestDestinationRuleARolloutWants` and `TestIstioRouterWritesTheHashesIntoItsDestinationRule` to the row.

## 3. Wrong or weak

1. **`TestRun`, the reason for dropping it is half wrong.**
   - "Fails as a whole when the controller … does not stop" does not hold for the Istio controller. `rollout/controller.go:377-384` starts `go c.IstioController.Run(ctx)` and waits only for `ShutDownWithDrain`.
   - So `InProcessController.Stop` (`test/fixtures/controller.go:223-233`) does not notice an Istio controller that never returns. That is the one thing the old test fails for.
   - "Does not start" is covered indirectly: I:221-239, F:61-75 and C:104-111 need its workers.
2. **`TestWeightsOfAVirtualService` and `TestWeightsOfAnExperimentInAVirtualService` cannot fail for anything in `applyWeight`.** That covers the error it returns, the http-less case and the destinations it passes on (G1, G2, G5). Its ordering and its "nothing to write" are covered only by `TestHeaderAndMirrorRoutesOfAVirtualService`.
3. **Resourceversion comparisons cannot show "no update was sent".**
   - By the test's own account (R:640-643), an update that changes nothing leaves the resourceVersion as it is. This affects R:240, R:305, R:417, R:646, R:655 and R:752.
   - What carries it is the events: R:241, R:306, R:656, R:734, R:737. R:646 and R:417 have none.
   - The note on `TestReconcileNoChanges` cites the weak assertion.
4. **`TestIstioPutsBackWhatIsChangedByHand`** changes the rule (C:105) right after seeing the weights put back, without waiting for the controller to be at rest. The fixture's own doc warns about this (`test/fixtures/when.go:677-691`). A reconcile still queued from the controller's own write could put the hash back. This is unlikely (milliseconds against a 250 ms poll), but the test is not strict proof of the enqueue. A `WaitForUnchanged` before C:105 would make it one.
5. **`TestRolloutInvalidSpec`** adds its Istio rows only `if s.IstioEnabled` (V:340). Without the CRDs it passes without them and says nothing. CI installs them (`.github/workflows/testing.yaml:305-309`).
6. **Replacement tests that pin what looks like a defect.** All are commented "What the code does"; none is worded as intended. Only the first two have a KnownFailure test stating the intent.
   - M:419 and M:479: with a mirror route present, a Rollout that names no route sets weights in the mirror routes only (KnownFailure C:254).
   - M:461: next to a header route, the weight is silently not set (KnownFailure C:290).
   - M:473: `SetMirrorRoute` panics "index out of range [0] with length 0", pinned with `wantPanic`. My transcript shows the same panic for a VirtualService with two named routes and none named in the Rollout.
   - L:567 and R:640-646: a rule whose subset has a field of its own is sent again, with an event, on every `UpdateHash`.
   - L:621: a user's subset is removed from the rule.
   - L:629: an experiment destination without a hash gives two subsets of one name.
   - M:718: a step route that is not there counts as a change, so a write and an event on every `RemoveManagedRoutes`.
   - M:731: a VirtualService without http routes ends the removal for those after it.
   - L:227: an unknown destination at weight 0 stays.
   - R:243-254: the first VirtualService is already written when the second is found missing.
7. **Old tests that assert other than their name (nothing lost).**
   - `TestUpdateHashReadyReplicaSets`: its ReplicaSet has no hash label, so readiness plays no part.
   - `TestUpdateHashAbortScenarios`, abort case: passes with the abort rule removed (ran); L:413-421 fails.
   - `TestHostSplitExperimentStep`: its "delete" half starts from the original object.
   - `TestReconcileVirtualServiceExperimentStep`: passes when an existing experiment destination's weight is not changed (ran); L:331 fails.
8. **Extractions: no behaviour change found.**
   - By reading the diff: same calls, order, early returns and texts.
   - By transcript: 200 cases of 16 router calls each against a fake client, covering calls with their objects, errors, events and final objects. They include the destination-rule-host errors whose strings were rebuilt. The transcript is byte-identical between upstream `istio.go` and the changed one.
   - Only difference: `SetMirrorRoute`'s destination-rule-host error is now one `Errorf` with the same text, so its unwrap chain is one shorter.
9. **The 19 that stay: all free of a fake client, lister or recorder.** Each builds `&Reconciler{rollout: …}` or calls a function with values.

## 4. Counts

| verdict | count | rows |
|---|---|---|
| equivalent | 46 | all others |
| partial, asserted nowhere | 12 | 19, 20, 21, 23, 24, 25, 37, 38, 39, 41, 63, 64 |
| partial, row incomplete | 7 | 11, 12, 14, 27, 28, 36, 52 |
| not covered | 0 | |
| nothing to cover | 1 | 4 (TestRun) |
| not reviewed | 0 | |

Everything is in `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-istio/work/.rv/`:
- `out1.txt`, `outA.txt`, `out2.txt`, `out3.txt` — mutation results
- `out-closure.txt` — the table change tried
- `transcript-old.txt`, `transcript-new.txt` — the two transcripts

The worktree has no tracked changes.

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `5fc66f05`. What was changed for it is in `b2ef9e7b`.

| Point of the review | What was done |
|---|---|
| G1, rows 19 to 21, 23 to 25, 39, 41: that `SetWeight` returns the error the weights find is asserted nowhere | The two tables of weights call `applyWeight`, the function `SetWeight` calls, where they called the function below it: an error that is swallowed or wrapped on the way up fails the table (5 of 5 mistakes seeded into `applyWeight`). `SetWeight`'s own return is one step of `TestIstioRouterSetsWeightsInItsVirtualServices`: a route that is not there, the error handed back as it is, nothing sent. The eight rows name that test too |
| G2, rows 11, 12, 27, 28: a weight written to a VirtualService without http routes | The tables cover it now, through `applyWeight`: taking out its exception for "no http routes" fails them. Rows 11 and 27 also name `TestIstioHostSplitOnlyTls` |
| G3, rows 37, 38: that each VirtualService is set with the routes of its own entry | A step of `TestIstioRouterSetsWeightsInItsVirtualServices`: two VirtualServices whose routes have different names, each named in its own entry; each gets the weight in that route and in no other |
| G4, rows 63, 64: one `return err` of `RemoveManagedRoutes` | Not closed, and the two rows say so. The error is asserted of the function that finds it; the line that passes it on can only be reached with an object an API server with the Istio CRDs refuses |
| G5, rows 14, 36: that the experiment's destinations are passed on | The table of an experiment calls `applyWeight`, which fails it when they are dropped. The rows name `TestIstioHostSplitExperimentStep` and `TestIstioSubsetSplitExperimentStep` |
| G6, row 52 | The row names `TestDestinationRuleARolloutWants` and `TestIstioRouterWritesTheHashesIntoItsDestinationRule` |
| 3.1, the reason for dropping `TestRun` is half wrong | Corrected: the row now says what is lost, that `Run` returns once its context is cancelled, and that the e2e harness does not wait for this controller. It stays proposed as dropped; whether that is accepted is the maintainer's call |
| 3.2, the tables of weights cannot fail for anything in `applyWeight` | As G1 |
| 3.3, a resourceVersion cannot show that no update was sent | A component test can now record the writes its component sends (`RecordingDynamicClient`). The Istio router tests assert the exact writes of every call and that a call with nothing to do sends none. The comparisons of resourceVersions that are left say "changed", not "written" |
| 3.4, `TestIstioPutsBackWhatIsChangedByHand` changes the rule while a reconcile may still be on its way | Each change is made when the VirtualService and the DestinationRule have been unchanged for two seconds |
| 3.5, the Istio rows of `TestRolloutInvalidSpec` are there only with the CRDs | Left as it is: so is every Istio test, and CI installs the CRDs |
| 3.6, tests that pin what looks like a defect | The two about weights and the one about the rule that is sent again have fix plans (`fix-plans/istio-weight-not-set-next-to-a-managed-route.md`, `fix-plans/istio-destinationrule-sent-again-on-every-reconcile.md`); the first has two known-failure tests that state what should happen. The others are listed in `istio-results.md`. The panic with two named routes and none named in the Rollout: validation refuses such a Rollout before a step runs |
| Rows 1 and 2: the read with a GET, before the informer has synced, is run by no named test | Said in the two rows. It is one of the three blocks in `istio-coverage-gap-after.txt` |
| Row 3: "not enqueued after a clean" is asserted nowhere | Said in the row: it has no outcome of its own |
| 3.7, old tests that assert other than their name | Nothing to do |
| 3.8, the extractions | Nothing to do: no change of behaviour found |
