# The `service` package: unit tests without a fake clientset, and tests of the controller on a cluster

The third package of Phase 4, done as `analysis` was: nothing was replaced.
The 8 unit tests are all still there, under their names, 7 of them with the
bodies they have upstream. What changed is what they stand on. And the
service controller has tests on a real cluster of its own.

Nothing of this package waits to be deleted, and nothing is proposed as
dropped.

## What changed

| | |
|---|---|
| Unit tests before | 8 tests in `service/service_test.go`. One calls a function with plain values. The others got their Controller from a function that called `NewController` on two fake clientsets with informers, and read the actions the fake clientsets recorded |
| Unit tests now | The same 8. The function they call puts a Controller together that has no clientset and no informer, and writes down what the Controller asks of the API server, in the form the tests always read it in. 7 bodies are unchanged; the one that changed has its reason in `body-exceptions.yaml` |
| Production code | The two calls to the API server that a sync makes, the read of a Rollout and the patch of a Service, are functions of the Controller that `NewController` sets to what they were. The index of Rollouts by Service is a function, so that the tests use the one the controller uses. No change in behaviour |
| Tests on a cluster | 5 new tests in `test/e2e/service_controller_test.go`. 3 run by default, one of which fails calls of the controller and needs it inside the test binary; 2 are skipped as known failures of the controller |

`test/migration-ledger.yaml` has a row per test, and CI checks it: all 8
stay as unit tests; 4 of the rows also name a cluster test.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 8 rows for 8 tests, none dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No test body changed without a reason | 7 identical to upstream, 1 listed | `body-exceptions.yaml`, `bodydiff -dir service` in CI |
| Seeded bugs, unit tests before and after | 12 patches. The unit tests on fake clientsets catch 11, the unit tests now 9, with the same tests. The two they no longer catch are mistakes inside the two calls to the API server | `seeded-bugs.md` |
| Seeded bugs, on a cluster | Tests on a cluster catch 7 of the 12, those two among them. One patch is caught by nothing, then or now; it belongs to an open defect (below) | `seeded-bugs.md` |
| The new cluster tests, repeated | The 5 by name, three times, reruns off: the 3 passed every time, the slowest in 4 seconds; the 2 known failures failed every time | fork run 46215829798 |
| The whole suite | Passes on Kubernetes 1.34 to 1.37 in 330 to 487 seconds per version, 205 tests, with the tests of this package and of `ingress` in it. One test passed at its second attempt, on 1.34: `TestCanaryBackgroundAnalysisInvalidImageJob`, as in earlier runs | fork run 46218586136 |
| Independent review | Under way when this was written, for this package and `ingress` together | |

Statement coverage of `service/`:

| Tests | Statements executed |
|---|---|
| Unit tests upstream, on fake clientsets | 64 of 74, 86.5% |
| Unit tests now | 60 of 80, 75.0% |
| The e2e tests before the new ones (run 46214337360) | 61 of 74, 82.4% |
| The e2e tests now (run 46218586136) | 74 of 80, 92.5% |
| The e2e tests and the unit tests | 76 of 80, 95.0% |

The unit-test figure goes down because `NewController` and the two calls to
the API server are no longer run by a unit test. The e2e tests run them.

## Defects of the service controller that the cluster tests show

Each has a test that is skipped as a known failure, and a plan under
`../fix-plans/`. Nothing in the controller was changed for them.

| Defect | Plan | Test |
|---|---|---|
| One failed read of a Rollout from the API server strips its Service of the selector hash and of the annotation that names the Rollout. The Service then selects the pods of every revision | `service-stripped-when-rollout-read-fails.md` | `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` |
| A Service that has lost its selector hash is ignored, so its Rollout repairs it only at its next reconcile. This is also why the first defect is not put right by itself | `service-without-hash-not-repaired.md` | `TestServiceWithoutHashIsRepaired` |

Behaviour that looks questionable and is only written down (`../service-ingress-controller/survey.md`,
section 1 B), neither of them run on a cluster:

- For a Service with a hash and no annotation that no Rollout names, such as
  the Service of an Experiment, the controller sends a patch that changes
  nothing; by reading, on every event of the Service. `TestServicesNobodyManages`
  asserts what matters of it, that such a Service keeps its selector.
- With an annotation, only the Rollout it names counts. By the survey's
  unit-level probe, a Service whose annotation names a Rollout that is gone
  is stripped although another Rollout names it.

## Files

| File | What |
|---|---|
| `../service-ingress-controller/survey.md` | The tests of `service`, `ingress` and `controller`, one row each, before anything was written. By a separate agent |
| `body-exceptions.yaml` | The one unit test whose body changed, with the reason |
| `seeded-bugs.md` | The 12 patches against the unit tests, before and after, and the tests on a cluster |
| `results.md` | This page |
