# Seeded bugs: the outgoing unit tests of utils, the metric providers and the dashboard server against what remains

Each patch puts one mistake into the code of `utils/*`, `metricproviders/job`
or `server`. The question they answer: is a mistake that the tests which are
to be deleted would have caught still caught?

The patches are `p6-*` in `test/e2e/seeded-bugs/`, 32 in all. They were not
chosen: 40 blocks of code were drawn at random (seed 20261201) from the 176
blocks that the 28 outgoing unit tests execute (the nine tests that go
without a replacement were left out of the draw), and one mistake was
written into each by an agent that was given the blocks and not the tests.
Eight blocks got no patch: a log line, and switches and returns of the
Ingress wrapper where any change does not compile or does nothing.
`test/e2e/seeded-bugs/README.md` says what each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 28 outgoing tests that have a replacement | `go test` of the mutated package and of every package that imports it, locally, at `4bc49640` |
| Unit tests that remain | every other unit test of those packages | the same run |
| Tests on a cluster | the whole e2e suite | fork run 46602831552, commit `6cb1aa51`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch; six jobs whose cluster could not be set up (a download of k3s failed) ran again in 46607461648 (`50e2b7e2`) |

The packages were tested in one go. Where a patch made a test binary die,
the tests of that package were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed for it. Four failures on the cluster are not counted, because the
patch cannot reach the test and the test failed for a reason of its own;
each of those tests was made sound afterwards (`76085395`) and then passed
five times on each of four Kubernetes versions (fork run 46608361687):

- `TestRolloutRevisionHistoryLimit`, with `p6-12` and `p6-24`: two versions
  applied in the same second (see `TestReplicaSetsToCleanUpCreatedInTheSameSecond`);
- `TestRolloutExperimentsEndWhenTheCanaryMovesOn`, with `p6-30`: the state it
  polled for lasted 10 ms;
- `TestPluginBinaryShowsARollout`, with `p6-16`: client-go's lines about
  watches the command stops.

## Result

- The unit tests that go catch **19** of the 32.
- Of those 19, the unit tests that remain catch **10**. **7** are caught on
  a cluster and by no unit test: `p6-05`, `p6-06`, `p6-10`, `p6-15`, `p6-29`,
  `p6-38` and `p6-39` (for `p6-39` the run fails because the controller
  panics as it starts). The other **2**, `p6-30` and `p6-36`, are caught by
  nothing now: they are in the extensions/v1beta1 branches of the Ingress
  wrapper, whose subtests the maintainer accepted dropping on 2026-12-01; no
  supported Kubernetes version serves that API.
- Of the **13** that the unit tests that go do not catch, the unit tests that
  remain catch **3** (`p6-01`, `p6-23`, `p6-24`), and **5** are caught on a
  cluster and by no unit test (`p6-14`, `p6-16`, `p6-20`, `p6-35`, `p6-40`;
  for `p6-20` the run fails because the five APISIX tests skip, which the
  check of skips does not allow). `p6-16` is the mistake in the wrapper of
  `CreateWithCollisionCounter` that the unit table cannot see:
  `TestCreateWithCollisionCounterNumbersAndTakesBackRuns`, written for it,
  catches it.
- The other **5** were caught by nothing, before the migration or after it:
  `p6-04`, `p6-07`, `p6-09`, `p6-22` and `p6-37`. Each has a test now,
  written after these runs: four steps or tests on a cluster (`d351e84b`;
  fork run 46609024058 ran the Job provider and TargetGroupBinding tests
  with each of the four patches, and each patch failed exactly the test
  written for it; without the patches they passed three times on each of
  four Kubernetes versions, run 46609005429) and a unit test (`662787cb`;
  checked locally with and without the patch). In the table they are marked "added after
  the run".
- So 30 of the 32 are caught now, and the 2 that are not are the two in the
  extensions/v1beta1 code that was dropped with the maintainer's acceptance.

## What `p6-39` showed

With `p6-39` the controller takes, as the Istio primary-cluster Secret, a
Secret of its namespace that is not labelled as one. The Secret it found had
no data entry; `getKubeClientConfig` then returns no config and no error,
and `GetPrimaryClusterDynamicClient` calls a method of the nil config. The
patch only makes such a Secret easy to reach: a Secret labelled
`istio.argoproj.io/primary-cluster=true` without data does the same without
the patch: `TestIstioPrimaryClusterSecretWithoutData`, a known failure,
panicked in the same line in 3 of 3 passes without the patch (fork run
46610692837). The plan is
`test/migration-reports/fix-plans/istio-primary-cluster-secret-without-data-panics.md`.

## The table

"none" in the cluster column means that the whole suite passed with the
patch. Where a patch made tests fail for its own reason, the first three
are named.

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `p6-01-job-id-ignores-errors` | After a job measurement ends in Error, the next measurement's job gets the same name as the errored one, so the provider picks up the old job as a duplicate create instead of starting a new one. | none | `metricproviders/job:TestTheJobOfAMeasurement`, `metricproviders/job:TestTheNameOfTheJob` | none |
| `p6-02-job-namespace-check-inverted` | Without a configured job namespace, metric jobs are created with no namespace and fail; with one configured, they still go to the AnalysisRun's namespace. | `metricproviders/job:TestJobNameWithin63characters`, `metricproviders/job:TestRun` | `metricproviders/job:TestTheJobOfAMeasurement` | `TestAnalysisRunFailedMetricEndsTheOther`, `TestBlueGreenAbortAndUpdate`, `TestBlueGreenAnalysis` and 22 more |
| `p6-03-job-labels-from-annotations` | The labels set in the metric's job metadata are not put on the job; the job gets the metadata's annotations as labels instead. | `metricproviders/job:TestRun` | `metricproviders/job:TestNewMetricJobWritesIntoTheMetric`, `metricproviders/job:TestTheJobOfAMeasurement` | `TestJobProviderCreatesTheJobOfAMeasurement`, `TestRolloutWithExperimentAndAnalysis` |
| `p6-04-run-ignores-custom-kubeconfig` | With a custom job kubeconfig, metric jobs carry an owner reference to an AnalysisRun that does not exist in the job's cluster, so that cluster's garbage collector can delete them while they run. | none | none | `TestJobProviderWithAJobKubeconfigMakesJobsWithoutAnOwner (added after the run)` |
| `p6-05-existing-job-get-check-inverted` | When the measurement's job already exists (for example after a controller restart), the measurement is marked Error instead of the job being adopted. | `metricproviders/job:TestRunCreateCollision` | none | `TestJobProviderCreatesTheJobOfAMeasurement` |
| `p6-06-job-owner-uid-check-inverted` | A job left by an earlier attempt of the same AnalysisRun makes the measurement Error, while a same-named job owned by another run is adopted as this run's. | `metricproviders/job:TestRunCreateCollision` | none | `TestAnalysisRunFailedMetricEndsTheOther`, `TestBlueGreenAbortAndUpdate`, `TestCanaryBackgroundAnalysisLongRunningJob` and 2 more |
| `p6-07-terminate-default-namespace` | Terminating a measurement whose metadata names only the job deletes it from the controller's job namespace instead of the AnalysisRun's, so the job keeps running while the measurement is marked terminated. | none | none | `TestJobProviderTerminatesTheJobOfAMeasurement (added after the run)` |
| `p6-08-job-name-lookup-always-errors` | Every job measurement turns to Error with 'job metadata reference missing' on its first resume or terminate, although the job's name was recorded. | `metricproviders/job:TestTerminateError`, `metricproviders/job:TestTerminateMeasurement` | `metricproviders/job:TestResumeCompletedJob`, `metricproviders/job:TestResumeErrorJob`, `metricproviders/job:TestResumeFailedJob` and 4 more | `TestAnalysisRunFailedMetricEndsTheOther`, `TestBlueGreenAbortAndUpdate`, `TestBlueGreenAnalysis` and 21 more |
| `p6-09-job-delete-orphans-pods` | Deleting a metric job, on terminate or garbage collection, leaves its pods behind instead of deleting them with the job. | none | none | `TestJobProviderTerminateDeletesThePodsOfTheJob (added after the run)` |
| `p6-10-job-delete-notfound-is-error` | Terminating or garbage-collecting a job that is already gone fails with a not-found error instead of succeeding. | `metricproviders/job:TestTerminateMeasurement` | none | `TestJobProviderTerminatesTheJobOfAMeasurement` |
| `p6-12-job-gc-sort-reversed` | Job garbage collection deletes the newest jobs of a metric and keeps the oldest ones. | `metricproviders/job:TestGarbageCollect` | `metricproviders/job:TestGarbageCollectionOfJobsCreatedInTheSameSecond`, `metricproviders/job:TestWhichJobsGarbageCollectionDeletes` | `TestJobProviderGarbageCollectsTheOldestJobs` |
| `p6-13-job-gc-limit-compare-inverted` | Old metric jobs are never garbage-collected, however many there are beyond the limit. | `metricproviders/job:TestGarbageCollect` | `metricproviders/job:TestGarbageCollectionOfJobsCreatedInTheSameSecond`, `metricproviders/job:TestWhichJobsGarbageCollectionDeletes` | `TestJobProviderGarbageCollectsTheOldestJobs` |
| `p6-14-set-image-swaps-rollout-container` | Setting an image through the API server looks for a rollout named after the container, and a container named after the rollout, so the request fails or changes the wrong rollout. | none | none | `TestDashboardSetImageAndUndoAnswerWithTheRolloutAsStored`, `TestDashboardSetImageAndUndoReportWhatIsNotThere` |
| `p6-15-create-closure-uses-base-run` | When an AnalysisRun's name is already taken by a finished or different run, creating the run fails with not found instead of creating it as name.1. | `utils/analysis:TestCreateWithCollisionCounter` | none | `TestBlueGreenPrePromotionFail`, `TestCreateWithCollisionCounterNumbersAndTakesBackRuns`, `TestRolloutAnalysisRunsFollowTheCanary` and 1 more |
| `p6-16-get-closure-uses-base-name` | When the rollout's own running AnalysisRun already exists as name.1 (stale cache), the controller creates another run, name.2, instead of reusing it. | none | none | `TestCreateWithCollisionCounterNumbersAndTakesBackRuns` |
| `p6-17-owner-ref-check-inverted` | No AnalysisRun can be created for a rollout or an experiment: every create fails with 'Supplied run does not have an owner reference'. | `utils/analysis:TestCreateWithCollisionCounter`, `utils/analysis:TestCreateWithCollisionCounterError`, `utils/analysis:TestCreateWithCollisionCounterNoController` and 1 more | `utils/analysis:TestCreateWithCollisionCounterTakesOrNumbersARun` | `TestAnalysisWithArgs`, `TestAnalysisWithSecret`, `TestAnalysisWithSharedSecret` and 47 more |
| `p6-18-collision-count-starts-at-zero` | When an AnalysisRun's name is taken, the run is created as name.0 instead of name.1. | `utils/analysis:TestCreateWithCollisionCounter` | `utils/analysis:TestCreateWithCollisionCounterTakesOrNumbersARun` | `TestCreateWithCollisionCounterNumbersAndTakesBackRuns`, `TestRolloutAnalysisRunsFollowTheCanary` |
| `p6-19-already-exists-check-inverted` | When an AnalysisRun's name is already taken, creating the run fails with AlreadyExists instead of reusing the running run or picking a numbered name. | `utils/analysis:TestCreateWithCollisionCounter`, `utils/analysis:TestCreateWithCollisionCounterError`, `utils/analysis:TestCreateWithCollisionCounterStillRunning` | `utils/analysis:TestCreateWithCollisionCounterTakesOrNumbersARun` | `TestBlueGreenPrePromotionFail`, `TestCreateWithCollisionCounterNumbersAndTakesBackRuns`, `TestExperimentAdoptsAnalysisRun` and 6 more |
| `p6-20-apisix-version-first-part` | APISIX routes are requested at API version 'apisix.apache.org' instead of 'v2', so APISIX traffic routing cannot read or update them. | none | none | the run fails: the five APISIX tests skip, which the check of skips does not allow |
| `p6-21-tgb-resource-singular` | TargetGroupBindings are listed under a resource name that does not exist, so ALB target group verification fails for every service. | `utils/aws:TestGetTargetGroupBindingsByService` | `rollout:TestTargetGroupReadsAskTheCluster`, `utils/aws:TestGetTargetGroupBindingsGVR` | `TestPluginBinaryWatchesARolloutUntilItsTimeout`, `TestTargetGroupBindingsOfAServiceAreReadFromTheCluster` |
| `p6-22-tgb-lookup-drops-decode-error` | One TargetGroupBinding in the namespace that cannot be decoded hides all bindings of the service without an error, so target group verification is silently skipped. | none | none | `TestTargetGroupBindingsOfAServiceAreReadFromTheCluster (added after the run)` |
| `p6-23-tgb-skips-undecodable` | A TargetGroupBinding that cannot be decoded is skipped silently instead of failing the lookup of the service's bindings. | none | `utils/aws:TestTargetGroupBindingsOfAService` | none |
| `p6-24-tgb-unmarshal-error-dropped` | A TargetGroupBinding whose fields have the wrong types is accepted half-decoded instead of being reported as an error. | none | `utils/aws:TestTargetGroupBindingsOfAService` | none |
| `p6-29-ingress-patch-error-dropped` | A failed patch of a networking/v1 Ingress (ALB annotations, NGINX canary weight) is reported as success, so the controller believes the traffic weight was set. | `utils/ingress:Test_IngressWrapPatch` | none | `TestALBIngressPatchIsTriedAgain`, `TestALBRouterPatchThatIsRefused`, `TestIngressWrapperAnswersWithTheIngressAsStored` and 1 more |
| `p6-30-legacy-ingress-patch-check-inverted` | A failed patch of an extensions/v1beta1 Ingress is reported as success, and a successful one returns no Ingress. | `utils/ingress:Test_IngressWrapPatch` | none | none |
| `p6-34-ingress-create-switches-on-object-mode` | Creating an Ingress picks the API version from the Ingress passed in instead of the controller's ingress mode, so an Ingress built for the other version is sent through that version's client. | `utils/ingress:Test_IngressWrapCreate` | `utils/ingress:TestWhatAWrapperOfNoModeDoes` | none |
| `p6-35-ingress-create-namespace-from-object` | The NGINX canary Ingress (networking/v1) is created in the namespace written on the Ingress object, which the controller leaves empty, instead of the rollout's namespace, so creating it fails. | none | none | `TestCanarySetCanaryScale`, `TestCanaryToBlueGreen`, `TestIngressCanaryIngressRecreated` and 10 more |
| `p6-36-legacy-ingress-create-sends-update` | Creating an extensions/v1beta1 canary Ingress sends an update for an Ingress that does not exist yet, so it fails with not found. | `utils/ingress:Test_IngressWrapCreate` | none | none |
| `p6-37-virtualservice-default-version` | With the controller set to another Istio API version, VirtualServices are still read and written at v1alpha3. | none | `utils/istio:TestVirtualServicesAtTheConfiguredVersion` (added after the run) | none |
| `p6-38-primary-secret-default-namespace` | The Istio primary-cluster secret is looked for in the 'default' namespace instead of the controller's, so multicluster Istio falls back to the local cluster. | `utils/istio:TestGetPrimaryClusterDynamicClient` | none | `TestIstioPrimaryClusterSecretOfAllNamespaces`, `TestIstioPrimaryClusterSecretOfTheNamespace` |
| `p6-39-primary-secret-selector-not-equals` | A secret in the controller's namespace that is not labelled as the Istio primary cluster is taken as the primary-cluster kubeconfig. | `utils/istio:TestGetPrimaryClusterDynamicClient` | none | the run fails: the controller panics as it starts (`utils/istio/multicluster.go:30`), before any test |
| `p6-40-rs-pods-field-selector` | Listing a ReplicaSet's pods sends its selector as a field selector, which the API server rejects, so ephemeral metadata is no longer applied to the pods of existing ReplicaSets. | none | none | `TestBlueGreenOldReplicaSetWithAnUnreadableDeadline`, `TestBlueGreenPreviewReplicaCountScaledWhileItWaits`, `TestBlueGreenScaleDownDelayAndRollbackInsideIt` and 16 more |
