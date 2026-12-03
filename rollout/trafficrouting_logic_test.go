package rollout

// Tests of what a pass over a canary Rollout asks of its traffic routers:
// which calls, in which order and with which arguments, what the pass notes
// in the status, which events it records and when it asks to be looked at
// again. The pass runs on a context that is put together the way the
// controller does it. The routers are stand-ins that write down what they
// are asked and answer what the row says, and nothing is written anywhere:
// none of the tests needs a clientset or a cluster. What each router does
// with what it is asked is tested with that router, and what the traffic of
// a Rollout goes through on a cluster in test/e2e.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
)

// routerAnswers is what a recordingRouter answers: the error of a call, by
// the name of the call, and what it says when it is asked whether a weight
// is in effect.
type routerAnswers struct {
	fail      map[string]error
	verified  *bool
	verifyErr error
}

// recordingRouter is a traffic router that does nothing but write down what
// a pass asks of it, in the words of the tests, and answer what the test
// tells it to.
type recordingRouter struct {
	routerAnswers
	// name is written before each call. It is empty when the pass has one
	// router.
	name string
	// hashes has the names the test uses for the pod template hashes.
	hashes map[string]string
	calls  *[]string
}

func (r *recordingRouter) note(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	*r.calls = append(*r.calls, r.name+call)
	return r.fail[call[:strings.Index(call, "(")]]
}

// and writes the destinations besides the canary and the stable one:
// ", service/hash: weight" for each.
func (r *recordingRouter) and(more []v1alpha1.WeightDestination) string {
	text := ""
	for _, dest := range more {
		text += ", " + destinationSaying(dest, r.hashes)
	}
	return text
}

func (r *recordingRouter) UpdateHash(canaryHash, stableHash string, more ...v1alpha1.WeightDestination) error {
	return r.note("UpdateHash(canary %s, stable %s%s)", hashName(canaryHash, r.hashes), hashName(stableHash, r.hashes), r.and(more))
}

func (r *recordingRouter) SetWeight(weight int32, more ...v1alpha1.WeightDestination) error {
	return r.note("SetWeight(%d%s)", weight, r.and(more))
}

func (r *recordingRouter) SetHeaderRoute(route *v1alpha1.SetHeaderRoute) error {
	return r.note("SetHeaderRoute(%s)", asJSON(route))
}

func (r *recordingRouter) SetMirrorRoute(route *v1alpha1.SetMirrorRoute) error {
	return r.note("SetMirrorRoute(%s)", asJSON(route))
}

func (r *recordingRouter) VerifyWeight(weight int32, more ...v1alpha1.WeightDestination) (*bool, error) {
	_ = r.note("VerifyWeight(%d%s)", weight, r.and(more))
	return r.verified, r.verifyErr
}

func (r *recordingRouter) RemoveManagedRoutes() error {
	return r.note("RemoveManagedRoutes()")
}

func (r *recordingRouter) Type() string { return "recording" }

func asJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// hashName is the name the test has for a pod template hash, "none" for no
// hash, and the hash itself when the test has no name for it.
func hashName(hash string, names map[string]string) string {
	if hash == "" {
		return "none"
	}
	if name, ok := names[hash]; ok {
		return name
	}
	return hash
}

// destinationSaying is a destination of traffic with all it has:
// "service/hash: weight".
func destinationSaying(dest v1alpha1.WeightDestination, names map[string]string) string {
	return fmt.Sprintf("%s/%s: %d", dest.ServiceName, hashName(dest.PodTemplateHash, names), dest.Weight)
}

// weightsSaying is all that status.canary.weights has: "canary/v2: 10,
// stable/v1: 90, verified: not said" for a canary Service "canary" that gets
// 10 for the pods of revision 2, and "none" when the status has no weights.
func weightsSaying(weights *v1alpha1.TrafficWeights, names map[string]string) string {
	if weights == nil {
		return "none"
	}
	text := destinationSaying(weights.Canary, names) + ", " + destinationSaying(weights.Stable, names)
	for _, dest := range weights.Additional {
		text += ", " + destinationSaying(dest, names)
	}
	verified := "not said"
	if weights.Verified != nil {
		verified = fmt.Sprint(*weights.Verified)
	}
	return text + ", verified: " + verified
}

// pods is the size of a ReplicaSet: the pods it is to have and those that
// are available.
type pods struct{ wanted, available int }

// routedVersions is a canary Rollout "foo" with traffic routing and the
// Services "canary" and "stable", and one ReplicaSet for each revision it
// has had. The first revision is the stable one, and the Rollout is at the
// last. The tests call the revisions v1, v2 and v3.
type routedVersions struct {
	ro *v1alpha1.Rollout
	// revisions[0] is the Rollout as it was at revision 1, and sets[0] the
	// ReplicaSet of that revision.
	revisions []*v1alpha1.Rollout
	sets      []*appsv1.ReplicaSet
}

func routedCanaryAt(replicas int, steps []v1alpha1.CanaryStep, step int32, sets ...pods) *routedVersions {
	ro := newCanaryRollout("foo", replicas, nil, steps, ptr.To(step), intstr.FromInt(1), intstr.FromInt(0))
	ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
	ro.Spec.Strategy.Canary.CanaryService = "canary"
	ro.Spec.Strategy.Canary.StableService = "stable"
	v := &routedVersions{}
	for i, size := range sets {
		if i > 0 {
			ro = bumpVersion(ro)
		}
		v.revisions = append(v.revisions, ro)
		v.sets = append(v.sets, newReplicaSetWithStatus(ro, size.wanted, size.available))
	}
	v.ro = ro.DeepCopy()
	v.ro.Status.StableRS = v.hash(1)
	return v
}

// hash is the pod template hash of a revision.
func (v *routedVersions) hash(revision int) string {
	return v.sets[revision-1].Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
}

func (v *routedVersions) names() map[string]string {
	names := map[string]string{}
	for i := range v.sets {
		names[v.hash(i+1)] = fmt.Sprintf("v%d", i+1)
	}
	return names
}

// weights puts weights into the status as a pass leaves them: that much for
// the pods of the given revision behind the canary Service, the rest for
// those of revision 1 behind the stable one.
func (v *routedVersions) weights(canary int32, revision int) *routedVersions {
	v.ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{
		Canary: v1alpha1.WeightDestination{Weight: canary, ServiceName: "canary", PodTemplateHash: v.hash(revision)},
		Stable: v1alpha1.WeightDestination{Weight: 100 - canary, ServiceName: "stable", PodTemplateHash: v.hash(1)},
	}
	return v
}

// backToStable gives the Rollout the pod template of revision 1 again, as
// someone does who takes an update back.
func (v *routedVersions) backToStable() *routedVersions {
	v.ro.Spec.Template = *v.revisions[0].Spec.Template.DeepCopy()
	v.ro.Status.CurrentPodHash = v.hash(1)
	return v
}

func (v *routedVersions) with(change func(ro *v1alpha1.Rollout)) *routedVersions {
	change(v.ro)
	return v
}

// service is a Service of the Rollout that selects the pods of a revision.
func (v *routedVersions) service(name string, revision int) *corev1.Service {
	return newService(name, 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: v.hash(revision)}, v.ro)
}

func setWeight(weight int32) v1alpha1.CanaryStep {
	return v1alpha1.CanaryStep{SetWeight: ptr.To(weight)}
}

var (
	pauseStep = v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}}
	// tenThenPause are the steps of most rows: 10 for the canary, and a
	// pause.
	tenThenPause = []v1alpha1.CanaryStep{setWeight(10), pauseStep}
)

func aborted(ro *v1alpha1.Rollout)            { ro.Status.Abort = true }
func dynamicStableScale(ro *v1alpha1.Rollout) { ro.Spec.Strategy.Canary.DynamicStableScale = true }
func promoteFull(ro *v1alpha1.Rollout)        { ro.Status.PromoteFull = true }

// TestWhatAPassAsksOfItsTrafficRouter: the traffic stage of the canary
// pipeline, for one state of a Rollout and its ReplicaSets per row, with a
// router that answers what the row says. In the calls, the weights and the
// events, v1 is the stable revision.
func TestWhatAPassAsksOfItsTrafficRouter(t *testing.T) {
	headerRoute := v1alpha1.CanaryStep{SetHeaderRoute: &v1alpha1.SetHeaderRoute{
		Name:  "test-header",
		Match: []v1alpha1.HeaderRoutingMatch{{HeaderName: "test", HeaderValue: &v1alpha1.StringMatch{Prefix: "test"}}},
	}}
	mirrorRoute := v1alpha1.CanaryStep{SetMirrorRoute: &v1alpha1.SetMirrorRoute{
		Name:       "test-mirror",
		Percentage: ptr.To[int32](35),
		Match:      []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: "GET"}}},
	}}
	const (
		header       = `SetHeaderRoute({"name":"test-header","match":[{"headerName":"test","headerValue":{"prefix":"test"}}]})`
		mirror       = `SetMirrorRoute({"name":"test-mirror","match":[{"method":{"exact":"GET"}}],"percentage":35})`
		removeRoutes = "RemoveManagedRoutes()"
		newHash      = "UpdateHash(canary v2, stable v1)"
	)
	refused := errors.New("connection refused")
	fails := func(call string) []routerAnswers {
		return []routerAnswers{{fail: map[string]error{call: refused}}}
	}
	again := []enqueued{{rollout: "foo", after: 10 * time.Second}}

	// atTen is a Rollout of 10 replicas at revision 2 that has reached its
	// step setWeight: 10 and has the one pod that takes.
	atTen := func() *routedVersions {
		return routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
	}
	// allStepsDone is the same Rollout after its last step, with every pod
	// of the new revision.
	allStepsDone := func() *routedVersions {
		return routedCanaryAt(10, tenThenPause, 2, pods{10, 10}, pods{10, 10})
	}
	maxWeight1000 := func(ro *v1alpha1.Rollout) {
		ro.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight = ptr.To[int32](1000)
	}
	// atExperiment is a Rollout of 10 replicas at revision 2 that is at an
	// experiment step after a setWeight step, with those pods of the new
	// ReplicaSet. The Experiment of the step has two templates, of which the
	// first is to have 5 of the traffic.
	atExperiment := func(weight int32, canary pods) func() *routedVersions {
		return func() *routedVersions {
			steps := []v1alpha1.CanaryStep{setWeight(weight), {Experiment: &v1alpha1.RolloutExperimentStep{
				Templates: []v1alpha1.RolloutExperimentTemplate{
					{Name: "weighted", SpecRef: v1alpha1.CanarySpecRef, Replicas: ptr.To[int32](1), Weight: ptr.To[int32](5)},
					{Name: "unweighted", SpecRef: v1alpha1.StableSpecRef, Replicas: ptr.To[int32](1)},
				},
			}}}
			return routedCanaryAt(10, steps, 1, pods{10, 10}, canary)
		}
	}
	experimentIn := func(phase v1alpha1.AnalysisPhase) *v1alpha1.Experiment {
		return &v1alpha1.Experiment{Status: v1alpha1.ExperimentStatus{
			Phase: phase,
			TemplateStatuses: []v1alpha1.TemplateStatus{
				{Name: "weighted", ServiceName: "weighted-service", PodTemplateHash: "abc"},
				{Name: "unweighted", ServiceName: "unweighted-service", PodTemplateHash: "def"},
			},
		}}
	}
	// atRoute is a Rollout of 1 replica at revision 2 that is at the given
	// step, after a step that gave it its one canary pod.
	atRoute := func(step v1alpha1.CanaryStep) func() *routedVersions {
		return func() *routedVersions {
			steps := []v1alpha1.CanaryStep{{SetCanaryScale: &v1alpha1.SetCanaryScale{Replicas: ptr.To[int32](1)}}, step, pauseStep}
			return routedCanaryAt(1, steps, 1, pods{1, 1}, pods{1, 1}).weights(0, 2)
		}
	}
	// promoted is a Rollout of 10 replicas that has one revision and is at
	// the given step.
	promoted := func(steps []v1alpha1.CanaryStep, step int32) func() *routedVersions {
		return func() *routedVersions {
			return routedCanaryAt(10, steps, step, pods{10, 10})
		}
	}
	// thirdVersion is a Rollout of 10 replicas whose update to revision 2,
	// which had 5 of the traffic, was replaced by one to revision 3 that has
	// no pod yet.
	thirdVersion := func() *routedVersions {
		steps := []v1alpha1.CanaryStep{setWeight(5), pauseStep, setWeight(50), pauseStep}
		return routedCanaryAt(10, steps, 0, pods{10, 10}, pods{1, 1}, pods{0, 0}).weights(5, 2)
	}
	// abortedCanary is an aborted Rollout of 5 replicas at revision 2 that is
	// at its last step, with those pods of the stable and of the new
	// ReplicaSet and that weight for the new one in the status.
	abortedCanary := func(steps []v1alpha1.CanaryStep, stable, canary pods, weight int32, more ...func(*v1alpha1.Rollout)) func() *routedVersions {
		return func() *routedVersions {
			v := routedCanaryAt(5, steps, int32(len(steps)-1), stable, canary).weights(weight, 2).with(aborted)
			for _, change := range more {
				v.with(change)
			}
			return v
		}
	}
	fiftyThenPause := []v1alpha1.CanaryStep{setWeight(50), pauseStep}
	// takenBack is a Rollout of 10 replicas with dynamicStableScale whose
	// update to revision 2 had 10 of the traffic when the pod template of
	// revision 1 was put back.
	takenBack := func(stepWeight int32, stable pods) func() *routedVersions {
		return func() *routedVersions {
			steps := []v1alpha1.CanaryStep{setWeight(stepWeight), pauseStep}
			return routedCanaryAt(10, steps, 1, stable, pods{9, 9}).weights(10, 2).with(dynamicStableScale).backToStable()
		}
	}
	// fullPromotion is a Rollout of 10 replicas at revision 2 that someone
	// promoted in full at setWeight: 25, when the canary had 5 of the
	// traffic, with those pods of the stable and of the new ReplicaSet.
	fullPromotion := func(stable, canary pods, more ...func(*v1alpha1.Rollout)) func() *routedVersions {
		return func() *routedVersions {
			v := routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(5), setWeight(25)}, 1, stable, canary).weights(5, 2).with(promoteFull)
			for _, change := range more {
				v.with(change)
			}
			return v
		}
	}
	noWeights := func(ro *v1alpha1.Rollout) { ro.Status.Canary.Weights = nil }

	tests := []struct {
		name  string
		given func() *routedVersions
		// canaryService is the revision the canary Service selects; 0 for a
		// namespace without that Service.
		canaryService int
		experiment    *v1alpha1.Experiment
		// routers are the answers of each router of the Rollout; one router
		// that answers nil to everything when there is none.
		routers []routerAnswers
		// noRouter is a Rollout that gets no router, and buildErr one whose
		// routers cannot be built.
		noRouter bool
		buildErr error

		calls   []string
		err     string
		weights string
		events  []string
		again   []enqueued
	}{
		// The weight at a step.
		{
			name:  "a setWeight step that is reached and has its pod: the weight of the step",
			given: atTen,
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			name: "the pause after it: the weight of the last setWeight step",
			given: func() *routedVersions {
				return routedCanaryAt(10, tenThenPause, 1, pods{10, 10}, pods{1, 1}).weights(10, 2)
			},
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			name:  "all steps done: all of the traffic",
			given: allStepsDone,
			calls: []string{newHash, "SetWeight(100)", "VerifyWeight(100)"}, weights: "canary/v2: 100, stable/v1: 0, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 100"},
		},
		{
			name: "a setWeight step whose pods the canary does not have yet: the weight of the setWeight step before it",
			given: func() *routedVersions {
				return routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(10), pauseStep, setWeight(20)}, 2, pods{10, 10}, pods{1, 1}).weights(10, 2)
			},
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			name: "the first setWeight step, and the canary does not have its pods yet: 0",
			given: func() *routedVersions {
				return routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(20), pauseStep}, 0, pods{10, 10}, pods{1, 1})
			},
			calls: []string{newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},
		{
			name: "a Rollout without steps: 0 for as long as it is not promoted",
			given: func() *routedVersions {
				return routedCanaryAt(10, nil, 0, pods{10, 10}, pods{10, 10})
			},
			calls: []string{newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},
		{
			name: "maxTrafficWeight 1000, at setWeight: 200 with the 2 pods that takes",
			given: func() *routedVersions {
				return routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(200), pauseStep}, 0, pods{10, 10}, pods{2, 2}).with(maxWeight1000)
			},
			calls: []string{newHash, "SetWeight(200)", "VerifyWeight(200)"}, weights: "canary/v2: 200, stable/v1: 800, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 200"},
		},
		{
			// The 800 that are not for the canary take 8 stable pods.
			name: "maxTrafficWeight 1000, at setWeight: 200, and stable has 7 pods of 10: nothing is asked",
			given: func() *routedVersions {
				return routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(200), pauseStep}, 0, pods{10, 7}, pods{2, 2}).with(maxWeight1000)
			},
			weights: "none",
		},
		{
			name:  "maxTrafficWeight 1000, all steps done: 1000",
			given: func() *routedVersions { return allStepsDone().with(maxWeight1000) },
			calls: []string{newHash, "SetWeight(1000)", "VerifyWeight(1000)"}, weights: "canary/v2: 1000, stable/v1: 0, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 1000"},
		},

		// An experiment step.
		{
			name:  "an experiment step whose Experiment runs: its template with a weight is a destination as well, in every call",
			given: atExperiment(10, pods{1, 1}), experiment: experimentIn(v1alpha1.AnalysisPhaseRunning),
			calls: []string{
				"UpdateHash(canary v2, stable v1, weighted-service/abc: 5)",
				"SetWeight(10, weighted-service/abc: 5)",
				"VerifyWeight(10, weighted-service/abc: 5)",
			},
			weights: "canary/v2: 10, stable/v1: 85, weighted-service/abc: 5, verified: not said",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			name:  "an experiment step whose Experiment is Pending: no other destination",
			given: atExperiment(10, pods{1, 1}), experiment: experimentIn(v1alpha1.AnalysisPhasePending),
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			name:  "an experiment step and no Experiment yet: no other destination",
			given: atExperiment(10, pods{1, 1}),
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			// The canary is to have 2 pods for its 20, and has 1.
			name:  "an experiment step while the canary lacks a pod: the weight of the last setWeight step, and the template all the same",
			given: atExperiment(20, pods{2, 1}), experiment: experimentIn(v1alpha1.AnalysisPhaseRunning),
			calls: []string{
				"UpdateHash(canary v2, stable v1, weighted-service/abc: 5)",
				"SetWeight(20, weighted-service/abc: 5)",
				"VerifyWeight(20, weighted-service/abc: 5)",
			},
			weights: "canary/v2: 20, stable/v1: 75, weighted-service/abc: 5, verified: not said",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 20"},
		},
		{
			name:  "an experiment step while the canary has no pod: 0 for the canary, and the template all the same",
			given: atExperiment(10, pods{1, 0}), experiment: experimentIn(v1alpha1.AnalysisPhaseRunning),
			calls: []string{
				removeRoutes,
				"UpdateHash(canary v2, stable v1, weighted-service/abc: 5)",
				"SetWeight(0, weighted-service/abc: 5)",
				"VerifyWeight(0, weighted-service/abc: 5)",
			},
			weights: "canary/v2: 0, stable/v1: 95, weighted-service/abc: 5, verified: not said",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},

		// Header and mirror routes.
		{
			name:  "a setHeaderRoute step at revision 2: the router is asked for that route, before anything else",
			given: atRoute(headerRoute),
			calls: []string{header, newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},
		{
			name:  "a setMirrorRoute step at revision 2",
			given: atRoute(mirrorRoute),
			calls: []string{mirror, newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},
		{
			name:  "a setHeaderRoute step at revision 1: the router is not asked for the route",
			given: promoted([]v1alpha1.CanaryStep{headerRoute, mirrorRoute}, 0),
			calls: []string{removeRoutes, "UpdateHash(canary v1, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v1: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},
		{
			name: "a setHeaderRoute step of a Rollout that has no revision: not asked for the route either",
			given: func() *routedVersions {
				return atRoute(headerRoute)().with(func(ro *v1alpha1.Rollout) { ro.Annotations = nil })
			},
			calls: []string{newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},
		{
			name:  "SetHeaderRoute fails: the error, and nothing more is asked",
			given: atRoute(headerRoute), routers: fails("SetHeaderRoute"),
			calls: []string{header}, err: "connection refused", weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},
		{
			name:  "SetMirrorRoute fails: the error, and nothing more is asked",
			given: atRoute(mirrorRoute), routers: fails("SetMirrorRoute"),
			calls: []string{mirror}, err: "connection refused", weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},

		// A Rollout that is not in an update.
		{
			name:  "fully promoted: the routes of the steps are taken out, the weight is 0 and both hashes are the stable one",
			given: promoted([]v1alpha1.CanaryStep{setWeight(10)}, 1),
			calls: []string{removeRoutes, "UpdateHash(canary v1, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v1: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},
		{
			name:  "fully promoted, RemoveManagedRoutes fails: the error, and nothing more is asked",
			given: promoted([]v1alpha1.CanaryStep{setWeight(10)}, 1), routers: fails("RemoveManagedRoutes"),
			calls: []string{removeRoutes}, err: "connection refused", weights: "none",
		},
		{
			// A first deployment has no stable ReplicaSet, and without one the
			// pass asks for no weight.
			name: "a first deployment whose pods are not there yet: the routes are taken out and nothing else is asked",
			given: func() *routedVersions {
				return routedCanaryAt(10, tenThenPause, 0, pods{10, 0}).with(func(ro *v1alpha1.Rollout) { ro.Status.StableRS = "" })
			},
			calls: []string{removeRoutes}, weights: "none",
		},
		{
			name: "a first deployment whose pods are there: nothing is asked",
			given: func() *routedVersions {
				return routedCanaryAt(10, tenThenPause, 0, pods{10, 10}).with(func(ro *v1alpha1.Rollout) { ro.Status.StableRS = "" })
			},
			weights: "none",
		},

		// A canary without a pod.
		{
			// What the code does. The weights change only in the hash, and the
			// text of the event has nothing after "updated".
			name: "a third version without a pod replaces a canary that had no traffic: the routes are taken out, 0, and the new hash",
			given: func() *routedVersions {
				steps := []v1alpha1.CanaryStep{headerRoute, setWeight(90), pauseStep}
				return routedCanaryAt(5, steps, 1, pods{5, 5}, pods{5, 5}, pods{5, 0}).weights(0, 2)
			},
			calls: []string{removeRoutes, "UpdateHash(canary v3, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v3: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated "},
		},
		{
			name:  "a third version without a pod replaces a canary that had 5 of the traffic: the weight is set to 0 before the router gets the new hash",
			given: thirdVersion,
			calls: []string{removeRoutes, "SetWeight(0)", "UpdateHash(canary v3, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v3: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 5 to 0"},
		},
		{
			name:  "that first SetWeight fails: the error and an event, and the router does not get the new hash",
			given: thirdVersion, routers: fails("SetWeight"),
			calls: []string{removeRoutes, "SetWeight(0)"}, err: "connection refused", weights: "canary/v2: 5, stable/v1: 95, verified: not said",
			events: []string{"Warning TrafficRoutingError: connection refused"},
		},
		{
			name:  "a canary without a pod, RemoveManagedRoutes fails: the error, and nothing more is asked",
			given: func() *routedVersions { return thirdVersion().with(noWeights) }, routers: fails("RemoveManagedRoutes"),
			calls: []string{removeRoutes}, err: "connection refused", weights: "none",
		},
		{
			name: "the new ReplicaSet does not exist yet: 0, and no hash for the canary",
			given: func() *routedVersions {
				return atTen().with(func(ro *v1alpha1.Rollout) {
					ro.Spec.Template.Spec.Containers[0].Image = "foo/bar3"
					ro.Status.CurrentPodHash = "of-revision-3"
				})
			},
			calls: []string{removeRoutes, "UpdateHash(canary none, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/none: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},

		// The stable ReplicaSet does not have the pods for what the canary
		// is not to get.
		{
			// What the code does. The routes are taken out before the pass
			// looks whether the stable pods can take the traffic.
			name: "dynamicStableScale, a third version replaces a canary that has 90 of the traffic, stable has 1 pod of 10: the routes are taken out and nothing else is asked",
			given: func() *routedVersions {
				steps := []v1alpha1.CanaryStep{setWeight(90), pauseStep}
				return routedCanaryAt(10, steps, 0, pods{1, 1}, pods{9, 9}, pods{0, 0}).weights(90, 2).with(dynamicStableScale)
			},
			calls: []string{removeRoutes}, weights: "canary/v2: 90, stable/v1: 10, verified: not said",
		},
		{
			name:    "dynamicStableScale, the update is taken back, stable has 1 pod of 10: nothing is asked",
			given:   takenBack(90, pods{1, 1}),
			weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			name:    "the same with a step weight stable has no room for yet: nothing is asked",
			given:   takenBack(60, pods{1, 1}),
			weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			name:  "dynamicStableScale, the update is taken back, stable has 9 pods of 10: the weight stays, and the canary hash is that of the revision that has the weight",
			given: takenBack(90, pods{9, 9}),
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			name:  "dynamicStableScale, the update is taken back, stable has all its pods: as any fully promoted Rollout",
			given: takenBack(90, pods{10, 10}),
			calls: []string{removeRoutes, "UpdateHash(canary v1, stable v1)", "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v1: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 10 to 0"},
		},

		// An aborted Rollout. The canary Service selects the stable pods
		// already, where there is one: to switch it takes a write.
		{
			name:  "aborted: the canary Service is looked up, the routes are taken out, and the weight is 0",
			given: abortedCanary(fiftyThenPause, pods{5, 5}, pods{2, 2}, 50), canaryService: 1,
			calls: []string{removeRoutes, newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 50 to 0"},
		},
		{
			name:  "aborted, and the canary Service is not there: the error, and nothing is asked",
			given: abortedCanary(fiftyThenPause, pods{5, 5}, pods{2, 2}, 50),
			err:   `service "canary" not found`, weights: "canary/v2: 50, stable/v1: 50, verified: not said",
		},
		{
			name:  "aborted, RemoveManagedRoutes fails: the error, and nothing more is asked",
			given: abortedCanary(fiftyThenPause, pods{5, 5}, pods{2, 2}, 50), canaryService: 1, routers: fails("RemoveManagedRoutes"),
			calls: []string{removeRoutes}, err: "connection refused", weights: "canary/v2: 50, stable/v1: 50, verified: not said",
		},
		{
			// No canary Service is there, and none is missed: with a weight
			// above 0 the Service is left where it is.
			name:  "aborted with dynamicStableScale, stable has 3 pods of 5: the weight of the step stable has the pods for, and the canary Service is not looked up",
			given: abortedCanary(fiftyThenPause, pods{5, 3}, pods{4, 4}, 100, dynamicStableScale),
			calls: []string{removeRoutes, newHash, "SetWeight(50)", "VerifyWeight(50)"}, weights: "canary/v2: 50, stable/v1: 50, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 100 to 50"},
		},
		{
			name:  "aborted with dynamicStableScale and no setWeight step, stable has 1 pod of 5: what stable cannot take",
			given: abortedCanary([]v1alpha1.CanaryStep{pauseStep}, pods{5, 1}, pods{4, 4}, 100, dynamicStableScale),
			calls: []string{removeRoutes, newHash, "SetWeight(80)", "VerifyWeight(80)"}, weights: "canary/v2: 80, stable/v1: 20, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 100 to 80"},
		},
		{
			name:  "aborted with dynamicStableScale, stable has all its pods and the canary none: 0, set before the hash, and the canary Service is looked up",
			given: abortedCanary(fiftyThenPause, pods{5, 5}, pods{0, 0}, 20, dynamicStableScale), canaryService: 1,
			calls: []string{removeRoutes, "SetWeight(0)", newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 20 to 0"},
		},
		{
			name:  "the same, and the canary Service is not there: the error",
			given: abortedCanary(fiftyThenPause, pods{5, 5}, pods{0, 0}, 20, dynamicStableScale),
			err:   `service "canary" not found`, weights: "canary/v2: 20, stable/v1: 80, verified: not said",
		},
		{
			name:  "aborted with dynamicStableScale, the weight is 0 already and stable has 4 pods of 5: the routes are taken out and nothing else is asked",
			given: abortedCanary(fiftyThenPause, pods{5, 4}, pods{0, 0}, 0, dynamicStableScale), canaryService: 1,
			calls: []string{removeRoutes}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
		},
		{
			name: "aborted with dynamicStableScale and replicas: 0: the weight is 0",
			given: func() *routedVersions {
				return routedCanaryAt(0, fiftyThenPause, 1, pods{0, 0}, pods{0, 0}).with(aborted).with(dynamicStableScale)
			},
			canaryService: 1,
			calls:         []string{removeRoutes, newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},

		// A full promotion.
		{
			name:  "a full promotion with dynamicStableScale, the canary has 5 pods of 10: 50, the share of its pods that it has",
			given: fullPromotion(pods{5, 5}, pods{10, 5}, dynamicStableScale),
			calls: []string{removeRoutes, newHash, "SetWeight(50)", "VerifyWeight(50)"}, weights: "canary/v2: 50, stable/v1: 50, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 5 to 50"},
		},
		{
			name:  "the same when the canary has 4 pods and stable 6: 40",
			given: fullPromotion(pods{6, 6}, pods{10, 4}, dynamicStableScale),
			calls: []string{removeRoutes, newHash, "SetWeight(40)", "VerifyWeight(40)"}, weights: "canary/v2: 40, stable/v1: 60, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 5 to 40"},
		},
		{
			name:  "the same with maxTrafficWeight 1000: 400",
			given: fullPromotion(pods{6, 6}, pods{10, 4}, dynamicStableScale, maxWeight1000),
			calls: []string{removeRoutes, newHash, "SetWeight(400)", "VerifyWeight(400)"}, weights: "canary/v2: 400, stable/v1: 600, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated from 5 to 400"},
		},
		{
			name:  "a full promotion without dynamicStableScale: the weight stays what the status has",
			given: fullPromotion(pods{10, 10}, pods{10, 5}),
			calls: []string{removeRoutes, newHash, "SetWeight(5)", "VerifyWeight(5)"}, weights: "canary/v2: 5, stable/v1: 95, verified: not said",
		},
		{
			name:  "a full promotion without dynamicStableScale and without weights in the status: 0",
			given: fullPromotion(pods{10, 10}, pods{10, 5}, noWeights),
			calls: []string{removeRoutes, newHash, "SetWeight(0)", "VerifyWeight(0)"}, weights: "canary/v2: 0, stable/v1: 100, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 0"},
		},
		{
			name:  "a full promotion without dynamicStableScale while stable has 5 pods of 10: the routes are taken out and nothing else is asked",
			given: fullPromotion(pods{5, 5}, pods{10, 5}),
			calls: []string{removeRoutes}, weights: "canary/v2: 5, stable/v1: 95, verified: not said",
		},
		{
			name:  "a full promotion, RemoveManagedRoutes fails: the error, and nothing more is asked",
			given: fullPromotion(pods{10, 10}, pods{10, 5}), routers: fails("RemoveManagedRoutes"),
			calls: []string{removeRoutes}, err: "connection refused", weights: "canary/v2: 5, stable/v1: 95, verified: not said",
		},

		// What the router answers.
		{
			name:  "UpdateHash fails: the error, and no weight is set",
			given: atTen, routers: fails("UpdateHash"),
			calls: []string{newHash}, err: "connection refused", weights: "none",
		},
		{
			name:  "after the last step, UpdateHash fails: the error, and no weight is set",
			given: allStepsDone, routers: fails("UpdateHash"),
			calls: []string{newHash}, err: "connection refused", weights: "none",
		},
		{
			name:  "SetWeight fails: the error and an event, and the weight is not verified",
			given: atTen, routers: fails("SetWeight"),
			calls: []string{newHash, "SetWeight(10)"}, err: "connection refused", weights: "none",
			events: []string{"Warning TrafficRoutingError: connection refused"},
		},
		{
			name:  "the weight is verified",
			given: atTen, routers: []routerAnswers{{verified: ptr.To(true)}},
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: true",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			name:  "the weight is not verified yet, in the middle of an update: the Rollout is looked at again in 10 seconds",
			given: atTen, routers: []routerAnswers{{verified: ptr.To(false)}},
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: false",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10"}, again: again,
		},
		{
			// What the code does. A pass that ends with an error saves no
			// status, so the next pass finds the weights as they were and
			// records the same event again.
			name:  "all of the traffic is not verified yet: looked at again in 10 seconds, and the pass ends with an error",
			given: allStepsDone, routers: []routerAnswers{{verified: ptr.To(false)}},
			calls: []string{newHash, "SetWeight(100)", "VerifyWeight(100)"}, err: "end of rollout, desired weight 100 not yet verified",
			weights: "canary/v2: 100, stable/v1: 0, verified: false",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 100"}, again: again,
		},
		{
			name:  "the same with maxTrafficWeight 1000",
			given: func() *routedVersions { return allStepsDone().with(maxWeight1000) }, routers: []routerAnswers{{verified: ptr.To(false)}},
			calls: []string{newHash, "SetWeight(1000)", "VerifyWeight(1000)"}, err: "end of rollout, desired weight 1000 not yet verified",
			weights: "canary/v2: 1000, stable/v1: 0, verified: false",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 1000"}, again: again,
		},
		{
			name: "100 of a maxTrafficWeight of 1000 is not verified yet: no error",
			given: func() *routedVersions {
				return routedCanaryAt(10, []v1alpha1.CanaryStep{setWeight(100), pauseStep}, 0, pods{10, 10}, pods{1, 1}).with(maxWeight1000)
			},
			routers: []routerAnswers{{verified: ptr.To(false)}},
			calls:   []string{newHash, "SetWeight(100)", "VerifyWeight(100)"}, weights: "canary/v2: 100, stable/v1: 900, verified: false",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 100"}, again: again,
		},
		{
			name:  "VerifyWeight fails: an event and no error, the status has what came with the error, and the Rollout is not looked at again for it",
			given: atTen, routers: []routerAnswers{{verified: ptr.To(false), verifyErr: refused}},
			calls: []string{newHash, "SetWeight(10)", "VerifyWeight(10)"}, weights: "canary/v2: 10, stable/v1: 90, verified: false",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 10", "Warning WeightVerifyError: Failed to verify weight: connection refused"},
		},
		{
			name:  "VerifyWeight fails after the last step: no error either",
			given: allStepsDone, routers: []routerAnswers{{verifyErr: refused}},
			calls: []string{newHash, "SetWeight(100)", "VerifyWeight(100)"}, weights: "canary/v2: 100, stable/v1: 0, verified: not said",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 100", "Warning WeightVerifyError: Failed to verify weight: connection refused"},
		},

		// The routers of a Rollout.
		{
			name:  "no router: the weights are taken out of the status",
			given: func() *routedVersions { return atTen().weights(10, 2) }, noRouter: true,
			weights: "none",
		},
		{
			name:  "the routers cannot be built: the error",
			given: func() *routedVersions { return atTen().weights(10, 2) }, noRouter: true, buildErr: refused,
			err: "connection refused", weights: "canary/v2: 10, stable/v1: 90, verified: not said",
		},
		{
			// What the code does. The event is recorded once for each router.
			name:  "two routers: the second is asked all of it after the first",
			given: atTen, routers: []routerAnswers{{}, {}},
			calls: []string{
				"router 1: " + newHash, "router 1: SetWeight(10)", "router 1: VerifyWeight(10)",
				"router 2: " + newHash, "router 2: SetWeight(10)", "router 2: VerifyWeight(10)",
			},
			weights: "canary/v2: 10, stable/v1: 90, verified: not said",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 10", "TrafficWeightUpdated: Traffic weight updated to 10"},
		},
		{
			name:  "two routers, the first fails: the second is not asked",
			given: atTen, routers: []routerAnswers{{fail: map[string]error{"SetWeight": refused}}, {}},
			calls: []string{"router 1: " + newHash, "router 1: SetWeight(10)"}, err: "connection refused", weights: "none",
			events: []string{"Warning TrafficRoutingError: connection refused"},
		},
		{
			// What the code does. The status has the answer of the last router
			// alone. A router that has nothing to say about the weight, after
			// one that says it is not in effect yet, leaves the status without
			// an answer, and a step is not held back for a weight without an
			// answer. The Rollout is looked at again all the same.
			name:  "two routers, the first has not verified the weight and the second has nothing to say: the status has nothing",
			given: atTen, routers: []routerAnswers{{verified: ptr.To(false)}, {}},
			calls: []string{
				"router 1: " + newHash, "router 1: SetWeight(10)", "router 1: VerifyWeight(10)",
				"router 2: " + newHash, "router 2: SetWeight(10)", "router 2: VerifyWeight(10)",
			},
			weights: "canary/v2: 10, stable/v1: 90, verified: not said",
			events:  []string{"TrafficWeightUpdated: Traffic weight updated to 10", "TrafficWeightUpdated: Traffic weight updated to 10"}, again: again,
		},
		{
			name:  "two routers, the second has not verified all of the traffic: the error",
			given: allStepsDone, routers: []routerAnswers{{verified: ptr.To(true)}, {verified: ptr.To(false)}},
			calls: []string{
				"router 1: " + newHash, "router 1: SetWeight(100)", "router 1: VerifyWeight(100)",
				"router 2: " + newHash, "router 2: SetWeight(100)", "router 2: VerifyWeight(100)",
			},
			err: "end of rollout, desired weight 100 not yet verified", weights: "canary/v2: 100, stable/v1: 0, verified: false",
			events: []string{"TrafficWeightUpdated: Traffic weight updated to 100", "TrafficWeightUpdated: Traffic weight updated to 100"}, again: again,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.given()
			var services []*corev1.Service
			if tc.canaryService != 0 {
				services = append(services, v.service("canary", tc.canaryService))
			}
			routers := tc.routers
			if len(routers) == 0 && !tc.noRouter {
				routers = []routerAnswers{{}}
			}
			pass := trafficStageOf(t, v, services, tc.experiment, tc.buildErr, routers...)

			assert.Equal(t, tc.calls, pass.calls)
			if tc.err == "" {
				// The pipeline goes on to its next stage.
				assert.Equal(t, stageResult{outcome: stageContinue}, pass.result)
			} else {
				// The pass ends here, with the error and without a status.
				assert.Equal(t, stageStopNoStatus, pass.result.outcome)
				assert.EqualError(t, pass.result.err, tc.err)
			}
			assert.Equal(t, tc.weights, weightsSaying(pass.c.newStatus.Canary.Weights, v.names()))
			assert.Equal(t, tc.events, pass.events.events)
			assert.Equal(t, tc.again, pass.again)
		})
	}
}

// TestAStepIsHeldBackForTheLastRouterOnly: a setWeight step is not completed
// while its weight is not verified.
//
// What the code does. With two routers the status has the answer of the last
// one alone, so the step is completed although the first router said that
// the weight is not in effect yet. The routers of a Rollout are asked in a
// fixed order in which ALB, which can verify, comes before SMI, Ambassador,
// App Mesh, Traefik, APISIX and the plugins.
func TestAStepIsHeldBackForTheLastRouterOnly(t *testing.T) {
	atTen := func() *routedVersions {
		return routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
	}
	notYet := routerAnswers{verified: ptr.To(false)}

	pass := trafficStageOf(t, atTen(), nil, nil, nil, notYet)
	assert.False(t, pass.c.completedCurrentCanaryStep())

	pass = trafficStageOf(t, atTen(), nil, nil, nil, routerAnswers{}, notYet)
	assert.False(t, pass.c.completedCurrentCanaryStep())

	pass = trafficStageOf(t, atTen(), nil, nil, nil, notYet, routerAnswers{})
	assert.True(t, pass.c.completedCurrentCanaryStep())

	pass = trafficStageOf(t, atTen(), nil, nil, nil, notYet, routerAnswers{verified: ptr.To(true)})
	assert.True(t, pass.c.completedCurrentCanaryStep())
}

// TestWeightsThatOnlyTheVerificationChanges: the weights in the status are
// the ones the traffic has already, they were not verified, and now the
// router says that they are.
//
// What the code does. The weights the pass starts from are the Rollout's own
// object and not a copy, and the answer of the router is written into it. So
// the Rollout as the pass found it says "verified" as well, the comparison
// that decides what is saved finds no difference, and the saved status goes
// on saying that the weight is not verified until the weights change. The
// step is not held back by that: the pass reads what it has in memory.
func TestWeightsThatOnlyTheVerificationChanges(t *testing.T) {
	v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1}).weights(10, 2)
	v.ro.Status.Canary.Weights.Verified = ptr.To(false)
	found := v.ro.Status.Canary.Weights

	pass := trafficStageOf(t, v, nil, nil, nil, routerAnswers{verified: ptr.To(true)})

	assert.Equal(t, stageResult{outcome: stageContinue}, pass.result)
	assert.Equal(t, []string{"UpdateHash(canary v2, stable v1)", "SetWeight(10)", "VerifyWeight(10)"}, pass.calls)
	assert.Empty(t, pass.events.events)
	assert.Equal(t, "canary/v2: 10, stable/v1: 90, verified: true", weightsSaying(pass.c.newStatus.Canary.Weights, v.names()))
	assert.True(t, pass.c.completedCurrentCanaryStep())
	// The Rollout the pass found has the same weights, as the same object.
	assert.Same(t, found, pass.c.newStatus.Canary.Weights)
	assert.Same(t, found, pass.c.rollout.Status.Canary.Weights)
	assert.Equal(t, ptr.To(true), pass.c.rollout.Status.Canary.Weights.Verified)

	// Weights that change are a new object, and the Rollout keeps its own.
	v = routedCanaryAt(10, tenThenPause, 2, pods{10, 10}, pods{10, 10}).weights(10, 2)
	found = v.ro.Status.Canary.Weights
	pass = trafficStageOf(t, v, nil, nil, nil, routerAnswers{verified: ptr.To(true)})
	assert.Equal(t, "canary/v2: 100, stable/v1: 0, verified: true", weightsSaying(pass.c.newStatus.Canary.Weights, v.names()))
	assert.Equal(t, "canary/v2: 10, stable/v1: 90, verified: not said", weightsSaying(found, v.names()))
	assert.Same(t, found, pass.c.rollout.Status.Canary.Weights)
}

// TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps: a Rollout without
// steps has no step index in its status. With dynamicStableScale a full
// promotion gives the canary the share of the traffic that it has pods for,
// which is all of it once it has all its pods.
//
// What the code does. When a router then says that the weight is not in
// effect yet, the pass reads the step index that is not there and panics.
func TestAllOfTheTrafficNotVerifiedForARolloutWithoutSteps(t *testing.T) {
	stepless := func() *routedVersions {
		v := routedCanaryAt(10, nil, 0, pods{0, 0}, pods{10, 10}).weights(90, 2).with(promoteFull).with(dynamicStableScale)
		v.ro.Status.CurrentStepIndex = nil
		return v
	}

	// A router that has nothing to say about the weight, or says it is in
	// effect: all of the traffic, and no error.
	pass := trafficStageOf(t, stepless(), nil, nil, nil, routerAnswers{})
	assert.Equal(t, stageResult{outcome: stageContinue}, pass.result)
	assert.Equal(t, []string{"RemoveManagedRoutes()", "UpdateHash(canary v2, stable v1)", "SetWeight(100)", "VerifyWeight(100)"}, pass.calls)

	assert.PanicsWithError(t, "runtime error: invalid memory address or nil pointer dereference", func() {
		trafficStageOf(t, stepless(), nil, nil, nil, routerAnswers{verified: ptr.To(false)})
	})
}

// trafficPass is what the traffic stage of a pass left behind.
type trafficPass struct {
	c      *rolloutContext
	result stageResult
	// calls are the calls on the routers, in their order.
	calls  []string
	events *eventLog
	// again are the requests to look at the Rollout again after a while.
	again []enqueued
}

// trafficStageOf runs the traffic stage of the canary pipeline on a context
// for the Rollout and its ReplicaSets, in a namespace with those Services,
// with that Experiment as the current one. The Rollout gets one recording
// router for each of the answers, and none when there are none; buildErr is
// what building them fails with.
func trafficStageOf(t *testing.T, v *routedVersions, services []*corev1.Service, experiment *v1alpha1.Experiment, buildErr error, answers ...routerAnswers) *trafficPass {
	t.Helper()
	pass := &trafficPass{}
	pass.c, pass.events = passContext(t, v.ro, v.sets, services...)
	pass.c.enqueueRolloutAfter = func(obj any, after time.Duration) {
		pass.again = append(pass.again, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, after: after})
	}
	pass.c.currentEx = experiment

	var routers []trafficrouting.TrafficRoutingReconciler
	for i, answer := range answers {
		router := &recordingRouter{routerAnswers: answer, hashes: v.names(), calls: &pass.calls}
		if len(answers) > 1 {
			router.name = fmt.Sprintf("router %d: ", i+1)
		}
		routers = append(routers, router)
	}
	pass.c.newTrafficRoutingReconciler = func(asked *rolloutContext) ([]trafficrouting.TrafficRoutingReconciler, error) {
		require.Same(t, pass.c, asked)
		return routers, buildErr
	}

	pass.result = canaryStageTrafficRouting(pass.c)
	return pass
}
