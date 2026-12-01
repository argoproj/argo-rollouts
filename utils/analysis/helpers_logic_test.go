package analysis

// What CreateWithCollisionCounter does when the name of the run it is to
// create is taken, as a table of values: createWithCollisionCounter is called
// with a create and a get that answer from a list of runs, the way the API
// server answers for the AnalysisRuns of one namespace. That the API server
// answers so, and what the Rollout and the Experiment controllers do with the
// run they get back, is tested on a cluster in test/e2e
// (TestRolloutAnalysisRunsFollowTheCanary, TestExperimentAdoptsAnalysisRun,
// TestRolloutTakesBackWhatItCreatedWhenItsStatusWriteFailed,
// TestExperimentAnalysisRunCreateError).

import (
	"errors"
	"testing"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

const (
	// ownerUID is the UID of the Rollout that asks for the run.
	ownerUID = types.UID("3f0c2b8e-5d1a-4c7e-9b6f-2a8d4e1c7b90")
	// anotherOwnerUID is the UID of another Rollout of the same name, one that
	// was deleted and created again.
	anotherOwnerUID = types.UID("8a1e6d4c-2b9f-4e3a-a7c5-6f0b1d9e2c48")
)

var analysisRunsResource = schema.GroupResource{Group: "argoproj.io", Resource: "analysisruns"}

// controlledBy is the owner reference that a Rollout puts on the runs it
// creates, for a Rollout named guestbook with the given UID.
func controlledBy(uid types.UID) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion:         "argoproj.io/v1alpha1",
		Kind:               "Rollout",
		Name:               "guestbook",
		UID:                uid,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}
}

// askedFor is a run as a Rollout asks for it: a name, an owner that controls
// it, one metric and one argument. change, if given, changes it.
func askedFor(name string, change ...func(*v1alpha1.AnalysisRun)) *v1alpha1.AnalysisRun {
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			Namespace:       metav1.NamespaceDefault,
			OwnerReferences: []metav1.OwnerReference{controlledBy(ownerUID)},
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{{
				Name:             "success-rate",
				SuccessCondition: "result == 'ok'",
				Provider: v1alpha1.MetricProvider{
					Web: &v1alpha1.WebMetric{URL: "http://metrics.default.svc/success-rate"},
				},
			}},
			Args: []v1alpha1.Argument{{Name: "service", Value: ptr.To("guestbook")}},
		},
	}
	for _, c := range change {
		c(run)
	}
	return run
}

// taken is a run that the namespace has already: askedFor, with the given
// phase and what the API server sets on a run it has stored.
func taken(name string, phase v1alpha1.AnalysisPhase, change ...func(*v1alpha1.AnalysisRun)) *v1alpha1.AnalysisRun {
	run := askedFor(name, change...)
	run.UID = types.UID("existing-" + name)
	run.ResourceVersion = "1"
	run.Status.Phase = phase
	return run
}

// created is what the API server hands back for a run it has created from
// askedFor(name).
func created(name string) *v1alpha1.AnalysisRun {
	run := askedFor(name)
	run.UID = types.UID("created-" + name)
	run.ResourceVersion = "2"
	return run
}

// analysisRunsOfANamespace stands in for the API server, for the
// AnalysisRuns of one namespace. A create of a name that is taken is refused
// with AlreadyExists, and a get of a name that is not there with NotFound; a
// name in createErrs or getErrs gets that error instead. Every call is
// recorded, in order, as "create NAME" or "get NAME". A create after 20 calls
// fails, so that a loop that would not end ends in an error the table shows.
type analysisRunsOfANamespace struct {
	runs       map[string]*v1alpha1.AnalysisRun
	createErrs map[string]error
	getErrs    map[string]error
	calls      []string
}

func (n *analysisRunsOfANamespace) create(run *v1alpha1.AnalysisRun) (*v1alpha1.AnalysisRun, error) {
	if len(n.calls) >= 20 {
		return nil, errors.New("more than 20 calls")
	}
	n.calls = append(n.calls, "create "+run.Name)
	if err := n.createErrs[run.Name]; err != nil {
		return nil, err
	}
	if _, ok := n.runs[run.Name]; ok {
		return nil, k8serrors.NewAlreadyExists(analysisRunsResource, run.Name)
	}
	stored := run.DeepCopy()
	stored.UID = types.UID("created-" + run.Name)
	stored.ResourceVersion = "2"
	n.runs[run.Name] = stored
	return stored.DeepCopy(), nil
}

func (n *analysisRunsOfANamespace) get(name string) (*v1alpha1.AnalysisRun, error) {
	n.calls = append(n.calls, "get "+name)
	if err := n.getErrs[name]; err != nil {
		return nil, err
	}
	run, ok := n.runs[name]
	if !ok {
		return nil, k8serrors.NewNotFound(analysisRunsResource, name)
	}
	return run.DeepCopy(), nil
}

// TestCreateWithCollisionCounterTakesOrNumbersARun: which run
// CreateWithCollisionCounter returns, the calls it makes to the API server
// for it, in order, and what it logs.
func TestCreateWithCollisionCounterTakesOrNumbersARun(t *testing.T) {
	failed := errors.New("intentional error")
	terminate := func(run *v1alpha1.AnalysisRun) { run.Spec.Terminate = true }
	anotherOwner := func(run *v1alpha1.AnalysisRun) {
		run.OwnerReferences = []metav1.OwnerReference{controlledBy(anotherOwnerUID)}
	}
	noOwner := func(run *v1alpha1.AnalysisRun) { run.OwnerReferences = nil }
	ownerThatDoesNotControl := func(run *v1alpha1.AnalysisRun) { run.OwnerReferences[0].Controller = ptr.To(false) }
	anotherMetric := func(run *v1alpha1.AnalysisRun) { run.Spec.Metrics[0].Name = "error-rate" }
	anotherArgument := func(run *v1alpha1.AnalysisRun) { run.Spec.Args[0].Value = ptr.To("guestbook-preview") }

	for _, tt := range []struct {
		name       string
		existing   []*v1alpha1.AnalysisRun
		run        *v1alpha1.AnalysisRun
		createErrs map[string]error
		getErrs    map[string]error
		want       *v1alpha1.AnalysisRun
		wantErr    string
		calls      []string
		logs       []string
	}{
		// The rows of the old tests TestCreateWithCollisionCounterNoController,
		// TestCreateWithCollisionCounterError,
		// TestCreateWithCollisionCounterStillRunning and
		// TestCreateWithCollisionCounter, in that order, with the calls.
		{
			name:     "a run without an owner reference is refused before any call",
			existing: []*v1alpha1.AnalysisRun{taken("foo", "")},
			run:      askedFor("foo", noOwner),
			wantErr:  "Supplied run does not have an owner reference",
		},
		{
			name:       "a create that fails other than with AlreadyExists returns its error, and nothing is read",
			existing:   []*v1alpha1.AnalysisRun{taken("foo", "")},
			run:        askedFor("foo"),
			createErrs: map[string]error{"foo": failed},
			wantErr:    "intentional error",
			calls:      []string{"create foo"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that has no phase yet: that run, and no second create",
			existing: []*v1alpha1.AnalysisRun{taken("foo", "")},
			run:      askedFor("foo"),
			want:     taken("foo", ""),
			calls:    []string{"create foo", "get foo"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: , equal: true, controllerUIDEqual: true)"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that Failed: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseFailed)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Failed, equal: true, controllerUIDEqual: true)"},
		},

		// The rows no old test had.
		{
			name:    "a run whose owner reference is not a controller reference is refused before any call",
			run:     askedFor("foo", ownerThatDoesNotControl),
			wantErr: "Supplied run does not have an owner reference",
		},
		{
			name:  "a name that is free: the run is created under it",
			run:   askedFor("foo"),
			want:  created("foo"),
			calls: []string{"create foo"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that is Running: that run, and no second create",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning)},
			run:      askedFor("foo"),
			want:     taken("foo", v1alpha1.AnalysisPhaseRunning),
			calls:    []string{"create foo", "get foo"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: true, controllerUIDEqual: true)"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that is Successful: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseSuccessful)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Successful, equal: true, controllerUIDEqual: true)"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that is in Error: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseError)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Error, equal: true, controllerUIDEqual: true)"},
		},
		{
			name:     "the name is taken by an equal run of the same owner that is Inconclusive: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseInconclusive)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Inconclusive, equal: true, controllerUIDEqual: true)"},
		},
		{
			name:     "foo and foo.1 are taken by runs that have ended: the run is created as foo.2",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseFailed), taken("foo.1", v1alpha1.AnalysisPhaseSuccessful)},
			run:      askedFor("foo"),
			want:     created("foo.2"),
			calls:    []string{"create foo", "get foo", "create foo.1", "get foo.1", "create foo.2"},
			logs: []string{
				"Encountered collision of existing analysisrun foo (phase: Failed, equal: true, controllerUIDEqual: true)",
				"Encountered collision of existing analysisrun foo.1 (phase: Successful, equal: true, controllerUIDEqual: true)",
			},
		},
		{
			name:     "foo has ended and foo.1 is an equal run of the same owner that is Running: foo.1, and no third create",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseFailed), taken("foo.1", v1alpha1.AnalysisPhaseRunning)},
			run:      askedFor("foo"),
			want:     taken("foo.1", v1alpha1.AnalysisPhaseRunning),
			calls:    []string{"create foo", "get foo", "create foo.1", "get foo.1"},
			logs: []string{
				"Encountered collision of existing analysisrun foo (phase: Failed, equal: true, controllerUIDEqual: true)",
				"Encountered collision of existing analysisrun foo.1 (phase: Running, equal: true, controllerUIDEqual: true)",
			},
		},
		{
			name:     "the name is taken by an equal Running run of another owner of the same name: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, anotherOwner)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: true, controllerUIDEqual: false)"},
		},
		{
			name:     "the name is taken by an equal Running run that no owner controls: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, noOwner)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: true, controllerUIDEqual: false)"},
		},
		{
			name:     "the name is taken by an equal Running run that the same owner owns but does not control: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, ownerThatDoesNotControl)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: true, controllerUIDEqual: false)"},
		},
		{
			name:     "the name is taken by a Running run of the same owner with another metric: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, anotherMetric)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: false, controllerUIDEqual: true)"},
		},
		{
			name:     "the name is taken by a Running run of the same owner with another value of an argument: the run is created as foo.1",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, anotherArgument)},
			run:      askedFor("foo"),
			want:     created("foo.1"),
			calls:    []string{"create foo", "get foo", "create foo.1"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: false, controllerUIDEqual: true)"},
		},
		{
			name:     "the get after AlreadyExists fails: its error, and no second create",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseFailed)},
			run:      askedFor("foo"),
			getErrs:  map[string]error{"foo": failed},
			wantErr:  "intentional error",
			calls:    []string{"create foo", "get foo"},
		},
		{
			name:       "the create of foo.1 fails other than with AlreadyExists: its error, and nothing more",
			existing:   []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseFailed)},
			run:        askedFor("foo"),
			createErrs: map[string]error{"foo.1": failed},
			wantErr:    "intentional error",
			calls:      []string{"create foo", "get foo", "create foo.1"},
			logs:       []string{"Encountered collision of existing analysisrun foo (phase: Failed, equal: true, controllerUIDEqual: true)"},
		},
		{
			// What the code does. A run of the same owner that has been told
			// to terminate and has not ended yet is taken as the new run:
			// IsSemanticallyEqual leaves spec.terminate out, and Running is
			// not a phase that has ended. It looks wrong because the caller
			// asked for a run that measures and gets back one that is
			// stopping. A Rollout that retries an aborted step before the
			// run of the aborted attempt has ended takes that run as the run
			// of its step and creates no foo.1
			// (test/migration-reports/rollout/survey-analysis-experiment.md,
			// B12). By reading analysis/analysis.go, a run told to terminate
			// before a measurement has failed ends Successful, so the step
			// may pass without the analysis it asked for. Not tried on a
			// cluster.
			name:     "the name is taken by an equal Running run of the same owner that was told to terminate: that run is taken",
			existing: []*v1alpha1.AnalysisRun{taken("foo", v1alpha1.AnalysisPhaseRunning, terminate)},
			run:      askedFor("foo"),
			want:     taken("foo", v1alpha1.AnalysisPhaseRunning, terminate),
			calls:    []string{"create foo", "get foo"},
			logs:     []string{"Encountered collision of existing analysisrun foo (phase: Running, equal: true, controllerUIDEqual: true)"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			namespace := &analysisRunsOfANamespace{
				runs:       map[string]*v1alpha1.AnalysisRun{},
				createErrs: tt.createErrs,
				getErrs:    tt.getErrs,
			}
			for _, run := range tt.existing {
				namespace.runs[run.Name] = run.DeepCopy()
			}
			logger, hook := logtest.NewNullLogger()

			got, err := createWithCollisionCounter(logrus.NewEntry(logger), namespace.create, namespace.get, *tt.run)

			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.calls, namespace.calls, "the calls to the API server")
			var logs []string
			for _, entry := range hook.AllEntries() {
				logs = append(logs, entry.Message)
			}
			assert.Equal(t, tt.logs, logs)
		})
	}
}
