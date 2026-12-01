package job

import (
	"testing"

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
