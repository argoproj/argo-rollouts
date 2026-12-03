//go:build e2e
// +build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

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

// pluginCoverDir is the directory the test binary records its coverage in,
// and "" when it records none (make test-e2e E2E_COVERAGE=true gives it one).
func pluginCoverDir() string {
	if dir := flag.Lookup("test.gocoverdir"); dir != nil {
		return dir.Value.String()
	}
	return ""
}

// pluginBinary returns the path of the plugin's binary. It is built once per
// run of the tests, from the tree the tests are in; E2E_KUBECTL_PLUGIN names
// one that was built already. When the test binary records its coverage, the
// plugin is built to record the coverage of its own packages too.
func pluginBinary(t *testing.T) string {
	t.Helper()
	b := &pluginBinaryBuild
	b.once.Do(func() {
		if path := os.Getenv("E2E_KUBECTL_PLUGIN"); path != "" {
			b.path = path
			return
		}
		b.path = filepath.Join(os.TempDir(), fmt.Sprintf("kubectl-argo-rollouts-e2e-%d", os.Getuid()))
		args := []string{"build", "-o", b.path}
		if pluginCoverDir() != "" {
			// The main package has to be among the packages: a binary whose main package is
			// not covered records nothing. And the mode has to be the one of the test binary,
			// whose data this is read together with.
			args = append(args, "-cover", "-coverpkg=github.com/argoproj/argo-rollouts/cmd/kubectl-argo-rollouts,github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/...")
			if mode := testing.CoverMode(); mode != "" {
				args = append(args, "-covermode="+mode)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		build := exec.CommandContext(ctx, "go", append(args, "github.com/argoproj/argo-rollouts/cmd/kubectl-argo-rollouts")...)
		if out, err := build.CombinedOutput(); err != nil {
			b.err = fmt.Errorf("go build of the plugin: %w\n%s", err, out)
		}
	})
	require.NoError(t, b.err)
	return b.path
}

// pluginBinaryCommand is the command that runs the plugin with the arguments
// in the namespace of the test. The process finds the cluster as the tests
// do, from the environment, and records its coverage where the test binary
// records its own. A process that is killed leaves no coverage behind.
func pluginBinaryCommand(ctx context.Context, s *fixtures.Test, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, pluginBinary(s.T()), append(args, "-n", s.Namespace())...)
	if dir := pluginCoverDir(); dir != "" && os.Getenv("E2E_KUBECTL_PLUGIN") == "" {
		cmd.Env = append(os.Environ(), "GOCOVERDIR="+dir)
	}
	return cmd
}

// runPluginBinary runs the plugin with the arguments, in the namespace of the
// test, and returns what it wrote and its exit code.
func runPluginBinary(s *fixtures.Test, args ...string) (stdout, stderr string, exitCode int) {
	s.T().Helper()
	ctx, cancel := context.WithTimeout(s.Context, 3*time.Minute)
	defer cancel()
	cmd := pluginBinaryCommand(ctx, s, args...)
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
	// A line that client-go logs for a watch of an informer that is stopped while it is open: the
	// commands stop their informers when they are done, and a watch that is being opened then ends
	// with this line on stderr, at times.
	cancelledWatchLines := regexp.MustCompile(`(?m)^time="[^"]*" level=error msg="Failed to watch" error="[^\n]*: context canceled"[^\n]*\n`)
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
		// What the code does: see cancelledWatchLines. Seen after "status" with its watch in fork
		// run 46624823487 (Kubernetes 1.35).
		assert.Empty(t, cancelledWatchLines.ReplaceAllString(stderr, ""), "%v", args)
	}

	// list rollouts: the header and the line of the Rollout.
	stdout, stderr, exitCode = runPluginBinary(s, "list", "rollouts")
	assert.Equal(t, 0, exitCode, "stderr: %s", stderr)
	assert.Empty(t, stderr)
	assert.Regexp(t, `(?m)^NAME +STRATEGY +STATUS +STEP +SET-WEIGHT +READY +DESIRED +UP-TO-DATE +AVAILABLE *$`, stdout)
	assert.Regexp(t, `(?m)^plugin-binary +Canary +Healthy +2/2 +100 +1/1 +1 +1 +1 *$`, stdout)

	// A name that is not there: nothing on stdout, the error of the API server after "Error:", and
	// an exit code that is not 0. With a watch too: the commands end, they do not wait for the name.
	const notFound = "Error: rollout.argoproj.io \"does-not-exist\" not found\n"
	for _, args := range [][]string{
		{"get", "rollout", "does-not-exist"},
		{"get", "rollout", "does-not-exist", "--watch"},
		{"status", "does-not-exist"},
		{"status", "does-not-exist", "--watch=false"},
	} {
		stdout, stderr, exitCode = runPluginBinary(s, args...)
		assert.Equal(t, 1, exitCode, "%v", args)
		assert.Empty(t, stdout, "%v", args)
		// What the code does. The informers of the command may still be watching when it ends, and
		// client-go then logs for each "Failed to watch ... context canceled" on stderr after the
		// error, at times (fork run 46602831552). Those lines, and only those, are left out.
		assert.Equal(t, notFound, cancelledWatchLines.ReplaceAllString(stderr, ""), "%v", args)
	}
}

// The watches of `status` and `get rollout` on a Rollout that waits at a pause
// step: each prints the Rollout and ends when its time is up. For `status`
// that is an error, because the Rollout was not done; for `get rollout` it is
// not.
func TestPluginBinaryWatchesARolloutUntilItsTimeout(t *testing.T) {
	s := fixtures.New(t)
	w := s.Given().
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

	// Aborted, the Rollout is Degraded, and `status` ends with an error that has the message, with a
	// watch and without. The watch ends at once: the Rollout is done.
	w.AbortRollout().WaitForRolloutStatus("Degraded")
	const degraded = `^Error: The rollout is in a degraded state with message: RolloutAborted: .+\n$`
	stdout, stderr, exitCode = runPluginBinary(s, "status", "plugin-binary", "--watch=false")
	assert.Equal(t, 1, exitCode)
	assert.Equal(t, "Degraded\n", stdout)
	assert.Regexp(t, degraded, stderr)
	stdout, stderr, exitCode = runPluginBinary(s, "status", "plugin-binary")
	assert.Equal(t, 1, exitCode)
	assert.Regexp(t, `^Degraded - RolloutAborted: .+\n$`, stdout)
	assert.Regexp(t, degraded, stderr)
}

// What hangs under a Rollout and under an Experiment, as `get rollout` and
// `get experiment` show it. The view of a Rollout has the Experiments and the
// AnalysisRuns of the namespace that the Rollout owns, under their revision,
// and what is under the Experiments; the view of an Experiment has its
// ReplicaSets with their pods. The objects are ones that no controller
// reconciles, but for the ReplicaSet of the Experiment, whose pod the cluster
// runs.
func TestPluginBinaryShowsWhatIsUnderARolloutAndAnExperiment(t *testing.T) {
	s := fixtures.New(t)
	const roName, runName, exName = "tree", "tree-run", "tree-experiment"
	s.ApplyManifestsOfAnotherInstance(pluginRollout(roName, ""))
	ro := pluginGetRollout(s, roName)
	// ownedBy is the metadata of something that belongs to revision 1 of its owner.
	ownedBy := func(kind, name string, uid types.UID) string {
		return fmt.Sprintf(`
annotations:
  rollout.argoproj.io/revision: "1"
ownerReferences:
- apiVersion: argoproj.io/v1alpha1
  kind: %s
  name: %s
  uid: %s
  controller: true`, kind, name, uid)
	}
	withMetadata := func(manifest, name, metadata string) string {
		marker := "name: " + name + "\n"
		require.Contains(t, manifest, marker)
		return strings.Replace(manifest, marker, "name: "+name+indentLines(metadata, 2)+"\n", 1)
	}
	measured := metav1.NewTime(time.Now().Add(-time.Minute)).UTC().Format(time.RFC3339)
	run := analysisRun(runName, "metrics:"+webMetric("check", "http://127.0.0.1:1/nothing-asks", ""), fmt.Sprintf(`status:
  phase: Successful
  metricResults:
  - name: check
    phase: Successful
    count: 1
    successful: 1
    measurements:
    - phase: Successful
      value: "1"
      startedAt: %[1]q
      finishedAt: %[1]q`, measured))
	experiment := strings.Replace(pluginExperiment(exName), "phase: Failed", "phase: Running", 1)
	s.ApplyManifestsOfAnotherInstance(
		withMetadata(run, runName, ownedBy("Rollout", ro.Name, ro.UID)) +
			withMetadata(experiment, exName, ownedBy("Rollout", ro.Name, ro.UID)))
	ex, err := s.RolloutsClient().ArgoprojV1alpha1().Experiments(s.Namespace()).Get(s.Context, exName, metav1.GetOptions{})
	require.NoError(t, err)
	replicaSet := pluginWorkload("ReplicaSet", exName+"-baseline", exName, ownedBy("Experiment", ex.Name, ex.UID), "", "\ncontainers:\n- name: main\n  image: nginx:1.19-alpine")
	require.Contains(t, replicaSet, "replicas: 0")
	s.ApplyManifests(strings.Replace(replicaSet, "replicas: 0", "replicas: 1", 1))
	s.Given().When().WaitFor("the pod of the Experiment's ReplicaSet to be ready", func(*fixtures.When) bool {
		rs, err := s.KubeClient().AppsV1().ReplicaSets(s.Namespace()).Get(s.Context, exName+"-baseline", metav1.GetOptions{})
		return err == nil && rs.Status.ObservedGeneration >= rs.Generation && rs.Status.ReadyReplicas == 1
	})
	const (
		experimentLine = `Σ tree-experiment +Experiment +◌ Running +\S+ *$`
		replicaSetLine = `⧉ tree-experiment-baseline +ReplicaSet +\S+ +\S+ +\S+`
		podLine        = `□ tree-experiment-baseline-[a-z0-9]+ +Pod +✔ Running +\S+ +ready:1/1 *$`
	)

	// get rollout: the Experiment with its ReplicaSet and its pod, and the AnalysisRun, under revision 1.
	stdout, stderr, exitCode := runPluginBinary(s, "get", "rollout", roName, "--no-color")
	require.Equal(t, 0, exitCode, "stdout: %s\nstderr: %s", stdout, stderr)
	assert.Empty(t, stderr)
	assert.Regexp(t, `(?m)^Name: +tree *$`, stdout)
	assert.Regexp(t, `(?m)^└──# revision:1 *$`, stdout)
	assert.Regexp(t, `(?m)^   ├──`+experimentLine, stdout)
	assert.Regexp(t, `(?m)^   │  └──`+replicaSetLine, stdout)
	assert.Regexp(t, `(?m)^   │     └──`+podLine, stdout)
	assert.Regexp(t, `(?m)^   └──α tree-run +AnalysisRun +✔ Successful +\S+ +✔ 1 *$`, stdout)

	// get experiment: the Experiment, its ReplicaSet and the pod.
	stdout, stderr, exitCode = runPluginBinary(s, "get", "experiment", exName, "--no-color")
	require.Equal(t, 0, exitCode, "stdout: %s\nstderr: %s", stdout, stderr)
	assert.Empty(t, stderr)
	assert.Regexp(t, `(?m)^Name: +tree-experiment *$`, stdout)
	assert.Regexp(t, `(?m)^Namespace: +`+regexp.QuoteMeta(s.Namespace())+` *$`, stdout)
	assert.Regexp(t, `(?m)^Status: +◌ Running *$`, stdout)
	assert.Regexp(t, `(?m)^`+experimentLine, stdout)
	assert.Regexp(t, `(?m)^└──`+replicaSetLine, stdout)
	assert.Regexp(t, `(?m)^   └──`+podLine, stdout)

	// An Experiment that is not there.
	stdout, stderr, exitCode = runPluginBinary(s, "get", "experiment", "does-not-exist")
	assert.Equal(t, 1, exitCode)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: experiment.argoproj.io \"does-not-exist\" not found\n", stderr)
}

// `list rollouts --watch` prints the table and then a line for a Rollout
// whenever one of its columns changes, until its process ends. The Rollout is
// one that no controller reconciles: the test changes it.
func TestPluginBinaryListWatchPrintsARolloutThatChanges(t *testing.T) {
	s := fixtures.New(t)
	s.ApplyManifestsOfAnotherInstance(pluginRollout("listed", ""))
	const header = "NAME STRATEGY STATUS STEP SET-WEIGHT READY DESIRED UP-TO-DATE AVAILABLE"

	ctx, cancel := context.WithTimeout(s.Context, 3*time.Minute)
	defer cancel()
	cmd := pluginBinaryCommand(ctx, s, "list", "rollouts", "--watch")
	printed, errors := &pluginOutput{}, &pluginOutput{}
	cmd.Stdout, cmd.Stderr = printed, errors
	require.NoError(t, cmd.Start())
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	defer func() {
		// The command watches until it is stopped. That it is still running is part of the test.
		select {
		case err := <-ended:
			t.Errorf("the watch ended by itself: %v\nstdout: %s\nstderr: %s", err, printed.String(), errors.String())
		default:
			_ = cmd.Process.Kill()
			<-ended
		}
	}()
	lines := func() []string { return pluginPrinted(printed.String()) }

	// The table: the Rollout has 0 replicas.
	const before = "listed Canary Progressing - 50 0/0 0 0 0"
	if !assert.Eventually(t, func() bool { return len(lines()) >= 2 }, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the table was not printed") {
		t.Fatalf("stdout: %s\nstderr: %s", printed.String(), errors.String())
	}
	assert.Equal(t, []string{header, before}, lines())

	// A change in no column prints nothing; a change of the replicas prints the line again.
	rollouts := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace())
	_, err := rollouts.Patch(s.Context, "listed", types.MergePatchType, []byte(`{"metadata":{"annotations":{"touched":"once"}}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	_, err = rollouts.Patch(s.Context, "listed", types.MergePatchType, []byte(`{"spec":{"replicas":3}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	// READY is what the status has, which nobody writes for this Rollout; DESIRED is the spec.
	const after = "listed Canary Progressing - 50 0/0 3 0 0"
	if !assert.Eventually(t, func() bool { return len(lines()) >= 3 }, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the watch did not print the Rollout that changed") {
		t.Fatalf("stdout: %s\nstderr: %s", printed.String(), errors.String())
	}
	assert.Equal(t, []string{header, before, after}, lines())
	assert.Empty(t, errors.String())
}
