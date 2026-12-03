# The four controller fixes: what the runs after them show

The fixes are for the four defects that the 30-run comparison of Phase 3 had
left open (`phase-3-results.md`, "Thirty runs each, reruns off"). Each has a
plan under `../fix-plans/` that now starts with what was done.

| Defect | Commit | Plan |
|---|---|---|
| A blue-green Rollout drops the error of scaling its `workloadRef` Deployment down | `1f407117` | `workloadref-scaledown-conflict-ignored.md` |
| A Rollout sits idle for up to ten seconds after a streak of sync errors | `55b012fc` | `rollout-idles-after-error-backoff.md` |
| The canary Service flaps after an abort with traffic routing | `75b978be` | `canary-service-flap-after-abort.md` |
| A rollback is not recognised when two revisions are a second apart or less | `561fef76` | `rollback-not-detected-within-one-second.md` |

Three runs on the fork at `c55ff419`, Kubernetes 1.37 unless said otherwise.

## Thirty runs, reruns off (46189254527)

Six jobs of five runs, parallelism 8, controller inside the test binary.

| | Before, separate controller (46107323320, `9f52246a`) | Before, in-process (46113140366, `1e198b70`) | After (46189254527) |
|---|---|---|---|
| Runs that passed | 20 of 30 | 21 of 30 | 26 of 30 |
| Run time, median (min to max) | 326 s (279 to 427) | 379 s (288 to 471) | 356 s (289 to 438) |
| Recovered panics | 0 | 0 | 0 |

The tests the four defects made fail, in runs out of 30:

| Test | Before, separate | Before, in-process | After |
|---|---|---|---|
| `TestCanaryScaleDownOnAbort` | 2 | 4 | 0 |
| `TestScaleDownOnSuccess` | 2 | 1 | 0 |
| `TestBlueGreenAnalysis` | 2 | 0 | 0 |
| `TestIstioSubsetSplitExperimentStep` | 2 | 0 | 0 |

The tests written for the defects passed in all 30 runs:
`TestScaleDownOnSuccessUpdateConflict`, `TestCanaryAbortSwitchesCanaryServiceOnce`,
and `TestBlueGreenDuration_SupersededRollback` with its original body.

**Idle after error back-off, measured directly.** In the controller log of
`TestIstioSubsetSplitExperimentStep`, the time from `Rollout step 1/2
completed` to `Created Experiment`, per run:

| | Before (46113140366) | After |
|---|---|---|
| Longest | 8 s | 1 s |
| Runs with 2 s or more | 13 of 30 | 0 of 30 |

The count of "pauses of 8 seconds or more after a streak of errors" that the
plan had proposed as the measure was 31 before and 37 after. It is not a
measure of the defect: it also counts a rollout that has done its next step
and is waiting for something. The plan says so now.

**What still failed**, in 4 of the 30 runs:

| Test | Runs | What it was |
|---|---|---|
| `TestRolloutAbortWhenStepFails` | 3 | The test asserted three step plugin statuses as soon as the rollout was Degraded. The controller writes the third about 50 ms later, in its next reconcile; the dump printed after each failure has all three. The test now waits for the third (`312a36ea`, with a body exception). |
| `TestCanaryProgressDeadlineExceededWithPause` | 1 | The pods of its manifest have a readiness probe every 30 seconds. A pod that misses the first probe is ready after 40 seconds instead of 10, and three of those in a row take longer than the 90 seconds the test waits. Not changed. |

Not seen in these 30 runs, and still not looked into: the event-list
failures of `TestBlueGreenUpdate` and `TestRolloutAbortRetryPromote`,
`TestBlueGreenKitchenSink`, and the `Successful` instead of `Inconclusive`
of `TestCanaryBackgroundAnalysisLongRunningJob`.

## The default run on four Kubernetes versions (46189252170)

All four jobs passed: 1.34 with the controller as a process of its own, 1.35
to 1.37 with it inside the test binary. 142 tests passed and 9 were skipped
on 1.34; 145 and 6 on the others.

Two tests on 1.34 passed on their second attempt, `TestFixInvalidSpec` and
`TestRolloutAbortStepsWhenAborted`. Both had waited 90 seconds for a status
that the dump printed after the timeout shows the rollout in.

**What that is, as far as it is known.** The same happened twice in a later
full run (46197999412, commit `4190bf35`, Kubernetes 1.35):
`TestFixInvalidSpec` and `TestCanaryUnScaleDownOnAbort`. For the first, the
controller's log is in the failure output: the wait began at 22:52:25, the
controller wrote `phase: Degraded` at 22:52:26.031, and nothing else changed
the rollout. The wait watches the rollout. Its watch is opened without a
resource version, so it begins with the rollout as it is, and it should then
have reported that one change. It did not, in 90 seconds.

Why the change did not arrive is not established. In the same run, on
1.34, the event watch of another test received an error from the API server
instead of an event: `etcdserver: mvcc: required revision is a future
revision`. The four timeouts of these two runs and that error were all in
the 1.34 and 1.35 jobs.

**What was changed.** `WaitForRolloutCondition` now looks at the rollout
itself whenever its watch has been silent for 15 seconds, and accepts the
state if the controller has seen the rollout's current spec. A first version
of this (`1967f909`) looked only when the watch had reported nothing at all;
that does not cover these cases, where the watch reports the rollout as it
was and then goes silent, and the two failures of the later run happened
with it in place. An earlier text of this section said the wait never looks
at the rollout it starts from. That was wrong.

The full run after the change (46201260729, commit `dad6dfbe`) passed on the
four versions without such a timeout. That is one run, and it does not show
that the change works: of the three full runs before it, two had two such
timeouts each and one had none, and the warning the wait logs when it takes
this way out is in the output of tests that pass, which is not kept.

## The 48 seeded bugs (46189256997)

`killmatrix` against the baseline of the unconverted suites passes, as it did
before the fixes: every pair of patch and test that the old suites caught
and that is compared still fails, with the one recorded exception (patch 40
with `TestALBExperimentStepNoSetWeightMultiIngress`).

- Patch 02 is now also caught by `TestCanaryAbortSwitchesCanaryServiceOnce`,
  and patch 28 by `TestScaleDownOnSuccessUpdateConflict`, on all three
  attempts each.
- Patch 48, a failed DestinationRule sync that ends the controller, ended the
  test process with the nil-pointer panic again; 65 tests are reported as
  failed.
- `TestRolloutRestart` fails under patch 18, which nothing in the baseline
  caught, as it did in the seeded-bug run before the fixes (46113147342). In
  this run it also failed under patch 33, in a job that had eleven failures
  and therefore no reruns: one attempt, not looked into.
- Patch 42 is still caught by nothing.
- The recorded exception for patch 27 with `TestBlueGreenDuration_ScalingOnly`
  was again not needed.
