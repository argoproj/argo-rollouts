# The SMI, App Mesh, Ambassador, APISIX and Traefik traffic routers: decisions in unit tests without a client, reads and writes on a cluster

`rollout/trafficrouting/smi`, `appmesh`, `ambassador`, `apisix` and `traefik`
are the last router packages of the fifth step of the test migration. This
page says what changed for them, what shows that nothing was lost, and what
the work found. The two packages of the plugin router, `plugin/client` and
`plugin/rpc`, are not on it: their 17 tests never used a fake of Kubernetes
and stay as they are.

## What changed

| Package | Unit tests before | Go | Stay | New | Unit tests now |
|---|---|---|---|---|---|
| `smi` | 10, on the fake clientset of the SMI SDK | 6 | 4 | 3 | 7 |
| `appmesh` | 15, on the fake dynamic client | 13 | 2 | 4 | 6 |
| `ambassador` | 5, on a client written in the test | 1, with 13 subtests | 4 | 6 | 10 |
| `apisix` | 11, on a hand-written mock of the dynamic client | 4 | 7 | 4 | 11 |
| `traefik` | 8, on a hand-written mock of the dynamic client | 2 | 6 | 2 | 8 |
| all five | 49 | 26 | 23 | 19 | 42 |

The 23 that stay called nothing on the client they built, or were handed one
they never used. 17 of them lost the lines that built it and nothing else
(`test/migration-reports/rollout/body-exceptions.yaml`); the other 6 are as
upstream has them. The 19 new tests are tables in `<package>_logic_test.go`
that call a function with values. `go test` of the five packages takes a
quarter of a second where it took nine: five of those seconds were one test of
the Ambassador router, which waits five seconds for real.

| | |
|---|---|
| Production code | In four packages the part of a method that works out what to write became a function of its own, which the tables call: the TrafficSplit a Rollout wants and the patch for one that exists (`smi`), the virtual router with a weight set and the virtual node with a hash (`appmesh`), the header route made from the route of the Rollout (`apisix`), the weights of a TraefikService (`traefik`). The Ambassador router is untouched. Nothing a router does changed: the old tests passed after each extraction, and the independent review found no difference. One thing is new: the configuration of the SMI router can name the version of the SMI API. The controller names none, and the router then asks the setting of the process as before |
| Component tests | 15, in `test/e2e/{smi,appmesh,ambassador,apisix,traefik}_router_test.go`: the test builds the router as the Rollout controller does and calls it against real objects in its own namespace. They are about what only a cluster shows: which object is read, what the API server makes of a write, an object that is not there, a write that is refused, and that nothing is sent when nothing should be |
| The cluster of the tests | Got the kinds these routers work with: the three of App Mesh, the Ambassador Mapping, the TraefikService, and the TrafficSplit at v1alpha1, v1alpha2 and v1alpha3 next to v1alpha4 (`test/e2e/crds/`). With them three tests of the suite that upstream has and that skipped in every CI run now run: `TestSMIIngressCanaryStep`, `TestSMIExperimentStep` and `TestAppMeshCanaryRollout`. All three passed as they are |
| Harness | Clients for the SMI API, as the test and as another user; clients that keep the writes they sent, also as another user, so that a refusal by the API server is in the list; `ServesResource`, by which a component test skips on a cluster that lacks its kind |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 66 rows for 66 tests (the 49 and the 17 of the plugin router); the tests the rows name exist. None is dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed without a reason | 17 bodies differ from upstream, each with its reason; the others are identical | `bodydiff -dir rollout` in CI |
| The new tables catch mistakes in what they are about | 294 one-line mistakes written against them while they were made: all caught | the commits of the tables |
| Seeded bugs drawn at random from the code the old tests execute | 37 patches. The tests that go catch 32; the unit tests that remain catch 12 of those and the other 20 are caught on a cluster. Of the 5 the old tests miss, 3 are caught by a unit test that remains and 2 on a cluster. None is caught by nothing | `small-routers-seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The 26 tests execute 388 blocks of the five packages (644 statements). The unit tests that remain do not execute 162 of them, the cluster suite does not execute 17, and both together execute them all | `small-routers-coverage-gap-after.txt` |
| Independent review | A separate agent read the 26 tests that go against what their rows name: 19 equivalent, 6 partial, 1 with nothing to cover. The partial ones were two gaps. Nothing ran the SMI router at v1alpha2 and v1alpha3 any more: closed by a component test for those versions. Nothing asserted that the App Mesh router hands on the error of a malformed virtual router: closed by an assertion in its table. It found no change of behaviour in the extractions and no fake in a test that stays | `small-routers-behaviour-analysis.md` |
| The new cluster tests, repeated | Three passes each, by name, reruns off, on four Kubernetes versions: the 14 component tests of the first round and the five scenarios of these routers pass every time (fork run 46435303390), and so do the six SMI tests with the one for the other versions (46445173883) | fork runs |
| The whole suite | 322 tests pass on four Kubernetes versions, at `7e3791be`, and none needed a second attempt. The step took 656 s on 1.37, 582 s on 1.36, 783 s on 1.35 and 530 s on 1.34, where the controller runs as a process of its own | fork run 46451197050 |

Statements of the packages that are executed:

| Tests | SMI | App Mesh | Ambassador | APISIX | Traefik |
|---|---|---|---|---|---|
| Unit tests before the deletion | 121 of 127, 95.3% | 189 of 209, 90.4% | 118 of 129, 91.5% | 218 of 229, 95.2% | 67 of 70, 95.7% |
| Unit tests that remain | 63 of 127, 49.6% | 129 of 209, 61.7% | 50 of 129, 38.8% | 145 of 229, 63.3% | 50 of 70, 71.4% |
| The cluster suite, one run on Kubernetes 1.37 | 120 of 127, 94.5% | 170 of 209, 81.3% | 120 of 129, 93.0% | 196 of 229, 85.6% | 55 of 70, 78.6% |
| Both | 124 of 127, 97.6% | 193 of 209, 92.3% | 129 of 129, 100.0% | 218 of 229, 95.2% | 67 of 70, 95.7% |

In the baseline run of the e2e suite, before any of this, the cluster tests
executed no statement of the SMI, Ambassador and Traefik routers, and one of
the App Mesh router.

## What the unit tests no longer cover, and what does

The line is where it is for the other routers. A method of a router reads an
object, works out what it should be, and writes it. The unit tests call the
middle step with values. The read, the write and what is made of their
answers are asserted on a cluster, by tests that build the router and call
it: 20 of the 37 seeded bugs are mistakes of that kind, caught there and by
no unit test. The fakes and mocks that kept them in unit tests were second,
hand-written API servers, and they agreed with the real one less than it
seemed: the APISIX and Traefik mocks handed out one object that the code
then changed in place, so that the part of the old test that reads the
weights passed with the update taken out.

In numbers: of the 388 blocks the 26 tests execute, the unit tests that
remain leave 162, in the methods that read and write objects, and the
cluster suite executes every one of those. The other way round, the cluster
suite alone leaves 17 blocks of one statement each, error paths for objects
that no cluster test has (a virtual router with a malformed route, a
TraefikService without an entry), and the tables execute those.

## What is left of the mocks

`rollout/trafficrouting/traefik/mocks`, a hand-written mock of the dynamic
client that was compiled with the product, is deleted with the tests:
nothing imports it any more. `rollout/trafficrouting/apisix/mocks` stays for
now. One test outside these packages still uses it, in `utils/apisix`, which
is not part of this step.

## Behaviour of the routers that this work found

None is changed and none has a fix plan. Each is pinned by a row or a step
marked "What the code does", so a fix will have to change that test.

| Behaviour | Test |
|---|---|
| App Mesh: the annotation that names the Rollout as the manager of a virtual node is set on a copy of the annotations and never written | `TestVirtualNodeWithAHash`, `TestAppMeshRouterWritesTheHashesIntoItsVirtualNodes` |
| App Mesh: a virtual service whose reference to its virtual router has no name is a panic | `TestVirtualRouterOfAVirtualService` |
| App Mesh: a route the Rollout names that the virtual router does not have is no error, and no weight is set | `TestWeightsOfAVirtualRouter` |
| App Mesh: with the canary virtual node in another namespace only the weight of the stable target is changed | `TestWeightsOfAVirtualRouter` |
| SMI: a step weight plus the weights of an experiment above 100 give the stable backend a negative weight | `TestTrafficSplitARolloutWants` |
| SMI: a TrafficSplit that could not be created is recorded as an event of type Normal | `TestSMIRouterReturnsWhatTheAPIServerRefuses` |
| Ambassador: at weight 0 a delete of the canary mapping that is refused is no error for the step | `TestAmbassadorRouterReturnsWhatTheAPIServerRefuses` |
| Ambassador: the name of the stable Service is replaced wherever it occurs in the service of the base mapping, inside another name too | `TestCanaryMappingOfABaseMapping` |
| Ambassador: a weight with a fraction, or one written as a string, reads as 0 | `TestWeightOfAMapping` |
| Ambassador: the router waits five seconds inside the pass before it deletes the canary mapping at weight 0 | `TestAmbassadorRouterCreatesUpdatesAndDeletesItsCanaryMapping` |
| APISIX: a header-route step with an empty list of matches creates a route that the API server refuses with 422 | `TestRulesOfAHeaderRoute`, `TestApisixRouterMakesChangesAndRemovesItsHeaderRoute` |
| APISIX: the header route is a copy of the whole route of the Rollout, with its finalizers, managed fields, last-applied annotation and status; rules that are not the Rollout's are in it a second time | `TestHeaderRouteMadeFromTheRouteOfTheRollout`, `TestRulesOfAHeaderRoute` |

Read from the code by the agent that wrote the seeded bugs, and not tested:
the SMI router panics on an error of working out a patch where it could
return it; the canary mapping of the Ambassador router has no owner
reference to its Rollout, and when the base mapping does not send to the
stable Service it sends where the base mapping does; an APISIX Rollout that
names an empty list of rules touches none and the step succeeds.

Two old tests depend on what another test leaves behind, and are as upstream
has them: `TestSetMirrorRoute` of the APISIX package fails when it is run
alone (it goes with the deletion), and `TestGetMappingGVR` of the Ambassador
package fails when the package is run twice in one process (it stays).

## Files

| File | What |
|---|---|
| `survey-small-routers.md` | The 66 tests, one row each, and what looked like a defect, before anything was written. By a separate agent |
| `small-routers-seeded-bugs.md` | The 37 sampled patches against the tests that go, the unit tests that remain and the cluster |
| `small-routers-coverage-gap-after.txt` | The blocks the deleted tests execute and nothing else does |
| `small-routers-behaviour-analysis.md` | The independent review, with the resolution of every point |
