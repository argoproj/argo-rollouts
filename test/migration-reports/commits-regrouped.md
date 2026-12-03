# The commits of this branch before and after they were put into groups

On 2026-11-30 the 383 commits of this branch were put together into 67, so
that the DCO check can read the pull request: it gives up on one of more than
250 commits. Each group is a run of commits that followed one another, put
together by date and by what they are about. Nothing in the files changed:
every new commit has the tree of the last commit of its group, so each is a
state the branch had, and the last one has the tree of `5121c976`, the head
before. Commits that delete tests and nothing else stay on their own, and so
does the merge of upstream master. The message of a group has the messages
of its commits in full, each under the hash it had.

The pages under this directory, the fix plans, the commit messages and the
workflow runs on the fork name commits by the hash they had before. This
table gives the commit each is in now, oldest first. For a hash from before
the sign-off, `commits-before-sign-off.md` gives the hash it had after it,
which is the one in the first column here.

| Before | Now | Commit |
|---|---|---|
| `401ab578` | `8ac30cd3` | test: add testmigration tool and e2e baseline |
| `17d7cfdf` | `8ac30cd3` | test(e2e): make the event watcher safe for concurrent use |
| `5b595e7f` | `8ac30cd3` | test(e2e): apply E2E_KLOG_LEVEL once per process |
| `623195e5` | `8ac30cd3` | test(e2e): drop t.Parallel from a testify suite method |
| `3d0ea598` | `8ac30cd3` | test(e2e): add a per-test harness for parallel e2e tests |
| `e676b0f4` | `8ac30cd3` | test: add a codemod that converts a testify suite to plain tests |
| `e3452223` | `8ac30cd3` | test(e2e): drop t.Parallel from TestCanarySetCanaryScale |
| `0c547919` | `8ac30cd3` | ci(e2e): make the e2e job configurable for manual dispatch |
| `afae55ee` | `799e2b2c` | test(e2e): keep an object's own namespace when applying it |
| `1f84c997` | `799e2b2c` | test(e2e): add seeded controller bugs |
| `71ef3ea7` | `799e2b2c` | test(e2e): convert the Canary suite to plain parallel tests |
| `ffa2f748` | `799e2b2c` | test: record which Canary tests catch each seeded bug |
| `bda97ffc` | `799e2b2c` | fix(test): commit the two testmigration files .gitignore was hiding |
| `1aa828a8` | `799e2b2c` | test(e2e): keep a failed test's dump in that test's output |
| `3cbfa511` | `799e2b2c` | test(e2e): add waits for a canary weight and a service selector |
| `31a454cf` | `799e2b2c` | test(e2e): wait for the canary weight instead of sleeping two seconds |
| `0e1ccf92` | `799e2b2c` | test(e2e): wait for the canary service selector after an abort |
| `b27c44ac` | `799e2b2c` | test(e2e): hold the update in the max-surge scaling test |
| `c09f79b3` | `799e2b2c` | test(e2e): take back the selector wait in TestCanaryScaleDownOnAbort |
| `731e7722` | `799e2b2c` | test(e2e): keep the two-second hold after the canary weight wait |
| `651040a8` | `799e2b2c` | test: add the behaviour review of the Canary test changes |
| `a31991d2` | `fd3e88cd` | test: make junitdiff check tests that were added |
| `dd530d43` | `fd3e88cd` | test(e2e): add fixtures.KnownFailure |
| `99a3b76f` | `fd3e88cd` | test(e2e): add a disabled test for the canary Service flap after an abort |
| `8ba51de4` | `fd3e88cd` | docs: add a fix plan for the canary Service flap after an abort |
| `3b61af9b` | `fd3e88cd` | test: let the codemod convert suites that have helpers |
| `90bda391` | `fd3e88cd` | docs: fix the command that runs the disabled flap test |
| `437f97fa` | `fd3e88cd` | test: convert suites across files without reformatting them |
| `875b8f74` | `4207d80e` | test(e2e): convert the Functional suite to plain test functions |
| `77f40569` | `4207d80e` | test(e2e): pass the namespace to the direct kubectl wait calls |
| `fb88e7df` | `4207d80e` | test(e2e): convert the Analysis suite to plain test functions |
| `dc169d97` | `4207d80e` | test(e2e): add DeleteResources to the suite and to the per-test harness |
| `d61ba683` | `4207d80e` | test(e2e): call DeleteResources in the Istio tests |
| `3a51d98d` | `4207d80e` | test(e2e): convert the BlueGreen suite to plain test functions |
| `fe0aadf1` | `4207d80e` | test(e2e): convert the AWS suite to plain test functions |
| `0103022f` | `4207d80e` | test(e2e): convert the Istio suite to plain test functions |
| `12ef0262` | `4207d80e` | test(e2e): convert the Experiment suite to plain test functions |
| `6821a0f0` | `4207d80e` | test(e2e): convert the Duration suite to plain test functions |
| `2ebfaf7f` | `4207d80e` | test(e2e): convert the APISIX suite to plain test functions |
| `1da3cfdb` | `4207d80e` | test(e2e): convert the Rollback suite to plain test functions |
| `b5dde02c` | `4207d80e` | test(e2e): convert the HeaderRouting suite to plain test functions |
| `9551de7c` | `4207d80e` | test(e2e): convert the MirrorRoute suite to plain test functions |
| `7a386039` | `4207d80e` | test(e2e): convert the StepPlugin suite to plain test functions |
| `9a4dd633` | `4207d80e` | test(e2e): convert the SMI suite to plain test functions |
| `772a3422` | `4207d80e` | test(e2e): convert the SMIIngress suite to plain test functions |
| `764f0534` | `4207d80e` | test(e2e): convert the AppMesh suite to plain test functions |
| `daa07a3a` | `4207d80e` | test(e2e): drop the hard-coded namespace from an APISIX manifest |
| `e9024a84` | `4207d80e` | test(e2e): list the skipped tests by their new names |
| `d510d7a4` | `4207d80e` | ci: let a manual e2e run use the tests of an earlier commit |
| `9a3e5ef9` | `5e165d84` | test(e2e): add 15 seeded bugs for the suites the first 20 do not reach |
| `4efac810` | `5e165d84` | test(e2e): read the APISIX set-header route from the test's namespace |
| `9ed66c6c` | `5e165d84` | test(e2e): separate revisions 1 and 2 by a second in the superseded-rollback test |
| `554797df` | `5e165d84` | docs: add a fix plan for Experiments losing their Service names |
| `a8a7c862` | `5e165d84` | test(e2e): wait for an AnalysisRun to exist before waiting for its phase |
| `86e135be` | `5e165d84` | test(e2e): let the step-plugin tests run in CI |
| `933851d8` | `5e165d84` | ci: check for unlisted skips and for lost or changed e2e tests |
| `82c9b8f2` | `5e165d84` | test(e2e): remove E2ESuite |
| `75ef52c0` | `5e165d84` | test(e2e): add 12 seeded bugs for tests none caught, and narrow one |
| `e2a2d2c2` | `d1c5140c` | ci: do not keep the previous run's JUnit file for a run that was cut short |
| `8d6c5156` | `d1c5140c` | test(e2e): turn a panic in a test callback into a failure of that test |
| `a1d08015` | `d1c5140c` | docs: add a fix plan for the controller crash on a DestinationRule sync error |
| `2aae740c` | `d1c5140c` | test(e2e): wait for the pre-promotion AnalysisRun in one test only |
| `7a67c284` | `d1c5140c` | test(e2e): fail TestControllerMetrics without a panic when the endpoint is down |
| `836131c6` | `d1c5140c` | test: add a disabled unit test for the worker crash without a metrics server |
| `2a6a2adb` | `d1c5140c` | test(e2e): make the App Mesh test's Mesh select the test's namespace |
| `60fdf562` | `d1c5140c` | test: add the independent review of the suite conversion, with its resolution |
| `1a50b368` | `d1c5140c` | docs: describe how the e2e tests run now |
| `91bec316` | `d1c5140c` | test: make bodydiff report options on a test's constructor line |
| `40989146` | `d1c5140c` | test(e2e): run the four DestinationRule tests one at a time |
| `8b455f4a` | `d1c5140c` | test(e2e): expect the step-plugin tests to run |
| `e312532c` | `ed469f1c` | test: add the seeded-bug results of all the unconverted suites |
| `a1fa6e21` | `ed469f1c` | ci: run the e2e tests eight at a time by default |
| `a5b64f75` | `ed469f1c` | ci: update the example in the e2e_test_options description |
| `6145b79d` | `ed469f1c` | test: record the seeded-bug comparison of the converted tests |
| `03369799` | `ed469f1c` | ci: shuffle the order of the e2e tests |
| `a7d575e5` | `da8eef0c` | fix(controller): do not crash when a DestinationRule sync fails |
| `7411d474` | `da8eef0c` | fix(experiments): keep the Service name in the status on a stale reconcile |
| `08eef2ce` | `da8eef0c` | test(e2e): run the DestinationRule tests in parallel again |
| `0a3c7c43` | `da8eef0c` | test(e2e): let TestMain say where manifests are read from |
| `0686f88c` | `bd5736b7` | refactor(controller): build the manager from an Options value |
| `323920ef` | `bd5736b7` | test(e2e): let the test binary run the controller itself |
| `548fb26b` | `bd5736b7` | ci(e2e): option to run the e2e tests with the controller in the test binary |
| `7c16d501` | `bd5736b7` | ci(e2e): put the coverage directory flag after the package |
| `14b7e6a9` | `bd5736b7` | docs(test): fix plan for a rollout that idles after an error back-off |
| `ab442068` | `bd5736b7` | test(migration): let killmatrix accept a difference that has a recorded reason |
| `4be6b899` | `bd5736b7` | test(e2e): the two ALB experiment tests are no longer flaky |
| `b2372a94` | `bd5736b7` | ci(e2e): rerun a failed test twice instead of five times |
| `020dd05a` | `bd5736b7` | test(e2e): record the in-process controller's API writes and let a test fail its calls |
| `36b61dc1` | `bd5736b7` | test(e2e): three tests that reach into the controller |
| `9198ca45` | `bd5736b7` | ci(e2e): run the controller inside the test binary by default |
| `388c4917` | `b3700a71` | test(e2e): make the disabled scale-down test fail for the right reason |
| `987d60e9` | `b3700a71` | docs(test): the reworked scale-down test fails with the defect in place |
| `0dd9b2ba` | `b3700a71` | docs(test): results of Phase 3 so far |
| `da3a2653` | `b3700a71` | fix(e2e): make a controller panic fail the run with reruns on, and other review fixes |
| `bda7d76a` | `b3700a71` | docs(test): independent review of Phase 3, with what was done about each finding |
| `1999443f` | `b3700a71` | docs(test): the seeded bugs with the controller inside the test binary |
| `bca11780` | `b3700a71` | docs(test): the review fixes passed CI on the default configuration |
| `8405c885` | `086a0d9d` | fix(rollout): retry a failed scale-down of the workloadRef Deployment with blue-green |
| `9af048be` | `086a0d9d` | fix(controller): sync again shortly after a streak of failed syncs ends |
| `7ab2522b` | `086a0d9d` | fix(rollout): do not point the canary Service back at the canary after an abort |
| `43ae41cc` | `086a0d9d` | fix(rollout): recognise a rollback between ReplicaSets created in the same second |
| `d2a21250` | `086a0d9d` | test(e2e): regenerate seeded bug 09 for the restructured abort branch |
| `e4d2f8ea` | `d97582bf` | test(migration): per-test coverage, coverage gaps and a ledger check for Phase 4 |
| `0f407ae1` | `d97582bf` | docs(test): survey of the 63 unit tests of the experiments package |
| `ce2d8627` | `d97582bf` | test(experiments): unit tests of the package's decisions, without a clientset |
| `9d4f2d88` | `d97582bf` | test(e2e): scenarios for the Experiment controller on its own |
| `3ba527f9` | `d97582bf` | test: ledger of what becomes of the 63 unit tests of the experiments package |
| `8b41fa02` | `d97582bf` | test(e2e): validation of the four controller fixes; one test waits for what it asserts |
| `13932d42` | `f1ffbd6a` | fix(experiments): no panic when the read before a scale-up fails; two more defects written up |
| `8915edc9` | `f1ffbd6a` | test(e2e): forty seeded bugs for the Experiment controller |
| `f9287a2e` | `f1ffbd6a` | test(e2e): act on the independent review of the Experiment replacements; two more findings |
| `ad29e221` | `f1ffbd6a` | test(e2e): the rollout wait looks at the rollout whenever its watch goes silent |
| `5590a3eb` | `f1ffbd6a` | docs(test): evidence for replacing the unit tests of the experiments package |
| `20bb558d` | `f1ffbd6a` | docs(test): the last seeded-bug job of the experiments sample |
| `b6b02a58` | `f1ffbd6a` | docs(test): the full run after the corrected wait |
| `8621ac39` | `f1ffbd6a` | docs(test): say exactly which runs had the wait timeouts |
| `0d501143` | `862d9d0e` | docs(test): survey of the 70 unit tests of the analysis package |
| `60499e98` | `862d9d0e` | test(analysis): unit tests without a fake clientset |
| `b8257a1a` | `862d9d0e` | test(e2e): cluster tests of the analysis controller on its own |
| `7860aedd` | `862d9d0e` | docs(test): ledger rows for analysis/ and plans for six defects of the analysis controller |
| `370f14ad` | `862d9d0e` | test(e2e): twenty seeded bugs for the analysis controller |
| `5d1c14e3` | `862d9d0e` | docs(test): what the unit tests of analysis/ execute and the e2e tests do not, now |
| `14a6880b` | `862d9d0e` | docs(test): survey of the unit tests of service/, ingress/ and controller/ |
| `9018b005` | `862d9d0e` | test(analysis): the four sync-handler tests without a fake clientset too |
| `40f83445` | `862d9d0e` | test(e2e): what the review of the analysis controller tests found |
| `fd9d00b8` | `862d9d0e` | test(e2e): ten more seeded bugs for the analysis controller, from the review |
| `8e9843bf` | `862d9d0e` | docs(test): the independent review of the analysis test changes, with what was done |
| `0e2b87d6` | `989ca1f5` | test(service): unit tests without a fake clientset, and tests of the service controller on a cluster |
| `e8752209` | `989ca1f5` | test(e2e): seeded bug 35 against the service controller as it is now |
| `b8ad3df1` | `989ca1f5` | test(e2e): twelve seeded bugs for the service controller |
| `a8c4129c` | `989ca1f5` | test(ingress): unit tests without a fake clientset |
| `f68664fc` | `989ca1f5` | test(e2e): cluster tests of the ingress controller |
| `8e15f696` | `989ca1f5` | test(e2e): the service controller tests read the live Rollout |
| `051c9f91` | `989ca1f5` | test(e2e): twelve seeded bugs for the ingress controller |
| `36581041` | `989ca1f5` | test(e2e): the ingress tests assert what was applied, not what was read later |
| `5fa03408` | `989ca1f5` | docs(test): plan for a deleted canary Ingress that is not made again |
| `d92671ec` | `989ca1f5` | docs(test): the analysis package: seeded bugs before and after, coverage, results |
| `ae296141` | `989ca1f5` | docs(test): plans for three defects of the service and ingress controllers |
| `76b1535f` | `989ca1f5` | docs(test): seeded bugs for the service and ingress controllers, before and after |
| `12e2d6af` | `989ca1f5` | docs(test): results pages for the service and ingress packages |
| `0167fe69` | `989ca1f5` | test(service,ingress): act on the independent review of the two packages |
| `def41ed5` | `989ca1f5` | test(ingress): the review's mutants as seeded bugs; the test store refuses what an API server refuses |
| `1076fc9f` | `989ca1f5` | docs(test): the failed Rollout read, shown on the Service of another controller's Rollout |
| `55aee2ed` | `ea2e62bd` | test(controller): the tests of the Manager without a fake clientset |
| `e44c825e` | `ea2e62bd` | test(controller/metrics): listers over stores in memory instead of a fake clientset |
| `a0def3aa` | `ea2e62bd` | test: seeded bugs for the Manager and the metrics server |
| `275e1cda` | `ea2e62bd` | test(controller): the Istio informers are started only for a cluster with Istio |
| `9486e7f4` | `ea2e62bd` | docs(test): the review of the service and ingress packages, with what was done about it |
| `ed0a2cde` | `ea2e62bd` | docs(test): the controller package: seeded bugs before and after, and results |
| `18e9ad75` | `ea2e62bd` | test(controller): act on the independent review of the package |
| `f9a54894` | `ea2e62bd` | docs(test): the review of the controller package, with what was done about it |
| `638c37ec` | `6d7e2608` | test(experiments): delete the fake-clientset tests |
| `f3285b5b` | `d83485a1` | test(controller): drop four tests that asserted nothing, and the two constructors only they called |
| `08cd38b4` | `e8e0759b` | fix(analysis): keep the values of Secrets out of the status of an AnalysisRun |
| `60c5d6e4` | `e8e0759b` | fix(analysis): delete an AnalysisRun when its time to live is up |
| `891df42c` | `e8e0759b` | fix(analysis): a refused AnalysisRun has a completion time, and expires |
| `84553c23` | `e8e0759b` | test: name the unit tests of the three analysis fixes on their ledger rows |
| `e5cf012b` | `e8e0759b` | fix(analysis): the wildcard * of dryRun and measurementRetention rules names every metric |
| `9432b8ee` | `e8e0759b` | fix(analysis): a metric that misses its consecutiveSuccessLimit is counted as what it is |
| `58d22d74` | `e8e0759b` | fix(analysis): a failed read of a Secret does not end the AnalysisRun |
| `0d2e5889` | `2f665680` | fix(service): a failed read of the Rollout does not strip its Service; a Service without the hash is repaired |
| `9632f3ab` | `2f665680` | fix(ingress): a deleted canary Ingress is made again; the ALB Ingress of another controller's Rollout is left alone |
| `f7ac4c94` | `2f665680` | fix(experiments): a ReplicaSet whose scaling failed is scaled again |
| `66da1e16` | `2f665680` | fix(experiments): a ReplicaSet name that is taken ends the Experiment instead of looping |
| `f64169a8` | `2f665680` | fix(experiments): an Experiment follows its AnalysisRuns after it has told them to terminate |
| `4c20539b` | `bfd494e7` | docs(test): three surveys of the unit tests of rollout/ |
| `d2a35866` | `bfd494e7` | test(rollout): the Experiment of an experiment step, field by field, without a cluster |
| `87075571` | `bfd494e7` | test(rollout): the AnalysisRun of a Rollout and two decisions about runs, without a cluster |
| `b819ec88` | `bfd494e7` | test(rollout): the pause step of a canary and when a step is done, without a cluster |
| `d346cec6` | `bfd494e7` | docs(test): the runs that validate the thirteen controller fixes |
| `492fb7ff` | `bfd494e7` | test(rollout): the pause of a blue-green Rollout before promotion, without a cluster |
| `0754d4f4` | `e3ca1cd6` | refactor(rollout): decide about an analysis run apart from acting on it, and test the decisions |
| `2ac7d50e` | `e3ca1cd6` | refactor(rollout): decide about the Experiments of a canary apart from acting on them, and test the decisions |
| `a8949894` | `e3ca1cd6` | test(rollout): what makes a Rollout invalid by its analysis templates, without a cluster |
| `044a0c2c` | `e3ca1cd6` | test(rollout): the bookkeeping of a rollout's duration, without a cluster |
| `bde9ad65` | `e3ca1cd6` | refactor(rollout): decide which conditions a pause changes apart from writing them, and test the decision |
| `174f4755` | `e3ca1cd6` | test(e2e): two tests no longer depend on how fast pods start |
| `683bda70` | `e3ca1cd6` | refactor(rollout): decide about a Rollout's Services apart from patching them, and test the decisions |
| `f304b516` | `e3ca1cd6` | refactor(rollout): decide what to do with the new ReplicaSet after an abort apart from doing it, and test the decision |
| `4114e9c6` | `e3ca1cd6` | test(rollout): when a Rollout that makes no progress is looked at again, without a cluster |
| `12ea1869` | `e3ca1cd6` | refactor(rollout): decide which old ReplicaSets go and whether the replicas changed apart from acting, and test both |
| `cebfb4b1` | `e3ca1cd6` | docs(test): the full runs since the thirteen fixes, and the two tests that were hardened |
| `5e513d8f` | `1f7f8ca5` | test(rollout): whether a ReplicaSet is still referenced, on listers over stores in memory |
| `36ee652c` | `1f7f8ca5` | refactor(rollout): decide which pods a restart evicts apart from evicting them, and test the decision |
| `9eefea1e` | `1f7f8ca5` | refactor(rollout): check a workloadRef and apply the workload apart from reading it, and test both |
| `b8a55483` | `1f7f8ca5` | refactor(rollout): decide what the scale-down delay means for an old ReplicaSet apart from writing it, and test the decision |
| `7c31be3a` | `1f7f8ca5` | refactor(rollout): decide what happens to the old ReplicaSets of a canary apart from scaling them, and test the decision |
| `b719b365` | `1f7f8ca5` | refactor(rollout): set the scale status of a blue-green Rollout in a function of its own, and test it |
| `cce07c0b` | `7682ac51` | fix(experiments): a ReplicaSet name that was freed between two calls is not an error of the template |
| `b5306474` | `a3d199b9` | refactor(rollout): build the new ReplicaSet apart from creating it, and test what is built |
| `eff7e385` | `a3d199b9` | test(rollout): the Services and Ingresses a Rollout names, on a lister over a store and a map |
| `601dafe8` | `a3d199b9` | test(utils/rollout): tables for the two checks of a rollback to stable; the cluster runs of the corrections |
| `60a755f6` | `a3d199b9` | test(utils/replicaset): replica counts with a maxTrafficWeight other than 100 |
| `98533dee` | `a3d199b9` | refactor(rollout): work out the status of a pass apart from saving it, and test the canary status |
| `429f8d30` | `a3d199b9` | test(rollout): the status a pass over a blue-green Rollout works out |
| `a067c30d` | `a3d199b9` | refactor(rollout): decide whether an ALB canary needs its target group verified apart from verifying it; equivalent templates |
| `0f202b76` | `a3d199b9` | refactor(rollout): decide the size of a migrated Deployment apart from scaling it, and test the decision |
| `2a602831` | `a3d199b9` | refactor(rollout): decide which ephemeral metadata goes on which ReplicaSet apart from putting it there, and test the decision |
| `7e8ffcf3` | `920e4a7e` | test(e2e): four tests that needed a second attempt no longer depend on timing |
| `323e451f` | `8c95186e` | test(rollout): the step-plugin tests keep their events in a list |
| `325cbbc9` | `8c95186e` | test(rollout): a pass starts from a copy of the status it carries over |
| `68b9b3c7` | `8c95186e` | test(rollout): three tests that would otherwise have been dropped stay, without fakes |
| `bcde8688` | `8c95186e` | test(rollout): what the sync handler decides before it asks the cluster |
| `1abbd95c` | `ca85ea94` | test(e2e): cluster scenarios for a canary or blue-green Rollout that waits |
| `6a35ce6e` | `ca85ea94` | test(e2e): list the new scenarios that skip, and where |
| `31548973` | `ca85ea94` | test(e2e): TestRolloutAbortRetryPromote waits for the ReplicaSet to have caught up |
| `4ddcb09d` | `ca85ea94` | test(e2e): cluster scenarios for the rollout controller, from the survey of controller_test.go and the rest |
| `f942b794` | `ca85ea94` | test(e2e): the sweep releases Rollouts that a test holds; list the new scenarios that skip |
| `524bcc35` | `ca85ea94` | test(e2e): cluster scenarios for the AnalysisRuns and Experiments of a Rollout |
| `be20fc88` | `ca85ea94` | test(e2e): list the analysis and experiment scenarios that skip |
| `c2579c66` | `ca85ea94` | chore: four findings of the linter in code of this branch |
| `b605e5ac` | `ca85ea94` | chore(test): the import grouping the linter wants in test/fixtures/shared.go |
| `9816d4e0` | `3a5c0f7b` | test(e2e): first cluster results of the rollout scenarios; a fix plan for the defect one of them shows |
| `5fe367a5` | `3a5c0f7b` | test(e2e): a fault can let the first calls through; the take-back scenario uses it |
| `164f67d1` | `3a5c0f7b` | docs(test): a fix plan for an analysis without templates, which holds the Rollout |
| `9c81533b` | `3a5c0f7b` | test(e2e): the duration metric is counted when the status is written, and once |
| `a6e3d592` | `3a5c0f7b` | test(rollout): a ledger row for each of the 282 tests of the package |
| `cd80c9ad` | `3a5c0f7b` | test(e2e): a probe: a Rollout paused for an inconclusive Experiment starts no other |
| `25d7c5c9` | `3a5c0f7b` | test(rollout): two things the seeded bugs showed in the unit tests that remain |
| `a1789a17` | `3a5c0f7b` | test(e2e): a probe: the next blue-green version waits for its own promotion |
| `9ab5e4cb` | `3a5c0f7b` | docs(test): a fix plan: a Rollout paused for an inconclusive Experiment starts new ones without end |
| `7f297832` | `3a5c0f7b` | test(e2e): a probe: an abort delay of an hour holds the canary |
| `b025f747` | `3a5c0f7b` | ci(test): the unit tests that stay under rollout/ keep the bodies they had |
| `fb482e6b` | `3a5c0f7b` | docs(test): a fix plan: the next blue-green version is promoted without anyone asking |
| `d92a48bb` | `3a5c0f7b` | docs(test): a fix plan: an abort delay longer than the resync period holds nothing |
| `de17e25d` | `7790d5cd` | test(rollout): first answers to the review: target groups, two conditions, ping and pong |
| `d4d40fef` | `7790d5cd` | test(rollout): unit tests for what the review found asserted by the old tests alone |
| `c3a004d4` | `7790d5cd` | test(e2e): cluster tests for what the review found asserted by the old tests alone |
| `6aebc285` | `7790d5cd` | docs(test): the three reviews of the rollout tests, and the ledger after them |
| `3d062df0` | `7790d5cd` | test(e2e): 43 seeded bugs for the rollout controller |
| `1fbc728f` | `7790d5cd` | test(rollout): three of the review's open points are settled |
| `45fed7aa` | `986f352a` | test(e2e): a probe: AnalysisTemplates that refer to each other |
| `0bf71a71` | `986f352a` | docs(test): a fix plan: AnalysisTemplates that refer to each other end the controller |
| `d2c5fd2a` | `986f352a` | test(e2e): scaling a blue-green Rollout that waits ends no sync in an error |
| `4c50b166` | `986f352a` | test(e2e): the cache-miss Experiment test writes the run's result again if it was overwritten |
| `33dd1583` | `986f352a` | test(e2e): a write conflict is not a failed sync, and the sweep before a run lists each kind once |
| `cfb0eea7` | `bdec91b0` | fix(experiments): a run the Experiment has stopped does not decide how it ends, unless one is required |
| `fea6b5e8` | `24a8b1a4` | docs(test): the evidence for the rollout package, and what the last runs showed |
| `d99eadbb` | `c9098243` | test(rollout): delete the tests that ran the controller on fake clientsets |
| `b8fb842f` | `4d8125d2` | docs(test): the full run after the deletion |
| `29c30c96` | `4d8125d2` | docs(test): the hash of each commit before and after the sign-off |
| `e95ede02` | `39eff29a` | test(trafficrouting): the weights of an Istio VirtualService, as a table without a client |
| `e12f3a6d` | `39eff29a` | test(trafficrouting): when the hashes of an Istio DestinationRule wait for the ReplicaSets |
| `1f3cdab8` | `39eff29a` | refactor(trafficrouting): the DestinationRule a Rollout wants, as a function of values |
| `26fae66b` | `39eff29a` | docs(test): surveys of the tests the fifth step of the migration is about |
| `0c2e1a81` | `39eff29a` | refactor(trafficrouting): what Istio header, mirror and managed routes become, as functions of values |
| `5aa1d566` | `e8695f3c` | test(e2e): component tests on a cluster, and the Istio router as the first |
| `8510d69c` | `e8695f3c` | test(e2e): what the controller does with a Rollout's Istio objects beyond its steps |
| `5f2e715e` | `e8695f3c` | test(e2e): the external-controller job skips the Istio update-fault test |
| `99665e50` | `e8695f3c` | test(e2e): the Istio router against an API server that refuses its calls |
| `767136e9` | `e8695f3c` | test: ledger rows for the 85 unit tests of the Istio router |
| `b9383c29` | `e8695f3c` | test: what the first cluster run of the Istio tests showed |
| `b65d2ffa` | `e8695f3c` | test(e2e): two probes for a weight that does not reach the route |
| `bf374005` | `f3f7aa66` | test(e2e): 39 seeded bugs for the Istio traffic router, drawn at random |
| `522198e3` | `f3f7aa66` | docs(test): fix plan for a DestinationRule that is sent again on every reconcile |
| `5fc66f05` | `f3f7aa66` | docs(test): fix plan for weights that are not set next to a header or mirror route |
| `389473c1` | `f3f7aa66` | test(trafficrouting): rows for three sampled mistakes that no unit test caught |
| `1e874d4d` | `f3f7aa66` | test: the 39 seeded bugs of the Istio router, against what goes and what remains |
| `b2ef9e7b` | `f3f7aa66` | test: what the independent review of the Istio router tests asked for |
| `880db296` | `f3f7aa66` | test(e2e): a call the controller made is waited for, not asserted the moment its effect shows |
| `1d464361` | `f3f7aa66` | docs(test): the independent review of the Istio router tests, and what is left uncovered |
| `aaed1097` | `f3f7aa66` | docs(test): what changed for the Istio router's tests, and what shows nothing was lost |
| `a1bcf6a4` | `b453e2c0` | test(trafficrouting): delete the Istio router's unit tests that ran on a fake client |
| `701d02f7` | `438d6d8e` | test(trafficrouting): what the ALB and nginx routers answer without an Ingress |
| `f12856cb` | `438d6d8e` | refactor(trafficrouting): the patch that sets a weight on an ALB Ingress, as a function of values |
| `d700f62b` | `438d6d8e` | refactor(trafficrouting): the patch of a header route on an ALB Ingress, as a function of values |
| `77b8f004` | `438d6d8e` | test(trafficrouting): the canary Ingress an nginx Rollout wants, as a table of whole objects |
| `d8ffef32` | `438d6d8e` | refactor(trafficrouting): the patch for an existing nginx canary Ingress, as a function of values |
| `ca510ff3` | `438d6d8e` | refactor(trafficrouting): the patch that takes the managed routes out of an ALB Ingress, as a function of values |
| `cfa61ee9` | `438d6d8e` | refactor(trafficrouting): when the ALB router verifies weights, as a function of values |
| `bb4ebca9` | `438d6d8e` | refactor(trafficrouting): the weights of one ALB Ingress at AWS, and the verdict, as functions of values |
| `cc7d2b0a` | `438d6d8e` | refactor(trafficrouting): the ALB router can be given its AWS client |
| `aa987788` | `434bfc57` | test(e2e): the ALB router as a component test, against real Ingresses |
| `94bb10d2` | `434bfc57` | test(e2e): the nginx router as a component test, against real Ingresses |
| `22e647c8` | `434bfc57` | test(e2e): what the controller does with a Rollout's ALB and nginx Ingresses beyond calling its routers |
| `3d473310` | `434bfc57` | test: ledger rows and skip lists for the ALB and nginx routers; the panic guard in their component tests |
| `be856359` | `434bfc57` | docs(test): fix plans for three defects of the ALB and nginx routers |
| `00024fef` | `434bfc57` | test(e2e): 40 seeded bugs for the ALB and nginx routers |
| `4d417720` | `434bfc57` | test(e2e): the ALB and nginx router tests say which writes their router sent |
| `7eee1543` | `4591ddcb` | test(rollout): what a pass asks of its traffic router, as a table without a clientset |
| `d7a01273` | `4591ddcb` | test(rollout): the weights the traffic stage works out, as tables of values |
| `98b86e58` | `4591ddcb` | refactor(rollout): the switch of an aborted canary's Service, as a decision and a write |
| `65f9823a` | `4591ddcb` | refactor(rollout): which traffic routers a Rollout gets, as a list worked out from its spec |
| `48b0a6a3` | `4591ddcb` | refactor(rollout): the two reads of the target group verification, as functions the controller is built with |
| `69cbc36f` | `4591ddcb` | refactor(rollout): what the first two canary stages make of their revision sync, as functions of its result |
| `fe0204f7` | `4591ddcb` | refactor(rollout): the App Mesh objects a Rollout refers to, as a function of the Rollout and a reader |
| `b47ba327` | `4591ddcb` | test: ledger rows for the 35 tests of rollout/ that stood on the fixture |
| `62bee615` | `4591ddcb` | test(e2e): 20 seeded bugs for the traffic stage of the rollout controller |
| `8e8f8545` | `1c39aa83` | test: the three blocks of the ALB and nginx routers that nothing ran once the old tests go |
| `dc8761b1` | `1c39aa83` | test(e2e): the ALB router returns an error of AWS and stops asking |
| `50285bbe` | `1c39aa83` | test: what the independent review of the ALB and nginx router tests found missing |
| `f6dd0409` | `1c39aa83` | test(e2e): the two retry scenarios of the Ingress routers show the sync that failed |
| `6e78de05` | `1c39aa83` | test(e2e): an unreadable ALB Ingress is an error for a header route and for the removal |
| `98b9be0d` | `1c39aa83` | docs(test): the ALB and nginx routers: seeded bugs and the independent review |
| `419829d5` | `1c39aa83` | docs(test): seeded bugs for the last fixture tests of rollout/ |
| `2034a3fd` | `1c39aa83` | test(rollout): three things the review of the last fixture tests found asserted nowhere |
| `eca8c107` | `1c39aa83` | docs(test): results for the ALB and nginx routers |
| `86ad85fc` | `8fab1fd0` | test(trafficrouting): delete the unit tests of the ALB and nginx routers that ran on a fake clientset |
| `98386309` | `9af76801` | test: the rest of what the review of the last fixture tests found |
| `2bd7390a` | `9af76801` | docs(test): the independent review of the last fixture tests of rollout/ |
| `4dddfd3c` | `4cae95e3` | test(trafficrouting): four SMI tests no longer build a fake client they never called |
| `d0ba7068` | `4cae95e3` | refactor(trafficrouting): the TrafficSplit a Rollout wants, as a function of values |
| `fe47b17e` | `4cae95e3` | refactor(trafficrouting): the patch of an existing TrafficSplit, as a function of values |
| `dd6d4bb8` | `4cae95e3` | test(e2e): the SMI router against real TrafficSplits |
| `37dc2a10` | `bae55f9b` | test(trafficrouting): two App Mesh tests no longer build a fake client they never called |
| `8d4c6897` | `bae55f9b` | refactor(trafficrouting): the virtual router of an App Mesh virtual service, as a function of values |
| `15fb4674` | `bae55f9b` | refactor(trafficrouting): the App Mesh virtual router after a weight change, as a function of values |
| `4e03fbf8` | `bae55f9b` | refactor(trafficrouting): the hashes of the App Mesh virtual nodes, as functions of values |
| `618fe164` | `bae55f9b` | test(e2e): the App Mesh router against real virtual routers and virtual nodes |
| `5696e47a` | `0f2e20b4` | test(trafficrouting): two Ambassador tests no longer build a mock client they never called |
| `878b8994` | `0f2e20b4` | test(trafficrouting): the canary mapping of the Ambassador router, as tables without a client |
| `ba4739d6` | `0f2e20b4` | test(e2e): the Ambassador router against real Mappings |
| `5d4d6b6d` | `615ed275` | test(trafficrouting): what the APISIX router does without its client, without a mock of one |
| `d7f90e53` | `615ed275` | test(trafficrouting): the weights of an ApisixRoute, as a table without a client |
| `af255485` | `615ed275` | refactor(trafficrouting): the APISIX header route made from the Rollout's route, as a function of values |
| `a3dcb7b3` | `615ed275` | test(e2e): two helpers of the router tests are named after their router |
| `4192a624` | `615ed275` | test(e2e): the APISIX router against real ApisixRoutes |
| `093c65a6` | `b71ca47b` | test(trafficrouting): six Traefik tests no longer take anything from the mock package |
| `f88701c0` | `b71ca47b` | refactor(trafficrouting): the weights of a TraefikService, as a function of values |
| `9376f137` | `b71ca47b` | test(e2e): the Traefik router against real TraefikServices |
| `de447dd8` | `d8dd2dd7` | test(e2e): the tests of the smaller routers say which writes were sent |
| `313184db` | `d8dd2dd7` | test: ledger rows, body exceptions and the skip list for the smaller traffic routers |
| `99d97d7d` | `d8dd2dd7` | test(e2e): an App Mesh VirtualService that is missing, or whose router is malformed, is InvalidSpec |
| `f7623276` | `d8dd2dd7` | test: the App Mesh lookup of the Rollout controller is asserted on a cluster |
| `7e267c75` | `d8dd2dd7` | test(e2e): an invalid Rollout whose status write fails gets its condition when a write goes through |
| `9d8c4d4d` | `a599b1c2` | test(e2e): the commands of the kubectl plugin that write, against a cluster |
| `93563157` | `a599b1c2` | test(e2e): `create` of the kubectl plugin, against a cluster |
| `ad87307c` | `a599b1c2` | test(e2e): what `get` and `status` of the kubectl plugin stand on, against a cluster |
| `22415aa6` | `a599b1c2` | test(e2e): `list` and the completion of names of the kubectl plugin, against a cluster |
| `fe27aaa2` | `a599b1c2` | test(e2e): a promotion past an inconclusive analysis step, and an undo without a revision |
| `7d18df9c` | `a599b1c2` | test(e2e): a status watch of the plugin that the test had to end is a failure |
| `3928aacb` | `a599b1c2` | test(e2e): commands of the kubectl plugin that make their own clients |
| `34f03d5c` | `a599b1c2` | test(e2e): the three known failures of the kubectl plugin tests are expected skips |
| `36565651` | `e46f0ca8` | docs(migration): results page for the last tests of rollout/ on the fixture |
| `23127d7f` | `41eb1bf4` | test(rollout): delete the last tests that ran on the fake-clientset fixture but one |
| `a4265ff4` | `fc287560` | test(trafficrouting): the SMI router at v1alpha2 and v1alpha3 on a cluster, and the other answers to the review of the small routers |
| `43e97b1d` | `fc287560` | test(e2e): 37 seeded bugs sampled from the SMI, App Mesh, Ambassador, APISIX and Traefik routers |
| `91ca53e5` | `fc287560` | docs(migration): fix plans for three defects of the kubectl plugin that the component tests show |
| `26713982` | `aebb2b5b` | test(cli): the tests of a command's arguments run on options without a client |
| `8e261653` | `aebb2b5b` | refactor(cli): what a promotion sends, as a function of values |
| `217beb9b` | `aebb2b5b` | refactor(cli): when a restart is due and the patch for it, as functions of values |
| `2988b5e5` | `aebb2b5b` | test(cli): which containers `set image` gives the image to, as a table without a client |
| `72271bf4` | `aebb2b5b` | refactor(cli): what `set image` does with the answers to its update, as a function |
| `0252fbef` | `aebb2b5b` | refactor(cli): which revision an undo goes to, as a function that is given the list |
| `ce9e4ab3` | `aebb2b5b` | refactor(cli): what an undo writes, as a function of values |
| `5f753692` | `aebb2b5b` | refactor(cli): the AnalysisRun that `create analysisrun` creates, as a function without a client |
| `1ab6d490` | `95e8f5ff` | test(cli): what `get` prints for a set of objects, as a table without a client |
| `164d63d6` | `95e8f5ff` | test(cli): the loop behind `get --watch`, fed through a channel |
| `e23f884d` | `95e8f5ff` | test(cli): what `list` prints for a list, as tables without a client |
| `38eab604` | `95e8f5ff` | refactor(cli): which lines `list rollouts --watch` prints, as a function of values |
| `027f2a38` | `95e8f5ff` | refactor(cli): the loop of `list rollouts --watch` takes the call that opens a watch as a function |
| `4d8f1141` | `95e8f5ff` | refactor(cli): what `status` prints and returns for a Rollout, as functions of values |
| `4ce2bf1e` | `95e8f5ff` | refactor(cli): what `terminate` says for each name, as a function that is given the call |
| `73041825` | `95e8f5ff` | test(cli): the namespace and the clients of the options, from a kubeconfig file |
| `75390a4a` | `95e8f5ff` | refactor(cli): which names complete what was typed, as one function that is given the list |
| `509aada1` | `95e8f5ff` | test(cli): what `get` prints for an Experiment that has no phase yet |
| `1bccafd5` | `95e8f5ff` | test(cli): a step of the watch-lines table says what it shows, and one more step |
| `9c30f08f` | `470404ce` | test(e2e): the plugin's binary shows a Rollout, and two more cases of promote |
| `673e6ab6` | `470404ce` | test(migration): ledger rows for the 146 unit tests of the kubectl plugin |
| `a4b918eb` | `470404ce` | docs(migration): seeded bugs and the independent review for the five small routers |
| `7e3791be` | `470404ce` | test(e2e): the promote test expects the notice that --skip-all-steps is deprecated |
| `715bc505` | `470404ce` | test(migration): TestClientsets of the plugin's options goes with the others |
| `e0277be9` | `470404ce` | docs: how to give the e2e tests a kubectl plugin binary that is built already |
| `194a86a8` | `470404ce` | docs(migration): results page for the five small traffic routers |
| `41a486e2` | `6b8fd230` | test(trafficrouting): delete the unit tests of the five small routers that ran on a fake or a mock of a client |
| `a4754380` | `b0da603a` | Merge upstream master into the test-migration branch |
| `b0db1af8` | `757336ba` | test(rollout): upstream's new fixture test as a unit test without clients, and the baseline moves to the merged upstream |
| `6a55c8ec` | `757336ba` | test(e2e): seeded bug 42 made again for the code upstream's fix moved |
| `8b9f1f93` | `0ad4fd94` | refactor(cli): what is between the view of a Rollout and the watch of `status`, as a function |
| `8124c071` | `0ad4fd94` | test(e2e): the cases the review of the plugin's tests found missing on a cluster |
| `34f2441e` | `0ad4fd94` | test(migration): rows of the plugin's ledger after the independent review |
| `c26e7eb1` | `0ad4fd94` | test(e2e): 34 seeded bugs sampled from the kubectl plugin |
| `7f1d2433` | `0ad4fd94` | docs(migration): the two independent reviews of the plugin's tests, with what was done about them |
| `5f771aa5` | `0ad4fd94` | test(e2e): the coverage of an e2e run takes in the kubectl plugin |
| `e37b2c12` | `0ad4fd94` | test(e2e): `create -f` puts an object into the namespace its file names |
| `2e6583bd` | `7baaf0a6` | test(plugin): two names are a usage error for `status` |
| `abaddb6f` | `7baaf0a6` | test(plugin): tables for the status of a pod, the health of a ReplicaSet and the restart of a Rollout |
| `843aede7` | `824430f6` | test(e2e): three tests that needed a second attempt in the last two full runs |
| `29b4bb90` | `824430f6` | test(e2e): TestRolloutAbortRetryPromote pauses long enough for its canary pod to come back |
| `eca4c9e0` | `272d2688` | docs(migration): the kubectl plugin's seeded bugs, coverage gap and results |
| `166e62bb` | `be29bfad` | test(plugin): delete the unit tests of the kubectl plugin that ran a command on fake clientsets |
| `398df434` | `4add2ba6` | test(e2e): TestCanaryScaleDownDelay waits for the scale-down it asserts |
| `5121c976` | `4add2ba6` | docs(migration): the full run after the plugin's deletion, and the hardened tests |
