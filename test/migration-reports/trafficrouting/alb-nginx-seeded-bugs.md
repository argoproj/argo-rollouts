# Seeded bugs: the unit tests of the ALB and nginx routers that go against what remains

Each patch puts one mistake into `rollout/trafficrouting/alb` or
`rollout/trafficrouting/nginx`. The question they answer: is a mistake that
the tests which are to be deleted would have caught still caught?

The patches are `alb-01` to `alb-28` and `ngx-01` to `ngx-12` in
`test/e2e/seeded-bugs/`. They were not chosen: blocks of code were drawn at
random (seed 20261130) from the blocks that the unit tests which go execute,
28 of the 160 of the ALB package and 12 of the 67 of the nginx package, and
one mistake was written into each. `test/e2e/seeded-bugs/README.md` says what
each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 34 tests of the ALB package and the 11 of the nginx package that build a fake clientset | `go test` of the package, locally, at `3d473310` |
| Unit tests that remain | ALB: the 5 tests that never used a fake and the 8 new tables. nginx: the 14 that never used a fake and the 3 new tables | the same, at `3d473310` |
| Tests on a cluster | the tests of the e2e suite whose names begin with `TestALB`, `TestAlb`, `TestNginx` or `TestIngress`: 32, of which 25 run. Three need a load balancer of AWS and four are held back as known failures | fork run 46367597280, commit `00024fef`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch |

A set of unit tests was run in one go. Where a patch made the test binary
die, the tests of the set were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed.

## Result

- The unit tests that go catch **30** of the 40: 22 of the 28 for ALB and 8
  of the 12 for nginx.
- Of those 30, the unit tests that remain catch **17**. The other **13** are
  caught on a cluster and by no unit test: `alb-01`, `alb-02`, `alb-05`,
  `alb-06`, `alb-12`, `alb-25`, `alb-26`, `alb-27` and `ngx-07` to `ngx-11`.
  None of the 30 is caught by nothing.
- Of the **10** that the unit tests that go do not catch, the unit tests
  that remain catch **8**. The other **2** are caught on a cluster:
  `alb-07`, an event that is no longer recorded, which the old tests did not
  read; and `alb-13`, below.
- So every one of the 40 is caught now, 25 by a unit test and 31 on a
  cluster.

## The 13 that only a cluster catches now

They are the price of where the line was drawn. Each public method of a
router reads an Ingress from its cache, works out a patch, sends it and goes
on to the next Ingress of the Rollout. The step in the middle became a
function that the unit tests call with values. The reads, the writes and the
loop stayed in the method, and a mistake there shows only when the method
runs, which now happens on a cluster: an Ingress that cannot be read taken
for no error (`alb-01`), the patch sent as the wrong kind (`alb-02`), the
wrong list of Ingresses (`alb-05`, `alb-25`), a loop that ends early or
skips an Ingress (`alb-06`, `alb-12`, `alb-26`, `ngx-07`), a write when there
is nothing to write and none when there is (`alb-27`), and for nginx
whether a canary Ingress is taken to be there, which weight is asked for
it, and what is made of the answer to a create (`ngx-08` to `ngx-11`).

Keeping them in unit tests would have taken a stand-in for the Ingress cache
and client that answers reads and writes as an API server does: the thing
this migration removes.

## `alb-13`: caught by nothing, then by a new step

`alb-13` makes the ALB router swallow an error of a call to AWS during the
verification of weights: the call returns "not verified" and no error. No
test caught it in the first run, and the unit tests that go do not catch it
either. `TestALBRouterVerifiesTheWeightsOfItsIngresses` then got a step with
an AWS that answers with an error (commit `dc8761b1`), and the patch was run
again against the same tests: that test fails, with "An error is expected
but got nil", and no other (fork run 46372206897, commit `dc8761b1`).

## What the cluster run showed besides

`ngx-10` makes the nginx router dereference a nil pointer. In four tests
that build the router and call it themselves, the panic was turned into a
failure of that test by `defer s.ReportPanic()`, and the test binary went
on: all 32 tests have a result in that job, as in every other.

## The tables

### ALB

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `alb-01-missing-ingress-is-no-error-for-a-weight` | An Ingress that cannot be read is no error when a weight is set: the call ends there and says nothing. | `TestErrorOnInvalidManagedByMultiIngress`, `TestIngressNotFound`, `TestIngressNotFoundMultiIngress` and 2 more | none | `TestALBRouterSetsTheWeightOnItsIngresses` |
| `alb-02-weight-patch-sent-as-a-json-patch` | The patch that sets a weight is sent as a JSON patch, which it is not. | `TestSetInitialDesiredWeight`, `TestSetInitialDesiredWeightMultiIngress`, `TestSetWeightPingPong` and 7 more | none | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 9 more |
| `alb-03-weight-patch-from-the-annotations-the-ingress-has` | The Ingress that is wanted for a weight is built from the annotations the Ingress has: there is never anything to send. | `TestErrorPatching`, `TestErrorPatchingMultiIngress`, `TestSetInitialDesiredWeight` and 9 more | `TestWeightPatchOfAnIngress` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 10 more |
| `alb-04-header-route-step-ignored` | A header-route step does nothing. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress`, `TestSetHeaderRoute` and 3 more | `TestWhatTheRouterAnswersWithoutAnIngress` | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute`, `TestAlbHeaderRoute` and 1 more |
| `alb-05-header-route-for-the-wrong-list-of-ingresses` | A header route is set for `ingresses` when the Rollout names one `ingress`, and for `ingress` when it names several. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress`, `TestSetHeaderRoute` and 3 more | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute`, `TestAlbHeaderRoute` and 1 more |
| `alb-06-header-route-ends-when-its-patch-was-worked-out` | A header route whose patch was worked out is not written, and the call goes on when working it out failed. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress`, `TestSetHeaderRoute` and 3 more | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute`, `TestAlbHeaderRoute` and 1 more |
| `alb-07-no-event-for-a-header-route` | No event says that a header route was written. | none | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute` |
| `alb-08-verify-flag-inverted` | The setting that switches weight verification on switches it off, and the other way round. | `TestVerifyWeight`, `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinations` and 1 more | `TestWhenTheWeightsAreVerified` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-09-status-for-the-load-balancer-not-made` | The status entry for the load balancer is not made when there is none, and replaced when there is one. | `TestVerifyWeight`, `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinations` and 1 more | `TestWhenTheWeightsAreVerified` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-10-status-list-not-grown-for-more-ingresses` | The list of load-balancer statuses is not made longer when the Rollout has more Ingresses than it has entries. | `TestVerifyWeightMultiIngress` | `TestWhenTheWeightsAreVerified` | none |
| `alb-11-a-single-ingress-is-never-verified` | The weights of a Rollout with one Ingress are never verified. | `TestVerifyWeight`, `TestVerifyWeightWithAdditionalDestinations` | `TestWhenTheWeightsAreVerified` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-12-only-the-first-ingress-is-verified` | Of several Ingresses only the first is asked about at AWS. | `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinationsMultiIngress` | none | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-13-aws-error-not-returned` | An error of a call to AWS is not returned: the weights are simply not verified. | none | none | `TestALBRouterVerifiesTheWeightsOfItsIngresses` (in the second run, see above) |
| `alb-14-experiment-target-groups-looked-up-by-the-canary-service` | The target groups of an experiment's Services are looked for under the canary Service. | `TestVerifyWeightWithAdditionalDestinations`, `TestVerifyWeightWithAdditionalDestinationsMultiIngress` | `TestWeightsOfAnIngressAtAWS` | none |
| `alb-15-status-of-every-ingress-written-into-the-first-entry` | The name of every Ingress is written into the first entry of the status list. | `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinationsMultiIngress` | `TestWeightsOfAnIngressAtAWS` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-16-verified-experiment-weights-not-counted` | A target group of an experiment that has its weight is not counted as verified. | `TestVerifyWeightWithAdditionalDestinations`, `TestVerifyWeightWithAdditionalDestinationsMultiIngress` | `TestWeightsOfAnIngressAtAWS` | none |
| `alb-17-load-balancer-name-written-as-its-arn` | The ARN of the load balancer in the status is its name. | `TestVerifyWeight`, `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinations` and 1 more | `TestWeightsOfAnIngressAtAWS` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-18-canary-target-group-written-as-the-stable-one` | The name of the canary target group is written into the status of the stable one. | `TestVerifyWeight`, `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinations` and 1 more | `TestWeightsOfAnIngressAtAWS` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-19-unparsed-canary-arn-kept-as-full-name` | A canary target group whose ARN cannot be parsed gets the whole ARN as its full name. | none | `TestWeightsOfAnIngressAtAWS` | none |
| `alb-20-any-other-target-group-is-the-stable-one` | Every target group that is not the canary's, except the stable one, is written into the status as the stable one. | `TestVerifyWeight`, `TestVerifyWeightMultiIngress`, `TestVerifyWeightWithAdditionalDestinations` and 1 more | `TestWeightsOfAnIngressAtAWS` | `TestALBRouterVerifiesTheWeightsOfItsIngresses` |
| `alb-21-unparsed-stable-arn-kept-as-full-name` | A stable target group whose ARN cannot be parsed gets the whole ARN as its full name. | none | `TestWeightsOfAnIngressAtAWS` | none |
| `alb-22-weight-action-taken-off-the-managed-list` | Setting a weight takes the action off the list of annotations the Rollout manages. | `TestNoChanges`, `TestNoChangesMultiIngress` | `TestWeightPatchOfAnIngress` | `TestALBRouterSetsTheWeightOnItsIngresses`, `TestALBRouterWritesAndRemovesAHeaderRoute` |
| `alb-23-condition-of-a-removed-header-route-stays` | A header-route step without a match leaves the condition annotation of the route. | none | `TestHeaderRoutePatchOfAnIngress` | `TestALBRouterWritesAndRemovesAHeaderRoute` |
| `alb-24-mirror-route-is-an-error` | A mirror-route step is an error for the ALB router, where it was nothing. | `TestSetMirrorRoute`, `TestSetMirrorRouteMultiIngress` | `TestWhatTheRouterAnswersWithoutAnIngress` | none |
| `alb-25-managed-routes-removed-from-the-wrong-list-of-ingresses` | Managed routes are removed for `ingresses` when the Rollout names one `ingress`, and for `ingress` when it names several. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress`, `TestSetHeaderRouteMultiIngress` | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute`, `TestAlbHeaderRouteMultiIngress` |
| `alb-26-first-ingress-keeps-its-managed-routes` | The first Ingress of a Rollout keeps its managed routes when they are removed. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress` | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute` |
| `alb-27-removal-sent-only-when-there-is-nothing-to-remove` | The removal of managed routes ends when there is something to remove, and sends a patch when there is nothing. | `TestRemoveManagedRoutes`, `TestRemoveManagedRoutesMultiIngress`, `TestSetHeaderRoute` and 3 more | none | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute` |
| `alb-28-path-of-the-first-managed-route-stays` | Removing the managed routes takes their annotations out of the Ingress and leaves the path of the first one. | none | `TestManagedRoutesPatchOfAnIngress` | `TestALBRouterPatchThatIsRefused`, `TestALBRouterWritesAndRemovesAHeaderRoute` |

### nginx

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `ngx-01-canary-ingress-sends-to-the-stable-service` | The canary Ingress sends to the stable Service. | none | `TestCanaryIngressARolloutWants`, `TestCanaryIngressAdditionalAnnotationsNewIngress`, `TestPatchOfACanaryIngress` and 1 more | `TestIngressRepairedByItsRollout`, `TestNginxRolloutWithSeveralStableIngresses`, `TestNginxRouterLeavesAnIngressThatIsNotItsOwn` and 2 more |
| `ngx-02-class-of-the-stable-ingress-not-taken-over` | The canary Ingress does not get the ingressClassName of the stable Ingress. | none | `TestCanaryIngressARolloutWants`, `TestPatchOfACanaryIngress`, `TestReconciler_canaryIngress` | none |
| `ngx-03-rules-without-the-stable-service-are-the-ones-taken` | The canary Ingress gets the rules that do not send to the stable Service, and not the ones that do. | `TestReconcileWillInvokeNetworkingIngress` | `TestCanaryIngressARolloutWants`, `TestCanaryIngressAdditionalAnnotationsNewIngress`, `TestCanaryIngressNotAddTLS` and 5 more | `TestIngressCanaryIngressRecreated`, `TestIngressRepairedByItsRollout`, `TestNginxCanaryIngressCreateIsTriedAgain` and 6 more |
| `ngx-04-canary-annotation-says-false` | The canary Ingress is annotated as no canary. | none | `TestCanaryIngressARolloutWants`, `TestCanaryIngressAdditionalAnnotationsNewIngress`, `TestCanaryIngressRetainCurrentAnnotations` and 2 more | `TestNginxRouterLeavesAnIngressThatIsNotItsOwn`, `TestNginxRouterMakesAndPatchesItsCanaryIngress` |
| `ngx-05-class-of-a-legacy-stable-ingress-not-taken-over` | The canary Ingress of an extensions/v1beta1 Ingress does not get its ingressClassName. | none | `TestCanaryIngressCreate` | none |
| `ngx-06-legacy-rules-without-the-stable-service-are-the-ones-taken` | The canary Ingress of an extensions/v1beta1 Ingress gets the rules that do not send to the stable Service. | `TestReconcileCanaryCreateError`, `TestReconcileCanaryCreateErrorAlreadyExistsPatch`, `TestReconcileStableAndCanaryIngressFoundNoChange` and 3 more | `TestCanaryIngressAdditionalAnnotations`, `TestCanaryIngressCreate`, `TestCanaryIngressMaxWeightInTrafficRouting` and 6 more | none |
| `ngx-07-only-the-first-stable-ingress-gets-a-canary-ingress` | Of several stable Ingresses only the first gets a canary Ingress and its weight. | `TestReconcileCanaryCreateErrorAlreadyExistsPatch`, `TestReconcileStableAndCanaryIngressFoundPatch`, `TestReconcileStableIngressFound` and 1 more | none | `TestNginxRolloutWithSeveralStableIngresses`, `TestNginxRouterSeveralStableIngresses`, `TestNginxRouterWriteThatIsRefused` |
| `ngx-08-canary-ingress-always-taken-as-missing` | A canary Ingress that exists is taken as missing: it is created again on every call. | `TestReconcileStableAndCanaryIngressFoundBadOwner`, `TestReconcileStableAndCanaryIngressFoundNoChange`, `TestReconcileStableAndCanaryIngressFoundNoOwner` and 2 more | none | `TestNginxRouterLeavesAnIngressThatIsNotItsOwn`, `TestNginxRouterMakesAndPatchesItsCanaryIngress`, `TestNginxRouterSeveralStableIngresses` and 1 more |
| `ngx-09-canary-ingress-always-wanted-at-weight-zero` | The canary Ingress is always wanted at weight 0. | `TestReconcileStableAndCanaryIngressFoundNoChange` | none | `TestNginxRolloutWithSeveralStableIngresses`, `TestNginxRouterLeavesAnIngressThatIsNotItsOwn`, `TestNginxRouterMakesAndPatchesItsCanaryIngress` and 3 more |
| `ngx-10-create-when-it-exists-and-patch-when-it-does-not` | A canary Ingress that exists is created and one that does not is patched. | `TestReconcileCanaryCreateError`, `TestReconcileCanaryCreateErrorAlreadyExistsPatch`, `TestReconcileStableAndCanaryIngressFoundBadOwner` and 5 more | none | `TestIngressCanaryIngressRecreated`, `TestIngressRepairedByItsRollout`, `TestNginxCanaryIngressCreateIsTriedAgain` and 6 more |
| `ngx-11-already-exists-is-the-error-and-any-other-is-not` | A create that is answered with "already exists" is an error, and one that fails for another reason goes on to read the Ingress. | `TestReconcileCanaryCreateError`, `TestReconcileCanaryCreateErrorAlreadyExistsPatch` | none | `TestNginxCanaryIngressCreateIsTriedAgain`, `TestNginxRouterPatchesACanaryIngressThatItsCacheDoesNotHave`, `TestNginxRouterWriteThatIsRefused` |
| `ngx-12-canary-ingress-patched-although-nothing-differs` | A canary Ingress that is as wanted is patched all the same. | `TestReconcileStableAndCanaryIngressFoundNoChange` | `TestPatchOfACanaryIngress` | `TestNginxRouterMakesAndPatchesItsCanaryIngress`, `TestNginxRouterPatchesACanaryIngressThatItsCacheDoesNotHave`, `TestNginxRouterSeveralStableIngresses` |
