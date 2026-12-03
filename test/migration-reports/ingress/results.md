# The `ingress` package: unit tests without a fake clientset, and tests of the controller on a cluster

The fourth package of Phase 4, done as `analysis` and `service` were. The 12
unit tests are all still there, under their names and with the bodies they
have upstream, every one. What changed is what they stand on. And the
ingress controller has tests on a real cluster of its own.

Nothing of this package waits to be deleted, and nothing is proposed as
dropped.

## What changed

| | |
|---|---|
| Unit tests before | 12 tests in `ingress/alb_test.go` and `ingress/ingress_test.go`. All got their Controller from a function that called `NewController` on two fake clientsets with informers, and read the actions the fake clientset recorded |
| Unit tests now | The same 12, bodies unchanged. The function they call puts a Controller together that has no clientset and no informer. The controller reaches Ingresses through an interface of two methods, which the function now implements itself: it finds an Ingress in a list and writes an update down, and refuses the two kinds of update that the fake clientset refused. One test is new, after the review: `TestNewController`, for what the 12 no longer show of `NewController` |
| Production code | The index of Rollouts by Ingress is a function, so that the tests use the one the controller uses. Nothing else. No change in behaviour |
| Tests on a cluster | 4 new tests in `test/e2e/ingress_controller_test.go`. 2 ran by default when this was written and 2 were skipped as known failures of the controller; since the fixes all 4 run by default (see the section on defects). None needs an ingress controller of AWS or nginx in the cluster: only the Ingress objects are looked at |

`test/migration-ledger.yaml` has a row per test, and CI checks it: all 12
stay as unit tests; 7 of the rows also name a cluster test.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 12 rows for 12 tests, none dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No test body changed | 12 identical to upstream | `bodydiff -dir ingress` in CI |
| Seeded bugs, unit tests before and after | 20 patches, 8 of them mutants of the independent review. The unit tests catch the same 19, on fake clientsets and now | `seeded-bugs.md` |
| Seeded bugs, on a cluster | Tests on a cluster catch 16 of the 20, the one that no unit test catches among them. No patch is caught by nothing | `seeded-bugs.md`, fork run 46222007293 |
| The new cluster tests, repeated | The 4 by name, three times, reruns off: the 2 passed every time, the slower in 10 seconds; the 2 known failures failed every time | fork run 46221593724 |
| The whole suite | Passes on Kubernetes 1.34 to 1.37 in 326 to 433 seconds per version, 206 tests, with the tests of this package and of `service` in it. One test passed at its second attempt, on 1.34: `TestBlueGreenUpdate` | fork run 46222618627 |
| Independent review | 10 findings, for this package and `service` together. What was done about each is at the end of the review | `../service-ingress-controller/behaviour-analysis.md` |

Statement coverage of `ingress/`:

| Tests | Statements executed |
|---|---|
| Unit tests upstream, on fake clientsets | 106 of 117, 90.6% |
| Unit tests now | 108 of 118, 91.5% |
| The e2e tests before the new ones (run 46214337360) | 68 of 117, 58.1% |
| The e2e tests now (run 46222618627) | 110 of 118, 93.2% |
| The e2e tests and the unit tests | 111 of 118, 94.1% |

The unit tests run the controller on `extensions/v1beta1` Ingresses, which
current clusters do not serve. Before the new cluster tests nothing ran the
reset of an ALB action on the kind of Ingress that exists.

## A mistake in the first version of the cluster tests

Two of the four tests checked that the controller leaves an Ingress alone by
comparing it at the end with what it looked like "before", and read "before"
right after the Ingress was applied. The controller acts within milliseconds
of an Ingress appearing, so "before" could already be "after". The first run
showed it: `TestIngressALBOfAnotherInstanceIsLeftAlone`, which the code says
must fail, passed three times (fork run 46215691109). Both tests now compare
with the values they applied, and that test fails as it should.

## Defects of the ingress controller that the cluster tests show

**All of these are fixed since.** The tests named here run by default now and pass; what was done, and the runs that show it, are in `../e2e/controller-fixes-validation-2.md`. The rest of this section is as it was written when the defects were found.

Each has a test that is skipped as a known failure, and a plan under
`../fix-plans/`. Nothing in the controller was changed for them.

| Defect | Plan | Test |
|---|---|---|
| The ALB Ingress of a Rollout that belongs to a controller with another instance ID is reset as if the Rollout were gone: the traffic split is set to all-stable and the Rollout is taken out of the annotation of what is managed | `ingress-alb-reset-for-rollout-of-another-instance.md` | `TestIngressALBOfAnotherInstanceIsLeftAlone` |
| A deleted canary Ingress of an nginx Rollout is not made again until the Rollout reconciles for another reason | `ingress-deleted-canary-ingress-not-recreated.md` | `TestIngressCanaryIngressRecreated` |

Behaviour that looks questionable and is only written down (`../service-ingress-controller/survey.md`,
section 2 B): the reset of an ALB Ingress is all or nothing and gives up
without an error. With a `rootService`, or with a header route next to the
weighted action, nothing is reset when the Rollout is gone, and nothing
tries again. There is no test for it here: what the reset should be for an
action that is not named after the stable Service cannot be told from the
Ingress alone.

## Files

| File | What |
|---|---|
| `../service-ingress-controller/survey.md` | The tests of `service`, `ingress` and `controller`, one row each, before anything was written. By a separate agent |
| `seeded-bugs.md` | The 20 patches against the unit tests, before and after, and the tests on a cluster |
| `../service-ingress-controller/behaviour-analysis.md` | The independent review of this package and `service`, as it was written, and what was done about each of its findings |
| `results.md` | This page |
