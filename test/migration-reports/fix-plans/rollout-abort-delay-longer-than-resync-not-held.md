# Fix plan: an abort delay longer than the resync period does not hold the canary at all

**Status:** open. Nothing in the controller is changed. The test that shows
it, `TestRolloutAbortDelayOfAnHourHoldsTheCanary` in
`test/e2e/rollout_controller_test.go`, is a known failure: it is skipped by
default and runs when it is asked for by name.

## The defect

`abortScaleDownDelaySeconds` keeps the canary ReplicaSet of an aborted
Rollout with traffic routing for that many seconds, so that the canary can
be looked at, or the update retried without waiting for pods. With a value
that is longer than the resync period of the controller (`--rollout-resync`,
15 minutes by default) the ReplicaSet is not kept: it gets its deadline, and
the next pass, a few milliseconds later, scales it to zero.

So the setting works up to the resync period and is ignored beyond it.
Somebody who sets an hour to keep the canary for a post-mortem loses it at
once. The
ReplicaSet keeps the deadline annotation, and `kubectl argo rollouts get`
shows it scaled down with `delay:59m`.

The default is 30 seconds, so a Rollout that does not set the field is not
affected. A blue-green Rollout goes through the same code after an abort;
by reading, the size it is given without the hold is its full size, so its
preview ReplicaSet is not lost early. That was not run.

## Evidence

Fork run 46314953197 (commit `a00abb00`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). An ALB canary with one
canary pod at a pause step and `abortScaleDownDelaySeconds: 3600` is
aborted. The test waits for the canary ReplicaSet to have its deadline and
then for it to be unchanged for five seconds, and asserts that it still has
its pod. It failed in 3 of 3 passes: `spec.replicas` was 0, with a deadline
an hour ahead.

The controller's log of the first pass:

| Time | Log |
|---|---|
| 22:01:07.710 | `Scale down new rs 'canary-scaledownd-on-abort-55cbd446f6' on abort (1h0m0s)` |
| 22:01:07.714 | `Set 'scale-down-deadline' annotation on '…-55cbd446f6' to 2026-11-29T23:01:07Z (1h0m0s)` |
| 22:01:07.721 | the status is written; the pass is over |
| 22:01:07.724 | the next pass: `New rs '…-55cbd446f6' has scaledown deadline annotation: 2026-11-29T23:01:07Z`, `RS '…-55cbd446f6' has not reached the scaleDownTime` |
| 22:01:07.727 | `Scaled down ReplicaSet canary-scaledownd-on-abort-55cbd446f6 (revision 2) from 1 to 0` |

In the other two passes the scale-down came 13 and 33 milliseconds after
the deadline was set. The log has no line `rollout enqueue due to
scaleDownDelay`, which is what the controller says when it holds the
ReplicaSet.

With 30 seconds in the same manifest the ReplicaSet is held until its
deadline: `TestRolloutScaledDuringAbortDelay`, which runs by default.

Without a cluster: `TestNewReplicaSetPlan` (`rollout/replicaset_logic_test.go`)
has the two rows, a deadline 29 minutes ahead that holds and one 31 minutes
ahead that does not, with a resync period of 30 minutes.

## The cause

`newReplicaSetPlan` (`rollout/replicaset.go`), for a ReplicaSet whose
deadline is still ahead:

```go
remainingTime := scaleDownAt.Sub(now.Time)
if remainingTime < c.resyncPeriod {
	plan.hold = true
	plan.requeueAfter = &remainingTime
}
return plan
```

The comparison with the resync period is there to decide whether the
Rollout has to be looked at again by a timer: a deadline that is further
away than the next resync needs none, the resync comes first. The hold is
inside the same condition, so without the timer there is no hold either,
and the plan is the one of a Rollout that has no delay: the size the
weights ask for, which is zero after an abort.

The function that does the same for old ReplicaSets, `scaleDownDelayPlan`,
has the two apart: the timer inside the comparison, the hold outside.

This is the code as it is upstream; the function was taken out of
`reconcileNewReplicaSet` on this branch without a change of behaviour.

## Options

**A. Hold whenever the deadline is ahead.** Set `plan.hold` for every
deadline that is not reached, and keep only the timer inside the comparison
with the resync period. Two lines move. With a deadline beyond the resync
period the Rollout is looked at again at each resync until the deadline is
near enough for the timer, as for old ReplicaSets.

**B. A, and always set the timer.** Requeue after the remaining time
whatever the resync period is. It does not depend on the resync, which a
cluster may set to a long time; a timer of an hour in the work queue is
lost when the controller restarts, and the resync or the start-up list
covers that.

A is the smaller change and is how the neighbouring function does it.

## How a fix is checked

Remove the `KnownFailure` line from
`TestRolloutAbortDelayOfAnHourHoldsTheCanary` and its entry in
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. The row
of `TestNewReplicaSetPlan` for a deadline beyond the resync period turns
round: it holds, without a timer for A and with one for B.
`TestRolloutScaledDuringAbortDelay`, `TestCanaryScaleDownOnAbort` and
`TestBlueGreenScaleDownOnAbort` have to pass as before.
