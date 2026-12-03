# Fix plan: with a job namespace or job kubeconfig, the Job metric takes any Job of the measurement's name as its own

**Status:** open. Nothing in the controller is changed.
`TestJobProviderInAJobNamespaceTakesNoJobOfAnotherRun` in
`test/e2e/job_provider_defects_test.go` shows it and is a known failure:
skipped by default, run when asked for by name.

## The defect

The controller can run the Jobs of Job metrics somewhere other than the
run's namespace: in one namespace for all runs
(`ARGO_ROLLOUTS_ANALYSIS_JOB_NAMESPACE`), or in another cluster
(`ARGO_ROLLOUTS_ANALYSIS_JOB_KUBECONFIG`; `docs/analysis/job.md`). A Job
there cannot have the run as its owner, so the provider marks it with a
label that holds the run's UID, and when the create of a measurement's Job
is refused because the name is taken, it is that label that should say
whether the Job is the run's.

The check reads the label of the wrong Job: the one the provider has just
built to create, which always has the run's UID, instead of the one it read
back from the API server. The check therefore always passes, and whatever
Job has the measurement's name in that namespace is taken as the
measurement's Job. Its outcome becomes the measurement's: a Job that
completes makes the measurement Successful, one that fails makes it Failed.

The name has the run's UID in it, so no Job of another run has it by
chance. Someone has to make it: whoever may create Jobs in the job
namespace, or in the cluster of the job kubeconfig, can decide the
measurements of every run whose Jobs go there, before the controller makes
them. In the run's own namespace the same Job is refused, because there the
controller owner is compared (once the panic of
`job-metric-without-controller-owner-panics.md` is fixed).

## Evidence

Fork run 46598408537 (commit `f29878e8`, Kubernetes 1.37, three passes with
reruns off). The test builds the provider with a second namespace as the job
namespace, creates in it a Job named `<uid of its run>.check.1` with the
label of another run's UID, and calls `Run`. It expects an Error with the
API server's `already exists`. In 3 of 3 passes:

```
job_provider_defects_test.go:94:  expected: "Error"   actual: "Running"
job_provider_defects_test.go:95:  expected: "jobs.batch \"<uid>.check.1\" already exists"   actual: ""
job_provider_defects_test.go:97:  Expected nil, but got: map[string]string{"job-name":"<uid>.check.1", "job-namespace":"e2e-…-2"}
```

The measurement is Running, and its metadata point at the other run's Job,
which `Resume` reads from then on. The custom-kubeconfig case goes through
the same line; it was not run.

## The cause

`metricproviders/job/job.go`, `Run`:

```go
if p.customJobKubeconfig || job.Namespace != run.Namespace {
	ownerUID = job.Labels[AnalysisRunUIDLabelKey]
} else {
```

`job` is the object built by `newMetricJob` for this run; `existingJob`, read
two lines above, is the one in the cluster. The branch came with `0f52c932`
(2024, "fix: job metrics owner ref when using custom job kubeconfig/ns").

## Options

**A. Read the label of the Job that is there.** `existingJob.Labels` for
`job.Labels`. One word. A Job of that name with the run's label is still
taken (an earlier pass of the run made it); any other is an Error.

**B. A, and compare more than the label.** Also check the annotations of the
run's name and namespace that the provider writes. They are as easy to
copy as the label, so this adds nothing against a Job made on purpose; no.

A is the fix.

## How a fix is checked

Take the `KnownFailure` line out of
`TestJobProviderInAJobNamespaceTakesNoJobOfAnotherRun` and its entry out of
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. The
other branch, a Job of the run's own label in the job namespace taken back,
is a step to add to `TestJobProviderCreatesTheJobOfAMeasurement` or a test
of its own.
