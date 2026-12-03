# Seeded bugs: the unit tests of the kubectl plugin that go against what remains

Each patch puts one mistake into `pkg/kubectl-argo-rollouts`. The question
they answer: is a mistake that the tests which are to be deleted would have
caught still caught?

The patches are `plg-*` in `test/e2e/seeded-bugs/`, 34 in all. They were not
chosen: 40 blocks of code were drawn at random (seed 20261130) from the 819
blocks of the plugin that the 97 unit tests which then were to go execute,
and one mistake was written into each by an agent that was given the blocks
and not the tests. A 98th test joined the list afterwards. Six blocks got no
patch, because nothing in them can be got wrong in a way a programmer would,
or because nothing reads what they set. `test/e2e/seeded-bugs/README.md` says
what each patch breaks.

Each patch was run against three sets of tests.

| Set | What | How |
|---|---|---|
| Unit tests that go | the 98 tests that run a command on fake clientsets | `go test` of every package of the plugin, locally, at `34f2441e` |
| Unit tests that remain | every other unit test the plugin had at that commit, 83: the 48 that stay and the 35 that were new then | the same run |
| Tests on a cluster | the 23 tests of the e2e suite whose names begin with `TestPlugin`, 3 of which are held back as known failures and do not run, and the two scenarios `TestRolloutPromotedPastAnInconclusiveAnalysisStep` and `TestBlueGreenScaleDownDelayAndRollbackInsideIt` | fork run 46460882291, commit `c26e7eb1`, Kubernetes 1.37, controller inside the test binary, reruns off, one job per patch |

The packages were tested in one go. Where a patch made a test binary die,
the tests of that package were run again one by one, and each that did not
pass counts as failing. A cluster test counts as catching a patch when it
failed.

## Result

- The unit tests that go catch **23** of the 34.
- Of those 23, the unit tests that remain catch **19**. The other **4** are
  caught on a cluster and by no unit test: `plg-20`, `plg-22`, `plg-38` and
  `plg-40`. None of the 23 is caught by nothing.
- Of the **11** that the unit tests that go do not catch, the unit tests that
  remain catch **3** (`plg-16`, `plg-28`, `plg-36`), and **2** are caught on a
  cluster and by no unit test (`plg-01`, `plg-21`).
- The other **6** were caught by nothing, by the tests that go, by the tests
  that remain or on a cluster: `plg-02`, `plg-23`, `plg-26`, `plg-27`,
  `plg-29` and `plg-33`. The migration lost none of them, since the tests
  that go did not catch them either; each has a test now, written after
  these runs. The next section has them.
- So every one of the 34 is caught now: 27 by a unit test and 22 on a
  cluster. At the time of the runs it was 22 and 21.

## The six that nothing caught

The blocks were drawn from what the tests that go execute. These six are in
lines those tests run, with data in which the mistake does not show.

| Patch | What no test noticed | The test it has now |
|---|---|---|
| `plg-02` | `create -f` puts an object into the namespace of the command although its file names another | A step in `TestPluginCreatePutsTheObjectsOfFilesIntoTheNamespace`: a template file that names the second namespace of the test. The object is there, and nothing is written to the namespace of the command. With the patch the test fails (fork run 46464545753); without it it passes in 3 of 3 passes on four Kubernetes versions (46464476250) |
| `plg-23` | `status` with two names reports on the first and ignores the second | `TestStatusOfTwoNamesIsAUsageError`, a unit test: the one usage test of the command had it without a name |
| `plg-26` | A pod with a sidecar is shown as initializing | `TestInfoOfAPod`, a unit table of 21 pods |
| `plg-27` | The restarts of a pod are those of its first container | the same table |
| `plg-29` | A ReplicaSet whose pods are ready and not yet available is shown as Healthy | `TestHealthOfAReplicaSet`, a unit table of 11 ReplicaSets |
| `plg-33` | Whether a Rollout was restarted is looked up in the spec, and `get rollout` crashes for a restart that is asked for and not done | `TestWhenARolloutWasRestarted`, a unit table |

Each of the five unit tests was run with its patch applied and fails. The
last four are in `pkg/kubectl-argo-rollouts/info`. The ten tests of that
package, which stay as they are, read the info of whole directories of test
data and compare revisions and images; the tests of `get` that go printed
the same directories. With that data the four mistakes change nothing that a
test compares.

## What only a cluster catches now

Four mistakes that the tests that go catch are caught on a cluster and by no
unit test, and two more that the tests that go miss:

- `plg-20`, `retry rollout` skips the first name it is given, and `plg-01`,
  `abort` refuses more than one name: the loop of a command over its names.
  `TestPluginCommandsPatchTheRolloutTheyName` gives `abort` two names and
  `retry` three.
- `plg-21`, the second attempt of `retry` goes to the status subresource
  again, and `plg-22`, `set image` reads the workload of a Rollout as a
  Rollout: which object a call is for.
- `plg-38`, the completion of an experiment's name offers the names of the
  Rollouts: which kind is listed. `TestPluginNameCompletion` has both kinds
  in its namespace; the unit test of the completion is given the names.
- `plg-40`, a Rollout that is not there is no error for `get rollout` and
  `status`: the view controller, of which no unit test is left. The test
  of the binary and `TestPluginViewOfARolloutFollowsIt` ask for a Rollout
  that does not exist.

That is where the line was drawn. A command reads its flags, works something
out, makes one or two calls and prints a line; the unit tests have the part
in the middle, and the calls are made on a cluster.

## What no cluster test catches

13 of the 34 at the time of the run, 12 now. All are caught by a unit test:
what `get` draws for a ping-pong Rollout and for the last job of an
AnalysisRun (`plg-09`, `plg-10`), the REMAINING column of
`list experiments` (`plg-13`), a watch of `list rollouts` that breaks
(`plg-14`), the order of the ReplicaSets and the name of the blue-green
strategy in the info (`plg-28`, `plg-32`), the stream the usage goes to
(`plg-36`), and the five of the section above that have a unit test. They
are about text and about values, which is what the unit tests compare.

## The table

"None; now ..." marks the six patches that got their test after the runs.

| Patch | What it breaks | Unit tests that go | Unit tests that remain | Tests on a cluster |
|---|---|---|---|---|
| `plg-01-abort-of-several-rollouts-refused` | abort with several rollout names prints the usage and aborts none of them: only a single name is taken. | none | none | `TestPluginCommandsPatchTheRolloutTheyName` |
| `plg-02-namespace-of-the-manifest-ignored` | create -f puts the resource into the namespace of the kube context although its manifest names another. | none | none | none; now `TestPluginCreatePutsTheObjectsOfFilesIntoTheNamespace`, by a step written after this run (fork run 46464545753) |
| `plg-03-bad-argument-flag-not-reported` | create analysisrun with an --argument that is not NAME=VALUE does not say so: it goes on and sends a create request for a run it never built. | `TestCreateAnalysisRunBadArg`, `TestCreateAnalysisRunFromClusterTemplateBadArg` | `TestAnalysisRunThatIsCreatedFromATemplateFile` | `TestPluginCreateAnalysisRunFromATemplate` |
| `plg-04-run-that-cannot-be-built-not-reported` | create analysisrun does not say that the run cannot be built from the template, as when an argument is left without a value: it goes on and sends a create request for a run it never built. | `TestCreateAnalysisFromClusterTemplateRunUnresolvedArg`, `TestCreateAnalysisRunUnresolvedArg` | `TestAnalysisRunThatIsCreatedFromATemplateFile` | `TestPluginCreateAnalysisRunFromATemplate` |
| `plg-05-instance-id-label-only-without-the-flag` | create analysisrun --instance-id leaves the run without the instance-id label, and without the flag the run gets that label with an empty value. | `TestCreateAnalysisRunWithInstanceID` | `TestAnalysisRunThatIsCreatedFromATemplateFile` | `TestPluginCreateAnalysisRunFromATemplate` |
| `plg-06-argument-flags-dropped` | The values given with --argument never reach the AnalysisRun: it is created with the template's own values, or refused when the template has an argument without one. | `TestCreateAnalysisRunDefaultGenerateName`, `TestCreateAnalysisRunFromClusterTemplateInCluster`, `TestCreateAnalysisRunFromTemplateInCluster` and 2 more | `TestAnalysisRunThatIsCreatedFromATemplateFile`, `TestArgumentFlags` | `TestPluginCreateAnalysisRunFromATemplate` |
| `plg-07-line-drawn-on-below-the-last-entry` | In the tree of get, what hangs under the last entry of a list is drawn with a vertical line beside it, as if more entries followed. | `TestExperimentRollout`, `TestGetAbortedRollout`, `TestGetBlueGreenRollout` and 6 more | `TestWhatGetPrints` | `TestPluginBinaryShowsWhatIsUnderARolloutAndAnExperiment`, `TestPluginViewOfARolloutFollowsIt` |
| `plg-08-single-tag-of-an-image-not-shown` | get prints an image that has one tag without it: (stable) or (canary) is shown only beside an image with two tags or more. | `TestExperimentRollout`, `TestGetAbortedRollout`, `TestGetBlueGreenRollout` and 2 more | `TestWhatGetPrints` | `TestPluginBinaryShowsARollout`, `TestPluginViewOfARolloutFollowsIt` |
| `plg-09-ping-replicaset-labelled-pong` | get rollout labels the ReplicaSet that is the ping of a ping-pong rollout as pong in the INFO column. | `TestGetCanaryPingPongRollout` | `TestWhatGetPrints` | none |
| `plg-10-last-job-drawn-as-if-more-followed` | The last job of an AnalysisRun is drawn in the tree with ├── like the jobs before it, not with └──. | `TestExperimentRollout`, `TestGetRolloutWithExperimentJob` | `TestWhatGetPrints` | none |
| `plg-11-namespace-and-name-in-one-column` | list experiments --all-namespaces prints the namespace and the name of each row in one column, so every value stands one column to the left of its header. | `TestListExperiments` | `TestExperimentTable` | `TestPluginListRolloutsAndExperiments` |
| `plg-12-empty-line-after-the-header` | list experiments prints an empty line between the header and the rows, and the columns of the header are no longer lined up with those of the rows. | `TestListExperiments` | `TestExperimentTable` | `TestPluginListRolloutsAndExperiments` |
| `plg-13-remaining-shows-the-whole-duration` | list experiments shows in REMAINING the whole duration of a running experiment, not what is left of it. | `TestListExperiments` | `TestExperimentTable` | none |
| `plg-14-watch-crashes-when-it-breaks` | list rollouts --watch crashes when the watch ends or delivers something that is no Rollout, where it should open a new watch. | `TestListWithWatch` | `TestWatchOfRolloutsGivesUpWhenItCannotBeOpenedAgain`, `TestWatchOfRolloutsIsOpenedAgainWhenItEnds` | none |
| `plg-16-inconclusive-read-from-the-background-run` | promote takes a rollout as inconclusive by its background analysis run and not by the run of its step: a rollout paused on an inconclusive step only gets its pause conditions cleared, and stays at the step with the controller pause set. | none | `TestWhatAPromotionSends` | `TestRolloutPromotedPastAnInconclusiveAnalysisStep` |
| `plg-17-promote-leaves-spec-paused` | promote does not unpause a rollout that was paused by hand: the patch that sets spec.paused to false is not sent to the spec. | `TestPromoteCmdSuccessUnpause` | `TestWhatAPromotionSends` | `TestPluginCommandsReturnWhatTheAPIServerRefuses`, `TestPluginPromotePatchesStatusAndSpec` |
| `plg-18-restart-crashes-unless-in-is-invalid` | restart crashes whenever --in is valid or absent, and with an --in that is no duration it goes through, with the zero time as the time to restart at. | `TestRestartCmdNotFoundError`, `TestRestartCmdPatchError`, `TestRestartCmdSuccessSetIn10Minutes` and 1 more | `TestRestartInvalidIn` | `TestPluginCommandsPatchTheRolloutTheyName`, `TestPluginCommandsReportWhatIsNotThere`, `TestPluginCommandsReturnWhatTheAPIServerRefuses` |
| `plg-19-in-flag-handled-the-wrong-way-round` | restart --in 10s restarts at once and says "in 0s", and restart without --in crashes on an empty duration. | `TestRestartCmdNotFoundError`, `TestRestartCmdPatchError`, `TestRestartCmdSuccessSetIn10Minutes` and 1 more | `TestRestartInvalidIn`, `TestWhenARestartIsDue` | `TestPluginCommandsPatchTheRolloutTheyName`, `TestPluginCommandsReportWhatIsNotThere`, `TestPluginCommandsReturnWhatTheAPIServerRefuses` |
| `plg-20-first-named-rollout-not-retried` | retry rollout skips the first name it is given: with one name nothing is retried and nothing is printed. | `TestRetryRolloutCmd`, `TestRetryRolloutCmdError` | none | `TestPluginCommandsPatchTheRolloutTheyName`, `TestPluginCommandsReportWhatIsNotThere`, `TestPluginCommandsReturnWhatTheAPIServerRefuses` |
| `plg-21-retry-fallback-goes-to-status-again` | Where the Rollout has no status subresource, retry rollout fails with not found: its second attempt goes to the status subresource again. | none | none | `TestPluginCommandsPatchTheRolloutTheyName`, `TestPluginCommandsReportWhatIsNotThere` |
| `plg-22-workload-read-as-a-rollout` | set image on a rollout with a workloadRef reads, instead of the Deployment, a Rollout that has the Deployment's name: it fails with not found when there is none. | `TestSetImageWorkloadRef` | none | `TestPluginSetImageWritesTheImageWhereTheTemplateIs` |
| `plg-23-status-takes-more-than-one-name` | status with two names does not print the usage: it reports on the first and ignores the second. | none | none; now `TestStatusOfTwoNamesIsAUsageError`, written after this run | none |
| `plg-26-pod-with-a-sidecar-shown-as-initializing` | A pod with a sidecar (an init container that restarts always) is shown as still initializing (Init:0/1) with no container ready, although it runs. | none | none; now `TestInfoOfAPod`, written after this run | none |
| `plg-27-restarts-of-the-first-container-only` | The restarts shown for a pod are those of its first container, not the sum over its containers. | none | none; now `TestInfoOfAPod`, written after this run | none |
| `plg-28-replicasets-ordered-by-name` | The ReplicaSets of a rollout come ordered by name and not by revision with the newest first, which is the order the dashboard lists them in. | none | `TestBlueGreenRolloutInfo` | none |
| `plg-29-ready-taken-for-available` | A ReplicaSet whose pods are ready but not yet available is shown as Healthy, not Progressing. | none | none; now `TestHealthOfAReplicaSet`, written after this run | none |
| `plg-31-actual-weight-full-during-the-steps` | get rollout shows the full weight as ActualWeight while the rollout is at a step, and works the weight out from the canary only when the steps are done. | `TestExperimentRollout`, `TestGetAbortedRollout`, `TestGetCanaryPingPongRollout` and 3 more | `TestCanaryRolloutInfoWeights`, `TestWhatGetPrints` | `TestPluginViewOfARolloutFollowsIt` |
| `plg-32-bluegreen-strategy-misspelt` | The strategy of a blue-green rollout is given as blueGreen, not BlueGreen. | `TestGetBlueGreenRollout`, `TestGetBlueGreenRolloutScaleDownDelay`, `TestGetBlueGreenRolloutScaleDownDelayPassed` | `TestWhatGetPrints` | none |
| `plg-33-restart-looked-up-in-the-spec` | Whether a rollout was restarted is decided by spec.restartAt and not by status.restartedAt: get rollout crashes for a rollout whose restart is asked for and not yet done. | none | none; now `TestWhenARolloutWasRestarted`, written after this run | none |
| `plg-35-stable-image-tagged-canary` | get rollout tags the image of the stable ReplicaSet as canary under Images. | `TestExperimentRollout`, `TestGetAbortedRollout`, `TestGetBlueGreenRollout` and 5 more | `TestBlueGreenRolloutInfo`, `TestCanaryRolloutInfo`, `TestExperimentAnalysisRolloutInfo` and 2 more | `TestPluginBinaryShowsARollout`, `TestPluginViewOfARolloutFollowsIt` |
| `plg-36-usage-goes-to-standard-output` | The usage text of a command that is called wrongly goes to standard output, not to standard error. | none | `TestAbortCmdUsage`, `TestCmdArgoRolloutsCmdUsage`, `TestGetExperimentUsage` and 16 more | none |
| `plg-37-namespace-lookup-crashes-on-success` | Every command that needs the namespace crashes when the namespace can be read, and goes on with an empty one when it cannot. | `TestAbortCmd`, `TestAbortCmdError`, `TestAnalysisRunNameCompletionFuncNoArgs` and 84 more | `TestNamespaceOfTheOptions`, `TestOptionsPanicWithoutAUsableKubeconfig` | `TestPluginBinaryListWatchPrintsARolloutThatChanges`, `TestPluginBinaryShowsARollout`, `TestPluginBinaryShowsWhatIsUnderARolloutAndAnExperiment` and 13 more |
| `plg-38-experiment-completion-offers-rollouts` | Shell completion of an experiment name offers the names of the Rollouts. | `TestExperimentNameCompletionFuncNoArgs` | none | `TestPluginNameCompletion` |
| `plg-40-missing-rollout-is-no-error` | get rollout and status for a rollout that does not exist do not say that it is not found: without a watch they crash, and with one they wait for ever and show nothing. | `TestRolloutNotFound`, `TestStatusRolloutNotFound`, `TestWatchRolloutNotFound` and 1 more | none | `TestPluginBinaryShowsARollout`, `TestPluginViewOfARolloutFollowsIt` |
