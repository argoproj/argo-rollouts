# Seeded bugs: the tests of `controller/` and `controller/metrics` before and after, and on a cluster

Two sets of patches under `test/e2e/seeded-bugs/`, for the same question
each: the tests of the package stood on fake clientsets and stand on none
now. Do they catch what they caught?

Every unit test was run on its own; a test that panics or does not end counts
as failing. A cluster test counts as catching a patch when it failed on every
attempt.

## The Manager (`ctl-*`)

Twenty patches. `ctl-01` to `ctl-15` were written by the author of the
change: each is a mistake in how the Manager runs (`controller/controller.go`),
in leader election, the start of the controllers, or what `Run` returns.
`ctl-16` to `ctl-20` are mutants of the independent review of the change
(`behaviour-analysis.md`); the name in brackets is the review's. `ctl-16` is
not in the Manager's code.

| Set | What | How |
|---|---|---|
| Unit tests before | the 12 tests of `controller/` at commit `2e5844a4`, the last before the change, on fake clientsets. "Before" is this branch and not upstream: 5 of the 12, and the code that returns errors where upstream ends the process, are of this branch | locally; where the change moved the line that a patch is about, the same mistake in the line as it was |
| Unit tests now | the 17 tests of `controller/`: the same 12 on the fixture without a fake clientset, and the five that are new | locally, commit `e67bab81` |
| e2e, controller inside the test binary | three quick tests that need the controllers to work: `TestControllerMetrics`, `TestServicesNobodyManages`, `TestIngressRepairedByItsRollout`. This controller runs without leader election | fork runs 46223515755 (`ctl-01` to `ctl-15`, commit `b96335c7`) and 46232517739 (`ctl-16` to `ctl-20`, commit `e67bab81`), Kubernetes 1.37, up to two reruns |
| e2e, controller as its own process | the same three tests against the controller binary, which runs with leader election | fork runs 46223520804 and 46232520726, the same commits |

### Result

- The tests on the fake clientsets catch **9** of the 20 patches. The tests now catch **18**: 8 of those 9 with the same tests, and 10 more with the new tests.
- One patch that was caught before is not caught now: `ctl-16`. It is the one that is not in the Manager's code; see below.
- On a cluster 5 of the 20 show: with the controller inside the test binary `ctl-13`, `ctl-16`, `ctl-17`, with the controller as its own process `ctl-10`, `ctl-11`, `ctl-16`, `ctl-17`.
- One patch is caught by nothing, and nothing can observe it: `ctl-04`.

### What to keep in mind

- The patches are a sample, not a mutation run over the package. The review
  ran 79 mutants of its own; its table is in `behaviour-analysis.md`.
- `ctl-16` makes the rollout controller panic when it has found Istio and
  starts its Istio workers. On the fake clientsets the Manager's tests ran
  that path in every test that ran a Manager, because the fake dynamic
  client answers every list, and three of them failed with the patch. The
  Manager of the new fixture gives the rollout controller a client whose
  every call fails, so it never finds Istio, and no test of this package
  fails. The patch is caught by `TestRun` of `rollout/trafficrouting/istio`,
  the package the code is in, whose tests stand on fake clientsets today.
- Most of the other patches are mistakes in what `Run` does when it cannot
  lead or stops leading. A healthy cluster does not take it there, which is
  why most of them pass on a cluster. The unit tests are what catches them.
- `ctl-09`, `ctl-15` and `ctl-18` let the controller lead under the Lease of
  another instance, or as another holder than itself. With one controller
  on the cluster nothing fails. Before the change no unit test caught them
  either: the fake clientset took any Lease. The lock of the new fixture
  keeps what it was asked for, and the new tests look.
- `ctl-10` and `ctl-11` ask for the Lease where there cannot be one. The
  controller binary then never leads, and every test that needs a controller
  waits until it gives up. `TestControllerMetrics` passes: the metrics
  endpoint answers whether or not the controller leads.
- `ctl-13` makes `Run` return as soon as the controllers are started, when
  there is no leader election. Before the review no unit test noticed, and
  with the controller inside the test binary every test failed.
  `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` catches it now.
- `ctl-04` removes the line that makes a leader give up the Lease when it
  cannot start its controllers. Today the start fails only when its context
  is done, and then the leader election stops anyway. No test can tell the
  difference, and by reading nor can a cluster.
- `ctl-16` does not go unnoticed on a cluster. The e2e cluster knows Istio's
  resources, so the rollout controller finds Istio and panics. With the
  controller inside the test binary the binary ends and every test of the
  run is reported failed at once. The controller binary does not come up:
  its health endpoint did not answer in the ten minutes the job waits, and
  the job failed before the tests.
- `ctl-17` leaves the informers of the kube factory unstarted, so the caches
  never sync and the Manager never starts its controllers. With the
  controller inside the test binary the harness fails the run after two
  minutes ("the controller did not log Started controller"); with the
  controller as its own process the tests that need one wait until they
  give up. Before the review no unit test caught it.
- `ctl-18`, `ctl-19` and `ctl-20` pass on a cluster both ways: there is one
  controller, the three tests do not need Istio, and informers that outlive
  the run are not seen by a test. The unit tests catch all three now, and
  caught none of them before.

### The table

| Patch | What it breaks | Unit tests before that fail | Unit tests now that fail | e2e, controller inside the test binary | e2e, controller as its own process |
|---|---|---|---|---|---|
| `ctl-01-empty-lease-namespace-accepted` | Leader election without a namespace for the Lease is not refused. | `TestRunReturnsLeaderElectionErrors` | the same | none | none |
| `ctl-02-unsynced-caches-not-an-error` | Caches that are not synced when the context is done are not an error: the manager says it started. | `TestRunReturnsErrorWhenCachesDoNotSync` | the same | none | none |
| `ctl-03-start-error-dropped-without-election` | Without leader election the error of starting is dropped. | `TestRunReturnsErrorWhenCachesDoNotSync` | the same | none | none |
| `ctl-04-failed-leader-keeps-the-lease` | The line that makes a leader give up the Lease when it cannot start its controllers is gone. Nothing can observe it: the start fails only when its context is done, and then the leader election is over anyway. | none | none | none | none |
| `ctl-05-start-not-waited-for` | With leader election Run does not wait for the start of the controllers to return before it reads its error. | `TestRunReturnsErrorWhenCachesDoNotSync` | the same | none | none |
| `ctl-06-healthz-server-not-shut-down` | Run returns without shutting the health server down. | `TestRunReturnsErrorWhenCachesDoNotSync`, `TestRunReturnsLeaderElectionErrors` | the same | none | none |
| `ctl-07-metrics-server-not-shut-down` | Run returns without shutting the metrics server down. | `TestRunReturnsErrorWhenCachesDoNotSync`, `TestRunReturnsLeaderElectionErrors` | the same | none | none |
| `ctl-08-lost-lease-is-an-error` | Run returns an error when the Lease is lost. | `TestRunReturnsNilWhenLeaseIsLost` | the same | none | none |
| `ctl-09-lock-name-without-instance-id` | The Lease is the one of a controller without an instance ID, whatever the instance ID. | none | `TestRunTakesTheLeaseOfItsInstance` | none | none |
| `ctl-10-lease-in-the-watched-namespace` | The Lease is looked for in the namespace the controller watches, not in the one of the leader election. | none | `TestRunTakesTheLeaseOfItsInstance` | none | `TestIngressRepairedByItsRollout`, `TestServicesNobodyManages` |
| `ctl-11-lease-name-and-namespace-swapped` | The Lease is asked for with its name as the namespace and its namespace as the name. | none | `TestManagerAsksItsCluster` | none | `TestIngressRepairedByItsRollout`, `TestServicesNobodyManages` |
| `ctl-12-istio-always-there` | The manager takes every cluster for one with Istio. | none | `TestManagerAsksItsCluster` | none | none |
| `ctl-13-single-instance-returns-at-once` | Without leader election Run returns as soon as the controllers are started. | none | `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` | `TestControllerMetrics`, `TestIngressRepairedByItsRollout`, `TestServicesNobodyManages` | none |
| `ctl-14-run-drops-its-error` | Run returns nil whatever kept it from leading. | `TestRunReturnsErrorWhenCachesDoNotSync`, `TestRunReturnsLeaderElectionErrors` | the same | none | none |
| `ctl-15-lock-holder-is-not-the-identity` | The Lease is asked for with another holder than the identity the manager made for itself. | none | `TestManagerAsksItsCluster` | none | none |
| `ctl-16-istio-workers-cannot-start` | [X01] The rollout controller panics when it has found Istio and starts its Istio workers. Not a mistake of the Manager: the Manager's tests ran this path on the fake clientsets and do not run it now. | `TestPrimaryController`, `TestPrimaryControllerSingleInstanceWithShutdown`, `TestRunReturnsNilWhenLeaseIsLost` | none | `TestControllerMetrics`, `TestIngressRepairedByItsRollout`, `TestServicesNobodyManages` | none ran: the controller did not come up |
| `ctl-17-kube-informers-not-started` | [S03] The Manager does not start the informers of its kube factory. | none | `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` | `TestMain` | `TestIngressRepairedByItsRollout`, `TestServicesNobodyManages` |
| `ctl-18-same-identity-for-every-instance` | [L08] Every Manager asks for the Lease as the same holder, whatever host and process it is. | none | `TestRunTakesTheLeaseOfItsInstance` | none | none |
| `ctl-19-istio-never-there` | [C17] The Manager takes every cluster for one without Istio. | none | `TestManagerAsksItsCluster` | none | none |
| `ctl-20-informers-without-stop-channel` | [S19] The informers of the kube factory are started with no stop channel: they outlive the run. | none | `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` | none | none |

## The metrics server (`met-*`)

Nine patches, each a mistake in a collector of the metrics server
(`controller/metrics`).

| Set | What | How |
|---|---|---|
| Unit tests before | the 21 tests of `controller/metrics` as they are upstream, their listers on informers of a fake clientset | locally, upstream commit `b8d4cc3e` |
| Unit tests now | the same 21, their listers over stores in memory | locally, commit `d98b9482` |
| e2e, controller inside the test binary | the same three tests as above. `TestControllerMetrics` asks the metrics endpoint for `/metrics` and checks that the answer is a 200 | fork run 46223524748, commit `b96335c7`, Kubernetes 1.37, up to two reruns |

### Result

- The tests catch the same **7** of the 9 patches before and now, with the same tests.
- Two patches are caught by nothing: `met-01` and `met-02`.
- None of the 9 shows in the three cluster tests: no e2e test reads what the metrics say.

### What to keep in mind

- Five of the patches make a collector list nothing (`met-03` to `met-07`).
  They are there for the one thing the change touched, the listers: a test
  that gets its objects from a lister fails when the lister has none, on the
  fake clientset and on the stores alike.
- `met-01` and `met-02` are wrong values of two gauges of a Rollout, its
  available replicas and its Paused phase. No test of the package fails
  with them, upstream or now.
- The review ran 50 mutants of its own on this package: the same tests fail
  for each of them before and now.

### The table

| Patch | What it breaks | Unit tests before that fail | Unit tests now that fail | e2e, controller inside the test binary |
|---|---|---|---|---|
| `met-01-available-replicas-are-all-replicas` | The gauge of available replicas of a Rollout shows all its replicas. | none | none | none |
| `met-02-paused-phase-from-progressing` | The gauge of the Paused phase of a Rollout is set when the Rollout is Progressing. | none | none | none |
| `met-03-no-rollout-listed` | The collector of Rollouts lists none. | `TestCollectRollouts` | the same | none |
| `met-04-no-analysisrun-listed` | The collector of AnalysisRuns lists none. | `TestCollectAnalysisRuns` | the same | none |
| `met-05-no-analysistemplate-listed` | The collector of AnalysisTemplates lists none. | `TestAnalysisTemplateDescribe` | the same | none |
| `met-06-no-clusteranalysistemplate-listed` | The collector of ClusterAnalysisTemplates lists none. | `TestAnalysisTemplateDescribe` | the same | none |
| `met-07-no-experiment-listed` | The collector of Experiments lists none. | `TestCollectExperiments` | the same | none |
| `met-08-failed-phase-from-error` | The gauge of the Failed phase of an AnalysisRun is set when the run is in Error. | `TestCollectAnalysisRuns` | the same | none |
| `met-09-experiment-info-is-zero` | The info gauge of an Experiment is 0. | `TestCollectExperiments` | the same | none |
