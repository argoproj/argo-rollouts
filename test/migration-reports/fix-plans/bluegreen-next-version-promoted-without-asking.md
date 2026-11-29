# Fix plan: a blue-green version applied before the last one is stable is promoted without anyone asking

**Status:** open. Nothing in the controller is changed. The test that shows
it, `TestBlueGreenNextVersionWaitsForItsOwnPromotion` in
`test/e2e/rollout_canary_bluegreen_test.go`, is a known failure: it is
skipped by default and runs when it is asked for by name.

## The defect

A blue-green Rollout with `previewReplicaCount` and
`autoPromotionEnabled: false` shows a new version at the preview size and
waits for a person to promote it. That gate is skipped for a version that is
applied while the version before it is promoted and not the stable one yet:
while it scales up to its full size, while the active Service is being
switched, or while its post-promotion analysis runs. The new version gets
all its pods at once, is not paused, and takes the active Service as soon as
its pods are ready. Production traffic goes to a version nobody promoted.

By the code the same holds with `autoPromotionSeconds`: the wait is skipped.
That case was not run.

Who gets there: anyone whose pipeline applies the next change soon after a
promotion. With a post-promotion analysis the window is as long as the
analysis; without one it is the time the promoted version takes to get its
pods and the Service.

## Evidence

Fork run 46314531540 (commit `98ebec24`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). The Rollout has two
replicas, `previewReplicaCount: 1`, no auto-promotion and a post-promotion
analysis of 45 seconds. The test promotes the second version, waits until
the active Service is on it and the analysis has begun, and applies a third
version. It failed in 3 of 3 passes on three assertions, the same each time:

| Asserted | Found |
|---|---|
| the active Service stays on the second version | it is on the third |
| the third ReplicaSet has `previewReplicaCount` pods, one | it has two |
| the Rollout has the pause `BlueGreenPause` | it has no pause; its phase is Progressing, "waiting for analysis to complete", for the post-promotion analysis of the third version |

The controller's log of the first pass, from the moment the third version is
applied:

| Time | Log |
|---|---|
| 21:56:48 | for the second version, after its promotion: `setting scaleUpPreviewCheckPoint to true`, `Patched: {"status":{"blueGreen":{"scaleUpPreviewCheckPoint":true},"controllerPause":null}}` |
| 21:56:49.397 | the test applies the third version |
| 21:56:49.434 | `Created ReplicaSet bg-next-version-6d8b767975 (revision 3)` |
| 21:56:49.453 | `Switched selector for service 'bg-next-version-preview'`, `Rollout completed … status=Superseded` |
| 21:56:49.490 | `Scaled up ReplicaSet bg-next-version-6d8b767975 (revision 3) from 0 to 2` |
| 21:56:50 | `skipping pause: scaleUpPreviewCheckPoint passed` |
| 21:56:50.143 | `Switched selector for service 'bg-next-version-active' from '69fb4d9496' to '6d8b767975'` |
| 21:56:50 | `Created Post Promotion AnalysisRun bg-next-version-6d8b767975-3-post` |

Three quarters of a second from the change to production. No line between
them adds a pause or sets the checkpoint again: the status still has it from
the second version.

A unit test pins the same in one pass, without a cluster: `TestBlueGreenStatus`
(`rollout/status_logic_test.go`), the case with the checkpoint set and a
changed pod template, and `TestBlueGreenPauseIsOverOncePreviewCheckPointIsPassed`
(`rollout/bluegreen_logic_test.go`).

## The cause

`status.blueGreen.scaleUpPreviewCheckPoint` says that the preview of the
version under way was promoted and may be scaled to its full size. Three
places read it as "the pause before promotion is over":
`reconcileBlueGreenPause` (`rollout/bluegreen.go`: "skipping pause"),
`CompletedBlueGreenPause` (`rollout/pause.go`), which the switch of the
active Service asks, and `NewRSNewReplicas`
(`utils/replicaset/replicaset.go`), which sizes the new ReplicaSet.

The field is meant to be reset when the version becomes stable or the pod
template changes; the comment in `calculateScaleUpPreviewCheckPoint` says
so. `promoteStable` does the first. For the second, `resetRolloutStatus`
sets the field to false in the status that is being built, and then
`blueGreenStatus` overwrites that with `calculateScaleUpPreviewCheckPoint`,
which begins:

```go
prevValue := c.rollout.Status.BlueGreen.ScaleUpPreviewCheckPoint
if prevValue {
	return true
}
```

It reads the status as it was before the pass, so a value that is true stays
true through the change of the template, and is written back for the new
version.

## Options

**A. Do not carry the checkpoint over a change of the template.** In
`calculateScaleUpPreviewCheckPoint`, keep the previous value only while the
status it comes from is about the same version:
`c.rollout.Status.CurrentPodHash == newStatus.CurrentPodHash`. One
condition. From the pass after the change the three readers see false: the
new ReplicaSet gets the preview size and the Rollout is paused.

In the pass that sees the change itself, the readers still have the old
status. `NewRSNewReplicas` is safe there: it asks first whether the new
ReplicaSet is the version the status is about. The two pause checks are not,
so that pass adds no pause and would let the active Service go to the new
ReplicaSet if it were ready at once, which a new ReplicaSet is not, and
which a ReplicaSet that still has its pods, as in a rollback inside
`scaleDownDelaySeconds`, can be.

**B. A, and the readers ask whose checkpoint it is.** One function, say
`previewCheckPointPassed(rollout, newRS)`, true when the field is set and
the status is about the new ReplicaSet, used by `reconcileBlueGreenPause`,
`CompletedBlueGreenPause` and `NewRSNewReplicas`. This closes the pass that
A leaves, at the cost of touching the three readers.

B is what makes the gate hold in every pass; A alone closes the case that
was observed. A rollback to a version that is still running is fast-tracked
by design in some cases (`isBlueGreenFastTracked`), which a fix has to leave
as it is.

## How a fix is checked

Remove the `KnownFailure` line from
`TestBlueGreenNextVersionWaitsForItsOwnPromotion` and its entry in
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. The
case of `TestBlueGreenStatus` that pins today's behaviour turns round: with
a changed pod template the checkpoint is false. For B, rows for the three
readers with a checkpoint that belongs to another version. The tests of
`previewReplicaCount` that exist have to pass as before:
`TestBlueGreenPreviewReplicaCount`, `TestBlueGreenPreviewReplicaCountScaledWhileItWaits`
and `TestBlueGreenScaledWhileItWaitsForPromotion`.
