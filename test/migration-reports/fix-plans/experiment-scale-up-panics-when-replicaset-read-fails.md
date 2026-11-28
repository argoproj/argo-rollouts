# Fix plan: the experiment controller panics when the read before a scale-up fails

**Status:** fixed, in the commit that added this file, with the change below.
`TestExperimentReplicaSetGetError` is the test. This one was fixed without
asking first, because it makes the e2e run fail at random: see "Why now".

## The defect

Before it scales a template's ReplicaSet up, the controller reads the
ReplicaSet from the API server. When that read fails, the controller goes on
with the empty object the client returns next to the error, and dereferences
its `spec.replicas`, which is nil. The reconcile panics. The worker recovers
from the panic, logs a stack trace as an error, and retries the Experiment.

Nothing is lost: the retry normally succeeds. What a user sees is a stack
trace in the controller log and a `Recovered from Panic` sync error in the
metrics, for something as ordinary as a ReplicaSet that was deleted a moment
ago.

## Evidence

Fork workflow run 46193877009 (commit `354db844`, Kubernetes 1.37, the
Experiment tests only, controller inside the test binary).

**With an injected failure.** `TestExperimentReplicaSetGetError` makes the
controller's first read of a ReplicaSet in its namespace fail with a 500:

```
21:58:22.634 warning Unable to get updated rs '' experiment=rs-get-error
21:58:22.634 error Recovered from panic: runtime error: invalid memory address or nil pointer dereference
  experiments.(*experimentContext).scaleReplicaSetAndRecordEvent   experiments/replicaset.go:281
  experiments.(*experimentContext).scaleTemplateRS                 experiments/experiment.go:279
  experiments.(*experimentContext).reconcileTemplate               experiments/experiment.go:164
21:58:22.635 error experiment syncHandler error: Recovered from Panic experiment=rs-get-error
```

The Experiment was Running a second later.

**Without one.** The same panic, same two frames, happened once more in that
run with no fault injected, at 21:59:31, for the Experiment `collide` of
another test while that test's namespace was being deleted. The log before
it: the Experiment's ReplicaSet was gone, the controller created it again,
its status write failed with `experiments.argoproj.io "collide" not found`,
and in the next reconcile the read of the new ReplicaSet failed (`Unable to
get updated rs ''`). An Experiment that is deleted while it runs can go
through this: its ReplicaSet is garbage-collected while the controller still
has the Experiment in its cache.

## Root cause

`scaleTemplateRS` in `experiments/experiment.go`:

```go
updatedRS, err := ec.kubeclientset.AppsV1().ReplicaSets(ec.ex.Namespace).Get(ctx, rs.Name, metav1.GetOptions{})
if err != nil {
    ec.log.Warnf("Unable to get updated rs '%s'", updatedRS.Name)
} else {
    ec.templateRSs[template.Name] = updatedRS
}
rs = updatedRS
```

The typed client returns a non-nil, empty object together with an error, so
`rs` becomes an empty ReplicaSet and `*(rs.Spec.Replicas)` in
`scaleReplicaSetAndRecordEvent` is a nil dereference. The warning also prints
the name of the empty object, which is why it reads `''`.

## The change

On a failed read, log the error, ask for another reconcile in a second, and
do not scale in this one:

```go
if err != nil {
    ec.log.Warnf("Unable to get updated rs '%s': %v", rs.Name, err)
    ec.enqueueExperimentAfter(ec.ex, time.Second)
    return
}
ec.templateRSs[template.Name] = updatedRS
rs = updatedRS
```

This keeps what happened before in effect, a retry, without the panic. If
the ReplicaSet is gone, the next reconcile does not find it and creates it,
as it did after the panic.

## Alternative considered

Scale the ReplicaSet as the cache has it when the read fails. If the
ReplicaSet is gone, that update fails with "not found", and a failed scale
puts the template in Error for good. Today's outcome for a ReplicaSet that
disappears is that it is created again; the alternative would turn that into
a failed Experiment.

## Why now

The e2e run fails when the controller inside the test binary recovers from a
panic, whichever test caused it. With the unprovoked case above, every test
that ends with a running Experiment can set it off when its namespace is
deleted. The 30 full runs before these tests existed (fork run 46189254527)
had no panic; the first run with twenty more Experiment tests had one.

## Tests

`TestExperimentReplicaSetGetError` in
`test/e2e/experiment_controller_test.go`: one failed read, then the
Experiment has to get to Running. The harness fails a test in whose namespace
the controller recovered from a panic, which is what failed this test before
the fix. It needs the controller inside the test binary.

## How to validate

The test passes, and repeated runs of the e2e tests end without `Recovered
from panic` in the controller log.
