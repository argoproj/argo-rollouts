# Seeded bugs: the last fixture tests of `rollout/` against what remains

Each patch puts one mistake into `rollout/trafficrouting.go`, the traffic
stage of the Rollout controller. The question they answer: is a mistake that
the tests which are to be deleted would have caught still caught?

The patches are `fx-01` to `fx-20` in `test/e2e/seeded-bugs/`. The sample of
seeded bugs for the rest of `rollout/` (`ro-*`, in `seeded-bugs.md` next to
this page) left this file out, because the tests about it stayed on the
fake-clientset fixture then. These are that part, drawn the same way: 20
blocks at random (seed 20261130) from the 130 blocks of the file that the 33
tests which go execute, with one mistake written into each.
`test/e2e/seeded-bugs/README.md` says what each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 33 tests of `rollout/` that ran the controller on fake clientsets and compared its actions | `go test ./rollout`, locally, at `b47ba327` |
| Unit tests that remain | the other 130 tests of the package, without `TestRun` and `TestResolve_NotSupportedKind`, which are proposed as dropped. 17 of them were written for this step | the same |
| Tests on a cluster | the whole e2e suite: 283 tests, of which 20 are skipped | fork run 46370348570, commit `62bee615`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch |

A set of unit tests was run in one go. Where a patch made the test binary
die, the tests of the set were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed; with reruns off, a test that fails for another reason would count
too. Where one test alone caught a patch, its failure was read: for `fx-18`
and `fx-20` it is an assertion about the hash that the patch gets wrong, for
`fx-09` a canary pod that is gone too early.

## Result

- The unit tests that go catch **18** of the 20.
- The unit tests that remain catch **all 20**, the 18 and the two that the
  old tests miss: `fx-09`, the hash that the router is given while traffic
  goes back to stable, and `fx-18`, the hashes in the weights of the status.
- On a cluster **15** are caught, by 1 to 44 tests each. The five that are
  not, `fx-06`, `fx-07`, `fx-11`, `fx-15` and `fx-19`, are each caught by a
  unit test that remains.
- So nothing that the old tests caught depends on a cluster now, and nothing
  is caught by nothing.

No job's test binary died: every one of the 20 has results for all 283
tests.

## The table

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `fx-01-no-router-is-listed-for-any-traffic-routing` | The list of the routers of a Rollout is empty whenever it has traffic routing. | `TestRollbackDestinationRuleBeforeSetWeight` | `TestRoutersBuiltForARollout`, `TestTrafficRoutersOfARollout` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 30 more |
| `fx-02-alb-routing-gets-an-nginx-router` | A Rollout with ALB traffic routing gets an nginx router for it. | `TestNewTrafficRoutingReconciler` | `TestRoutersBuiltForARollout`, `TestTrafficRoutersOfARollout` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 18 more |
| `fx-03-apisix-router-for-every-rollout-but-those-with-apisix` | A Rollout with any traffic routing but APISIX gets an APISIX router, and one with APISIX gets none. | `TestNewTrafficRoutingReconciler` | `TestRoutersBuiltForARollout`, `TestTrafficRoutersOfARollout` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 41 more |
| `fx-04-no-router-is-built-for-a-rollout-with-traffic-routing` | No router is built for a Rollout that has traffic routing. | `TestRollbackDestinationRuleBeforeSetWeight` | `TestRoutersBuiltForARollout` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 30 more |
| `fx-05-a-single-router-is-not-returned` | A Rollout with one traffic router gets none: the list is returned only when it has two or more. | `TestRollbackDestinationRuleBeforeSetWeight` | `TestRoutersBuiltForARollout` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 29 more |
| `fx-06-traffic-routing-without-a-router-is-an-error` | A Rollout whose trafficRouting names no router is an error in every pass, where it was a Rollout without routers. | `TestNewTrafficRoutingReconciler` | `TestRoutersBuiltForARollout` | none |
| `fx-07-app-mesh-routing-gets-an-ambassador-router` | A Rollout with App Mesh traffic routing gets an Ambassador router for it. | `TestNewTrafficRoutingReconciler` | `TestRoutersBuiltForARollout` | none |
| `fx-08-traffic-stage-ends-once-its-routers-are-built` | The traffic stage ends as soon as its routers are built without an error: no router is asked for anything. | `TestDontWeightOrHaveManagedRoutesDuringInterruptedUpdate`, `TestDynamicScalingAbortWithZeroReplicas`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted` and 9 more | `TestAStepIsHeldBackForTheLastRouterOnly`, `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps`, `TestWeightsThatOnlyTheVerificationChanges` and 1 more | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 30 more |
| `fx-09-rollback-to-stable-keeps-the-hash-of-the-new-replicaset` | While traffic goes back to stable with dynamicStableScale, the router gets the hash of the stable ReplicaSet as the canary's, not that of the version that is being left. | none | `TestWhatAPassAsksOfItsTrafficRouter` | `TestCanaryDynamicStableScaleRollbackToStable` |
| `fx-10-managed-routes-removed-unless-fully-promoted` | The managed routes are removed in every pass over a Rollout that is not fully promoted, and no step, abort or promotion is looked at. | `TestCanaryAWSVerifyTargetGroupsNotYetReady`, `TestCanaryAWSVerifyTargetGroupsReady`, `TestCanaryWithTrafficRoutingAddScaleDownDelay` and 14 more | `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps`, `TestWeightsThatOnlyTheVerificationChanges`, `TestWhatAPassAsksOfItsTrafficRouter` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 29 more |
| `fx-11-failed-removal-for-a-canary-without-pods-ends-the-stage-quietly` | When the managed routes cannot be removed for a canary without pods, the stage ends without an error. | `TestTrafficRoutingErrorsWhenNewCanaryHasNoReplicas` | `TestWhatAPassAsksOfItsTrafficRouter` | none |
| `fx-12-step-weight-only-without-a-step-index` | The weight of the current step is worked out for a Rollout without a step index only. | `TestReconcileTrafficRoutingVerifyWeightEndOfRollout`, `TestRolloutUseDesiredWeight`, `TestRolloutUseDesiredWeight100` and 2 more | `TestWeightsThatOnlyTheVerificationChanges`, `TestWhatAPassAsksOfItsTrafficRouter` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBIngressPatchIsTriedAgain` and 23 more |
| `fx-13-pass-held-back-when-stable-has-its-pods` | The pass ends before any weight is set when stable has the pods for its share, and goes on when it has not. | `TestCheckReplicaSetAvailable`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAbortedAndResetService` and 8 more | `TestAStepIsHeldBackForTheLastRouterOnly`, `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps`, `TestWeightsThatOnlyTheVerificationChanges` and 1 more | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 29 more |
| `fx-14-no-step-routes-at-the-second-revision` | The header and mirror routes of a step are not written during the first update of a Rollout. | `TestRolloutReplicaIsAvailableAndGenerationNotBeModifiedShouldModifyVirtualServiceSHeaderRoute` | `TestWhatAPassAsksOfItsTrafficRouter` | `TestAPISIXCanarySetHeaderStep`, `TestAlbHeaderRoute`, `TestAlbHeaderRouteMultiIngress` and 4 more |
| `fx-15-old-weight-kept-before-the-hash-of-an-empty-canary` | Before the router gets the hash of a canary without pods, the weight is set to what it was, not to 0. | `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAbortedAndResetService`, `TestNewRolloutResetsWeightBeforeUpdatingHash` | `TestWhatAPassAsksOfItsTrafficRouter` | none |
| `fx-16-hashes-given-to-the-router-the-wrong-way-round` | The router gets the stable hash as the canary's and the canary's as the stable one. | `TestNewRolloutResetsWeightBeforeUpdatingHash` | `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps`, `TestWeightsThatOnlyTheVerificationChanges`, `TestWhatAPassAsksOfItsTrafficRouter` | `TestIstioPutsBackWhatIsChangedByHand`, `TestIstioSubsetSplit`, `TestIstioSubsetSplitExperimentStep` and 1 more |
| `fx-17-experiment-destinations-not-given-with-the-weight` | The destinations of an experiment are not given to the router when the weight is set. | `TestRolloutWithExperimentStep` | `TestWhatAPassAsksOfItsTrafficRouter` | `TestALBExperimentStep`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeight` and 3 more |
| `fx-18-status-weights-with-the-hashes-the-wrong-way-round` | The weights in the status name the stable hash for the canary and the canary's for stable. | none | `TestWeightsThatOnlyTheVerificationChanges`, `TestWhatAPassAsksOfItsTrafficRouter` | `TestCanaryDynamicStableScaleRollbackToStable` |
| `fx-19-verified-weight-taken-as-not-verified` | A weight that the router reports as in effect is taken as not verified, and one that is not as verified. | `TestReconcileTrafficRoutingVerifyWeightEndOfRollout`, `TestReconcileTrafficRoutingVerifyWeightFalse`, `TestRolloutUseDesiredWeight100` | `TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps`, `TestWhatAPassAsksOfItsTrafficRouter` | none |
| `fx-20-aborted-canary-service-switched-while-it-has-traffic` | With dynamicStableScale, the canary Service of an aborted Rollout is put back on stable while the canary still has traffic, and not once it has none. | `TestDynamicScalingAbortWithZeroReplicas`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAborted`, `TestDynamicScalingDecreaseWeightAccordingToStableAvailabilityWhenAbortedAndResetService` and 2 more | `TestCanaryServiceSwitchOfAnAbortedRollout`, `TestWhatAPassAsksOfItsTrafficRouter` | `TestCanaryDynamicStableScale` |
