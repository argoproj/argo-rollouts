//go:build e2e
// +build e2e

package e2e

// CreateWithCollisionCounter of utils/analysis against a real API server.
// The Rollout and Experiment controllers create their AnalysisRuns through it:
// when the name is taken, the run that has it is taken back if it has not
// ended, is equal to the one asked for and has the same controller; otherwise
// the name gets ".1", ".2" and so on. The unit table of the package
// (TestCreateWithCollisionCounterTakesOrNumbersARun) calls the function behind
// it with the create and the get as functions; this test calls the exported
// function with a real client, which is the only place where the get of a
// numbered name is made with the client.

import (
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
)

func TestCreateWithCollisionCounterNumbersAndTakesBackRuns(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()

	// The owner is a Rollout that no controller acts on, and the runs carry the
	// instance ID of no controller, so that nothing but the test touches them.
	// The AnalysisRun CRD has no status subresource: a run is created with the
	// phase the test gives it.
	s.ApplyManifestsOfAnotherInstance(pluginRollout("owner", ""))
	owner := pluginGetRollout(s, "owner")
	controller := *metav1.NewControllerRef(owner, rov1.SchemeGroupVersion.WithKind("Rollout"))
	run := func(name string, phase rov1.AnalysisPhase) *rov1.AnalysisRun {
		return &rov1.AnalysisRun{
			ObjectMeta: metav1.ObjectMeta{
				Name:            name,
				Namespace:       s.Namespace(),
				Labels:          map[string]string{rov1.LabelKeyControllerInstanceID: fixtures.InstanceIDOfNoController()},
				OwnerReferences: []metav1.OwnerReference{controller},
			},
			Spec: rov1.AnalysisRunSpec{Metrics: []rov1.Metric{{
				Name:     "check",
				Provider: rov1.MetricProvider{Web: &rov1.WebMetric{URL: "http://127.0.0.1:1/nothing-asks"}},
			}}},
			Status: rov1.AnalysisRunStatus{Phase: phase},
		}
	}
	runs := s.RolloutsClient().ArgoprojV1alpha1().AnalysisRuns(s.Namespace())
	stored := func(name string, phase rov1.AnalysisPhase) *rov1.AnalysisRun {
		created, err := runs.Create(s.Context, run(name, phase), metav1.CreateOptions{})
		require.NoError(t, err)
		require.Equal(t, phase, created.Status.Phase, "the API server keeps the phase of a run it creates")
		return created
	}
	clients, writes := s.RecordingClients()
	create := func(name string) (*rov1.AnalysisRun, error) {
		return analysisutil.CreateWithCollisionCounter(log.WithField("test", t.Name()), clients.Rollouts.ArgoprojV1alpha1().AnalysisRuns(s.Namespace()), *run(name, ""))
	}

	// The name and the next one are taken by runs that have ended: the run is
	// created under the name after those.
	stored("ended", rov1.AnalysisPhaseFailed)
	stored("ended.1", rov1.AnalysisPhaseSuccessful)
	created, err := create("ended")
	require.NoError(t, err)
	assert.Equal(t, "ended.2", created.Name)
	assert.Equal(t, []string{"create analysisruns -> 409", "create analysisruns -> 409", "create analysisruns"}, writes.Take())

	// The name is taken by a run that has ended and the next one by a run of
	// the same controller that is still running: that run is taken back. It is
	// the run under the numbered name that is looked at, not the first.
	stored("again", rov1.AnalysisPhaseFailed)
	running := stored("again.1", rov1.AnalysisPhaseRunning)
	takenBack, err := create("again")
	require.NoError(t, err)
	assert.Equal(t, "again.1", takenBack.Name)
	assert.Equal(t, running.UID, takenBack.UID)
	assert.Equal(t, []string{"create analysisruns -> 409", "create analysisruns -> 409"}, writes.Take())

	// A free name: one create, and the run is there.
	free, err := create("free")
	require.NoError(t, err)
	assert.Equal(t, "free", free.Name)
	assert.Equal(t, []string{"create analysisruns"}, writes.Take())
	_, err = runs.Get(s.Context, "free", metav1.GetOptions{})
	assert.NoError(t, err)
}
