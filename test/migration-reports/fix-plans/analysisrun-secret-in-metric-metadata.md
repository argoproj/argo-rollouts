# Fix plan: the value of a Secret is written into the status of an AnalysisRun

**Status:** fixed, in the commit that changed this line, with option A
below, less one part of it. What a provider reports about the metric (the
resolved query of a Prometheus metric) and the value of each measurement are
stored with the values of Secrets replaced by `*****`, as messages are. The
metadata of a measurement is not: providers read it back to resume a
measurement (the Job provider keeps the name of its Job there, Kayenta the
ID of its run), and a value of a Secret that is short could occur in it and
be replaced. `TestAnalysisRunSecretNotInMetricMetadata` runs by default now;
the unit tests are `TestRedactSecrets` and
`TestSecretNotInMetricMetadataOrValue` in `analysis/redact_test.go`.

## The defect

An argument of an AnalysisRun can take its value from a Secret
(`valueFrom.secretKeyRef`). The controller keeps such values out of the run:
the argument in the spec stays a reference, and in the messages of
measurements the value is replaced by `*****`.

A Prometheus metric is the exception. The provider reports the query it ran
as metadata of the metric, and the controller stores that in
`status.metricResults[].metadata.ResolvedPrometheusQuery`, with every
argument filled in. A query that uses a Secret, for example a tenant token
as a label matcher, puts the value into the status in plain text.

Whoever may read AnalysisRuns in the namespace can then read the value
without being allowed to read the Secret. With `sharedSecret: true` the
Secret is in a namespace of the administrator's, so this also carries a
value across namespaces.

## Evidence

Fork workflow run 46207858620 (commit `dce45286`, Kubernetes 1.37, controller
inside the test binary), `TestAnalysisRunSecretNotInMetricMetadata`. The job ran the test three times, reruns off;
it failed the same way each time.
The Secret of the test holds `TOPSECRET-q4Hn6`, the query of the metric is
`up{token="{{args.token}}"}`, and the address is a port nothing listens on.
The status of the run as the API server had it:

```yaml
status:
  phase: Error
  metricResults:
  - name: check
    phase: Error
    error: 1
    consecutiveError: 1
    measurements:
    - phase: Error
      message: 'Post "http://127.0.0.1:1/api/v1/query": dial tcp 127.0.0.1:1: connect: connection refused'
    metadata:
      ResolvedPrometheusQuery: up{token="TOPSECRET-q4Hn6"}
```

The same without a cluster: the controller's reconcile, run in a unit test
with the real provider factory, on this run:

```yaml
args:
- name: token
  valueFrom:
    secretKeyRef: {name: token, key: value}   # the Secret holds TOPSECRET-b1Zr8
metrics:
- name: check
  consecutiveErrorLimit: 0
  provider:
    prometheus:
      address: http://127.0.0.1:1
      query: up{token="{{args.token}}"}
```

gives

```json
"metricResults": [{"name": "check", "phase": "Error", …,
  "metadata": {"ResolvedPrometheusQuery": "up{token=\"TOPSECRET-b1Zr8\"}"}}]
```

The metadata is stored with the first measurement whatever its result, so
the address does not have to answer.

## Root cause

`runMeasurements` in `analysis/analysis.go` hands the provider the metric
with all arguments resolved, Secrets included, and stores what the provider
returns as metadata as it is:

```go
tasks, secrets, err := c.resolveArgs(tasks, run.Spec.Args, run.Namespace)
…
if provider != nil && providerErr == nil {
    metricResult.Metadata = provider.GetMetadata(t.metric)
}
```

Only the message of a measurement goes through the replacement of secret
values, a few lines further down:

```go
for _, secret := range secrets {
    if secret != "" {
        newMeasurement.Message = strings.ReplaceAll(newMeasurement.Message, secret, "*****")
    }
}
```

`Provider.GetMetadata` of `metricproviders/prometheus` returns
`metric.Provider.Prometheus.Query`. The other providers in the tree return
no metadata for the metric; a metric plugin can return anything.

## Related, not shown by the test

By reading the same lines:

- A measurement's `value` and `metadata` are not redacted either. A provider
  whose answer contains the secret (a `web` metric against an endpoint that
  echoes its request) puts it in `status.metricResults[].measurements[].value`.
- The copy of the run that is handed to the event recorder has the resolved
  values in `spec.args`: `resolveArgs` writes them into the slice of the
  working copy. Whether a notification template can print them was not
  looked into.

## Options

**A. Redact what is stored.** Apply the replacement that messages get to
the metadata of the metric, and to the value and metadata of each
measurement. One helper, three call sites. The query in the status then
reads `up{token="*****"}`, which is still what the field is for.

**B. Ask for the metadata with the Secrets left out.** Call `GetMetadata`
with the metric as `getResolvedMetricsWithoutSecrets` resolves it. The
query would show a stand-in where the value goes. It does nothing for
measurement values, and a plugin could still report what it was run with.

A covers more with less. B on top of A is not needed.

## Risks and what to check

- A secret value that is short or common ("1", "true") is replaced wherever
  it occurs, as it already is in messages. For a value or a query that can
  read oddly. It is the price of not storing the value.
- Something that reads `ResolvedPrometheusQuery` and runs it again would get
  a query that does not work. Nothing in the tree does.

## Tests

- **Written, disabled:** `TestAnalysisRunSecretNotInMetricMetadata` in
  `test/e2e/analysis_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestAnalysisRunSecretNotInMetricMetadata"
  ```

- **Passing today:** `TestAnalysisRunSecretNotInMessages` (the message of a
  measurement, of the metric and of the run) and
  `TestAnalysisRunSecretArguments` (the object as a whole, for a `web`
  metric whose answer does not contain the value).
- **To add with the fix:** a unit test in `analysis/` with the mocked
  provider returning the secret value in the metric's metadata and in a
  measurement's value and metadata.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`; the test has to pass.
