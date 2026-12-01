package job

import (
	"fmt"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// newListerJobProvider returns a JobProvider whose listers list the Jobs and
// the Pods given, and nothing else. Each is the generated lister over a store
// in memory with the namespace index a lister needs, which is what the
// lister of an informer is too. The provider has no client: Resume, Type and
// the calls that end before a write do not use one.
func newListerJobProvider(objects ...runtime.Object) *JobProvider {
	newStore := func() cache.Indexer {
		return cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	}
	jobs, pods := newStore(), newStore()
	for _, obj := range objects {
		var store cache.Indexer
		switch obj.(type) {
		case *batchv1.Job:
			store = jobs
		case *corev1.Pod:
			store = pods
		default:
			panic(fmt.Sprintf("newListerJobProvider has no lister for a %T", obj))
		}
		if err := store.Add(obj); err != nil {
			panic(err)
		}
	}
	logCtx := log.NewEntry(log.New())
	return NewJobProvider(*logCtx, nil, batchlisters.NewJobLister(jobs), corelisters.NewPodLister(pods), "", false)
}

// TestWhatResumeMakesOfTheJob: the measurement Resume returns for a Job as
// the lister has it, and for the Pods the lister has in the Job's namespace.
// The clock is fixed: a measurement that is still running is looked at again
// after a delay that grows with the time since it started, √(2·elapsed)
// seconds.
func TestWhatResumeMakesOfTheJob(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
	at := func(d time.Duration) *metav1.Time {
		tm := metav1.NewTime(now.Add(d))
		return &tm
	}
	run := newRunWithJobMetric()
	const runNamespace = "dummynamespace"
	selector := &metav1.LabelSelector{MatchLabels: map[string]string{"job-name": "the-job"}}
	job := func(namespace string, conditions ...batchv1.JobCondition) *batchv1.Job {
		return &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: "the-job", Namespace: namespace},
			Spec:       batchv1.JobSpec{Selector: selector},
			Status:     batchv1.JobStatus{Conditions: conditions},
		}
	}
	condition := func(conditionType batchv1.JobConditionType, status corev1.ConditionStatus) batchv1.JobCondition {
		return batchv1.JobCondition{Type: conditionType, Status: status}
	}
	complete, failed := condition(batchv1.JobComplete, corev1.ConditionTrue), condition(batchv1.JobFailed, corev1.ConditionTrue)
	waiting := func(reason, message string) corev1.ContainerStatus {
		return corev1.ContainerStatus{Name: "main", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: message}}}
	}
	pod := func(name, namespace string, labels map[string]string, statuses ...corev1.ContainerStatus) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: labels},
			Status:     corev1.PodStatus{ContainerStatuses: statuses},
		}
	}
	ofTheJob := map[string]string{"job-name": "the-job"}
	// A measurement started 50 seconds ago and last looked at 2 seconds ago:
	// still running, it is looked at again in √100 = 10 seconds.
	started := func(metadata map[string]string) v1alpha1.Measurement {
		return v1alpha1.Measurement{Phase: v1alpha1.AnalysisPhaseRunning, StartedAt: at(-50 * time.Second), ResumeAt: at(-2 * time.Second), Metadata: metadata}
	}
	inTheRunsNamespace := map[string]string{JobNameKey: "the-job"}
	still := func(metadata map[string]string) v1alpha1.Measurement {
		m := started(metadata)
		m.ResumeAt = at(10 * time.Second)
		return m
	}
	ended := func(metadata map[string]string, phase v1alpha1.AnalysisPhase, message string) v1alpha1.Measurement {
		m := started(metadata)
		m.Phase, m.Message, m.FinishedAt = phase, message, at(0)
		return m
	}

	tests := []struct {
		name        string
		objects     []runtime.Object
		measurement v1alpha1.Measurement
		want        v1alpha1.Measurement
	}{
		{
			name:        "the job-namespace of the measurement is where the Job is looked for",
			objects:     []runtime.Object{job("other-namespace", complete), job(runNamespace, failed)},
			measurement: started(map[string]string{JobNameKey: "the-job", JobNamespaceKey: "other-namespace"}),
			want:        ended(map[string]string{JobNameKey: "the-job", JobNamespaceKey: "other-namespace"}, v1alpha1.AnalysisPhaseSuccessful, ""),
		},
		{
			name: "the Pods are looked for in the job-namespace of the measurement",
			objects: []runtime.Object{
				job("other-namespace"), pod("p", "other-namespace", ofTheJob, waiting("ErrImagePull", "not found")),
				job(runNamespace), pod("p", runNamespace, ofTheJob, waiting("ContainerCreating", "")),
			},
			measurement: started(map[string]string{JobNameKey: "the-job", JobNamespaceKey: "other-namespace"}),
			want:        ended(map[string]string{JobNameKey: "the-job", JobNamespaceKey: "other-namespace"}, v1alpha1.AnalysisPhaseInconclusive, "Pod p, container main has terminal error (ErrImagePull): not found\n"),
		},
		{
			name:        "without a job-namespace, the Job is looked for in the run's namespace",
			objects:     []runtime.Object{job("other-namespace", complete), job(runNamespace, failed)},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseFailed, ""),
		},
		{
			name:        "a Job in no namespace that the measurement names",
			objects:     []runtime.Object{job("other-namespace", complete)},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseError, `job.batch "the-job" not found`),
		},
		{
			name:        "metadata without a job-name",
			objects:     []runtime.Object{job(runNamespace, complete)},
			measurement: started(map[string]string{JobNamespaceKey: runNamespace}),
			want:        ended(map[string]string{JobNamespaceKey: runNamespace}, v1alpha1.AnalysisPhaseError, "job metadata reference missing"),
		},
		{
			// What the code does. Every condition is read in turn and the last one of the two
			// kinds decides; the Job controller does not give a Job both.
			name:        "Complete, then Failed: Failed",
			objects:     []runtime.Object{job(runNamespace, complete, failed)},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseFailed, ""),
		},
		{
			// What the code does, as in the row above.
			name:        "Failed, then Complete: Successful",
			objects:     []runtime.Object{job(runNamespace, failed, complete)},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseSuccessful, ""),
		},
		{
			// What the code does. The status of a condition is not read: a condition Complete
			// that is False counts as one that is True.
			name:        "a condition Complete that is False",
			objects:     []runtime.Object{job(runNamespace, condition(batchv1.JobComplete, corev1.ConditionFalse))},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseSuccessful, ""),
		},
		{
			name:        "another condition is no result",
			objects:     []runtime.Object{job(runNamespace, condition(batchv1.JobSuspended, corev1.ConditionTrue))},
			measurement: started(inTheRunsNamespace),
			want:        still(inTheRunsNamespace),
		},
		{
			name:        "still running: looked at again after √(2·elapsed)",
			objects:     []runtime.Object{job(runNamespace), pod("p", runNamespace, ofTheJob, waiting("ContainerCreating", ""))},
			measurement: started(inTheRunsNamespace),
			want:        still(inTheRunsNamespace),
		},
		{
			name:        "a terminal reason of a Pod of the Job",
			objects:     []runtime.Object{job(runNamespace), pod("p", runNamespace, ofTheJob, waiting("ContainerCreating", ""), waiting("InvalidImageName", "bad name"))},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseInconclusive, "Pod p, container main has terminal error (InvalidImageName): bad name\n"),
		},
		{
			name:        "a Pod that is not the Job's does not count",
			objects:     []runtime.Object{job(runNamespace), pod("p", runNamespace, map[string]string{"job-name": "another-job"}, waiting("ErrImagePull", "not found"))},
			measurement: started(inTheRunsNamespace),
			want:        still(inTheRunsNamespace),
		},
		{
			name:        "a Pod with the Job's labels in another namespace does not count",
			objects:     []runtime.Object{job(runNamespace), pod("p", "other-namespace", ofTheJob, waiting("ErrImagePull", "not found"))},
			measurement: started(inTheRunsNamespace),
			want:        still(inTheRunsNamespace),
		},
		{
			name: "a Job without a selector has no Pods",
			objects: []runtime.Object{
				&batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "the-job", Namespace: runNamespace}},
				pod("p", runNamespace, ofTheJob, waiting("ErrImagePull", "not found")),
			},
			measurement: started(inTheRunsNamespace),
			want:        still(inTheRunsNamespace),
		},
		{
			name: "a selector that is not one",
			objects: []runtime.Object{&batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{Name: "the-job", Namespace: runNamespace},
				Spec:       batchv1.JobSpec{Selector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{Key: "job-name", Operator: "Near"}}}},
			}},
			measurement: started(inTheRunsNamespace),
			want:        ended(inTheRunsNamespace, v1alpha1.AnalysisPhaseError, `"Near" is not a valid label selector operator`),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := newListerJobProvider(test.objects...)
			got := p.Resume(run, run.Spec.Metrics[0], test.measurement)
			assert.Equal(t, test.want, got)
		})
	}
}
