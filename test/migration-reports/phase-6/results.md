# Utils, the metric providers and the dashboard server: unit tests without fake clients, the calls on a cluster

The sixth step of the test migration took the last unit tests on fake
Kubernetes clients off them: those of `utils/*`, `metricproviders/*` and
`server`. This page says what changed, what shows that nothing was lost,
and what the work found.

## What changed

| | |
|---|---|
| Before | 299 unit tests (and one benchmark) in 17 packages. Those that read or wrote through a client did it on a fake clientset, a fake dynamic client, reactors, the fake event recorder of `utils/record`, the fake options of the kubectl plugin or the hand-written dynamic-client mock of `rollout/trafficrouting/apisix/mocks` |
| Stay | 262. Most were not on a fake and stay as they were. 33 stay with a changed body, each with its reason: the line that built a fake became a lister over a store in memory, a function in place of one client call, or a literal (`test/migration-reports/utils/body-exceptions.yaml`, `test/migration-reports/metricproviders/body-exceptions.yaml`; a `bodydiff` step in CI for each of `utils`, `metricproviders` and `server`) |
| Go | 37. 28 have their behaviour asserted elsewhere now. 9 go without a replacement, each accepted by the maintainer on 2026-12-01: the 5 tests of code that no caller used, which goes with them (`utils/controller` WatchResource, WatchResourceWithExponentialBackoff and processNextWatchObj; `utils/analysis` Worst; `utils/experiment` ReplicasetNameFromExperiment and GetCollisionCountForTemplate), and 4 tests of `utils/record` that asserted what the fake recorder did. The extensions/v1beta1 subtests of the four Ingress wrapper tests go too, also accepted: no supported Kubernetes version serves that API |
| New unit tests | 54, most in `*_logic_test.go` files: the Job a measurement asks for and its name, which Jobs garbage collection deletes, what Resume makes of a Job, which Secret the HTTP providers read, which AnalysisRun `CreateWithCollisionCounter` takes back or numbers, the pods a ReplicaSet controls, the Ingress wrapper of no mode, the plugin download and the config of a ConfigMap, the tolerant informers' decode and listers, the notifications of the event recorder, the TargetGroupBindings of a Service |
| Production code | Seams and extractions with no change of behaviour: `createWithCollisionCounter` (the create and the get as functions), `podsControlledBy`, `config.InitializeConfigFromConfigMap`, `downloadPlugins` with the Secret read as a function, a package variable for the Secret read of the Datadog, InfluxDB, New Relic and Wavefront providers, `jobsToDelete`, `targetGroupBindingsOfService`; `hack/gen-docs` builds its options without the fake ones and writes the same docs. The two independent reviews found no change of behaviour in them. Then the code that had no caller, and the fakes nothing used any more, were deleted (below) |
| Component tests | 25 new tests in `test/e2e`: the Job provider against the API server (create, a name that is taken, a write that is refused, terminate, garbage collection, a kubeconfig of its own), `CreateWithCollisionCounter` with a real client, AnalysisRuns with Datadog, InfluxDB and New Relic metrics against an HTTP server of the test, the dashboard's API server, the event recorder with the API server and a notification webhook, the Istio primary-cluster Secret, the Ingress wrapper, the TargetGroupBindings of a Service (on a CRD without a schema, `test/e2e/crds/targetgroupbinding.yaml`). Four are known failures for defects (below) and one runs only when asked for by name, because it ends the controller's process |
| Harness | Nothing new but the CRD; `E2E_COVERPKG` takes in the package `server`, so that the dashboard tests count for its coverage |

After the deletion no code outside the generated `pkg/client` uses a fake
clientset, a fake dynamic client or the fake options. The fake event
recorder was in production code (`utils/record/record.go`), so both
binaries of the project linked the fake Kubernetes clientset: `go list
-deps` of `cmd/rollouts-controller` and of `cmd/kubectl-argo-rollouts`
named 58 packages called `fake` before, and names none after.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 299 rows for the 299 tests; the tests the rows name exist. 9 are dropped, each accepted by the maintainer | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed without a reason | 33 bodies differ from upstream, each with its reason | the two `body-exceptions.yaml`, `bodydiff` steps in CI |
| The new tables catch mistakes in what they are about | 529 one-line mistakes written against them while they were made: 514 caught. Of the 15 that are not, 8 change nothing that can be seen (equivalent); 4 are in the read of a Secret through the client that each HTTP provider's seam replaces, which the scenarios run for Datadog, InfluxDB and New Relic; 2 are in New Relic's choice of a region, which only picks New Relic's own servers; and 1 is in the wrapper of `CreateWithCollisionCounter`, which only a real client reaches: `TestCreateWithCollisionCounterNumbersAndTakesBackRuns` was written for it and catches it (seeded bug `p6-16`) | the commits of the tables |
| Seeded bugs drawn at random from the code the outgoing tests execute | 32 patches. The tests that go catch 19; the unit tests that remain catch 10 of those, the cluster 7 more, and 2 are caught by nothing now: both in the extensions/v1beta1 code whose drop was accepted. Of the 13 the tests that go miss, the unit tests that remain catch 3, the cluster 5, and 5 were caught by nothing before or after: each has a test now (4 on a cluster, 1 unit) | `seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The 28 outgoing tests with a replacement were run one at a time for the blocks they execute: 176 blocks, 279 statements of nine packages. All of it is executed by a unit test that remains or on a cluster, but for 16 blocks with 20 statements: the extensions/v1beta1 branches of Patch, Update, Get and Create of the Ingress wrapper. The unit tests that remain leave 81 blocks on their own, the cluster suite 26 | `coverage-gap-after.txt` |
| Independent review | Two separate agents read the 28 outgoing tests against what their rows name, and the 33 changed bodies, and broke production lines to see which tests notice. Utils: 10 equivalent, 5 partial, 1 that asserted nothing. Job provider and server: 6 equivalent, 6 partial. None uncovered. No change of behaviour in the seams and extractions. Each gap is closed: three component tests and one unit test, and rows corrected | `behaviour-analysis.md` |
| The new cluster tests, repeated | Three passes each, reruns off, on four Kubernetes versions: all that are not held back pass every time (fork runs 46598359011 for the first 14, 46600152935 for the Job provider after its expectations were corrected, 46601740225 for the tests the reviews asked for, 46609005429 for the tests the seeded bugs asked for; there and in 46608361687 a job whose runner could not download k3s or gotestsum ran a second time) | fork runs |
| The whole suite | Before the deletion, with the new tests: passes on four Kubernetes versions, 347 tests, 24 of them skipped as the list of expected skips says (63 on the job whose controller runs outside the test binary); no test needed a second attempt. The step took 565, 505, 671 and 635 seconds (1.37, 1.36, 1.35, 1.34). The coverage above is from this run | fork run 46603384884, commit `2f8dfdb0` |
| The whole suite after the deletion | Passes on four Kubernetes versions, 350 tests, 25 of them skipped as the list says (64 on the external job); no test needed a second attempt. The tests took 450, 485, 698 and 530 seconds, the step with the build 599, 669, 884 and 582 (1.37, 1.36, 1.35, 1.34) | fork run 46611908450, commit `8fce5dc4` |
| Tests of this branch that were not sound | The seeded-bug run showed three tests that can fail for a reason of their own: `TestRolloutRevisionHistoryLimit` (two versions in the same second), `TestRolloutExperimentsEndWhenTheCanaryMovesOn` (a state that lasts 10 ms, polled for), `TestPluginBinaryShowsARollout` (client-go's lines about watches the command stops). Made sound in `76085395`, then five passes on each of four versions, reruns off, every one passed | fork run 46608361687 |

Statements of the nine packages whose outgoing tests the coverage gap is
about (`metricproviders/job`, `server/server.go`, `utils/analysis`,
`utils/apisix`, `utils/aws`, `utils/experiment`, `utils/ingress`,
`utils/istio`, `utils/replicaset`), without the tests of `controller`:

| Tests | Statements executed |
|---|---|
| Every unit test before the deletion | 2000 of 2267, 88.2% |
| Unit tests that remain | 1858 of 2267, 82.0% |
| The e2e suite (run 46603384884, Kubernetes 1.37) | 1581 of 2267, 69.7% |
| Unit tests that remain and the e2e suite | 2047 of 2267, 90.3% |

By package, unit tests before → unit tests after; unit tests after and
the e2e suite together: `metricproviders/job` 93.5% → 62.1%, together
94.8%; `server/server.go` 16.1% → 11.5%, together 41.1%; `utils/analysis`
93.8% → 91.8%, 95.6%; `utils/apisix` 100% → 60.0%, 100%; `utils/aws` 89.7%
→ 89.0%, 89.7%; `utils/experiment` 98.2% → 91.2%, 92.9% (the code without a
caller that is deleted counts here); `utils/ingress` 97.8% → 85.2%, 91.5%;
`utils/istio` 84.6% → 64.1%, 92.3%; `utils/replicaset` 96.3% → 96.1%,
97.8%.

## Defects that this work found

Nothing that the product does is changed by this step. Each defect below
that was confirmed on a cluster has a fix plan and a test that is held back
as a known failure; the others are pinned by a row that begins "What the
code does" or are listed here for the maintainer.

Confirmed on a cluster:

| Defect | Who it matters to | Plan and test |
|---|---|---|
| A Job of a measurement's name without a controller owner makes the Job metric panic in a goroutine of the analysis controller that recovers nothing: **the controller's process ends**, and by reading ends again each time it starts while the Job and the run are there. Anyone who may create Jobs in a namespace where a Job metric runs can stop the controller for every namespace it serves | every cluster with Job metrics, above all one shared by tenants | `fix-plans/job-metric-without-controller-owner-panics.md`; `TestAnalysisRunJobMetricNextToAJobOfItsNameWithoutAController` (by name only; fork run 46601069642 has the stack) and `TestJobProviderRunNextToAJobOfItsNameWithoutAController` |
| Garbage collection of one Job metric deletes the oldest Jobs of every metric of the run, a running one too; that metric's measurement then ends in Error | runs with two Job metrics, one of which measures often | `fix-plans/job-metric-garbage-collection-deletes-other-metrics-jobs.md`; `TestJobProviderGarbageCollectsTheJobsOfItsMetricOnly` |
| With a job namespace or a job kubeconfig, any Job of the measurement's name is taken as the measurement's: whoever may create Jobs there decides its result | controllers started with `ARGO_ROLLOUTS_ANALYSIS_JOB_NAMESPACE` or `ARGO_ROLLOUTS_ANALYSIS_JOB_KUBECONFIG` | `fix-plans/job-metric-in-a-job-namespace-adopts-any-job.md`; `TestJobProviderInAJobNamespaceTakesNoJobOfAnotherRun` |
| An Istio primary-cluster Secret without a data entry makes the controller panic as it starts, and again each time it starts while the Secret is there; a cluster-wide controller takes the first such Secret of any namespace | multi-cluster Istio users; in a cluster-wide install, anyone who may create a labelled Secret that is listed first | `fix-plans/istio-primary-cluster-secret-without-data-panics.md`; `TestIstioPrimaryClusterSecretWithoutData` (fork run 46610692837; seeded bug `p6-39` did the same through the controller) |

Pinned or read from the code, not confirmed on a cluster:

- Two versions of a Rollout made in the same second: the controller orders
  old ReplicaSets by creationTimestamp and then by name, so the revision
  history limit may delete the newer and keep the older
  (`TestReplicaSetsToCleanUpCreatedInTheSameSecond`; seen on a cluster as
  the cause of a test's failure).
- `CreateWithCollisionCounter` takes back a running AnalysisRun that was
  already told to terminate.
- Any error of the LIST in `DoesIstioExist` and `DoesApisixExist`, a 403
  too, means "not installed": a controller that may get but not list
  VirtualServices never starts its Istio informers.
- A primary-cluster Secret with two data entries: which kubeconfig is used
  changes at random from one call to the next (map order). One whose
  kubeconfig cannot be used gives a cluster ID and no client, and the
  controller silently uses its own cluster.
- One TargetGroupBinding in a namespace that does not decode fails the
  target-group verification of every Service of that namespace.
- A plugin whose sha256 does not match stays on disk; a sha256 that is not
  64 characters or is in capitals never matches.
- The tolerant decode of the informers loses every field that sorts after
  a value it cannot decode: for a malformed Rollout the whole status.
- Job metrics: metric names such as `Sleep_Job` or `x-` give Job names the
  API server refuses; Resume does not read a condition's status; Run writes
  the run's UID into the maps of the metric it is given.
- Datadog: with a `secretRef` name neither the environment nor the default
  Secret is tried, as the docs say they are. Wavefront: a series without
  points is measured as 0. New Relic and Wavefront: no result is Failed in
  one function and Error in another.
- The dashboard: an undo that the plugin skipped is answered like one that
  was done; `GetNamespace` swallows a refused cluster-wide list.
- `PassedDurations` of an Experiment with a duration it cannot parse: the
  Experiment never ends and is put back on the queue at once.

## What is left of the fakes

The generated fake clientset of the Rollouts API
(`pkg/client/clientset/versioned/fake`) stays: it is generated code that
users of the client may use. client-go's `record.FakeRecorder` (a channel
of strings) is used by tests of `utils/record`. The AWS SDK mocks, the
HTTP servers that stand in for metric providers and the RPC mocks of the
plugins are not Kubernetes.

## Files

- `behaviour-analysis.md`: the two independent reviews and what was done
  about each of their points.
- `seeded-bugs.md`: the 32 patches and what caught each.
- `coverage-gap-after.txt`: the blocks only the deleted tests executed.
- `../utils/body-exceptions.yaml`, `../metricproviders/body-exceptions.yaml`:
  why a kept test's body differs from upstream.
- `../fix-plans/job-metric-*.md`: the plans for the Job metric defects.
