<!--
Written by a separate agent, from the tests and the code at `29c30c96`,
before any replacement was written. It is one of five surveys for the
fifth step of the test migration, this one of the unit tests of the SMI, App Mesh, Ambassador, APISIX and Traefik routers and of the traffic-router plugin (66 tests);
the others are `test/migration-reports/trafficrouting/survey-istio.md`, `test/migration-reports/trafficrouting/survey-alb-nginx.md`, `test/migration-reports/rollout/survey-fixture-tests.md`, `test/migration-reports/kubectl-plugin/survey.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: unit tests of the traffic routers SMI, App Mesh, Ambassador, APISIX, Traefik and of the traffic-router plugin, agent c

Facts and a suggestion per test, from the tests and the code at `29c30c96`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `c-work` is clean again (`git status --short` prints nothing).

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test -v -count=1` of the seven packages (66 top-level tests, 111 subtests, all pass: smi 2.1 s, appmesh 2.1 s, ambassador 5.8 s, apisix 0.2 s, traefik 0.1 s, plugin/client 8.3 s, plugin/rpc 0.1 s), or in what `percover` recorded, each test run on its own:
  - smi: 10 tests, 74 blocks (115 statements) of `smi` + `utils/smi`.
  - appmesh: 15 tests, 103 blocks (168) of `appmesh` + `utils/appmesh`.
  - ambassador: 5 tests, 66 blocks (118).
  - apisix: 10 of 11 tests, 132 blocks (206) of `apisix` + `utils/apisix`. `TestSetMirrorRoute` does not pass on its own (C1); `percover` stops at a test that leaves no profile, so it was run with `-run` for the other ten.
  - traefik: 8 tests, 39 blocks (63).
  - plugin/client: 14 tests, 39 blocks (69) of `plugin`, `plugin/client`, `plugin/rpc`, `utils/plugin`, `utils/plugin/types`, `utils/config`.
  - plugin/rpc: 3 tests, 57 blocks (100).
  - "Only this test" means: of the tests of that package, only this one executes the block.
- **[probe]**: seen in a throwaway test or change in my worktree, removed again. Only the logs are kept.
  - P-S1: what `smi.SetWeight` sends per API version (created object, patch, events).
  - P-A1: App Mesh: a router with two routes, `UpdateHash` twice, the event of a missing virtual service, a router reference without a name.
  - P-M1: Ambassador: what `buildCanaryMapping`, `buildCanaryMappingName`, `formatErrors` and `GetMappingWeight` return.
  - P-X1, P-T1: the `Update` call removed from `SetWeight` in `apisix.go` and in `traefik.go`, then the `TestSetWeight` of each.
  - P-X2: APISIX: the route `SetHeaderRoute` creates from a base route with two rules, an empty match list, `RemoveManagedRoutes` on a route that is not the Rollout's.
  - P-N1: the error texts of the plugin client's "not configured" paths.
  - P-D1: how a JSON answer arrives in an `Unstructured` (integers as `int64`, `1.5` as `float64`, `null` kept as nil).
- **[gap]**: a unit test executes the block and the e2e profile `runs/full-final-2/coverage/e2e-1.37.cover.txt` does not. Every block a unit test executes has an entry in that profile, so the coordinates match.

**What the e2e profile has of these packages** [ran: `cover_pct.py`].

| Files | Statements covered / total |
|---|---|
| `rollout/trafficrouting/smi/` | 0 / 121 |
| `rollout/trafficrouting/appmesh/` | 1 / 195 (`NewResourceClient`, called by the controller's reference lookup for every Rollout) |
| `rollout/trafficrouting/ambassador/` | 0 / 129 |
| `rollout/trafficrouting/apisix/` | 162 / 227 |
| `rollout/trafficrouting/traefik/` | 0 / 69 |
| `rollout/trafficrouting/plugin/plugin.go` | 0 / 29 |
| `rollout/trafficrouting/plugin/client/` | 0 / 49 |
| `rollout/trafficrouting/plugin/rpc/` | 5 / 96 (the `init` that registers the gob types) |
| `utils/apisix/` | 9 / 10; `utils/appmesh/` 4 / 7; `utils/smi/` not in the profile |

So for SMI, Ambassador and Traefik every block a unit test executes is [gap], and for App Mesh all but that one. The rows say [gap] only for APISIX, where it distinguishes.

**Files I left behind**, all under `<scratch>/phase5-survey/c-out/`:
- `survey.md` (this text)
- `percover/{smi,appmesh,ambassador,apisix,traefik,plugin-client,plugin-rpc}.json`, `percover/percover.log`
- `tools/cov.py` (per test: functions, only-this-test blocks, gap), `tools/unexec.py` (blocks no unit test executes), `tools/tests.py` (line, body lines, subtests)
- `mytests-run.log`, `run-<package>.log`, `mytests.txt`
- `probe/P-*.log`

**Abbreviations.**
- e2e files: `smi` = `test/e2e/smi_test.go`, `smii` = `smi_ingress_test.go`, `am` = `appmesh_test.go`, `a6` = `apisix_test.go`.
- `tr.go` = `rollout/trafficrouting.go`; `val.go` = `pkg/apis/rollouts/validation/validation.go`; `valref.go` = `validation_references.go` next to it.
- Line numbers without a file are of the production file of the package the row is in (`smi.go`, `appmesh.go`, `ambassador.go`, `apisix.go`, `traefik.go`, `client.go`, `rpc.go`).

**Columns.** How: R = return value or field, A = list of API calls ("absence" when the point is that there is none), P = content of a patch or of a created/updated object, E = an event, L = a log line, none. Body lines = from the `func` line to its closing brace; subtests = `=== RUN` lines below the test [ran: counted by script].

## Numbers

| File | Top-level tests | Subtests [ran] | Stands on |
|---|---|---|---|
| `smi/smi_test.go` | 10 | 17 | the SMI SDK's fake clientset (10), `record.NewFakeEventRecorder` (10), a reactor (1) |
| `appmesh/appmesh_test.go` | 15 | 22 | the dynamic fake through `testutil.NewFakeDynamicClient` (15), `record.NewFakeEventRecorder` (15), a reactor (3) |
| `ambassador/ambassador_test.go` | 5 | 26 (20 leaves) | a hand-written `fakeClient` and `record.NewFakeEventRecorder` (3), nothing (2) |
| `apisix/apisix_test.go` | 10 | 27 | `mocks.FakeClient` (7), nothing (3) |
| `apisix/rbac_test.go` | 1 | 3 | nothing: reads three manifests |
| `traefik/traefik_test.go` | 8 | 16 | `mocks.FakeDynamicClient` (1), `mocks.FakeClient` (6), nothing of Kubernetes (1) |
| `plugin/client/client_test.go` | 14 | 0 | no Kubernetes fake; go-plugin in the test process, or a plugin binary built by the test |
| `plugin/rpc/rpc_test.go` | 3 | 0 | no Kubernetes fake; go-plugin in the test process |
| Total | 66 | 111 | |

## 1. Facts about the set-up

### What all five routers have in common

1. **Construction** [read `tr.go:37-138`]. The controller builds one reconciler per router named in the Rollout, anew on every pass. None of them takes a lister or an informer; each reads its object with a live GET on every call.

   | Router | Constructor | Client it is given |
   |---|---|---|
   | SMI | `smi.NewReconciler(ReconcilerConfig{Rollout, Client, Recorder, ControllerKind}) (*Reconciler, error)` | `smiclientset.Interface` (`tr.go:76-88`) |
   | App Mesh | `appmesh.NewReconciler(ReconcilerConfig{Rollout, Client, Recorder}) *Reconciler` | `dynamic.Interface` (`tr.go:92-98`) |
   | Ambassador | `ambassador.NewReconciler(rollout, client, recorder)` | `ambassador.NewDynamicClient(dyn, namespace)`: the dynamic resource client of the mapping GVR (`tr.go:89-90`); `ClientInterface` is Get, Create, Update, Delete |
   | APISIX | `apisix.NewReconciler(&ReconcilerConfig{Rollout, Client, Recorder})` | `utils/apisix.NewDynamicClient(dyn, namespace)` (`tr.go:109`); `ClientInterface` is Get, Update, Create, Delete |
   | Traefik | `traefik.NewReconciler(&ReconcilerConfig{Rollout, Client, Recorder})` | `traefik.NewDynamicClient(dyn, namespace)` (`tr.go:100`); `ClientInterface` is Get, Update |
   | Plugin | `plugin.NewReconciler(&ReconcilerConfig{Rollout, PluginName, Client, Recorder}) (*Reconciler, error)` | `kubernetes.Interface`, stored and never used (`plugin.go:17-41`) |

   The recorder is `utils/record.EventRecorder` (`Eventf`, `Warnf`, `K8sRecorder`), the product's own interface. The five reconcilers call only `Eventf` and `Warnf`.
2. **How the controller calls them** [read `tr.go:161-345`], for each reconciler in turn:
   - `RemoveManagedRoutes` when the Rollout is fully promoted, aborted, has no available canary, or is being fully promoted (`:200, :217, :230, :244`);
   - `SetHeaderRoute` / `SetMirrorRoute` when the current step has one and the revision is above 1 (`:281, :286`);
   - then `UpdateHash` (`:306`), `SetWeight` (`:311`), `VerifyWeight` (`:324`).
   - An error of `SetWeight` gives a Warning event `TrafficRoutingError` with the error text and ends the pass (`:311-315`). An error of `UpdateHash`, `SetHeaderRoute`, `SetMirrorRoute` or `RemoveManagedRoutes` ends the pass without an event.
3. **Which steps reach which router** [read `val.go:344-365`]. A `setHeaderRoute` step is valid only with Istio, ALB, APISIX or a plugin; a `setMirrorRoute` step only with Istio or a plugin. A Rollout with such a step and only SMI, App Mesh, Ambassador or Traefik is InvalidSpec. With two routers in one Rollout every reconciler gets the call (`tr.go:177`), so the methods that return nil are reachable.
4. **The controller looks at App Mesh and Ambassador objects before the reconciler does** [read `rollout/controller.go:629-634, :723-779`, `valref.go:456-515`]. A missing virtual service or router, a router without routes, with a route that is not an object, without a supported route type, without `weightedTargets` or with a number of targets other than two, a missing mapping and a mapping with a weight all make the Rollout InvalidSpec. A virtual service that does not name a virtual router is a sync error. Through the controller the reconciler's own branches for these are reached only when the object changes between the two reads of one pass.
5. **API versions are process-wide** [read `utils/defaults/defaults.go:302-339`, `cmd/rollouts-controller/main.go:111-115`]: `SetSMIAPIVersion`, `SetAmbassadorAPIVersion`, `SetAppMeshCRDVersion`, `SetTraefikAPIGroup`, `SetTraefikVersion`. They are set from flags of the binary and are not in `controller.Options`, so the controller inside the e2e binary has the defaults, and a test that changes one changes it for the controller and for every test running at the same time.
6. **No test in these files reads an event** [ran: `grep 'Events()'` finds nothing]. SMI, App Mesh and Ambassador tests pass `record.NewFakeEventRecorder()`, a real recorder on `k8sfake.NewSimpleClientset()` (`utils/record/record.go:173-213`); Phase 4 replaced it by a hand-written list (`rollout/status_logic_test.go:38-52`). APISIX and Traefik tests pass `mocks.FakeRecorder`, whose methods do nothing, or nil.
7. **The mocks and fakes do not check what a real API would** [read]: the group, version, resource and namespace asked for, and for `mocks.FakeClient` of Traefik also the name.

### The e2e harness, as far as these files need it [read]

- A `Fault` reaches the controller's dynamic and SMI clients too: all clients are built from the one wrapped config (`controller/options.go:166-192`, `test/fixtures/controller.go:128-129`). The routers read with live GETs, so `Fault{Verb: "get", …}` reaches their reads.
- `ControllerWrites()` has verb, group, resource, name, status, time and whether the answer was injected (`test/fixtures/apicalls.go:20-39`). `GetRolloutEventReasons` / `ExpectRolloutEventsContains` read the Rollout's events.
- `ApplyManifestsOfAnotherInstance` (`test/fixtures/common.go:554-565`) creates a Rollout the controller of the tests does not reconcile. It is how a test can have a real Rollout, with a UID, that nothing acts on.
- The test's own clients (`kubeClient`, `dynamicClient`, `rolloutClient`, `smiClient`) are unexported fields of `fixtures.Common` and have no accessor [ran: grep]. A fault cannot be put on them.
- The controller has informers for the Istio objects only (`controller/options.go:244`); it does not watch any object of the five routers.
- `SMIEnabled`, `AppMeshEnabled`, `ApisixEnabled` come from one LIST each (`test/fixtures/shared.go:88-90`): TrafficSplits at `v1alpha1`, App Mesh virtual services, ApisixRoutes. `utils/smi.DoesSMIExist`, `utils/appmesh.DoesAppMeshExist` and `utils/apisix.DoesApisixExist` have no other caller [ran: grep].
- CRDs are installed by `kubectl apply -f test/e2e/crds` (`.github/workflows/testing.yaml:309`): a file added there is installed.

### SMI

- **Fake**: `github.com/servicemeshinterface/smi-sdk-go/.../clientset/versioned/fake`, a generated fake clientset with an object tracker, in all 10 tests. `TestReconcileGetTrafficSplitError` empties the reaction chain and adds a reactor that answers every `get trafficsplits` with ServerTimeout (`smi_test.go:366-369`).
- **What the code does** [read `smi.go:187-219`]: GET the TrafficSplit (name from the Rollout, else the Rollout's name); NotFound → create, with event `TrafficSplitCreated` or `TrafficSplitNotCreated`; another error → returned; not controlled by the Rollout → `Rollout does not own TrafficSplit …`; else a JSON merge patch of `spec`, only when something differs.
- **On the wire** [probe P-S1]: at `v1alpha1` the weights are strings (`"weight":"10"`, a `resource.Quantity`), at `v1alpha2` and `v1alpha3` numbers. The patch is `application/merge-patch+json` and replaces `spec.backends` whole. A third call with the same weight makes a GET and nothing else.
- **Every test passes `ControllerKind: schema.GroupVersionKind{}`** and a Rollout without UID. The owner reference created and seeded is `{"apiVersion":"","kind":"","name":"rollout","uid":""}` [probe P-S1]. The API server refuses that for a custom resource: version, kind and uid must not be empty [read `k8s.io/apimachinery@v0.34.5/pkg/api/validation/objectmeta.go:69-89`, used for custom resources at `k8s.io/apiextensions-apiserver@v0.34.5/pkg/registry/customresource/validator.go:53`]. The controller passes `argoproj.io/v1alpha1, Kind=Rollout`.
- **The `v1alpha2` and `v1alpha3` subtests set the process default** and restore it with `defer`; they are not parallel.
- **Existing e2e**: `TestSMIExperimentStep` (smi:25) and `TestSMIIngressCanaryStep` (smii:25). Both skip in CI (`test/e2e/expected-skips.txt`, "skipped by accident"): the CRD in CI does not serve `v1alpha1`.
- SMI is archived by the CNCF; the docs say so (`docs/features/traffic-management/smi.md:6-7`).

### App Mesh

- **Fake**: `testutil.NewFakeDynamicClient` (`test/util/util.go:39-60`), the dynamic fake with list kinds registered for Istio, argoproj and TargetGroupBinding resources, none for App Mesh; the tests only GET and UPDATE. Three tests prepend a reactor that fails `update virtualrouters`, or `update virtualnodes` for the node whose new hash label has a given value (`appmesh_test.go:199, :593, :626`).
- **What the code does** [read `appmesh.go:68-137, :153-314`, `resource_client.go`]:
  - `SetWeight`: GET the virtual service; read `spec.provider.virtualRouter.virtualRouterRef`; GET the router (in the reference's namespace, else the Rollout's); in every route, or only those named in the Rollout, set the weight of the two targets that name the Rollout's virtual nodes in the Rollout's namespace; UPDATE the router only when a weight changed.
  - `UpdateHash`: stable node first, then canary: GET, set `spec.podSelector.matchLabels["rollouts-pod-template-hash"]`, UPDATE, every time. An empty stable hash becomes `stable-hash`; an empty canary hash, or one equal to the stable hash, becomes `canary-hash`.
  - Missing objects give Warning events `VirtualServiceNotFound`, `VirtualRouterNotFound`, `VirtualNodeNotFound` and the errors `Virtual-service is missing` and so on.
- **Existing e2e**: `TestAppMeshCanaryRollout` (am:31), skipped in CI for lack of the CRDs. Its manifest also creates a cluster-scoped `Mesh` named `appmesh-canary-rollout`, which the product never reads, and uses the image `argoproj/rollouts-demo:blue` with `imagePullPolicy: Always`.

### Ambassador

- **Mock**: `fakeClient` in the test file (`ambassador_test.go:96-200`), a hand-written implementation of `ambassador.ClientInterface`, which is a subset of the dynamic client's `ResourceInterface`: a mock of a Kubernetes client. It answers by position: the n-th `Get` returns the n-th of `getReturns`, or the first when there are fewer; it records names and objects. With no returns set it answers `nil, nil`.
- The tests are in package `ambassador_test` and build `&ambassador.Reconciler{…}` as a literal. `NewReconciler` and `NewDynamicClient` are executed by no test [ran].
- **What the code does** [read `ambassador.go:81-228`]: a Normal event `CanaryMappingWeightUpdate` on every call; then per mapping, in goroutines: GET `<mapping>-canary`; NotFound and weight 0 → nothing; NotFound → GET the base mapping, refuse one with a weight, CREATE a copy with the service name swapped and the weight set; found → UPDATE the weight, and when the weight is 0 also `time.Sleep(5 * time.Second)` and DELETE. Errors of all mappings are joined.
- No e2e test exists.

### APISIX: what `mocks` is

- `rollout/trafficrouting/apisix/mocks` is a package of the product tree, not a test file [ran: `go list` shows it under GoFiles]. It has:
  - `FakeClient`: a hand-written implementation of the dynamic client's `NamespaceableResourceInterface` (Create, Get, Update, UpdateStatus, Delete, DeleteCollection, List, Watch, Patch, Namespace, Apply, ApplyStatus). **It is a mock of the Kubernetes dynamic client, not of an APISIX API.** The product never talks to APISIX itself; it reads and writes `ApisixRoute` objects through the API server.
  - `FakeDynamicClient`: `dynamic.Interface` whose `Resource` returns a `FakeClient`.
  - `FakeRecorder`: `utils/record.EventRecorder` whose methods do nothing.
  - four package variables holding the objects `Get` returns.
- **How `FakeClient` answers** [read `mocks/apisix.go:60-110`]: by name and by flags. `Get("mocks-apisix-route")` returns an error, the route without `spec`, or the route. `Get("set-header")` returns NotFound, an error with an empty text, a route without owner, or the route owned by the Rollout. Any other name gives `nil, nil`. `Create`, `Update` and `Delete` remember the last object or name, or fail by flag.
- **`Get` returns the package variable itself, not a copy.** `SetWeight` changes that object in place, and `TestSetWeight/SetWeight` reads the weights back from the variable (`apisix_test.go:163`), not from what `Update` was given.
- Users of the package: `apisix_test.go`, `utils/apisix/apisix_test.go` (not in my list: `TestNewDynamicClient`, `TestDoesApisixExist`) and `rollout/trafficrouting_test.go:745` (`dynamicclientset: &apisixMocks.FakeDynamicClient{}`) [ran: grep].
- **Existing e2e**, both run in CI (26 s and 54 s in `hack/testmigration/baseline/e2e-results-k8s1.37.xml`):
  - `TestAPISIXCanaryStep` (a6:36): the stored route's backends are 100/0, then 95/5, 50/50, and 100/0 after promotion (a6:46-71).
  - `TestAPISIXCanarySetHeaderStep` (a6:76): at the step with `setHeaderRoute` a route `set-header` exists with exactly one expression `Equal`, `Header trace`, `debug` (a6:158-198); later the weights as above.

### Traefik: what `mocks` is

- `rollout/trafficrouting/traefik/mocks` is the same construction: `FakeClient` (the dynamic client's resource interface, by hand), `FakeDynamicClient`, `FakeRecorder`, two package variables, and `FakeService`, a struct with one int that fakes nothing. **Also a mock of the Kubernetes dynamic client.** The product reads and writes `TraefikService` objects through the API server.
- `FakeClient.Get` ignores the name: it returns an error, the object without `spec`, or the object, by flag; `Update` fails by flag; nothing is remembered (`mocks/traefik.go:54-69`).
- Users: `traefik_test.go` and `rollout/trafficrouting_test.go:721`.
- The fixtures have `apiVersion: mocks.traefik.io/v1alpha1`, a group the product does not use.
- No e2e test exists.

### Plugin: what the tests need

- **No Kubernetes fake is involved in any of the 17 tests** [read; ran]. `utils/config.InitializeConfig`, the only place a Kubernetes client would come in, is never called: of `utils/config` only `GetConfig` is executed, and it returns "config not initialized" [ran: percover; probe P-N1].
- **`plugin/rpc` (3 tests)**: `goPlugin.Serve` in a goroutine with `ServeTestConfig`, and a client that reattaches. On Linux that is a Unix socket in the temporary directory [read `hashicorp/go-plugin@v1.8.0/server.go:528-610`]; there is no child process and no network. The plugin served is `testRpcPlugin`, which lives in `rpc_test_implementation.go`, a file that is not a test file and is compiled into the product [ran: `go list` GoFiles].
- **`plugin/client` (14 tests)**:
  - 8 use the same in-process server (`setupTestPlugin`, or the same code inline) and write the client into the package's singleton by hand.
  - 5 build `testdata/main.go` with `go build` into `t.TempDir()` and let the code start it as a child process (`TestStartPlugin_FullInitFlow`, `_InitPluginHasError`, `_DispenseError`, `_PingFailureInIfBranch`, `_TypeAssertionFailure`); 1 builds a `main` that is no plugin (`_GetPluginClientError`). They need the `go` tool at test time and take 1.5 s each, 0.1 s for the last [ran].
  - 2 need nothing (`TestGetTrafficPlugin_NotConfigured`, and `TestStartPlugin_ReinitializeWhenRpcClientNil` apart from the server).
  - They replace package variables: `getPluginInfo` (made a variable "to allow test overrides", `client.go:36-37`), `pluginMap`, `testBeforePing` (a hook that exists only for tests, `client.go:39-41, :108-110`), and reset `pluginClients`, `once`, `mutex`. They cannot run in parallel.
- `plugin.go`, the reconciler that wraps the RPC client and its errors, has no test and is not in the e2e profile [ran].
- There is no e2e test of a traffic-router plugin. `test/e2e/step_plugin_test.go` is about step plugins.

### CRDs a cluster test would need

Group, kind and versions are what the code asks for [read]; "in CI" is `test/e2e/crds/` [read].

| Router | Group, version | Kinds (resource), all namespaced | Verbs | Fields read → written | In CI today | To add |
|---|---|---|---|---|---|---|
| SMI | `split.smi-spec.io`; `v1alpha1` by default, `v1alpha2` or `v1alpha3` by `--traffic-split-api-version` | TrafficSplit (`trafficsplits`) | get, create, patch (merge) | `metadata.ownerReferences`; `spec.service`, `spec.backends[].service`, `.weight` (string at v1alpha1, number at v1alpha2/3) | `split.yaml`, 146 lines: `v1alpha4` served and stored; `v1alpha3`, `v1alpha2` present with `served: false`; **no `v1alpha1`**; `weight: type: number` | Serve `v1alpha1` with a weight that may be a string, and `v1alpha2`/`v1alpha3` if those rows go to a cluster. The file as it was before `b1a1e155` (2023-03) did: 265 lines, four served versions, `x-kubernetes-int-or-string` at `v1alpha1` [read: `git show b1a1e155^:test/e2e/crds/split.yaml`]. Or one more version entry (the file's `v1alpha2` entry is 34 lines) and two `served: true` |
| App Mesh | `appmesh.k8s.aws`; `v1beta2` by default (`--appmesh-crd-version`) | VirtualService (`virtualservices`); VirtualRouter (`virtualrouters`); VirtualNode (`virtualnodes`) | get; get, update; get, update | `spec.provider.virtualRouter.virtualRouterRef.{name,namespace}`; `spec.routes[].name`, `.{httpRoute,tcpRoute,http2Route,grpcRoute}.action.weightedTargets[].{virtualNodeRef.name,.namespace,weight}`; `spec.podSelector.matchLabels` | none | Three CRDs; a fourth, cluster-scoped `Mesh`, only because the existing e2e manifest has one |
| Ambassador | `getambassador.io/v2` by default (`--ambassador-api-version`); `x.getambassador.io/…` selects another resource | Mapping (`mappings`); AmbassadorMapping (`ambassadormappings`) | get, create, update, delete | `spec.weight`, `spec.service`; creates `<name>-canary` as a copy | none | One CRD; a second only for the `v3alpha1` row, which also needs the process default changed |
| Traefik | `traefik.io` (`--traefik-api-group`), `v1alpha1` (`--traefik-api-version`) | TraefikService (`traefikservices`) | get, update | `spec.weighted.services[].name` → `.weight` | none | One CRD |
| APISIX | `apisix.apache.org/v2`, fixed | ApisixRoute (`apisixroutes`) | get, update, create, delete | `spec.http[].name`, `.backends[].serviceName` → `.weight`, `.priority`, `.match.exprs`, `metadata.ownerReferences` | `apisix.yaml`, 615 lines, upstream schema, serves `v2beta3` and `v2` | nothing |

How large:
- Nothing in CI acts on these objects, so a CRD that only stores them is enough to run the code: 20 lines each when written by hand with `x-kubernetes-preserve-unknown-fields: true` (group, names, one version). Such a CRD validates nothing.
- The upstream CRDs of App Mesh, Ambassador (Emissary) and Traefik are not on this machine and I had no network, so their sizes and what they would refuse are not determined (section 7).
- What the APISIX schema in CI would refuse of the unit-test objects [read `test/e2e/crds/apisix.yaml:339-492`]: a route whose `name` is not a string, `backends` that is not a list, a backend without `serviceName` or `servicePort`, `exprs` with no item. `spec` itself is not required, so a route with metadata only would be stored, by reading.

## 2. One row per test

### `rollout/trafficrouting/smi/smi_test.go` (10)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| S1 | :51 TestType (12) | `Type()` is "SMI". | R | nothing; the fake clientset is built and never called | Type (:182-184 only this test) | no | PURE once the unused fake is dropped (nil client), G-NOOP. Or DROP: a constant |
| S2 | :64 TestUnsupportedTrafficSplitApiVersionError (13) | With an API version the code does not know, `NewReconciler` returns "Unsupported TrafficSplit API version \`does-not-exist\`". | R | the process default; the fake is never called | NewReconciler (:170-172 only this test) | no | PURE once the unused fake is dropped |
| S3 | :78 TestReconcileCreateNewTrafficSplit (97; 3) | When there is no TrafficSplit, one is created: named after the Rollout when no name is given, with the stable Service as root when none is given, canary backend at the weight and stable at the rest, owned by the Rollout. v1alpha2 and v1alpha3 compare with what `trafficSplitV1Alpha2/3` return (C8). | A, P | an owner reference the API server would refuse (set-up facts); the process default for two subtests | SetWeight, generateTrafficSplits, objectMeta, trafficSplitV1Alpha1/2/3; :190-192 and :228-230 only this test (the two defaults) | no. Skipped: TestSMIIngressCanaryStep (smii:42-44) and TestSMIExperimentStep (smi:36-42) read a split by the name given in the Rollout with 2 backends, canary 0 and stable 100; neither has the default name, `spec.service` or the owner | PURE G-SMI1 (the functions exist) for the content; the create itself COMPONENT CP-SMI1 |
| S4 | :176 TestReconcilePatchExistingTrafficSplit (102; 3) | An existing TrafficSplit of the Rollout at 10 is patched so that both backends are at 50. | A, P | the seeded object has the owner reference of S3 | the three `patchTrafficSplit` closures; :92-93, :128-129, :164-165 only this test (the Patch calls) | no. Skipped: smii:67-79 (5/95), smii:98-110 (50/50), smii:134-137 (0/100), at v1alpha1 | PURE after extraction G-SMI2; the patch against the API COMPONENT CP-SMI1 |
| S5 | :279 …PatchExistingTrafficSplitNoChange (75; 3) | With the weight unchanged the code logs "Traffic Split \`x\` was not modified". That no patch is sent is not asserted (C9). | L | a log buffer | :88-91, :124-127, :160-163 only this test | no | PURE after extraction G-SMI2 (`modified == false`); CP-SMI1 shows the object untouched |
| S6 | :355 TestReconcileGetTrafficSplitError (19) | A GET that fails with ServerTimeout makes `SetWeight` return that error. | R | injected error on `get trafficsplits` | SetWeight (:209-211 only this test) | no | SCENARIO SC-SMI1 (a fault; shows that a failed read is not taken for absence). Else DROP: `return err` |
| S7 | :375 …RolloutDoesNotOwnTrafficSplitError (59; 3) | A TrafficSplit without owner is not touched: `SetWeight` returns "Rollout does not own TrafficSplit \`traffic-split-name\`". That nothing is written is not asserted. | R | nothing: such an object can be created. The process default for two subtests | SetWeight (:215-217 only this test) | no | COMPONENT CP-SMI1. A scenario (the split created before the Rollout) is the alternative; the direct call is shorter and returns the error text |
| S8 | :435 TestCreateTrafficSplitForMultipleBackends (144; 3) | With two extra destinations of 5 each and a canary weight of 10, the backends are canary 10, the two at 5, stable 80, in that order. | A, P | as S3 | trafficSplitV1Alpha1/2/3 (:263-271, :294-302, :325-333 only this test) | no. Skipped: smi:58-69 has three backends 5/5/90 after a patch, at v1alpha1 | PURE G-SMI1 (the functions exist) |
| S9 | :580 TestReconcileSetHeaderRoute (30; 1) | `SetHeaderRoute` and `RemoveManagedRoutes` return nil and make no API call. | R, A (absence) | nothing | SetHeaderRoute (:221-223 only this test), RemoveManagedRoutes | no | PURE once the unused fake is dropped, G-NOOP. Or DROP |
| S10 | :611 TestReconcileSetMirrorRoute (27; 1) | The same for `SetMirrorRoute`. | R, A (absence) | nothing | SetMirrorRoute (:355-357 only this test) | no | as S9 |

### `rollout/trafficrouting/appmesh/appmesh_test.go` (15)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| A1 | :59 TestSetWeightWithMissingVsvc (15) | Without the virtual service `SetWeight` returns "Virtual-service is missing" after one GET. The Warning event is not read. | R, A | nothing: the object is absent | SetWeight (:112-116 only this test) | no | COMPONENT CP-AM1. Through the controller the Rollout is InvalidSpec first (fact 4) |
| A2 | :75 TestSetWeightVsvcWithVnodeProvider (16) | A virtual service whose provider is a virtual node gives "Virtual-service is not associated with virtual-router"; no router is read. | R, A | nothing | :126, `resource_client.go:54-56` only this test | no | PURE after extraction G-AM1 (the reference is read from the object); a row of CP-AM1 as well |
| A3 | :92 TestSetWeightForVsvcWithMissingVrouter (16) | The router the virtual service names is absent: "Virtual-router is missing" after two GETs. | R, A | nothing | SetWeight (:122-125 only this test) | no | COMPONENT CP-AM1 |
| A4 | :109 TestSetWeightForVsvcWithVrouter (84; 8) | For an http, tcp, http2 and grpc route: weight 55 updates the router to canary 55 and stable 45; weight 0 on a router already at 0/100 makes no update. | A, P | nothing | reconcileVirtualRouter, reconcileRoute, toInt64, GetRouteRule; no block of its own | no. Skipped: TestAppMeshCanaryRollout (am:43-55) reads the http route's two weights before the update and at the first step | PURE after extraction G-AM1; one row of CP-AM1 for the write and for "no write" |
| A5 | :194 TestSetWeightWithUpdateVirtualRouterError (24) | When the UPDATE of the router fails, `SetWeight` returns that error; the update had the new weights. | R, A, P | injected error on `update virtualrouters` | reconcileVirtualRouter (:201-203 only this test) | no | SCENARIO SC-AM1 (a fault). Else DROP: `return err` |
| A6 | :219 TestSetWeightWithInvalidRoutes (93; 5) | For a router with no routes, a route that is not an object, no route name, no supported route type, no targets: a field error with the path of what is wrong, and no update. | R, A | a router the controller's validation refuses in all five cases (fact 4); whether the upstream CRD stores them is not determined | :167-169, :174-176, :188-190, :210-212, :222-224, :228-230, :388-390 only this test | no | PURE after extraction G-AM1 |
| A7 | :313 TestSetWeightForRolloutWithRouteFilter (80; 3) | With `routes` in the Rollout, only named routes are changed: `[primary]` and `[unknown, primary]` update the router, `[unknown]` does not. The router has one route (B4). | A, P | nothing | :161-163, :214-218 only this test | no | PURE after extraction G-AM1 |
| A8 | :394 TestUpdateHash (90; 4) | Each node gets its hash in the pod selector, stable first: the new hashes; `stable-hash` and `canary-hash` when they are empty; `canary-hash` when both hashes are equal. | A, P | nothing | UpdateHash (:73-75, :87-89 only this test), updateVirtualNodeWithHash | no; the skipped e2e does not read the nodes | PURE after extraction G-AM2; CP-AM2 for the writes |
| A9 | :485 TestSetHeaderRoute (29; 1) | `SetHeaderRoute` and `RemoveManagedRoutes` return nil, no API call. | R, A (absence) | nothing | :139-141 only this test | no | PURE once the unused fake is dropped, G-NOOP. Or DROP |
| A10 | :515 TestSetMirrorRoute (26; 1) | The same for `SetMirrorRoute`. | R, A (absence) | nothing | :395-397 only this test | no | as A9 |
| A11 | :542 …WhenGetStableVirtualNodeFails (19) | Stable node absent: "Virtual-node is missing" after one GET; the canary node is not looked at. | R, A | nothing | updateVirtualNodeWithHash (:279-283, with A12); no block of its own | no | COMPONENT CP-AM2 |
| A12 | :562 …WhenGetCanaryVirtualNodeFails (22) | Canary node absent: the stable node is updated first, then the error. | R, A, P | nothing | as A11 | no | COMPONENT CP-AM2 |
| A13 | :585 …WhenUpdateStableVirtualNodeFails (32) | The UPDATE of the stable node fails: the error is returned and the canary node is not touched. | R, A | injected error on `update virtualnodes` of one node | :309-311 (with A14) | no | SCENARIO SC-AM1 (a fault by name). Else DROP |
| A14 | :618 …WhenUpdateCanaryVirtualNodeFails (36) | The UPDATE of the canary node fails after the stable one succeeded: the error is returned. | R, A, P | as A13 | as A13 | no | SCENARIO SC-AM1. Else DROP |
| A15 | :655 …WithVirtualNodeMissingMatchLabels (26) | A node with `podSelector: {}` gets `matchLabels` with the hash. | A, P | nothing | getPodSelectorMatchLabels (:332-334 only this test) | no | PURE after extraction G-AM2; a row of CP-AM2 |

### `rollout/trafficrouting/ambassador/ambassador_test.go` (5)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| M1 | :202 TestReconciler_SetWeight (321; 17, 13 leaves) | See the list below the table. | R, A, P | generic GET errors by position (row 10); 5.1 s of real sleep (row 5) | everything but the GVR functions; 56 blocks, 55 of them only this test | no | COMPONENT CP-AMB1 for the calls (rows 4–7, 9); PURE G-AMB1 for the content (rows 1, 3, 8, 10; the functions exist); rows 11–13 to G-NOOP; row 2 dropped (C5) |
| M2 | :524 TestReconcilerSetHeaderRoute (50; 2) | `SetHeaderRoute` and `RemoveManagedRoutes` return nil. | R | nothing; the mock is never called | :117-119 only this test | no | PURE once the unused mock is dropped, G-NOOP. Or DROP |
| M3 | :575 TestReconcilerSetMirrorRoute (47; 2) | The same for `SetMirrorRoute`. | R | nothing | :325-327 only this test | no | as M2 |
| M4 | :623 TestGetMappingService (13; 1) | An object without `spec.service` gives "". | R | nothing | GetMappingService (:269-271 only this test) | no | PURE (is): kept as it is |
| M5 | :637 TestGetMappingGVR (51; 4) | The mapping GVR for the default (`getambassador.io/v2`, `mappings`), for `v1`, for a foreign group (`invalid.com`, still `mappings`) and for `x.getambassador.io/v3alpha1` (`ambassadormappings`). | R | the process default, which it leaves changed (C2) | GetMappingGVR, toMappingGVR (:286-305 only this test) | no | PURE (is): kept, with the default restored |

M1's subtests (`SetWeight/…` unless said):
1. :228 no canary mapping: the base is read and a canary mapping created with weight 13 and service `canary-service:8080`.
2. :256 the same with a base of kind `AmbassadorMapping`; the code does not read the kind (C5).
3. :284 a base service without port becomes `canary-service`.
4. :312 a canary mapping exists: one UPDATE, nothing created or deleted. The weight in the update is not read.
5. :336 weight 0 with a canary mapping: one UPDATE, one DELETE.
6. :360 the base has a weight: an error, nothing created. The text is not read.
7. :382 the base is missing: an error, nothing created.
8. :404 a name of 253 characters: the canary mapping is asked for by its first 246 plus `-canary`.
9. :425 three mappings: three GETs and three UPDATEs with weight 13 (named "will create", C5).
10. :453 three GET errors: the error contains "3 errors found".
11. :482 `Type` is "Ambassador". 12. :495 `VerifyWeight` is `nil, nil`. 13. :509 `UpdateHash` is nil.

### `rollout/trafficrouting/apisix/apisix_test.go` (10) and `rbac_test.go` (1)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| X1 | :129 TestUpdateHash (17; 1) | `UpdateHash` returns nil. | R | nothing; the mock is never called | :65-67 only this test | executed, not asserted | PURE once the unused mock is dropped, G-NOOP. Or DROP |
| X2 | :147 TestSetWeight (123; 6) | Weight 30 sets stable 70 and canary 30 on the rule named like the route. An error when the route cannot be read, has no `spec.http`, has no backend for the stable or for the canary Service, or cannot be updated; which error is not read. | R, P (of the object `Get` returned, C3) | injected error on GET (generic) and on UPDATE; the rest are objects that can exist | SetWeight, processSetWeightRoutes; only this test and [gap]: :74-76, :79-81, :88-91, :101-103, :105-107 (rule named like the route), :121-123, :127-129 | the write: TestAPISIXCanaryStep (a6:46-71), 100/0, 95/5, 50/50, 100/0 on the stored route, with the rule named in the Rollout. The errors: no | PURE G-X1 (the function exists) for rows 1, 3, 4, 5; the write is COVERED; rows 2 and 6 SCENARIO SC-X1 |
| X3 | :271 TestGetHttpRouteError (45) | `GetHttpRoute` returns an error for no routes, a route that is not an object, without name, with a name that is not a string, and for a name that is not there. | R | nothing | only this test and [gap]: :137-139, :141-143, :145-147, :153 | no | PURE (is): kept as it is |
| X4 | :317 TestGetBackendsError (15) | `GetBackends` returns an error for nil, a number, a rule without backends, backends that are not a list. | R | nothing | only this test and [gap]: :158-160, :162-164, :166-168 | no | PURE (is): kept |
| X5 | :333 TestSetBackendWeightError (34) | `setBackendWeight` returns an error for no backends, a backend that is not an object, without `serviceName`, with one that is not a string. | R | nothing | only this test and [gap]: :176-178, :180-182, :183-185 | no | PURE (is): kept |
| X6 | :368 TestSetHeaderRoute (376; 14) | See the list below the table. | R, P, A | injected errors on GET, CREATE, UPDATE, DELETE (rows 1, 2, 10–13) | SetHeaderRoute, processSetHeaderApisixRoute, makeSetHeaderRoute, removeBackend, processRulePriority, setApisixRuleMatch, apisixExprs; only this test and [gap]: :204-206, :209-211, :213-223 (no match), :241-247, :262-264, :317-319, :321-323, :396-409 (regex, prefix), :445-449 | partly: TestAPISIXCanarySetHeaderStep (a6:95, a6:158-198): the route is created, named `set-header`, with one `Equal` expression. Not: priority, backends, owner, regex and prefix, a step without match, a route of someone else, any error | PURE G-X2 (the function exists) for rows 6–9; COMPONENT CP-X1 for rows 3, 4, 5; SCENARIO SC-X1 for rows 1, 2, 10–13; row 14 to G-NOOP |
| X7 | :773 TestSetMirrorRoute (25; 1) | `SetMirrorRoute` returns nil; then `RemoveManagedRoutes` returns nil, after deleting the route through the mock. Panics when run alone (C1). | R | nothing | SetMirrorRoute (:421-423, only this test, [gap]) | no | PURE once the mock is dropped (a Rollout without managed routes), G-NOOP. Or DROP |
| X8 | :799 TestRemoveManagedRoutes (48; 3) | The managed route owned by the Rollout is deleted; a GET error is returned and nothing is deleted; a missing route is no error. | R, A | injected GET error (row 2) | RemoveManagedRoutes; only this test: :436-437, :439-440, :452 (in the e2e profile), :437-439 [gap] | executed, not asserted: after promotion a6:119 reads only the weights; nothing looks for the route being gone | COMPONENT CP-X1 (rows 1, 3, and a route that is not the Rollout's); row 2 SCENARIO SC-X1. One assertion in the existing e2e test would cover row 1 |
| X9 | :860 TestVerifyWeight (18; 1) | `VerifyWeight` is `nil, nil`. | R | nothing | :413-415 only this test | executed | PURE once the unused mock is dropped, G-NOOP. Or DROP |
| X10 | :879 TestType (17; 1) | `Type()` is "Apisix". | R | nothing | :417-419 only this test | executed | as X9 |
| X11 | rbac_test.go:16 TestAPISIXRouteRBAC (31; 3) | In `manifests/role/argo-rollouts-clusterrole.yaml`, `install.yaml` and `namespace-install.yaml` the `argo-rollouts` role has exactly one rule for `apisix.apache.org` `apisixroutes`, with the verbs watch, get, update, create, delete. | R | nothing; reads files | none | no; the controller of the e2e tests runs with the tests' credentials | PURE (is): kept as it is |

X6's subtests:
1. :373 the base route cannot be read: an error.
2. :389 the header route cannot be read (an error that is not NotFound): an error.
3. :411 a route `set-header` exists that is not the Rollout's: "duplicate ApisixRoute".
4. :434 no match and no route: nil. That nothing is created is not read.
5. :453 no match and the Rollout's route exists: it is deleted.
6. :472 a new route: the rule's priority is the base's plus one (1).
7. :507 an existing route, under the same subtest name: its priority stays 2.
8. :543 a new route: an exact, a regex and a prefix match give `Equal value`, `RegexMatch value`, `RegexMatch ^value.*`, all on `Header header-name`.
9. :597 the same on an existing route.
10. :651 no match, the DELETE fails: an error. 11. :668 the CREATE fails. 12. :691 the UPDATE fails.
13. :714 `RemoveManagedRoutes`, the DELETE fails: an error. 14. :728 `RemoveManagedRoutes` without managed routes: nil.

### `rollout/trafficrouting/traefik/traefik_test.go` (8)

| # | Test (line, body lines; subtests) | Behaviour asserted | How | Needs beyond a real cluster | Production functions | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| T1 | :50 TestNewDynamicClient (10; 1) | Nothing: it calls `NewDynamicClient` and looks at nothing. | none | nothing | apiGroupToResource, NewDynamicClient, GetMappingGVR (:39-44, :68-70, :72-83 only this test) | no | DROP as written. A row on `GetMappingGVR` in G-T1 keeps the only execution of these lines |
| T2 | :61 TestUpdateHash (17; 1) | `UpdateHash` returns nil. | R | nothing; the mock is never called | :85-87 only this test | no | PURE once the unused mock is dropped, G-NOOP. Or DROP |
| T3 | :79 TestSetWeight (110; 6) | Weight 30 sets stable 70 and canary 30 in `spec.weighted.services`. An error when the object cannot be read, has no `spec.weighted.services`, has no entry for the stable or the canary Service, or cannot be updated; which error is not read. | R, P (of the object `Get` returned, C3) | injected error on GET and on UPDATE; an object without `spec` | SetWeight, sendWarningEvent, sendEvent (19 blocks only this test), getService | no | PURE after extraction G-T1 for rows 1, 3, 4, 5; COMPONENT CP-T1 for the write and for a missing object; the UPDATE error a fault in a scenario, or dropped |
| T4 | :190 TestSetHeaderRoute (28; 1) | `SetHeaderRoute` and `RemoveManagedRoutes` return nil. | R | nothing | :162-164 only this test | no | as T2 |
| T5 | :219 TestSetMirrorRoute (25; 1) | The same for `SetMirrorRoute`. | R | nothing | :174-176 only this test | no | as T2 |
| T6 | :257 TestVerifyWeight (18; 1) | `VerifyWeight` is `nil, nil`. | R | nothing | :166-168 only this test | no | as T2 |
| T7 | :276 TestType (18; 1) | `Type()` is "Traefik". | R | nothing | :170-172 only this test | no | as T2 |
| T8 | :295 TestGetService (59; 4) | `getService` returns an error for an entry that is not an object, without `name`, with a nil `name`, and the entry when the name matches. | R | nothing | getService (:144-146, :148-150, :151-153 only this test) | no | PURE (is): kept. It uses `mocks.FakeService` as "something that is not a map": one line changes when the package goes |

### `rollout/trafficrouting/plugin/client/client_test.go` (14) and `plugin/rpc/rpc_test.go` (3)

None of the 17 uses a Kubernetes fake, and no cluster comes into them. "Server" = go-plugin served in the test process; "binary" = a plugin built by the test with `go build` and started by the code as a child process. All assert return values and, where said, the package's cache (How: R).

| # | Test (line, body lines) | Behaviour asserted | Needs | Production functions [ran] |
|---|---|---|---|---|
| P1 | :146 TestStartPlugin_ExistingPluginPingSuccess (23) | A plugin that is cached and answers a ping is returned. | server; the cache filled by hand | startPluginLocked, else branch; the same blocks as P6 |
| P2 | :172 …ExistingPluginPingFailure (30) | A cached plugin whose connection is closed: "could not ping plugin", and the three cache entries are cleared. | server | :128-134; the same blocks as P14 |
| P3 | :205 …ReinitializeWhenRpcClientNil (19) | A cached process without RPC client is killed and looked up again; the lookup fails: "unable to find plugin". | server; `utils/config` not initialised | :120-126, then :68-73; the same blocks as P5 |
| P4 | :227 TestGetTrafficPlugin_NotConfigured (8) | `GetTrafficPlugin` for a name nothing knows returns "unable to start plugin system". | `utils/config` not initialised | GetTrafficPlugin (:46-52, :54-56 only this test) |
| P5 | :238 …NewPluginFullFlow (19) | As P3, after `Kill()` on the client. | server; `utils/config` not initialised | the same blocks as P3 (C6) |
| P6 | :260 …NewPluginInitSuccess (72) | Two calls for a cached plugin return the same plugin. | server | the same blocks as P1 |
| P7 | :334 TestGetTrafficPlugin_WithExistingPlugin (24) | `GetTrafficPlugin` returns a cached plugin. | server | :57 only this test |
| P8 | :361 …FullInitFlow (27) | A plugin is started from its binary, initialised, pinged and cached; a second call reuses it. | binary; `getPluginInfo` replaced | the only test that goes through the whole start (:68-111) |
| P9 | :391 …InitPluginHasError (17) | `InitPlugin` of the plugin fails: "unable to initialize plugin via rpc". | binary started with `--fail-init` | :103-105 only this test |
| P10 | :411 …GetPluginClientError (23) | A binary that is no plugin: "unable to get plugin client". | a `main` that does nothing, built by the test | :83-85 only this test |
| P11 | :437 …DispenseError (23) | The plugin map has another name: "unable to dispense plugin". | binary; `pluginMap` replaced | :92-94 only this test |
| P12 | :464 …PingFailureInIfBranch (30) | The plugin dies between init and ping: "could not ping plugin", cache cleared. | binary; the `testBeforePing` hook | :108-110, :111-117 only this test |
| P13 | :510 …TypeAssertionFailure (23) | The dispensed object is not a traffic router: "unexpected type from plugin". | binary; `pluginMap` replaced | :97-99 only this test |
| P14 | :536 …PingFailureAfterInit (32) | As P2. | server | the same blocks as P2 |
| R1 | rpc_test.go:81 TestPlugin (37) | Every method of the interface goes over RPC to the plugin and brings back its answer: empty errors, `Verified` true, type "TestRPCPlugin". | server | the success half of every method, client side and server side |
| R2 | :119 TestPluginClosedConnection (30) | With the connection closed, six of the methods return an error containing "connection is shut down". | server | :70-72, :101-103, :115-117, :129-131, :156-158, :169-171 only this test |
| R3 | :150 TestInvalidArgs (29) | The six server methods that take arguments return an error for arguments of another type. | nothing | :192-194, :202-204, :212-214, :222-224, :239-241, :253-255 only this test |

Existing e2e: none for any of the 17; no traffic-router plugin runs in the e2e suite. Suggested for all 17: PURE (is), kept as they are.

## 3. Groups

### Pure groups

- **G-NOOP, what a router does not do** (S1, S9, S10, A9, A10, M2, M3, X1, X7, X9, X10, T2, T4–T7; rows 11–13 of M1, row 14 of X6).
  - One table per package over the methods that return nil or a constant, on a reconciler built **without a client**: `smi.NewReconciler(ReconcilerConfig{Rollout})`, `appmesh.NewReconciler(ReconcilerConfig{Rollout})`, `&ambassador.Reconciler{Rollout}`, `apisix.NewReconciler(&ReconcilerConfig{Rollout})` with a Rollout that has no managed routes, `traefik.NewReconciler(&ReconcilerConfig{Rollout})`. A call to the API would be a nil dereference, so "no API call" holds by construction [read: none of these methods touches the client].
  - Rows: `Type()`, `VerifyWeight` = `nil, nil`, `UpdateHash` (not App Mesh), `SetHeaderRoute` (not APISIX), `SetMirrorRoute`, `RemoveManagedRoutes` (not APISIX with managed routes).
  - These are 16 top-level tests that assert a constant. Dropping them is defensible; the table costs a few lines per package.
- **G-SMI1, the TrafficSplit a Rollout asks for** (S3, S8).
  - `trafficSplitV1Alpha1/2/3(ro, objectMeta, rootSvc, weight, destinations...)` and `objectMeta(name, ro, kind)` are plain functions (`:247-348`). `(*Reconciler).generateTrafficSplits` (`:225-245`) uses only the Rollout, the kind and the process default, and can be called on `&Reconciler{cfg: ReconcilerConfig{Rollout, ControllerKind}}` without a client.
  - The default name is two lines inside `SetWeight` (`:189-192`): extract `trafficSplitName(ro)`, or leave that row to CP-SMI1.
  - Rows: name and root given; neither given (name = the Rollout's, root = stable); weight 10 → canary 10, stable 90; two extra destinations of 5 → canary, the two, stable 80; the owner reference with the real kind. Per version, calling the version's function, so no process default is touched.
- **G-SMI2, patch or leave** (S4, S5). The three `patchTrafficSplit` closures (`:75-94, :111-130, :147-166`) each compute a patch and whether anything differs, then send it. Extract the first half as `trafficSplitPatch(existing, desired) (patch []byte, modified bool)` per version. Rows: 10 → 50 gives `{"spec":{"backends":[…50…,…50…]}}` (strings at v1alpha1 [probe P-S1]); 10 → 10 gives not modified.
- **G-AM1, the router after a weight change** (A2, A4, A6, A7).
  - `reconcileVirtualRouter` (`:153-206`) without the UPDATE at `:199-204`, as a function of the router, the route names, the two node names, the Rollout's namespace and the weight, returning the router, whether it changed, and the field error. `reconcileRoute` (`:208-275`) already takes values and can be called on `&Reconciler{rollout, log}` today.
  - For A2: `resource_client.go:53-61` as `virtualRouterRef(virtualService) (namespace, name string, err error)`.
  - Rows: A4's eight; A6's five field paths; A7's three. Rows nothing has today: two routes with a filter for one [probe P-A1: the other is left]; a target in another namespace [probe: left]; a reference without a name (B3).
- **G-AM2, the selector of a virtual node** (A8, A15).
  - `appmesh.go:73-75, :87-89` as `nodeHashes(canaryHash, stableHash) (canary, stable string)`; rows: A8's four.
  - `:287-306` as `withHash(node, hash)`; rows: no `matchLabels` (A15); another label is kept; an old hash is replaced.
- **G-AMB1, the canary mapping** (rows 1, 3, 8, 10 of M1; M4 and M5 as they are).
  - `buildCanaryMapping`, `buildCanaryService`, `buildCanaryMappingName`, `formatErrors`, `GetMappingWeight`, `GetMappingService`, `toMappingGVR` exist as plain functions (`:121-134, :230-306`). The unexported ones need a test file in package `ambassador`; today's file is package `ambassador_test`.
  - Rows: weight and swapped service with and without port; the name cut to 246 + `-canary`; no error, one error, "N errors found: [a][b]" [probe P-M1].
- **G-X1, APISIX weights** (X2 rows 1, 3, 4, 5; X3, X4, X5 as they are). `processSetWeightRoutes(weight, route, rollout, routeName)` (`:96-132`) does not use its receiver and can be called on `&Reconciler{}`. Rows: 70/30; no `spec.http`; no stable backend; no canary backend; no `rules` in the Rollout → the rule named like the route; rules named → only those [probe P-X2].
- **G-X2, the APISIX header route** (X6 rows 6–9).
  - `processSetHeaderApisixRoute(headerRouting, route, isNew)` (`:253-298`) uses only the Rollout: callable on `&Reconciler{Rollout}`.
  - Rows: new → priority + 1; existing → priority unchanged; exact, regex, prefix expressions; and, which no test reads today, the canary backend at 100 and the stable backend removed.
  - For the new route's metadata, extract `:307-315` of `makeSetHeaderRoute` as a function of the base route, the name and the Rollout. Row: name, owner reference, resource version, UID, generation and creation time cleared.
- **G-T1, Traefik weights and resource** (T3 rows 1, 3, 4, 5; a row for T1; T8 as it is). `traefik.go:97-131` as `setWeights(traefikService, canary, stable string, weight int32) error`. Rows: 70/30; no `spec.weighted.services`; no stable entry; no canary entry. `GetMappingGVR()` exists: `traefik.io/v1alpha1`, `traefikservices`, and with the group and version set to `traefik.containo.us`.

### Component groups

Nothing of this shape exists. What every one of them needs, **CP-0**:
- **Clients of the test.** An accessor on `fixtures.Common` for `dynamicClient` and `smiClient`, or one helper per router that builds the reconciler. The constructors are those of fact 1; none needs a lister or an informer.
- **A Rollout.** The reconcilers take a `*v1alpha1.Rollout` value. For App Mesh, Ambassador and Traefik it need not exist in the cluster: they read its name, namespace and strategy. SMI and APISIX put its UID into an owner reference. As far as I know the garbage collector removes an object whose owner does not exist (general knowledge, not read here and not tried), so for those two the Rollout has to be created, with `ApplyManifestsOfAnotherInstance` so that the controller of the tests leaves it alone, and read back for its UID.
- **A recorder.** A list that implements `record.EventRecorder`, like `eventLog` in `rollout/status_logic_test.go:38-52` (which package `e2e` cannot import), or the real recorder on the test's client, with the events read from the namespace.
- **Errors.** A component test has no `Fault`: the fault transport is in the controller's clients only. What it has without one: an object that is absent, malformed, or someone else's. For a write that fails there are two ways, neither tried: the same transport around the test's own client, or a client that impersonates a ServiceAccount whose Role allows `get` and not `update` (or `update` for one named object), which gives a real 403.
- **Process defaults.** A row for another API version (SMI v1alpha2/3, Ambassador v3alpha1, Traefik's old group) changes a default of the whole process: it has to be `Serial`, and the controller in the same process sees it too.
- No pods are started, so such a test takes seconds, by reading.

**CP-SMI1, SetWeight against a real TrafficSplit** (S7; the calls of S3, S4, S5, S8).
- CRD: `trafficsplits` served at `v1alpha1` with a weight that may be a string.
- Create: Rollout `r1` with `trafficRouting.smi: {}` and canary and stable Service names (the Services need not exist). Build the reconciler with the kind `argoproj.io/v1alpha1, Rollout`.
- Call and assert:
  - `SetWeight(10)`: nil. A TrafficSplit `r1` exists; `spec.service` is the stable Service; backends canary 10, stable 90; one owner reference with the Rollout's UID and `controller: true`; the recorder has `TrafficSplitCreated`.
  - `SetWeight(50, two destinations of 5)`: backends canary 50, 5, 5, stable 40; the resource version changed.
  - The same call again: the resource version did not change.
  - A TrafficSplit `foreign` created by the test without owner, and a Rollout `r2` with `trafficSplitName: foreign`: `SetWeight(10)` returns "Rollout does not own TrafficSplit \`foreign\`"; the object is unchanged.
- Replaces S7, and S3/S4/S5/S8 as far as they are about calls, at v1alpha1.
- Cannot show: v1alpha2 and v1alpha3 without a serial test and those versions served (the pure rows have their content); S6.

**CP-AM1, weights on a real VirtualRouter** (A1, A3; rows of A2, A4, A7).
- CRDs: `virtualservices`, `virtualrouters`, `virtualnodes` of `appmesh.k8s.aws/v1beta2`.
- Create: a virtual service pointing at router `vr`; `vr` with an http route `primary` and a grpc route `secondary`, each with the canary node at 0 and the stable node at 100.
- Call and assert:
  - `SetWeight(55)`: both routes 55/45. Again: the resource version did not change (A4's "false" rows).
  - With `routes: [primary]` and weight 20: `primary` 20/80, `secondary` still 55/45.
  - No virtual service: "Virtual-service is missing", the recorder has `VirtualServiceNotFound` (A1).
  - A virtual service with a `virtualNode` provider: "Virtual-service is not associated with virtual-router" (A2).
  - A virtual service pointing at a router that is absent: "Virtual-router is missing", `VirtualRouterNotFound` (A3).
- Cannot show: A5; A6's five routers if the CRD used has the upstream schema (not determined).

**CP-AM2, hashes on real VirtualNodes** (A11, A12; rows of A8, A15).
- Create: a canary and a stable VirtualNode with `podSelector.matchLabels: {app: x}`; a third with `podSelector: {}`.
- Call and assert:
  - `UpdateHash("c1", "s1")`: both nodes have the hash label and still `app: x`.
  - `UpdateHash("", "")`: `canary-hash` and `stable-hash`.
  - The stable node deleted: "Virtual-node is missing", `VirtualNodeNotFound`, the canary node's resource version unchanged (A11).
  - The canary node deleted instead: the stable node has the new hash, then the error (A12).
  - The node with `podSelector: {}` as canary: it gets `matchLabels` (A15).
- Cannot show: A13, A14.

**CP-AMB1, the life of a canary mapping** (M1 rows 4, 5, 6, 7, 9; the wire of rows 1 and 3).
- CRD: `mappings` of `getambassador.io/v2`.
- Create: a Mapping `base` with `service: stable-svc:8080`; build with `ambassador.NewDynamicClient` and `ambassador.NewReconciler`, which no test executes today.
- Call and assert:
  - `SetWeight(0)`: nil, and no `base-canary` (the steady state, which no test executes, B6).
  - `SetWeight(13)`: `base-canary` exists with weight 13 and service `canary-svc:8080`.
  - `SetWeight(30)`: weight 30 (row 4, with the content).
  - `SetWeight(0)`: returns after about 5 s; `base-canary` is gone (row 5).
  - A base with `weight: 20`: an error naming the mapping; no canary mapping (row 6). No base: a NotFound error; no canary mapping (row 7).
  - Three bases: three canary mappings (row 9, as its name says).
- Cannot show: row 10's three generic GET errors (`formatErrors` is a pure row); the v3alpha1 kind without the process default.
- A scenario would show the same life through the controller, with pods and two CRD-backed objects; rows 6 and 7 are then InvalidSpec before the reconciler runs (fact 4). I would take the component test: it reaches all rows.

**CP-X1, header routes and their removal on real ApisixRoutes** (X8; X6 rows 3, 4, 5; the wire of X2 and X6). No CRD to add.
- Create: an ApisixRoute `base` with a rule `base` and a rule `other`, each with a stable and a canary backend; a Rollout `r1` with `apisix.route.name: base`, no `rules`, `managedRoutes: [set-header]`.
- Call and assert:
  - `SetWeight(30)`: rule `base` 70/30, rule `other` unchanged (the default rule name, [gap] today).
  - `SetHeaderRoute(set-header, exact match)`: a route `set-header` exists, owned by the Rollout; its rule `base` has one backend, the canary, at 100, the base's priority plus one, and one `Equal` expression.
  - The same with a regex and a prefix match: `RegexMatch` twice; the priority is unchanged (X6 row 7).
  - `SetHeaderRoute(set-header, no match)`: the route is gone (row 5). Again: nil, still gone (row 4).
  - A route `set-header` created by the test without owner: `SetHeaderRoute` returns "duplicate ApisixRoute [set-header] already exists" and the route is unchanged (row 3); `RemoveManagedRoutes()` returns nil and leaves it (asserted by nothing today, [probe P-X2]).
  - That route deleted and the Rollout's own created: `RemoveManagedRoutes()` deletes it (X8 row 1); again: nil (X8 row 3).
  - A route without `spec` as base: "spec.http was not found in Apisix Route manifest". No base: NotFound.
- Cannot show: the injected errors and their events (SC-X1).
- What it would also show, and someone has to decide whether it is wanted (B8): the rule `other` is copied into `set-header` unchanged.

**CP-T1, weights on a real TraefikService** (the calls of T3).
- CRD: `traefikservices` of `traefik.io/v1alpha1`.
- Create a TraefikService with two weighted services; build with `traefik.NewDynamicClient` and `traefik.NewReconciler`.
- `SetWeight(30)`: stored 70/30. No object: NotFound. An object without the canary entry: "traefik canary service was not found", unchanged.
- Cannot show: the UPDATE error and its event `TraefikServiceUpdateError`.
- Traefik has no e2e test at all. A scenario modelled on TestAPISIXCanaryStep (a TraefikService, a Rollout with `setWeight` steps) would show the same write and the controller's wiring, and could carry the fault. With one CRD to add either is possible; I would take the scenario if only one is written, because nothing else runs this router through the controller.

### Scenario groups

**SC-X1, the controller when an ApisixRoute cannot be read or written** (X2 rows 2 and 6; X6 rows 1, 2, 10–13; X8 row 2). No CRD to add; the two manifests under `test/e2e/apisix/` exist.
- (a) Update. `apisix/rollout-apisix-canary.yaml`, Healthy; `Fault{update, apisixroutes, Name: rollouts-apisix-route, 500, Times: 2}`; update the Rollout. Assert: `Hits() == 2`; the Rollout's events contain `ApisixRouteUpdateError` and `TrafficRoutingError`; then the route is 95/5.
- (b) Create. `…-set-header.yaml`; `Fault{create, apisixroutes, 500, Times: 1}` before the update. Assert: `Hits() == 1`; event `ApisixRouteCreateError`; then `set-header` exists with its expression.
- (c) Read of the header route. `Fault{get, apisixroutes, Name: set-header, 500, Times: 1}`. Assert: `Hits() == 1`; the pass that got the injected answer wrote nothing to `apisixroutes` (`ControllerWrites()` has the times); afterwards the route is created at the step, and deleted after the promotion. By reading, the same GET is made by `RemoveManagedRoutes` on every pass of a Rollout that is fully promoted or has no available canary (`tr.go:200-244`), and by `SetHeaderRoute` at the step, so a fault by name is hit by whichever comes first: X6 row 2 and X8 row 2 cannot be told apart this way, and what is asserted is the same for both.
- (d) Delete. `Fault{delete, apisixroutes, Name: set-header, 500, Times: 1}` before the promotion. Assert: event `ApisixRouteDeleteError`; then the route is NotFound. Without the fault this last assertion belongs in TestAPISIXCanarySetHeaderStep, which never looks (X8 row 1).
- (e) A step `setHeaderRoute: {name: set-header}` without match after the one with a match (a new manifest): the route is gone at that step (X6 row 5; `:213-223` is [gap] today).
- Rests on, by reading: `SetWeight` runs on every pass, so a fault with `Times` may be used up by a pass that sets the same weight again; the events and the final state are the same.
- Cannot show: the error value the method returns; that X6 row 1's failed read of the base route creates nothing can be shown like (c).

**SC-SMI1, the controller when a TrafficSplit cannot be read or created** (S6; and the create failure nothing tests, B5).
- CRD: `v1alpha1` served, which also lets the two existing SMI tests run.
- A Rollout with SMI routing and a pause step, as `smi_ingress/rollout-smi-ingress-canary.yaml` without the Ingress.
- First deploy with `Fault{create, trafficsplits, 500, Times: 1}`: events `TrafficSplitNotCreated`, `TrafficRoutingError`, then `TrafficSplitCreated`.
- Healthy, then `Fault{get, trafficsplits, 500, Times: 1}` and an update: `Hits() == 1`; no `create trafficsplits` among the writes after it; the TrafficSplit has the UID it had; then 5/95.
- Cannot show: that the error is ServerTimeout, which S6 asserts.

**SC-AM1, the controller when a router or a node cannot be written** (A5, A13, A14).
- CRDs as CP-AM1, and `Mesh` unless the object is taken out of `appmesh/appmesh-canary-rollout.yaml`; the image of that manifest needs a pull.
- `Fault{update, virtualrouters, Name: my-vrouter, 500, Times: 1}`, update: event `TrafficRoutingError`; then the router is at 50.
- `Fault{update, virtualnodes, Name: my-vn-stable, 500, Times: 1}`: `Hits() == 1`; in `ControllerWrites()` no `update virtualnodes/my-vn-canary` between the injected answer and the next successful update of the stable node (A13).
- The same for `my-vn-canary`: the stable node's update precedes the injected one (A14).
- Rests on, by reading: `UpdateHash` runs on every pass and writes both nodes every time (B2), so the order is visible in the writes of any pass.
- This is the most expensive group for the least: three CRDs, a manifest to repair, and what it shows is `return err` and an order. Dropping A5, A13 and A14 with that reason is the alternative.

**Changes to existing e2e tests that cover rows without a new test.**
- `test/e2e/crds/split.yaml` serving `v1alpha1`: TestSMIExperimentStep and TestSMIIngressCanaryStep stop skipping, by reading, and cover the create, the patch and three backends at v1alpha1 through the controller. Not tried.
- TestAPISIXCanarySetHeaderStep: after the promotion, the route `set-header` is NotFound.
- TestAppMeshCanaryRollout would run with the CRDs installed, by reading; not tried.

## 4. B. Behaviour that looks like a defect, or that no test asserts

1. **App Mesh: the managed-by annotation is computed and never written.** `updateVirtualNodeWithHash` takes `newVnode.GetAnnotations()`, adds `argo-rollouts.argoproj.io/managed-by-rollouts` to that map and never calls `SetAnnotations` (`appmesh.go:288-292`) [read]. The update sent has no annotations, also on a second call [probe P-A1]. No test looks for it.
2. **App Mesh writes both virtual nodes on every pass**, changed or not: a second `UpdateHash` with the same hashes is two GETs and two UPDATEs [probe P-A1]. The `else` that would delete the label (`:299-301`) cannot be reached, because an empty hash is replaced before (`:73-75, :87-89`) [read; ran: executed by no test].
3. **App Mesh: a virtual service whose `virtualRouterRef` has no string `name` panics** in `GetVirtualRouterCRForVirtualService` (`resource_client.go:61`, a type assertion without check): "interface conversion: interface {} is nil, not string" [probe P-A1]. The controller's reference lookup calls the same function (`rollout/controller.go:744`) [read]. Whether the upstream CRD lets such an object in is not determined. The `err != nil` branch after `!found` (`:57-59`) cannot be reached [read].
4. **App Mesh, in no test** [ran, for the lines]:
   - a `namespace` in a router or node reference (`defaultIfEmpty`, `resource_client.go:68-73`). A target whose node reference names another namespace is left alone while the other target of the same route is changed [probe P-A1: the canary target stays at 1, the stable one goes from 99 to 60];
   - a router with more than one route [read];
   - `Type()` and `VerifyWeight()`;
   - a GET error that is not NotFound (`:117, :284`);
   - a target that is not an object, has no node reference, or a weight that is not a number (`:236-251`).
5. **SMI.**
   - A failed create and its event `TrafficSplitNotCreated` (`smi.go:203-205`) are executed by no test [ran]. No SMI test reads an event; the success event `TrafficSplitCreated` exists [probe P-S1].
   - `VerifyWeight` and `UpdateHash` are executed by no test [ran].
   - A patch that cannot be computed is a `panic(err)` (`:86, :122, :158`) [read].
   - The two e2e tests are skipped in CI, so the package has 0 of 121 statements in the e2e profile [ran].
6. **Ambassador.**
   - `SetWeight` sleeps 5 s inside the reconcile when the weight is 0 and a canary mapping exists (`ambassador.go:151-164`); a failed delete after that is logged and not returned [read]. One subtest takes 5.1 s for it [ran].
   - A Normal event `CanaryMappingWeightUpdate` on every call, whatever happens next (`:82`) [read].
   - Executed by no test [ran]: weight 0 without a canary mapping (`:142-144`, the state of every finished rollout); the create, update and delete errors with their events (`:178-181, :191-195, :223-226`); `NewReconciler` and `NewDynamicClient`.
   - The canary mapping takes the base's `apiVersion`, `kind`, `spec` and `status`, and only name and namespace of its metadata: no labels, no annotations, no owner [probe P-M1]. By reading, nothing but `SetWeight(0)` removes it.
   - The canary service is the base's with the first occurrence of the stable Service's name replaced; when the name is not in it, the canary mapping points where the base does and nothing is reported [probe P-M1].
   - `GetMappingWeight` is 0 for a weight that is not an `int64` (a float, a string), so such a base is not refused [probe P-M1].
7. **APISIX and Traefik update the object on every call**, changed or not (`apisix.go:87`, `:234` for the header route, `traefik.go:132`) [read]. SMI and App Mesh's `SetWeight` compare first. No test asserts either way.
8. **APISIX: the header route is a copy of the whole base route** [probe P-X2].
   - Rules that are not managed are copied unchanged, with both backends and their weights, into the route `set-header`.
   - The managed rule's existing `match.exprs` are replaced by the header expressions, not extended.
   - Labels, annotations, `managedFields` and `status` of the base are carried over.
   - No test has a base route with a second rule or with expressions.
9. **APISIX: `match: []` is not "no match".** `SetHeaderRoute` tests `headerRouting.Match == nil` (`:213`); an empty list creates a route with `exprs: []` [probe P-X2]. The CRD in CI has `minItems: 1` for `exprs`, so by reading the create is refused on every pass. `val.go:348` checks the matches only when there is at least one.
10. **APISIX, asserted by nothing**: that `RemoveManagedRoutes` leaves a route that is not the Rollout's [probe P-X2]; the three events `ApisixRouteUpdateError`, `ApisixRouteCreateError`, `ApisixRouteDeleteError` (the recorder of the tests does nothing); the backends of a header route. Not in the e2e profile: a step without match (`:213-223`), regex and prefix (`:396-409`), the rule named like the route (`:105-107, :262-264`).
11. **Traefik** has no e2e test (0 of 69 statements). The event `TraefikServiceUpdateError` is asserted by nothing. Six type-error branches of `SetWeight` (`:100-131`) are executed by no test [ran].
12. **The plugin reconciler `plugin.go`** has no unit test and is not in the e2e profile (0 of 29 statements): the texts "failed to set weight via plugin: …" and the rest, and `VerifyWeight` returning a value together with an error. Its `Client` field is set and never read [read]. Not executed by any test [ran]: `client.go:137-139` ("plugin %s is not initialized"), `rpc.go:86-88` and `:139-141`.
13. **Test code in the product.** `rpc_test_implementation.go` (a plugin that does nothing) and the two `mocks` packages are compiled as product packages [ran: `go list`]; `client.go:39-41, :108-110` is a hook only tests set. `utils/smi` and the two `Does…Exist` functions serve only the e2e harness.

## 5. C. Tests that look wrong or vacuous

1. **X7 `TestSetMirrorRoute` (APISIX) fails when run alone**: nil pointer in `RemoveManagedRoutes` (`apisix.go:443`), because `mocks.SetHeaderApisixRouteObj` is set only by `TestSetHeaderRoute` and `TestRemoveManagedRoutes` [ran: `go test -run '^TestSetMirrorRoute$'`]. It passes in file order.
2. **M5 `TestGetMappingGVR` leaves the process default at `x.getambassador.io/v3alpha1`**; its first subtest expects the default. With `-count=2` it fails [ran].
3. **The success rows of X2 and T3 do not notice a missing write.** With the `Update` call removed from `SetWeight`, `TestSetWeight/SetWeight` passes in both packages; only the injected-error subtest fails [probe P-X1, P-T1]. They read the weights from the object the mock returned, which the code changes in place.
4. **Error rows that accept any error.** `assert.Error` alone in X2 rows 2–6, X3, X4, X5 (tables without subtests; the `ref` strings that name the cases are arguments, not expectations), X6 rows 1, 2, 10–13, X8 row 2, T3 rows 2–6, M1 rows 6 and 7.
5. **Ambassador.**
   - M1 row 2 differs from row 1 only in the fixture's `apiVersion`, `kind` and a `hostname`, none of which the code reads or the test asserts.
   - Row 9 is called "will create multiple canary mappings" and asserts 0 creates and 3 updates: the mock returns the base for every GET, so each canary mapping "exists".
   - Row 4 does not read the weight it is named for.
   - Row 5 takes 5.1 s.
6. **Plugin client: three pairs of tests execute the same blocks** [ran: percover]: P1 and P6, P2 and P14, P3 and P5.
   - P5 is called "NewPluginFullFlow" and its comment says it uses a mock `getPluginInfo`; it uses none, the client it kills does not count as exited, and it ends in the same lookup failure as P3.
   - P3, P4 and P5 pass on "failed to get config: config not initialized" [probe P-N1], not on a plugin missing from a configuration.
   - `var _ = fmt.Sprintf` at the end keeps an import alive.
7. **T1 asserts nothing.** X1, X9, X10, T2, T6, T7, S1 assert a constant.
8. **S3's v1alpha2 and v1alpha3 subtests compare the created object with `trafficSplitV1Alpha2/3(...)`**, the function that built it; only the v1alpha1 subtest states values.
9. **S5 asserts a log line**, not that no patch is sent; it never reads the actions.
10. **Every SMI test uses an empty controller kind and a Rollout without UID**, so the owner reference they assert on is one the API server refuses (set-up facts), and "owned" means "both UIDs are empty".
11. **X6.**
    - Two subtests have the name `SetHeaderRoutePriorityWithNew`; the second is about an existing route.
    - The loop over `exprs` (`:593, :647`) does not assert how many there are: none would pass.
    - `assertExpr` begins with `assert.Error(t, errors.New("expr is nil"))`, which cannot fail.
    - Row 4 does not read what was created.
    - Rows 13 and 14 are about `RemoveManagedRoutes`.
    - The subtests share the mock's objects and change them in place, so each depends on those before it.
12. **App Mesh.** No test reads the recorder, though A1, A3, A11 and A12 are the cases with an event [probe P-A1]. `assertSetWeightAction` requires two targets in every route. A8's row "with existing hashes cleared" expects the default hashes to be written, not a label cleared.
13. **The mocks cannot tell a wrong question from a right one**: Traefik's `Get` ignores the name; neither mock sees the GVR or the namespace; the Traefik fixtures use a group the product never asks for.

## 6. Tally (66 tests, by the disposition named first)

| File | Tests | PURE: is today | PURE: once the unused fake is dropped | PURE: functions exist | PURE: after extraction | COMPONENT | SCENARIO | COVERED | DROP |
|---|---|---|---|---|---|---|---|---|---|
| smi_test.go | 10 | 0 | 4 (S1, S2, S9, S10) | 2 (S3, S8) | 2 (S4, S5) | 1 (S7) | 1 (S6) | 0 | 0 |
| appmesh_test.go | 15 | 0 | 2 (A9, A10) | 0 | 6 (A2, A4, A6, A7, A8, A15) | 4 (A1, A3, A11, A12) | 3 (A5, A13, A14) | 0 | 0 |
| ambassador_test.go | 5 | 2 (M4, M5) | 2 (M2, M3) | 0 | 0 | 1 (M1) | 0 | 0 | 0 |
| apisix_test.go | 10 | 3 (X3, X4, X5) | 4 (X1, X7, X9, X10) | 2 (X2, X6) | 0 | 1 (X8) | 0 | 0 | 0 |
| rbac_test.go | 1 | 1 (X11) | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| traefik_test.go | 8 | 1 (T8) | 5 (T2, T4–T7) | 0 | 1 (T3) | 0 | 0 | 0 | 1 (T1) |
| client_test.go | 14 | 14 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| rpc_test.go | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Total | 66 | 24 | 17 | 4 | 9 | 7 | 4 | 0 | 1 |

No test is COVERED as a whole: the only e2e tests of these routers that run are the two of APISIX, and they cover one row of X2 and part of X6 and X8.

**Tests split over more than one group.** M1 (CP-AMB1, G-AMB1, G-NOOP, one row dropped), X2 (G-X1, covered, SC-X1), X6 (G-X2, CP-X1, SC-X1, G-NOOP), X8 (CP-X1, SC-X1), T3 (G-T1, CP-T1), S3, S4, S5, S8 (pure, and CP-SMI1 for the call), A2, A4, A8, A15 (pure, and a row of CP-AM1 or CP-AM2).

**Pure groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| G-NOOP | S1, S9, S10, A9, A10, M2, M3, X1, X7, X9, X10, T2, T4, T5, T6, T7 (rows of M1 and X6) | 16 |
| S2 alone | S2 | 1 |
| G-SMI1 | S3, S8 | 2 |
| G-SMI2 | S4, S5 | 2 |
| G-AM1 | A2, A4, A6, A7 | 4 |
| G-AM2 | A8, A15 | 2 |
| G-AMB1 | rows of M1; M4 and M5 as they are | 0 + 2 |
| G-X1 | X2; X3, X4, X5 as they are | 1 + 3 |
| G-X2 | X6 | 1 |
| G-T1 | T3 (a row for T1); T8 as it is | 1 + 1 |
| as they are | X11, P1–P14, R1–R3 | 18 |

**Cluster groups and the tests each takes.**

| Group | Tests named first | Rows of other tests |
|---|---|---|
| CP-SMI1 | S7 | S3, S4, S5, S8 |
| CP-AM1 | A1, A3 | A2, A4, A7 |
| CP-AM2 | A11, A12 | A8, A15 |
| CP-AMB1 | M1 | |
| CP-X1 | X8 | X2, X6 |
| CP-T1 | | T3 |
| SC-SMI1 | S6 | |
| SC-AM1 | A5, A13, A14 | |
| SC-X1 | | X2, X6, X8 |

**Fake Kubernetes today.**
- **42 tests use one**: all 10 of SMI (the SDK's fake clientset; a recorder on a kube fake), all 15 of App Mesh (the dynamic fake; the same recorder), M1–M3 (a hand-written client; the same recorder), X1, X2, X6–X10 and T1–T7 (the hand-written dynamic client of `mocks`). Of these, 16 build it and never call it: the second PURE column without X7. X7 calls it for a deletion it does not look at, and T1 calls it and asserts nothing.
- **24 tests use none and are kept as they are**: M4, M5, X3, X4, X5, X11, T8, P1–P14, R1–R3. T8 names `mocks.FakeService`, a plain struct, and needs one line changed when that package is removed. M5 should restore the default it changes (C2). The 17 plugin tests mock a plugin's RPC, which is not Kubernetes.
- **Removing the two `mocks` packages touches files outside my list**: `utils/apisix/apisix_test.go` and `rollout/trafficrouting_test.go:721, :745`.

## 7. Not determined

- **The upstream CRDs of App Mesh, Ambassador (Emissary) and Traefik.** They are not in the repository or the module cache and I had no network. Not determined: their size; which of the unit-test objects they refuse (A6's five routers, a `virtualRouterRef` without name, a TraefikService without `spec`); whether Emissary's CRDs work without its conversion webhook. Whether a hand-written CRD that stores anything is acceptable is the maintainer's call.
- **Whether the TrafficSplit CRD as it was before `b1a1e155` works on Kubernetes 1.34 to 1.37**, and whether the two skipped SMI tests pass with it: four served versions, storage `v1alpha4`, no conversion, strings as weights at `v1alpha1`. Read from the old file, not tried.
- **Whether TestAppMeshCanaryRollout passes once the CRDs exist.** Its manifest has a cluster-scoped `Mesh` and an image that is pulled every time.
- **Whether an ApisixRoute without `spec` is accepted** by the CRD in CI. The schema does not require it [read]; not tried.
- **Whether the garbage collector removes a TrafficSplit or a header route whose owner was never created**, and how fast. It decides whether CP-SMI1 and CP-X1 need a Rollout in the cluster; I assumed they do.
- **How a component test gets a failing write.** The fault transport around the test's own client, or a client restricted by RBAC through impersonation: neither exists in the harness, neither was tried. Until one does, the injected-error rows are scenarios or are dropped.
- **Whether a serial test may change a process-wide API version** (`defaults.SetSMIAPIVersion` and the like) while the controller runs in the same process. It decides whether the v1alpha2/v1alpha3, v3alpha1 and `traefik.containo.us` rows can be on a cluster at all.
- **Every duration of a suggested test**, and whether the ordering assertions of SC-X1 (c) and SC-AM1 are stable when `SetWeight` and `UpdateHash` run on every pass.
- **Whether B8 (the copied rules) and B9 (the empty match list) are defects.** The first is what the code does [probe]; what APISIX makes of two routes with the same match is outside this repository. The second rests on the CRD's `minItems`, read and not tried.
- **Whether the plugin tests' `go build` at test time is wanted in CI.** They pass here and take 8.3 s together.
- **Tests under `-race` and `-shuffle`.** I ran neither; C1 and C2 show that order matters for two tests. The unit tests are run without either (`Makefile:331`).
