# Fix plan: one failed read of an AnalysisTemplate leaves a RolloutPlugin InvalidSpec, and nothing reads it again

**Status:** open. Nothing in the controller is changed.
`TestRolloutPluginAnalysisTemplateReadFailsOnce` in
`test/e2e/rolloutplugin_controller_test.go` shows it and is a known
failure: skipped by default, run when asked for by name. The unit test
`TestTemplateReadErrorIsAnInvalidSpec` in `rolloutplugin/controller_paths_test.go`
pins what the code does now.

## The defect

On every reconcile of a RolloutPlugin whose canary steps or background
analysis name AnalysisTemplates, the controller reads those templates from
the API server, to check the spec against them
(`validateReferencedResources` and `fetchAnalysisTemplates` in
`rolloutplugin/controller.go`). When one of those reads fails for any
reason (a 500, a timeout, a throttled request, the API server restarting),
the controller:

- reports the error as `AnalysisTemplate '<name>' not found: <the error>`,
  whatever the error was;
- marks the RolloutPlugin `InvalidSpec` and records a Warning event
  `RolloutPluginInvalidSpec`;
- returns from the reconcile with no error and no requeue
  (`return ctrl.Result{}, r.updateStatus(...)` in `reconcile`).

Nothing asks for another reconcile. The RolloutPlugin is looked at again
only when something it watches changes (its spec or status, its workload,
one of its AnalysisRuns) or at the manager's resync, which is 10 hours by
default and is not set by the wiring (`controller/rolloutplugin.go`). Until
then the rollout stands still: a timed pause does not end, a step does not
go on. A rollout paused at a step with settled pods has nothing that
changes, so it stays until someone touches it.

It concerns every RolloutPlugin with analysis, during any brief error of
the API server. The spec is not invalid, so the condition and the event say
something that is not true, and the "not found" in the message sends whoever
reads it looking for a template that is there.

## Evidence

Fork run 46638149775 (commit `d1deca14`, Kubernetes 1.37, controller in
the test process, three passes with reruns off): the test makes a
RolloutPlugin of 2 replicas with the steps `setWeight: 50`,
`pause: {duration: 20s}`, an analysis step with the template
`rp-sleep-job`, `pause: {}`; updates the image; waits for step 1; then
makes the controller's next GET of an AnalysisTemplate fail once with a
500 (`FailControllerCalls(Fault{Verb: "get", Resource: "analysistemplates",
Status: 500, Times: 1})`) and waits up to two minutes for step 2. It failed
3 of 3 times, each the same way. From the first pass (controller log of the
test's namespace):

```
11:42:32.437 info  Starting pause duration=20s
11:42:52.009 error Failed to fetch step analysis templates error=AnalysisTemplate 'rp-sleep-job' not found: injected by the e2e test: get analysistemplates "rp-sleep-job" fails with 500
11:42:52.009 warning Failed to fetch analysis templates for step 2: AnalysisTemplate 'rp-sleep-job' not found: injected by the e2e test: ... event_reason=RolloutPluginInvalidSpec
11:42:52.014 info  Reconciliation completed
when.go:1272: timeout after 2m0s waiting for RolloutPlugin condition past the timed pause
```

The pass that the end of the timed pause asked for (20 s after it began)
met the one failed read; after it there was no other reconcile of the
RolloutPlugin for the rest of the two minutes. The template was there the
whole time and every later read would have succeeded (the fault fails one
call).

## The cause

`rolloutplugin/controller.go`:

```go
template, err := r.api().getAnalysisTemplate(ctx, rp.Namespace, templateRef.TemplateName)
if err != nil {
    return nil, fmt.Errorf("AnalysisTemplate '%s' not found: %w", templateRef.TemplateName, err)
}
```

in `fetchAnalysisTemplates` (and the same for a ClusterAnalysisTemplate),
then in `validateReferencedResources` any such error is
`r.setInvalidSpec(...)`, and in `reconcile`:

```go
if refErr := r.validateReferencedResources(ctx, rolloutPlugin, newStatus, logCtx); refErr != nil {
    return ctrl.Result{}, r.updateStatus(ctx, rolloutPlugin, newStatus, logCtx)
}
```

The error is not returned, so controller-runtime does not requeue, and no
`RequeueAfter` is set.

## Options

**A. Only NotFound is an invalid spec.** In `fetchAnalysisTemplates`, say
"not found" only for `apierrors.IsNotFound(err)`; for any other error,
`validateReferencedResources` does not set InvalidSpec but returns the
error marked as transient, and `reconcile` returns it (or reports it as a
ReconciliationError, as a failed read of the workload is, with
`RequeueAfter` of a second). controller-runtime then retries with its
backoff. A RolloutPlugin whose template is really missing stays InvalidSpec
as now. A few lines and one rule; the existing unit row for a missing
template does not change.

**B. Keep InvalidSpec, but ask to be looked at again.** Return
`ctrl.Result{RequeueAfter: ...}` whenever a referenced template cannot be
read, whatever the error. The spec is still reported invalid for a moment
when it is not; the rollout goes on at the next pass. Smaller than A, and
the condition and event stay misleading.

A is what a reader of the condition would expect. Both need the
maintainer's choice, since InvalidSpec is part of what users see.

## How a fix is checked

Take the `KnownFailure` line out of
`TestRolloutPluginAnalysisTemplateReadFailsOnce` and its entry out of
`test/e2e/expected-skips.txt`; the test has to pass with reruns off (the
fault hit once, no InvalidSpec condition, step 2 reached). Turn round the
pinned row of `TestTemplateReadErrorIsAnInvalidSpec`, and keep the row of
`TestInvalidSpecReportedOnce` for a template that does not exist.
