//go:build e2e
// +build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	kubeinformers "k8s.io/client-go/informers"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"

	jobprovider "github.com/argoproj/argo-rollouts/metricproviders/job"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These are component tests of the Job metric provider: the provider is
// built here as the analysis controller builds it, with a client and with
// listers that informers fill, and its methods are called as the controller
// calls them. The AnalysisRun it measures for is a real object of another
// instance, which no controller reconciles, so that a Job can have it as its
// owner. The Jobs are suspended: the Job controller makes no Pods for them,
// so nothing is pulled or scheduled, and a Job never gets the condition
// Complete or Failed that the analysis controller of the e2e tests looks
// for.
//
// What the provider decides with values (the Job, its name, which Jobs
// garbage collection deletes, what Resume makes of a Job) is tested in
// metricproviders/job. These tests are about what only a cluster shows: the
// Job as the API server stores it, a name that is taken, a write that is
// refused, a Job that is not there, and the deletes. What they stand for
// among the unit tests of that package is in test/migration-ledger.yaml.

// jobProviderLog is the logger the provider gets: it writes into the output
// of the test.
func jobProviderLog(t *testing.T) log.Entry {
	logger := log.New()
	logger.SetOutput(t.Output())
	return *log.NewEntry(logger).WithField("test", t.Name())
}

// jobProviderListers returns the Job and Pod listers that the controller
// gives the provider: informers for the namespace, for Jobs and Pods that
// have the label of a run's UID (controller/options.go), which have synced.
// They read as the test does, whatever client the provider writes with.
func jobProviderListers(s *fixtures.Test, namespace string) (batchlisters.JobLister, corelisters.PodLister) {
	s.T().Helper()
	factory := kubeinformers.NewSharedInformerFactoryWithOptions(s.KubeClient(), 0,
		kubeinformers.WithNamespace(namespace),
		kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
			options.LabelSelector = jobprovider.AnalysisRunUIDLabelKey
		}))
	jobs, pods := factory.Batch().V1().Jobs(), factory.Core().V1().Pods()
	jobInformer, podInformer := jobs.Informer(), pods.Informer()
	stop := make(chan struct{})
	s.T().Cleanup(func() { close(stop) })
	factory.Start(stop)
	require.True(s.T(), cache.WaitForCacheSync(stop, jobInformer.HasSynced, podInformer.HasSynced), "the informers for Jobs and Pods did not sync")
	return jobs.Lister(), pods.Lister()
}

// jobProviderRun creates an AnalysisRun of another instance and returns it
// as the API server has it, with its UID. Its own metric is never measured.
func jobProviderRun(s *fixtures.Test, name string) *rov1.AnalysisRun {
	s.T().Helper()
	s.ApplyManifestsOfAnotherInstance(analysisRun(name, "metrics:"+jobMetric("check", "true")))
	return s.GetAnalysisRunByName(name)
}

// suspendedJobMetric is a Job metric whose Job is suspended.
func suspendedJobMetric(name string) rov1.Metric {
	return rov1.Metric{Name: name, Provider: rov1.MetricProvider{Job: &rov1.JobMetric{Spec: batchv1.JobSpec{
		Suspend:      ptr.To(true),
		BackoffLimit: ptr.To(int32(0)),
		Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    []corev1.Container{{Name: "main", Image: "alpine:3.8", Command: []string{"true"}}},
		}},
	}}}}
}

// createSuspendedJob creates, with the test's own client, a suspended Job
// that the provider did not make.
func createSuspendedJob(s *fixtures.Test, namespace, name string, labels map[string]string, owners ...metav1.OwnerReference) *batchv1.Job {
	s.T().Helper()
	metric := suspendedJobMetric("unused")
	job, err := s.KubeClient().BatchV1().Jobs(namespace).Create(s.Context, &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: labels, OwnerReferences: owners},
		Spec:       metric.Provider.Job.Spec,
	}, metav1.CreateOptions{})
	require.NoError(s.T(), err)
	return job
}

// controllerOf is the controller owner reference to the run that the
// provider gives its Jobs.
func controllerOf(run *rov1.AnalysisRun) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "AnalysisRun",
		Name:               run.Name,
		UID:                run.UID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}
}

// jobsOfRun are the names of the Jobs the API server has with the label of
// the run's UID.
func jobsOfRun(s *fixtures.Test, namespace string, run *rov1.AnalysisRun) []string {
	s.T().Helper()
	list, err := s.KubeClient().BatchV1().Jobs(namespace).List(s.Context, metav1.ListOptions{LabelSelector: jobprovider.AnalysisRunUIDLabelKey + "=" + string(run.UID)})
	require.NoError(s.T(), err)
	names := []string{}
	for _, job := range list.Items {
		names = append(names, job.Name)
	}
	return names
}

// jobListedOnce waits until the lister has the Job.
func jobListedOnce(s *fixtures.Test, jobs batchlisters.JobLister, namespace, name string) {
	s.T().Helper()
	require.Eventually(s.T(), func() bool {
		_, err := jobs.Jobs(namespace).Get(name)
		return err == nil
	}, 30*time.Second, 50*time.Millisecond, "the lister does not get Job %s", name)
}

// jobGone waits until the API server has no Job of that name.
func jobGone(s *fixtures.Test, name string) {
	s.T().Helper()
	require.Eventually(s.T(), func() bool { return s.FindJob(name) == nil }, fixtures.E2EWaitTimeout, 100*time.Millisecond, "Job %s is still there", name)
}

// The first measurement creates the Job of the metric in the run's
// namespace, as the API server stores it: named <run UID>.<metric>.1, with
// the run as its controller, the label of the run's UID, the labels and
// annotations of job.metadata and the three annotations of the run. A second
// Run for the same measurement finds the Job it made and goes on with it. A
// Job of that name that another run controls is not taken: that is an Error.
// A long metric name is cut so that the API server takes the name.
func TestJobProviderCreatesTheJobOfAMeasurement(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "creates")
	other := jobProviderRun(s, "other")
	client, writes := s.RecordingKubeClient()
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), client, jobs, pods, "", false)

	metric := suspendedJobMetric("check")
	metric.Provider.Job.Metadata = metav1.ObjectMeta{Labels: map[string]string{"foo-label": "bar"}, Annotations: map[string]string{"foo-annotation": "bar"}}
	name := string(run.UID) + ".check.1"
	measurement := p.Run(run, metric)
	assert.Equal(t, rov1.AnalysisPhaseRunning, measurement.Phase)
	assert.Empty(t, measurement.Message)
	assert.NotNil(t, measurement.StartedAt)
	assert.Equal(t, measurement.StartedAt, measurement.ResumeAt, "the first look is at once")
	assert.Nil(t, measurement.FinishedAt)
	assert.Equal(t, map[string]string{jobprovider.JobNameKey: name, jobprovider.JobNamespaceKey: ns}, measurement.Metadata)
	assert.Equal(t, []string{"create jobs"}, writes.Take())

	stored := s.FindJob(name)
	require.NotNil(t, stored, "no Job %s", name)
	assert.Equal(t, []metav1.OwnerReference{controllerOf(run)}, stored.OwnerReferences)
	for key, value := range map[string]string{"analysisrun.argoproj.io/uid": string(run.UID), "foo-label": "bar"} {
		assert.Equal(t, value, stored.Labels[key], "label %s", key)
	}
	for key, value := range map[string]string{
		"analysisrun.argoproj.io/name":        run.Name,
		"analysisrun.argoproj.io/namespace":   ns,
		"analysisrun.argoproj.io/metric-name": "check",
		"foo-annotation":                      "bar",
	} {
		assert.Equal(t, value, stored.Annotations[key], "annotation %s", key)
	}
	assert.Equal(t, string(run.UID), stored.Spec.Template.Labels["analysisrun.argoproj.io/uid"])
	assert.Equal(t, ptr.To(true), stored.Spec.Suspend)

	// The same measurement again: the name is taken by the run's own Job, which is taken as it is.
	again := p.Run(run, metric)
	assert.Equal(t, rov1.AnalysisPhaseRunning, again.Phase)
	assert.Empty(t, again.Message)
	assert.Nil(t, again.FinishedAt)
	assert.Equal(t, map[string]string{jobprovider.JobNameKey: name, jobprovider.JobNamespaceKey: ns}, again.Metadata)
	assert.Equal(t, []string{"create jobs -> 409"}, writes.Take())
	assert.Equal(t, []string{name}, jobsOfRun(s, ns, run))

	// The name of the first measurement of the metric "taken" is the name of a Job that the other run
	// controls.
	taken := string(run.UID) + ".taken.1"
	createSuspendedJob(s, ns, taken, map[string]string{"analysisrun.argoproj.io/uid": string(other.UID)}, controllerOf(other))
	refused := p.Run(run, suspendedJobMetric("taken"))
	assert.Equal(t, rov1.AnalysisPhaseError, refused.Phase)
	assert.Equal(t, `jobs.batch "`+taken+`" already exists`, refused.Message)
	assert.NotNil(t, refused.FinishedAt)
	assert.Nil(t, refused.Metadata)
	assert.Equal(t, []string{"create jobs -> 409"}, writes.Take())
	if job := s.FindJob(taken); assert.NotNil(t, job) {
		assert.Equal(t, []metav1.OwnerReference{controllerOf(other)}, job.OwnerReferences)
	}

	// A metric name of 40 characters: the name is cut to 63 characters, and the API server takes it.
	const long = "a-metric-name-of-forty-characters-long-x"
	require.Len(t, long, 40)
	cut := string(run.UID) + "." + long[:24] + ".1"
	require.Len(t, cut, 63)
	measurement = p.Run(run, suspendedJobMetric(long))
	assert.Equal(t, rov1.AnalysisPhaseRunning, measurement.Phase, measurement.Message)
	assert.Equal(t, cut, measurement.Metadata[jobprovider.JobNameKey])
	assert.Equal(t, []string{"create jobs"}, writes.Take())
	if job := s.FindJob(cut); assert.NotNil(t, job) {
		assert.Equal(t, long, job.Annotations["analysisrun.argoproj.io/metric-name"])
	}
}

// Terminate deletes the Job of the measurement and ends the measurement as
// Inconclusive. A Job that is not there any more is no error: the
// measurement ends the same way.
func TestJobProviderTerminatesTheJobOfAMeasurement(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "terminates")
	client, writes := s.RecordingKubeClient()
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), client, jobs, pods, "", false)
	metric := suspendedJobMetric("check")
	name := string(run.UID) + ".check.1"

	measurement := p.Run(run, metric)
	require.Equal(t, rov1.AnalysisPhaseRunning, measurement.Phase, measurement.Message)
	assert.Equal(t, []string{"create jobs"}, writes.Take())

	terminated := p.Terminate(run, metric, measurement)
	assert.Equal(t, rov1.AnalysisPhaseInconclusive, terminated.Phase)
	assert.Empty(t, terminated.Message)
	assert.NotNil(t, terminated.FinishedAt)
	assert.Equal(t, measurement.Metadata, terminated.Metadata)
	assert.Equal(t, []string{"delete jobs/" + name}, writes.Take())
	// The delete is in the foreground; a suspended Job has no Pods to wait for.
	jobGone(s, name)

	// Again, now that the Job is gone.
	again := p.Terminate(run, metric, measurement)
	assert.Equal(t, rov1.AnalysisPhaseInconclusive, again.Phase)
	assert.Empty(t, again.Message)
	assert.NotNil(t, again.FinishedAt)
	assert.Equal(t, []string{"delete jobs/" + name + " -> 404"}, writes.Take())

	// A measurement whose metadata has the name of its Job and no namespace,
	// as those recorded before the namespace was written there (#3350): the
	// Job is the one in the run's namespace.
	second := suspendedJobMetric("second")
	secondName := string(run.UID) + ".second.1"
	made := p.Run(run, second)
	require.Equal(t, rov1.AnalysisPhaseRunning, made.Phase, made.Message)
	assert.Equal(t, []string{"create jobs"}, writes.Take())
	nameOnly := made.DeepCopy()
	nameOnly.Metadata = map[string]string{jobprovider.JobNameKey: secondName}
	ended := p.Terminate(run, second, *nameOnly)
	assert.Equal(t, rov1.AnalysisPhaseInconclusive, ended.Phase, ended.Message)
	assert.Equal(t, []string{"delete jobs/" + secondName}, writes.Take())
	jobGone(s, secondName)
}

// Terminate deletes the Job in the foreground: its Pods go with it, where
// Pods left without their Job would run on. The Job here runs; the Job
// controller makes its Pod, which stops at once when it is deleted.
func TestJobProviderTerminateDeletesThePodsOfTheJob(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "pods")
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), s.KubeClient(), jobs, pods, "", false)
	metric := suspendedJobMetric("sleeps")
	metric.Provider.Job.Spec.Suspend = nil
	metric.Provider.Job.Spec.Template.Spec.TerminationGracePeriodSeconds = ptr.To[int64](0)
	metric.Provider.Job.Spec.Template.Spec.Containers[0].Command = []string{"sleep", "600"}
	name := string(run.UID) + ".sleeps.1"
	podsOfJob := func() []string {
		list, err := s.KubeClient().CoreV1().Pods(ns).List(s.Context, metav1.ListOptions{LabelSelector: "job-name=" + name})
		require.NoError(t, err)
		names := []string{}
		for _, pod := range list.Items {
			names = append(names, pod.Name)
		}
		return names
	}

	measurement := p.Run(run, metric)
	require.Equal(t, rov1.AnalysisPhaseRunning, measurement.Phase, measurement.Message)
	require.Eventually(t, func() bool { return len(podsOfJob()) > 0 }, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the Job has no Pod")

	terminated := p.Terminate(run, metric, measurement)
	assert.Equal(t, rov1.AnalysisPhaseInconclusive, terminated.Phase, terminated.Message)
	jobGone(s, name)
	assert.Empty(t, podsOfJob(), "Pods of the Job are left")
}

// With a kubeconfig of its own for the Jobs, the provider makes Jobs that
// have no owner, for the run is in another cluster; the label of the run's
// UID says whose a Job is. The kubeconfig here is the test's own, so the Job
// is in the run's namespace of this cluster.
func TestJobProviderWithAJobKubeconfigMakesJobsWithoutAnOwner(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "own-kubeconfig")
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), s.KubeClient(), jobs, pods, "", true)
	name := string(run.UID) + ".check.1"

	measurement := p.Run(run, suspendedJobMetric("check"))
	require.Equal(t, rov1.AnalysisPhaseRunning, measurement.Phase, measurement.Message)
	assert.Equal(t, map[string]string{jobprovider.JobNameKey: name, jobprovider.JobNamespaceKey: ns}, measurement.Metadata)
	if stored := s.FindJob(name); assert.NotNil(t, stored, "no Job %s", name) {
		assert.Empty(t, stored.OwnerReferences)
		assert.Equal(t, string(run.UID), stored.Labels[jobprovider.AnalysisRunUIDLabelKey])
	}
}

// A create or a delete that the API server refuses is a measurement in
// Error, with the refusal as its message. The user here may do nothing.
func TestJobProviderCallsThatAreRefused(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "refused")
	jobs, pods := jobProviderListers(s, ns)
	const user = "job-provider-nobody"
	p := jobprovider.NewJobProvider(jobProviderLog(t), s.KubeClientAs(user), jobs, pods, "", false)
	metric := suspendedJobMetric("check")

	measurement := p.Run(run, metric)
	assert.Equal(t, rov1.AnalysisPhaseError, measurement.Phase)
	assert.True(t, strings.HasPrefix(measurement.Message, `jobs.batch is forbidden: User "`+user+`" cannot create resource "jobs" in API group "batch" in the namespace "`+ns+`"`), measurement.Message)
	assert.NotNil(t, measurement.StartedAt)
	assert.NotNil(t, measurement.FinishedAt)
	assert.Nil(t, measurement.Metadata)
	assert.Empty(t, jobsOfRun(s, ns, run), "a Job was made")

	// A Job that the test made, which the provider may not delete.
	name := string(run.UID) + ".check.1"
	createSuspendedJob(s, ns, name, map[string]string{"analysisrun.argoproj.io/uid": string(run.UID)}, controllerOf(run))
	running := rov1.Measurement{Phase: rov1.AnalysisPhaseRunning, StartedAt: measurement.StartedAt, Metadata: map[string]string{jobprovider.JobNameKey: name, jobprovider.JobNamespaceKey: ns}}
	terminated := p.Terminate(run, metric, running)
	assert.Equal(t, rov1.AnalysisPhaseError, terminated.Phase)
	assert.True(t, strings.HasPrefix(terminated.Message, `jobs.batch "`+name+`" is forbidden: User "`+user+`" cannot delete resource "jobs" in API group "batch" in the namespace "`+ns+`"`), terminated.Message)
	assert.NotNil(t, terminated.FinishedAt)
	if job := s.FindJob(name); assert.NotNil(t, job, "the Job was deleted") {
		assert.Nil(t, job.DeletionTimestamp, "the Job is being deleted")
	}
}

// Garbage collection deletes the oldest Jobs of the run, oldest first, until
// the limit is left. The API server sets creationTimestamp in whole
// seconds; the measurements here are made a second apart so that their
// Jobs have an order.
func TestJobProviderGarbageCollectsTheOldestJobs(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	run := jobProviderRun(s, "collects")
	client, writes := s.RecordingKubeClient()
	jobs, pods := jobProviderListers(s, ns)
	p := jobprovider.NewJobProvider(jobProviderLog(t), client, jobs, pods, "", false)
	metric := suspendedJobMetric("check")

	names := createJobsASecondApart(s, p, run, metric, metric, metric)
	require.Equal(t, []string{string(run.UID) + ".check.1", string(run.UID) + ".check.2", string(run.UID) + ".check.3"}, names)
	assert.Equal(t, []string{"create jobs", "create jobs", "create jobs"}, writes.Take())
	for _, name := range names {
		jobListedOnce(s, jobs, ns, name)
	}

	require.NoError(t, p.GarbageCollect(run, metric, 1))
	assert.Equal(t, []string{"delete jobs/" + names[0], "delete jobs/" + names[1]}, writes.Take())
	jobGone(s, names[0])
	jobGone(s, names[1])
	assert.NotNil(t, s.FindJob(names[2]), "the newest Job was deleted")

	// Nothing more to delete once the lister has caught up.
	require.Eventually(t, func() bool {
		listed, err := jobs.Jobs(ns).List(labels.Everything())
		return err == nil && len(listed) == 1
	}, 30*time.Second, 50*time.Millisecond, "the lister still has the deleted Jobs")
	require.NoError(t, p.GarbageCollect(run, metric, 1))
	assert.Empty(t, writes.Take())
}

// createJobsASecondApart has the provider make the Job of a measurement of
// each metric in turn, the next one only once a second has passed since the
// last one was created, and returns their names, oldest first. A metric that
// is in the list again is measured again: its result counts the
// measurements before. It fails the test when the API server gives two Jobs
// the same creationTimestamp, which a clock of the API server behind the
// test's could do.
func createJobsASecondApart(s *fixtures.Test, p *jobprovider.JobProvider, run *rov1.AnalysisRun, metrics ...rov1.Metric) []string {
	s.T().Helper()
	var names []string
	var created []metav1.Time
	counts := map[string]int32{}
	for i, metric := range metrics {
		if i > 0 {
			last := created[i-1].Time
			require.Eventually(s.T(), func() bool { return time.Since(last) > time.Second }, 10*time.Second, 50*time.Millisecond)
		}
		withResults := run.DeepCopy()
		withResults.Status.MetricResults = []rov1.MetricResult{{Name: metric.Name, Count: counts[metric.Name]}}
		counts[metric.Name]++
		measurement := p.Run(withResults, metric)
		require.Equal(s.T(), rov1.AnalysisPhaseRunning, measurement.Phase, measurement.Message)
		name := measurement.Metadata[jobprovider.JobNameKey]
		job := s.FindJob(name)
		require.NotNil(s.T(), job, "no Job %s", name)
		if i > 0 {
			require.True(s.T(), created[i-1].Before(&job.CreationTimestamp), "Job %s was created at %v, not after the one before it (%v)", name, job.CreationTimestamp, created[i-1])
		}
		names = append(names, name)
		created = append(created, job.CreationTimestamp)
	}
	return names
}
