# Fix plan: a deleted canary Ingress is not made again

**Status:** fixed, in the commit that changed this line, with option A
below. When an Ingress that is gone has the name of a canary Ingress, the
Rollouts that name it are enqueued, and make it again.
`TestIngressCanaryIngressRecreated` runs by default now; the unit test is
`TestSyncDeletedCanaryIngress` in `ingress/newcontroller_test.go`. Option B
is not done: a deleted stable Ingress is still ignored with a warning. What
follows describes the controller as it was.

## The defect

A Rollout that routes traffic with nginx owns a second Ingress, the canary
Ingress, next to the one it was given. If someone deletes the canary Ingress
while the Rollout is at rest, nothing makes it again. The Rollout would, at
its next reconcile; but nothing tells the Rollout, and a Rollout at rest has
no reason of its own to reconcile. The Ingress comes back with the next
change to the Rollout or the resync of the controller's informers, 15
minutes by default.

Until then the Rollout reports Healthy without the object it routes with.
For a Rollout at rest that costs nothing in traffic, since the canary
carries none. It does when the Rollout is in the middle of an update: by
reading, the same holds there, and the canary gets no traffic until the next
step makes the Rollout reconcile.

A change to the canary Ingress, as opposed to its deletion, is put right
within a second (`TestIngressRepairedByItsRollout`).

## Evidence

Fork workflow run 46215691109 (commit `66347f6c`, Kubernetes 1.37, controller
inside the test binary), `TestIngressCanaryIngressRecreated`. The job ran the
test three times, reruns off; it failed the same way each time.

| Time | What happened |
|---|---|
| 02:29:00 | the Rollout is Healthy and its canary Ingress `recreated-recreated-ingress-canary` has a weight of 0 |
| 02:29:00 | the test deletes the canary Ingress |
| 02:29:45 | the test gives up after 45 seconds, the wait that run was started with (the default is 90): `timeout after 45s waiting for: the canary Ingress to be there again`. The Rollout is still Healthy |

## Root cause

`syncIngress` in `ingress/ingress.go`, for an Ingress that is not in the
cache:

```go
ingress, err := c.ingressWrapper.GetCached(namespace, name)
if err != nil {
    if !errors.IsNotFound(err) {
        // Unknown error occurred
        return err
    }

    if !strings.HasSuffix(name, ingressutil.CanaryIngressSuffix) {
        // a primary ingress was deleted, simply ignore the event
        log.WithField(logutil.IngressKey, key).Warn("primary ingress has been deleted")
    }
    return nil
}
```

The check for the canary suffix decides only whether a warning is logged.
Both kinds of Ingress return here, before the Rollouts that name the Ingress
are looked up.

It was not always so. The first version (`1240d1b7`, 2020) returned early
for a deleted stable Ingress only and went on to enqueue the Rollouts of a
deleted canary Ingress, with the comment that is still in `syncNginxIngress`:
"reconciling the Rollout will ensure the canaryIngress is updated or
created". `7a76fcae` made the code after the early return use the Ingress
object, which is nil when the Ingress is gone, and `83e600ed` ("Fix panic in
metrics package") moved the `return nil` out of the `if`, which stopped the
panic and with it the enqueue.

## Options

**A. Enqueue the Rollouts of a deleted canary Ingress.** In the branch above,
when the name has the canary suffix, look the Rollouts up by the key that is
at hand, `namespace` and `name`, and enqueue them, then return. The index of
Rollouts by Ingress has the canary Ingress's name among a Rollout's keys
(`ingressutil.GetRolloutIngressKeys`), so the lookup needs no Ingress
object. A few lines.

**B. The same for a deleted stable Ingress.** Today that is ignored with a
warning. The Rollout cannot make the stable Ingress again, but a reconcile
would put the Rollout into the error state its validation has for a missing
Ingress, which says what is wrong. A separate decision.

## Risks and what to check

- The class of the Ingress is not known once it is gone, so the enqueue
  cannot be limited to nginx Ingresses. An ALB Ingress has no canary
  Ingress; a name that merely ends in `-canary` and is in no Rollout's keys
  enqueues nothing.
- A canary Ingress that is deleted because its Rollout is being deleted
  enqueues a Rollout that is going away, which the rollout controller
  handles.

## Tests

- **Written, disabled:** `TestIngressCanaryIngressRecreated` in
  `test/e2e/ingress_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestIngressCanaryIngressRecreated"
  ```

  Without the fix it passes when the Rollout reconciles for another reason
  while the test waits: when a resync of the informers falls into that
  time, or when a reconcile that was already on its way when the Ingress
  was deleted comes after the deletion. Against the second the test waits,
  before it deletes the Ingress, until the Rollout and its Ingresses have
  not changed for three seconds.

- **Passing today:** `TestIngressRepairedByItsRollout` (a changed canary
  Ingress is put right); the unit test `TestSyncMissingIngress` (a sync for
  an Ingress that is gone returns no error), which stays true.
- **To add with the fix:** a unit test with a Rollout in the index and its
  canary Ingress missing: the Rollout is enqueued.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
