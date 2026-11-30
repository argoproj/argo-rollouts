<!--
Written by a separate agent, from the tests and the code at `29c30c96`,
before any replacement was written. It is one of five surveys for the
fifth step of the test migration, this one of the unit tests of `pkg/kubectl-argo-rollouts` (146 tests);
the others are `test/migration-reports/trafficrouting/survey-istio.md`, `test/migration-reports/trafficrouting/survey-alb-nginx.md`, `test/migration-reports/trafficrouting/survey-small-routers.md`, `test/migration-reports/rollout/survey-fixture-tests.md`.
It was asked for facts per test and for a suggestion, not for the decision;
the decisions will be in `test/migration-ledger.yaml`. The text is as the
agent wrote it, except that the directory of its working files is written
`<scratch>`: that directory, with the agent's probes and its per-test
coverage, is not in the repository. Nothing in it was run on a cluster.
Where it says a behaviour looks like a defect, that is its reading of the
code or the result of a throwaway probe; none of it has been confirmed on
a cluster and none of it is changed by this survey.
-->

# Survey: unit tests of `pkg/kubectl-argo-rollouts/`, agent e

Facts and a suggestion per test, from the tests and the code at `29c30c96`. No decision is made here. Nothing was run against a cluster: every statement about a real cluster is inference from the code and is worded as such. The worktree `e-work` is clean again (`git status --short` prints nothing).

All 20 files are done: 146 top-level tests, one row each.

## How to read this

**Provenance.**
- **[read]**: read from the source at the cited lines; nothing was executed for it.
- **[ran]**: seen in `go test ./pkg/kubectl-argo-rollouts/... -count=1 -v -p 1` (146 tests pass, 0 fail, 27 subtests), or in what `percover` recorded. `percover` was run once per package (19 packages) with `-coverpkg github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/...`, so every test's blocks are recorded across all packages of the plugin: 146 tests run one by one; of the plugin's 1146 blocks (1858 statements) outside `options/fake` and `info/testdata`, they execute 952 (1621 statements). "Only this test" means: of the 146 tests, only this one executes the block.
- **[probe]**: seen in a throwaway test or a throwaway change in my worktree, removed again.
  - P-E1: what `get rollout NAME --no-color` prints through the fakes, compared with `PrintRollout(NewRolloutInfo(...))` on the same files with no client.
  - P-E2: six one-line changes to `getPatches`/`isInconclusive` in `cmd/promote/promote.go`, the promote tests run after each.
  - P-E3: `set image` with every update answered by a conflict.
  - P-E4: `get rollout --watch --timeout-seconds 2` while the Rollout is updated every 2 ms, with a fast and with a slow output.
  - P-E5: which namespace a command built on the fake options asks for when the test passes `-n test`.
  - P-E6: `get rollout` of the two fixture Rollouts that have a `workloadRef`, 200 times each.
  - P-E7: the fake helper changed to hand out no clientset and no `RESTClientGetter`; the 38 tests that obtain no client run against it. P-E7b: a real dynamic client that can reach nothing; the create tests run against it.
- **[gap]** is **not available for these files**. The e2e cover profile has no entry for any file under `pkg/kubectl-argo-rollouts/` (0 lines [ran: grep]). It is built with `-coverpkg` = the packages the controller depends on (`Makefile:47`, `go list -deps ./controller`), and the plugin is not one of them. What the e2e run executes of the plugin is therefore taken from the call sites in `test/fixtures` [read] (fact 5), not from the profile.

**One thing about `percover` itself.** It reported `TestCmdArgoRolloutsCmdUsage` as failing on its own. That is the test, not the tool: see C1. I re-recorded that test's blocks from a passing run (`go test -run … -coverprofile`) and replaced them in `cmd.json`; the failed run's file is kept next to it.

**Files I left behind**, all under `<scratch>/phase5-survey/e-out/`:
- `survey.md` (this document)
- `percover/*.json` (19 files), `percover.log`
- `tools/cov.py` (queries them: per test, only-this-test, per file, which option accessors a test executes), `tools/tests.py`, `tools/run_percover.sh`
- `mytests.txt` (every test: file, line, body lines, subtests, duration, helper names in the body), `mytests-run.log`, `clients.txt`, `unique.txt`
- `probe/P-E1…P-E7b*.log`, the probe tests as `probe/*_zz_probe_e*_test.go.txt`, `probe/noclient-tests.txt`, the profile of the passing run of R1 (`probe/cmd-usage.cover.out`) and what `percover` had recorded for it (`probe/cmd.percover-failed-run.json`)

**Abbreviations.**
- Production files, all under `pkg/kubectl-argo-rollouts/`: `opt.go` = `options/options.go`, `fake.go` = `options/fake/fakeoptions.go`, `vc.go` = `viewcontroller/viewcontroller.go`, `getro.go` = `cmd/get/get_rollout.go`, `getexp.go` = `cmd/get/get_experiment.go`, `lsro.go` = `cmd/list/list_rollouts.go`, `lsexp.go` = `cmd/list/list_experiments.go`, `roline.go` = `cmd/list/rollloutinfo.go`, `setimg.go` = `cmd/set/set_image.go`. Others by their name (`promote.go`, `undo.go`, `create.go`, …). Line numbers are those of the file.
- e2e files under `test/e2e/`: `fn` = `functional_test.go`, `can` = `canary_test.go`, `rcb` = `rollout_canary_bluegreen_test.go`, `dur` = `duration_test.go`, `an` = `analysis_test.go`, `ac` = `analysis_controller_test.go`, `ec` = `experiment_controller_test.go`. Harness: `when.go`, `common.go`, `env.go`, `shared.go`, `controller.go` under `test/fixtures/`.

**Columns.** How: R = return value or field, A = list of API calls ("absence" when the point is that there is none), P = content of a patch or of a created/updated object, O = printed output, none. Body lines = from the `func` line to its closing brace [ran: counted by `tools/tests.py`]. "(helper only)" after PURE = the test builds its options with the fake helper and obtains no client from them [ran: it executes none of `opt.go:103, 120, 137`; and it passes with no clientset at all, P-E7]. "(is)" after PURE = the function the row would call exists today and takes values.

## Numbers

| File | Tests | Subtests [ran] | Stands on |
|---|---|---|---|
| cmd/cmd_test.go | 1 | 0 | helper, no client obtained |
| cmd/abort/abort_test.go | 3 | 0 | helper; 2 call the fake argoproj clientset |
| cmd/completion/completion_test.go | 5 | 0 | helper, no client obtained |
| cmd/create/create_test.go | 19 | 0 | helper; 12 call the fake dynamic client, 7 obtain it and never call it |
| cmd/get/get_test.go | 16 | 0 | helper; 13 run informers on the fake argoproj and kube clientsets |
| cmd/lint/lint_test.go | 2 | 23 | helper, no client obtained |
| cmd/list/list_test.go | 10 | 0 | helper; 7 call the fake argoproj clientset |
| cmd/pause/pause_test.go | 3 | 0 | helper; 2 call the fake argoproj clientset |
| cmd/promote/promote_test.go | 16 | 0 | helper; 14 call the fake argoproj clientset |
| cmd/restart/restart_test.go | 6 | 0 | helper; 4 call the fake argoproj clientset |
| cmd/retry/retry_test.go | 7 | 0 | helper; 4 call the fake argoproj clientset |
| cmd/set/set_test.go | 8 | 0 | helper; 6 call the fake dynamic client |
| cmd/status/status_test.go | 9 | 0 | helper; 8 run informers on the fakes |
| cmd/terminate/terminate_test.go | 7 | 0 | helper; 4 call the fake argoproj clientset |
| cmd/undo/undo_test.go | 8 | 0 | helper; 7 call the fake dynamic and kube clients |
| cmd/version/version_test.go | 2 | 0 | helper, no client obtained |
| info/info_test.go | 10 | 4 | nothing: objects from files, functions called with values |
| options/options_test.go | 4 | 0 | helper without a client (3); kubectl's `TestFactory` and real clientsets that are never called (1) |
| util/completion/completion_test.go | 6 | 0 | helper; 3 call the fake argoproj clientset |
| viewcontroller/viewcontroller_test.go | 4 | 0 | `rolloutsfake.NewSimpleClientset` and `k8sfake.NewSimpleClientset` directly, with running informers |
| Total | 146 | 27 | 90 call a fake clientset, 56 do not (tally in section 6) |

## 1. Facts about the set-up

References elsewhere in this document: "fact N" is section 1.N below, "fact N.M" its item M.

### 1.1 The helper `options/fake.NewFakeArgoRolloutsOptions(objs...)` (`fake.go:20-86`) [read]

1. It returns a kubectl `cmdtesting.TestFactory` and the result of the production `options.NewArgoRolloutsOptions(streams)` with four things replaced.
   - `IOStreams`: three `bytes.Buffer` from `genericclioptions.NewTestIOStreams()`. Tests read them back as `o.Out.(*bytes.Buffer)` and `o.ErrOut.(*bytes.Buffer)`.
   - `RESTClientGetter`: the `TestFactory`. It has a temporary empty kubeconfig and the server `http://localhost:8080`. `o.Namespace()` reads the namespace from it.
   - `RolloutsClient`: `fakeroclient.NewSimpleClientset` holding the Rollouts, AnalysisRuns, AnalysisTemplates, ClusterAnalysisTemplates and Experiments among `objs`.
   - `KubeClient`: `k8sfake.NewSimpleClientset` holding everything else among `objs` (ReplicaSets, Pods, Deployments, and any `*unstructured.Unstructured`).
   - `DynamicClient`: `dynamicfake.NewSimpleDynamicClientWithCustomListKinds` holding **all** of `objs`. The helper sets `TypeMeta` on the five argoproj kinds so that they can go in.
2. `o.ConfigFlags` stays the real `genericclioptions.NewConfigFlags(true)` of the production constructor, and `o.AddKubectlFlags(cmd)` binds `-n` to it. `o.Namespace()` does not read it: it reads the `TestFactory`. **So `-n test` in a test changes nothing**: the command asks for namespace `default` [probe P-E5: `o.Namespace()=="default"`, `ConfigFlags.Namespace=="test"`, the patch asked for namespace `default`]. Tests that need a namespace set `o.RESTClientGetter = tf.WithNamespace(ns)` (get, list, status, undo, util/completion).
3. The helper calls `options.NewArgoRolloutsOptions`, which sets klog's process-wide output to the test's `ErrOut` buffer (`opt.go:47`).
4. The three clients are the same objects in the options and in every copy a command makes of them (fact 4), because the copies are made after the helper returns.
5. The three fakes do not share state: an object written through the dynamic fake is not seen by the argoproj fake. No test depends on that.

### 1.2 Per test file: what the helper gives it, and which tests use a fake Kubernetes through it

"Obtains" is from `percover` [ran]: the test executes `RolloutsClientset()` (`opt.go:103`), `KubeClientset()` (`:120`) or `DynamicClientset()` (`:137`). Direct use of the fields `o.RolloutsClient`, `o.KubeClient`, `o.DynamicClient` in a test body is from `mytests.txt` [ran: grep].

| Test file | What the tests take from the helper | Tests that call a fake clientset | Tests that do not |
|---|---|---|---|
| cmd/cmd_test.go | the buffers | none | TestCmdArgoRolloutsCmdUsage |
| abort | buffers; `RolloutsClient` | TestAbortCmd (the whole reaction chain replaced by one reactor that answers every patch), TestAbortCmdError (object tracker: NotFound) | TestAbortCmdUsage |
| completion | buffers | none | all 5 |
| create | buffers; `DynamicClient` (the command calls `DynamicClientset()` before it looks at its flags, `create.go:80, 247`) | 12: TestCreateRollout, …Experiment, …AnalysisTemplate, …AnalysisRun, …AnalysisRunDefaultGenerateName, …AnalysisRunName, …AnalysisRunWithInstanceID (reads `Actions()`), TestCreateJSON, …FromTemplateInCluster, …FromTemplateNotFoundInCluster, …FromClusterTemplateInCluster, …FromClusterTemplateNotFoundInCluster | 7 obtain the dynamic fake and make no call [probe P-E7b: they pass with a client that can reach nothing]: TestCreateAnalysisRunUsage, …MultipleFromSources, …UnresolvedArg, …BadArg, …NameNotSpecified, …FromClusterTemplateBadArg, TestCreateAnalysisFromClusterTemplateRunUnresolvedArg |
| get | buffers; `RolloutsClient` and `KubeClient` for the informers of the view controller; namespace by `tf.WithNamespace` | 13: TestRolloutNotFound, TestWatchRolloutNotFound, TestWatchBlueGreenRollout and the 10 golden-output tests | TestGetUsage, TestGetRolloutUsage, TestGetExperimentUsage |
| lint | buffers | none | both |
| list | buffers; `RolloutsClient` | 7: TestListRolloutsNoResources, TestListCanaryRollout, TestListBlueGreenResource, TestListNamespaceAndTimestamp, TestListWithWatch (watch reaction chain replaced by a hand-fed `watch.FakeWatcher`, the second watch call answered with an error), TestListExperimentsNoResources, TestListExperiments | the 3 usage tests |
| pause | buffers; `RolloutsClient` | TestPauseCmd (reactor), TestPauseCmdError (tracker) | TestPauseCmdUsage |
| promote | buffers; `RolloutsClient` | 14: every test but the two below. The Get is answered by the tracker. The patch is answered by a prepended reactor in 10 of them (in TestPromoteCmdPatchError it returns an error); the other 4 have no reactor and send no patch or stop at the Get (TestPromoteSkipFlagOnBlueGreenError, …OnNoStepCanaryError, TestPromoteNoStepCanary, TestPromoteCmdNotFoundError) | TestPromoteCmdUsage, TestPromoteUseBothSkipFlagError |
| restart | buffers; `RolloutsClient`; `o.Now` is set by the test | TestRestartCmdSuccessSetNow, …SetIn10Minutes, TestRestartCmdPatchError (reactors), TestRestartCmdNotFoundError (tracker) | TestRestartCmdUsage, TestRestartInvalidIn |
| retry | buffers; `RolloutsClient` | TestRetryRolloutCmd, TestRetryExperimentCmd (reactors), the two …Error tests (tracker) | the 3 usage tests |
| set | buffers; `DynamicClient` | 6: TestSetImageCmd, …Star, …RolloutNotFound, …ContainerNotFound, TestSetImageWorkloadRef (tracker: get and update), TestSetImageConflict (reactor on update) | TestSetCmdUsage, TestSetImageCmdUsage |
| status | buffers; `RolloutsClient` and `KubeClient` for the informers | 8: all but TestStatusUsage. TestWatchStatusUpdateAfterDone also updates the Rollout through the fake to make a watch event | TestStatusUsage |
| terminate | buffers; `RolloutsClient` | TestTerminateAnalysisRunCmd, TestTerminateExperimentCmd (reactors), the two …Error tests (tracker) | the 3 usage tests |
| undo | buffers; `DynamicClient` (get the Rollout, patch it) and `KubeClient` (list ReplicaSets with a label selector; JSON-patch a Deployment or ReplicaSet) | 7: all but TestUndoCmdUsage. TestUndoCmd and …ToRevision answer the Rollout patch with a reactor; …OfWorkloadRef lets the kube tracker apply the JSON patch | TestUndoCmdUsage |
| version | buffers | none | both |
| options | buffers (3 tests). TestClientsets does not use the helper | none | all 4 |
| util/completion | `RolloutsClient`; namespace by `tf.WithNamespace` | the 3 …NoArgs tests (tracker: list) | the 3 …OneArg tests |
| info | not used | none | all 10 |
| viewcontroller | not used; the fakes are built in the test file (`viewcontroller_test.go:20-30`) | all 4 | none |

### 1.3 How a command gets its clients in production [read]

1. `cmd/kubectl-argo-rollouts/main.go:20-31`: klog flags are registered, `o := options.NewArgoRolloutsOptions(streams)` with the process's streams, `cmd.NewCmdArgoRollouts(o).Execute()`.
2. `NewArgoRolloutsOptions` (`opt.go:44-59`): `configFlags := genericclioptions.NewConfigFlags(true)`; it is both `RESTClientGetter` and `ConfigFlags`. The three client fields are nil. `Now` is `metav1.Now`. It also calls `klog.SetOutput(streams.ErrOut)`, which is process-wide.
3. `NewCmdArgoRollouts` (`cmd/cmd.go:48-80`) calls `o.AddKubectlFlags(cmd)`: the kubeconfig flags (`--kubeconfig`, `--context`, `-n`, `--server`, `--token`, `--as`, …) become persistent flags of the root, bound to `o.ConfigFlags`, plus `-v/--kloglevel` and `--loglevel`. The root gets `PersistentPreRunE`.
4. `PersistentPreRunE` (`opt.go:74-92`): cobra's own output is pointed at `o.ErrOut` (that is where `Error: …` and a usage text go); the logrus level is set; and **if klog's flags are registered in the process, `flag.Set("v", o.KlogLevel)`**, which is process-wide.
5. At run time a command calls `o.Namespace()` (`opt.go:154-160`: the `-n` flag, else the kubeconfig context's namespace, else `default`) and one of `o.RolloutsClientset()`, `o.KubeClientset()`, `o.DynamicClientset()` (`opt.go:103-151`). Each returns the field if it is set; otherwise it builds a client from `o.RESTClientGetter.ToRESTConfig()`, stores it, and **panics** if the config or the client cannot be built.
6. Which client each command uses:
   - argoproj clientset: abort, pause, promote, restart, retry, terminate, list, the three completion functions.
   - dynamic client: create, set image; undo (for the Rollout).
   - kube clientset: undo (ReplicaSets; the workload it patches).
   - argoproj and kube clientsets through informers: get rollout, get experiment, status.
   - none: lint, completion, version.
7. Under the cobra commands are exported functions that take their client as an argument, and nothing else of Kubernetes: no lister, no informer, no recorder.
   - `abort.AbortRollout(rolloutIf, name)`, `retry.RetryRollout(rolloutIf, name)`, `retry.RetryExperiment(experimentIf, name)`, `promote.PromoteRollout(rolloutIf, name, skipCurrentStep, skipAllSteps, full)`, `restart.RestartRollout(rolloutIf, name, *time.Time)`: a typed `RolloutInterface` or `ExperimentInterface` of one namespace.
   - `set.SetImage(dynamicClient, namespace, rollout, container, image)`; `undo.RunUndoRollout(rolloutIf dynamic.ResourceInterface, kube kubernetes.Interface, name, toRevision)`.
   - `viewcontroller.NewRolloutViewController(namespace, name, kubeClient, rolloutClient)` and `NewExperimentViewController(…)`: the two clientsets; they build their own informer factories and listers (fact 8).
   - `pause`, `terminate`, `list`, `create` have no such function: the call is inside `RunE` or a method of the options copy.

### 1.4 Commands keep a copy of the options [read]

`get rollout`, `get experiment`, `status`, `list rollouts`, `list experiments`, `create`, `create analysisrun` and `lint` embed `options.ArgoRolloutsOptions` **by value**, copied when the command is constructed (`getro.go:36-38`, `getexp.go:31-33`, `status.go:41-43`, `lsro.go:36-38`, `lsexp.go:33-35`, `create.go:70-72, 235-237`, `lint.go:43-45`).
- The copy shares what is behind pointers: the config flags, the logger, the buffers, a client that was already set.
- It does not see a field assigned to `o` afterwards: a client, `o.Out`, `o.RESTClientGetter`. A client the copy builds is not seen by `o` either.
- The commands mix the two: `get rollout` asks `o.Namespace()` and `getOptions.KubeClientset()` (`getro.go:52`); `create` writes to `c.Out` of the copy and reports usage through `o`.
- For a test this means: set clients, streams and the `RESTClientGetter` **before** constructing the command. The existing tests do (`o.RESTClientGetter = tf.WithNamespace(…)` comes before `NewCmdGetRollout(o)`; `TestWatchStatusUpdateAfterDone` sets `o.Out` before `NewCmdStatus(o)`).

### 1.5 What the e2e harness already calls of the plugin [read]

| Harness method | Plugin function, with the real clients of the run | Call sites in `test/e2e/*_test.go` [ran: grep -F] |
|---|---|---|
| `When.PromoteRollout()` (`when.go:203`) | `promote.PromoteRollout(rolloutIf, name, false, false, false)`, between a wait before and a wait-or-nudge after (`when.go:889-987`) | 88 lines in 17 files |
| `When.PromoteRolloutFull()` (`:215`) | `promote.PromoteRollout(…, false, false, true)` | 10 lines in 8 files |
| `When.AbortRollout()` (`:227`) | `abort.AbortRollout(rolloutIf, name)` | 26 lines in 7 files |
| `When.RetryRollout()` (`:237`) | `retry.RetryRollout(rolloutIf, name)` | 7 lines in 5 files |
| `When.UndoRollout(n)` (`:247`) | `undo.RunUndoRollout(dynamicIf, kubeClient, name, n)` | 2: `can:810` with 1, `rcb:457` with 2. Never with 0 |
| `When.RestartRollout()` (`:257`) | `restart.RestartRollout(rolloutIf, name, nil)`: the time comes from `timeutil.Now()` inside, not from `o.Now` | 3, all in `fn` (`:292, :363, :1158`) |
| `When.WatchRolloutStatus(status)` (`:435`) | `viewcontroller.NewRolloutViewController`, `Start`, `RegisterCallback`, `Run`, and `status.StatusOptions.WatchStatus` | 3, in `fn` (`:1154, :1159, :1487`) |
| `Common.PrintRollout(name)` (`common.go:163`) | `NewRolloutViewController`, `Start`, `GetRolloutInfo`, `get.GetOptions.PrintRollout` | only from `dumpOnFailure` (`env.go:204`): when a test has failed. Nothing asserts on it |
| `Common.PrintExperiment(name)` (`common.go:188`) | `NewExperimentViewController`, `Start`, `GetExperimentInfo`, `PrintExperiment` | as above (`env.go:214`) |

- **Pause and set image are not among them.** The harness has no method for either. e2e tests send the same pause patch by hand, `UpdateSpec(`{"spec":{"paused":true}}`)` (`can:893`, `dur:80`, `dur:490`), and change images by a merge patch of their own (`when.go:141-159`). `set.SetImage` is called from nowhere under `test/` [ran: grep].
- The same holds for terminate: `PatchAnalysisRun(name, `{"spec":{"terminate":true}}`)` (`ac:476`) and `PatchExperiment(…)` (`ec:907`) send the body the plugin sends, without the plugin.
- No cobra command of the plugin is executed by the harness: no argument parsing, no flag, no line of output of a command other than the failure dump.
- `PrintRollout` and `PrintExperiment` start their informers on `context.Background()` (`common.go:171, 196`): they are never stopped. `WatchRolloutStatus` closes the update channel after cancelling (`when.go:465-468`), the pattern commit `66e41834` removed from the `status` command because a callback blocked in the send then panics. Both are in the harness, not in my files; a component test should copy neither.

### 1.6 What a COMPONENT test of a command would need

Nothing of this exists. By reading:

1. **Clients and namespace.** The harness keeps `kubeClient`, `dynamicClient`, `rolloutClient` in unexported fields of `fixtures.Common` and has no accessor (`common.go:57-66`; `Test` exports `T()`, `Namespace()`, `Given()` and the controller hooks, `env.go:118-131, 473-533`). A test in package `e2e` cannot reach them today.
2. **Options built by hand, not by `NewArgoRolloutsOptions`.** All fields are exported, so a literal works, as `WatchRolloutStatus` already does (`when.go:442-451`):
   - `IOStreams`: buffers of the test;
   - `RolloutsClient`, `KubeClient`, `DynamicClient`: the harness's shared clients;
   - `RESTClientGetter` and `ConfigFlags`: a `genericclioptions.NewConfigFlags(true)` with `Namespace` pointing at the test's namespace. It reads the same kubeconfig as the harness (`shared.go:61-63`), and unlike the `TestFactory` it honours `-n`. `o.Namespace()` needs it; nothing else does when the three clients are set;
   - `Log`: a logrus logger writing to the test; `LogLevel: "info"`; `Now: metav1.Now` or a fixed time (restart reads it).
   - Reason for the literal: the constructor sets klog's process-wide output (`opt.go:47`); `common.go:164` has a comment about exactly that.
3. **Running a command.** `cmd := abort.NewCmdAbort(o); cmd.SetOut(errBuf); cmd.SetErr(errBuf); cmd.SetArgs(args); err := cmd.ExecuteContext(ctx)`.
   - Always `SetArgs`: without it cobra takes `os.Args[1:]` of the test binary (C1).
   - **Do not install `o.PersistentPreRunE` unchanged.** In the e2e binary klog's flags are registered (`controller.go:164-168` → `utils/log/log.go:39-43`), so `PersistentPreRunE` would set klog's verbosity for the whole process, in-process controller included, to `o.KlogLevel` (0 by default). `SetOut`/`SetErr` on the command give the same redirection of cobra's `Error: …` line.
   - Set clients and streams before constructing the command (fact 4).
4. **`get rollout` and `status` through cobra install a signal handler** each time they run (`signals.SetupSignalHandler`, `cmd/signals/signal.go:10-19`): `signal.Notify` for SIGINT and SIGTERM plus a goroutine that never ends; after the first such signal the process no longer dies of it, and the second one calls `os.Exit(1)`. In a shared test binary that is a side effect on every other test. The layer below has none: `viewcontroller.New…`, `GetRolloutInfo`, `GetOptions.PrintRollout`, `StatusOptions.WatchStatus`, `get.Watch`, `ListOptions.PrintRolloutTable`, `PrintRolloutUpdates(ctx, …)` are exported and take a context or channels.
5. **`get experiment` through cobra never stops its informers** (`context.Background()`, `getexp.go:48-49`), with or without `--watch`.
6. **Objects no controller touches.** The e2e controller only sees objects that carry its instance-ID label, or, when it runs without an ID, objects that carry none (`controller/options.go:207-213`, `utils/controller/controller.go:314-327`; `E2ELabelValueInstanceID`, `settings.go:39`). `Common.ApplyManifestsOfAnotherInstance` (`common.go:560-565`) creates objects that it, and every other controller, leaves alone; it has four call sites in three e2e files. Such a Rollout, Experiment or AnalysisRun stays as written, which is what a test of a command that sends one patch wants.
   - A Rollout's status has to be written through the status subresource (`UpdateStatus`); the harness applies manifests with `kubectl apply` (`common.go:607-611`), which does not. Experiments and AnalysisRuns have no status subresource (fact 9), so their status can be in the manifest.
   - ReplicaSets, Deployments and Pods are acted on by the cluster's own controllers whatever the label: a ReplicaSet with `replicas: 0` stays as it is; one with replicas gets pods with generated names and real statuses.
   - A ClusterAnalysisTemplate is cluster-scoped: unique name per test, and `applyObjectAs` already registers its deletion (`common.go:600-602`).
7. **Failing a call of the command.** `FailControllerCalls` works in the transport of the controller's clients only (`controller.go:125-129`: "The tests' own clients do not go through it"). To fail a call of a command, either the command gets a client built from a rest config wrapped with a transport of the same kind (the type exists, `apicalls.go:326-328`, but is unexported and tied to the controller), or the failure is made real: `--as <user>` with a Role that allows `get` and not `patch` gives a 403 on the patch (not tried; it needs clients built from the config flags, not the shared ones).
8. **CRDs.** Only the argoproj ones, which CI has. No traffic-router CRD is involved in any of my files.

### 1.7 The golden output and the fixtures under `info/testdata`

1. `testdata.New…()` (`info/testdata/testdata.go:58-154`) reads every YAML file of one directory with strict decoding and returns typed objects. It sets every object's creation time, and the measurements' times, to **now − 7 days**: that is where every `7d` in the golden text comes from. Ages are computed with `timeutil.MetaNow()` (`info/info.go:43-45`), which `timeutil.SetNowTimeFunc` can pin (`utils/time/now.go:27`).
2. Six sets [probe: counted]:

   | Set | Namespace | Rollouts | ReplicaSets | Pods | Experiments | AnalysisRuns | Deployments |
   |---|---|---|---|---|---|---|---|
   | canary | jesse-test | 6: canary-demo, canary-demo-workloadRef (ref kind ReplicaSet), canary-demo-workloadRef-deploy (ref kind Deployment), canary-demo-pingpong, canary-demo-weights, canary-demo-weights-na | 3 | 6 | 0 | 0 | 1 |
   | blue-green | jesse-test | 1 | 3 | 6 | 0 | 0 | 0 |
   | experiment-analysis | jesse-test | 1 | 4 | 6 | 1 | 1 | 0 |
   | experiment-step | jesse-test | 1 | 3 | 7 | 1 | 1 | 0 |
   | rollout-invalid | default | 1 | 0 | 0 | 0 | 0 | 0 |
   | rollout-aborted | default | 1 | 2 | 1 | 0 | 1 | 0 |

   The six Rollouts of the canary set share one UID, so all three ReplicaSets belong to each of them.
3. **The golden text of `get` is a computation on those objects.** The command's path is: files → fakes → informers → listers → `info.NewRolloutInfo(ro, replicaSets, pods, experiments, analysisRuns, deployment)` → `GetOptions.PrintRollout(info)`. The last two take values and a writer. For the ten golden tests and two more Rollouts, `PrintRollout(NewRolloutInfo(…))` on the objects read from the files, with no client, gives byte for byte what the command prints through the fakes; the same for `PrintExperiment(NewExperimentInfo(…))` [probe P-E1: 12 of 12 equal]. Each set lives in one namespace, so the listers' namespace filter drops nothing.
4. The same holds for the other golden text:
   - `status --watch=false` prints `info.Status` and `info.Message` and decides its error from them (`status.go:67-72, 88-92`) [read];
   - `list rollouts` prints `PrintRolloutTable(list)`, `list experiments` `PrintExperimentTable(list)` (`lsro.go:83-103`, `lsexp.go:75-111`): exported methods on the list the API call returned [read].
5. What needs a live client in those tests is the rest: that the informers find the objects in the namespace; not-found from the lister; the list call's namespace and selector; the watch loops.
6. **A real cluster would not reproduce the golden text.** Pod names carry generated suffixes, pod and ReplicaSet statuses are written by the kubelet and the ReplicaSet controller, ages are real. A component test of `get` on a cluster can assert the status line, the strategy, the image lines with their tags, and one ReplicaSet row with its pods per revision; the exact table belongs to the pure tests.

### 1.8 What the informers of `get --watch`, `status --watch` and the view controller need [read]

1. `newViewController` (`vc.go:93-138`) builds a kube and an argoproj informer factory, both `WithNamespace(namespace)` and with resync 0, and six informers: ReplicaSets, Pods, Deployments (through its lister), Rollouts, Experiments, AnalysisRuns.
2. Against a real cluster that is: namespaced list and watch of `apps/v1` replicasets and deployments, `v1` pods, and `argoproj.io/v1alpha1` rollouts, experiments and analysisruns. No cluster-scoped call. No Jobs: the Job rows of the tree are read out of the AnalysisRun's measurements (`info/analysisrun_info.go:70-90`).
3. `Start(ctx)` (`vc.go:140-144`) starts both factories and waits for ReplicaSets, Pods, Experiments, AnalysisRuns, and for Rollouts in the rollout controller (`vc.go:69-72, 111-116`). **It does not wait for Deployments** (B7). The result of `WaitForCacheSync` is not looked at: if a list is forbidden or a CRD is missing, `Start` blocks for as long as the context lives.
4. Event handlers are on five informers, not on Deployments (`vc.go:131-135`). Every event enqueues the one key. `Run(ctx)` has one worker; it recomputes the whole info and calls the callbacks when the info differs from the last one by `reflect.DeepEqual` (`vc.go:156-181`). The Rollout's `resourceVersion` is in the info (`info/rollout_info.go:38`), so every write to the Rollout is a change; a change to a Pod or ReplicaSet is one only if it changes a field of the info.
5. `get rollout --watch` (`getro.go:64-86`): a callback sends each info into an unbuffered channel under a mutex; `Watch` prints at most every 200 ms and again on a one-second ticker; it ends on a signal or after `--timeout-seconds`. `status` with `--watch` (the default, `status.go:73-86`): `WatchStatus` prints a line when the text changes and returns on Healthy, Degraded, `--timeout` or a signal. `get experiment --watch` has no end (B8).
6. A test needs: real clients for the namespace; a context it cancels; and, to see a callback after the first, a write to the Rollout (an annotation is enough) or a change that alters the info.

### 1.9 What the API server would hold these tests' objects to [read: `manifests/crds/*.yaml`]

- Rollout: namespaced; subresources `status` and `scale`. `spec` has no required field; `strategy.blueGreen` requires `activeService`; a template's `spec` requires `containers`; `template.metadata` knows only `labels` and `annotations`.
- `status.pauseConditions[]` requires `reason` **and `startTime`**; `status.canary.currentStepAnalysisRunStatus` requires `name` and `status`. The promote tests write neither `startTime` nor `name`.
- Experiment: no status subresource; `spec.templates` required, each with `name`, `selector`, `template`. AnalysisRun: no status subresource; `spec.metrics` required, each with `name` and `provider`; a status, if present, requires `phase`. The retry and terminate tests use objects with an empty spec.
- ClusterAnalysisTemplate: cluster-scoped.
- Kubernetes refuses a Deployment or ReplicaSet whose pod template has `ephemeralContainers` (`k8s.io/kubernetes@v1.34.5/pkg/apis/core/validation/validation.go:6805-6807`), and one without a selector. TestSetImageWorkloadRef's Deployment has the first and lacks the second.
- By reading, then: most of the bare objects in these tests would not be accepted as they are. That does not matter for a component test, which would use manifests like the e2e ones, but it means no unit test here can be moved to a cluster object for object.

### 1.10 Callable today without any clientset [read]

- `promote.getPatches(rollout, skipCurrentStep, skipAllSteps, full) (spec, status, unified []byte)` (`promote.go:142-204`), `isInconclusive`.
- `set.newRolloutSetImage(un, container, image)` (`setimg.go:117-143`).
- `undo.equalIgnoreHash(ro, rs)`, `getRolloutPatch(template, nil)`, `revision(obj)`, `extractLabelSelector(map)`, and `listReplicaSets(ro, getRSList)`, which already takes the list call as a function (`undo.go:179-286`).
- `create.isJSON`, `unmarshal`, `(*CreateAnalysisRunOptions).ParseArgFlags` (`create.go:121-138, 366-380`).
- `lint.(*LintOptions).lintResource(path)` and its helpers (`lint.go:68-316`).
- `list.newRolloutInfo(ro)`, `(*rolloutInfo).String`, `(*ListOptions).PrintRolloutTable`, `PrintExperimentTable`, `ListOptions()`.
- `get.(*GetOptions).PrintRollout`, `PrintRolloutTree`, `PrintExperiment`, `PrintReplicaSetInfo`, `PrintAnalysisRunInfo`, `Watch(stopCh, updates, callback)`, `WatchRollout`, `WatchExperiment`.
- `status.(*StatusOptions).WatchStatus(stopCh, updates)`.
- `version.PrintVersion(out, short)`.
- Everything in `info`.
- Every command up to the point where it obtains a client: usage, argument and flag checks (the 38 tests of P-E7).

## 2. One row per test

Three things hold for every row and are not repeated in it.
- **"Existing e2e" can only mean a function**, never a command: the harness executes no cobra command of the plugin (fact 5). Where a row says an e2e test shows the behaviour, it is through `promote.PromoteRollout`, `abort.AbortRollout`, `retry.RetryRollout`, `undo.RunUndoRollout`, `restart.RestartRollout`, the view controller or `WatchStatus`.
- **No [gap]** (see "How to read this").
- **G-U** is the group of tests that are pure once `NewFakeArgoRolloutsOptions()` is replaced by options with buffers and no client (section 3).

### `cmd/cmd_test.go` (1)

| # | Test (line, body lines) | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks [ran] | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| R1 | :12 TestCmdArgoRolloutsCmdUsage (13) | The root command without a subcommand returns an error, prints nothing on stdout and a usage text naming `kubectl-argo-rollouts COMMAND` on stderr. The test does not call `SetArgs`, so the command parses the test binary's own arguments (C1). | R, O | nothing; no client is obtained | `NewCmdArgoRollouts` (`cmd/cmd.go:48-80`: only this test, and with it the constructor of `dashboard`, `cmd/dashboard/dashboard.go:21-29, 52-56`), `UsageErr` | no | PURE (helper only), G-U, with `SetArgs([]string{})` added |

### `cmd/abort/abort_test.go` (3)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| AB1 | :17 TestAbortCmdUsage (14) | `abort` without a name: error, usage on stderr, nothing on stdout. | R, O | nothing | `NewCmdAbort` (`abort.go:42-44` only this test) | no | PURE (helper only), G-U |
| AB2 | :32 TestAbortCmd (34) | `abort guestbook` sends a patch whose body is `{"status":{"abort":true}}` and prints `rollout 'guestbook' aborted`. Neither the subresource nor the namespace of the patch is looked at; the Rollout is in namespace `test`, the patch asks for `default` (C2). | P, O | a reactor that answers every patch | `AbortRollout` (`abort.go:62-70`); `abort.go:52, 54` only this test | yes, for the patch and its effect: `AbortRollout` has 26 call sites; e.g. TestRolloutAbortRetryPromote (`fn:35`) waits for Degraded after it and lists the event `RolloutAborted` (`fn:75-76, :107`). Not for the printed line or the loop over several names | COVERED; the printed line is a row of CP-K1 |
| AB3 | :67 TestAbortCmdError (14) | For a name that does not exist the command returns the NotFound error, prints `Error: rollouts.argoproj.io "doesnotexist" not found` on stderr and nothing on stdout. Both patches are tried (status subresource, then the object). | R, O | nothing: a real API server answers the same (inference) | `AbortRollout` fallback (`abort.go:66-68` only this test), `abort.go:49-51` only this test | no | COMPONENT CP-K1 (not-found row) |

### `cmd/completion/completion_test.go` (5)

All five use `github.com/tj/assert` and build `NewCmdCompletion` alone, so `cmd.Root()` is the completion command itself and the script generated is the one for a root named `completion`.

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| CO1 | :12 TestShellNotFound (18) | An unknown shell name is refused with `invalid argument "does-not-exist" for "completion"`. The two "empty" assertions on the buffers cannot fail (C6). | R | nothing | cobra's `ExactValidArgs`; no block of `completion.go:55-66` is executed | no | PURE (helper only), G-U |
| CO2 | :31 TestFish (16) | `completion fish` writes a script containing "fish completion" to stdout. | O | nothing | `completion.go:61-62` only this test | no | PURE (helper only), G-U |
| CO3 | :48 TestBash (16) | The same for bash. | O | nothing | `completion.go:57-58` only this test | no | PURE (helper only), G-U |
| CO4 | :65 TestZsh (16) | The same for zsh. | O | nothing | `completion.go:59-60` only this test | no | PURE (helper only), G-U |
| CO5 | :82 TestPowershell (16) | The same for powershell. | O | nothing | `completion.go:63-64` only this test | no | PURE (helper only), G-U |

### `cmd/create/create_test.go` (19)

Every test here first runs `createOptions.DynamicClientset()` (`create.go:80` or `:247`), whether or not it then calls the API. CR5 does not call `SetArgs` (C1).

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| CR1 | :20 TestCreateRollout (13) | `create -f examples/rollout-canary.yaml` creates the Rollout and prints `rollout.argoproj.io/rollout-canary created`. | O (that a create happened is not looked at) | nothing | `createResource` (`create.go:180-191` only this test) | no | COMPONENT CP-K2 |
| CR2 | :34 TestCreateExperiment (13) | The same for `examples/experiment-with-analysis.yaml`: `experiment.argoproj.io/experiment-with-analysis created`. | O | nothing | `create.go:168-179` only this test | no | COMPONENT CP-K2 |
| CR3 | :48 TestCreateAnalysisTemplate (13) | The same for a YAML AnalysisTemplate: `analysistemplate.argoproj.io/pass created`. | O | nothing | `createResource`; no block of its own (CR13 shares it) | no | COMPONENT CP-K2 |
| CR4 | :62 TestCreateAnalysisRun (13) | The same for an AnalysisRun file with `generateName`: the line is `analysisrun.argoproj.io/ created`, with an empty name, because the fake does not generate one. | O | nothing; on a real server the name would be generated and printed (inference) | `create.go:216-227` only this test | no | COMPONENT CP-K2 |
| CR5 | :76 TestCreateAnalysisRunUsage (12) | `create analysisrun` with neither `--from` nor `--from-file` fails with `one of --from or --from-file must be specified`. | R, O | nothing; no API call [probe P-E7b] | `create.go:248-257` | no | PURE after extraction, G-CR1 |
| CR6 | :89 TestCreateAnalysisRunMultipleFromSources (13) | With both flags, the same error. | R, O | nothing; no API call | as CR5; no block of its own | no | PURE after extraction, G-CR1 |
| CR7 | :103 TestCreateAnalysisRunUnresolvedArg (13) | A template with an argument and no `-a` for it: `args.foo was not resolved`. | R, O | nothing; no API call | `getAnalysisTemplate` from a file, `analysisutil.NewAnalysisRunFromUnstructured` (in `utils/analysis`) | no | PURE after extraction, G-CR1 |
| CR8 | :117 TestCreateAnalysisRunBadArg (13) | `-a bad-syntax`: `arguments must be in the form NAME=VALUE`. | R, O | nothing; no API call | `ParseArgFlags` (`create.go:366-380`) | no | PURE (is): `ParseArgFlags` on a struct literal |
| CR9 | :131 TestCreateAnalysisRunDefaultGenerateName (13) | Without `--name` the run is created (with `generateName` = template name + `-`, which the test cannot see: the line it asserts is `analysisrun.argoproj.io/ created`). | O | nothing | `create.go:285-292` | no | PURE after extraction, G-CR1 (the generateName); the printed generated name is a row of CP-K2 |
| CR10 | :145 TestCreateAnalysisRunName (13) | `--name my-run`: `analysisrun.argoproj.io/my-run created`. | O | nothing | as CR9 | no | PURE after extraction, G-CR1; a row of CP-K2 |
| CR11 | :159 TestCreateAnalysisRunNameNotSpecified (14) | A template file without a name and no `--name`: `name is invalid`. | R, O | nothing; no API call | `create.go:295-297` only this test | no | PURE after extraction, G-CR1 |
| CR12 | :174 TestCreateAnalysisRunWithInstanceID (20) | `--instance-id test` puts the instance-ID label on the AnalysisRun that is created, and exactly one API call is made. | A, P | nothing | `create.go:303-308` only this test | no | PURE after extraction, G-CR1 (the label is on the object the function returns); a row of CP-K2 for the one call |
| CR13 | :195 TestCreateJSON (13) | A JSON file is accepted like a YAML one. | O | nothing | `isJSON`, `unmarshal` (`create.go:131-135` only this test) | no | PURE (is): `unmarshal`; a row of CP-K2 |
| CR14 | :209 TestCreateAnalysisRunFromTemplateInCluster (22) | `--from pass` reads the AnalysisTemplate from the namespace and creates the run. | O | nothing | `getAnalysisTemplate` (`create.go:332-334`) | no | COMPONENT CP-K2 |
| CR15 | :232 TestCreateAnalysisRunFromTemplateNotFoundInCluster (14) | `--from pass` with no such template: `analysistemplates.argoproj.io "pass" not found`. | R, O | nothing | `create.go:272-274` only this test | no | COMPONENT CP-K2 |
| CR16 | :247 TestCreateAnalysisRunFromClusterTemplateInCluster (20) | `--global --from pass` reads a ClusterAnalysisTemplate and creates the run. | O | a cluster-scoped object: unique name and clean-up on a shared cluster | `getClusterAnalysisTemplate` (`create.go:350-352`) | no | COMPONENT CP-K2 |
| CR17 | :268 TestCreateAnalysisRunFromClusterTemplateNotFoundInCluster (14) | The same with no such template: `clusteranalysistemplates.argoproj.io "pass" not found`. | R, O | nothing | `create.go:267-269` only this test | no | COMPONENT CP-K2 |
| CR18 | :283 TestCreateAnalysisRunFromClusterTemplateBadArg (13) | As CR8 with `--global`. `ParseArgFlags` fails before `--global` is looked at (`create.go:258-265`). | R, O | nothing; no API call | no block of its own | no | DROP: the same path as CR8 |
| CR19 | :297 TestCreateAnalysisFromClusterTemplateRunUnresolvedArg (13) | As CR7 with a ClusterAnalysisTemplate file. | R, O | nothing; no API call | `getClusterAnalysisTemplate` from a file (`create.go:352-362` only this test) | no | PURE after extraction, G-CR1 |

### `cmd/get/get_test.go` (16)

GE7–GE16 compare the whole output with golden text (trailing blanks stripped). All run with `--no-color`: the ANSI colouring is executed by no test (B12).

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| GE1 | :40 TestGetUsage (9) | `get` without a subcommand returns an error. Nothing else is asserted. | R | nothing | `get.go:115-117` only this test | no | PURE (helper only), G-U |
| GE2 | :50 TestGetRolloutUsage (12) | `get rollout` without a name: error, and the usage lists the aliases `rollout, ro, rollouts`. | R, O | nothing | `getro.go:48-50` only this test | no | PURE (helper only), G-U |
| GE3 | :63 TestGetExperimentUsage (12) | The same for `get experiment` and `experiment, exp, experiments`. | R, O | nothing | `getexp.go:43-45` only this test | no | PURE (helper only), G-U |
| GE4 | :76 TestRolloutNotFound (13) | `get rollout does-not-exist`: `Error: rollout.argoproj.io "does-not-exist" not found` (the lister's wording, singular), nothing on stdout. | R, O | nothing; the error comes from the informer cache on a cluster too | `GetRolloutInfo` (`vc.go:190-194`), `getro.go:58-61` | no | COMPONENT CP-K5 |
| GE5 | :90 TestWatchRolloutNotFound (13) | The same with `-w`. The error returns before `Watch` is looked at (`getro.go:58-62`). | R, O | nothing | no block of its own | no | DROP: the same path as GE4 |
| GE6 | :104 TestWatchBlueGreenRollout (13) | `get rollout … --watch --timeout-seconds 10` returns without an error after ten seconds. The output is not looked at. 10.1 s [ran]. | R | nothing | the watch branch (`getro.go:64-86`) and `Watch`/`WatchRollout`/`Clear` (`getro.go:97-125`, `get.go:133-136`): only this test | no. The harness runs the view controller with `status.WatchStatus`, not with `get.Watch` | COMPONENT CP-K5 (watch row); `Watch` itself takes channels and can be tested PURE |
| GE7 | :118 TestGetBlueGreenRollout (44) | The header (name, namespace, status, message, strategy, images with their tags, replica counts) and the tree (revisions newest first, one ReplicaSet each with `preview` / `stable,active`, its pods with `ready:n/m`) of the blue-green set. | O | the object set of the files (fact 7.6) and the clock (ages) | `NewRolloutInfo`, `PrintRollout` and below | no (printed on failure only) | PURE (is), G-GE1 |
| GE8 | :163 TestGetBlueGreenRolloutScaleDownDelay (47) | A ReplicaSet with a scale-down deadline four hours ahead shows `delay:3h59m`; without its hash label it loses the `preview` tag. | O | as GE7 | `ScaleDownDelay` | no | PURE (is), G-GE1 |
| GE9 | :211 TestGetBlueGreenRolloutScaleDownDelayPassed (47) | A deadline in the past shows `delay:passed`. | O | as GE7 | `info/replicaset_info.go:139-141` only this test | no | PURE (is), G-GE1 |
| GE10 | :259 TestGetCanaryRollout (47) | The canary set: `Step: 0/8`, `SetWeight: 20`, `ActualWeight: 0`, a canary pod in `ImagePullBackOff` with a warning icon, the scaled-down ReplicaSet. | O | as GE7 | as GE7 | no | PURE (is), G-GE1 |
| GE11 | :307 TestGetCanaryPingPongRollout (47) | With ping-pong, the ReplicaSets and images carry `canary,ping` and `stable,pong`. | O | as GE7 | `getro.go:227-234` only this test | no | PURE (is), G-GE1 |
| GE12 | :355 TestExperimentRollout (57) | A revision with a ReplicaSet, an Experiment with its two ReplicaSets and pods, and an AnalysisRun with its counts (`✔ 4,✖ 4,? 1,⚠ 1`) and eight Job rows. | O | as GE7 | `getro.go:254-256, 260-265` only this test | no | PURE (is), G-GE1 |
| GE13 | :413 TestGetExperiment (28) | `get experiment`: header and tree of one Experiment. | O | as GE7 | `PrintExperiment`, `PrintExperimentTree` and the body of `get experiment` (`getexp.go:46-57, 66, 98-122`): only this test | no | PURE (is), G-GE1 (`PrintExperiment(NewExperimentInfo(…))`); the command's path is a row of CP-K5 |
| GE14 | :442 TestGetRolloutWithExperimentJob (49) | An Experiment whose AnalysisRun has a Job: the Job row, and the image tagged `Σ:canary-preview`. | O | as GE7 | `getexp.go:136-140`, `info/experiment_info.go:74-76` only this test | no | PURE (is), G-GE1 |
| GE15 | :492 TestGetInvalidRollout (32) | A Rollout with an InvalidSpec condition: Degraded, the message, an empty `Step:`, no images, a tree of one line. | O | as GE7 | as GE7 | no | PURE (is), G-GE1 |
| GE16 | :525 TestGetAbortedRollout (39) | An aborted Rollout: Degraded with `RolloutAborted: …`, the failed AnalysisRun with `✖ 1`. | O | as GE7 | as GE7 | no | PURE (is), G-GE1 |

### `cmd/lint/lint_test.go` (2)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| LI1 | :12 TestLintValidRollout (35; 14) | Fourteen manifests (YAML and JSON; Rollouts alone and with their Services, Ingresses, VirtualServices; a workloadRef) pass. The "stdout is empty" assertion cannot fail (C7). | R | nothing; no client is obtained | `lintResource` and its helpers; 19 blocks of `lint.go` only this test | no | PURE (helper only), G-U; or `lintResource(path)` on a literal |
| LI2 | :48 TestLintInvalidRollout (67; 9) | Nine manifests fail, each with its exact first error: both surge values zero, a missing selector, an unknown field, Service selectors that do not match the Rollout (canary, ping-pong, SMI), an experiment weight with nginx. | R, O | nothing | `lint.go:103-105, 126-131, 226-234` only this test | no | PURE (helper only), G-U |

### `cmd/list/list_test.go` (10)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| LS1 | :79 TestListCmdUsage (13) | `list` without a subcommand: error and the usage text. | R, O | nothing | `list.go:42-44` only this test | no | PURE (helper only), G-U |
| LS2 | :93 TestListRolloutsCmdUsage (10) | `UsageString()` of `list rollouts` has the use line and the aliases `rollouts, ro, rollout`. The command is not executed. | R | nothing | constructor only | no | PURE (helper only), G-U |
| LS3 | :104 TestListExperimentsCmdUsage (10) | The same for `list experiments` and `experiments, exp, experiment`. | R | nothing | constructor only | no | PURE (helper only), G-U |
| LS4 | :115 TestListRolloutsNoResources (13) | With no Rollout: `No resources found.` on stderr, nothing on stdout, no error. | O | nothing | `PrintRolloutTable` (`lsro.go:84-87` only this test) | no | PURE (is): `PrintRolloutTable(&RolloutList{})`, G-LS1 |
| LS5 | :129 TestListCanaryRollout (19) | One canary Rollout gives the header and the line `can-guestbook  Canary  Progressing  1/3  10  1/4  5  3  2`, exact to the column. | O | a Rollout with a status and no controller; the namespace through `tf.WithNamespace` | `newRolloutInfo`, `String`, `PrintRolloutTable` | no | PURE (is), G-LS1 |
| LS6 | :149 TestListBlueGreenResource (19) | A blue-green Rollout: strategy `BlueGreen`, step and weight `-`. | O | as LS5 | as LS5 | no | PURE (is), G-LS1 |
| LS7 | :169 TestListNamespaceAndTimestamp (18) | `--all-namespaces --timestamps` adds the `TIMESTAMP` and `NAMESPACE` columns to the header and the namespace to the Rollout's line (two `Contains` checks; the timestamp itself is not compared). | O | as LS5 | `lsro.go:50-52, 90-95`, `roline.go:90-98` only this test | no | PURE (is), G-LS1 (the columns); that the list call covers all namespaces is a row of CP-K6 |
| LS8 | :188 TestListWithWatch (53) | With `--watch`: after the table, a line is printed for a Rollout only when its columns differ from the last line printed for it (four events, one new line); when the watch ends and cannot be opened again, the command returns that error after six attempts a second apart. 6.1 s [ran]. | O, R | a hand-fed watch, and an injected error on every later watch call | `PrintRolloutUpdates` (`lsro.go:106-168`: only this test), `key` (`roline.go:80-85`) | no | PURE after extraction, G-LS2 (which lines are printed). The six retries have no cluster form; see "Not determined" |
| LS9 | :261 TestListExperimentsNoResources (13) | With no Experiment: `No resources found.` on stderr. | O | nothing | `lsexp.go:49-51, 76-79` only this test | no | PURE (is): `PrintExperimentTable`, G-LS1 |
| LS10 | :275 TestListExperiments (24) | Two Experiments in two namespaces with `--all-namespaces`: namespace column, `DURATION` `3h` and `REMAINING` `119m` for the one that has a duration and became available an hour ago, `-` for the other; `AGE` `7d`. | O | the clock (remaining time and age are read from `timeutil`) | `PrintExperimentTable` (13 blocks of `lsexp.go:47-110` only this test) | no | PURE (is), G-LS1; a row of CP-K6 |

### `cmd/pause/pause_test.go` (3)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| PA1 | :17 TestPauseCmdUsage (14) | `pause` without a name: error and usage. | R, O | nothing | `pause.go:30-32` only this test | no | PURE (helper only), G-U |
| PA2 | :32 TestPauseCmd (32) | `pause guestbook` sends the patch `{"spec":{"paused":true}}` and prints `rollout 'guestbook' paused`. | P, O | a reactor that answers the patch | `pause.go:36-42` (`:40, :42` only this test) | partly: three e2e tests send the same body by hand and assert what the controller does with it (`can:852` at `:893`, `dur:66` at `:80`, `dur:482` at `:490`). None goes through the plugin | COMPONENT CP-K1 |
| PA3 | :65 TestPauseCmdError (14) | A name that does not exist: the NotFound error on stderr, nothing on stdout. | R, O | nothing | `pause.go:37-39` only this test | no | COMPONENT CP-K1 (not-found row) |

### `cmd/promote/promote_test.go` (16)

The reactors of PR6–PR9 and PR16 unmarshal whatever patch arrives into a Rollout and copy fields out of it; they do not merge. What that makes of the assertions is in C3–C5.

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| PR1 | :20 TestPromoteCmdUsage (14) | `promote` without a name: error and usage. | R, O | nothing | `promote.go:63-65` only this test | no | PURE (helper only), G-U |
| PR2 | :35 TestPromoteUseBothSkipFlagError (13) | `--skip-current-step` with `--skip-all-steps` is refused before anything is read. | R, O | nothing; no client is obtained | `promote.go:66-68` only this test | no | PURE (helper only), G-U |
| PR3 | :48 TestPromoteSkipFlagOnBlueGreenError (24) | `-a` on a blue-green Rollout: `Cannot skip steps of a bluegreen rollout…`. | R, O | nothing | `PromoteRollout` (`promote.go:103-105` only this test) | no (the harness never sets a skip flag) | PURE after extraction, G-PR2 |
| PR4 | :72 TestPromoteSkipFlagOnNoStepCanaryError (24) | `-c` on a canary without steps: `Cannot skip steps of a rollout without steps`. | R, O | nothing | `promote.go:106-108` only this test | no | PURE after extraction, G-PR2 |
| PR5 | :97 TestPromoteNoStepCanary (24) | Promoting a canary without steps that is not paused succeeds and prints something. That no patch is sent is not asserted. | O | nothing | `getPatches` default branch with a nil step index | no | PURE (is), G-PR1 (row: no status patch, no spec patch) |
| PR6 | :122 TestPromoteCmdSuccesSkipAllSteps (49) | `-a` on a canary with two steps sends a patch with `currentStepIndex: 2`. | P, O | a reactor | `getPatches` (`promote.go:157-159` only this test) | no | PURE (is), G-PR1 |
| PR7 | :172 TestPromoteCmdSuccesFirstStepWithSkipFirstStep (49) | `-c` with no step index recorded sends `currentStepIndex: 1`. | P, O | a reactor | `promote.go:145-154` only this test | no | PURE (is), G-PR1 |
| PR8 | :222 TestPromoteCmdSuccesFirstStep (49) | A plain promote of a canary with steps and no pause condition sends `currentStepIndex: 1`: it moves one step on. | P, O | a reactor | `promote.go:195-197` only this test | yes, for the effect: TestCanaryPromoteFull (`fn:122`) promotes during an analysis step (`:180`) and finds the Rollout paused at the next step (`:182`) | PURE (is), G-PR1 |
| PR9 | :272 TestPromoteCmdSuccessDoNotGoPastLastStep (52) | At the last step index (2 of 2) the patch keeps the index at 2. | P, O | a reactor | `getPatches` | no | PURE (is), G-PR1 |
| PR10 | :325 TestPromoteCmdSuccessUnpause (44) | A Rollout with `spec.paused` and a pause condition gets the patch `{"spec":{"paused":false}}`. That the pause conditions are cleared is not shown (C3). | P, O | a reactor; a pause condition without `startTime`, which the CRD refuses (fact 9) | `getPatches` default branch | partly: every `PromoteRollout()` at a pause step clears the pause conditions on a real cluster (e.g. `fn:170`, then step index 1 at `:176-178`). None promotes a Rollout that has `spec.paused` | PURE (is), G-PR1 (both patches, exactly); the effect of the two patches together is a row of CP-K1 |
| PR11 | :370 TestPromoteCmdPatchError (34) | A patch that fails with an error other than NotFound is returned as it is and nothing is printed. | R, O | an injected error on `patch rollouts/status` | `PromoteRollout` (`promote.go:120-124` only this test) | no | COMPONENT CP-K1 (forbidden row), if making the failure with RBAC is acceptable; else DROP: a fault cannot be put on a command's call (fact 6.7) |
| PR12 | :405 TestPromoteCmdNotFoundError (13) | A name that does not exist: the NotFound error of the Get. | R, O | nothing | `promote.go:99-101` only this test | no | COMPONENT CP-K1 (not-found row) |
| PR13 | :419 TestPromoteCmdFull (37) | `--full` when stable and current hash differ sends `{"status":{"promoteFull":true}}` and prints `fully promoted`. | P, O | a reactor | `getPatches` full branch | yes, for the effect: TestCanaryPromoteFull (`fn:187-190`: Healthy, no new AnalysisRun) and TestBlueGreenPromoteFull (`fn:194`, `:241-244`) | PURE (is), G-PR1 |
| PR14 | :457 TestPromoteCmdAlreadyFullyPromoted (36) | `--full` when the hashes are equal sends no patch at all and still prints `fully promoted`. | A (absence), O | a reactor that fails the test on any patch | `getPatches` full branch | no | PURE (is), G-PR1 (row: both patches nil) |
| PR15 | :494 TestPromoteCmdFullWithSpecPaused (67) | `--full` on a Rollout with `spec.paused`: the promote-full patch is among the patches sent. That the unpause patch is sent is not asserted (C4). | P, O | a reactor | `promote.go:161-163` only this test | no | PURE (is), G-PR1 (row: unpause and promote-full) |
| PR16 | :562 TestPromoteInconclusiveStep (65) | Named for a canary paused by an inconclusive step analysis. What it asserts holds for any promote of a paused Rollout (C5). | P, O | a reactor; a status the CRD refuses (pause condition without `startTime`, step analysis status without `name`) | `isInconclusive`, `getPatches` (`promote.go:176-182` only this test) | no: TestCanaryInlineAnalysisInvalidImageJob (`an:914`) reaches Paused on an inconclusive step and does not promote | PURE (is), G-PR1 (row: the exact status patch, with `controllerPause:false` and the next index); the effect needs the controller: SCENARIO SC-K1 |

### `cmd/restart/restart_test.go` (6)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| RS1 | :19 TestRestartCmdUsage (14) | `restart` without a name: error and usage. | R, O | nothing | `restart.go:44-46` only this test | no | PURE (helper only), G-U |
| RS2 | :34 TestRestartInvalidIn (11) | `--in not-valid-time` makes the command **panic** (B5). | R (panic) | nothing; no client is obtained | `restart.go:50-51` only this test | no | PURE (helper only), G-U; a row of G-RS1 if the parsing is extracted |
| RS3 | :46 TestRestartCmdSuccessSetNow (38) | Without `--in`, the patch sets `spec.restartAt` to the current time in UTC, RFC 3339 to the second, and the command prints `restarts in 0s`. | P, O | a reactor; the time comes from `o.Now`, which the test sets (no clock needed on a cluster either) | `restart.go:47-63`, `RestartRollout` (`:73-81`) | partly: `RestartRollout(…, nil)` at `fn:292, :363, :1158`; TestRolloutRestart (`fn:247`) asserts that pods are replaced within `maxUnavailable`. The time is taken inside the function there (`restart.go:75-78`, a block no unit test executes) | PURE after extraction, G-RS1; the patch reaching a real object is a row of CP-K1 |
| RS4 | :85 TestRestartCmdSuccessSetIn10Minutes (38) | `--in 10m` sets `restartAt` ten minutes ahead and prints `restarts in 10m`. | P, O | as RS3 | `restart.go:53` only this test | no | PURE after extraction, G-RS1; a row of CP-K1 |
| RS5 | :124 TestRestartCmdPatchError (26) | A failing patch is returned as it is; nothing is printed. | R, O | an injected error on `patch rollouts` | `restart.go:60-62` | no | COMPONENT CP-K1 (forbidden row) or DROP, as PR11 |
| RS6 | :151 TestRestartCmdNotFoundError (14) | A name that does not exist: the NotFound error. | R, O | nothing | as RS5 | no | COMPONENT CP-K1 (not-found row) |

### `cmd/retry/retry_test.go` (7)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| RT1 | :17 TestRetryCmdUsage (13) | `retry` without a subcommand: error and usage. | R, O | nothing | `retry.go:48-50` only this test | no | PURE (helper only), G-U |
| RT2 | :31 TestRetryRolloutCmdUsage (14) | `retry rollout` without a name: usage with the aliases `rollout, ro, rollouts`. | R, O | nothing | `retry.go:66-68` only this test | no | PURE (helper only), G-U |
| RT3 | :46 TestRetryExperimentCmdUsage (14) | The same for `retry experiment`. | R, O | nothing | `retry.go:106-108` only this test | no | PURE (helper only), G-U |
| RT4 | :61 TestRetryRolloutCmd (34) | `retry rollout guestbook` sends `{"status":{"abort":false}}` and prints `rollout 'guestbook' retried`. Subresource and namespace are not looked at (C2). | P, O | a reactor | `RetryRollout` (`retry.go:86-94`); `:76, :78` only this test | yes, for the patch and its effect: TestRolloutAbortRetryPromote (`fn:77-78`: Paused again, the canary pod back); 7 call sites | COVERED; the printed line is a row of CP-K1 |
| RT5 | :96 TestRetryRolloutCmdError (14) | A name that does not exist: NotFound, after both patches are tried. | R, O | nothing | `retry.go:73-75, 90-92` only this test | no | COMPONENT CP-K1 (not-found row) |
| RT6 | :111 TestRetryExperimentCmd (34) | `retry experiment guestbook` sends `{"status":null}` and prints `experiment 'guestbook' retried`. | P, O | a reactor | `RetryExperiment` (`retry.go:126-129`); `:116, :118` only this test | no | COMPONENT CP-K1 |
| RT7 | :146 TestRetryExperimentCmdError (14) | A name that does not exist: `experiments.argoproj.io "doesnotexist" not found`. | R, O | nothing | `retry.go:113-115` only this test | no | COMPONENT CP-K1 (not-found row) |

### `cmd/set/set_test.go` (8)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| SE1 | :39 TestSetCmdUsage (14) | `set` without a subcommand: error and usage. | R, O | nothing | `set.go:23-25` only this test | no | PURE (helper only), G-U |
| SE2 | :54 TestSetImageCmdUsage (21) | Four wrong argument lists (none, a name only, no `=`, three `=`) each return an error. The text is only checked for the first (C8). | R, O | nothing; no client is obtained | `setimg.go:41-43, 46-48` only this test | no | PURE (helper only), G-U |
| SE3 | :76 TestSetImageCmd (64) | `set image guestbook guestbook=IMG` changes the image of the container of that name among the init containers, containers and ephemeral containers, leaves the others, and prints `rollout "guestbook" image updated`. | P, O | nothing for the logic; ephemeral containers in a template are stored for a Rollout and refused by Kubernetes for the ReplicaSet made from it (fact 9; inference) | `newRolloutSetImage`, `SetImage` | no (the harness changes images with its own patch) | PURE (is), G-SE1; the stored result on a real Rollout is a row of CP-K3 |
| SE4 | :141 TestSetImageCmdStar (63) | `*=IMG` changes every container of the three lists. | P, O | as SE3 | as SE3 | no | PURE (is), G-SE1 |
| SE5 | :204 TestSetImageCmdRolloutNotFound (15) | A Rollout that does not exist: the NotFound error. | R, O | nothing | `setimg.go:86-88` only this test | no | COMPONENT CP-K3 (not-found row) |
| SE6 | :220 TestSetImageCmdContainerNotFound (33) | A container name that is in none of the lists: `unable to find container named "typo"`, and nothing is written. | R, O | nothing | `setimg.go:110-112, 139-141` only this test | no | PURE (is), G-SE1 |
| SE7 | :254 TestSetImageConflict (49) | When the update is answered with a conflict once, the command reads and updates again and succeeds. | R, O | an injected conflict on `update rollouts` | the retry loop (`setimg.go:54-63`; `:57-58` only this test) | no | PURE after extraction, G-SE2. Five conflicts in a row end in a nil pointer panic (B2) |
| SE8 | :304 TestSetImageWorkloadRef (80) | For a Rollout with a `workloadRef`, the image is changed in the referenced Deployment, not in the Rollout, and the line says `deployment "guestbook" image updated`. | P, O | a Deployment the API server would refuse (ephemeral containers in the template, no selector) | `SetImage` (`setimg.go:93-107` only this test) | no | COMPONENT CP-K3 |

### `cmd/status/status_test.go` (9)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| ST1 | :18 TestStatusUsage (10) | `status` without a name returns an error. | R | nothing | `status.go:52-54` only this test | no | PURE (helper only), G-U |
| ST2 | :29 TestStatusRolloutNotFound (14) | `status does-not-exist --watch=false`: `Error: rollout.argoproj.io "does-not-exist" not found`. | R, O | nothing | `status.go:62-65`, `GetRolloutInfo` | no | COMPONENT CP-K5 (not-found row) |
| ST3 | :44 TestWatchStatusRolloutNotFound (14) | The same with the watch on. The error returns before the watch flag is looked at (`status.go:62-67`). | R, O | nothing | no block of its own | no | DROP: the same path as ST2 |
| ST4 | :59 TestStatusBlueGreenRollout (17) | Without watch, a paused Rollout prints `Paused - BlueGreenPause` and the command succeeds. | O, R | the fixture objects | `status.go:67-72` (`:70-72, :94` only this test), `NewRolloutInfo` | no | PURE after extraction, G-ST1 |
| ST5 | :77 TestStatusInvalidRollout (17) | A Degraded Rollout prints `Degraded` and the command fails with `The rollout is in a degraded state with message: InvalidSpec: …`. | O, R | as ST4 | `status.go:68-69, 88-89` | no | PURE after extraction, G-ST1 |
| ST6 | :95 TestStatusAbortedRollout (17) | The same for an aborted Rollout and its `RolloutAborted: …` message. | O, R | as ST4 | as ST5; no block of its own | no | PURE after extraction, G-ST1 |
| ST7 | :113 TestWatchAbortedRollout (17) | With watch, a Rollout that is already Degraded prints `Degraded - <message>` once and the command fails with the degraded error. | O, R | informers that deliver the first state | `WatchStatus` (`status.go:103-141`), `status.go:73-86` | partly: `WatchRolloutStatus("Healthy")` (`fn:1154, :1159, :1487`) shows `WatchStatus` returning on Healthy with real informers; nothing shows Degraded or the printed line | PURE (is), G-ST2: `WatchStatus` with a channel fed by the test |
| ST8 | :131 TestWatchTimeoutRollout (17) | `--timeout=1s` on a Rollout that stays Paused prints `Paused - BlueGreenPause` and fails with `Rollout status watch exceeded timeout`. 1.1 s [ran]. | O, R | informers; one real second | `status.go:90-92, 108-112, 137-138` only this test | no | PURE (is), G-ST2 (`WatchStatus` returns "" at the timeout), and G-ST1 for the error |
| ST9 | :164 TestWatchStatusUpdateAfterDone (28) | A Rollout update that arrives after the watch has seen Degraded prints nothing more and does not panic in the half second after the command returned. It is the regression test of commit `66e41834` (send on a closed channel). 1.1 s [ran]. | O, absence of a panic | informers and a write that makes a watch event at a chosen moment | the informers' update handler (`vc.go:122-124`: only this test executes it) | no; the harness's own `WatchRolloutStatus` still closes the channel (fact 5) | COMPONENT CP-K5 (row: updates keep coming while and after the watch ends). On a cluster a panic would end the whole test binary; see "Not determined" |

### `cmd/terminate/terminate_test.go` (7)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| TE1 | :17 TestTerminateCmdUsage (13) | `terminate` without a subcommand: error and usage. | R, O | nothing | `terminate.go:44-46` only this test | no | PURE (helper only), G-U |
| TE2 | :31 TestTerminateAnalysisCmdUsage (14) | `terminate analysisrun` without a name: usage with the aliases. | R, O | nothing | `terminate.go:63-65` only this test | no | PURE (helper only), G-U |
| TE3 | :46 TestTerminateExperimentCmdUsage (14) | The same for `terminate experiment`. | R, O | nothing | `terminate.go:92-94` only this test | no | PURE (helper only), G-U |
| TE4 | :61 TestTerminateAnalysisRunCmd (34) | `terminate analysisrun guestbook` sends `{"spec":{"terminate":true}}` and prints `analysisRun 'guestbook' terminated`. | P, O | a reactor | `terminate.go:69-75` (`:73, :75` only this test) | partly: TestAnalysisRunTerminatedBeforeFirstMeasurement (`ac:463`) sends the same body by hand (`:476`) and asserts `Run Terminated` (`:480`) | COMPONENT CP-K1 |
| TE5 | :96 TestTerminateAnalysisRunCmdError (14) | A name that does not exist: `analysisruns.argoproj.io "doesnotexist" not found`. | R, O | nothing | `terminate.go:70-72` only this test | no | COMPONENT CP-K1 (not-found row) |
| TE6 | :111 TestTerminateExperimentCmd (34) | `terminate experiment guestbook` sends the same patch to the Experiment and prints `experiment 'guestbook' retried` (B3: the word is "retried"). | P, O | a reactor | `terminate.go:98-104` (`:102, :104` only this test) | partly: TestExperimentTerminate (`ec:921`) sends the body by hand (`ec:907`) | COMPONENT CP-K1 |
| TE7 | :146 TestTerminateExperimentCmdError (14) | A name that does not exist: NotFound. | R, O | nothing | `terminate.go:99-101` only this test | no | COMPONENT CP-K1 (not-found row) |

### `cmd/undo/undo_test.go` (8)

The canary set has ReplicaSets of revisions 31 (the current template), 30 and 29.

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| UN1 | :24 TestUndoCmdUsage (14) | `undo` without a name: error and usage. | R, O | nothing | `undo.go:52-54` only this test | no | PURE (helper only), G-U |
| UN2 | :39 TestUndoCmd (41) | Without `--to-revision`, the Rollout's template is replaced by that of the second-newest revision (30), without the hash label; `rollout 'canary-demo' undo` is printed. | P, O | a reactor on the dynamic patch | `rolloutRevision` (`undo.go:150-161, 176` only this test), `getRolloutPatch`, `listReplicaSets` | partly: `UndoRollout` is called with 1 and 2, never with 0 (fact 5) | PURE after extraction, G-UN1; on a cluster, an `UndoRollout(0)` in an existing test (SC-K2) |
| UN3 | :81 TestUndoCmdToRevision (41) | `--to-revision=29` restores the template of revision 29. | P, O | a reactor | `rolloutRevision` (`undo.go:162-164`) | yes, for the effect: TestBlueGreenScaleDownDelayAndRollbackInsideIt (`rcb:457-463`: the ReplicaSet of revision 2 is active and stable again, as revision 4) and TestCanaryDynamicStableScaleRollbackToStable (`can:810-815`) | PURE after extraction, G-UN1 |
| UN4 | :123 TestUndoCmdToRevisionOfWorkloadRef (44) | For a Rollout with a `workloadRef`, the template of revision 29 is written into the referenced ReplicaSet or Deployment, not into the Rollout (the workload's image becomes that of revision 29). | P, O | a Rollout with both a workloadRef and a template, which validation rejects (`pkg/apis/rollouts/validation/validation.go:149-153`); a referenced ReplicaSet that is one of the Rollout's own and selects on the hash label the patch strips (the API server would refuse that patch; inference) | `undoWorkloadRef` (`undo.go:107-109, 118-128, 134` only this test) | no | COMPONENT CP-K4 |
| UN5 | :168 TestUndoCmdToRevisionSkipCurrent (19) | `--to-revision=31`, the revision the template already has: nothing is patched and `skipped rollback (current template already matches revision 31)` is printed. | O (absence of a patch is not asserted) | nothing | `equalIgnoreHash` (`undo.go:272-286`), `undo.go:89-91` only this test | no | PURE (is): `equalIgnoreHash`; a row of CP-K4 with a ReplicaSet the API server has defaulted |
| UN6 | :188 TestUndoCmdToRevisionNotFoundError (19) | A revision that no ReplicaSet has: `unable to find specified revision 1 in history`. | R, O | nothing | `undo.go:168-170` only this test | no | PURE after extraction, G-UN1 |
| UN7 | :208 TestUndoCmdNoRevisionError (26) | A Rollout without ReplicaSets: `no revision found for rollout "guestbook"`. | R, O | nothing | `undo.go:172-174` only this test | no | PURE after extraction, G-UN1 |
| UN8 | :235 TestUndoCmdError (14) | A Rollout that does not exist: NotFound. | R, O | nothing | `undo.go:77-79` only this test | no | COMPONENT CP-K1 (not-found row) |

### `cmd/version/version_test.go` (2)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| VE1 | :12 TestVersionCmd (12) | `version` prints `kubectl-argo-rollouts: v99.99.99+unknown` and the build date of an unstamped build. | O | nothing | `PrintVersion` (`version.go:46-53` only this test) | no | PURE (helper only), G-U; or `PrintVersion(buf, false)` |
| VE2 | :25 TestVersionCmdShort (11) | `--short` prints the version line only. | O | nothing | `PrintVersion` | no | PURE (helper only), G-U |

### `info/info_test.go` (10)

No clientset, informer, lister or fake: the objects come from the files (fact 7) and the functions take them as arguments. These ten are PURE today and stay as they are.

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| IN1 | :16 TestAge (6) | An object created seven days ago has the age `7d`. | R | the real clock (`timeutil.MetaNow`) | `Age` (`info/info.go:43-45`) | no | PURE (is); kept |
| IN2 | :23 TestCanaryRolloutInfo (17) | The canary set gives three revisions and two images, tagged `canary` and `stable`. | R | nothing | `NewRolloutInfo`, `Revisions`, `Images` | no | PURE (is); kept |
| IN3 | :41 TestCanaryRolloutInfoWeights (23; 4) | With traffic routing, the actual weight is the canary weight in `status.canary.weights` when it is there, and the set weight otherwise. | R | nothing | `NewRolloutInfo` (`info/rollout_info.go:71-76` only this test) | no | PURE (is); kept |
| IN4 | :65 TestPingPongCanaryRolloutInfo (17) | With ping-pong, the images are tagged `canary, ping` and `stable, pong`. | R | nothing | `GetReplicaSetInfo` | no | PURE (is); kept |
| IN5 | :83 TestBlueGreenRolloutInfo (37) | The blue-green set: three revisions with one ReplicaSet each; images tagged `stable, active` and `preview`; a scale-down deadline four hours ahead is carried and reads `3h59m`, none reads as empty. | R | the real clock | `ScaleDownDelay` (`info/replicaset_info.go:144` only this test), `ReplicaSetsByRevision` | no | PURE (is); kept |
| IN6 | :121 TestExperimentAnalysisRolloutInfo (22) | Two revisions; the ReplicaSet, the Experiment and the AnalysisRun are found under their revision; images tagged `stable` and `canary`. | R | nothing | `ExperimentsByRevision`, `AnalysisRunsByRevision` | no | PURE (is); kept |
| IN7 | :144 TestExperimentInfo (14) | An Experiment's info has its name and the images of its ReplicaSets, without tags. | R | nothing | `NewExperimentInfo`, `ExperimentImages` | no | PURE (is); kept |
| IN8 | :159 TestRolloutStatusInvalidSpec (6) | A Rollout with an InvalidSpec condition is Degraded with the message `InvalidSpec: …`. | R | nothing | `NewRolloutInfo` → `rolloututil.GetRolloutPhase` | no | PURE (is); kept |
| IN9 | :166 TestRolloutAborted (6) | An aborted Rollout is Degraded with the message `RolloutAborted: …`. | R | nothing | as IN8 | no | PURE (is); kept |
| IN10 | :173 TestRolloutInfoMetadata (8) | Name, annotations, labels and generation are carried into the info. | R | nothing | `NewRolloutInfo` | no | PURE (is); kept |

### `options/options_test.go` (4)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| OP1 | :16 TestExample (9) | `Example` puts `kubectl argo rollouts` in place of `%[1]s` and trims the surrounding newlines. | R | nothing | `Example` | no | PURE (helper only), G-U |
| OP2 | :26 TestUsageErr (19) | `UsageErr` makes the command print exactly its usage on stderr, nothing on stdout, and return an error without an `Error:` line. | R, O | nothing | `UsageErr`, `PersistentPreRunE` | no | PURE (helper only), G-U |
| OP3 | :46 TestAddKubectlFlags (24) | `-v 9 --loglevel debug` are accepted, and a debug line of the command's logger reaches stderr. That `-v` reaches klog is not shown: klog's flags are not registered in the test binary (`opt.go:84-89` is executed by no test). | R, O | nothing | `AddKubectlFlags`, `PersistentPreRunE` | no | PURE (helper only), G-U |
| OP4 | :71 TestClientsets (25) | With a kubeconfig source that says namespace `foo`, `Namespace()` returns `foo`, and the three client accessors build a client without panicking. No call is made on any of them. | R | nothing. It uses kubectl's `cmdtesting.TestFactory` for the config (server `http://localhost:8080`) and builds **real** clientsets | the building halves of the three accessors (`opt.go:107-116, 124-133, 141-150`: only this test) | no | PURE (is); kept, if `TestFactory` is acceptable (see "Not determined"); a component test whose options build their clients from config flags shows the same for real |

### `util/completion/completion_test.go` (6)

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| UC1 | :15 TestRolloutNameCompletionFuncNoArgs (20) | With no argument yet, the completion is the names of the namespace's Rollouts that start with what was typed: all six for an empty prefix, for `cana` and for `canary-demo`, one for `canary-demo-p`, none for `seagull`. | R | nothing | `RolloutNameCompletionFunc` (`util/completion/completion.go:20-35` only this test) | no | PURE after extraction, G-UC1 (the prefix filter); the list call is a row of CP-K7 |
| UC2 | :36 TestRolloutNameCompletionFuncOneArg (8) | With one argument already there, nothing is offered and no file completion either. | R | nothing; no client is obtained | `util/completion/completion.go:16-18` only this test | no | PURE (helper only), G-U |
| UC3 | :45 TestExperimentNameCompletionFuncNoArgs (14) | As UC1 for Experiments. | R | nothing | `:47-62` only this test | no | PURE after extraction, G-UC1; a row of CP-K7 |
| UC4 | :60 TestExperimentNameCompletionFuncOneArg (8) | As UC2. | R | nothing | `:43-45` only this test | no | PURE (helper only), G-U |
| UC5 | :69 TestAnalysisRunNameCompletionFuncNoArgs (14) | As UC1 for AnalysisRuns. | R | nothing | `:74-89` only this test | no | PURE after extraction, G-UC1; a row of CP-K7 |
| UC6 | :84 TestAnalysisRunNameCompletionFuncOneArg (9) | As UC2. | R | nothing | `:70-72` only this test | no | PURE (helper only), G-U |

### `viewcontroller/viewcontroller_test.go` (4)

The fakes are built in the file: an argoproj fake with one object, an empty kube fake, and the real constructors with running informers.

| # | Test | Behaviour asserted | How | Needs beyond a real cluster | Production functions; only-this-test blocks | Existing e2e | Suggested |
|---|---|---|---|---|---|---|---|
| VC1 | :32 TestRolloutController (16) | After `Start`, `GetRolloutInfo` returns the info of the Rollout the controller was made for (its name), also after the context is cancelled. | R | nothing | `NewRolloutViewController`, `Start`, `GetRolloutInfo` | yes: `WatchRolloutStatus("Healthy")` in TestCompleteRolloutRestart (`fn:1124`, `:1154, :1159`) and TestRolloutPauseDurationGreaterThanProgressDeadlineSeconds (`fn:1450`, `:1487`) only returns Healthy if the controller, started on real informers, computed the Rollout's info | COVERED |
| VC2 | :49 TestRolloutControllerCallback (39) | With a callback registered and `Run` going, the callback is called at least once with the Rollout's info. 1.1 s [ran]. | R | nothing | `RegisterCallback`, `Run`, `processNextWorkItem` | yes, the same two tests: the status reaches `WatchStatus` through that callback | COVERED |
| VC3 | :89 TestExperimentController (16) | As VC1 for an Experiment. | R | nothing | `NewExperimentViewController`, `GetExperimentInfo` | no: `PrintExperiment` runs only when a test has failed | COMPONENT CP-K5 (experiment row) |
| VC4 | :106 TestExperimentControllerCallback (38) | As VC2 for an Experiment. 1.1 s [ran]. | R | nothing | `vc.go:87-89, 259-265` only this test | no | COMPONENT CP-K5 (experiment row) |

## 3. Groups

### Pure groups

- **G-U, a command up to the point where it obtains a client** (38 tests: R1, AB1, CO1–CO5, GE1–GE3, LI1, LI2, LS1–LS3, PA1, PR1, PR2, RS1, RS2, RT1–RT3, SE1, SE2, ST1, TE1–TE3, UN1, VE1, VE2, OP1–OP3, UC2, UC4, UC6).
  - Change: the options come from `genericclioptions.NewTestIOStreams()` and `options.NewArgoRolloutsOptions(streams)` (or a literal), with no client and no `TestFactory`. The bodies stay as they are.
  - Evidence that nothing else is needed: none of the 38 executes a client accessor [ran], and all 38 pass when the helper hands out nil clients and a nil `RESTClientGetter` [probe P-E7].
  - While there: `SetArgs([]string{})` in R1 (C1); reset the buffers between the four cases of SE2 (C8); CO1's two buffer assertions say nothing (C6).
  - LI1 and LI2 can as well call `(&LintOptions{}).lintResource(path)`; VE1 and VE2 `PrintVersion(buf, short)`.
- **G-PR1, what a promotion sends** (PR5–PR10, PR13–PR16). `getPatches(rollout, skipCurrentStep, skipAllSteps, full)` exists (`promote.go:142-204`); the rows compare the three byte slices with exact strings. Expected values read from the code:

  | Row (test) | Rollout | Flags | spec patch | status patch |
  |---|---|---|---|---|
  | PR5 | canary, no steps, not paused | none | none | none |
  | PR6 | canary, 2 steps | skip all | none | `{"status":{"currentStepIndex":2}}` |
  | PR7 | canary, 2 steps, no index | skip current | none | `{"status":{"currentStepIndex":1}}` |
  | PR8 | canary, 2 steps, no pause condition | none | none | `{"status":{"pauseConditions":null, "currentStepIndex":1}}` |
  | PR9 | canary, 2 steps, index 2 | none | none | the same with index 2 |
  | PR10 | `spec.paused`, a pause condition | none | `{"spec":{"paused":false}}` | `{"status":{"pauseConditions":null}}` |
  | PR13 | stable ≠ current hash | full | none | `{"status":{"promoteFull":true}}` |
  | PR14 | stable = current hash | full | none | none |
  | PR15 | `spec.paused`, stable ≠ current | full | `{"spec":{"paused":false}}` | `{"status":{"promoteFull":true}}` |
  | PR16 | `spec.paused`, pause condition, `controllerPause`, step analysis Inconclusive, 2 steps | none | `{"spec":{"paused":false}}` | `{"status":{"pauseConditions":null, "controllerPause":false, "currentStepIndex":1}}` |

  Rows nothing asserts today: a blue-green Rollout that is not paused (nothing is sent); an inconclusive step without `controllerPause`; `--full` together with a skip flag (the skip wins by the order of the `switch`); the third return value, the patch for an installation without the status subresource.
- **G-PR2, skip flags a Rollout cannot take** (PR3, PR4). `checkSkipFlags(ro, skipCurrentStep, skipAllSteps) error` = `promote.go:102-109`. Rows: blue-green; canary without steps; canary with steps (nil).
- **G-RS1, when a restart is due** (RS3, RS4; RS2's case). `restartTime(now time.Time, in string) (at time.Time, label string, err error)` = `restart.go:47-56`, and the patch text for a time (`:79`). Rows: no `--in` → now in UTC, label `0s`; `10m` → now + 10 min, label `10m`; a value that is no duration → today a panic (B5).
- **G-SE1, which containers get the image** (SE3, SE4, SE6). `newRolloutSetImage(un, container, image)` exists (`setimg.go:117-143`). Rows: a name present in all three lists; `*`; a name in none (error, input unchanged).
- **G-SE2, trying an update again after a conflict** (SE7). The loop of `setimg.go:54-63` as a function that takes the attempt as a function. Rows: conflict once, then success; another error (returned at once); conflict every time (today: no error and a nil result, which the caller dereferences, B2).
- **G-UN1, which revision an undo goes to and what it writes** (UN2, UN3, UN6, UN7). `pickRevision(owned []*appsv1.ReplicaSet, toRevision int64, name string) (*appsv1.ReplicaSet, error)` = `undo.go:142-176` without the list call; the patch = `undo.go:93-97` with `getRolloutPatch`. Rows: 0 → the second-newest revision; N → that revision; N that none has → error; fewer than two revisions with 0 → error; the patch is one JSON-patch `replace` of `/spec/template` with the ReplicaSet's template minus the hash label. `listReplicaSets(ro, fn)` already takes its list call as a function: rows for the selector and for "only ReplicaSets the Rollout controls". `equalIgnoreHash` (UN5) exists.
- **G-CR1, the AnalysisRun `create analysisrun` would create** (CR5–CR7, CR9–CR12, CR19; CR8 and CR13 call functions that exist). Two functions out of `create.go:246-311`: the check that exactly one of `--from`/`--from-file` is given, and `newAnalysisRun(template, argFlags, name, generateName, instanceID, namespace) (*unstructured.Unstructured, error)`, which is everything between reading the template and the create call. Rows: neither or both sources; an unresolved argument (from a namespaced and from a cluster template file); default `generateName` = template name + `-`; `--name`; a template without a name and no `--name`; the instance-ID label.
- **G-GE1, what `get` prints for a set of objects** (GE7–GE16). `GetOptions{NoColor: true, …IOStreams}.PrintRollout(info.NewRolloutInfo(ro, replicaSets, pods, experiments, analysisRuns, nil))` and `PrintExperiment(info.NewExperimentInfo(…))` on `testdata.New…()`, with the golden strings the tests have now [probe P-E1: byte-equal for all of them]. The two scale-down-delay rows change the objects exactly as the tests do. The clock can be pinned with `timeutil.SetNowTimeFunc`.
- **G-LS1, what `list` prints for a list** (LS4–LS7, LS9, LS10). `ListOptions.PrintRolloutTable(&RolloutList{…})` and `PrintExperimentTable(&ExperimentList{…})` on a struct literal with buffers; the option fields are unexported, so the test is in the package, as now.
- **G-LS2, which lines a watch prints** (LS8). The body of the loop, `lsro.go:159-164`, as a function of the lines printed so far and the next Rollout. Rows: the same Rollout again (nothing); another Rollout (a line); the same with a changed column (a line).
- **G-ST1, what `status` says and returns for an info** (ST4–ST6; the errors of ST7 and ST8). `status.go:67-72, 88-92` as a function of status, message and the watch flag. Rows: Paused with a message, no watch; Degraded; Healthy; not Healthy after a watch (the timeout error).
- **G-ST2, the status watch** (ST7, ST8). `(&StatusOptions{Timeout: …}).WatchStatus(stopCh, updates)` exists and takes channels. Rows: a Degraded info → one line, returns `Degraded`; the same message twice → one line; a timeout → returns the empty string; the stop channel → the same.
- **G-UC1, names that complete a prefix** (UC1, UC3, UC5). The filter of `util/completion/completion.go:28-33` (and its two copies) as a function of names and prefix.

### Component groups

None of these exists; all need what fact 6 lists (clients and namespace out of the harness, options as a literal, `SetArgs`, `SetOut`/`SetErr`, no `PersistentPreRunE`). None needs a CRD beyond the argoproj ones, a mock, or the controller. "Static" below means applied with `ApplyManifestsOfAnotherInstance`, so that no controller touches the object.

**CP-K1, a command that sends one patch changes the object it names and says so** (PA2, TE4, TE6, RT6, PR11, RS5, and the not-found rows AB3, PA3, RT5, RT7, TE5, TE7, RS6, PR12, UN8; rows also for AB2, RT4, RS3, RS4, PR10).
- Create, static: a Rollout (canary with two steps, `replicas: 0`), an Experiment and an AnalysisRun with valid minimal specs; where a row needs a status, the Experiment's and AnalysisRun's in the manifest, the Rollout's by `UpdateStatus`.
- One table, one row per command; for each: run the cobra command, read the object back, compare, and compare stdout exactly:
  - `pause NAME` → `spec.paused` true; `rollout 'NAME' paused`.
  - `abort NAME` → `status.abort` true and the spec unchanged; `retry rollout NAME` after it → `status.abort` false.
  - `restart NAME` with `o.Now` fixed → `spec.restartAt` equals that time to the second; `restarts in 0s`. With `--in 10m`: ten minutes later; `restarts in 10m`.
  - `terminate analysisrun NAME`, `terminate experiment NAME` → `spec.terminate` true. The second prints "retried" today (B3): the row either pins that or shows it.
  - `retry experiment NAME` on an Experiment that has a status → the status is gone.
  - `promote NAME` on a Rollout with `spec.paused` and a pause condition (with `startTime`) → `spec.paused` false, no pause condition, `controllerPause` as it was. That is PR10 as it was meant, shown by the API server's own merge of the two patches.
  - Two names in one call (`abort a b`): both changed, two lines. No unit test has this.
- Not-found rows: each command with a name that does not exist → the error text `<resource>.argoproj.io "NAME" not found` (for `get`/`status` it is the lister's, CP-K5), nothing on stdout.
- Forbidden rows (PR11, RS5), optional: a Role that allows `get` on rollouts and not `patch`, bound to a made-up user; the command run with clients built from config flags and `--as` that user → the 403 comes back as the command's error and nothing is printed. For promote this is the branch "status patch failed with something other than NotFound" (`promote.go:120-124`). Not tried; it needs the test's user to be allowed to impersonate.
- Cannot show: that `promote` falls back to one patch on an installation without the status subresource (`promote.go:126`; no unit test shows it either).

**CP-K2, `create` puts the object of a file into the test's namespace** (CR1–CR4, CR14–CR17; rows for CR9, CR10, CR12, CR13).
- Do: `create -f` with `examples/rollout-canary.yaml`, `examples/experiment-with-analysis.yaml`, the two AnalysisTemplate files (YAML and JSON) and `test/e2e/functional/analysis-run-job.yaml`; `create analysisrun --from-file … -a foo=bar` without a name, with `--name`, with `--instance-id`; `create analysisrun --from NAME` and `--global --from NAME` against a template created before, and against none.
- Assert: the object exists in the test's namespace with the kind and name of the file; stdout is `<kind>.argoproj.io/<name> created`, and for a `generateName` it carries the generated name (the unit tests can only see an empty one); the instance-ID label; the two not-found texts.
- The objects carry no e2e instance label unless the file has one, so by reading the e2e controller leaves the Rollout and the Experiment alone; with an e2e controller that runs without an instance ID it would not, and the test should then expect it or label the files' objects.
- The ClusterAnalysisTemplate is cluster-scoped: a name unique to the test, deleted at the end.
- Worth adding: `create -f` of a ClusterAnalysisTemplate file, which no test executes and which by reading fails on a real server (B4).
- Cannot show: nothing; all of CR1–CR4 and CR14–CR17 has a cluster form. CR5–CR7, CR11 and CR19 make no call and are pure.

**CP-K3, `set image` writes the image where the Rollout's template lives** (SE5, SE8; a row for SE3).
- Create, static: a Rollout with one init container and two containers; a second Rollout with a `workloadRef` to a Deployment with `replicas: 0`, a selector and the same containers (no ephemeral containers: fact 9).
- Do and assert: `set image RO c=IMG` → the Rollout's stored template has IMG for `c` in both lists and the other container's image is unchanged; stdout `rollout "RO" image updated`. For the second Rollout: the Deployment's template changed, the Rollout's resourceVersion did not; stdout `deployment "D" image updated`. A container name that is in neither list → the error and an unchanged resourceVersion. A Rollout that does not exist → NotFound.
- Cannot show: the retry after a conflict (G-SE2); a conflict cannot be produced on demand without a fault in the command's own client.

**CP-K4, `undo` on a Rollout whose template is in a workload** (UN4; a row for UN5).
- Create, static: a Deployment (`replicas: 0`) with image A; a Rollout with a `workloadRef` to it and no template; two ReplicaSets with `replicas: 0`, an owner reference with `controller: true` to the Rollout's UID, the revision annotations 1 and 2 and the images B and A.
- Do and assert: `undo RO --to-revision=1` → the Deployment's template has image B and no hash label, the Rollout is untouched; stdout `rollout 'RO' undo`.
- The same with a referenced ReplicaSet whose selector the restored template still matches.
- A row for an inline-template Rollout whose template equals revision 2's: `undo --to-revision=2` prints the "skipped" text and writes nothing. The ReplicaSet has been through the API server's defaulting and the Rollout's template has not, which is the difference `equalIgnoreHash` is there to see through.
- Would also show: kind `PodTemplate` (B13) and that a workload-ref Rollout is never "skipped" (B14).
- Cannot show: nothing; all of UN4 has a cluster form, on objects the API server accepts.

**CP-K5, `get`, `status` and the view controller on live objects** (GE4, GE6, ST2, ST9, VC3, VC4; rows for GE13 and for B6).
- Create: Rollouts through the harness, so with the controller: one Healthy with pods, one paused at a `pause: {}` step, one aborted; and one static Experiment.
- Layer: to stay clear of the signal handler (fact 6.4), call `viewcontroller.NewRolloutViewController(ns, name, kubeClient, rolloutClient)`, `Start(ctx)`, `GetRolloutInfo()`, `GetOptions.PrintRollout`, `get.Watch`, `StatusOptions.WatchStatus` with a context of the test, as the harness does. Running `NewCmdGetRollout`/`NewCmdStatus` themselves adds the flags and the error path and installs the handler.
- Assert:
  - the info of the Rollout has its ReplicaSet with as many pods as `spec.replicas`; the printed text has `Status:` Healthy, the strategy, the image tagged `stable`, one `revision:1`, one ReplicaSet row tagged `stable`, the pod rows with `ready:1/1`. Not the whole table (fact 7.6);
  - a name that does not exist → `rollout.argoproj.io "NAME" not found` (GE4, ST2);
  - with a callback registered and `Run` going: a first callback; after an annotation is patched onto the Rollout, another one whose info has the annotation; after cancel, `Run` returns (GE6's and VC2's substance, with a real watch);
  - the experiment controller on the static Experiment: `GetExperimentInfo` has its name and status; a callback arrives (VC3, VC4, GE13's command path);
  - `status` on a Rollout that is paused at a step: `WatchStatus` with a one-second timeout prints `Paused - CanaryPauseStep` and returns the empty string;
  - ST9: on an aborted Rollout, keep patching an annotation while `WatchStatus` returns and for a moment after; nothing more is printed.
- Would also show: a Rollout with a `workloadRef` of kind ReplicaSet cannot be shown at all (B6).
- Cannot show: the golden tables (G-GE1); a panic in ST9's case other than by ending the test binary.

**CP-K6, `list` against the API** (optional; rows for LS7, LS8, LS10; the lists themselves are G-LS1).
- Create, static: two Rollouts with a status written by `UpdateStatus`, one Experiment.
- Assert: `list rollouts` in the namespace prints the header and exactly those two lines; `--all-namespaces` contains the namespace column and the two lines among those of other tests; `--name X` prints one (no unit test executes `list.go:54-57`); an empty namespace → `No resources found.`; `PrintRolloutUpdates(ctx, rolloutIf, list)` with a context of the test: after `status.availableReplicas` is changed a line with the new value appears, after an annotation is changed none does; cancel ends it.
- Cannot show: the six attempts to reopen a failing watch.

**CP-K7, name completion against the API** (optional; rows for UC1, UC3, UC5). Two static Rollouts, an Experiment and an AnalysisRun; each completion function with the real client returns the names of its kind in the namespace that start with the prefix, and none from another namespace.

### Scenario groups

Both are additions to what e2e already does with the plugin's functions; neither needs a fault.

**SC-K1, promoting past an inconclusive step** (the effect PR16 is named for).
- Create: a canary Rollout with the steps `analysis` (a template whose metric ends Inconclusive) and `pause: {}`.
- Do: update; wait for Paused with the message `InconclusiveAnalysisRun`; `PromoteRollout()`.
- Assert: the step index went up by one; `controllerPause` and the pause conditions were cleared and the Rollout is now paused at the `pause: {}` step for `CanaryPauseStep`, not still for the inconclusive run; a second `PromoteRollout()` ends Healthy.
- The comment at `promote.go:173-175` says what would go wrong without the patch ("stuck in inconclusive state in case if next step is pause step"). No unit test and no e2e test shows it (C5).
- Note: the harness's `PromoteRollout` waits before and nudges after (`when.go:889-987`); the assertion on the step index has to hold through that.

**SC-K2, undo without a revision goes back one** (the effect of UN2). In an existing test that makes two updates (for example TestBlueGreenScaleDownDelayAndRollbackInsideIt, `rcb:413`), an `UndoRollout(0)` where it now passes 2, or a second undo: the template is that of the revision before the current one. Today 0 is never passed (fact 5).

## 4. B. Behaviour that looks like a defect, or that no test asserts

Nothing here was fixed.

1. **`get rollout --watch --timeout-seconds N` can fail to return.** [probe P-E4]
   - The callback takes a mutex and sends into an unbuffered channel (`getro.go:68-72`). At the timeout the reader, `Watch`, returns; the command then takes the same mutex to close the channel (`getro.go:83-85`).
   - If the view controller's worker is in the send at that moment, it holds the mutex for ever and the command never returns.
   - Seen: with the Rollout updated every 2 ms and an output that takes 2 ms per write, the command was still running 10 s after a 2 s timeout in 3 of 5 runs, the main goroutine in `Mutex.Lock` at `getro.go:83` and the worker in `chan send` at `getro.go:71`. With an in-memory buffer as output: 0 of 5.
   - How likely this is with a real terminal was not measured. TestWatchBlueGreenRollout (GE6) runs this path with nothing changing.
2. **`set image` panics when every attempt meets a conflict.** [probe P-E3]
   - The loop continues on a conflict `&& attempt < maxAttempts`, which is always true inside the loop (`setimg.go:54-58`); after the fifth conflict it falls out with `un == nil` and `err != nil`, and line 64 calls `un.GetKind()`.
   - Seen: 5 update calls, then `runtime error: invalid memory address or nil pointer dereference`; no error returned, nothing printed.
3. **`terminate experiment` reports `experiment 'NAME' retried`** (`terminate.go:102`) [read]. TestTerminateExperimentCmd asserts that text (`terminate_test.go:142`).
4. **`create -f` with a ClusterAnalysisTemplate file** [read].
   - It creates through `.Namespace(ns)` although the kind is cluster-scoped (`create.go:210`; scope from `manifests/crds/cluster-analysis-template-crd.yaml`). By reading, an API server answers a namespaced request for a cluster-scoped resource with 404.
   - On success it would print `analysistemplate.argoproj.io/NAME created` (`create.go:214`).
   - No test executes `create.go:204-215` [ran]. The fake dynamic client would not object to the namespace.
5. **`restart --in VALUE` panics on a value that is not a duration** (`restart.go:49-52`) [ran: TestRestartInvalidIn asserts the panic]. Every other bad argument in the plugin gives an error.
6. **`get rollout` and `status` cannot show a Rollout whose `workloadRef` is not a Deployment.** [probe P-E6]
   - `GetRolloutInfo` looks the referenced name up in the Deployment lister whatever the kind (`vc.go:216-222`).
   - Seen: `get rollout canary-demo-workloadRef` (the fixture with `workloadRef.kind: ReplicaSet`) failed 200 times of 200 with `deployment.apps "canary-demo-65fb5ffc84" not found`. The fixture with kind Deployment printed 200 times of 200.
   - By reading, the same holds for kind `PodTemplate`, for `status`, and for the e2e harness's dump of a failed test (`common.go:163-175`).
   - No unit test executes `vc.go:217-221` or `info/rollout_info.go:90-93` [ran], although two fixture Rollouts have a workloadRef.
7. **The Deployment informer is not waited for** [read]. It is created by its lister and started (`vc.go:107`), and it is in neither list of `HasSynced` functions (`vc.go:69-72, 111-116`). By reading, the first `GetRolloutInfo` of a workload-ref Rollout can run before the Deployment is in the cache and fail with "not found". Not seen in 200 runs on the fake clientset [probe P-E6].
8. **`get experiment --watch` has no way to end** [read]: `context.Background()`, no signal handler, no timeout (`getexp.go:48-64`). `create -f experiment.yaml -w` ends there too (`create.go:102-105`). No test executes the watch branch (`getexp.go:57-64`, `:75-94`) [ran]. Without `--watch` the command returns and leaves its informers running until the process exits.
9. **`list rollouts --watch`** [read]: it runs on `context.Background()` (`lsro.go:66`) and ends only when a watch has failed to reopen six times; a deleted Rollout prints nothing and stays in the remembered lines. `--name` (`list.go:54-57`) is executed by no test [ran].
10. **`lint` writes its findings to the process's stdout**, with `fmt.Println` (`lint.go:126-128`), not to the command's stream [ran: the findings are in the test log, outside the buffers]. It prints all findings and returns the first.
11. **Two orderings in `info`** [read].
    - ReplicaSets of the same revision: the comparison by creation time is computed and thrown away (`info/replicaset_info.go:87-89`); they are ordered by name. No test executes the block [ran].
    - Experiments (`info/experiment_info.go:56-60`): "greater revision first, else older first" is not a consistent order (for a newer experiment of a lower revision and an older one of a higher revision each sorts before the other). No fixture has two experiments; the block is executed by no test [ran].
12. **Printed by the plugin and asserted by no test** [ran: blocks executed by no test].
    - The ANSI colours: `colorize`, `colorizeStatus`, `ansiFormat` (`get.go:143-172`); every test passes `--no-color`.
    - Most of the pod status derivation (`info/pod_info.go`: 54 of 88 statements executed): init containers, terminated containers, a pod being deleted, an unreachable node. The fixtures have Running and ImagePullBackOff pods only.
    - `create`: usage without `-f`, `-w` after a create, a kind it does not support (`create.go:81-109, 228-229`).
    - `undo`: a workload of kind PodTemplate or of an unsupported kind, a failing patch, selectors with `matchExpressions` (`undo.go:112-114, 129-132, 243-252`).
    - `promote`: the one-patch path for an installation without the status subresource (`promote.go:126, 131-133`).
    - The completion functions when the list fails (`util/completion/completion.go:24-26, 51-53, 78-80`).
    - The view controller's delete handler and its handling of a failing `getObj` (`vc.go:125-127, 164-167`).
13. **`undo` for a `workloadRef` of kind PodTemplate** sends the JSON patch `replace /spec/template` (`undo.go:129-130, 179-187`); a PodTemplate has its template at `/template`. By reading the patch cannot apply. [read]
14. **`undo` never says "skipped" for a workload-ref Rollout** [read]: such a Rollout has no stored `spec.template`, and `equalIgnoreHash` returns false when the field is missing (`undo.go:273-276`), so the workload is patched even with the template it already has. Also, the "skipped" text has no newline and reads "revision 0" when no revision was given (`undo.go:90`).
15. **`promote` prints "promoted" when it sent nothing** [read]: a blue-green Rollout that is not paused, a canary without steps (PR5), `--full` on a Rollout that is already fully promoted (PR14: `fully promoted`).
16. **The client accessors panic instead of returning an error** (`opt.go:107-114` and the two others), and `create`/`create analysisrun` build the dynamic client before they look at their flags (`create.go:80, 247`). By reading, a usage mistake made where no kubeconfig can be loaded ends in a panic. [read]
17. **`PersistentPreRunE` sets klog's verbosity for the whole process** when klog's flags are registered (`opt.go:84-89`) [read]. Right for the plugin's own binary; it is what a component test in the e2e binary has to keep away from (fact 6.3). No test executes the block [ran].
18. **`status --watch` leaves a goroutine blocked** [read]: after `WatchStatus` has returned, the callback of the next update blocks in its send for good (`status.go:74-79`). Harmless in a command that exits. The e2e harness's `WatchRolloutStatus` does the same and then closes the channel (`when.go:465-468`), which is the panic of issue #4372.
19. **The commands that take several names stop at the first that fails**, after having changed the ones before it (`abort.go:47-53`, `pause.go:35-41`, `retry.go:71-77, 111-117`, `terminate.go:68-74, 97-103`) [read]. No test passes two names.

## 5. C. Tests that look wrong or vacuous

1. **R1 TestCmdArgoRolloutsCmdUsage and CR5 TestCreateAnalysisRunUsage run on the test binary's own command line.**
   - Neither calls `SetArgs`; cobra then parses `os.Args[1:]` (`github.com/spf13/cobra@v1.10.2/command.go:1102-1107`) [read].
   - Under `go test` every argument is a `-test.…` flag with its value attached, which pflag skips (`pflag@v1.0.9/flag.go:1041`), so both pass.
   - Run as `pkg.test -test.run '^TestCmdArgoRolloutsCmdUsage$'`, R1 fails: the pattern is taken for a subcommand and the output is `unknown command "^TestCmdArgoRolloutsCmdUsage$"` instead of the usage [probe: both forms run; that is why `percover` reported it]. CR5 has no subcommand to mistake it for and passes either way.
2. **`-n test` does nothing in the twelve tests that pass it** (AB2, AB3, PA3, RT4–RT7, TE4–TE7, UN8) [probe P-E5].
   - The command asks for namespace `default` (fact 1.2).
   - In AB2, RT4, RT6, TE4 and TE6 the object is in namespace `test`; they pass because their reactor answers every patch without looking at the namespace. With the object tracker answering, AB2's command gets `rollouts.argoproj.io "guestbook" not found`.
   - The same reactors do not look at the subresource: a change of `AbortRollout` or `RetryRollout` from the status subresource to the object would pass.
3. **PR10 TestPromoteCmdSuccessUnpause does not show that pause conditions are cleared.** Its reactor clears them itself when it sees the unpause patch (`promote_test.go:347-350`). With the status patch removed from `getPatches`, all 16 promote tests pass [probe P-E2, M2]. `assert.True(ro.Status.ControllerPause)` reads a field nothing in the test writes.
4. **PR15 TestPromoteCmdFullWithSpecPaused does not show the unpause.** It asserts that the promote-full patch is among the patches; the three assertions after it read what its own reactor wrote (`promote_test.go:535-539`). With the unpause removed from the full branch, all 16 pass [probe P-E2, M4].
5. **PR16 TestPromoteInconclusiveStep does not test the inconclusive step.**
   - All 16 promote tests pass with `isInconclusive` forced to false [M1] and with the inconclusive branch sending the plain "clear pause conditions" patch [M3].
   - Reason: the reactor overwrites `ControllerPause` and `PauseConditions` from every patch it sees (`promote_test.go:606-608`), and the last patch is the spec unpause, which has neither; so they end false and empty whatever the status patch said.
6. **CO1 TestShellNotFound: both "is empty" assertions on the buffers cannot fail.** The error and the usage of cobra's argument check go to the process's stderr [ran: they are in the test log]; the redirection into `o.ErrOut` is done by `PersistentPreRunE`, which runs after the argument check. In all five completion tests the root whose script is generated is the `completion` command itself.
7. **LI1/LI2: `assert.Empty(stdout)` cannot fail**: lint never writes to `o.Out` (B10) [ran].
8. **SE2 TestSetImageCmdUsage checks the text once.** The buffers are not reset between its four argument lists, so after the first one `Contains(stderr, "Usage:")` holds whatever the later ones print (`set_test.go:59-73`) [read]. The four `assert.Error` are real.
9. **Three tests repeat another one's path**: GE5 (= GE4), ST3 (= ST2), CR18 (= CR8). Each executes no block of its own [ran], and the flag that makes it look different is read after the point where the command returns [read].
10. **Tests that assert next to nothing**: GE1 and ST1 (an error is returned); GE6 (no error, after 10 s); PR5 (stdout is not empty); LS2 and LS3 (the usage string of a command that is not run).
11. **UN4 stands on a state the product does not have** [read]: Rollouts with a `workloadRef` and a template (rejected by `validation.go:149-153`); for the ReplicaSet case the referenced workload is the Rollout's own canary ReplicaSet.
12. **CR4 and CR9 pin an output the product would not give**: `analysisrun.argoproj.io/ created`, with an empty name, is what a create with `generateName` returns from the fake. A real server returns the generated name (inference).
13. **TE6 pins the wrong word (B3) and RS2 pins a panic (B5).**
14. **SE7 TestSetImageConflict does not look at what was written.** After the conflict its reactor answers the second update with the unchanged Rollout (`set_test.go:283-289`); the test asserts the output line and that the reactor was called.

## 6. Tally (146 tests, by the disposition named first in the row)

| File | Tests | PURE (is, helper only, or kept) | PURE (after extraction) | SCENARIO | COMPONENT | COVERED | DROP |
|---|---|---|---|---|---|---|---|
| cmd/cmd_test.go | 1 | 1 (R1) | 0 | 0 | 0 | 0 | 0 |
| abort | 3 | 1 (AB1) | 0 | 0 | 1 (AB3) | 1 (AB2) | 0 |
| completion | 5 | 5 (CO1–CO5) | 0 | 0 | 0 | 0 | 0 |
| create | 19 | 2 (CR8, CR13) | 8 (CR5–CR7, CR9–CR12, CR19) | 0 | 8 (CR1–CR4, CR14–CR17) | 0 | 1 (CR18) |
| get | 16 | 13 (GE1–GE3, GE7–GE16) | 0 | 0 | 2 (GE4, GE6) | 0 | 1 (GE5) |
| lint | 2 | 2 (LI1, LI2) | 0 | 0 | 0 | 0 | 0 |
| list | 10 | 9 (LS1–LS7, LS9, LS10) | 1 (LS8) | 0 | 0 | 0 | 0 |
| pause | 3 | 1 (PA1) | 0 | 0 | 2 (PA2, PA3) | 0 | 0 |
| promote | 16 | 12 (PR1, PR2, PR5–PR10, PR13–PR16) | 2 (PR3, PR4) | 0 | 2 (PR11, PR12) | 0 | 0 |
| restart | 6 | 2 (RS1, RS2) | 2 (RS3, RS4) | 0 | 2 (RS5, RS6) | 0 | 0 |
| retry | 7 | 3 (RT1–RT3) | 0 | 0 | 3 (RT5–RT7) | 1 (RT4) | 0 |
| set | 8 | 5 (SE1–SE4, SE6) | 1 (SE7) | 0 | 2 (SE5, SE8) | 0 | 0 |
| status | 9 | 3 (ST1, ST7, ST8) | 3 (ST4–ST6) | 0 | 2 (ST2, ST9) | 0 | 1 (ST3) |
| terminate | 7 | 3 (TE1–TE3) | 0 | 0 | 4 (TE4–TE7) | 0 | 0 |
| undo | 8 | 2 (UN1, UN5) | 4 (UN2, UN3, UN6, UN7) | 0 | 2 (UN4, UN8) | 0 | 0 |
| version | 2 | 2 (VE1, VE2) | 0 | 0 | 0 | 0 | 0 |
| info | 10 | 10 (IN1–IN10) | 0 | 0 | 0 | 0 | 0 |
| options | 4 | 4 (OP1–OP4) | 0 | 0 | 0 | 0 | 0 |
| util/completion | 6 | 3 (UC2, UC4, UC6) | 3 (UC1, UC3, UC5) | 0 | 0 | 0 | 0 |
| viewcontroller | 4 | 0 | 0 | 0 | 2 (VC3, VC4) | 2 (VC1, VC2) | 0 |
| Total | 146 | 83 | 24 | 0 | 32 | 4 | 3 |

The 83: 38 pure once the helper is replaced (G-U), 34 that call a function that exists and takes values (G-PR1, G-GE1, G-LS1, G-SE1, G-ST2, UN5, CR8, CR13), 11 kept as they are (IN1–IN10, OP4).

No test has SCENARIO as its first disposition: what the controller does after these commands is either shown by e2e already or is one of the two additions SC-K1 (PR16) and SC-K2 (UN2).

**Pure groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| G-U | R1, AB1, CO1–CO5, GE1–GE3, LI1, LI2, LS1–LS3, PA1, PR1, PR2, RS1, RS2, RT1–RT3, SE1, SE2, ST1, TE1–TE3, UN1, VE1, VE2, OP1–OP3, UC2, UC4, UC6 | 38 |
| G-PR1 | PR5–PR10, PR13–PR16 | 10 |
| G-PR2 | PR3, PR4 | 2 |
| G-RS1 | RS3, RS4 (RS2's case as a row) | 2 |
| G-SE1 | SE3, SE4, SE6 | 3 |
| G-SE2 | SE7 | 1 |
| G-UN1 | UN2, UN3, UN6, UN7 | 4 |
| G-CR1 | CR5–CR7, CR9–CR12, CR19 | 8 |
| G-GE1 | GE7–GE16 | 10 |
| G-LS1 | LS4–LS7, LS9, LS10 | 6 |
| G-LS2 | LS8 | 1 |
| G-ST1 | ST4–ST6 (the errors of ST7, ST8 as rows) | 3 |
| G-ST2 | ST7, ST8 | 2 |
| G-UC1 | UC1, UC3, UC5 | 3 |
| a function that exists, no group | UN5 (`equalIgnoreHash`), CR8 (`ParseArgFlags`), CR13 (`unmarshal`) | 3 |
| as they are | IN1–IN10, OP4 | 11 |
| Sum | | 107 |

**Component groups and the tests each takes.**

| Group | Tests | Count |
|---|---|---|
| CP-K1 | PA2, TE4, TE6, RT6, PR11, RS5; not-found rows AB3, PA3, RT5, RT7, TE5, TE7, RS6, PR12, UN8 (rows also for AB2, RT4, RS3, RS4, PR10) | 15 |
| CP-K2 | CR1–CR4, CR14–CR17 (rows also for CR9, CR10, CR12, CR13) | 8 |
| CP-K3 | SE5, SE8 (a row also for SE3) | 2 |
| CP-K4 | UN4 (a row also for UN5) | 1 |
| CP-K5 | GE4, GE6, ST2, ST9, VC3, VC4 (a row also for GE13) | 6 |
| Sum | | 32 |

Optional and with no test of their own: CP-K6 (rows for LS7, LS8, LS10), CP-K7 (rows for UC1, UC3, UC5). Scenario additions: SC-K1, SC-K2.

**COVERED (4):** AB2 and RT4 by TestRolloutAbortRetryPromote (`fn:35`); VC1 and VC2 by TestCompleteRolloutRestart (`fn:1124`) and TestRolloutPauseDurationGreaterThanProgressDeadlineSeconds (`fn:1450`).

**DROP (3):** CR18, GE5, ST3: each repeats another test's path (C9).

**Who uses a fake Kubernetes today.**

| | Tests | Which |
|---|---|---|
| Call a fake clientset | 90 | 86 through the helper (abort 2, create 12, get 13, list 7, pause 2, promote 14, restart 4, retry 4, set 6, status 8, terminate 4, undo 7, util/completion 3) and the 4 of viewcontroller, which build the fakes themselves |
| Obtain a fake client from the helper and never call it | 7 | CR5, CR6, CR7, CR8, CR11, CR18, CR19 [probe P-E7b] |
| Build the helper and obtain no client | 38 | the G-U list above [ran; probe P-E7] |
| Use no fake clientset and no helper | 11 | IN1–IN10; OP4 (kubectl's `TestFactory` for the kubeconfig, real clientsets that are never called) |
| Sum | 146 | |

So 90 tests use a fake Kubernetes and 56 do not. Of the 56, the 10 of `info/info_test.go` are kept exactly as they are, and so is OP4 if `TestFactory` is acceptable. The other 45 never touch a fake but are written on the helper that builds three. 38 keep their bodies and need their first line changed. The 7 of create need a call that does not go through the command, which builds the client first: G-CR1 for five of them, `ParseArgFlags` for CR8, and CR18 is suggested to go.

## 7. Not determined

- **Anything on a cluster.** No component or scenario group was tried. In particular: that the API server answers the patches as read (fact 9, CP-K1); the wording of its NotFound errors; that static objects written with a status are accepted; that a JSON patch of `/spec/template` is accepted for a Deployment and for a ReplicaSet (CP-K4); that `--as` with a Role gives the 403 of CP-K1's optional rows and that the CI user may impersonate; every duration.
- **[gap] for every row.** The e2e profile does not record the plugin's packages. Whether an e2e run executes a given block of, say, `promote.go` can only be argued from the call sites (fact 5). A profile with `pkg/kubectl-argo-rollouts/...` added to `-coverpkg` would settle it.
- **Whether kubectl's `cmdtesting.TestFactory` counts as a fake Kubernetes** (OP4; and it is half of the helper). It holds a fake dynamic client that nothing here uses, and serves as a kubeconfig. If it counts, OP4 needs a temporary kubeconfig file and `genericclioptions.NewConfigFlags` instead.
- **Whether a hand-fed `watch.Interface` counts as a mock of a Kubernetes client** (LS8). The reconnect-and-give-up part of `list --watch` needs a watch that ends and then cannot be reopened. With a watch source passed in as a function it could be tested without a clientset, using `watch.NewFake()` of apimachinery. I suggested G-LS2 for the lines and left the six retries without a home; if that is not acceptable they are dropped, with 6 s of test time.
- **Whether a stub of the view controller is acceptable** for ST9 and GE6: the code that B1 and commit `66e41834` are about is the wiring between a callback, a channel and the end of the command. It could be tested without informers if `RunE` took something with `RegisterCallback`, `Run` and `GetRolloutInfo`. I did not design that; I put both under CP-K5.
- **ST9 on a cluster.** If the regression came back, the panic would be in a goroutine and end the whole e2e binary rather than fail one test. Whether that is acceptable for a test whose point is the absence of a panic is a decision.
- **How often B1 happens for a person at a terminal.** It was produced with an output slowed to 2 ms per write and a Rollout changed every 2 ms; with a buffer it did not happen in 5 runs.
- **B7.** The missing wait for the Deployment informer is read from the code; in 200 runs on the fake it never showed. Whether it shows on a real API server was not tried.
- **Whether running `get rollout` and `status` as cobra commands inside the e2e binary is acceptable**, given the signal handler each run installs (fact 6.4). The alternative, calling the layer below as the harness does, leaves the commands' flag handling and their two error messages to pure tests.
- **CP-K2 and an e2e controller without an instance ID.** The objects of the example files carry no instance label. With the default e2e instance ID the controller ignores them; with `E2E_INSTANCE_ID=""` it would reconcile the Rollout and the Experiment. I did not look at which CI uses beyond the default in `settings.go:39`.
