# Fix plan: a ReplicaSet name collision puts the experiment controller in a loop

**Status:** fixed, in the commit that changed this line, with option A
below and one addition. When a ReplicaSet of the wanted name exists and is
not the Experiment's own, the template is set to `Error` with a message
that names the ReplicaSet and whose it is, for example
`Failed to create ReplicaSet for template 'b': a ReplicaSet named 'collide-a-b' exists and is controlled by Experiment 'collide'`,
and the Experiment ends in `Error`. Nothing is written per attempt any
more, and the collision count is no longer written at all.

The addition: a ReplicaSet that is controlled by an Experiment of the same
name with another UID is what a deleted Experiment left behind, and the
garbage collector removes it. For that one the controller writes nothing
and looks again every second. Without this, deleting an Experiment and
making it again under its name would have ended the new one in `Error`
whenever the old ReplicaSet was still there; before the fix it ran after a
short burst of the loop described below.

`TestExperimentReplicaSetNameCollision` runs by default now and asserts the
final phase, the message, one status entry and that the Experiment is not
written again. `TestExperimentWaitsForTheReplicaSetOfItsPredecessor` is new
and has the addition. The unit test is `TestReplicaSetNameHolder` in
`experiments/logic_test.go`. Option B is not done. Not done either: an
Experiment that was looping when the controller is upgraded keeps its long
list of template statuses.

A correction to the addition, made after a full run (fork run 46296098832,
the Kubernetes 1.36 job) in which
`TestExperimentWaitsForTheReplicaSetOfItsPredecessor` failed its first
attempt: the old ReplicaSet was removed between the create that was refused
and the read that asks who has the name. The read then said "not found",
and that error put the template and the Experiment in `Error` for good
(`Failed to create ReplicaSet for template 'pod': replicasets.apps
"again-pod" not found`), although the name had just become free. The
controller now treats "not found" at that place as what it is: it writes
nothing and looks again after a second. The same two calls were there
before the fix, so the window is not new, but waiting for a ReplicaSet to
go makes it much more likely to be hit.
`TestExperimentTriesAgainWhenTheNameWasFreedMeanwhile` is new and makes it
happen every time, by having the create refused when nothing has the name.

What follows describes the controller as it was.

## The defect

The ReplicaSet of an Experiment's template is named `<experiment>-<template>`.
When a ReplicaSet of that name exists and is not this Experiment's, the
controller cannot create its own. It then:

- never resolves it: the Experiment stays `Pending`. Going by the code, not
  even the progress deadline ends that (see the root cause); the run below
  lasted 90 seconds;
- reconciles the Experiment again at once, about 14 times a second in the
  run below, each time with a failed `create` and a status write;
- appends one entry to `status.templateStatuses` every time, so the
  Experiment object grows without bound.

Two Experiments collide when their names and template names join to the same
string: `collide` with template `a-b`, and `collide-a` with template `b`.
Any other ReplicaSet of that name in the namespace does the same.

## Evidence

Fork workflow run 46193877009 (commit `354db844`, Kubernetes 1.37,
controller inside the test binary), `TestExperimentReplicaSetNameCollision`:
the first Experiment runs, the second is created and the test waits 90
seconds for it to run.

- The second Experiment was `Pending` when the test gave up, with **1281**
  entries in `status.templateStatuses`: one for the template, and 1280
  identical copies of `{name: b, collisionCount: 1, replicas: 0, …}`. Its
  `metadata.generation` was 1285.
- The controller's writes in that namespace in those 90 seconds: **1287**
  `patch experiments` and **1282** `create replicasets`.
- The controller log has this pair 1286 times, from 21:58:00 to 21:59:31:

  ```
  Found a hash collision - bumped collisionCount (0->1) to resolve it  experiment=collide-a
  Failed to create ReplicaSet: replicasets.apps "collide-a-b" already exists  experiment=collide-a template=b
  ```

- The first Experiment kept its ReplicaSet and stayed `Running`.

## Root cause

`createReplicaSet` in `experiments/replicaset.go`, on `AlreadyExists` for a
ReplicaSet that is not the Experiment's own:

```go
newTemplate := v1alpha1.TemplateStatus{
    Name:           template.Name,
    CollisionCount: new(int32),
}
preCollisionCount := *newTemplate.CollisionCount
*newTemplate.CollisionCount++

statusCpy := ec.ex.Status.DeepCopy()
statusCpy.TemplateStatuses = append(statusCpy.TemplateStatuses, newTemplate)
… patch the Experiment with that list …
return nil, err
```

Four things are wrong together:

1. **The count does not change the name.** `newReplicaSetFromTemplate` puts
   the collision count into the pod template hash, and the hash into labels
   and selector. The name stays `<experiment>-<template>`, so the next
   attempt collides again.
2. **The count is not counted.** It starts from a new zero every time, hence
   `(0->1)` in every log line.
3. **The list is appended to, not updated.** Every attempt adds an entry for
   the same template.
4. **Every attempt writes the Experiment**, the write is a change event, and
   Experiments are enqueued without a rate limit
   (`controllerutil.Enqueue`). That is the loop.

The progress deadline does not end it either: the template's transition time
is not set while there is no ReplicaSet, so the deadline is always measured
from now.

Upstream fixed a hot loop on a ReplicaSet name collision in 2019 (#236,
`773f933d`). The unit test for the collision, `TestNameCollision`, asserts
the status patch with the collision count and then a second patch without
it; it passes with the behaviour above.

## Options

**A. Fail the template.** On a ReplicaSet of the wanted name that is not the
Experiment's own, set the template to `Error` with a message that names the
ReplicaSet and its owner, and write nothing else. The Experiment ends in
`Error`, visibly, once. Smallest change; nothing about names changes for
anyone. The collision count in the status would no longer be written.

**B. Make the count part of the name.** Keep the count in the template's
status entry (update the entry, do not append), and name the ReplicaSet
`<experiment>-<template>-<count>` when the count is above zero. This is what
the count was for. It changes what a ReplicaSet of an Experiment can be
called, which the Service name, the status and anything that looks
ReplicaSets up by name have to follow.

Independently of A or B, the append in point 3 should become an update, so
that no path can grow the list.

## Risks and what to check

- Rollouts create Experiments and read `templateStatuses` for the ReplicaSet
  hash and the Service name; with option B check the traffic routers that
  use them (`rollout/trafficrouting`, the Istio and ALB experiment steps).
- An Experiment that was looping when the controller is upgraded has a long
  `templateStatuses` list; whichever option is taken should also tolerate,
  or trim, duplicates for one template.

## Tests

- **Written, disabled:** `TestExperimentReplicaSetNameCollision` in
  `test/e2e/experiment_controller_test.go` expects the second Experiment to
  come to rest either way: running with a ReplicaSet of its own (option B),
  or in a final phase with a message (option A), and with one status entry
  for its one template. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestExperimentReplicaSetNameCollision"
  ```

- **Passing today:** `TestExperimentReplicaSetNameCollisionLeavesTheFirstAlone`
  asserts what holds with the defect and has to hold after any fix: the
  Experiment that came first keeps its ReplicaSet and goes on running.
- **Unit:** `TestReplicaSetSemanticallyEqual` in `experiments/logic_test.go`
  covers the decision that a ReplicaSet is not the Experiment's own.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`. The test has to pass, and the dump of a
failure prints the controller's writes in the namespace: a handful, not
thousands.
