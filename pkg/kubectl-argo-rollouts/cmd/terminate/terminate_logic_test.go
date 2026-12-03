package terminate

// What `terminate` says for the names it is given, and where it stops. The
// call that terminates one object is a function the test gives; there is no
// client and no cluster.

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestTerminateSaysWhatItDidForEachName(t *testing.T) {
	analysisRuns := schema.GroupResource{Group: "argoproj.io", Resource: "analysisruns"}
	notFound := func(name string) error { return k8serrors.NewNotFound(analysisRuns, name) }

	for _, row := range []struct {
		name    string
		message string
		names   []string
		// For a name, the error its object cannot be terminated with. A name
		// that is not here is terminated, and comes back as it was given.
		fails map[string]error
		// The name an object comes back with, where that is not the name that
		// was given.
		writtenAs map[string]string
		tried     []string
		printed   string
		err       string
	}{
		{
			// The line of TestTerminateAnalysisRunCmd.
			name:    "an AnalysisRun",
			message: analysisRunTerminated,
			names:   []string{"guestbook"},
			tried:   []string{"guestbook"},
			printed: "analysisRun 'guestbook' terminated\n",
		},
		{
			// The line of TestTerminateExperimentCmd. What the code does: an
			// Experiment that was terminated is reported as retried, the word
			// of `retry experiment`.
			name:    "an Experiment: the line says retried",
			message: experimentTerminated,
			names:   []string{"guestbook"},
			tried:   []string{"guestbook"},
			printed: "experiment 'guestbook' retried\n",
		},
		{
			name:    "several names: one line each, in the order they were given",
			message: analysisRunTerminated,
			names:   []string{"second-run", "first-run", "third-run"},
			tried:   []string{"second-run", "first-run", "third-run"},
			printed: "analysisRun 'second-run' terminated\nanalysisRun 'first-run' terminated\nanalysisRun 'third-run' terminated\n",
		},
		{
			name:      "the name that is printed is the one the object came back with",
			message:   experimentTerminated,
			names:     []string{"guestbook"},
			writtenAs: map[string]string{"guestbook": "guestbook-as-it-is-stored"},
			tried:     []string{"guestbook"},
			printed:   "experiment 'guestbook-as-it-is-stored' retried\n",
		},
		{
			// The path of TestTerminateAnalysisRunCmdError and
			// TestTerminateExperimentCmdError, whose error came from a fake.
			name:    "a name that cannot be terminated: its error, and nothing printed",
			message: analysisRunTerminated,
			names:   []string{"doesnotexist"},
			fails:   map[string]error{"doesnotexist": notFound("doesnotexist")},
			tried:   []string{"doesnotexist"},
			err:     `analysisruns.argoproj.io "doesnotexist" not found`,
		},
		{
			// What the code does. The command stops at the first name that
			// fails: the names before it are terminated and reported, the
			// names after it are not tried, and the command ends with an error.
			name:    "the second of three names fails: the first is done, the third is not tried",
			message: analysisRunTerminated,
			names:   []string{"first-run", "typo", "third-run"},
			fails:   map[string]error{"typo": notFound("typo")},
			tried:   []string{"first-run", "typo"},
			printed: "analysisRun 'first-run' terminated\n",
			err:     `analysisruns.argoproj.io "typo" not found`,
		},
		{
			name:    "an error of another kind is returned as it is",
			message: experimentTerminated,
			names:   []string{"guestbook"},
			fails:   map[string]error{"guestbook": errors.New("the server is currently unable to handle the request")},
			tried:   []string{"guestbook"},
			err:     "the server is currently unable to handle the request",
		},
		{
			// The commands refuse an empty list of names before they get here.
			name:    "no names: nothing is done",
			message: analysisRunTerminated,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			out := &bytes.Buffer{}
			var tried []string
			terminate := func(name string) (string, error) {
				tried = append(tried, name)
				if err := row.fails[name]; err != nil {
					return "", err
				}
				if written, ok := row.writtenAs[name]; ok {
					return written, nil
				}
				return name, nil
			}

			err := terminateEach(out, row.message, row.names, terminate)

			if row.err != "" {
				assert.EqualError(t, err, row.err)
				assert.Same(t, row.fails[tried[len(tried)-1]], err, "the error is not wrapped")
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, row.tried, tried)
			assert.Equal(t, row.printed, out.String())
		})
	}
}
