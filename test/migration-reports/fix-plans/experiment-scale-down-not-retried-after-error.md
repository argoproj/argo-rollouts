# Fix plan: a finished experiment keeps its pods when the scale-down fails once

**Status:** fixed, in the commit that changed this line, with option A
below. After a scaling of a ReplicaSet that the API server refused with
anything but a conflict, the controller reconciles the Experiment again ten
seconds later, and so on for as long as the ReplicaSet does not have its
size. Ten seconds is where the back-off of the controller's work queue
ends; the delay does not grow, which option B would give.
`TestExperimentScaleDownRetriedAfterError` runs by default now, where the
controller is inside the test binary. There is no unit test: the package
has none that reaches the API server.

Not done, and not changed: a template whose scale-down failed once stays
`Error` after a later scale-down has worked, with the message of the
failure, while its Experiment stays `Successful`. The retry is for a failed
scale-up too; by then the template is in `Error` and the Experiment is
terminating, so what is retried is the scale-down of what was scaled up.
What follows describes the controller as it was.

## The defect

When an Experiment is over, the controller scales its ReplicaSets to zero. If
that update fails with anything but a conflict, the controller writes the
error into the template's status and does not try again. The pods keep
running until something else makes the controller reconcile the Experiment:
a change of the Experiment or of its ReplicaSet's replica counts, or the
resync, 15 minutes by default.

A second effect of the same code: the template of an Experiment that ended
Successful is set to `Error`, while the Experiment stays `Successful`.

This is the Experiment controller's version of the dropped scale-down error
that was fixed for Rollouts (`workloadref-scaledown-conflict-ignored.md`).

## Evidence

Fork workflow run 46193877009 (commit `354db844`, Kubernetes 1.37,
controller inside the test binary), `TestExperimentScaleDownRetriedAfterError`.
The test makes the controller's updates of ReplicaSets fail with a 500 once
the Experiment runs, waits until the controller has made no write for three
seconds, lets updates through again and expects the ReplicaSet at zero
replicas within 90 seconds. (The test has since been changed to also go on
when the controller shows that it retries, so that it accepts a fix that
retries every second.)

| Time | What happened |
|---|---|
| 21:58:16.4 | duration over: `Template 'pod' transitioned from Running -> Successful`, `Experiment transitioned from Running -> Successful` |
| 21:58:16.448 | `Failed to scale scale-down-retried-pod down: injected by the e2e test … fails with 500`; `Template 'pod' transitioned from Successful -> Error: Unable to scale ReplicaSet for template 'pod' to desired replica count '0': …` |
| 21:58:16.463 | the reconcile that the status write set off fails the same way; it is the last reconcile of this Experiment in the log |
| 21:58:19 | the test lets updates through again |
| 21:59:49 | the test gives up: the ReplicaSet still has 1 replica, its pod is running, the Experiment is `Successful`, the template `Error` |

## Root cause

`scaleTemplateRS` in `experiments/experiment.go` records the error and
returns nothing:

```go
_, _, err := ec.scaleReplicaSetAndRecordEvent(rs, desiredReplicaCount)
if err != nil {
    templateStatus.Status = v1alpha1.TemplateStatusError
    templateStatus.Message = fmt.Sprintf("Unable to scale ReplicaSet for template '%s' to desired replica count '%v': %v", …)
}
```

`reconcile` returns a status, not an error, so the sync ends without one and
the work queue forgets the Experiment. The status write of that reconcile
sets off one more reconcile; when that one fails the same way the status
does not change, nothing is written, and no event follows.

A conflict is handled differently, one level down in
`scaleReplicaSetAndRecordEvent`: it asks for another reconcile in a second
and is not treated as an error.

## Options

**A. Ask for another reconcile, as for a conflict.** In the error branch
above, `ec.enqueueExperimentAfter(ec.ex, …)`. Smallest change. A fixed delay
means one failing update per delay for as long as the cause lasts; a delay
that grows is better than one second for ever.

**B. Return the error from the sync.** Let `reconcile` report that a scale
failed and have `syncHandler` return it after the status is written, as the
blue-green path of the Rollout controller now does. The work queue then
retries with its back-off, and the failure counts as a sync error in the
metrics. More code moves, and it is the more usual shape.

Either way, decide separately whether a failed scale-down should turn a
finished template into `Error`. Today it does, the Experiment's phase does
not follow, and a later successful scale-down does not take the `Error`
back.

## Risks and what to check

- A scale-up that fails goes through the same lines. Today that ends the
  Experiment in `Error`; with a retry it may recover instead. Decide whether
  that is wanted, or retry only for the scale-down.
- With option B the status of the reconcile has to be written before the
  error is returned.

## Tests

- **Written, disabled:** `TestExperimentScaleDownRetriedAfterError` in
  `test/e2e/experiment_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestExperimentScaleDownRetriedAfterError"
  ```

- **Passing today:** `TestExperimentScaleDownError` asserts the message in the
  template's status, which should stay.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
