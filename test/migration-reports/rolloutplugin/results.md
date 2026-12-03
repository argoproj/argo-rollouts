# RolloutPlugin: the controller's and the StatefulSet plugin's unit tests without fake clients

The seventh step of the test migration merged upstream `c31a846d`, which
brought the RolloutPlugin feature (upstream #4580) with unit tests on fake
clients, and took those tests off them. This page says what changed, what
shows that nothing was lost, and what the work found.

## What changed

| | |
|---|---|
| The merge | Upstream `c31a846d` (five commits) merged in `3f27d1dc`. The RolloutPlugin controller is built and run by the `controller` package (`controller/rolloutplugin.go`, errors returned where upstream's `main.go` ends the process), so the in-process e2e controller runs it too. Upstream's 47 RolloutPlugin e2e tests became plain parallel test functions; its new test of the ephemeral-metadata warning, written on the deleted rollout fixture, became the cluster test `TestRolloutWarnsOnceOfEphemeralMetadataThatOverridesTheTemplate`. The migration's baseline moved to `c31a846d` |
| Before | 34 unit tests on fake clients: 22 of the RolloutPlugin reconciler (`rolloutplugin/controller_test.go`, on the fake controller-runtime client and the fake argoproj clientset, one with a reactor) and 12 of the built-in StatefulSet plugin (`rolloutplugin/plugins/statefulset/plugin_test.go`, 9 on the fake controller-runtime client and its interceptors). 25 other tests of the feature used no fake and stay as they were |
| Stay | 32 of the 34, under their names: the reconciler's 21 on a harness that answers its calls (`rolloutplugin/harness_test.go`), the plugin's 11 on values the test fills. 13 bodies changed, each with its reason (`test/migration-reports/rolloutplugin/body-exceptions.yaml`; a `bodydiff -dir rolloutplugin` step in CI) |
| Go | 2: `TestDeletionCleanupFinalizer` (its rows are a component test against the API server and unit tests) and `TestSetWeight_WarnsWhenPartitionOverridden` (a scenario, a component test and a table). Nothing was dropped |
| New unit tests | 42: rows for every path of the reconciler that no test ran (`controller_paths_test.go`, 24), tables of the plugin-view fence, the workload kind and the update predicate (`controller_logic_test.go`, 3), the StatefulSet plugin's rollback of pods, PromoteFull, Abort, the override warning, the status and the errors (`plugin_calls_test.go`, 10), and one test for each of five seeded bugs nothing caught (`controller_seeded_gaps_test.go`, 5) |
| Production code | Seams with no change of behaviour: the reconciler's calls to the API server and its caches as functions (`rolloutplugin/apicalls.go`), set on first use from its clients so that the controller is built as before; the StatefulSet plugin's calls behind an interface (`apiServer`) whose implementation `Init` builds from the same clients. The independent review compared every call and found no change |
| Cluster tests | 6 new in `test/e2e`: deletion and the finalizer against the API server (component test), a RolloutPlugin created before its StatefulSet, another field manager overriding the partition mid-rollout, an abort that rolls back three canary pods one at a time, the plugin's apply as its own field manager (component test), and the known failure for the confirmed defect below. Two deletion tests of upstream assert that the partition annotation is gone |
| Harness | The RolloutPlugin waits look again when their watch is silent for 15 s, as the Rollout waits do; tests that read events after a status wait wait for the event first; the in-process controller passes controller-runtime's reconcile errors and recovered panics on to the log hook (they were dropped, so a panic in a RolloutPlugin reconcile went unseen), and `ExpectNoControllerSyncErrors` fails on them; fixtures for the component tests (`RecordingReconcilerClients`, `RecordingRestConfig`, `ForceApplyStatefulSetPartition`) |

No test of the repository uses a fake Kubernetes client any more, outside
the generated, public `pkg/client`; neither binary links one (`go list
-deps`: 0 packages called `fake`).

## The evidence

| Check | Result |
|---|---|
| Ledger | Every one of the 40 tests of `rolloutplugin` and `rolloutplugin/plugins/statefulset` at `c31a846d` has a row (`test/migration-ledger.yaml`); 0 still to be deleted, 0 dropped |
| Bodies | `bodydiff -dir rolloutplugin`: 13 changed bodies, all with a recorded reason, 0 unexplained |
| Mutation, while the work was done | Reconciler: 61 mistakes over `controller.go` and `analysis.go`, 61 caught (27 by the tests that stay alone); plugin-view fence 16 of 17 (one cannot change the result), workload kind 13 of 13, update predicate 15 of 15. StatefulSet plugin: the tests that stay 40 of 40, the new tables 137 of 141 (four equivalent or caught by another test). The same 162 mistakes of the plugin against the old tests on the fake client: 58 caught, all also caught now. The lead ran the specs again and got the same counts |
| Seeded bugs | 30 patches drawn from the blocks the 34 old tests executed (`rpl-*`, `seeded-bugs.md`): the old tests caught 17, the remaining unit tests 23 (all 17 and 6 more), the cluster tests 16 (2 by no unit test). 5 were caught by nothing, the old tests included; each has a unit test now that fails with its patch |
| Coverage gap | The two tests that go and `TestWorkloadRef` execute 180 blocks; the remaining unit tests and the e2e suite execute all of them (`coverage-gap-after.txt`) |
| Unit coverage of the files | `controller.go` 71.6% on the fakes, 79.2% now, 90.5% with the e2e suite; `analysis.go` 69.7%, 79.9%, 83.9%; the StatefulSet `plugin.go` 68.1%, 84.3%, 96.9% |
| Independent review | `behaviour-analysis.md`: the seams change nothing and no fake was left but in the test that goes; of the 31 tests that stayed, 8 were weaker on the harness and 3 mixed, mostly for mistakes new tests catch; one mistake (a background run left running) was caught by nothing, and two of the three tests then listed to go were only partly replaced. All answered: the test that hid the mistake reconciles once, a component test runs the plugin's own clients, `TestWorkloadRef` stays, the rows say where coverage moved |

## Runs on the fork

| Run | Commit | What | Result |
|---|---|---|---|
| 46621893636 | `5137a974` | RolloutPlugin tests x3, four versions | pass on 1.35 to 1.37; on 1.34 (controller outside the test process) two single failures of the harness: a wait that missed a change, and events read before they arrived. Fixed in `bc053d50` |
| 46624811389 | `bc053d50` | RolloutPlugin tests x5, four versions, reruns off | all pass |
| 46638149775 | `d1deca14` | known failure, x3 | fails 3 of 3 for its reason: the confirmed defect below |
| 46640007674 | `ca45dba4` | all 53 RolloutPlugin tests x3, four versions | all pass |
| 46643354729 | `4fe5250b` | the 30 seeded bugs, one job each | see `seeded-bugs.md` |
| 46645026224 | `5ffe7c4a` | the component test of the plugin's apply and the deletion tests x3, four versions | all pass |
| 46651516968 | `b3f6895f` | the whole suite, after the deletion | success on four versions, 404 tests, no test needed a second attempt; the tests took 529 s (1.37), 605 s (1.36), 713 s (1.35) and 814 s (1.34, controller outside the test process), the step with the build 710 to 881 s. The 1.36 job could not download k3s at first and ran again |

The full runs before (46621904311, 46624823487, 46640019708) each had a
test or three of the older suite that needed a second attempt with the 48
RolloutPlugin tests beside them; each was made sound (`ce1307c4`,
`4fe5250b`: among them 23 waits of upstream's duration tests that had a
bound of ten seconds of their own).

## Defects that this work found

Confirmed on a cluster, with a plan, not fixed:

- **One failed read of an AnalysisTemplate leaves a RolloutPlugin
  InvalidSpec, and nothing reads it again.** A 500 on one GET of a
  template marks the spec invalid ("not found"), and the reconcile asks for
  no retry; a rollout at the end of a timed pause stood still for the two
  minutes the test waited (3 of 3). Any brief error of the API server can
  leave a RolloutPlugin with analysis stuck until something it watches
  changes or the 10-hour resync.
  `fix-plans/rolloutplugin-template-read-error-is-invalid-spec.md`;
  `TestRolloutPluginAnalysisTemplateReadFailsOnce` is its known failure.

Pinned by unit tests (`What the code does.`), not confirmed on a cluster,
no plan:

- the start event of a revision is recorded twice when the first status
  write meets a conflict;
- event messages are used as format strings: a `%` in a message (a config
  value of `25%`) comes out as `%!"(MISSING)`;
- `RolloutPluginDeleted` is recorded while another finalizer still keeps
  the object;
- after promoteFull clears `spec.paused`, the status of that reconcile
  reports the generation before as observed;
- a step of a type the controller does not know is refused as InvalidSpec
  by validation, so the skip meant for steps of a newer CRD is never
  reached;
- errors are reported three ways (status only; once while it repeats; on
  every attempt);
- the StatefulSet plugin returns a pod-read error of PromoteFull without
  its prefix; only GetResourceStatus refuses an OnDelete StatefulSet;
  another manager setting the very partition the weight asks for is not
  reported;
- while a background run cannot be created, the status is written once
  more with only the order of its conditions changed.

Seen, not pinned: one promote of a paused RolloutPlugin records two
`RolloutPluginResumed` events with different messages; a SetWeight error at
a pause step is replaced in `status.message` by the phase's message. Read
from the code by the agent that wrote the seeded bugs, not checked: the
patch that clears `spec.paused` on promoteFull refreshes the object, so a
status command a user wrote in between can be reverted without a conflict;
the fallback read of a run named in status ignores every error, not only
NotFound, so a transient error can make a finished step analysis run again.

## For the maintainer

- The defect above: fix it (the plan has two options) or leave it.
- The reconciler's harness (`rolloutplugin/harness_test.go`, about 430
  lines) answers the reconciler's calls with merge patches, optimistic
  locking, the status subresource, generations and finalizers. It is a
  stand-in behind a seam of functions, not a Kubernetes client, and its
  list of runs is closer to what a cluster gives than the fakes' was; the
  independent review called it a fake API server in substance. Whether
  that is the kind of unit test the project wants is your call; the
  alternative is fewer, smaller tables and more on the cluster.
- Five of upstream's RolloutPlugin e2e tests use AnalysisTemplates whose
  web metric asks `https://dns.google`: with the controller in the test
  process that request leaves the CI runner.
