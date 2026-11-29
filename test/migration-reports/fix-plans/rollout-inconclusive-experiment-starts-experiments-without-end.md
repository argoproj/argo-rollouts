# Fix plan: a Rollout paused for an inconclusive Experiment starts new Experiments without end

**Status:** open. Nothing in the controller is changed. The test that shows
it, `TestRolloutPausedForAnInconclusiveExperimentStartsNoOther` in
`test/e2e/rollout_analysis_experiment_test.go`, is a known failure: it is
skipped by default and runs when it is asked for by name.

## The defect

When the Experiment of a canary experiment step ends Inconclusive, the
Rollout is paused with the reason `InconclusiveExperiment`, for a person to
look at the result and promote or abort. The controller does not wait. In
its next pass it creates another Experiment for the same step, and when that
one ends Inconclusive too, another, for as long as the Rollout is paused.

Each Experiment starts its ReplicaSets and pods and its AnalysisRuns. How
fast they come is set by how long an Experiment takes to end: with an
analysis of several minutes a new Experiment every several minutes, each
with its pods and its measurements against the metrics provider, until
somebody promotes or aborts. `kubectl argo rollouts get` shows a paused
Rollout the whole time. Experiments beyond the history limits are deleted
again, so the number that exists stays small and the churn does not show in
a count.

## Evidence

Fork run 46313346937 (commit `61d50c5a`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). The test has a step whose
Experiment asks a web metric that answers neither success nor failure, so
the Experiment is Inconclusive within a second. It waits for the Rollout to
be paused for that, and then for the list of the Rollout's Experiments to
stay the same for five seconds. That did not happen in 90 seconds, in 3 of 3
passes.

| | Pass 1 | Pass 2 | Pass 3 |
|---|---|---|---|
| Experiments created while the Rollout was paused (`Created Experiment` in the controller's log) | 126 | 145 | 146 |
| Experiments the controller deleted in that time | 120 | 139 | 140 |
| ReplicaSets it created (two are the Rollout's own) | 128 | 147 | 148 |
| Status of the Rollout at the end | Paused, `InconclusiveExperiment`, step 0 of 2 | the same | the same |

The controller's log of the first pass, for the Rollout
`experiment-inconclusive`:

| Time | Log |
|---|---|
| 21:43:13 | `Reconciling experiment step (stepIndex: 0)`, `Created Experiment '…-2-0'` |
| 21:43:13 | `Detected pause due to inconclusive AnalysisRun`, `Adding pause reason InconclusiveExperiment`, `Rollout is paused (InconclusiveExperiment)` |
| 21:43:13 | the next sync: `Reconciling experiment step (stepIndex: 0)`, `Encountered collision of existing experiment …-2-0 (phase: Inconclusive, equal: true, controllerUIDEqual: true)`, `Created Experiment '…-2-0-1'` |
| 21:43:14 | `Detected pause due to inconclusive AnalysisRun`; two collisions; `Created Experiment '…-2-0-2'` |
| 21:43:15 to :17 | the same for `-2-0-3` to `-2-0-6` |
| 21:43:17 | `Trying to cleanup experiment '…-2-0'`, `experiment deleted` |
| 21:43:19 | `Created Experiment '…-2-0'` again, under the name that was freed |

and so on round the seven names until the test gave up.

`TestRolloutExperimentOutcomeDecidesTheCanary`, which runs by default, ends
at the pause and passes: it asserts that the Rollout is paused for the
Experiment, and does not look at what follows.

## The cause

`reconcileExperiments` (`rollout/experiment.go`) follows the Experiment that
`status.canary.currentExperiment` names. `noteExperimentOutcome` leaves the
name in the status only while the Experiment is under way: for an
Inconclusive one it adds the pause and does not set the name, as for a
Successful one. So the pass after the pause has no current Experiment.

`experimentsAction` then decides what to do. It leaves the Experiments alone
while the Rollout has the pause reason `InconclusiveAnalysis`, the reason an
AnalysisRun of the Rollout gives. It does not ask for
`InconclusiveExperiment`. With the canary at an experiment step and no
current Experiment, the answer is to create one. The name is taken, by an
Experiment that is equal and finished, so the creation moves on to the name
with the next number.

Without a cluster the same shows in the decision alone: the table
`TestExperimentsAction` (`rollout/experiment_logic_test.go`) has a row for a
Rollout that is paused for an inconclusive Experiment and still has the
Experiment at hand, which a pass on a cluster does not.

## Options

**A. Leave the Experiments alone while the Rollout is paused for one.** In
`experimentsAction`, return `leaveExperiments` for the pause reason
`InconclusiveExperiment` as for `InconclusiveAnalysis`. One condition. The
Rollout then waits, with the Experiment it is paused for still there to be
looked at.

What a person can do next stays what it is today. An abort ends the update.
`promote --skip-current-step` goes to the next step. A plain `promote`
clears the pause and leaves the canary at the experiment step, where the
controller starts the Experiment once more: the kubectl plugin moves the
step on only for an inconclusive AnalysisRun of a step
(`pkg/kubectl-argo-rollouts/cmd/promote/promote.go`, `isInconclusive`).

**B. A, and a promotion goes on.** Have the plugin, and the dashboard's
promotion with it, treat a Rollout that is paused for an inconclusive
Experiment as it treats one paused for an inconclusive step analysis: clear
the pause and move to the next step. This changes what `promote` does for
such a Rollout, from "try the Experiment again" to "accept the result".

A stops the churn and changes nothing else. Whether a promotion should run
the Experiment again or accept it is a question for the maintainers; B can
follow A.

## How a fix is checked

Remove the `KnownFailure` line from
`TestRolloutPausedForAnInconclusiveExperimentStartsNoOther` and its entry in
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. Add the
row the table lacks to `TestExperimentsAction`: paused for an inconclusive
Experiment, no current Experiment, at an experiment step, wanting
`leaveExperiments`. `TestRolloutExperimentOutcomeDecidesTheCanary` and
`TestRolloutExperimentsEndWhenTheCanaryMovesOn` have to pass as before.
