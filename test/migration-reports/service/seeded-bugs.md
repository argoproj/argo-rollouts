# Seeded bugs: the unit tests of `service/` before and after, and the tests on a cluster

Twenty-four patches, `test/e2e/seeded-bugs/svc-*.patch`, each put one mistake
into the service controller. `svc-01` to `svc-12` were written by the author
of the tests, from the code and from what the unit tests assert. `svc-13` to
`svc-24` are mutants of the independent review of the migration
(`../service-ingress-controller/behaviour-analysis.md`), which found them
caught by the unit tests at the baseline and by none after; the name in
brackets is the review's. They answer two questions.

1. The unit tests of the package kept their names and, but for one, their
   bodies, and lost the fake clientsets under them. Do the unit tests of the
   package still catch what they caught?
2. What do the tests on a cluster catch?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests at the baseline | the 8 tests of `service/` as they are upstream, on fake clientsets | locally, upstream commit `b8d4cc3e` with the patch's change applied to the code as it is there |
| Unit tests now | the same 8 on the fixture without a clientset, and the two that were added after the review, `TestNewController` and `TestRemovePatches` | locally, commit `bbeb8426` |
| Tests on a cluster | `go test -run Service ./test/e2e`: the tests of `service_controller_test.go` that run by default and every other e2e test with Service in its name | fork run 46221598525, commit `bbeb8426`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

Every unit test was run on its own; a test that panics counts as failing. A
cluster test counts as catching a patch when it failed on every attempt.

## Result

- The unit tests as they were at the baseline, on fake clientsets, catch **22** of the 24 patches. The unit tests now catch **18**.
- Caught at the baseline and not by the unit tests now: `svc-08`, `svc-09`, `svc-19`, `svc-20`, `svc-24`. Tests on a cluster catch each of them.
- Caught by the unit tests now and not at the baseline: `svc-23`.
- One patch that no unit test catches, then or now, is caught on a cluster: `svc-01`. No patch is caught by nothing.
- Tests on a cluster catch 22 of the 24 patches, every one with a test of `service_controller_test.go`. Caught by the unit tests and by no test on a cluster: `svc-04`, `svc-06`.

## What to keep in mind

- The 24 patches are a sample, not a mutation run over the package.
- Five patches are mistakes inside the two functions that `NewController`
  sets, the read of the Rollout and the patch of the Service: `svc-08`,
  `svc-09`, `svc-19`, `svc-20` and `svc-24`. At the baseline these were
  calls in `syncService`, and the baseline run has the same mistake in the
  line as it was there. The unit tests now put their own functions in that
  place, so they cannot see a mistake inside the real ones. Each of the five
  is caught on a cluster, by tests of `service_controller_test.go`.
- `svc-13` to `svc-18` are mistakes in what `NewController` wires. At the
  baseline they are caught by whichever tests needed the missing piece, five
  of the six by a panic; now by `TestNewController`, which asserts each
  piece.
- `svc-21` to `svc-23` are mistakes in the two patches the controller sends.
  The fake clientset applied a patch and refused one that was not JSON
  (`svc-21`, `svc-22`). No test looked at what a patch that could be applied
  did to the Service, so `svc-23`, a clean-up that removes the ports, went
  through at the baseline. `TestRemovePatches` applies both patches to a
  Service and compares the result.
- `svc-01` removes the early return for a Service that has no hash in its
  selector. No unit test notices, then or now. On a cluster
  `TestServicesNobodyManages` does: its Service with the annotation and no
  hash loses the annotation. What the controller should do with such a
  Service is the subject of `../fix-plans/service-without-hash-not-repaired.md`,
  whose option A would turn that assertion round.
- `svc-21` leaves every Service looking as it should, because the patch it
  breaks changes nothing when it works. `TestServicesNobodyManages` catches
  it by the error the controller logs for the sync (`invalid JSON patch`),
  which a test can read only with the controller inside the test binary.
- `svc-04` and `svc-06` change what a sync returns for a Service that is
  gone, which shows as a sync that is tried again and as nothing else. The
  unit tests are what catches them.
- With `svc-18` every test of the run is reported failed at once and without
  output: the test binary has the controller in it, and does not survive
  the start of a controller without its queue of Services.

## The table

| Patch | What it breaks | Unit tests at the baseline that fail | Unit tests now that fail | Tests on a cluster that fail |
|---|---|---|---|---|
| `svc-01-service-without-hash-not-skipped` | A Service without a hash in its selector is treated like one with: an orphaned one gets the clean-up patch. | none | none | `TestServicesNobodyManages` |
| `svc-02-rollout-enqueued-without-check` | The Rollout a Service names is enqueued whether or not it names the Service, so the Service is never cleaned. | `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServicesNobodyManages` |
| `svc-03-rollout-from-index-not-enqueued` | A Service without the annotation never makes the Rollout that names it reconcile. | `TestSyncServiceWithNoManagedBy` | the same | `TestServiceRepairedByItsRollout` |
| `svc-04-patch-of-missing-service-is-error` | A clean-up patch for a Service that is gone is an error, so it is tried again and again. | `TestSyncMissingServiceInCache` | the same | none |
| `svc-05-annotated-service-keeps-hash` | A Service with the annotation gets the patch that removes the annotation only: its selector keeps the hash. | `TestGenerateRemovePatch`, `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-06-missing-service-is-error` | The sync of a Service that is gone returns an error. | `TestSyncMissingService` | the same | none |
| `svc-07-named-rollout-not-enqueued` | A Service with the annotation never makes its Rollout reconcile. | `TestSyncServiceReferencedByRollout` | the same | `TestServiceRepairedByItsRollout` |
| `svc-08-rollout-read-namespace-and-name-swapped` | The read of the Rollout asks for the namespace as the name and the name as the namespace. | `TestSyncServiceReferencedByRollout` | none | `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServiceRepairedByItsRollout`, `TestCanaryAbortSwitchesCanaryServiceOnce` |
| `svc-09-clean-up-patch-not-sent` | The patch that cleans a Service is not sent. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | none | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-10-index-has-no-keys` | The index of Rollouts by Service is empty. | `TestSyncServiceWithNoManagedBy` | `TestNewController`, `TestSyncServiceWithNoManagedBy` | `TestServiceRepairedByItsRollout` |
| `svc-11-clean-up-patch-is-empty` | The patch that cleans a Service changes nothing. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-12-annotation-ignored` | The annotation that names the Rollout is ignored; the Rollout is looked for in the index only. | `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServiceOfAnotherInstanceIsLeftAlone` |
| `svc-13-index-not-registered` | [S-W1] NewController does not put the index of Rollouts by Service on the informer. | `TestSyncServiceWithNoManagedBy` | `TestNewController` | `TestServiceRepairedByItsRollout` |
| `svc-14-services-lister-not-set` | [S-W2] NewController leaves the Controller without its lister of Services. | `TestSyncMissingService`, `TestSyncMissingServiceInCache`, `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceReferencedByRollout` and 2 more | `TestNewController` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServiceRepairedByItsRollout`, `TestServicesNobodyManages` and 5 more |
| `svc-15-rollouts-index-not-set` | [S-W3] NewController leaves the Controller without the index of Rollouts. | `TestSyncMissingServiceInCache`, `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithNoManagedBy` | `TestNewController` | `TestServiceRepairedByItsRollout`, `TestServicesNobodyManages`, `TestExperimentServices`, `TestExperimentWithMultiportServiceAndScaleDownDelay` and 2 more |
| `svc-16-kube-clientset-not-set` | [S-W4] NewController leaves the Controller without the clientset it patches Services with. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | `TestNewController` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages`, `TestExperimentServices` and 3 more |
| `svc-17-argoproj-clientset-not-set` | [S-W5] NewController leaves the Controller without the clientset it reads Rollouts with. | `TestSyncServiceReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | `TestNewController` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServiceRepairedByItsRollout`, `TestServicesNobodyManages` and 1 more |
| `svc-18-service-queue-not-set` | [S-W6] NewController leaves the Controller without its queue of Services. | `TestRun` | `TestNewController` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServiceRepairedByItsRollout`, `TestServicesNobodyManages` and 6 more |
| `svc-19-patch-sent-as-json-patch` | [S-C1] The clean-up patch is sent as a JSON patch, which it is not. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | none | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-20-rollout-read-in-another-namespace` | [S-C3] The Rollout is read in another namespace than the Service's. | `TestSyncServiceReferencedByRollout` | none | `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServiceRepairedByItsRollout`, `TestCanaryAbortSwitchesCanaryServiceOnce` |
| `svc-21-annotation-patch-not-json` | [S-P1] The patch for a Service without the annotation is not valid JSON. | `TestSyncServiceNotReferencedByRollout` | `TestRemovePatches` | `TestServicesNobodyManages` |
| `svc-22-clean-up-patch-not-json` | [S-P2] The patch that cleans a Service is not valid JSON. | `TestSyncServiceWithManagedByWithNoRolloutReference` | `TestRemovePatches` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-23-clean-up-patch-removes-ports` | [S-P4] The patch that cleans a Service removes its ports instead of the hash. | none | `TestRemovePatches` | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
| `svc-24-clean-up-sent-as-update` | [S-C9] The clean-up is sent as an update with an empty Service in place of a patch. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | none | `TestServiceCleanUpIsRetried`, `TestServiceOfAnotherInstanceIsLeftAlone`, `TestServicesNobodyManages` |
