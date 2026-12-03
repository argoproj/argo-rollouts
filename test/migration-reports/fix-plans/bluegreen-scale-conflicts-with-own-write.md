# Fix plan: scaling a promoted blue-green Rollout fails one sync on the controller's own write

**Status:** open. Nothing in the controller is changed. The test that shows
it, `TestScalingAPromotedBlueGreenRolloutHasNoFailedSync` in
`test/e2e/rollout_canary_bluegreen_test.go`, is a known failure: it is skipped
by default and runs when it is asked for by name.

## The defect

When `spec.replicas` of a blue-green Rollout is changed while the Rollout is
on its stable version, the controller updates the one ReplicaSet twice in the
same sync. The first update scales it. The second is made with the object as
it was before the first, the API server refuses it as a conflict, and the sync
ends in an error. The Rollout goes through the rate limiter and is synced
again, which finds the ReplicaSet at its size and writes the status.

What a user sees is nothing but the delay and an error in the controller's
log for every change of size, by a person or by an autoscaler. The Rollout
ends at the right size. The cost is the retry: the status of the Rollout
follows a moment later than it could, and after several changes in a row the
back-off of the rate limiter grows.

## Evidence

Fork run 46309684779 (commit `5daa4d01`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off): the test failed in 3 of 3
passes on its one assertion, that no sync of the controller ended in an
error. The controller's log of the first pass, for a Rollout of one replica
scaled to two:

| Time | Log |
|---|---|
| 21:04:16.521 | `Started syncing rollout`, `Syncing replicas only due to scaling event` |
| 21:04:16.521 | `Reconciling stable ReplicaSet 'bg-scaled-promoted-7df88d5fd7'` |
| 21:04:16.533 | `Scaled up ReplicaSet bg-scaled-promoted-7df88d5fd7 (revision 1) from 1 to 2` |
| 21:04:16.535 | `rollout syncHandler error: failed to reconcileBlueGreenReplicaSets in syncReplicasOnly: failed to scaleReplicaSetAndRecordEvent in reconcileNewReplicaSet: … Operation cannot be fulfilled on replicasets.apps "bg-scaled-promoted-7df88d5fd7": the object has been modified; please apply your changes to the latest version and try again` |
| 21:04:16.536 | `Started syncing rollout` (the retry; no error) |

The other two passes have the same lines, with 28 and 8 milliseconds between
the scale and the error. At the end the Rollout is Healthy with two pods.

## The cause

`reconcileBlueGreenReplicaSets` (`rollout/bluegreen.go`) first sizes the
stable ReplicaSet (`reconcileBlueGreenStableReplicaSet`) and then the new one
(`reconcileNewReplicaSet`). Once a Rollout is promoted the two are the same
object in the context. `scaleReplicaSet` (`rollout/sync.go`) works on a copy
of the ReplicaSet it is given, sends the copy and returns what the API server
answered; `reconcileBlueGreenStableReplicaSet` does not keep that answer. So
the context still has the ReplicaSet with one replica and its old resource
version, the second step finds that it still has to be scaled, and sends an
update from that stale object.

## Options

**A. Do not size the stable ReplicaSet apart when it is the new one.** In
`reconcileBlueGreenReplicaSets`, skip `reconcileBlueGreenStableReplicaSet`
when `c.stableRS == c.newRS` (the same hash): `reconcileNewReplicaSet` sizes
it in the same sync. One condition; nothing changes for a Rollout in the
middle of an update, where the two are different ReplicaSets.

**B. Keep what the API server answered.** Have the scale functions put the
updated ReplicaSet back into the context wherever that ReplicaSet is held
(`newRS`, `stableRS`, `allRSs`, `olderRSs`, `otherRSs`). This removes the
stale object for every later step of the sync, in canary too, and is the
larger change: every caller that reads a ReplicaSet after a scale would see
the new one.

A is the smaller change and is enough for the defect as observed.

## How a fix is checked

Remove the `KnownFailure` line from
`TestScalingAPromotedBlueGreenRolloutHasNoFailedSync` and its entries in
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. The
tests that scale a blue-green Rollout while it waits for promotion
(`TestBlueGreenScaledWhileItWaitsForPromotion`,
`TestBlueGreenPreviewReplicaCountScaledWhileItWaits`,
`TestBlueGreenScaledDuringPostPromotionAnalysis`) have to pass as before.
