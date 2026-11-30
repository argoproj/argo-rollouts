package get

// What `get rollout` and `get experiment` print for a set of objects. The info
// is computed from the objects and printed into a buffer; there is no client,
// no informer and no cluster.

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/info/testdata"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// withoutLineEnds takes the blanks off the end of every line: the table that
// is printed pads its last column, and the expected text in this file does not.
func withoutLineEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

// replaced is text with each old part, which must be there once, exchanged
// for the new part that follows it in the arguments.
func replaced(text string, oldAndNew ...string) string {
	for i := 0; i < len(oldAndNew); i += 2 {
		if strings.Count(text, oldAndNew[i]) != 1 {
			panic("not once in the text: " + oldAndNew[i])
		}
		text = strings.Replace(text, oldAndNew[i], oldAndNew[i+1], 1)
	}
	return text
}

// A set of objects as the informers of the command hold it: every object of
// the namespace, in no order. reordered returns the set in another order, the
// same for the same seed; seed 0 is the order of the files.
func reordered(objs *testdata.RolloutObjects, seed int64) *testdata.RolloutObjects {
	if seed == 0 {
		return objs
	}
	shuffled := *objs
	shuffled.ReplicaSets = slices.Clone(objs.ReplicaSets)
	shuffled.Pods = slices.Clone(objs.Pods)
	shuffled.Experiments = slices.Clone(objs.Experiments)
	shuffled.AnalysisRuns = slices.Clone(objs.AnalysisRuns)
	if seed == -1 {
		slices.Reverse(shuffled.ReplicaSets)
		slices.Reverse(shuffled.Pods)
		slices.Reverse(shuffled.Experiments)
		slices.Reverse(shuffled.AnalysisRuns)
		return &shuffled
	}
	random := rand.New(rand.NewSource(seed))
	random.Shuffle(len(shuffled.ReplicaSets), func(i, j int) {
		shuffled.ReplicaSets[i], shuffled.ReplicaSets[j] = shuffled.ReplicaSets[j], shuffled.ReplicaSets[i]
	})
	random.Shuffle(len(shuffled.Pods), func(i, j int) { shuffled.Pods[i], shuffled.Pods[j] = shuffled.Pods[j], shuffled.Pods[i] })
	random.Shuffle(len(shuffled.Experiments), func(i, j int) {
		shuffled.Experiments[i], shuffled.Experiments[j] = shuffled.Experiments[j], shuffled.Experiments[i]
	})
	random.Shuffle(len(shuffled.AnalysisRuns), func(i, j int) {
		shuffled.AnalysisRuns[i], shuffled.AnalysisRuns[j] = shuffled.AnalysisRuns[j], shuffled.AnalysisRuns[i]
	})
	return &shuffled
}

// The texts that the tests of the command on fake clientsets and informers
// expected, character for character, under the names of those tests. For these
// objects the command prints what PrintRollout prints for NewRolloutInfo of
// them. Each begins with a newline that is not part of what is printed.
const (
	// TestGetBlueGreenRollout.
	printedBlueGreen = `
Name:            bluegreen-demo
Namespace:       jesse-test
Status:          ॥ Paused
Message:         BlueGreenPause
Strategy:        BlueGreen
Images:          argoproj/rollouts-demo:blue (stable, active)
                 argoproj/rollouts-demo:green (preview)
Replicas:
  Desired:       3
  Current:       6
  Updated:       3
  Ready:         6
  Available:     3

NAME                                        KIND        STATUS        AGE  INFO
⟳ bluegreen-demo                            Rollout     ॥ Paused      7d
├──# revision:11
│  └──⧉ bluegreen-demo-74b948fccb           ReplicaSet  ✔ Healthy     7d   preview
│     ├──□ bluegreen-demo-74b948fccb-5jz59  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-74b948fccb-mkhrl  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-74b948fccb-vvj2t  Pod         ✔ Running     7d   ready:1/1
├──# revision:10
│  └──⧉ bluegreen-demo-6cbccd9f99           ReplicaSet  ✔ Healthy     7d   stable,active
│     ├──□ bluegreen-demo-6cbccd9f99-gk78v  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-6cbccd9f99-kxj8g  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-6cbccd9f99-t2d4f  Pod         ✔ Running     7d   ready:1/1
└──# revision:8
   └──⧉ bluegreen-demo-746d5fddf6           ReplicaSet  • ScaledDown  7d
`

	// TestGetBlueGreenRolloutScaleDownDelay.
	printedBlueGreenScaleDownDelay = `
Name:            bluegreen-demo
Namespace:       jesse-test
Status:          ॥ Paused
Message:         BlueGreenPause
Strategy:        BlueGreen
Images:          argoproj/rollouts-demo:blue (stable, active)
                 argoproj/rollouts-demo:green
Replicas:
  Desired:       3
  Current:       6
  Updated:       3
  Ready:         6
  Available:     3

NAME                                        KIND        STATUS        AGE  INFO
⟳ bluegreen-demo                            Rollout     ॥ Paused      7d
├──# revision:11
│  └──⧉ bluegreen-demo-74b948fccb           ReplicaSet  ✔ Healthy     7d   delay:3h59m
│     ├──□ bluegreen-demo-74b948fccb-5jz59  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-74b948fccb-mkhrl  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-74b948fccb-vvj2t  Pod         ✔ Running     7d   ready:1/1
├──# revision:10
│  └──⧉ bluegreen-demo-6cbccd9f99           ReplicaSet  ✔ Healthy     7d   stable,active
│     ├──□ bluegreen-demo-6cbccd9f99-gk78v  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-6cbccd9f99-kxj8g  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-6cbccd9f99-t2d4f  Pod         ✔ Running     7d   ready:1/1
└──# revision:8
   └──⧉ bluegreen-demo-746d5fddf6           ReplicaSet  • ScaledDown  7d
`

	// TestGetBlueGreenRolloutScaleDownDelayPassed.
	printedBlueGreenScaleDownDelayPassed = `
Name:            bluegreen-demo
Namespace:       jesse-test
Status:          ॥ Paused
Message:         BlueGreenPause
Strategy:        BlueGreen
Images:          argoproj/rollouts-demo:blue (stable, active)
                 argoproj/rollouts-demo:green
Replicas:
  Desired:       3
  Current:       6
  Updated:       3
  Ready:         6
  Available:     3

NAME                                        KIND        STATUS        AGE  INFO
⟳ bluegreen-demo                            Rollout     ॥ Paused      7d
├──# revision:11
│  └──⧉ bluegreen-demo-74b948fccb           ReplicaSet  ✔ Healthy     7d   delay:passed
│     ├──□ bluegreen-demo-74b948fccb-5jz59  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-74b948fccb-mkhrl  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-74b948fccb-vvj2t  Pod         ✔ Running     7d   ready:1/1
├──# revision:10
│  └──⧉ bluegreen-demo-6cbccd9f99           ReplicaSet  ✔ Healthy     7d   stable,active
│     ├──□ bluegreen-demo-6cbccd9f99-gk78v  Pod         ✔ Running     7d   ready:1/1
│     ├──□ bluegreen-demo-6cbccd9f99-kxj8g  Pod         ✔ Running     7d   ready:1/1
│     └──□ bluegreen-demo-6cbccd9f99-t2d4f  Pod         ✔ Running     7d   ready:1/1
└──# revision:8
   └──⧉ bluegreen-demo-746d5fddf6           ReplicaSet  • ScaledDown  7d
`

	// TestGetCanaryRollout.
	printedCanary = `
Name:            canary-demo
Namespace:       jesse-test
Status:          ✖ Degraded
Message:         ProgressDeadlineExceeded: ReplicaSet "canary-demo-65fb5ffc84" has timed out progressing.
Strategy:        Canary
  Step:          0/8
  SetWeight:     20
  ActualWeight:  0
Images:          argoproj/rollouts-demo:does-not-exist (canary)
                 argoproj/rollouts-demo:green (stable)
Replicas:
  Desired:       5
  Current:       6
  Updated:       1
  Ready:         5
  Available:     5

NAME                                     KIND        STATUS              AGE  INFO
⟳ canary-demo                            Rollout     ✖ Degraded          7d
├──# revision:31
│  └──⧉ canary-demo-65fb5ffc84           ReplicaSet  ◌ Progressing       7d   canary
│     └──□ canary-demo-65fb5ffc84-9wf5r  Pod         ⚠ ImagePullBackOff  7d   ready:0/1
├──# revision:30
│  └──⧉ canary-demo-877894d5b            ReplicaSet  ✔ Healthy           7d   stable
│     ├──□ canary-demo-877894d5b-6jfpt   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-7jmqw   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-j8g2b   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-jw5qm   Pod         ✔ Running           7d   ready:1/1
│     └──□ canary-demo-877894d5b-kh7x4   Pod         ✔ Running           7d   ready:1/1
└──# revision:29
   └──⧉ canary-demo-859c99b45c           ReplicaSet  • ScaledDown        7d
`

	// TestGetCanaryPingPongRollout.
	printedCanaryPingPong = `
Name:            canary-demo-pingpong
Namespace:       jesse-test
Status:          ✖ Degraded
Message:         ProgressDeadlineExceeded: ReplicaSet "canary-demo-65fb5ffc84" has timed out progressing.
Strategy:        Canary
  Step:          0/8
  SetWeight:     20
  ActualWeight:  0
Images:          argoproj/rollouts-demo:does-not-exist (canary, ping)
                 argoproj/rollouts-demo:green (stable, pong)
Replicas:
  Desired:       5
  Current:       6
  Updated:       1
  Ready:         5
  Available:     5

NAME                                     KIND        STATUS              AGE  INFO
⟳ canary-demo-pingpong                   Rollout     ✖ Degraded          7d
├──# revision:31
│  └──⧉ canary-demo-65fb5ffc84           ReplicaSet  ◌ Progressing       7d   canary,ping
│     └──□ canary-demo-65fb5ffc84-9wf5r  Pod         ⚠ ImagePullBackOff  7d   ready:0/1
├──# revision:30
│  └──⧉ canary-demo-877894d5b            ReplicaSet  ✔ Healthy           7d   stable,pong
│     ├──□ canary-demo-877894d5b-6jfpt   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-7jmqw   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-j8g2b   Pod         ✔ Running           7d   ready:1/1
│     ├──□ canary-demo-877894d5b-jw5qm   Pod         ✔ Running           7d   ready:1/1
│     └──□ canary-demo-877894d5b-kh7x4   Pod         ✔ Running           7d   ready:1/1
└──# revision:29
   └──⧉ canary-demo-859c99b45c           ReplicaSet  • ScaledDown        7d
`

	// TestExperimentRollout.
	printedExperimentRollout = `
Name:            rollout-experiment-analysis
Namespace:       jesse-test
Status:          ✖ Degraded
Message:         ProgressDeadlineExceeded: ReplicaSet "rollout-experiment-analysis-6f646bf7b7" has timed out progressing.
Strategy:        Canary
  Step:          1/2
  SetWeight:     25
  ActualWeight:  25
Images:          argoproj/rollouts-demo:blue (stable)
                 argoproj/rollouts-demo:yellow (canary)
Replicas:
  Desired:       4
  Current:       4
  Updated:       1
  Ready:         4
  Available:     4

NAME                                                                           KIND         STATUS          AGE  INFO
⟳ rollout-experiment-analysis                                                  Rollout      ✖ Degraded      7d
├──# revision:2
│  ├──⧉ rollout-experiment-analysis-6f646bf7b7                                 ReplicaSet   ✔ Healthy       7d   canary
│  │  └──□ rollout-experiment-analysis-6f646bf7b7-wn5w8                        Pod          ✔ Running       7d   ready:1/1
│  ├──Σ rollout-experiment-analysis-6f646bf7b7-1-vcv27                         Experiment   ◌ Running       7d
│  │  ├──⧉ rollout-experiment-analysis-6f646bf7b7-1-vcv27-baseline-7d768b8b5f  ReplicaSet   ✔ Healthy       7d
│  │  │  └──□ rollout-experiment-analysis-6f646bf7b7-1-vcv27-baseline-7dczdst  Pod          ✔ Running       7d   ready:1/1
│  │  └──⧉ rollout-experiment-analysis-6f646bf7b7-1-vcv27-canary-7699dcf5d     ReplicaSet   ✔ Healthy       7d
│  │     └──□ rollout-experiment-analysis-6f646bf7b7-1-vcv27-canary-7699vgr24  Pod          ✔ Running       7d   ready:1/1
│  └──α rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr               AnalysisRun  ? Inconclusive  7d   ✔ 4,✖ 4,? 1,⚠ 1
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rzl6lt     Job          ✖ Failed        7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-r8lqpd     Job          ✔ Successful    7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rjjsgg     Job          ✔ Successful    7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rrnfj5     Job          ✖ Failed        7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rx5kqk     Job          ✖ Failed        7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rp894b     Job          ✔ Successful    7d
│     ├──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rmngtj     Job          ✖ Failed        7d
│     └──⊞ rollout-experiment-analysis-random-fail-6f646bf7b7-skqcr-rsxm69     Job          ✔ Successful    7d
└──# revision:1
   └──⧉ rollout-experiment-analysis-f6db98dff                                  ReplicaSet   ✔ Healthy       7d   stable
      ├──□ rollout-experiment-analysis-f6db98dff-8dmnz                         Pod          ✔ Running       7d   ready:1/1
      ├──□ rollout-experiment-analysis-f6db98dff-bb6v6                         Pod          ✔ Running       7d   ready:1/1
      └──□ rollout-experiment-analysis-f6db98dff-bq55x                         Pod          ✔ Running       7d   ready:1/1
`

	// TestGetExperiment.
	printedExperiment = `
Name:            rollout-experiment-analysis-6f646bf7b7-1-vcv27
Namespace:       jesse-test
Status:          ◌ Running
Images:          argoproj/rollouts-demo:blue
                 argoproj/rollouts-demo:yellow

NAME                                                                     KIND        STATUS     AGE  INFO
Σ rollout-experiment-analysis-6f646bf7b7-1-vcv27                         Experiment  ◌ Running  7d
├──⧉ rollout-experiment-analysis-6f646bf7b7-1-vcv27-baseline-7d768b8b5f  ReplicaSet  ✔ Healthy  7d
│  └──□ rollout-experiment-analysis-6f646bf7b7-1-vcv27-baseline-7dczdst  Pod         ✔ Running  7d   ready:1/1
└──⧉ rollout-experiment-analysis-6f646bf7b7-1-vcv27-canary-7699dcf5d     ReplicaSet  ✔ Healthy  7d
   └──□ rollout-experiment-analysis-6f646bf7b7-1-vcv27-canary-7699vgr24  Pod         ✔ Running  7d   ready:1/1
`

	// TestGetRolloutWithExperimentJob.
	printedExperimentJobRollout = `
Name:            canary-demo
Namespace:       jesse-test
Status:          ◌ Progressing
Message:         more replicas need to be updated
Strategy:        Canary
  Step:          0/1
  SetWeight:     0
  ActualWeight:  0
Images:          argoproj/rollouts-demo:blue (Σ:canary-preview)
                 argoproj/rollouts-demo:green (stable)
Replicas:
  Desired:       5
  Current:       5
  Updated:       0
  Ready:         5
  Available:     5

NAME                                                           KIND         STATUS         AGE  INFO
⟳ canary-demo                                                  Rollout      ◌ Progressing  7d
├──# revision:2
│  ├──⧉ canary-demo-645d5dbc4c                                 ReplicaSet   • ScaledDown   7d   canary
│  └──Σ canary-demo-645d5dbc4c-2-0                             Experiment   ◌ Running      7d
│     ├──⧉ canary-demo-645d5dbc4c-2-0-canary-preview           ReplicaSet   ✔ Healthy      7d
│     │  └──□ canary-demo-645d5dbc4c-2-0-canary-preview-zmmvz  Pod          ✔ Running      7d   ready:1/1
│     └──α canary-demo-645d5dbc4c-2-0-stress-test              AnalysisRun  ◌ Running      7d
│        └──⊞ 4e2d824d-01af-11ea-b38c-42010aa80083.stress.1    Job          ◌ Running      7d
└──# revision:1
   └──⧉ canary-demo-877894d5b                                  ReplicaSet   ✔ Healthy      7d   stable
      ├──□ canary-demo-877894d5b-n6xqz                         Pod          ✔ Running      7d   ready:1/1
      ├──□ canary-demo-877894d5b-nlmj9                         Pod          ✔ Running      7d   ready:1/1
      ├──□ canary-demo-877894d5b-txgs5                         Pod          ✔ Running      7d   ready:1/1
      ├──□ canary-demo-877894d5b-wfqqr                         Pod          ✔ Running      7d   ready:1/1
      └──□ canary-demo-877894d5b-zhh6x                         Pod          ✔ Running      7d   ready:1/1
`

	// TestGetInvalidRollout.
	printedInvalid = `
Name:            rollout-invalid
Namespace:       default
Status:          ✖ Degraded
Message:         InvalidSpec: The Rollout "rollout-invalid" is invalid: spec.template.metadata.labels: Invalid value: map[string]string{"app":"doesnt-match"}: ` + "`selector`" + ` does not match template ` + "`labels`" + `
Strategy:        Canary
  Step:
  SetWeight:     100
  ActualWeight:  100
Replicas:
  Desired:       1
  Current:       0
  Updated:       0
  Ready:         0
  Available:     0

NAME               KIND     STATUS      AGE  INFO
⟳ rollout-invalid  Rollout  ✖ Degraded  7d
`

	// TestGetAbortedRollout.
	printedAborted = `
Name:            rollout-background-analysis
Namespace:       default
Status:          ✖ Degraded
Message:         RolloutAborted: metric "web" assessed Failed due to failed (1) > failureLimit (0)
Strategy:        Canary
  Step:          0/2
  SetWeight:     0
  ActualWeight:  0
Images:          argoproj/rollouts-demo:blue (stable)
Replicas:
  Desired:       1
  Current:       1
  Updated:       0
  Ready:         1
  Available:     1

NAME                                                     KIND         STATUS        AGE  INFO
⟳ rollout-background-analysis                            Rollout      ✖ Degraded    7d
├──# revision:2
│  ├──⧉ rollout-background-analysis-db976bc44            ReplicaSet   • ScaledDown  7d   canary
│  └──α rollout-background-analysis-db976bc44-2          AnalysisRun  ✖ Failed      7d   ✖ 1
└──# revision:1
   └──⧉ rollout-background-analysis-7d84d44bb8           ReplicaSet   ✔ Healthy     7d   stable
      └──□ rollout-background-analysis-7d84d44bb8-z5wps  Pod          ✔ Running     7d   ready:1/1
`
)

func TestWhatGetPrints(t *testing.T) {
	// The ReplicaSet of the blue-green set whose scale-down deadline two rows
	// set: the preview one.
	const previewReplicaSet = "bluegreen-demo-74b948fccb"
	withScaleDownDeadline := func(fromNow time.Duration) func(*testdata.RolloutObjects, time.Time) {
		return func(objs *testdata.RolloutObjects, now time.Time) {
			var preview *appsv1.ReplicaSet
			for _, rs := range objs.ReplicaSets {
				if rs.Name == previewReplicaSet {
					preview = rs
				}
			}
			preview.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = now.Add(fromNow).UTC().Format(time.RFC3339)
			delete(preview.Labels, v1alpha1.DefaultRolloutUniqueLabelKey)
		}
	}

	for _, row := range []struct {
		name string
		// The files of info/testdata, and a change to the objects read from
		// them. now is the time the test sets the clock to.
		objects func() *testdata.RolloutObjects
		change  func(objs *testdata.RolloutObjects, now time.Time)
		// The Rollout to print, by its name, or the Experiment.
		rollout    string
		experiment string
		printed    string
	}{
		{
			// TestGetBlueGreenRollout.
			name:    "a blue-green Rollout paused before promotion: three revisions, preview and active",
			objects: testdata.NewBlueGreenRollout,
			rollout: "bluegreen-demo",
			printed: printedBlueGreen,
		},
		{
			// TestGetBlueGreenRolloutScaleDownDelay, which set the deadline four hours
			// from a clock that went on running. Without its hash label the ReplicaSet
			// is no longer the preview.
			name:    "a ReplicaSet with a scale-down deadline just under four hours ahead: delay:3h59m",
			objects: testdata.NewBlueGreenRollout,
			change:  withScaleDownDeadline(4*time.Hour - time.Second),
			rollout: "bluegreen-demo",
			printed: printedBlueGreenScaleDownDelay,
		},
		{
			// TestGetBlueGreenRolloutScaleDownDelayPassed.
			name:    "a ReplicaSet whose scale-down deadline was an hour ago: delay:passed",
			objects: testdata.NewBlueGreenRollout,
			change:  withScaleDownDeadline(-time.Hour),
			rollout: "bluegreen-demo",
			printed: printedBlueGreenScaleDownDelayPassed,
		},
		{
			// TestGetCanaryRollout.
			name:    "a canary Rollout at its first step with a canary pod that cannot pull its image",
			objects: testdata.NewCanaryRollout,
			rollout: "canary-demo",
			printed: printedCanary,
		},
		{
			// TestGetCanaryPingPongRollout.
			name:    "a canary Rollout with ping and pong services",
			objects: testdata.NewCanaryRollout,
			rollout: "canary-demo-pingpong",
			printed: printedCanaryPingPong,
		},
		{
			// TestExperimentRollout.
			name:    "a Rollout with an Experiment and an AnalysisRun with its jobs",
			objects: testdata.NewExperimentAnalysisRollout,
			rollout: "rollout-experiment-analysis",
			printed: printedExperimentRollout,
		},
		{
			// TestGetExperiment.
			name:       "an Experiment",
			objects:    testdata.NewExperimentAnalysisRollout,
			experiment: "rollout-experiment-analysis-6f646bf7b7-1-vcv27",
			printed:    printedExperiment,
		},
		{
			// TestGetRolloutWithExperimentJob.
			name:    "a Rollout whose Experiment has an AnalysisRun with a job",
			objects: testdata.NewExperimentAnalysisJobRollout,
			rollout: "canary-demo",
			printed: printedExperimentJobRollout,
		},
		{
			// TestGetInvalidRollout.
			name:    "a Rollout with an invalid spec",
			objects: testdata.NewInvalidRollout,
			rollout: "rollout-invalid",
			printed: printedInvalid,
		},
		{
			// TestGetAbortedRollout.
			name:    "an aborted Rollout with the AnalysisRun that failed",
			objects: testdata.NewAbortedRollout,
			rollout: "rollout-background-analysis",
			printed: printedAborted,
		},

		// What the objects of testdata do not have. Each row changes them and
		// says what that changes in one of the texts above.
		{
			name:    "a Rollout whose status says Healthy, with no message: no Message line",
			objects: testdata.NewBlueGreenRollout,
			change: func(objs *testdata.RolloutObjects, _ time.Time) {
				objs.Rollouts[0].Status.Phase = v1alpha1.RolloutPhaseHealthy
			},
			rollout: "bluegreen-demo",
			printed: replaced(printedBlueGreen,
				"Status:          ॥ Paused\nMessage:         BlueGreenPause\n", "Status:          ✔ Healthy\n",
				"Rollout     ॥ Paused      7d", "Rollout     ✔ Healthy     7d"),
		},
		{
			name:    "two ReplicaSets with the same image: one line for it, with the tags of both in the order of the alphabet",
			objects: testdata.NewBlueGreenRollout,
			change: func(objs *testdata.RolloutObjects, _ time.Time) {
				for _, rs := range objs.ReplicaSets {
					if rs.Name == previewReplicaSet {
						rs.Spec.Template.Spec.Containers[0].Image = "argoproj/rollouts-demo:blue"
					}
				}
			},
			rollout: "bluegreen-demo",
			printed: replaced(printedBlueGreen,
				"argoproj/rollouts-demo:blue (stable, active)\n                 argoproj/rollouts-demo:green (preview)\n", "argoproj/rollouts-demo:blue (active, preview, stable)\n"),
		},
		{
			// In the files the run has 4 successful and 4 failed measurements,
			// so the text would be the same with the two counts exchanged.
			name:    "an AnalysisRun with 5 successful and 4 failed measurements",
			objects: testdata.NewExperimentAnalysisRollout,
			change: func(objs *testdata.RolloutObjects, _ time.Time) {
				require.Equal(t, int32(4), objs.AnalysisRuns[0].Status.MetricResults[0].Successful)
				objs.AnalysisRuns[0].Status.MetricResults[0].Successful = 5
			},
			rollout: "rollout-experiment-analysis",
			printed: replaced(printedExperimentRollout, "✔ 4,✖ 4,? 1,⚠ 1", "✔ 5,✖ 4,? 1,⚠ 1"),
		},
		{
			// The Experiment of the files is Running. One that has no phase
			// yet has a blank for its icon and nothing for its status.
			name:    "an Experiment that has no phase yet: no icon and no status",
			objects: testdata.NewExperimentAnalysisRollout,
			change: func(objs *testdata.RolloutObjects, _ time.Time) {
				objs.Experiments[0].Status.Phase = ""
			},
			experiment: "rollout-experiment-analysis-6f646bf7b7-1-vcv27",
			printed: replaced(printedExperiment,
				"Status:          ◌ Running\n", "Status:\n",
				// The STATUS column keeps its width of nine: the ReplicaSets are Healthy.
				"Experiment  ◌ Running  7d", "Experiment  "+strings.Repeat(" ", 9)+"  7d"),
		},
		{
			name:    "an AnalysisRun whose ReplicaSet is gone: its revision is still there, with the run alone",
			objects: testdata.NewAbortedRollout,
			change: func(objs *testdata.RolloutObjects, _ time.Time) {
				objs.ReplicaSets = slices.DeleteFunc(objs.ReplicaSets, func(rs *appsv1.ReplicaSet) bool {
					return rs.Name == "rollout-background-analysis-db976bc44"
				})
			},
			rollout: "rollout-background-analysis",
			// printedAborted without the line of the ReplicaSet, and with a
			// STATUS column that is two narrower without "ScaledDown" in it.
			printed: `
Name:            rollout-background-analysis
Namespace:       default
Status:          ✖ Degraded
Message:         RolloutAborted: metric "web" assessed Failed due to failed (1) > failureLimit (0)
Strategy:        Canary
  Step:          0/2
  SetWeight:     0
  ActualWeight:  0
Images:          argoproj/rollouts-demo:blue (stable)
Replicas:
  Desired:       1
  Current:       1
  Updated:       0
  Ready:         1
  Available:     1

NAME                                                     KIND         STATUS      AGE  INFO
⟳ rollout-background-analysis                            Rollout      ✖ Degraded  7d
├──# revision:2
│  └──α rollout-background-analysis-db976bc44-2          AnalysisRun  ✖ Failed    7d   ✖ 1
└──# revision:1
   └──⧉ rollout-background-analysis-7d84d44bb8           ReplicaSet   ✔ Healthy   7d   stable
      └──□ rollout-background-analysis-7d84d44bb8-z5wps  Pod          ✔ Running   7d   ready:1/1
`,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
			// 0 is the order of the files; the others are orders an informer's
			// cache could as well give.
			for _, order := range []int64{0, -1, 1, 2, 3} {
				objs := row.objects()
				// Every object of testdata was created a week before it was
				// read. The clock of the test stands a minute and a half
				// after that week.
				now := objs.Rollouts[0].CreationTimestamp.Add(7*24*time.Hour + 90*time.Second)
				timeutil.SetNowTimeFunc(func() time.Time { return now })
				if row.change != nil {
					row.change(objs, now)
				}
				objs = reordered(objs, order)

				streams, _, out, errOut := genericclioptions.NewTestIOStreams()
				o := &GetOptions{NoColor: true, ArgoRolloutsOptions: options.ArgoRolloutsOptions{IOStreams: streams}}
				if row.experiment != "" {
					var experiment *v1alpha1.Experiment
					for _, candidate := range objs.Experiments {
						if candidate.Name == row.experiment {
							experiment = candidate
						}
					}
					require.NotNil(t, experiment)
					o.PrintExperiment(info.NewExperimentInfo(experiment, objs.ReplicaSets, objs.AnalysisRuns, objs.Pods))
				} else {
					var rollout *v1alpha1.Rollout
					for _, candidate := range objs.Rollouts {
						if candidate.Name == row.rollout {
							rollout = candidate
						}
					}
					require.NotNil(t, rollout)
					o.PrintRollout(info.NewRolloutInfo(rollout, objs.ReplicaSets, objs.Pods, objs.Experiments, objs.AnalysisRuns, nil))
				}

				assert.Equal(t, withoutLineEnds(strings.TrimPrefix(row.printed, "\n")), withoutLineEnds(out.String()), "order %d", order)
				assert.Empty(t, errOut.String())
			}
		})
	}
}
