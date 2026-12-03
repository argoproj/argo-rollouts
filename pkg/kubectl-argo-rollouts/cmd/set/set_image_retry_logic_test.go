package set

// What `set image` does with the answers to its update: when it tries again,
// when it gives up, and what it prints. The update is a function the test
// gives; there is no client and no cluster.

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k8serr "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestSetImageIsTriedAgainAfterAConflict(t *testing.T) {
	rollouts := schema.GroupResource{Group: "argoproj.io", Resource: "rollouts"}
	object := func(kind, name string) *unstructured.Unstructured {
		un := &unstructured.Unstructured{}
		un.SetKind(kind)
		un.SetName(name)
		return un
	}
	// The answers an update can get. An answer is what SetImage returns: the
	// object as it was written, or an error and no object.
	type answer struct {
		updated *unstructured.Unstructured
		err     error
	}
	written := func(kind, name string) answer { return answer{updated: object(kind, name)} }
	conflict := answer{err: k8serr.NewConflict(rollouts, "guestbook", errors.New("the object has been modified; please apply your changes to the latest version and try again"))}
	notFound := answer{err: k8serr.NewNotFound(rollouts, "guestbook")}
	containerNotFound := answer{err: errors.New(`unable to find container named "typo"`)}
	// What a person reads when the API server answers their update with a conflict.
	require.EqualError(t, conflict.err, `Operation cannot be fulfilled on rollouts.argoproj.io "guestbook": the object has been modified; please apply your changes to the latest version and try again`)

	for _, row := range []struct {
		name string
		// The answers in the order the updates get them. An update beyond the
		// last of them fails the test.
		answers  []answer
		attempts int
		printed  string
		err      string
		panics   string
	}{
		{
			name:     "written at once",
			answers:  []answer{written("Rollout", "guestbook")},
			attempts: 1,
			printed:  "rollout \"guestbook\" image updated\n",
		},
		{
			// The line of TestSetImageWorkloadRef: the kind is that of the
			// object the image went into, in lower case.
			name:     "written into the Deployment a Rollout refers to",
			answers:  []answer{written("Deployment", "guestbook-deploy")},
			attempts: 1,
			printed:  "deployment \"guestbook-deploy\" image updated\n",
		},
		{
			// TestSetImageConflict.
			name:     "a conflict, then written: two updates, one line",
			answers:  []answer{conflict, written("Rollout", "guestbook")},
			attempts: 2,
			printed:  "rollout \"guestbook\" image updated\n",
		},
		{
			name:     "four conflicts, then written: the fifth update is the last that is tried",
			answers:  []answer{conflict, conflict, conflict, conflict, written("Rollout", "guestbook")},
			attempts: 5,
			printed:  "rollout \"guestbook\" image updated\n",
		},
		{
			name:     "an error that is no conflict: returned at once, nothing printed",
			answers:  []answer{notFound, written("Rollout", "guestbook")},
			attempts: 1,
			err:      `rollouts.argoproj.io "guestbook" not found`,
		},
		{
			name:     "the container is not found: returned at once, nothing printed",
			answers:  []answer{containerNotFound, written("Rollout", "guestbook")},
			attempts: 1,
			err:      `unable to find container named "typo"`,
		},
		{
			name:     "a conflict, then another error: that error",
			answers:  []answer{conflict, notFound, written("Rollout", "guestbook")},
			attempts: 2,
			err:      `rollouts.argoproj.io "guestbook" not found`,
		},
		{
			// What the code does. After the fifth conflict the loop is left
			// with the conflict in hand and no object, the error is not
			// returned, and the line that is printed next reads the kind of
			// the object that is not there: the command ends in a panic and
			// the person who ran it is not told about the conflict. The
			// loop's own condition for trying again, "attempt < maxAttempts",
			// is always true inside the loop.
			name:     "five conflicts: no sixth update, and a panic in place of the conflict",
			answers:  []answer{conflict, conflict, conflict, conflict, conflict, written("Rollout", "guestbook")},
			attempts: 5,
			panics:   "runtime error: invalid memory address or nil pointer dereference",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			out := &bytes.Buffer{}
			attempts := 0
			update := func() (*unstructured.Unstructured, error) {
				if attempts == len(row.answers) {
					t.Fatalf("update %d, and the row has %d answers", attempts+1, len(row.answers))
				}
				a := row.answers[attempts]
				attempts++
				return a.updated, a.err
			}

			var err error
			if row.panics != "" {
				assert.PanicsWithError(t, row.panics, func() { err = updateAndReport(out, update) })
			} else {
				err = updateAndReport(out, update)
			}

			if row.err != "" {
				assert.EqualError(t, err, row.err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, row.attempts, attempts, "updates")
			assert.Equal(t, row.printed, out.String())
		})
	}
}

// TestSetImageCmdUsage gives the command no argument, one, and a second one
// with no or with too many equals signs. This is the case it does not have:
// the command takes one container and one image.
func TestSetImageRefusesAThirdArgument(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdSetImage(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{"guestbook", "guestbook=argoproj/rollouts-demo:yellow", "foo=alpine:3.20"})

	err := cmd.Execute()

	assert.EqualError(t, err, cmd.UsageString())
	assert.Equal(t, cmd.UsageString(), o.ErrOut.(*bytes.Buffer).String())
	assert.Contains(t, cmd.UsageString(), "image ROLLOUT_NAME CONTAINER=IMAGE")
	assert.Empty(t, o.Out.(*bytes.Buffer).String())
}
