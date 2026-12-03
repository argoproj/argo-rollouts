# Seeded bugs: the old tests of `experiments/` against their replacements

Forty patches, `test/e2e/seeded-bugs/exp-*.patch`, each put one mistake into
code that the unit tests of the `experiments` package execute. The question
they answer: is a mistake that the old tests would have caught still caught?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Old unit tests | the 62 tests in the five files that are to be deleted | `go test ./experiments`, locally, commit `312a36ea` |
| New unit tests | the tests in `experiments/logic_test.go` | the same run |
| Tests on a cluster | `go test -run ^TestExperiment ./test/e2e`: the 26 new tests and the 5 that were there | fork run 46198007327, commit `4190bf35`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

A cluster test counts as catching a patch when it failed on every attempt.

## Result

- The old unit tests catch **32** of the 40 patches.
- Every one of those 32 is caught by a replacement: 10 by a new unit test (`exp-01`, `exp-02`, `exp-03`, `exp-04`, `exp-05`, `exp-08`, `exp-11`, `exp-31`, `exp-39`, `exp-40`), and the other 22 by tests on a cluster (`exp-14`, `exp-15`, `exp-16`, `exp-18`, `exp-19`, `exp-20`, `exp-21`, `exp-22`, `exp-23`, `exp-24`, `exp-25`, `exp-26`, `exp-27`, `exp-28`, `exp-29`, `exp-30`, `exp-32`, `exp-33`, `exp-34`, `exp-36`, `exp-37`, `exp-38`).
- **8** patches that the old tests miss are caught by a replacement: 6 by a new unit test (`exp-06`, `exp-07`, `exp-09`, `exp-10`, `exp-12`, `exp-13`) and 2 by tests on a cluster (`exp-17`, `exp-35`).
- No patch is caught by nothing.
- 10 patches are caught by no test on a cluster (`exp-01`, `exp-02`, `exp-04`, `exp-06`, `exp-07`, `exp-09`, `exp-10`, `exp-12`, `exp-13`, `exp-39`). Each is a mistake in a decision that a new unit test catches.

## What to keep in mind

- The patches were written by the author of the replacements, from the code
  and from what the old tests assert. They are a sample, not a mutation run
  over the package.
- The local runs are from the commit before the fix of `scaleTemplateRS`
  (`1967f909`); the patches were made again at `a7162794` for the cluster
  run, with the same textual changes.
- With some patches an old test panics, and a panic ends the run of the old
  tests there. The list of old tests is then not complete; that the old tests
  catch the patch is established all the same.
- `exp-35` makes the controller dereference a ReplicaSet that is not there.
  The controller recovers and retries. Every failed attempt of a cluster
  test under this patch carries the harness's message that the controller
  recovered from a panic in the test's namespace.
- `exp-08` took 26 minutes on the cluster: seven tests wait 90 seconds for an
  Experiment whose duration is over to end, three times each.
- Three cluster tests failed on some attempts only, under a patch that is
  not about them: `TestExperimentReplicaSetGetError` under `exp-27` (one of
  two attempts), `TestExperimentWithServiceNameAndScaleDownDelay` under
  `exp-29` (one of two) and `TestExperimentReplicaSetNameCollisionLeavesTheFirstAlone`
  under `exp-35` (two of three, on the panic check). They are not counted.

## The table

| Bug | What it breaks | Old unit tests that fail | New unit tests that fail | Tests on a cluster that fail |
|---|---|---|---|---|
| `exp-01-required-analysis-done-ignored` | An experiment whose templates still run does not end when its required analyses have succeeded. | `TestCompleteExperimentOnSuccessfulRequiredAnalysisRun` | `TestCalculateStatusPhase` | none |
| `exp-02-analysis-failure-ignored-while-running` | A failed, errored or inconclusive analysis does not end an experiment whose templates still run. | `TestAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestClusterAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestInnerAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestInnerClusterAnalysisTemplateNotFoundShouldFailTheExperiment` | `TestCalculateStatusPhase` | none |
| `exp-03-available-at-never-set` | status.availableAt is never set, so the duration never starts and no analysis is started. | `TestSetAvailableAt` | `TestCalculateStatusPhase` | `TestExperimentAdoptsAnalysisRun`, `TestExperimentAnalysisRun`, `TestExperimentAnalysisRunCreateError`, `TestExperimentAnalysisRunMissingFromCache` and 12 more |
| `exp-04-required-analysis-not-awaited` | When the duration is over, an experiment does not wait for a required analysis that still runs. | `TestAssessAnalysisRunStatusesAfterTemplateSuccess` | `TestCalculateStatusPhase` | none |
| `exp-05-failed-template-reported-as-error` | A template that failed puts the experiment in Error instead of Failed. | `TestEnterTimeoutDegradedState` | `TestCalculateStatusPhase` | `TestExperimentTemplateNeverAvailable` |
| `exp-06-template-without-status-ignored` | A template that has no status yet does not keep the experiment Pending. | none | `TestCalculateStatusPhase` | none |
| `exp-07-pending-analysis-reported-pending` | A pending analysis makes the experiment Pending instead of Running. | none | `TestCalculateStatusPhase` | none |
| `exp-08-requeue-ignores-duration` | The experiment is not looked at again when its duration is over. | `TestRequeueAfterDuration` | `TestCalculateEnqueueDuration` | `TestExperimentScaleDownDelay`, `TestExperimentScaleDownError`, `TestExperimentWithDryRunMetrics`, `TestExperimentWithMeasurementRetentionMetrics` and 3 more |
| `exp-09-requeue-while-terminating` | A terminating experiment is still requeued for its duration and deadline. | none | `TestCalculateEnqueueDuration` | none |
| `exp-10-requeue-not-the-earlier` | With a duration and a progress deadline, the experiment is requeued for the duration even when the deadline is earlier. | none | `TestCalculateEnqueueDuration` | none |
| `exp-11-instance-id-not-on-run` | The AnalysisRun of an experiment does not get the controller's instance ID. | `TestCreateAnalysisRunWithInstanceID`, `TestCreateAnalysisRunWithMetadataAndDryRun`, `TestCreateAnalysisRunWithMetadataAndDryRunWithClusterScope` | `TestNewAnalysisRunCarriesTheExperiment` | `TestExperimentAnalysisRun`, `TestExperimentAnalysisRunMissingFromCache`, `TestExperimentClusterAnalysisTemplate`, `TestExperimentFailedAnalysis` and 3 more |
| `exp-12-foreign-replicaset-taken-as-own` | A ReplicaSet of the wanted name that another object controls is taken for the experiment's own. | none | `TestReplicaSetSemanticallyEqual` | none |
| `exp-13-replicaset-of-other-template-taken` | A ReplicaSet of the wanted name that is annotated for another template is taken for this template's. | none | `TestReplicaSetSemanticallyEqual` | none |
| `exp-14-run-before-available` | The AnalysisRun is created before the experiment is available. | `TestDontStartAnalysisRunIfNotAvailable` | none | `TestExperimentAnalysisTemplateMissing`, `TestExperimentTemplateNeverAvailable` |
| `exp-15-progress-deadline-never-fires` | A template whose pods never become available is never marked Failed. | `TestEnterTimeoutDegradedState` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentTemplateNeverAvailable` |
| `exp-16-invalid-spec-message-not-replaced` | The InvalidSpec condition keeps its first message when the spec becomes invalid for another reason. | `TestUpdateInvalidSpec` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentInvalidSpec` |
| `exp-17-deleted-experiment-reconciled` | An experiment that is marked for deletion is still reconciled. | none | none | `TestExperimentControllerQuiet` |
| `exp-18-terminate-does-not-reach-run` | spec.terminate does not terminate the experiment's AnalysisRuns. | `TestTerminateAnalysisRuns` | none | `TestExperimentTerminate` |
| `exp-19-no-scale-down-delay` | The ReplicaSet of a finished experiment gets no scale-down deadline and is scaled down at once. | `TestAddScaleDownDelayToRS`, `TestAssessAnalysisRunStatusesAfterTemplateSuccess` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentScaleDownDelay` |
| `exp-20-scale-down-delay-not-removed` | The scale-down deadline stays on the ReplicaSet when scaleDownDelaySeconds is set to zero. | `TestRemoveScaleDownDelayFromRS` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentScaleDownDelay` |
| `exp-21-service-deleted-while-pods-run` | The Service of a template is deleted as soon as the experiment is over, while its pods still run. | `TestScaleDownRSAfterFinish` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentScaleDownDelay` |
| `exp-22-service-name-ignored` | The Service is named after the ReplicaSet even when the template asks for a name. | `TestDeleteOutdatedService`, `TestFailServiceCreation`, `TestServiceInheritPortsFromRS`, `TestServiceNameSet` | none | `TestExperimentScaleDownDelay`, `TestExperimentServiceCreateError`, `TestExperimentServices`, `TestExperimentWithMultiportServiceAndScaleDownDelay` and 1 more |
| `exp-23-service-port-name-dropped` | The port of the Service does not get the name of the container port. | `TestServiceInheritPortsFromRS` | none | `TestExperimentServices`, `TestExperimentWithMultiportServiceAndScaleDownDelay` |
| `exp-24-service-kept-when-no-longer-asked-for` | The Service of a template is not deleted when the template no longer asks for one. | `TestDeleteServiceIfServiceFieldNil` | none | `TestExperimentServices` |
| `exp-25-run-missing-from-cache-is-lost` | An AnalysisRun that the cache does not have is reported lost without asking the API server. | `TestAnalysisRunMissingFromCacheFallsBackToAPI` | none | `TestExperimentAnalysisRunMissingFromCache` |
| `exp-26-replicaset-missing-from-cache-is-error` | A ReplicaSet that exists and that the cache does not have is an error, without asking the API server. | `TestReplicaSetAlreadyExistsMissingFromCacheFallsBackToAPI` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentReplicaSetMissingFromCache`, `TestExperimentReplicaSetMissingFromCacheGetError` |
| `exp-27-scale-conflict-is-error` | A conflict when scaling the ReplicaSet puts the template in Error instead of being retried. | `TestFailAddScaleDownDelayIsConflict` | none | `TestExperimentScaleUpConflict` (failed on some attempts only: `TestExperimentReplicaSetGetError`) |
| `exp-28-replicaset-create-error-not-recorded` | A refused creation of the ReplicaSet is not recorded in the template's status. | `TestClusterAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestFailReplicaSetCreation`, `TestNameCollision`, `TestNameCollisionWithEquivalentPodTemplateAndControllerUID` | none | `TestExperimentReplicaSetCreateError`, `TestExperimentReplicaSetMissingFromCacheGetError` |
| `exp-29-service-create-error-not-recorded` | A refused creation of the Service does not put the template in Error. | `TestFailServiceCreation` | none | `TestExperimentServiceCreateError` (failed on some attempts only: `TestExperimentWithServiceNameAndScaleDownDelay`) |
| `exp-30-run-create-error-not-recorded` | A refused creation of the AnalysisRun leaves the analysis Pending instead of in Error. | `TestAnalysisRunCreateError`, `TestAnalysisRunFailToResolveArg`, `TestAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestClusterAnalysisTemplateNotFoundShouldFailTheExperiment` and 2 more | none | `TestExperimentAnalysisRunCreateError`, `TestExperimentAnalysisTemplateMissing` |
| `exp-31-run-metadata-swapped` | The labels the experiment asks for on its AnalysisRuns are set with key and value swapped. | `TestCreateAnalysisRunWithMetadataAndDryRun`, `TestCreateAnalysisRunWithMetadataAndDryRunWithClusterScope` | `TestNewAnalysisRunCarriesTheExperiment` | `TestExperimentAnalysisRun`, `TestExperimentClusterAnalysisTemplate` |
| `exp-32-dry-run-not-passed` | The dry-run list of the experiment is not passed to its AnalysisRuns. | `TestCreateAnalysisRunWithMetadataAndDryRun` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentAnalysisRun`, `TestExperimentClusterAnalysisTemplate`, `TestExperimentWithDryRunMetrics` |
| `exp-33-missing-template-not-checked-early` | A missing AnalysisTemplate is not noticed before the experiment is available. | `TestAnalysisTemplateNotExists` | none | `TestExperimentAnalysisTemplateMissing` |
| `exp-34-scale-error-not-recorded` | A refused scaling of the ReplicaSet is not recorded in the template's status. | `TestFailAddScaleDownDelay` | none | `TestExperimentScaleDownError` |
| `exp-35-missing-replicaset-not-recreated` | A ReplicaSet that disappears while the experiment runs is not created again. | none | none | `TestExperimentReplicaSetCreateError`, `TestExperimentReplicaSetMissingFromCache`, `TestExperimentReplicaSetMissingFromCacheGetError`, `TestExperimentReplicaSetRecreated` (failed on some attempts only: `TestExperimentReplicaSetNameCollisionLeavesTheFirstAlone`) |
| `exp-36-existing-run-never-adopted` | An AnalysisRun that already exists under the wanted name is never taken over; a second one is created. | `TestAnalysisRunCreateCollisionSemanticallyEqual` | none | `TestExperimentAdoptsAnalysisRun` |
| `exp-37-run-status-not-followed` | The phase of a running AnalysisRun is not copied into the experiment's status. | `TestAnalysisRunMissingFromCacheFallsBackToAPI`, `TestAnalysisRunSuccessful` (the run of the old tests stopped at a panic: there may be more) | none | `TestExperimentAnalysisRun`, `TestExperimentAnalysisRunMissingFromCache`, `TestExperimentClusterAnalysisTemplate`, `TestExperimentFailedAnalysis` |
| `exp-38-transition-time-always-now` | The transition time of every template is set to now in every reconcile, so the status is written about once a second for ever. | `TestAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestAssessAnalysisRunStatusesAfterTemplateSuccess`, `TestClusterAnalysisTemplateNotFoundShouldFailTheExperiment`, `TestCreatenalysisRunWithClusterTemplatesAndTemplateAndInnerTemplates` and 6 more | none | `TestExperimentControllerQuiet`, `TestExperimentTemplateNeverAvailable` |
| `exp-39-two-replicasets-per-template-accepted` | Two ReplicaSets for one template are accepted; the last one listed wins. | `TestTemplateHasMultipleRS` | `TestReplicaSetsByTemplate` | none |
| `exp-40-inner-template-missing-ignored` | A template that refers to a template that does not exist is used without the missing one. | `TestInnerAnalysisTemplateNotFoundShouldFailTheExperiment` | `TestNewAnalysisRunResolvesTemplates` | `TestExperimentAnalysisTemplateMissing` |
