# Seeded bugs: the unit tests of `ingress/` before and after, and the tests on a cluster

Twelve patches, `test/e2e/seeded-bugs/ing-*.patch`, each put one mistake into
the ingress controller. They answer two questions.

1. The unit tests of the package kept their names and their bodies, and lost
   the fake clientsets under them. Do they still catch what they caught?
2. What do the tests on a cluster catch?

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests at the baseline | the 12 tests of `ingress/` as they are upstream, on fake clientsets | locally, upstream commit `b8d4cc3e` |
| Unit tests now | the same 12 on the fixture without a clientset | locally, commit `4dee45f2` |
| Tests on a cluster | `go test -run Ingress ./test/e2e`: the tests of `ingress_controller_test.go` and every other e2e test with Ingress in its name | fork run 46217208633, commit `5138f0c4`, Kubernetes 1.37, controller inside the test binary, up to two reruns |

Every unit test was run on its own; a test that panics counts as failing. A
cluster test counts as catching a patch when it failed on every attempt.

## Result

- The unit tests as they were at the baseline, on fake clientsets, catch **11** of the 12 patches. The unit tests now catch **11**.
- Every patch the unit tests caught at the baseline they catch now.
- No patch is caught by the unit tests now that was not caught at the baseline.
- One patch that no unit test catches, then or now, is caught on a cluster: `ing-09`. No patch is caught by nothing.
- Tests on a cluster catch 7 of the 12 patches, each with a test of `ingress_controller_test.go`. Caught by the unit tests and by no test of this run: `ing-01`, `ing-03`, `ing-04`, `ing-10`, `ing-12`.

## What to keep in mind

- `ing-09` is a reset that takes its port from the target group of another
  Service. The Ingress of the unit tests has the same port in both groups;
  the Ingress of the cluster test has different ones for this reason.
- `ing-04` and `ing-12` are about an ALB Ingress whose Rollout exists: the
  Rollout is not told of a change, or the action is reset although the
  Rollout is there. The four ALB tests of the e2e suite that ran pass with
  both; a cluster test for them needs a Rollout that routes with an ALB and
  an assertion on its Ingress after a change. Not written. The unit test
  `TestALBIngressNoModifications` catches both.
- `ing-01` and `ing-10` change what one sync returns, and `ing-03` treats an
  Ingress without a class as an nginx Ingress, which shows only as a Rollout
  being reconciled once more. The unit tests are what catches them.

- The patches were written by the author of the cluster tests, from the code
  and from what the unit tests assert. They are a sample, not a mutation run
  over the package.
- The unit tests run the controller on `extensions/v1beta1` Ingresses, an
  API that current clusters do not serve; on a cluster the controller works
  on `networking.k8s.io/v1`. The patches are in code that both go through.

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
| `ing-10-alb-unreadable-managed-annotation-is-error` | A managed annotation that is not JSON is an error of the sync, so it is tried again and again. | `TestInvalidManagedALBActions`, `TestInvalidPreviousALBActionAnnotationKey` | the same | none |
| `ing-11-index-has-no-keys` | The index of Rollouts by Ingress is empty. | `TestALBIngressNoModifications`, `TestSyncIngressReferencedByRollout` | the same | `TestIngressRepairedByItsRollout` |
| `ing-12-alb-reset-although-rollout-exists` | The ALB action is reset although the Rollout that manages it exists. | `TestALBIngressNoModifications` | the same | none |
