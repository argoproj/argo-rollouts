<!--
The two reviews below were written by two separate agents that had the code,
the old tests, the tests named for them in test/migration-ledger.yaml and the
rows of the ledger, and not the author's surveys, fix plans or reasoning. One
had the 16 outgoing tests of utils/ and the 15 tests of utils/ that stay with
changed bodies; the other the 12 outgoing tests of metricproviders/job and
server, the 18 tests of metricproviders/ that stay with changed bodies, and
hack/gen-docs. They are committed as they were written, except for a heading
added to the first. Paths under "scratchpad" in them are the reviews' own
working files, which are not in the repository. What was done about each of
their points is in "Resolution" at the end, which the author of the tests
added. The reviews are of the tree at `f29878e8`; several things they
describe are no longer so.
-->

# Review A: utils (16 outgoing tests, commit f29878e8)

I reviewed all 16 tests, and none of them is lost outright. 10 are equivalent, 5 are partial and 1 asserted nothing. The weakest spot is `TestGetTargetGroupBindingsByService`. A change that throws away what a successful LIST returns passes every test that stays; I ran it and only the old test failed.

I worked in my own worktree at `f29878e8`. The 7 packages pass with `go test -p 2`. The e2e package compiles with `go test -tags e2e -c`, but I have no cluster, so every cluster test is judged by reading. To test verdicts I broke production lines with `sed` and undid each with `git checkout --`, and the worktree is clean. By mistake I also left an empty file at `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-p6/a/probe_test.go.txt`. It is outside the worktree, and I did not delete it because the rules forbid deleting.

## 1. Table

| test | what it asserts | where that is asserted now | verdict | how |
|---|---|---|---|---|
| analysis:TestTerminateRun | A fake reactor answers every patch with the unchanged run and sets a flag if the patch bytes are `{"spec":{"terminate":true}}`. The test checks the flag and that no error comes back. It checks neither the name nor the patch type, and does not show what the patch does. | `test/e2e/experiment_controller_test.go:907-911` (via `terminateExperiment`, used by TestExperimentTerminate :924; the Experiment ends Successful :928). :1056-1058: only the run that is not required gets `spec.terminate`. No Rollout is involved, so this patch can only come from TerminateRun. | equivalent | Ran: sending `terminate:false` fails only the old test (no unit test in experiments/ or rollout/ reaches TerminateRun). The rest by reading. |
| analysis:TestCreateWithCollisionCounterNoController | A run without an owner reference gives the error "Supplied run does not have an owner reference". | `utils/analysis/helpers_logic_test.go:169-174` (also: no calls, nil result); :201-205 (owner reference that is not a controller) | equivalent | Ran: removing the check panics the table; narrowing it fails :201. |
| analysis:TestCreateWithCollisionCounterError | A create that fails with "intentional error" returns that error. | helpers_logic_test.go:175-182; :314-322 (same after a collision) | equivalent | Ran: treating every create error as AlreadyExists fails old and new. |
| analysis:TestCreateWithCollisionCounterStillRunning | The name is taken by an equal run of the same controller with no phase: that run is returned (the test compares the name only). | helpers_logic_test.go:183-190 (whole run and the calls), :213-219, :256-265 | equivalent | Ran: ignoring the controller UID fails rows :267-289. |
| analysis:TestCreateWithCollisionCounter | The name is taken by an equal run that Failed: the run is created as `foo.1` (name compared). | helpers_logic_test.go:191-198, :221-254 | equivalent | Ran: dropping the `Completed()` check fails old and new. |
| experiment:TestTerminate | Same shape as TestTerminateRun, for an Experiment. | `test/e2e/rollout_analysis_experiment_test.go:1146-1148` (another Experiment of the Rollout gets `spec.terminate`, the step's does not), :1153-1155 (after a promotion), :1163-1165 (after an abort) | equivalent | Ran: breaking `terminateExperimentPatch` fails only the old test. The rest by reading. |
| replicaset:TestGetPodsOwnedByReplicaSet | Two pods with the ReplicaSet's labels, one controlled by its UID and one with no owner: only the controlled one comes back. The selector and the namespace are not tested (both pods match). | `utils/replicaset/replicaset_logic_test.go:51-55` (same two pods, whole result), plus rows :56-86. The LIST and the glue: `test/e2e/canary_test.go:613` `MarkPodsReady("1",3)` (`fixtures/common.go:263` calls the function and times out if it returns no pods). | equivalent | Ran: breaking the filter fails new and old; dropping the LIST items fails only the old test, so that part rests on the cluster test (by reading). |
| ingress:Test_IngressWrapPatch | Networking: a patch returns the stored Ingress wrapped (backend "backend"); a patch of a missing Ingress gives an error and nil. #3/#4 are extensions/v1beta1. | Stored effect: `test/e2e/nginx_router_test.go:199-211, 222-227`. Client error passed on: :454-456 (403); `ingress_router_controller_test.go:115-146` (500, tried again). | partial (the row says so: return value, NotFound, #3/#4) | Ran: making networking patch, create and update return `nil, nil` fails only the old tests in utils/ingress. |
| ingress:Test_IngressWrapUpdate | #1: an update gives no error and a non-nil result. #2: a networking wrapper given a legacy Ingress gets an error and nil. The fake produced that error ("object does not implement the Object interfaces", seen by running); a real client would panic in `gentype.Client.Update` on `obj.GetName()`. #3/#4 are extensions. #5: zero mode gives an error. | #1 stored effect: `test/e2e/ingress_controller_test.go:118-124` (through `ingress/alb.go:78`). #5: `wrapper_logic_test.go:142-147`, with the text. | partial | Ran the probe of #2's error. The rest by reading. |
| ingress:Test_IngressWrapGet | #1: Get returns the Ingress (name, namespace). #2: missing Ingress gives an error and nil. #3/#4 extensions. #5: zero mode gives an error. | #1: nginx_router_test.go:314-330 (the router reads the canary Ingress through Get after a 409 and decides from it; same UID, no patch when it is as wanted). Error passed on: :351-353 (403). #5: wrapper_logic_test.go:148-150. | partial (the row says so: NotFound, #3/#4) | by reading |
| ingress:Test_IngressWrapCreate | #1: create in "different-namespace" returns the created Ingress with its name and namespace. #2: creating an existing Ingress gives an error and nil. #3/#4 extensions. #5: zero mode gives an error. | Stored: nginx_router_test.go:182-192. AlreadyExists passed on unchanged: :324. 403: :436-438. 500 tried again: ingress_router_controller_test.go:248-274. #5: wrapper_logic_test.go:154-159. | partial | Ran (same mutation as Patch). |
| istio:TestDoesIstioExist | A fake dynamic client with list kinds gives true (and one LIST). | `test/e2e/istio_router_test.go:758` (true), :761 and :804 (false on 403). The harness also sets IstioEnabled from it (`fixtures/shared.go:91`), and CI fails on skips not listed in expected-skips (`.github/workflows/testing.yaml:366-376`). | equivalent | by reading |
| istio:TestGetPrimaryClusterDynamicClient | Cluster ID in five cases: none, one, or two Secrets across all namespaces (first by namespace); a Secret only in another namespace, or one in the controller's. The kubeconfig is always unusable and the client is never looked at. | `test/e2e/istio_primary_cluster_test.go:181,185,196` (all namespaces); :125, :130 (one namespace); :140 (unusable kubeconfig gives the ID and no client) | equivalent | by reading |
| apisix:TestNewDynamicClient | Calls NewDynamicClient on a hand-written mock and asserts nothing; it passes unless it panics. | (It is exercised by `apisix_router_test.go:110` and :206-246.) | nothing to cover | by reading |
| apisix:TestDoesApisixExist | The mock's LIST answering `nil, nil` gives true; a LIST error gives false. | apisix_router_test.go:417 (true), :420-421 (false on 403) | equivalent | by reading |
| aws:TestGetTargetGroupBindingsByService | A TargetGroupBinding is returned for a port by number (80, ARN, ip) and by name (foo, instance). It also implies the LIST at `elbv2.k8s.aws/v1beta1` in the Service's namespace, and that the listed items are what gets decoded and filtered. | Decode and filter: `utils/aws/targetgroupbinding_logic_test.go:67-78`. LIST URL and error passed on: `rollout/clusterreads_logic_test.go:67-71`. | partial | Ran: `targetGroupBindingsOfService(tgbList.Items[:0], svc)` passes every utils/aws and rollout test; only the old test fails. |

## 2. Gaps

- **Test_IngressWrapPatch.** Not asserted anywhere: the returned Ingress, nil on error, and NotFound. #3/#4 were dropped with the maintainer's acceptance. The row states all of this exactly.
  - Smallest fix: in `TestNginxRouterMakesAndPatchesItsCanaryIngress`, call `ingresses.Patch(...)` directly. Assert that the result equals `s.GetIngressByName` (UID, resourceVersion, annotations). Then patch a missing name and assert `IsNotFound` and a nil result.
- **Test_IngressWrapUpdate.** Two things are asserted nowhere and the row does not mention them:
  - the non-nil returned Ingress of #1;
  - the error branch of the networking `update`. Subtest #2 was the only one that reached it, through a fake artifact. A real refusal, such as a 409 on a stale resourceVersion, is realistic for `ingress/alb.go`.
  - Smallest fix: in `TestIngressALBResetWhenItsRolloutIsGone` (or a copy of `TestALBIngressPatchIsTriedAgain`), add `FailControllerCalls{Verb:"update", Resource:"ingresses", Times:1}`. Assert the sync error and that the reset still lands.
- **Test_IngressWrapGet.** NotFound and nil on error are not asserted; the row says so.
  - Smallest fix: in `TestNginxRouterPatchesACanaryIngressThatItsCacheDoesNotHave`, call `onlyStable.Get(ctx, ns, "not-there", ...)` and assert `IsNotFound` and nil.
- **Test_IngressWrapCreate.** The Ingress that Create returns (name, namespace) is asserted nowhere; `nginx.go:301` discards it. The row's "Not kept" sentence names "a create in another namespace than the Ingress's", which the subtest did not do: it set the Ingress's namespace to the one it passed. And the sentence leaves out the returned value.
  - Smallest fix: call `routerIngresses(...).Create` directly in a nginx component test and compare the result with the stored Ingress. Correct the row.
- **TestGetTargetGroupBindingsByService.** Nothing asserts that the items of a successful LIST are the ones filtered and returned (`aws.go:274`). The row's "not asserted any more" names "the decoding of what an API server answers". That is a different thing, and the old test never asserted it either (its fake does no decoding).
  - Smallest fix: a serial component test that applies a minimal TargetGroupBinding CRD and two or three bindings, then calls `aws.GetTargetGroupBindingsByService` with the test's dynamic client.

## 3. Wrong or weak

**Ledger rows**
- `TestGetTargetGroupBindingsByService` lists `rollout:TestTargetGroupReadsAskTheCluster` under `covered:`. It is a unit test in rollout/, so the label should be `unit:`. It also stands on a hand-written HTTP transport that plays the API server: it records each request and answers with an error. It cannot fail for the success path.
- `Test_IngressWrapUpdate` puts subtest #2 under the maintainer's acceptance, but the reason given (extensions/v1beta1 is not served) applies to #3 and #4, not to #2, which is a networking/v1 call. The row's own argument for dropping #2 is correct: the asserted error came from the fake, and a real client panics.
- The notes for `TestTerminateRun` and `TestTerminate` say the old test asserted the patch "for the name it is given". The reactors checked neither the name nor the patch type. Nothing is lost by this.
- The brief says eleven other tests are dropped. The rows mark 9 (5 with no caller + 4 in utils/record).

**Named tests that could not fail for the behaviour**
- `TestPluginCommandsPatchExperimentsAndAnalysisRuns` (named for both terminate tests) never calls TerminateRun or Terminate. Both rows say so.
- `TestIstioPutsBackWhatIsChangedByHand` and `TestAPISIXCanaryStep` can fail for the exists-checks only through the CI check on unexpected skips.

**Pinned behaviour that looks like a defect.** Each is marked "What the code does." rather than stated as intended:
- A Running run that was already told to terminate is taken back as the new step's run (`helpers_logic_test.go:323-343`).
- Any error of the LIST, including a 403, means "Istio/APISIX not installed" (`istio_router_test.go:761`, `apisix_router_test.go:420`). A controller without list permission silently runs without them.
- One TargetGroupBinding that does not decode fails verification for every Service in the namespace.
- An unusable primary-cluster kubeconfig gives a cluster ID and no client, and the controller silently uses its own cluster (`istio_primary_cluster_test.go:133-140`).

One is stated as intended and is only misleading: a run whose owner reference is not a controller gets the error "does not have an owner reference" (`helpers_logic_test.go:201-205`).

**Seams and extractions.** These change nothing: `createWithCollisionCounter`, `targetGroupBindingsOfService`, `podsControlledBy`, `InitializeConfigFromConfigMap`, `downloadPlugins`. Calls, their order, errors and returns are the same; the only difference is that a config made from an empty ConfigMap holds an empty ConfigMap instead of nil, a field nothing reads. The same diff also carries real behaviour changes that are not seams:
- `metricNameRuleMatches`: `"*"` now matches every metric. Before, it was an invalid regular expression, so it matched nothing and the call returned the error "Rule didn't match any metric name(s)".
- `processNextWorkItem`: there is now a guard for a nil metrics server (no panic).
- `processNextWorkItem` also adds the key back after 100ms when a successful sync ends a streak of 10 or more retries.
- `CreatedBefore` is new and is used by `rollout/sync.go`.

**Tests that stay with changed bodies (question 2)**
- The 3 utils/controller tests, `Test_IngressWrapGetCached` and `Test_IngressWrapHasSynced`: no fake left, nothing lost. The removed objects were never read; EnqueueParentObject reads no lister.
- `TestPlugin`: no fake left, but three things went:
  - The NotFound branch of `InitializeConfig` is in no test (acknowledged). The subtest "no configmap found" now builds its config from an empty ConfigMap, so its name no longer describes it.
  - `InitializeConfig` reading the ConfigMap by name in `defaults.Namespace()` is only covered when the controller starts in the e2e tests.
  - `DownloadPlugins` reading the header Secret through the client is in no test, and no e2e test uses `headersFrom`. The row does not say this.
- `TestGetPluginInfo`: no fake left; lost the same ConfigMap read, which the cluster covers.
- The 8 utils/record tests: no fake clientset left. They use client-go's FakeRecorder and gomock mocks of the notification API.
  - `newTestEventRecorder` now builds the adapter as a literal instead of calling `NewEventRecorder`. The wiring of `NewEventRecorder` is asserted on the cluster by `TestRecorderStoresTheEventAndPostsTheNotification`.
  - `TestIncCounter` is stronger than before.
  - `TestRecordLog` and `TestIncCounter` no longer run the notification branch, which nothing asserted.

**Question 3.** No test of utils/ that stays uses a fake clientset, a fake dynamic client, a reactor or an informer over a fake; the only ones left are in the deleted and dropped tests. Fake helpers remain that should go with them:
- `NewFakeDynamicClient` in `utils/istio/istio_test.go`;
- `newMockedIngressWrapper` and the `k8sfake` import in `utils/ingress/wrapper_test.go`;
- `NewFakeEventRecorder` and `NewFakeApiFactory` in production `utils/record/record.go`, built on k8sfake.

Borderline: FakeRecorder in utils/record, and the transport stub in rollout/.

## 4. Counts

Equivalent 10, partial 5, not covered 0, nothing to cover 1. Not reviewed: none.

# Review B: Job metric provider and dashboard server tests (commit f29878e8)

The old tests can mostly be deleted, but not safely as things stand. The main problem is not lost coverage. The cluster tests that replace the Job tests will fail on their first run because they expect a create to be logged with a name, and the logger never records one. Six of the 12 old tests are fully covered by the tests their rows name. The other six each miss one narrow thing, or have a row that names too few tests.

I worked only in my own worktree (`/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-p6/b/work`, now clean). To check verdicts I broke one production line at a time, ran the package's tests with `-p 2`, and put the file back with `git checkout --`. The script is `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-p6/b/mut.sh`. I have no cluster, so cluster tests are judged by reading; I only compiled them (`go vet -tags e2e ./test/e2e/` is clean).

The changes I made to production code, referred to as M1–M8 and S1 below:

| Name | What I broke |
|---|---|
| M1 | Jobs never get an owner reference |
| M2 | The labels of `job.metadata` are dropped |
| M3 | A name collision is always an Error |
| M4 | A failed create is not marked as an Error |
| M5 | Terminate does not delete the Job |
| M6 | Garbage collection deletes the newest Jobs instead of the oldest |
| M7 | Garbage collection sorts newest first |
| M8 | Job names are cut one character too short |
| S1 | `getRollout` reads the dashboard's own namespace instead of the one in the request |

## 1. The 12 old tests

| Test | What it asserts | Where that is asserted now | Verdict | How |
|---|---|---|---|---|
| job:TestRun | With no Jobs, Run of a metric that has labels and annotations in `job.metadata` gives Running, StartedAt set, FinishedAt nil and job-name `<uid>.<metric>.1`. A Job of that name is created in the run's namespace with the UID label, the metadata labels and annotations, and the run as controller owner. A second Run after a result with Count 1 gives `.2`. In passing: `GetMetadata` is nil. | `job_logic_test.go:104-125` (whole Job, `.1` and `.2`); `job_provider_test.go:168-192`; `experiment_test.go:70-71`. **GetMetadata nil: nowhere.** | partial | ran M1, M2: old test and TestTheJobOfAMeasurement both fail |
| job:TestRunCreateFail | Every create fails with a plain error: phase Error and FinishedAt set. Its message check has the arguments reversed (`Contains(errMsg, Message)`), so it passes with an empty message. In passing: `GetMetadata` is nil. | `job_provider_test.go:278-284` (create refused with 403: Error, message prefix, StartedAt, FinishedAt, no Metadata, no Job). **GetMetadata: nowhere.** | partial | ran M4: old test fails, no remaining unit test does |
| job:TestRunCreateCollision | The run's own Job already exists: Run gives Running and FinishedAt nil. | `job_provider_test.go:194-201`, plus another run's Job giving Error at 203-215 | equivalent | ran M3: old test fails, no unit test does; cluster test by reading |
| job:TestTerminateMeasurement | With the Job present and with it gone: Inconclusive and FinishedAt. It never asserts the delete: with the delete removed it still passes. | `job_provider_test.go:249-263` (adds the delete, the 404 on the second call, and that the Job is gone); `analysis_controller_test.go:449-457` | equivalent | ran M5 |
| job:TestTerminateError | Every delete fails: Error, message contains the error, FinishedAt. | `job_provider_test.go:286-296` (403, Job still there) | equivalent | ran M5: old test fails |
| job:TestGarbageCollect | 12 Jobs one second apart, limit 10: no error, 10 left, the two oldest are NotFound, the rest still exist. | `job_logic_test.go:339-345, 391-396` (which Jobs); `job_provider_test.go:313-332` (deletes in order, Jobs gone, newest kept, nothing more on a second call) | equivalent | ran M6: only the old test fails, so the delete loop is asserted only by the cluster test (by reading, 321-324). Ran M7: old test and both unit tests fail. |
| job:TestJobNameWithin63characters | A short metric name: Run's job-name and the created Job's name are `<uid>.short-job-name.1`, at most 63 characters. | Named test `job_logic_test.go:200-207, 285-289` covers the name function only. That Run uses this name for the Job and the measurement is in `job_logic_test.go:79` and `job_provider_test.go:174,177`, which the row does not name. | partial by its row; nothing is lost | reading, plus a passing baseline run |
| job:TestJobNameWithTruncation | A 65-character name: job-name has length 63 (length only). Its "Job submitted" check is an empty List with no error, which cannot fail. | `job_logic_test.go:208-215` (name as text); `job_provider_test.go:217-228` (cut name taken by the API server) | equivalent | ran M8 |
| job:TestLongJobName | A 71-character metric name (not 70 as its comment says): length 63; same empty List check. | `job_logic_test.go:216-223`; `job_provider_test.go:217-228` | equivalent | ran M8 |
| server:TestGetRollout | `getRollout(ns, name)` returns the stored Rollout with no error. Because the old test server's own namespace was empty, it also pinned that the request's namespace is the one used. | Answers checked against the stored Rollout at `server_api_test.go:78-82, 90-94, 103-108` (helper at 51-56). **The request's namespace versus the dashboard's own: nowhere.** | partial | ran S1: all 3 old server tests fail; the scenarios cannot fail (by reading) |
| server:TestSetRolloutImageReturnsRollout | No error within 1 second, and the answer equals the Rollout as it was before the change. That equality is an artefact of two fakes that do not share objects. | `server_api_test.go:78-86` (one update, `image:tag` joined, answer is the stored Rollout); errors at 123-130 | partial (namespace point only) | ran S1 |
| server:TestUndoRolloutReturnsRollout | Undo to revision 29 of the canary test data: no error, and the answer is the Rollout as the typed fake held it. | `server_api_test.go:90-98` (patch), 103-108 (skipped undo), 132-143 (errors) | partial (namespace point only) | ran S1 |

## 2. Gaps

- **TestRun and TestRunCreateFail: `JobProvider.GetMetadata` returning nil is no longer asserted anywhere.** It is trivial. To close it, add `assert.Nil(t, p.GetMetadata(v1alpha1.Metric{}))` to `job:TestType`, which stays.
- **The three server tests: nothing distinguishes the request's namespace from the dashboard's own.** `newDashboard` (`server_api_test.go:39-46`) sets the dashboard's namespace to the same namespace every request uses, so S1 goes unnoticed. To close it, build the dashboard in `TestDashboardSetImageAndUndoAnswerWithTheRolloutAsStored` with another namespace (for example `s.SecondNamespace()`).
- **TestJobNameWithin63characters: only the row is short.** Add `unit: TestTheJobOfAMeasurement` and `scenario: TestJobProviderCreatesTheJobOfAMeasurement` to it.

## 3. Wrong or weak

**1. Three replacement cluster tests cannot pass as written.**
- **Where:** `job_provider_test.go:175, 200, 212, 225, 247, 315` (and `job_provider_defects_test.go:75`).
- **What they expect:** writes logged as `"create jobs/<name>"`.
- **What the logger records:** the name is taken from the URL only (`apicalls.go:97-109`, `component.go:135-138`). A create is a POST to the collection, so it is logged as `create jobs`. The fixtures' own test agrees (`apicalls_test.go:33`), and other cluster tests expect `"create mappings"`.
- **Confirmed by a run:** I ran Run through a client against a local server; the request was `POST /apis/batch/v1/namespaces/dummynamespace/jobs`.
- **Effect:** these are `assert` calls, so the behaviour checks still run, but the three tests will fail on their first cluster run.
- **Fix:** expect `"create jobs"` and `"create jobs -> 409"`.

**2. A cluster test named as already covering TestGarbageCollect cannot fail for it.** `TestExperimentWithMeasurementRetentionMetrics` (`experiment_test.go:185`) only counts measurements; it asserts nothing about Jobs.

**3. A named test does not reach the code.** `TestDashboardActionsPatchTheRolloutTheyName`, named for TestGetRollout, never calls `getRollout`: promote, abort, retry and restart return their own result.

**4. Run is asserted by no test that has passed.** No unit test of Run remains. M3 and M4 pass every unit test. Only the cluster tests check Run, and they have not run yet and fail per item 1.

**5. Rows that pin a likely defect.** All are labelled "What the code does"; none presents a defect as intended. Only B1 also has a test of the intended behaviour (the known failure at `job_provider_defects_test.go:26`).
- Names the API server refuses: `job_logic_test.go:249-277` (survey B4).
- Condition order, and a Complete condition with status False counting as success: `resume_test.go:143-165`.
- Garbage collection counts the Jobs of another metric of the run: `job_logic_test.go:380-389` (survey B1).
- `newMetricJob` writes into the metric passed in: `TestNewMetricJobWritesIntoTheMetric` (survey B6).

Side note: M1 made `Run` panic at `job.go:184` when the existing Job has no controller owner. That is the known failure `TestJobProviderRunNextToAJobOfItsNameWithoutAController`.

**6. The production changes alter no behaviour.**
- The four `getSecret` variables make the same call with the same arguments as before.
- `jobsToDelete` sorts the caller's slice in place and returns the same count; the delete loop, the log line and the error returns are unchanged.
- `server` has no production change.

**7. `hack/gen-docs` generates the same docs (ran).** I temporarily changed its `main()` to write into `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-p6/b/docs-optionstest` and `/tmp/claude-0/-home-user/5e4760d8-7f6e-547b-8843-758fceae91fb/scratchpad/review-p6/b/docs-fake` (one with each kind of options), then restored it. The 34 files are identical to each other and to the committed `docs/generated/kubectl-argo-rollouts`, which has not changed since 62d3a0a7.

**8. The real read of the Secret is no longer run by any unit test.** With the default `getSecret` changed to return an empty Secret, all unit tests in datadog, influxdb, newrelic and wavefront still pass. For Wavefront, no test of any kind runs the real read. This is stated in the ledger row and the body-exceptions file.

### The 18 tests that stay with changed bodies

- **datadog (5): TestFindCredentials, TestRequestTimeout, TestRunSuite, TestRunSuiteV2, TestRunSuit.** The fake clientset's answer to any read became the same answer given through the seam. The environment-variable cases now get `&corev1.Secret{}`, which is what the fake turned nil into. Assertions unchanged. The client passed is nil.
- **influxdb TestNewInfluxdbAPI, newrelic TestNewNewRelicAPIClient and TestAccountIDOverrideReachesQuery, wavefront TestNewWavefrontAPI.** Same change. The "secret not found" subtests replace the seam only for that subtest. Assertions unchanged.
- **job (9): TestType, the 7 Resume tests, TestTerminateMeasurementNoMetadata.** Only the line that builds the provider changed, to `newListerJobProvider`: the generated listers over in-memory stores, with a nil client. Shared helpers are unchanged and all 18 pass.

The only loss is item 8 above. All 18 are free of a fake or mock Kubernetes client.

### Fakes in tests that stay

None. The fake-based helpers, `newTestJobProvider` (`job_test.go:29-45`, fake clientset and informers) and `newTestServer` (`server_test.go:21-32`, fake options), are used only by the 12 listed tests and should go with them, along with their imports. The `mock_test.go` files mock the providers' own HTTP clients, not Kubernetes.

## 4. Counts

| Verdict | Number | Tests |
|---|---|---|
| Equivalent | 6 | RunCreateCollision, TerminateMeasurement, TerminateError, GarbageCollect, JobNameWithTruncation, LongJobName |
| Partial | 6 | TestRun and TestRunCreateFail (GetMetadata only); the three server tests (namespace point); TestJobNameWithin63characters (row only, nothing lost) |
| Not covered | 0 | |
| Nothing to cover | 0 | |
| Not reviewed | 0 | |

# Resolution

Added by the author of the tests, after the two reviews. The reviews are of
the tree at `f29878e8`. What was changed for them is in `eb91bf34` (the
create expectations of the Job provider tests), `af05423d` (answers to
review B) and `5ceade2d` (answers to review A). On the fork, three passes
with reruns off on four Kubernetes versions: the Job provider tests passed
every time in run 46600152935 (`eb91bf34`), and the three tests that were
added or changed for the reviews passed every time in run 46601740225
(`5ceade2d`), on their first run.

## Review A

| Point of the review | What was done |
|---|---|
| Gap, `Test_IngressWrapPatch`, `Test_IngressWrapGet`, `Test_IngressWrapCreate`: the Ingress the wrapper returns, no Ingress on an error, and NotFound are asserted nowhere | New component test `TestIngressWrapperAnswersWithTheIngressAsStored` (`test/e2e/ingress_wrapper_test.go`) calls the wrapper itself: create, get, patch and update return the Ingress as the API server stored it; a create of a taken name (409), a get and a patch of a name that is not there (404) return the error and no Ingress. The three rows name it |
| Gap, `Test_IngressWrapUpdate`: the returned Ingress of #1 and the error branch of the networking update | The same test: the update returns the Ingress as stored, and an update of a stale Ingress is refused (409) and returns the error and no Ingress, with the stored Ingress unchanged. The row names it and gives the right reason for #2 (a call of the other mode, which the product never makes) |
| Gap, `TestGetTargetGroupBindingsByService`: that the items of a successful LIST are the ones filtered and returned | New component test `TestTargetGroupBindingsOfAServiceAreReadFromTheCluster` (`test/e2e/aws_targetgroupbinding_test.go`) on a hand-written CRD without a schema (`test/e2e/crds/targetgroupbinding.yaml`, which CI applies with the others): five bindings, three of the Service, returned decoded and in the order listed; none for a Service of another namespace; a LIST refused with 403 returns the error and nothing |
| The aws row named `rollout:TestTargetGroupReadsAskTheCluster` as a test that was there before, and says it cannot fail for the success path | It is under `unit:` now, and the row says what it shows (the URL of the LIST and a failed LIST handed on) and that the success path is the new component test |
| The notes of `TestTerminateRun` and `TestTerminate` say the old tests checked the name of the patch | Corrected: the reactors checked the bytes only |
| The brief speaks of eleven other tests dropped, the rows mark 9 | The rows are right: 9 are dropped (the 5 tests of code that has no caller, which goes, and the 4 of utils/record), all accepted by the maintainer on 2026-12-01. The brief's number was wrong |
| `TestPluginCommandsPatchExperimentsAndAnalysisRuns` cannot fail for TerminateRun or Terminate; the Istio and APISIX exists-checks fail a scenario only through the CI check of skips | Both rows said so already. The skip check is part of every run on CI (`hack/testmigration skips`), so a wrong exists-check fails the run |
| Pinned behaviour that looks like a defect: a Running run told to terminate is taken back; any LIST error means Istio/APISIX is not installed; one undecodable TargetGroupBinding fails every Service; an unusable primary-cluster kubeconfig falls back to the controller's cluster; the message for a non-controller owner reference | Not changed: nothing the product does is changed in this migration. They are listed with the other candidates on the results page (`results.md` in this directory) for the maintainer |
| Behaviour changes in utils/ that are not seams: `"*"` in `metricNameRuleMatches`, the nil metrics server of a worker, the look again after a streak of retries, `CreatedBefore` | All four come from fixes of earlier phases that the maintainer asked for (`e8e0759b`, the six AnalysisRun defects; `da8eef0c`, the DestinationRule sync error; `086a0d9d`, the four defects of Phase 3), not from the seams of this phase, which the review found change nothing |
| `TestPlugin`: the read of the header Secret through the client is in no test, and the row does not say so | The row says so now. The subtest named "no configmap found" keeps its name: its body exception says it builds the config from an empty ConfigMap |
| Fake helpers left in tests that stay: `NewFakeDynamicClient` in `utils/istio/istio_test.go`, `newMockedIngressWrapper`, and `NewFakeEventRecorder` and `NewFakeApiFactory` in `utils/record/record.go` | They go in the deletion commits, with the tests that used them, as do `test/util.NewFakeDynamicClient`, `pkg/kubectl-argo-rollouts/options/fake` and `rollout/trafficrouting/apisix/mocks` |

## Review B

| Point of the review | What was done |
|---|---|
| 1. Three Job component tests cannot pass: they expect a create to be recorded with a name | Fixed in `eb91bf34` (the fork's first run of them, 46598359011, had failed for that alone); they passed in run 46600152935 |
| Gap, `TestRun` and `TestRunCreateFail`: `GetMetadata` giving nothing is asserted nowhere | New unit test `TestJobProviderHasNoMetadata`, named on both rows |
| Gap, the three server tests: nothing tells the request's namespace from the dashboard's own | `TestDashboardSetImageAndUndoAnswerWithTheRolloutAsStored` builds the dashboard with the test's second namespace as its own; its requests name the first |
| Gap, `TestJobNameWithin63characters`: the row names too few tests | It names `TestTheJobOfAMeasurement` and `TestJobProviderCreatesTheJobOfAMeasurement` too |
| 2. `TestExperimentWithMeasurementRetentionMetrics` cannot fail for `TestGarbageCollect` | Taken off the row |
| 3. `TestDashboardActionsPatchTheRolloutTheyName` does not reach `getRollout` | Taken off the row of `TestGetRollout` |
| 4. `Run` is asserted by no test that has passed | The component tests passed in run 46600152935, three passes on four versions |
| 5. Rows that pin a likely defect | Garbage collection across metrics is confirmed on a cluster and has a fix plan (`fix-plans/job-metric-garbage-collection-deletes-other-metrics-jobs.md`); so do the two other defects of `Run` the survey found, one of which ends the controller's process (`fix-plans/job-metric-without-controller-owner-panics.md`, `fix-plans/job-metric-in-a-job-namespace-adopts-any-job.md`). The names the API server refuses, the reading of Job conditions and the write into the metric passed in stay pinned and are on the results page |
| 6, 7. The production changes alter no behaviour; gen-docs generates the same docs | Nothing to do |
| 8. The real read of the Secret is run by no unit test; for Wavefront by no test at all | The HTTP providers' scenarios run it for Datadog, InfluxDB and New Relic. Wavefront stays without one: its client always asks `https://<address>/api/v2/`, and the address comes from the Secret, so no server of the test can answer it (`test/e2e/analysis_providers_test.go`). The row and the body exception say so |
| The fake-based helpers `newTestJobProvider` and `newTestServer` | They go in the deletion commit with the tests that use them |
