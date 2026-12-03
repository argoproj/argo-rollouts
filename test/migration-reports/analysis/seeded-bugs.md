# Seeded bugs: the unit tests of `analysis/` before and after, and the tests on a cluster

Thirty patches, `test/e2e/seeded-bugs/ana-*.patch`, each put one mistake into
the code of the analysis controller. They answer two questions.

1. The unit tests of the package kept their names and, but for 16, their
   bodies, and lost the fake clientsets under them. Do they still catch what
   they caught?
2. What do the tests on a cluster catch, of these and beyond them?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests at the baseline | the 70 tests of `analysis/` and the tests of `utils/analysis/` as they are upstream, on fake clientsets | locally, upstream commit `b8d4cc3e` with the patch's change applied to the code as it is there |
| Unit tests now | the same 70 on the fixture without a clientset, `TestNewControllerSharedSecretMode`, and the tests of `utils/analysis/` | locally, commit `66a3f651` |
| Tests on a cluster | `go test -run Analysis ./test/e2e`: the tests of `analysis_controller_test.go` and every other e2e test with Analysis in its name | fork run 46214329333, commit `da0753d6`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

Every unit test was run on its own, so that a test that panics does not hide
the ones after it; a test that panics counts as failing. A cluster test counts
as catching a patch when it failed on every attempt.

## Result

- The unit tests as they were at the baseline, on fake clientsets, catch **27** of the 30 patches. The unit tests now catch **24**.
- Caught at the baseline and not by the unit tests now: `ana-22`, `ana-23`, `ana-24`. Tests on a cluster catch each of them.
- No patch is caught by the unit tests now that was not caught at the baseline.
- **3** patches that no unit test catches, then or now, are caught on a cluster (`ana-10`, `ana-11`, `ana-18`). No patch is caught by nothing.
- Tests on a cluster catch 26 of the 30 patches, 26 of them with a test of `analysis_controller_test.go`. Caught by the unit tests and by no test on a cluster: `ana-21`, `ana-26`, `ana-27`, `ana-28`.

## What to keep in mind

- `ana-01` to `ana-20` were written by the author of the cluster tests, from
  the code and from what the unit tests assert. `ana-21` to `ana-30` are
  mutants of the independent review (`behaviour-analysis.md`), which was
  looking for what the new fixture had lost; the name the review gave each is
  in brackets. They are a sample, not a mutation run over the package.
- Three patches change a line that moved: at the baseline the Secret read and
  the deletion of a run are calls in `analysis/analysis.go`; now they are
  functions that `NewController` sets (`analysis/controller.go`). For
  `ana-22`, `ana-23` and `ana-24` the baseline run has the same mistake in
  the line as it was there. The unit tests now replace those functions, so
  they cannot see a mistake inside them; that is what the tests on a cluster
  are for.

Tests that failed on some attempts only under a patch, and are not counted:

- `ana-26`: `TestAnalysisRunFailedMetricEndsTheOther`

## The table

| Patch | What it breaks | Unit tests at the baseline that fail | Unit tests now that fail | Tests on a cluster that fail |
|---|---|---|---|---|
| `ana-01-deleted-run-reconciled` | A run that is marked for deletion is still reconciled. | `TestNoReconcileForAnalysisRunWithDeletionTimestamp` | the same | `TestAnalysisRunMarkedForDeletion` |
| `ana-02-provider-error-message-lost` | When no provider can be made for a metric, the measurement does not say why. | `TestFailedToCreateProviderError` | the same | `TestAnalysisRunProviderCannotBeBuilt` |
| `ana-03-provider-error-counted-as-failure` | When no provider can be made for a metric, the measurement is Failed instead of Error. | `TestFailedToCreateProviderError` | the same | `TestAnalysisRunProviderCannotBeBuilt` |
| `ana-04-expired-run-not-deleted` | A run whose time to live has passed is not deleted. | `TestExceededTtlChecked`, `TestMaybeGarbageCollectAnalysisRunNoGCIfNoCompletedAt`, `TestReconcileAnalysisRunOnOtherRunErrors`, `TestReconcileAnalysisRunOnRunNotFound` | the same | `TestAnalysisRunTTL`, `TestAnalysisRunTTLDeleteError` |
| `ana-05-ttl-after-success-ignored` | secondsAfterSuccess is ignored; a successful run goes by secondsAfterCompletion. | `TestExceededTtlChecked` | the same | `TestAnalysisRunTTL` |
| `ana-06-terminate-before-measurement-ignored` | A run that is terminated before its first measurement does not end. | `TestTerminateAnalysisRun`, `TestTerminateAnalysisRunInDryRunMode` | the same | `TestAnalysisRunTerminatedBeforeFirstMeasurement`, `TestBackgroundAnalysisWithArgs` |
| `ana-07-secret-not-redacted-in-message` | The value of a Secret is not blanked out in the message of a measurement. | `TestSecretContentReferenceProviderError` | the same | `TestAnalysisRunSecretNotInMessages` |
| `ana-08-shared-secret-label-not-checked` | A Secret in the namespace for shared Secrets is read whether or not it carries the label. | `TestResolveArgsDefaultsEmptyModeToLabelFilter`, `TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled` | the same | `TestAnalysisRunRefused` |
| `ana-09-shared-secret-read-from-own-namespace` | A shared Secret is looked for in the namespace of the run. | `TestResolveArgsDefaultsEmptyModeToLabelFilter`, `TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled`, `TestResolveArgsUsesSharedSecretNamespaceWhenEnabled` | the same | `TestAnalysisRunRefused`, `TestAnalysisRunSecretArguments`, `TestAnalysisWithSharedSecret` |
| `ana-10-failed-measurement-not-counted` | A failed measurement is counted as a measurement and not as a failure. | none | none | `TestAnalysisRunFailedMetricEndsTheOther`, `TestAnalysisRunMeasures`, `TestCanaryBackgroundAnalysisLongRunningJobWithDeadline`, `TestCanaryFailInlineMultipleAnalysis` and 2 more |
| `ana-11-consecutive-errors-not-reset` | A successful measurement does not set the count of consecutive errors back. | none | none | `TestAnalysisRunErrorMeasurementIsRetried` |
| `ana-12-measurement-under-way-not-ended` | When a metric of a run fails, the measurement of another metric that is under way is resumed instead of ended. | `TestReconcileAnalysisRunTerminateSiblingAfterFail` | the same | `TestAnalysisRunFailedMetricEndsTheOther`, `TestCanaryBackgroundAnalysisLongRunningJob` |
| `ana-13-invalid-metrics-not-refused` | A run whose metrics are invalid is not refused. | `TestReconcileAnalysisRunInvalid` | the same | `TestAnalysisRunRefused` |
| `ana-14-initial-delay-ignored` | A metric with an initial delay is measured at once. | `TestGenerateMetricTasksHonorInitialDelay` | the same | `TestAnalysisRunTerminatedBeforeFirstMeasurement`, `TestCanaryInlineMultipleAnalysis` |
| `ana-15-dry-run-rule-without-match-accepted` | A dryRun rule that matches no metric is accepted. | `TestGetDryRunMetrics`, `TestInvalidDryRunConfigThrowsError` | the same | `TestAnalysisRunRefused` |
| `ana-16-missing-secret-key-tolerated` | A key that the Secret does not have gives an empty value instead of an error. | `TestKeyNotInSecret` | the same | `TestAnalysisRunRefused` |
| `ana-17-completed-at-not-set` | A run that ends gets no completedAt. | `TestCompletedTimeFilled` | the same | `TestAnalysisRunMeasures`, `TestAnalysisRunProviderCannotBeBuilt`, `TestAnalysisRunTerminatedBeforeFirstMeasurement` |
| `ana-18-completion-event-not-recorded` | No event says that a run has ended. | none | none | `TestAnalysisRunCompletedIsLeftAlone`, `TestAnalysisRunMeasures`, `TestAnalysisRunProviderCannotBeBuilt`, `TestAnalysisRunSecretNotInMessages` |
| `ana-19-metric-terminated-message-lost` | A measurement that was ended with its run does not say so. | `TestReconcileAnalysisRunTerminateSiblingAfterFail` | the same | `TestAnalysisRunFailedMetricEndsTheOther` |
| `ana-20-error-not-retried` | A measurement that could not be made counts as a measurement, so it is not tried again. | `TestRunMeasurementsResetConsecutiveErrorCounter` | the same | `TestAnalysisRunErrorMeasurementIsRetried`, `TestAnalysisRunProviderCannotBeBuilt` |
| `ana-21-unknown-secret-mode-kept` | [M1] NewController keeps a shared-secret mode that is unset or unknown instead of making it the strict one. | `TestResolveArgsDefaultsEmptyModeToLabelFilter` | `TestNewControllerSharedSecretMode` | none |
| `ana-22-secret-read-namespace-and-name-swapped` | [M2] The read of a Secret asks for the namespace as the name and the name as the namespace. | `TestKeyNotInSecret`, `TestResolveArgsDefaultsEmptyModeToLabelFilter`, `TestResolveArgsReturnsErrorWhenLabelFilterAndSecretUnlabeled`, `TestResolveArgsUsesSharedSecretNamespaceWhenEnabled` and 4 more | none | `TestAnalysisRunRefused`, `TestAnalysisRunSecretArguments`, `TestAnalysisRunSecretNotInMessages`, `TestAnalysisWithArgs` and 3 more |
| `ana-23-run-deletion-not-sent` | [M3b] The deletion of a run whose time is up is not sent. | `TestExceededTtlChecked`, `TestReconcileAnalysisRunOnOtherRunErrors`, `TestReconcileAnalysisRunOnRunNotFound` | none | `TestAnalysisRunTTL`, `TestAnalysisRunTTLDeleteError` |
| `ana-24-run-deletion-namespace-and-name-swapped` | [M3c] The deletion of a run asks for the namespace as the name and the name as the namespace. | `TestExceededTtlChecked` | none | `TestAnalysisRunTTL`, `TestAnalysisRunTTLDeleteError` |
| `ana-25-event-with-unredacted-message` | [M9] An event about a measurement that could not be made carries its message as the provider gave it, with the values of Secrets in it. | `TestSecretContentReferenceProviderError` | the same | `TestAnalysisRunSecretNotInMessages` |
| `ana-26-sync-error-for-run-marked-for-deletion` | [S2] The sync of a run that is marked for deletion returns an error, so it is tried again and again. | `TestNoReconcileForAnalysisRunWithDeletionTimestamp` | the same | none |
| `ana-27-sync-error-for-missing-run` | [S3] The sync of a run that is gone returns an error. | `TestNoReconcileForNotFoundAnalysisRun` | the same | none |
| `ana-28-status-write-at-deletion-mark` | [S4] The sync of a run that is marked for deletion writes its status once. | `TestNoReconcileForAnalysisRunWithDeletionTimestamp` | the same | none |
| `ana-29-requeue-without-the-run` | [M10] The requeue for the next measurement is asked for without the run. | `TestFailedToCreateProviderError`, `TestReconcileAnalysisRunInitial`, `TestSecretContentReferenceProviderError`, `TestTerminateAnalysisRun` and 2 more | the same | `TestAnalysisRunErrorMeasurementIsRetried`, `TestAnalysisRunMarkedForDeletion`, `TestAnalysisRunMeasures`, `TestAnalysisWithArgs` and 7 more |
| `ana-30-completion-event-without-the-run` | [M12] The event that a run has ended is recorded about no object. | `TestAssessRunStatusWithMixedMetrics`, `TestAssessRunStatusWithOnlyDryRunMetrics`, `TestAssessRunStatusWorstMessageInReconcileAnalysisRun`, `TestAssessRunStatusWorstMessageInReconcileAnalysisRunInDryRunMode` and 14 more | the same | `TestAnalysisRunCompletedIsLeftAlone`, `TestAnalysisRunErrorMeasurementIsRetried`, `TestAnalysisRunFailedMetricEndsTheOther`, `TestAnalysisRunMeasures` and 28 more |
