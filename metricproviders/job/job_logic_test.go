package job

import (
	"fmt"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// The keys of the labels and annotations of a Job, as text: the constants of
// the package are what is tested.
const (
	uidLabel           = "analysisrun.argoproj.io/uid"
	runNameAnnotation  = "analysisrun.argoproj.io/name"
	runNSAnnotation    = "analysisrun.argoproj.io/namespace"
	metricAnnotation   = "analysisrun.argoproj.io/metric-name"
	someMetricName     = "dummymetric"
	someRunName        = "dummyrun"
	someRunNamespace   = "dummynamespace"
	someRunUID         = "dummyuid"
	someContainerImage = "alpine:3.8"
)

// jobMetricOfRun is a run with one Job metric, whose Job has the metadata
// and the labels of the Pod template given. Each call makes new maps:
// newMetricJob writes into those of the metric.
func jobMetricOfRun(metadata metav1.ObjectMeta, podLabels map[string]string, results ...v1alpha1.MetricResult) (*v1alpha1.AnalysisRun, v1alpha1.Metric) {
	metric := v1alpha1.Metric{
		Name: someMetricName,
		Provider: v1alpha1.MetricProvider{Job: &v1alpha1.JobMetric{
			Metadata: metadata,
			Spec: batchv1.JobSpec{
				BackoffLimit: ptr.To(int32(0)),
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: podLabels},
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers:    []corev1.Container{{Name: "main", Image: someContainerImage, Command: []string{"true"}}},
					},
				},
			},
		}},
	}
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: someRunName, Namespace: someRunNamespace, UID: someRunUID},
		Spec:       v1alpha1.AnalysisRunSpec{Metrics: []v1alpha1.Metric{metric}},
		Status:     v1alpha1.AnalysisRunStatus{MetricResults: results},
	}
	return run, metric
}

// TestTheJobOfAMeasurement: the whole Job that newMetricJob makes for a
// measurement of a Job metric. It is what Run sends to the API server.
func TestTheJobOfAMeasurement(t *testing.T) {
	controller := metav1.OwnerReference{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "AnalysisRun",
		Name:               someRunName,
		UID:                someRunUID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}
	// want is the Job of a metric without job.metadata and without labels on
	// its Pod template, for the first measurement, changed by change.
	want := func(change func(job *batchv1.Job)) *batchv1.Job {
		_, metric := jobMetricOfRun(metav1.ObjectMeta{}, nil)
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:            someRunUID + "." + someMetricName + ".1",
				Namespace:       someRunNamespace,
				OwnerReferences: []metav1.OwnerReference{controller},
				Labels:          map[string]string{uidLabel: someRunUID},
				Annotations:     map[string]string{runNameAnnotation: someRunName, runNSAnnotation: someRunNamespace, metricAnnotation: someMetricName},
			},
			Spec: metric.Provider.Job.Spec,
		}
		job.Spec.Template.Labels = map[string]string{uidLabel: someRunUID}
		if change != nil {
			change(job)
		}
		return job
	}
	withMetadata := metav1.ObjectMeta{Labels: map[string]string{"foo-label": "bar"}, Annotations: map[string]string{"foo-annotation": "bar"}}

	tests := []struct {
		name                string
		metadata            metav1.ObjectMeta
		podLabels           map[string]string
		results             []v1alpha1.MetricResult
		jobNamespace        string
		customJobKubeconfig bool
		want                *batchv1.Job
	}{
		{
			name: "without job.metadata: the run's UID label and the three annotations",
			want: want(nil),
		},
		{
			name:     "the labels and annotations of job.metadata are kept (TestRun)",
			metadata: withMetadata,
			want: want(func(job *batchv1.Job) {
				job.Labels["foo-label"] = "bar"
				job.Annotations["foo-annotation"] = "bar"
			}),
		},
		{
			name:      "the labels of the Pod template are kept, with the UID label",
			podLabels: map[string]string{"app": "check"},
			want:      want(func(job *batchv1.Job) { job.Spec.Template.Labels["app"] = "check" }),
		},
		{
			name:    "after a result with Count 1, the second Job (TestRun)",
			results: []v1alpha1.MetricResult{{Name: someMetricName, Count: 1}},
			want:    want(func(job *batchv1.Job) { job.Name = someRunUID + "." + someMetricName + ".2" }),
		},
		{
			name:    "a measurement in Error counts too: Count 2 and Error 3 make the sixth",
			results: []v1alpha1.MetricResult{{Name: someMetricName, Count: 2, Error: 3}},
			want:    want(func(job *batchv1.Job) { job.Name = someRunUID + "." + someMetricName + ".6" }),
		},
		{
			name:    "the result of another metric does not count",
			results: []v1alpha1.MetricResult{{Name: "other", Count: 4}},
			want:    want(nil),
		},
		{
			name:         "a job namespace: the Job is there and has no owner; the annotation keeps the run's namespace",
			jobNamespace: "jobs",
			want: want(func(job *batchv1.Job) {
				job.Namespace = "jobs"
				job.OwnerReferences = nil
			}),
		},
		{
			name:         "a job namespace that is the run's: the owner stays",
			jobNamespace: someRunNamespace,
			want:         want(nil),
		},
		{
			name:                "a custom kubeconfig: no owner",
			customJobKubeconfig: true,
			want:                want(func(job *batchv1.Job) { job.OwnerReferences = nil }),
		},
		{
			name:                "a custom kubeconfig and a job namespace",
			jobNamespace:        "jobs",
			customJobKubeconfig: true,
			want: want(func(job *batchv1.Job) {
				job.Namespace = "jobs"
				job.OwnerReferences = nil
			}),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run, metric := jobMetricOfRun(test.metadata, test.podLabels, test.results...)
			job, err := newMetricJob(run, metric, test.jobNamespace, test.customJobKubeconfig)
			require.NoError(t, err)
			assert.Equal(t, test.want, job)
		})
	}
}

// TestNewMetricJobWritesIntoTheMetric: What the code does. The labels of the
// Job and of its Pod template are the maps of the metric that is passed in,
// and the UID label is written into them (survey B6). Through the
// controller the metric is a copy made for the measurement.
func TestNewMetricJobWritesIntoTheMetric(t *testing.T) {
	run, metric := jobMetricOfRun(metav1.ObjectMeta{Labels: map[string]string{"foo-label": "bar"}}, map[string]string{"app": "check"})
	_, err := newMetricJob(run, metric, "", false)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"foo-label": "bar", uidLabel: someRunUID}, metric.Provider.Job.Metadata.Labels)
	assert.Equal(t, map[string]string{"app": "check", uidLabel: someRunUID}, metric.Provider.Job.Spec.Template.Labels)
}

// TestTheNameOfTheJob: the name of the Job of a measurement is
// <run UID>.<metric>.<number of the measurement>, with the metric's name cut
// so that the whole is at most 63 characters. valid says whether the name
// is one the API server takes for a Job (a DNS-1123 subdomain).
func TestTheNameOfTheJob(t *testing.T) {
	tests := []struct {
		name    string
		uid     types.UID
		metric  string
		results []v1alpha1.MetricResult
		id      int
		want    string
		valid   bool
	}{
		{
			name:   "a short name is not cut (TestJobNameWithin63characters)",
			uid:    "34e4d823-4ba9-4afe-8775-6384561d7ef3",
			metric: "short-job-name",
			id:     1,
			want:   "34e4d823-4ba9-4afe-8775-6384561d7ef3.short-job-name.1",
			valid:  true,
		},
		{
			name:   "65 characters are cut to 63 (TestJobNameWithTruncation)",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "service-endpoint-reachable",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.service-endpoint-reachab.1",
			valid:  true,
		},
		{
			name:   "a metric name of 71 characters (TestLongJobName)",
			uid:    "a3f5c9b2-1d4e-4b8a-9f3e-2c7d8e6a4b1c",
			metric: "this-is-a-very-long-metric-name-that-is-exactly-seventy-characters-long",
			id:     1,
			want:   "a3f5c9b2-1d4e-4b8a-9f3e-2c7d8e6a4b1c.this-is-a-very-long-metr.1",
			valid:  true,
		},
		{
			name:   "exactly 63 characters are not cut",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "abcdefghijklmnopqrstuvwx",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.abcdefghijklmnopqrstuvwx.1",
			valid:  true,
		},
		{
			name:   "64 characters lose one",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "abcdefghijklmnopqrstuvwxy",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.abcdefghijklmnopqrstuvwx.1",
			valid:  true,
		},
		{
			name:    "the tenth measurement has a number of two digits, and the metric's name gives way to it",
			uid:     "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric:  "abcdefghijklmnopqrstuvwx",
			results: []v1alpha1.MetricResult{{Name: "abcdefghijklmnopqrstuvwx", Count: 7, Error: 2}},
			id:      10,
			want:    "5d610152-d78d-4af9-aa6a-81c227ea422c.abcdefghijklmnopqrstuvw.10",
			valid:   true,
		},
		{
			// What the code does. Metric names are not checked for what a Job name needs, so the
			// API server refuses this Job, and every measurement of the metric is an Error (survey B4).
			name:   "a metric name with capitals and an underscore",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "Sleep_Job",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.Sleep_Job.1",
			valid:  false,
		},
		{
			// What the code does, as in the row above: a part of the name may not end in '-'.
			name:   "a metric name that ends in a dash",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "x-",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.x-.1",
			valid:  false,
		},
		{
			// What the code does. The name before the cut would be taken; the cut leaves a dash
			// at the end of the metric's part, and the API server refuses that (survey B4).
			name:   "a cut that ends in a dash",
			uid:    "5d610152-d78d-4af9-aa6a-81c227ea422c",
			metric: "abcdefghijklmnopqrstuvw-xyz",
			id:     1,
			want:   "5d610152-d78d-4af9-aa6a-81c227ea422c.abcdefghijklmnopqrstuvw-.1",
			valid:  false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := &v1alpha1.AnalysisRun{
				ObjectMeta: metav1.ObjectMeta{UID: test.uid},
				Status:     v1alpha1.AnalysisRunStatus{MetricResults: test.results},
			}
			assert.Equal(t, test.id, getJobIDSuffix(run, test.metric))
			name := newJobName(run, v1alpha1.Metric{Name: test.metric})
			assert.Equal(t, test.want, name)
			assert.LessOrEqual(t, len(name), 63)
			assert.Equal(t, test.valid, len(validation.IsDNS1123Subdomain(name)) == 0, "%v", validation.IsDNS1123Subdomain(name))
		})
	}
}

// jobsCreated makes one Job per name, each created the given number of
// seconds after a fixed time, with the label and annotation of the metric
// it is for.
func jobsCreated(at map[string]int, metric map[string]string, order ...string) []*batchv1.Job {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var jobs []*batchv1.Job
	for _, name := range order {
		jobs = append(jobs, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			Namespace:         someRunNamespace,
			CreationTimestamp: metav1.NewTime(start.Add(time.Duration(at[name]) * time.Second)),
			Labels:            map[string]string{uidLabel: someRunUID},
			Annotations:       map[string]string{metricAnnotation: metric[name]},
		}})
	}
	return jobs
}

func jobNames(jobs []*batchv1.Job) []string {
	names := []string{}
	for _, job := range jobs {
		names = append(names, job.Name)
	}
	return names
}

// TestWhichJobsGarbageCollectionDeletes: of the Jobs of a run that the
// lister has, garbage collection deletes the oldest, oldest first, until the
// limit is left. GarbageCollect deletes jobs[:n] in that order.
func TestWhichJobsGarbageCollectionDeletes(t *testing.T) {
	twelve := map[string]int{}
	var shuffled []string
	for _, i := range []int{5, 0, 11, 3, 1, 8, 2, 10, 4, 9, 7, 6} {
		name := fmt.Sprintf("job-%d", i)
		twelve[name] = i
		shuffled = append(shuffled, name)
	}
	allTwelve := []string{"job-0", "job-1", "job-2", "job-3", "job-4", "job-5", "job-6", "job-7", "job-8", "job-9", "job-10", "job-11"}
	tests := []struct {
		name    string
		jobs    []*batchv1.Job
		limit   int
		deleted []string
		kept    []string
	}{
		{
			name:    "12 Jobs and a limit of 10: the two oldest (TestGarbageCollect)",
			jobs:    jobsCreated(twelve, nil, shuffled...),
			limit:   10,
			deleted: []string{"job-0", "job-1"},
			kept:    allTwelve[2:],
		},
		{
			name:    "one more than the limit: the oldest",
			jobs:    jobsCreated(twelve, nil, shuffled...),
			limit:   11,
			deleted: []string{"job-0"},
			kept:    allTwelve[1:],
		},
		{
			name:    "as many as the limit: none",
			jobs:    jobsCreated(twelve, nil, shuffled...),
			limit:   12,
			deleted: []string{},
			kept:    allTwelve,
		},
		{
			name:    "fewer than the limit: none",
			jobs:    jobsCreated(twelve, nil, shuffled...),
			limit:   13,
			deleted: []string{},
			kept:    allTwelve,
		},
		{
			name:    "a limit of 0: all, oldest first",
			jobs:    jobsCreated(twelve, nil, shuffled...),
			limit:   0,
			deleted: allTwelve,
			kept:    []string{},
		},
		{
			name:    "no Jobs",
			limit:   1,
			deleted: []string{},
			kept:    []string{},
		},
		{
			// What the code does. The controller calls GarbageCollect for one metric, with that
			// metric's limit, and the lister gives every Job of the run: the Job of another metric,
			// which may still be running, is deleted when it is older (survey B1).
			name:    "the Jobs of another metric of the run count, and go first when they are older",
			jobs:    jobsCreated(map[string]int{"a-1": 1, "b-0": 0, "a-2": 2}, map[string]string{"a-1": "a", "b-0": "b", "a-2": "a"}, "a-1", "b-0", "a-2"),
			limit:   1,
			deleted: []string{"b-0", "a-1"},
			kept:    []string{"a-2"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			n := jobsToDelete(test.jobs, test.limit)
			assert.Equal(t, test.deleted, jobNames(test.jobs[:n]))
			assert.Equal(t, test.kept, jobNames(test.jobs[n:]))
		})
	}
}

// TestGarbageCollectionOfJobsCreatedInTheSameSecond: What the code does. A
// creationTimestamp has whole seconds, and the sort is not stable: of Jobs
// created in the same second, which goes first is not defined. Which ones
// are deleted is, when the limit does not fall among them.
func TestGarbageCollectionOfJobsCreatedInTheSameSecond(t *testing.T) {
	jobs := jobsCreated(map[string]int{"w": 0, "x": 1, "y": 1, "z": 2}, nil, "x", "w", "y", "z")
	n := jobsToDelete(jobs, 1)
	assert.Equal(t, 3, n)
	assert.Equal(t, "w", jobs[0].Name)
	assert.ElementsMatch(t, []string{"x", "y"}, jobNames(jobs[1:3]))
	assert.Equal(t, "z", jobs[3].Name)
}

// TestJobProviderHasNoMetadata: the provider adds nothing to the metadata of a
// metric's result.
func TestJobProviderHasNoMetadata(t *testing.T) {
	p := NewJobProvider(*log.NewEntry(log.New()), nil, nil, nil, "", false)
	assert.Nil(t, p.GetMetadata(v1alpha1.Metric{Name: someMetricName, Provider: v1alpha1.MetricProvider{Job: &v1alpha1.JobMetric{}}}))
}
