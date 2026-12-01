//go:build e2e
// +build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	jobprovider "github.com/argoproj/argo-rollouts/metricproviders/job"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Component tests of the Job metric provider, as in job_provider_test.go,
// that assert what the provider should do and does not. Each is held back as
// a known failure; the unit tests of metricproviders/job pin what the code
// does today.

// Garbage collection is asked for one metric, with that metric's limit, and
// should delete the oldest Jobs of that metric only. A Job of another metric
// of the same run, which may still be measuring, has to stay.
func TestJobProviderGarbageCollectsTheJobsOfItsMetricOnly(t *testing.T) {
	fixtures.KnownFailure(t, "garbage collection of one metric deletes the Jobs of another metric of the same run (fix plan to be written)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "collects-its-own")
	client, writes := s.RecordingKubeClient()
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), client, jobs, pods, "", false)

	// The Job of metric b is the oldest; then two Jobs of metric a, a second apart.
	names := createJobsASecondApart(s, p, run, suspendedJobMetric("b"), suspendedJobMetric("a"), suspendedJobMetric("a"))
	b, a := names[:1], names[1:]
	require.Equal(t, []string{string(run.UID) + ".b.1", string(run.UID) + ".a.1", string(run.UID) + ".a.2"}, names)
	assert.Len(t, writes.Take(), 3)
	for _, name := range names {
		jobListedOnce(s, jobs, ns, name)
	}

	require.NoError(t, p.GarbageCollect(run, suspendedJobMetric("a"), 1))
	assert.Equal(t, []string{"delete jobs/" + a[0]}, writes.Take())
	jobGone(s, a[0])
	if job := s.FindJob(b[0]); assert.NotNil(t, job, "the Job of metric b was deleted") {
		assert.Nil(t, job.DeletionTimestamp, "the Job of metric b is being deleted")
	}
	assert.NotNil(t, s.FindJob(a[1]), "the newest Job of metric a was deleted")
}

// A Job that has the name of the measurement's Job and no controller is not
// the run's Job. Run should end the measurement in Error, as it does for a
// Job that another run controls, and not panic: through the controller a
// panic of Run ends the controller's process.
func TestJobProviderRunNextToAJobOfItsNameWithoutAController(t *testing.T) {
	fixtures.KnownFailure(t, "a Job of the run's name without a controller owner makes Run panic (fix plan to be written)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "no-controller")
	client, writes := s.RecordingKubeClient()
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), client, jobs, pods, "", false)
	name := string(run.UID) + ".check.1"
	createSuspendedJob(s, ns, name, map[string]string{"analysisrun.argoproj.io/uid": string(run.UID)})

	measurement := p.Run(run, suspendedJobMetric("check"))
	assert.Equal(t, rov1.AnalysisPhaseError, measurement.Phase)
	assert.Equal(t, `jobs.batch "`+name+`" already exists`, measurement.Message)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Nil(t, measurement.Metadata)
	assert.Equal(t, []string{"create jobs/" + name + " -> 409"}, writes.Take())
}

// With a job namespace, the Jobs have no owner, and the label of the run's
// UID is what says whose a Job is. A Job of the measurement's name there
// that is labelled with another run's UID is not this run's: Run should end
// the measurement in Error, and not take that Job as its own.
func TestJobProviderInAJobNamespaceTakesNoJobOfAnotherRun(t *testing.T) {
	fixtures.KnownFailure(t, "with a job namespace set, a Job of the measurement's name labelled with another run's UID is adopted (fix plan to be written)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	jobNamespace := s.SecondNamespace()
	run := jobProviderRun(s, "job-namespace")
	jobs, pods := jobProviderListers(s, jobNamespace)
	p := jobprovider.NewJobProvider(jobProviderLog(t), s.KubeClient(), jobs, pods, jobNamespace, false)
	name := string(run.UID) + ".check.1"
	createSuspendedJob(s, jobNamespace, name, map[string]string{"analysisrun.argoproj.io/uid": "the-uid-of-another-run"})

	measurement := p.Run(run, suspendedJobMetric("check"))
	assert.Equal(t, rov1.AnalysisPhaseError, measurement.Phase)
	assert.Equal(t, `jobs.batch "`+name+`" already exists`, measurement.Message)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Nil(t, measurement.Metadata)
	job, err := s.KubeClient().BatchV1().Jobs(jobNamespace).Get(s.Context, name, metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "the-uid-of-another-run", job.Labels["analysisrun.argoproj.io/uid"])
}
