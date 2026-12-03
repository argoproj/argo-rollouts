# The last tests of `rollout/` on the fake-clientset fixture

When the tests of the Rollout controller were replaced, 35 stayed where
they were: the ones about what a pass asks of its traffic routers, the
verification of target groups, and a few that stood next to them. They
waited for the routers. This page says what became of them, what shows that
nothing was lost, and what the work found. It adds to `results.md`, which is
about the other 247 tests of the package.

## What changed

| | |
|---|---|
| Before | 35 tests in five files. 33 build the fixture: fake clientsets, the whole controller, and a list of the API actions a sync is expected to make. 2 call a function with values |
| Now | The 33 are deleted; the 2 are as they were. `go test ./rollout` takes 1.4 seconds where it took 9.2 |
| New unit tests | 19, in eight files (`trafficrouting_logic_test.go`, `trafficweights_logic_test.go`, `trafficrouters_logic_test.go`, `abortedservice_logic_test.go`, `targetgroup_logic_test.go`, `stages_logic_test.go`, `appmesh_logic_test.go`, `clusterreads_logic_test.go`). The largest is a table of passes: a Rollout in some state, a router that keeps what it is asked, and the calls, the weights of the status, the events and the requeues that follow, compared whole |
| Production code | Five extractions in `rollout/`, none of which changes what the controller does: which routers a Rollout gets, as a list worked out from its spec; the switch of an aborted canary's Service, as a decision and a write; the two reads of the target-group verification, as functions the controller is built with; what the first two canary stages make of their sync, as functions of its result; the App Mesh objects a Rollout refers to, as a function of the Rollout and a reader |
| Tests on a cluster | Two new scenarios and two new rows. `TestNginxRolloutWithAMaxTrafficWeight`: the canary of a Rollout with `maxTrafficWeight` gets the pods of its share. `TestRolloutInvalidSpecIsWrittenAfterAStatusWriteThatFailed`: an invalid Rollout whose status write fails gets its condition when a write goes through. `TestRolloutInvalidSpec` has two rows for App Mesh, which the cluster of the tests has the kinds for since the App Mesh router's tests: a VirtualService that is missing, and one whose VirtualRouter is malformed. Besides these, 11 cluster tests that were there before are named in rows |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 35 rows for 35 tests in the section `rollout:` of the ledger; the tests the rows name exist. None is dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed | The 2 that stay are as upstream has them | `bodydiff -dir rollout` in CI |
| The new tables catch mistakes in what they are about | 160 one-line mistakes written against them while they were made: 158 caught. Of the two that are not, one changes nothing (a branch that is never reached with that state), and one shows only in a write to a Service, which the cluster tests of the canary with dynamicStableScale read | the commits of the tables |
| Seeded bugs drawn at random from the traffic stage | 20 patches. The tests that go catch 18. The unit tests that remain catch all 20. On a cluster 15 are caught | `fixture-seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The 33 tests execute 1,068 blocks of `rollout/` (1,756 statements). The unit tests that remain do not execute 293 of them, the cluster suite does not execute 44, and both together leave one: the line in the ReplicaSet informer's handler that passes over an update without a new resourceVersion. 27 of the old tests ran it in passing and none was about it | `fixture-coverage-gap-after.txt` |
| Independent review | A separate agent read the 33 tests against what their rows name, broke 53 lines of the controller one at a time and ran the tests that remain: 18 equivalent, 15 partial, none uncovered. It found no change of behaviour in the extractions. What it found missing is closed: three unit tests, a cluster scenario, two rows of `TestRolloutInvalidSpec`, rows of the ledger | `fixture-behaviour-analysis.md` |
| The new cluster tests, repeated | Three passes each, by name, reruns off: the scenario for maxTrafficWeight and the App Mesh rows on four Kubernetes versions (fork runs 46433144365, 46436060233, 46437751391), the scenario with a fault on Kubernetes 1.37 with the controller inside the test binary (46439165022). All pass every time | fork runs |
| The whole suite | 299 tests pass on four Kubernetes versions, at the commit with the last of these cluster tests (7e267c75). No test needed a second attempt. The step took 508 s on 1.37, 524 s on 1.36, 613 s on 1.35 and 555 s on 1.34, where the controller runs as a process of its own | fork run 46439218098 |

Statements of `rollout/*.go` that are executed:

| Tests | Statements executed |
|---|---|
| Unit tests before the deletion | 2,655 of 3,338, 79.5% |
| Unit tests that remain | 2,143 of 3,338, 64.2% |
| The cluster suite, one run on Kubernetes 1.37 | 2,948 of 3,338, 88.3% |
| Both | 3,147 of 3,338, 94.3% |

## What the unit tests no longer cover, and what does

What the 33 tests ran and no unit test runs now is the fixture's own
ground: the pass from the informer to the status write, with the reads and
writes of a whole sync. The cluster suite runs that for real Rollouts. What
the tables took over is the part the tests were about: what a pass asks of
its routers and in which order, the weights it works out, when a Service is
switched, when a ReplicaSet may get its deadline.

In numbers: of the 1,068 blocks the 33 tests execute, the unit tests that
remain leave 293, and the cluster suite executes all of those but one. The
other way round, the cluster suite alone leaves 44, and the unit tests
execute 43 of them. Most are the verification of target groups, for which
the cluster of the tests has no AWS; the rest are a router that answers with
an error or says that a weight is not there yet, and a stage whose sync
fails. The three blocks about a status write that fails for an invalid
Rollout were in neither until `TestRolloutInvalidSpecIsWrittenAfterAStatusWriteThatFailed`
was written for them.

## What is left of the fixture

`TestRun` is the last test that builds the fixture. It starts the controller
on fake clientsets, stops it and asserts nothing; it is proposed as dropped
(`results.md`) and stays until the maintainer accepts that. With it stay the
fixture type, its constructor and the fake of a traffic router, and the
package `rollout/mocks`, which only they import. Once `TestRun` goes, all of
that goes with it.

## Behaviour of the controller that this work found

None is changed. Each is pinned by a row marked "What the code does". All
were seen in unit tests only, so none has a fix plan; the first three are
the ones that matter to a user.

| Behaviour | Test |
|---|---|
| With two traffic routers, only the answer of the last one to "is the weight in effect" counts. A `setWeight` step completes although an earlier router, the ALB router with weight verification for instance, said that the weight is not there yet | `TestAStepIsHeldBackForTheLastRouterOnly` |
| A weight that only becomes verified is written into the Rollout's own status object and not into the one that is saved: the saved status keeps `verified: false` | `TestWeightsThatOnlyTheVerificationChanges` |
| A Rollout without steps, with dynamicStableScale, promoted in full, whose router answers "not verified": the pass dereferences a step index that is not there and panics | `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps` |
| When all of the traffic is not verified, the pass ends without a status, so the next pass records the same `TrafficWeightUpdated` event again | `TestWhatAPassAsksOfItsTrafficRouter` |
| The event is recorded once for each router, and its text ends after "updated " when only a hash changed | `TestWhatAPassAsksOfItsTrafficRouter`, `TestTrafficWeightUpdatedMessage` |
| Managed routes are removed before the pass checks that stable can take the traffic | `TestWhatAPassAsksOfItsTrafficRouter` |
| A step weight plus the weights of an experiment above the maximum leave a negative stable weight in the status | `TestWeightsOfTheStatus` |
| The plugins of a Rollout are walked as a map: two plugin routers are not called in the same order in every pass | `TestTrafficRoutersOfARollout` |
| An App Mesh VirtualService without a VirtualRouter is a plain error in every pass, and no InvalidSpec condition says why | `TestReferencedAppMeshResources` |

## Files

| File | What |
|---|---|
| `survey-fixture-tests.md` | The 35 tests, one row each, before anything was written. By a separate agent |
| `fixture-seeded-bugs.md` | The 20 sampled patches against the tests that go, the unit tests that remain and the cluster |
| `fixture-coverage-gap-after.txt` | The blocks the deleted tests execute and nothing else does |
| `fixture-behaviour-analysis.md` | The independent review, with the resolution of every point |
