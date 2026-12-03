# The ALB and nginx traffic routers: decisions in unit tests without a clientset, reads and writes on a cluster

`rollout/trafficrouting/alb` and `rollout/trafficrouting/nginx` are the second
and third package of the fifth step of the test migration. This page says
what changed for them, what shows that nothing was lost, and what it found.

## What changed

| | ALB | nginx |
|---|---|---|
| Unit tests before | 39 tests, 5 seconds, 87.7% of the statements. 34 build a fake clientset, an informer and a recorder on it, call a method of the router and compare the patch actions it made | 25 tests, 2 seconds, 86.7%. 11 do the same |
| Unit tests now | 13 tests, under a second. 5 are as they were; 8 are new, in `alb_logic_test.go`: tables over the functions that work out the patch for one Ingress, and over the verification of weights with a stand-in for the AWS API | 18 tests, under a second. 14 are as they were; 4 are new, in `nginx_logic_test.go`: the canary Ingress a Rollout wants, and the patch for one that exists |
| Production code | The part of `SetWeight`, `SetHeaderRoute` and `RemoveManagedRoutes` that works out the patch for one Ingress is a function of its own for each, and so are the steps of `VerifyWeight`. The router can be given its AWS client. Nothing the router does changed: the 39 old tests passed after each extraction | The patch for a canary Ingress that exists is a function of its own. The 25 old tests passed after it |

On a cluster, for both:

| | |
|---|---|
| Component tests | 12, in `test/e2e/alb_router_test.go` and `nginx_router_test.go`: the test builds the router as the Rollout controller does and calls it against real Ingresses in its own namespace. They are about what only a cluster shows: the loop over the Ingresses of a Rollout, what the API server makes of a patch, an Ingress that is not there, a canary Ingress that the cache does not have yet, a write that is refused |
| Scenarios with the controller | 4, in `test/e2e/ingress_router_controller_test.go`: a patch or a create that fails is tried again, several stable Ingresses, a change by hand that is put back |
| Held back as known failures | 4 of the 16, for three of the four defects below |
| Harness | `fixtures.RecordingKubeClient`: a client that keeps the writes it sent, so that a test says "one patch to each Ingress, in this order" and "nothing was sent". `fixtures.KubeClientAs`: a client that acts as a user without rights, so that the API server refuses a write for real |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 65 rows for 65 tests (39, 25, and the one of `service_helper_test.go`, which stays); the tests the rows name exist. None is dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed | The 20 tests that stay are as upstream has them | `bodydiff -dir rollout` in CI |
| The new tables catch mistakes in what they are about | 239 one-line mistakes written against the tables while they were made: 235 caught. The four that are not are one thing, an error of building a patch from two Ingresses of the same kind, which cannot happen | the commits of the tables |
| Seeded bugs drawn at random from the code the old tests execute | 40 patches. The tests that go catch 30; the unit tests that remain catch 17 of those and the other 13 are caught on a cluster. Of the 10 the old tests miss, 8 are caught by a unit test that remains and 2 on a cluster only, one of them by a step that was added for it. None is caught by nothing | `alb-nginx-seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | None. ALB: the 34 tests execute 160 blocks (299 statements); the unit tests that remain leave 44 of them (80), the cluster suite alone 8 (12), the two together none. nginx: the 11 tests execute 67 blocks (115); the unit tests leave 23 (43), the cluster suite alone 18 (30), the two together none | `alb-nginx-coverage-gap-after.txt` |
| Independent review | A separate agent read the 45 tests that go against what their rows name: 35 equivalent; 4 with something asserted nowhere (an error that a method has to pass on, for each router, and the Services of an experiment in the verification); 2 with one narrow case missing; 3 whose rows named too few tests; 1 whose row named the wrong one. All closed: steps in four cluster tests, one unit test, eleven rows. It found no change of behaviour in the extractions and no fake in a test that stays | `alb-nginx-behaviour-analysis.md` |
| The new cluster tests, repeated | Three passes each, by name, reruns off, on four Kubernetes versions: the 12 that are not held back pass every time (fork run 46364662673; after the tests were made to assert the writes, 46368582270; with the steps that the coverage and the review asked for, 46372201643, 46426956455, 46427650898 and 46428124148). The 4 known failures fail every time for the reason they give (46364667831, 46368587130) | fork runs |
| The whole suite | Passes on four Kubernetes versions, 283 tests, none of them run twice; the e2e step takes 460 to 833 seconds (the tests themselves 403 to 639) | fork run 46429058868, commit `6e78de05` |

Statements of the packages that are executed:

| Tests | ALB | nginx |
|---|---|---|
| Unit tests upstream | 270 of 308, 87.7% | 130 of 150, 86.7% |
| Unit tests that remain | 245 of 344, 71.2% | 100 of 154, 64.9% |
| The cluster suite, one run on Kubernetes 1.37 | 307 of 344, 89.2% | 95 of 154, 61.7% |
| Both | 336 of 344, 97.7% | 147 of 154, 95.5% |

## What the unit tests no longer cover, and what does

The loops stayed where they were. Each public method of a router reads an
Ingress from the cache, works out a patch, sends it, and goes on to the next
Ingress of the Rollout; the unit tests now call the middle step, with values.
The reads, the writes and the order over several Ingresses are asserted on a
cluster. A stand-in for the Ingress cache and client would have kept them in
unit tests; it would also have been a second, hand-written API server, which
is what this migration takes out.

Every block that the tests to delete execute is executed by a unit test that
remains or by the cluster suite. A first comparison, with the suite as it
was before the review, left three: in each router the line that hands an
error on from the step in the middle, and the same error in the code for
Ingresses of extensions/v1beta1. Each has an assertion now: a step in a
component test for the first two, a unit test for the third.

What only a cluster runs is a larger share than for the Istio router: 44 of
160 blocks for ALB and 23 of 67 for nginx. The seeded bugs say what that
means in mistakes: 13 of the 30 that the old tests catch are now caught on a
cluster and by no unit test.

## Defects of the routers that this work found

None is fixed. Each has a plan under `test/migration-reports/fix-plans/`. The
first three have tests that show them and are held back as known failures;
each failed in 3 of 3 passes on a cluster, for the reason it gives.

| Defect | Plan | Test |
|---|---|---|
| With several ALB Ingresses the router ends at the first one that needs no change. An Ingress after it keeps the weight it had, with no error, and the Rollout reports the weight as set: after a failed patch of a later Ingress, or after someone changed one by hand | `alb-ingress-after-an-unchanged-one-not-written.md` | `TestALBRouterSetsTheWeightOnAnIngressAfterOneThatHasIt`, `TestALBIngressesRepairedByTheirRollout` |
| For an Ingress without any annotation the ALB router panics when it removes managed routes or writes a header route. The removal comes before the first weight, so a Rollout with `managedRoutes` never sets a weight on such an Ingress | `alb-ingress-without-annotations-panics.md` | `TestALBRouterWorksWithAnIngressWithoutAnnotations`; three rows of the unit tables |
| The nginx router takes every label off its canary Ingress, and patches a canary Ingress for a label alone, while it keeps annotations that others put there | `nginx-canary-ingress-labels-removed.md` | `TestNginxRouterKeepsTheLabelsOfItsCanaryIngress`; a row of `TestPatchOfACanaryIngress` |
| With weight verification on, the ALB router says "verified" by a count that fits one Ingress with one load balancer. With two Ingresses and an experiment, the weights count as not verified when all are right and as verified when one is off; an Ingress with two load balancers is never verified. The first only misreports and polls, the second would hold a `setWeight` step for good, and is rare | `alb-weights-verified-by-a-count-that-does-not-fit.md` | rows of `TestWeightsVerified` and `TestWeightsOfAnIngressAtAWS`; two steps of `TestALBRouterVerifiesTheWeightsOfItsIngresses`, pinned as what the code does |

Behaviour that the tables and the cluster tests pin as what the code does and
that has no plan:

| Behaviour | Test |
|---|---|
| The weight of the stable target group is never compared when weights are verified | `TestWeightsOfAnIngressAtAWS` |
| A step without a match, and the removal of the managed routes, take the route's path out of its rule whatever is left. A rule with only that path is left empty, and the API server refuses the patch: the route stays | `TestHeaderRoutePatchOfAnIngress`, `TestManagedRoutesPatchOfAnIngress`, `TestALBRouterPatchThatIsRefused` |
| The same two write `{"<rollout>":[]}` into the list of what is managed of an Ingress that does not list the Rollout | the same two tables |
| A path that sends to a resource, or a rule with a host and no paths (the API server takes both), is a nil-pointer panic in the ALB router | `TestWeightPatchOfAnIngress`, `TestHeaderRoutePatchOfAnIngress`, `TestManagedRoutesPatchOfAnIngress` |
| nginx: an annotation the Rollout once asked for and no longer asks for (a `canary-by-header`, for instance) is never taken off the canary Ingress | `TestPatchOfACanaryIngress` |
| The events "Updating Ingress …" and "Creating canary ingress …" are recorded before the write is sent, so they are there for a write that was refused; with a cache that is behind, "Creating" is recorded on every call | `TestALBRouterPatchThatIsRefused`, `TestNginxRouterWriteThatIsRefused`, `TestNginxRouterPatchesACanaryIngressThatItsCacheDoesNotHave` |
| The event for a header route prints the step with `%d`: it ends in numbers and an address | `TestALBRouterWritesAndRemovesAHeaderRoute` compares only its beginning |
| An Ingress before a missing one is written, one after it is not | `TestALBRouterSetsTheWeightOnItsIngresses`, `TestNginxRouterSeveralStableIngresses` |

## Files

| File | What |
|---|---|
| `survey-alb-nginx.md` | The 65 tests, one row each, and what looked like a defect, before anything was written. By a separate agent |
| `alb-nginx-seeded-bugs.md` | The 40 sampled patches against the tests that go, the unit tests that remain and the cluster |
| `alb-nginx-coverage-gap-after.txt` | The blocks the deleted tests execute and nothing else does |
| `alb-nginx-behaviour-analysis.md` | The independent review, with the resolution of every point |
