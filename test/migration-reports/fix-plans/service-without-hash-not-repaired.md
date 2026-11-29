# Fix plan: a Service that has lost its selector hash is not repaired

**Status:** fixed, in the commit that changed this line, with option A
below. A Service that carries the annotation is looked at whether or not it
has a hash in its selector: its Rollout is told, and puts the hash back.
`TestServiceWithoutHashIsRepaired` runs by default now; the unit test is
`TestSyncServiceWithManagedByAndNoHash` in `service/newcontroller_test.go`.
As the risks below say, a Service with the annotation, no hash and a Rollout
that is gone now loses its annotation; the assertion of
`TestServicesNobodyManages` on its Service `annotated` is turned round.
Option B is not done: a Service that has lost both the hash and the
annotation is still ignored until its Rollout reconciles for another reason.
What follows describes the controller as it was.

## The defect

A Rollout keeps its pod-template hash in the selector of each Service it
manages; that is how the stable Service reaches only stable pods and the
canary Service only canary pods. When someone changes the hash to another
value, the service controller tells the Rollout, and the Rollout puts it
right within a second (`TestServiceRepairedByItsRollout`).

When the hash is removed from the selector altogether, nothing happens. The
Service then selects the pods of every revision, and stays that way until
the Rollout reconciles for a reason of its own: the next change to it, or
the resync of the informers, 15 minutes by default.

This is also what turns one failed read of a Rollout into a Service that
stays stripped (`service-stripped-when-rollout-read-fails.md`): the
controller's own clean-up removes the hash, and after that the Service is
one the controller ignores.

## Evidence

Fork workflow run 46215829798 (commit `43408788`, Kubernetes 1.37, controller
inside the test binary), `TestServiceWithoutHashIsRepaired`. The job ran the
test three times, reruns off; it failed the same way each time.

The test has a healthy canary Rollout whose stable Service selects the
stable pods, and removes the hash from the Service's selector with
`{"spec":{"selector":{"rollouts-pod-template-hash":null}}}`. 45 seconds
later, which is the wait that run was started with (the default is 90), the
hash is not back:
`timeout after 45s waiting for: the stable Service to select the stable pods again`.

## Root cause

`syncService` in `service/service.go` returns for a Service without the hash
before it looks for a Rollout:

```go
// Return early if the svc does not have a hash selector
if _, hasHashSelector := svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey]; !hasHashSelector {
    return nil
}
```

The check keeps the controller away from the Services of the cluster that
have nothing to do with Rollouts, which are nearly all of them. It also
keeps it away from a Service that a Rollout names and that has lost its
hash, with or without the annotation.

## Options

**A. Do not return early for a Service that carries the annotation.** A
Service with the annotation and no hash goes on to the branch that reads the
Rollout the annotation names and enqueues it. A Service with neither is
still skipped, so the cost is one check of an annotation per Service event.

**B. Also for a Service without the annotation that a Rollout names.** Look
the Service up in the index of Rollouts by Service, which is a local map,
and enqueue what is found. This also covers a Service that lost both the
annotation and the hash. One map lookup per Service event in the cluster.

A covers what a person or a tool is likely to do by accident, B covers the
rest. Neither makes the controller patch a Service that has nothing to do
with Rollouts: the clean-up at the end of the function has nothing to
remove from a Service with neither the hash nor the annotation, and sends
no patch for it. What the early return saves for such a Service is the
lookup, and with A that stays saved.

## Risks and what to check

- With A, a Service that has the annotation, no hash, and names a Rollout
  that is gone gets the clean-up patch, which removes the annotation. Today
  it keeps a stale annotation for ever. That looks like an improvement, and
  it is a change.
- With B, every Service event costs an index lookup. The index is in memory.

## Tests

- **Written, disabled:** `TestServiceWithoutHashIsRepaired` in
  `test/e2e/service_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestServiceWithoutHashIsRepaired"
  ```

  Without the fix it passes when the Rollout reconciles for another reason
  while the test waits: when a resync of the informers falls into that
  time, or when a reconcile that was already on its way when the hash was
  removed reads the Service after that. Against the second the test waits,
  before it removes the hash, until the Rollout and its Services have not
  changed for three seconds.

- **Passing today:** `TestServiceRepairedByItsRollout` (a changed hash, with
  and without the annotation). `TestServicesNobodyManages` asserts what the
  controller does today for a Service with the annotation, no hash, and a
  Rollout that does not exist: it keeps the annotation. With option A that
  Service is cleaned (see the risks above), and the assertion on the
  Service `annotated` has to be turned round with the fix.
- **To add with the fix:** unit tests in `service/` for a Service without
  the hash that a Rollout names, with and without the annotation: the
  Rollout is enqueued. No unit test has such a Service today; the seeded bug
  `svc-01`, which removes the early return, is caught by none. On a cluster
  `TestServicesNobodyManages` catches it (fork run 46221598525), by its
  Service with the annotation and no hash.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass, with either option.
With option A, turn the assertion of `TestServicesNobodyManages` round as
said above.
