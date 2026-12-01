# Fix plan: a Job of the measurement's name without a controller owner makes the Job metric panic

**Status:** open. Nothing in the controller is changed. Two tests show it:

- `TestJobProviderRunNextToAJobOfItsNameWithoutAController` in
  `test/e2e/job_provider_defects_test.go` calls the provider against the API
  server. It is a known failure: skipped by default, run when asked for by
  name.
- `TestAnalysisRunJobMetricNextToAJobOfItsNameWithoutAController` in the
  same file does the same through the controller. It runs only when it is
  asked for by name (`fixtures.OnlyByName`): it ends the controller's
  process, and with the controller in the test binary, the process the
  other tests need.

## The defect

The Job metric names the Job of a measurement after the run's UID, the
metric's name and the number of the measurement: `<uid>.<metric>.<n>`. When
the create of that Job is refused because a Job of that name exists, the
provider reads the Job and takes it as the measurement's own if its
controller owner is the run. A Job of that name that has no controller owner
at all makes it dereference a nil pointer:

```go
controllerRef := metav1.GetControllerOf(existingJob)
ownerUID = string(controllerRef.UID)
```

The provider's `Run` is called by the analysis controller in a goroutine of
its own for each metric (`runMeasurements` in `analysis/analysis.go`), and
nothing in that goroutine recovers a panic. A panic that nothing recovers
ends the Go process, so the controller's process ends, with every
controller in it; a run on the fork shows it (below). The run is still
there when it starts again, its measurement is still due, and the Job is
still there: by reading, it ends again in its first pass over that run, and
goes on doing so until someone deletes the Job or the run. No Rollout of
the cluster is reconciled in the meantime.

Who can do this: anyone who may create Jobs in the run's namespace and read
its AnalysisRuns. The run's UID is in the run; the number of the next
measurement is one more than the run's measurements so far, and a metric
with an `initialDelay` or an `interval` leaves the time to create the Job
before the controller does. Where tenants share a controller, one tenant
stops the Rollouts of all of them.

By accident it is unlikely: the name has the run's UID in it. A Job of the
run whose owner reference was taken off (an orphaning delete of the run
does that, but then the run is gone too) is the only other way.

## Evidence

Fork run 46598408537 (commit `f29878e8`, Kubernetes 1.37, three passes with
reruns off). The component test creates a Job named
`<uid of its run>.check.1` with the run's label and no owner, then calls
`Run` of the provider for metric `check`. In 3 of 3 passes the call
panicked:

```
component.go:157: the component panicked: runtime error: invalid memory address or nil pointer dereference
    github.com/argoproj/argo-rollouts/metricproviders/job.(*JobProvider).Run(...)
        metricproviders/job/job.go:184
    github.com/argoproj/argo-rollouts/test/e2e.TestJobProviderRunNextToAJobOfItsNameWithoutAController(...)
        test/e2e/job_provider_defects_test.go:70
```

Through the controller: fork run 46601069642 (commit `eb91bf34`, Kubernetes
1.37, the controller inside the test binary, one pass, reruns off).
`TestAnalysisRunJobMetricNextToAJobOfItsNameWithoutAController` creates an
AnalysisRun whose Job metric `check` waits 30 seconds before its first
measurement, and in those seconds a Job named `<uid of the run>.check.1`
with the run's label and no owner. When the delay was over, the process
ended:

```
07:49:33 analysisrun.argoproj.io/next-to-an-ownerless-job created
07:49:33 Waiting for: AnalysisRun next-to-an-ownerless-job: a measurement of the metric
panic: runtime error: invalid memory address or nil pointer dereference
[signal SIGSEGV: segmentation violation code=0x1 addr=0x30 pc=0x433c55b]

goroutine 497 [running]:
github.com/argoproj/argo-rollouts/metricproviders/job.(*JobProvider).Run(...)
	metricproviders/job/job.go:184 +0x4fb
github.com/argoproj/argo-rollouts/analysis.(*Controller).runMeasurements.func1(...)
	analysis/analysis.go:446 +0x86e
created by github.com/argoproj/argo-rollouts/analysis.(*Controller).runMeasurements in goroutine 369
	analysis/analysis.go:427 +0x19d
```

`go test` reports the package as failed after 30.3 s: the panic is not the
test's, it is in a goroutine of the analysis controller, and it ended the
process with the controller and the test in it. A controller in its own
Deployment ends the same way and is started again by its Deployment; by
reading, it then ends again in the first pass over the run, as long as the
Job and the run are there. That restart loop was not run.

## The cause

`metricproviders/job/job.go`, `Run`, the branch for a create that was refused
because the name is taken: `metav1.GetControllerOf` returns nil for an
object without a controller owner reference, and its result is used without
a check. The branch was written for the Job of the run itself, made by an
earlier pass whose status write failed.

A second thing makes it worse than an error: `runMeasurements` starts one
goroutine per metric without a `recover`, while the controller's workers
have one (`utils/controller/controller.go`, "Recovered from panic"). A panic
of any provider in `Run`, `Resume` or `Terminate` ends the process.

## Options

**A. Check for the owner.** A Job of that name without a controller owner is
not the run's: leave `ownerUID` empty, so that the measurement ends in Error
with the API server's `already exists`, as it does for a Job that another
run controls. Two lines.

**B. A, and recover in the measurement goroutines.** A `defer` in the
goroutine of `runMeasurements` that turns a panic into a measurement in
Error, with the panic's value as the message and the stack in the log. It
keeps one metric's mistake from ending the controller, whichever provider it
is in. It changes nothing for a provider that does not panic.

**C. Take the Job.** Treat a Job of the right name and the run's label
without an owner as the run's own. No: anyone who can create Jobs could then
decide the measurement.

A ends the crash. B is A with a guard for the next one; it is worth doing
for the same reason the workers have their `recover`. Either should be in a
release soon, for the same reason as the template-cycle crash
(`rollout-analysis-template-cycle-ends-the-controller.md`).

## How a fix is checked

Take the `KnownFailure` line out of
`TestJobProviderRunNextToAJobOfItsNameWithoutAController` and its entry out
of `test/e2e/expected-skips.txt`; take the `OnlyByName` line out of
`TestAnalysisRunJobMetricNextToAJobOfItsNameWithoutAController` and its
entry likewise. Both have to pass with reruns off: the measurement is an
Error with `jobs.batch "<name>" already exists`, and the Job the test made
is still there, with no owner. For B, a unit test of `runMeasurements` with
a provider that panics: the measurement is an Error and the test goes on.
