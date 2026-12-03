# Fix plan: garbage collection of one Job metric deletes the Jobs of the run's other metrics

**Status:** open. Nothing in the controller is changed.
`TestJobProviderGarbageCollectsTheJobsOfItsMetricOnly` in
`test/e2e/job_provider_defects_test.go` shows it and is a known failure:
skipped by default, run when asked for by name. A row of
`TestWhichJobsGarbageCollectionDeletes` in
`metricproviders/job/job_logic_test.go` pins it, marked as what the code
does.

## The defect

The analysis controller trims the measurements of each metric of an
AnalysisRun to a limit: 10, or the metric's `measurementRetention`. For a
metric that has more measurements than that, it asks the metric's provider
to collect the rest (`garbageCollectMeasurements` in `analysis/analysis.go`).
For a Job metric that is `GarbageCollect(run, metric, limit)` of
`metricproviders/job`.

That function lists every Job with the label of the run's UID, whatever
metric it belongs to, and deletes the oldest of them until `limit` are left.
So when metric `a` goes over its limit, the Jobs of metric `b` of the same
run count towards `a`'s limit, and the oldest go first, whichever metric
they belong to. A Job of `b` that is still running is deleted with the rest.

It matters for a run with two Job metrics, or a Job metric next to another
Job metric that measures often:

- a metric that measures every 30 seconds goes over 10 after five minutes;
  from then on each of its measurements deletes the oldest Job of the run.
  If that is the Job of a longer metric (a load test of twenty minutes, say)
  that Job is deleted while it runs. Its metric's next look at the Job finds
  nothing and the measurement is an Error. The next measurement gets a new
  Job, which is deleted the same way once it is the oldest. After four
  errors in a row (the default `consecutiveErrorLimit`) the metric, and with
  it the run, ends in Error, and a Rollout whose step or background analysis
  it is aborts.
- a metric with a higher `measurementRetention` than another keeps fewer
  Jobs than it asks for, because the other metric's collection deletes them.

Nothing in the status says why: the measurement's message is the lister's
`not found` for the Job.

## Evidence

Fork run 46598408537 (commit `f29878e8`, Kubernetes 1.37, three passes with
reruns off). The test makes three Jobs through the provider, a second apart:
one of metric `b`, then two of metric `a`. It then calls
`GarbageCollect(run, metric a, 1)`, which should delete the older Job of `a`
only. In 3 of 3 passes:

```
job_provider_defects_test.go:46:
    expected: []string{"delete jobs/<uid>.a.1"}
    actual  : []string{"delete jobs/<uid>.b.1", "delete jobs/<uid>.a.1"}
job_provider_defects_test.go:48:
    Expected value not to be nil.
    Messages: the Job of metric b was deleted
```

That the analysis controller calls `GarbageCollect` once per metric, with
that metric's limit, and only when the metric has more measurements than
the limit, is read from `analysis/analysis.go`; a run with two Job metrics
through the controller was not made on a cluster. What a deleted running Job
does to its metric (an Error from `Resume`) is read from
`metricproviders/job/job.go` and pinned by `TestWhatResumeMakesOfTheJob`.

## The cause

`metricproviders/job/job.go`, `GarbageCollect`:

```go
set := labels.Set(map[string]string{
	AnalysisRunUIDLabelKey: string(run.UID),
})
selector := labels.SelectorFromSet(set)
jobs, err := p.jobLister.List(selector)
...
deletions := jobsToDelete(jobs, limit)
```

The `metric` argument is not used. Each Job the provider makes carries the
name of its metric in the annotation `analysisrun.argoproj.io/metric-name`
(since `ff94fbc5`, 2019, the commit that brought garbage collection), but no
label: a metric's name need not be a valid label value.

## Options

**A. Collect the Jobs of the metric only.** After the list, keep the Jobs
whose annotation `analysisrun.argoproj.io/metric-name` is the metric's name,
then sort and delete as today. A few lines in `GarbageCollect`; the sorting
and counting in `jobsToDelete` stay as they are. A Job without the
annotation (made by a controller older than 2019, or by hand with the run's
label) is then never collected; it goes with the run, as all its Jobs do
through their owner reference.

**B. A, and a label.** Also give new Jobs a label with a hash of the metric's
name, and select by it, so that the lister does the filtering. More change
for little gain: the Jobs of one run are few.

**C. Collect once per run.** Make the analysis controller call collection
once for the run with the sum of the limits. That changes the provider
interface, which metric plugins implement too; no.

A is the smallest and makes the limit mean what its documentation says.

## How a fix is checked

Take the `KnownFailure` line out of
`TestJobProviderGarbageCollectsTheJobsOfItsMetricOnly` and its entry out of
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. The row
"the Jobs of another metric of the run count, and go first when they are
older" of `TestWhichJobsGarbageCollectionDeletes` then describes what
`jobsToDelete` is given no longer; replace it with rows for the filter (a
Job of another metric, a Job without the annotation, a Job of the metric
whose name was cut to fit 63 characters: the annotation has the whole name).
