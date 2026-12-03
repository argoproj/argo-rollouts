package analysis

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// completedRun is a run that ended in the phase so long ago, with the
// ttlStrategy.
func completedRun(f *fixture, name string, phase v1alpha1.AnalysisPhase, ago time.Duration, ttl *v1alpha1.TTLStrategy) *v1alpha1.AnalysisRun {
	completedAt := metav1.NewTime(f.now.Add(-ago))
	return &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault},
		Spec:       v1alpha1.AnalysisRunSpec{TTLStrategy: ttl},
		Status:     v1alpha1.AnalysisRunStatus{Phase: phase, CompletedAt: &completedAt},
	}
}

// TestTimeUntilAnalysisRunTtlExceeded: how long a run that is over has left,
// which is until the first whole second past its time to live: the moment
// from which isAnalysisRunTtlExceeded says yes.
func TestTimeUntilAnalysisRunTtlExceeded(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	after := func(seconds int32) *v1alpha1.TTLStrategy {
		return &v1alpha1.TTLStrategy{SecondsAfterCompletion: ptr.To(seconds)}
	}

	left, ok := timeUntilAnalysisRunTtlExceeded(completedRun(f, "due-later", v1alpha1.AnalysisPhaseSuccessful, 10*time.Second, after(30)))
	assert.True(t, ok)
	assert.Equal(t, 21*time.Second, left)

	// The time to live of the phase counts before the one for any phase.
	failed := &v1alpha1.TTLStrategy{SecondsAfterCompletion: ptr.To(int32(30)), SecondsAfterFailure: ptr.To(int32(100))}
	left, ok = timeUntilAnalysisRunTtlExceeded(completedRun(f, "failed", v1alpha1.AnalysisPhaseFailed, 10*time.Second, failed))
	assert.True(t, ok)
	assert.Equal(t, 91*time.Second, left)

	// At the last moment before it is exceeded, and at the first moment it is.
	almost := completedRun(f, "almost", v1alpha1.AnalysisPhaseError, 30*time.Second+999*time.Millisecond, after(30))
	assert.False(t, isAnalysisRunTtlExceeded(almost))
	left, ok = timeUntilAnalysisRunTtlExceeded(almost)
	assert.True(t, ok)
	assert.Equal(t, time.Millisecond, left)
	exceeded := completedRun(f, "exceeded", v1alpha1.AnalysisPhaseError, 31*time.Second, after(30))
	assert.True(t, isAnalysisRunTtlExceeded(exceeded))
	_, ok = timeUntilAnalysisRunTtlExceeded(exceeded)
	assert.False(t, ok)

	// Runs without a time to live that counts.
	for name, run := range map[string]*v1alpha1.AnalysisRun{
		"no ttlStrategy":       completedRun(f, "a", v1alpha1.AnalysisPhaseSuccessful, time.Second, nil),
		"not completed":        completedRun(f, "b", v1alpha1.AnalysisPhaseRunning, time.Second, after(30)),
		"none for its phase":   completedRun(f, "c", v1alpha1.AnalysisPhaseSuccessful, time.Second, &v1alpha1.TTLStrategy{SecondsAfterFailure: ptr.To(int32(30))}),
		"without a completion": {Spec: v1alpha1.AnalysisRunSpec{TTLStrategy: after(30)}, Status: v1alpha1.AnalysisRunStatus{Phase: v1alpha1.AnalysisPhaseError}},
	} {
		_, ok := timeUntilAnalysisRunTtlExceeded(run)
		assert.False(t, ok, name)
	}
}

// TestCompletedRunComesBackWhenItsTtlIsUp: nothing but its time to live makes
// the controller look at a run that is over, so the controller asks to see
// the run again when the time is up. It asks for nothing when the run has no
// time to live, when it is deleted in this reconcile, and when it is already
// marked for deletion.
func TestCompletedRunComesBackWhenItsTtlIsUp(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	ttl := &v1alpha1.TTLStrategy{SecondsAfterCompletion: ptr.To(int32(30))}
	requeues := func(run *v1alpha1.AnalysisRun) int {
		c.reconcileAnalysisRun(run)
		f.enqueuedObjectMutex.Lock()
		defer f.enqueuedObjectMutex.Unlock()
		return f.enqueuedObjects[run.Namespace+"/"+run.Name]
	}

	assert.Equal(t, 1, requeues(completedRun(f, "due-later", v1alpha1.AnalysisPhaseSuccessful, 10*time.Second, ttl)))
	assert.Empty(t, f.deleted)

	assert.Equal(t, 0, requeues(completedRun(f, "no-ttl", v1alpha1.AnalysisPhaseSuccessful, 10*time.Second, nil)))

	assert.Equal(t, 0, requeues(completedRun(f, "exceeded", v1alpha1.AnalysisPhaseSuccessful, time.Minute, ttl)))
	assert.Len(t, f.deleted, 1)

	going := completedRun(f, "going", v1alpha1.AnalysisPhaseSuccessful, 10*time.Second, ttl)
	now := metav1.NewTime(f.now)
	going.DeletionTimestamp = &now
	assert.Equal(t, 0, requeues(going))
}

// TestRefusedRunIsCompleted: a run that the controller refuses to work on is
// over, and has the time at which it was refused as its completion time, so
// that its time to live counts from there. A run without it never expires.
func TestRefusedRunIsCompleted(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	// A run without metrics is refused.
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: "refused", Namespace: metav1.NamespaceDefault},
		Spec:       v1alpha1.AnalysisRunSpec{TTLStrategy: &v1alpha1.TTLStrategy{SecondsAfterCompletion: ptr.To(int32(30))}},
	}

	newRun := c.reconcileAnalysisRun(run)

	assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
	assert.NotEmpty(t, newRun.Status.Message)
	require.NotNil(t, newRun.Status.CompletedAt, "a refused run has no completion time")
	assert.True(t, newRun.Status.CompletedAt.Time.Equal(f.now))
	left, ok := timeUntilAnalysisRunTtlExceeded(newRun)
	assert.True(t, ok, "a refused run has no time to live")
	assert.Equal(t, 31*time.Second, left)

	// A completion time that is there is kept.
	earlier := metav1.NewTime(f.now.Add(-time.Hour))
	again := c.refuseAnalysisRun(&v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: "refused-before", Namespace: metav1.NamespaceDefault},
		Status:     v1alpha1.AnalysisRunStatus{CompletedAt: &earlier},
	}, "still not possible")
	assert.True(t, again.Status.CompletedAt.Time.Equal(earlier.Time))
	assert.Equal(t, "still not possible", again.Status.Message)
}
