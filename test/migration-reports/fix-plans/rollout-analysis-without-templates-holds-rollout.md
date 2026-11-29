# Fix plan: an analysis that is set without templates holds the Rollout for good

**Status:** open. Nothing in the controller is changed. The three tests that
show it, in `test/e2e/rollout_analysis_experiment_test.go`, are known
failures: they are skipped by default and run when they are asked for by
name.

| Test | The field |
|---|---|
| `TestBlueGreenEmptyPrePromotionAnalysisDoesNotHoldTheRollout` | `strategy.blueGreen.prePromotionAnalysis: {}` |
| `TestBlueGreenEmptyPostPromotionAnalysisDoesNotHoldTheRollout` | `strategy.blueGreen.postPromotionAnalysis: {}` |
| `TestCanaryEmptyAnalysisStepDoesNotHoldTheRollout` | a canary step `analysis: {}` |

## The defect

A Rollout may have an analysis that names no template: the CRD does not
require `templates`, and the controller's validation accepts the Rollout.
Since #4544 (`b32332a5`) the controller creates no AnalysisRun for such an
analysis. Four other places still ask only whether the field is set, and
they wait for a run that will never exist:

- blue-green with `prePromotionAnalysis: {}`: the active Service is never
  switched to the new version. With `autoPromotionEnabled: false` the Rollout
  is not paused either, so there is nothing to promote by hand;
- blue-green with `postPromotionAnalysis: {}`: the active Service is switched,
  and the new version never becomes the stable one. The Rollout stays
  Progressing with "waiting for analysis to complete", and the old ReplicaSet
  is not scaled down;
- canary with a step `analysis: {}`: the Rollout stays at that step.

Nothing in the status says why. The Rollout stays as it is until the progress
deadline reports it as Degraded, or until somebody promotes it in full
(`promote --full` goes past the checks) or removes the field.

A user gets there with a templated manifest whose list of templates comes
out empty, which is the case #4544 was written for.

## Evidence

Fork run 46310553749 (commit `3962fb4e`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). Each of the three tests
failed in 3 of 3 passes at the same wait, 90 seconds for "the new version to
be the stable one of a Healthy Rollout". What the Rollout looked like at the
timeout, the same in all three passes of each test:

| Test | Status and message | ReplicaSets |
|---|---|---|
| pre-promotion | Progressing, "active service cutover pending" | revision 2 Healthy with one ready pod; revision 1 stable and active |
| post-promotion | Progressing, "waiting for analysis to complete" | revision 2 active with one ready pod; revision 1 still stable, one ready pod |
| canary step | Progressing, "more replicas need to be updated", step 0/1 | revision 2 scaled down (a step without a weight before it); revision 1 stable |

No AnalysisRun existed in any of them. The same three cases give the same
result without a cluster, over three passes of the controller each (the
survey, `test/migration-reports/rollout/survey-analysis-experiment.md`,
section B, item 1). The unit tests of the package did not show it: the two
that have such an analysis assert only that no run is created.

## The cause

The three functions that create a run return early for an analysis without
templates (`reconcilePrePromotionAnalysisRun`,
`reconcilePostPromotionAnalysisRun`, `reconcileStepBasedAnalysisRun` in
`rollout/analysis.go`: `len(….Templates) == 0`). The four that decide whether
the analysis is over do not look at the templates:

| Function | File | What it asks | What follows for an analysis without templates |
|---|---|---|---|
| `completedPrePromotionAnalysis` | `rollout/pause.go` | `PrePromotionAnalysis == nil`, or a successful current run | never true: no pause is added, the active Service is not switched |
| `shouldFullPromote` | `rollout/sync.go` | `PostPromotionAnalysis != nil` and no successful current run: not yet | never promoted: `stableRS` stays |
| `scaleDownOldReplicaSetsForBlueGreen` | `rollout/bluegreen.go` | `PostPromotionAnalysis != nil`, no `scaleDownDelaySeconds`, no successful run: do not scale down | the old ReplicaSet keeps its pods |
| `completedCurrentCanaryStep` | `rollout/canary.go` | `currentStep.Analysis != nil`: the step's run exists and is successful | never true: the step index does not move |

## Options

**A. Ask the same question in all seven places.** One function, say
`hasAnalysisTemplates(*v1alpha1.RolloutAnalysis) bool` (false for nil and for
an empty list), used by the three functions that create runs and by the four
above. An analysis without templates then counts as no analysis everywhere:
the blue-green Rollout pauses or switches as one without the field, the new
version becomes stable, the canary step is over at once. This finishes what
#4544 started and changes nothing for a Rollout whose analysis names a
template.

**B. Refuse the Rollout.** Have the validation report `InvalidSpec` for an
analysis without templates. The user is told what is wrong, and a Rollout
that is in a cluster today with such a field, and works because of #4544
(a background analysis without templates holds nothing), becomes invalid
with the upgrade. #4544 chose to accept the field.

A is the smaller change and keeps to the choice already made upstream. A
warning event for the empty analysis could be added to A; it is not needed
for the defect.

## How a fix is checked

Remove the `KnownFailure` line from the three tests and their entries in
`test/e2e/expected-skips.txt`; each has to pass with reruns off. The pure
tables have no row for an analysis without templates in the four functions
that decide (`TestBlueGreenPause` in `rollout/bluegreen_logic_test.go`,
`TestCompletedCurrentCanaryStep` in `rollout/canary_logic_test.go`,
`TestBlueGreenStatus` in `rollout/status_logic_test.go`): a fix adds one to
each. The rows that say no run is created for such an analysis
(`rollout/analysis_logic_test.go`) stay as they are. The tests of an
inconclusive blue-green analysis (`TestRolloutInconclusivePrePromotionAnalysis`,
`TestRolloutInconclusivePostPromotionAnalysis`) have to pass as before.
