package experiments

// Tests of the decisions this package makes, called directly with plain
// values. None of them needs a clientset, a controller or a cluster. What the
// controller does with these decisions on a cluster is tested in test/e2e.

import (
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/cache"
	k8srecord "k8s.io/client-go/tools/record"
	corev1defaults "k8s.io/kubernetes/pkg/apis/core/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	rolloutslisters "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
	argorecord "github.com/argoproj/argo-rollouts/utils/record"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// logicExperiment returns an Experiment with one template per name, each
// asking for one replica.
func logicExperiment(templates ...string) *v1alpha1.Experiment {
	ex := &v1alpha1.Experiment{
		ObjectMeta: metav1.ObjectMeta{Name: "exp", Namespace: "ns", UID: types.UID("exp-uid")},
	}
	one := int32(1)
	for _, name := range templates {
		labels := map[string]string{"app": name}
		ex.Spec.Templates = append(ex.Spec.Templates, v1alpha1.TemplateSpec{
			Name:     name,
			Replicas: &one,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: "image:" + name}}},
			},
		})
	}
	return ex
}

// withAnalyses adds one analysis per name; a name that starts with "required"
// is required for completion.
func withAnalyses(ex *v1alpha1.Experiment, names ...string) *v1alpha1.Experiment {
	for _, name := range names {
		ex.Spec.Analyses = append(ex.Spec.Analyses, v1alpha1.ExperimentAnalysisTemplateRef{
			Name:                  name,
			TemplateName:          name,
			RequiredForCompletion: strings.HasPrefix(name, "required"),
		})
	}
	return ex
}

// templateStatuses builds template statuses. As in the controller, only a
// template that failed or is in error carries a message.
func templateStatuses(statuses map[string]v1alpha1.TemplateStatusCode) []v1alpha1.TemplateStatus {
	var out []v1alpha1.TemplateStatus
	for name, status := range statuses {
		ts := v1alpha1.TemplateStatus{Name: name, Status: status}
		if status == v1alpha1.TemplateStatusFailed || status == v1alpha1.TemplateStatusError {
			ts.Message = "message of " + name
		}
		out = append(out, ts)
	}
	return out
}

func runStatuses(phases map[string]v1alpha1.AnalysisPhase) []v1alpha1.ExperimentAnalysisRunStatus {
	var out []v1alpha1.ExperimentAnalysisRunStatus
	for name, phase := range phases {
		out = append(out, v1alpha1.ExperimentAnalysisRunStatus{Name: name, AnalysisRun: "exp-" + name, Phase: phase, Message: "message of " + name})
	}
	return out
}

// TestCalculateStatusPhase is the table of how the phase of an Experiment
// follows from the statuses of its templates and of its analysis runs.
//
// The experiment has the templates "a" and "b". An analysis whose name starts
// with "required" is required for completion.
func TestCalculateStatusPhase(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	defer timeutil.SetNowTimeFunc(time.Now)
	nowTime := metav1.NewTime(now)
	earlier := metav1.NewTime(now.Add(-10 * time.Second))

	const (
		progressing = v1alpha1.TemplateStatusProgressing
		running     = v1alpha1.TemplateStatusRunning
		successful  = v1alpha1.TemplateStatusSuccessful
		failed      = v1alpha1.TemplateStatusFailed
		templateErr = v1alpha1.TemplateStatusError
	)
	type templates = map[string]v1alpha1.TemplateStatusCode
	type runs = map[string]v1alpha1.AnalysisPhase

	tests := []struct {
		name string
		// phase is the phase before. An experiment that is Running, or was,
		// has its availableAt set.
		phase     v1alpha1.AnalysisPhase
		templates templates
		analyses  []string
		runs      runs

		wantPhase   v1alpha1.AnalysisPhase
		wantMessage string
	}{
		{
			name:      "a new experiment is Pending",
			phase:     "",
			wantPhase: v1alpha1.AnalysisPhasePending,
		},
		{
			name:      "a template without a status counts as progressing",
			phase:     v1alpha1.AnalysisPhasePending,
			templates: templates{"a": running},
			wantPhase: v1alpha1.AnalysisPhasePending,
		},
		{
			name:      "all templates running: Running",
			phase:     v1alpha1.AnalysisPhasePending,
			templates: templates{"a": running, "b": running},
			wantPhase: v1alpha1.AnalysisPhaseRunning,
		},
		{
			name:      "a template that progresses again takes a Running experiment back to Pending",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": running, "b": progressing},
			wantPhase: v1alpha1.AnalysisPhasePending,
		},
		{
			name:      "templates successful, no analyses: Successful",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": successful, "b": successful},
			wantPhase: v1alpha1.AnalysisPhaseSuccessful,
		},
		{
			name:        "a failed template fails the experiment with the template's message",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": successful, "b": failed},
			wantPhase:   v1alpha1.AnalysisPhaseFailed,
			wantMessage: "message of b",
		},
		{
			name:        "a template in error puts the experiment in Error",
			phase:       v1alpha1.AnalysisPhasePending,
			templates:   templates{"a": templateErr, "b": running},
			wantPhase:   v1alpha1.AnalysisPhaseError,
			wantMessage: "message of a",
		},
		{
			name:        "a failed template outweighs one in error",
			phase:       v1alpha1.AnalysisPhasePending,
			templates:   templates{"a": templateErr, "b": failed},
			wantPhase:   v1alpha1.AnalysisPhaseFailed,
			wantMessage: "message of b",
		},
		{
			name:        "a failed template outweighs a failed analysis",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": failed},
			analyses:    []string{"optional-1"},
			runs:        runs{"optional-1": v1alpha1.AnalysisPhaseError},
			wantPhase:   v1alpha1.AnalysisPhaseFailed,
			wantMessage: "message of b",
		},

		// Templates successful (the duration has passed): the analyses decide
		// if they are all finished or if one of them is required.
		{
			name:      "templates successful, analyses successful: Successful",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": successful, "b": successful},
			analyses:  []string{"optional-1", "optional-2"},
			runs:      runs{"optional-1": v1alpha1.AnalysisPhaseSuccessful, "optional-2": v1alpha1.AnalysisPhaseSuccessful},
			wantPhase: v1alpha1.AnalysisPhaseSuccessful,
		},
		{
			name:        "templates successful, required analyses successful: Successful, and the message says so",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": successful, "b": successful},
			analyses:    []string{"required-1", "required-2"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhaseSuccessful, "required-2": v1alpha1.AnalysisPhaseSuccessful},
			wantPhase:   v1alpha1.AnalysisPhaseSuccessful,
			wantMessage: "Required AnalysisRuns completed",
		},
		{
			name:        "templates successful, one analysis failed: Failed with that run's message",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": successful, "b": successful},
			analyses:    []string{"required-1", "required-2"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhaseSuccessful, "required-2": v1alpha1.AnalysisPhaseFailed},
			wantPhase:   v1alpha1.AnalysisPhaseFailed,
			wantMessage: "message of required-2",
		},
		{
			name:        "templates successful, a required analysis still running: the experiment keeps Running",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": successful, "b": successful},
			analyses:    []string{"required-1", "required-2"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhaseRunning, "required-2": v1alpha1.AnalysisPhaseSuccessful},
			wantPhase:   v1alpha1.AnalysisPhaseRunning,
			wantMessage: "message of required-1",
		},
		{
			name:        "templates successful, a required analysis still pending: the experiment keeps Running",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": successful, "b": successful},
			analyses:    []string{"required-1"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhasePending},
			wantPhase:   v1alpha1.AnalysisPhaseRunning,
			wantMessage: "message of required-1",
		},
		{
			name:      "templates successful, an analysis that is not required still running: Successful",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": successful, "b": successful},
			analyses:  []string{"optional-1"},
			runs:      runs{"optional-1": v1alpha1.AnalysisPhaseRunning},
			wantPhase: v1alpha1.AnalysisPhaseSuccessful,
		},

		// Templates still running: an analysis can end the experiment early.
		{
			name:        "templates running, an analysis failed: Failed",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": running},
			analyses:    []string{"optional-1", "optional-2"},
			runs:        runs{"optional-1": v1alpha1.AnalysisPhaseSuccessful, "optional-2": v1alpha1.AnalysisPhaseFailed},
			wantPhase:   v1alpha1.AnalysisPhaseFailed,
			wantMessage: "message of optional-2",
		},
		{
			name:        "templates running, an analysis inconclusive: Inconclusive",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": running},
			analyses:    []string{"optional-1"},
			runs:        runs{"optional-1": v1alpha1.AnalysisPhaseInconclusive},
			wantPhase:   v1alpha1.AnalysisPhaseInconclusive,
			wantMessage: "message of optional-1",
		},
		{
			name:        "templates running, an analysis in error: Error",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": running},
			analyses:    []string{"optional-1"},
			runs:        runs{"optional-1": v1alpha1.AnalysisPhaseError},
			wantPhase:   v1alpha1.AnalysisPhaseError,
			wantMessage: "message of optional-1",
		},
		{
			name:        "templates not yet running, an analysis in error: Error",
			phase:       v1alpha1.AnalysisPhasePending,
			templates:   templates{"a": progressing, "b": progressing},
			analyses:    []string{"optional-1"},
			runs:        runs{"optional-1": v1alpha1.AnalysisPhaseError},
			wantPhase:   v1alpha1.AnalysisPhaseError,
			wantMessage: "message of optional-1",
		},
		{
			name:      "templates running, analyses successful or running and none required: Running",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": running, "b": running},
			analyses:  []string{"optional-1", "optional-2"},
			runs:      runs{"optional-1": v1alpha1.AnalysisPhaseSuccessful, "optional-2": v1alpha1.AnalysisPhaseRunning},
			wantPhase: v1alpha1.AnalysisPhaseRunning,
		},
		{
			name:      "templates running, all analyses successful and none required: Running until the duration is over",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": running, "b": running},
			analyses:  []string{"optional-1"},
			runs:      runs{"optional-1": v1alpha1.AnalysisPhaseSuccessful},
			wantPhase: v1alpha1.AnalysisPhaseRunning,
		},
		{
			name:        "templates running, the one required analysis successful: Successful",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": running},
			analyses:    []string{"required-1"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhaseSuccessful},
			wantPhase:   v1alpha1.AnalysisPhaseSuccessful,
			wantMessage: "Required AnalysisRuns completed",
		},
		{
			name:      "templates running, one of two required analyses still running: Running",
			phase:     v1alpha1.AnalysisPhaseRunning,
			templates: templates{"a": running, "b": running},
			analyses:  []string{"required-1", "required-2"},
			runs:      runs{"required-1": v1alpha1.AnalysisPhaseSuccessful, "required-2": v1alpha1.AnalysisPhaseRunning},
			wantPhase: v1alpha1.AnalysisPhaseRunning,
		},
		{
			// What the code does today. Whether an analysis that is not
			// required should hold the experiment once the required one is
			// done is a question for the maintainers; see the report.
			name:        "templates running, the required analysis successful, another still running: Running",
			phase:       v1alpha1.AnalysisPhaseRunning,
			templates:   templates{"a": running, "b": running},
			analyses:    []string{"required-1", "optional-1"},
			runs:        runs{"required-1": v1alpha1.AnalysisPhaseSuccessful, "optional-1": v1alpha1.AnalysisPhaseRunning},
			wantPhase:   v1alpha1.AnalysisPhaseRunning,
			wantMessage: "message of optional-1",
		},

		// A phase that is final is left alone.
		{
			name:      "a Successful experiment stays Successful",
			phase:     v1alpha1.AnalysisPhaseSuccessful,
			templates: templates{"a": failed, "b": failed},
			wantPhase: v1alpha1.AnalysisPhaseSuccessful,
		},
		{
			name:      "a Failed experiment stays Failed",
			phase:     v1alpha1.AnalysisPhaseFailed,
			templates: templates{"a": successful, "b": successful},
			wantPhase: v1alpha1.AnalysisPhaseFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := withAnalyses(logicExperiment("a", "b"), tt.analyses...)
			status := &v1alpha1.ExperimentStatus{
				Phase:            tt.phase,
				TemplateStatuses: templateStatuses(tt.templates),
				AnalysisRuns:     runStatuses(tt.runs),
			}
			wasAvailable := tt.phase != "" && tt.phase != v1alpha1.AnalysisPhasePending
			if wasAvailable {
				status.AvailableAt = earlier.DeepCopy()
			}
			ec := &experimentContext{ex: ex, newStatus: status, log: log.NewEntry(log.New())}

			got := ec.calculateStatus()

			assert.Equal(t, tt.wantPhase, got.Phase)
			assert.Equal(t, tt.wantMessage, got.Message)
			// availableAt is set the first time all templates are running, and
			// never changed afterwards.
			switch {
			case wasAvailable:
				require.NotNil(t, got.AvailableAt)
				assert.Equal(t, earlier, *got.AvailableAt, "availableAt is kept")
			case tt.wantPhase == v1alpha1.AnalysisPhaseRunning:
				require.NotNil(t, got.AvailableAt)
				assert.Equal(t, nowTime, *got.AvailableAt, "availableAt is set to now")
			default:
				assert.Nil(t, got.AvailableAt, "availableAt is not set")
			}
		})
	}
}

// noEvents takes the events of a pass and keeps nothing.
type noEvents struct{}

func (noEvents) Eventf(runtime.Object, argorecord.EventOptions, string, ...any) {}
func (noEvents) Warnf(runtime.Object, argorecord.EventOptions, string, ...any)  {}
func (noEvents) K8sRecorder() k8srecord.EventRecorder                           { return nil }

// TestRunsOfAnExperimentThatIsToldToEnd is the table of what the end of an
// AnalysisRun does to an Experiment that is terminating: its record of the
// run, and its own phase.
//
// The Experiment has one template, which is scaled down, and was Running. A
// run that is still running here has been told to terminate already, so the
// pass has nothing to tell it. An analysis whose name starts with "required"
// is required for completion. A run counts as recorded with the phase in
// recorded; the runs are what the cache has when the pass begins.
func TestRunsOfAnExperimentThatIsToldToEnd(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	defer timeutil.SetNowTimeFunc(time.Now)
	earlier := metav1.NewTime(now.Add(-10 * time.Second))

	const (
		running      = v1alpha1.AnalysisPhaseRunning
		successful   = v1alpha1.AnalysisPhaseSuccessful
		inconclusive = v1alpha1.AnalysisPhaseInconclusive
		failed       = v1alpha1.AnalysisPhaseFailed
	)
	type phases = map[string]v1alpha1.AnalysisPhase

	tests := []struct {
		name string
		// terminate is spec.terminate. Without it the template is still
		// running, unless the records make the Experiment terminate.
		terminate bool
		analyses  []string
		recorded  phases
		runs      phases

		wantRecorded phases
		wantPhase    v1alpha1.AnalysisPhase
	}{
		{
			// The pass that tells the run to terminate ends the Experiment.
			name:      "nothing required, the run that was stopped is still running: Successful",
			terminate: true, analyses: []string{"optional-1"},
			recorded: phases{"optional-1": running}, runs: phases{"optional-1": running},
			wantRecorded: phases{"optional-1": running}, wantPhase: successful,
		},
		{
			// A pass that still takes the Experiment for Running after the run
			// it stopped has ended: its copy is behind the write of the pass
			// above, or that write failed. The Experiment ends as it did above.
			name:      "nothing required, the run that was stopped has ended Inconclusive: recorded, and Successful all the same",
			terminate: true, analyses: []string{"optional-1"},
			recorded: phases{"optional-1": running}, runs: phases{"optional-1": inconclusive},
			wantRecorded: phases{"optional-1": inconclusive}, wantPhase: successful,
		},
		{
			name:      "nothing required, two runs that were stopped ended Failed and Successful: recorded, and Successful",
			terminate: true, analyses: []string{"optional-1", "optional-2"},
			recorded: phases{"optional-1": running, "optional-2": running}, runs: phases{"optional-1": failed, "optional-2": successful},
			wantRecorded: phases{"optional-1": failed, "optional-2": successful}, wantPhase: successful,
		},
		{
			// A run that ended by itself was recorded by the pass that saw it,
			// and that record counts.
			name:      "nothing required, a run had failed before the Experiment was told to end: Failed",
			terminate: true, analyses: []string{"optional-1", "optional-2"},
			recorded: phases{"optional-1": failed, "optional-2": running}, runs: phases{"optional-1": failed, "optional-2": inconclusive},
			wantRecorded: phases{"optional-1": failed, "optional-2": inconclusive}, wantPhase: failed,
		},
		{
			// An Experiment that is not terminating: the template runs, and a
			// run that ends badly ends the Experiment.
			name:     "nothing required, not told to end, a run ends Inconclusive by itself: Inconclusive",
			analyses: []string{"optional-1"},
			recorded: phases{"optional-1": running}, runs: phases{"optional-1": inconclusive},
			wantRecorded: phases{"optional-1": inconclusive}, wantPhase: inconclusive,
		},
		{
			name:      "a required run that was stopped is still running: the Experiment waits for it",
			terminate: true, analyses: []string{"required-1"},
			recorded: phases{"required-1": running}, runs: phases{"required-1": running},
			wantRecorded: phases{"required-1": running}, wantPhase: running,
		},
		{
			name:      "a required run that was stopped has ended Inconclusive: the Experiment ends as it did",
			terminate: true, analyses: []string{"required-1"},
			recorded: phases{"required-1": running}, runs: phases{"required-1": inconclusive},
			wantRecorded: phases{"required-1": inconclusive}, wantPhase: inconclusive,
		},
		{
			// With a required analysis every run counts as it ends, also one
			// that is not required: the Experiment waits for all of them.
			name:      "a required run and another, both stopped, ended Successful and Inconclusive: Inconclusive",
			terminate: true, analyses: []string{"required-1", "optional-1"},
			recorded: phases{"required-1": running, "optional-1": running}, runs: phases{"required-1": successful, "optional-1": inconclusive},
			wantRecorded: phases{"required-1": successful, "optional-1": inconclusive}, wantPhase: inconclusive,
		},
		{
			// The Experiment terminates because its required analysis is done.
			// What the code does; whether the run it stops should count is the
			// question the fix plan leaves open.
			name:     "the required run had succeeded, the other was stopped and has ended Inconclusive: Inconclusive",
			analyses: []string{"required-1", "optional-1"},
			recorded: phases{"required-1": successful, "optional-1": running}, runs: phases{"required-1": successful, "optional-1": inconclusive},
			wantRecorded: phases{"required-1": successful, "optional-1": inconclusive}, wantPhase: inconclusive,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := withAnalyses(logicExperiment("a"), tt.analyses...)
			ex.Spec.Terminate = tt.terminate
			ex.Status = v1alpha1.ExperimentStatus{
				Phase:        running,
				AvailableAt:  earlier.DeepCopy(),
				AnalysisRuns: runStatuses(tt.recorded),
			}
			runs := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
			for name, phase := range tt.runs {
				require.NoError(t, runs.Add(&v1alpha1.AnalysisRun{
					ObjectMeta: metav1.ObjectMeta{Name: "exp-" + name, Namespace: ex.Namespace},
					Spec:       v1alpha1.AnalysisRunSpec{Terminate: true},
					Status:     v1alpha1.AnalysisRunStatus{Phase: phase, Message: "run message of " + name},
				}))
			}
			ec := &experimentContext{
				ex:                ex,
				newStatus:         ex.Status.DeepCopy(),
				isTerminating:     experimentutil.IsTerminating(ex),
				analysisRunLister: rolloutslisters.NewAnalysisRunLister(runs),
				recorder:          noEvents{},
				log:               log.NewEntry(log.New()),
			}
			// What reconcileTemplate leaves behind: the ReplicaSet of a
			// terminating Experiment is scaled down, and the template is done.
			templateStatus := v1alpha1.TemplateStatusRunning
			if ec.isTerminating {
				templateStatus = v1alpha1.TemplateStatusSuccessful
			}
			ec.newStatus.TemplateStatuses = templateStatuses(map[string]v1alpha1.TemplateStatusCode{"a": templateStatus})

			for _, analysis := range ex.Spec.Analyses {
				ec.reconcileAnalysisRun(analysis, nil, nil, nil)
			}
			got := ec.calculateStatus()

			recorded := phases{}
			for _, record := range got.AnalysisRuns {
				recorded[record.Name] = record.Phase
			}
			assert.Equal(t, tt.wantRecorded, recorded)
			assert.Equal(t, tt.wantPhase, got.Phase)
		})
	}
}

// TestCalculateEnqueueDuration is the table of when a reconcile asks to be
// run again: when the duration of the experiment is over, or when a template
// that is not yet at its replicas would exceed the progress deadline.
func TestCalculateEnqueueDuration(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	defer timeutil.SetNowTimeFunc(time.Now)
	ago := func(d time.Duration) *metav1.Time {
		t := metav1.NewTime(now.Add(-d))
		return &t
	}
	seconds := func(n int) *time.Duration {
		d := time.Duration(n) * time.Second
		return &d
	}
	thirty := int32(30)

	tests := []struct {
		name   string
		change func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus)
		want   *time.Duration
	}{
		{
			name: "no duration and every template at its replicas: nothing to wait for",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				status.AvailableAt = ago(10 * time.Second)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, AvailableReplicas: 1, LastTransitionTime: ago(10 * time.Second)}}
			},
			want: nil,
		},
		{
			name: "duration 30s, available for 10s: again in 20s",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.Duration = "30s"
				status.AvailableAt = ago(10 * time.Second)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, AvailableReplicas: 1, LastTransitionTime: ago(10 * time.Second)}}
			},
			want: seconds(20),
		},
		{
			name: "duration already over: no wait on its account",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.Duration = "5s"
				status.AvailableAt = ago(10 * time.Second)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, AvailableReplicas: 1, LastTransitionTime: ago(10 * time.Second)}}
			},
			want: nil,
		},
		{
			name: "a template progressing since now, default deadline: again in 600s",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing, LastTransitionTime: ago(0)}}
			},
			want: seconds(600),
		},
		{
			name: "progressDeadlineSeconds 30, progressing for 10s: again in 20s",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.ProgressDeadlineSeconds = &thirty
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing, LastTransitionTime: ago(10 * time.Second)}}
			},
			want: seconds(20),
		},
		{
			name: "a running template that lost its pod is watched for the deadline too",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.ProgressDeadlineSeconds = &thirty
				status.AvailableAt = ago(time.Minute)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, AvailableReplicas: 0, LastTransitionTime: ago(5 * time.Second)}}
			},
			want: seconds(25),
		},
		{
			name: "the earlier of the two wins",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.Duration = "60s"
				ex.Spec.ProgressDeadlineSeconds = &thirty
				status.AvailableAt = ago(10 * time.Second)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, AvailableReplicas: 0, LastTransitionTime: ago(10 * time.Second)}}
			},
			want: seconds(20),
		},
		{
			name: "a template without a transition time is not waited for",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing}}
			},
			want: nil,
		},
		{
			name: "a template that is finished is not waited for",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusSuccessful, AvailableReplicas: 0, LastTransitionTime: ago(5 * time.Second)}}
			},
			want: nil,
		},
		{
			name: "a terminating experiment is not requeued",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.Terminate = true
				ex.Spec.Duration = "30s"
				status.AvailableAt = ago(10 * time.Second)
				status.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing, LastTransitionTime: ago(0)}}
			},
			want: nil,
		},
		{
			name: "a finished experiment is not requeued",
			change: func(ex *v1alpha1.Experiment, status *v1alpha1.ExperimentStatus) {
				ex.Spec.Duration = "30s"
				status.Phase = v1alpha1.AnalysisPhaseSuccessful
				status.AvailableAt = ago(10 * time.Second)
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := logicExperiment("a")
			status := &v1alpha1.ExperimentStatus{Phase: v1alpha1.AnalysisPhaseRunning}
			tt.change(ex, status)

			got := calculateEnqueueDuration(ex, status)

			if tt.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, *tt.want, *got)
		})
	}
}

// TestCalculateExperimentConditions is the table of the Progressing condition
// and of the removal of a stale InvalidSpec condition.
func TestCalculateExperimentConditions(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	defer timeutil.SetNowTimeFunc(time.Now)
	earlier := metav1.NewTime(now.Add(-10 * time.Second))
	nowTime := metav1.NewTime(now)

	progressingCondition := func(status v1alpha1.ExperimentStatus) *v1alpha1.ExperimentCondition {
		return conditions.GetExperimentCondition(status, v1alpha1.ExperimentProgressing)
	}

	t.Run("a successful experiment is no longer progressing", func(t *testing.T) {
		ex := logicExperiment("a")
		got := calculateExperimentConditions(ex, v1alpha1.ExperimentStatus{Phase: v1alpha1.AnalysisPhaseSuccessful})

		cond := progressingCondition(*got)
		require.NotNil(t, cond)
		assert.Equal(t, corev1.ConditionFalse, cond.Status)
		assert.Equal(t, conditions.ExperimentCompleteReason, cond.Reason)
		assert.Equal(t, `Experiment "exp" has successfully ran and completed.`, cond.Message)
		assert.Equal(t, nowTime, cond.LastTransitionTime)
		assert.Equal(t, nowTime, cond.LastUpdateTime)
	})

	t.Run("a template status that is new counts as progress", func(t *testing.T) {
		ex := logicExperiment("a")
		newStatus := v1alpha1.ExperimentStatus{
			Phase:            v1alpha1.AnalysisPhasePending,
			TemplateStatuses: []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing}},
		}
		got := calculateExperimentConditions(ex, newStatus)

		cond := progressingCondition(*got)
		require.NotNil(t, cond)
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
		assert.Equal(t, conditions.ReplicaSetUpdatedReason, cond.Reason)
		assert.Equal(t, `Experiment "exp" is progressing.`, cond.Message)
		assert.Equal(t, nowTime, cond.LastTransitionTime)
	})

	t.Run("progress on a condition that is already true updates the time of the update only", func(t *testing.T) {
		ex := logicExperiment("a")
		old := v1alpha1.ExperimentCondition{
			Type: v1alpha1.ExperimentProgressing, Status: corev1.ConditionTrue, Reason: conditions.ReplicaSetUpdatedReason,
			LastUpdateTime: earlier, LastTransitionTime: earlier,
		}
		ex.Status = v1alpha1.ExperimentStatus{
			Phase:            v1alpha1.AnalysisPhasePending,
			TemplateStatuses: []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing, Replicas: 0}},
			Conditions:       []v1alpha1.ExperimentCondition{old},
		}
		newStatus := *ex.Status.DeepCopy()
		newStatus.TemplateStatuses[0].Replicas = 1

		got := calculateExperimentConditions(ex, newStatus)

		require.Len(t, got.Conditions, 1)
		cond := got.Conditions[0]
		assert.Equal(t, earlier, cond.LastTransitionTime, "the transition time is kept")
		assert.Equal(t, nowTime, cond.LastUpdateTime, "the update time is now")
	})

	t.Run("no change in the replica counts leaves the conditions alone", func(t *testing.T) {
		ex := logicExperiment("a")
		old := v1alpha1.ExperimentCondition{
			Type: v1alpha1.ExperimentProgressing, Status: corev1.ConditionTrue, Reason: conditions.ReplicaSetUpdatedReason,
			LastUpdateTime: earlier, LastTransitionTime: earlier,
		}
		ex.Status = v1alpha1.ExperimentStatus{
			Phase:            v1alpha1.AnalysisPhasePending,
			TemplateStatuses: []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing, Replicas: 1}},
			Conditions:       []v1alpha1.ExperimentCondition{old},
		}

		got := calculateExperimentConditions(ex, *ex.Status.DeepCopy())

		assert.Equal(t, []v1alpha1.ExperimentCondition{old}, got.Conditions)
	})

	t.Run("an available experiment within its duration is running", func(t *testing.T) {
		ex := logicExperiment("a")
		ex.Spec.Duration = "30s"
		ex.Status = v1alpha1.ExperimentStatus{
			Phase:            v1alpha1.AnalysisPhaseRunning,
			AvailableAt:      &earlier,
			TemplateStatuses: []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusRunning, Replicas: 1, AvailableReplicas: 1}},
		}

		got := calculateExperimentConditions(ex, *ex.Status.DeepCopy())

		cond := progressingCondition(*got)
		require.NotNil(t, cond)
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
		assert.Equal(t, conditions.NewRSAvailableReason, cond.Reason)
	})

	t.Run("an InvalidSpec condition goes when the spec is valid again", func(t *testing.T) {
		ex := logicExperiment("a")
		stale := v1alpha1.ExperimentCondition{
			Type: v1alpha1.InvalidExperimentSpec, Status: corev1.ConditionTrue, Reason: conditions.InvalidSpecReason,
			Message: "Experiment exp has empty template name at index 0",
		}
		ex.Status = v1alpha1.ExperimentStatus{Conditions: []v1alpha1.ExperimentCondition{stale}}
		newStatus := *ex.Status.DeepCopy()
		newStatus.Phase = v1alpha1.AnalysisPhasePending
		newStatus.TemplateStatuses = []v1alpha1.TemplateStatus{{Name: "a", Status: v1alpha1.TemplateStatusProgressing}}

		got := calculateExperimentConditions(ex, newStatus)

		assert.Nil(t, conditions.GetExperimentCondition(*got, v1alpha1.InvalidExperimentSpec))
		assert.NotNil(t, progressingCondition(*got))
	})

	t.Run("an InvalidSpec condition stays while the spec is invalid", func(t *testing.T) {
		ex := logicExperiment("")
		stale := v1alpha1.ExperimentCondition{
			Type: v1alpha1.InvalidExperimentSpec, Status: corev1.ConditionTrue, Reason: conditions.InvalidSpecReason,
			Message: "Experiment exp has empty template name at index 0",
		}
		ex.Status = v1alpha1.ExperimentStatus{Conditions: []v1alpha1.ExperimentCondition{stale}}

		got := calculateExperimentConditions(ex, *ex.Status.DeepCopy())

		assert.NotNil(t, conditions.GetExperimentCondition(*got, v1alpha1.InvalidExperimentSpec))
	})
}

// logicTemplates builds listers over AnalysisTemplates and
// ClusterAnalysisTemplates. A lister reads from an indexer; no client is
// involved.
type logicTemplates struct {
	templates        cache.Indexer
	clusterTemplates cache.Indexer
}

func newLogicTemplates() *logicTemplates {
	return &logicTemplates{
		templates:        cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc}),
		clusterTemplates: cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{}),
	}
}

// metric returns a metric that is just a name.
func metric(name string) v1alpha1.Metric {
	return v1alpha1.Metric{Name: name, Provider: v1alpha1.MetricProvider{Job: &v1alpha1.JobMetric{}}}
}

// isClusterName reports whether a template name of these tests stands for a
// ClusterAnalysisTemplate: those start with "cluster-".
func isClusterName(name string) bool { return strings.HasPrefix(name, "cluster-") }

// clusterScoped is the clusterScope field of a reference to that template.
func clusterScoped(name string) *bool {
	scoped := isClusterName(name)
	return &scoped
}

// refs builds references to other templates.
func refs(names ...string) []v1alpha1.AnalysisTemplateRef {
	var out []v1alpha1.AnalysisTemplateRef
	for _, name := range names {
		out = append(out, v1alpha1.AnalysisTemplateRef{TemplateName: name, ClusterScope: clusterScoped(name)})
	}
	return out
}

// add puts a template into the lister: a ClusterAnalysisTemplate if the name
// says so. argNames are arguments the template declares, without a value.
func (l *logicTemplates) add(t *testing.T, name string, metrics []v1alpha1.Metric, templateRefs []v1alpha1.AnalysisTemplateRef, argNames ...string) *logicTemplates {
	t.Helper()
	spec := v1alpha1.AnalysisTemplateSpec{Metrics: metrics, Templates: templateRefs}
	for _, arg := range argNames {
		spec.Args = append(spec.Args, v1alpha1.Argument{Name: arg})
	}
	if isClusterName(name) {
		require.NoError(t, l.clusterTemplates.Add(&v1alpha1.ClusterAnalysisTemplate{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: spec}))
	} else {
		require.NoError(t, l.templates.Add(&v1alpha1.AnalysisTemplate{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns"}, Spec: spec}))
	}
	return l
}

func (l *logicTemplates) context(ex *v1alpha1.Experiment) *experimentContext {
	return &experimentContext{
		ex:                            ex,
		analysisTemplateLister:        rolloutslisters.NewAnalysisTemplateLister(l.templates),
		clusterAnalysisTemplateLister: rolloutslisters.NewClusterAnalysisTemplateLister(l.clusterTemplates),
		log:                           log.NewEntry(log.New()),
	}
}

func metricNames(run *v1alpha1.AnalysisRun) []string {
	var names []string
	for _, m := range run.Spec.Metrics {
		names = append(names, m.Name)
	}
	return names
}

// TestNewAnalysisRunResolvesTemplates is the table of which metrics an
// AnalysisRun gets from the template an analysis names and from the templates
// that template refers to, and of what happens when one of them is missing.
func TestNewAnalysisRunResolvesTemplates(t *testing.T) {
	tests := []struct {
		name string
		// build adds the templates that exist.
		build func(t *testing.T, l *logicTemplates)
		// analysis is the template the experiment names: a name that starts
		// with "cluster-" is cluster-scoped.
		analysis    string
		wantMetrics []string
		wantErr     string
	}{
		{
			name: "a template with metrics",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "top", []v1alpha1.Metric{metric("m1"), metric("m2")}, nil)
			},
			analysis:    "top",
			wantMetrics: []string{"m1", "m2"},
		},
		{
			name: "a cluster template with metrics",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "cluster-top", []v1alpha1.Metric{metric("c1")}, nil)
			},
			analysis:    "cluster-top",
			wantMetrics: []string{"c1"},
		},
		{
			name: "templates that refer to templates, namespaced and cluster-scoped, one of them twice",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "top", []v1alpha1.Metric{metric("top-metric")}, refs("inner", "cluster-inner"))
				l.add(t, "inner", []v1alpha1.Metric{metric("inner-metric")}, refs("cluster-inner", "cluster-leaf"))
				l.add(t, "cluster-inner", []v1alpha1.Metric{metric("cluster-inner-metric")}, refs("cluster-leaf"))
				l.add(t, "cluster-leaf", []v1alpha1.Metric{metric("cluster-leaf-metric")}, nil)
			},
			analysis:    "top",
			wantMetrics: []string{"top-metric", "inner-metric", "cluster-inner-metric", "cluster-leaf-metric"},
		},
		{
			name: "a template that has only references",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "top", nil, refs("inner", "cluster-inner"))
				l.add(t, "inner", []v1alpha1.Metric{metric("inner-metric")}, nil)
				l.add(t, "cluster-inner", []v1alpha1.Metric{metric("cluster-inner-metric")}, nil)
			},
			analysis:    "top",
			wantMetrics: []string{"inner-metric", "cluster-inner-metric"},
		},
		{
			name: "a cluster template that refers to cluster templates",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "cluster-top", []v1alpha1.Metric{metric("c1")}, refs("cluster-inner"))
				l.add(t, "cluster-inner", []v1alpha1.Metric{metric("c2")}, nil)
			},
			analysis:    "cluster-top",
			wantMetrics: []string{"c1", "c2"},
		},
		{
			name:     "the template does not exist",
			build:    func(t *testing.T, l *logicTemplates) {},
			analysis: "top",
			wantErr:  `analysistemplate.argoproj.io "top" not found`,
		},
		{
			name:     "the cluster template does not exist",
			build:    func(t *testing.T, l *logicTemplates) {},
			analysis: "cluster-top",
			wantErr:  `clusteranalysistemplate.argoproj.io "cluster-top" not found`,
		},
		{
			name: "a template that the template refers to does not exist",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "top", []v1alpha1.Metric{metric("m1")}, refs("inner"))
			},
			analysis: "top",
			wantErr:  `analysistemplate.argoproj.io "inner" not found`,
		},
		{
			name: "a cluster template further down does not exist",
			build: func(t *testing.T, l *logicTemplates) {
				l.add(t, "cluster-top", []v1alpha1.Metric{metric("c1")}, refs("cluster-inner"))
				l.add(t, "cluster-inner", []v1alpha1.Metric{metric("c2")}, refs("cluster-leaf"))
			},
			analysis: "cluster-top",
			wantErr:  `clusteranalysistemplate.argoproj.io "cluster-leaf" not found`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := newLogicTemplates()
			tt.build(t, l)
			ec := l.context(logicExperiment("a"))
			analysis := v1alpha1.ExperimentAnalysisTemplateRef{
				Name:         "check",
				TemplateName: tt.analysis,
				ClusterScope: clusterScoped(tt.analysis),
			}

			run, err := ec.newAnalysisRun(analysis, nil, nil, nil, nil)

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.ElementsMatch(t, tt.wantMetrics, metricNames(run))
		})
	}
}

// TestNewAnalysisRunCarriesTheExperiment checks what the AnalysisRun takes
// from the Experiment besides the metrics: its name, its owner, the instance
// ID, the labels and annotations for runs, the arguments and the dry-run
// list. The same holds for a namespaced and for a cluster-scoped template.
func TestNewAnalysisRunCarriesTheExperiment(t *testing.T) {
	for _, templateName := range []string{"top", "cluster-top"} {
		t.Run(templateName, func(t *testing.T) {
			l := newLogicTemplates().add(t, templateName, []v1alpha1.Metric{metric("m1")}, nil, "arg-1")
			ex := logicExperiment("a")
			ex.Labels = map[string]string{v1alpha1.LabelKeyControllerInstanceID: "instance-1"}
			ec := l.context(ex)
			analysis := v1alpha1.ExperimentAnalysisTemplateRef{
				Name:         "check",
				TemplateName: templateName,
				ClusterScope: clusterScoped(templateName),
			}
			value := "value-1"
			args := []v1alpha1.Argument{{Name: "arg-1", Value: &value}}
			dryRun := []v1alpha1.DryRun{{MetricName: "m1"}}
			metadata := &v1alpha1.AnalysisRunMetadata{
				Labels:      map[string]string{"label-1": "x"},
				Annotations: map[string]string{"annotation-1": "y"},
			}

			run, err := ec.newAnalysisRun(analysis, args, dryRun, nil, metadata)
			require.NoError(t, err)

			assert.Equal(t, "exp-check", run.Name)
			assert.Equal(t, "ns", run.Namespace)
			owner := metav1.GetControllerOf(run)
			require.NotNil(t, owner)
			assert.Equal(t, "Experiment", owner.Kind)
			assert.Equal(t, ex.UID, owner.UID)
			assert.Equal(t, map[string]string{v1alpha1.LabelKeyControllerInstanceID: "instance-1", "label-1": "x"}, run.Labels)
			assert.Equal(t, map[string]string{"annotation-1": "y"}, run.Annotations)
			assert.Equal(t, dryRun, run.Spec.DryRun)
			assert.Equal(t, args, run.Spec.Args)
			assert.Equal(t, []string{"m1"}, metricNames(run))
		})
	}

	t.Run("an argument the template does not declare is left out", func(t *testing.T) {
		l := newLogicTemplates().add(t, "top", []v1alpha1.Metric{metric("m1")}, nil)
		ec := l.context(logicExperiment("a"))
		value := "value-1"

		run, err := ec.newAnalysisRun(v1alpha1.ExperimentAnalysisTemplateRef{Name: "check", TemplateName: "top"},
			[]v1alpha1.Argument{{Name: "arg-1", Value: &value}}, nil, nil, nil)
		require.NoError(t, err)

		assert.Empty(t, run.Spec.Args)
	})

	t.Run("an argument the template declares and nobody gives a value is an error", func(t *testing.T) {
		l := newLogicTemplates().add(t, "top", []v1alpha1.Metric{metric("m1")}, nil, "arg-1")
		ec := l.context(logicExperiment("a"))

		_, err := ec.newAnalysisRun(v1alpha1.ExperimentAnalysisTemplateRef{Name: "check", TemplateName: "top"}, nil, nil, nil, nil)

		assert.Error(t, err)
	})

	t.Run("without an instance ID and without metadata the run has neither", func(t *testing.T) {
		l := newLogicTemplates().add(t, "top", []v1alpha1.Metric{metric("m1")}, nil)
		ec := l.context(logicExperiment("a"))

		run, err := ec.newAnalysisRun(v1alpha1.ExperimentAnalysisTemplateRef{Name: "check", TemplateName: "top"}, nil, nil, nil, nil)
		require.NoError(t, err)

		assert.Empty(t, run.Labels)
		assert.Empty(t, run.Annotations)
	})
}

// TestResolveAnalysisRunArgs checks that the values of arguments can refer to
// the ReplicaSets of the templates, and that a reference to something else is
// an error.
func TestResolveAnalysisRunArgs(t *testing.T) {
	ex := logicExperiment("a")
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "exp-a", Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc123"}},
	}
	ec := &experimentContext{ex: ex, templateRSs: map[string]*appsv1.ReplicaSet{"a": rs}}
	str := func(s string) *string { return &s }

	resolved, err := ec.ResolveAnalysisRunArgs([]v1alpha1.Argument{
		{Name: "plain", Value: str("sss")},
		{Name: "name", Value: str("{{templates.a.replicaset.name}}")},
		{Name: "hash", Value: str("{{templates.a.podTemplateHash}}")},
		{Name: "unset"},
	})
	require.NoError(t, err)
	require.Len(t, resolved, 4)
	assert.Equal(t, "sss", *resolved[0].Value)
	assert.Equal(t, "exp-a", *resolved[1].Value)
	assert.Equal(t, "abc123", *resolved[2].Value)
	assert.Nil(t, resolved[3].Value, "an argument without a value stays without one")

	_, err = ec.ResolveAnalysisRunArgs([]v1alpha1.Argument{{Name: "bad", Value: str("{{not a real substitution}}")}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to resolve {{not a real substitution}}")
}

// TestReplicaSetSemanticallyEqual is the decision behind a name collision: a
// ReplicaSet that already has the name the experiment wants is the
// experiment's own only if this experiment controls it, the pod templates are
// equal, and it is annotated for the same experiment and template.
func TestReplicaSetSemanticallyEqual(t *testing.T) {
	ex := logicExperiment("a")
	ec := &experimentContext{ex: ex}
	wanted := newReplicaSetFromTemplate(ex, ex.Spec.Templates[0], nil)
	wanted.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(ex, controllerKind)}

	tests := []struct {
		name   string
		change func(existing *appsv1.ReplicaSet)
		want   bool
	}{
		{name: "the same ReplicaSet", change: func(existing *appsv1.ReplicaSet) {}, want: true},
		{
			name:   "no controller",
			change: func(existing *appsv1.ReplicaSet) { existing.OwnerReferences = nil },
		},
		{
			name: "controlled by something else",
			change: func(existing *appsv1.ReplicaSet) {
				existing.OwnerReferences[0].UID = types.UID("another-uid")
			},
		},
		{
			name: "another pod template",
			change: func(existing *appsv1.ReplicaSet) {
				existing.Spec.Template.Spec.Containers[0].Image = "another-image"
			},
		},
		{
			name: "annotated for another template",
			change: func(existing *appsv1.ReplicaSet) {
				existing.Annotations[v1alpha1.ExperimentTemplateNameAnnotationKey] = "b"
			},
		},
		{
			name: "annotated for another experiment",
			change: func(existing *appsv1.ReplicaSet) {
				existing.Annotations[v1alpha1.ExperimentNameAnnotationKey] = "another"
			},
		},
		{
			name:   "no annotations",
			change: func(existing *appsv1.ReplicaSet) { existing.Annotations = nil },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The existing ReplicaSet is what the API server returns: with the
			// defaults filled in.
			existing := wanted.DeepCopy()
			defaulted := corev1.PodTemplate{Template: existing.Spec.Template}
			corev1defaults.SetObjectDefaults_PodTemplate(&defaulted)
			existing.Spec.Template = defaulted.Template
			tt.change(existing)
			assert.Equal(t, tt.want, ec.isReplicaSetSemanticallyEqual(&wanted, existing))
		})
	}
}

// TestAnalysisRunUpdateConcernsExperiment: which updates of an AnalysisRun
// make the controller look at the run's Experiment again. Every update of a
// run that is complete does, as it always did; of a run that is not, the
// updates that change its phase, so that the Experiment can show it.
func TestAnalysisRunUpdateConcernsExperiment(t *testing.T) {
	run := func(phase v1alpha1.AnalysisPhase) *v1alpha1.AnalysisRun {
		return &v1alpha1.AnalysisRun{Status: v1alpha1.AnalysisRunStatus{Phase: phase}}
	}
	tests := []struct {
		name     string
		old, new *v1alpha1.AnalysisRun
		want     bool
	}{
		{"gets its first phase", run(""), run(v1alpha1.AnalysisPhasePending), true},
		{"starts to run", run(v1alpha1.AnalysisPhasePending), run(v1alpha1.AnalysisPhaseRunning), true},
		{"starts to run without having been pending", run(""), run(v1alpha1.AnalysisPhaseRunning), true},
		{"goes on running", run(v1alpha1.AnalysisPhaseRunning), run(v1alpha1.AnalysisPhaseRunning), false},
		{"has no phase yet", run(""), run(""), false},
		{"completes", run(v1alpha1.AnalysisPhaseRunning), run(v1alpha1.AnalysisPhaseSuccessful), true},
		{"is complete and changes otherwise", run(v1alpha1.AnalysisPhaseFailed), run(v1alpha1.AnalysisPhaseFailed), true},
		{"what it was is not known, and it runs", nil, run(v1alpha1.AnalysisPhaseRunning), false},
		{"what it was is not known, and it is complete", nil, run(v1alpha1.AnalysisPhaseInconclusive), true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, analysisRunUpdateConcernsExperiment(test.old, test.new))
		})
	}
}

// TestReplicaSetNameHolder: a ReplicaSet has the name an Experiment wants for
// one of its templates, and is not that Experiment's. Whose it is decides
// what the controller does: it waits for what a deleted Experiment of the
// same name left behind, which the garbage collector removes, and gives up
// on anything else, with a message that says whose the ReplicaSet is.
func TestReplicaSetNameHolder(t *testing.T) {
	ex := logicExperiment("a")
	controlledBy := func(kind, name string, uid types.UID) *appsv1.ReplicaSet {
		isController := true
		return &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
			Name: "exp-a",
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "Deployment", Name: "not-the-controller", UID: "other-uid"},
				{Kind: kind, Name: name, UID: uid, Controller: &isController},
			},
		}}
	}
	tests := []struct {
		name     string
		rs       *appsv1.ReplicaSet
		holder   string
		leftover bool
	}{
		{"no controller", &appsv1.ReplicaSet{}, "controlled by nothing", false},
		{"another Experiment", controlledBy("Experiment", "ex", "another-uid"), "controlled by Experiment 'ex'", false},
		{"a Rollout of the same name", controlledBy("Rollout", ex.Name, "another-uid"), "controlled by Rollout 'exp'", false},
		{"an earlier Experiment of the same name", controlledBy("Experiment", ex.Name, "earlier-uid"), "controlled by an earlier Experiment 'exp'", true},
		{"this Experiment", controlledBy("Experiment", ex.Name, ex.UID), "this Experiment's, with another pod template or other annotations", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			holder, leftover := replicaSetNameHolder(ex, test.rs)
			assert.Equal(t, test.holder, holder)
			assert.Equal(t, test.leftover, leftover)
		})
	}
}

// TestReplicaSetsByTemplate is the table of which ReplicaSets the controller
// takes for the templates of an experiment.
func TestReplicaSetsByTemplate(t *testing.T) {
	ex := logicExperiment("a", "b")
	owned := func(name, template string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			Namespace:       ex.Namespace,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(ex, controllerKind)},
			Annotations:     newReplicaSetAnnotations(ex.Name, template),
		}}
	}

	t.Run("one ReplicaSet per template", func(t *testing.T) {
		rsA, rsB := owned("exp-a", "a"), owned("exp-b", "b")

		got, err := replicaSetsByTemplate(ex, []*appsv1.ReplicaSet{rsB, rsA})

		require.NoError(t, err)
		assert.Equal(t, map[string]*appsv1.ReplicaSet{"a": rsA, "b": rsB}, got)
	})

	t.Run("ReplicaSets that are not the experiment's are left alone", func(t *testing.T) {
		noOwner := owned("no-owner", "a")
		noOwner.OwnerReferences = nil
		otherOwner := owned("other-owner", "a")
		otherOwner.OwnerReferences[0].UID = types.UID("another-uid")
		notController := owned("not-controller", "a")
		notController.OwnerReferences[0].Controller = nil
		noAnnotations := owned("no-annotations", "a")
		noAnnotations.Annotations = nil
		otherExperiment := owned("other-experiment", "a")
		otherExperiment.Annotations[v1alpha1.ExperimentNameAnnotationKey] = "another"
		noTemplate := owned("no-template", "")
		unknownTemplate := owned("unknown-template", "c")
		rsB := owned("exp-b", "b")

		got, err := replicaSetsByTemplate(ex, []*appsv1.ReplicaSet{
			noOwner, otherOwner, notController, noAnnotations, otherExperiment, noTemplate, unknownTemplate, rsB,
		})

		require.NoError(t, err)
		assert.Equal(t, map[string]*appsv1.ReplicaSet{"b": rsB}, got)
	})

	t.Run("two ReplicaSets for one template is an error", func(t *testing.T) {
		_, err := replicaSetsByTemplate(ex, []*appsv1.ReplicaSet{owned("exp-a", "a"), owned("exp-a-again", "a")})

		assert.EqualError(t, err, "multiple ReplicaSets match single experiment template: a")
	})
}

// TestNewReplicaSetFromTemplateFields checks what the ReplicaSet of a
// template looks like: its name, its owner, the annotations that tie it to
// the template, and the pod template hash on its labels, its selector and its
// pods.
func TestNewReplicaSetFromTemplateFields(t *testing.T) {
	ex := logicExperiment("a")
	template := ex.Spec.Templates[0]
	template.MinReadySeconds = 7

	rs := newReplicaSetFromTemplate(ex, template, nil)

	assert.Equal(t, "exp-a", rs.Name)
	assert.Equal(t, "ns", rs.Namespace)
	owner := metav1.GetControllerOf(&rs)
	require.NotNil(t, owner)
	assert.Equal(t, "Experiment", owner.Kind)
	assert.Equal(t, ex.UID, owner.UID)
	assert.Equal(t, map[string]string{
		v1alpha1.ExperimentNameAnnotationKey:         "exp",
		v1alpha1.ExperimentTemplateNameAnnotationKey: "a",
	}, rs.Annotations)

	podHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	require.NotEmpty(t, podHash)
	assert.Equal(t, map[string]string{"app": "a", v1alpha1.DefaultRolloutUniqueLabelKey: podHash}, rs.Labels)
	assert.Equal(t, map[string]string{"app": "a", v1alpha1.DefaultRolloutUniqueLabelKey: podHash}, rs.Spec.Selector.MatchLabels)
	assert.Equal(t, map[string]string{"app": "a", v1alpha1.DefaultRolloutUniqueLabelKey: podHash}, rs.Spec.Template.Labels)
	assert.Equal(t, template.Template.Spec, rs.Spec.Template.Spec)
	assert.Equal(t, int32(7), rs.Spec.MinReadySeconds)
	require.NotNil(t, rs.Spec.Replicas)
	assert.Equal(t, int32(0), *rs.Spec.Replicas, "the ReplicaSet starts without replicas")

	// The template of the experiment is not changed.
	assert.Equal(t, map[string]string{"app": "a"}, template.Template.Labels)
	assert.Equal(t, map[string]string{"app": "a"}, template.Selector.MatchLabels)

	t.Run("the hash does not depend on a hash label the template brings along", func(t *testing.T) {
		withLabel := *template.DeepCopy()
		withLabel.Template.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] = "from-somewhere-else"

		got := newReplicaSetFromTemplate(ex, withLabel, nil)

		assert.Equal(t, podHash, got.Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
	})

	t.Run("another pod template gives another hash", func(t *testing.T) {
		other := *template.DeepCopy()
		other.Template.Spec.Containers[0].Image = "another-image"

		got := newReplicaSetFromTemplate(ex, other, nil)

		assert.NotEqual(t, podHash, got.Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
	})
}

// TestServiceRecordedFromExistingService covers a reconcile that starts from a
// status without the Service name, as one does when the informer has not yet
// delivered the status update of the reconcile that created the Service. It
// must record the Service that exists. The status patch replaces the whole
// templateStatuses list, so a status written without the name loses it for
// good.
func TestServiceRecordedFromExistingService(t *testing.T) {
	template := v1alpha1.TemplateSpec{Name: "bar", Service: &v1alpha1.TemplateService{}}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "foo-bar",
			Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc123"},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Ports: []corev1.ContainerPort{{ContainerPort: 80}}}},
				},
			},
		},
	}
	exCtx := &experimentContext{
		templateServices: map[string]*corev1.Service{
			"bar": {ObjectMeta: metav1.ObjectMeta{Name: "foo-bar"}},
		},
	}
	staleStatus := &v1alpha1.TemplateStatus{Name: "bar"}

	exCtx.createTemplateService(&template, staleStatus, rs)

	assert.Equal(t, "foo-bar", staleStatus.ServiceName)
	assert.Equal(t, "abc123", staleStatus.PodTemplateHash)
}
