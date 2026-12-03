package list

// What `list rollouts` and `list experiments` print for a list. The two
// functions that print are called with a list and with buffers; there is no
// client and no cluster.

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// The moment the clock of these tests stands at.
var listTime = time.Date(2024, time.March, 9, 8, 30, 15, 0, time.FixedZone("JST", 9*60*60))

func setClock(t *testing.T) {
	t.Helper()
	timeutil.SetNowTimeFunc(func() time.Time { return listTime })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
}

// canary is the canary Rollout of the old tests of the command: 5 replicas
// wanted, at step 1 of 3 (set weight 10, pause, set weight 20).
func canary(change ...func(*v1alpha1.Rollout)) v1alpha1.Rollout {
	ro := v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "can-guestbook", Namespace: "test"},
		Spec: v1alpha1.RolloutSpec{
			Replicas: ptr.To[int32](5),
			Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{Steps: []v1alpha1.CanaryStep{
				{SetWeight: ptr.To[int32](10)},
				{Pause: &v1alpha1.RolloutPause{Duration: v1alpha1.DurationFromInt(60)}},
				{SetWeight: ptr.To[int32](20)},
			}}},
		},
		Status: v1alpha1.RolloutStatus{CurrentStepIndex: ptr.To[int32](1), Replicas: 4, ReadyReplicas: 1, UpdatedReplicas: 3, AvailableReplicas: 2},
	}
	for _, c := range change {
		c(&ro)
	}
	return ro
}

// blueGreen is the blue-green Rollout of the old tests, with the same counts.
func blueGreen(change ...func(*v1alpha1.Rollout)) v1alpha1.Rollout {
	ro := v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "bg-guestbook", Namespace: "test"},
		Spec: v1alpha1.RolloutSpec{
			Replicas: ptr.To[int32](5),
			Strategy: v1alpha1.RolloutStrategy{BlueGreen: &v1alpha1.BlueGreenStrategy{}},
		},
		Status: v1alpha1.RolloutStatus{CurrentStepIndex: ptr.To[int32](1), Replicas: 4, ReadyReplicas: 1, UpdatedReplicas: 3, AvailableReplicas: 2},
	}
	for _, c := range change {
		c(&ro)
	}
	return ro
}

// The expected texts end their lines as the command does: the last column is
// padded to its width. A "·" stands for each of those blanks, so that they
// can be seen and are not lost to an editor.
func table(text string) string {
	return strings.ReplaceAll(strings.TrimPrefix(text, "\n"), "·", " ")
}

func TestRolloutTable(t *testing.T) {
	setClock(t)
	for _, row := range []struct {
		name     string
		flags    ListOptions
		rollouts []v1alpha1.Rollout
		stdout   string
		stderr   string
	}{
		{
			// TestListRolloutsNoResources.
			name:   "no Rollout: a line on stderr and no table",
			stderr: "No resources found.\n",
		},
		{
			// With --watch the lines of the watch follow, and need a header.
			name:  "no Rollout, with --watch: the header",
			flags: ListOptions{watch: true},
			stdout: table(`
NAME  STRATEGY  STATUS  STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
`),
		},
		{
			// TestListCanaryRollout.
			name:     "a canary: step 1 of 3, the weight of the last setWeight step up to there",
			rollouts: []v1alpha1.Rollout{canary()},
			stdout: table(`
NAME           STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           2········
`),
		},
		{
			// TestListBlueGreenResource.
			name:     "a blue-green: no step and no weight",
			rollouts: []v1alpha1.Rollout{blueGreen()},
			stdout: table(`
NAME          STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
bg-guestbook  BlueGreen  Progressing   -     -           1/4    5        3           2········
`),
		},
		{
			// The table TestListWithWatch began with.
			name:     "two Rollouts: in the order of the list, the columns as wide as the longest name",
			rollouts: []v1alpha1.Rollout{blueGreen(), canary()},
			stdout: table(`
NAME           STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
bg-guestbook   BlueGreen  Progressing   -     -           1/4    5        3           2········
can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           2········
`),
		},
		{
			// TestListNamespaceAndTimestamp, which looked for the header and
			// for the line without its timestamp.
			name:     "--all-namespaces and --timestamps: two columns in front, the time in UTC",
			flags:    ListOptions{allNamespaces: true, timestamps: true},
			rollouts: []v1alpha1.Rollout{canary()},
			stdout: table(`
TIMESTAMP             NAMESPACE  NAME           STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
2024-03-08T23:30:15Z  test       can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           2········
`),
		},
		{
			name:     "--all-namespaces alone",
			flags:    ListOptions{allNamespaces: true},
			rollouts: []v1alpha1.Rollout{canary(), blueGreen(func(ro *v1alpha1.Rollout) { ro.Namespace = "another-namespace" })},
			stdout: table(`
NAMESPACE          NAME           STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
test               can-guestbook  Canary     Progressing   1/3   10          1/4    5        3           2········
another-namespace  bg-guestbook   BlueGreen  Progressing   -     -           1/4    5        3           2········
`),
		},
		{
			name:     "--timestamps alone",
			flags:    ListOptions{timestamps: true},
			rollouts: []v1alpha1.Rollout{blueGreen()},
			stdout: table(`
TIMESTAMP             NAME          STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
2024-03-08T23:30:15Z  bg-guestbook  BlueGreen  Progressing   -     -           1/4    5        3           2········
`),
		},
		{
			name: "the columns of a canary: status, step, weight, counts",
			rollouts: []v1alpha1.Rollout{
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "paused-at-0"
					ro.Status.CurrentStepIndex = ptr.To[int32](0)
					ro.Status.PauseConditions = []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonCanaryPauseStep}}
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "in-its-last-step"
					ro.Status.CurrentStepIndex = ptr.To[int32](2)
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "done"
					ro.Status = v1alpha1.RolloutStatus{CurrentStepIndex: ptr.To[int32](3), Replicas: 5, ReadyReplicas: 5, UpdatedReplicas: 5, AvailableReplicas: 5, StableRS: "abc", CurrentPodHash: "abc"}
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "aborted"
					ro.Status.Abort = true
					ro.Status.Phase = v1alpha1.RolloutPhaseDegraded
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "no-step-recorded"
					ro.Status.CurrentStepIndex = nil
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "no-steps"
					ro.Spec.Strategy.Canary.Steps = nil
				}),
				canary(func(ro *v1alpha1.Rollout) {
					ro.Name = "replicas-not-set"
					ro.Spec.Replicas = nil
					ro.Status = v1alpha1.RolloutStatus{CurrentStepIndex: ptr.To[int32](1)}
				}),
			},
			stdout: table(`
NAME              STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
paused-at-0       Canary     Paused        0/3   10          1/4    5        3           2········
in-its-last-step  Canary     Progressing   2/3   20          1/4    5        3           2········
done              Canary     Healthy       3/3   100         5/5    5        5           5········
aborted           Canary     Degraded      1/3   0           1/4    5        3           2········
no-step-recorded  Canary     Progressing   -     10          1/4    5        3           2········
no-steps          Canary     Progressing   -     100         1/4    5        3           2········
replicas-not-set  Canary     Progressing   1/3   10          0/0    1        0           0········
`),
		},
		{
			name: "a Rollout without a strategy",
			rollouts: []v1alpha1.Rollout{blueGreen(func(ro *v1alpha1.Rollout) {
				ro.Name = "no-strategy"
				ro.Spec.Strategy.BlueGreen = nil
			})},
			stdout: table(`
NAME         STRATEGY   STATUS        STEP  SET-WEIGHT  READY  DESIRED  UP-TO-DATE  AVAILABLE
no-strategy  unknown    Progressing   -     -           1/4    5        3           2········
`),
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			streams, _, out, errOut := genericclioptions.NewTestIOStreams()
			o := row.flags
			o.ArgoRolloutsOptions = options.ArgoRolloutsOptions{IOStreams: streams}

			err := o.PrintRolloutTable(&v1alpha1.RolloutList{Items: row.rollouts})

			assert.NoError(t, err)
			assert.Equal(t, row.stdout, out.String())
			assert.Equal(t, row.stderr, errOut.String())
		})
	}
}

func TestExperimentTable(t *testing.T) {
	setClock(t)
	ago := func(d time.Duration) *metav1.Time { return ptr.To(metav1.NewTime(listTime.Add(-d))) }
	// experiment is the Experiment of the old test of the command: created a
	// week ago, to run for three hours, available for a little over an hour.
	experiment := func(change ...func(*v1alpha1.Experiment)) v1alpha1.Experiment {
		exp := v1alpha1.Experiment{
			ObjectMeta: metav1.ObjectMeta{Name: "my-experiment", Namespace: "test", CreationTimestamp: *ago(7 * 24 * time.Hour)},
			Spec:       v1alpha1.ExperimentSpec{Duration: "3h"},
			Status:     v1alpha1.ExperimentStatus{Phase: v1alpha1.AnalysisPhaseRunning, AvailableAt: ago(time.Hour + 30*time.Second)},
		}
		for _, c := range change {
			c(&exp)
		}
		return exp
	}
	named := func(name string) func(*v1alpha1.Experiment) {
		return func(exp *v1alpha1.Experiment) { exp.Name = name }
	}

	for _, row := range []struct {
		name        string
		flags       ListOptions
		experiments []v1alpha1.Experiment
		stdout      string
		stderr      string
	}{
		{
			// TestListExperimentsNoResources.
			name:   "no Experiment: a line on stderr and no table",
			stderr: "No resources found.\n",
		},
		{
			// TestListExperiments, on a clock that went on running: there the
			// Experiment was available for an hour and the time the test took.
			name:  "--all-namespaces: two Experiments in the order of the list, one with a duration and one without",
			flags: ListOptions{allNamespaces: true},
			experiments: []v1alpha1.Experiment{
				experiment(named("my-experiment2"), func(exp *v1alpha1.Experiment) {
					exp.Namespace = "my-other-namespace"
					exp.Spec.Duration = ""
				}),
				experiment(),
			},
			stdout: table(`
NAMESPACE           NAME            STATUS   DURATION  REMAINING  AGE
my-other-namespace  my-experiment2  Running  -         -          7d·
test                my-experiment   Running  3h        119m       7d·
`),
		},
		{
			name: "what is left of the duration",
			experiments: []v1alpha1.Experiment{
				experiment(named("just-available"), func(exp *v1alpha1.Experiment) { exp.Status.AvailableAt = ago(0) }),
				experiment(named("not-available-yet"), func(exp *v1alpha1.Experiment) {
					exp.Status.Phase = v1alpha1.AnalysisPhasePending
					exp.Status.AvailableAt = nil
				}),
				experiment(named("a-minute-left"), func(exp *v1alpha1.Experiment) { exp.Status.AvailableAt = ago(3*time.Hour - time.Minute) }),
				experiment(named("its-time-is-up-now"), func(exp *v1alpha1.Experiment) { exp.Status.AvailableAt = ago(3 * time.Hour) }),
				experiment(named("over-its-time"), func(exp *v1alpha1.Experiment) { exp.Status.AvailableAt = ago(4 * time.Hour) }),
				experiment(named("successful"), func(exp *v1alpha1.Experiment) { exp.Status.Phase = v1alpha1.AnalysisPhaseSuccessful }),
				experiment(named("failed"), func(exp *v1alpha1.Experiment) { exp.Status.Phase = v1alpha1.AnalysisPhaseFailed }),
				experiment(named("ninety-seconds"), func(exp *v1alpha1.Experiment) {
					exp.Spec.Duration = "90s"
					exp.Status.AvailableAt = ago(30 * time.Second)
					exp.CreationTimestamp = *ago(45 * time.Second)
				}),
				experiment(named("no-phase-yet"), func(exp *v1alpha1.Experiment) {
					exp.Status = v1alpha1.ExperimentStatus{}
					exp.CreationTimestamp = *ago(0)
				}),
			},
			stdout: table(`
NAME                STATUS      DURATION  REMAINING  AGE
just-available      Running     3h        3h         7d·
not-available-yet   Pending     3h        -          7d·
a-minute-left       Running     3h        60s        7d·
its-time-is-up-now  Running     3h        -          7d·
over-its-time       Running     3h        -          7d·
successful          Successful  3h        -          7d·
failed              Failed      3h        -          7d·
ninety-seconds      Running     90s       60s        45s
no-phase-yet                    3h        -          0s·
`),
		},
		{
			// What the code does: a duration that cannot be read is shown as
			// no duration.
			name:        "a duration that is no duration",
			experiments: []v1alpha1.Experiment{experiment(func(exp *v1alpha1.Experiment) { exp.Spec.Duration = "three hours" })},
			stdout: table(`
NAME           STATUS   DURATION  REMAINING  AGE
my-experiment  Running  -         -          7d·
`),
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			streams, _, out, errOut := genericclioptions.NewTestIOStreams()
			o := row.flags
			o.ArgoRolloutsOptions = options.ArgoRolloutsOptions{IOStreams: streams}

			err := o.PrintExperimentTable(&v1alpha1.ExperimentList{Items: row.experiments})

			assert.NoError(t, err)
			assert.Equal(t, row.stdout, out.String())
			assert.Equal(t, row.stderr, errOut.String())
		})
	}
}
