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
