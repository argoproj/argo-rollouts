//go:build e2e
// +build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// The plugin as its users have it: the binary, built from this tree and run
// as a process of its own against the cluster of the tests.
//
// The other tests of the plugin call its commands inside the test binary.
// They leave out `get` and `status` as commands, because each run of those
// installs a handler for interrupt signals in the process it runs in, and
// call the layer below them. What that leaves untested is the command
// itself: that it finds its cluster and its namespace from the flags, reads
// the objects, prints, and ends with the exit code its users' scripts go by.
// That is what these tests are about. What the commands print for which
// objects is tested with values in pkg/kubectl-argo-rollouts.

var pluginBinaryBuild struct {
	once sync.Once
	path string
	err  error
}

// pluginBinary returns the path of the plugin's binary. It is built once per
// run of the tests, from the tree the tests are in; E2E_KUBECTL_PLUGIN names
// one that was built already.
func pluginBinary(t *testing.T) string {
	t.Helper()
	b := &pluginBinaryBuild
	b.once.Do(func() {
		if path := os.Getenv("E2E_KUBECTL_PLUGIN"); path != "" {
			b.path = path
			return
		}
		b.path = filepath.Join(os.TempDir(), fmt.Sprintf("kubectl-argo-rollouts-e2e-%d", os.Getuid()))
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		build := exec.CommandContext(ctx, "go", "build", "-o", b.path, "github.com/argoproj/argo-rollouts/cmd/kubectl-argo-rollouts")
		if out, err := build.CombinedOutput(); err != nil {
			b.err = fmt.Errorf("go build of the plugin: %w\n%s", err, out)
		}
	})
	require.NoError(t, b.err)
	return b.path
}

// runPluginBinary runs the plugin with the arguments, in the namespace of the
// test, and returns what it wrote and its exit code. The process finds the
// cluster as the tests do, from the environment.
func runPluginBinary(s *fixtures.Test, args ...string) (stdout, stderr string, exitCode int) {
	s.T().Helper()
	ctx, cancel := context.WithTimeout(s.Context, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, pluginBinary(s.T()), append(args, "-n", s.Namespace())...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			require.NoError(s.T(), err, "the plugin did not run")
		}
		exitCode = exit.ExitCode()
	}
	return out.String(), errOut.String(), exitCode
}

// pluginBinaryRollout is a canary Rollout of one pod that stops at a pause
// step when it is updated.
const pluginBinaryRollout = `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: plugin-binary
spec:
  replicas: 1
  selector:
    matchLabels:
      app: plugin-binary
  template:
    metadata:
      labels:
        app: plugin-binary
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
  strategy:
    canary:
      steps:
      - setWeight: 50
      - pause: {}
`

// `get rollout`, `status` and `list rollouts` of a Rollout that the controller
// has brought up, and of a name that is not there.
func TestPluginBinaryShowsARollout(t *testing.T) {
	s := fixtures.New(t)
	s.Given().HealthyRollout(pluginBinaryRollout)

	// get rollout: the header from the Rollout, and the tree with its ReplicaSet and its pod.
	stdout, stderr, exitCode := runPluginBinary(s, "get", "rollout", "plugin-binary", "--no-color")
	require.Equal(t, 0, exitCode, "stdout: %s\nstderr: %s", stdout, stderr)
	assert.Empty(t, stderr)
	for _, line := range []string{
		"Name:            plugin-binary",
		"Namespace:       " + s.Namespace(),
		"Status:          ✔ Healthy",
		"Strategy:        Canary",
		"Images:          nginx:1.19-alpine (stable)",
	} {
		assert.Regexp(t, `(?m)^`+regexp.QuoteMeta(line)+` *$`, stdout)
	}
	assert.Regexp(t, `(?m)^⟳ plugin-binary +Rollout +✔ Healthy +\S+ *$`, stdout)
	assert.Regexp(t, `(?m)^└──# revision:1 *$`, stdout)
	assert.Regexp(t, `(?m)⧉ plugin-binary-[a-z0-9]+ +ReplicaSet +✔ Healthy +\S+ +stable *$`, stdout)
	assert.Regexp(t, `(?m)□ plugin-binary-[a-z0-9]+-[a-z0-9]+ +Pod +✔ Running +\S+ +ready:1/1 *$`, stdout)

	// status: one word for a Rollout that is healthy, and no error. Without --watch=false the
	// command watches until the Rollout is healthy or degraded, which this one is at once.
	for _, args := range [][]string{{"status", "plugin-binary"}, {"status", "plugin-binary", "--watch=false"}} {
		stdout, stderr, exitCode = runPluginBinary(s, args...)
		assert.Equal(t, 0, exitCode, "%v, stderr: %s", args, stderr)
		assert.Equal(t, "Healthy\n", stdout, "%v", args)
		assert.Empty(t, stderr, "%v", args)
	}

	// list rollouts: the header and the line of the Rollout.
	stdout, stderr, exitCode = runPluginBinary(s, "list", "rollouts")
	assert.Equal(t, 0, exitCode, "stderr: %s", stderr)
	assert.Empty(t, stderr)
	assert.Regexp(t, `(?m)^NAME +STRATEGY +STATUS +STEP +SET-WEIGHT +READY +DESIRED +UP-TO-DATE +AVAILABLE *$`, stdout)
	assert.Regexp(t, `(?m)^plugin-binary +Canary +Healthy +2/2 +100 +1/1 +1 +1 +1 *$`, stdout)

	// A name that is not there: nothing on stdout, the error of the API server after "Error:", and
	// an exit code that is not 0.
	const notFound = "Error: rollout.argoproj.io \"does-not-exist\" not found\n"
	for _, args := range [][]string{{"get", "rollout", "does-not-exist"}, {"status", "does-not-exist"}, {"status", "does-not-exist", "--watch=false"}} {
		stdout, stderr, exitCode = runPluginBinary(s, args...)
		assert.Equal(t, 1, exitCode, "%v", args)
		assert.Empty(t, stdout, "%v", args)
		assert.Equal(t, notFound, stderr, "%v", args)
	}
}

// The watches of `status` and `get rollout` on a Rollout that waits at a pause
// step: each prints the Rollout and ends when its time is up. For `status`
// that is an error, because the Rollout was not done; for `get rollout` it is
// not.
func TestPluginBinaryWatchesARolloutUntilItsTimeout(t *testing.T) {
	s := fixtures.New(t)
	s.Given().
		HealthyRollout(pluginBinaryRollout).
		When().
		UpdateSpec().
		WaitForRolloutStatus("Paused")

	started := time.Now()
	stdout, stderr, exitCode := runPluginBinary(s, "status", "plugin-binary", "--timeout", "3s")
	assert.Equal(t, 1, exitCode)
	assert.Equal(t, "Paused - CanaryPauseStep\n", stdout)
	assert.Equal(t, "Error: Rollout status watch exceeded timeout\n", stderr)
	assert.GreaterOrEqual(t, time.Since(started), 3*time.Second, "the watch ended before its timeout")

	// Without a watch the same Rollout is one line and no error: it is not Degraded.
	stdout, stderr, exitCode = runPluginBinary(s, "status", "plugin-binary", "--watch=false")
	assert.Equal(t, 0, exitCode, "stderr: %s", stderr)
	assert.Equal(t, "Paused - CanaryPauseStep\n", stdout)
	assert.Empty(t, stderr)

	started = time.Now()
	stdout, stderr, exitCode = runPluginBinary(s, "get", "rollout", "plugin-binary", "--watch", "--timeout-seconds", "3", "--no-color")
	assert.Equal(t, 0, exitCode, "stderr: %s", stderr)
	assert.Empty(t, stderr)
	// A watch clears the terminal before each print.
	assert.Regexp(t, `(?m)^\x1b\[H\x1b\[2J\x1b\[0;0HName: +plugin-binary *$`, stdout)
	assert.Regexp(t, `(?m)^Status: +॥ Paused *$`, stdout)
	assert.Regexp(t, `(?m)^Message: +CanaryPauseStep *$`, stdout)
	assert.Regexp(t, `(?m)^  Step: +1/2 *$`, stdout)
	assert.GreaterOrEqual(t, time.Since(started), 3*time.Second, "the watch ended before its timeout")
}
