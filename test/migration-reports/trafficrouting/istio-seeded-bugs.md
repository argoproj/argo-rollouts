# Seeded bugs: the unit tests of the Istio router that go against what remains

Each patch puts one mistake into `rollout/trafficrouting/istio`. The question
they answer: is a mistake that the tests which are to be deleted would have
caught still caught?

The patches are `ist-01` to `ist-39` in `test/e2e/seeded-bugs/`. They were
not chosen: 40 blocks of code were drawn at random (seed 20261130) from the
551 blocks of the package that the 66 unit tests which go execute, and one
mistake was written into each. One block gave none, the return at the end of
a constructor. `test/e2e/seeded-bugs/README.md` says what each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 66 tests of the package that build a fake dynamic client | `go test ./rollout/trafficrouting/istio`, locally, at `522198e3` |
| Unit tests that remain | the 19 tests of the package that never used a fake, and the 7 new tests that call the router's logic with values | the same, at `389473c1`, after the last change to a unit test |
| Tests on a cluster | the Istio tests of the e2e suite and `TestRolloutInvalidSpec`: 22 tests, among them the five that build the router themselves and the two scenarios that were written for this | fork run 46355520510, commit `522198e3`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch |

A set of unit tests was run in one go. Where a patch made the test binary
die, the tests of the set were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed.

## Result

- The unit tests that go catch **29** of the 39.
- Of those 29, the unit tests that remain catch **27**. The other **2** are
  caught on a cluster: `ist-01`, a DestinationRule whose Rollout is gone is no
  longer cleaned, by `TestIstioDestinationRuleCleanupConflict`, which was
  there before; and `ist-21`, a VirtualService that cannot be read is passed
  over, by `TestIstioRouterReturnsWhatTheAPIServerRefuses`, where the API
  server refuses the read. None of the 29 is caught by nothing.
- Of the **10** that the unit tests that go do not catch, the unit tests that
  remain catch **8**, and the other **2** are caught on a cluster: `ist-22`
  and `ist-35`, an event that is missing or recorded for the wrong call. The
  old tests handed the router a recorder and did not read it.
- So every one of the 39 is caught now, 35 by a unit test and 22 on a
  cluster.

Three of the eight, `ist-06`, `ist-11` and `ist-18`, were caught by no unit
test, old or new, when the patches were first run, and by no cluster test.
Each got a row in `TestWeightsOfAVirtualService` (commit `389473c1`): every
route that matches a port gets the weight, a TLS or TCP route that gets the
weight has to go to both Services, and a route that is not the first is the
one that changes.

## What the cluster run showed besides

Four patches (`ist-14`, `ist-17`, `ist-20`, `ist-37`) make the router panic,
with an index out of range. In a test that builds the router and calls it
itself, the panic is on the test's own goroutine and ended the whole test
binary, so the tests that had not finished in those four jobs have no
result: 20, 20, 12 and 21 of the 22. Only tests that had failed before the
binary died are counted above. Since then such a test begins with
`defer s.ReportPanic()`, which fails the test the panic happened in and lets
the others go on.

With `ist-12` the binary lived: the panic was in the controller, which
recovers a panic of a reconcile and logs it. The two tests that caught the
patch failed on what they assert about the weights.

## The table

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `ist-01-rule-of-a-deleted-rollout-is-an-error` | A DestinationRule whose Rollout is gone is not cleaned: the sync ends in an error. | `TestSyncDestinationRule` | none | `TestIstioDestinationRuleCleanupConflict` |
| `ist-02-destinations-deleted-in-ascending-order` | Destinations that are no longer wanted are deleted lowest index first, so the second deletion hits the wrong one. | `TestHostSplitExperimentStepMultipleServicesRemoved` | `TestWeightsOfAnExperimentInAVirtualService` | none |
| `ist-03-route-found-by-another-name` | The route a name stands for is the first one with another name. | `TestHostSplitExperimentStep`, `TestHostSplitExperimentStepMultipleServicesRemoved`, `TestMultipleVirtualServiceReconcileInvalidValidation` and 3 more | `TestGetHttpRouteIndexesToPatch`, `TestHeaderAndMirrorRoutesOfAVirtualService`, `TestHttpReconcileWeightsBaseCase` and 7 more | `TestIstioAbortUpdate`, `TestIstioAbortUpdateDeleteAllCanaryPods`, `TestIstioDestinationRuleCleanupConflict` and 13 more |
| `ist-04-one-named-tls-route-is-taken-as-none` | With one TLS route named in the Rollout, the first TLS route of the VirtualService gets the weights whatever it matches. | `TestTlsReconcileInvalidValidation` | `TestTlsPortAndSniReconcileWeightsBaseCase`, `TestValidateTLSRoutes`, `TestWeightsOfAVirtualService` | none |
| `ist-05-one-matching-tls-route-is-not-enough` | A TLS route of the Rollout that matches exactly one route of the VirtualService is reported as not found. | `TestSingleTlsRouteReconcile`, `TestTlsReconcileNoChanges`, `TestTlsReconcileUpdateVirtualService` | `TestMultipleVirtualServiceReconcileWeightsBaseCase`, `TestReconcileWeightsBaseCase`, `TestReconcileWeightsPingPongBaseCase` and 5 more | `TestIstioHostSplit`, `TestIstioHostSplitOnlyTls` |
| `ist-06-only-the-first-matching-tls-route` | Of several TLS routes that match, only the first gets the weights. | none | `TestWeightsOfAVirtualService` | none |
| `ist-07-single-tcp-route-not-inferred` | A VirtualService with one TCP route and none named in the Rollout gets no weights in it. | `TestReconcileInferredSingleRoute`, `TestTcpReconcileInferredSingleRoute` | `TestWeightsOfAVirtualService` | none |
| `ist-08-one-matching-tcp-route-is-not-enough` | A TCP route of the Rollout that matches exactly one route of the VirtualService is reported as not found. | `TestTcpReconcileNoChanges`, `TestTcpReconcileUpdateVirtualService` | `TestMultipleVirtualServiceReconcileWeightsBaseCase`, `TestReconcileWeightsBaseCase`, `TestReconcileWeightsPingPongBaseCase` and 3 more | none |
| `ist-09-only-the-first-tcp-route-is-searched` | A TCP route is looked for in the first TCP route of the VirtualService only. | `TestTcpReconcileNoChanges` | `TestWeightsOfAVirtualService` | none |
| `ist-10-two-tls-routes-are-not-ambiguous` | Two TLS routes and none named in the Rollout is accepted; the first gets the weights. | `TestTlsReconcileAmbiguousRoutes` | `TestWeightsOfAVirtualService` | none |
| `ist-11-first-tcp-route-not-validated` | The destinations of the first TCP route that gets the weights are not checked for the stable and the canary Service. | none | `TestWeightsOfAVirtualService` | none |
| `ist-12-new-destination-index-off-by-one` | A destination that is to be appended is looked up where there is none. | `TestHostSplitExperimentStep`, `TestHostSplitExperimentStepMultipleServicesRemoved`, `TestReconcileVirtualServiceExperimentStep` | `TestWeightsOfAVirtualService`, `TestWeightsOfAnExperimentInAVirtualService` | `TestIstioHostSplitExperimentStep`, `TestIstioSubsetSplitExperimentStep` |
| `ist-13-mirror-ignores-the-destinationrule-host` | The mirror of a mirror route is the canary Service and not the host of the DestinationRule. | `TestHttpReconcileMirrorRouteSubset` | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-14-no-http-routes-are-returned` | The HTTP routes of a VirtualService are read as none, where the port and the weights for a header or mirror route are looked up. | `TestHttpReconcileHeaderRouteWithExtra`, `TestHttpReconcileMirrorRoute`, `TestHttpReconcileMirrorRouteOrder` and 4 more | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-15-tls-patch-lands-in-the-first-route` | A TLS route that got new weights is stored in place of the first TLS route. | none | `TestTlsPortAndSniReconcileWeightsBaseCase`, `TestWeightsOfAVirtualService` | none |
| `ist-16-tcp-patch-stored-among-the-tls-routes` | A TCP route that got new weights is stored into the list of TLS routes. | `TestTcpReconcileInferredSingleRoute`, `TestTcpReconcileUpdateVirtualService` | `TestTcpReconcileWeightsBaseCase`, `TestWeightsOfAVirtualService` | none |
| `ist-17-mirror-copies-the-route-without-its-name` | The route whose destinations and port a header or mirror route takes over is looked for without the names the Rollout gives. | `TestHttpReconcileHeaderRouteWithExtra`, `TestHttpReconcileMirrorRoute`, `TestHttpReconcileMirrorRouteOrder` and 2 more | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioRouterReturnsWhatTheAPIServerRefuses` |
| `ist-18-tcp-patch-lands-in-the-first-route` | A TCP route that got new weights is stored in place of the first TCP route. | none | `TestWeightsOfAVirtualService` | none |
| `ist-19-removeroute-writes-back-all-routes` | Taking a route out of a VirtualService leaves it in. | `TestHttpReconcileHeaderRouteHostBased`, `TestHttpReconcileMirrorRoute`, `TestHttpReconcileMirrorRouteOrder` and 5 more | `TestHeaderAndMirrorRoutesOfAVirtualService`, `TestManagedRoutesTakenOutOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioHostMirrorRoute` |
| `ist-20-managed-and-other-routes-swapped` | The routes named in managedRoutes are taken for the routes of the user. | `TestHttpReconcileHeaderRouteHostBased`, `TestHttpReconcileHeaderRouteWithExtra`, `TestHttpReconcileMirrorRoute` and 8 more | `TestHeaderAndMirrorRoutesOfAVirtualService`, `TestManagedRoutesTakenOutOfAVirtualService`, `TestWeightsOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-21-removal-passes-over-a-failed-read` | A VirtualService that could not be read is passed over like one that is not there when the managed routes are removed. | `TestRemoveManagedRoutesReturnsGetError` | none | `TestIstioRouterReturnsWhatTheAPIServerRefuses` |
| `ist-22-no-event-for-removed-managed-routes` | No event says that the managed routes were removed. | none | none | `TestIstioRouterRemovesManagedRoutesFromItsVirtualServices`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-23-weights-go-to-managed-routes-that-are-no-mirror` | A weight is set in the managed routes that are no mirror routes, and not in the mirror routes. | `TestHttpReconcileMirrorRouteOrder`, `TestHttpReconcileMirrorRouteOrderSingleRouteNoName` | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioHostMirrorRoute`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-24-a-single-step-route-is-not-removed` | The step routes of a Rollout with one step are not removed. | `TestRemoveManagedRoutesWithHeaderRoutesAndNoManagedRoutes`, `TestRemoveManagedRoutesWithMirrorRoutesAndNoManagedRoutes` | `TestManagedRoutesTakenOutOfAVirtualService` | none |
| `ist-25-removed-mirror-step-route-counts-as-failed` | A mirror step route that was taken out counts as a failure, and nothing is written for it. | `TestRemoveManagedRoutesWithInvalidStepRouteEntriesAndNoManagedRoutes`, `TestRemoveManagedRoutesWithMirrorRoutesAndNoManagedRoutes` | `TestManagedRoutesTakenOutOfAVirtualService` | `TestIstioVirtualServiceUpdateIsTriedAgain` |
| `ist-26-every-http-route-weighted-by-the-first` | The new weights of every HTTP route are worked out from the destinations of the first one. | none | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-27-experiment-weight-added-to-stable` | The weight of an experiment is added to the stable weight instead of taken from it. | `TestHostSplitExperimentStep`, `TestHostSplitExperimentStepMultipleServicesRemoved` | `TestWeightsOfAVirtualService`, `TestWeightsOfAnExperimentInAVirtualService` | `TestIstioHostSplitExperimentStep`, `TestIstioSubsetSplitExperimentStep` |
| `ist-28-additional-subsets-not-taken-from-stable` | The weights of the additional subsets are not taken from the stable weight. | `TestHttpReconcileMultipleDestRule` | `TestWeightsOfAVirtualService` | none |
| `ist-29-existing-experiment-destination-added-again` | An experiment destination that is in the route already is appended a second time. | none | `TestWeightsOfAnExperimentInAVirtualService` | none |
| `ist-30-new-destination-overwrites-the-last-one` | A new experiment destination takes the place of the last destination of the route. | `TestHostSplitExperimentStep`, `TestHostSplitExperimentStepMultipleServicesRemoved` | `TestWeightsOfAVirtualService`, `TestWeightsOfAnExperimentInAVirtualService` | `TestIstioHostSplitExperimentStep`, `TestIstioSubsetSplitExperimentStep` |
| `ist-31-host-cut-at-a-dash` | A destination host is cut at its first dash, not at its first dot, before it is compared with the Services. | none | `TestValidateHosts`, `TestWeightsOfAnExperimentInAVirtualService` | `TestIstioAbortUpdate`, `TestIstioAbortUpdateDeleteAllCanaryPods`, `TestIstioHostHeaderRoute` and 6 more |
| `ist-32-invalid-http-routes-are-no-error` | HTTP routes that do not fit the Rollout are no error: nothing is written and nothing is said. | `TestMultipleVirtualServiceReconcileAmbiguousRoutes`, `TestMultipleVirtualServiceReconcileInvalidValidation`, `TestReconcileAmbiguousRoutes` and 1 more | `TestHttpReconcileInvalidVsvc`, `TestWeightsOfAVirtualService` | none |
| `ist-33-tls-routes-validated-without-the-rollouts` | The TLS routes are validated as if the Rollout named none. | `TestTlsReconcileInvalidValidation`, `TestTlsReconcileNoChanges`, `TestTlsReconcileUpdateVirtualService` | `TestMultipleVirtualServiceReconcileWeightsBaseCase`, `TestReconcileWeightsBaseCase`, `TestReconcileWeightsPingPongBaseCase` and 4 more | none |
| `ist-34-tcp-routes-validated-without-the-rollouts` | The TCP routes are validated as if the Rollout named none. | `TestTcpReconcileInvalidValidation`, `TestTcpReconcileNoChanges`, `TestTcpReconcileUpdateVirtualService` | `TestMultipleVirtualServiceReconcileWeightsBaseCase`, `TestReconcileWeightsBaseCase`, `TestReconcileWeightsPingPongBaseCase` and 2 more | none |
| `ist-35-event-for-a-destinationrule-that-was-not-written` | UpdatedDestinationRule is recorded when the rule was not written, and not when it was. | none | none | `TestIstioRouterWritesTheHashesIntoItsDestinationRule` |
| `ist-36-subsets-of-no-experiment-are-kept-without-a-hash` | A subset that belongs to no experiment is kept with an empty hash, and the subset of an experiment is removed. | `TestUpdateHashWithAdditionalDestinations` | `TestDestinationRuleARolloutWants` | `TestIstioSubsetSplitExperimentStep` |
| `ist-37-tls-routes-that-are-there-are-not-found` | The TLS routes of a VirtualService that has some are reported as not there. | `TestHostSplitExperimentStep`, `TestHostSplitExperimentStepMultipleServicesRemoved`, `TestHttpReconcileInferredSingleRoute` and 21 more | `TestHeaderAndMirrorRoutesOfAVirtualService`, `TestHttpReconcileWeightsBaseCase`, `TestMultipleVirtualServiceReconcileWeightsBaseCase` and 10 more | `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-38-header-route-not-put-in-order` | A header route stays where it was appended, after the routes it should come before. | `TestHttpReconcileHeaderRouteHostBased`, `TestHttpReconcileHeaderRouteSubsetBased`, `TestHttpReconcileHeaderRouteWithExtra` and 1 more | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
| `ist-39-empty-match-values-are-written-and-set-ones-are-not` | The exact, regex and prefix of a header match are written when they are empty and left out when they are set. | none | `TestHeaderAndMirrorRoutesOfAVirtualService` | `TestIstioHostHeaderRoute`, `TestIstioRouterWritesHeaderAndMirrorRoutes` |
