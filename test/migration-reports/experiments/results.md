# The `experiments` package: replacing the fake-clientset tests

The first package of Phase 4. The replacements are in place and the old
tests are deleted: the maintainer accepted the three tests that nothing
replaces, and the five old test files went in a commit that deletes and does
nothing else. No file of the package imports a fake clientset.

## What replaces what

| | |
|---|---|
| Old, deleted | 62 tests in `experiments/{analysisrun,conditions,controller,experiment,replicaset}_test.go`, which ran one reconcile against two fake clientsets and compared the list of API calls and, in places, the patch |
| New, unit | 10 tests in `experiments/logic_test.go`. They call the package's decisions with plain values: no clientset, no controller |
| New, cluster | 26 tests in `test/e2e/experiment_controller_test.go`: 22 ran by default when this was written and 4 were skipped as known failures of the controller; since the fixes all run by default, with two more that came with the fixes (see the section on defects). 9 of the 22 fail calls of the controller or look at what it writes, and need the controller inside the test binary |
| Production code | `replicaSetsByTemplate` is a function of its own, so that it can be tested (no change in behaviour). One defect is fixed, see below |

`test/migration-ledger.yaml` has a row per old test, and CI checks it: 46
rows name a cluster test, 30 a unit test, 5 a test that was there before (a
row can name more than one kind), and 3 are dropped.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every old test accounted for | 63 rows for 62 upstream tests and one that was added on this branch; the tests the rows name exist | `test/migration-ledger.yaml`, `ledger-check` in CI |
| Code the old tests execute | 374 blocks (666 statements) of the package. The replacements execute all but 5 blocks (5 statements). The e2e tests as they were, before the replacements, left 100 blocks (179 statements) of the 376 the old tests executed then | `coverage-gap-before.txt`, `coverage-gap-after.txt` |
| Seeded bugs | 40 patches. The old tests catch 32; every one of the 32 is caught by a replacement. 8 that the old tests miss are caught by a replacement. None is caught by nothing | `seeded-bugs.md` |
| Fixes put back | Four of the patches undo an upstream fix (`b03ce0f3`, `80d21fb1`, `b0ae59ad`, `88ea0c51`). A cluster test fails with each | `seeded-bugs.md`, patches `exp-25`, `exp-26`, `exp-27`, `exp-21` |
| Independent review | Of 62 old tests: 35 replaced by something stronger, 16 equivalent, 10 partial, 1 not covered. What was done about each gap is in its last section | `behaviour-analysis.md` |
| Repeated runs | The Experiment tests alone, five times, reruns off: 27 pass and 4 skip, every time, in 47 to 65 seconds | fork run 46197997106 |
| The whole suite | Passes on Kubernetes 1.34 to 1.37, twice, in 301 to 501 seconds per version. Before these tests: 338 to 458 seconds. The target is 600 | fork runs 46197999412 and 46201260729; before: 46189252170 |
| Controller panics | None in the ten jobs after the fix | fork runs 46195532654, 46195535620, 46197997106, 46197999412 |

Statement coverage of the package, to put the deletion in numbers:

| Tests | Statements of `experiments/` executed |
|---|---|
| Unit tests today, old and new | 676 of 747, 90.5% |
| New unit tests alone | 248 of 747, 33.2% |
| The e2e tests before the new ones (run 46112000763) | 518 of 744, 69.6% |
| The e2e tests now (run 46197999412) | 685 of 747, 91.7% |
| The e2e tests and the new unit tests | 710 of 747, 95.0% |
| The e2e tests and all unit tests | 715 of 747, 95.7% |

Deleting the old tests takes the unit-test figure from 90.5% to 33.2%, and
the figure for all tests together from 95.7% to 95.0%.

## What is not covered

The 5 blocks that only the old tests execute:

| Where | What | Why it is left |
|---|---|---|
| `controller.go:164-168`, `194-198` | The informer handlers return early for an update that changed nothing (a resync) | The old tests ran these only because their fake informers resync; none asserted anything about it |
| `controller.go:292-294` | The reconcile stops when two ReplicaSets belong to one template | The decision is unit-tested (`TestReplicaSetsByTemplate`); that the reconcile then stops is not |
| `experiment.go:241-243` | The warning when the scale-down deadline cannot be written | The old test that ran it did so by accident and asserted nothing about it. What the controller does then, scale down at once, is not asserted by anything |
| `replicaset.go:105-107` | A lister error other than "not found" | Cannot happen with the lister the controller has; a dropped row |

From the review, not done: the phase `Pending` that the status shows for a
moment after a run is created; the exact values of the templates' transition
times; the times of the InvalidSpec condition.

## The three dropped tests

Accepted as dropped by the maintainer, 2026-11-29.

| Test | Why nothing replaces it |
|---|---|
| `TestRun` | Asserts nothing: it starts `Controller.Run` and shuts the queue down |
| `TestDeleteOutdatedService` | Hands the code a Service that the controller would not have taken for the template. Nothing is deleted in it, despite the name. That a Service named after the ReplicaSet is created and recorded is asserted by `TestExperimentServices` |
| `TestReplicaSetAlreadyExistsListerNonNotFoundError` | Gives the controller a hand-written lister that returns an error the real one cannot return |

## Defects of the Experiment controller that the cluster tests found

**All of these are fixed since.** The tests named here run by default now and pass; what was done, and the runs that show it, are in `../e2e/controller-fixes-validation-2.md`. The rest of this section is as it was written when the defects were found.

None of these was visible in the fake-clientset tests. Each has a plan under
`../fix-plans/`.

| Defect | State | Test |
|---|---|---|
| A panic when the read before a scale-up fails. It also happened unprovoked, for an Experiment whose namespace was being deleted | Fixed in `1967f909` | `TestExperimentReplicaSetGetError` |
| A ReplicaSet name collision is never resolved and the controller loops on it: 1287 status writes in 90 seconds, 1281 entries in the status | Fixed in `01ca63df` | `TestExperimentReplicaSetNameCollision` |
| The scale-down of a finished Experiment is not tried again after an error; the pods stay | Fixed in `5b5a523e` | `TestExperimentScaleDownRetriedAfterError` |
| After `spec.terminate` the Experiment stops following its AnalysisRuns; with a required analysis it never ends | Fixed in `67acff2e` | `TestExperimentTerminateWithRequiredAnalysis` |
| The status shows no phase for a run that is running, until something else makes the controller look | Fixed in `67acff2e` | `TestExperimentShowsRunningAnalysis` |

Behaviour that looks questionable and is only written down: section C of
`behaviour-analysis.md`. Among it: one refused creation ends an Experiment in
Error for good, where a conflict on an update is retried; and the message of
a refused Service creation ends in a printout of the Service object with
memory addresses in it.

## Changes to the harness that came with this

- A test fails when the controller recovers from a panic while it reconciles
  an object in the test's namespace. Before, only the run as a whole failed.
- `Then.ExpectNoControllerWritesSince` for "a reconcile had nothing to write".
- `WaitForExperiment` looks at the Experiment instead of waiting for it to
  change. Getters for the AnalysisRuns, ReplicaSets and Services an
  Experiment controls.
- ClusterAnalysisTemplates that tests apply get a name no other test uses
  and are deleted with the test; the sweep at the start of a run removes
  leftovers, and takes finalizers off Experiments in leftover namespaces.
- `WaitForRolloutCondition` looks at the rollout when its watch has been
  silent for 15 seconds (`../e2e/controller-fixes-validation.md` has why).

## Files

| File | What |
|---|---|
| `survey.md` | The 63 old tests, one row each, before any replacement was written. By a separate agent |
| `coverage-gap-before.txt`, `coverage-gap-after.txt` | Blocks the old tests execute and the other tests do not |
| `seeded-bugs.md` | The 40 patches against old tests, new unit tests and cluster tests |
| `behaviour-analysis.md` | The independent review, with the resolution of each point |
| `results.md` | This page |
