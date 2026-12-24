package job

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	kubeinformers "k8s.io/client-go/informers"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	kubetesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

var noResyncPeriodFunc = func() time.Duration { return 0 }

func newTestJobProvider(objects ...runtime.Object) *JobProvider {
	logCtx := log.NewEntry(log.New())
	kubeclient := k8sfake.NewSimpleClientset(objects...)
	k8sI := kubeinformers.NewSharedInformerFactory(kubeclient, noResyncPeriodFunc())
	jobInformer := k8sI.Batch().V1().Jobs().Informer()
	podInformer := k8sI.Core().V1().Pods().Informer()

	ctx, cancel := context.WithCancel(context.Background())
	go jobInformer.Run(ctx.Done())
	go podInformer.Run(ctx.Done())
	cache.WaitForCacheSync(ctx.Done(), jobInformer.HasSynced, podInformer.HasSynced)
	cancel()

	jobLister := k8sI.Batch().V1().Jobs().Lister()
	podLister := k8sI.Core().V1().Pods().Lister()
	return NewJobProvider(*logCtx, kubeclient, jobLister, podLister, "", false)
}

func newRunWithJobMetric() *v1alpha1.AnalysisRun {
	run := v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("dummyuid"),
			Name:      "dummyrun",
			Namespace: "dummynamespace",
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "dummymetric",
					Provider: v1alpha1.MetricProvider{
						Job: &v1alpha1.JobMetric{
							Spec: batchv1.JobSpec{
								Template: corev1.PodTemplateSpec{
									Spec: corev1.PodSpec{
										Containers: []corev1.Container{
											{
												Name: "dummy",
												Command: []string{
													"dosomething",
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	return &run
}

func newJob(run *v1alpha1.AnalysisRun, jobType batchv1.JobConditionType) *batchv1.Job {
	job := batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "dummyrun-metric-abc123",
			Namespace: "dummynamespace",
			Annotations: map[string]string{
				AnalysisRunNameAnnotationKey:   run.Name,
				AnalysisRunMetricAnnotationKey: run.Spec.Metrics[0].Name,
			},
			Labels: map[string]string{
				AnalysisRunUIDLabelKey: string(run.UID),
			},
		},
		Status: batchv1.JobStatus{},
	}
	if jobType != "" {
		job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
			Type: jobType,
		})
	}
	return &job
}

func newRunningMeasurement(jobName string) v1alpha1.Measurement {
	now := metav1.Now()
	measurement := v1alpha1.Measurement{
		StartedAt: &now,
		Phase:     v1alpha1.AnalysisPhaseRunning,
		Metadata: map[string]string{
			JobNameKey: jobName,
		},
	}
	return measurement
}

func TestType(t *testing.T) {
	p := newTestJobProvider()
	assert.Equal(t, ProviderType, p.Type())
}

func TestRun(t *testing.T) {
	ctx := context.Background()
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	metric := run.Spec.Metrics[0]
	metricsMetadata := p.GetMetadata(metric)
	assert.Nil(t, metricsMetadata)
	providerJobMetadataLabels := map[string]string{
		"foo-label": "bar",
	}
	providerJobMetadataAnnotations := map[string]string{
		"foo-annotation": "bar",
	}
	metric.Provider.Job.Metadata = metav1.ObjectMeta{
		Labels:      providerJobMetadataLabels,
		Annotations: providerJobMetadataAnnotations,
	}

	measurement := p.Run(run, metric)

	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, measurement.Phase)
	assert.NotNil(t, measurement.StartedAt)
	assert.Nil(t, measurement.FinishedAt)

	expectedName := fmt.Sprintf("%s.%s.1", run.UID, metric.Name)
	assert.Equal(t, expectedName, measurement.Metadata[JobNameKey])

	// Ensure the job was created with the right name in the right namespace with
	// right ownership reference and right label
	jobs, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)
	assert.Equal(t, expectedName, jobs.Items[0].Name)
	assert.Equal(t, string(run.UID), jobs.Items[0].ObjectMeta.Labels[AnalysisRunUIDLabelKey])
	for labelKey, labelVal := range providerJobMetadataLabels {
		assert.Equal(t, labelVal, jobs.Items[0].ObjectMeta.Labels[labelKey])
	}
	for annotationKey, annotationVal := range providerJobMetadataAnnotations {
		assert.Equal(t, annotationVal, jobs.Items[0].ObjectMeta.Annotations[annotationKey])
	}

	expectedOwnerRef := []metav1.OwnerReference{*metav1.NewControllerRef(run, analysisRunGVK)}
	assert.Equal(t, expectedOwnerRef, jobs.Items[0].ObjectMeta.OwnerReferences)

	// do it again, this time it should bump up the run ID
	run.Status.MetricResults = []v1alpha1.MetricResult{
		{
			Name:  metric.Name,
			Count: 1,
		},
	}
	measurement = p.Run(run, metric)
	expectedName = fmt.Sprintf("%s.%s.2", run.UID, metric.Name)
	assert.Equal(t, expectedName, measurement.Metadata[JobNameKey])
}

func TestRunCreateFail(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	errMsg := "random create failure"

	// The following causes the Create call to fail
	fakeClient := p.kubeclientset.(*k8sfake.Clientset)
	fakeClient.PrependReactor("create", "*", func(action kubetesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, errors.New(errMsg)
	})
	metricsMetadata := p.GetMetadata(run.Spec.Metrics[0])
	assert.Nil(t, metricsMetadata)

	measurement := p.Run(run, run.Spec.Metrics[0])
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.Contains(t, errMsg, measurement.Message)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestRunCreateCollision(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()

	existingJob, err := newMetricJob(run, run.Spec.Metrics[0], p.jobNamespace, p.customJobKubeconfig)
	assert.NoError(t, err)
	fakeClient := p.kubeclientset.(*k8sfake.Clientset)
	fakeClient.Tracker().Add(existingJob)

	measurement := p.Run(run, run.Spec.Metrics[0])
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, measurement.Phase)
	assert.Nil(t, measurement.FinishedAt)
}

// testing happy path for resume function
func TestResumeRunningJob(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, "")
	p := newTestJobProvider(job)
	measurement := newRunningMeasurement(job.Name)
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, measurement.Phase)
	assert.NotNil(t, measurement.ResumeAt)
	assert.Nil(t, measurement.FinishedAt)
}

func TestResumeRunningJobWithFailedPods(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, "")

	job.Spec.Selector = &metav1.LabelSelector{
		MatchLabels: map[string]string{"job-name": job.Name},
	}
	// A pod owned by that job, stuck in ErrImagePull
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "failed-pod",
			Namespace: job.Namespace,
			Labels:    map[string]string{"job-name": job.Name},
		},
		Status: corev1.PodStatus{
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "dummy",
					State: corev1.ContainerState{
						Waiting: &corev1.ContainerStateWaiting{
							Reason:  "ErrImagePull",
							Message: "failed to pull image: not found",
						},
					},
				},
			},
		},
	}

	p := newTestJobProvider(job, pod)
	measurement := newRunningMeasurement(job.Name)
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestResumeRunningJobWithFailedInitContainer(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, "")

	job.Spec.Selector = &metav1.LabelSelector{
		MatchLabels: map[string]string{"job-name": job.Name},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "failed-init-pod",
			Namespace: job.Namespace,
			Labels:    map[string]string{"job-name": job.Name},
		},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "init-dummy",
					State: corev1.ContainerState{
						Waiting: &corev1.ContainerStateWaiting{
							Reason:  "ImagePullBackOff",
							Message: "back-off pulling image: not found",
						},
					},
				},
			},
		},
	}

	p := newTestJobProvider(job, pod)
	measurement := newRunningMeasurement(job.Name)
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestResumeCompletedJob(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, batchv1.JobComplete)
	p := newTestJobProvider(job)
	measurement := newRunningMeasurement(job.Name)
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestResumeFailedJob(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, batchv1.JobFailed)
	p := newTestJobProvider(job)
	measurement := newRunningMeasurement(job.Name)
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseFailed, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestResumeErrorJob(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	measurement := newRunningMeasurement("job-which-does-not-exist")
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, "job.batch \"job-which-does-not-exist\" not found", measurement.Message)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestResumeMeasurementNoMetadata(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	measurement := newRunningMeasurement("")
	measurement.Metadata = nil
	measurement = p.Resume(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, "job metadata reference missing", measurement.Message)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestTerminateMeasurement(t *testing.T) {
	run := newRunWithJobMetric()
	job := newJob(run, "")

	providerWithJob := newTestJobProvider(job)
	providerWithoutJob := newTestJobProvider()

	for _, p := range []*JobProvider{providerWithJob, providerWithoutJob} {

		measurement := newRunningMeasurement(job.Name)
		measurement = p.Terminate(run, run.Spec.Metrics[0], measurement)
		assert.Equal(t, v1alpha1.AnalysisPhaseInconclusive, measurement.Phase)
		assert.NotNil(t, measurement.FinishedAt)
	}
}

func TestTerminateError(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	measurement := newRunningMeasurement("doesnt-matter")

	// cause delete to fail
	errMsg := "random delete error"
	fakeClient := p.kubeclientset.(*k8sfake.Clientset)
	fakeClient.PrependReactor("delete", "*", func(action kubetesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, errors.New(errMsg)
	})

	measurement = p.Terminate(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.Contains(t, measurement.Message, errMsg)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestTerminateMeasurementNoMetadata(t *testing.T) {
	run := newRunWithJobMetric()
	p := newTestJobProvider()
	measurement := newRunningMeasurement("")
	measurement.Metadata = nil
	measurement = p.Terminate(run, run.Spec.Metrics[0], measurement)
	assert.Equal(t, "job metadata reference missing", measurement.Message)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, measurement.Phase)
	assert.NotNil(t, measurement.FinishedAt)
}

func TestGarbageCollect(t *testing.T) {
	ctx := context.Background()
	run := newRunWithJobMetric()
	run.Status.MetricResults = []v1alpha1.MetricResult{
		{
			Name: run.Spec.Metrics[0].Name,
		},
	}
	now := time.Now()
	var objs []runtime.Object
	for i := 0; i < 12; i++ {
		job := newJob(run, batchv1.JobComplete)
		job.Name = fmt.Sprintf("%s-%d", job.Name, i)
		job.CreationTimestamp = metav1.NewTime(now.Add(time.Second * time.Duration(i)))
		objs = append(objs, job)
	}
	p := newTestJobProvider(objs...)
	err := p.GarbageCollect(run, run.Spec.Metrics[0], 10)
	assert.NoError(t, err)
	allJobs, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)
	assert.Len(t, allJobs.Items, 10)
	basename := newJob(run, "").Name

	for i := 0; i < 12; i++ {
		_, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).Get(ctx, fmt.Sprintf("%s-%d", basename, i), metav1.GetOptions{})
		if i < 2 {
			// ensure we deleted the oldest
			assert.True(t, k8serrors.IsNotFound(err))
		} else {
			assert.NoError(t, err)
		}
	}
}

func TestJobNameWithin63characters(t *testing.T) {
	ctx := context.Background()
	p := newTestJobProvider()
	run := newRunWithJobMetric()

	// Set the UID to a realistic value
	run.UID = types.UID("34e4d823-4ba9-4afe-8775-6384561d7ef3")

	// Create a metric with a short name that is within 63 characters (Kubernetes JOB DNS restriction)
	shortMetricName := "short-job-name"
	run.Spec.Metrics[0].Name = shortMetricName
	metric := run.Spec.Metrics[0]

	// First measurement
	measurement := p.Run(run, metric)
	expectedName := fmt.Sprintf("%s.%s.1", run.UID, metric.Name)
	assert.Equal(t, expectedName, measurement.Metadata[JobNameKey], "Job name should not be truncated")

	// Ensure the job was created with the correct name
	jobs, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)
	assert.Equal(t, expectedName, jobs.Items[0].Name, "Job name should match the expected name")

	// Verify that the job name is less than or equal to 63 characters
	assert.LessOrEqual(t, len(jobs.Items[0].Name), defaults.Kubernetes_DNS_Limit, "Job name should be less than or equal to 63 characters")
}

func TestJobNameWithTruncation(t *testing.T) {
	ctx := context.Background()
	p := newTestJobProvider()
	run := newRunWithJobMetric()

	// Set the UID to a realistic value
	run.UID = types.UID("5d610152-d78d-4af9-aa6a-81c227ea422c")

	// Create a metric where the name itself is within limits, but it is larger than 63 characters if the UUID is included
	longMetricName := "service-endpoint-reachable"
	run.Spec.Metrics[0].Name = longMetricName
	metric := run.Spec.Metrics[0]

	// First measurement
	measurement := p.Run(run, metric)
	assert.Len(t, measurement.Metadata[JobNameKey], defaults.Kubernetes_DNS_Limit, "Job name should be truncated to 63 characters")

	// Ensure that job is submitted
	_, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)
}

func TestLongJobName(t *testing.T) {
	ctx := context.Background()
	p := newTestJobProvider()
	run := newRunWithJobMetric()

	// Set the UID to a realistic value
	run.UID = types.UID("a3f5c9b2-1d4e-4b8a-9f3e-2c7d8e6a4b1c")

	// Create a metric with a long name (70 characters) that is obviously longer than 63 characters
	longMetricName := "this-is-a-very-long-metric-name-that-is-exactly-seventy-characters-long"
	run.Spec.Metrics[0].Name = longMetricName
	metric := run.Spec.Metrics[0]

	// First measurement
	measurement := p.Run(run, metric)
	assert.Len(t, measurement.Metadata[JobNameKey], defaults.Kubernetes_DNS_Limit, "Job name should be truncated to 63 characters")

	// Ensure that job is submitted
	_, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)

}

func TestTruncatedJobNamesAreUniquePerMetric(t *testing.T) {
	ctx := context.Background()
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	run.UID = types.UID("5d610152-d78d-4af9-aa6a-81c227ea422c")

	// Both names share the prefix which remains after truncation
	first := run.Spec.Metrics[0]
	first.Name = "smoke-test-checkout-service-us-east-1"
	second := *first.DeepCopy()
	second.Name = "smoke-test-checkout-service-eu-west-1"
	run.Spec.Metrics = []v1alpha1.Metric{first, second}

	firstMeasurement := p.Run(run, first)
	secondMeasurement := p.Run(run, second)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, firstMeasurement.Phase)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, secondMeasurement.Phase)
	assert.NotEqual(t, firstMeasurement.Metadata[JobNameKey], secondMeasurement.Metadata[JobNameKey])

	jobs, err := p.kubeclientset.BatchV1().Jobs(run.Namespace).List(ctx, metav1.ListOptions{})
	assert.NoError(t, err)
	assert.Len(t, jobs.Items, 2)
	metricNames := []string{}
	for _, job := range jobs.Items {
		metricNames = append(metricNames, job.Annotations[AnalysisRunMetricAnnotationKey])
	}
	assert.ElementsMatch(t, []string{first.Name, second.Name}, metricNames)

	// The name has to be stable, since a repeated create relies on finding the same job
	assert.Equal(t, newJobName(run, first), firstMeasurement.Metadata[JobNameKey])
}

func TestTruncatedJobNameDiffersFromUnchangedNames(t *testing.T) {
	run := newRunWithJobMetric()
	run.UID = types.UID("5d610152-d78d-4af9-aa6a-81c227ea422c")
	long := run.Spec.Metrics[0]
	long.Name = "smoke-test-checkout-service-us-east-1"
	longName := newJobName(run, long)

	// Short metric names which imitate how the long name is shortened, with the hash of the long name
	for _, name := range []string{
		"smoke-test-chec-b6f630ef",
		"smoke-test-chec",
	} {
		short := *long.DeepCopy()
		short.Name = name
		shortName := newJobName(run, short)
		assert.Equal(t, fmt.Sprintf("%s.%s.1", run.UID, name), shortName)
		assert.NotEqual(t, longName, shortName)
	}
}

func TestTruncatedJobNameIsValid(t *testing.T) {
	run := newRunWithJobMetric()
	run.UID = types.UID("5d610152-d78d-4af9-aa6a-81c227ea422c")
	metric := run.Spec.Metrics[0]

	// Cover a separator at every position where the metric name can be cut
	for _, separator := range []string{"-", "."} {
		for i := 1; i < 40; i++ {
			metric.Name = strings.Repeat("a", i) + separator + strings.Repeat("b", 40-i)
			for _, count := range []int32{0, 9, 99} {
				run.Status.MetricResults = []v1alpha1.MetricResult{{Name: metric.Name, Count: count}}
				name := newJobName(run, metric)
				assert.LessOrEqual(t, len(name), defaults.Kubernetes_DNS_Limit)
				assert.Empty(t, validation.IsDNS1123Subdomain(name), name)
			}
		}
	}
}

func TestRunJobNameCollisionBetweenMetrics(t *testing.T) {
	p := newTestJobProvider()
	run := newRunWithJobMetric()
	run.UID = types.UID("5d610152-d78d-4af9-aa6a-81c227ea422c")

	// The FNV-1a hashes and the shortened prefixes of both names are the same
	first := run.Spec.Metrics[0]
	first.Name = "smoke-test-checeq6q5cv3l3gjuqys"
	second := *first.DeepCopy()
	second.Name = "smoke-test-checy7f6n6r09ouxcen9"
	run.Spec.Metrics = []v1alpha1.Metric{first, second}
	assert.Equal(t, newJobName(run, first), newJobName(run, second))

	firstMeasurement := p.Run(run, first)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, firstMeasurement.Phase)

	// The job of the first metric must not be used for the second one
	secondMeasurement := p.Run(run, second)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, secondMeasurement.Phase)
	assert.Contains(t, secondMeasurement.Message, "already exists for metric '"+first.Name+"'")
	assert.Empty(t, secondMeasurement.Metadata[JobNameKey])

	// Creating the job again for the same metric still finds the existing job
	repeated := p.Run(run, first)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, repeated.Phase)
	assert.Equal(t, firstMeasurement.Metadata[JobNameKey], repeated.Metadata[JobNameKey])

	// The next attempt after the error gets a name of its own
	run.Status.MetricResults = []v1alpha1.MetricResult{{Name: second.Name, Error: 1}}
	retried := p.Run(run, second)
	assert.Equal(t, v1alpha1.AnalysisPhaseRunning, retried.Phase)
	assert.NotEqual(t, firstMeasurement.Metadata[JobNameKey], retried.Metadata[JobNameKey])
}
