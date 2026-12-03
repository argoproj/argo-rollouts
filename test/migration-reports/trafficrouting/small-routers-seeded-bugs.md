# Seeded bugs: the unit tests of the SMI, App Mesh, Ambassador, APISIX and Traefik routers that go against what remains

Each patch puts one mistake into one of the five small router packages under
`rollout/trafficrouting/`. The question they answer: is a mistake that the
tests which are to be deleted would have caught still caught?

The patches are `smi-*`, `apm-*`, `amb-*`, `apx-*` and `trf-*` in
`test/e2e/seeded-bugs/`, 37 in all. They were not chosen: blocks of code were
drawn at random (seed 20261130) from the blocks that the unit tests which go
execute, 8 of the 72 of the SMI package, 11 of the 106 of App Mesh, 6 of the
56 of Ambassador, 12 of the 120 of APISIX and 3 of the 32 of Traefik, and one
mistake was written into each by an agent that was given the blocks and not
the tests. Three of the 40 blocks got none, because nothing in them can be
got wrong in a way a programmer would. `test/e2e/seeded-bugs/README.md` says
what each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 26 tests that run a router on a fake or a hand-written mock of a client: 6 of the SMI package, 13 of App Mesh, 1 of Ambassador (with 13 subtests), 4 of APISIX, 2 of Traefik | `go test` of the package, locally, at `a4265ff4` |
| Unit tests that remain | every other test of the five packages, 42: the ones that never called a client, and the new tables (SMI 7, App Mesh 6, Ambassador 10, APISIX 11, Traefik 8) | the same |
| Tests on a cluster | the tests of the e2e suite whose names begin with `TestSMI`, `TestAppMesh`, `TestAmbassador`, `TestApisix`, `TestAPISIX` or `TestTraefik`: 20, all of which run | fork run 46446170485, commit `43e97b1d`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch |

A set of unit tests was run in one go. Where a patch made the test binary
die, the tests of the set were run again one by one, and each that did not
pass counts as failing. One test is left out of that count:
`TestSetMirrorRoute` of the APISIX package fails when it is run alone,
with or without a patch (its row in the ledger says why). A cluster test
counts as catching a patch when it failed.

## Result

- The unit tests that go catch **32** of the 37: 5 of 7 for SMI, 11 of 11
  for App Mesh, 5 of 5 for Ambassador, 8 of 11 for APISIX, 3 of 3 for
  Traefik.
- Of those 32, the unit tests that remain catch **12**. The other **20** are
  caught on a cluster and by no unit test. None of the 32 is caught by
  nothing.
- Of the **5** that the unit tests that go do not catch, the unit tests that
  remain catch **3** (`apx-03`, `apx-08`, `apx-09`). The other **2** are
  caught on a cluster: `smi-07`, the two events of a create the wrong way
  round, and `smi-08`, a create that fails and is no error. The old tests
  read neither the events nor what the router returns for a create that the
  server refuses.
- So every one of the 37 is caught now, 15 by a unit test and 35 on a
  cluster. The two that no cluster test catches are caught by a unit test:
  `apm-06`, the field an error names, and `trf-03`, a TraefikService without
  an entry for the stable Service, which no test on a cluster has.

## The 20 that only a cluster catches now

They are where the line was drawn, as for the other routers. A method of a
router reads an object, works out what it should be, and writes it. The step
in the middle became a function that the unit tests call with values; the
read, the write and what is made of their answers stayed in the method, and
a mistake there shows when the method runs against an API server:

- which object is asked for, under which name and in which namespace
  (`apm-02`, `apm-09`, `apm-10`, `apm-11`, `amb-03`);
- an error of a read or of the step in the middle that is not handed on
  (`apm-03`, `amb-01`, `amb-02`, `amb-04`, `apx-06`, `trf-02`);
- what is written: the object that was read and not the one worked out, or
  beside the place it belongs (`apx-01`, `amb-05`), a patch sent as the wrong
  kind or worked out the wrong way round (`smi-01`, `smi-02`);
- a loop that ends early (`apx-12`) and a router built without what it
  needs to report an error (`trf-01`);
- the calls of the SMI router at v1alpha2 and v1alpha3 (`smi-03`, `smi-04`,
  `smi-06`).

The last three are caught by one test only,
`TestSMIRouterAtTheOtherVersionsOfTheAPI`. It was written after the
independent review of these packages found that nothing ran the router at
those two versions once the old tests are gone
(`small-routers-behaviour-analysis.md`); the patches were drawn before it
existed.

## The tables

### SMI

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `smi-01-v1alpha1-patch-existing-and-desired-swapped` | With the v1alpha1 API the patch of a TrafficSplit that is there is worked out from the wanted spec to the one it has: it is sent, and the weights stay as they were. | `TestReconcilePatchExistingTrafficSplit` | none | `TestSMIExperimentStep`, `TestSMIIngressCanaryStep`, `TestSMIRouterCreatesAndPatchesItsTrafficSplit` |
| `smi-02-v1alpha1-patch-sent-as-a-json-patch` | With the v1alpha1 API the patch that sets the weights of a TrafficSplit is sent as a JSON patch, which it is not. | `TestReconcilePatchExistingTrafficSplit` | none | `TestSMIExperimentStep`, `TestSMIIngressCanaryStep`, `TestSMIRouterCreatesAndPatchesItsTrafficSplit` |
| `smi-03-v1alpha2-read-error-dropped` | With the v1alpha2 API a TrafficSplit that is not there is not created: the error of the read is dropped, and the step goes on to the owner check of an object it never got. | `TestCreateTrafficSplitForMultipleBackends`, `TestReconcileCreateNewTrafficSplit` | none | `TestSMIRouterAtTheOtherVersionsOfTheAPI` |
| `smi-04-v1alpha2-patch-from-desired-to-existing` | With the v1alpha2 API the patch of a TrafficSplit that is there is worked out from the wanted spec to the one it has: it is sent, and the weights stay as they were. | `TestReconcilePatchExistingTrafficSplit` | none | `TestSMIRouterAtTheOtherVersionsOfTheAPI` |
| `smi-06-v1alpha3-owner-check-on-the-v1alpha2-object` | With the v1alpha3 API the owner check reads the v1alpha2 object, which is not set: a weight step on a TrafficSplit that is there panics. | `TestReconcilePatchExistingTrafficSplit`, `TestReconcilePatchExistingTrafficSplitNoChange`, `TestReconcileRolloutDoesNotOwnTrafficSplitError` | none | `TestSMIRouterAtTheOtherVersionsOfTheAPI` |
| `smi-07-created-and-not-created-events-swapped` | A TrafficSplit that was created gets the event that its creation failed, and one that could not be created the event that it was created. | none | none | `TestSMIRouterAtTheOtherVersionsOfTheAPI`, `TestSMIRouterCreatesAndPatchesItsTrafficSplit`, `TestSMIRouterReturnsWhatTheAPIServerRefuses` |
| `smi-08-failed-creation-is-no-error` | A TrafficSplit that cannot be created is no error for the weight step: the event says it failed and the call returns nothing. | none | none | `TestSMIRouterReturnsWhatTheAPIServerRefuses` |

### App Mesh

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `apm-01-stable-node-gets-the-canary-placeholder` | A stable virtual node without a stable hash gets the placeholder of the canary: when there is no canary hash either, both virtual nodes get the same pod selector, which the admission hook of the App Mesh controller does not allow. | `TestUpdateHash` | `TestHashesOfTheVirtualNodes` | `TestAppMeshRouterWritesTheHashesIntoItsVirtualNodes` |
| `apm-02-virtual-service-looked-up-by-the-rollout-name` | The virtual service is looked for under the name of the Rollout, not under the name the Rollout gives for it. | `TestSetWeightForRolloutWithRouteFilter`, `TestSetWeightForVsvcWithMissingVrouter`, `TestSetWeightForVsvcWithVrouter` and 3 more | none | `TestAppMeshCanaryRollout`, `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-03-virtual-router-read-error-not-returned` | An error of reading the virtual router other than not-found, such as a virtual service that names no virtual router, is no error: the weight step succeeds and no weight is set. | `TestSetWeightVsvcWithVnodeProvider` | none | `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-04-router-written-without-the-new-weights` | The virtual router that is written is the one that was read, not the copy with the new weights: the weights of its routes never change. | `TestSetWeightForRolloutWithRouteFilter`, `TestSetWeightForVsvcWithVrouter`, `TestSetWeightWithUpdateVirtualRouterError` | `TestWeightsOfAVirtualRouter` | `TestAppMeshCanaryRollout`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-05-route-filter-inverted` | When the Rollout names routes of the virtual router, the weight is set in every route but those. | `TestSetWeightForRolloutWithRouteFilter` | `TestWeightsOfAVirtualRouter` | `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-06-unsupported-route-type-reported-at-the-wrong-field` | A route of a type that is not supported is reported under the wrong field: the error points at the weighted targets of a route type without a name, where it pointed at the route. | `TestSetWeightWithInvalidRoutes` | `TestWeightsOfAVirtualRouter` | none |
| `apm-07-hash-set-on-the-node-that-was-read` | The hash is written into the virtual node that was read and not into the copy that is returned: the virtual node that is written keeps the pod selector it had. | `TestUpdateHash`, `TestUpdateHashWhenGetCanaryVirtualNodeFails`, `TestUpdateHashWhenUpdateCanaryVirtualNodeFails` and 2 more | `TestVirtualNodeWithAHash` | `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterWritesTheHashesIntoItsVirtualNodes` |
| `apm-08-grpc-route-not-supported` | A gRPC route is taken as a route of a type that is not supported: a weight cannot be set on a virtual router that has one. | `TestSetWeightForVsvcWithVrouter` | `TestWeightsOfAVirtualRouter` | `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-09-virtual-service-looked-up-as-a-virtual-router` | The virtual service is looked for among the virtual routers: it is reported as missing, or a virtual router of its name is taken for it. | `TestSetWeightForRolloutWithRouteFilter`, `TestSetWeightForVsvcWithMissingVrouter`, `TestSetWeightForVsvcWithVrouter` and 4 more | none | `TestAppMeshCanaryRollout`, `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |
| `apm-10-virtual-node-read-without-a-namespace` | A virtual node is asked for without its namespace: it is not found, and the hashes of the ReplicaSets cannot be set. | `TestUpdateHash`, `TestUpdateHashWhenGetCanaryVirtualNodeFails`, `TestUpdateHashWhenUpdateCanaryVirtualNodeFails` and 2 more | none | `TestAppMeshCanaryRollout`, `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterWritesTheHashesIntoItsVirtualNodes` |
| `apm-11-router-name-and-namespace-swapped` | The virtual router of a virtual service is looked for with its name and its namespace the wrong way round: it is reported as missing. | `TestSetWeightForRolloutWithRouteFilter`, `TestSetWeightForVsvcWithVrouter`, `TestSetWeightWithInvalidRoutes` and 1 more | none | `TestAppMeshCanaryRollout`, `TestAppMeshRouterReturnsWhatTheAPIServerRefuses`, `TestAppMeshRouterSetsWeightsInItsVirtualRouter` |

### Ambassador

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `amb-01-mapping-error-logged-and-not-returned` | An error of a mapping is logged and not returned: SetWeight succeeds although a canary mapping could not be read, created or updated. | `TestReconciler_SetWeight` | none | `TestAmbassadorRouterRefusesABaseMappingItCannotUse`, `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |
| `amb-02-collected-errors-dropped-when-all-mappings-are-done` | The errors of the mappings are collected and dropped: SetWeight returns no error once every mapping has been handled. | `TestReconciler_SetWeight` | none | `TestAmbassadorRouterRefusesABaseMappingItCannotUse`, `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |
| `amb-03-canary-mapping-built-from-its-own-name` | A canary mapping that is not there is built from a mapping of its own name and not from the base mapping: that one is not found, and nothing is created. | `TestReconciler_SetWeight` | none | `TestAmbassadorRouterCreatesUpdatesAndDeletesItsCanaryMapping`, `TestAmbassadorRouterRefusesABaseMappingItCannotUse`, `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |
| `amb-04-canary-mapping-read-error-not-returned` | An error of reading the canary mapping other than not-found is no error: SetWeight succeeds and the weight is not set. | `TestReconciler_SetWeight` | none | `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |
| `amb-05-canary-mapping-sends-to-the-stable-service` | The canary mapping sends to the stable Service: the names of the two Services are given the wrong way round when it is built. | `TestReconciler_SetWeight` | none | `TestAmbassadorRouterCreatesUpdatesAndDeletesItsCanaryMapping`, `TestAmbassadorRouterRefusesABaseMappingItCannotUse`, `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |

### APISIX

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `apx-01-weights-written-beside-the-spec` | The rules with the new weights are written beside the spec of the ApisixRoute and not into it: the weights in spec.http never change. | `TestSetWeight` | none | `TestAPISIXCanarySetHeaderStep`, `TestAPISIXCanaryStep`, `TestApisixRouterSetsWeightsInItsRoute` |
| `apx-02-rules-dropped-when-read-without-an-error` | A weight step empties the http rules of the ApisixRoute: rules that are read without an error are handled as a failed read, and the route is written back without them. | `TestSetWeight` | `TestWeightsOfAnApisixRoute` | `TestAPISIXCanarySetHeaderStep`, `TestAPISIXCanaryStep`, `TestApisixRouterSetsWeightsInItsRoute` |
| `apx-03-weight-set-in-the-rule-named-like-the-route` | When the Rollout names rules, the weight is set in the rule that is named like the ApisixRoute and not in the rules it names. | none | `TestWeightsOfAnApisixRoute` | `TestAPISIXCanarySetHeaderStep`, `TestAPISIXCanaryStep`, `TestApisixRouterSetsWeightsInItsRoute` |
| `apx-04-weight-written-into-the-other-backend` | A weight is written into the first backend that is not the one it is for: with a canary and a stable backend each gets the weight of the other. | `TestSetHeaderRoute`, `TestSetWeight` | `TestRulesOfAHeaderRoute`, `TestWeightsOfAnApisixRoute` | `TestAPISIXCanarySetHeaderStep`, `TestAPISIXCanaryStep`, `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` and 2 more |
| `apx-06-header-route-read-error-not-returned` | A header-route step whose ApisixRoute cannot be read is no error: nothing is written and the step succeeds. | `TestSetHeaderRoute` | none | `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute`, `TestApisixRouterReturnsWhatTheAPIServerRefuses` |
| `apx-07-new-header-route-is-a-plain-copy` | A new header route is created as a plain copy of the Rollout's ApisixRoute: its rules have no header match, and both backends with the weights they had. | `TestSetHeaderRoute` | `TestRulesOfAHeaderRoute` | `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` |
| `apx-08-new-header-route-keeps-the-resource-version` | A new header route keeps the resourceVersion of the route it is copied from, which the API server refuses in an object that is to be created. | none | `TestHeaderRouteMadeFromTheRouteOfTheRollout` | `TestAPISIXCanarySetHeaderStep`, `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute`, `TestApisixRouterReturnsWhatTheAPIServerRefuses` |
| `apx-09-stable-backend-stays-in-the-header-route` | The stable backend is not taken out of a header route: the list of backends that is written is the whole one. | none | `TestRulesOfAHeaderRoute` | `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` |
| `apx-10-header-route-priority-one-below` | A new header route gets a priority one below that of the Rollout's rule and not one above: APISIX takes the plain rule first, and the header route gets no requests. | `TestSetHeaderRoute` | `TestRulesOfAHeaderRoute` | `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` |
| `apx-11-prefix-match-not-anchored` | A header match by prefix is not anchored at the start of the value: a header that has the prefix anywhere in it matches too. | `TestSetHeaderRoute` | `TestRulesOfAHeaderRoute` | `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` |
| `apx-12-removal-ends-at-the-first-route-that-is-there` | Removing the managed routes ends at the first one that is there, with nothing deleted, and for one that is not there or cannot be read the removal goes on to the owner check of an object it never got. | `TestRemoveManagedRoutes`, `TestSetHeaderRoute` | none | `TestAPISIXCanarySetHeaderStep`, `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute`, `TestApisixRouterReturnsWhatTheAPIServerRefuses` |

### Traefik

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `trf-01-reconciler-built-without-a-recorder` | A router made by NewReconciler has no event recorder: when the TraefikService cannot be updated, sending the warning event panics where the error was returned. | `TestSetWeight` | none | `TestTraefikRouterReturnsWhatTheAPIServerRefuses` |
| `trf-02-error-of-setting-the-weights-dropped` | An error of setting the weights is dropped: a TraefikService without the entry of the canary or the stable Service is written back as it is, and the step succeeds. | `TestSetWeight` | none | `TestTraefikRouterSetsWeightsInItsTraefikService` |
| `trf-03-stable-entry-check-looks-at-the-canary-entry` | A TraefikService without an entry for the stable Service is not reported: the check looks at the canary entry a second time, and writing the stable weight panics. | `TestSetWeight` | `TestWeightsOfATraefikService` | none |
