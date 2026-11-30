# The commits of this branch before and after the sign-off

On 2026-11-30 the 240 commits of this branch were committed again, each
with the line `Signed-off-by: Zach Aller <zachaller@users.noreply.github.com>`
and with that name and address as committer, so that the DCO check passes. Nothing else
changed: every commit has the tree, the author, the dates and the message it
had, and the message has the one line more. That gave every commit a new
hash.

The pages under this directory, the fix plans, the commit messages and the
workflow runs on the fork name commits by the hash they had before. This
table gives the hash each has now, oldest first.

| Before | Now | Commit |
|---|---|---|
| `5b3e3d7d` | `401ab578` | test: add testmigration tool and e2e baseline |
| `63047f8c` | `17d7cfdf` | test(e2e): make the event watcher safe for concurrent use |
| `f9221c97` | `5b595e7f` | test(e2e): apply E2E_KLOG_LEVEL once per process |
| `615aa571` | `623195e5` | test(e2e): drop t.Parallel from a testify suite method |
| `2d9ea7e6` | `3d0ea598` | test(e2e): add a per-test harness for parallel e2e tests |
| `8533fcc7` | `e676b0f4` | test: add a codemod that converts a testify suite to plain tests |
| `d7775608` | `e3452223` | test(e2e): drop t.Parallel from TestCanarySetCanaryScale |
| `fc660998` | `0c547919` | ci(e2e): make the e2e job configurable for manual dispatch |
| `4e9d774b` | `afae55ee` | test(e2e): keep an object's own namespace when applying it |
| `c7439574` | `1f84c997` | test(e2e): add seeded controller bugs |
| `c6764a29` | `71ef3ea7` | test(e2e): convert the Canary suite to plain parallel tests |
| `b7ce2096` | `ffa2f748` | test: record which Canary tests catch each seeded bug |
| `89f28336` | `bda97ffc` | fix(test): commit the two testmigration files .gitignore was hiding |
| `ff5c82e9` | `1aa828a8` | test(e2e): keep a failed test's dump in that test's output |
| `5eb61a07` | `3cbfa511` | test(e2e): add waits for a canary weight and a service selector |
| `84537176` | `31a454cf` | test(e2e): wait for the canary weight instead of sleeping two seconds |
| `e9fc1a14` | `0e1ccf92` | test(e2e): wait for the canary service selector after an abort |
| `ceefbd8b` | `b27c44ac` | test(e2e): hold the update in the max-surge scaling test |
| `4c8f2b2b` | `c09f79b3` | test(e2e): take back the selector wait in TestCanaryScaleDownOnAbort |
| `d7dcacc0` | `731e7722` | test(e2e): keep the two-second hold after the canary weight wait |
| `48c00002` | `651040a8` | test: add the behaviour review of the Canary test changes |
| `425ffedb` | `a31991d2` | test: make junitdiff check tests that were added |
| `64cc2df9` | `dd530d43` | test(e2e): add fixtures.KnownFailure |
| `a93bce7e` | `99a3b76f` | test(e2e): add a disabled test for the canary Service flap after an abort |
| `8cd520cf` | `8ba51de4` | docs: add a fix plan for the canary Service flap after an abort |
| `5e8c6a8c` | `3b61af9b` | test: let the codemod convert suites that have helpers |
| `e380b304` | `90bda391` | docs: fix the command that runs the disabled flap test |
| `5a514fbb` | `437f97fa` | test: convert suites across files without reformatting them |
| `2d02c0bd` | `875b8f74` | test(e2e): convert the Functional suite to plain test functions |
| `38ce39dc` | `77f40569` | test(e2e): pass the namespace to the direct kubectl wait calls |
| `e9147cc9` | `fb88e7df` | test(e2e): convert the Analysis suite to plain test functions |
| `d69ed9a9` | `dc169d97` | test(e2e): add DeleteResources to the suite and to the per-test harness |
| `0f3cfefd` | `d61ba683` | test(e2e): call DeleteResources in the Istio tests |
| `608b55e9` | `3a51d98d` | test(e2e): convert the BlueGreen suite to plain test functions |
| `2b0c2b16` | `fe0aadf1` | test(e2e): convert the AWS suite to plain test functions |
| `72d9458c` | `0103022f` | test(e2e): convert the Istio suite to plain test functions |
| `6ebff284` | `12ef0262` | test(e2e): convert the Experiment suite to plain test functions |
| `d744429c` | `6821a0f0` | test(e2e): convert the Duration suite to plain test functions |
| `4703f977` | `2ebfaf7f` | test(e2e): convert the APISIX suite to plain test functions |
| `5cce8665` | `1da3cfdb` | test(e2e): convert the Rollback suite to plain test functions |
| `d6e0fa12` | `b5dde02c` | test(e2e): convert the HeaderRouting suite to plain test functions |
| `dabebcee` | `9551de7c` | test(e2e): convert the MirrorRoute suite to plain test functions |
| `6ec1a0b0` | `7a386039` | test(e2e): convert the StepPlugin suite to plain test functions |
| `8c62e8e2` | `9a4dd633` | test(e2e): convert the SMI suite to plain test functions |
| `e053278d` | `772a3422` | test(e2e): convert the SMIIngress suite to plain test functions |
| `04be1c6c` | `764f0534` | test(e2e): convert the AppMesh suite to plain test functions |
| `4d246949` | `daa07a3a` | test(e2e): drop the hard-coded namespace from an APISIX manifest |
| `cfe5d728` | `e9024a84` | test(e2e): list the skipped tests by their new names |
| `c1bc7937` | `d510d7a4` | ci: let a manual e2e run use the tests of an earlier commit |
| `6a13736d` | `9a3e5ef9` | test(e2e): add 15 seeded bugs for the suites the first 20 do not reach |
| `d33b25f1` | `4efac810` | test(e2e): read the APISIX set-header route from the test's namespace |
| `d712f022` | `9ed66c6c` | test(e2e): separate revisions 1 and 2 by a second in the superseded-rollback test |
| `f7349499` | `554797df` | docs: add a fix plan for Experiments losing their Service names |
| `894598e8` | `a8a7c862` | test(e2e): wait for an AnalysisRun to exist before waiting for its phase |
| `e1c50beb` | `86e135be` | test(e2e): let the step-plugin tests run in CI |
| `112e0484` | `933851d8` | ci: check for unlisted skips and for lost or changed e2e tests |
| `dd7e8cda` | `82c9b8f2` | test(e2e): remove E2ESuite |
| `b6730387` | `75ef52c0` | test(e2e): add 12 seeded bugs for tests none caught, and narrow one |
| `d0b4f2b1` | `e2a2d2c2` | ci: do not keep the previous run's JUnit file for a run that was cut short |
| `fec68710` | `8d6c5156` | test(e2e): turn a panic in a test callback into a failure of that test |
| `73ae1d7a` | `a1d08015` | docs: add a fix plan for the controller crash on a DestinationRule sync error |
| `f34be831` | `2aae740c` | test(e2e): wait for the pre-promotion AnalysisRun in one test only |
| `6e62146c` | `7a67c284` | test(e2e): fail TestControllerMetrics without a panic when the endpoint is down |
| `dae59e20` | `836131c6` | test: add a disabled unit test for the worker crash without a metrics server |
| `07be7c50` | `2a6a2adb` | test(e2e): make the App Mesh test's Mesh select the test's namespace |
| `5acb458b` | `60fdf562` | test: add the independent review of the suite conversion, with its resolution |
| `fdd8ca4e` | `1a50b368` | docs: describe how the e2e tests run now |
| `8ce3dca2` | `91bec316` | test: make bodydiff report options on a test's constructor line |
| `19fd259e` | `40989146` | test(e2e): run the four DestinationRule tests one at a time |
| `cd058e7c` | `8b455f4a` | test(e2e): expect the step-plugin tests to run |
| `652e1404` | `e312532c` | test: add the seeded-bug results of all the unconverted suites |
| `4529c24c` | `a1fa6e21` | ci: run the e2e tests eight at a time by default |
| `30adcc27` | `a5b64f75` | ci: update the example in the e2e_test_options description |
| `03ffcb09` | `6145b79d` | test: record the seeded-bug comparison of the converted tests |
| `505edb33` | `03369799` | ci: shuffle the order of the e2e tests |
| `064b3513` | `a7d575e5` | fix(controller): do not crash when a DestinationRule sync fails |
| `1f6499b7` | `7411d474` | fix(experiments): keep the Service name in the status on a stale reconcile |
| `9f52246a` | `08eef2ce` | test(e2e): run the DestinationRule tests in parallel again |
| `2c2e6c4b` | `0a3c7c43` | test(e2e): let TestMain say where manifests are read from |
| `95a9155d` | `0686f88c` | refactor(controller): build the manager from an Options value |
| `acb3502a` | `323920ef` | test(e2e): let the test binary run the controller itself |
| `0b21b296` | `548fb26b` | ci(e2e): option to run the e2e tests with the controller in the test binary |
| `0cdbaaaa` | `7c16d501` | ci(e2e): put the coverage directory flag after the package |
| `923198b6` | `14b7e6a9` | docs(test): fix plan for a rollout that idles after an error back-off |
| `c018c20d` | `ab442068` | test(migration): let killmatrix accept a difference that has a recorded reason |
| `bf05b3ad` | `4be6b899` | test(e2e): the two ALB experiment tests are no longer flaky |
| `d03c3898` | `b2372a94` | ci(e2e): rerun a failed test twice instead of five times |
| `e153657a` | `020dd05a` | test(e2e): record the in-process controller's API writes and let a test fail its calls |
| `1e198b70` | `36b61dc1` | test(e2e): three tests that reach into the controller |
| `c906827c` | `9198ca45` | ci(e2e): run the controller inside the test binary by default |
| `580ea763` | `388c4917` | test(e2e): make the disabled scale-down test fail for the right reason |
| `79723742` | `987d60e9` | docs(test): the reworked scale-down test fails with the defect in place |
| `8a914e4f` | `0dd9b2ba` | docs(test): results of Phase 3 so far |
| `a2e11b64` | `da3a2653` | fix(e2e): make a controller panic fail the run with reruns on, and other review fixes |
| `2ff774ff` | `bda7d76a` | docs(test): independent review of Phase 3, with what was done about each finding |
| `c4e1698b` | `1999443f` | docs(test): the seeded bugs with the controller inside the test binary |
| `57bb0807` | `bca11780` | docs(test): the review fixes passed CI on the default configuration |
| `1f407117` | `8405c885` | fix(rollout): retry a failed scale-down of the workloadRef Deployment with blue-green |
| `55b012fc` | `9af048be` | fix(controller): sync again shortly after a streak of failed syncs ends |
| `75b978be` | `7ab2522b` | fix(rollout): do not point the canary Service back at the canary after an abort |
| `561fef76` | `43ae41cc` | fix(rollout): recognise a rollback between ReplicaSets created in the same second |
| `c55ff419` | `d2a21250` | test(e2e): regenerate seeded bug 09 for the restructured abort branch |
| `1ea66bae` | `e4d2f8ea` | test(migration): per-test coverage, coverage gaps and a ledger check for Phase 4 |
| `8f41a065` | `0f407ae1` | docs(test): survey of the 63 unit tests of the experiments package |
| `46ded20d` | `ce2d8627` | test(experiments): unit tests of the package's decisions, without a clientset |
| `354db844` | `9d4f2d88` | test(e2e): scenarios for the Experiment controller on its own |
| `dbb9010b` | `3ba527f9` | test: ledger of what becomes of the 63 unit tests of the experiments package |
| `312a36ea` | `8b41fa02` | test(e2e): validation of the four controller fixes; one test waits for what it asserts |
| `1967f909` | `13932d42` | fix(experiments): no panic when the read before a scale-up fails; two more defects written up |
| `a7162794` | `8915edc9` | test(e2e): forty seeded bugs for the Experiment controller |
| `4190bf35` | `f9287a2e` | test(e2e): act on the independent review of the Experiment replacements; two more findings |
| `dad6dfbe` | `ad29e221` | test(e2e): the rollout wait looks at the rollout whenever its watch goes silent |
| `6f4fa960` | `5590a3eb` | docs(test): evidence for replacing the unit tests of the experiments package |
| `85d085b6` | `20bb558d` | docs(test): the last seeded-bug job of the experiments sample |
| `a86ffbab` | `b6b02a58` | docs(test): the full run after the corrected wait |
| `24efe192` | `8621ac39` | docs(test): say exactly which runs had the wait timeouts |
| `37dcaa6a` | `0d501143` | docs(test): survey of the 70 unit tests of the analysis package |
| `00ac12ef` | `60499e98` | test(analysis): unit tests without a fake clientset |
| `dce45286` | `b8257a1a` | test(e2e): cluster tests of the analysis controller on its own |
| `3973bf9d` | `7860aedd` | docs(test): ledger rows for analysis/ and plans for six defects of the analysis controller |
| `e0932f88` | `370f14ad` | test(e2e): twenty seeded bugs for the analysis controller |
| `16dacc8f` | `5d1c14e3` | docs(test): what the unit tests of analysis/ execute and the e2e tests do not, now |
| `b043c62e` | `14a6880b` | docs(test): survey of the unit tests of service/, ingress/ and controller/ |
| `66a3f651` | `9018b005` | test(analysis): the four sync-handler tests without a fake clientset too |
| `0d4cb5bc` | `40f83445` | test(e2e): what the review of the analysis controller tests found |
| `da0753d6` | `fd9d00b8` | test(e2e): ten more seeded bugs for the analysis controller, from the review |
| `136e2d23` | `8e9843bf` | docs(test): the independent review of the analysis test changes, with what was done |
| `e757a618` | `0e2b87d6` | test(service): unit tests without a fake clientset, and tests of the service controller on a cluster |
| `3fa0b940` | `e8752209` | test(e2e): seeded bug 35 against the service controller as it is now |
| `b5893677` | `b8ad3df1` | test(e2e): twelve seeded bugs for the service controller |
| `4dee45f2` | `a8c4129c` | test(ingress): unit tests without a fake clientset |
| `66347f6c` | `f68664fc` | test(e2e): cluster tests of the ingress controller |
| `43408788` | `8e15f696` | test(e2e): the service controller tests read the live Rollout |
| `67f564d3` | `051c9f91` | test(e2e): twelve seeded bugs for the ingress controller |
| `56547519` | `36581041` | test(e2e): the ingress tests assert what was applied, not what was read later |
| `0cdbe314` | `5fa03408` | docs(test): plan for a deleted canary Ingress that is not made again |
| `5138f0c4` | `d92671ec` | docs(test): the analysis package: seeded bugs before and after, coverage, results |
| `081b38e0` | `ae296141` | docs(test): plans for three defects of the service and ingress controllers |
| `05015ad5` | `76b1535f` | docs(test): seeded bugs for the service and ingress controllers, before and after |
| `ad0b5b06` | `12e2d6af` | docs(test): results pages for the service and ingress packages |
| `bbeb8426` | `0167fe69` | test(service,ingress): act on the independent review of the two packages |
| `2e5844a4` | `def41ed5` | test(ingress): the review's mutants as seeded bugs; the test store refuses what an API server refuses |
| `471bdb9c` | `1076fc9f` | docs(test): the failed Rollout read, shown on the Service of another controller's Rollout |
| `0123fed2` | `55aee2ed` | test(controller): the tests of the Manager without a fake clientset |
| `d98b9482` | `e44c825e` | test(controller/metrics): listers over stores in memory instead of a fake clientset |
| `b96335c7` | `a0def3aa` | test: seeded bugs for the Manager and the metrics server |
| `da6f3c2a` | `275e1cda` | test(controller): the Istio informers are started only for a cluster with Istio |
| `54b727ae` | `9486e7f4` | docs(test): the review of the service and ingress packages, with what was done about it |
| `94e88452` | `ed0a2cde` | docs(test): the controller package: seeded bugs before and after, and results |
| `e67bab81` | `18e9ad75` | test(controller): act on the independent review of the package |
| `e42858da` | `f9a54894` | docs(test): the review of the controller package, with what was done about it |
| `1b4fcc33` | `638c37ec` | test(experiments): delete the fake-clientset tests |
| `61183c08` | `f3285b5b` | test(controller): drop four tests that asserted nothing, and the two constructors only they called |
| `de63ab07` | `08cd38b4` | fix(analysis): keep the values of Secrets out of the status of an AnalysisRun |
| `11a444e6` | `60c5d6e4` | fix(analysis): delete an AnalysisRun when its time to live is up |
| `a6ecd2eb` | `891df42c` | fix(analysis): a refused AnalysisRun has a completion time, and expires |
| `7253c892` | `84553c23` | test: name the unit tests of the three analysis fixes on their ledger rows |
| `3ce19eaf` | `e5cf012b` | fix(analysis): the wildcard * of dryRun and measurementRetention rules names every metric |
| `7b54a7f6` | `9432b8ee` | fix(analysis): a metric that misses its consecutiveSuccessLimit is counted as what it is |
| `f7c7fc96` | `58d22d74` | fix(analysis): a failed read of a Secret does not end the AnalysisRun |
| `98a558cf` | `0d2e5889` | fix(service): a failed read of the Rollout does not strip its Service; a Service without the hash is repaired |
| `ffd67bd4` | `9632f3ab` | fix(ingress): a deleted canary Ingress is made again; the ALB Ingress of another controller's Rollout is left alone |
| `5b5a523e` | `f7ac4c94` | fix(experiments): a ReplicaSet whose scaling failed is scaled again |
| `01ca63df` | `66da1e16` | fix(experiments): a ReplicaSet name that is taken ends the Experiment instead of looping |
| `67acff2e` | `f64169a8` | fix(experiments): an Experiment follows its AnalysisRuns after it has told them to terminate |
| `983d3996` | `4c20539b` | docs(test): three surveys of the unit tests of rollout/ |
| `d9edae98` | `d2a35866` | test(rollout): the Experiment of an experiment step, field by field, without a cluster |
| `e1828395` | `87075571` | test(rollout): the AnalysisRun of a Rollout and two decisions about runs, without a cluster |
| `4a0483e8` | `b819ec88` | test(rollout): the pause step of a canary and when a step is done, without a cluster |
| `3d55d7be` | `d346cec6` | docs(test): the runs that validate the thirteen controller fixes |
| `b8b402e9` | `492fb7ff` | test(rollout): the pause of a blue-green Rollout before promotion, without a cluster |
| `dad5aff0` | `0754d4f4` | refactor(rollout): decide about an analysis run apart from acting on it, and test the decisions |
| `23a4bbb2` | `2ac7d50e` | refactor(rollout): decide about the Experiments of a canary apart from acting on them, and test the decisions |
| `119efd04` | `a8949894` | test(rollout): what makes a Rollout invalid by its analysis templates, without a cluster |
| `271b0985` | `044a0c2c` | test(rollout): the bookkeeping of a rollout's duration, without a cluster |
| `77bf8973` | `bde9ad65` | refactor(rollout): decide which conditions a pause changes apart from writing them, and test the decision |
| `d6275b36` | `174f4755` | test(e2e): two tests no longer depend on how fast pods start |
| `cae4930e` | `683bda70` | refactor(rollout): decide about a Rollout's Services apart from patching them, and test the decisions |
| `def4a163` | `f304b516` | refactor(rollout): decide what to do with the new ReplicaSet after an abort apart from doing it, and test the decision |
| `77ffb08d` | `4114e9c6` | test(rollout): when a Rollout that makes no progress is looked at again, without a cluster |
| `2c70eeb6` | `12ea1869` | refactor(rollout): decide which old ReplicaSets go and whether the replicas changed apart from acting, and test both |
| `9a020bc3` | `cebfb4b1` | docs(test): the full runs since the thirteen fixes, and the two tests that were hardened |
| `bc2bef64` | `5e513d8f` | test(rollout): whether a ReplicaSet is still referenced, on listers over stores in memory |
| `3ea1f3af` | `36ee652c` | refactor(rollout): decide which pods a restart evicts apart from evicting them, and test the decision |
| `24d31b9a` | `9eefea1e` | refactor(rollout): check a workloadRef and apply the workload apart from reading it, and test both |
| `26657f3f` | `b8a55483` | refactor(rollout): decide what the scale-down delay means for an old ReplicaSet apart from writing it, and test the decision |
| `da753bb8` | `7c31be3a` | refactor(rollout): decide what happens to the old ReplicaSets of a canary apart from scaling them, and test the decision |
| `8d433f99` | `b719b365` | refactor(rollout): set the scale status of a blue-green Rollout in a function of its own, and test it |
| `92fb43c6` | `cce07c0b` | fix(experiments): a ReplicaSet name that was freed between two calls is not an error of the template |
| `15febe0a` | `b5306474` | refactor(rollout): build the new ReplicaSet apart from creating it, and test what is built |
| `c77b4fb3` | `eff7e385` | test(rollout): the Services and Ingresses a Rollout names, on a lister over a store and a map |
| `becdd3ca` | `601dafe8` | test(utils/rollout): tables for the two checks of a rollback to stable; the cluster runs of the corrections |
| `32e25b14` | `60a755f6` | test(utils/replicaset): replica counts with a maxTrafficWeight other than 100 |
| `83b1fef6` | `98533dee` | refactor(rollout): work out the status of a pass apart from saving it, and test the canary status |
| `10f536a6` | `429f8d30` | test(rollout): the status a pass over a blue-green Rollout works out |
| `48d1c689` | `a067c30d` | refactor(rollout): decide whether an ALB canary needs its target group verified apart from verifying it; equivalent templates |
| `2c7e1786` | `0f202b76` | refactor(rollout): decide the size of a migrated Deployment apart from scaling it, and test the decision |
| `1dd54e6a` | `2a602831` | refactor(rollout): decide which ephemeral metadata goes on which ReplicaSet apart from putting it there, and test the decision |
| `ea6307e6` | `7e8ffcf3` | test(e2e): four tests that needed a second attempt no longer depend on timing |
| `e08e7f37` | `323e451f` | test(rollout): the step-plugin tests keep their events in a list |
| `23fe4682` | `325cbbc9` | test(rollout): a pass starts from a copy of the status it carries over |
| `6c368af9` | `68b9b3c7` | test(rollout): three tests that would otherwise have been dropped stay, without fakes |
| `8a933b50` | `bcde8688` | test(rollout): what the sync handler decides before it asks the cluster |
| `9562f9e1` | `1abbd95c` | test(e2e): cluster scenarios for a canary or blue-green Rollout that waits |
| `c5441071` | `6a35ce6e` | test(e2e): list the new scenarios that skip, and where |
| `5daa4d01` | `31548973` | test(e2e): TestRolloutAbortRetryPromote waits for the ReplicaSet to have caught up |
| `7cd88a5f` | `4ddcb09d` | test(e2e): cluster scenarios for the rollout controller, from the survey of controller_test.go and the rest |
| `4aec1228` | `f942b794` | test(e2e): the sweep releases Rollouts that a test holds; list the new scenarios that skip |
| `72632d37` | `524bcc35` | test(e2e): cluster scenarios for the AnalysisRuns and Experiments of a Rollout |
| `3962fb4e` | `be20fc88` | test(e2e): list the analysis and experiment scenarios that skip |
| `8611183d` | `c2579c66` | chore: four findings of the linter in code of this branch |
| `ccb45234` | `b605e5ac` | chore(test): the import grouping the linter wants in test/fixtures/shared.go |
| `e777afce` | `9816d4e0` | test(e2e): first cluster results of the rollout scenarios; a fix plan for the defect one of them shows |
| `af395e6d` | `5fe367a5` | test(e2e): a fault can let the first calls through; the take-back scenario uses it |
| `1d31ce0a` | `164f67d1` | docs(test): a fix plan for an analysis without templates, which holds the Rollout |
| `d3abfb0d` | `9c81533b` | test(e2e): the duration metric is counted when the status is written, and once |
| `edb51dba` | `a6e3d592` | test(rollout): a ledger row for each of the 282 tests of the package |
| `61d50c5a` | `cd80c9ad` | test(e2e): a probe: a Rollout paused for an inconclusive Experiment starts no other |
| `02b14107` | `25d7c5c9` | test(rollout): two things the seeded bugs showed in the unit tests that remain |
| `98ebec24` | `a1789a17` | test(e2e): a probe: the next blue-green version waits for its own promotion |
| `5541bcec` | `9ab5e4cb` | docs(test): a fix plan: a Rollout paused for an inconclusive Experiment starts new ones without end |
| `a00abb00` | `7f297832` | test(e2e): a probe: an abort delay of an hour holds the canary |
| `adf80227` | `b025f747` | ci(test): the unit tests that stay under rollout/ keep the bodies they had |
| `d00b3f2d` | `fb482e6b` | docs(test): a fix plan: the next blue-green version is promoted without anyone asking |
| `5a14d9a3` | `d92a48bb` | docs(test): a fix plan: an abort delay longer than the resync period holds nothing |
| `3435fdd1` | `de17e25d` | test(rollout): first answers to the review: target groups, two conditions, ping and pong |
| `231e82ca` | `d4d40fef` | test(rollout): unit tests for what the review found asserted by the old tests alone |
| `29131ed0` | `c3a004d4` | test(e2e): cluster tests for what the review found asserted by the old tests alone |
| `906517bb` | `6aebc285` | docs(test): the three reviews of the rollout tests, and the ledger after them |
| `93649992` | `3d062df0` | test(e2e): 43 seeded bugs for the rollout controller |
| `784efa20` | `1fbc728f` | test(rollout): three of the review's open points are settled |
| `4fbec2c0` | `45fed7aa` | test(e2e): a probe: AnalysisTemplates that refer to each other |
| `bc80f20e` | `0bf71a71` | docs(test): a fix plan: AnalysisTemplates that refer to each other end the controller |
| `ce034d91` | `d2c5fd2a` | test(e2e): scaling a blue-green Rollout that waits ends no sync in an error |
| `a630ed7d` | `4c50b166` | test(e2e): the cache-miss Experiment test writes the run's result again if it was overwritten |
| `6fad3fc2` | `33dd1583` | test(e2e): a write conflict is not a failed sync, and the sweep before a run lists each kind once |
| `8c24f3bc` | `cfb0eea7` | fix(experiments): a run the Experiment has stopped does not decide how it ends, unless one is required |
| `ed97688d` | `fea6b5e8` | docs(test): the evidence for the rollout package, and what the last runs showed |
| `f90c1653` | `d99eadbb` | test(rollout): delete the tests that ran the controller on fake clientsets |
| `4779aaa0` | `b8fb842f` | docs(test): the full run after the deletion |
