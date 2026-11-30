<!--
The two reviews below were written by two separate agents that had the code,
the old tests, the tests named for them in test/migration-ledger.yaml and the
rows of the ledger, and not the author's survey, fix plans or reasoning. One
had the old tests of abort, create, get, list and pause; the other those of
promote, restart, retry, set, status, terminate, undo, the name completion
and the view controller, and TestClientsets of the options. They are
committed as they were written. Paths under "scratchpad" in them are the
reviews' own working files, which are not in the repository. What was done
about each of their points is in "Resolution" at the end, which the author of
the tests added. The reviews are of the tree at `7e3791be`; several things
they describe are no longer so.
-->

# Review A: abort, create, get, list, pause (43 old tests)

Of the 43, 29 are fully asserted by tests that exist (6 of those through a test their row does not name), 14 are partial, and none is uncovered. Five of the 14 are real gaps where a command path is run by no remaining test, and the ledger does not say so for four of them.

All paths are relative to my worktree `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-plugin/a/work` (detached at `7e3791be`, clean: `git status --short` prints nothing). My scripts are in `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-plugin/a/tools/`.

I did not compile or run `test/e2e`; every statement about a cluster test is by reading. The cluster tests my rows name are textually the same at `7e3791be` as at `673e6ab6` (only the promote test changed), and none calls `KnownFailure`.

Short names used below:

| Short | File |
|---|---|
| CMD | `test/e2e/plugin_commands_test.go` |
| CRE | `test/e2e/plugin_create_test.go` |
| VIEW | `test/e2e/plugin_view_test.go` |
| BIN | `test/e2e/plugin_binary_test.go` |
| LST | `test/e2e/plugin_list_test.go` |
| cL | `pkg/kubectl-argo-rollouts/cmd/create/create_logic_test.go` |
| gL | `pkg/kubectl-argo-rollouts/cmd/get/get_logic_test.go` |
| gW | `pkg/kubectl-argo-rollouts/cmd/get/get_watch_logic_test.go` |
| lL | `pkg/kubectl-argo-rollouts/cmd/list/list_logic_test.go` |
| lW | `pkg/kubectl-argo-rollouts/cmd/list/list_watch_logic_test.go` |
| lP | `pkg/kubectl-argo-rollouts/cmd/list/list_watch_loop_logic_test.go` |

## What I ran

Each mutation was made in the worktree, tested with `go test -p 2 ... -count=1`, and undone with `git checkout --`. "Remaining" means the tests of the package that are not in the delete list.

| Id | Production change | Old tests | Remaining or new unit tests |
|---|---|---|---|
| M1 | `cmd/list/list_rollouts.go:66`: watch branch of `list rollouts` switched off | `TestListWithWatch` FAIL | all 11 remaining tests of `cmd/list` PASS |
| M2 | `list_rollouts.go:79`: `--timestamps` bound to nothing | `TestListNamespaceAndTimestamp` FAIL | 11 remaining PASS |
| M2b | `list_rollouts.go:51`: `--all-namespaces` ignored by the list call | `TestListNamespaceAndTimestamp` PASS | 11 remaining PASS |
| M3 | `list_experiments.go`: `--all-namespaces` ignored by the list call; in the same run, REMAINING printed for completed Experiments | `TestListExperiments` FAIL | `TestExperimentTable`: the old test's row PASS, row "what is left of the duration" FAIL (second change) |
| M4 | `viewcontroller/viewcontroller.go:224`: Rollout view passes no Experiments and no AnalysisRuns | `TestExperimentRollout`, `TestGetRolloutWithExperimentJob`, `TestGetAbortedRollout` FAIL; the other 7 print tests PASS | `TestWhatGetPrints` and the 3 watch tests PASS |
| M5 | `get_rollout.go`: `delay:` printed as `delay=`, inconclusive count hidden | 3 old FAIL | `TestWhatGetPrints` FAIL in 4 rows |
| M6 | `get_experiment.go:56`: `PrintExperiment` not called | `TestGetExperiment` FAIL | all 7 remaining tests of `cmd/get` PASS |
| M7 | `get_rollout.go:59`: with `--watch`, a missing Rollout returns no error | `TestWatchRolloutNotFound` FAIL, `TestRolloutNotFound` PASS | 7 remaining PASS |
| M8 | `create.go:332`: instance-ID label under another key | `TestCreateAnalysisRunWithInstanceID` FAIL | `TestAnalysisRunThatIsCreatedFromATemplateFile` FAIL (2 rows) |
| M9 | `create.go:262`: `--instance-id` bound to nothing | same old test FAIL | 3 new unit tests PASS |
| M10 | `create.go:244`: `SilenceErrors: true` on `create analysisrun` | 9 old error tests FAIL | 3 new unit tests PASS |
| M13 | `abort.go`: patch says `abort:false` and goes to the object only | `TestAbortCmd` PASS, `TestAbortCmdError` PASS | (none in package) |
| M14 | `pause.go:36`: patch says `paused:false` | `TestPauseCmd` FAIL | (none in package) |
| M16 | `viewcontroller.go:255`: Experiment view passes no pods | `TestGetExperiment` FAIL | `TestWhatGetPrints` PASS |

Other checks:
- **Baseline:** all five packages pass at `7e3791be`.
- **Expected texts:** a script compared them byte for byte. The 10 texts of the old `get` tests equal the 10 constants in gL. The tables of `TestListCanaryRollout`, `TestListBlueGreenResource` and `TestListExperiments` equal tables in lL. The text of `TestListWithWatch` is the "two Rollouts" table (lL:116-124) followed by the line at lP:272-274.
- **Extraction in `create.go`:** a mechanical diff of the moved block.
- **Simulated deletion:** I removed the 43 tests and the imports that became unused, then restored the files. The five packages compile and pass; no remaining test file mentions a fake, reactor or `cmdtesting`; the only test-only dependency is `options/optionstest`.
- **Staying tests:** each of the 8 passes when run alone by name.
- **Stability:** the 15 new unit tests of create, get and list ran 5 times, and the 8 goroutine-based ones once with `-race`; all passed.

## 1. Table

Verdicts: **equivalent**; **equivalent, row incomplete** (all asserted, part of it by a test this row does not name); **partial, row says so**; **partial**.

### pkg/kubectl-argo-rollouts/cmd/abort

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestAbortCmd | A reactor answers every patch with Rollout `guestbook`. `abort guestbook -n test` returns no error, prints `rollout 'guestbook' aborted`, stderr empty. `Status.Abort` is written by the reactor after comparing with the production constant, so it cannot fail for body, subresource or namespace. | CMD:217-222 (line, one patch of the status, stored `status.abort`, spec unchanged); CMD:265-271; `test/e2e/functional_test.go:35` via `test/fixtures/when.go:231` | equivalent | reading; ran M13 on the old test |
| TestAbortCmdError | Name not there: an error, stdout empty, stderr `Error: rollouts.argoproj.io "doesnotexist" not found`. | CMD:552 with 563-570 | equivalent | reading |

### pkg/kubectl-argo-rollouts/cmd/create

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestCreateRollout | `create -f examples/rollout-canary.yaml` on an empty fake: no error, `rollout.argoproj.io/rollout-canary created`, stderr empty. In passing: the example passes the plugin's strict read. | CRE:155-160 (line, one create, stored spec and labels) | equivalent; the example is no longer read (row says so) | reading |
| TestCreateExperiment | Same for `examples/experiment-with-analysis.yaml`. | CRE:162-167 | equivalent; same remark | reading |
| TestCreateAnalysisTemplate | `create -f testdata/analysis-template.yaml`: `analysistemplate.argoproj.io/pass created`. | CRE:170-176 | equivalent | reading |
| TestCreateAnalysisRun | `create -f` of a run with generateName: `analysisrun.argoproj.io/ created` (the fake generates no name). In passing: `test/e2e/functional/analysis-run-job.yaml` passes the strict read. | CRE:179-188 (generated name on the line and on the object, one run) | equivalent; the file is no longer read (row does not say) | reading |
| TestCreateAnalysisRunUsage | No flags: error `one of --from or --from-file must be specified`, stdout empty, stderr `Error: <text>`. | text: cL:101-105 (assert cL:334); stdout and stderr through the command for this error: nowhere | partial, row says so | ran M10; reading |
| TestCreateAnalysisRunMultipleFromSources | `--from-file` and `--from`: same error, same streams. | cL:107-111; streams: nowhere | partial, row says so | ran M10 |
| TestCreateAnalysisRunUnresolvedArg | Template has argument foo, none given: `args.foo was not resolved`, same streams. | cL:148-153; streams: nowhere | partial, row says so | ran M10 |
| TestCreateAnalysisRunBadArg | `-a bad-syntax`: `arguments must be in the form NAME=VALUE`, same streams. | cL:130-134, cL:378; streams: nowhere | partial, row says so | ran M10 |
| TestCreateAnalysisRunDefaultGenerateName | `--from-file ... -a foo=bar`: no error, line with an empty name, stderr empty. | cL:202-209 (generateName `pass-`); CRE:243-245 with helper 218-231 | equivalent | reading |
| TestCreateAnalysisRunName | `--name my-run`: `analysisrun.argoproj.io/my-run created`. | cL:211-217; CRE:246-247 with 218-231 | equivalent | reading |
| TestCreateAnalysisRunNameNotSpecified | Template without a name, none given: `name is invalid`, same streams. | cL:233-238; streams: nowhere | partial, row says so | ran M10 |
| TestCreateAnalysisRunWithInstanceID | `--instance-id test`: line, exactly one call, a create whose object has the instance-ID label. | cL:275-281; CRE:251-252 with CRE:223 | equivalent | ran M8, M9; reading |
| TestCreateJSON | `create -f testdata/analysis-template.json`: `analysistemplate.argoproj.io/pass created`. | cL:414-441 (that file read as JSON equals the YAML one); CRE:170-176 | equivalent | reading |
| TestCreateAnalysisRunFromTemplateInCluster | Template `pass` in the command's namespace; `--from pass -a foo=bar --name my-run`: line for `my-run`. | CRE:255-265 with 218-231 | equivalent | reading |
| TestCreateAnalysisRunFromTemplateNotFoundInCluster | `analysistemplates.argoproj.io "pass" not found`, stdout empty, stderr Error line. | CRE:277 with 282-288 | equivalent | reading |
| TestCreateAnalysisRunFromClusterTemplateInCluster | Same from a ClusterAnalysisTemplate with `--global`. | CRE:268-270 with 218-231 | equivalent | reading |
| TestCreateAnalysisRunFromClusterTemplateNotFoundInCluster | `clusteranalysistemplates.argoproj.io "pass" not found`, same streams. | CRE:279 with 282-288 | equivalent | reading |
| TestCreateAnalysisRunFromClusterTemplateBadArg | Cluster template file, `-a bad-syntax --global`: `arguments must be in the form NAME=VALUE`, same streams. | cL:136-141, cL:378; streams: nowhere | partial (this row's note is silent on the streams) | ran M10 |
| TestCreateAnalysisFromClusterTemplateRunUnresolvedArg | Cluster template file with `--global`, no argument: `args.foo was not resolved`, same streams. | cL:155-160; streams: nowhere | partial, row says so | ran M10 |

### pkg/kubectl-argo-rollouts/cmd/get

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestRolloutNotFound | `get rollout does-not-exist`: error, stdout empty, stderr `Error: rollout.argoproj.io "does-not-exist" not found`. | VIEW:171-174; BIN:159-165 | equivalent | reading |
| TestWatchRolloutNotFound | Same with `-w`: the command returns the error instead of watching. | only the run without `--watch` (BIN:160); with `--watch`: nowhere | partial | ran M7 |
| TestWatchBlueGreenRollout | `get rollout ... --watch --timeout-seconds 10` returns without error after the timeout. Output not looked at. | BIN:194-202; gW:30-75, gW:88-116; VIEW:178-229 | equivalent | reading |
| TestGetBlueGreenRollout | Through fake informers, `get rollout bluegreen-demo --no-color` prints exactly the header and tree of the blue-green testdata; no error, stderr empty. | text: gL:429-434 with 632-633; command: BIN:124-139; view: VIEW:162-168 | equivalent | ran (script, M5); reading |
| TestGetBlueGreenRolloutScaleDownDelay | Same, with `delay:3h59m` on the ReplicaSet that has a scale-down deadline. | gL:436-444; command path only by BIN:124-139 | equivalent, row incomplete | ran (script, M5) |
| TestGetBlueGreenRolloutScaleDownDelayPassed | Same, `delay:passed`. | gL:446-452; command as above | equivalent, row incomplete | ran (script, M5) |
| TestGetCanaryRollout | Text for the canary testdata. | gL:454-459; command as above | equivalent, row incomplete | ran (script) |
| TestGetCanaryPingPongRollout | Text with ping and pong tags. | gL:461-466; command as above | equivalent, row incomplete | ran (script) |
| TestExperimentRollout | Text with an Experiment, its ReplicaSets and pods, and an AnalysisRun with its jobs under the Rollout, read through the command's informers. | text: gL:468-473. That `get rollout` hands the namespace's Experiments and AnalysisRuns to the view (`viewcontroller.go:206-224`): nowhere | partial | ran M4, M5 |
| TestGetExperiment | `get experiment NAME --no-color` prints the Experiment with ReplicaSets and pods. | text: gL:475-480; view without pods: VIEW:384-400. The command (`get_experiment.go:42-66`, `--no-color` at :71): nowhere. Pods through the Experiment view: nowhere | partial (row says "without its flags" only) | ran M6, M16 |
| TestGetRolloutWithExperimentJob | Text with an Experiment whose AnalysisRun has a job. | text: gL:482-487; Experiments and AnalysisRuns through the command: nowhere | partial | ran M4 |
| TestGetInvalidRollout | Text for a Rollout with an invalid spec. | gL:489-494; command only by BIN:124-139 | equivalent, row incomplete | ran (script) |
| TestGetAbortedRollout | Text with the failed AnalysisRun under revision 2. | text: gL:496-501; AnalysisRun through the command: nowhere | partial | ran M4 |

### pkg/kubectl-argo-rollouts/cmd/list

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestListRolloutsNoResources | `list rollouts`, none there: no error, stdout empty, stderr `No resources found.` | lL:85-88 (assert 220-222); LST:42-47 | equivalent | reading |
| TestListCanaryRollout | Exact table for one canary in the command's namespace. | lL:98-105; LST:69-72 | equivalent | ran (script); reading |
| TestListBlueGreenResource | Exact table for one blue-green. | lL:107-114; command only by LST:69-72, which this row does not name | equivalent, row incomplete | ran (script) |
| TestListNamespaceAndTimestamp | `--all-namespaces --timestamps`: header with TIMESTAMP and NAMESPACE, and the line without its timestamp. It passes with the list call still limited to one namespace. | lL:126-135; LST:90-95. `--timestamps` through the command (`list_rollouts.go:79`): nowhere | partial, row says so | ran M2, M2b |
| TestListWithWatch | `list rollouts --watch`: table of two, one line for four events, then the command returns `intentional error` once the watch cannot be reopened; stderr contains it. | table lL:116-124; lines lW:44-48 and lP:118-143; giving up lP:249-275; real watch LST:110-137 (calls `PrintRolloutUpdates` directly). `--watch` of the command (`list_rollouts.go:66-72`, flag :78): nowhere | partial | ran M1 |
| TestListExperimentsNoResources | `list experiments`, none there: `No resources found.` on stderr. | lL:255-258 (assert 331-333); LST:42-47 | equivalent | reading |
| TestListExperiments | `--all-namespaces`: exact table of two Experiments in two namespaces. | lL:260-276; LST:97-106 | equivalent | ran M3 (script); reading |

### pkg/kubectl-argo-rollouts/cmd/pause

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestPauseCmd | `pause guestbook` sends a patch whose body is `{"spec":{"paused":true}}`, prints `rollout 'guestbook' paused`, stderr empty. | CMD:209-214 (line, one patch of the object, stored `spec.paused`, nothing else changed) | equivalent | reading; ran M14 on the old test |
| TestPauseCmdError | Name not there: error, stdout empty, stderr `Error: rollouts.argoproj.io "doesnotexist" not found`. | CMD:553 with 563-570 | equivalent | reading |

## 2. Gaps

**Real gaps: a command path that no remaining test runs.**

1. **TestListWithWatch.** Nothing runs `list rollouts --watch` as a command.
   - With the branch at `list_rollouts.go:66-72` switched off, every remaining test of the package passes (M1). LST:127 calls `PrintRolloutUpdates` itself, and BIN:151 runs `list rollouts` without the flag. The row does not say this.
   - Smallest fix: a binary test that starts `list rollouts --watch -n NS` as a process, waits for the table, changes a column of the Rollout, waits for the new line, and kills the process. An in-process run cannot end, because RunE watches on `context.Background()` (`list_rollouts.go:67`).

2. **TestWatchRolloutNotFound.** Nothing runs `get rollout <missing> --watch`.
   - The row argues it is the same path as the run without the flag; M7 shows the named tests cannot fail for it.
   - Smallest fix: add `{"get", "rollout", "does-not-exist", "--watch"}` to the list at BIN:160. The 3-minute limit of `runPluginBinary` turns a hang into a failure.

3. **TestExperimentRollout, TestGetRolloutWithExperimentJob, TestGetAbortedRollout.** Nothing asserts that `get rollout` shows the Experiments and AnalysisRuns of the namespace under the Rollout.
   - With `viewcontroller.go:224` passing none, only these three old tests fail (M4). The Rollouts of VIEW:153-158 and BIN:127-139 have a ReplicaSet and a pod only; I found no other assertion in `test/e2e`, `test/fixtures` or `server`.
   - The three rows have no note; the shared note on TestGetBlueGreenRollout says only the text differs, which is not true for these.
   - Smallest fix: in `TestPluginViewOfARolloutFollowsIt`, add an AnalysisRun and an Experiment with an ownerReference to the Rollout's UID (as VIEW:354-374 does for the Experiment) and expect their `α` and `Σ` lines.

4. **TestGetExperiment.** Two parts:
   - The `get experiment` command itself is run by nothing (M6); VIEW:36-44 says so, while the row says "The path of the `get experiment` command is in the component test". Smallest fix: a binary run `get experiment NAME --no-color` (exit 0, the `Name:` and `Σ` lines), plus `get experiment does-not-exist` (exit 1, `Error: experiment.argoproj.io "does-not-exist" not found`).
   - Pods under the Experiment's ReplicaSets do not come through the Experiment view on a cluster (M16); the ReplicaSet at VIEW:375 has no pods. Smallest fix: one replica and its pod line.

**Partial, the row says so.**

5. **TestListNamespaceAndTimestamp.** `--timestamps` through the command is run by nothing (M2).
   - Smallest fix: one more run after LST:77, `plugin.run(list.NewCmdList, "rollouts", "--timestamps")`, expecting the header `TIMESTAMP ` + header and lines that begin with an RFC 3339 time.

6. **Six `create analysisrun` error rows** (Usage, MultipleFromSources, UnresolvedArg, BadArg, NameNotSpecified, ClusterTemplateRunUnresolvedArg), and **TestCreateAnalysisRunFromClusterTemplateBadArg**, whose note lacks the sentence.
   - The named unit test calls `analysisRunToCreate` with a struct. It asserts neither the `Error: <text>` line nor the empty stdout for these errors, nor the way from the command line to the function (M9, M10).
   - Nothing is at risk in substance: `TestPluginCreateAnalysisRunFromATemplate` asserts the flags (CRE:243-252) and the error path of the same RunE (CRE:282-288), and the staying `TestLintInvalidRollout` asserts that cobra's error line reaches `o.ErrOut`.
   - Smallest fix: name `test/e2e:TestPluginCreateAnalysisRunFromATemplate` in the seven rows and give the BadArg row the sentence. Optionally add one usage mistake to the loop at CRE:273-281.

## 3. Wrong or weak

**Ledger rows**
- **Unit-only rows for tests that ran the command.** Nothing is lost, but the row should also name the cluster test:
  - the five `get` rows marked "row incomplete" (`TestPluginBinaryShowsARollout`);
  - TestListBlueGreenResource (`TestPluginListRolloutsAndExperiments`);
  - the seven create rows of gap 6.
- **TestWatchBlueGreenRollout** names `TestWatchExperimentClearsTheScreenAndPrintsTheExperiment`: that is the loop of another command, which the old test never ran. Harmless.
- **TestListWithWatch** says "after six failed attempts"; the code returns the error of the seventh (six are logged and waited after), as lP:265-266 has it.
- **TestCreateAnalysisRun** has its first sentence twice and does not say that its file changed.

**Assertions that cannot fail for what they say**
- CRE:250-252 says "the labels of the template go", but the file's only label has the key of the instance ID, so replacing and merging give the same map. The unit row cL:313-319 can tell them apart.
- `RecordedWrites` keeps only writes to the test's namespace (`test/fixtures/apicalls.go:320`, `:337`). "Nothing was sent" (CRE:288, for example) would not see a write to another namespace or to a cluster-scoped object.
- BIN:124-139 can fail for a broken `--no-color` only where TERM is not `dumb` (`cmd/get/get.go:164`).

**Stated as intended, looks like a defect**
- **`--instance-id` replaces the template's labels** (`create.go:330-337`), while without the flag they are kept. cL:313 marks it "What the code does"; CRE:250 and the ledger row state it as fact. The old test only asserted that the label is present.
- **A run made from a template in the cluster inherits its annotations**, including kubectl's last-applied-configuration, which then describes an AnalysisTemplate (CRE:259-264, marked "What the code does"). The ledger row says the test "pins what the run inherits" with no caveat. The unit row cL:307-311 states, unmarked, that the template's uid stays on the object sent.
- **Marked "What the code does" in the unit tests, with no ledger row:**
  - an unknown argument is dropped silently (cL:162) but taken when the template declares none (cL:191);
  - `metadata:` with nothing under it plus `--name` fails with "value cannot be set because .metadata is not a map" (cL:258);
  - the kind in a template file is not looked at (cL:298);
  - `=bar` is accepted (cL:375);
  - what follows the first JSON value of a file is ignored (cL:470);
  - a deleted Rollout prints nothing in `list --watch` (lP:126).

**Extractions**
- No behaviour change found for the commands of my packages.
  - `create.go`: the moved block is the old block line for line after the renames (mechanical diff); the namespace is asked for at the same point.
  - `list_rollouts.go`: same calls in the same order.
  - `util/completion/completion.go` (used by abort, pause, get): same results, including the nil slice.
  - abort, pause and get have no production change.

**Tests that stay** (8: `TestAbortCmdUsage`, `TestPauseCmdUsage`, `TestGetUsage`, `TestGetRolloutUsage`, `TestGetExperimentUsage`, `TestListCmdUsage`, `TestListRolloutsCmdUsage`, `TestListExperimentsCmdUsage`)
- Only the two lines that built the options changed; no assertion went. None uses a fake.
- The five new `TestWatchOfRollouts…` tests are not fake-free in substance: they replace the client's `Watch` call with a function of the test (lP:28-61, seam at `list_rollouts.go:107-113`). There is no fake clientset, but it is a hand-written stand-in for one client call; the row says so openly.

**Old tests that asserted less than they seem to**
- TestAbortCmd: see M13.
- TestListNamespaceAndTimestamp: passes with the list call limited to one namespace (M2b).
- The `-n test` of TestAbortCmd, TestAbortCmdError and TestPauseCmdError is ignored by the fake options.

**Example files**
- The old create tests were a strict read, by the plugin's reader, of `examples/rollout-canary.yaml`, `examples/experiment-with-analysis.yaml` and `test/e2e/functional/analysis-run-job.yaml`. A grep of Go tests found only `utils/tolerantinformer` reading them otherwise; I did not look further.

## 4. Counts

| Verdict | Count |
|---|---|
| equivalent | 23 |
| equivalent, row incomplete | 6 |
| partial, row says so | 7 |
| partial, row does not say (or only part) | 7 |
| not covered | 0 |
| nothing to cover | 0 |
| not reviewed | 0 |
| **Total** | **43** |

- **Partial, row says so (7):** six create error rows and TestListNamespaceAndTimestamp.
- **Partial, row does not say (7):** TestCreateAnalysisRunFromClusterTemplateBadArg, TestWatchRolloutNotFound, TestExperimentRollout, TestGetExperiment, TestGetRolloutWithExperimentJob, TestGetAbortedRollout, TestListWithWatch.

# Review B: old unit tests of the kubectl plugin, 55 rows

Nothing on this list would be lost outright except two small things in `promote` and one part that the ledger already says is not carried over. A further eight rows are sound only if you count a cluster test the row does not name. The extractions change no behaviour in my packages.

## How I checked

- **Worktree:** `7e3791be`, clean at the end (`git status --short` prints nothing).
- **Ran:** the unit tests of the ten packages (all pass), and 41 one-line breaks of production code, each undone with `git checkout`. For each break I noted which old tests and which remaining unit tests fail.
- **Ran:** a coverage comparison per package, with and without the tests to delete. It lists the statements only the old tests execute.
- **Ran:** a probe for what cobra writes for the deprecated flags when a command is wired as the component tests wire it (appended to a tracked test file, then restored).
- **Type-checked, not run:** `go vet -tags e2e ./test/e2e/` exits 0 (29 s). This goes slightly beyond the brief's "run only tests of packages under `pkg/kubectl-argo-rollouts`"; no cluster test was run.
- **By reading:** every cluster test and the helpers it calls. None of the cluster tests my rows name is skipped by default.

Scripts and inputs are in `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-plugin/b/` (`mut.py`, `cover.py`, the `*.json` specs).

**Verdict labels.** "equivalent*" means everything the old test asserted is asserted, but only when a test the row does not name is counted: the row is wrong, nothing is lost. "ran" covers the unit side; the cluster side is always by reading.

**File abbreviations.**

| Short | File |
|---|---|
| PL | `pkg/kubectl-argo-rollouts/cmd/promote/promote_logic_test.go` |
| RL | `pkg/kubectl-argo-rollouts/cmd/restart/restart_logic_test.go` |
| SL | `pkg/kubectl-argo-rollouts/cmd/set/set_image_logic_test.go` |
| SR | `pkg/kubectl-argo-rollouts/cmd/set/set_image_retry_logic_test.go` |
| STL | `pkg/kubectl-argo-rollouts/cmd/status/status_logic_test.go` |
| TL | `pkg/kubectl-argo-rollouts/cmd/terminate/terminate_logic_test.go` |
| UL | `pkg/kubectl-argo-rollouts/cmd/undo/undo_logic_test.go` |
| CL | `pkg/kubectl-argo-rollouts/util/completion/completion_logic_test.go` |
| OL | `pkg/kubectl-argo-rollouts/options/options_logic_test.go` |
| CT | `test/e2e/plugin_commands_test.go` |
| VT | `test/e2e/plugin_view_test.go` |
| BT | `test/e2e/plugin_binary_test.go` |
| LT | `test/e2e/plugin_list_test.go` |
| AE | `test/e2e/rollout_analysis_experiment_test.go` |
| BG | `test/e2e/rollout_canary_bluegreen_test.go` |
| FT | `test/e2e/functional_test.go` |
| CN | `test/e2e/canary_test.go` |

## 1. Table

### cmd/promote

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestPromoteSkipFlagOnBlueGreenError | Blue-green Rollout, `promote NAME -a`: error, nothing on stdout, the refusal text on stderr. | Refusal and no patch: PL:329-335, 366-369. That the command hands it on: only CT:408-413, for the other refusal, not named by the row. `-a`: nowhere. | partial | ran / reading |
| TestPromoteSkipFlagOnNoStepCanaryError | Canary without steps, `promote NAME -c`: error, nothing on stdout, the refusal text on stderr. | Refusal: PL:342-348. Hand-on: CT:408-413 (with `--skip-all-steps`, not named). That `-c` or `--skip-current-step` reaches the decision: nowhere. | partial | ran / reading |
| TestPromoteNoStepCanary | Canary without steps, no flag: no error, something on stdout, stderr empty. | PL:160-167; CT:402-407 (exact line, no write). | equivalent | ran / reading |
| TestPromoteCmdSuccesSkipAllSteps | Canary with 2 steps, `-a`: a patch sets the step index to 2; prints `rollout 'guestbook' promoted`. | PL:281-287; CT:391-397 (one status patch, index 2, line). `-a`: nowhere; the cluster test uses `--skip-all-steps`. | partial (the shorthand only) | ran / reading |
| TestPromoteCmdSuccesFirstStepWithSkipFirstStep | Canary with 2 steps, `-c`: index becomes 1; prints the line. It passes when `-c` is not handed on, because no flag gives index 1 too. | Patch: PL:296-302. Line and sending: CT:378-386, not named. `-c` accepted: nowhere. | partial | ran / reading |
| TestPromoteCmdSuccesFirstStep | Canary with 2 steps, no flag: index becomes 1; line. | PL:126-133; CT:378-386; FT:170-180. | equivalent | ran / reading |
| TestPromoteCmdSuccessDoNotGoPastLastStep | Index 2 of 2 stays 2; line. | PL:141-148; CT:379-386 (third pass). | equivalent | ran / reading |
| TestPromoteCmdSuccessUnpause | `spec.paused` plus pause conditions: the unpause patch is sent; line. The pause conditions it asserts are cleared by its own reactor; it passes with the status patch removed. | PL:118-125 (both patches); CT:356-371 (both calls in order, stored result). | equivalent (new is stronger) | ran / reading |
| TestPromoteCmdPatchError | A patch that fails: the error comes back as it is, nothing on stdout. | CT:619-623 (real 403 on the status patch, no second patch); CT:657-662 (second patch refused). | equivalent | reading |
| TestPromoteCmdNotFoundError | Unknown name: NotFound on stderr, nothing on stdout. | CT:554, 563-570 (and no write). | equivalent | reading |
| TestPromoteCmdFull | `--full`, stable is not current: the promoteFull patch is sent; `fully promoted`. | PL:242-248; CT:416-425. | equivalent | ran / reading |
| TestPromoteCmdAlreadyFullyPromoted | `--full`, stable is current: no patch; `fully promoted`. | PL:249-257; CT:429-434. | equivalent | ran / reading |
| TestPromoteCmdFullWithSpecPaused | `--full` on a paused Rollout: the promoteFull patch is among those sent; `fully promoted`. Three assertions are on what its own reactor wrote; it passes with the unpause removed. | Both patches: PL:258-266. The line and the sending: CT:416-425, not named. | equivalent* | ran / reading |
| TestPromoteInconclusiveStep | Named for the inconclusive branch, but passes with that branch removed. It asserts that some patch is sent and the line. | Exact patch: PL:182-194; with the controller: AE:660-672. The line: CT:362, 382, not named. | equivalent* (new is stronger) | ran / reading |

### cmd/restart

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestRestartCmdSuccessSetNow | No `--in`: the patch has the command's own time in UTC to the second; `restarts in 0s`. | RL:31, 48-56; RL:75-81, 95; CT:247-253 (stored `2031-05-06T05:08:09Z` from a non-UTC time with a fraction). | equivalent | ran / reading |
| TestRestartCmdSuccessSetIn10Minutes | `--in 10m`: time plus 10 minutes; `restarts in 10m`. | RL:33; CT:255-261. | equivalent | ran / reading |
| TestRestartCmdPatchError | A patch that fails: error as it is, nothing printed. | CT:624-626. | equivalent | reading |
| TestRestartCmdNotFoundError | Unknown name: NotFound. | CT:555, 563-570. | equivalent | reading |

### cmd/retry

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestRetryRolloutCmd | The patch sent is the constant `retryRolloutPatch`; `rollout 'guestbook' retried`. It passes with the constant set to `abort:true`. | CT:224-229 (status patch, abort goes true to false, line); FT:77. | equivalent (new is stronger) | ran / reading |
| TestRetryRolloutCmdError | Unknown name: NotFound, nothing printed. | CT:556, 563-570; CT:277-284. | equivalent | reading |
| TestRetryExperimentCmd | The patch sent is the constant; `experiment 'guestbook' retried`. | CT:487-495 (status gone, spec as it was, line). | equivalent | reading |
| TestRetryExperimentCmdError | Unknown name: NotFound. | CT:557, 563-570. | equivalent | reading |

### cmd/set

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestSetImageCmd | `NAME=IMAGE`: the container of that name in all three lists gets the image, no other; `rollout "guestbook" image updated`. | SL:128-139, 208-218; SR:52-57; CT:808-831. | equivalent | ran / reading |
| TestSetImageCmdStar | `*=IMAGE`: every container. | SL:140-151; CT:817-821. | equivalent | ran / reading |
| TestSetImageCmdRolloutNotFound | Unknown Rollout: NotFound, nothing printed. | SR:79-84; CT:561, 563-570. | equivalent | ran / reading |
| TestSetImageCmdContainerNotFound | Unknown container: `unable to find container named "typo"`. | SL:175-180; SR:85-90; CT:834-839 (and nothing sent). | equivalent | ran / reading |
| TestSetImageConflict | First update conflicts, second succeeds: no error, the line once. | SR:66-72, 122-136 (two attempts, one line). That the command is wired to it: CT:823-830, not named. | equivalent* | ran / reading |
| TestSetImageWorkloadRef | With a workloadRef the image goes into the Deployment; `deployment "guestbook" image updated`. Rollout and Deployment share a name; it passes when the Deployment is looked up by the Rollout's name, and when the Rollout is written too. | SL:128-139; SR:58-65; CT:845-857 (different names, exact write list, Rollout untouched). | equivalent (new is stronger) | ran / reading |

### cmd/status

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestStatusRolloutNotFound | `status X --watch=false`, unknown name: `rollout.argoproj.io "…" not found`, nothing on stdout. | VT:171-174; BT:159-165. | equivalent | reading |
| TestWatchStatusRolloutNotFound | The same with the watch. | BT:160-165 (`status does-not-exist`). | equivalent | reading |
| TestStatusBlueGreenRollout | Paused blue-green, no watch: `Paused - BlueGreenPause`, no error. | STL:54-60, 134-136; command around it: BT:143-148, 188-191. | equivalent | ran / reading |
| TestStatusInvalidRollout | Invalid spec, no watch: `Degraded` on stdout and the degraded error. | STL:61-68. That the command prints the line and returns the error: BT:143-148, 181-191, not named and never for a Degraded Rollout. | equivalent* | ran / reading |
| TestStatusAbortedRollout | Aborted, no watch: the same with the abort message. | STL:69-76; command: as above, not named. | equivalent* | ran / reading |
| TestWatchAbortedRollout | Aborted, watched: one line `Degraded - <message>`, then the degraded error. | STL:159-165, 69-76; VT:321-340 (calls the watch function, not the command). The command's watch branch: BT:143-148, 181-185, not named. | equivalent* | ran / reading |
| TestWatchTimeoutRollout | Paused, `--timeout=1s`: one line, then `Rollout status watch exceeded timeout`. | STL:206-215, 54-60; VT:313-318. The error through the command: only BT:181-185, not named. | equivalent* | ran / reading |
| TestWatchStatusUpdateAfterDone | An update delivered after the watch has ended does not panic the command and prints nothing more. It is effective: with `close(rolloutUpdates)` added after the watch, the old test panics with "send on closed channel". | VT:325-340 has the view controller and the watch function, with a callback and channel of the test's own. The command's callback and channel (`status.go:70-75`): nowhere. | partial (the row says so, exactly) | ran / reading |

### cmd/terminate

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestTerminateAnalysisRunCmd | The patch sent is the constant `terminatePatch`; `analysisRun 'guestbook' terminated`. It passes with the constant set to `terminate:false`. | TL:35-42; CT:511-523 (`spec.terminate` true, rest as it was, line). | equivalent (new is stronger) | ran / reading |
| TestTerminateAnalysisRunCmdError | Unknown name: NotFound, nothing printed. | TL:68-77; CT:558, 563-570. | equivalent | ran / reading |
| TestTerminateExperimentCmd | The constant is sent; prints `experiment 'guestbook' retried` (sic). | TL:43-52; CT:499-509. | equivalent | ran / reading |
| TestTerminateExperimentCmdError | Unknown name: NotFound. | TL:68-77; CT:559, 563-570. | equivalent | ran / reading |

### cmd/undo

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestUndoCmd | No revision: the patch carries the template of revision 30 without the hash label; `rollout 'canary-demo' undo`. | UL:103-108; UL:526, 543-566; CT:951-959; BG:459-465. | equivalent | ran / reading |
| TestUndoCmdToRevision | `--to-revision=29`: template of that revision without the hash label; the line. | UL:109-114; UL:528; CN:810-813. The line and the flag through the command: CT:936-966, not named. | equivalent* | ran / reading |
| TestUndoCmdToRevisionOfWorkloadRef | workloadRef to a ReplicaSet or a Deployment: the workload gets the image of the revision; the line. | CT:963-970, 985-994 (exact call, template, Rollout untouched). | equivalent (new is stronger) | reading |
| TestUndoCmdToRevisionSkipCurrent | Revision the Rollout is at: `skipped rollback (…revision 31)`, no error. | UL:115-120; UL:530; UL:439-449; CT:935-940 (and nothing sent). | equivalent | ran / reading |
| TestUndoCmdToRevisionNotFoundError | Unknown revision: `unable to find specified revision 1 in history`. | UL:121-127; CT:943-948. | equivalent | ran / reading |
| TestUndoCmdNoRevisionError | No ReplicaSets: `no revision found for rollout "guestbook"`. | UL:128-134; CT:327-330. | equivalent | ran / reading |
| TestUndoCmdError | Unknown Rollout: NotFound. | CT:560, 563-570. | equivalent | reading |

### util/completion

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestRolloutNameCompletionFuncNoArgs | The Rollouts of the namespace whose name begins with what was typed, five inputs. | CL:55-59, 97-101; LT:160-173 (real list, other namespace left out). | equivalent | ran / reading |
| TestExperimentNameCompletionFuncNoArgs | The same for Experiments. | CL:61-63; LT:174-176. | equivalent | ran / reading |
| TestAnalysisRunNameCompletionFuncNoArgs | The same for AnalysisRuns. | CL:65-67; LT:177-179. | equivalent | ran / reading |

### viewcontroller

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestRolloutController | After `Start`, `GetRolloutInfo` answers with the Rollout named, also after the context has ended. | VT:162-168, 223-228; FT:1154, 1487. | equivalent | reading |
| TestRolloutControllerCallback | A registered callback is called with the info of the Rollout. | VT:178-204; VT:306-308. | equivalent | reading |
| TestExperimentController | The same for an Experiment. | VT:384-400, 434-438. | equivalent | reading |
| TestExperimentControllerCallback | The callback for an Experiment. | VT:403-431 (twice: as it is, and after a change). | equivalent | reading |

### options (added by the coordinator)

| Test | What it asserts | Where asserted now | Verdict | How |
|---|---|---|---|---|
| TestClientsets | With kubectl's `TestFactory` as the config source: `Namespace()` is `foo`; the three client accessors do not panic; the command returns no error. Nothing is called on the clients. | OL:71, 81 (namespace `foo` from a kubeconfig file); OL:92-114 (each accessor returns a client, keeps it, no error); OL:120-132; CT:300-341 (clients built from the flags reach the API server). | equivalent | ran / reading |

The three unit tests in `options_logic_test.go` use nothing of `cmdtesting` and no fake. They write a kubeconfig file into `t.TempDir()` pointing at `https://127.0.0.1:1`, build real clients with the production constructors, and never call them. The only test helper is `genericclioptions.NewTestIOStreams` (buffers). The file `options_test.go` still imports `cmdtesting`, for `TestClientsets` alone (line 10).

One thing only the old test sees: that `Namespace()` reads `o.RESTClientGetter` and not `o.ConfigFlags` (ran: with that swapped, only `TestClientsets` fails). In the plugin the two are the same object (`options.go:52-53`), so this is not behaviour of the plugin.

## 2. Gaps

1. **`promote --skip-current-step` / `-c` is never passed to the command by any remaining test.**
   - Rows: TestPromoteSkipFlagOnNoStepCanaryError, TestPromoteCmdSuccesFirstStepWithSkipFirstStep.
   - Ran: with `promote.go:71` handing `false` in place of `skipCurrentStep`, only TestPromoteSkipFlagOnNoStepCanaryError fails.
   - The cluster tests pass `--skip-all-steps` (CT:392, 408) and `--full` only. `TestPromoteUseBothSkipFlagError` only reaches the check at `promote.go:66`.
   - Smallest fix: one more step in `TestPluginPromotePatchesStatusAndSpec` after CT:413, `promote no-steps -c`. Expect the same error, empty stdout, no write, and this stderr (probed): `Flag --skip-current-step has been deprecated, use without the flag instead ex: promote ROLLOUT_NAME\nError: Cannot skip steps of a rollout without steps\n`.

2. **The shorthands `-a` and `-c` of `promote` are used by no remaining test.**
   - Rows: the four promote rows marked partial.
   - Ran: with both shorthands removed, the four old tests fail and the four that stay in the package pass.
   - Smallest fix: the step of gap 1 covers `-c`. For `-a`, write `-a` instead of `--skip-all-steps` at CT:392 or CT:408; the notice on stderr is the same text (probed: cobra names the long flag).

3. **TestWatchStatusUpdateAfterDone: the command's own channel is not exercised.** The row says so and is exact.
   - Ran: with `close(rolloutUpdates)` added after the watch in `status.go`, the old test panics and both logic tests pass.
   - By reading: `TestPluginStatusWatchOfARollout` uses a callback and channel of its own (VT:257-265), and the binary tests have no update during or after the watch.
   - Smallest fix: move `status.go:70-75` into a function that takes the view controller behind a two-method interface (`RegisterCallback`, `Run`). Unit-test it with a stub that sends once more after the function has returned. No client is needed.

The eight equivalent* rows need only a name added:

| Row | Add |
|---|---|
| TestPromoteCmdFullWithSpecPaused, TestPromoteInconclusiveStep | `scenario: test/e2e:TestPluginPromotePatchesStatusAndSpec` |
| TestPromoteSkipFlagOnBlueGreenError, TestPromoteSkipFlagOnNoStepCanaryError, TestPromoteCmdSuccesFirstStepWithSkipFirstStep (partial, but the same naming fix applies) | the same scenario |
| TestSetImageConflict | `scenario: test/e2e:TestPluginSetImageWritesTheImageWhereTheTemplateIs` |
| TestStatusInvalidRollout, TestStatusAbortedRollout, TestWatchAbortedRollout, TestWatchTimeoutRollout | `scenario: test/e2e:TestPluginBinaryShowsARollout, test/e2e:TestPluginBinaryWatchesARolloutUntilItsTimeout` |
| TestUndoCmdToRevision | `scenario: test/e2e:TestPluginUndoRestoresTheTemplateOfARevision` |

Optional: no test runs `status` as a command on a Degraded Rollout. The pieces are covered (STL rows, plus the same two statements run for Healthy and Paused), so I did not count it as lost. An abort and one more `status` run in `TestPluginBinaryWatchesARolloutUntilItsTimeout` would cover it.

## 3. Wrong or weak

**Ledger rows**
- **TestUndoCmdToRevision** lists `TestBlueGreenScaleDownDelayAndRollbackInsideIt` under `covered:` and says it calls undo "with a revision". That test is not in `b8d4cc3e`, and it calls `UndoRollout(0)` (BG:459). Only `TestCanaryDynamicStableScaleRollbackToStable` passes a revision (CN:810).
- **TestWatchStatusUpdateAfterDone** cites `status.go:73-86`. That is the numbering of `b8d4cc3e`; at `7e3791be` the block is `status.go:69-82`.
- **TestPromoteSkipFlagOnBlueGreenError / …NoStepCanaryError** say the `Error: <text>` line is cobra's. They do not say that the hand-on of the error is outside the unit test. Ran: with `PromoteRollout` dropping the error of `promotionPatches`, `TestWhatAPromotionSends` passes and both old tests fail.

**Named tests that cannot fail for part of what the row is about**
- The logic tests call the extracted function, so they cannot fail for anything in the command body. Confirmed by breaks that left every remaining unit test green:
  - promote printing nothing, or the wrong word for `--full`;
  - set image swapping container and image;
  - terminate experiment using the AnalysisRun message, or the terminate patch saying `false`;
  - status printing nothing without a watch, or returning the not-watched error after a watch;
  - undo printing nothing, sending no patch, or patching the Rollout instead of the workload.
- The rows that pair them with a component test are fine; the unit-only rows are the equivalent* ones.
- VT:339 ("what the watch printed, with what reached it after it had returned") cannot differ from what was printed before: the only writer has returned at VT:278.
- `TestClientsAreBuiltFromTheKubeconfigAndKept` cannot tell which kubeconfig a client was built from. `TestOptionsPanicWithoutAUsableKubeconfig` and CT:300-341 show that the flags are read.

**Defect-looking behaviour pinned by the replacements.** Each is commented "What the code does", so none is stated as intended; a fix will have to change these tests.
- `terminate experiment` prints "retried" (TL:43-52, CT:497-501).
- `set image` after five conflicts ends in a nil-pointer panic instead of the conflict (SR:97-109).
- `set image` looks for a Deployment whatever kind the workloadRef has (CT:867-876).
- `promote --skip-all-steps` on a Rollout without a strategy panics (PL:380-389).
- `promote` prints "promoted" or "fully promoted" having sent nothing (PL:160-167, 249-257).
- `restart --in <bad>` panics (`restart_test.go:40-46`).
- `undo` to a revision whose template only had more than the current one says "skipped" (UL:458-468).
- The option accessors panic without a usable kubeconfig (OL:116-132).

**Extractions.** None alters behaviour in promote, restart, set image, status, terminate, undo or completion: same calls, order, texts and early returns, by reading the diff. Retry and viewcontroller have no production change. The 55 old tests, whose bodies are unchanged since `b8d4cc3e`, pass on the new code.

**Tests that stay.**
- **Fakes:** none of the 17 staying tests in my nine packages references a fake in its body.
- **Assertions:** none lost one. Two gained: `TestRestartInvalidIn` now names the panic, and `TestSetImageCmdUsage` empties its buffers per pass.
- **Brief vs file:** the brief says three exceptions changed more than the options line. `body-exceptions.yaml` has nine entries that say more than the plain reason (38 entries, 29 plain). In my packages those are `TestRestartInvalidIn`, `TestSetImageCmdUsage` and the three completion `…OneArg` tests, which also dropped the helper and the testdata objects.

**To remove with the deleted tests** (only they use these):
- `set_test.go:26-38` (`getRollout`);
- `status_test.go:17` and `151-162` (`noWatch`, `updateOnWrite`);
- `completion_test.go:104-115` (`prepareCompletionTest`);
- the fake imports in each file.

The helper package `options/fake` cannot go with them: `hack/gen-docs/main.go` and `server/server_test.go` import it.

**Other**
- The header comment at VT:42-44 says the flags and the two error messages of `status` are "not run on a cluster by anything". `plugin_binary_test.go` now runs `--timeout` and one of the two messages (BT:181-184).
- Never asserted, before or after: that `status` reads the Rollout again after the watch (`status.go:77-81`). Removing it leaves every old and new unit test green.
- The corrected stderr expectations at CT:390-411, which have not run in CI, match what cobra writes in that wiring (probed with the fake client for the read).

## 4. Counts

| Verdict | Count | Tests |
|---|---|---|
| equivalent | 42 | all others |
| equivalent* (row names too little, nothing lost) | 8 | TestPromoteCmdFullWithSpecPaused, TestPromoteInconclusiveStep, TestSetImageConflict, TestStatusInvalidRollout, TestStatusAbortedRollout, TestWatchAbortedRollout, TestWatchTimeoutRollout, TestUndoCmdToRevision |
| partial | 4 | TestPromoteSkipFlagOnBlueGreenError, TestPromoteSkipFlagOnNoStepCanaryError, TestPromoteCmdSuccesSkipAllSteps, TestPromoteCmdSuccesFirstStepWithSkipFirstStep |
| partial, the row says so | 1 | TestWatchStatusUpdateAfterDone |
| not covered | 0 | |
| nothing to cover | 0 | |
| not reviewed | 0 | |
| **Total** | **55** | |

# Resolution

Added by the author of the tests, after the two reviews. The reviews are of
the tree at `7e3791be`. What was changed for them is in `8b9f1f93` (a unit
test and the extraction it needed), `8124c071` (cases on a cluster) and
`34f2441e` (rows of the ledger). The cases that were added on a cluster ran on
the fork, three passes with reruns off on four Kubernetes versions, and passed
every time (run 46458996305, `34f2441e`).

## Review A

| Point of the review | What was done |
|---|---|
| Gap 1, `TestListWithWatch`: nothing runs `list rollouts --watch` as a command | `TestPluginBinaryListWatchPrintsARolloutThatChanges` starts the plugin's binary with `list rollouts --watch`: the table, no line for a change that is in no column, a line when the replicas of the Rollout change, and the process still watching at the end |
| Gap 2, `TestWatchRolloutNotFound`: nothing runs `get rollout` with `--watch` for a name that is not there | `TestPluginBinaryShowsARollout` runs it: nothing on stdout, the error after "Error:", exit code 1. The run has three minutes, so a command that waited would fail the test |
| Gap 3, `TestExperimentRollout`, `TestGetRolloutWithExperimentJob`, `TestGetAbortedRollout`: nothing asserts that `get rollout` shows the Experiments and AnalysisRuns of the namespace under the Rollout | `TestPluginBinaryShowsWhatIsUnderARolloutAndAnExperiment`, through the command and not through the view: an Experiment and an AnalysisRun that the Rollout owns are under revision 1, the Experiment with its ReplicaSet and the pod the cluster runs for it. The jobs of an AnalysisRun are in the text of the unit table and in no object on a cluster; the rows say so |
| Gap 4, `TestGetExperiment`: the command is run by nothing, and no pod comes through the view of an Experiment | The same test runs `get experiment NAME --no-color` for an Experiment whose ReplicaSet has a pod, and `get experiment` for a name that is not there |
| Gap 5, `TestListNamespaceAndTimestamp`: `--timestamps` through the command | A run of `list rollouts --timestamps` in `TestPluginListRolloutsAndExperiments`: the header and a time before each line |
| Gap 6, seven rows of `create analysisrun` errors: the "Error:" line and the empty stdout for these errors are asserted nowhere | `TestPluginCreateAnalysisRunFromATemplate` runs the command with each of the seven mistakes: the error is returned, printed after "Error:", nothing is on stdout and nothing is sent. The seven rows name the test |
| Rows that name a unit test only for a test that ran the command | Corrected: the five `get` rows and `TestListBlueGreenResource` name the cluster test that runs the command |
| `TestListWithWatch` says "after six failed attempts" | Corrected: it is the error of the seventh |
| `TestCreateAnalysisRun` has its first sentence twice and does not say that its file changed | Corrected |
| The old create tests were also a strict read of three files of the project | A row of `TestFilesThatCreateReads` reads the three files as the command reads a file, once as an object of any kind and once as their kind |
| The step for `--instance-id` cannot tell replacing the labels from merging them | The test has a template with another label: without the flag the run has both labels, with it only the instance ID. Marked as what the code does |
| `RecordedWrites` keeps only the writes to the test's namespace | So it is, and it is left so: "nothing was sent" in these tests is about the namespace of the test. A command that wrote elsewhere would not be seen by it |
| The run with `--no-color` can fail for a broken flag only where TERM is not `dumb` | Left as it is. The colours themselves are asserted nowhere, before or after |
| Behaviour stated as intended that looks like a defect (labels replaced by `--instance-id`, a run that inherits the annotations of its template, and six more in the unit tests) | None is changed. They are on the results page of the plugin, among the behaviour the maintainer may want changed, and the two steps of the cluster test say "What the code does" |
| The five `TestWatchOfRollouts…` tests put a function of the test in the place of the client's `Watch` call | So it is, and the row says it. The command on a real watch runs from the binary now, and the watch function on a real watch in the component test |

## Review B

| Point of the review | What was done |
|---|---|
| Gap 1, `promote --skip-current-step` is never passed to the command | Two steps of `TestPluginPromotePatchesStatusAndSpec` with `-c`: for a canary without steps the refusal, the notice that the flag is deprecated and nothing sent; for a canary with steps one patch of the status and the step index 1 |
| Gap 2, the shorthands `-a` and `-c` are used by no test | `-a` is what the test passes where it passed `--skip-all-steps`, and `-c` as above |
| Gap 3, `TestWatchStatusUpdateAfterDone`: the command's own channel is not exercised | As the review proposes: the lines of the command between the view and the watch are a function, `watchUntilDone`, that takes the view as an interface, and `TestWatchUntilDone` gives it a view that reports a change after the watch has ended. With the channel closed after the watch the test fails; 5 of 5 one-line mistakes are caught. Nothing the command does changed |
| Eight rows are sound only with a cluster test they do not name | The rows name it: the promote test, the set-image test, the two tests of the binary for `status`, the undo test |
| No test runs `status` as a command on a Degraded Rollout | `TestPluginBinaryWatchesARolloutUntilItsTimeout` aborts its Rollout and runs `status` with a watch and without: the line, the error with the message, exit code 1 |
| Row of `TestUndoCmdToRevision` names a test that is not upstream's and that calls undo without a revision | Corrected: the row names the one older test that passes a revision, and the component test for the line and the flag |
| Row of `TestWatchStatusUpdateAfterDone` cites lines of the baseline | The row no longer cites lines |
| The rows of the two skip-flag refusals do not say that the hand-on of the error is outside the unit test | They say it, and name the cluster test that has it |
| The header of `plugin_view_test.go` says the flags and error messages of `status` are run by nothing on a cluster | Corrected: the tests of the binary run them |
| Never asserted, before or after: that `status` reads the Rollout again after the watch | `TestWatchUntilDone` asserts it: the Rollout the command goes by is the one read after the watch, and an error of that read is returned |
| `TestClientsets`, added to the list | Equivalent by the review. It goes with the others; its row names the three unit tests and the component test |
| Behaviour pinned that looks like a defect | None is changed. They are on the results page of the plugin |
| Helpers and imports that only the deleted tests use; `options/fake` cannot go | Done with the deletion. `options/fake` stays: `server/server_test.go` and `hack/gen-docs/main.go` import it, and neither is part of this step |
