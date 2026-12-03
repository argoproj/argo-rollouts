<!--
This review was written by a separate agent that had the code, the old tests
(the baseline commit), the new tests and the files they come with, and not
the author's reasoning. It is committed as it was written. The paths under
"scratchpad" in it are the review's own working files, which are not in the
repository. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added. The review is of the tree at
`081b38e0`; several things it describes are no longer so.
-->

# Phase 4, `service/` and `ingress/`: independent review of the test migration

Baseline `b8d4cc3e1d79f1545702bf79d366d36d54214183`, HEAD `081b38e0`.

Words used below:

- **observed**: I ran it. Unit tests and mutants ran at the baseline in a worktree and at HEAD with `go test -overlay`.
- **probe**: a test file of mine, added to a package with `-overlay`, that runs the controller's code on the objects the cluster tests build. Their helper functions are copied verbatim by a script. Probes are observed, at unit level.
- **inferred**: from reading the code. The nine cluster tests compile and vet clean (`go test -tags e2e -c`, `go vet -tags e2e`) and were not run.

Test numbers: S1 `TestGenerateRemovePatch`, S2 `TestSyncMissingService`, S3 `TestSyncMissingServiceInCache`, S4 `TestSyncServiceNotReferencedByRollout`, S5 `TestSyncServiceWithNoManagedBy`, S6 `TestSyncServiceWithManagedByWithNoRolloutReference`, S7 `TestSyncServiceReferencedByRollout`, S8 `TestRun` (service). I1 `TestInvalidManagedALBActions`, I2 `TestInvalidPreviousALBActionAnnotationValue`, I3 `TestInvalidPreviousALBActionAnnotationKey`, I4 `TestResetActionFailureFindNoPort`, I5 `TestALBIngressNoModifications`, I6 `TestALBIngressResetAction`, I7 `TestALBIngressResetActionWithStickyConfig`, I8 `TestSyncMissingIngress`, I9 `TestSyncIngressNotReferencedByRollout`, I10 `TestSyncIngressReferencedByRollout`, I11 `TestSkipIngressWithNoClass`, I12 `TestRun` (ingress).

## Summary

| Part | Judged | Verdicts |
|---|---|---|
| 1 | 20 unit tests | 1 unchanged; 14 weaker in wiring only; 5 weaker also in what is sent. 2 gained a kill |
| 1 | 66 mutants | 25 both; 25 baseline only (21 by no unit test at HEAD); 2 HEAD only; 14 neither |
| 1 | coverage | `service.go` 64/74 → 60/80; `ingress.go` 49/58 → 45/59; `alb.go` 57/59 → 57/59 |
| 2 | 1 stated reason | accurate; the file's header is incomplete |
| 3 | 5 default-run cluster tests | 2 sound; 2 sound, "at rest" not established; 1 sound, one assertion cannot fail |
| 3 | 4 known failures | 4 supported by the code; 2 pass after any fix, 2 after one option only; each can pass without its fix |
| 3 | 4 fix plans | 4 statements contradicted; 4 imprecise or not checkable |
| 4 | 10 ledger rows with a scenario | 6 assert it; 3 part; 1 another case |

The commit messages' claims about the 24 seeded bugs hold for the unit tests (observed). The same tests kill the same 20 at both commits; `svc-08` and `svc-09` are killed at the baseline only; `svc-01` and `ing-09` at neither. My mutants of those names are byte-identical to the repository's patches applied to HEAD.

## Part 1: the fixtures and the unit tests

### 1a. What each fixture gives a test

| | Baseline fixture | HEAD fixture | Consequence |
|---|---|---|---|
| `NewController` | called: fields wired, index registered on the informer, handlers registered | not called; a `Controller` literal | every mistake in it passes: S-W1…S-W6, I-W1…I-W7 |
| Rollouts by Service / Ingress | the informer's indexer, index registered by `NewController` | `cache.NewIndexer` with the production index functions | same lookup (svc-10, ing-11 killed at both); registration unchecked (S-W1, I-W1) |
| Service lookup | lister of a core informer | `serviceStore`, a list | same (svc-06 at both) |
| Ingress lookup | real `IngressWrap`, extensions mode | `ingressStore.GetCached` | wrapper not run by these tests (I-X2); other packages' unit tests kill it at HEAD |
| read of the Rollout | clientset `Get`, answered by the fake's object tracker | fixture function: the Rollout for exact namespace and name, else NotFound | the calling line is not run (S-C3, S-C4) |
| patch of the Service | clientset `Patch`: tracker applies it by type; NotFound if absent; error if not JSON or not a Service | fixture function: records a patch action; nil, or NotFound when `gone` | patch type, sent or not, patch or update, applicable or not: S-C1, S-C5, S-C9, S-P1, S-P2, S-P3 |
| update of the Ingress | real wrapper → clientset `Update`: tracker wants the object to exist and the namespaces to match | `ingressStore.Update`: records, never fails | I-U1, I-U2, I-X1 |
| error answers | NotFound for what the tracker lacks (one test, by swapping the clientset) | `gone` for the patch; a test can replace `c.getRollout` / `c.patchService` | a failed Ingress update is tested at neither commit (I-U4) |
| event handlers | registered, never fired | not registered | no difference (S-W8, S-W9, I-W8 survive both) |
| the action list the tests read | every request, with the verb production used | only what goes through the three fixture functions, verb given by the fixture | `actions[0].(k8stesting.PatchAction)` in S4, S6 and `.(k8stesting.UpdateAction)` in I6, I7 cannot fail (S-C9) |
| a call around the functions | answered by the fake | clientset is nil: panic | gained S-R1, I-R1 |
| objects in the Rollout index | typed | typed | unchanged; on a cluster they are unstructured (`ObjectToRollout` 38.5 % by ingress tests at both) |

### 1b. Per unit test

Bodies: 19 of 20 identical (`bodydiff`, observed). "Kept" = killed by this test at both commits; "Lost" = at the baseline only.

| Test | Asserts | Kept | Lost | Verdict |
|---|---|---|---|---|
| S1 | patch constant per Service | svc-05 | none | unchanged |
| S2 | no error for a key without a Service | svc-06 | S-W2 | weaker, wiring only |
| S3 | no error when the patch is answered NotFound | svc-04 | S-W2, S-W3 | weaker, wiring only (body changed: Part 2) |
| S4 | one patch, equal to `removeSelectorPatch` | svc-11, S-L1 | S-W2, S-W3, S-W4, S-C1, S-C5, S-C9, S-P1 | weaker in what is sent; `assert.True(t, ok)` cannot fail |
| S5 | no patch, no read | svc-03, svc-10 | S-W1, S-W2, S-W3 | weaker, wiring only |
| S6 | one read, one patch equal to `removeSelectorAndManagedByPatch` | svc-02, svc-05, svc-11, svc-12, S-R2 | S-W2, S-W4, S-W5, S-C1, S-C5, S-C9, S-P2, S-P3 | weaker in what is sent; `assert.True(t, ok)` cannot fail |
| S7 | no patch, Rollout enqueued once | svc-07 | S-W2, S-W5, S-C3, S-C4 | weaker in what is sent (the read); gained S-R1 |
| S8 | nothing | none | S-W6 | weaker, wiring only |
| I1 | no error, no update, nothing enqueued | ing-10 | I-W2, I-W5, I-W6 | weaker, wiring only |
| I2 | no error, no update | I-L1 | I-W2, I-W6 | weaker, wiring only |
| I3 | no error, no update | ing-10 | I-W2, I-W6 | weaker, wiring only |
| I4 | no error, no update | I-L1 | I-W2, I-W6 | weaker, wiring only |
| I5 | no update, one Rollout enqueued | ing-04, ing-11, ing-12 | I-W1, I-W2, I-W3, I-W6, I-X2 | weaker, wiring only |
| I6 | one update; managed annotation gone; the reset action | ing-05, ing-06, ing-07, I-L3 | I-W1, I-W2, I-W3, I-W5, I-W6, I-U1, I-U2, I-X1, I-X2 | weaker in what is sent; `if !ok` cannot be taken |
| I7 | the same, with stickiness | ing-05…ing-08, I-L3 | the same nine | weaker in what is sent; `if !ok` cannot be taken |
| I8 | no error | ing-01 | I-W2 | weaker, wiring only; gained I-R1 |
| I9 | no error, no update | I-L2 | I-W2, I-W6 | weaker, wiring only |
| I10 | Rollout enqueued once per sync | ing-02, ing-11 | I-W1, I-W2, I-W4, I-W5, I-W6, I-X2 | weaker, wiring only |
| I11 | nothing enqueued, no update | ing-03 | I-W2, I-W6 | weaker, wiring only |
| I12 | nothing | none | I-W7 | weaker, wiring only |

Every mistake I tried in the bodies of `syncService`, `syncIngress`, `syncALBIngress`, `getResetALBActionStr` and the two index functions is killed by the same tests at both commits (25 mutants).

### 1c. Statement coverage by the package's own tests

| File | Baseline | HEAD | Executed before and not after |
|---|---|---|---|
| `service/service.go` | 64 of 74 (86.5 %) | 60 of 80 (75.0 %) | `NewController`, 5 statements: the `Controller` literal (baseline :91, HEAD :111); `kubectlutil.CheckErr(…AddIndexers(…))` (:105, :133); `…AddEventHandler(…)` (:114, :135); `controller.enqueueRollout = …` (:125, :146); `return controller` (:129, :150). The two calls (baseline :183 `Get`, :207 `Patch`) are at HEAD the bodies of two functions (:126, :129-130) that no test of the package runs; nor the two statements that assign them (:125, :128) |
| `ingress/ingress.go` | 49 of 58 (84.5 %) | 45 of 59 (76.3 %) | `NewController`, 5 statements: literal (:67, :80); index registration (:78, :91); `AddEventHandler` (:87, :93); `controller.enqueueRollout = …` (:98, :104); `return controller` (:102, :108) |
| `ingress/alb.go` | 57 of 59 | 57 of 59 | none |
| `utils/ingress/wrapper.go`, by the tests of `ingress/` | `NewIngressWrapper`, `Informer`, `Update`, `legacyUpdate`, `GetCached`, `getCachedLegacy` | none of the six | `utils/ingress`'s own tests run five at HEAD; `Informer` is at 0 % there |

`controller/controller_test.go` still calls both `NewController` at HEAD. It does not catch the wiring mutants: 11 of the 13 survive `go test ./controller/`. The other two are a nil work queue, which panics when the manager runs.

## Part 2: the one changed body

| Test | Change | Stated reason | Verdict |
|---|---|---|---|
| `TestSyncMissingServiceInCache` | `ctrl.kubeclientset = k8sfake.NewSimpleClientset()` became `kubeclient.gone = true` | Old: an empty fake clientset answered the patch NotFound. New: the fixture answers NotFound. Assertion unchanged | **accurate** |

Evidence (observed): with `svc-04` (NotFound of the patch returned as an error) this test, and only this test, fails at both commits. At neither does it assert that a patch was sent.

The header of `test/migration-reports/service/body-exceptions.yaml` says the tests lose "the line of the controller that sends each call". That is incomplete (observed). They also lose all of `NewController` (S-W1…S-W6) and the tracker's check that the patch can be applied to a Service (S-P1, S-P2, S-P3).

## Part 3: the nine cluster tests

Lines are of `test/e2e/service_controller_test.go` and `test/e2e/ingress_controller_test.go`.

### 3a. The five that run by default

| Test | (a) can each assertion fail | (b) timing | (c) cleanup | (d) against the controller code | Verdict |
|---|---|---|---|---|---|
| `TestServiceRepairedByItsRollout` | yes (:117, :124, :128) | :116 and :123 change the Service the moment the wait before returns; a queued reconcile can do the repair (finding 4) | none | agrees (`rollout/service.go:48-53, 300-341`) | sound; "at rest" not established |
| `TestServicesNobodyManages` | :153, :165 yes. **:166 no** (finding 6) | "touch, one more orphan, then look" holds unless a sync outlasts a `kubectl apply` plus two calls; inferred, robust | none | agrees; the hash-only Service gets a patch that changes nothing (`service/service.go:36-41`) | sound; one assertion cannot fail |
| `TestServiceCleanUpIsRetried` | yes; :183 guards the premise that the fault was hit | retries after 1 ms and 2 ms | none | agrees | sound |
| `TestIngressALBResetWhenItsRolloutIsGone` | yes; compares with what was applied or with literals | as `TestServicesNobodyManages` | none | agrees (probe, networking/v1 mode: exact expected action for `split` and `split-sticky`; the three others untouched) | sound |
| `TestIngressRepairedByItsRollout` | yes; literals | :230 follows the wait at once; narrow (finding 4). The second half (:241) still needs the ingress controller | none | agrees (probe of the nginx reconciler: weight back to 0; canary paths `/`, `/extra` in order with the canary Service) | sound; "at rest" not established |

I found no interleaving that makes one of the five fail with a correct controller. The timing weaknesses all go the other way.

### 3b. The four known failures

| Test | Fails today for the stated reason | Passes after | Can pass without its fix |
|---|---|---|---|
| `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` | yes (probe: read answers 500 → nil error, hash-and-annotation patch, nothing enqueued) | **option A only.** With B on top there is no read, and :207 times out (prototype probe: 0 reads) | yes: if the other defect is fixed by its option B, the stripped Service is repaired inside the 2 s of :211. :205 takes the write count and :213 only prints it. Also if the patch comes later than 2 s (inferred; client throttling at 40 QPS) |
| `TestServiceWithoutHashIsRepaired` | yes (probe: no read, nothing enqueued) | any fix; `svc-01` alone makes it pass | a resync inside the wait (plan says so); a reconcile already queued at :228 (finding 4; plan does not) |
| `TestIngressCanaryIngressRecreated` | yes (probe: missing canary Ingress enqueues nothing; present enqueues the Rollout) | any fix that makes the Rollout reconcile | a resync inside the wait; a queued reconcile later than the `kubectl delete` of :267, unlikely |
| `TestIngressALBOfAnotherInstanceIsLeftAlone` | yes (probe: Rollout not in the index → reset; in the index → left alone, enqueued) | **option A only** (finding 3) | yes, when `E2E_INSTANCE_ID` is empty |

Cleanup for the four: nothing outside the namespace, no finalizers. The Rollout `theirs` has no instance label and goes with the namespace. A controller without an instance ID on the same cluster would reconcile it and write to the Ingress under test (inferred; not the case in CI).

### 3c. Statements of the fix plans against the code

| Plan | Statement | Verdict |
|---|---|---|
| ALB, other instance | "the two keep overwriting each other for as long as the Rollout is in a step with a weight" | **contradicted** (probe). The reset removes the Rollout's entry, and `syncALBIngress` enqueues a Rollout only while it has one (`ingress/alb.go:26-32`). The owner is not told; the reset stays until it reconciles for another reason |
| Service without hash | "today's early return is also what keeps the controller from patching Services that are not its business" | **contradicted** for a Service with neither mark: `generateRemovePatch` returns nothing for it (probe under `svc-01`: no read, no patch) |
| Service stripped | option B, and "the test has to pass" | **contradicted by the test** (table 3b) |
| ALB, other instance | option B, and "the test has to pass" | **contradicted by the test** (inferred, finding 3) |
| Service without hash; deleted canary Ingress | "45 seconds … the time the test was set to wait" | not in the code: 90 s by default (`test/fixtures/settings.go:33`, `Makefile:30`). Presumably an input of the fork run |
| the same two | "Without the fix it passes when a resync … happens to fall into the time it waits" | incomplete (finding 4) |
| Service without hash | "Passing today: `TestServicesNobodyManages` (… not touched, which has to stay)" | the assertion cannot fail (finding 6) |
| ALB, other instance | "When a Rollout … is deleted, the ingress controller sets the action annotation … back" | imprecise: nothing queues the Ingress on a Rollout's deletion (`rollout/controller.go:282-297`); the reset comes with the Ingress's next event or resync |

Checked and right: the history of `syncIngress` (`1240d1b7`, `7a76fcae`, `83e600ed`); the canary Ingress's name in the index (probe); the 15-minute resync; the entries in `test/e2e/expected-skips.txt`; `svc-01` caught by no unit test.

## Part 4: ledger rows that name a scenario

| Unit test | Scenario | Unit test asserts | Scenario asserts | Verdict |
|---|---|---|---|---|
| S4 | `TestServicesNobodyManages` | hash, no annotation, no Rollout: one annotation-only patch | `unmarked` keeps its selector (:165) | asserts it, as far as it shows |
| S5 | `TestServiceRepairedByItsRollout` | blue-green Rollout in the index names it: no patch, no read | second half, canary Rollout: annotation and hash come back | part: shows the enqueue; the unit test's two assertions do not show from outside |
| S6 | `TestServicesNobodyManages` | annotation names a Rollout that **exists** and does not name the Service | annotation names a Rollout that **does not exist** | **another case** (finding 5) |
| S7 | `TestServiceRepairedByItsRollout` | named Rollout names the Service: enqueued once | first half: a changed hash is put right | asserts it, by its effect |
| I1 | `TestIngressALBResetWhenItsRolloutIsGone` | managed annotation not JSON, **a Rollout names the Ingress**: not enqueued | `managed-not-json`, no Rollout: left alone | part; the scenario's Ingress is I3's, whose row names no scenario |
| I2 | the same | action `{`: no update | `action-not-json` left alone | asserts it |
| I4 | the same | action `{}`: no update | `action-no-group` left alone | asserts it |
| I6 | the same | the reset | `split`, with different ports | asserts it, and more (`ing-09`) |
| I7 | the same | the reset with stickiness | `split-sticky` | asserts it |
| I10 | `TestIngressRepairedByItsRollout` | `stableIngress` and `stableIngresses`; class from `ingressClassName` | one `stableIngress`, class from the annotation | part: no multi-Ingress case, no `ingressClassName`; adds the canary Ingress's key |

`ledger-check` passes (observed): service 8 rows, 4 with a scenario; ingress 12 rows, 6 with a scenario.

## Findings

### 1. Twenty-one mistakes that the unit tests of the two packages caught are caught by no unit test now; by reading, one of them by nothing

Observed. 25 of 66 mutants are killed by the two packages' tests at the baseline and survive them at HEAD. Four are killed at HEAD elsewhere: I-X1, I-X2 by `utils/ingress` and the nginx reconciler's tests; S-W6, I-W7 by a panic in `controller/`. The other 21 survive `service/`, `ingress/` and `controller/`:

- **Wiring, 11** (S-W1…S-W5, I-W1…I-W6). `NewController` is not executed by a test of either package. `analysis/` got `analysis/newcontroller_test.go` for this in the same phase; these two did not.
- **Inside the calls, 5** (S-C1, S-C3, S-C4 = `svc-08`, S-C5 = `svc-09`, S-C9): patch type, namespace of the read, arguments swapped, patch not sent, update in place of a patch.
- **What is sent, 5** (S-P1, S-P2, S-P3, I-U1, I-U2). The fake's tracker refused these. The HEAD tests compare the patch with the constant the controller sends and never apply it.

Inferred: on a cluster 20 of the 21 make a default-run test fail or the controller panic. **S-P1 does not.** `removeSelectorPatch` goes to Services with a hash and no annotation, changes nothing when it works, and when the API server refuses it the Service looks exactly as `TestServicesNobodyManages` expects. The sync errors and is retried for ever; only the log and the error counter show it.

To change:
- One test of `NewController` per package, in the manner of `analysis/newcontroller_test.go`. Put a Rollout into the informer's indexer, find it through `getRolloutsByService` / `getRolloutsByIngress`, and assert lister, wrapper, queues and classes.
- A unit test that applies each patch constant to a Service as a JSON merge patch and compares the Service after. That also kills S-P4, which nothing kills at either commit.
- Run the cluster tests against S-C1, S-C3, S-C4, S-C5, S-C9, I-U1, I-U2 and write the result down.
- In `TestServicesNobodyManages` and `TestIngressALBResetWhenItsRolloutIsGone`, assert that the controller logged no `syncHandler error` for the namespace (`fixtures.ControllerLog`; the line carries the namespace, `utils/controller/controller.go:185`).

### 2. `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` is tied to one of the two fixes its plan offers, and can pass with the defect still there

Observed at unit level with prototypes in my scratch directory. With option A the sync makes one read, returns the error and sends no patch. With option B on top it makes no read, so `failures.Hits() >= 1` (:207) never holds. The plan says of both: "the test has to pass".

Inferred: the test looks 2 s after the read (:211-214). If the Service is stripped and repaired within 2 s, it passes with the wrong patch still sent. Option B of `service-without-hash-not-repaired.md` produces exactly that.

To change: assert that `s.ControllerWrites()[written:]` has no `patch services/<stable>` once the controller is quiet. To leave room for option B, use a Rollout the controller cannot have in its cache, or say in the plan that B needs another test.

### 3. `TestIngressALBOfAnotherInstanceIsLeftAlone` passes only with option A of its plan, and "another instance" is "no label"

Inferred. `managedByRollout` (:79-84) writes today's annotation format for `theirs` and for `orphan` alike. Under option B (instance ID in each entry) an entry without an ID is either reset, and :323-324 fail, or left, and the wait for `orphan` (:316-319) times out.

`ApplyManifestsOfAnotherInstance` leaves the label out (`test/fixtures/common.go:558-576`). With `E2E_INSTANCE_ID=""`, which `test/fixtures/settings.go:45-46` allows, the e2e controller selects exactly the Rollouts without the label (`utils/controller/controller.go:314-326`). `theirs` is then its own and the test passes without a fix.

To change: give the Rollout an explicit other instance ID; say in the plan which option the test validates.

### 4. The tests that change an object of a Rollout "at rest" do not wait for the Rollout to be at rest

Inferred; no cluster to measure how often.

`healthyRolloutWithServices` returns when the stable Service has the hash and the annotation (:98-102). The Rollout controller writes those in the reconcile after the one that made the Rollout Healthy (`ensureSVCTargets` does nothing for a nil stable ReplicaSet, `rollout/service.go:300-303`). That patch is an event for the service controller, which reads the Rollout and enqueues it (probe). So when the helper returns, one more reconcile is queued or running. `healthyNginxRollout` is in the same position: the canary Ingress is made after Healthy (`rollout/trafficrouting.go:273`), and making it is an event for the ingress controller.

- **:228, `TestServiceWithoutHashIsRepaired`.** If the helper's first look comes just after the controller's patch, the hash is removed milliseconds later. A queued reconcile that reads the Service after that puts it back. The known-failure test passes with no fix.
- **:123, `TestServiceRepairedByItsRollout`.** The first repair is itself a patch that makes the service controller queue the Rollout again. If :123 lands before that reconcile reads the Service, it repairs the second change without the branch under test. `svc-03` and `svc-10` survive that run.
- **:230 and :267 in the ingress tests.** Same shape, narrower: the canary Ingress is usually seen at the second look, and `kubectl delete` is slower than a queued reconcile.

`TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` waits for three quiet seconds first (:203).

To change: before each change, wait until the controller is quiet or until the object has been unchanged for a fixed time. Add this way of passing to the two plans that list the resync.

### 5. The ledger row of `TestSyncServiceWithManagedByWithNoRolloutReference` names a scenario for another case

Observed at unit level. The unit test's Rollout exists and does not name the Service. The scenario's Rollout does not exist. `svc-02` is killed by the unit test at both commits; on the scenario's Service the controller under `svc-02` does the same as the correct one (probe: 1 read, the clean-up patch).

To change: add to `TestServicesNobodyManages` a Service that names an existing Rollout which does not name it, or correct the row.

### 6. In `TestServicesNobodyManages` the assertion on the Service without a hash cannot fail

Observed at unit level. `plain` has neither hash nor annotation. With the early return removed (`svc-01`) the controller makes no read and sends no patch for it. :166 holds for any controller. The comment (:131-135) and the plan present it as the guard of the early return.

To change: use a Service with the annotation (naming a Rollout that does not exist) and no hash, and assert that the annotation stays. Under `svc-01` it loses it (probe). The plan says option A changes this very Service, so the assertion will have to be turned round with the fix.

### 7. Four statements of the fix plans do not hold against the code

Table 3c, the four rows marked contradicted. For the ALB plan the consequence is other than written: after one reset the canary gets no traffic until the owner reconciles for a reason of its own.

To change: correct the four statements.

### 8. The result tables of the seeded bugs for these two packages do not exist

Observed. `test/e2e/seeded-bugs/README.md` (:208, :235) says the table of which test caught which `svc-*` and `ing-*` patch is in `test/migration-reports/service/seeded-bugs.md` and `…/ingress/seeded-bugs.md`. Neither file is in the tree or the history; `test/migration-reports/ingress/` does not exist. The commit messages of `b5893677` and `67f564d3` end with "Which test on a cluster catches which comes with the run."

Inferred: no default-run cluster test catches `svc-01`, `svc-02`, `svc-04`, `svc-06`, `svc-12`, `ing-01`, `ing-03`, `ing-04`, `ing-10`, `ing-12`. Unit tests catch all of these but `svc-01`.

To change: run the patches and the mutants of finding 1 on a cluster and add the two files, or take the sentences out of the README.

### 9. Three more ledger rows name a scenario that asserts part of the unit test

Part 4: I1, I10, S5. The unit tests stay, so nothing is lost; the rows say more than the scenarios do.

To change: a note on each row, as two rows of `service:` already have.

### 10. No cluster test has a Service whose Rollout the controller does not have in its cache

Inferred, with a probe. The read from the API server exists for Rollouts of another instance ID (`service/service.go:194-195`). Under `svc-12` the service controller does the same as the correct one for every Service of the five cluster tests. `ApplyManifestsOfAnotherInstance` now makes the test possible.

To change: one Service with hash and annotation that names a Rollout applied that way; it keeps both.

## What I could not check, and why

- **Anything on a cluster.** Whether the nine tests pass, how long they take, and how often the interleavings of finding 4 happen. The fork runs the plans cite cannot be seen from here.
- **The "45 seconds"** of two plans.
- **What the API server answers** to the mutants of finding 1: inferred, not run.
- **Admission of the manifests.** The helpers' objects decode into typed objects without unknown fields and the Rollouts pass `validation.ValidateRollout` (probe). CRD schema and server validation were not run.
- **The Rollout controller's side of the service tests** (`ensureSVCTargets`) is from reading. The nginx reconciler and the ingress controller were run on the tests' objects.
- **Other unit packages** for the 21 mutants: only `controller/` calls the two `NewController` (grep). The wrapper mutants were also run against `utils/ingress`, `rollout/trafficrouting/nginx` and `rollout/trafficrouting/alb`.

The main checkout is as it was (`git status` clean). Two worktrees of mine remain: `review2-work/base` and `review2-work/head`.

## Evidence

### A. Mutants: exact change at HEAD, and which tests fail

(p) = the test panics. The baseline change is the same edit on the baseline's lines, except where noted. "ctl" = `go test ./controller/` at HEAD.

**Service wiring, `service/service.go`**

| Id | Change at HEAD | Baseline | HEAD | ctl |
|---|---|---|---|---|
| S-W1 | :133 `…Informer().AddIndexers(rolloutsByServiceIndexers())` → `func(cache.Indexers) error { return nil }(rolloutsByServiceIndexers())` (baseline :105, same edit on the inline `cache.Indexers{`) | S5 | survives | survives |
| S-W2 | :116 delete `servicesLister: cfg.ServicesInformer.Lister(),` | S2–S7 (p) | survives | survives |
| S-W3 | :114 delete `rolloutsIndexer: …GetIndexer(),` | S3, S4, S5 (p) | survives | survives |
| S-W4 | :112 delete `kubeclientset: cfg.Kubeclientset,` | S4, S6 (p) | survives | survives |
| S-W5 | :113 delete `argoprojclientset: cfg.Argoprojclientset,` | S6, S7 (p) | survives | survives |
| S-W6 | :120 delete `serviceWorkqueue: cfg.ServiceWorkqueue,` | S8 (p) | survives | killed (p) |
| S-W7 | :122 delete `metricServer: cfg.MetricsServer,` | survives | survives | |
| S-W8 | :135 `cfg.ServicesInformer.Informer().AddEventHandler(` → `_ = (` | survives | survives | |
| S-W9 | :143 DeleteFunc body `controllerutil.Enqueue(obj, cfg.ServiceWorkqueue)` → `_ = obj` | survives | survives | |

**Service calls** (HEAD: the closures at :126 and :129-130; baseline: the calls at :183 and :207)

| Id | Change | Baseline | HEAD | ctl |
|---|---|---|---|---|
| S-C1 | `patchtypes.MergePatchType` → `patchtypes.JSONPatchType` | S4, S6 | survives | survives |
| S-C2 | → `patchtypes.StrategicMergePatchType` | survives | survives | |
| S-C3 | `Rollouts(namespace)` → `Rollouts("other")` | S7 | survives | survives |
| S-C4 (= svc-08) | `Rollouts(namespace).Get(ctx, name,` → `Rollouts(name).Get(ctx, namespace,` | S7 | survives | survives |
| S-C5 (= svc-09) | Patch call and `return err` → `_ = patchtypes.MergePatchType` and `return nil` | S4, S6 (p) | survives | survives |
| S-C6 | `Patch(ctx, name,` → `Patch(ctx, "other",` | survives | survives | |
| S-C7 | `Services(namespace)` → `Services("other")` | survives | survives | |
| S-C8 | `_, err :=` → `_, _ =`; `return err` → `return nil` | survives | survives | |
| S-C9 | Patch call → `Services(namespace).Update(ctx, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}, metav1.UpdateOptions{})` (baseline: `Update(ctx, svc, …)`) | S4, S6 (p) | survives | survives |

**Service patch constants**

| Id | Change | Baseline | HEAD | ctl |
|---|---|---|---|---|
| S-P1 | :36 `` `{"metadata": { `` → `` `{"metadata" { `` | S4 | survives | survives |
| S-P2 | :48 `"spec": {` → `"spec" {` | S6 | survives | survives |
| S-P3 | :49-51 the `"selector": {…: null}` object → `"selector": "<hash key>"` | S6 | survives | survives |
| S-P4 | :49-51 the same object → `"ports": null` | survives | survives | |

**Service logic**

| Id | Change | Baseline | HEAD |
|---|---|---|---|
| svc-01 | `!hasHashSelector {` → `!hasHashSelector && svc == nil {` | survives | survives |
| svc-02 | `CheckRolloutForService(rollout, svc) {` → `… \|\| rollout != nil {` | S6 (p) | S6 (p) |
| svc-03 | :218 `…(rollouts[i], svc) {` → `… && svc == nil {` | S5 | S5 |
| svc-04 | :231 `return nil` → `return err` | S3 | S3 |
| svc-05 | :244 `return removeSelectorAndManagedByPatch` → `return removeSelectorPatch` | S1, S6 | S1, S6 |
| svc-06 | :184 `return nil` → `return err` | S2 | S2 |
| svc-07 | :207 delete `c.enqueueRollout(rollout)` | S7 | S7 |
| svc-10 | :101 `return serviceutil.GetRolloutServiceKeys(ro), nil` → `return []string{}, nil` | S5 | S5 |
| svc-11 | :228 `[]byte(patch)` → `[]byte("{}")` | S4, S6 | S4, S6 |
| svc-12 | :203 `if hasManagedBy {` → `if hasManagedBy && svc == nil {` | S6 | S6 |
| S-R1 | insert before :207 `c.argoprojclientset.ArgoprojV1alpha1().Rollouts(svc.Namespace).Update(ctx, rollout, metav1.UpdateOptions{})` | survives | S7 (p) |
| S-R2 | insert before :204 a second `c.getRollout(ctx, svc.Namespace, rolloutName)` (baseline: a second clientset `Get`) | S6 | S6 |
| S-L1 | :227 `if patch != "" {` → `if patch != "" && len(svc.Annotations) > 0 {` | S4 (p) | S4 (p) |

**Ingress wiring, `ingress/ingress.go`**

| Id | Change at HEAD | Baseline | HEAD | ctl |
|---|---|---|---|---|
| I-W1 | :91 as S-W1, on `rolloutsByIngressIndexers()` | I5, I6 (p), I7 (p), I10 | survives | survives |
| I-W2 | :83 delete `ingressWrapper: cfg.IngressWrap,` | I1–I11 (p) | survives | survives |
| I-W3 | :87 delete `albClasses: cfg.ALBClasses,` | I5, I6 (p), I7 (p) | survives | survives |
| I-W4 | :88 delete `nginxClasses: cfg.NGINXClasses,` | I10 | survives | survives |
| I-W5 | :87-88 the two values swapped | I1, I6 (p), I7 (p), I10 | survives | survives |
| I-W6 | :82 delete `rolloutsIndexer: …GetIndexer(),` | I1–I7, I9–I11 (p) | survives | survives |
| I-W7 | :85 delete `ingressWorkqueue: cfg.IngressWorkQueue,` | I12 (p) | survives | killed (p) |
| I-W8 | :93 `cfg.IngressWrap.Informer().AddEventHandler(` → `_ = (` | survives | survives | |
| I-W9 | :86 delete `metricServer: cfg.MetricsServer,` | survives | survives | |

**Ingress update and wrapper**

| Id | Change | Baseline | HEAD | Other unit packages at HEAD |
|---|---|---|---|---|
| I-U1 | `alb.go:70` `Update(ctx, ingress.GetNamespace(), newIngress)` → `Update(ctx, "other", newIngress)` | I6, I7 | survives | ctl survives |
| I-U2 | `alb.go:70` third argument → `ingressutil.NewIngressWithSpecAndAnnotations(newIngress, newIngress.GetAnnotations())` | I6, I7 | survives | ctl survives |
| I-U3 | `alb.go:33` `ingress.DeepCopy()` → `ingress` | survives | survives | |
| I-U4 | `alb.go:70-71` `_, err =` → `_, _ =`; `return err` → `return nil` | survives | survives | |
| I-X1 | `utils/ingress/wrapper.go:437` the `Update` call → `li, err := ingress.legacyIngress, error(nil)` | I6, I7 (p) | survives | killed by `Test_IngressWrapUpdate` |
| I-X2 | `wrapper.go:489` `Ingresses(namespace).Get(name)` → `Ingresses(name).Get(namespace)` | I5, I6 (p), I7 (p), I10 | survives | killed by nginx reconciler tests |

**Ingress logic**

| Id | Change | Baseline | HEAD |
|---|---|---|---|
| ing-01 | `ingress.go:149` `return nil` → `return err` | I8 | I8 |
| ing-02 | `ingress.go:178` `c.enqueueRollout(rollouts[i])` → `_ = rollouts[i]` | I10 | I10 |
| ing-03 | `ingress.go:159` `case hasClass(c.nginxClasses, class):` → `…, class == "":` | I11 | I11 |
| ing-04 | `alb.go:30` delete `c.enqueueRollout(rollout)` | I5 | I5 |
| ing-05 | `alb.go:58` `if !modified {` → `if !modified \|\| len(rollouts) == 0 {` | I6, I7 (p) | I6, I7 (p) |
| ing-06 | `alb.go:63` `delete(newAnnotations, …ManagedAnnotations)` → `newAnnotations[…] = managedActions.String()` | I6, I7 | I6, I7 |
| ing-07 | `alb.go:106` `int64(100)` → `int64(0)` | I6, I7 | I6, I7 |
| ing-08 | `alb.go:112` `… != nil {` → `… != nil && port == "" {` | I7 | I7 |
| ing-09 | `alb.go:91` `tg.ServiceName == service` → `!=` | survives | survives |
| ing-10 | `alb.go:23` `return nil` → `return err` | I1, I3 | I1, I3 |
| ing-11 | `ingress.go:70` `return ingressutil.GetRolloutIngressKeys(ro), nil` → `return []string{}, nil` | I5, I10 | I5, I10 |
| ing-12 | `alb.go:36` `!ok {` → `!ok \|\| roName != "" {` | I5 | I5 |
| I-R1 | insert at `ingress.go:146` `c.client.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})` (plus the import) | survives | I8 (p) |
| I-L1 | `alb.go:50` `return nil` → `continue` | I2, I4 | I2, I4 |
| I-L2 | insert at `ingress.go:176` `if len(rollouts) == 0 { return fmt.Errorf("no rollout names %s", name) }` | I9 | I9 |
| I-L3 | `alb.go:63` the `delete(…)` → `_ = newAnnotations` | I6, I7 | I6, I7 |

### B. Probes (observed, unit level)

One sync of the service controller on the Services of the cluster tests:

| Service | Correct | Under a seeded bug |
|---|---|---|
| `plain` (no hash, no annotation) | no read, no patch | `svc-01`: the same |
| no hash, annotation → missing Rollout (in no test) | no read, no patch | `svc-01`: 1 read, hash-and-annotation patch |
| no hash, annotation → own Rollout | no read, nothing enqueued | `svc-01`: 1 read, enqueued |
| `orphan` (hash, annotation → missing Rollout) | 1 read, hash-and-annotation patch | `svc-02`: the same |
| hash, annotation → Rollout that does not name it (S6 only) | 1 read, hash-and-annotation patch | `svc-02`: enqueued, no patch |
| hash, annotation → own Rollout | 1 read, enqueued | `svc-07`: nothing; `svc-12`: 0 reads, enqueued |
| hash, no annotation, own Rollout in index | 0 reads, enqueued | `svc-03`, `svc-10`: annotation-only patch, nothing enqueued |
| hash, annotation → own Rollout, read answers 500 | nil error, 1 read, hash-and-annotation patch | prototype A: error returned, 1 read, no patch. Prototype A+B: 0 reads, enqueued |

Ingress controller in networking/v1 mode on the Ingresses of `albIngress`:
- `managed-not-json`, `action-not-json`, `action-no-group`: no error, no update.
- `split`, `split-sticky`: one update, managed annotation gone, action equal to `resetAction(…)`.
- `theirs` not in the index: reset. In the index: untouched, Rollout enqueued.
- The owner's sync of the reset Ingress: no update, nothing enqueued.
- nginx Rollout in the index: canary Ingress present → enqueued; gone → nothing.

Nginx reconciler with a fake clientset on the objects of `nginxRollout("repaired")`: canary Ingress created with weight 0 and class `nginx`; weight 50 put back to 0; after the test's patch of the stable Ingress the canary has `/` and `/extra`, both to `repaired-canary`.

### C. Seeded bugs against the default-run cluster tests (inferred, not run)

| Caught by | Patches |
|---|---|
| `TestServiceRepairedByItsRollout` | svc-03, svc-07, svc-08, svc-10 |
| `TestServicesNobodyManages` | svc-05, svc-09, svc-11 |
| `TestIngressRepairedByItsRollout` | ing-02, ing-11 |
| `TestIngressALBResetWhenItsRolloutIsGone` | ing-05, ing-06, ing-07, ing-08, ing-09 |
| none of the five service / four ingress tests | svc-01, svc-02, svc-04, svc-06, svc-12, ing-01, ing-03, ing-04, ing-10, ing-12 |

### D. Files and commands

Everything is in `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review2-work/`:

- `mut/mutants.diff` — every mutant as a hunk for both commits, with its results
- `mut/matrix-all.json`, `mut/matrix-S-C9.json`, `mut/matrix-batch3.json` — per-test results
- `mut/cross.json` — the other unit packages at HEAD
- `probe/service-probe.out`, `probe/ingress-probe.out`, `probe/nginx-probe.out`, `probe/plan-prototypes.out` — probe outputs
- `probe/zz_probe_service_test.go`, `probe/zz_probe_e2e_test.go`, `probe/zz_probe_nginx_test.go` — the probes
- `cov/base.out`, `cov/head.out` — coverage profiles
- `scripts/mutants.py`, `scripts/matrix.py`, `scripts/batch2.py`, `scripts/batch3.py`, `scripts/extract.py` — to run it again

Method: per mutant and commit, `go test -vet=off -c -overlay <json> ./<pkg>/`, then each top-level test alone with `-test.run '^Name$'`, so a panic in one does not hide the others. Coverage: `go test ./service/ ./ingress/ -count=1 -coverprofile=…` in each tree.

## Resolution

Added by the author of the tests, after the review. The review is of the tree
at `081b38e0`. What was changed for it is in `bbeb8426` (tests, fixtures,
ledger, plans, the service patches), `2e5844a4` (the ingress patches and the
store of the ingress unit tests) and `471bdb9c` (the evidence of one plan).

Runs after the changes, all on the fork:

| Run | What | Result |
|---|---|---|
| 46221593724, commit `bbeb8426`, Kubernetes 1.37, controller inside the test binary | the ten tests of the two files by name, three times, reruns off | the six that run by default passed every time, the slowest in 10 seconds; the four known failures failed every time, each as its plan says |
| 46221598525, commit `bbeb8426`, Kubernetes 1.37, controller inside the test binary, up to two reruns | the 24 `svc-*` patches against `-run Service` | `../service/seeded-bugs.md` |
| 46222007293, commit `2e5844a4`, the same | the 20 `ing-*` patches against `-run Ingress` | `../ingress/seeded-bugs.md` |
| 46222618627, commit `2e5844a4` | the whole suite, Kubernetes 1.34 to 1.37 | passes on all four in 326 to 433 seconds, 206 tests; one test passed at its second attempt, on 1.34: `TestBlueGreenUpdate` |

Twenty of the review's mutants are patches now, `svc-13` to `svc-24` and
`ing-13` to `ing-20` in `test/e2e/seeded-bugs/`; the two `seeded-bugs.md`
have what catches each, before and after and on a cluster.

| # | Finding | What was done |
|---|---|---|
| 1 | Twenty-one mistakes that the unit tests caught are caught by no unit test now | **Wiring (11).** `service/newcontroller_test.go` and `ingress/newcontroller_test.go` are new: each has a `TestNewController` that calls `NewController` with informers that have no client and are never started, puts a Rollout into the informer's store and finds it through the index, and asserts the lister or the wrapper, the clientsets, the lists of classes and the queues. Ten of the eleven are patches (`svc-13` to `svc-17`, `ing-13` to `ing-17`) and are caught by the new test of their package; I-W4, which is not a patch, was run by hand and is caught too. So are S-W6 and I-W7 (`svc-18`, `ing-18`), the two queues, which the review found caught only by a panic in the tests of another package. **What is sent (5).** `TestRemovePatches`, new, applies both patch constants of the service controller to a Service as JSON merge patches and compares the Service after; it catches S-P1 and S-P2 (`svc-21`, `svc-22`), S-P3 (not a patch; run by hand), and S-P4 (`svc-23`), which nothing caught before. The store that the ingress unit tests use in place of a clientset refuses what the fake's tracker refused, an object that is not of the namespace of the request and an Ingress that does not exist; I-U1 and I-U2 (`ing-19`, `ing-20`) are caught by the same two tests as at the baseline. **Inside the calls (5).** Not changed: the read of the Rollout and the patch of the Service are one line each in `NewController`, and a unit test without a clientset cannot run them. S-C1, S-C3, S-C4, S-C5 and S-C9 are `svc-19`, `svc-20`, `svc-08`, `svc-09` and `svc-24`; each is caught on a cluster by tests of `service_controller_test.go`: the three about the patch by `TestServicesNobodyManages`, `TestServiceCleanUpIsRetried` and `TestServiceOfAnotherInstanceIsLeftAlone`, the two about the read by `TestServiceRepairedByItsRollout` and `TestServiceOfAnotherInstanceIsLeftAlone`. The header of `service/body-exceptions.yaml` now says all three things the tests lost. **S-P1 on a cluster.** `TestServicesNobodyManages`, `TestServiceOfAnotherInstanceIsLeftAlone` and `TestIngressALBResetWhenItsRolloutIsGone` assert that no sync of the controller ended in an error for their namespace (`Test.ExpectNoControllerSyncErrors`, controller inside the test binary only); with S-P1 (`svc-21`) `TestServicesNobodyManages` fails on that assertion, three of three, with `invalid JSON patch` for the Service `unmarked`. The same assertion catches `ing-10`, which no cluster test caught before. |
| 2 | `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` is tied to one fix and can pass with the defect | Rewritten. Its Rollout is one of another instance ID, which the controller cannot have in its cache, so the read it makes fail is made with option A alone and with B on top. It no longer looks at the Service two seconds later: it waits until the controller has cleaned an orphaned Service that was made after the failed read, and asserts that the controller wrote nothing to the Service under test. It fails as before (three of three); the plan has the new evidence next to the old. |
| 3 | `TestIngressALBOfAnotherInstanceIsLeftAlone` passes only with option A, and "another instance" is "no label" | `ApplyManifestsOfAnotherInstance` gives the objects the instance ID of a controller that does not exist, so the Rollout is nobody's also when the e2e controller runs without an ID. The test still fails three of three. The test and the plan say that the test validates option A and what option B needs. |
| 4 | Tests that change an object of a Rollout "at rest" do not wait for the Rollout to be at rest | `When.WaitForUnchanged` is new: it waits until the resource versions of the Rollout and of its Services, or its Ingresses, have been the same for three seconds. Both helper functions end with it, and the two tests that make a second change wait again before it. It needs no controller inside the test binary. It cannot see a reconcile that is queued and writes nothing; the two plans whose tests could pass that way say so. |
| 5 | The ledger row of `TestSyncServiceWithManagedByWithNoRolloutReference` names a scenario for another case | `TestServicesNobodyManages` has the case now: the Service `disowned` names a Rollout that exists and does not name it. With `svc-02` the test fails waiting for that Service to be cleaned; no cluster test of the earlier run caught that patch. The row has a note. |
| 6 | In `TestServicesNobodyManages` the assertion on the Service without a hash cannot fail | The Service with neither mark is gone. In its place is the one the review proposed, with the annotation and no hash, naming a Rollout that does not exist; the test asserts that it keeps the annotation, which is what the controller does today. With `svc-01` it loses the annotation and the test fails; that patch was caught by nothing before. The plan `service-without-hash-not-repaired.md` says that option A turns this assertion round. |
| 7 | Four statements of the fix plans do not hold against the code | Corrected: what happens after a reset of another controller's ALB Ingress (the owner is not told; the reset stays until the Rollout reconciles for a reason of its own); what the early return for a Service without a hash saves (the lookup, not a patch); which option each of the two tests validates. Also the imprecise ones: the 45 seconds were the wait of that run, the default is 90; the reset of an ALB Ingress comes with the Ingress's next event, not with the deletion of the Rollout; the second way a known-failure test can pass without its fix. |
| 8 | The result tables of the seeded bugs did not exist | They were committed while the review ran (`05015ad5`) and are regenerated now for all 44 patches, with the runs above. |
| 9 | Three more ledger rows name a scenario that asserts part of the unit test | Notes on the rows of `TestInvalidManagedALBActions`, `TestSyncIngressReferencedByRollout` and `TestSyncServiceWithNoManagedBy`. The row of `TestInvalidPreviousALBActionAnnotationKey` names the scenario too: its case is the scenario's Ingress `managed-not-json`. |
| 10 | No cluster test has a Service whose Rollout the controller does not have in its cache | `TestServiceOfAnotherInstanceIsLeftAlone` is new: a Service with the hash and the annotation whose Rollout has another instance ID keeps both. With `svc-12`, which no cluster test of the earlier run caught, the Service is stripped and the test fails. The same test catches the two patches about the read of the Rollout (`svc-08`, `svc-20`). |

Not acted on, from the parts of the review that are not numbered findings:

- The mutants that survive the unit tests at both commits and are not about
  the migration: S-W7 to S-W9, I-W8, I-W9 (the metrics server and the event
  handlers of `NewController`, which no unit test fires), S-C2, S-C6 to S-C8,
  I-U3, I-U4. They are not patches.
- A failed update of an Ingress is tested at neither commit (I-U4), and is
  not now.
- `TestIngressRepairedByItsRollout` has one stable Ingress with its class in
  the annotation; the multi-Ingress case and `ingressClassName` are asserted
  by the unit test only, and the ledger says so.
