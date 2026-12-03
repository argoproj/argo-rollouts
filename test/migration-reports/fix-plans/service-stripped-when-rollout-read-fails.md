# Fix plan: one failed read of a Rollout strips its Service of the selector hash

**Status:** fixed, in the commit that changed this line, with option A
below. A read of the Rollout that fails for another reason than "not found"
is returned as the error of the sync: the Service is left as it is, and the
work queue tries it again with its back-off.
`TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` runs by default now,
where the controller is inside the test binary; the unit test is
`TestSyncServiceRolloutReadFails` in `service/newcontroller_test.go`. Option
B is not done: the Rollout a Service names is still read from the API server
at every sync of the Service. What follows describes the controller as it
was.

## The defect

A Service that a Rollout manages has the Rollout's pod-template hash in its
selector, and an annotation that names the Rollout. Whenever such a Service
changes, the service controller asks the API server for the Rollout the
annotation names, to see whether the Service is still that Rollout's. If it
is, the Rollout is told to reconcile. If it is not, the Service is cleaned:
the hash is taken out of its selector and the annotation is removed.

When that read fails, for any reason, the controller treats the Service as
one that no Rollout manages, and cleans it. One `500` or one timeout at the
wrong moment, and the stable Service of a healthy Rollout selects the pods
of every revision.

Nothing puts it back until the Rollout reconciles for a reason of its own.
The service controller does not tell it: it ignores a Service that has no
hash in its selector (`service-without-hash-not-repaired.md`). For a Rollout
at rest that is the resync of the informers, 15 minutes by default. In the
middle of an update it means that the stable Service sends traffic to canary
pods, outside the weights the Rollout set.

## Evidence

Two fork workflow runs, both on Kubernetes 1.37 with the controller inside
the test binary, both of `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead`
three times with reruns off. The test failed the same way each time, in
both.

**On a healthy Rollout** (run 46215829798, commit `43408788`). The test as
it was then has a healthy canary Rollout with a stable Service, waits until
the controller has been quiet for three seconds, makes the controller's next
read of the Rollout fail with a 500, and adds a label to the Service. Two
seconds after the failed read:

```
expected: "67b84cd9bd"     the hash in the selector of the stable Service
actual  : ""
expected: "read-fails"     the annotation that names the Rollout
actual  : ""
the controller's writes since the read: [02:31:38.431 patch services/read-fails-stable -> 200]
```

**On the Service of another controller's Rollout** (run 46221593724, commit
`bbeb8426`). The test as it is now has a Rollout with another instance ID,
which the controller does not watch and has to ask the API server for, and a
Service with the hash and the annotation that the Rollout names. The one read
of the Rollout fails with a 500. The test then waits until the controller has
cleaned an orphaned Service that was made after the read, and looks at what
the controller wrote:

```
the controller wrote to the Service whose Rollout it could not read: patch services/read-fails-stable -> 200
expected: map[string]string{"app":"read-fails", "rollouts-pod-template-hash":"abc123"}     the selector
actual  : map[string]string{"app":"read-fails"}
expected: "read-fails"     the annotation that names the Rollout
actual  : ""
```

In this test nothing puts the Service back: its Rollout is not this
controller's, and there is no other controller. By reading, the controller
that owns the Rollout would not put it back either, for the reason given
above: it ignores a Service that has no hash.

## Root cause

`syncService` in `service/service.go`:

```go
if hasManagedBy {
    rollout, err := c.getRollout(ctx, svc.Namespace, rolloutName)
    if err == nil {
        if serviceutil.CheckRolloutForService(rollout, svc) {
            c.enqueueRollout(rollout)
            return nil
        }
    }
} else {
    …
}

patch := generateRemovePatch(svc)
```

An error of the read is not looked at. Every outcome but "read, and the
Rollout names the Service" falls through to the patch that cleans the
Service. "Not found" belongs there: the Rollout is gone. Any other error
does not.

The branch without the annotation has the same shape for an error of the
index lookup, which reads a local cache and does not fail in practice.

## Options

**A. Return the error.** After the read, `if err != nil && !k8serrors.IsNotFound(err) { return err }`.
The work queue tries the Service again with its back-off, and the failure
counts as a sync error in the metrics. A few lines.

**B. Also look in the cache first.** The controller has an index of the
Rollouts it watches by the Services they name. If the Rollout is there and
names the Service, no read is needed; the read is only for a Rollout this
controller does not watch (another instance ID). That removes the API call
from the common case. More change, and it is an optimisation on top of A,
not a replacement.

## Risks and what to check

- A read that keeps failing means the Service is never cleaned, which is the
  safe side: an orphaned Service keeps a selector that matches nothing new.
- The unit test `TestSyncServiceWithManagedByWithNoRolloutReference` has a
  Rollout that exists and does not name the Service; it stays as it is.

## Tests

- **Written, disabled:** `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead`
  in `test/e2e/service_controller_test.go`. It needs the controller inside
  the test binary. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead"
  ```

  It asserts that the controller writes nothing to the Service, not what the
  Service looks like a moment later, so it does not pass because something
  repaired the Service in time. Its Rollout is one the controller cannot
  have in its cache, so the read it makes fail is made with option A alone
  and with B on top.

- **Passing today:** `TestServicesNobodyManages` (a Service whose Rollout
  does not exist, or exists and does not name it, is cleaned, which has to
  stay), `TestServiceOfAnotherInstanceIsLeftAlone` (the same Service as in
  the disabled test, with a read that works: left alone),
  `TestServiceRepairedByItsRollout`.
- **To add with the fix:** a unit test in `service/` with the read of the
  Rollout answering an error: the sync returns it and sends no patch.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass, with option A and with
A and B.
