# Seeded bugs

Each patch in this directory deliberately breaks one behaviour of the
controller. They are not applied in normal builds. They exist to check the
tests: with a patch applied, the e2e tests that cover that behaviour must fail.

The test migration uses them as a before-and-after check. If a test failed
under a seeded bug before it was converted and passes under the same bug
afterwards, the conversion weakened it. `go run ./hack/testmigration killmatrix`
does that comparison.

## Running them

Dispatch the `Testing` workflow manually with `e2e_seeded_bugs` set to `all`
or to a comma-separated list of patch names without `.patch`. Each bug gets its
own e2e job, which applies the patch before building the controller. To try
one locally:

```
git apply test/e2e/seeded-bugs/02-setcanaryscale-replicas-ignored.patch
make test-e2e           # builds the patched controller into the test binary
git apply -R test/e2e/seeded-bugs/02-setcanaryscale-replicas-ignored.patch
```

## Adding one

- Change one behaviour in a few lines, written like a realistic mistake: an
  inverted condition, a skipped step, a wrong field, an off-by-one.
- Do not make the controller crash or fail every rollout. A bug that fails
  every test says nothing about any one of them.
- Do not patch code the test helpers in `test/fixtures` call. That breaks the
  tests themselves, not the controller.
- The patch must apply on its own to a clean tree, and both the controller and
  `go vet -tags e2e ./test/e2e/` must still build.

## The patches

| Patch | File | Behaviour it breaks |
|---|---|---|
| `01-setweight-step-ignores-progress-deadline` | `rollout/sync.go` | A canary sitting at a `setWeight` step is never marked Degraded when `progressDeadlineSeconds` passes. |
| `02-setcanaryscale-replicas-ignored` | `utils/replicaset/canary.go` | `setCanaryScale.replicas` is ignored, so the canary is scaled to zero instead of the requested count. |
| `03-spec-paused-progressing-condition-flap` | `rollout/sync.go` | Setting `spec.paused` on a fully promoted rollout makes the Progressing condition flap between Paused/Unknown and NewReplicaSetAvailable. |
| `04-canary-scaling-ignored-while-paused` | `rollout/sync.go` | A change to `spec.replicas` is not applied while a canary is paused at a step. |
| `05-canary-min-available-uses-maxsurge` | `utils/replicaset/canary.go` | Basic canary computes minimum availability from `maxSurge` instead of `maxUnavailable`, so it scales down too many pods during an update. |
| `06-ephemeral-metadata-not-switched-to-stable` | `rollout/ephemeralmetadata.go` | A fully rolled out ReplicaSet gets the canary/preview ephemeral metadata instead of the stable/active metadata. |
| `07-progress-deadline-ignores-pending-scaledown` | `rollout/sync.go` | A promoted rollout whose old ReplicaSet is still inside `scaleDownDelaySeconds` is marked Degraded once the progress deadline passes. |
| `08-scaledown-delay-revision-limit-off-by-one` | `rollout/replicaset.go` | `scaleDownDelayRevisionLimit` keeps one old ReplicaSet fewer than configured, so the newest old ReplicaSet is scaled down immediately when the limit is 1. |
| `09-abort-canary-service-reset-inverted` | `rollout/service.go` | On abort, the canary Service is pointed back at stable only when traffic routing is used (it should be only when it is not), so basic canary never resets it and dynamicStableScale resets it too early. |
| `10-abort-scaledown-deadline-guard-inverted` | `rollout/replicaset.go` | After an abort the scale-down deadline is added only while stable is not fully available, so a canary or preview ReplicaSet is never scaled down when stable is healthy and is annotated too early with dynamicStableScale. |
| `11-bluegreen-autopromotion-seconds-not-awaited` | `rollout/pause.go` | A blue-green rollout with `autoPromotionSeconds` promotes as soon as the pause starts instead of after the delay. |
| `12-bluegreen-abort-keeps-active-on-new-rs` | `rollout/service.go` | When a blue-green rollout aborts after promotion, the active Service stays on the new ReplicaSet instead of returning to stable. |
| `13-bluegreen-promoted-before-postpromotion-analysis` | `rollout/sync.go` | A blue-green rollout is marked stable right after the active switch, before post-promotion analysis has started. |
| `14-failed-step-analysis-does-not-abort` | `rollout/analysis.go` | A Failed inline (step) AnalysisRun no longer aborts the canary, which stays Progressing. |
| `15-inconclusive-background-analysis-does-not-pause` | `rollout/analysis.go` | An Inconclusive background AnalysisRun no longer pauses the canary. |
| `16-experiment-step-analysis-hash-args-swapped` | `rollout/experiment.go` | An experiment step passes the stable and latest pod-template hashes to its analysis the wrong way round. |
| `17-experiment-service-not-deleted-after-scaledown` | `experiments/experiment.go` | The Service an Experiment creates for a template is left behind after the experiment finishes and its ReplicaSet is scaled to zero. |
| `18-restart-ignores-max-unavailable` | `rollout/restart.go` | A restart evicts every outdated pod in one pass instead of at most `maxUnavailable` at a time. |
| `19-rollback-window-off-by-one` | `rollout/sync.go` | `rollbackWindow.revisions` admits one revision too many, so a rollback just outside the window is fast-tracked and skips its steps and analysis. |
| `20-istio-destinationrule-canary-subset-hash` | `rollout/trafficrouting/istio/istio.go` | The canary subset of the Istio DestinationRule is labelled with the stable pod-template hash instead of the canary hash. |
| `21-pingpong-stable-not-flipped-on-promotion` | `rollout/sync.go` | When a ping-pong canary is promoted while ping is stable, the stable role stays on the ping Service instead of moving to pong, so the traffic router sends 100% back to the old Service. |
| `22-experiment-template-weights-not-routed` | `rollout/trafficrouting.go` | Experiment templates that set a `weight` get no traffic during an experiment step, because their weight is looked up by Service name instead of template name. |
| `23-header-mirror-route-steps-skipped-on-first-update` | `rollout/trafficrouting.go` | `setHeaderRoute` and `setMirrorRoute` steps are not sent to the traffic router during the first update of a rollout (revision 2), so the managed route is never created. |
| `24-apisix-stable-weight-not-reduced` | `rollout/trafficrouting/apisix/apisix.go` | The stable backend of the ApisixRoute stays at weight 100 instead of 100 minus the canary weight. |
| `25-duration-never-finished` | `rollout/sync.go` | `status.duration.finishedAt` is never set when a rollout is promoted, because completion needs more available replicas than the rollout asks for. |
| `26-duration-abort-not-completed` | `rollout/sync.go` | Aborting a rollout does not complete `status.duration`, so it has no `Aborted` completion status and a retry does not start a new duration. |
| `27-duration-restarted-by-scaling` | `rollout/sync.go` | A completed rollout that falls short of its desired replicas, for example after `spec.replicas` is raised, starts a new `status.duration` even though the pod template did not change. |
| `28-workloadref-deployment-never-scaled-down` | `rollout/scale_utils.go` | The Deployment referenced by `workloadRef` is never scaled down, so `scaleDown: onsuccess` and `scaleDown: progressively` leave it at its original size. |
| `29-invalid-spec-not-reported-degraded` | `rollout/sync.go` | A rollout with an invalid spec gets the InvalidSpec condition but its phase is calculated from the old status, so it is never reported as Degraded. |
| `30-condition-status-change-with-same-reason-ignored` | `utils/conditions/conditions.go` | A rollout condition is not updated when only its status changes, so Healthy, Paused, Completed and Available keep their first value and the RolloutNotCompleted event is not emitted for later updates. |
| `31-promote-full-not-carried-across-reconciles` | `rollout/sync.go` | `status.promoteFull` is cleared after the first reconciliation, so a full promotion that needs the new ReplicaSet to scale up first falls back to normal steps, pauses and analysis. |
| `32-malformed-object-fallback-result-discarded` | `utils/tolerantinformer/tollerantinformer.go` | For an object that fails strict decoding (for example a Rollout with an invalid resource quantity), the result of the lenient JSON fallback is thrown away and the half-converted object is cached, so every field declared after the bad one (for a Rollout, `strategy`) is missing and the rollout is reported InvalidSpec instead of being reconciled. |
| `33-progress-deadline-check-requeued-in-minutes` | `rollout/sync.go` | A stuck rollout is requeued for its progress-deadline check after `progressDeadlineSeconds` minutes instead of seconds, so it is marked Degraded far too late. |
| `34-restart-never-marked-complete` | `rollout/context.go` | `status.restartedAt` is never updated after a restart, so a restarted rollout stays Progressing ("rollout is restarting") after all its pods have been replaced. |
| `35-service-not-cleaned-up-while-rollout-exists` | `service/service.go` | A Service the rollout no longer references keeps its `rollouts-pod-template-hash` selector and managed-by annotation for as long as the rollout exists. |
| `36-analysis-secret-arg-read-by-arg-name` | `analysis/analysis.go` | An analysis argument with `valueFrom.secretKeyRef` is read from the Secret under the argument's name instead of the referenced key, so the AnalysisRun ends in Error unless the two happen to match. |
| `37-inconclusive-measurement-counted-as-failed` | `analysis/analysis.go` | An Inconclusive measurement is added to the metric's failed count instead of its inconclusive count, so the AnalysisRun ends Failed and aborts the rollout where it should end Inconclusive and pause it. |
| `38-failed-job-measurement-recorded-successful` | `metricproviders/job/job.go` | A job metric whose Job has failed, including one killed by `activeDeadlineSeconds`, is recorded as a Successful measurement. |
| `39-running-analysisruns-never-cancelled` | `rollout/analysis.go` | The rollout controller no longer terminates AnalysisRuns that are still running, so a background run keeps running after the rollout is promoted or aborted. |
| `40-successful-analysisrun-history-not-kept` | `utils/analysis/filter.go` | Successful AnalysisRuns are deleted as soon as they are no longer the rollout's current run, instead of being kept up to `successfulRunHistoryLimit`. |
| `41-istio-tls-route-weights-not-written` | `rollout/trafficrouting/istio/istio.go` | New weights for the TLS routes of an Istio VirtualService are not written back unless the VirtualService also has TCP routes. |
| `42-abort-not-cleared-on-fully-promoted-rollout` | `rollout/controller.go` | Aborting a rollout that is already fully promoted is no longer undone, so a healthy rollout becomes Degraded and its only ReplicaSet gets an abort scale-down deadline. |
| `43-dynamic-stable-scale-abort-weight-never-lowered` | `rollout/trafficrouting.go` | After an abort with `dynamicStableScale`, the canary weight is never lowered (the larger of the expected and current weight is used instead of the smaller), so the canary keeps its traffic and its pods. |
| `44-bluegreen-preview-never-scaled-up-after-resume` | `rollout/bluegreen.go` | A blue-green rollout with `previewReplicaCount` never passes the scale-up checkpoint after it is resumed, because the preview's available count is compared with `spec.replicas`, so the preview ReplicaSet stays at the preview size and the rollout is never promoted. |
| `45-bluegreen-promote-full-waits-for-post-promotion-analysis` | `rollout/sync.go` | A full promotion of a blue-green rollout with post-promotion analysis waits for that analysis, which a full promotion never starts, so the rollout stays Progressing. |
| `46-dry-run-failure-counted-in-run-summary` | `analysis/analysis.go` | A failed dry-run metric is counted in `status.runSummary.failed` instead of `status.dryRunSummary.failed`. |
| `47-measurement-retention-limit-ignored` | `analysis/analysis.go` | `measurementRetention` limits are looked up by AnalysisRun name instead of metric name, so they never apply and the default of 10 measurements is kept. |
| `48-worker-loop-requires-metrics-server` | `utils/controller/controller.go` | The shared worker loop reports a sync error to the metrics server without checking that there is one, so the first failed sync of the Istio DestinationRule worker, which has none, ends the controller with a nil-pointer panic. This is the defect fixed in `064b3513`, put back. It breaks the rule above about crashes on purpose: only a failed DestinationRule sync triggers it, which the ordinary tests do not cause (none in 30 runs). `TestIstioDestinationRuleCleanupConflict` causes one, and needs the controller inside the test binary. It has no result in the baseline. With the patch the run ends with the panic (fork run 46113147342): the controller takes the test process with it, so every test that was running or had not started is reported as failed. |

## The patches for the Experiment controller (`exp-*`)

These were written when the unit tests of the `experiments` package, which
ran its reconcile against a fake clientset, were replaced by unit tests
without a clientset and by the tests in `test/e2e/experiment_controller_test.go`.
They are a sample of mistakes in the code those unit tests executed. Each was
run against the old unit tests, the new unit tests and the e2e tests; the
table of which caught which is in
`test/migration-reports/experiments/seeded-bugs.md`. They have no result in
the `killmatrix` baseline, which is of the e2e suites before their
conversion.

Some of them the e2e tests cannot catch and are not meant to: a mistake in a
decision that only a unit test pins down. The table says which.

To run them, dispatch the workflow with `e2e_seeded_bugs` set to their names
and `e2e_test_options` set to `-run ^TestExperiment`.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `exp-01-required-analysis-done-ignored` | `experiments/experiment.go` | An experiment whose templates still run does not end when its required analyses have succeeded. |
| `exp-02-analysis-failure-ignored-while-running` | `experiments/experiment.go` | A failed, errored or inconclusive analysis does not end an experiment whose templates still run. |
| `exp-03-available-at-never-set` | `experiments/experiment.go` | status.availableAt is never set, so the duration never starts and no analysis is started. |
| `exp-04-required-analysis-not-awaited` | `experiments/experiment.go` | When the duration is over, an experiment does not wait for a required analysis that still runs. |
| `exp-05-failed-template-reported-as-error` | `experiments/experiment.go` | A template that failed puts the experiment in Error instead of Failed. |
| `exp-06-template-without-status-ignored` | `experiments/experiment.go` | A template that has no status yet does not keep the experiment Pending. |
| `exp-07-pending-analysis-reported-pending` | `experiments/experiment.go` | A pending analysis makes the experiment Pending instead of Running. |
| `exp-08-requeue-ignores-duration` | `experiments/experiment.go` | The experiment is not looked at again when its duration is over. |
| `exp-09-requeue-while-terminating` | `experiments/experiment.go` | A terminating experiment is still requeued for its duration and deadline. |
| `exp-10-requeue-not-the-earlier` | `experiments/experiment.go` | With a duration and a progress deadline, the experiment is requeued for the duration even when the deadline is earlier. |
| `exp-11-instance-id-not-on-run` | `experiments/experiment.go` | The AnalysisRun of an experiment does not get the controller's instance ID. |
| `exp-12-foreign-replicaset-taken-as-own` | `experiments/replicaset.go` | A ReplicaSet of the wanted name that another object controls is taken for the experiment's own. |
| `exp-13-replicaset-of-other-template-taken` | `experiments/replicaset.go` | A ReplicaSet of the wanted name that is annotated for another template is taken for this template's. |
| `exp-14-run-before-available` | `experiments/experiment.go` | The AnalysisRun is created before the experiment is available. |
| `exp-15-progress-deadline-never-fires` | `experiments/experiment.go` | A template whose pods never become available is never marked Failed. |
| `exp-16-invalid-spec-message-not-replaced` | `experiments/controller.go` | The InvalidSpec condition keeps its first message when the spec becomes invalid for another reason. |
| `exp-17-deleted-experiment-reconciled` | `experiments/controller.go` | An experiment that is marked for deletion is still reconciled. |
| `exp-18-terminate-does-not-reach-run` | `experiments/experiment.go` | spec.terminate does not terminate the experiment's AnalysisRuns. |
| `exp-19-no-scale-down-delay` | `experiments/experiment.go` | The ReplicaSet of a finished experiment gets no scale-down deadline and is scaled down at once. |
| `exp-20-scale-down-delay-not-removed` | `experiments/replicaset.go` | The scale-down deadline stays on the ReplicaSet when scaleDownDelaySeconds is set to zero. |
| `exp-21-service-deleted-while-pods-run` | `experiments/experiment.go` | The Service of a template is deleted as soon as the experiment is over, while its pods still run. |
| `exp-22-service-name-ignored` | `experiments/experiment.go` | The Service is named after the ReplicaSet even when the template asks for a name. |
| `exp-23-service-port-name-dropped` | `experiments/experiment.go` | The port of the Service does not get the name of the container port. |
| `exp-24-service-kept-when-no-longer-asked-for` | `experiments/experiment.go` | The Service of a template is not deleted when the template no longer asks for one. |
| `exp-25-run-missing-from-cache-is-lost` | `experiments/experiment.go` | An AnalysisRun that the cache does not have is reported lost without asking the API server. |
| `exp-26-replicaset-missing-from-cache-is-error` | `experiments/replicaset.go` | A ReplicaSet that exists and that the cache does not have is an error, without asking the API server. |
| `exp-27-scale-conflict-is-error` | `experiments/replicaset.go` | A conflict when scaling the ReplicaSet puts the template in Error instead of being retried. |
| `exp-28-replicaset-create-error-not-recorded` | `experiments/experiment.go` | A refused creation of the ReplicaSet is not recorded in the template's status. |
| `exp-29-service-create-error-not-recorded` | `experiments/experiment.go` | A refused creation of the Service does not put the template in Error. |
| `exp-30-run-create-error-not-recorded` | `experiments/experiment.go` | A refused creation of the AnalysisRun leaves the analysis Pending instead of in Error. |
| `exp-31-run-metadata-swapped` | `experiments/experiment.go` | The labels the experiment asks for on its AnalysisRuns are set with key and value swapped. |
| `exp-32-dry-run-not-passed` | `experiments/experiment.go` | The dry-run list of the experiment is not passed to its AnalysisRuns. |
| `exp-33-missing-template-not-checked-early` | `experiments/experiment.go` | A missing AnalysisTemplate is not noticed before the experiment is available. |
| `exp-34-scale-error-not-recorded` | `experiments/experiment.go` | A refused scaling of the ReplicaSet is not recorded in the template's status. |
| `exp-35-missing-replicaset-not-recreated` | `experiments/experiment.go` | A ReplicaSet that disappears while the experiment runs is not created again. |
| `exp-36-existing-run-never-adopted` | `utils/analysis/helpers.go` | An AnalysisRun that already exists under the wanted name is never taken over; a second one is created. |
| `exp-37-run-status-not-followed` | `experiments/experiment.go` | The phase of a running AnalysisRun is not copied into the experiment's status. |
| `exp-38-transition-time-always-now` | `experiments/experiment.go` | The transition time of every template is set to now in every reconcile, so the status is written about once a second for ever. |
| `exp-39-two-replicasets-per-template-accepted` | `experiments/replicaset.go` | Two ReplicaSets for one template are accepted; the last one listed wins. |
| `exp-40-inner-template-missing-ignored` | `experiments/experiment.go` | A template that refers to a template that does not exist is used without the missing one. |
| `exp-41-stopped-run-decides-the-experiment` | `experiments/experiment.go` | An Experiment without a required analysis that is told to end takes the end of a run it has stopped for its own result, when a pass sees that end before the Experiment's phase is written. It takes back a correction; see `test/migration-reports/fix-plans/experiment-analysis-status-stale.md`. |

## The patches for the analysis controller (`ana-*`)

These were written when the unit tests of the `analysis` package were taken
off the fake clientset and the tests in `test/e2e/analysis_controller_test.go`
were added. The unit tests kept their names; what changed under them is the
fixture. So each patch was run against the unit tests as they are upstream,
against the unit tests as they are now, and against the e2e tests; the table
of which caught which is in `test/migration-reports/analysis/seeded-bugs.md`.
`ana-21` to `ana-30` come from the independent review of that change, which
looked for what the new fixture no longer caught; the name the review gave
each is in brackets. They have no result in the `killmatrix` baseline.

Some of them the e2e tests cannot catch and are not meant to: what a single
sync returns, or a setting the controller of the e2e tests is never started
with. The table says which.

To run them, dispatch the workflow with `e2e_seeded_bugs` set to their names
and `e2e_test_options` set to `-run Analysis`.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `ana-01-deleted-run-reconciled` | `analysis/controller.go` | A run that is marked for deletion is still reconciled. |
| `ana-02-provider-error-message-lost` | `analysis/analysis.go` | When no provider can be made for a metric, the measurement does not say why. |
| `ana-03-provider-error-counted-as-failure` | `analysis/analysis.go` | When no provider can be made for a metric, the measurement is Failed instead of Error. |
| `ana-04-expired-run-not-deleted` | `analysis/analysis.go` | A run whose time to live has passed is not deleted. |
| `ana-05-ttl-after-success-ignored` | `analysis/analysis.go` | secondsAfterSuccess is ignored; a successful run goes by secondsAfterCompletion. |
| `ana-06-terminate-before-measurement-ignored` | `analysis/analysis.go` | A run that is terminated before its first measurement does not end. |
| `ana-07-secret-not-redacted-in-message` | `analysis/analysis.go` | The value of a Secret is not blanked out in the message of a measurement. |
| `ana-08-shared-secret-label-not-checked` | `analysis/analysis.go` | A Secret in the namespace for shared Secrets is read whether or not it carries the label. |
| `ana-09-shared-secret-read-from-own-namespace` | `analysis/analysis.go` | A shared Secret is looked for in the namespace of the run. |
| `ana-10-failed-measurement-not-counted` | `analysis/analysis.go` | A failed measurement is counted as a measurement and not as a failure. |
| `ana-11-consecutive-errors-not-reset` | `analysis/analysis.go` | A successful measurement does not set the count of consecutive errors back. |
| `ana-12-measurement-under-way-not-ended` | `analysis/analysis.go` | When a metric of a run fails, the measurement of another metric that is under way is resumed instead of ended. |
| `ana-13-invalid-metrics-not-refused` | `analysis/analysis.go` | A run whose metrics are invalid is not refused. |
| `ana-14-initial-delay-ignored` | `analysis/analysis.go` | A metric with an initial delay is measured at once. |
| `ana-15-dry-run-rule-without-match-accepted` | `utils/analysis/helpers.go` | A dryRun rule that matches no metric is accepted. |
| `ana-16-missing-secret-key-tolerated` | `analysis/analysis.go` | A key that the Secret does not have gives an empty value instead of an error. |
| `ana-17-completed-at-not-set` | `analysis/analysis.go` | A run that ends gets no completedAt. |
| `ana-18-completion-event-not-recorded` | `analysis/analysis.go` | No event says that a run has ended. |
| `ana-19-metric-terminated-message-lost` | `analysis/analysis.go` | A measurement that was ended with its run does not say so. |
| `ana-20-error-not-retried` | `analysis/analysis.go` | A measurement that could not be made counts as a measurement, so it is not tried again. |
| `ana-21-unknown-secret-mode-kept` | `analysis/controller.go` | [M1] NewController keeps a shared-secret mode that is unset or unknown instead of making it the strict one. |
| `ana-22-secret-read-namespace-and-name-swapped` | `analysis/controller.go` | [M2] The read of a Secret asks for the namespace as the name and the name as the namespace. |
| `ana-23-run-deletion-not-sent` | `analysis/controller.go` | [M3b] The deletion of a run whose time is up is not sent. |
| `ana-24-run-deletion-namespace-and-name-swapped` | `analysis/controller.go` | [M3c] The deletion of a run asks for the namespace as the name and the name as the namespace. |
| `ana-25-event-with-unredacted-message` | `analysis/analysis.go` | [M9] An event about a measurement that could not be made carries its message as the provider gave it, with the values of Secrets in it. |
| `ana-26-sync-error-for-run-marked-for-deletion` | `analysis/controller.go` | [S2] The sync of a run that is marked for deletion returns an error, so it is tried again and again. |
| `ana-27-sync-error-for-missing-run` | `analysis/controller.go` | [S3] The sync of a run that is gone returns an error. |
| `ana-28-status-write-at-deletion-mark` | `analysis/controller.go` | [S4] The sync of a run that is marked for deletion writes its status once. |
| `ana-29-requeue-without-the-run` | `analysis/analysis.go` | [M10] The requeue for the next measurement is asked for without the run. |
| `ana-30-completion-event-without-the-run` | `analysis/analysis.go` | [M12] The event that a run has ended is recorded about no object. |

## The patches for the service controller (`svc-*`)

These were written when the unit tests of the `service` package were taken
off the fake clientset and the tests in `test/e2e/service_controller_test.go`
were added. Each was run against the unit tests as they are upstream,
against the unit tests as they are now, and against the e2e tests; the table
of which caught which is in `test/migration-reports/service/seeded-bugs.md`.
They have no result in the `killmatrix` baseline.

`svc-13` to `svc-24` came later. They are mutants of the independent review
of this migration (`test/migration-reports/service-ingress-controller/behaviour-analysis.md`),
which found them caught by the unit tests on the fake clientset and by no
unit test after; the name in brackets is the review's.

To run them, dispatch the workflow with `e2e_seeded_bugs` set to their names
and `e2e_test_options` set to `-run Service`.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `svc-01-service-without-hash-not-skipped` | `service/service.go` | A Service without a hash in its selector is treated like one with: an orphaned one gets the clean-up patch. |
| `svc-02-rollout-enqueued-without-check` | `service/service.go` | The Rollout a Service names is enqueued whether or not it names the Service, so the Service is never cleaned. |
| `svc-03-rollout-from-index-not-enqueued` | `service/service.go` | A Service without the annotation never makes the Rollout that names it reconcile. |
| `svc-04-patch-of-missing-service-is-error` | `service/service.go` | A clean-up patch for a Service that is gone is an error, so it is tried again and again. |
| `svc-05-annotated-service-keeps-hash` | `service/service.go` | A Service with the annotation gets the patch that removes the annotation only: its selector keeps the hash. |
| `svc-06-missing-service-is-error` | `service/service.go` | The sync of a Service that is gone returns an error. |
| `svc-07-named-rollout-not-enqueued` | `service/service.go` | A Service with the annotation never makes its Rollout reconcile. |
| `svc-08-rollout-read-namespace-and-name-swapped` | `service/service.go` | The read of the Rollout asks for the namespace as the name and the name as the namespace. |
| `svc-09-clean-up-patch-not-sent` | `service/service.go` | The patch that cleans a Service is not sent. |
| `svc-10-index-has-no-keys` | `service/service.go` | The index of Rollouts by Service is empty. |
| `svc-11-clean-up-patch-is-empty` | `service/service.go` | The patch that cleans a Service changes nothing. |
| `svc-12-annotation-ignored` | `service/service.go` | The annotation that names the Rollout is ignored; the Rollout is looked for in the index only. |
| `svc-13-index-not-registered` | `service/service.go` | [S-W1] NewController does not put the index of Rollouts by Service on the informer. |
| `svc-14-services-lister-not-set` | `service/service.go` | [S-W2] NewController leaves the Controller without its lister of Services. |
| `svc-15-rollouts-index-not-set` | `service/service.go` | [S-W3] NewController leaves the Controller without the index of Rollouts. |
| `svc-16-kube-clientset-not-set` | `service/service.go` | [S-W4] NewController leaves the Controller without the clientset it patches Services with. |
| `svc-17-argoproj-clientset-not-set` | `service/service.go` | [S-W5] NewController leaves the Controller without the clientset it reads Rollouts with. |
| `svc-18-service-queue-not-set` | `service/service.go` | [S-W6] NewController leaves the Controller without its queue of Services. |
| `svc-19-patch-sent-as-json-patch` | `service/service.go` | [S-C1] The clean-up patch is sent as a JSON patch, which it is not. |
| `svc-20-rollout-read-in-another-namespace` | `service/service.go` | [S-C3] The Rollout is read in another namespace than the Service's. |
| `svc-21-annotation-patch-not-json` | `service/service.go` | [S-P1] The patch for a Service without the annotation is not valid JSON. |
| `svc-22-clean-up-patch-not-json` | `service/service.go` | [S-P2] The patch that cleans a Service is not valid JSON. |
| `svc-23-clean-up-patch-removes-ports` | `service/service.go` | [S-P4] The patch that cleans a Service removes its ports instead of the hash. |
| `svc-24-clean-up-sent-as-update` | `service/service.go` | [S-C9] The clean-up is sent as an update with an empty Service in place of a patch. |

## The patches for the ingress controller (`ing-*`)

These were written when the unit tests of the `ingress` package were taken
off the fake clientset and the tests in `test/e2e/ingress_controller_test.go`
were added. Each was run against the unit tests as they are upstream,
against the unit tests as they are now, and against the e2e tests; the table
of which caught which is in `test/migration-reports/ingress/seeded-bugs.md`.
They have no result in the `killmatrix` baseline.

`ing-13` to `ing-20` came later. They are mutants of the independent review
of this migration (`test/migration-reports/service-ingress-controller/behaviour-analysis.md`),
which found them caught by the unit tests on the fake clientset and by no
unit test after; the name in brackets is the review's.

To run them, dispatch the workflow with `e2e_seeded_bugs` set to their names
and `e2e_test_options` set to `-run Ingress`.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `ing-01-missing-ingress-is-error` | `ingress/ingress.go` | The sync of an Ingress that is gone, and is not a canary Ingress, returns an error. |
| `ing-02-nginx-rollout-not-enqueued` | `ingress/ingress.go` | A change to an nginx Ingress does not make the Rollout that uses it reconcile. |
| `ing-03-ingress-without-class-taken-for-nginx` | `ingress/ingress.go` | An Ingress without a class is treated as an nginx Ingress. |
| `ing-04-alb-rollout-not-enqueued` | `ingress/alb.go` | A change to an ALB Ingress does not make the Rollout that manages it reconcile. |
| `ing-05-alb-not-reset-when-rollout-is-gone` | `ingress/alb.go` | The ALB action of a Rollout that is gone is not reset. |
| `ing-06-alb-managed-annotation-kept` | `ingress/alb.go` | After a reset the annotation that lists what is managed stays, empty. |
| `ing-07-alb-reset-to-weight-zero` | `ingress/alb.go` | A reset action sends nothing to the stable Service. |
| `ing-08-alb-reset-drops-stickiness` | `ingress/alb.go` | A reset action loses the stickiness the action had. |
| `ing-09-alb-reset-takes-port-of-other-group` | `ingress/alb.go` | A reset action takes its port from a target group of another Service. |
| `ing-10-alb-unreadable-managed-annotation-is-error` | `ingress/alb.go` | A managed annotation that is not JSON is an error of the sync, so it is tried again and again. |
| `ing-11-index-has-no-keys` | `ingress/ingress.go` | The index of Rollouts by Ingress is empty. |
| `ing-12-alb-reset-although-rollout-exists` | `ingress/alb.go` | The ALB action is reset although the Rollout that manages it exists. |
| `ing-13-index-not-registered` | `ingress/ingress.go` | [I-W1] NewController does not put the index of Rollouts by Ingress on the informer. |
| `ing-14-wrapper-not-set` | `ingress/ingress.go` | [I-W2] NewController leaves the Controller without its way to Ingresses. |
| `ing-15-alb-classes-not-set` | `ingress/ingress.go` | [I-W3] NewController leaves the Controller without the classes of ALB Ingresses. |
| `ing-16-classes-swapped` | `ingress/ingress.go` | [I-W5] NewController takes the ALB classes for the nginx classes and the other way round. |
| `ing-17-rollouts-index-not-set` | `ingress/ingress.go` | [I-W6] NewController leaves the Controller without the index of Rollouts. |
| `ing-18-ingress-queue-not-set` | `ingress/ingress.go` | [I-W7] NewController leaves the Controller without its queue of Ingresses. |
| `ing-19-update-in-another-namespace` | `ingress/alb.go` | [I-U1] The reset of an ALB Ingress is sent to another namespace than the Ingress's. |
| `ing-20-update-without-name` | `ingress/alb.go` | [I-U2] The reset of an ALB Ingress is sent as an Ingress with the spec and the annotations and no name. |

## The patches for the Manager (`ctl-*`)

These were written when the tests of the `controller` package were taken off
the fake clientsets. They are mistakes in how the Manager runs: leader
election, the start of the controllers, and what `Run` returns. Each was run
against the unit tests of the package before that change and after it; the
table is in `test/migration-reports/controller/seeded-bugs.md`. "Before" is
commit `2e5844a4` of this branch and not upstream: 5 of the 12 tests, among
them all that catch one of these patches, and the code that returns errors
where upstream ends the process, are of this branch. A patch is the mistake
in the code as it is now; where the change moved the line, the run before
has the same mistake in the line as it was (`ctl-10`, `ctl-11`, `ctl-12`,
`ctl-15`, `ctl-19`), since the patch itself does not apply there. They have
no result in the `killmatrix` baseline.

`ctl-16` to `ctl-20` came later, from the mutants of the independent review
of the change (`test/migration-reports/controller/behaviour-analysis.md`);
the name in brackets is the review's. `ctl-16` is not in the Manager's code.

To run them on a cluster, dispatch the workflow with `e2e_seeded_bugs` set to
their names and `e2e_test_options` set to one quick test. The controller
inside the test binary runs without leader election; the patches about the
Lease show only with `e2e_controller` set to `external`.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `ctl-01-empty-lease-namespace-accepted` | `controller/controller.go` | Leader election without a namespace for the Lease is not refused. |
| `ctl-02-unsynced-caches-not-an-error` | `controller/controller.go` | Caches that are not synced when the context is done are not an error: the manager says it started. |
| `ctl-03-start-error-dropped-without-election` | `controller/controller.go` | Without leader election the error of starting is dropped. |
| `ctl-04-failed-leader-keeps-the-lease` | `controller/controller.go` | The line that makes a leader give up the Lease when it cannot start its controllers is gone. Nothing can observe it: the start fails only when its context is done, and then the leader election is over anyway. |
| `ctl-05-start-not-waited-for` | `controller/controller.go` | With leader election Run does not wait for the start of the controllers to return before it reads its error. |
| `ctl-06-healthz-server-not-shut-down` | `controller/controller.go` | Run returns without shutting the health server down. |
| `ctl-07-metrics-server-not-shut-down` | `controller/controller.go` | Run returns without shutting the metrics server down. |
| `ctl-08-lost-lease-is-an-error` | `controller/controller.go` | Run returns an error when the Lease is lost. |
| `ctl-09-lock-name-without-instance-id` | `controller/controller.go` | The Lease is the one of a controller without an instance ID, whatever the instance ID. |
| `ctl-10-lease-in-the-watched-namespace` | `controller/controller.go` | The Lease is looked for in the namespace the controller watches, not in the one of the leader election. |
| `ctl-11-lease-name-and-namespace-swapped` | `controller/controller.go` | The Lease is asked for with its name as the namespace and its namespace as the name. |
| `ctl-12-istio-always-there` | `controller/controller.go` | The manager takes every cluster for one with Istio. |
| `ctl-13-single-instance-returns-at-once` | `controller/controller.go` | Without leader election Run returns as soon as the controllers are started. |
| `ctl-14-run-drops-its-error` | `controller/controller.go` | Run returns nil whatever kept it from leading. |
| `ctl-15-lock-holder-is-not-the-identity` | `controller/controller.go` | The Lease is asked for with another holder than the identity the manager made for itself. |
| `ctl-16-istio-workers-cannot-start` | `rollout/trafficrouting/istio/controller.go` | [X01] The rollout controller panics when it has found Istio and starts its Istio workers. Not a mistake of the Manager: the Manager's tests ran this path on the fake clientsets and do not run it now. |
| `ctl-17-kube-informers-not-started` | `controller/controller.go` | [S03] The Manager does not start the informers of its kube factory. |
| `ctl-18-same-identity-for-every-instance` | `controller/controller.go` | [L08] Every Manager asks for the Lease as the same holder, whatever host and process it is. |
| `ctl-19-istio-never-there` | `controller/controller.go` | [C17] The Manager takes every cluster for one without Istio. |
| `ctl-20-informers-without-stop-channel` | `controller/controller.go` | [S19] The informers of the kube factory are started with no stop channel: they outlive the run. |

## The patches for the metrics server (`met-*`)

These were written when the tests of `controller/metrics` were taken off the
fake clientset. Each was run against the tests of the package as they are
upstream and as they are now; the table is in
`test/migration-reports/controller/seeded-bugs.md`. They have no result in
the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `met-01-available-replicas-are-all-replicas` | `controller/metrics/rollouts.go` | The gauge of available replicas of a Rollout shows all its replicas. |
| `met-02-paused-phase-from-progressing` | `controller/metrics/rollouts.go` | The gauge of the Paused phase of a Rollout is set when the Rollout is Progressing. |
| `met-03-no-rollout-listed` | `controller/metrics/rollouts.go` | The collector of Rollouts lists none. |
| `met-04-no-analysisrun-listed` | `controller/metrics/analysis.go` | The collector of AnalysisRuns lists none. |
| `met-05-no-analysistemplate-listed` | `controller/metrics/analysis.go` | The collector of AnalysisTemplates lists none. |
| `met-06-no-clusteranalysistemplate-listed` | `controller/metrics/analysis.go` | The collector of ClusterAnalysisTemplates lists none. |
| `met-07-no-experiment-listed` | `controller/metrics/experiments.go` | The collector of Experiments lists none. |
| `met-08-failed-phase-from-error` | `controller/metrics/analysis.go` | The gauge of the Failed phase of an AnalysisRun is set when the run is in Error. |
| `met-09-experiment-info-is-zero` | `controller/metrics/experiments.go` | The info gauge of an Experiment is 0. |

## The patches for the rollout controller (`ro-*`)

These were written when the unit tests of the `rollout` package that ran the
controller on fake clientsets were replaced. The numbered patches above are
mostly in that package too; they were chosen for behaviour a cluster test
asserts. These were not chosen: 45 blocks of code were drawn at random from
the 1554 blocks of `rollout/*.go`, without `trafficrouting.go`, that the old
unit tests execute, and one mistake was written into each. Three of the
blocks gave none, a log line and two returns at the end of a function, so
there are 42. Some break every Rollout (`ro-15`, `ro-43`), which the rule
above would not allow for a patch that is written by hand; they are what the
draw gave.

`ro-46` is not of the sample. It takes back the fix that the unit test
`TestPersistRolloutStatusDurationMetricEmittedAfterPatch` came with.

Each was run against the old unit tests, against the unit tests that remain
and, where no unit test that remains catches it, on a cluster; the table is
in `test/migration-reports/rollout/seeded-bugs.md`. They have no result in
the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `ro-01-analysis-skip-inverted` | `rollout/analysis.go` | Analysis runs are cancelled while an update is in progress and reconciled when there is nothing to analyse. |
| `ro-02-bluegreen-analysis-never-reconciled` | `rollout/analysis.go` | The pre- and post-promotion analysis of a blue-green Rollout are never started or followed. |
| `ro-03-current-runs-not-remembered` | `rollout/analysis.go` | The runs of this pass are not put into the context, so the status does not name the runs just created. |
| `ro-04-prepromotion-run-restarted-while-inconclusive` | `rollout/analysis.go` | A blue-green Rollout paused for an inconclusive pre-promotion run starts another run. |
| `ro-05-prepromotion-needs-new-run-inverted` | `rollout/analysis.go` | A pre-promotion run is started when one is there and not when none is. |
| `ro-07-failed-background-run-does-not-abort` | `rollout/analysis.go` | A failed background AnalysisRun no longer aborts the canary. |
| `ro-08-step-run-of-previous-step-kept` | `rollout/analysis.go` | The run of an earlier analysis step is taken for the run of the current one. |
| `ro-09-failed-step-run-does-not-abort` | `rollout/analysis.go` | A failed AnalysisRun of a step no longer aborts the canary. |
| `ro-10-runs-of-rollout-not-returned` | `rollout/analysis.go` | The controller finds none of the Rollout's AnalysisRuns. |
| `ro-11-bluegreen-pause-never-removed` | `rollout/bluegreen.go` | The pause before a blue-green promotion is not taken away when it is over. |
| `ro-12-pause-step-completion-inverted` | `rollout/canary.go` | A pause step counts as done while it lasts and as not done when it is over. |
| `ro-13-status-goes-on-after-promotion` | `rollout/canary.go` | After the new version is made stable the pass goes on to the step bookkeeping of an update in progress. |
| `ro-14-abort-step-index-one` | `rollout/canary.go` | An aborted canary is put at step 1 instead of step 0. |
| `ro-15-remarshal-returns-empty-rollout` | `rollout/controller.go` | The copy of the Rollout a pass works on is empty. |
| `ro-16-referenced-resources-error-inverted` | `rollout/controller.go` | The objects a Rollout refers to are never validated. |
| `ro-17-one-reference-error-ignored` | `rollout/controller.go` | A Rollout with exactly one invalid reference is not reported as invalid. |
| `ro-18-invalid-spec-written-only-when-both-changed` | `rollout/controller.go` | The InvalidSpec condition is written only when the generation and the message have both changed. |
| `ro-19-nginx-stable-ingress-not-collected` | `rollout/controller.go` | The stable Ingress of an nginx canary is not among the objects that are validated. |
| `ro-20-ephemeral-metadata-retry-without-wait` | `rollout/ephemeralmetadata.go` | The second attempt to update a pod's ephemeral metadata does not wait. |
| `ro-21-pause-step-always-over` | `rollout/pause.go` | A pause step that has not been reached, or whose time is not up, counts as over. |
| `ro-22-replicasets-of-the-cache-not-copied` | `rollout/replicaset.go` | The controller works on the ReplicaSets of its cache instead of copies. |
| `ro-23-scaledown-deadline-never-removed` | `rollout/replicaset.go` | The scale-down deadline is never taken off the new and stable ReplicaSets. |
| `ro-24-unhealthy-cleanup-newest-first` | `rollout/replicaset.go` | Unhealthy pods of old ReplicaSets are cleaned up newest ReplicaSet first. |
| `ro-25-scaledown-delay-count-inverted` | `rollout/replicaset.go` | ReplicaSets inside their scale-down delay are not counted against scaleDownDelayRevisionLimit, and the others are. |
| `ro-26-replicaset-reference-check-inverted` | `rollout/replicaset.go` | A ReplicaSet counts as referenced when the status names another hash. |
| `ro-27-restart-requeue-for-past-times` | `rollout/restart.go` | A restart at a future time is not scheduled, and one in the past is. |
| `ro-28-deployment-scale-zero-for-positive` | `rollout/scale_utils.go` | The Deployment of a workloadRef is scaled to zero for any positive target. |
| `ro-29-deployment-scale-floor-one` | `rollout/scale_utils.go` | The Deployment of a workloadRef is scaled to one where the target is below zero. |
| `ro-30-target-group-verification-skipped` | `rollout/service.go` | AWS target groups are never verified. |
| `ro-32-service-patched-without-annotation-check` | `rollout/service.go` | A Service that selects the right hash and lacks the managed-by annotation is left without it. |
| `ro-33-pause-stage-always-stops` | `rollout/stages.go` | The canary reconcile stops after the pause stage in every pass. |
| `ro-35-revision-sync-inverted` | `rollout/stages.go` | A changed pod template is not acted on in the pass that sees it. |
| `ro-36-rollback-window-reason-inverted` | `rollout/sync.go` | A fast rollback inside the window is recorded as outside it, and the other way round. |
| `ro-37-target-verification-inverted` | `rollout/sync.go` | A blue-green Rollout is made stable while its targets are unverified, and not once they are. |
| `ro-38-bluegreen-full-promotion-ignored` | `rollout/sync.go` | A full promotion of a blue-green Rollout does not make the new version stable. |
| `ro-39-bluegreen-never-completed` | `rollout/sync.go` | A blue-green update is never completed. |
| `ro-40-completion-status-only-overwritten` | `rollout/sync.go` | A promotion does not record how the update ended. |
| `ro-41-bluegreen-scaling-error-inverted` | `rollout/sync.go` | Scaling a blue-green Rollout fails when its ReplicaSets were scaled without an error. |
| `ro-42-scaledown-deadline-kept-on-full-scaledown` | `rollout/sync.go` | The scale-down deadline stays on a ReplicaSet that is scaled to zero. |
| `ro-43-duration-tracking-skipped` | `rollout/sync.go` | status.duration is not kept. |
| `ro-44-waiting-for-scaledown-inverted` | `rollout/sync.go` | A Rollout counts as waiting for a scale-down when an old ReplicaSet has no deadline. |
| `ro-45-progressing-message-inverted` | `rollout/sync.go` | The Progressing condition names the Rollout where it should name the new ReplicaSet. |
| `ro-46-duration-metric-counted-before-the-status-write` | `rollout/sync.go` | The duration of an update that has ended is counted in the metric before the status that records the end is written, so an end whose write fails is counted again in every pass that finds it. |

## The patches for the Istio traffic router (`ist-*`)

These were written when the unit tests of `rollout/trafficrouting/istio` that
ran the router and its controller on a fake dynamic client were replaced. As
for the rollout controller, they were not chosen: 40 blocks of code were drawn
at random from the 551 blocks of the package that the 66 unit tests which go
execute, and one mistake was written into each. One block gave none, the
return at the end of a constructor, so there are 39.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/trafficrouting/istio-seeded-bugs.md`. They have no
result in the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `ist-01-rule-of-a-deleted-rollout-is-an-error` | `rollout/trafficrouting/istio/controller.go` | A DestinationRule whose Rollout is gone is not cleaned: the sync ends in an error. |
| `ist-02-destinations-deleted-in-ascending-order` | `rollout/trafficrouting/istio/istio.go` | Destinations that are no longer wanted are deleted lowest index first, so the second deletion hits the wrong one. |
| `ist-03-route-found-by-another-name` | `rollout/trafficrouting/istio/istio.go` | The route a name stands for is the first one with another name. |
| `ist-04-one-named-tls-route-is-taken-as-none` | `rollout/trafficrouting/istio/istio.go` | With one TLS route named in the Rollout, the first TLS route of the VirtualService gets the weights whatever it matches. |
| `ist-05-one-matching-tls-route-is-not-enough` | `rollout/trafficrouting/istio/istio.go` | A TLS route of the Rollout that matches exactly one route of the VirtualService is reported as not found. |
| `ist-06-only-the-first-matching-tls-route` | `rollout/trafficrouting/istio/istio.go` | Of several TLS routes that match, only the first gets the weights. |
| `ist-07-single-tcp-route-not-inferred` | `rollout/trafficrouting/istio/istio.go` | A VirtualService with one TCP route and none named in the Rollout gets no weights in it. |
| `ist-08-one-matching-tcp-route-is-not-enough` | `rollout/trafficrouting/istio/istio.go` | A TCP route of the Rollout that matches exactly one route of the VirtualService is reported as not found. |
| `ist-09-only-the-first-tcp-route-is-searched` | `rollout/trafficrouting/istio/istio.go` | A TCP route is looked for in the first TCP route of the VirtualService only. |
| `ist-10-two-tls-routes-are-not-ambiguous` | `rollout/trafficrouting/istio/istio.go` | Two TLS routes and none named in the Rollout is accepted; the first gets the weights. |
| `ist-11-first-tcp-route-not-validated` | `rollout/trafficrouting/istio/istio.go` | The destinations of the first TCP route that gets the weights are not checked for the stable and the canary Service. |
| `ist-12-new-destination-index-off-by-one` | `rollout/trafficrouting/istio/istio.go` | A destination that is to be appended is looked up where there is none. |
| `ist-13-mirror-ignores-the-destinationrule-host` | `rollout/trafficrouting/istio/istio.go` | The mirror of a mirror route is the canary Service and not the host of the DestinationRule. |
| `ist-14-no-http-routes-are-returned` | `rollout/trafficrouting/istio/istio.go` | The HTTP routes of a VirtualService are read as none, where the port and the weights for a header or mirror route are looked up. |
| `ist-15-tls-patch-lands-in-the-first-route` | `rollout/trafficrouting/istio/istio.go` | A TLS route that got new weights is stored in place of the first TLS route. |
| `ist-16-tcp-patch-stored-among-the-tls-routes` | `rollout/trafficrouting/istio/istio.go` | A TCP route that got new weights is stored into the list of TLS routes. |
| `ist-17-mirror-copies-the-route-without-its-name` | `rollout/trafficrouting/istio/istio.go` | The route whose destinations and port a header or mirror route takes over is looked for without the names the Rollout gives. |
| `ist-18-tcp-patch-lands-in-the-first-route` | `rollout/trafficrouting/istio/istio.go` | A TCP route that got new weights is stored in place of the first TCP route. |
| `ist-19-removeroute-writes-back-all-routes` | `rollout/trafficrouting/istio/istio.go` | Taking a route out of a VirtualService leaves it in. |
| `ist-20-managed-and-other-routes-swapped` | `rollout/trafficrouting/istio/istio.go` | The routes named in managedRoutes are taken for the routes of the user. |
| `ist-21-removal-passes-over-a-failed-read` | `rollout/trafficrouting/istio/istio.go` | A VirtualService that could not be read is passed over like one that is not there when the managed routes are removed. |
| `ist-22-no-event-for-removed-managed-routes` | `rollout/trafficrouting/istio/istio.go` | No event says that the managed routes were removed. |
| `ist-23-weights-go-to-managed-routes-that-are-no-mirror` | `rollout/trafficrouting/istio/istio.go` | A weight is set in the managed routes that are no mirror routes, and not in the mirror routes. |
| `ist-24-a-single-step-route-is-not-removed` | `rollout/trafficrouting/istio/istio.go` | The step routes of a Rollout with one step are not removed. |
| `ist-25-removed-mirror-step-route-counts-as-failed` | `rollout/trafficrouting/istio/istio.go` | A mirror step route that was taken out counts as a failure, and nothing is written for it. |
| `ist-26-every-http-route-weighted-by-the-first` | `rollout/trafficrouting/istio/istio.go` | The new weights of every HTTP route are worked out from the destinations of the first one. |
| `ist-27-experiment-weight-added-to-stable` | `rollout/trafficrouting/istio/istio.go` | The weight of an experiment is added to the stable weight instead of taken from it. |
| `ist-28-additional-subsets-not-taken-from-stable` | `rollout/trafficrouting/istio/istio.go` | The weights of the additional subsets are not taken from the stable weight. |
| `ist-29-existing-experiment-destination-added-again` | `rollout/trafficrouting/istio/istio.go` | An experiment destination that is in the route already is appended a second time. |
| `ist-30-new-destination-overwrites-the-last-one` | `rollout/trafficrouting/istio/istio.go` | A new experiment destination takes the place of the last destination of the route. |
| `ist-31-host-cut-at-a-dash` | `rollout/trafficrouting/istio/istio.go` | A destination host is cut at its first dash, not at its first dot, before it is compared with the Services. |
| `ist-32-invalid-http-routes-are-no-error` | `rollout/trafficrouting/istio/istio.go` | HTTP routes that do not fit the Rollout are no error: nothing is written and nothing is said. |
| `ist-33-tls-routes-validated-without-the-rollouts` | `rollout/trafficrouting/istio/istio.go` | The TLS routes are validated as if the Rollout named none. |
| `ist-34-tcp-routes-validated-without-the-rollouts` | `rollout/trafficrouting/istio/istio.go` | The TCP routes are validated as if the Rollout named none. |
| `ist-35-event-for-a-destinationrule-that-was-not-written` | `rollout/trafficrouting/istio/istio.go` | UpdatedDestinationRule is recorded when the rule was not written, and not when it was. |
| `ist-36-subsets-of-no-experiment-are-kept-without-a-hash` | `rollout/trafficrouting/istio/istio.go` | A subset that belongs to no experiment is kept with an empty hash, and the subset of an experiment is removed. |
| `ist-37-tls-routes-that-are-there-are-not-found` | `rollout/trafficrouting/istio/istio.go` | The TLS routes of a VirtualService that has some are reported as not there. |
| `ist-38-header-route-not-put-in-order` | `rollout/trafficrouting/istio/istio.go` | A header route stays where it was appended, after the routes it should come before. |
| `ist-39-empty-match-values-are-written-and-set-ones-are-not` | `rollout/trafficrouting/istio/istio.go` | The exact, regex and prefix of a header match are written when they are empty and left out when they are set. |

## The patches for the ALB and nginx traffic routers (`alb-*`, `ngx-*`)

These were written when the unit tests of `rollout/trafficrouting/alb` and
`rollout/trafficrouting/nginx` that ran the routers on a fake clientset were
replaced. They were drawn as the ones for the Istio router were: 28 blocks of
code at random from the 160 blocks of the ALB package that the 34 unit tests
which go execute, and 12 from the 67 blocks of the nginx package that its 11
execute, with one mistake written into each block.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/trafficrouting/alb-nginx-seeded-bugs.md`. They have
no result in the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `alb-01-missing-ingress-is-no-error-for-a-weight` | `rollout/trafficrouting/alb/alb.go` | An Ingress that cannot be read is no error when a weight is set: the call ends there and says nothing. |
| `alb-02-weight-patch-sent-as-a-json-patch` | `rollout/trafficrouting/alb/alb.go` | The patch that sets a weight is sent as a JSON patch, which it is not. |
| `alb-03-weight-patch-from-the-annotations-the-ingress-has` | `rollout/trafficrouting/alb/alb.go` | The Ingress that is wanted for a weight is built from the annotations the Ingress has: there is never anything to send. |
| `alb-04-header-route-step-ignored` | `rollout/trafficrouting/alb/alb.go` | A header-route step does nothing. |
| `alb-05-header-route-for-the-wrong-list-of-ingresses` | `rollout/trafficrouting/alb/alb.go` | A header route is set for `ingresses` when the Rollout names one `ingress`, and for `ingress` when it names several. |
| `alb-06-header-route-ends-when-its-patch-was-worked-out` | `rollout/trafficrouting/alb/alb.go` | A header route whose patch was worked out is not written, and the call goes on when working it out failed. |
| `alb-07-no-event-for-a-header-route` | `rollout/trafficrouting/alb/alb.go` | No event says that a header route was written. |
| `alb-08-verify-flag-inverted` | `rollout/trafficrouting/alb/alb.go` | The setting that switches weight verification on switches it off, and the other way round. |
| `alb-09-status-for-the-load-balancer-not-made` | `rollout/trafficrouting/alb/alb.go` | The status entry for the load balancer is not made when there is none, and replaced when there is one. |
| `alb-10-status-list-not-grown-for-more-ingresses` | `rollout/trafficrouting/alb/alb.go` | The list of load-balancer statuses is not made longer when the Rollout has more Ingresses than it has entries. |
| `alb-11-a-single-ingress-is-never-verified` | `rollout/trafficrouting/alb/alb.go` | The weights of a Rollout with one Ingress are never verified. |
| `alb-12-only-the-first-ingress-is-verified` | `rollout/trafficrouting/alb/alb.go` | Of several Ingresses only the first is asked about at AWS. |
| `alb-13-aws-error-not-returned` | `rollout/trafficrouting/alb/alb.go` | An error of a call to AWS is not returned: the weights are simply not verified. |
| `alb-14-experiment-target-groups-looked-up-by-the-canary-service` | `rollout/trafficrouting/alb/alb.go` | The target groups of an experiment's Services are looked for under the canary Service. |
| `alb-15-status-of-every-ingress-written-into-the-first-entry` | `rollout/trafficrouting/alb/alb.go` | The name of every Ingress is written into the first entry of the status list. |
| `alb-16-verified-experiment-weights-not-counted` | `rollout/trafficrouting/alb/alb.go` | A target group of an experiment that has its weight is not counted as verified. |
| `alb-17-load-balancer-name-written-as-its-arn` | `rollout/trafficrouting/alb/alb.go` | The ARN of the load balancer in the status is its name. |
| `alb-18-canary-target-group-written-as-the-stable-one` | `rollout/trafficrouting/alb/alb.go` | The name of the canary target group is written into the status of the stable one. |
| `alb-19-unparsed-canary-arn-kept-as-full-name` | `rollout/trafficrouting/alb/alb.go` | A canary target group whose ARN cannot be parsed gets the whole ARN as its full name. |
| `alb-20-any-other-target-group-is-the-stable-one` | `rollout/trafficrouting/alb/alb.go` | Every target group that is not the canary's, except the stable one, is written into the status as the stable one. |
| `alb-21-unparsed-stable-arn-kept-as-full-name` | `rollout/trafficrouting/alb/alb.go` | A stable target group whose ARN cannot be parsed gets the whole ARN as its full name. |
| `alb-22-weight-action-taken-off-the-managed-list` | `rollout/trafficrouting/alb/alb.go` | Setting a weight takes the action off the list of annotations the Rollout manages. |
| `alb-23-condition-of-a-removed-header-route-stays` | `rollout/trafficrouting/alb/alb.go` | A header-route step without a match leaves the condition annotation of the route. |
| `alb-24-mirror-route-is-an-error` | `rollout/trafficrouting/alb/alb.go` | A mirror-route step is an error for the ALB router, where it was nothing. |
| `alb-25-managed-routes-removed-from-the-wrong-list-of-ingresses` | `rollout/trafficrouting/alb/alb.go` | Managed routes are removed for `ingresses` when the Rollout names one `ingress`, and for `ingress` when it names several. |
| `alb-26-first-ingress-keeps-its-managed-routes` | `rollout/trafficrouting/alb/alb.go` | The first Ingress of a Rollout keeps its managed routes when they are removed. |
| `alb-27-removal-sent-only-when-there-is-nothing-to-remove` | `rollout/trafficrouting/alb/alb.go` | The removal of managed routes ends when there is something to remove, and sends a patch when there is nothing. |
| `alb-28-path-of-the-first-managed-route-stays` | `rollout/trafficrouting/alb/alb.go` | Removing the managed routes takes their annotations out of the Ingress and leaves the path of the first one. |
| `ngx-01-canary-ingress-sends-to-the-stable-service` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress sends to the stable Service. |
| `ngx-02-class-of-the-stable-ingress-not-taken-over` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress does not get the ingressClassName of the stable Ingress. |
| `ngx-03-rules-without-the-stable-service-are-the-ones-taken` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress gets the rules that do not send to the stable Service, and not the ones that do. |
| `ngx-04-canary-annotation-says-false` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress is annotated as no canary. |
| `ngx-05-class-of-a-legacy-stable-ingress-not-taken-over` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress of an extensions/v1beta1 Ingress does not get its ingressClassName. |
| `ngx-06-legacy-rules-without-the-stable-service-are-the-ones-taken` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress of an extensions/v1beta1 Ingress gets the rules that do not send to the stable Service. |
| `ngx-07-only-the-first-stable-ingress-gets-a-canary-ingress` | `rollout/trafficrouting/nginx/nginx.go` | Of several stable Ingresses only the first gets a canary Ingress and its weight. |
| `ngx-08-canary-ingress-always-taken-as-missing` | `rollout/trafficrouting/nginx/nginx.go` | A canary Ingress that exists is taken as missing: it is created again on every call. |
| `ngx-09-canary-ingress-always-wanted-at-weight-zero` | `rollout/trafficrouting/nginx/nginx.go` | The canary Ingress is always wanted at weight 0. |
| `ngx-10-create-when-it-exists-and-patch-when-it-does-not` | `rollout/trafficrouting/nginx/nginx.go` | A canary Ingress that exists is created and one that does not is patched. |
| `ngx-11-already-exists-is-the-error-and-any-other-is-not` | `rollout/trafficrouting/nginx/nginx.go` | A create that is answered with "already exists" is an error, and one that fails for another reason goes on to read the Ingress. |
| `ngx-12-canary-ingress-patched-although-nothing-differs` | `rollout/trafficrouting/nginx/nginx.go` | A canary Ingress that is as wanted is patched all the same. |

## The patches for the traffic stage of the rollout controller (`fx-*`)

These were written when the last unit tests of `rollout/` that stood on the
fake-clientset fixture were replaced: 33 tests about what a pass asks of its
traffic routers, the verification of target groups and the first canary
stages. The sample for the rollout controller (`ro-*`) left
`rollout/trafficrouting.go` out, because its tests stayed at the time. These
are that part, drawn the same way: 20 blocks at random from the 130 blocks of
the file that the 33 tests execute, with one mistake written into each.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/rollout/fixture-seeded-bugs.md`. They have no result
in the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `fx-01-no-router-is-listed-for-any-traffic-routing` | `rollout/trafficrouting.go` | The list of the routers of a Rollout is empty whenever it has traffic routing. |
| `fx-02-alb-routing-gets-an-nginx-router` | `rollout/trafficrouting.go` | A Rollout with ALB traffic routing gets an nginx router for it. |
| `fx-03-apisix-router-for-every-rollout-but-those-with-apisix` | `rollout/trafficrouting.go` | A Rollout with any traffic routing but APISIX gets an APISIX router, and one with APISIX gets none. |
| `fx-04-no-router-is-built-for-a-rollout-with-traffic-routing` | `rollout/trafficrouting.go` | No router is built for a Rollout that has traffic routing. |
| `fx-05-a-single-router-is-not-returned` | `rollout/trafficrouting.go` | A Rollout with one traffic router gets none: the list is returned only when it has two or more. |
| `fx-06-traffic-routing-without-a-router-is-an-error` | `rollout/trafficrouting.go` | A Rollout whose trafficRouting names no router is an error in every pass, where it was a Rollout without routers. |
| `fx-07-app-mesh-routing-gets-an-ambassador-router` | `rollout/trafficrouting.go` | A Rollout with App Mesh traffic routing gets an Ambassador router for it. |
| `fx-08-traffic-stage-ends-once-its-routers-are-built` | `rollout/trafficrouting.go` | The traffic stage ends as soon as its routers are built without an error: no router is asked for anything. |
| `fx-09-rollback-to-stable-keeps-the-hash-of-the-new-replicaset` | `rollout/trafficrouting.go` | While traffic goes back to stable with dynamicStableScale, the router gets the hash of the stable ReplicaSet as the canary's, not that of the version that is being left. |
| `fx-10-managed-routes-removed-unless-fully-promoted` | `rollout/trafficrouting.go` | The managed routes are removed in every pass over a Rollout that is not fully promoted, and no step, abort or promotion is looked at. |
| `fx-11-failed-removal-for-a-canary-without-pods-ends-the-stage-quietly` | `rollout/trafficrouting.go` | When the managed routes cannot be removed for a canary without pods, the stage ends without an error. |
| `fx-12-step-weight-only-without-a-step-index` | `rollout/trafficrouting.go` | The weight of the current step is worked out for a Rollout without a step index only. |
| `fx-13-pass-held-back-when-stable-has-its-pods` | `rollout/trafficrouting.go` | The pass ends before any weight is set when stable has the pods for its share, and goes on when it has not. |
| `fx-14-no-step-routes-at-the-second-revision` | `rollout/trafficrouting.go` | The header and mirror routes of a step are not written during the first update of a Rollout. |
| `fx-15-old-weight-kept-before-the-hash-of-an-empty-canary` | `rollout/trafficrouting.go` | Before the router gets the hash of a canary without pods, the weight is set to what it was, not to 0. |
| `fx-16-hashes-given-to-the-router-the-wrong-way-round` | `rollout/trafficrouting.go` | The router gets the stable hash as the canary's and the canary's as the stable one. |
| `fx-17-experiment-destinations-not-given-with-the-weight` | `rollout/trafficrouting.go` | The destinations of an experiment are not given to the router when the weight is set. |
| `fx-18-status-weights-with-the-hashes-the-wrong-way-round` | `rollout/trafficrouting.go` | The weights in the status name the stable hash for the canary and the canary's for stable. |
| `fx-19-verified-weight-taken-as-not-verified` | `rollout/trafficrouting.go` | A weight that the router reports as in effect is taken as not verified, and one that is not as verified. |
| `fx-20-aborted-canary-service-switched-while-it-has-traffic` | `rollout/trafficrouting.go` | With dynamicStableScale, the canary Service of an aborted Rollout is put back on stable while the canary still has traffic, and not once it has none. |

## The patches for the SMI, App Mesh, Ambassador, APISIX and Traefik traffic routers (`smi-*`, `apm-*`, `amb-*`, `apx-*`, `trf-*`)

These were written when the unit tests of the five small router packages that
ran a router on a fake or a hand-written mock of a client were replaced. They
were drawn as the ones for the Istio router were, from the blocks of code
that the unit tests which go execute: 8 of the 72 blocks of
`rollout/trafficrouting/smi` (6 tests go), 11 of the 106 of `appmesh` (13
tests), 6 of the 56 of `ambassador` (1 test), 12 of the 120 of `apisix` (4
tests) and 3 of the 32 of `traefik` (2 tests). One mistake was written into
each block, by an agent that was given the blocks and not the tests. Three
blocks got none, because nothing in them can be got wrong in a way a
programmer would: the opening line of a function value, and the closing
`return` of two functions. That leaves 37 patches. The number in a name is
the place of its block in the draw, so there is no `smi-05`, `amb-06` or
`apx-05`.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/trafficrouting/small-routers-seeded-bugs.md`. They
have no result in the `killmatrix` baseline.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `smi-01-v1alpha1-patch-existing-and-desired-swapped` | `rollout/trafficrouting/smi/smi.go` | With the v1alpha1 API the patch of a TrafficSplit that is there is worked out from the wanted spec to the one it has: it is sent, and the weights stay as they were. |
| `smi-02-v1alpha1-patch-sent-as-a-json-patch` | `rollout/trafficrouting/smi/smi.go` | With the v1alpha1 API the patch that sets the weights of a TrafficSplit is sent as a JSON patch, which it is not. |
| `smi-03-v1alpha2-read-error-dropped` | `rollout/trafficrouting/smi/smi.go` | With the v1alpha2 API a TrafficSplit that is not there is not created: the error of the read is dropped, and the step goes on to the owner check of an object it never got. |
| `smi-04-v1alpha2-patch-from-desired-to-existing` | `rollout/trafficrouting/smi/smi.go` | With the v1alpha2 API the patch of a TrafficSplit that is there is worked out from the wanted spec to the one it has: it is sent, and the weights stay as they were. |
| `smi-06-v1alpha3-owner-check-on-the-v1alpha2-object` | `rollout/trafficrouting/smi/smi.go` | With the v1alpha3 API the owner check reads the v1alpha2 object, which is not set: a weight step on a TrafficSplit that is there panics. |
| `smi-07-created-and-not-created-events-swapped` | `rollout/trafficrouting/smi/smi.go` | A TrafficSplit that was created gets the event that its creation failed, and one that could not be created the event that it was created. |
| `smi-08-failed-creation-is-no-error` | `rollout/trafficrouting/smi/smi.go` | A TrafficSplit that cannot be created is no error for the weight step: the event says it failed and the call returns nothing. |
| `apm-01-stable-node-gets-the-canary-placeholder` | `rollout/trafficrouting/appmesh/appmesh.go` | A stable virtual node without a stable hash gets the placeholder of the canary: when there is no canary hash either, both virtual nodes get the same pod selector, which the admission hook of the App Mesh controller does not allow. |
| `apm-02-virtual-service-looked-up-by-the-rollout-name` | `rollout/trafficrouting/appmesh/appmesh.go` | The virtual service is looked for under the name of the Rollout, not under the name the Rollout gives for it. |
| `apm-03-virtual-router-read-error-not-returned` | `rollout/trafficrouting/appmesh/appmesh.go` | An error of reading the virtual router other than not-found, such as a virtual service that names no virtual router, is no error: the weight step succeeds and no weight is set. |
| `apm-04-router-written-without-the-new-weights` | `rollout/trafficrouting/appmesh/appmesh.go` | The virtual router that is written is the one that was read, not the copy with the new weights: the weights of its routes never change. |
| `apm-05-route-filter-inverted` | `rollout/trafficrouting/appmesh/appmesh.go` | When the Rollout names routes of the virtual router, the weight is set in every route but those. |
| `apm-06-unsupported-route-type-reported-at-the-wrong-field` | `rollout/trafficrouting/appmesh/appmesh.go` | A route of a type that is not supported is reported under the wrong field: the error points at the weighted targets of a route type without a name, where it pointed at the route. |
| `apm-07-hash-set-on-the-node-that-was-read` | `rollout/trafficrouting/appmesh/appmesh.go` | The hash is written into the virtual node that was read and not into the copy that is returned: the virtual node that is written keeps the pod selector it had. |
| `apm-08-grpc-route-not-supported` | `rollout/trafficrouting/appmesh/appmesh.go` | A gRPC route is taken as a route of a type that is not supported: a weight cannot be set on a virtual router that has one. |
| `apm-09-virtual-service-looked-up-as-a-virtual-router` | `rollout/trafficrouting/appmesh/resource_client.go` | The virtual service is looked for among the virtual routers: it is reported as missing, or a virtual router of its name is taken for it. |
| `apm-10-virtual-node-read-without-a-namespace` | `rollout/trafficrouting/appmesh/resource_client.go` | A virtual node is asked for without its namespace: it is not found, and the hashes of the ReplicaSets cannot be set. |
| `apm-11-router-name-and-namespace-swapped` | `rollout/trafficrouting/appmesh/resource_client.go` | The virtual router of a virtual service is looked for with its name and its namespace the wrong way round: it is reported as missing. |
| `amb-01-mapping-error-logged-and-not-returned` | `rollout/trafficrouting/ambassador/ambassador.go` | An error of a mapping is logged and not returned: SetWeight succeeds although a canary mapping could not be read, created or updated. |
| `amb-02-collected-errors-dropped-when-all-mappings-are-done` | `rollout/trafficrouting/ambassador/ambassador.go` | The errors of the mappings are collected and dropped: SetWeight returns no error once every mapping has been handled. |
| `amb-03-canary-mapping-built-from-its-own-name` | `rollout/trafficrouting/ambassador/ambassador.go` | A canary mapping that is not there is built from a mapping of its own name and not from the base mapping: that one is not found, and nothing is created. |
| `amb-04-canary-mapping-read-error-not-returned` | `rollout/trafficrouting/ambassador/ambassador.go` | An error of reading the canary mapping other than not-found is no error: SetWeight succeeds and the weight is not set. |
| `amb-05-canary-mapping-sends-to-the-stable-service` | `rollout/trafficrouting/ambassador/ambassador.go` | The canary mapping sends to the stable Service: the names of the two Services are given the wrong way round when it is built. |
| `apx-01-weights-written-beside-the-spec` | `rollout/trafficrouting/apisix/apisix.go` | The rules with the new weights are written beside the spec of the ApisixRoute and not into it: the weights in spec.http never change. |
| `apx-02-rules-dropped-when-read-without-an-error` | `rollout/trafficrouting/apisix/apisix.go` | A weight step empties the http rules of the ApisixRoute: rules that are read without an error are handled as a failed read, and the route is written back without them. |
| `apx-03-weight-set-in-the-rule-named-like-the-route` | `rollout/trafficrouting/apisix/apisix.go` | When the Rollout names rules, the weight is set in the rule that is named like the ApisixRoute and not in the rules it names. |
| `apx-04-weight-written-into-the-other-backend` | `rollout/trafficrouting/apisix/apisix.go` | A weight is written into the first backend that is not the one it is for: with a canary and a stable backend each gets the weight of the other. |
| `apx-06-header-route-read-error-not-returned` | `rollout/trafficrouting/apisix/apisix.go` | A header-route step whose ApisixRoute cannot be read is no error: nothing is written and the step succeeds. |
| `apx-07-new-header-route-is-a-plain-copy` | `rollout/trafficrouting/apisix/apisix.go` | A new header route is created as a plain copy of the Rollout's ApisixRoute: its rules have no header match, and both backends with the weights they had. |
| `apx-08-new-header-route-keeps-the-resource-version` | `rollout/trafficrouting/apisix/apisix.go` | A new header route keeps the resourceVersion of the route it is copied from, which the API server refuses in an object that is to be created. |
| `apx-09-stable-backend-stays-in-the-header-route` | `rollout/trafficrouting/apisix/apisix.go` | The stable backend is not taken out of a header route: the list of backends that is written is the whole one. |
| `apx-10-header-route-priority-one-below` | `rollout/trafficrouting/apisix/apisix.go` | A new header route gets a priority one below that of the Rollout's rule and not one above: APISIX takes the plain rule first, and the header route gets no requests. |
| `apx-11-prefix-match-not-anchored` | `rollout/trafficrouting/apisix/apisix.go` | A header match by prefix is not anchored at the start of the value: a header that has the prefix anywhere in it matches too. |
| `apx-12-removal-ends-at-the-first-route-that-is-there` | `rollout/trafficrouting/apisix/apisix.go` | Removing the managed routes ends at the first one that is there, with nothing deleted, and for one that is not there or cannot be read the removal goes on to the owner check of an object it never got. |
| `trf-01-reconciler-built-without-a-recorder` | `rollout/trafficrouting/traefik/traefik.go` | A router made by NewReconciler has no event recorder: when the TraefikService cannot be updated, sending the warning event panics where the error was returned. |
| `trf-02-error-of-setting-the-weights-dropped` | `rollout/trafficrouting/traefik/traefik.go` | An error of setting the weights is dropped: a TraefikService without the entry of the canary or the stable Service is written back as it is, and the step succeeds. |
| `trf-03-stable-entry-check-looks-at-the-canary-entry` | `rollout/trafficrouting/traefik/traefik.go` | A TraefikService without an entry for the stable Service is not reported: the check looks at the canary entry a second time, and writing the stable weight panics. |

## The patches for the kubectl plugin (`plg-*`)

These were written when the unit tests of `pkg/kubectl-argo-rollouts` that
ran a command on fake clientsets were replaced. They were drawn as the ones
for the routers were: 40 blocks of code at random from the 819 blocks of the
plugin that the 97 unit tests which then were to go execute (seed 20261130),
with one mistake written into each by an agent that was given the blocks and
not the tests. Six blocks got none, because nothing in them can be got wrong
in a way a programmer would, or because what they set is read by nothing:
that leaves 34 patches. The number in a name is the place of its block in the
draw, so there is no `plg-15`, `plg-24`, `plg-25`, `plg-30`, `plg-34` or
`plg-39`.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/kubectl-plugin/seeded-bugs.md`. They have no result
in the `killmatrix` baseline. Four of them make a command panic, and
`plg-40` makes `status` of a Rollout that is not there wait for ever.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `plg-01-abort-of-several-rollouts-refused` | `pkg/kubectl-argo-rollouts/cmd/abort/abort.go` | abort with several rollout names prints the usage and aborts none of them: only a single name is taken. |
| `plg-02-namespace-of-the-manifest-ignored` | `pkg/kubectl-argo-rollouts/cmd/create/create.go` | create -f puts the resource into the namespace of the kube context although its manifest names another. |
| `plg-03-bad-argument-flag-not-reported` | `pkg/kubectl-argo-rollouts/cmd/create/create.go` | create analysisrun with an --argument that is not NAME=VALUE does not say so: it goes on and sends a create request for a run it never built. |
| `plg-04-run-that-cannot-be-built-not-reported` | `pkg/kubectl-argo-rollouts/cmd/create/create.go` | create analysisrun does not say that the run cannot be built from the template, as when an argument is left without a value: it goes on and sends a create request for a run it never built. |
| `plg-05-instance-id-label-only-without-the-flag` | `pkg/kubectl-argo-rollouts/cmd/create/create.go` | create analysisrun --instance-id leaves the run without the instance-id label, and without the flag the run gets that label with an empty value. |
| `plg-06-argument-flags-dropped` | `pkg/kubectl-argo-rollouts/cmd/create/create.go` | The values given with --argument never reach the AnalysisRun: it is created with the template's own values, or refused when the template has an argument without one. |
| `plg-07-line-drawn-on-below-the-last-entry` | `pkg/kubectl-argo-rollouts/cmd/get/get.go` | In the tree of get, what hangs under the last entry of a list is drawn with a vertical line beside it, as if more entries followed. |
| `plg-08-single-tag-of-an-image-not-shown` | `pkg/kubectl-argo-rollouts/cmd/get/get_rollout.go` | get prints an image that has one tag without it: (stable) or (canary) is shown only beside an image with two tags or more. |
| `plg-09-ping-replicaset-labelled-pong` | `pkg/kubectl-argo-rollouts/cmd/get/get_rollout.go` | get rollout labels the ReplicaSet that is the ping of a ping-pong rollout as pong in the INFO column. |
| `plg-10-last-job-drawn-as-if-more-followed` | `pkg/kubectl-argo-rollouts/cmd/get/get_rollout.go` | The last job of an AnalysisRun is drawn in the tree with ├── like the jobs before it, not with └──. |
| `plg-11-namespace-and-name-in-one-column` | `pkg/kubectl-argo-rollouts/cmd/list/list_experiments.go` | list experiments --all-namespaces prints the namespace and the name of each row in one column, so every value stands one column to the left of its header. |
| `plg-12-empty-line-after-the-header` | `pkg/kubectl-argo-rollouts/cmd/list/list_experiments.go` | list experiments prints an empty line between the header and the rows, and the columns of the header are no longer lined up with those of the rows. |
| `plg-13-remaining-shows-the-whole-duration` | `pkg/kubectl-argo-rollouts/cmd/list/list_experiments.go` | list experiments shows in REMAINING the whole duration of a running experiment, not what is left of it. |
| `plg-14-watch-crashes-when-it-breaks` | `pkg/kubectl-argo-rollouts/cmd/list/list_rollouts.go` | list rollouts --watch crashes when the watch ends or delivers something that is no Rollout, where it should open a new watch. |
| `plg-16-inconclusive-read-from-the-background-run` | `pkg/kubectl-argo-rollouts/cmd/promote/promote.go` | promote takes a rollout as inconclusive by its background analysis run and not by the run of its step: a rollout paused on an inconclusive step only gets its pause conditions cleared, and stays at the step with the controller pause set. |
| `plg-17-promote-leaves-spec-paused` | `pkg/kubectl-argo-rollouts/cmd/promote/promote.go` | promote does not unpause a rollout that was paused by hand: the patch that sets spec.paused to false is not sent to the spec. |
| `plg-18-restart-crashes-unless-in-is-invalid` | `pkg/kubectl-argo-rollouts/cmd/restart/restart.go` | restart crashes whenever --in is valid or absent, and with an --in that is no duration it goes through, with the zero time as the time to restart at. |
| `plg-19-in-flag-handled-the-wrong-way-round` | `pkg/kubectl-argo-rollouts/cmd/restart/restart.go` | restart --in 10s restarts at once and says "in 0s", and restart without --in crashes on an empty duration. |
| `plg-20-first-named-rollout-not-retried` | `pkg/kubectl-argo-rollouts/cmd/retry/retry.go` | retry rollout skips the first name it is given: with one name nothing is retried and nothing is printed. |
| `plg-21-retry-fallback-goes-to-status-again` | `pkg/kubectl-argo-rollouts/cmd/retry/retry.go` | Where the Rollout has no status subresource, retry rollout fails with not found: its second attempt goes to the status subresource again. |
| `plg-22-workload-read-as-a-rollout` | `pkg/kubectl-argo-rollouts/cmd/set/set_image.go` | set image on a rollout with a workloadRef reads, instead of the Deployment, a Rollout that has the Deployment's name: it fails with not found when there is none. |
| `plg-23-status-takes-more-than-one-name` | `pkg/kubectl-argo-rollouts/cmd/status/status.go` | status with two names does not print the usage: it reports on the first and ignores the second. |
| `plg-26-pod-with-a-sidecar-shown-as-initializing` | `pkg/kubectl-argo-rollouts/info/pod_info.go` | A pod with a sidecar (an init container that restarts always) is shown as still initializing (Init:0/1) with no container ready, although it runs. |
| `plg-27-restarts-of-the-first-container-only` | `pkg/kubectl-argo-rollouts/info/pod_info.go` | The restarts shown for a pod are those of its first container, not the sum over its containers. |
| `plg-28-replicasets-ordered-by-name` | `pkg/kubectl-argo-rollouts/info/replicaset_info.go` | The ReplicaSets of a rollout come ordered by name and not by revision with the newest first, which is the order the dashboard lists them in. |
| `plg-29-ready-taken-for-available` | `pkg/kubectl-argo-rollouts/info/replicaset_info.go` | A ReplicaSet whose pods are ready but not yet available is shown as Healthy, not Progressing. |
| `plg-31-actual-weight-full-during-the-steps` | `pkg/kubectl-argo-rollouts/info/rollout_info.go` | get rollout shows the full weight as ActualWeight while the rollout is at a step, and works the weight out from the canary only when the steps are done. |
| `plg-32-bluegreen-strategy-misspelt` | `pkg/kubectl-argo-rollouts/info/rollout_info.go` | The strategy of a blue-green rollout is given as blueGreen, not BlueGreen. |
| `plg-33-restart-looked-up-in-the-spec` | `pkg/kubectl-argo-rollouts/info/rollout_info.go` | Whether a rollout was restarted is decided by spec.restartAt and not by status.restartedAt: get rollout crashes for a rollout whose restart is asked for and not yet done. |
| `plg-35-stable-image-tagged-canary` | `pkg/kubectl-argo-rollouts/info/rollout_info.go` | get rollout tags the image of the stable ReplicaSet as canary under Images. |
| `plg-36-usage-goes-to-standard-output` | `pkg/kubectl-argo-rollouts/options/options.go` | The usage text of a command that is called wrongly goes to standard output, not to standard error. |
| `plg-37-namespace-lookup-crashes-on-success` | `pkg/kubectl-argo-rollouts/options/options.go` | Every command that needs the namespace crashes when the namespace can be read, and goes on with an empty one when it cannot. |
| `plg-38-experiment-completion-offers-rollouts` | `pkg/kubectl-argo-rollouts/util/completion/completion.go` | Shell completion of an experiment name offers the names of the Rollouts. |
| `plg-40-missing-rollout-is-no-error` | `pkg/kubectl-argo-rollouts/viewcontroller/viewcontroller.go` | get rollout and status for a rollout that does not exist do not say that it is not found: without a watch they crash, and with one they wait for ever and show nothing. |

## The patches for utils, the metric providers and the dashboard server (`p6-*`)

These were written when the unit tests of `utils/*`, `metricproviders/*` and
`server` that ran on fake clientsets were replaced. They were drawn as the
ones for the plugin were: 40 blocks of code at random from the 176 blocks
that the 28 outgoing unit tests execute (seed 20261201; the nine tests that
go without a replacement, because the code they test is deleted or because
the maintainer accepted dropping them, were left out of the draw), with one
mistake written into each by an agent that was given the blocks and not the
tests. Eight blocks got none: a log line, and switches and returns in the
Ingress wrapper where nothing else in scope has the type or the value, so
any change either does not compile or does nothing. That leaves 32 patches;
the number in a name is the place of its block in the draw, so there is no
`p6-11`, `p6-25` to `p6-28`, or `p6-31` to `p6-33`.

Each was run against the unit tests that go, against the unit tests that
remain and on a cluster; the table is in
`test/migration-reports/phase-6/seeded-bugs.md`. They have no result in the
`killmatrix` baseline. `p6-16` is the mistake in the wrapper of
`CreateWithCollisionCounter` that the unit table of `utils/analysis` cannot
see (its get asks for the first name and not for the numbered one);
`TestCreateWithCollisionCounterNumbersAndTakesBackRuns` was written for it.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `p6-01-job-id-ignores-errors` | `metricproviders/job/job.go` | After a job measurement ends in Error, the next measurement's job gets the same name as the errored one, so the provider picks up the old job as a duplicate create instead of starting a new one. |
| `p6-02-job-namespace-check-inverted` | `metricproviders/job/job.go` | Without a configured job namespace, metric jobs are created with no namespace and fail; with one configured, they still go to the AnalysisRun's namespace. |
| `p6-03-job-labels-from-annotations` | `metricproviders/job/job.go` | The labels set in the metric's job metadata are not put on the job; the job gets the metadata's annotations as labels instead. |
| `p6-04-run-ignores-custom-kubeconfig` | `metricproviders/job/job.go` | With a custom job kubeconfig, metric jobs carry an owner reference to an AnalysisRun that does not exist in the job's cluster, so that cluster's garbage collector can delete them while they run. |
| `p6-05-existing-job-get-check-inverted` | `metricproviders/job/job.go` | When the measurement's job already exists (for example after a controller restart), the measurement is marked Error instead of the job being adopted. |
| `p6-06-job-owner-uid-check-inverted` | `metricproviders/job/job.go` | A job left by an earlier attempt of the same AnalysisRun makes the measurement Error, while a same-named job owned by another run is adopted as this run's. |
| `p6-07-terminate-default-namespace` | `metricproviders/job/job.go` | Terminating a measurement whose metadata names only the job deletes it from the controller's job namespace instead of the AnalysisRun's, so the job keeps running while the measurement is marked terminated. |
| `p6-08-job-name-lookup-always-errors` | `metricproviders/job/job.go` | Every job measurement turns to Error with 'job metadata reference missing' on its first resume or terminate, although the job's name was recorded. |
| `p6-09-job-delete-orphans-pods` | `metricproviders/job/job.go` | Deleting a metric job, on terminate or garbage collection, leaves its pods behind instead of deleting them with the job. |
| `p6-10-job-delete-notfound-is-error` | `metricproviders/job/job.go` | Terminating or garbage-collecting a job that is already gone fails with a not-found error instead of succeeding. |
| `p6-12-job-gc-sort-reversed` | `metricproviders/job/job.go` | Job garbage collection deletes the newest jobs of a metric and keeps the oldest ones. |
| `p6-13-job-gc-limit-compare-inverted` | `metricproviders/job/job.go` | Old metric jobs are never garbage-collected, however many there are beyond the limit. |
| `p6-14-set-image-swaps-rollout-container` | `server/server.go` | Setting an image through the API server looks for a rollout named after the container, and a container named after the rollout, so the request fails or changes the wrong rollout. |
| `p6-15-create-closure-uses-base-run` | `utils/analysis/helpers.go` | When an AnalysisRun's name is already taken by a finished or different run, creating the run fails with not found instead of creating it as name.1. |
| `p6-16-get-closure-uses-base-name` | `utils/analysis/helpers.go` | When the rollout's own running AnalysisRun already exists as name.1 (stale cache), the controller creates another run, name.2, instead of reusing it. |
| `p6-17-owner-ref-check-inverted` | `utils/analysis/helpers.go` | No AnalysisRun can be created for a rollout or an experiment: every create fails with 'Supplied run does not have an owner reference'. |
| `p6-18-collision-count-starts-at-zero` | `utils/analysis/helpers.go` | When an AnalysisRun's name is taken, the run is created as name.0 instead of name.1. |
| `p6-19-already-exists-check-inverted` | `utils/analysis/helpers.go` | When an AnalysisRun's name is already taken, creating the run fails with AlreadyExists instead of reusing the running run or picking a numbered name. |
| `p6-20-apisix-version-first-part` | `utils/apisix/apisix.go` | APISIX routes are requested at API version 'apisix.apache.org' instead of 'v2', so APISIX traffic routing cannot read or update them. |
| `p6-21-tgb-resource-singular` | `utils/aws/aws.go` | TargetGroupBindings are listed under a resource name that does not exist, so ALB target group verification fails for every service. |
| `p6-22-tgb-lookup-drops-decode-error` | `utils/aws/aws.go` | One TargetGroupBinding in the namespace that cannot be decoded hides all bindings of the service without an error, so target group verification is silently skipped. |
| `p6-23-tgb-skips-undecodable` | `utils/aws/aws.go` | A TargetGroupBinding that cannot be decoded is skipped silently instead of failing the lookup of the service's bindings. |
| `p6-24-tgb-unmarshal-error-dropped` | `utils/aws/aws.go` | A TargetGroupBinding whose fields have the wrong types is accepted half-decoded instead of being reported as an error. |
| `p6-29-ingress-patch-error-dropped` | `utils/ingress/wrapper.go` | A failed patch of a networking/v1 Ingress (ALB annotations, NGINX canary weight) is reported as success, so the controller believes the traffic weight was set. |
| `p6-30-legacy-ingress-patch-check-inverted` | `utils/ingress/wrapper.go` | A failed patch of an extensions/v1beta1 Ingress is reported as success, and a successful one returns no Ingress. |
| `p6-34-ingress-create-switches-on-object-mode` | `utils/ingress/wrapper.go` | Creating an Ingress picks the API version from the Ingress passed in instead of the controller's ingress mode, so an Ingress built for the other version is sent through that version's client. |
| `p6-35-ingress-create-namespace-from-object` | `utils/ingress/wrapper.go` | The NGINX canary Ingress (networking/v1) is created in the namespace written on the Ingress object, which the controller leaves empty, instead of the rollout's namespace, so creating it fails. |
| `p6-36-legacy-ingress-create-sends-update` | `utils/ingress/wrapper.go` | Creating an extensions/v1beta1 canary Ingress sends an update for an Ingress that does not exist yet, so it fails with not found. |
| `p6-37-virtualservice-default-version` | `utils/istio/istio.go` | With the controller set to another Istio API version, VirtualServices are still read and written at v1alpha3. |
| `p6-38-primary-secret-default-namespace` | `utils/istio/multicluster.go` | The Istio primary-cluster secret is looked for in the 'default' namespace instead of the controller's, so multicluster Istio falls back to the local cluster. |
| `p6-39-primary-secret-selector-not-equals` | `utils/istio/multicluster.go` | A secret in the controller's namespace that is not labelled as the Istio primary cluster is taken as the primary-cluster kubeconfig. |
| `p6-40-rs-pods-field-selector` | `utils/replicaset/replicaset.go` | Listing a ReplicaSet's pods sends its selector as a field selector, which the API server rejects, so ephemeral metadata is no longer applied to the pods of existing ReplicaSets. |

## The patches for the RolloutPlugin controller and its StatefulSet plugin (`rpl-*`)

These were written when the unit tests of the RolloutPlugin controller and
of its built-in StatefulSet plugin, which upstream brought on fake clients
(the merge of `c31a846d`), were moved off them. They were drawn as the
ones before: 30 blocks of code at random from the 565 blocks that the 34
old tests on fake clients executed at the merge (`3f27d1dc`; seed
20261201), with one mistake written into each by an agent that was given
the blocks and not the tests. None was skipped. The same mistake applies to
the code before the tests moved, where the old tests were run against it.

Each was run against the old tests, against the unit tests that remain and
on a cluster; the table is in
`test/migration-reports/rolloutplugin/seeded-bugs.md`. They have no result
in the `killmatrix` baseline. Two need care: `rpl-10` makes a reconciler
without an event recorder panic when it deletes a RolloutPlugin, and
`rpl-24` makes the pause conditions change on every status write, which
starts a new reconcile each time.

| Patch | File | Behaviour it breaks |
|---|---|---|
| `rpl-01-stale-ar-refs-when-idle` | `rolloutplugin/analysis.go` | When no rollout is in progress (completed, aborted or timed out), the step and background AnalysisRun references in status are no longer refreshed, so they keep reporting the old phase (e.g. Running) after the runs are cancelled, and keep naming runs that no longer exist. |
| `rpl-02-success-history-limit` | `rolloutplugin/analysis.go` | Without spec.analysis.successfulRunHistoryLimit, up to 10 old successful AnalysisRuns are kept instead of the default 5. |
| `rpl-03-bg-create-error-dropped` | `rolloutplugin/analysis.go` | A background AnalysisRun that cannot be created (missing template, rejected by the API server) is silently not created: the rollout goes on without background analysis and no reconciliation error is reported. |
| `rpl-04-ar-owner-kind` | `rolloutplugin/analysis.go` | AnalysisRuns created by a RolloutPlugin name a Rollout (not the RolloutPlugin) as their controlling owner, so tools following the owner find nothing and the Kubernetes garbage collector deletes them as orphans. |
| `rpl-05-gc-skips-last-ar` | `rolloutplugin/analysis.go` | Garbage collection of old AnalysisRuns never deletes the last run it selected, so one more run than the history limit is kept (a single run over the limit is never deleted). |
| `rpl-06-ar-event-previous-phase` | `rolloutplugin/analysis.go` | The event emitted when an AnalysisRun changes phase reports the new phase as the previous one ("New: 'Successful' Previous: 'Successful'"). |
| `rpl-07-metrics-remove-args-swapped` | `rolloutplugin/controller.go` | The metrics of a deleted RolloutPlugin are never removed, because the removal looks them up with namespace and name swapped. |
| `rpl-08-stale-cache-wrong-key` | `rolloutplugin/controller.go` | Reconcile never waits for its cache to catch up with the controller's own last write, so it can act on a stale RolloutPlugin and repeat side effects such as creating a duplicate AnalysisRun or re-running a step. |
| `rpl-09-finalizer-replaces-others` | `rolloutplugin/controller.go` | When the controller adds its deletion-cleanup finalizer it removes every other finalizer the RolloutPlugin already had. |
| `rpl-10-deleted-event-nil-check` | `rolloutplugin/controller.go` | The RolloutPluginDeleted event is never emitted when a RolloutPlugin's deletion cleanup completes, and a reconciler without an event recorder panics there. |
| `rpl-11-deleted-event-warning` | `rolloutplugin/controller.go` | The RolloutPluginDeleted event is emitted as a Warning instead of a Normal event. |
| `rpl-12-unknown-plugin-not-invalid` | `rolloutplugin/controller.go` | A RolloutPlugin that names a plugin not enabled in the ConfigMap is never marked InvalidSpec; the reconcile fails and is retried with backoff instead, with no status change. |
| `rpl-13-manual-pause-event-inverted` | `rolloutplugin/controller.go` | Setting spec.paused emits no RolloutPluginPaused event when the rollout pauses; instead the event is emitted again on every later reconcile while it stays paused. |
| `rpl-14-step-edit-restart-inverted` | `rolloutplugin/controller.go` | Editing the canary steps in the middle of a rollout no longer restarts it from step 0: the step index is kept, so it may point at a different step or past the end and promote fully. |
| `rpl-15-conflict-check-inverted` | `rolloutplugin/controller.go` | An error while processing the rollout is returned to the work queue without persisting the status, message or warning event, and is retried with fast backoff instead of after 30 seconds; a write conflict is instead handled as a processing error. |
| `rpl-16-resume-progressing-unknown` | `rolloutplugin/controller.go` | Resuming a paused rollout leaves the Progressing condition Unknown, so the rollout is no longer seen as in progress and is started again from step 0. |
| `rpl-17-paused-condition-inverted` | `rolloutplugin/controller.go` | The Paused condition never turns True while the rollout is paused (manually or at a pause step), and a Paused=True condition is kept after a resume. |
| `rpl-18-canary-nil-check-inverted` | `rolloutplugin/controller.go` | Every canary rollout is treated as having no canary strategy: no step is run and the Progressing condition is dropped, so the update never rolls out. |
| `rpl-19-pause-step-completion-inverted` | `rolloutplugin/controller.go` | Pause steps do not pause: a pause step that has not completed is advanced past at once, while a completed one is not. |
| `rpl-20-pause-duration-intval` | `rolloutplugin/controller.go` | A pause step whose duration is written as a string such as "30s" or "1m" gets no timed requeue (its remaining time is negative), so the rollout stays paused past the duration until some other event triggers a reconcile. |
| `rpl-21-restart-checks-abort-flag` | `rolloutplugin/controller.go` | Restarting an aborted rollout is always rejected with "Cannot restart: rollout has not been aborted", since the abort request flag is already cleared once the abort completes. |
| `rpl-22-healthy-or-instead-of-and` | `rolloutplugin/controller.go` | A RolloutPlugin that is not paused reports Healthy=True even in the middle of a rollout, aborted, or with pods not available, and a paused one whose pods are healthy reports Healthy=True too. |
| `rpl-23-record-write-uid-key` | `rolloutplugin/controller.go` | After its own writes the controller no longer waits for its cache to catch up, so the next reconcile can act on a stale RolloutPlugin and repeat side effects such as creating a duplicate AnalysisRun. |
| `rpl-24-pause-conditions-dropped` | `rolloutplugin/pause.go` | Existing pause conditions are dropped on every reconcile, so a pause step or an inconclusive-analysis pause does not stay paused: the condition disappears on the next reconcile, which reads as the user resuming. |
| `rpl-25-override-warning-no-namespace` | `rolloutplugin/plugins/statefulset/plugin.go` | The warning logged when another field manager changed the partition never names the managers that own it, because the live StatefulSet is read without its namespace. |
| `rpl-26-sts-write-recorded-by-name` | `rolloutplugin/plugins/statefulset/plugin.go` | Right after a partition patch the plugin can report the StatefulSet Ready from a cached copy that predates the patch, e.g. taking an abort as complete before its rollback has started. |
| `rpl-27-partition-off-by-one` | `rolloutplugin/plugins/statefulset/plugin.go` | Every setWeight step updates one pod more than its weight asks for, and setWeight: 100 asks for partition -1, which the API server rejects. |
| `rpl-28-verify-weight-updated-not-available` | `rolloutplugin/plugins/statefulset/plugin.go` | A setWeight step is taken as verified once the StatefulSet reports enough updated pods, even if they are not Ready/Available (e.g. crash-looping), and pods left on the update revision below the partition count towards it. |
| `rpl-29-restart-error-check-inverted` | `rolloutplugin/plugins/statefulset/plugin.go` | Restarting an aborted rollout fails with "failed to restart StatefulSet" whenever blocking the partition succeeds, so a restart never happens, while a failed partition patch is reported as success. |
| `rpl-30-release-error-dropped` | `rolloutplugin/plugins/statefulset/plugin.go` | If releasing the partition fails, deletion cleanup still reports success, so the RolloutPlugin is deleted while its blocking partition stays on the StatefulSet. |
