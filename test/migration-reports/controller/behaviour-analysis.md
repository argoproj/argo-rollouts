<!--
This review was written by a separate agent that had the code, the tests
before and after the change and the files they come with, and not the
author's reasoning. It is committed as it was written. The paths under
"scratchpad" in it are the review's own working files, which are not in the
repository. What was done about each of its points is in "Resolution" at the
end, which the author of the tests added. The review is of the tree at
`da6f3c2a`; several things it describes are no longer so.
-->

# Independent review: the tests of `controller/` and `controller/metrics` without fake clientsets

`report.md` could not be written: the file tool refuses report files from this agent, so this message is the only copy of the report.

Reviewed: commits `0123fed2`, `d98b9482`, `b96335c7`, `da6f3c2a` ("after" = `da6f3c2a`), against `2e5844a4` ("before") and, where a claim is about upstream, `b8d4cc3e`.
Everything was run locally (go1.26.10, linux/amd64) in worktrees of my own under `review3-work/`. The main checkout was only read.

## 1. Verdict in short

- **Production change: no change in behaviour found.** Both function fields are set on every path that calls them, and the Lease lock is built exactly as before.
- **`controller/metrics`: nothing weaker.** 50 mutants of mine give the same verdict from the same tests before and after (32 caught, 18 not).
- **`controller/`: one loss, eleven gains, and several gaps that are not new.** Of 71 mutants that exist on both sides, the tests caught 31 before and 41 after.
- **The one loss is outside `controller/controller.go`.** It is a failure in the "Istio detected" path of the rollout controller, which the old fixture ran in every Manager test and the new one never reaches. The written record does not mention it, and one commit message says the opposite.
- **No test failed, and no data race was reported, in any repeated run** of the "after" tests (section 6).
- **Several written claims do not hold as written** (section 7). None hides a defect; they are about counts, scope, and one file that did not exist at `da6f3c2a`.

A container restart at about 05:27 UTC killed three of my runs. The missing results (8 controller mutants and 46 metrics mutants on the "after" tree) were re-run afterwards, one process at a time. All worktrees were clean after the restart and no test process was left.

## 2. Observed and inferred

**Observed (ran):**

- `go build ./...` and `go vet ./controller/...` at `da6f3c2a`: clean.
- Every top-level test of both packages, each on its own, from one test binary per tree: all pass before (12 + 21) and after (15 + 21).
- 79 mutants of `controller/` (71 on both trees, 8 that only exist after) and 50 of `controller/metrics`, each built once per tree, each test run on its own. A test that panicked or did not end within 35 s counts as failing.
- I read the failure reason of every kill in the "after" logs: each is the expected assertion, panic or "Run did not return". The "before" kills are in `out/kill-reasons.txt` too.
- The author's 24 patches (`ctl-*`, `met-*`): each produces a file byte-identical to one of my mutants at `da6f3c2a`, so the same runs cover them. I also ran `git apply --check` of each against the three trees.
- Statement coverage of the whole repository by the tests of `controller/` at `2e5844a4`, `b96335c7` and `da6f3c2a`, and by the tests of `controller/metrics` at `2e5844a4` and `da6f3c2a`, with the difference block by block.
- Repeated runs, with and without `-race`, with shuffling and under CPU load (section 6).
- Four scratch tests of my own (`exp/controller/zz_review*_test.go`):
  - E1: the Istio answer of a real Manager on a server that knows VirtualServices.
  - E2: the elector's calls on `memoryLock` against a Lease on a fake clientset.
  - E3: what the `noCluster` client returns.
  - E4: a test that asserts the factories are started and that `Run` blocks.
- `bodydiff -dir controller` and `ledger-check` as CI runs them, and a probe of the stale-entry report.

**Inferred (read):**

- That the production change cannot change behaviour for a Manager built outside the tests (every constructor call and `Manager{` literal).
- That `ctl-04` is an equivalent mutant (`startLeading` and client-go's elector).
- What the e2e harness does with a Manager that does not start or stop (`test/fixtures/controller.go`); nothing on a cluster was run.
- Why the 21 metrics tests cannot tell the two fixtures apart (the listers, the informers and the tests); the mutant runs agree.

## 3. Findings, most serious first

### F1. A failure the Manager tests caught before is caught by no test of the package now, and the record says nothing was lost

**What is wrong.** The old fixture's fake dynamic client answered every list. So in every test that ran a Manager, the rollout controller found Istio, waited for its two Istio informers (started by the Manager's dynamic factory) and started its ten Istio workers. The new fixture gives the rollout controller a client whose every call fails, so it waits for Istio to be installed and goes no further. `controller/` no longer runs that path.

**Evidence.**

- Observed, logs: `TestPrimaryController` before logs `Istio detected`, `Starting istio workers`, `Istio workers (10) started`, `All istio workers have stopped`; after, none of these.
- Observed, coverage over the whole repository: 14 statements of `rollout/trafficrouting/istio/controller.go` (lines 136–156) and 1 of `utils/istio/istio.go` (line 21) are run at `2e5844a4` and at neither `b96335c7` nor `da6f3c2a`.
- In `controller/controller.go` itself the number of statements not run is 24 on each side (167 of 191 run before, 172 of 196 after).
- Observed, mutant X01 (a panic after `log.Info("Starting istio workers")`): before, `TestPrimaryController`, `TestPrimaryControllerSingleInstanceWithShutdown` and `TestRunReturnsNilWhenLeaseIsLost` panic. After, all 15 tests pass (re-run in isolation, same result).
- Observed: the mutant is still caught elsewhere, by `TestRun` of `rollout/trafficrouting/istio`. That test stands on `dynamicfake` and `rolloutfake`, the kind of test this migration is removing.
- The record: `body-exceptions.yaml` lists what the two tests lose as "the informers of the kube factory ... and the Lease". The commit message of `da6f3c2a` says the Istio `Start` statement "was the only one the unit tests of the package ran before and no longer ran". That is true of `controller/controller.go` and false of what the package's tests ran.

**What to change.**

- Say it in `body-exceptions.yaml` and on the two ledger rows: the Manager tests no longer run the rollout controller's Istio path, and `rollout/trafficrouting/istio:TestRun` is what runs it now.
- Carry that dependency into the ledger of that package when it is migrated, so its replacement keeps a run of `IstioController.Run` through "Istio detected".
- Correct the sentence in the commit record; a follow-up note is enough.

### F2. Two things the new tests are said to assert are asserted only on the test's side of the seam

**What is wrong.**

1. *Whether a Manager finds Istio on a cluster that has it* is asserted by nothing. `TestRunStartsTheIstioInformersOnlyWithIstio` replaces `cm.istioExists` with a stub. `TestManagerAsksItsCluster` calls the real one only against a server that answers 404, and asserts `false`.
2. *Who the Manager says it is* is asserted only as "not empty". `TestRunTakesTheLeaseOfItsInstance` compares the holder of the lock with the identity the lock was created with, which is whatever the Manager passed.

**Evidence (observed).**

- C17 (`cm.istioExists` always false): all 15 tests pass. Its before-side twin S09 also survived before, so this is not a regression. But the ledger row says the tests assert "that the informers for Istio are started for a cluster that has Istio and for no other".
- L08 (every instance uses the same constant identity) and L09b (the identity is the lock name) survive before and after.
- L10 (`ReleaseOnCancel: true`) is caught after, so the holder assertion is not empty; it just does not look at what the identity is.
- Scratch test E1: `NewManagerFromOptions` on `newTestAPIServer(t, "/virtualservices", http.StatusOK)` gives `cm.istioExists() == true`. The positive case costs one more server and one assertion.

**What to change.** Add the positive case to `TestManagerAsksItsCluster`. In `TestRunTakesTheLeaseOfItsInstance`, assert that the identity starts with the host name and that two Managers get different identities.

### F3. What the two five-second tests "only ran" is still mostly asserted by nothing, and they now run less

**What is wrong.** This is not a regression: each of these mutants survives before and after. But the new fixture makes them cheap to catch. The two tests that used to at least run the real thing now run empty factories for ten of the package's eleven seconds.

**Evidence (observed).** These survive on both sides:

- L03, which is the author's `ctl-13`: without leader election `Run` returns as soon as the controllers are started. With it, `TestPrimaryControllerSingleInstanceWithShutdown` passes in 0.1 s instead of 5 s and nothing fails.
- S01, S03, S04, S05, S02: an informer factory is not started, or the cluster factory is started in the wrong mode.
- S13, S14, S15: one controller, or all six, are never run.
- R01, R02: the healthz or the metrics server is never started.
- S06, S12: unsynced ConfigMap/Secret caches or an unsynced cluster-scoped cache are not an error.
- S22: a controller is started before the caches are synced.
- R07, L18, L21: `Run` does not wait for the controllers; the elector runs on the caller's context; `leadCtx` is never cancelled.

Also, no unit test on either side runs an analysis-only Manager through `Run`; that branch of `startLeading` is not executed.

Scratch test E4 (`TestReviewRunStartsItsFactoriesAndBlocks`, about 40 lines on the new fixture, counting stubs for all six factories) passes on the code as it is. It fails with L03 ("Run returned before its context was done"), with S03 and with S05.

**What to change.** Add such a test: it closes `ctl-13` and the two factory mutants it was run against, S03 and S05, at unit level. S01, S02 and S04 are other factories of the same six that it counts; I did not run it against those. Whether to keep the two five-second tests after that is the maintainer's call; they assert nothing.

### F4. Five tests that existed before the change are outside both guards

**What is wrong.** `ledger-check` and `bodydiff` are keyed to upstream. The five tests of `options_test.go` that existed at `2e5844a4` do not exist upstream, so they have no ledger row and their bodies are compared with nothing. Three of them ran on the fake-clientset fixture, and one had a reactor on it.

**Evidence (observed).**

- `bodydiff -dir controller` prints "compared 28 tests: 26 identical, 2 accepted exceptions": 7 + 21, none of the five.
- The body of `TestRunReturnsNilWhenLeaseIsLost` changed in `0123fed2`; only the commit message records it.
- The CI step is named "No unit test body of controller/ changed without a recorded reason".

**What to change.** Either give the branch-born tests rows and a second base (`2e5844a4`) for `bodydiff`, or say in `body-exceptions.yaml` and in the step's name that the check covers the upstream tests only, and list the one body that changed.

### F5. Written claims that do not hold as written

Section 7 has each with its evidence. In short:

- The README says the results table "is in `test/migration-reports/controller/seeded-bugs.md`". At `da6f3c2a` that file does not exist; the commit message of the same commit says it "comes with the next commits".
- "Each was run against the unit tests of the package before that change": `ctl-10`, `-11`, `-12`, `-15` do not apply to `2e5844a4`.
- Ledger: "seven more tests" is eight at `da6f3c2a`.
- `0123fed2`: "which both constructors set" is true of `newLeaseLock` only.
- `d98b9482`: "The 21 tests ... get the configuration ... from one function": 20 do.
- `da6f3c2a`: "the only one" (F1).
- README row `ctl-04` describes a behaviour the patch cannot produce.

**What to change.** Correct the sentences. Drop `ctl-04` or relabel it as a line no test can observe.

### F6. Assertions in the new tests that never decide, or decide on a harmless change

**Evidence (observed and inferred).**

- `assert.NotEmpty(t, f.lock.identity)`: with an empty identity client-go refuses to build the elector, `Run` returns "Lock identity is empty" and `assert.NoError` has already failed (L09).
- `assert.True(t, led.Load())`: in every mutant where the Manager does not lead, `Run` does not return and `runManager` fails first (L14, S11). In no mutant was it the line that decided.
- `assert.Nil(t, cm.istioExists)` for the analysis-only Manager fails on C21, which sets the function to "no Istio" there. That change is harmless, and arguably safer than a nil function.
- `countingFactory.Start` ignores its argument, so a start with the wrong stop channel passes.
- "Leads" in `TestRunTakesTheLeaseOfItsInstance` means "reached the last cache wait": the test cancels the context there, so no controller is ever run in it.

**What to change.** Replace the first with the identity assertions of F2. Drop the third, or assert behaviour instead: an analysis-only Manager must not panic when it leads.

### F7. Hazards that were there before and are unchanged (for the record)

- Observed: when a server is not shut down (R03, R04, R09), `assert.Equal(t, http.ErrServerClosed, cm.healthzServer.ListenAndServe())` does not fail, it blocks. `TestRunReturnsLeaderElectionErrors` then ends only by the timeout of `go test`.
- Observed: `go test -count=2 ./controller/metrics/` fails in six tests, before and after alike, because of package-level counters. Repeating that package needs one process per run.

## 4. The production change (`controller/controller.go`)

- **Constructor calls and literals.** `Manager{` occurs three times in the repository: `newAnalysisManager`, `newManager`, and the test fixture. `cmd/rollouts-controller/main.go:167` and `test/fixtures/controller.go:171` build their Manager with `NewManagerFromOptions`, which ends in one of the two constructors. `NewManager` and `NewAnalysisManager` are called only by their tests.
- **`newLeaseLock`.** Both constructors set it, before anything that can fail. It is called only in `lead`, on the election path, so it cannot be nil for a constructed Manager. Observed: C13 and C14 (assignment removed) fail `TestManagerAsksItsCluster`.
- **`istioExists`.** Only `newManager` sets it. It is called only in the branch of `startLeading` that an analysis-only Manager does not take, and nothing changes `onlyAnalysisMode` after construction. So it is nil for an analysis-only Manager and never called there (inferred; no unit test runs that Manager).
- **The lock.** Before, `lead` built `&resourcelock.LeaseLock{LeaseMeta: {Name: lockName, Namespace: electOpts.LeaderElectionNamespace}, Client: c.kubeClientSet.CoordinationV1(), LockConfig: {Identity: id}}`. After, it calls `c.newLeaseLock(lockName, electOpts.LeaderElectionNamespace, id)`, which returns the same struct from the same four values, evaluated at the same point. Observed: C18, C19, C20 and L05–L07 are caught after.
- **The Istio question.** Before: `istioutil.DoesIstioExist(c.istioPrimaryDynamicClient, c.namespace)` at the call. After: a closure over `cm` that reads the same two fields when called. Same result.
- **One thing to know, not a defect.** The method value and the closure are bound to the Manager the constructor made. A copy of the struct would still ask the original. Nothing in the repository copies a Manager.

## 5. The stand-ins of the fixture

- **`memoryLock`.** Observed (E2): the same Manager, once on `memoryLock` and once on `clusterLeaseLock` over a fake kube clientset, in three scenarios. `Run` returns the same and the elector makes the same calls.
  - Leading, then cancel: `Get(not found), Create, Update`.
  - Lease lost: the same, then `Update(err), Get(held)` repeated until the renew deadline.
  - A later `Get` sees the record held in both.
  - It does not model a second contender or resource versions; no test has two contenders.
- **`noCluster`.** Observed (E3): a list returns after 138 µs with `proxyconnect tcp: this test has no cluster`, also with `HTTP_PROXY` set, so nothing leaves the process. It is what takes the Istio path away (F1).
- **`noEvents`.** `K8sRecorder()` returns nil. No controller is given work, so nothing records; the old `FakeEventRecorder` recorded nothing either. It cannot hide anything these tests looked at.
- **Informer factories without a client.** The factories the Manager starts are new and empty, so `Start` does nothing. The informers the controllers are built on belong to other factories that are never started. Before, the kube and dynamic factories started real informers on the fakes. No mutant in `controller.go` was caught through that (S01–S05 and S19 survive before too); the loss is F1.
- **`countingFactory`.** It embeds a nil interface: any other method the Manager called on it would panic, which is loud. It ignores the stop channel (F6).
- **`newAPIClients`.** Real clients on an httptest server that answers 404 to everything but `/version`. It is stricter than the fakes for anything but the ConfigMap read: a list or a create fails here and succeeded on a fake. C01 and C02 are caught as before.
- **Ingress mode.** The fixture's ingress wrapper changed from the extensions mode to the networking mode. No test of the package touches an Ingress.

## 6. The new tests, timing, races

Each assertion can fail, with the exceptions in F6:

| Test | Mutants that fail it |
|---|---|
| `TestRunTakesTheLeaseOfItsInstance` | L01, L05, L06, L07 (name, namespace), L09, L10 (holder), L14, L19 (no record), S11, S20 |
| `TestManagerAsksItsCluster` | C04, C05, C08 (panic), C13, C14, C15, C16, C18, C19, C20, C21 |
| `TestRunStartsTheIstioInformersOnlyWithIstio` | S07 (both cases), S08 (istio=false), S09 (istio=true), S11, S20, S21 |

Timing, by reading:

- `cache.WaitForCacheSync` runs its condition once before it looks at the context. So a sync function that cancels and returns true makes the wait succeed every time.
- `TestRunReturnsNilWhenLeaseIsLost` refuses updates only after the last cache wait, so the lease cannot be lost before leading starts.
- The one timing margin is old: `TestRunReturnsErrorWhenCachesDoNotSync` catches `ctl-05` only if the elector stops within its 200 ms sleep. It did on both sides.

Repeated runs of the "after" tests (observed):

| Run | Result |
|---|---|
| `controller/`, one process, `-test.count=10` | pass, 110 s |
| `controller/`, `-race`, `-test.count=3 -test.v` | 45 of 45 pass, 0 data races |
| `controller/`, `-race`, `GOMAXPROCS=1`, 8 busy loops, `-test.count=5 -test.shuffle=on` | 75 of 75 pass, 0 data races |
| `controller/`, `-race`, 4 busy loops, the eight quick tests (three new, three `TestRunReturns*`, two constructors), `-test.count=60 -test.shuffle=on` | 480 of 480 pass, 0 data races |
| `controller/metrics`, `-race -test.shuffle=on`, 10 separate processes | 10 of 10 pass, 0 data races |
| `controller/` before, `-test.count=5` (for comparison) | pass |

No "address already in use" in any log I searched: the `-count=10` run and the two `-race` runs under load.

## 7. The written claims

H = holds, P = holds in part, N = does not hold, U = cannot be checked here.

**`test/migration-reports/controller/body-exceptions.yaml`**

| # | Claim | | Evidence |
|---|---|---|---|
| 1 | Read by `bodydiff -dir controller ... -exceptions ...` | H | ran: exit 0, "26 identical, 2 accepted exceptions, 0 unexplained" |
| 2 | An entry whose test no longer differs is reported as stale | H | probe entry for `TestLeaseLockName`: "STALE", exit 1 |
| 3 | The comparison takes in `controller/metrics`, which are as they were | H | 28 compared = 7 + 21 |
| 4 | 7 tests upstream, 5 with the bodies they had | H | same run |
| 5 | The Manager had two fake clientsets, informers on them, the fake clientset for its Lease; it has no clientset now | H | diff. It does have one client: `noCluster`, for the rollout controller |
| 6 | Factories without client and nothing to start; informers never started; lock a record in the test; Istio answered by the fixture | H | diff. The rollout controller's own Istio question is answered by `noCluster` |
| 7 | The Manager got two functions that its constructors set | P | `istioExists` is set by `newManager` only |
| 8 | What the two tests lose: the kube factory's informers on a fake, and the Lease through one | N | incomplete: also the two Istio informers of the dynamic factory and the rollout controller's Istio path (F1) |
| 9 | Neither test asserts anything, before or after | H | bodies |
| 10 | `TestNewManager` entry (reads a ConfigMap and exits on failure; five fakes became five real clients on the server of `TestNewManagerFromOptions`; call and three assertions unchanged) | H | diff; `InitializeConfig` then `log.Fatal` |
| 11 | `TestNewAnalysisManager` entry | H | diff |

**`test/migration-ledger.yaml`, section `controller`**

| # | Claim | | Evidence |
|---|---|---|---|
| 1 | All 7 upstream tests stay under their names; three never used a clientset; the two that run a Manager keep their bodies | H | `ledger-check`: 7 tests, 7 rows; `bodydiff` |
| 2 | The two constructors' tests cannot do without something that answers a read | H | inferred from `InitializeConfig` and `log.Fatal` |
| 3 | "seven more tests, in controller/options_test.go" | N | eight at `da6f3c2a`: five from before the change, three added by it; `da6f3c2a` added the eighth and left the count |
| 4 | "never on a fake clientset upstream" | P | true to the letter (they are not upstream); three of them ran on the fake-clientset fixture at `2e5844a4` (F4) |
| 5 | Each is named on the row of an upstream test | H | all eight are named |
| 6 | `NewManager` / `NewAnalysisManager` have no caller but their tests; binary and e2e harness use `NewManagerFromOptions` | H | grep |
| 7 | `TestPrimaryController` row: the three other tests assert which lock is asked for; that the Manager becomes its holder and then leads; that election that cannot be set up is an error; that `Run` returns when the Lease is lost | P | Lock: H (L05–L07). Holder: only against the identity passed (F2). "Then": order not asserted as such, but L19 is caught. Errors: H (L04, L12, L20). Lost lease: H (L17, L22) |
| 8 | `...SingleInstance...` row: the other two assert what `Run` returns when it cannot start, and that the Istio informers are started for a cluster that has Istio and for no other | P | First: H. Second: at the seam only (S07–S09 caught; C17 survives) |
| 9 | The old fixture always found Istio and nothing looked | H | the log line in the baseline run of `TestPrimaryController`; S07–S09 survive before |
| 10 | The e2e harness fails the run when the Manager does not start or returns an error when stopped | U | by reading `test/fixtures/controller.go` it does; not run |

**Section `controller/metrics`:** "all 21, with the bodies they have upstream", "the same generated listers over stores in memory", "nothing in the package uses a fake clientset", "bodydiff compares these bodies too": all H (diff, grep, the 28 of bodydiff).

**`test/e2e/seeded-bugs/README.md`, the two sections**

| # | Claim | | Evidence |
|---|---|---|---|
| 1 | Each `ctl-*` was run against the unit tests before and after | U / P | 11 of 15 apply to `2e5844a4`; `ctl-10`, `-11`, `-12`, `-15` do not, and the README does not say equivalents were used |
| 2 | The table is in `test/migration-reports/controller/seeded-bugs.md` (both sections) | N at `da6f3c2a` | the directory holds only `body-exceptions.yaml` |
| 3 | "Before" is `2e5844a4` and not upstream: most of the tests, and the code that returns errors, are of this branch | P | 11 of the 15 patches do not apply upstream. By count 5 of the 12 tests are of this branch; all tests that catch a `ctl` patch before are |
| 4 | No result in the `killmatrix` baseline | H | no `ctl-`/`met-` under `hack/testmigration/baseline/` |
| 5 | The controller inside the test binary runs without leader election | H | `opts.LeaderElection.LeaderElect = false` |
| 6 | The Lease patches show only with `e2e_controller` set to `external`; how to dispatch | U | no cluster, no GitHub; the workflow inputs exist |
| 7 | The 15 `ctl` rows say what the patches do | H for 14 | `ctl-04`: the patch removes the line, but the behaviour in the row cannot occur. `startLeading` fails only when its context is done; that context is the elector's, done only when the elector is already stopping. Observed: survives before and after |
| 8 | Each `met-*` was run against the tests as upstream and as now | U | all nine apply to `b8d4cc3e` and `da6f3c2a`; my runs: seven caught by the same tests on both sides, `met-01` and `met-02` by none |
| 9 | The 9 `met` rows say what the patches do | H | read |

**Commit messages**

| Commit | Claim | | Evidence |
|---|---|---|---|
| `0123fed2` | The fixture builds a Manager without a clientset | H | diff |
| | Production code, no change in behaviour | H | section 4 |
| | "functions of the Manager, which both constructors set" | P | `istioExists`: `newManager` only; the new test asserts it is nil for the other |
| | The rollout controller gets a real dynamic client whose every call fails before it leaves the process | H | E3 |
| | The tests of `Run` keep their bodies, but for `TestRunReturnsNilWhenLeaseIsLost` | H | diff |
| | "Their five fakes became real clients" | H | `TestNewAnalysisManager` had three |
| | `TestRunTakesTheLeaseOfItsInstance`: "asserted by no test before" | H | L05, L06, L07, L10, L19 survive before |
| | `TestManagerAsksItsCluster`: "has both functions" | P | the analysis-only Manager has one |
| | No test file of the package imports a fake | H | grep at `0123fed2` |
| | A ledger row for each of the 7; CI compares their bodies | H | ran both commands |
| `d98b9482` | "The 21 tests ... get the configuration ... from one function" | N in the count | 20 call it; `TestGetStrategyAndTrafficRouter` does not |
| | The same generated listers over stores in memory; the server reads the cluster through nothing else | H | diff; `ServerConfig` |
| | No test body changed; no file imports a fake clientset | H | bodydiff, grep |
| `b96335c7` | The table "comes with the next commits" | H | and it contradicts the README of the same commit (README row 2 above) |
| `da6f3c2a` | The old fixture always found Istio and started the Istio informers in every test; nothing looked | H | in the old fixture that `Start` was a second start of the same factory |
| | "that one statement was the only one the unit tests of the package ran before and no longer ran" | P | H for `controller/controller.go`: at `b96335c7` it is the only block not run there and run at `da6f3c2a`. N for what the tests ran (F1) |
| | "Inverting the condition by hand makes both cases fail" | H | S07: both subtests fail |

A note on scope. While I worked, the main checkout moved to `94e88452`, which adds `test/migration-reports/controller/seeded-bugs.md` and `results.md`. They are not among the four commits and I did not review them. I read them to compare:

- The 24 rows of the table agree with my runs, patch by patch.
- The pages already say that `ctl-04`, `ctl-13`, `met-01` and `met-02` are caught by nothing.
- They do not mention F1, and `results.md` repeats "both constructors set".

## 8. The metrics fixture (`newFakeServerConfig`)

- **Mutants (observed).** 50 mutants; the per-test verdicts are identical before and after for every one.
- **Coverage (observed).** What the package's tests no longer run is generated code only: deep copies (398 statements), the fake clientset and the informer factory. No statement of `controller/metrics` or of another hand-written package is lost.
- **Copies.** Before, a lister held copies made by the fake clientset; now it holds the pointer the test passed. Only four tests pass objects (`TestCollectRollouts`, `TestCollectAnalysisRuns`, `TestAnalysisTemplateDescribe`, `TestCollectExperiments`). Each builds the object inline and none touches it afterwards. A test that changed an object after building the configuration would now see the change in the metrics.
- **Ordering.** A list comes out of an indexer in map order on both sides. The tests compare line by line with `Contains`, and at most two objects of different kinds are stored.
- **Namespace index.** The new stores have it, as the informers' did. The collectors only call `List` on the top-level listers, so the tests do not depend on it.
- **Cluster-scoped objects.** A `ClusterAnalysisTemplate` is keyed by its name in its own store, as in its informer. MA03 and MA12 are caught on both sides.
- **A kind without a lister.** The new function panics and names the type. The old one panicked for any type the fake's scheme did not know, and all five kinds of the scheme have a lister. A `*List` object, which the fake would have unpacked, now panics; no test passes one.

## 9. Asserted or executed before, and by nothing now

- **Asserted:** nothing. Every assertion of the 12 and the 21 is still there; one test changed how it makes the lease fail.
- **Executed, by no test of the package:** the rollout controller's Istio path (F1), still run by a fake-based test of another package.
- **Executed, by no unit test at all:** a Manager taking its Lease through a client. The lock the Manager builds is now only inspected field by field; no elector runs on it. I could not find what that inspection misses: C18, C19 and C20 are caught. On a cluster it runs only where the controller is a process of its own, which I could not check.
- **Executed, in client-go only:** kube and dynamic informers listing and watching on the fakes.

## 10. One row per test that existed before

`controller/` (12). "Kept" and "lost" are mutants of section 11 that made the test fail before; "lost" ones do not make it fail now.

| Test | Asserts | Before → after | Verdict | Kept | Lost |
|---|---|---|---|---|---|
| `TestNewManager` | Manager and its notifications controller not nil, instance ID "test", for both self-service values | `NewManager` on five fakes → on five real clients for an httptest server | unchanged | C01, C02 | none |
| `TestObjectToUnstructured` | kind, name, namespace, label | plain function, untouched | unchanged | no mutant of mine | none |
| `TestNewAnalysisManager` | Manager not nil | three fakes → three real clients | unchanged | none on either side | none |
| `TestPrimaryController` | nothing | election on a fake Lease, informers on fakes, Istio found, Istio workers → election on `memoryLock`, empty factories, no Istio | weaker: runs less (F1) | R05, R06, S18, S20 | C20 (now caught by `TestManagerAsksItsCluster`), X01 (caught by no test of the package) |
| `TestPrimaryControllerSingleInstanceWithShutdown` | nothing | the same without election | weaker: runs less (F1) | R05, R06, S18, S20 | X01 |
| `TestLeaseLockName` | lock name with and without instance ID | plain function, untouched | unchanged | no mutant of mine | none |
| `TestHealthzServer` | 200 "ok", 404 elsewhere | handler only, untouched | unchanged | no mutant of mine | none |
| `TestNewManagerFromOptions` | mode, controllers, caller's config untouched | untouched by the change | unchanged | C06 | none |
| `TestNewManagerFromOptionsReturnsErrors` | five error cases | untouched by the change | unchanged | C07 | none |
| `TestRunReturnsLeaderElectionErrors` | the error; both servers shut down | same body; neither case gets to use the lock | unchanged | R03, R04, R08, R09, L01, L04, L12, L20 | none |
| `TestRunReturnsErrorWhenCachesDoNotSync` | the error, that it wraps `context.Canceled`, both servers shut down; with and without election | same body; with election the lock is `memoryLock` | unchanged | R03, R04, R08, R09, L02, L09, L14, L16, S10, S16, S17, S20, S21, S23 | C20 (now `TestManagerAsksItsCluster`) |
| `TestRunReturnsNilWhenLeaseIsLost` | `Run` returns nil without its context being cancelled | body changed: the lock refuses updates where a reactor on the fake clientset did; same calls by the elector (E2) | unchanged in what it asserts; runs less (F1) | R05, R06, L01, L09, L12, L13, L14, L17, L22, S11, S18, S20 | C20 (now `TestManagerAsksItsCluster`), X01 |

`controller/metrics` (21). All bodies are unchanged, the verdict is "unchanged" for every row, and no mutant is lost. MA17 and MM04 break every scrape of a full metrics server.

| Test | Fixture use | Kept |
|---|---|---|
| `TestCollectAnalysisRuns` | one AnalysisRun | MA01, MA04, MA05, MA06, MA07, MA08, MA09, MA14, MA17 |
| `TestIncAnalysisRunReconcile` | empty | MA17, MM04 |
| `TestAnalysisTemplateDescribe` | one AnalysisTemplate, one ClusterAnalysisTemplate | MA02, MA03, MA10, MA11, MA12, MA13, MA16, MA17 |
| `TestIncKubernetesRequest` | empty | MA17, MM04 |
| `TestCollectExperiments` | one Experiment | ME01, ME02, ME03, ME04, ME05 |
| `TestIncExperimentReconcile` | empty | MA17, MM04 |
| `TestIncError` | empty | MA17, MM04, MM05 |
| `TestVersionInfo` | empty | MA17, MM04 |
| `TestRemove` | empty | MA17, MM04, MM05 |
| `TestEmitRolloutDuration_Promoted` | empty | MA17, MM04, MM07 |
| `TestEmitRolloutDuration_ManuallyPromoted` | empty | MA17, MM04 |
| `TestEmitRolloutDuration_Aborted` | empty | MA17, MM04 |
| `TestEmitRolloutDuration_Superseded` | empty | MA17, MM04 |
| `TestEmitRolloutDuration_WithManualPause` | empty | MA17, MM04, MM07 |
| `TestEmitRolloutDuration_NilDurationStatus` | empty | MA17, MM04 |
| `TestEmitRolloutDuration_NilRolloutStartedAt` | empty | MA17, MM04 |
| `TestEmitRolloutDuration_NilFinishedAt` | empty | MA17, MM04 |
| `TestCollectRollouts` | one Rollout per case | MR01, MR03, MR08, MR09, MR11, MR13, MR15, MR16 |
| `TestIncRolloutReconcile` | empty | MA17, MM04 |
| `TestGetStrategyAndTrafficRouter` | does not use it | MR08, MR09 |
| `TestIncRolloutEvents` | empty | MA17, MM04 |

## 11. The mutants

### `controller/` (79)

Totals: of the 71 on both trees, 30 are caught on both sides, 11 only after, 1 only before (X01), 29 by neither. Of the 8 that exist only after, 7 are caught and 1 is not (C17).

Test abbreviations:

- NM `TestNewManager`, NMO `TestNewManagerFromOptions`, NMOE `TestNewManagerFromOptionsReturnsErrors`
- PC `TestPrimaryController`, PCS `TestPrimaryControllerSingleInstanceWithShutdown`
- LEE `TestRunReturnsLeaderElectionErrors`, CNS `TestRunReturnsErrorWhenCachesDoNotSync`, LL `TestRunReturnsNilWhenLeaseIsLost`
- New tests, marked `*`: TL `TestRunTakesTheLeaseOfItsInstance`, MAC `TestManagerAsksItsCluster`, IST `TestRunStartsTheIstioInformersOnlyWithIstio`

"n/a" means the mutated line does not exist before. All are in `controller/controller.go` except X01.

| Mutant | Exact change | Fails before | Fails after |
|---|---|---|---|
| R01 | Run: `err := c.healthzServer.ListenAndServe()` → `var err error` (healthz server never started) | none | none |
| R02 | Run: `if err := c.metricsServer.ListenAndServe(); err != nil` → `if err := error(nil); err != nil` (metrics server never started) | none | none |
| R03 | Run: delete `c.healthzServer.Shutdown(ctxWithTimeout)` (= ctl-06) | LEE (timeout), CNS | LEE (timeout), CNS |
| R04 | Run: delete `c.metricsServer.Shutdown(ctxWithTimeout)` (= ctl-07) | LEE (timeout), CNS | LEE (timeout), CNS |
| R05 | Run: `if !c.onlyAnalysisMode {` before the four `ShutDownWithDrain` → `if false {` | PC (timeout), PCS (timeout), LL | PC (timeout), PCS (timeout), LL |
| R06 | Run: delete `c.analysisRunWorkqueue.ShutDownWithDrain()` | PC (timeout), PCS (timeout), LL | PC (timeout), PCS (timeout), LL |
| R07 | Run: delete `c.wg.Wait()` | none | none |
| R08 | Run: `return runErr` → `_ = runErr; return nil` (= ctl-14) | LEE, CNS | LEE, CNS |
| R09 | Run: insert `if runErr != nil { return runErr }` before `log.Info("Shutting down workers")` | LEE (timeout), CNS | LEE (timeout), CNS |
| R10 | Run: `goPlugin.CleanupClients()` → `_ = goPlugin.CleanupClients` | none | none |
| L01 | lead: `if !electOpts.LeaderElect {` → `if electOpts.LeaderElect {` | LEE (timeout), LL | LEE (timeout), LL, TL* |
| L02 | lead, no election: `return err` after startLeading → `log.Error(err)` (= ctl-03) | CNS | CNS |
| L03 | lead, no election: delete `<-ctx.Done()` (= ctl-13) | none | none |
| L04 | lead: `electOpts.LeaderElectionNamespace == ""` → `== "-"` (= ctl-01) | LEE | LEE |
| L05 | lead: `leaseLockName(c.instanceID)` → `leaseLockName("")` (= ctl-09) | none | TL* |
| L06 | lead: namespace of the lock `electOpts.LeaderElectionNamespace` → `c.namespace` (before: in the LeaseLock literal; after: argument of `c.newLeaseLock`, = ctl-10) | none | TL* |
| L07 | lead: name and namespace of the lock swapped (before: in the LeaseLock literal; after: arguments of `c.newLeaseLock`) | none | TL* |
| L08 | lead: `id = id + "_" + string(uuid.NewUUID())` → `_ = uuid.NewUUID(); id = "same-for-every-instance"` | none | none |
| L09 | lead: identity of the lock `id` → `""` (before: `LockConfig.Identity`; after: third argument of `c.newLeaseLock`) | CNS, LL | CNS, LL, TL* |
| L09b | lead: identity of the lock `id` → `lockName` (same two places) | none | none |
| L10 | lead: `ReleaseOnCancel: false` → `true` | none | TL* |
| L11 | lead: `LeaseDuration: electOpts.LeaderElectionLeaseDuration` → `DefaultLeaderElectionLeaseDuration` | none | none |
| L12 | lead: `RenewDeadline: electOpts.LeaderElectionRenewDeadline` → `DefaultLeaderElectionRenewDeadline` | LEE, LL | LEE, LL |
| L13 | lead: `RetryPeriod: electOpts.LeaderElectionRetryPeriod` → `DefaultLeaderElectionRetryPeriod` | LL | LL |
| L14 | lead, OnStartedLeading: `leadErr = c.startLeading(ctx, …)` → `leadErr = nil` | CNS, LL | CNS, LL, TL* |
| L15 | lead, OnStartedLeading: delete `if leadErr != nil { stopLeading() }` (= ctl-04) | none | none |
| L16 | lead: delete `leadOnce.Do(func() {})` before `return leadErr` (= ctl-05) | CNS | CNS |
| L17 | lead: before `return leadErr` insert `if leadErr == nil && ctx.Err() == nil { return fmt.Errorf("the lease is lost") }` (= ctl-08) | LL | LL |
| L18 | lead: `elector.Run(leadCtx)` → `elector.Run(ctx)` | none | none |
| L19 | lead: before `elector.Run(leadCtx)` insert `leadOnce.Do(func() { leadErr = c.startLeading(leadCtx, …) })` (leads before it holds the lock) | none | TL* |
| L20 | lead: `return fmt.Errorf("Error creating leader elector: %w", err)` → `return nil` | LEE | LEE |
| L21 | lead: `defer stopLeading()` → `_ = stopLeading` | none | none |
| L22 | lead: before `return leadErr` insert `if leadErr == nil { <-ctx.Done() }` | LL | LL |
| S01 | startLeading: delete `c.dynamicInformerFactory.Start(ctx.Done())` | none | none |
| S02 | startLeading: `if !c.namespaced {` → `if c.namespaced {` | none | none |
| S03 | startLeading: delete `c.kubeInformerFactory.Start(ctx.Done())` | none | none |
| S04 | startLeading: delete `c.jobInformerFactory.Start(ctx.Done())` | none | none |
| S05 | startLeading: delete the `Start` of both notification factories | none | none |
| S06 | startLeading: `return fmt.Errorf("failed to wait for configmap/secret caches to sync…")` → `log.Info("not synced")` | none | none |
| S07 | startLeading: Istio condition negated (before: `!istioutil.DoesIstioExist(…)`; after: `!c.istioExists()`) | none | IST* |
| S08 | startLeading: Istio condition or-ed with `true` (before-side twin of ctl-12) | none | IST* |
| S09 | startLeading: Istio condition `… && false` | none | IST* |
| S10 | startLeading, full manager: `return fmt.Errorf("failed to wait for caches to sync: %w", ctx.Err())` → `return nil` (= ctl-02) | CNS | CNS |
| S11 | startLeading, full manager: `if c.namespace == metav1.NamespaceAll {` → `!=` | LL | LL, TL*, IST* (timeout) |
| S12 | startLeading, full manager: `return fmt.Errorf("failed to wait for cluster-scoped caches to sync…")` → `log.Info("not synced")` | none | none |
| S13 | startLeading: `wait.Until(func() { c.rolloutController.Run(ctx, rolloutThreadiness) }, …)` → `_ = rolloutThreadiness` | none | none |
| S14 | startLeading, full manager: delete all six `wait.Until(func() { c.…Controller.Run(…) }, …)` | none | none |
| S15 | startLeading: delete `wait.Until(func() { c.notificationsController.Run(…) }, …)` | none | none |
| S16 | startLeading: `c.rolloutSynced` removed from the main `WaitForCacheSync` | CNS (timeout) | CNS (timeout) |
| S17 | startLeading: main `cache.WaitForCacheSync(ctx.Done(), …` → `context.Background().Done()` | CNS (timeout) | CNS (timeout) |
| S18 | startLeading: `c.rolloutController.Run(ctx, …)` → `Run(context.Background(), …)` | PC (panic), PCS (panic), LL (panic) | PC (panic), PCS (panic), LL (panic) |
| S19 | startLeading: `c.kubeInformerFactory.Start(ctx.Done())` → `Start(nil)` | none | none |
| S20 | startLeading: `if c.replicaSetInformerFactory != nil {` → `if true {` | PC (panic), PCS (panic), CNS (panic), LL (panic) | PC (panic), PCS (panic), CNS (panic), LL (panic), TL* (panic), IST* (panic) |
| S21 | startLeading: `if c.onlyAnalysisMode {` → `if !c.onlyAnalysisMode {` | CNS (timeout) | CNS (timeout), IST* |
| S22 | startLeading: a start of the rollout controller inserted before the main cache wait | none | none |
| S23 | startLeading, full manager: `"failed to wait for caches to sync: %w", ctx.Err()` → `"failed to wait for caches to sync"` | CNS | CNS |
| C01 | newManager: delete `instanceID: instanceID,` | NM | NM |
| C02 | newManager: `notificationsController: notificationsController,` → nil | NM | NM |
| C03 | newManager: `if selfServiceNotificationEnabled {` → `if !selfServiceNotificationEnabled {` | none | none |
| C04 | newManager: delete `kubeClientSet: kubeclientset,` | none | MAC* (panic) |
| C05 | newAnalysisManager: delete `kubeClientSet: kubeclientset,` | none | MAC* (panic) |
| C06 | newAnalysisManager: `onlyAnalysisMode: true` → `false` | NMO | NMO |
| C07 | newManager: `return nil, fmt.Errorf("Failed to init config: %w", err)` → `log.Warn(err)` | NMOE | NMOE |
| C08 | newManager: delete `istioPrimaryDynamicClient: istioPrimaryDynamicClient,` | none | MAC* (panic) |
| C09 | newManager: delete `namespace: namespace,` | none | none |
| C10 | newManager: delete `istioDynamicInformerFactory: istioDynamicInformerFactory,` | none | none |
| C11 | newManager: delete `wg: &sync.WaitGroup{},` | none | none |
| C12 | newManager: delete `rolloutSynced: rolloutsInformer.Informer().HasSynced,` | none | none |
| C13 | newManager: delete `cm.newLeaseLock = cm.clusterLeaseLock` | n/a | MAC* |
| C14 | newAnalysisManager: delete `cm.newLeaseLock = cm.clusterLeaseLock` | n/a | MAC* |
| C15 | newManager: delete the assignment of `cm.istioExists` | n/a | MAC* |
| C16 | newManager: `cm.istioExists` returns `istioutil.DoesIstioExist(…)` or-ed with `true` (= ctl-12) | n/a | MAC* |
| C17 | newManager: `cm.istioExists` returns `istioutil.DoesIstioExist(…) && false` | n/a | none |
| C18 | clusterLeaseLock: `Name: name, Namespace: namespace` → `Name: namespace, Namespace: name` (= ctl-11) | n/a | MAC* |
| C19 | clusterLeaseLock: `Identity: identity` → `Identity: name` (= ctl-15) | n/a | MAC* |
| C20 | the Lease lock: `Client: c.kubeClientSet.CoordinationV1()` → `Client: nil` (before: literal in lead; after: clusterLeaseLock) | PC (panic), CNS (panic), LL (panic) | MAC* |
| C21 | newAnalysisManager: insert `cm.istioExists = func() bool { return false }` | n/a | MAC* |
| C22 | Istio looked for in `"default"` instead of the Manager's namespace (before: in startLeading; after: in the `cm.istioExists` closure) | none | none |
| X01 | rollout/trafficrouting/istio/controller.go, IstioController.Run: insert `panic("istio workers cannot be started")` after `log.Info("Starting istio workers")` | PC (panic), PCS (panic), LL (panic) | none |

Caught before and not after: **X01**.

Caught after and not before: L05, L06, L07, L10, L19, S07, S08, S09, C04, C05, C08. Existing only after and caught: C13, C14, C15, C16, C18, C19, C21.

The author's patches are among these, byte for byte at `da6f3c2a`:

- `ctl-01` L04, `ctl-02` S10, `ctl-03` L02, `ctl-04` L15, `ctl-05` L16
- `ctl-06` R03, `ctl-07` R04, `ctl-08` L17, `ctl-09` L05, `ctl-10` L06
- `ctl-11` C18 (before-side twin L07), `ctl-12` C16 (twin S08), `ctl-13` L03, `ctl-14` R08, `ctl-15` C19 (twin L09b)

Before, 8 of the 15 are caught; after, 13. `ctl-04` and `ctl-13` are caught by neither.

### `controller/metrics` (50)

32 are caught on both sides by the same tests, 18 by neither. The author's patches: `met-01` MR10, `met-02` MR14, `met-03` MR01, `met-04` MA01, `met-05` MA02, `met-06` MA03, `met-07` ME01, `met-08` MA04, `met-09` ME02. Seven of the nine are caught on both sides.

| Mutant | Exact change | Fails before | Fails after |
|---|---|---|---|
| MR01 | rollouts.go Collect: `c.store.List(labels.NewSelector())` → `labels.Nothing()` (= met-03) | TestCollectRollouts | TestCollectRollouts |
| MR02 | rollouts.go Describe: `ch <- MetricRolloutInfo` → `_ = ch` | none | none |
| MR03 | rollouts.go calculatePhase: `phase := RolloutProgressing` → `RolloutCompleted` | TestCollectRollouts | TestCollectRollouts |
| MR04 | rollouts.go calculatePhase: NewRSAvailable sets `RolloutPaused` instead of `RolloutCompleted` | none | none |
| MR05 | rollouts.go calculatePhase: `if invalidSpec != nil` → `… && false` | none | none |
| MR06 | rollouts.go calculatePhase: TimedOut sets `RolloutError` instead of `RolloutTimeout` | none | none |
| MR07 | rollouts.go calculatePhase: `if progressing.Reason == conditions.RolloutAbortedReason` → `… && false` | none | none |
| MR08 | rollouts.go getStrategyAndTrafficRouter: `strategy = "blueGreen"` → `"canary"` | TestCollectRollouts, TestGetStrategyAndTrafficRouter | TestCollectRollouts, TestGetStrategyAndTrafficRouter |
| MR09 | rollouts.go getStrategyAndTrafficRouter: `trafficRouter = "SMI"` → `""` | TestCollectRollouts, TestGetStrategyAndTrafficRouter | TestCollectRollouts, TestGetStrategyAndTrafficRouter |
| MR10 | rollouts.go: available replicas gauge from `Status.Replicas` (= met-01) | none | none |
| MR11 | rollouts.go: unavailable replicas gauge `Status.Replicas-Status.AvailableReplicas` → `Status.Replicas` | TestCollectRollouts | TestCollectRollouts |
| MR12 | rollouts.go: desired replicas gauge from `Status.Replicas` instead of `Spec.Replicas` | none | none |
| MR13 | rollouts.go: updated replicas gauge from `Status.AvailableReplicas` | TestCollectRollouts | TestCollectRollouts |
| MR14 | rollouts.go: Paused phase gauge `calculatedPhase == RolloutPaused` → `== RolloutProgressing` (= met-02) | none | none |
| MR15 | rollouts.go: `addGauge(MetricRolloutInfo, 1, …)` → `0` | TestCollectRollouts | TestCollectRollouts |
| MR16 | rollouts.go addGauge: `{rollout.Namespace, rollout.Name}` → `{rollout.Name, rollout.Namespace}` | TestCollectRollouts | TestCollectRollouts |
| MR17 | rollouts.go: Abort phase gauge `calculatedPhase == RolloutAbort` → `== RolloutError` | none | none |
| MR18 | rollouts.go Collect: `break` after the first Rollout | none | none |
| MA01 | analysis.go Collect: `c.runs.List(labels.NewSelector())` → `labels.Nothing()` (= met-04) | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA02 | analysis.go Collect: `c.templates.List(labels.NewSelector())` → `labels.Nothing()` (= met-05) | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA03 | analysis.go Collect: `c.clusterTemplates.List(labels.NewSelector())` → `labels.Nothing()` (= met-06) | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA04 | analysis.go: Failed phase gauge of a run `== AnalysisPhaseFailed` → `== AnalysisPhaseError` (= met-08) | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA05 | analysis.go: `addGauge(MetricAnalysisRunInfo, 1, …)` → `0` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA06 | analysis.go: delete `addGauge(MetricAnalysisRunMetricType, 1, metric.Name, metricType)` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA07 | analysis.go: `if metricResult != nil` → `… && false` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA08 | analysis.go: Error phase gauge of a metric `== AnalysisPhaseError` → `== AnalysisPhaseFailed` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA09 | analysis.go: dry-run label of the metric Error gauge `fmt.Sprint(dryRunMetricsMap[metric.Name])` made always `true` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA10 | analysis.go: `addGauge(MetricAnalysisTemplateMetricInfo, 1, metricType, metric.Name)` → `(…, metric.Name, metricType)` | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA11 | analysis.go: `addGauge(MetricAnalysisTemplateInfo, 1)` removed | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA12 | analysis.go Collect: ClusterAnalysisTemplates reported with namespace `"cluster"` | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA13 | analysis.go Collect: AnalysisTemplates reported with namespace `""` | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA14 | analysis.go addGauge: `{ar.Namespace, ar.Name}` → `{ar.Name, ar.Namespace}` | TestCollectAnalysisRuns | TestCollectAnalysisRuns |
| MA15 | analysis.go: Pending gauge of a run no longer set for an empty phase | none | none |
| MA16 | analysis.go collectAnalysisTemplate: `break` after the first metric | TestAnalysisTemplateDescribe | TestAnalysisTemplateDescribe |
| MA17 | analysis.go NewAnalysisRunCollector: `clusterTemplates: clusterAnalysisTemplateLister` → `nil` | all 21 but TestCollectExperiments, TestCollectRollouts, TestGetStrategyAndTrafficRouter | all 21 but TestCollectExperiments, TestCollectRollouts, TestGetStrategyAndTrafficRouter |
| ME01 | experiments.go Collect: `c.store.List(labels.NewSelector())` → `labels.Nothing()` (= met-07) | TestCollectExperiments | TestCollectExperiments |
| ME02 | experiments.go: `addGauge(MetricExperimentInfo, 1, …)` → `0` (= met-09) | TestCollectExperiments | TestCollectExperiments |
| ME03 | experiments.go: Successful phase gauge `== AnalysisPhaseSuccessful` → `== AnalysisPhaseRunning` | TestCollectExperiments | TestCollectExperiments |
| ME04 | experiments.go addGauge: `{ex.Namespace, ex.Name}` → `{ex.Name, ex.Namespace}` | TestCollectExperiments | TestCollectExperiments |
| ME05 | experiments.go: delete the Inconclusive phase gauge | TestCollectExperiments | TestCollectExperiments |
| MM01 | metrics.go NewMetricsServer: `if cfg.RolloutLister != nil` → `… && false` | none | none |
| MM02 | metrics.go NewMetricsServer: `if cfg.ExperimentLister != nil` → `… && false` | none | none |
| MM03 | metrics.go NewMetricsServer: delete `reg.MustRegister(NewAnalysisRunCollector(…))` | none | none |
| MM04 | metrics.go NewMetricsServer: `NewAnalysisRunCollector(cfg.AnalysisRunLister, …)` → `NewAnalysisRunCollector(nil, nil, nil)` | all 21 but TestCollectAnalysisRuns, TestAnalysisTemplateDescribe, TestCollectExperiments, TestCollectRollouts, TestGetStrategyAndTrafficRouter | all 21 but TestCollectAnalysisRuns, TestAnalysisTemplateDescribe, TestCollectExperiments, TestCollectRollouts, TestGetStrategyAndTrafficRouter |
| MM05 | metrics.go IncError: Rollout case increments `m.errorExperimentCounter` | TestIncError, TestRemove | TestIncError, TestRemove |
| MM06 | metrics.go Remove: delete `m.errorRolloutCounter.Delete(…)` | none | none |
| MM07 | metrics.go EmitRolloutDuration: `progression := total - manualPause` → `total` | TestEmitRolloutDuration_Promoted, TestEmitRolloutDuration_WithManualPause | TestEmitRolloutDuration_Promoted, TestEmitRolloutDuration_WithManualPause |
| MM08 | metrics.go EmitRolloutDuration: `ds.FinishedAt == nil` removed from the guard | none | none |
| MM09 | client.go IncKubernetesRequest: `resourceInfo.Verb == kubeclientmetrics.List` removed from the condition that blanks the name | none | none |
| MM10 | metrics.go NewMetricsServer: `reg.MustRegister(NewExperimentCollector(cfg.ExperimentLister))` → `_ = NewExperimentCollector` | none | none |

## 12. What I could not check, and why

- **Anything on a cluster** (no cluster): that the e2e harness fails a run when the Manager does not start or stop; that the Lease patches show only with an external controller; that a Manager takes a real Lease.
- **CI itself** (no GitHub): I ran the new workflow step's command locally instead; it exits 0.
- **That the author ran each patch before and after.** I ran them myself; the later table agrees with my results.
- **An analysis-only Manager through `Run`.** No unit test does it on either side and I did not write one. That `istioExists` is never called there is by reading.
- **Completeness.** 129 mutants are a sample. The coverage difference is complete for the repository's own code at statement level. It is not complete for client-go, nor for behaviour that differs without a statement differing.
- **Interference with other packages on ports 8080 and 8090** when `go test ./...` runs packages in parallel: unchanged by these commits, not examined.
- **Conditions of my runs.** Until the restart, up to four mutant builds ran at once; test binaries of `controller/` always ran one at a time, under a lock. A kill could in principle be an artefact of load, which is why I read the kill reasons on the "after" side; a survivor cannot be. After the restart everything ran sequentially. X01 on the "after" tree was re-run in isolation.

## 13. Where the evidence is

Everything is under `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review3-work/`:

- `scripts/mutants_ctl.py`, `scripts/mutants_met.py`: the mutants, as exact old and new text
- `scripts/run_mutants.py`, `scripts/run-each.sh`: the harness
- `out/mut/<tree>/<mutant>.diff`, `.tsv`, `.logs/`: the applied diff, the verdict per test, the log per test (trees `before`, `after`, `before-met`, `after-met`)
- `out/final-table-ctl.md`, `out/final-table-met.md`: the two mutant tables above
- `out/kill-reasons.txt`: the first failure line of every kill
- `out/cov-*.txt`: coverage profiles
- `out/repeat-*.log`, `out/race-*.log`, `out/met-race-*.log`: the repeated runs
- `exp/controller/zz_review_test.go`, `zz_review2_test.go`, `zz_review3_test.go`: the scratch tests E1–E4

My ten worktrees (`before`, `after`, `before2`, `after2`, `before-met`, `after-met`, `tools`, `exp`, `mid`, `upstream`) are still registered. All are clean except `exp`, which holds the three scratch test files. `git worktree remove` takes them away.

## Resolution

Added by the author of the tests, after the review. The review is of the tree
at `da6f3c2a`. What was changed for it is in `e67bab81` (tests, ledger,
`body-exceptions.yaml`, the README of the seeded bugs, five more patches)
and in the commit that adds this file (the two pages of results, and a test of the analysis-only Manager that lets the analysis controller start).

Five of the review's mutants are patches now, `ctl-16` to `ctl-20` in
`test/e2e/seeded-bugs/`; `seeded-bugs.md` has what catches each, before and
after and on a cluster.

Runs after the changes:

| Run | What | Result |
|---|---|---|
| locally, commit `e67bab81` | the 20 `ctl-*` patches against the 17 tests of `controller/` as they are now | `seeded-bugs.md` |
| fork run 46232515030, commit `e67bab81` | the whole suite, Kubernetes 1.34 to 1.37 | passes on all four in 384 to 426 seconds, 206 tests, no test rerun |
| fork runs 46232517739 and 46232520726, commit `e67bab81`, Kubernetes 1.37 | `ctl-16` to `ctl-20` on a cluster, with the controller inside the test binary and as a process of its own | `seeded-bugs.md` |

| # | Finding | What was done |
|---|---|---|
| F1 | A failure the Manager tests caught before is caught by no test of the package now, and the record says nothing was lost | Recorded, not restored. The path is the rollout controller's, not the Manager's: the Manager tests ran it because the fake dynamic client answers every list. To run it again the fixture would need a client that answers a list of Istio's resources and informers that sync on it, which is the fake it was taken off. `body-exceptions.yaml`, the two ledger rows and `results.md` now say what is no longer run, and name `rollout/trafficrouting/istio:TestRun` as what runs it and as what has to keep a run of it when that package is migrated. The review's X01 is `ctl-16`: three tests of the package fail with it before the change, none after, and `TestRun` of the Istio package does (run for this resolution). On a cluster it does not go unnoticed: the e2e cluster knows Istio's resources, and with the patch the test binary ends, or the controller binary does not come up. The sentence in the commit message of `da6f3c2a` stays as it is in the history: it holds for `controller/controller.go` and not for what the tests ran. |
| F2 | Two things the new tests are said to assert are asserted only on the test's side of the seam | Both are asserted of the real thing now. `TestManagerAsksItsCluster` has the positive case: a Manager from `NewManagerFromOptions` on a server that answers a list of VirtualServices finds Istio (C17 is `ctl-19`). `TestRunTakesTheLeaseOfItsInstance` asserts that the identity starts with the host name and goes on, and that two Managers get different ones (L08 is `ctl-18`; L09b, the before-side twin of `ctl-15`, is the same assertion). Both patches were caught by nothing before and are caught by these two tests now. |
| F3 | What the two five-second tests "only ran" is still mostly asserted by nothing, and they now run less | `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` is new, after the review's E4: without leader election `Run` starts each of its seven informer factories once, with a stop channel that is closed when the run is over and not before, and has not returned half a second after it started its controllers. It catches `ctl-13`, which no unit test caught, and the review's S03 and S19 (`ctl-17`, `ctl-20`). `TestRunAnalysisOnly` is new too: a Manager with everything the analysis-only constructor leaves out set to nil leads and stops, and does not start the informers of Istio or of the notifications; no unit test ran that branch of `startLeading`. Not closed, and listed in `results.md`: a controller that is never run (S13 to S15), a server that is never started (R01, R02), caches of ConfigMaps, Secrets or cluster-scoped templates that are not synced (S06, S12), a controller started before the caches are synced (S22), and R07, L18, L21. They survive before and after. Whether the two five-second tests stay is put to the maintainer in `results.md`. |
| F4 | Five tests that existed before the change are outside both guards | Said where the guards are described: the header of `body-exceptions.yaml`, the comment of the ledger section and the name of the CI step say that the comparison is with upstream and covers the 7 upstream tests. The header lists what changed in the bodies of the branch's own tests: `TestRunReturnsNilWhenLeaseIsLost` (the lock in place of a reactor) and, with this resolution, the shut-down check of two others. A second base for `bodydiff` was not added. |
| F5 | Written claims that do not hold as written | Corrected where they are written in files: the README (which patches were run before as the same mistake in the line as it was; 5 of the 12 tests; the row of `ctl-04`), the ledger (no count of the branch's tests), `body-exceptions.yaml` and `results.md` (the lock is set by both constructors, the Istio question by the one of the full Manager; 20 of the 21 metrics tests use the function). `seeded-bugs.md` exists since `94e88452`. Three sentences are in commit messages and stay there: "which both constructors set" (`0123fed2`), "The 21 tests" (`d98b9482`), "the only one" (`da6f3c2a`). |
| F6 | Assertions in the new tests that never decide, or decide on a harmless change | `assert.NotEmpty` on the identity became the assertions of F2. The `led` flag is gone; a comment says what fails the test when the Manager never leads. The assertion that an analysis-only Manager has no function for the Istio question is gone; `TestRunAnalysisOnly` asserts the behaviour instead. The counting factories keep the stop channel they were started with, and the tests assert on it (S19 is `ctl-20`). The test and the ledger say "goes on to start its controllers" where they said "leads". |
| F7 | Hazards that were there before and are unchanged | The first is changed: `TestRunReturnsLeaderElectionErrors` and `TestRunReturnsErrorWhenCachesDoNotSync` wait two seconds for a server that was not shut down and fail, where they blocked until the timeout of `go test` (`assertShutDown`). The second is written down in `results.md` and not changed: the tests of `controller/metrics` fail when the package is run twice in one process, upstream and now. |

Not acted on, from the parts of the review that are not numbered findings:

- The lock of the fixture does not model a second contender or resource
  versions. No test has two contenders.
- A Manager taking its Lease through a client is run by no unit test: the
  lock it builds is inspected field by field. It runs on a cluster where
  the controller is a process of its own (`seeded-bugs.md`, `ctl-10` and
  `ctl-11`).
- The metrics server now lists the objects a test passed, not copies of
  them. No test changes an object after it built the configuration.

After this resolution, on 2026-11-29, the maintainer decided the two
questions that `results.md` put: the two five-second tests are dropped, and
so are `TestNewManager` and `TestNewAnalysisManager` with the two
constructors that only they called. `body-exceptions.yaml`, which the review
and the rows above refer to, had no entry left and is gone; what its header
said is in the comment of the ledger section and in `results.md`.
