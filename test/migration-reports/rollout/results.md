# The `rollout` package: logic in unit tests without a clientset, the controller on a cluster

The last and largest package of Phase 4. The rollout controller had 282
unit tests; about 240 of them ran the whole controller against fake
clientsets and compared the sequence of API calls and the patches it made
with ones written out in the test. Those are replaced: what the controller
decides is in unit tests that call the deciding function with plain values,
and what it does to a cluster is in tests on a cluster.

202 of the 282 are deleted. 78 stay. Two more are proposed as dropped and
are still in place until that is accepted.

## What changed

| | |
|---|---|
| Unit tests before | 282 tests in 16 files, 64 seconds, 87.7% of the statements of the package. About 240 use a fixture that builds the controller on fake clientsets with informers, lists the calls a reconcile is expected to make, and compares |
| Unit tests now | 148 tests in 33 files, 9 seconds. 68 are new, in 19 files `rollout/*_logic_test.go`, and there are four more in three files under `utils/`: tables over the functions that decide, on a context that has no client, so that a call to the API server ends the test. 43 old tests stay without a fake clientset: 35 as they were, and eight that took their events on a recorder built on a fake clientset and now take them in a list, one line each (`body-exceptions.yaml`). 35 old tests stay on the fixture until the traffic routers are done (Phase 5): the 28 of `trafficrouting_test.go`, the four in which an answer of AWS decides what happens next, the one that runs the controller with `maxTrafficWeight`, the one of the App Mesh lookups, and the one of two canary stages whose error branches nothing else reaches. The last two of the 148 are the ones proposed as dropped |
| Production code | 35 functions of `rollout/*.go` were cut out of longer ones so that the decision can be called without the calls around it: what a pass does with an analysis run, an Experiment, the new ReplicaSet, the old ones, a pause, a Service, a restart, a workload reference, ephemeral metadata, and the status it works out. One commit per group, each with the whole package's tests passing before and after, no change in behaviour intended, and every one covered since by full runs on four Kubernetes versions |
| Tests on a cluster | 48 new tests in `test/e2e/rollout_canary_bluegreen_test.go`, `rollout_controller_test.go`, `rollout_analysis_experiment_test.go` and one in `controller_faults_test.go`. 15 of them fail calls of the controller, or read what it wrote or logged, and need the controller inside the test binary. 7 are known failures of defects that are not fixed, and one runs only by name because it may end the controller (below) |

`test/migration-ledger.yaml` has a row for each of the 282 tests, and CI
checks it. Each row names what asserts the behaviour of the old test now:
217 name unit tests, 112 name cluster tests written for this, 89 name
cluster tests that were there before, 2 are `dropped`.

## How it got here

1. Three surveys, by separate agents, of what each of the 282 tests asserts
   and what could stand for it (`survey-*.md`).
2. The unit tests, group by group. For each group a set of one-line
   mistakes was written into the code and run against the new test; the
   commit of the group says how many it caught.
3. The cluster tests, in three batches, each run three times on the fork
   with reruns off before it was relied on.
4. Three independent reviews of the 212 tests that were to be deleted then,
   one old file group each, with the ledger rows and without the surveys
   (`behaviour-analysis-*.md`). They found 111 equivalent, 93 partial, 5 not
   covered and 3 that asserted nothing. 35 of the partial ones lacked only
   the name of the test that asserts the behaviour. For the rest, about
   thirty things an old test asserted and nothing else did, tests were
   added, or the old test stays; each report ends with what was done about
   every point.
5. The deletion, in a commit of its own.

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 282 rows for 282 tests; the tests the rows name exist | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed without a reason | Of the tests under `rollout/` that are at the baseline and still there, eight differ, by one line each | `body-exceptions.yaml`, `bodydiff -dir rollout` in CI |
| Seeded bugs of the earlier phases that touch the package | 32 patches. The tests that go catch 20. Unit tests that remain and use no fake clientset catch 14 of those; the other 6 are caught on a cluster only. None is caught by nothing | `seeded-bugs.md` |
| Seeded bugs drawn at random from the code the old tests execute | 42 patches. The tests that go catch 32. Unit tests that remain and use no fake clientset catch 23 of those; the other 9 are caught on a cluster, one of them only since an assertion was added for it. 4 of the 42 are caught by no test, old or new | `seeded-bugs.md` |
| The fix one old test came with, taken back | The old test fails. No unit test that remains does. The cluster test written for it does | `seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The 202 execute 1559 blocks (2572 statements) of `rollout/*.go`. The unit tests that remain leave 249 of those blocks (442 statements), one run of the cluster suite leaves 39 (47), and the two together leave 6 (10): the return of `requiresManualAction` for a pause that asks nobody, a Service that has no selector at all, a failed read from the cache after a ReplicaSet turned out to exist already, and the three blocks of the function that stops the informers of workload references when the controller shuts down. Without the 35 tests that stay on the fixture it is 12 blocks (17 statements) | `coverage-gap-after.txt`, `coverage-gap-after-without-fixture.txt` |
| Independent review | Three reports, 212 tests, every point answered | `behaviour-analysis-*.md` |
| The new cluster tests, repeated | Each batch three times by name with reruns off, and again after every change: all pass except the known failures, which fail every time for the reason they give | fork runs 46309684779, 46309939156, 46310553749, 46313020518, 46319089405 |
| The whole suite | Passes on four Kubernetes versions: 248 tests at `edb51dba` with no test run twice, 257 tests at `bc80f20e` with one test run twice, and 258 tests at `f90c1653`, after the deletion, with no test run twice. What the runs of the last day showed beyond that is under "The suite at the end" below | fork runs 46313023245, 46322021767 and 46328664619 |

Statement coverage of `rollout/*.go`:

| Tests | Statements executed |
|---|---|
| Unit tests upstream, on fake clientsets | 2797 of 3188, 87.7% |
| Unit tests that remain, without the two proposed as dropped (146) | 2528 of 3305, 76.5% |
| Of these, the 111 that use no fake clientset | 1747 of 3305, 52.9% |
| The cluster suite, one run on Kubernetes 1.37 (fork run 46322021767) | 2893 of 3305, 87.5% |
| The 111 and the cluster suite | 3020 of 3305, 91.4% |
| The 146 and the cluster suite | 3071 of 3305, 92.9% |

The files have 117 statements more than upstream: the functions that were
cut out, and the fixes of the earlier phases.

## The suite at the end, and what the last runs showed

The e2e suite has 258 tests. The full run after the deletion (fork run
46328664619, `f90c1653`) passed on Kubernetes 1.34 to 1.37 with no test run
twice. The step that builds and runs the suite took 465, 663, 613 and 629
seconds; the tests themselves took 430, 523, 428 and 442 seconds. The unit
tests of `rollout` took 9 seconds in the same run. In the full run before
it (46322021767, `bc80f20e`) the step took 515, 831, 650 and 541 seconds,
one of them with a test run twice after a timeout of 95 seconds.

So the tests run in seven to nine minutes, and the step is over the ten
minutes the suite is meant to stay under on three of the four versions, by
up to a minute when no test is run twice. The maintainer has said since
that the suite may take longer than ten minutes.

| What a run showed | What was done |
|---|---|
| A run with 12 tests at a time instead of 8 (46323618150) took 565, 576, 521 and 565 seconds, and two tests needed a second attempt where the run with 8 had one | Nothing: the two runs show no gain, and the default stays 8 |
| `TestExperimentAnalysisRunMissingFromCache` needed a second attempt in three full runs. A race in the test: the analysis controller's write of the run's status could come after the result the test had written, and overwrite it | The test writes the result again when that happens (`a630ed7d`). It passed 40 of 40 times since (46323719219, 46326253859); the second write was needed in none of the first 20, whose logs were read, so those runs show that the change does no harm and not that it works |
| `TestExperimentTerminate` failed in two runs (46323719219, 46323618150): an Experiment that was told to end went from `Successful` to `Inconclusive`. A fix of this branch to the Experiment controller, `67acff2e`, had made that possible when the controller's copy of the Experiment is behind its own write | Corrected in the controller (`8c24f3bc`), with a unit test and a cluster test that makes the order of events happen every time; `../fix-plans/experiment-analysis-status-stale.md` has the account. With the correction the Experiment tests pass 20 of 20 on four versions (46326253859); with it taken back the new test fails 5 of 5 (46326256269) |
| In the same run the rerun of that test ended after a minute without running it, so the job failed although reruns were on. The minute is what the sweep of stale namespaces had, and it listed four kinds of object in each of the namespaces the run before had left | The sweep lists each kind once and has three minutes (`6fad3fc2`). That the sweep was what ran out of time is inferred from the minute and from the controller never starting; the job log does not say |
| `TestBlueGreenScaledWhileItWaitsForPromotion`, with its new assertion that no sync of the controller ended in an error, failed once on a write conflict while the second version was rolled out (46323539602) | The assertion leaves write conflicts out (`6fad3fc2`); it still catches the seeded bug it was added for, 5 of 5 (46326251697) |
| `TestBlueGreenAnalysis`, an upstream test with fixed waits of two seconds, needed a second attempt once, in the run with 12 at a time | Nothing |

## The two tests proposed as dropped

They are still in the package. Nothing replaces them, and the rows say why.

| Test | What it did | Why nothing replaces it |
|---|---|---|
| `TestRun` (`controller_test.go`) | Started the controller on fake clientsets with one worker, stopped it after a second and asserted nothing | Every e2e run starts the controller and runs it to the end of the run |
| `TestResolve_NotSupportedKind` (`templateref_test.go`) | Despite its name, asked for an `apps/v1` Deployment from a discovery client whose `apps/v1` lists no Deployment, and asserted NotFound | An API server lists the three kinds a `workloadRef` may name, so no cluster gets there. The kind that is not supported is a row of `TestWorkloadRefKind` |

Together they execute 37 blocks of the package. Four of those, 8 statements,
are executed by nothing else: the function that stops the informers of
workload references when the controller shuts down, which no test asserts
anything about, and the NotFound of the second test. If the rows are
accepted, the two functions go in a commit of their own.

## Defects of the rollout controller that this work found

None is fixed. Each of these six was run on a cluster, has a test that is
skipped by default, and a plan under `../fix-plans/` with the evidence, the
cause and the options. The first ends the controller for the whole cluster.

| Defect | Plan | Test |
|---|---|---|
| Two AnalysisTemplates that name each other in `spec.templates`, or one that names itself, and a Rollout that names one of them: the controller's process ends with a stack overflow in its first pass over that Rollout, and again after every restart, until the Rollout is deleted or the cycle is broken. No Rollout of the cluster is reconciled meanwhile. Whoever may create AnalysisTemplates and a Rollout in a namespace the controller watches can cause it. By the code the Experiment controller walks the templates the same way; that was not run | `rollout-analysis-template-cycle-ends-the-controller.md` | `TestRolloutWithAnalysisTemplatesThatReferToEachOther`, which runs only when it is named |
| A blue-green Rollout with `previewReplicaCount` and without auto-promotion promotes the next version by itself when that version is applied before the last one is stable: full size at once, no pause, and the active Service three quarters of a second after the change | `bluegreen-next-version-promoted-without-asking.md` | `TestBlueGreenNextVersionWaitsForItsOwnPromotion` |
| A Rollout that is paused because the Experiment of its step was inconclusive starts another Experiment in every pass: 126 to 146 in 90 seconds with a quick Experiment, each with its ReplicaSet and analysis run, under a status that says Paused | `rollout-inconclusive-experiment-starts-experiments-without-end.md` | `TestRolloutPausedForAnInconclusiveExperimentStartsNoOther` |
| An analysis that is set and names no template gets no run and is then waited for, for good: a blue-green Rollout is never switched or never made stable, a canary stays at the step | `rollout-analysis-without-templates-holds-rollout.md` | `TestBlueGreenEmptyPrePromotionAnalysisDoesNotHoldTheRollout`, `TestBlueGreenEmptyPostPromotionAnalysisDoesNotHoldTheRollout`, `TestCanaryEmptyAnalysisStepDoesNotHoldTheRollout` |
| `abortScaleDownDelaySeconds` longer than the resync period, 15 minutes by default, holds nothing: the canary ReplicaSet is scaled to zero milliseconds after it got its deadline | `rollout-abort-delay-longer-than-resync-not-held.md` | `TestRolloutAbortDelayOfAnHourHoldsTheCanary` |
| Scaling a promoted blue-green Rollout fails one sync on the controller's own write, for every change of size | `bluegreen-scale-conflicts-with-own-write.md` | `TestScalingAPromotedBlueGreenRolloutHasNoFailedSync` |

Stated by a unit test as what the code does, with a comment that says so,
and not run on a cluster:

- `scaleDownDelaySeconds: 0` on a blue-green Rollout keeps the old
  ReplicaSet and asks to be looked at again at once, in every pass
  (`TestScaleDownDelayOfZeroKeepsTheReplicaSet`; upstream issue 1992).
- An active Service that has no hash in its selector in the middle of an
  update is taken for a first deployment, and the version that waits for a
  promotion is made stable (`TestBlueGreenStatus`; upstream issue 4750
  describes how a Rollout gets there).
- A request for a full promotion stays on a Rollout that is on its stable
  version while pods are missing: the comparison that should drop it never
  holds (`TestCanaryStatus`).
- A `setWeight` step counts as done on what a ReplicaSet reports, also when
  the report is older than the ReplicaSet's last change. Seen on a cluster
  as a test that read a pod count too early after an abort and a retry
  (`TestCompletedCurrentCanaryStep`; `test/e2e/body-exceptions.yaml`,
  `TestRolloutAbortRetryPromote`).
- Three messages that look like slips: the field path `nginx.StableIngresses`
  with a capital S, `spec.strategy.strategy: Required value`, and a run
  named `<rollout>-<hash>-` with a dash at the end for a Rollout without a
  revision annotation.

Found by the surveys, by reading or by a probe without a cluster, and not
followed up: section B of each `survey-*.md`. Among them: the labels of
`analysisRunMetadata` can overwrite the ones the controller finds its runs
by; a step Experiment whose template has labels and a selector without
`matchLabels` makes the reconcile panic; an error of the analysis stage is
lost when the same pass adds a pause.

## What the unit tests no longer cover, and what does

The old tests ran a whole pass, so a mistake anywhere in it could fail
them. The new unit tests call the function that decides. What lies between
the decision and the cluster, the function that reads the decision and
makes the call, is run by the cluster tests only. The seeded bugs show
where that matters: the mistakes that the deleted tests catch and no unit
test that remains does are in those functions, and each is caught on a
cluster (`seeded-bugs.md`).

Two limits that the reviews pointed at and that stand:

- One mistake of that kind was caught by no test, old or new, of either
  kind: a pre- or post-promotion run that should be cancelled and kept in
  the status is forgotten instead (review of the analysis tests, 9).
- 15 of the new cluster tests need the controller inside the test binary
  and are skipped in the one CI job that runs it as a separate process
  (`test/e2e/expected-skips-external.txt`).

## Changes to the harness that came with this

- `Fault.Skip`: a fault can let the first calls through, for a write that
  is not the first of its kind.
- `fixtures.Serial`, used for the first time: the test of the duration
  metric reads a number that every Rollout of the cluster adds to.
- `fixtures.OnlyByName`: a test that may end the controller runs only when
  it is named.
- Helpers to read a ReplicaSet by name, the pods of a ReplicaSet and of a
  Rollout, to patch a pod or the status of a Rollout, and to give a Rollout
  a label that makes the controller reconcile it (`PokeRollout`).
- Rollouts that a test holds with a finalizer are released at the end of
  the test and in the sweep before a run.
- `ExpectRolloutEvents` waits for the list instead of reading it once.

## Files

| File | What |
|---|---|
| `survey-canary-bluegreen.md`, `survey-analysis-experiment.md`, `survey-controller-and-the-rest.md` | The 282 tests, one row each, and what looked like a defect, before anything was written. By separate agents |
| `behaviour-analysis-canary-bluegreen-service.md`, `behaviour-analysis-analysis-experiment.md`, `behaviour-analysis-controller-and-the-rest.md` | The three independent reviews, each with the resolution of every point |
| `body-exceptions.yaml` | The eight kept tests whose bodies changed, with the reason |
| `seeded-bugs.md` | The seeded bugs against the tests that went, the tests that remain and the cluster |
| `coverage-gap-after.txt`, `coverage-gap-after-without-fixture.txt` | Blocks the deleted tests execute and nothing else does: with all the unit tests that remain, and with only those that use no fake clientset |
| `results.md` | This page |
