package experiment

// What PassedDurations says of an Experiment, as a table of values: whether
// its spec.duration has passed since it became available, and how much of it
// is left. The clock is set for the test.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// TestPassedDurationsOfAnExperiment: whether the duration of an Experiment
// has passed, and the time left, for an Experiment as the controller reads
// it.
func TestPassedDurationsOfAnExperiment(t *testing.T) {
	now := time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	timeutil.SetNowTimeFunc(func() time.Time { return now })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
	availableFor := func(d time.Duration) *metav1.Time { return &metav1.Time{Time: now.Add(-d)} }

	for _, tt := range []struct {
		name        string
		duration    v1alpha1.DurationString
		availableAt *metav1.Time
		passed      bool
		left        time.Duration
	}{
		// The rows of TestPassedDurations, with the time left, which it did
		// not read.
		{name: "no duration: it never passes", availableAt: availableFor(time.Hour)},
		{name: "a duration that does not parse, not available yet: not passed", duration: "1s-typo"},
		{name: "not available yet: not passed", duration: "1s"},
		{name: "available just now: not passed, the whole duration is left", duration: "1s", availableAt: availableFor(0), left: time.Second},
		{name: "available for longer than the duration: passed, by how much", duration: "1s", availableAt: availableFor(2 * time.Second), passed: true, left: -time.Second},

		{name: "available for part of the duration: not passed, the rest is left", duration: "1m", availableAt: availableFor(20 * time.Second), left: 40 * time.Second},
		{name: "available for exactly the duration: not passed yet, nothing left", duration: "1m", availableAt: availableFor(time.Minute)},
		{name: "a duration of 1h30m, available for an hour: not passed, 30m left", duration: "1h30m", availableAt: availableFor(time.Hour), left: 30 * time.Minute},
		{
			// What the code does. A spec.duration that does not parse is
			// taken as one that never passes, with nothing left, and no error
			// is given. It matters to whoever writes "5 m" or "1s-typo":
			// nothing refuses such a value (the CRD has it as a string, and
			// neither the validation of an Experiment nor that of a Rollout's
			// experiment step parses it), so the Experiment does not end by
			// its duration, and the Experiment controller takes the 0 as the
			// time left and enqueues the Experiment again at once after every
			// pass (experiments/experiment.go, calculateEnqueueDuration), for
			// as long as it runs.
			name: "available for an hour, with a duration that does not parse: not passed, nothing left", duration: "1s-typo", availableAt: availableFor(time.Hour),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ex := &v1alpha1.Experiment{
				ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: metav1.NamespaceDefault},
				Spec:       v1alpha1.ExperimentSpec{Duration: tt.duration},
				Status:     v1alpha1.ExperimentStatus{AvailableAt: tt.availableAt},
			}
			passed, left := PassedDurations(ex)
			assert.Equal(t, tt.passed, passed, "passed")
			assert.Equal(t, tt.left, left, "left")
		})
	}
}
