# The kubectl plugin: decisions in unit tests without a client, the commands on a cluster

`pkg/kubectl-argo-rollouts` is the last part of the fifth step of the test
migration. This page says what changed for it, what shows that nothing was
lost, and what the work found.

## What changed

| | |
|---|---|
| Before | 146 unit tests in 20 files. 90 of them ran a command on fake clientsets: kubectl's test factory, the fake clientset of the Rollouts API, the fake dynamic client and the fake Kubernetes clientset, with reactors that answered the calls |
| Stay | 48. The 10 tests of `info` are as they were. 38 never asked for a client and were built on the fake helper all the same; their options now come from `options/optionstest`, which has buffers for the output and no way to a cluster |
| Go | 98 |
| New unit tests | 39, in 17 files (`*_logic_test.go`): tables that call a function with values. Which patches a promotion sends; when a restart is due; which containers get an image and what is made of a conflict; which revision an undo goes to and what it writes; the AnalysisRun that `create analysisrun` makes from a template and its flags; what `get` prints for a set of objects, compared with the text of the old tests character for character; the tables of `list` and which lines its watch prints; what `status` prints and returns; which names complete what was typed; and, added after the seeded bugs below, the status of a pod, the health of a ReplicaSet and the time a Rollout was restarted, in `info` |
| Production code | The part of a command that works something out became a function of its own in `create`, `list`, `promote`, `restart`, `set image`, `status`, `terminate`, `undo` and the name completion. Nothing a command does changed: the old tests passed after each extraction, and the two independent reviews found no difference |
| Component tests | 19, in `test/e2e/plugin_{commands,create,view,list}_test.go`: the test builds the command with clients of its own for its namespace, runs it, and reads what it printed, which calls it sent and what the API server stored. 3 of them are held back as known failures, for the three defects below |
| Tests of the binary | 4, in `test/e2e/plugin_binary_test.go`: the plugin is built from the tree and run as a process of its own. `get` and `status` install a handler for signals in the process they run in, so the test binary does not run them; and what a user's script goes by, the exit code and what is on which stream, is only there in a process |
| Scenarios with the controller | `TestRolloutPromotedPastAnInconclusiveAnalysisStep` is new: a Rollout that stopped for an inconclusive analysis goes on to the pause that follows when it is promoted. `TestBlueGreenScaleDownDelayAndRollbackInsideIt`, a test of this branch, calls undo without a revision now |
| Harness | Clients for a command that keep the writes they sent, also as another user; a second namespace for a test; a builder for the plugin's binary (`E2E_KUBECTL_PLUGIN` names one that is built already) |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every test accounted for | 146 rows for 146 tests; the tests the rows name exist. None is dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No kept test body changed without a reason | 38 bodies differ from upstream, each with its reason: 29 in the two lines that make the options and nowhere else. The other 10 are identical | `body-exceptions.yaml`, a `bodydiff` step in CI |
| The new tables catch mistakes in what they are about | 495 one-line mistakes written against them while they were made: 483 caught. Of the 12 that are not, 9 change nothing that can be seen, 2 show only in a call to a cluster, which the component tests have, and 1 needs a watch that fails, is opened again and fails again, which takes more than seven seconds | the commits of the tables |
| Seeded bugs drawn at random from the code the old tests execute | 34 patches. The tests that go catch 23; the unit tests that remain catch 19 of those and the other 4 are caught on a cluster. Of the 11 that the tests that go miss, the unit tests that remain catch 3 and 2 are caught on a cluster. The other 6 were caught by nothing, before the migration or after it: each has a test now, five of them a unit test and one a step of a cluster test | `seeded-bugs.md` |
| Code the deleted tests execute and nothing else does | The tests that go were run one by one, package by package, for the blocks they execute. All of it is executed by a unit test that remains or on a cluster, but for 2 blocks with 4 statements: the lines of `list rollouts` that start its watch. The test of the binary runs them, in a process it has to kill because the watch has no end, and a process that is killed writes no coverage. The unit tests that remain leave 286 blocks on their own and the cluster suite 72, added up over the lists of the 15 packages | `coverage-gap-after.txt` |
| Independent review | Two separate agents read the 98 tests that go against what their rows name, each with half of the packages, and broke production lines to see which tests notice: 79 fully asserted, 14 of those through a test the row did not name; 19 partial; none uncovered. No change of behaviour in the extractions, no fake in a test that stays. What they found missing is closed: commands that no test ran as commands are run from the binary, flags no test passed are passed, the one regression test without a successor has a unit test, 37 rows are corrected | `behaviour-analysis.md` |
| The cluster tests, repeated | Three passes each, by name, reruns off, on four Kubernetes versions: all 20 that are not held back pass every time (fork run 46458996305, and before the review 46441123148 and 46451121288; 46464476250 for the step that was added to a test of `create` after it). The 3 known failures fail every time for the reason they give (46442934014) | fork runs |
| The whole suite | After the deletion: passes on four Kubernetes versions, 325 tests, 20 of them skipped as the list of expected skips says (59 on the job whose controller runs outside the test binary). The step took 676, 516, 838 and 480 seconds (1.37, 1.36, 1.35, 1.34). One test needed its second attempt, `TestCanaryScaleDownDelay` on 1.35, a test of upstream that slept one second where it now waits (`test/e2e/body-exceptions.yaml`). In the two full runs before the deletion (46460954618 at `c26e7eb1`, 46463007124 at `5f771aa5`, the one the coverage above is from) three tests did: `TestSMIExperimentStep` in both, `TestRolloutAbortRetryPromote` and `TestCanaryDuration_Retry` in one each. None is a test of the plugin. The three were hardened (`843aede7`, `29b4bb90`) and then passed 10 of 10 passes by name on each of the four versions, reruns off (46469999484) | fork run 46471350801, commit `166e62bb` |

Statements of `pkg/kubectl-argo-rollouts` that are executed, without the fake
helper and the test data:

| Tests | Statements executed |
|---|---|
| Every unit test before the deletion, the old and the new | 1739 of 1889, 92.1% |
| Unit tests that remain | 1321 of 1889, 69.9% |
| The cluster suite, one run on Kubernetes 1.37 (fork run 46463007124) | 1430 of 1889, 75.7% |
| The unit tests that remain and the cluster suite | 1754 of 1889, 92.9% |

The cluster suite counts for the plugin since `5f771aa5`: its packages are
among the ones the e2e profile is taken of, and the binary that four of the
tests run is built with coverage and writes into the same profile. Before
that the profile of the cluster suite left the packages of the plugin out.

## What the unit tests no longer cover, and what does

A command of the plugin reads its flags, works something out, makes one or
two calls, and prints a line. The unit tests have the part in the middle,
with values. The calls and the line after them are on a cluster, where the
old tests had a reactor answer the call: several of them asserted what their
own reactor had written, and passed with the patch of the command taken out.
The body of each command, from the flags to the call and from its answer to
the line, runs in a component test or in a test of the binary.

What the gap file lists is two blocks of `cmd/list/list_rollouts.go`, lines
66 to 71: `list rollouts --watch` hands its table on to the watch.
`TestPluginBinaryListWatchPrintsARolloutThatChanges` runs the command and
reads the line the watch prints for a Rollout that changed, so the lines are
run and what they lead to is asserted; they are missing from the profile
because the watch has no end, the test kills the process, and a process that
is killed writes no coverage data.

## Defects of the plugin that this work found

None is fixed. Each of the first three has a plan under
`test/migration-reports/fix-plans/` and a test that shows it, held back as a
known failure; each failed in 3 of 3 passes on a cluster, for the reason it
gives.

| Defect | Plan | Test |
|---|---|---|
| `undo` cannot restore a Rollout whose workloadRef names a PodTemplate: the patch replaces `/spec/template`, and a PodTemplate has its pod template at `/template` | `plugin-undo-podtemplate-patch-path.md` | `TestPluginUndoRestoresAPodTemplate` |
| `create -f` cannot create a ClusterAnalysisTemplate: the object is sent to the namespace of the command | `plugin-create-clusteranalysistemplate-sent-to-a-namespace.md` | `TestPluginCreateAClusterAnalysisTemplateFromAFile` |
| `get rollout` and `status` cannot show a Rollout whose workloadRef is a ReplicaSet or a PodTemplate: the view looks for a Deployment of that name whatever the kind is | `plugin-view-of-a-workloadref-looks-for-a-deployment.md` | `TestPluginViewOfARolloutWhoseWorkloadIsAReplicaSet` |

Behaviour that the tests pin as what the code does and that has no plan. The
first four end a command in a panic or lose something of the user's.

| Behaviour | Test |
|---|---|
| `set image`: after five conflicts in a row the command ends in a nil pointer panic, with no word about the conflict | `TestSetImageIsTriedAgainAfterAConflict` |
| `undo` says "skipped rollback" and writes nothing when the current template is the one of the target revision with something taken away: an update that only removed a container, a variable or a port cannot be undone | `TestWhatAnUndoWrites` |
| `promote --skip-all-steps` on a Rollout with neither a canary nor a blue-green strategy is a nil pointer panic; `restart --in` with a value that is no duration is a panic with a stack trace | `TestSkipAllStepsOfARolloutWithoutAStrategyPanics`, `TestRestartInvalidIn` |
| `promote` of a canary that only its user paused (`spec.paused`, no pause condition) unpauses it and also moves it on by one step | `TestWhatAPromotionSends` |
| `set image` on a Rollout whose workloadRef is not a Deployment looks for a Deployment of that name | `TestPluginSetImageWritesTheImageWhereTheTemplateIs` |
| `create analysisrun --instance-id` replaces the labels of the template, where without the flag they are kept; a run made from a template in the cluster has the template's annotations, kubectl's record of what was applied among them | `TestAnalysisRunThatIsCreatedFromATemplateFile`, `TestPluginCreateAnalysisRunFromATemplate` |
| `create analysisrun -a NAME=VALUE` for a name the template does not have is dropped without a word; a template file with an empty `metadata:` cannot be used even with `--name` | `TestAnalysisRunThatIsCreatedFromATemplateFile` |
| `terminate experiment NAME` prints `experiment 'NAME' retried` | `TestTerminateSaysWhatItDidForEachName`, `TestPluginCommandsPatchExperimentsAndAnalysisRuns` |
| `promote` prints "promoted", and `promote --full` "fully promoted", when it sent nothing; a promotion whose second patch is refused has made its first | `TestWhatAPromotionSends`, `TestPluginPromotePatchesStatusAndSpec`, `TestPluginCommandsReturnWhatTheAPIServerRefuses` |
| `undo` never says "skipped" for a Rollout with a workloadRef, and patches the workload again; `undo --to-revision=-1` says that no revision was found | `TestPluginUndoRestoresTheTemplateOfARevision`, `TestRevisionAnUndoGoesTo` |
| A command that is given several names stops at the first that fails, with the earlier ones done | `TestPluginCommandsPatchTheRolloutTheyName`, `TestTerminateSaysWhatItDidForEachName` |
| `list rollouts --watch` prints nothing for a Rollout that is deleted | `TestWatchOfRolloutsPrintsALineForAChange` |
| A pod whose sidecar is started and not ready is described by its containers, not as initializing; the status Evicted has no icon; a ReplicaSet without a number of replicas is Healthy | `TestInfoOfAPod`, `TestHealthOfAReplicaSet` |
| The view of a Rollout starts an informer for Deployments and does not wait for it, so the first answer for a Rollout on a Deployment can be "not found" | the comment of `pluginViewOfWorkloadRollout`; the tests ask until the view answers |
| The accessors of the clients and of the namespace panic without a usable kubeconfig | `TestOptionsPanicWithoutAUsableKubeconfig` |

Read from the code by the agents that wrote the seeded bugs and the surveys,
and not tested: `get rollout --watch` can wait for ever when an update
arrives just as the watch ends (the callback holds a lock while it sends);
ReplicaSets of one revision are never ordered by age in the info, because
the result of the comparison is thrown away; `create -f` panics on a
manifest whose `metadata` is not a map; the example of `create analysisrun`
for a local ClusterAnalysisTemplate file uses `--from`, which reads from the
cluster, and the example of `list experiments` shows a `--watch` flag the
command does not have.

## What is left of the fake helper

`pkg/kubectl-argo-rollouts/options/fake` stays for now. No test of the plugin
uses it any more; `server/server_test.go` and `hack/gen-docs/main.go` import
it, and neither is part of this step.

## Files

| File | What |
|---|---|
| `survey.md` | The 146 tests, one row each, and what looked like a defect, before anything was written. By a separate agent |
| `body-exceptions.yaml` | The 38 kept tests whose bodies differ from upstream, with the reason for each |
| `seeded-bugs.md` | The 34 sampled patches against the tests that go, the unit tests that remain and the cluster |
| `coverage-gap-after.txt` | The blocks the deleted tests execute and nothing else does |
| `behaviour-analysis.md` | The two independent reviews, with the resolution of every point |
