# The thirteen controller fixes: what the runs after them show

The cluster tests written in Phase 4 for the packages `analysis`, `service`,
`ingress` and `experiments` showed thirteen defects of the controllers. Each
got a test that was skipped by default as a known failure, and a plan under
`../fix-plans/`. All thirteen are fixed, each with the smaller option of its
plan; each plan now starts with what was done and what was not.

No test of `test/e2e` is a known failure any more, and
`test/e2e/expected-skips.txt` has no entry for one.

| Defect | Commit | Plan | Cluster test, now run by default |
|---|---|---|---|
| A Prometheus metric stores its query, with the values of Secrets, in the status of the run | `de63ab07` | `analysisrun-secret-in-metric-metadata.md` | `TestAnalysisRunSecretNotInMetricMetadata` |
| A completed run is not deleted when its time to live passes | `11a444e6` | `analysisrun-not-deleted-when-ttl-passes.md` | `TestAnalysisRunDeletedWhenTTLPasses` |
| A run that the controller refuses gets no `completedAt`, so it never expires | `a6ecd2eb` | `analysisrun-refused-run-never-expires.md` | `TestAnalysisRunRefusedExpires` |
| The wildcard `*` of `dryRun` and `measurementRetention` rules is refused | `3ce19eaf` | `analysisrun-wildcard-rule-refused.md` | `TestAnalysisRunDryRunWildcard` |
| A run that fails by `consecutiveSuccessLimit` has no message and counts its metric as successful | `7b54a7f6` | `analysisrun-consecutive-success-limit-summary.md` | `TestAnalysisRunConsecutiveSuccessLimitNotReached` |
| One failed read of a Secret ends a run in Error | `f7c7fc96` | `analysisrun-secret-read-error-ends-run.md` | `TestAnalysisRunSecretReadErrorIsRetried` (in-process) |
| One failed read of a Rollout strips its Service of the selector hash | `98a558cf` | `service-stripped-when-rollout-read-fails.md` | `TestServiceKeepsItsSelectorWhenTheRolloutCannotBeRead` (in-process) |
| A Service that has lost its selector hash is not repaired | `98a558cf` | `service-without-hash-not-repaired.md` | `TestServiceWithoutHashIsRepaired` |
| A deleted canary Ingress is not made again | `ffd67bd4` | `ingress-deleted-canary-ingress-not-recreated.md` | `TestIngressCanaryIngressRecreated` |
| The ALB Ingress of another controller's Rollout is reset | `ffd67bd4` | `ingress-alb-reset-for-rollout-of-another-instance.md` | `TestIngressALBOfAnotherInstanceIsLeftAlone` |
| The scale-down of a finished Experiment is not tried again after an error | `5b5a523e` | `experiment-scale-down-not-retried-after-error.md` | `TestExperimentScaleDownRetriedAfterError` (in-process) |
| A ReplicaSet name collision puts the Experiment controller in a loop | `01ca63df` | `experiment-replicaset-name-collision-loop.md` | `TestExperimentReplicaSetNameCollision`, and the new `TestExperimentWaitsForTheReplicaSetOfItsPredecessor` |
| An Experiment's record of its AnalysisRuns goes stale; with a required analysis a terminated Experiment never ends | `67acff2e` | `experiment-analysis-status-stale.md` | `TestExperimentTerminateWithRequiredAnalysis`, `TestExperimentShowsRunningAnalysis`, and the new `TestExperimentRequiredAnalysisSucceedsWhileAnotherRuns` |

"(in-process)" marks a test that makes calls of the controller fail and so
needs the controller inside the test binary; it is skipped where the
controller is a process of its own.

## Before

Each of these tests failed before its fix, in the fork runs its plan names
under "Evidence" (46207858620 and 46213347174 for the analysis controller,
46215829798 and 46221593724 for the service controller, 46215691109 and
46216368130 for the ingress controller, 46193877009 and 46195532654 for the
Experiment controller). Where a plan says how often its test was run, it
failed every time, with one exception: `TestExperimentShowsRunningAnalysis`
passed about two times in three.

## After

Three runs on the fork, Kubernetes 1.37 with the controller inside the test
binary unless said otherwise.

| Run | Commit | What ran | Result |
|---|---|---|---|
| 46278678569 | `f7c7fc96` (the six fixes of the analysis controller) | the 19 cluster tests of the analysis controller, three times, reruns off | all 19 passed all three times; 23 to 29 seconds per run |
| 46280771566 | `67acff2e` (all thirteen) | the 62 cluster tests of the four controllers (19 analysis, 33 Experiment, 4 ingress, 6 service), three times, reruns off | all 62 passed all three times, none skipped; 63 to 89 seconds per run |
| 46280774455 | `67acff2e` | the whole suite on Kubernetes 1.34 to 1.37, as CI runs it | passed on all four; 208 tests; 384, 391, 471 and 567 seconds |

In the full run, two tests failed their first attempt in the job of
Kubernetes 1.34, which is the job with the controller as a process of its
own, and passed when run again: `TestRolloutRestart` ("Expected 4 current
replicas. Actual: 3", two seconds after the restart) and
`TestRolloutPauseDurationGreaterThanProgressDeadlineSeconds` ("unexpected
status Degraded", with `progressDeadlineSeconds: 5` and a pod that took
longer). Neither Rollout has anything the thirteen fixes touch: no analysis,
no Experiment, no Service and no Ingress. That job was the slowest of the
four. Whether the two failures have anything to do with the fixes was not
looked into further than that.

## The suite since

With the fixes, 16 more tests run by default than before: the 14 that were
known failures and the 2 that came with the fixes. The next full run, at
`23a4bbb2` (46287773264), passed on all four versions and needed a second
attempt for four tests, two of them the same two as above:

| Test | Job | First attempt |
|---|---|---|
| `TestRolloutRestart` | 1.35 | "Expected 1 ready replicas. Actual: 4", two seconds after the restart |
| `TestRolloutPauseDurationGreaterThanProgressDeadlineSeconds` | 1.35 | "unexpected status Degraded", the new pod Pending after 6 seconds with a deadline of 5 |
| `TestCanaryBackgroundAnalysisInvalidImageJob` | 1.34 | "analysisrun count == 2" failed: the background run was inconclusive before the canary pod was ready, so the Rollout paused before the step that starts the second run |
| `TestBlueGreenDuration_Abort` | 1.34 | a wait of 10 seconds for `Degraded` timed out while the dump taken right after shows the Rollout `Degraded` |

The 1.35 job of that run took 618 seconds with its reruns, which is over
the ten minutes the suite is meant to stay under.

The first two tests no longer depend on how fast pods start (`d6275b36`,
reasons in `test/e2e/body-exceptions.yaml`). Two runs at that commit:

| Run | What ran | Result |
|---|---|---|
| 46290264466 | the whole suite on Kubernetes 1.34 to 1.37 | passed on all four, no test run twice; 327, 339, 417 and 466 seconds |
| 46290267480 | the whole suite three times on 1.37, reruns off | all three passes without a failure; 390, 393 and 427 seconds |

The other two tests were not changed. The third has failed a first attempt
before the fixes too (fork run 46218586136).

Two more full runs on all four versions since:

| Run | Commit | Result |
|---|---|---|
| 46293365238 | `9a020bc3` | passed on all four, no test run twice; 319, 405, 410 and 530 seconds |
| 46296098832 | `24d31b9a` | passed on all four, two tests run twice; 338, 397, 439 and 453 seconds |

The two tests of the second run:

| Test | Job | First attempt |
|---|---|---|
| `TestBlueGreenScaleDownDelay` | 1.34 | "Expected 3 current replicas. Actual: 4", right after the pods of revision 1 were found gone: the status still had that pod. The test read the status too early; its two sleeps of one second are now waits for the status (`test/e2e/body-exceptions.yaml`). |
| `TestExperimentWaitsForTheReplicaSetOfItsPredecessor` | 1.36 | The Experiment ended in `Error` with `replicasets.apps "again-pod" not found`. This was a defect in the fix of the name collision, not in the test: the old ReplicaSet went away between two calls of the controller. It is corrected, and a new test makes it happen every time; see `fix-plans/experiment-replicaset-name-collision-loop.md`. |

Both corrections on a cluster, at `92fb43c6`:

| Run | What ran | Result |
|---|---|---|
| 46299304143 | the Experiment tests and `TestBlueGreenScaleDownDelay`, 35 tests, five times on 1.37, reruns off | five passes, no failure; 53 to 76 seconds |
| 46299307972 | the same two tests' seeded bugs, `08` and `exp-26`, reruns off | `08` is caught by `TestBlueGreenScaleDownDelay` as before, and `exp-26` by three Experiment tests, the new one among them |
| 46299310891 | the whole suite on Kubernetes 1.34 to 1.37 | passed on all four; 382, 401, 450 and 667 seconds; three tests run twice |

With seeded bug `08`, the first of the two new waits in
`TestBlueGreenScaleDownDelay` was met at once and the expectation after it
failed ("revision:2 pod count == 1"): the waits did not hide the bug.

The full run before it, 46298327287 at `da753bb8`, also passed on all four
versions (386, 387, 408 and 518 seconds) with one test run twice. The
tests of these two runs that needed a second attempt, none of them changed
since:

| Test | Run, job | First attempt |
|---|---|---|
| `TestBlueGreenUpdate` | 46298327287, 1.37 | the list of events was read before the last one, `RolloutCompleted`, was there |
| `TestRolloutAbortRetryPromote` | 46299310891, 1.34 | after the retry, the wait for `Paused` was met at once by the status of before, and the canary pod was not there yet |
| `TestALBExperimentStepNoSetWeight` | 46299310891, 1.34 | ten seconds after the update the Ingress still had the weights of before |
| `TestCanaryProgressDeadlineExceededWithPause` | 46299310891, 1.35 | 90 seconds were not enough to become `Healthy` after the promotion; the third canary pod was not ready after 32 seconds |

One more full run, 46304065633 at `83b1fef6`, passed on all four versions
(328, 343, 460 and 461 seconds) with one test run twice:
`TestRolloutAbortRetryPromote` again, on 1.36, with the same failure as in
the run before.

So the eight runs of the whole suite on four versions that this page lists
up to here have passed, and six of them needed a second attempt for one to
four tests. Three tests did so in two runs; the others were different ones
each time.
The four tests of the table above were changed after that, each for the
reason given in `test/e2e/body-exceptions.yaml`, and the list of events is
now read until its last entries are there (`ExpectRolloutEvents`).

After that change, at `ea6307e6`: a full run (46307514215) passed on all four
versions (359, 370, 431 and 470 seconds); the four tests passed on the first
attempt in every job, and `TestCanaryProgressDeadlineExceededWithPause`
took 48 to 60 seconds where it had taken more than two minutes. One other
test was run twice, `TestExperimentAnalysisRunMissingFromCache` on 1.34
(90 seconds were not enough for the Experiment to end; it has done that
once before, in run 46222821886). Before it, a full run at `2c7e1786`
(46306329357) had passed on all four versions with two tests run twice on
1.34, `TestRolloutAbortRetryPromote` a third time and
`TestCanaryBackgroundAnalysisInvalidImageJob`.

A run of the changed tests on their own, five times with reruns off
(46308334869, at `e08e7f37`), showed that the wait added to
`TestRolloutAbortRetryPromote` was not enough: the test failed in 2 of the 5
passes, the wait having been met by the pod that was about to be deleted.
The other tests passed 5 of 5. The wait is now for the ReplicaSet to have
caught up; with it the test passed in 10 of 10 passes on its own, reruns
off (46309677493, at `5daa4d01`). What
the controller does there, counting a step as done on what a ReplicaSet
reported before its last change, is written down with the test's reason in
`test/e2e/body-exceptions.yaml` and has a case in
`TestCompletedCurrentCanaryStep`. The 1.35 job of 46299310891 took 667 seconds, over the
ten minutes the suite is meant to stay under, because the test it ran twice
takes more than two minutes each time.

One of the thirteen fixes had to be corrected a day later. Full runs and a
run of the Experiment tests alone showed `TestExperimentTerminate` failing
now and then (46323719219: 1 of 20 passes; 46323618150: once): an
Experiment without a required analysis that was told to end went
`Successful` and then `Inconclusive`. The fix of the stale record lets the
record follow a run after the Experiment has stopped it, and a pass that
took the Experiment for still running, because its copy was behind the
controller's own write, worked the phase out again from the end of that
run. The correction (`8c24f3bc`) is in
`../fix-plans/experiment-analysis-status-stale.md`. With it the Experiment
tests pass 20 of 20 on four versions with reruns off (46326253859),
`TestExperimentTerminateWhileItsStatusCannotBeWritten`, which makes that
order of events happen every time, among them; with the correction taken
back that test fails 5 of 5 (46326256269, seeded bug `exp-41`).

In 46323618150 the rerun of the failed test ended after a minute without
running it, and the job failed although reruns were on. The sweep of stale
namespaces before a run had a minute and made four list calls for each
namespace the run before had left. It now lists each kind once and has
three minutes (`6fad3fc2`).

## What the fixes change beside the defect

Each plan says this under its status. Together:

- **Secrets in metric metadata.** The values are taken out of the metadata of
  a metric result and out of the value and the message of a measurement. The
  metadata of a measurement is left as it is: providers read it back.
- **A Service with the annotation, no hash and a Rollout that is gone** loses
  its stale annotation. It used to keep it for ever.
- **The ingress controller reads Rollouts from the API server**, when an ALB
  Ingress names a Rollout that is not in its cache. It has a client for
  Rollouts for that.
- **A ReplicaSet name that is taken ends the Experiment in Error.** One case
  waits instead: the ReplicaSet that a deleted Experiment of the same name
  left behind, which the garbage collector removes. That case is not in the
  plan; without it, deleting an Experiment and making it again under its
  name could have ended the new one in Error.
- **A terminated Experiment with a required analysis ends as that analysis
  ends**: `Inconclusive` for a Job that is cut short. It used to stay
  `Running` for ever. Without a required analysis it ends `Successful`, as
  before; in every order of events only since the correction described
  above.
- **An Experiment whose required analysis has succeeded while another runs**
  ends with the worse of its runs' phases, the run it stopped itself
  included. It used to stay `Running` for ever. Whether a run that the
  Experiment stopped itself should count is left open; the test for the case
  does not assert the phase.
- **The end of a run that an Experiment told to terminate is an event**, on
  the Experiment and, for an Experiment of a Rollout, on the Rollout.
- **A failed scaling of an Experiment's ReplicaSet is tried again every ten
  seconds**, for as long as it fails. The template stays in `Error` after a
  later scale-down has worked.

## Seeded bugs

Nineteen seeded-bug patches touched lines the fixes changed, and are made
again as the same mistakes in the new code: `35`, `svc-01`, `svc-02`,
`svc-07`, `svc-12`, `ing-01`, `ing-12`, `ing-14`, `ing-17`, `ing-18`,
`exp-34`, `exp-37`, and for the analysis fixes `ana-05`, `ana-07`, `ana-08`,
`ana-13`, `ana-26`, `ana-28`, `ana-29`. `ing-01` now makes the sync fail for
a deleted Ingress that is not a canary Ingress only. The tables of which
test catches which patch, in the `seeded-bugs.md` of each package, are from
before the fixes and were not made again.

`exp-37` was made once more for the correction to the fix of the stale
record, and `exp-41` is new: it takes the correction back.
