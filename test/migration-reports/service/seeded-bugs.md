# Seeded bugs: the unit tests of `service/` before and after, and the tests on a cluster

Twelve patches, `test/e2e/seeded-bugs/svc-*.patch`, each put one mistake into
the service controller. They answer two questions.

1. The unit tests of the package kept their names and, but for one, their
   bodies, and lost the fake clientsets under them. Do they still catch what
   they caught?
2. What do the tests on a cluster catch?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests at the baseline | the 8 tests of `service/` as they are upstream, on fake clientsets | locally, upstream commit `b8d4cc3e` with the patch's change applied to the code as it is there |
| Unit tests now | the same 8 on the fixture without a clientset | locally, commit `e757a618` |
| Tests on a cluster | `go test -run Service ./test/e2e`: the tests of `service_controller_test.go` and every other e2e test with Service in its name | fork run 46217204913, commit `5138f0c4`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

Every unit test was run on its own; a test that panics counts as failing. A
cluster test counts as catching a patch when it failed on every attempt.

## Result

- The unit tests as they were at the baseline, on fake clientsets, catch **11** of the 12 patches. The unit tests now catch **9**.
- Caught at the baseline and not by the unit tests now: `svc-08`, `svc-09`. Tests on a cluster catch each of them.
- No patch is caught by the unit tests now that was not caught at the baseline.
- One patch is caught by nothing, by no unit test then or now and by no test on a cluster: `svc-01`. See below.
- Tests on a cluster catch 7 of the 12 patches, each with a test of `service_controller_test.go`. Caught by the unit tests and by no test of this run: `svc-02`, `svc-04`, `svc-06`, `svc-12`.

## What to keep in mind

- `svc-01` removes the early return for a Service that has no hash in its
  selector. No test notices, because no test has a Service that would then
  be treated differently: one with the annotation that names a Rollout and
  without the hash. What the controller should do with such a Service is
  the subject of `../fix-plans/service-without-hash-not-repaired.md`; the
  tests for it belong to that fix.
- `svc-02` makes the same change as patch `35` of the same directory, which
  `TestBlueGreenToCanary` catches (`hack/testmigration/baseline/README.md`).
  That test has no "Service" in its name and was not part of this run.
- `svc-04` and `svc-06` change what one sync returns for a Service that is
  gone, and `svc-12` makes the controller find the Rollout through its index
  where it would have read it from the API server. None of the three shows
  on a cluster with one controller; the unit tests are what catches them.

- The patches were written by the author of the cluster tests, from the code
  and from what the unit tests assert. They are a sample, not a mutation run
  over the package.
- Two patches change a line that moved: at the baseline the read of the
  Rollout and the patch of the Service are calls in `syncService`; now they
  are functions that `NewController` sets. For `svc-08` and `svc-09` the
  baseline run has the same mistake in the line as it was there. The unit
  tests now replace those functions, so they cannot see a mistake inside
  them; that is what the tests on a cluster are for.

## The table

| Patch | What it breaks | Unit tests at the baseline that fail | Unit tests now that fail | Tests on a cluster that fail |
|---|---|---|---|---|
| `svc-01-service-without-hash-not-skipped` | A Service without a hash in its selector is treated like one with: an orphaned one gets the clean-up patch. | none | none | none |
| `svc-02-rollout-enqueued-without-check` | The Rollout a Service names is enqueued whether or not it names the Service, so the Service is never cleaned. | `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | none |
| `svc-03-rollout-from-index-not-enqueued` | A Service without the annotation never makes the Rollout that names it reconcile. | `TestSyncServiceWithNoManagedBy` | the same | `TestServiceRepairedByItsRollout` |
| `svc-04-patch-of-missing-service-is-error` | A clean-up patch for a Service that is gone is an error, so it is tried again and again. | `TestSyncMissingServiceInCache` | the same | none |
| `svc-05-annotated-service-keeps-hash` | A Service with the annotation gets the patch that removes the annotation only: its selector keeps the hash. | `TestGenerateRemovePatch`, `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServiceCleanUpIsRetried`, `TestServicesNobodyManages` |
| `svc-06-missing-service-is-error` | The sync of a Service that is gone returns an error. | `TestSyncMissingService` | the same | none |
| `svc-07-named-rollout-not-enqueued` | A Service with the annotation never makes its Rollout reconcile. | `TestSyncServiceReferencedByRollout` | the same | `TestServiceRepairedByItsRollout` |
| `svc-08-rollout-read-namespace-and-name-swapped` | The read of the Rollout asks for the namespace as the name and the name as the namespace. | `TestSyncServiceReferencedByRollout` | none | `TestServiceRepairedByItsRollout`, `TestCanaryAbortSwitchesCanaryServiceOnce` |
| `svc-09-clean-up-patch-not-sent` | The patch that cleans a Service is not sent. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | none | `TestServiceCleanUpIsRetried`, `TestServicesNobodyManages` |
| `svc-10-index-has-no-keys` | The index of Rollouts by Service is empty. | `TestSyncServiceWithNoManagedBy` | the same | `TestServiceRepairedByItsRollout` |
| `svc-11-clean-up-patch-is-empty` | The patch that cleans a Service changes nothing. | `TestSyncServiceNotReferencedByRollout`, `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | `TestServiceCleanUpIsRetried`, `TestServicesNobodyManages` |
| `svc-12-annotation-ignored` | The annotation that names the Rollout is ignored; the Rollout is looked for in the index only. | `TestSyncServiceWithManagedByWithNoRolloutReference` | the same | none |
