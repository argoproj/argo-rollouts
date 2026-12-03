package rollout

// Tests of the numbers a pass over a canary Rollout works out for its
// traffic: the weight while an abort or a rollback gives the traffic back
// to the stable pods, the destinations an Experiment adds, the weights the
// status gets and the text of the event about them. The functions are
// called with plain values: none of the tests needs a clientset, a router
// or a cluster.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestWeightWhileTrafficGoesBackToStable: the weight of the canary while a
// Rollout with dynamicStableScale is aborted, or has been given the stable
// pod template again. The stable ReplicaSet was scaled down as the canary
// took traffic, so the traffic can only go back as fast as the stable pods
// come back.
func TestWeightWhileTrafficGoesBackToStable(t *testing.T) {
	fiftyThenPause := []v1alpha1.CanaryStep{setWeight(50), pauseStep}
	quarters := []v1alpha1.CanaryStep{setWeight(25), setWeight(50), setWeight(75)}
	noWeights := func(ro *v1alpha1.Rollout) { ro.Status.Canary.Weights = nil }
	without := func(what string) func(c *rolloutContext) {
		return func(c *rolloutContext) {
			switch what {
			case "dynamicStableScale":
				c.rollout.Spec.Strategy.Canary.DynamicStableScale = false
			case "stable ReplicaSet":
				c.stableRS = nil
			case "new ReplicaSet":
				c.newRS = nil
			case "replicas":
				c.rollout.Spec.Replicas = nil
			}
		}
	}

	tests := []struct {
		name     string
		replicas int
		steps    []v1alpha1.CanaryStep
		// stable and canary are the pods of the two ReplicaSets, and status
		// is the weight of the canary in the status.
		stable, canary pods
		status         int32
		// takenBack is a Rollout that has the stable pod template again, and
		// is not aborted; step is the step it is at. The others are aborted.
		takenBack bool
		step      int32
		change    func(ro *v1alpha1.Rollout)
		context   func(c *rolloutContext)
		want      int32
	}{
		// Aborted. The weight goes down the setWeight steps: to the highest
		// one that takes fewer pods than the canary has, or has to have
		// while stable lacks them.
		{
			name:     "aborted at 100, stable has 3 pods of 5 and the canary 4: the step of 50, which takes 3 canary pods",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, status: 100,
			want: 50,
		},
		{
			name:     "aborted at 100, stable has 2 pods of 5: the weight stays, stable has no room for the other 50 yet",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 2}, canary: pods{4, 4}, status: 100,
			want: 100,
		},
		{
			name:     "aborted at 20, stable has all its pods and the canary none: 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 5}, canary: pods{0, 0}, status: 20,
			want: 0,
		},
		{
			// Stable could not take 20 of the traffic now. The weight is not
			// raised for that.
			name:     "aborted and at 0 already, stable has lost a pod: it stays 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 4}, canary: pods{0, 0}, status: 0,
			want: 0,
		},
		{
			name:     "aborted at 100 without a setWeight step, stable has 1 pod of 5: 80, what stable cannot take",
			replicas: 5, steps: []v1alpha1.CanaryStep{pauseStep}, stable: pods{5, 1}, canary: pods{4, 4}, status: 100,
			want: 80,
		},
		{
			name:     "the same when the status has 60: not raised to 80",
			replicas: 5, steps: []v1alpha1.CanaryStep{pauseStep}, stable: pods{5, 1}, canary: pods{4, 4}, status: 60,
			want: 60,
		},
		{
			name:     "the same with maxTrafficWeight 1000 and 1000 in the status: 800",
			replicas: 5, steps: []v1alpha1.CanaryStep{pauseStep}, stable: pods{5, 1}, canary: pods{4, 4}, status: 1000,
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
			},
			want: 800,
		},
		{
			// 500 of 1000 take 3 canary pods of 5, and the canary has 4.
			name:     "maxTrafficWeight 1000, aborted at 1000 with the step setWeight: 500, stable has 3 pods of 5: 500",
			replicas: 5, steps: []v1alpha1.CanaryStep{setWeight(500), pauseStep}, stable: pods{5, 3}, canary: pods{4, 4}, status: 1000,
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
			},
			want: 500,
		},
		{
			name:     "aborted at 30 without a setWeight step, stable has more pods than the Rollout asks for: 0, not less",
			replicas: 5, steps: []v1alpha1.CanaryStep{pauseStep}, stable: pods{6, 6}, canary: pods{0, 0}, status: 30,
			want: 0,
		},

		// The steps 25, 50 and 75 of a Rollout of 10 replicas, aborted at 75.
		{
			name:     "at 75, stable has 3 pods and the canary 8: 75 until stable has the pods for the other 50",
			replicas: 10, steps: quarters, stable: pods{10, 3}, canary: pods{8, 8}, status: 75,
			want: 75,
		},
		{
			name:     "at 75, stable has 5 pods and the canary 8: 50",
			replicas: 10, steps: quarters, stable: pods{10, 5}, canary: pods{8, 8}, status: 75,
			want: 50,
		},
		{
			name:     "at 50, stable has 5 pods and the canary 5: 50 until stable has the pods for the other 75",
			replicas: 10, steps: quarters, stable: pods{10, 5}, canary: pods{5, 5}, status: 50,
			want: 50,
		},
		{
			name:     "at 50, stable has 8 pods and the canary 5: 25",
			replicas: 10, steps: quarters, stable: pods{10, 8}, canary: pods{5, 5}, status: 50,
			want: 25,
		},
		{
			name:     "at 25, stable has all its pods and the canary still 5: 25 for as long as the canary has more pods than 25 takes",
			replicas: 10, steps: quarters, stable: pods{10, 10}, canary: pods{5, 5}, status: 25,
			want: 25,
		},
		{
			name:     "at 25, stable has all its pods and the canary 3: 0",
			replicas: 10, steps: quarters, stable: pods{10, 10}, canary: pods{3, 3}, status: 25,
			want: 0,
		},
		{
			// With a delay the canary keeps its pods until the delay is over,
			// and the delay starts when stable has all its pods.
			name:     "the same canary of 5 with abortScaleDownDelaySeconds: its pods do not hold the weight, 0",
			replicas: 10, steps: quarters, stable: pods{10, 10}, canary: pods{5, 5}, status: 25,
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.AbortScaleDownDelaySeconds = ptr.To[int32](30)
			},
			want: 0,
		},

		// Aborted, and the status has no weights: the larger of the step
		// weight and of what stable cannot take.
		{
			name:     "no weights in the status, stable has 3 pods of 5: the step of 50",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, change: noWeights,
			want: 50,
		},
		{
			name:     "no weights in the status, stable has 1 pod of 5: 80",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 1}, canary: pods{4, 4}, change: noWeights,
			want: 80,
		},

		// Not aborted: the stable pod template was put back. The weight is
		// that of the step the Rollout is at, and never more than the status
		// has.
		{
			name:     "taken back at the pause after setWeight: 90, the status has 10, stable has 1 pod of 10: 10",
			replicas: 10, steps: []v1alpha1.CanaryStep{setWeight(90), pauseStep}, stable: pods{1, 1}, canary: pods{9, 9}, status: 10, takenBack: true, step: 1,
			want: 10,
		},
		{
			name:     "taken back at the pause after setWeight: 60, the status has 70, stable has 1 pod of 10: 70, stable has no room for the other 40 yet",
			replicas: 10, steps: []v1alpha1.CanaryStep{setWeight(60), pauseStep}, stable: pods{1, 1}, canary: pods{9, 9}, status: 70, takenBack: true, step: 1,
			want: 70,
		},
		{
			name:     "the same when stable has 4 pods: 60",
			replicas: 10, steps: []v1alpha1.CanaryStep{setWeight(60), pauseStep}, stable: pods{4, 4}, canary: pods{9, 9}, status: 70, takenBack: true, step: 1,
			want: 60,
		},
		{
			name:     "taken back at a pause before any setWeight step, the status has 30, stable has 9 pods of 10: 10, what stable cannot take",
			replicas: 10, steps: []v1alpha1.CanaryStep{pauseStep, setWeight(60)}, stable: pods{9, 9}, canary: pods{3, 3}, status: 30, takenBack: true,
			want: 10,
		},
		{
			name:     "the same when stable has 5 pods: 30, no more than the status has",
			replicas: 10, steps: []v1alpha1.CanaryStep{pauseStep, setWeight(60)}, stable: pods{5, 5}, canary: pods{3, 3}, status: 30, takenBack: true,
			want: 30,
		},

		// Where there is nothing to work out, the traffic goes back at once.
		{
			name:     "without dynamicStableScale: 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, status: 100, context: without("dynamicStableScale"),
			want: 0,
		},
		{
			name:     "no stable ReplicaSet: 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, status: 100, context: without("stable ReplicaSet"),
			want: 0,
		},
		{
			name:     "no new ReplicaSet: 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, status: 100, context: without("new ReplicaSet"),
			want: 0,
		},
		{
			name:     "a Rollout that does not say how many replicas: 0",
			replicas: 5, steps: fiftyThenPause, stable: pods{5, 3}, canary: pods{4, 4}, status: 100, context: without("replicas"),
			want: 0,
		},
		{
			name:     "replicas: 0: 0, and nothing is divided by it",
			replicas: 0, steps: fiftyThenPause, stable: pods{0, 0}, canary: pods{0, 0}, status: 100,
			want: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := routedCanaryAt(tc.replicas, tc.steps, tc.step, tc.stable, tc.canary).weights(tc.status, 2).with(dynamicStableScale)
			if tc.status > 100 {
				// The stable weight is of no interest here.
				v.ro.Status.Canary.Weights.Stable.Weight = 0
			}
			newRS := v.sets[1]
			if tc.takenBack {
				v.backToStable()
				newRS = v.sets[0]
			} else {
				v.with(aborted)
			}
			if tc.change != nil {
				v.with(tc.change)
			}
			c, _ := canaryLogicContext(v.ro, newRS, v.sets[0])
			if tc.context != nil {
				tc.context(c)
			}
			assert.Equal(t, tc.want, c.calculateDesiredWeightOnAbortOrStableRollback())
		})
	}
}

// TestDestinationsOfAnExperiment: the destinations of traffic that the
// Experiment of an experiment step adds to the canary and the stable one:
// one for each of its templates that the step gives a weight, for as long
// as the Experiment runs.
func TestDestinationsOfAnExperiment(t *testing.T) {
	experiment := v1alpha1.CanaryStep{Experiment: &v1alpha1.RolloutExperimentStep{
		Templates: []v1alpha1.RolloutExperimentTemplate{
			{Name: "five", SpecRef: v1alpha1.CanarySpecRef, Weight: ptr.To[int32](5)},
			{Name: "unweighted", SpecRef: v1alpha1.StableSpecRef},
			{Name: "seven", SpecRef: v1alpha1.StableSpecRef, Weight: ptr.To[int32](7)},
			{Name: "zero", SpecRef: v1alpha1.StableSpecRef, Weight: ptr.To[int32](0)},
		},
	}}
	// The statuses are in another order than the templates of the step, and
	// one is of a template the step does not have.
	statuses := []v1alpha1.TemplateStatus{
		{Name: "seven", ServiceName: "seven-service", PodTemplateHash: "hash-of-seven"},
		{Name: "unweighted", ServiceName: "unweighted-service", PodTemplateHash: "hash-of-unweighted"},
		{Name: "another", ServiceName: "five", PodTemplateHash: "hash-of-another"},
		{Name: "zero", ServiceName: "zero-service", PodTemplateHash: "hash-of-zero"},
		{Name: "five", ServiceName: "five-service", PodTemplateHash: "hash-of-five"},
	}
	all := []v1alpha1.WeightDestination{
		{ServiceName: "seven-service", PodTemplateHash: "hash-of-seven", Weight: 7},
		{ServiceName: "zero-service", PodTemplateHash: "hash-of-zero", Weight: 0},
		{ServiceName: "five-service", PodTemplateHash: "hash-of-five", Weight: 5},
	}
	none := []v1alpha1.WeightDestination{}
	in := func(phase v1alpha1.AnalysisPhase) *v1alpha1.Experiment {
		return &v1alpha1.Experiment{Status: v1alpha1.ExperimentStatus{Phase: phase, TemplateStatuses: statuses}}
	}

	tests := []struct {
		name       string
		steps      []v1alpha1.CanaryStep
		step       int32
		experiment *v1alpha1.Experiment
		want       []v1alpha1.WeightDestination
	}{
		{
			name:  "at the experiment step, the Experiment runs: its templates that have a weight, in the order of its status, with the Service and the hash of the status",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 1, experiment: in(v1alpha1.AnalysisPhaseRunning),
			want: all,
		},
		{
			// What the code does. A Rollout stays at an experiment step until
			// its Experiment has ended, so this is a Rollout that someone
			// promoted past the step while the Experiment ran.
			name:  "at a pause after the experiment step, the Experiment still runs: the same",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment, pauseStep}, step: 2, experiment: in(v1alpha1.AnalysisPhaseRunning),
			want: all,
		},
		{
			name:  "the Experiment is Pending: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 1, experiment: in(v1alpha1.AnalysisPhasePending),
			want: none,
		},
		{
			name:  "the Experiment has no phase yet: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 1, experiment: in(""),
			want: none,
		},
		{
			name:  "the Experiment was Successful: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 1, experiment: in(v1alpha1.AnalysisPhaseSuccessful),
			want: none,
		},
		{
			name:  "no Experiment: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 1,
			want: none,
		},
		{
			name:  "at a step before the experiment step: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 0, experiment: in(v1alpha1.AnalysisPhaseRunning),
			want: none,
		},
		{
			name:  "all steps done: none",
			steps: []v1alpha1.CanaryStep{setWeight(10), experiment}, step: 2, experiment: in(v1alpha1.AnalysisPhaseRunning),
			want: none,
		},
		{
			name:  "no experiment step: none",
			steps: tenThenPause, step: 1, experiment: in(v1alpha1.AnalysisPhaseRunning),
			want: none,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := routedCanaryAt(10, tc.steps, tc.step, pods{10, 10}, pods{1, 1})
			c, _ := canaryLogicContext(v.ro, v.sets[1], v.sets[0])
			c.currentEx = tc.experiment
			assert.Equal(t, tc.want, c.calculateWeightDestinationsFromExperiment())
		})
	}
}

// TestWeightsOfTheStatus: status.canary.weights for a weight of the canary,
// the two hashes and the destinations of an Experiment, and whether that is
// something else than the status has.
func TestWeightsOfTheStatus(t *testing.T) {
	of := func(w int32, service, hash string) v1alpha1.WeightDestination {
		return v1alpha1.WeightDestination{Weight: w, ServiceName: service, PodTemplateHash: hash}
	}
	five := of(5, "five-service", "hash-of-five")
	seven := of(7, "seven-service", "hash-of-seven")
	tenToNinety := &v1alpha1.TrafficWeights{Canary: of(10, "canary", "new"), Stable: of(90, "stable", "old")}
	withFive := &v1alpha1.TrafficWeights{Canary: of(10, "canary", "new"), Stable: of(85, "stable", "old"), Additional: []v1alpha1.WeightDestination{five}}

	tests := []struct {
		name string
		// before is what the status has.
		before *v1alpha1.TrafficWeights
		change func(ro *v1alpha1.Rollout)
		// The weight of the canary; the hashes are "new" and "old".
		weight   int32
		more     []v1alpha1.WeightDestination
		modified bool
		want     v1alpha1.TrafficWeights
	}{
		{
			name:   "a status without weights: the canary gets the weight, the stable one the rest, each with its Service and its hash",
			weight: 10, modified: true,
			want: *tenToNinety,
		},
		{
			name:   "the weights the status has",
			before: tenToNinety, weight: 10,
			want: *tenToNinety,
		},
		{
			// The answer of a router about the weights in the status is not
			// part of the comparison, and the new weights have none.
			name: "the weights the status has, where they are verified",
			before: &v1alpha1.TrafficWeights{
				Canary: tenToNinety.Canary, Stable: tenToNinety.Stable, Verified: ptr.To(true),
			},
			weight: 10,
			want:   *tenToNinety,
		},
		{
			name:   "another weight",
			before: tenToNinety, weight: 25, modified: true,
			want: v1alpha1.TrafficWeights{Canary: of(25, "canary", "new"), Stable: of(75, "stable", "old")},
		},
		{
			name:   "0",
			before: tenToNinety, weight: 0, modified: true,
			want: v1alpha1.TrafficWeights{Canary: of(0, "canary", "new"), Stable: of(100, "stable", "old")},
		},
		{
			name:   "another canary hash in the status",
			before: &v1alpha1.TrafficWeights{Canary: of(10, "canary", "before"), Stable: tenToNinety.Stable}, weight: 10, modified: true,
			want: *tenToNinety,
		},
		{
			name:   "another stable hash in the status",
			before: &v1alpha1.TrafficWeights{Canary: tenToNinety.Canary, Stable: of(90, "stable", "before")}, weight: 10, modified: true,
			want: *tenToNinety,
		},
		{
			name:   "the Rollout names another canary Service than the status",
			before: tenToNinety, weight: 10, modified: true,
			change: func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.CanaryService = "other" },
			want:   v1alpha1.TrafficWeights{Canary: of(10, "other", "new"), Stable: tenToNinety.Stable},
		},
		{
			name:   "the Rollout names another stable Service than the status",
			before: tenToNinety, weight: 10, modified: true,
			change: func(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.StableService = "other" },
			want:   v1alpha1.TrafficWeights{Canary: tenToNinety.Canary, Stable: of(90, "other", "old")},
		},
		{
			name:   "an Experiment's destination: it is listed, and its weight comes off the stable one",
			before: tenToNinety, weight: 10, more: []v1alpha1.WeightDestination{five}, modified: true,
			want: *withFive,
		},
		{
			name:   "the same destination as the status has",
			before: withFive, weight: 10, more: []v1alpha1.WeightDestination{five},
			want: *withFive,
		},
		{
			name: "the destination of the status with another hash",
			before: &v1alpha1.TrafficWeights{
				Canary: withFive.Canary, Stable: withFive.Stable, Additional: []v1alpha1.WeightDestination{of(5, "five-service", "before")},
			},
			weight: 10, more: []v1alpha1.WeightDestination{five}, modified: true,
			want: *withFive,
		},
		{
			name:   "two destinations, in the order given",
			before: withFive, weight: 10, more: []v1alpha1.WeightDestination{seven, five}, modified: true,
			want: v1alpha1.TrafficWeights{Canary: of(10, "canary", "new"), Stable: of(78, "stable", "old"), Additional: []v1alpha1.WeightDestination{seven, five}},
		},
		{
			name:   "the destination of the status is gone",
			before: withFive, weight: 10, modified: true,
			want: *tenToNinety,
		},
		{
			name:   "maxTrafficWeight 1000: the stable one gets the rest of 1000",
			weight: 200, more: []v1alpha1.WeightDestination{five}, modified: true,
			change: func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
			},
			want: v1alpha1.TrafficWeights{Canary: of(200, "canary", "new"), Stable: of(795, "stable", "old"), Additional: []v1alpha1.WeightDestination{five}},
		},
		{
			// What the code does. Nothing keeps a step weight and the weights
			// of an Experiment's templates from adding up to more than there
			// is, and the status then has a negative weight for the stable
			// pods.
			name:   "a canary at 98 and an Experiment's destination of 5: the stable one is at -3",
			weight: 98, more: []v1alpha1.WeightDestination{five}, modified: true,
			want: v1alpha1.TrafficWeights{Canary: of(98, "canary", "new"), Stable: of(-3, "stable", "old"), Additional: []v1alpha1.WeightDestination{five}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
			v.ro.Status.Canary.Weights = tc.before.DeepCopy()
			if tc.change != nil {
				v.with(tc.change)
			}
			modified, weights := calculateWeightStatus(v.ro, "new", "old", tc.weight, tc.more...)
			assert.Equal(t, tc.modified, modified)
			assert.Equal(t, &tc.want, weights)
			// The weights of the Rollout are left as they were.
			assert.Equal(t, tc.before, v.ro.Status.Canary.Weights)
		})
	}
}

// TestTrafficWeightUpdatedMessage: the text of the event a pass records when
// the weights it leaves in the status are not the ones it found.
func TestTrafficWeightUpdatedMessage(t *testing.T) {
	weights := func(canary int32, more ...v1alpha1.WeightDestination) *v1alpha1.TrafficWeights {
		return &v1alpha1.TrafficWeights{
			Canary:     v1alpha1.WeightDestination{Weight: canary, ServiceName: "canary", PodTemplateHash: "new"},
			Stable:     v1alpha1.WeightDestination{Weight: 100 - canary, ServiceName: "stable", PodTemplateHash: "old"},
			Additional: more,
		}
	}
	five := v1alpha1.WeightDestination{Weight: 5, ServiceName: "five-service", PodTemplateHash: "hash-of-five"}
	seven := v1alpha1.WeightDestination{Weight: 7, ServiceName: "seven-service", PodTemplateHash: "hash-of-seven"}
	otherHash := weights(10)
	otherHash.Canary.PodTemplateHash = "newer"

	tests := []struct {
		name        string
		before, now *v1alpha1.TrafficWeights
		want        string
	}{
		{name: "the first weights of a status", now: weights(10), want: "Traffic weight updated to 10"},
		{
			// What the code does. The destinations of an Experiment are not
			// mentioned with the first weights.
			name: "the first weights, with a destination of an Experiment", now: weights(10, five), want: "Traffic weight updated to 10",
		},
		{name: "another weight", before: weights(10), now: weights(25), want: "Traffic weight updated from 10 to 25"},
		{
			name:   "a destination of an Experiment comes",
			before: weights(10), now: weights(10, five), want: "Traffic weight updated additional: [{5 five-service hash-of-five}]",
		},
		{
			name:   "another weight, and another destination",
			before: weights(10, five), now: weights(25, seven), want: "Traffic weight updated from 10 to 25, additional: [{7 seven-service hash-of-seven}]",
		},
		{
			name:   "another weight, and the destination it had",
			before: weights(10, five), now: weights(25, five), want: "Traffic weight updated from 10 to 25",
		},
		{
			name:   "the destination goes",
			before: weights(10, five), now: weights(10), want: "Traffic weight updated additional: []",
		},
		{
			// What the code does. When nothing but a hash or the name of a
			// Service is new, the text ends after "updated", with a blank.
			name: "another hash and the same weight", before: weights(10), now: otherHash, want: "Traffic weight updated ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, trafficWeightUpdatedMessage(tc.before, tc.now))
		})
	}
}
