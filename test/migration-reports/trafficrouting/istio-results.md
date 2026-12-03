# The Istio traffic router: logic in unit tests without a client, reads and writes on a cluster

`rollout/trafficrouting/istio` is the first package of the fifth step of the
test migration: the traffic routers, the last unit tests of `rollout/` that
stand on the old fixture, and the kubectl plugin. This page says what changed
for it, what shows that nothing was lost, and what it found.

## What changed

| | |
|---|---|
| Unit tests before | 85 tests in two files, 13 seconds, 86.6% of the statements of the package. 66 build a fake dynamic client, most of them call a method of the router on it and count the calls it made; 19 call a function with values |
| Unit tests now | 27 tests, 1 second: the 19 below, 7 new ones, and `TestRun`, which waits for a decision. The 19 that never had a fake are as they were. 7 are new, in `istio_logic_test.go` and `istio_managed_routes_logic_test.go`: tables over the functions that decide what a VirtualService or a DestinationRule should become, called with a Rollout and an object as it would be read |
| Production code | Six functions of `istio.go` were cut out of the four methods that read an object, work out what it should be and write it (`SetWeight`, `SetHeaderRoute`, `SetMirrorRoute`, `RemoveManagedRoutes`) and out of `UpdateHash`, so that the middle step can be called with values. Nothing the router does changed: the 85 old tests passed after each extraction |
| Tests on a cluster | Nine new tests and three new rows. Five are of a new shape, the component test: the test builds the router as the Rollout controller does, with a client of its own, and calls it against real VirtualServices and DestinationRules in its own namespace (`test/e2e/istio_router_test.go`). It asserts what the API server stored, the exact writes the router sent, and the events it recorded. Four are scenarios with the controller (`istio_controller_test.go`), two of them held back as known failures. `TestRolloutInvalidSpec` has three rows for a VirtualService that is missing or lacks the route |
| Harness | `test/fixtures/component.go`: the test's own clients, a client that records the writes sent through it, a recorder that keeps events, a client that acts as a user without rights so that the API server refuses a call for real, and a guard that turns a panic of the component into a failure of that test |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 85 rows for 85 tests; the tests the rows name exist | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed | The 19 tests that stay are as upstream has them | `bodydiff -dir rollout` in CI |
| The new tables catch mistakes in what they are about | 86 one-line mistakes written against the tables while they were made and after the review: 85 caught; the one that is not changes nothing for a Rollout that passes validation | the commits of the tables |
| Seeded bugs drawn at random from the code the old tests execute | 39 patches. The tests that go catch 29; the unit tests that remain catch 27 of those and the other 2 are caught on a cluster. Of the 10 the old tests miss, 8 are caught by a unit test that remains and 2 on a cluster only. None is caught by nothing | `istio-seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The 66 execute 551 blocks (867 statements) of the package. The unit tests that remain leave 128 of those blocks (219 statements), one run of the cluster suite leaves 60 (75), and the two together 3, of one statement each | `istio-coverage-gap-after.txt` |
| Independent review | 66 tests: 46 equivalent, 19 partial, one with nothing to cover, none lost. No change of behaviour found in the extractions. Every point answered; one line stays uncovered and is named below | `istio-behaviour-analysis.md` |
| The new cluster tests, repeated | Three passes each, by name, reruns off, on four Kubernetes versions: all pass, before the review (fork run 46354354067) and after its changes (46361110015). The one that makes the controller's calls fail is skipped where the controller is outside the test binary. The two known failures fail every time for the reason they give (46354728219) | fork runs |
| The whole suite | Passes on four Kubernetes versions with 267 tests, in 481 to 800 seconds for the e2e step. One test of an earlier step needed a second attempt on one version, for a race in its own assertion that is fixed since (`880db296`) | fork run 46358004820, commit `1e874d4d` |

Statements of the package that are executed:

| Tests | Statements executed |
|---|---|
| Unit tests upstream, 66 of them on a fake client | 861 of 994, 86.6% |
| Unit tests that remain | 675 of 1017, 66.4% |
| The cluster suite, one run on Kubernetes 1.37 (fork run 46358004820) | 827 of 1017, 81.3% |
| Both | 926 of 1017, 91.1% |

## What the unit tests no longer cover, and what does

What is left to the cluster is the part of the package that is calls: the
four methods that get a VirtualService and update it, `UpdateHash` and its
read, and the controller that watches the two kinds. The component tests call
exactly these, against an API server, and read back what it stored; the old
tests called them against a fake and mostly counted the calls.

Three blocks that the deleted tests execute are executed by nothing in those
two profiles:

| Where | What | Why |
|---|---|---|
| `controller.go:209-211` | A VirtualService that a Rollout names is read with a GET while the informer has not synced | The cluster tests come after the sync; the message the old tests asserted is asserted from the cache |
| `istio.go:783-785` | `SetWeight` hands back an error of the weights | A step of `TestIstioRouterSetsWeightsInItsVirtualServices` goes through it since the review; the profile is older than that step |
| `istio.go:1664-1666` | `RemoveManagedRoutes` hands back the error of a VirtualService whose `http` is no list of routes | An API server with the Istio CRDs refuses such an object, so a cluster cannot get there. The error is asserted of the function that finds it |

## The test proposed as dropped

| Test | What it did | Why nothing replaces it |
|---|---|---|
| `TestRun` (`controller_test.go`) | Started the controller of the Istio objects on a fake client, cancelled its context after a second and asserted nothing. It fails only if `Run` never returns | Every e2e run on a cluster with the Istio CRDs starts that controller, and three cluster tests need its workers. That `Run` returns once its context is cancelled is asserted by nothing else: the e2e harness waits for the Rollout controller to stop, not for this one |

It is not deleted. It goes when the maintainer accepts the row.

## Defects of the router that this work found

None is fixed. Each has a plan under `test/migration-reports/fix-plans/` and
a test that pins what happens today.

| Defect | Plan | Test |
|---|---|---|
| Next to a header or mirror route of its own, a Rollout that names no route of its VirtualService no longer sets its weights in the route: with a mirror route the weight goes into the mirror route only, with a header route next to a named route nothing is written. The step completes and the status reports the weight as set. Confirmed on a cluster, 3 of 3 | `istio-weight-not-set-next-to-a-managed-route.md` | `TestIstioWeightReachesTheRouteWhileThereIsAMirrorRoute`, `TestIstioWeightReachesANamedRouteNextToAHeaderRoute` (known failures); three chains of `TestHeaderAndMirrorRoutesOfAVirtualService` |
| In the same situation with a named route and a header route, a `setMirrorRoute` step makes the router panic (index out of range) | the same plan | a chain of `TestHeaderAndMirrorRoutesOfAVirtualService` |
| A DestinationRule with a subset that has a field besides its name and labels, a `trafficPolicy` for instance, is sent to the API server again on every reconcile, and `UpdatedDestinationRule` is recorded each time. The API server stores nothing for it. Confirmed on a cluster, 6 of 6 | `istio-destinationrule-sent-again-on-every-reconcile.md` | a row of `TestDestinationRuleARolloutWants` |

Behaviour that the tables pin as what the code does and that has no plan:

| Behaviour | Test |
|---|---|
| `UpdateHash` takes out of the Rollout's DestinationRule every subset that is not the canary's, the stable's or a current experiment's: a subset someone added to that rule is removed, also one the Rollout names in `additionalSubsetNames` (the documentation puts those into another rule) | `TestDestinationRuleARolloutWants` |
| An experiment destination without a hash, whose subset exists already, leaves a second subset of the same name | `TestDestinationRuleARolloutWants` |
| Taking out a step route that is not there counts as a change, so the VirtualService of a Rollout with a header or mirror step is written on every call of `RemoveManagedRoutes` | `TestManagedRoutesTakenOutOfAVirtualService` |
| A VirtualService without http routes, or with nothing to remove, ends `RemoveManagedRoutes`: the Rollout's VirtualServices after it are not looked at | `TestManagedRoutesTakenOutOfAVirtualService` |
| With several VirtualServices, `SetWeight` has written the ones before the first that is missing by the time it returns NotFound | `TestIstioRouterSetsWeightsInItsVirtualServices` |
| A destination of a route that is neither the stable nor the canary Service is taken out only when its weight has to change: one that has weight 0 stays | `TestWeightsOfAVirtualService` |

## Files

| File | What |
|---|---|
| `survey-istio.md` | The 85 tests, one row each, and what looked like a defect, before anything was written. By a separate agent |
| `istio-seeded-bugs.md` | The 39 sampled patches against the tests that go, the unit tests that remain and the cluster |
| `istio-coverage-gap-after.txt` | The blocks the deleted tests execute and nothing else does |
| `istio-behaviour-analysis.md` | The independent review, with the resolution of every point |
