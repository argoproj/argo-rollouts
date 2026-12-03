package rollout

// Tests of the status the rollout controller works out at the end of a
// pass, on a context that is put together the way the controller does it
// from a Rollout and its ReplicaSets. What the Rollout refers to is read
// from listers over stores in memory, events go into a list, and nothing is
// written anywhere: none of the tests needs a clientset or a cluster. That
// the status is saved, and what a Rollout goes through on a cluster, is
// tested in test/e2e.

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	k8srecord "k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	listers "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting/istio"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/record"
)

// eventLog keeps the events a pass records instead of sending them.
type eventLog struct {
	events []string
}

func (e *eventLog) Eventf(_ runtime.Object, opts record.EventOptions, format string, args ...any) {
	e.events = append(e.events, opts.EventReason+": "+fmt.Sprintf(format, args...))
}

func (e *eventLog) Warnf(_ runtime.Object, opts record.EventOptions, format string, args ...any) {
	e.events = append(e.events, "Warning "+opts.EventReason+": "+fmt.Sprintf(format, args...))
}

func (e *eventLog) K8sRecorder() k8srecord.EventRecorder {
	panic("the events of a pass go through Eventf and Warnf")
}

// passContext is the context of a pass over the Rollout, put together by the
// controller's own function from the Rollout and its ReplicaSets, which
// decides which ReplicaSet is the new one and which the stable one. The
// namespace has the given Services and nothing else a Rollout could refer
// to.
func passContext(t *testing.T, ro *v1alpha1.Rollout, rss []*appsv1.ReplicaSet, services ...*corev1.Service) (*rolloutContext, *eventLog) {
	t.Helper()
	namespaced := func() cache.Indexer {
		return cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	}
	serviceStore := namespaced()
	for _, svc := range services {
		require.NoError(t, serviceStore.Add(svc))
	}
	events := &eventLog{}
	controller := &Controller{reconcilerBase: reconcilerBase{
		servicesLister:                corelisters.NewServiceLister(serviceStore),
		analysisTemplateLister:        listers.NewAnalysisTemplateLister(namespaced()),
		clusterAnalysisTemplateLister: listers.NewClusterAnalysisTemplateLister(cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})),
		ingressWrapper:                ingressesInMemory{},
		IstioController:               &istio.IstioController{},
		recorder:                      events,
		resyncPeriod:                  30 * time.Minute,
		enqueueRollout:                func(any) {},
		enqueueRolloutAfter:           func(any, time.Duration) {},
	}}
	c := controller.assembleRolloutContext(ro, rss, nil, nil)
	c.beginPass(ro)
	return c, events
}

// canaryStatusOfPass is the status of a canary Rollout as the pass would
// save it.
func canaryStatusOfPass(t *testing.T, c *rolloutContext) v1alpha1.RolloutStatus {
	t.Helper()
	status, err := c.canaryStatus()
	require.NoError(t, err)
	c.completeStatus(&status)
	return status
}

func conditionOf(status v1alpha1.RolloutStatus, kind v1alpha1.RolloutConditionType) string {
	cond := conditions.GetRolloutCondition(status, kind)
	if cond == nil {
		return ""
	}
	return string(cond.Status) + " " + cond.Reason
}

// conditionSaying is the condition with its message: "True ReplicaSetUpdated:
// ReplicaSet \"foo-abc\" is progressing.", and empty when the status has no
// such condition.
func conditionSaying(status v1alpha1.RolloutStatus, kind v1alpha1.RolloutConditionType) string {
	cond := conditions.GetRolloutCondition(status, kind)
	if cond == nil {
		return ""
	}
	return string(cond.Status) + " " + cond.Reason + ": " + cond.Message
}

// The Available condition says whether the Rollout has the pods it may not
// go below. The Progressing condition of a pass in which something moved
// names the new ReplicaSet; a pass in which nothing moved leaves the
// condition as it was, which in these tests names the Rollout.
const (
	isAvailable       = "True AvailableReason: Rollout has minimum availability"
	notAvailable      = "False AvailableReason: Rollout does not have minimum availability"
	progressUnchanged = `True ReplicaSetUpdated: Rollout "foo" is progressing.`
)

func progressOf(rs *appsv1.ReplicaSet) string {
	return fmt.Sprintf("True ReplicaSetUpdated: ReplicaSet %q is progressing.", rs.Name)
}

// TestCanaryStatus: the status a pass over a canary Rollout works out.
func TestCanaryStatus(t *testing.T) {
	now := freezeTime(t)
	pause := []v1alpha1.CanaryStep{{Pause: &v1alpha1.RolloutPause{}}}
	setWeight := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}}
	hashOf := func(rs *appsv1.ReplicaSet) string { return rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] }
	// completed gives the Rollout the Completed condition it has had since
	// its update began (false) or since it was last promoted (true).
	completed := func(ro *v1alpha1.Rollout, is bool) {
		status := corev1.ConditionFalse
		if is {
			status = corev1.ConditionTrue
		}
		conditions.SetRolloutCondition(&ro.Status, *conditions.NewRolloutCondition(v1alpha1.RolloutCompleted, status, conditions.RolloutCompletedReason, conditions.RolloutCompletedReason))
	}
	// updating is a Rollout of 10 replicas at revision 2 with those steps,
	// at the given step, with a stable ReplicaSet of revision 1 and a new one
	// of the given sizes, all pods available.
	updating := func(steps []v1alpha1.CanaryStep, step int32, stablePods, newPods int) (ro *v1alpha1.Rollout, stableRS, newRS *appsv1.ReplicaSet) {
		r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To(step), intstr.FromInt(1), intstr.FromInt(0))
		r2 := bumpVersion(r1)
		stableRS = newReplicaSetWithStatus(r1, stablePods, stablePods)
		newRS = newReplicaSetWithStatus(r2, newPods, newPods)
		ro = updateCanaryRolloutStatus(r2, hashOf(stableRS), int32(stablePods+newPods), int32(newPods), int32(stablePods+newPods), false)
		ro.Generation = 4
		completed(ro, false)
		return ro, stableRS, newRS
	}

	t.Run("all steps done and the new ReplicaSet has every pod: it becomes the stable one", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 1, 0, 10)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressOf(newRS), conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.Equal(t, hashOf(newRS), status.CurrentPodHash)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
		assert.Empty(t, status.Message)
		assert.Equal(t, "True RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Equal(t, "4", status.ObservedGeneration)
		require.NotNil(t, status.Duration)
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusPromoted), status.Duration.CompletionStatus)
		assert.Equal(t, &now, status.Duration.FinishedAt)
		// The duration of the update is to be reported once the status is saved.
		assert.NotNil(t, c.pendingDurationMetric)
		assert.Contains(t, events.events, fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Completed all 1 canary steps", hashOf(newRS)))
	})

	t.Run("all steps done and the new ReplicaSet has 4 of 10 pods: nothing is promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 1, 9, 4)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressUnchanged, conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status.Phase)
		assert.Nil(t, status.Duration.CompletionStatus)
		assert.Nil(t, c.pendingDurationMetric)
		assert.Empty(t, events.events)
	})

	t.Run("the counts and the selector an autoscaler reads", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 0, 9, 1)
		// Of the 9 pods the stable ReplicaSet is to have, 8 are there, 6
		// ready and 5 available.
		stableRS.Status.Replicas, stableRS.Status.ReadyReplicas, stableRS.Status.AvailableReplicas = 8, 6, 5
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		// 6 pods are available, and the Rollout asks for 10.
		assert.Equal(t, notAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))

		assert.Equal(t, int32(9), status.Replicas)
		assert.Equal(t, int32(9), status.HPAReplicas)
		assert.Equal(t, int32(1), status.UpdatedReplicas)
		assert.Equal(t, int32(7), status.ReadyReplicas)
		assert.Equal(t, int32(6), status.AvailableReplicas)
		assert.Equal(t, "foo=bar", status.Selector)
	})

	t.Run("a setWeight step whose pods are there is completed", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 0, 9, 1)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressOf(newRS), conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, []string{"RolloutStepCompleted: Rollout step 1/2 completed (setWeight: 10)"}, events.events)
	})

	t.Run("a setWeight step whose pods are not there yet is not", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 0, 9, 1)
		newRS.Status.AvailableReplicas = 0
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, notAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressUnchanged, conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Empty(t, events.events)
	})

	t.Run("an analysis step: the status names its run while it runs, and no more once the step is done", func(t *testing.T) {
		analysis := []v1alpha1.CanaryStep{{Analysis: &v1alpha1.RolloutAnalysis{Templates: templateRefs("bar")}}}
		stepRun := func(phase v1alpha1.AnalysisPhase) analysisutil.CurrentAnalysisRuns {
			return analysisutil.CurrentAnalysisRuns{CanaryStep: &v1alpha1.AnalysisRun{
				ObjectMeta: metav1.ObjectMeta{Name: "step-run"},
				Status:     v1alpha1.AnalysisRunStatus{Phase: phase},
			}}
		}
		ro, stableRS, newRS := updating(append(analysis, pause...), 0, 9, 1)

		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		c.SetCurrentAnalysisRuns(stepRun(v1alpha1.AnalysisPhaseRunning))
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, &v1alpha1.RolloutAnalysisRunStatus{Name: "step-run", Status: v1alpha1.AnalysisPhaseRunning}, status.Canary.CurrentStepAnalysisRunStatus)
		assert.Empty(t, events.events)

		c, events = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		c.SetCurrentAnalysisRuns(stepRun(v1alpha1.AnalysisPhaseSuccessful))
		status = canaryStatusOfPass(t, c)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Nil(t, status.Canary.CurrentStepAnalysisRunStatus)
		assert.Equal(t, []string{"RolloutStepCompleted: Rollout step 1/2 completed (analysis)"}, events.events)
	})

	t.Run("a pause step that someone ended: the next step, and the controller's pause is over", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(pause, setWeight...), 0, 9, 1)
		// The pause was the controller's, and its condition is gone.
		ro.Status.ControllerPause = true
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressOf(newRS), conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.False(t, status.ControllerPause)
		assert.Empty(t, status.PauseConditions)
		assert.Equal(t, []string{"RolloutStepCompleted: Rollout step 1/2 completed (pause)"}, events.events)
	})

	t.Run("a pause step whose time is up: the next step, and the pause is over", func(t *testing.T) {
		timed := []v1alpha1.CanaryStep{{Pause: &v1alpha1.RolloutPause{Duration: v1alpha1.DurationFromInt(5)}}}
		ro, stableRS, newRS := updating(append(timed, setWeight...), 0, 9, 1)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-10*time.Second))
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.Equal(t, []string{"RolloutStepCompleted: Rollout step 1/2 completed (pause: 5)"}, events.events)
	})

	t.Run("a pause step whose time is not up", func(t *testing.T) {
		timed := []v1alpha1.CanaryStep{{Pause: &v1alpha1.RolloutPause{Duration: v1alpha1.DurationFromInt(5)}}}
		ro, stableRS, newRS := updating(append(timed, setWeight...), 0, 9, 1)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-2*time.Second))
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, ro.Status.PauseConditions, status.PauseConditions)
		assert.True(t, status.ControllerPause)
		assert.Empty(t, events.events)
	})

	t.Run("every pod of the new version is there and steps are left: nothing is promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(pause, setWeight...), 0, 10, 10)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-time.Minute))
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, v1alpha1.RolloutPhasePaused, status.Phase)
		assert.Empty(t, events.events)
	})

	t.Run("promoted while a pause condition is left: the pause goes with it", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 1, 0, 10)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonInconclusiveAnalysis, now.Add(-time.Minute))
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
	})

	t.Run("a pause step the pass has just entered", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 0, 9, 1)
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		// The stage before the status sync notes the pause.
		assert.True(t, c.reconcileCanaryPause())
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressUnchanged, conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.True(t, status.ControllerPause)
		assert.Equal(t, []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonCanaryPauseStep, StartTime: now}}, status.PauseConditions)
		assert.Equal(t, v1alpha1.RolloutPhasePaused, status.Phase)
		assert.Equal(t, "CanaryPauseStep", status.Message)
		// A pause without an end waits for a person: its time is kept
		// apart from the duration of the update.
		assert.Equal(t, &now, status.Duration.ManualPauseStartedAt)
	})

	t.Run("the pod template changed after the steps were done: the steps start again", func(t *testing.T) {
		ro, stableRS, newRS := updating(setWeight, 1, 10, 0)
		// The status is that of the version before, which was promoted.
		ro.Status.CurrentPodHash = hashOf(stableRS)
		ro.Status.PromoteFull = true
		completed(ro, true)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, hashOf(newRS), status.CurrentPodHash)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, conditions.ComputeStepHash(ro), status.CurrentStepHash)
		assert.False(t, status.PromoteFull)
		assert.Equal(t, "False RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		// The pass that finds the Rollout no longer completed says so, once.
		assert.Equal(t, []string{fmt.Sprintf("RolloutNotCompleted: Rollout not completed, started update to revision 2 (%s)", hashOf(newRS))}, events.events)
	})

	t.Run("the steps changed in the middle of an update: the steps start again", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 1, 9, 1)
		ro.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](20)
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, conditions.ComputeStepHash(ro), status.CurrentStepHash)
		assert.NotEqual(t, ro.Status.CurrentStepHash, status.CurrentStepHash)
	})

	t.Run("the pod template is set back to the stable one: the steps are skipped", func(t *testing.T) {
		ro, stableRS, canaryRS := updating(setWeight, 0, 9, 1)
		ro.Spec.Template = *stableRS.Spec.Template.DeepCopy()
		delete(ro.Spec.Template.Labels, v1alpha1.DefaultRolloutUniqueLabelKey)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, canaryRS})
		// The stable ReplicaSet is the new one again.
		require.Same(t, stableRS, c.newRS)
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(stableRS), status.CurrentPodHash)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusFastRolledBack), status.Duration.CompletionStatus)
		// A rollback is not an update that has finished: no duration is reported.
		assert.Nil(t, c.pendingDurationMetric)
		assert.Equal(t, []string{"SkipSteps: Rollback to stable ReplicaSets"}, events.events)
	})

	t.Run("set back to the stable one with a step changed too: the new step hash", func(t *testing.T) {
		ro, stableRS, canaryRS := updating(setWeight, 0, 9, 1)
		ro.Spec.Template = *stableRS.Spec.Template.DeepCopy()
		delete(ro.Spec.Template.Labels, v1alpha1.DefaultRolloutUniqueLabelKey)
		ro.Spec.Strategy.Canary.Steps[0].SetWeight = ptr.To[int32](20)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, canaryRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(stableRS), status.CurrentPodHash)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, conditions.ComputeStepHash(ro), status.CurrentStepHash)
		assert.NotEqual(t, ro.Status.CurrentStepHash, status.CurrentStepHash)
		assert.Equal(t, []string{"SkipSteps: Rollback to stable ReplicaSets"}, events.events)
	})

	// rolledBackTo is a Rollout whose stable ReplicaSet is of revision 2 and
	// whose pod template is set back to that of revision 1, of which a
	// ReplicaSet with the given number of pods is left.
	rolledBackTo := func(olderPods int, window *v1alpha1.RollbackWindowSpec) (ro *v1alpha1.Rollout, olderRS, stableRS *appsv1.ReplicaSet) {
		r1 := newCanaryRollout("foo", 10, nil, setWeight, ptr.To[int32](1), intstr.FromInt(1), intstr.FromInt(0))
		r2 := bumpVersion(r1)
		olderRS = newReplicaSetWithStatus(r1, olderPods, olderPods)
		stableRS = newReplicaSetWithStatus(r2, 10, 10)
		olderRS.CreationTimestamp = metav1.NewTime(now.Add(-2 * time.Hour))
		stableRS.CreationTimestamp = metav1.NewTime(now.Add(-time.Hour))
		ro = updateCanaryRolloutStatus(r2, hashOf(stableRS), 10, 10, 10, false)
		completed(ro, true)
		ro.Spec.Template = r1.Spec.Template
		ro.Spec.RollbackWindow = window
		return ro, olderRS, stableRS
	}
	t.Run("set back to an older version that still has pods, inside the rollback window: the steps are skipped", func(t *testing.T) {
		ro, olderRS, stableRS := rolledBackTo(10, &v1alpha1.RollbackWindowSpec{Revisions: 1})
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{olderRS, stableRS})
		require.Same(t, olderRS, c.newRS)
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(olderRS), status.CurrentPodHash)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, []string{
			"SkipSteps: Rollback to active ReplicaSets within RollbackWindow",
			fmt.Sprintf("RolloutNotCompleted: Rollout not completed, started update to revision 2 (%s)", hashOf(olderRS)),
		}, events.events)
	})
	t.Run("the same without pods left: the steps are gone through", func(t *testing.T) {
		ro, olderRS, stableRS := rolledBackTo(0, &v1alpha1.RollbackWindowSpec{Revisions: 1})
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{olderRS, stableRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(olderRS), status.CurrentPodHash)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.NotContains(t, fmt.Sprint(events.events), "SkipSteps")
	})
	t.Run("the same without a rollback window: the steps are gone through", func(t *testing.T) {
		ro, olderRS, stableRS := rolledBackTo(10, nil)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{olderRS, stableRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.NotContains(t, fmt.Sprint(events.events), "SkipSteps")
	})

	t.Run("aborted in the middle of an update: back to the first step, Degraded", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 1, 9, 1)
		ro.Status.Abort = true
		ro.Status.AbortedAt = &now
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, "False RolloutAborted: Rollout aborted update to revision 2", conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.True(t, status.Abort)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, v1alpha1.RolloutPhaseDegraded, status.Phase)
		assert.Contains(t, status.Message, "RolloutAborted")
		assert.Equal(t, "False RolloutAborted", conditionOf(status, v1alpha1.RolloutProgressing))
	})

	t.Run("aborted after the last step with every pod of the new version there: not promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating(setWeight, 1, 10, 10)
		ro.Status.Abort = true
		ro.Status.AbortedAt = &now
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.True(t, status.Abort)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)
		assert.Equal(t, v1alpha1.RolloutPhaseDegraded, status.Phase)
		assert.NotContains(t, fmt.Sprint(events.events), "RolloutCompleted:")
	})

	t.Run("an abort left on a Rollout that is on its stable version is taken off", func(t *testing.T) {
		ro, stableRS, newRS := updating(setWeight, 1, 0, 10)
		ro.Status.StableRS = hashOf(newRS)
		ro.Status.Abort = true
		ro.Status.AbortedAt = &now
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.False(t, status.Abort)
		assert.Nil(t, status.AbortedAt)
		assert.Equal(t, ptr.To[int32](1), status.CurrentStepIndex)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusPromoted), status.Duration.CompletionStatus)
		assert.Equal(t, &now, status.Duration.FinishedAt)
		assert.NotNil(t, c.pendingDurationMetric)
	})

	// first is a Rollout that has just got its first ReplicaSet.
	first := func(steps []v1alpha1.CanaryStep) (*v1alpha1.Rollout, *appsv1.ReplicaSet) {
		ro := newCanaryRollout("foo", 10, nil, steps, nil, intstr.FromInt(1), intstr.FromInt(0))
		rs := newReplicaSetWithStatus(ro, 0, 0)
		ro.Status = v1alpha1.RolloutStatus{}
		return ro, rs
	}
	// A Rollout that has just got its first ReplicaSet takes two passes:
	// the first notes the version, the second makes it the stable one.
	t.Run("the first version of a Rollout without steps", func(t *testing.T) {
		ro, rs := first(nil)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{rs})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, notAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))

		assert.Equal(t, hashOf(rs), status.CurrentPodHash)
		assert.Empty(t, status.StableRS)
		assert.Nil(t, status.CurrentStepIndex)
		assert.Equal(t, "False RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Equal(t, &now, status.Duration.RolloutStartedAt)
		assert.Equal(t, []string{fmt.Sprintf("RolloutNotCompleted: Rollout not completed, started update to revision 1 (%s)", hashOf(rs))}, events.events)

		ro.Status = status
		c, events = passContext(t, ro, []*appsv1.ReplicaSet{rs})
		status = canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(rs), status.StableRS)
		assert.Equal(t, hashOf(rs), status.CurrentPodHash)
		assert.Nil(t, status.CurrentStepIndex)
		assert.Equal(t, "True RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		// The first version is not an update: no duration is reported.
		assert.Nil(t, c.pendingDurationMetric)
		assert.Equal(t, []string{fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 1 (%s): Initial deploy", hashOf(rs))}, events.events)
	})
	t.Run("the first version of a Rollout with steps skips them", func(t *testing.T) {
		ro, rs := first(append(setWeight, pause...))
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{rs})
		status := canaryStatusOfPass(t, c)

		assert.Empty(t, status.StableRS)
		assert.Equal(t, ptr.To[int32](0), status.CurrentStepIndex)

		ro.Status = status
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{rs})
		status = canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(rs), status.StableRS)
		assert.Equal(t, ptr.To[int32](2), status.CurrentStepIndex)
		assert.Nil(t, c.pendingDurationMetric)
	})

	t.Run("a full promotion with every pod of the new version there", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 0, 10, 10)
		ro.Status.PromoteFull = true
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-time.Minute))
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.False(t, status.PromoteFull)
		assert.Equal(t, ptr.To[int32](2), status.CurrentStepIndex)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusFastPromoted), status.Duration.CompletionStatus)
		assert.Contains(t, events.events, fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Full promotion requested", hashOf(newRS)))
	})
	t.Run("a full promotion while pods of the new version are missing: the steps and the pause go, the request stays", func(t *testing.T) {
		ro, stableRS, newRS := updating(append(setWeight, pause...), 0, 10, 4)
		ro.Status.PromoteFull = true
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonCanaryPauseStep, now.Add(-time.Minute))
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)

		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.True(t, status.PromoteFull)
		assert.Equal(t, ptr.To[int32](2), status.CurrentStepIndex)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
	})

	t.Run("a full promotion asked of a Rollout that is on its stable version", func(t *testing.T) {
		ro, stableRS, newRS := updating(setWeight, 1, 0, 10)
		ro.Status.StableRS = hashOf(newRS)
		ro.Status.PromoteFull = true
		// While pods are missing the request stays. This is what the code
		// does and not what it says: calculateBaseStatus drops the request
		// when the current version is the stable one, but compares with the
		// stable hash of a status that does not have it yet.
		newRS.Status.AvailableReplicas = 7
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.True(t, status.PromoteFull)
		assert.Equal(t, hashOf(newRS), status.StableRS)

		// With every pod there the request goes, and no update is said to
		// have completed.
		newRS.Status.AvailableReplicas = 10
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = canaryStatusOfPass(t, c)
		assert.False(t, status.PromoteFull)
		assert.NotContains(t, fmt.Sprint(events.events), "RolloutCompleted:")
	})

	t.Run("an InvalidSpec condition goes once the spec is valid", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 0, 9, 1)
		invalid := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, "it was wrong")
		conditions.SetRolloutCondition(&ro.Status, *invalid)
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Empty(t, conditionOf(status, v1alpha1.InvalidSpec))
	})
	t.Run("an InvalidSpec condition stays while the Rollout names a Service that is not there", func(t *testing.T) {
		ro, stableRS, newRS := updating(pause, 0, 9, 1)
		ro.Spec.Strategy.Canary.StableService = "missing"
		invalid := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, "it was wrong")
		conditions.SetRolloutCondition(&ro.Status, *invalid)
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := canaryStatusOfPass(t, c)
		assert.Equal(t, "True InvalidSpec", conditionOf(status, v1alpha1.InvalidSpec))
	})

	t.Run("the generation of the workload a template was taken from", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			resolved   bool
			annotation string
			before     string
			want       string
		}{
			{name: "from a workload at generation 5", resolved: true, annotation: "5", want: "5"},
			{name: "from a workload that moved from 5 to 12", resolved: true, annotation: "12", before: "5", want: "12"},
			{name: "from a workload that did not move", resolved: true, annotation: "5", before: "5", want: "5"},
			{name: "from a workload without the annotation", resolved: true, before: "5", want: "0"},
			{name: "a template of the Rollout's own", annotation: "5", before: "5", want: ""},
		} {
			ro, stableRS, newRS := updating(pause, 0, 9, 1)
			ro.Spec.TemplateResolvedFromRef = tc.resolved
			if tc.annotation != "" {
				ro.Annotations[annotations.WorkloadGenerationAnnotation] = tc.annotation
			}
			ro.Status.WorkloadObservedGeneration = tc.before
			c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
			c.newStatus.WorkloadObservedGeneration = tc.before
			status := canaryStatusOfPass(t, c)
			assert.Equal(t, tc.want, status.WorkloadObservedGeneration, tc.name)
			assert.Equal(t, "4", status.ObservedGeneration, tc.name)
		}
	})
}

// blueGreenStatusOfPass is the status of a blue-green Rollout as the pass
// would save it, with the two Services as the pass left them.
func blueGreenStatusOfPass(t *testing.T, c *rolloutContext, previewSvc, activeSvc *corev1.Service) v1alpha1.RolloutStatus {
	t.Helper()
	status, err := c.blueGreenStatus(previewSvc, activeSvc)
	require.NoError(t, err)
	c.completeStatus(&status)
	return status
}

// TestBlueGreenStatus: the status a pass over a blue-green Rollout works
// out.
func TestBlueGreenStatus(t *testing.T) {
	now := freezeTime(t)
	hashOf := func(rs *appsv1.ReplicaSet) string { return rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] }
	selecting := func(name string, ro *v1alpha1.Rollout, hash string) *corev1.Service {
		selector := map[string]string{"foo": "bar"}
		if hash != "" {
			selector[v1alpha1.DefaultRolloutUniqueLabelKey] = hash
		}
		return newService(name, 80, selector, ro)
	}
	// updating is a blue-green Rollout of 3 replicas at revision 2 with a
	// stable ReplicaSet of revision 1 and a new one, each with all its pods,
	// and the status of a pass before: the active Service was on the stable
	// ReplicaSet and the preview Service on the new one.
	updating := func() (ro *v1alpha1.Rollout, stableRS, newRS *appsv1.ReplicaSet) {
		r1 := newBlueGreenRollout("foo", 3, nil, "active", "preview")
		r2 := bumpVersion(r1)
		stableRS = newReplicaSetWithStatus(r1, 3, 3)
		newRS = newReplicaSetWithStatus(r2, 3, 3)
		ro = updateBlueGreenRolloutStatus(r2, hashOf(newRS), hashOf(stableRS), hashOf(stableRS), 3, 3, 6, 3, false, true, false)
		ro.Generation = 4
		return ro, stableRS, newRS
	}

	t.Run("before the promotion: the selectors of the two Services, and nothing promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Status.BlueGreen.ActiveSelector, ro.Status.BlueGreen.PreviewSelector = "", ""
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressOf(newRS), conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, hashOf(stableRS), status.BlueGreen.ActiveSelector)
		assert.Equal(t, hashOf(newRS), status.BlueGreen.PreviewSelector)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, hashOf(newRS), status.CurrentPodHash)
		assert.Equal(t, "False RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Equal(t, "4", status.ObservedGeneration)
		assert.Nil(t, status.Duration.CompletionStatus)
		assert.Nil(t, c.pendingDurationMetric)
		assert.Empty(t, events.events)
	})

	t.Run("the active Service is on the new ReplicaSet: it becomes the stable one", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))
		assert.Equal(t, isAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		assert.Equal(t, progressOf(newRS), conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, hashOf(newRS), status.BlueGreen.ActiveSelector)
		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
		assert.Equal(t, "True RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusPromoted), status.Duration.CompletionStatus)
		assert.Equal(t, &now, status.Duration.FinishedAt)
		assert.NotNil(t, c.pendingDurationMetric)
		assert.Equal(t, []string{fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Completed blue-green update", hashOf(newRS))}, events.events)

		// The pass after it finds the Rollout promoted and says that it is
		// healthy and that the new ReplicaSet is available; no second
		// event, no second duration.
		ro.Status = status
		c, events = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))
		assert.Equal(t, "True RolloutHealthy", conditionOf(status, v1alpha1.RolloutHealthy))
		assert.Equal(t, "True NewReplicaSetAvailable", conditionOf(status, v1alpha1.RolloutProgressing))
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
		assert.Empty(t, events.events)
		assert.Nil(t, c.pendingDurationMetric)
	})

	t.Run("the active Service is on the new ReplicaSet and the load balancer is not verified: not promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		c.targetsVerified = ptr.To(false)
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))

		assert.Equal(t, hashOf(newRS), status.BlueGreen.ActiveSelector)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status.Phase)
		assert.Equal(t, "waiting for post-promotion verification to complete", status.Message)
		assert.Empty(t, events.events)

		// Verified: promoted.
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		c.targetsVerified = ptr.To(true)
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))
		assert.Equal(t, hashOf(newRS), status.StableRS)
	})

	t.Run("the active Service is on the new ReplicaSet and the analysis after it is not done: not promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &v1alpha1.RolloutAnalysis{Templates: templateRefs("good")}
		services := func() (*corev1.Service, *corev1.Service) {
			return selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS))
		}
		promotedWith := func(run *v1alpha1.AnalysisRun) bool {
			c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
			c.currentArs.BlueGreenPostPromotion = run
			preview, active := services()
			return blueGreenStatusOfPass(t, c, preview, active).StableRS == hashOf(newRS)
		}
		assert.False(t, promotedWith(nil), "no run yet")
		assert.False(t, promotedWith(runIn(v1alpha1.AnalysisPhaseRunning, "")), "a run that is running")
		assert.False(t, promotedWith(runIn(v1alpha1.AnalysisPhaseInconclusive, "")), "an inconclusive run")
		assert.False(t, promotedWith(runIn(v1alpha1.AnalysisPhaseFailed, "")), "a failed run")
		assert.True(t, promotedWith(runIn(v1alpha1.AnalysisPhaseSuccessful, "")), "a successful run")
	})

	t.Run("aborted, with the active Service back on the stable ReplicaSet", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Status.Abort = true
		ro.Status.AbortedAt = &now
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))

		assert.True(t, status.Abort)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, hashOf(stableRS), status.BlueGreen.ActiveSelector)
		assert.Equal(t, v1alpha1.RolloutPhaseDegraded, status.Phase)
		assert.Contains(t, status.Message, "RolloutAborted")
	})

	t.Run("aborted while the active Service is on the new ReplicaSet: not promoted", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Status.Abort = true
		ro.Status.AbortedAt = &now
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))

		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.True(t, status.Abort)
		assert.NotContains(t, fmt.Sprint(events.events), "RolloutCompleted:")
	})

	t.Run("a progress deadline that has passed, with progressDeadlineAbort: aborted", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.ProgressDeadlineAbort = true
		newRS.Status.AvailableReplicas, newRS.Status.ReadyReplicas = 0, 0
		timedOut := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionFalse, conditions.TimedOutReason, "timed out")
		conditions.SetRolloutCondition(&ro.Status, *timedOut)
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))

		message := fmt.Sprintf("ReplicaSet %q has timed out progressing.", newRS.Name)
		assert.True(t, status.Abort)
		assert.Equal(t, &now, status.AbortedAt)
		assert.Equal(t, v1alpha1.RolloutPhaseDegraded, status.Phase)
		assert.Contains(t, status.Message, message)
		assert.Contains(t, events.events, "Warning RolloutAborted: "+message)

		// Without progressDeadlineAbort the Rollout is not aborted.
		ro.Spec.ProgressDeadlineAbort = false
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.False(t, status.Abort)

		// Nor with it, as long as the deadline has not passed.
		ro.Spec.ProgressDeadlineAbort = true
		waiting := conditions.NewRolloutCondition(v1alpha1.RolloutProgressing, corev1.ConditionTrue, conditions.ReplicaSetUpdatedReason, "updated")
		conditions.SetRolloutCondition(&ro.Status, *waiting)
		c, events = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.False(t, status.Abort)
		assert.NotContains(t, fmt.Sprint(events.events), "RolloutAborted")
	})

	t.Run("the pod template changed: what belonged to the version before goes", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		// The status is that of the version before, in the middle of things.
		ro.Status.CurrentPodHash = hashOf(stableRS)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-time.Minute))
		ro.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
		ro.Status.BlueGreen.PrePromotionAnalysisRunStatus = &v1alpha1.RolloutAnalysisRunStatus{Name: "before"}
		ro.Status.BlueGreen.PostPromotionAnalysisRunStatus = &v1alpha1.RolloutAnalysisRunStatus{Name: "after"}
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		c.newStatus.BlueGreen.PrePromotionAnalysisRunStatus = ro.Status.BlueGreen.PrePromotionAnalysisRunStatus
		c.newStatus.BlueGreen.PostPromotionAnalysisRunStatus = ro.Status.BlueGreen.PostPromotionAnalysisRunStatus
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(stableRS)), selecting("active", ro, hashOf(stableRS)))

		assert.Equal(t, hashOf(newRS), status.CurrentPodHash)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.False(t, status.BlueGreen.ScaleUpPreviewCheckPoint)
		assert.Nil(t, status.BlueGreen.PrePromotionAnalysisRunStatus)
		assert.Nil(t, status.BlueGreen.PostPromotionAnalysisRunStatus)

		// A request for a full promotion was for the version before, too.
		ro.Status.PromoteFull = true
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(stableRS)), selecting("active", ro, hashOf(stableRS)))
		assert.False(t, status.PromoteFull)
	})

	t.Run("previewReplicaCount: the pod template changes after the checkpoint was passed", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
		ro.Status.CurrentPodHash = hashOf(stableRS)
		ro.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(stableRS)), selecting("active", ro, hashOf(stableRS)))

		// What the code does, and not what the comment of
		// calculateScaleUpPreviewCheckPoint says: the checkpoint is not
		// reset with the template. resetRolloutStatus sets it to false and
		// the function then answers with the value of the pass before. With
		// the checkpoint the pause before promotion counts as over
		// (TestBlueGreenPauseIsOverOncePreviewCheckPointIsPassed), also for
		// the version that has just been applied.
		assert.True(t, status.BlueGreen.ScaleUpPreviewCheckPoint)
		assert.Equal(t, hashOf(newRS), status.CurrentPodHash)
	})

	t.Run("the active Service has no hash in its selector, in the middle of an update", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-time.Minute))
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, ""))

		// What the code does: an empty active selector is taken for the
		// first deployment, whatever else the status says, and the new
		// version is made the stable one although it waits for a promotion.
		// Upstream issue 4750 describes how a Rollout gets there.
		assert.Empty(t, status.BlueGreen.ActiveSelector)
		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.Empty(t, status.PauseConditions)
		assert.Equal(t, []string{fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Initial deploy", hashOf(newRS))}, events.events)
	})

	t.Run("a full promotion ends the pause before it", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Status.PromoteFull = true
		ro.Status.ControllerPause = true
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-time.Minute))
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		// The active Service is not switched yet.
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))

		assert.Empty(t, status.PauseConditions)
		assert.False(t, status.ControllerPause)
		assert.True(t, status.PromoteFull)
		assert.Equal(t, hashOf(stableRS), status.StableRS)

		// Switched: promoted, as a full promotion.
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))
		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.False(t, status.PromoteFull)
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusFastPromoted), status.Duration.CompletionStatus)
		assert.Equal(t, []string{fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Full promotion requested", hashOf(newRS))}, events.events)
	})

	t.Run("previewReplicaCount: the checkpoint is noted once the preview pods are there and the pause is over", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](3)
		ro.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To(false)
		// The pause was the controller's and someone ended it.
		ro.Status.ControllerPause = true
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.True(t, status.BlueGreen.ScaleUpPreviewCheckPoint)

		// Not while the pause lasts.
		ro.Status.PauseConditions = pausedSince(v1alpha1.PauseReasonBlueGreenPause, now.Add(-time.Minute))
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.False(t, status.BlueGreen.ScaleUpPreviewCheckPoint)
	})

	t.Run("previewReplicaCount: the checkpoint goes when the version becomes the stable one", func(t *testing.T) {
		ro, stableRS, newRS := updating()
		ro.Spec.Strategy.BlueGreen.PreviewReplicaCount = ptr.To[int32](1)
		ro.Status.BlueGreen.ScaleUpPreviewCheckPoint = true
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(newRS)))
		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.False(t, status.BlueGreen.ScaleUpPreviewCheckPoint)

		// It stays while the active Service is not on the new version yet.
		c, _ = passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS})
		status = blueGreenStatusOfPass(t, c, selecting("preview", ro, hashOf(newRS)), selecting("active", ro, hashOf(stableRS)))
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.True(t, status.BlueGreen.ScaleUpPreviewCheckPoint)
	})

	t.Run("the first version: stable in the first pass, although no Service selects it yet", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active", "preview")
		rs := newReplicaSetWithStatus(ro, 0, 0)
		ro.Status = v1alpha1.RolloutStatus{}
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{rs})
		status := blueGreenStatusOfPass(t, c, selecting("preview", ro, ""), selecting("active", ro, ""))
		assert.Equal(t, notAvailable, conditionSaying(status, v1alpha1.RolloutAvailable))
		// The condition that says the ReplicaSet was created is written
		// where it is created, not here.
		assert.Empty(t, conditionSaying(status, v1alpha1.RolloutProgressing))

		assert.Equal(t, hashOf(rs), status.CurrentPodHash)
		assert.Equal(t, hashOf(rs), status.StableRS)
		assert.Empty(t, status.BlueGreen.ActiveSelector)
		assert.Equal(t, "foo=bar", status.Selector)
		assert.Equal(t, &now, status.Duration.RolloutStartedAt)
		assert.Nil(t, c.pendingDurationMetric)
		assert.Contains(t, events.events, fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 1 (%s): Initial deploy", hashOf(rs)))
	})
}

// TestBlueGreenRolloutDropsTheWeightsOfACanary is upstream's
// TestBlueGreenClearsCanaryWeights on the same objects, without its fake
// clientsets. Weights that were recorded while a Rollout was a traffic-routed
// canary name the ReplicaSet that was stable then. Left in the status of a
// Rollout that is blue-green now, they keep that ReplicaSet "referenced", and
// it is never scaled down (upstream issue 4223). So a pass over a blue-green
// Rollout does not carry them over, and the status it saves has none. That a
// pass over a canary Rollout does carry them over is in
// TestAPassStartsFromACopyOfTheStatus.
func TestBlueGreenRolloutDropsTheWeightsOfACanary(t *testing.T) {
	r1 := newBlueGreenRollout("foo", 1, nil, "bar", "")
	r2 := bumpVersion(r1)
	rs1 := newReplicaSetWithStatus(r1, 1, 1)
	rs2 := newReplicaSetWithStatus(r2, 1, 1)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	active := newService("bar", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs2PodHash, 1, 1, 2, 1, false, true, true)
	stale := v1alpha1.TrafficWeights{
		Canary: v1alpha1.WeightDestination{PodTemplateHash: rs1PodHash},
		Stable: v1alpha1.WeightDestination{Weight: 100, PodTemplateHash: rs1PodHash},
	}
	r2.Status.Canary.Weights = stale.DeepCopy()

	c, _ := passContext(t, r2, []*appsv1.ReplicaSet{rs1, rs2}, active)
	assert.Nil(t, c.newStatus.Canary.Weights, "the pass starts from the weights of the canary")
	status := blueGreenStatusOfPass(t, c, nil, active)
	assert.Nil(t, status.Canary.Weights, "the status that is saved has the weights of the canary")
	// The Rollout as it was read still has them: the patch that saves the status takes them out.
	assert.Equal(t, &stale, r2.Status.Canary.Weights)
}

// TestAPassStartsFromACopyOfTheStatus: the status a pass builds carries over
// the restart time, the load balancer entries, the duration and the traffic
// weights of the Rollout, and shares none of the first three with it:
// traffic routers write into the entries of the new status, and if those
// were the Rollout's own, the change would be on both sides of the
// comparison that decides whether the status is saved, and would never be.
func TestAPassStartsFromACopyOfTheStatus(t *testing.T) {
	now := freezeTime(t)
	ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	ro.Status.RestartedAt = &now
	ro.Status.ALB = &v1alpha1.ALBStatus{Ingress: "ingress"}
	ro.Status.ALBs = []v1alpha1.ALBStatus{{Ingress: "first"}, {Ingress: "second"}}
	ro.Status.Canary.Weights = &v1alpha1.TrafficWeights{Canary: v1alpha1.WeightDestination{Weight: 20}}
	started := ro.Status.Duration.RolloutStartedAt.DeepCopy()
	rs := newReplicaSetWithStatus(ro, 1, 1)
	c, _ := passContext(t, ro, []*appsv1.ReplicaSet{rs})

	// Carried over.
	assert.Equal(t, &now, c.newStatus.RestartedAt)
	assert.Equal(t, ro.Status.ALB, c.newStatus.ALB)
	assert.Equal(t, ro.Status.ALBs, c.newStatus.ALBs)
	assert.Equal(t, ro.Status.Duration, c.newStatus.Duration)
	assert.Equal(t, ro.Status.Canary.Weights, c.newStatus.Canary.Weights)
	// Nothing else is: the rest is worked out by the pass.
	assert.Empty(t, c.newStatus.CurrentPodHash)
	assert.Empty(t, c.newStatus.Conditions)
	assert.Empty(t, c.newStatus.StableRS)

	// Not shared.
	c.newStatus.ALB.CanaryTargetGroup.Name = "canary-tg"
	c.newStatus.ALBs[0].CanaryTargetGroup.Name = "canary-tg"
	c.newStatus.ALBs[1].Ingress = "changed"
	c.newStatus.Duration.RolloutStartedAt = nil
	assert.Empty(t, ro.Status.ALB.CanaryTargetGroup.Name)
	assert.Empty(t, ro.Status.ALBs[0].CanaryTargetGroup.Name)
	assert.Equal(t, "second", ro.Status.ALBs[1].Ingress)
	assert.Equal(t, started, ro.Status.Duration.RolloutStartedAt)

	// A Rollout without them gets none.
	bare := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	bare.Status.Duration = nil
	c, _ = passContext(t, bare, []*appsv1.ReplicaSet{rs})
	assert.Nil(t, c.newStatus.ALB)
	assert.Empty(t, c.newStatus.ALBs)
	assert.Nil(t, c.newStatus.Duration)
	assert.Nil(t, c.newStatus.Canary.Weights)

	// The context has the ReplicaSet in the roles the Rollout gives it, and
	// knows a new ReplicaSet that is inside a scale-down delay.
	assert.Same(t, rs, c.newRS)
	assert.False(t, c.newRSWithinDelay)
	delayed := rs.DeepCopy()
	delayed.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = now.Add(time.Minute).UTC().Format(time.RFC3339)
	c, _ = passContext(t, ro, []*appsv1.ReplicaSet{delayed})
	assert.True(t, c.newRSWithinDelay)
	passed := rs.DeepCopy()
	passed.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = now.Add(-time.Minute).UTC().Format(time.RFC3339)
	c, _ = passContext(t, ro, []*appsv1.ReplicaSet{passed})
	assert.False(t, c.newRSWithinDelay)
}
