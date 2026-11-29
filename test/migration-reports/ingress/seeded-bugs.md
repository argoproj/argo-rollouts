# Seeded bugs: the unit tests of `ingress/` before and after, and the tests on a cluster

Twenty patches, `test/e2e/seeded-bugs/ing-*.patch`, each put one mistake into
the ingress controller. `ing-01` to `ing-12` were written by the author of
the tests, from the code and from what the unit tests assert. `ing-13` to
`ing-20` are mutants of the independent review of the migration
(`../service-ingress-controller/behaviour-analysis.md`), which found them
caught by the unit tests at the baseline and by none after; the name in
brackets is the review's. They answer two questions.

1. The unit tests of the package kept their names and their bodies, and lost
   the fake clientsets under them. Do the unit tests of the package still
   catch what they caught?
2. What do the tests on a cluster catch?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests at the baseline | the 12 tests of `ingress/` as they are upstream, on fake clientsets | locally, upstream commit `b8d4cc3e` |
| Unit tests now | the same 12 on the fixture without a clientset, and `TestNewController`, which was added after the review | locally, commit `2e5844a4` |
| Tests on a cluster | `go test -run Ingress ./test/e2e`: the tests of `ingress_controller_test.go` that run by default and every other e2e test with Ingress in its name | fork run 46222007293, commit `2e5844a4`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

Every unit test was run on its own; a test that panics counts as failing. A
cluster test counts as catching a patch when it failed on every attempt.

## Result

- The unit tests as they were at the baseline, on fake clientsets, catch **19** of the 20 patches. The unit tests now catch **19**.
- Every patch the unit tests caught at the baseline they catch now.
- No patch is caught by the unit tests now that was not caught at the baseline.
- One patch that no unit test catches, then or now, is caught on a cluster: `ing-09`. No patch is caught by nothing.
- Tests on a cluster catch 16 of the 20 patches, every one with a test of `ingress_controller_test.go`. Caught by the unit tests and by no test on a cluster: `ing-01`, `ing-03`, `ing-04`, `ing-12`.

## What to keep in mind

- The 20 patches are a sample, not a mutation run over the package.
- The unit tests run the controller on `extensions/v1beta1` Ingresses, an
  API that current clusters do not serve; on a cluster the controller works
  on `networking.k8s.io/v1`. The patches are in code that both go through.
  `TestNewController` uses an Ingress of `networking.k8s.io/v1`.
- `ing-13` to `ing-18` are mistakes in what `NewController` wires. At the
  baseline they are caught by whichever tests needed the missing piece; now
  by `TestNewController`, which asserts each piece.
- `ing-19` and `ing-20` are mistakes in the update that resets an ALB
  Ingress. The fake clientset refused such an update. The store that the
  unit tests use in its place refuses the same two things, an object that
  is not of the namespace of the request and an Ingress that does not exist,
  so the same two tests catch both, before and after.
- `ing-09` is a reset that takes its port from the target group of another
  Service. The Ingress of the unit tests has the same port in both groups;
  the Ingress of the cluster test has different ones for this reason.
- `ing-10` makes a managed annotation that cannot be read an error of the
  sync. The Ingress is left as it is either way.
  `TestIngressALBResetWhenItsRolloutIsGone` catches it by the error the
  controller logs for the sync, which a test can read only with the
  controller inside the test binary.
- `ing-04` and `ing-12` are about an ALB Ingress whose Rollout exists: the
  Rollout is not told of a change, or the action is reset although the
  Rollout is there. No test of this run notices; a cluster test for them
  needs a Rollout that routes with an ALB and an assertion on its Ingress
  after a change. Not written. The unit test `TestALBIngressNoModifications`
  catches both.
- `ing-01` changes what a sync returns for an Ingress that is gone, and
  `ing-03` treats an Ingress without a class as an nginx Ingress, which
  shows only as a Rollout being reconciled once more. The unit tests are
  what catches them.
- With `ing-18` every test of the run is reported failed at once and without
  output: the test binary has the controller in it, and does not survive
  the start of a controller without its queue of Ingresses.

## The table

| Patch | What it breaks | Unit tests at the baseline that fail | Unit tests now that fail | Tests on a cluster that fail |
|---|---|---|---|---|
| `ing-01-missing-ingress-is-error` | The sync of an Ingress that is gone returns an error. | `TestSyncMissingIngress` | the same | none |
| `ing-02-nginx-rollout-not-enqueued` | A change to an nginx Ingress does not make the Rollout that uses it reconcile. | `TestSyncIngressReferencedByRollout` | the same | `TestIngressRepairedByItsRollout` |
| `ing-03-ingress-without-class-taken-for-nginx` | An Ingress without a class is treated as an nginx Ingress. | `TestSkipIngressWithNoClass` | the same | none |
| `ing-04-alb-rollout-not-enqueued` | A change to an ALB Ingress does not make the Rollout that manages it reconcile. | `TestALBIngressNoModifications` | the same | none |
| `ing-05-alb-not-reset-when-rollout-is-gone` | The ALB action of a Rollout that is gone is not reset. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-06-alb-managed-annotation-kept` | After a reset the annotation that lists what is managed stays, empty. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-07-alb-reset-to-weight-zero` | A reset action sends nothing to the stable Service. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-08-alb-reset-drops-stickiness` | A reset action loses the stickiness the action had. | `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-09-alb-reset-takes-port-of-other-group` | A reset action takes its port from a target group of another Service. | none | none | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-10-alb-unreadable-managed-annotation-is-error` | A managed annotation that is not JSON is an error of the sync, so it is tried again and again. | `TestInvalidManagedALBActions`, `TestInvalidPreviousALBActionAnnotationKey` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-11-index-has-no-keys` | The index of Rollouts by Ingress is empty. | `TestALBIngressNoModifications`, `TestSyncIngressReferencedByRollout` | `TestALBIngressNoModifications`, `TestNewController`, `TestSyncIngressReferencedByRollout` | `TestIngressRepairedByItsRollout` |
| `ing-12-alb-reset-although-rollout-exists` | The ALB action is reset although the Rollout that manages it exists. | `TestALBIngressNoModifications` | the same | none |
| `ing-13-index-not-registered` | [I-W1] NewController does not put the index of Rollouts by Ingress on the informer. | `TestALBIngressNoModifications`, `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig`, `TestSyncIngressReferencedByRollout` | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone`, `TestIngressRepairedByItsRollout` |
| `ing-14-wrapper-not-set` | [I-W2] NewController leaves the Controller without its way to Ingresses. | `TestALBIngressNoModifications`, `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig`, `TestInvalidManagedALBActions` and 7 more | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone`, `TestIngressRepairedByItsRollout`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeightMultiIngress` and 2 more |
| `ing-15-alb-classes-not-set` | [I-W3] NewController leaves the Controller without the classes of ALB Ingresses. | `TestALBIngressNoModifications`, `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-16-classes-swapped` | [I-W5] NewController takes the ALB classes for the nginx classes and the other way round. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig`, `TestInvalidManagedALBActions`, `TestSyncIngressReferencedByRollout` | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone`, `TestIngressRepairedByItsRollout` |
| `ing-17-rollouts-index-not-set` | [I-W6] NewController leaves the Controller without the index of Rollouts. | `TestALBIngressNoModifications`, `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig`, `TestInvalidManagedALBActions` and 6 more | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone`, `TestIngressRepairedByItsRollout`, `TestALBExperimentStepMultiIngress`, `TestALBExperimentStepNoSetWeightMultiIngress` and 2 more |
| `ing-18-ingress-queue-not-set` | [I-W7] NewController leaves the Controller without its queue of Ingresses. | `TestRun` | `TestNewController` | `TestIngressALBResetWhenItsRolloutIsGone`, `TestIngressRepairedByItsRollout`, `TestALBCanaryUpdateMultiIngress`, `TestALBExperimentStepMultiIngress` and 4 more |
| `ing-19-update-in-another-namespace` | [I-U1] The reset of an ALB Ingress is sent to another namespace than the Ingress's. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
| `ing-20-update-without-name` | [I-U2] The reset of an ALB Ingress is sent as an Ingress with the spec and the annotations and no name. | `TestALBIngressResetAction`, `TestALBIngressResetActionWithStickyConfig` | the same | `TestIngressALBResetWhenItsRolloutIsGone` |
