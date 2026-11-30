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

# Review of `b47ba327`: are the old ALB and nginx router unit tests safe to delete?

**Verdict: not yet.** Four of the 45 tests assert something that no test asserts afterwards, and two more lose one narrow case. The other 39 are covered, three of them only by tests their row does not name and one by a test its row does not name at all. I found no behaviour change in the extractions and no fake in any test that stays.

## How I worked

- **Worktree:** `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-albnginx/work`, detached at `b47ba327`, clean at the end. It is still registered with the repository; `git worktree remove` takes it out.
- **Baseline (ran):** both packages pass unmutated: alb 47 top-level tests, nginx 28. All 34 + 11 tests to delete pass. `alb_test.go`, `nginx_test.go` and `service_helper_test.go` are identical to `b8d4cc3e`.
- **Mutations (ran):** one production line changed at a time, then `go test -p 2 ./rollout/trafficrouting/<pkg>/ -run '^(old|new names)$' -count=1 -v`, file restored. Helper: `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-albnginx/mutate.sh`.
- **Cluster tests:** judged by reading only. I did not compile or run `test/e2e`; the brief limits what may be run.
- **Not read:** `test/migration-reports/`, other scratchpad directories, commit messages (one subject line was printed by `git worktree add`; I did not use it).

Abbreviations for file:line references, all relative to the worktree:

| Short | File |
|---|---|
| LA | `rollout/trafficrouting/alb/alb_logic_test.go` |
| LN | `rollout/trafficrouting/nginx/nginx_logic_test.go` |
| EA | `test/e2e/alb_router_test.go` |
| EN | `test/e2e/nginx_router_test.go` |
| EC | `test/e2e/ingress_router_controller_test.go` |
| AWS | `test/e2e/aws_test.go` |
| IC | `test/e2e/ingress_controller_test.go` |

### Mutation runs

For alb the run set was the 34 old tests plus the 8 logic tests; for nginx the 11 old, the 3 logic and the 14 staying tests.

| Run | Line changed | Tests that failed |
|---|---|---|
| M1 | `alb.go:82` `Type()` returns `"X"` | old `TestType`, `TestTypeMultiIngress`; new `TestWhatTheRouterAnswersWithoutAnIngress` |
| M2 | `alb.go:109` error of `weightPatch` dropped (`return nil`) | old `TestErrorOnInvalidManagedBy` only; no new test |
| M3 | `alb.go:102` error of the cache read dropped | old `TestIngressNotFound`, `TestIngressNotFoundMultiIngress`, `TestServiceNotFoundInIngress`, `TestServiceNotFoundInMultiIngress`, `TestErrorOnInvalidManagedByMultiIngress`; no new test |
| M4 | `alb.go:253` `VerifyWeight` does not pass the additional destinations on | old `TestVerifyWeightWithAdditionalDestinations`, `…MultiIngress` only; no new test |
| M5 | `alb.go:311` verdict counts 0 destinations | same two; no new test |
| M6 | `alb.go:305` destinations not given to the per-Ingress check | same two; no new test |
| M7 | `alb.go:318` `==` becomes `>=` | new `TestWeightsVerified` only; no old test |
| M8 | `alb.go:146` rules check off (`if false`) | new `TestWeightPatchOfAnIngress` only; both old `TestServiceNotFound…` pass |
| M9 | `alb.go:646` early return of `RemoveManagedRoutes` off | new `TestWhatTheRouterAnswersWithoutAnIngress` only; old `TestSetMirrorRoute*` pass |
| M10 | `alb.go:272` "has its load balancer" early return off | new `TestWhenTheWeightsAreVerified`; old `TestVerifyWeight`, `TestVerifyWeightMultiIngress` |
| M11 | `alb.go:111` patch sent although nothing modified | old `TestNoChanges`, `TestNoChangesMultiIngress`; no new test |
| M12 | `alb.go:309` per-Ingress counts not added up | the four old `TestVerifyWeight*`; no new test |
| M13 | `alb.go:612` two matches on one header not merged | new `TestHeaderRoutePatchOfAnIngress` only; old `TestSetHeaderRouteWithDuplicateHeaderNameMatches` passes |
| M14 | `alb.go:122` error of the patch dropped | old `TestErrorPatching`, `TestErrorPatchingMultiIngress`; no new test |
| M15 | `alb.go:113` `return nil` becomes `continue` (the fix of the known defect) | nothing, old or new |
| M16 | `alb.go:191` error of `headerRoutePatch` dropped | nothing, old or new |
| M17 | `alb.go:363` `status.alb.ingress` not written | new `TestWeightsOfAnIngressAtAWS`; old `TestVerifyWeight`, `TestVerifyWeightWithAdditionalDestinations` |
| N1 | `nginx.go:60` `Type()` returns `"X"` | old `TestType`; new `TestWhatTheRouterAnswersWithoutAnIngress` |
| N2 | `nginx.go:296` error of `canaryIngress` dropped | old `TestReconcileStableIngressFoundWrongBackend` (it then panics the binary). Re-run without the old tests: all 17 logic and staying tests pass |
| N3 | `nginx.go:350` ownership check off | new `TestPatchOfACanaryIngress` only; old `…FoundNoOwner` and `…FoundBadOwner` pass |
| N4 | `nginx.go:322` error of `canaryIngressPatch` dropped | old `…FoundNoOwner`, `…FoundBadOwner`; no new test |
| N5 | `nginx.go:276` error of the stable-Ingress read dropped | old `TestReconcileStableIngressNotFound`; no new test |

One further nginx run (`nginx.go:302`) was inconclusive: an old test panicked the binary. I draw nothing from it.

## 1. Table

"One name" means a Rollout with `alb.ingress` or `nginx.stableIngress`; "several" means `ingresses` or `stableIngresses`. G1–G4 refer to section 2.

### `rollout/trafficrouting/alb`

| Test | What it asserts | Where that is asserted now | Verdict | How |
|---|---|---|---|---|
| `TestType` | A router for a Rollout with one Ingress is built without error and answers "ALB". | LA:67-70 | equivalent | ran M1 |
| `TestTypeMultiIngress` | The same for several Ingresses. | LA:62-70 (second subtest) | equivalent | ran M1 |
| `TestIngressNotFound` | One name, not in the cache: `SetWeight(10)` returns NotFound. | EA:313-319 and EA:321-330, both for several names. Controller side: `test/e2e/rollout_controller_test.go:278-282`, `rollout/references_logic_test.go:182`. | **partial**: no named test has `SetWeight` fail for a one-name Rollout (G4) | reading; M3 |
| `TestIngressNotFoundMultiIngress` | Several names, none in the cache: NotFound. | EA:313-319 (also no write, no event) | equivalent | reading; M3 |
| `TestServiceNotFoundInIngress` | Named for an Ingress without a rule for the root Service. Asserts only that `SetWeight` returns some error, and that error is NotFound: its Ingress is in the cache of the other API version. | The named LA:534-540 asserts what the test is named for, on `weightPatch`. What it asserted is at EA:313-319, which the row does not name, and for several names only (G4). | **not covered by the named test; row wrong** | ran M3, M8 |
| `TestServiceNotFoundInMultiIngress` | Same name; asserts some error; it is NotFound for the first of two names the test never built. | EA:313-319; named-for part LA:534-540 | equivalent | ran M3, M8 |
| `TestNoChanges` | One Ingress at the weight: no error, nothing written. | LA:308-313; EA:285-288 (no write, no event) | equivalent | reading; M11 |
| `TestNoChangesMultiIngress` | Two Ingresses at the weight: no error, nothing written. Passes although the call ends at the first. | LA:308-313; EA:308-311. The Ingress behind it: EA:336-359, a known failure. | equivalent | reading; M11, M15 |
| `TestErrorOnInvalidManagedBy` | One Ingress whose managed-annotations list is `test`: `SetWeight` returns an error (any). | LA:515-524, LA:969-975, LA:1180-1185 assert the error text of the three patch functions. That `SetWeight` returns it: **nowhere**. | **partial** (G1) | ran M2 |
| `TestErrorOnInvalidManagedByMultiIngress` | Named for a bad list on the second Ingress; asserts some error; it is NotFound for a name the test never built. | EA:313-319; named-for part LA:515-524 | equivalent (for what it asserted) | ran M3 |
| `TestSetInitialDesiredWeight` | Ingress without annotations: no error, one write. | LA:291-300; EA:276-283 (annotations, event, `patch ingresses/first`) | equivalent | reading |
| `TestSetInitialDesiredWeightMultiIngress` | Two Ingresses, one without annotations and one at 5: no error, both written. | EA:296-306; AWS:164-189 | equivalent | reading |
| `TestSetWeightPingPong` | Ping/pong behind a root Service, pong stable: no error, one write. | LA:370-389; AWS:71-96 | equivalent | reading |
| `TestSetWeightPingPongMultiIngress` | The same for two Ingresses: two writes. | LA:370-389; EA:296-306; AWS:164-189 | equivalent | reading |
| `TestUpdateDesiredWeightWithStickyConfig` | The Ingress's action has stickiness, the Rollout none; 5 to 10: no error, one write. Asserts nothing about stickiness. | LA:468-477 (and 426-467). The write itself is at EA:290-294, not named by this row. | equivalent | reading |
| `TestUpdateDesiredWeightWithStickyConfigMultiIngress` | The same for two: two writes. | LA:468-477; EA:296-306 | equivalent | reading |
| `TestUpdateDesiredWeight` | 5 to 10: no error, one write. | LA:301-307; EA:290-294 | equivalent | reading |
| `TestUpdateDesiredWeightMultiIngress` | Two Ingresses: two writes. | EA:296-306; AWS:164-189 | equivalent | reading |
| `TestErrorPatching` | One name; the patch fails: `SetWeight` returns an error (any) after one attempt. | EA:518-524 (error text, one event), EA:536 (nothing written), for several names. EC:114-144 is the controller with one name and asserts no error return. | **partial**: error return for a one-name Rollout (G4) | reading; M14 |
| `TestErrorPatchingMultiIngress` | Two; the first patch fails: error, the second is not tried. | EA:518-524, EA:536 | equivalent | reading; M14 |
| `TestVerifyWeight` | Seven blocks: no load balancer; a new Rollout; no answer when the status has the load balancer; found at another weight, at the weight, at full weight (verdict and status); unparsable ARNs (its full-name assertions are on its own helper only). | LA:1321-1367, 1634-1645, 1713-1753, 1820-1853, 2056-2057; EA:717-735, 772-786 | equivalent | reading; M10, M12, M17 |
| `TestVerifyWeightMultiIngress` | The same for two Ingresses, plus `status.albs` remade when its length is wrong. | LA:1429-1468, 1985-2014, 2060-2061; EA:737-759 | equivalent | reading; M10, M12 |
| `TestSetWeightWithMultipleBackends` | `SetWeight(10, two experiment Services)`: one patch whose action is canary 10, 2, 3, stable 85, as exact text. | LA:348-357; AWS:311-353 | equivalent | reading |
| `TestSetWeightWithMultipleBackendsMultiIngress` | Two Ingresses: two writes; the first has that action. | LA:348-357; AWS:355-389 | equivalent | reading |
| `TestVerifyWeightWithAdditionalDestinations` | `VerifyWeight(10, two experiment Services)`: not verified when their target groups are missing or at other weights; verified when all three are right; status as AWS has it. | LA:1885-1938 (count per Ingress, events), LA:2058-2059 (verdict from a count). That `VerifyWeight` hands the destinations to both: **nowhere**; EA:684-792 never passes one. | **partial** (G2) | ran M4, M5, M6 |
| `TestVerifyWeightWithAdditionalDestinationsMultiIngress` | The same for two Ingresses. Its "all correct" block is verified with experiment target groups for the first Ingress only. | LA:1885-1938, LA:2062-2074; through `VerifyWeight`: **nowhere** | **partial** (G2) | ran M4, M5, M6 |
| `TestSetHeaderRoute` | Step with a match (by prefix): no error, one write. Then the removal: no error, no further write (the cache is stale). | LA:686-699, 728-747; LA:1079-1083; EA:419-433; AWS:391-432 | equivalent | reading |
| `TestSetHeaderRouteWithDifferentHeaderNames` | Two headers: one write; then the removal writes nothing. Asserts nothing about the condition. | LA:700-713. The second half is at LA:1079-1083 and EA:419-423, and the write at EA:425-433: none named by the row. | **partial by the row; nothing lost** | reading |
| `TestSetHeaderRouteWithDuplicateHeaderNameMatches` | One header twice: one write; then the removal writes nothing. Passes when the values are not merged. | LA:714-727. Second half as the row above, not named. | **partial by the row; nothing lost** | ran M13 |
| `TestSetHeaderRouteMultiIngress` | Two Ingresses: two writes; the removal none. | LA:686-699; EA:419-433; AWS:434-475 | equivalent | reading |
| `TestRemoveManagedRoutes` | The Ingress has the route, its path the only one of a rule. Step without a match: no error, a write. Removal: no error, a write. | A route next to other paths: LA:912-925, 1066-1078; EA:445-470; AWS:391-432. For the old test's own Ingress, LA:932-956, LA:1148-1171 and EA:538-557 assert the opposite: an error, 422. | equivalent for a route that can be removed; see 3.3 | reading |
| `TestRemoveManagedRoutesMultiIngress` | The same for two: 2, then 4 writes. | LA:1066-1078; EA:445-470; AWS:434-475 | equivalent, same remark | reading |
| `TestSetMirrorRoute` | `SetMirrorRoute` and `RemoveManagedRoutes` without managed routes: no error, nothing written. | LA:71-79 (a router with no way to an Ingress) | equivalent | ran M9 |
| `TestSetMirrorRouteMultiIngress` | The same for several Ingresses. | LA:62-79 | equivalent | ran M9 |

### `rollout/trafficrouting/nginx`

The old nginx tests from `TestReconcileStableIngressFound` on run a subtest for one name and one for several.

| Test | What it asserts | Where that is asserted now | Verdict | How |
|---|---|---|---|---|
| `TestType` | Answers "Nginx". | LN:35-37 | equivalent | ran N1 |
| `TestReconcileStableIngressNotFound` | Stable Ingress not in the cache: an error (any). | EN:164-171 (error text, no canary, no write, no event) | equivalent | reading; N5 |
| `TestReconcileStableIngressFound` | Stable there, no canary: no error, one create per stable Ingress, on extensions/v1beta1. | LN:170-176; EN:173-183; EN:236-256; EC:275-291; IC:281. The API group of the create is asserted nowhere. | equivalent | reading |
| `TestReconcileStableIngressFoundWrongBackend` | Stable Ingress without a path to the stable Service: the error of `SetWeight` contains "has no rules using service". | LN:261-280 asserts the error of `canaryIngress`. That `SetWeight` returns it: **nowhere**. | **partial** (G3) | ran N2 |
| `TestReconcileStableAndCanaryIngressFoundNoOwner` | A canary Ingress without an owner: an error (any). Passes without the ownership check, because the patch then fails on a fake clientset that has no such object. | LN:563-570; EN:381-383 (`EqualError`, no write) | equivalent | ran N3, N4 |
| `TestReconcileStableAndCanaryIngressFoundBadOwner` | Controlled by another Rollout: an error (any). Same weakness. | LN:571-590; EN:385-390 | equivalent | ran N3, N4 |
| `TestReconcileStableAndCanaryIngressFoundPatch` | Own canary at 15, 10 asked: no error, one patch per canary, on extensions/v1beta1. | LN:445-452, 548-560; `nginx_test.go:292` (stays); EN:190-202; EN:258-267; IC:245 | equivalent | reading |
| `TestReconcileWillInvokeNetworkingIngress` | networking/v1 Ingresses, canary at 15: no error, one patch per canary to networking.k8s.io/v1. | LN:445-452; EN:190-202; IC:245. Two canaries patched in one call is at EN:258-267, not named by the row. | **partial by the row; nothing lost** | reading |
| `TestReconcileStableAndCanaryIngressFoundNoChange` | Canary as wanted: no error, nothing written. | LN:437-444; EN:185-188; EN:246-256, 269-277 | equivalent | reading |
| `TestReconcileCanaryCreateError` | The create fails: error "error creating canary ingress `…`: …", one attempt, the next stable Ingress not gone to. | EN:426-433; EC:245-270 | equivalent | reading |
| `TestReconcileCanaryCreateErrorAlreadyExistsPatch` | The create is answered "already exists"; the canary is read from the API and patched. | EN:305-321 for one stable Ingress; EN:323-346 for a read that fails | equivalent; the two-Ingress run is in no test (same loop body) | reading |

## 2. Gaps

**G1. `TestErrorOnInvalidManagedBy`: an error of `weightPatch` leaving `SetWeight`.**
- The tables assert the error of the patch function. Nothing asserts that `SetWeightPerIngress` returns it (`alb.go:108-110`). With that return dropped (M2), every logic test passes, and no cluster test has such an Ingress.
- This is the line the extraction rewrote: a `patchNotBuilt` error ends in `nil`, any other in the error.
- Smallest fix: a step in `TestALBRouterSetsTheWeightOnItsIngresses` with a third Ingress, `albRouterIngress("unreadable", map[string]string{albRouterManaged: "test"}, []string{"stable"})`, and a one-name Rollout. Assert `require.EqualError(t, router.SetWeight(10), "invalid character 'e' in literal true (expecting 'r')")`, `writes.Take()` empty, `events.Take()` empty.
- With one name that step closes G4 too.
- The same line for `SetHeaderRoute` and `RemoveManagedRoutes` has no test either (M16), and never had.

**G2. `TestVerifyWeightWithAdditionalDestinations` and `…MultiIngress`: destinations through `VerifyWeight`.**
- `TestWeightsOfAnIngressAtAWS` and `TestWeightsVerified` call the two helpers with values. Nothing calls `VerifyWeight` or `VerifyWeightPerIngress` with a destination.
- Three one-line breaks of the pass-through (M4, M5, M6) fail only the two old tests.
- Smallest fix: two steps in `TestALBRouterVerifiesTheWeightsOfItsIngresses`:
  - `router.VerifyWeight(10, rov1.WeightDestination{ServiceName: "experiment", Weight: 5})` with AWS lacking a target group for it: `*verified` false.
  - Add a target group tagged `<ns>/first-experiment:80` at 5: true, plus the event for it. `albRouterAWS.add` needs a third group.
- For two Ingresses, mind 3.3(a): with all six weights right the code answers "not verified".

**G3. nginx `TestReconcileStableIngressFoundWrongBackend`: the error of `canaryIngress` leaving `SetWeight`.**
- `TestCanaryIngressARolloutWants` asserts the error of the function. With `nginx.go:296` returning `nil` (N2), all 17 logic and staying tests pass, and no cluster test has a stable Ingress without the stable Service.
- Smallest fix: a step in `TestNginxRouterMakesAndPatchesItsCanaryIngress` with a stable Ingress whose only backend is another Service. EN:359 already builds one with `strings.Replace(…, "name: stable", "name: something-else", 1)`.
- Assert `require.EqualError(t, router.SetWeight(10), "ingress `<name>` has no rules using service stable backend")`, no canary Ingress, `writes.Take()` empty, no event.

**G4, narrow. `TestIngressNotFound`, `TestErrorPatching` (and what `TestServiceNotFoundInIngress` showed): an error from `SetWeight` for a one-name Rollout.**
- Every cluster step in which the ALB `SetWeight` returns an error uses `ingresses`. The one-name branch (`alb.go:90`) appears only in steps that succeed.
- Smallest fix: one line at EA:478-484, where the `[]string{"missing"}` router already checks `SetHeaderRoute` and `RemoveManagedRoutes`: `assert.True(t, k8serrors.IsNotFound(router.SetWeight(10)))`.

Same code path, different shape, so I count these as equivalent:
- The "already exists, read, patch" run for two stable Ingresses in one call.
- A canary that is not the Rollout's, for a Rollout with `stableIngresses`.
- The extensions/v1beta1 run through `SetWeight`, which only notes in two rows say is dropped.

## 3. Wrong or weak

### 3.1 Ledger rows that name the wrong or too few tests

- **`TestServiceNotFoundInIngress`** names only `TestWeightPatchOfAnIngress`. What the test asserted is at EA:313-319, in `TestALBRouterSetsTheWeightOnItsIngresses`; its sibling row names that test.
- **`TestErrorOnInvalidManagedBy`** names three tables. None calls a method of the router (G1).
- **`TestVerifyWeightWithAdditionalDestinations` and `…MultiIngress`** name only the two helper tables (G2).
- **`TestSetHeaderRouteWithDifferentHeaderNames` and `…DuplicateHeaderNameMatches`** name only `TestHeaderRoutePatchOfAnIngress`. Their second half is in `TestManagedRoutesPatchOfAnIngress` (LA:1079-1083) and `TestALBRouterWritesAndRemovesAHeaderRoute` (EA:419-433).
- **`TestUpdateDesiredWeightWithStickyConfig`** would be complete with the scenario its sibling names.
- **nginx `TestReconcileStableIngressFoundWrongBackend`** names only the table (G3).
- **nginx `TestReconcileWillInvokeNetworkingIngress`** lacks `TestNginxRouterSeveralStableIngresses` for its several-Ingress subtest.
- **`covered:` holds a unit test** in three rows (`TestIngressNotFound`, `TestIngressNotFoundMultiIngress`, nginx `TestReconcileStableIngressNotFound`): `rollout:TestReferencedIngresses`, which runs on a hand-written in-memory Ingress reader (`rollout/references_logic_test.go:35-60`), not on a cluster.
- **The note of `TestIngressNotFound`** says the component test asserts "the router's own answer". It does so for Rollouts with `ingresses` only.

### 3.2 Named tests that could not fail for the behaviour in question

- **`TestALBIngressPatchIsTriedAgain` (EC:114-144) and `TestNginxCanaryIngressCreateIsTriedAgain` (EC:245-270)** are named for "the sync fails and the write is tried again". By reading, neither asserts that the sync failed:
  - The log line they look for (EC:136-139, 262-265) is the router's own, written before the error is returned (`alb.go:121`, `nginx.go:306`).
  - The later success would come with any later pass.
  - Both are skipped where the controller is a separate process.
  - Neither is the only support of its row.
- **EA:308-311**, for `TestNoChangesMultiIngress`, cannot fail for anything about the second Ingress. The ledger says so.
- **Old tests that could not fail for what their name says** (context, nothing is lost by them):
  - The three `…NotFound`-in-disguise tests (M3, M8).
  - `TestSetHeaderRouteWithDuplicateHeaderNameMatches` (M13).
  - nginx `…FoundNoOwner` and `…FoundBadOwner` (N3).
  - The last block of `TestVerifyWeight`.

### 3.3 Replacement tests that pin what looks like a defect

All are marked "What the code does" in a comment, so none claims intent. Each fails on the day the defect is fixed, and only those marked have a known-failure test for the right behaviour.

- **(a) Verdict with several Ingresses and experiment Services.** Four of six weights are "verified" and all six are not (LA:2062-2074). A Rollout with two ALB Ingresses and a weighted experiment is never verified when everything is right. No old test pinned this (M7); the old "all correct" block hid it. No known-failure test.
- **(b) One Ingress with two hostnames.** The canary is counted twice, so it is never verified (LA:1941-1984, 2075-2080). No known-failure test.
- **(c) Panics on Ingresses the API server accepts.** No known-failure test for any of:
  - a path to a resource (LA:553-571, LN:347-357);
  - a rule with a host and no paths (LA:995-1008, LA:1197-1209, LN:358-366).
  - The no-annotation panics (LA:976-994, 1186-1196) do have one: `TestALBRouterWorksWithAnIngressWithoutAnnotations`.
- **(d) A route whose path is the only one of a rule cannot be removed.** The patch leaves the rule without paths (LA:932-956, 1148-1171) and the API server answers 422 (EA:538-557). This is the Ingress of the old `TestRemoveManagedRoutes`, which asserted no error. No known-failure test.
- **(e) A write to an Ingress the Rollout has set no weight on.** A step without a match, or the removal, writes `{"rollout":[]}` (LA:957-966, 1172-1179).
- **(f) The header route event text.** It ends in the step printed with `%d` (`alb.go:198`); the test compares only the beginning (EA:400-409).
- **(g) Events recorded before a write that is then refused or answered 409** (EA:521-524, EN:305-321, EN:432-433).
- **(h) nginx.**
  - The "no rules" error names no Ingress for a Rollout with `stableIngresses` (LN:268-280).
  - An annotation the Rollout no longer asks for is never taken off (LN:473-486).
  - Labels are taken off (LN:497-510); this one has the known failure `TestNginxRouterKeepsTheLabelsOfItsCanaryIngress`.

Two pins are not defects:
- The early return after an unchanged Ingress is pinned by no unit test (M15); only the known-failure tests are about it.
- The prefix-match row (LA:728-747) is unreachable, because validation refuses it (`pkg/apis/rollouts/validation/validation.go:519-527`).

### 3.4 The extractions

I found nothing that changes what a router does: no call, order, error text, early return or event differs.

- **`SetWeightPerIngress`, `SetHeaderRoutePerIngress`, `RemoveManagedRoutesPerIngress`:** the same steps in the same order. A patch that cannot be built still ends the call silently with `nil`, now through the type `patchNotBuilt`. An unmodified Ingress still ends the whole call, so the known defect is kept.
- **`VerifyWeight`:** `ingressesToVerify` has the same status writes and early returns. The three early exits of the per-Ingress body map to `stop` with the same error or `nil`. Events are unchanged.
- **`NewReconciler`:** uses `cfg.AWS` when set. The one production caller, `rollout/trafficrouting.go:127`, leaves it nil.
- **nginx `canaryIngressPatch`:** the same check, logs and error texts; the caller returns its error as it is.
- **Evidence:** I read the whole diff. `utils/ingress` and `utils/aws` do not differ between the two commits. All 39 + 25 old tests, unchanged since upstream, pass against the changed files (ran).
- **Not shown by any test, old or new:** the `patchNotBuilt` branch itself.

### 3.5 Tests that stay

None of them uses a fake Kubernetes client, lister, informer or recorder.

- **ALB, 5 tests** (`alb_test.go:207`, `600`, `609`, `623`, `637`): they call `modifyManagedAnnotation` and `getForwardActionString` on values.
- **nginx, 14 tests** (`nginx_test.go:257-728`): each builds `Reconciler{cfg: ReconcilerConfig{Rollout: …}}` and calls `canaryIngress`, `BuildIngressPatch` or `getDesiredAnnotations`. The first fake in the file is at line 731.
- **`TestGetStableAndCanaryServices`:** values only.
- **Aside:** `TestGetForwardActionStringDetectsNegativeStickyConfigDuration` tests a duration of 0, and its `NotNilf` on a string cannot fail.
- **New logic tests:** no clientset, informer or lister. `TestWeightsOfAnIngressAtAWS` uses a hand-written event recorder and AWS stand-in (LA:1497-1537).

## 4. Counts

| Verdict | Count | Tests |
|---|---|---|
| equivalent | 35 | 26 ALB, 9 nginx |
| partial, something asserted nowhere | 4 | `TestErrorOnInvalidManagedBy`, `TestVerifyWeightWithAdditionalDestinations`, `TestVerifyWeightWithAdditionalDestinationsMultiIngress`, nginx `TestReconcileStableIngressFoundWrongBackend` |
| partial, narrow (G4 only) | 2 | `TestIngressNotFound`, `TestErrorPatching` |
| partial by the row only, nothing lost | 3 | `TestSetHeaderRouteWithDifferentHeaderNames`, `TestSetHeaderRouteWithDuplicateHeaderNameMatches`, nginx `TestReconcileWillInvokeNetworkingIngress` |
| not covered by the named test, row wrong | 1 | `TestServiceNotFoundInIngress` (asserted at EA:313-319 for several names; one name falls under G4) |
| nothing to cover | 0 | |
| not reviewed | 0 | all 34 + 11 read, with the tests their rows name |

Verdicts on cluster tests rest on reading. The `writes.Take()` version of `alb_router_test.go` and `nginx_router_test.go` has not run on a cluster, and I did not compile it.

## Resolution

Added by the author of the tests, after the review. The review is of the
tree at `b47ba327`. What was changed for it is in `8e8f8545`, `50285bbe`,
`f6dd0409` and `6e78de05`. The steps that were added to cluster tests ran on
the fork, three passes each with reruns off, and passed every time: runs
46372201643 (the steps of `8e8f8545` and `dc8761b1`), 46426956455
(`50285bbe`) and 46428124148 (`6e78de05`) on four Kubernetes versions, and
46427650898 (`f6dd0409`, the two scenarios with the controller) on 1.37.

| Point of the review | What was done |
|---|---|
| G1, `TestErrorOnInvalidManagedBy`: that `SetWeight` returns the error of the patch function is asserted nowhere | A step of `TestALBRouterSetsTheWeightOnItsIngresses`: an Ingress whose list of what is managed is not JSON. `SetWeight` returns that error, and neither that Ingress nor the one after it is written. The row names the test |
| G1, the same line in `SetHeaderRoute` and `RemoveManagedRoutes`, which no test ever ran (M16) | A step of `TestALBRouterWritesAndRemovesAHeaderRoute` with the same Ingress: both return the error, nothing is written |
| G2, `TestVerifyWeightWithAdditionalDestinations` and `…MultiIngress`: nothing calls `VerifyWeight` with the Service of an experiment | Steps of `TestALBRouterVerifiesTheWeightsOfItsIngresses`: an experiment Service without a target group, with one at another weight, with one at its weight, each with the verdict and the events. The rows name the test |
| G3, nginx `TestReconcileStableIngressFoundWrongBackend`: that `SetWeight` returns the error of `canaryIngress` | A step of `TestNginxRouterMakesAndPatchesItsCanaryIngress`: a stable Ingress that sends to another Service. `SetWeight` returns the error, no canary Ingress is made, nothing is sent. The old test built its Ingresses as extensions/v1beta1, which has code of its own for the error: `TestCanaryIngressOfAnOldStableIngressWithoutTheStableService` |
| G4, `TestIngressNotFound`, `TestErrorPatching`: every step in which `SetWeight` of the ALB router returns an error has a Rollout with `alb.ingresses` | The last steps of `TestALBRouterWritesAndRemovesAHeaderRoute` have a Rollout with `alb.ingress` whose Ingress is missing: `SetWeight` returns NotFound. A refused patch for such a Rollout is not a step of its own: it is the same loop, and the row of `TestErrorPatching` says so |
| 3.1, ledger rows that name the wrong or too few tests | Corrected: `TestServiceNotFoundInIngress`, `TestErrorOnInvalidManagedBy`, the two `TestVerifyWeightWithAdditionalDestinations…`, `TestSetHeaderRouteWithDifferentHeaderNames`, `TestSetHeaderRouteWithDuplicateHeaderNameMatches`, `TestUpdateDesiredWeightWithStickyConfig`, nginx `TestReconcileStableIngressFoundWrongBackend` and `TestReconcileWillInvokeNetworkingIngress`. `rollout:TestReferencedIngresses` is under `unit` in the three rows that had it under `covered`. The note of `TestIngressNotFound` says which test has a Rollout with one Ingress |
| 3.2, the two scenarios for a write that is tried again do not assert that the sync failed | They wait for the controller's line that says a sync of the Rollout ended in the error of that write, where they looked for the router's own line |
| 3.2, the step for two Ingresses that have the weight cannot fail for anything about the second | So it is. What the router does with the Ingress behind one that needs no change is the subject of `TestALBRouterSetsTheWeightOnAnIngressAfterOneThatHasIt`, which is held back as a known failure with a fix plan |
| 3.3 (a) and (b), the verdict of the verification with several Ingresses and an experiment, or with two hostnames | A fix plan: `fix-plans/alb-weights-verified-by-a-count-that-does-not-fit.md`. Two more steps of `TestALBRouterVerifiesTheWeightsOfItsIngresses` show (a) through `VerifyWeight`: two Ingresses and an experiment Service are not verified when every weight is right and verified when one is off. They are marked as what the code does and change round with the fix |
| 3.3 (c), panics for an Ingress with a path to a resource or a rule without paths | Pinned by the tables as before, without a plan. They are on the results page among the behaviour that the maintainer may want changed |
| 3.3 (d), a route whose path is the only one of its rule cannot be removed | The same: pinned by two tables and by `TestALBRouterPatchThatIsRefused`, where the API server answers the patch with 422, and listed on the results page |
| 3.3 (e) to (h) | Pinned, listed on the results page. The labels of the nginx canary Ingress have a fix plan and a known failure |
| 3.4, the extractions | Nothing to do: no change of behaviour was found |
| 3.5, the tests that stay | Nothing to do: none uses a fake. `TestGetForwardActionStringDetectsNegativeStickyConfigDuration`, which the review says tests a duration of 0 with an assertion that cannot fail, is as upstream has it and was not touched |
