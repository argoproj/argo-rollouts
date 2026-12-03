package list

// Which lines `list rollouts --watch` prints after its table: one for a
// Rollout whose columns differ from the line last printed for it, none
// otherwise. The function that decides is called with the Rollouts a watch
// would deliver; there is no watch, no client and no cluster.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func named(name string) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) { ro.Name = name }
}

func available(replicas int32) func(*v1alpha1.Rollout) {
	return func(ro *v1alpha1.Rollout) { ro.Status.AvailableReplicas = replicas }
}

// columns is a line as its columns, one blank apart. How a line is padded is
// in TestRolloutTable.
func columns(line string) string {
	return strings.Join(strings.Fields(line), " ")
}

func TestLinesAWatchOfRolloutsPrints(t *testing.T) {
	setClock(t)
	const nothing = ""
	// The table that was printed before the watch began: the two Rollouts of
	// TestListWithWatch. Each step is the next Rollout the watch delivers, and
	// the line that is printed for it.
	listed := &v1alpha1.RolloutList{Items: []v1alpha1.Rollout{blueGreen(), canary()}}
	steps := []struct {
		name    string
		rollout v1alpha1.Rollout
		line    string
	}{
		// The four events of TestListWithWatch, which expected one line.
		{name: "the canary as it was listed", rollout: canary(), line: nothing},
		{name: "the blue-green as it was listed", rollout: blueGreen(), line: nothing},
		{name: "the canary once more", rollout: canary(), line: nothing},
		{name: "the canary with 3 replicas available", rollout: canary(available(3)), line: "can-guestbook Canary Progressing 1/3 10 1/4 5 3 3"},

		{name: "the same again", rollout: canary(available(3)), line: nothing},
		{
			name: "a change that is in no column: another resourceVersion, generation and annotation",
			rollout: canary(available(3), func(ro *v1alpha1.Rollout) {
				ro.ResourceVersion = "4711"
				ro.Generation = 7
				ro.Annotations = map[string]string{"touched": "yes"}
			}),
			line: nothing,
		},
		{name: "back to 2 available: compared with the line printed last, not with the list", rollout: canary(), line: "can-guestbook Canary Progressing 1/3 10 1/4 5 3 2"},
		{name: "the blue-green, still as it was listed", rollout: blueGreen(), line: nothing},

		// A change in each column.
		{
			name:    "the status",
			rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.Phase = v1alpha1.RolloutPhaseDegraded }),
			line:    "can-guestbook Canary Degraded 1/3 10 1/4 5 3 2",
		},
		{name: "the status back", rollout: canary(), line: "can-guestbook Canary Progressing 1/3 10 1/4 5 3 2"},
		{
			name:    "the step, and with it the weight",
			rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.CurrentStepIndex = ptr.To[int32](2) }),
			line:    "can-guestbook Canary Progressing 2/3 20 1/4 5 3 2",
		},
		{
			name: "the number of steps",
			rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.CurrentStepIndex = ptr.To[int32](2)
				ro.Spec.Strategy.Canary.Steps = append(ro.Spec.Strategy.Canary.Steps, v1alpha1.CanaryStep{Pause: &v1alpha1.RolloutPause{}})
			}),
			line: "can-guestbook Canary Progressing 2/4 20 1/4 5 3 2",
		},
		{name: "back to the canary as it was listed", rollout: canary(), line: "can-guestbook Canary Progressing 1/3 10 1/4 5 3 2"},
		{
			name:    "the ready replicas",
			rollout: canary(func(ro *v1alpha1.Rollout) { ro.Status.ReadyReplicas = 2 }),
			line:    "can-guestbook Canary Progressing 1/3 10 2/4 5 3 2",
		},
		{
			name: "the current replicas",
			rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.ReadyReplicas = 2
				ro.Status.Replicas = 5
			}),
			line: "can-guestbook Canary Progressing 1/3 10 2/5 5 3 2",
		},
		{
			name: "the replicas wanted",
			rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.ReadyReplicas = 2
				ro.Status.Replicas = 5
				ro.Spec.Replicas = ptr.To[int32](6)
			}),
			line: "can-guestbook Canary Progressing 1/3 10 2/5 6 3 2",
		},
		{
			name: "the updated replicas",
			rollout: canary(func(ro *v1alpha1.Rollout) {
				ro.Status.ReadyReplicas = 2
				ro.Status.Replicas = 5
				ro.Spec.Replicas = ptr.To[int32](6)
				ro.Status.UpdatedReplicas = 4
			}),
			line: "can-guestbook Canary Progressing 1/3 10 2/5 6 4 2",
		},
		{
			name: "the strategy",
			rollout: blueGreen(func(ro *v1alpha1.Rollout) {
				ro.Spec.Strategy = v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{}}
			}),
			line: "bg-guestbook Canary Progressing - 100 1/4 5 3 2",
		},

		// Rollouts that were not in the list.
		{name: "a Rollout that was not listed", rollout: canary(named("new-guestbook")), line: "new-guestbook Canary Progressing 1/3 10 1/4 5 3 2"},
		{name: "and again", rollout: canary(named("new-guestbook")), line: nothing},
		{
			name:    "a Rollout with the name of a listed one in another namespace is another Rollout",
			rollout: canary(func(ro *v1alpha1.Rollout) { ro.Namespace = "another-namespace" }),
			line:    "can-guestbook Canary Progressing 1/3 10 1/4 5 3 2",
		},
		{name: "the one in the listed namespace is compared with its own last line, which had other counts", rollout: canary(), line: "can-guestbook Canary Progressing 1/3 10 1/4 5 3 2"},
		{name: "and now each of the two is remembered", rollout: canary(func(ro *v1alpha1.Rollout) { ro.Namespace = "another-namespace" }), line: nothing},
		{name: "each of the two", rollout: canary(), line: nothing},
	}

	o := &ListOptions{}
	printed := linesOf(listed)
	for _, step := range steps {
		ro := step.rollout
		line, changed := o.changedLine(printed, &ro)
		assert.Equal(t, step.line, columns(line), step.name)
		assert.Equal(t, step.line != nothing, changed, step.name)
	}

	// With the flags of the table the line has the columns of the table. It
	// is returned as it goes into the writer that aligns the columns: with
	// tabs between them.
	for _, withFlags := range []struct {
		flags ListOptions
		line  string
	}{
		{flags: ListOptions{allNamespaces: true}, line: "test     \tcan-guestbook\tCanary   \tProgressing \t1/3 \t10        \t1/4  \t5      \t3         \t2        "},
		{flags: ListOptions{timestamps: true}, line: "2024-03-08T23:30:15Z\tcan-guestbook\tCanary   \tProgressing \t1/3 \t10        \t1/4  \t5      \t3         \t2        "},
		{flags: ListOptions{allNamespaces: true, timestamps: true}, line: "2024-03-08T23:30:15Z\ttest     \tcan-guestbook\tCanary   \tProgressing \t1/3 \t10        \t1/4  \t5      \t3         \t2        "},
	} {
		ro := canary()
		line, changed := withFlags.flags.changedLine(linesOf(&v1alpha1.RolloutList{}), &ro)
		assert.True(t, changed)
		assert.Equal(t, withFlags.line, line)
	}
}
