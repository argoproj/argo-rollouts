# Fix plan: AnalysisTemplates that refer to each other end the controller's process

**Status:** open. Nothing in the controller is changed. The test that shows
it, `TestRolloutWithAnalysisTemplatesThatReferToEachOther` in
`test/e2e/rollout_analysis_experiment_test.go`, runs only when it is asked
for by name (`fixtures.OnlyByName`): it ends the process the other tests
need.

## The defect

An AnalysisTemplate can name other templates in `spec.templates`, whose
metrics are then part of it. When two templates name each other, or one
names itself, and a Rollout names one of them, the rollout controller's
process ends with `fatal error: stack overflow` in the first reconcile of
that Rollout. That is not a panic: the `recover` around a worker does not
catch it, and the whole process goes, with every controller in it.

The Rollout is still there when the controller starts again, so it ends
again in its first pass, and goes on doing so until someone deletes the
Rollout or breaks the cycle. Nothing is reconciled in the meantime: no
Rollout of the cluster progresses, aborts or is scaled.

Nothing has to be wrong on purpose. Whoever may create AnalysisTemplates and
a Rollout in one namespace the controller watches can do this, and a cycle
is an easy mistake between two templates that share metrics. Neither the
CRD nor the controller's validation refuses the templates or the Rollout.

## Evidence

Fork run 46320971061 (commit `4fbec2c0`, Kubernetes 1.37, controller inside
the test binary, one pass). The test creates two AnalysisTemplates,
`cycle-a` with `spec.templates: [{templateName: cycle-b}]` and `cycle-b`
with `[{templateName: cycle-a}]`, each with one metric, and a Rollout whose
background analysis names `cycle-a`. It then waits for the controller to
have looked at the Rollout, and after that for a second, plain Rollout to
get its pod.

The process ended two seconds after the Rollout was created:

```
runtime: goroutine stack exceeds 1000000000-byte limit
fatal error: stack overflow
```

The stack of the goroutine, from the worker down:

| Frame | Where |
|---|---|
| `utils/controller.processNextWorkItem` | `utils/controller/controller.go:216` |
| `rollout.(*Controller).syncHandler` | `rollout/controller.go:431` |
| `rollout.(*Controller).newRolloutContext` | `rollout/controller.go:522` |
| `rollout.(*rolloutContext).getRolloutValidationErrors` | `rollout/controller.go:629` |
| `rollout.(*rolloutContext).getRolloutReferencedResources` | `rollout/controller.go:672` |
| `rollout.(*rolloutContext).getReferencedRolloutAnalyses` | `rollout/controller.go:875` |
| `rollout.(*rolloutContext).getReferencedAnalysisTemplates` | `rollout/controller.go:889` |
| `rollout.(*rolloutContext).getReferencedAnalysisTemplatesFromRef` | `rollout/controller.go:923`, again and again: the runtime printed 68 of these frames and left out 447320 |

The controller's log ends with `Started syncing rollout` for the Rollout. No
status was written for it.

The survey of the analysis tests had found the same by reading and by a
probe without a cluster (`../rollout/survey-analysis-experiment.md`, section
B, item 2).

## The cause

Two functions of the rollout controller follow `spec.templates` of every
template they find, and then those of the templates found there:
`getReferencedAnalysisTemplatesFromRef` (`rollout/controller.go`), which the
validation at the start of every reconcile calls, and
`getAnalysisTemplatesFromRefs` (`rollout/analysis.go`), which puts an
AnalysisRun together. Neither remembers where it has been. Duplicates are
taken out afterwards (`FilterUniqueTemplates`), which a walk that does not
end never reaches.

The Experiment controller collects the templates of an Experiment's analyses
the same way (`getAnalysisTemplatesFromRefs` in `experiments/experiment.go`).
By reading it does not end either for an Experiment that names such a
template; that was not run.

## Options

**A. Remember the templates the walk has seen.** Give the walk a set of the
templates it has been to, by scope and name, and do not go into one a second
time. A template that is reached twice is then taken once, which is what
`FilterUniqueTemplates` makes of it today when the walk ends. A cycle is no
error with this: the templates of the cycle are all used, each once. Three
functions, the same few lines in each, or one shared function for the three.

**B. A, and say that there is a cycle.** Report a template that is reached
while it is still being walked as an invalid reference: the Rollout gets
`InvalidSpec` with the names, as for a template that does not exist. This
tells the user about what is almost certainly a mistake, and makes a Rollout
invalid that A would run.

**C. Refuse the templates.** Nothing in the cluster can do this without an
admission webhook, which Argo Rollouts does not have; and the references of
one template alone do not show a cycle.

A ends the crash and is the smallest. B is A with a message, and is the
better behaviour for the user. Whichever it is, it should be in a release
soon: until then one Rollout can stop the controller of a cluster.

## How a fix is checked

Take the `OnlyByName` line out of
`TestRolloutWithAnalysisTemplatesThatReferToEachOther` and its entry out of
`test/e2e/expected-skips.txt`; the test has to pass with reruns off. With A
the Rollout of the test becomes Healthy; with B it has an `InvalidSpec`
condition that names the two templates, which the test should then assert.
Rows for `TestInvalidAnalysisReferences`
(`rollout/analysis_logic_test.go`): two templates that name each other, a
template that names itself, and a cycle two levels down, each of which ends
the test run today. The same for an Experiment in
`experiments/logic_test.go` or on a cluster.
