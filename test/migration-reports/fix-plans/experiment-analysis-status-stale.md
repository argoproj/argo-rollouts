# Fix plan: an Experiment's record of its AnalysisRuns goes stale

**Status:** fixed, in the commit that changed this line, with the two
changes proposed below. The Experiment copies the phase and the message of
each of its AnalysisRuns into its status for as long as the run is not
over, also after it has told the run to terminate; and it is reconciled
when the phase of one of its runs changes, not only when the run is
complete. `TestExperimentTerminateWithRequiredAnalysis` and
`TestExperimentShowsRunningAnalysis` run by default now;
`TestExperimentRequiredAnalysisSucceedsWhileAnotherRuns` is new and has the
case that was reproduced only without a cluster; `TestExperimentTerminate`
also waits for the Experiment to show how its run ended. The unit test is
`TestAnalysisRunUpdateConcernsExperiment` in `experiments/logic_test.go`.

What this decides, and what it leaves open (see "Risks" below):

- An Experiment that is terminated and has no required analysis ends
  `Successful`, as before. Its status then goes on to show how its runs
  ended.
- An Experiment that is terminated and has a required analysis ends as
  that analysis ends, where it used to stay `Running` for ever. A run that
  is cut short in the middle of a measurement by a Job ends `Inconclusive`,
  and so does the Experiment. For an experiment step of a Rollout that
  means a pause for a person to look at, not a step that passes.
- An Experiment whose required analysis has succeeded while another
  analysis runs tells the other to terminate and ends with the worse of
  the two phases, where it used to stay `Running` for ever. When the other
  run ends `Inconclusive` because it was cut short, the Experiment ends
  `Inconclusive` although what it required has succeeded. Whether a run
  that the Experiment stopped itself should count is not decided here; the
  new test does not assert the phase for that reason.
- The Experiment records an event for every change of phase of a run, and
  for an Experiment of a Rollout the same event on the Rollout. That now
  includes the end of a run that was told to terminate.

## A correction to the fix

The first point above did not hold in every order of events. The fix let
the record follow a run after the Experiment had stopped it, and the phase
of the Experiment is worked out from the record. An Experiment without a
required analysis is given its final phase in the pass that stops its runs,
while they are still running, so the end of those runs comes too late to
count. Unless a later pass takes the Experiment for still running: then it
works the phase out again, finds the run it stopped ended `Inconclusive`,
and writes `Inconclusive` over `Successful`. A pass does that when its copy
of the Experiment is behind the controller's own write, or when that write
failed.

**Seen:** `TestExperimentTerminate` failed on its assertion that the
Experiment stays `Successful` in fork run 46323719219 (1 of 20 passes of the
Experiment tests on four Kubernetes versions, commit `a630ed7d`) and in the
full run 46323618150 (once, commit `ce034d91`). The controller's log of the
first:

| Time | Log |
|---|---|
| 23:38:49.364 | `Scaled down ReplicaSet terminate-pod from 1 to 0`, `Terminating check (terminate-check)` |
| 23:38:49.416 | analysis controller: `Metric 'long' transitioned from Running -> Inconclusive` |
| 23:38:49.454 | `Patch status successfully`, `Experiment transitioned from Running -> Successful` |
| 23:38:49.454 | `Started syncing Experiment`, `Template 'pod' transitioned from Running -> Successful`: the same pass again, from a copy that does not have the write of the line above |
| 23:38:49.454 | `AnalysisRun 'check' transitioned from Running -> Inconclusive` |
| 23:38:49.471 | `Patch status successfully`, `Experiment transitioned from Running -> Inconclusive` |

Before the fix the record of a stopped run was never read again, so this
could not happen.

**The correction:** in a pass in which an Experiment without a required
analysis is terminating, each analysis counts for the phase of the
Experiment as it was recorded before the pass; the record itself goes on
following the run (`countsAs` in `experiments/experiment.go`). For the phase
that is what the controller did before the fix. Nothing changes for an
Experiment with a required analysis, which waits for its runs: the second
and third point above stand.

**Tests:** `TestRunsOfAnExperimentThatIsToldToEnd` in
`experiments/logic_test.go`, nine cases of one pass, which catches six of
six one-line mistakes written into the correction; and
`TestExperimentTerminateWhileItsStatusCannotBeWritten` in
`test/e2e/experiment_controller_test.go`, which makes the controller's
write of the Experiment fail until the stopped run has ended, so that the
pass in question happens every time. The seeded bug
`exp-41-stopped-run-decides-the-experiment` takes the correction back.

What follows describes the controller as it was.

## The defect

An Experiment keeps, in `status.analysisRuns[]`, the phase of each of its
AnalysisRuns, and decides its own phase from that record. The record is not
kept up in two situations.

1. **After `spec.terminate`, never again.** Once an Experiment is told to
   terminate, the controller tells its AnalysisRuns to terminate and from then
   on does not read their phase any more. The record keeps what it had,
   normally `Running`.
   - With an analysis that is `requiredForCompletion`, the Experiment waits
     for that record to leave `Running`, and so stays `Running` for ever. Its
     pods are scaled down and its AnalysisRun has ended.
   - Without one, the Experiment ends `Successful` and goes on showing the
     analysis as `Running`.
2. **While a run starts, not until something else happens.** The controller
   is told about an AnalysisRun only when the run has completed. If it last
   looked before the run's own controller had given the run a phase, the
   record has an empty phase, and it keeps it while the run is `Running`,
   until the Experiment is reconciled for another reason. For a run of ten
   minutes with nothing else going on, that is ten minutes.

The second is a display problem: nothing is decided wrongly from an empty
phase. The first leaves an Experiment that never ends.

## Evidence

Fork workflow runs 46195532654 (the Experiment tests five times, reruns off)
and 46195535620 (the full run on four Kubernetes versions), commit `1967f909`.

**Terminate with a required analysis.** `TestExperimentTerminateWithRequiredAnalysis`
sets `spec.terminate` on a running Experiment whose required analysis is a
Job that sleeps ten minutes, and waits 90 seconds for the Experiment to reach
a final phase. It failed on every attempt: 5 of 5, and 3 of 3 in each of the
four jobs of the full run. In the ten attempts that got as far as setting
`spec.terminate`, the state when the test gave up was the same:

| Object | State |
|---|---|
| AnalysisRun | told to terminate at once, ended `Inconclusive` |
| ReplicaSet | scaled down |
| Experiment `status.templateStatuses[pod]` | `Successful`, 0 replicas |
| Experiment `status.analysisRuns[check].phase` | `Running` |
| Experiment `status.phase` | `Running` |

The controller log of those namespaces has no warning and no error.

**A running analysis with no phase.** Three tests first waited for the
Experiment to show its analysis as `Running`. In 12 of 39 attempts that wait
ran into its 90 seconds, with `status.analysisRuns[check]` holding the run's
name and `phase: ""`, while the AnalysisRun and its Job were `Running`. The
tests now look at the run itself.

**Not on a cluster:** an independent review reproduced the first case with
the fake clientset, and a related one: a required analysis that has succeeded
while another analysis still runs. The Experiment then terminates the other
run and scales down, and its phase stays `Running` in every later reconcile,
for the same reason. `TestCalculateStatusPhase` has that state as a row.

## Root cause

`reconcileAnalysisRun` in `experiments/experiment.go`:

```go
if ec.isTerminating {
    if !run.Status.Phase.Completed() && !run.Spec.Terminate {
        … terminate the run …
    }
    return
}

newStatus.Phase = run.Status.Phase
newStatus.Message = run.Status.Message
```

The return comes before the phase is copied. `isTerminating` is true from
`spec.terminate`, and also once a required analysis has succeeded, a template
or an analysis has failed, or the Experiment has finished.

`calculateStatus` then takes the phase of the Experiment from the record.
With a required analysis, a record that says `Running` keeps the Experiment
`Running` whatever the templates say.

For the second case, the informer handlers in `experiments/controller.go`
enqueue the Experiment for an AnalysisRun only through `enqueueIfCompleted`:

```go
if run.Status.Phase.Completed() {
    controllerutil.EnqueueParentObject(run, register.ExperimentKind, ec.enqueueExperiment)
}
```

## Proposed change

1. In `reconcileAnalysisRun`, copy the run's phase and message when the
   Experiment is terminating too: move the two assignments in front of the
   `if ec.isTerminating` block, or repeat them inside it.
2. Enqueue the Experiment when the phase of one of its AnalysisRuns changes,
   not only when the run completes: compare old and new in the update
   handler.

## Risks and what to check

- With change 1 a terminated run's final phase reaches `calculateStatus`. A
  run that is terminated ends `Inconclusive` (it did in every attempt above),
  and an `Inconclusive` analysis makes the Experiment `Inconclusive`. Today a
  terminated Experiment without a required analysis ends `Successful`
  (`TestExperimentTerminate` asserts that). Decide what a terminated
  Experiment should end as before changing this: the phase of a run that was
  cut short on purpose probably should not count against it.
- A Rollout terminates the Experiments of a step it leaves. Check what the
  Rollout reads from such an Experiment afterwards.
- Change 2 adds a reconcile per phase change of a run: two or three per run.

## Tests

- **Written, disabled:** `TestExperimentTerminateWithRequiredAnalysis` and
  `TestExperimentShowsRunningAnalysis` in
  `test/e2e/experiment_controller_test.go`. Run them by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run 'TestExperimentTerminateWithRequiredAnalysis|TestExperimentShowsRunningAnalysis'"
  ```

  The second passes when the Experiment happens to be reconciled after the
  run has started, which was about two times in three.
- **Passing today:** `TestExperimentTerminate` (no required analysis): the
  run is told to terminate, the ReplicaSet is scaled down, the Experiment
  ends `Successful`.

## How to validate the fix

Remove the `KnownFailure` lines from the two tests and their entries in
`test/e2e/expected-skips.txt`. Both have to pass in repeated runs.
