# Controller Metrics

The Argo Rollouts controller is already instrumented with [Prometheus metrics](https://prometheus.io/) available at `/metrics` in port 8090. You can use these metrics to look at the health of the controller either via dashboards or via other Prometheus integrations.

## Installing and configuring Prometheus

To take advantage of the metrics you need to have Prometheus installed in your Kubernetes cluster. If you don't have an existing installation of Prometheus
you can use any of the common methods to install it in your cluster. Popular options include the [Prometheus Helm chart](https://github.com/prometheus-community/helm-charts) or the [Prometheus Operator](https://prometheus-operator.dev/).

Once Prometheus is running in your cluster you need to make sure that it scrapes the Argo Rollouts endpoint. Prometheus already contains a service discovery mechanism
for Kubernetes, but you need to [configure it first](https://prometheus.io/docs/prometheus/latest/configuration/configuration/#kubernetes_sd_config). Depending on your installation method you might need to take additional actions to scrape the Argo Rollouts endpoint.

For example, if you used the Helm chart of Prometheus you need to annotate your Argo Rollouts Controller with the following:

```yaml
spec:
  template:
    metadata:
      annotations:
        prometheus.io/scrape: 'true'
        prometheus.io/path: /metrics
        prometheus.io/port: '8090'
```

You can always see if the controller is reached successfully in the Prometheus "Targets" screen:

[![Prometheus Scraping Argo Rollouts metrics](controller-metrics-assets/prometheus-target.png)](controller-metrics-assets/prometheus-target.png)

Once the controller metrics are read by your Prometheus instance, you can use them like any other Prometheus data source.

## Creating Grafana Dashboards

You can easily visualize the metrics from the controller using [Grafana](https://grafana.com/) dashboards. [Install Grafana](https://grafana.com/docs/grafana/latest/installation/kubernetes/) in your cluster and [connect it your Prometheus instance](https://prometheus.io/docs/visualization/grafana/).
Then you can create any dashboard by using the available metrics (described in detail in the next sections).

As a starting point you can find an existing dashboard at [https://github.com/argoproj/argo-rollouts/blob/master/examples/dashboard.json](https://github.com/argoproj/argo-rollouts/blob/master/examples/dashboard.json)

[![Example Grafana Dashboard](controller-metrics-assets/argo-rollouts-metrics.png)](controller-metrics-assets/argo-rollouts-metrics.png)

You can import this Dashboard in your Grafana installation [as a JSON file](https://grafana.com/docs/grafana/latest/dashboards/export-import/#importing-a-dashboard).

## Available metrics for Rollout Objects

The Argo Rollouts controller publishes the following prometheus metrics about Argo Rollout objects.

| Name                                    | Description                                                                                                 |
| --------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `rollout_info`                          | Information about rollout.                                                                                  |
| `rollout_info_replicas_available`       | The number of available replicas per rollout.                                                               |
| `rollout_info_replicas_unavailable`     | The number of unavailable replicas per rollout.                                                             |
| `rollout_info_replicas_desired`         | The number of desired replicas per rollout.                                                                 |
| `rollout_info_replicas_updated`         | The number of updated replicas per rollout.                                                                 |
| `rollout_phase`                         | [**DEPRECATED - use rollout_info**] Information on the state of the rollout.                                |
| `rollout_reconcile`                     | Rollout reconciliation performance.                                                                         |
| `rollout_reconcile_error`               | Error occurring during the rollout.                                                                         |
| `notification_send`                     | Performance of notification delivery triggered during rollout/analysis/experiment reconciliation.           |
| `rollout_duration_seconds`              | Total wall-clock time for a rollout from start to completion/abort/supersede (histogram with status label). |
| `rollout_progression_duration_seconds`  | Active progression time for a rollout, excluding manual pause time (histogram with status label).           |
| `rollout_manual_pause_duration_seconds` | Time spent in manual pause waiting for human intervention (histogram with status label).                    |
| `experiment_info`                       | Information about Experiment.                                                                               |
| `experiment_phase`                      | Information on the state of the experiment.                                                                 |
| `experiment_reconcile`                  | Experiments reconciliation performance.                                                                     |
| `experiment_reconcile_error`            | Error occurring during the experiment.                                                                      |
| `analysis_run_info`                     | Information about analysis run.                                                                             |
| `analysis_run_metric_phase`             | Information on the duration of a specific metric in the Analysis Run.                                       |
| `analysis_run_metric_type`              | Information on the type of a specific metric in the Analysis Runs.                                          |
| `analysis_run_phase`                    | Information on the state of the Analysis Run.                                                               |
| `analysis_run_reconcile`                | Analysis Run reconciliation performance.                                                                    |
| `analysis_run_reconcile_error`          | Error occurring during the analysis run.                                                                    |

## Available metrics for RolloutPlugin Objects

When the [RolloutPlugin](rolloutplugin/index.md) controller is enabled, the controller also publishes the following
metrics. Each has `namespace` and `name` labels.

| Name                                          | Description                                                                                                         |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `rolloutplugin_info`                          | Information about the RolloutPlugin, with `strategy` (`canary`), `plugin_name`, `workload_kind` and `phase` labels. |
| `rolloutplugin_workload_replicas_desired`     | The number of desired replicas of the workload.                                                                     |
| `rolloutplugin_workload_replicas_updated`     | The number of updated replicas of the workload.                                                                     |
| `rolloutplugin_workload_replicas_ready`       | The number of ready replicas of the workload.                                                                       |
| `rolloutplugin_workload_replicas_available`   | The number of available replicas of the workload.                                                                   |
| `rolloutplugin_workload_replicas_unavailable` | The number of desired replicas of the workload that are not available.                                              |
| `rolloutplugin_reconcile`                     | RolloutPlugin reconciliation performance.                                                                           |
| `rolloutplugin_reconcile_error`               | Error occurring during the RolloutPlugin reconciliation.                                                            |
| `rolloutplugin_events_total`                  | Count of RolloutPlugin events, with `type` and `reason` labels.                                                     |

The `phase` label of `rolloutplugin_info` is one of:

* `Healthy`: no rollout is in progress and the workload is healthy.
* `Progressing`: a rollout is in progress.
* `Paused`: the rollout is paused.
* `Aborted`: the rollout was aborted.
* `Timeout`: the rollout timed out.
* `Error`: the controller failed to reconcile the rollout, or an AnalysisRun failed.
* `InvalidSpec`: the spec is invalid. This takes precedence over the other values.

The RolloutPlugin controller is built on [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime),
so the controller also publishes its `controller_runtime_*` metrics, such as `controller_runtime_reconcile_total` and
`controller_runtime_reconcile_time_seconds`, with the label `controller="rolloutplugin"`.

## Native Histograms for Reconcile Metrics

Starting from this release, the `rollout_reconcile`, `experiment_reconcile`, `analysis_run_reconcile`, and `notification_send` histograms record both classic ("conventional") buckets and [native histogram](https://prometheus.io/docs/specs/native_histograms/) data on every observation. There is no controller flag to turn this on or off — both representations are always emitted; which one your Prometheus server actually stores and queries depends entirely on your Prometheus configuration.

The native histogram settings used are:

- **Bucket factor**: `1.1`
- **Max buckets**: `100`
- **Min reset duration**: `1h`

### Enabling native histogram ingestion

Native histograms are an opt-in feature on the Prometheus side. To start ingesting and querying the native histogram data exposed by the controller:

1. Enable native histogram support in your Prometheus server. Check the [Prometheus feature flags documentation](https://prometheus.io/docs/prometheus/latest/feature_flags/) for the current flag name and minimum supported Prometheus version — both have changed across Prometheus releases, so don't rely on older blog posts or third-party guides for this. Enabling the flag alone is not sufficient (as of Prometheus 3.9, it's a no-op by itself) — see the next step.
2. Explicitly opt the relevant scrape job in (Prometheus v3.8 and later): set `scrape_native_histograms: true` on it in your Prometheus scrape config. On Prometheus v2.40 through v3.7, enable native histograms with `--enable-feature=native-histograms` instead. Using a protocol that can carry native histograms (the Prometheus protobuf exposition format) is necessary but not sufficient on its own.
3. If you forward metrics via remote write, confirm your remote-write receiver and configuration also support native histograms — this is a separate capability from scraping.

If you don't make any of these changes, nothing breaks: your Prometheus instance keeps scraping and storing only the classic histogram series, exactly as before this change, other than the bucket layout update described next.

If your Prometheus instance already scrapes the controller (or other targets) with native histograms enabled, check whether `always_scrape_classic_histograms: true` (Prometheus 3.0 and later) or `scrape_classic_histograms: true` (Prometheus 2.45 through 2.x — not available in 2.40–2.44) is also set on that job. Without it, Prometheus can stop storing classic `_bucket`/`_sum`/`_count` samples for a target once native histogram data becomes available for it, which would silently break any existing classic-histogram queries or dashboards — including the example dashboard covered below — that depend on those series.

### Backward compatibility: classic bucket boundaries changed

Independent of native histograms, the classic bucket boundaries for these four metrics changed as part of this release:

| | Before | After |
| --- | --- | --- |
| Buckets (seconds) | `0.01, 0.15, 0.25, 0.5, 1, +Inf` | `0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, +Inf` |

This is **not optional** — there is no flag to keep the old bucket layout. If you have dashboards, alerts, or recording rules that hardcode a bucket boundary (for example `le="0.15"`), they will silently stop matching after you upgrade. Search your alerting rules and dashboard queries for these metric names before upgrading, and update any hardcoded `le` values to the new boundaries.

The wider bucket set also means each of these histograms now exposes 14 time series per label set (12 `_bucket` series — 11 finite boundaries plus `+Inf` — plus `_sum` and `_count`) instead of 8. This applies whether or not you ingest native histograms, and is a modest increase in series cardinality to budget for.

!!! note
    No formal memory or storage benchmarks have been published for this change. If you need concrete numbers for capacity planning, compare your Prometheus `prometheus_tsdb_*` memory and storage metrics before and after upgrading rather than relying on an estimate here.

### Compatibility with existing dashboards

The [example Grafana dashboard](https://github.com/argoproj/argo-rollouts/blob/master/examples/dashboard.json) aggregates these histograms by `le` without hardcoding specific bucket boundaries, so its panels should continue to render after upgrading. The shape of any heatmap or percentile panel will change, though, since the underlying bucket edges moved — don't be surprised if a panel that used to be smooth looks coarser or shifts, especially right after upgrading while old and new bucket layouts are both present in your retention window.

If you maintain custom dashboards or alerts, review any panel built on `rollout_reconcile`, `experiment_reconcile`, `analysis_run_reconcile`, or `notification_send` the same way you would for the hardcoded-boundary case above.

### Running both histogram types during a rolling upgrade

Because the new bucket layout and native histogram emission are compiled into the controller binary, a rolling upgrade of the controller will briefly run a mix of old-bucket and new-bucket replicas. During that window, queries that aggregate across replicas (for example by summing `_bucket` series across pods) can produce misleading results, since the replicas don't agree on bucket boundaries. This clears up once old samples age out of your query window, which can be longer than the upgrade itself — for example, a panel using `increase(...[10m])` can still show mixed-bucket artifacts for up to 10 minutes after the last old-bucket replica is gone.

## Available metrics for the controller itself

The controller also publishes the following Prometheus metrics to describe the controller health.

| Name                                          | Description                                                                                                                                                                                                                     |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `controller_clientset_k8s_request_total`      | Number of kubernetes requests executed during application reconciliation.                                                                                                                                                       |
| `workqueue_adds_total`                        | Total number of adds handled by workqueue                                                                                                                                                                                       |
| `workqueue_depth`                             | Current depth of workqueue                                                                                                                                                                                                      |
| `workqueue_queue_duration_seconds`            | How long in seconds an item stays in workqueue before being requested.                                                                                                                                                          |
| `workqueue_work_duration_seconds`             | How long in seconds processing an item from workqueue takes.                                                                                                                                                                    |
| `workqueue_unfinished_work_seconds`           | How many seconds of work has done that is in progress and hasn't been observed by work_duration. Large values indicate stuck threads. One can deduce the number of stuck threads by observing the rate at which this increases. |
| `workqueue_longest_running_processor_seconds` | How many seconds has the longest running processor for workqueue been running                                                                                                                                                   |
| `workqueue_retries_total`                     | Total number of retries handled by workqueue                                                                                                                                                                                    |

In addition, the Argo-rollouts offers metrics on CPU, memory and file descriptor usage as well as the process start time and memory stats of current Go processes.

## Rollout Duration Tracking

Three complementary histograms track rollout performance with status labels:

- **rollout_duration_seconds{status}** (histogram): Total wall-clock time from rollout start to completion/abort/supersede, including all pauses. Measured from when StableRS diverges from CurrentPodHash until the rollout reaches its final state.
- **rollout_progression_duration_seconds{status}** (histogram): Active progression time, excluding manual pause time. This represents actual deployment work time - useful for understanding automation efficiency and identifying slow deployment steps.
- **rollout_manual_pause_duration_seconds{status}** (histogram): Time spent in manual pauses waiting for human intervention. Includes:
  - `spec.paused: true` (user-initiated pause)
  - Canary steps with `pause: {}` (no duration - indefinite)
  - Blue-green with `autoPromotionEnabled: false`
  - Inconclusive analysis or experiment results

  Does NOT include automatic timed pauses (e.g., `pause: {duration: 5m}`) or waiting for analysis/experiments to complete.

**Status label values:**

- `Promoted` - Normal successful completion, all steps completed
- `FastPromoted` - User triggered full promotion (`spec.promoteFull` or `kubectl promote --full`), skipping remaining steps
- `Aborted` - Rollout was aborted (timeout, failed analysis, manual abort)
- `Superseded` - Template/steps changed **while rollout was in-progress** to a new revision. The rollout was stopped and a new one started. Note: Template changes after completion do NOT emit superseded metrics.
- `RolledBack` - Template/steps changed **while rollout was in-progress** to a previous revision and successfully rolled back to that revision.
- `FastRolledBack` - Template/steps changed **while rollout was in-progress** to a previous revision within the rollback window and successfully expedited the rollback to that revision.

- **Relationship**: `total = progression + manual_pause` (for all statuses)
