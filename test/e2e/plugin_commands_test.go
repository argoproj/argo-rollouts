//go:build e2e
// +build e2e

package e2e

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/abort"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/pause"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/promote"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/restart"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/retry"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/set"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/terminate"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/undo"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/annotations"
)

// These are component tests of the kubectl plugin: a command is built here as
// the plugin builds it, with the clients of the test, and run with arguments
// against objects in the test's namespace. The objects are ones that no
// controller reconciles, so what a command wrote stays as the API server
// stored it.
//
// What a command decides (which patch a promotion is, which containers get an
// image, which revision an undo goes to) is tested with values in
// pkg/kubectl-argo-rollouts. These tests are about what only a cluster shows:
// the calls a command sends, what the API server makes of them, what the
// command prints for the answer, an object that is not there and a call that
// is refused. What they stand for among the unit tests of the plugin is in
// test/migration-ledger.yaml.
//
// `get rollout`, `get experiment` and `status` are not run as commands: see
// plugin_view_test.go.

// pluginCommands runs commands of the kubectl plugin for a test.
type pluginCommands struct {
	s *fixtures.Test
	// clients are the clients every command gets.
	clients fixtures.PluginClients
	// now is what a command takes for the current time; the clock when it is
	// the zero value.
	now time.Time
	// kubeconfigNamespace is the namespace a command works in when it is not
	// given one with -n; the namespace of the test when it is empty.
	kubeconfigNamespace string
}

// options are the options of a command with three buffers for its streams.
// They are built as the plugin's main builds them, but for two things. The
// clients are set, so that none is made from the kubeconfig. And it is not
// options.NewArgoRolloutsOptions that builds them: that function points the
// output of klog, for the whole process, at the streams it is given, and the
// controller of the e2e tests runs in this process.
func (p pluginCommands) options() (o *options.ArgoRolloutsOptions, stdout, stderr *bytes.Buffer) {
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	// The kubeconfig flags are the ones the plugin has. Only the namespace is
	// read from them here.
	configFlags := genericclioptions.NewConfigFlags(true)
	*configFlags.Namespace = p.s.Namespace()
	if p.kubeconfigNamespace != "" {
		*configFlags.Namespace = p.kubeconfigNamespace
	}
	logger := log.New()
	logger.SetOutput(stderr)
	now := metav1.Now
	if !p.now.IsZero() {
		now = func() metav1.Time { return metav1.NewTime(p.now) }
	}
	return &options.ArgoRolloutsOptions{
		CLIName:          "kubectl argo rollouts",
		RESTClientGetter: configFlags,
		ConfigFlags:      configFlags,
		LogLevel:         log.InfoLevel.String(),
		RolloutsClient:   p.clients.Rollouts,
		KubeClient:       p.clients.Kube,
		DynamicClient:    p.clients.Dynamic,
		Log:              logger,
		IOStreams:        genericclioptions.IOStreams{In: strings.NewReader(""), Out: stdout, ErrOut: stderr},
		Now:              now,
	}, stdout, stderr
}

// run builds a command and runs it with the arguments. It returns what the
// command wrote to its two streams, cobra's line for the error among the
// second, and the error.
//
// The clients and the streams are in the options before the command is built:
// several commands keep a copy of the options from then on. The command gets
// the kubeconfig flags of the plugin's root command, -n among them. It does
// not get the root's PersistentPreRunE, which sets the verbosity of klog for
// the whole process; of what that function does, the test does the part that
// sends cobra's own output to the error stream.
func (p pluginCommands) run(newCmd func(*options.ArgoRolloutsOptions) *cobra.Command, args ...string) (string, string, error) {
	p.s.T().Helper()
	o, stdout, stderr := p.options()
	cmd := newCmd(o)
	o.AddKubectlFlags(cmd)
	cmd.SetOut(stderr)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(p.s.Context)
	return stdout.String(), stderr.String(), err
}

// pluginRollout is a canary Rollout of no pods with two steps. more is more
// YAML for its spec.
func pluginRollout(name, more string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 0%[2]s
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
  strategy:
    canary:
      steps:
      - setWeight: 50
      - pause: {}
`, name, indentLines(more, 2))
}

// pluginInNamespace is the manifest of the object of that name with a
// namespace of its own.
func pluginInNamespace(manifest, name, namespace string) string {
	return strings.Replace(manifest, "metadata:\n  name: "+name+"\n", "metadata:\n  name: "+name+"\n  namespace: "+namespace+"\n", 1)
}

func pluginGetRollout(s *fixtures.Test, name string) *rov1.Rollout {
	s.T().Helper()
	ro, err := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace()).Get(s.Context, name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	return ro
}

// pluginSetRolloutStatus writes a status for a Rollout that no controller
// writes one for. It goes through the status subresource: the API server
// drops a status that comes with the object.
func pluginSetRolloutStatus(s *fixtures.Test, name string, set func(status *rov1.RolloutStatus)) *rov1.Rollout {
	s.T().Helper()
	ro := pluginGetRollout(s, name)
	set(&ro.Status)
	ro, err := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace()).UpdateStatus(s.Context, ro, metav1.UpdateOptions{})
	require.NoError(s.T(), err)
	return ro
}

// pluginExpectRollout reads the Rollout and asserts that its spec, its status
// and its generation are those of before, but for what change does to them.
// The generation counts the changes of the spec. It returns the Rollout as it
// is now.
func pluginExpectRollout(s *fixtures.Test, before *rov1.Rollout, change func(ro *rov1.Rollout)) *rov1.Rollout {
	s.T().Helper()
	want := before.DeepCopy()
	change(want)
	now := pluginGetRollout(s, before.Name)
	assert.Equal(s.T(), want.Spec, now.Spec, "the spec of %s", before.Name)
	assert.Equal(s.T(), want.Status, now.Status, "the status of %s", before.Name)
	assert.Equal(s.T(), want.Generation, now.Generation, "the generation of %s", before.Name)
	return now
}

// The commands that send one patch to a Rollout: the patch goes to the
// Rollout that is named, to its status or to the object, the API server
// stores it, and the command says what it did.
func TestPluginCommandsPatchTheRolloutTheyName(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("first", "") + pluginRollout("second", ""))
	clients, writes := s.RecordingClients()
	// A time that is not in UTC and has a fraction of a second.
	plugin := pluginCommands{s: s, clients: clients, now: time.Date(2031, 5, 6, 7, 8, 9, 123456789, time.FixedZone("two hours east", 2*60*60))}
	first := pluginGetRollout(s, "first")
	require.Equal(t, rov1.RolloutStatus{}, first.Status, "something wrote a status for a Rollout of no controller")

	stdout, stderr, err := plugin.run(pause.NewCmdPause, "first")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' paused\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first"}, writes.Take())
	first = pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Spec.Paused = true; ro.Generation++ })

	// An abort is a patch of the status: the spec is as it was.
	stdout, stderr, err = plugin.run(abort.NewCmdAbort, "first")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' aborted\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first/status"}, writes.Take())
	first = pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Status.Abort = true })

	stdout, stderr, err = plugin.run(retry.NewCmdRetry, "rollout", "first")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' retried\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first/status"}, writes.Take())
	first = pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Status.Abort = false })

	// A restart is due at the time the command takes for now, and the Rollout has it in UTC and to
	// the second: restartAt reads it as the API server keeps it.
	restartAt := func() string {
		t.Helper()
		obj, err := s.DynamicClient().Resource(rov1.RolloutGVR).Namespace(s.Namespace()).Get(s.Context, "first", metav1.GetOptions{})
		require.NoError(t, err)
		text, _, err := unstructured.NestedString(obj.Object, "spec", "restartAt")
		require.NoError(t, err)
		return text
	}
	// restarted asserts that nothing else changed.
	restarted := func() {
		t.Helper()
		at := pluginGetRollout(s, "first").Spec.RestartAt
		first = pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Spec.RestartAt = at; ro.Generation++ })
	}
	stdout, stderr, err = plugin.run(restart.NewCmdRestart, "first")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' restarts in 0s\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first"}, writes.Take())
	assert.Equal(t, "2031-05-06T05:08:09Z", restartAt())
	restarted()

	stdout, stderr, err = plugin.run(restart.NewCmdRestart, "first", "--in", "10m")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' restarts in 10m\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first"}, writes.Take())
	assert.Equal(t, "2031-05-06T05:18:09Z", restartAt())
	restarted()

	// Several names in one call: each is patched and has its line.
	second := pluginGetRollout(s, "second")
	stdout, stderr, err = plugin.run(abort.NewCmdAbort, "first", "second")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'first' aborted\nrollout 'second' aborted\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/first/status", "patch rollouts/second/status"}, writes.Take())
	first = pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Status.Abort = true })
	second = pluginExpectRollout(s, second, func(ro *rov1.Rollout) { ro.Status.Abort = true })

	// What the code does. A command that is given several names stops at the first one that fails:
	// the names before it are done and have their line, the names after it are not looked at. Here
	// the second of three is not there. Both patches are tried for it, the one of the status and,
	// for an installation whose Rollouts have no status subresource, the one of the object.
	stdout, stderr, err = plugin.run(retry.NewCmdRetry, "rollout", "first", "missing", "second")
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Equal(t, "rollout 'first' retried\n", stdout)
	assert.Equal(t, "Error: rollouts.argoproj.io \"missing\" not found\n", stderr)
	assert.Equal(t, []string{"patch rollouts/first/status", "patch rollouts/missing/status -> 404", "patch rollouts/missing -> 404"}, writes.Take())
	pluginExpectRollout(s, first, func(ro *rov1.Rollout) { ro.Status.Abort = false })
	second = pluginExpectRollout(s, second, func(ro *rov1.Rollout) {})

	// The namespace is the one that -n names, whatever the kubeconfig says: with a kubeconfig that
	// says "default", the Rollout of the test's namespace is found and patched.
	elsewhere := pluginCommands{s: s, clients: clients, kubeconfigNamespace: metav1.NamespaceDefault}
	stdout, stderr, err = elsewhere.run(pause.NewCmdPause, "second", "-n", s.Namespace())
	require.NoError(t, err)
	assert.Equal(t, "rollout 'second' paused\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/second"}, writes.Take())
	pluginExpectRollout(s, second, func(ro *rov1.Rollout) { ro.Spec.Paused = true; ro.Generation++ })
}

// A command that is given no client makes its own from the kubeconfig flags,
// as the plugin does outside the tests. Each of the three kinds of client
// reaches the API server, and with --as its calls are those of another user.
func TestPluginCommandsMakeTheirClientsFromTheKubeconfigFlags(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("guestbook", ""))
	// No clients: the kubeconfig the flags find is the one the tests run with.
	plugin := pluginCommands{s: s}
	guestbook := pluginGetRollout(s, "guestbook")

	// The clientset of Argo Rollouts.
	stdout, stderr, err := plugin.run(pause.NewCmdPause, "guestbook")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'guestbook' paused\n", stdout)
	assert.Empty(t, stderr)
	guestbook = pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) { ro.Spec.Paused = true; ro.Generation++ })

	// The dynamic client.
	stdout, stderr, err = plugin.run(set.NewCmdSet, "image", "guestbook", "main=nginx:1.20-alpine")
	require.NoError(t, err)
	assert.Equal(t, "rollout \"guestbook\" image updated\n", stdout)
	assert.Empty(t, stderr)
	guestbook = pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) {
		ro.Spec.Template.Spec.Containers[0].Image = "nginx:1.20-alpine"
		ro.Generation++
	})

	// The dynamic client and the clientset of Kubernetes: undo reads the Rollout with the one and
	// lists its ReplicaSets with the other, and there is none.
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "guestbook")
	assert.EqualError(t, err, `no revision found for rollout "guestbook"`)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: no revision found for rollout \"guestbook\"\n", stderr)

	// --as: the calls are those of that user, whom no rule allows anything.
	stdout, stderr, err = plugin.run(abort.NewCmdAbort, "guestbook", "--as", "plugin-nobody")
	if assert.Error(t, err) {
		assert.True(t, k8serrors.IsForbidden(err), "not the refusal of the API server: %v", err)
		assert.Contains(t, err.Error(), `User "plugin-nobody" cannot patch resource "rollouts/status"`)
		assert.Equal(t, "Error: "+err.Error()+"\n", stderr)
	}
	assert.Empty(t, stdout)
	pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) {})
}

// A promotion is up to two patches, one of the status and one of the object.
// The API server merges each into what it has.
func TestPluginPromotePatchesStatusAndSpec(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	withoutSteps := strings.Replace(pluginRollout("no-steps", ""), "    canary:\n      steps:\n      - setWeight: 50\n      - pause: {}\n", "    canary: {}\n", 1)
	require.NotContains(t, withoutSteps, "steps:")
	s.ApplyManifestsOfAnotherInstance(pluginRollout("paused", "paused: true") + pluginRollout("at-a-step", "") + pluginRollout("updating", "") + pluginRollout("skipping", "") + pluginRollout("skipping-one", "") + withoutSteps)
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}

	// A Rollout that is paused by hand and by the controller: spec.paused goes, and so do the pause
	// conditions. The pause condition has a start time, which the API server requires of one.
	paused := pluginSetRolloutStatus(s, "paused", func(status *rov1.RolloutStatus) {
		status.PauseConditions = []rov1.PauseCondition{{Reason: rov1.PauseReasonCanaryPauseStep, StartTime: metav1.NewTime(time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC))}}
		status.ControllerPause = true
	})
	stdout, stderr, err := plugin.run(promote.NewCmdPromote, "paused")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'paused' promoted\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/paused/status", "patch rollouts/paused"}, writes.Take())
	// controllerPause stays: it is for the controller to take back, once it has seen that the
	// conditions are gone.
	pluginExpectRollout(s, paused, func(ro *rov1.Rollout) {
		ro.Spec.Paused = false
		ro.Generation++
		ro.Status.PauseConditions = nil
	})

	// A canary that is not paused moves on by one step, and stays at the end of its steps. Its status
	// has no step yet, which counts as the first.
	step := func(index int32) func(ro *rov1.Rollout) {
		return func(ro *rov1.Rollout) { ro.Status.CurrentStepIndex = &index }
	}
	atAStep := pluginGetRollout(s, "at-a-step")
	for _, index := range []int32{1, 2, 2} {
		stdout, stderr, err = plugin.run(promote.NewCmdPromote, "at-a-step")
		require.NoError(t, err)
		assert.Equal(t, "rollout 'at-a-step' promoted\n", stdout)
		assert.Empty(t, stderr)
		assert.Equal(t, []string{"patch rollouts/at-a-step/status"}, writes.Take())
		atAStep = pluginExpectRollout(s, atAStep, step(index))
	}

	// --skip-all-steps, here by its shorthand -a, puts a canary past its last step, with one patch
	// of the status. The flag is deprecated, which the command says on stderr every time it is used.
	const deprecated = "Flag --skip-all-steps has been deprecated, use --full instead\n"
	skipping := pluginGetRollout(s, "skipping")
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "skipping", "-a")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'skipping' promoted\n", stdout)
	assert.Equal(t, deprecated, stderr)
	assert.Equal(t, []string{"patch rollouts/skipping/status"}, writes.Take())
	pluginExpectRollout(s, skipping, step(2))

	// What the code does. For a canary without steps that is not paused there is nothing to send,
	// and the command says "promoted" all the same. A skip flag is refused for it, and nothing is
	// sent then either.
	noSteps := pluginGetRollout(s, "no-steps")
	skippingOne := pluginGetRollout(s, "skipping-one")
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "no-steps")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'no-steps' promoted\n", stdout)
	assert.Empty(t, stderr)
	assert.Empty(t, writes.Take(), "a promotion of a canary without steps that is not paused sent something")
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "no-steps", "--skip-all-steps")
	assert.EqualError(t, err, "Cannot skip steps of a rollout without steps")
	assert.Empty(t, stdout)
	assert.Equal(t, deprecated+"Error: Cannot skip steps of a rollout without steps\n", stderr)
	assert.Empty(t, writes.Take(), "a skip flag that was refused sent something")
	// The other skip flag, by its shorthand -c: refused in the same way, with its own notice.
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "no-steps", "-c")
	assert.EqualError(t, err, "Cannot skip steps of a rollout without steps")
	assert.Empty(t, stdout)
	assert.Equal(t, "Flag --skip-current-step has been deprecated, use without the flag instead ex: promote ROLLOUT_NAME\nError: Cannot skip steps of a rollout without steps\n", stderr)
	assert.Empty(t, writes.Take(), "a skip flag that was refused sent something")
	// And for a canary with steps, -c moves it on by one step as a promotion without a flag does.
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "skipping-one", "-c")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'skipping-one' promoted\n", stdout)
	assert.Equal(t, "Flag --skip-current-step has been deprecated, use without the flag instead ex: promote ROLLOUT_NAME\n", stderr)
	assert.Equal(t, []string{"patch rollouts/skipping-one/status"}, writes.Take())
	pluginExpectRollout(s, skippingOne, step(1))
	pluginExpectRollout(s, noSteps, func(ro *rov1.Rollout) {})

	// A full promotion of a Rollout whose stable version is not the current one.
	updating := pluginSetRolloutStatus(s, "updating", func(status *rov1.RolloutStatus) {
		status.CurrentPodHash = "abc123"
		status.StableRS = "def456"
	})
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "updating", "--full")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'updating' fully promoted\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/updating/status"}, writes.Take())
	pluginExpectRollout(s, updating, func(ro *rov1.Rollout) { ro.Status.PromoteFull = true })

	// What the code does. A full promotion of a Rollout that is at its stable version sends nothing,
	// and the command says "fully promoted" all the same.
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "at-a-step", "--full")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'at-a-step' fully promoted\n", stdout)
	assert.Empty(t, stderr)
	assert.Empty(t, writes.Take(), "a full promotion of a Rollout at its stable version sent something")
	pluginExpectRollout(s, atAStep, func(ro *rov1.Rollout) {})
}

// pluginExperiment is an Experiment of no pods with a status: an Experiment
// has no status subresource, so it is stored with the one it comes with.
func pluginExperiment(name string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Experiment
metadata:
  name: %[1]s
spec:
  templates:
  - name: baseline
    replicas: 0
    selector:
      matchLabels:
        app: %[1]s
    template:
      metadata:
        labels:
          app: %[1]s
      spec:
        containers:
        - name: main
          image: nginx:1.19-alpine
status:
  phase: Failed
  message: a status that the test wrote
`, name)
}

// pluginAnalysisRun is an AnalysisRun that nothing measures.
func pluginAnalysisRun(name string) string {
	return analysisRun(name, "metrics:"+webMetric("check", "http://127.0.0.1:1/nothing-asks", ""))
}

// The commands for Experiments and AnalysisRuns: terminate sets spec.terminate,
// and a retry of an Experiment takes its status away.
func TestPluginCommandsPatchExperimentsAndAnalysisRuns(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginExperiment("experiment") + pluginAnalysisRun("run"))
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}
	experiments := s.RolloutsClient().ArgoprojV1alpha1().Experiments(s.Namespace())
	runs := s.RolloutsClient().ArgoprojV1alpha1().AnalysisRuns(s.Namespace())

	ex, err := experiments.Get(s.Context, "experiment", metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, rov1.ExperimentStatus{Phase: rov1.AnalysisPhaseFailed, Message: "a status that the test wrote"}, ex.Status)

	stdout, stderr, err := plugin.run(retry.NewCmdRetry, "experiment", "experiment")
	require.NoError(t, err)
	assert.Equal(t, "experiment 'experiment' retried\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch experiments/experiment"}, writes.Take())
	retried, err := experiments.Get(s.Context, "experiment", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, rov1.ExperimentStatus{}, retried.Status, "a retried Experiment has no status")
	assert.Equal(t, ex.Spec, retried.Spec)

	// What the code does. `terminate experiment` says "retried", the word of `retry experiment`. It
	// looks like a slip of the pen: the Experiment is terminated, as the next assertions show.
	stdout, stderr, err = plugin.run(terminate.NewCmdTerminate, "experiment", "experiment")
	require.NoError(t, err)
	assert.Equal(t, "experiment 'experiment' retried\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch experiments/experiment"}, writes.Take())
	terminated, err := experiments.Get(s.Context, "experiment", metav1.GetOptions{})
	require.NoError(t, err)
	wantSpec := ex.Spec.DeepCopy()
	wantSpec.Terminate = true
	assert.Equal(t, *wantSpec, terminated.Spec)
	assert.Equal(t, rov1.ExperimentStatus{}, terminated.Status)

	run, err := runs.Get(s.Context, "run", metav1.GetOptions{})
	require.NoError(t, err)
	stdout, stderr, err = plugin.run(terminate.NewCmdTerminate, "analysisrun", "run")
	require.NoError(t, err)
	assert.Equal(t, "analysisRun 'run' terminated\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch analysisruns/run"}, writes.Take())
	terminatedRun, err := runs.Get(s.Context, "run", metav1.GetOptions{})
	require.NoError(t, err)
	wantRun := run.Spec.DeepCopy()
	wantRun.Terminate = true
	assert.Equal(t, *wantRun, terminatedRun.Spec)
	assert.Equal(t, run.Status, terminatedRun.Status)
}

// A name that is not there: the command returns the API server's "not found"
// as it is, prints nothing, and cobra prints the error. The commands that
// patch the status of a Rollout try the object as well, for an installation
// whose Rollouts have no status subresource; the others send one call or,
// when they read first, none.
func TestPluginCommandsReportWhatIsNotThere(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	// One of each kind is there, so that it is the name that is not found.
	s.ApplyManifestsOfAnotherInstance(pluginRollout("there", "") + pluginExperiment("there") + pluginAnalysisRun("there"))
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}

	const (
		noRollout    = `rollouts.argoproj.io "doesnotexist" not found`
		noExperiment = `experiments.argoproj.io "doesnotexist" not found`
		noRun        = `analysisruns.argoproj.io "doesnotexist" not found`
	)
	statusThenObject := []string{"patch rollouts/doesnotexist/status -> 404", "patch rollouts/doesnotexist -> 404"}
	for _, row := range []struct {
		name     string
		command  func(*options.ArgoRolloutsOptions) *cobra.Command
		args     []string
		notFound string
		writes   []string
	}{
		{"abort", abort.NewCmdAbort, []string{"doesnotexist"}, noRollout, statusThenObject},
		{"pause", pause.NewCmdPause, []string{"doesnotexist"}, noRollout, []string{"patch rollouts/doesnotexist -> 404"}},
		{"promote reads the Rollout first", promote.NewCmdPromote, []string{"doesnotexist"}, noRollout, []string{}},
		{"restart", restart.NewCmdRestart, []string{"doesnotexist"}, noRollout, []string{"patch rollouts/doesnotexist -> 404"}},
		{"retry rollout", retry.NewCmdRetry, []string{"rollout", "doesnotexist"}, noRollout, statusThenObject},
		{"retry experiment", retry.NewCmdRetry, []string{"experiment", "doesnotexist"}, noExperiment, []string{"patch experiments/doesnotexist -> 404"}},
		{"terminate analysisrun", terminate.NewCmdTerminate, []string{"analysisrun", "doesnotexist"}, noRun, []string{"patch analysisruns/doesnotexist -> 404"}},
		{"terminate experiment", terminate.NewCmdTerminate, []string{"experiment", "doesnotexist"}, noExperiment, []string{"patch experiments/doesnotexist -> 404"}},
		{"undo reads the Rollout first", undo.NewCmdUndo, []string{"doesnotexist"}, noRollout, []string{}},
		{"set image reads the Rollout first", set.NewCmdSet, []string{"image", "doesnotexist", "main=nginx:1.20-alpine"}, noRollout, []string{}},
	} {
		stdout, stderr, err := plugin.run(row.command, row.args...)
		if assert.Error(t, err, row.name) {
			assert.True(t, k8serrors.IsNotFound(err), "%s: not a NotFound error: %v", row.name, err)
			assert.Equal(t, row.notFound, err.Error(), row.name)
		}
		assert.Empty(t, stdout, row.name)
		assert.Equal(t, "Error: "+row.notFound+"\n", stderr, row.name)
		assert.Equal(t, row.writes, writes.Take(), row.name)
	}
}

// What the API server refuses, a command returns as it is, and it prints
// nothing as done. The refusals are real: the commands' clients act as a user
// that may only read Rollouts, as one that may also patch their status, and
// as one that may do nothing.
func TestPluginCommandsReturnWhatTheAPIServerRefuses(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("guestbook", "paused: true") + pluginExperiment("experiment") + pluginAnalysisRun("run"))
	paused := pluginSetRolloutStatus(s, "guestbook", func(status *rov1.RolloutStatus) {
		status.PauseConditions = []rov1.PauseCondition{{Reason: rov1.PauseReasonCanaryPauseStep, StartTime: metav1.NewTime(time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC))}}
		status.ControllerPause = true
	})

	const reader, statusWriter, nobody = "plugin-reader", "plugin-status-writer", "plugin-nobody"
	s.AllowUser(reader, rbacv1.PolicyRule{APIGroups: []string{"argoproj.io"}, Resources: []string{"rollouts"}, Verbs: []string{"get"}})
	s.AllowUser(statusWriter,
		rbacv1.PolicyRule{APIGroups: []string{"argoproj.io"}, Resources: []string{"rollouts"}, Verbs: []string{"get"}},
		rbacv1.PolicyRule{APIGroups: []string{"argoproj.io"}, Resources: []string{"rollouts/status"}, Verbs: []string{"patch"}})
	asUser := func(user string) (pluginCommands, *fixtures.RecordedWrites) {
		clients, writes := s.RecordingClientsAs(user)
		return pluginCommands{s: s, clients: clients}, writes
	}
	mayRead := func(clients fixtures.PluginClients) func() bool {
		return func() bool {
			_, err := clients.Rollouts.ArgoprojV1alpha1().Rollouts(s.Namespace()).Get(s.Context, "guestbook", metav1.GetOptions{})
			return err == nil
		}
	}

	// refused checks one run: the error is the refusal of the API server, not wrapped, and it names
	// what was refused; nothing is on the output; cobra printed the error.
	refused := func(what, stdout, stderr string, err error, call string) {
		t.Helper()
		if !assert.Error(t, err, what) {
			return
		}
		_, isStatus := err.(*k8serrors.StatusError)
		assert.True(t, isStatus && k8serrors.IsForbidden(err), "%s: not the refusal of the API server as it came: %v", what, err)
		assert.Contains(t, err.Error(), call, what)
		assert.Empty(t, stdout, what)
		assert.Equal(t, "Error: "+err.Error()+"\n", stderr, what)
	}

	// The user that may read: a promotion gets as far as its first patch, the one of the status. The
	// patch of the object is not sent after it.
	plugin, writes := asUser(reader)
	require.Eventually(t, mayRead(plugin.clients), 30*time.Second, 250*time.Millisecond, "the reader was not allowed to read")
	stdout, stderr, err := plugin.run(promote.NewCmdPromote, "guestbook")
	refused("promote, the patch of the status", stdout, stderr, err, `cannot patch resource "rollouts/status"`)
	assert.Equal(t, []string{"patch rollouts/guestbook/status -> 403"}, writes.Take())
	stdout, stderr, err = plugin.run(restart.NewCmdRestart, "guestbook")
	refused("restart", stdout, stderr, err, `cannot patch resource "rollouts"`)
	assert.Equal(t, []string{"patch rollouts/guestbook -> 403"}, writes.Take())
	paused = pluginExpectRollout(s, paused, func(ro *rov1.Rollout) {})

	// The user that may do nothing. A refusal is not "not found": the commands that patch the status
	// do not go on to patch the object.
	plugin, writes = asUser(nobody)
	for _, row := range []struct {
		name    string
		command func(*options.ArgoRolloutsOptions) *cobra.Command
		args    []string
		call    string
		writes  []string
	}{
		{"promote, the read", promote.NewCmdPromote, []string{"guestbook"}, `cannot get resource "rollouts"`, []string{}},
		{"abort", abort.NewCmdAbort, []string{"guestbook"}, `cannot patch resource "rollouts/status"`, []string{"patch rollouts/guestbook/status -> 403"}},
		{"retry rollout", retry.NewCmdRetry, []string{"rollout", "guestbook"}, `cannot patch resource "rollouts/status"`, []string{"patch rollouts/guestbook/status -> 403"}},
		{"pause", pause.NewCmdPause, []string{"guestbook"}, `cannot patch resource "rollouts"`, []string{"patch rollouts/guestbook -> 403"}},
		{"retry experiment", retry.NewCmdRetry, []string{"experiment", "experiment"}, `cannot patch resource "experiments"`, []string{"patch experiments/experiment -> 403"}},
		{"terminate experiment", terminate.NewCmdTerminate, []string{"experiment", "experiment"}, `cannot patch resource "experiments"`, []string{"patch experiments/experiment -> 403"}},
		{"terminate analysisrun", terminate.NewCmdTerminate, []string{"analysisrun", "run"}, `cannot patch resource "analysisruns"`, []string{"patch analysisruns/run -> 403"}},
		{"undo, the read", undo.NewCmdUndo, []string{"guestbook"}, `cannot get resource "rollouts"`, []string{}},
		{"set image, the read", set.NewCmdSet, []string{"image", "guestbook", "main=nginx:1.20-alpine"}, `cannot get resource "rollouts"`, []string{}},
	} {
		stdout, stderr, err = plugin.run(row.command, row.args...)
		refused(row.name, stdout, stderr, err, row.call)
		assert.Equal(t, row.writes, writes.Take(), row.name)
	}
	paused = pluginExpectRollout(s, paused, func(ro *rov1.Rollout) {})

	// What the code does. A promotion whose second patch is refused has made its first: the pause
	// conditions are gone and spec.paused is still there, and the command reports the refusal only.
	plugin, writes = asUser(statusWriter)
	require.Eventually(t, mayRead(plugin.clients), 30*time.Second, 250*time.Millisecond, "the user that may patch the status was not allowed to read")
	stdout, stderr, err = plugin.run(promote.NewCmdPromote, "guestbook")
	refused("promote, the patch of the object", stdout, stderr, err, `cannot patch resource "rollouts"`)
	assert.Equal(t, []string{"patch rollouts/guestbook/status", "patch rollouts/guestbook -> 403"}, writes.Take())
	pluginExpectRollout(s, paused, func(ro *rov1.Rollout) { ro.Status.PauseConditions = nil })
}

// pluginTemplateRollout is a Rollout of no pods with an init container and
// two containers.
func pluginTemplateRollout(name string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:
  replicas: 0
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:
      initContainers:
      - name: init
        image: busybox:1.36
      containers:
      - name: main
        image: nginx:1.19-alpine
      - name: sidecar
        image: nginx:1.19-alpine
  strategy:
    canary: {}
`, name)
}

// pluginWorkloadRollout is a Rollout of no pods whose pod template is in a
// workload: it has a workloadRef and neither a selector nor a template.
func pluginWorkloadRollout(name, apiVersion, kind, workload string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %s
spec:
  replicas: 0
  workloadRef:
    apiVersion: %s
    kind: %s
    name: %s
  strategy:
    canary: {}
`, name, apiVersion, kind, workload)
}

// pluginWorkload is a Deployment or a ReplicaSet of no pods whose selector and
// pod template have the label app. metadata is more YAML for its metadata,
// templateLabels more labels of its pod template and of its selector,
// containers the YAML of the containers of its pod template.
func pluginWorkload(kind, name, app, metadata, templateLabels, containers string) string {
	return fmt.Sprintf(`
---
apiVersion: apps/v1
kind: %[1]s
metadata:
  name: %[2]s%[4]s
spec:
  replicas: 0
  selector:
    matchLabels:
      app: %[3]s%[5]s
  template:
    metadata:
      labels:
        app: %[3]s%[6]s
    spec:%[7]s
`, kind, name, app, indentLines(metadata, 2), indentLines(templateLabels, 6), indentLines(templateLabels, 8), indentLines(containers, 6))
}

const pluginThreeContainers = `
initContainers:
- name: init
  image: busybox:1.36
containers:
- name: main
  image: nginx:1.19-alpine
- name: sidecar
  image: nginx:1.19-alpine`

// pluginTemplate describes a pod template: its labels, its init containers
// and its containers with their images.
func pluginTemplate(template corev1.PodTemplateSpec) string {
	list := func(containers []corev1.Container) string {
		var parts []string
		for _, c := range containers {
			parts = append(parts, c.Name+"="+c.Image)
		}
		return strings.Join(parts, " ")
	}
	text := fmt.Sprintf("labels %v, containers %s", template.Labels, list(template.Spec.Containers))
	if len(template.Spec.InitContainers) > 0 {
		text += ", init containers " + list(template.Spec.InitContainers)
	}
	return text
}

func pluginGetDeployment(s *fixtures.Test, name string) *appsv1.Deployment {
	s.T().Helper()
	deployment, err := s.KubeClient().AppsV1().Deployments(s.Namespace()).Get(s.Context, name, metav1.GetOptions{})
	require.NoError(s.T(), err)
	return deployment
}

// pluginWithoutConflicts takes the writes out of a list that the API server
// answered with a conflict. A command that updates a Deployment from what it
// read can be overtaken by the Deployment controller, which writes the status
// of the same object; `set image` then reads and updates again.
func pluginWithoutConflicts(writes []string) []string {
	kept := []string{}
	for _, write := range writes {
		if !strings.HasSuffix(write, " -> 409") {
			kept = append(kept, write)
		}
	}
	return kept
}

// `set image` writes the image where the pod template of the Rollout is: into
// the Rollout, or into the Deployment its workloadRef names.
func TestPluginSetImageWritesTheImageWhereTheTemplateIs(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginTemplateRollout("inline") +
		pluginWorkloadRollout("by-deployment", "apps/v1", "Deployment", "workload") +
		pluginWorkloadRollout("no-workload", "apps/v1", "Deployment", "missing") +
		pluginWorkloadRollout("by-replicaset", "apps/v1", "ReplicaSet", "workload-rs"))
	s.ApplyManifests(pluginWorkload("Deployment", "workload", "workload", "", "", pluginThreeContainers) +
		pluginWorkload("ReplicaSet", "workload-rs", "workload-rs", "", "", pluginThreeContainers))
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}
	run := func(args ...string) (string, string, error) {
		return plugin.run(set.NewCmdSet, append([]string{"image"}, args...)...)
	}

	// One container by its name, the init container by its name, and every container.
	inline := pluginGetRollout(s, "inline")
	for _, row := range []struct {
		arg    string
		change func(ro *rov1.Rollout)
		want   string
	}{
		{"main=nginx:1.20-alpine", func(ro *rov1.Rollout) { ro.Spec.Template.Spec.Containers[0].Image = "nginx:1.20-alpine" },
			"labels map[app:inline], containers main=nginx:1.20-alpine sidecar=nginx:1.19-alpine, init containers init=busybox:1.36"},
		{"init=busybox:1.37", func(ro *rov1.Rollout) { ro.Spec.Template.Spec.InitContainers[0].Image = "busybox:1.37" },
			"labels map[app:inline], containers main=nginx:1.20-alpine sidecar=nginx:1.19-alpine, init containers init=busybox:1.37"},
		{"*=nginx:1.21-alpine", func(ro *rov1.Rollout) {
			ro.Spec.Template.Spec.InitContainers[0].Image = "nginx:1.21-alpine"
			ro.Spec.Template.Spec.Containers[0].Image = "nginx:1.21-alpine"
			ro.Spec.Template.Spec.Containers[1].Image = "nginx:1.21-alpine"
		}, "labels map[app:inline], containers main=nginx:1.21-alpine sidecar=nginx:1.21-alpine, init containers init=nginx:1.21-alpine"},
	} {
		stdout, stderr, err := run("inline", row.arg)
		require.NoError(t, err, row.arg)
		assert.Equal(t, "rollout \"inline\" image updated\n", stdout, row.arg)
		assert.Empty(t, stderr, row.arg)
		assert.Equal(t, []string{"update rollouts/inline"}, writes.Take(), row.arg)
		// The rest of the Rollout is as it was: the update sends back the whole object it read.
		inline = pluginExpectRollout(s, inline, func(ro *rov1.Rollout) { row.change(ro); ro.Generation++ })
		assert.Equal(t, row.want, pluginTemplate(inline.Spec.Template), row.arg)
	}

	// A container that the template does not have: an error, and nothing is sent.
	stdout, stderr, err := run("inline", "typo=nginx:1.22-alpine")
	assert.EqualError(t, err, `unable to find container named "typo"`)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: unable to find container named \"typo\"\n", stderr)
	assert.Empty(t, writes.Take())
	pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {})

	// A Rollout with a workloadRef: the image goes into the Deployment, and the Rollout is not
	// written. The Deployment controller is given the time to be done with the new Deployment first.
	w := s.Given().When()
	w.WaitForUnchanged("the Deployment", 2*time.Second, func(*fixtures.When) string { return pluginGetDeployment(s, "workload").ResourceVersion })
	byDeployment := pluginGetRollout(s, "by-deployment")
	workload := pluginGetDeployment(s, "workload")
	stdout, stderr, err = run("by-deployment", "main=nginx:1.20-alpine")
	require.NoError(t, err)
	assert.Equal(t, "deployment \"workload\" image updated\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"update deployments/workload"}, pluginWithoutConflicts(writes.Take()))
	wantSpec := workload.Spec.DeepCopy()
	wantSpec.Template.Spec.Containers[0].Image = "nginx:1.20-alpine"
	updated := pluginGetDeployment(s, "workload")
	assert.Equal(t, *wantSpec, updated.Spec)
	assert.Equal(t, "labels map[app:workload], containers main=nginx:1.20-alpine sidecar=nginx:1.19-alpine, init containers init=busybox:1.36", pluginTemplate(updated.Spec.Template))
	assert.Equal(t, byDeployment.ResourceVersion, pluginGetRollout(s, "by-deployment").ResourceVersion, "the Rollout was changed")

	// The Deployment that the workloadRef names is not there.
	stdout, stderr, err = run("no-workload", "main=nginx:1.20-alpine")
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: deployments.apps \"missing\" not found\n", stderr)
	assert.Empty(t, writes.Take())

	// What the code does. `set image` looks for a Deployment of the name in the workloadRef whatever
	// kind the workloadRef has. For a Rollout whose workload is a ReplicaSet, which is there, it says
	// that a Deployment is not found. It looks wrong: the controller takes the pod template of such
	// a Rollout from the ReplicaSet.
	stdout, stderr, err = run("by-replicaset", "main=nginx:1.20-alpine")
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: deployments.apps \"workload-rs\" not found\n", stderr)
	assert.Empty(t, writes.Take())
}

// pluginRevision is a ReplicaSet of no pods as the controller makes one for a
// revision of a Rollout: the Rollout controls it, it has the revision as an
// annotation, and its selector and its pod template have the pod hash label
// next to the label app.
func pluginRevision(owner *rov1.Rollout, revision int, app, image string) string {
	hash := fmt.Sprintf("hash%d", revision)
	metadata := fmt.Sprintf(`
annotations:
  %s: "%d"
labels:
  app: %s
  %s: %s
ownerReferences:
- apiVersion: argoproj.io/v1alpha1
  kind: Rollout
  name: %s
  uid: %s
  controller: true
  blockOwnerDeletion: true`, annotations.RevisionAnnotation, revision, app, rov1.DefaultRolloutUniqueLabelKey, hash, owner.Name, owner.UID)
	return pluginWorkload("ReplicaSet", fmt.Sprintf("%s-%d", owner.Name, revision), app, metadata, rov1.DefaultRolloutUniqueLabelKey+": "+hash, "\ncontainers:\n- name: main\n  image: "+image)
}

// `undo` puts the pod template of an earlier revision, without the pod hash
// label, where the pod template of the Rollout is: into the Rollout, or into
// the workload its workloadRef names. The revisions are the ReplicaSets that
// the Rollout controls.
func TestPluginUndoRestoresTheTemplateOfARevision(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const imageOne, imageTwo = "nginx:1.19-alpine", "nginx:1.20-alpine"
	inlineManifest := strings.ReplaceAll(pluginRollout("inline", ""), "image: "+imageOne, "image: "+imageTwo)
	s.ApplyManifestsOfAnotherInstance(inlineManifest +
		pluginWorkloadRollout("by-deployment", "apps/v1", "Deployment", "workload") +
		pluginWorkloadRollout("by-replicaset", "apps/v1", "ReplicaSet", "workload-rs"))
	main := func(image string) string { return "\ncontainers:\n- name: main\n  image: " + image }
	// Every Rollout is at its second revision, with the second image; its first revision had the first.
	manifests := pluginWorkload("Deployment", "workload", "workload", "", "", main(imageTwo)) + pluginWorkload("ReplicaSet", "workload-rs", "workload-rs", "", "", main(imageTwo))
	for name, app := range map[string]string{"inline": "inline", "by-deployment": "workload", "by-replicaset": "workload-rs"} {
		owner := pluginGetRollout(s, name)
		manifests += pluginRevision(owner, 1, app, imageOne) + pluginRevision(owner, 2, app, imageTwo)
	}
	s.ApplyManifests(manifests)
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}
	w := s.Given().When()
	getReplicaSet := func(name string) *appsv1.ReplicaSet {
		t.Helper()
		rs, err := s.KubeClient().AppsV1().ReplicaSets(s.Namespace()).Get(s.Context, name, metav1.GetOptions{})
		require.NoError(t, err)
		return rs
	}
	require.Equal(t, "labels map[app:inline rollouts-pod-template-hash:hash1], containers main="+imageOne, pluginTemplate(getReplicaSet("inline-1").Spec.Template))

	// The revision whose pod template the Rollout has: nothing is sent. The Rollout has the template
	// as it was applied and the ReplicaSet has it with what the API server fills in for a pod, and
	// with the pod hash label; neither counts as a difference.
	inline := pluginGetRollout(s, "inline")
	stdout, stderr, err := plugin.run(undo.NewCmdUndo, "inline", "--to-revision=2")
	require.NoError(t, err)
	assert.Equal(t, "skipped rollback (current template already matches revision 2)", stdout)
	assert.Empty(t, stderr)
	assert.Empty(t, writes.Take(), "an undo to the revision the Rollout is at sent something")

	// A revision that no ReplicaSet of the Rollout has.
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "inline", "--to-revision=7")
	assert.EqualError(t, err, "unable to find specified revision 7 in history")
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: unable to find specified revision 7 in history\n", stderr)
	assert.Empty(t, writes.Take())
	inline = pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {})

	// Without a revision, the one before the newest.
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "inline")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'inline' undo\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch rollouts/inline"}, writes.Take())
	restored := pluginGetRollout(s, "inline")
	assert.Equal(t, "labels map[app:inline], containers main="+imageOne, pluginTemplate(restored.Spec.Template))
	// The rest of the Rollout is as it was.
	pluginExpectRollout(s, inline, func(ro *rov1.Rollout) { ro.Spec.Template = restored.Spec.Template; ro.Generation++ })

	// A workloadRef to a Deployment: the template goes into the Deployment, and the Rollout is not
	// written.
	byDeployment := pluginGetRollout(s, "by-deployment")
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "by-deployment", "--to-revision=1")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'by-deployment' undo\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch deployments/workload"}, writes.Take())
	assert.Equal(t, "labels map[app:workload], containers main="+imageOne, pluginTemplate(pluginGetDeployment(s, "workload").Spec.Template))
	assert.Equal(t, byDeployment.ResourceVersion, pluginGetRollout(s, "by-deployment").ResourceVersion, "the Rollout was changed")

	// What the code does. An undo of a Rollout with a workloadRef never says "skipped": such a Rollout
	// has no pod template of its own to compare with, so the workload is patched with the template it
	// has already, and the command says "undo" again.
	w.WaitForUnchanged("the Deployment", 2*time.Second, func(*fixtures.When) string { return pluginGetDeployment(s, "workload").ResourceVersion })
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "by-deployment", "--to-revision=1")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'by-deployment' undo\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch deployments/workload"}, writes.Take())
	assert.Equal(t, "labels map[app:workload], containers main="+imageOne, pluginTemplate(pluginGetDeployment(s, "workload").Spec.Template))

	// A workloadRef to a ReplicaSet, whose selector the template of the revision matches without the
	// pod hash label.
	byReplicaSet := pluginGetRollout(s, "by-replicaset")
	stdout, stderr, err = plugin.run(undo.NewCmdUndo, "by-replicaset", "--to-revision=1")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'by-replicaset' undo\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch replicasets/workload-rs"}, writes.Take())
	assert.Equal(t, "labels map[app:workload-rs], containers main="+imageOne, pluginTemplate(getReplicaSet("workload-rs").Spec.Template))
	assert.Equal(t, byReplicaSet.ResourceVersion, pluginGetRollout(s, "by-replicaset").ResourceVersion, "the Rollout was changed")
	// The ReplicaSets of the revisions are as they were made.
	assert.Equal(t, "labels map[app:workload-rs rollouts-pod-template-hash:hash1], containers main="+imageOne, pluginTemplate(getReplicaSet("by-replicaset-1").Spec.Template))
}

// An undo of a Rollout whose workloadRef names a PodTemplate puts the pod
// template of the revision into the PodTemplate.
func TestPluginUndoRestoresAPodTemplate(t *testing.T) {
	fixtures.KnownFailure(t, "undo patches /spec/template of the workload, and a PodTemplate has its pod template at /template: the API server cannot apply the patch (test/migration-reports/fix-plans/plugin-undo-podtemplate-patch-path.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	const imageOne, imageTwo = "nginx:1.19-alpine", "nginx:1.20-alpine"
	s.ApplyManifestsOfAnotherInstance(pluginWorkloadRollout("by-podtemplate", "v1", "PodTemplate", "workload-template"))
	owner := pluginGetRollout(s, "by-podtemplate")
	s.ApplyManifests(fmt.Sprintf(`
---
apiVersion: v1
kind: PodTemplate
metadata:
  name: workload-template
template:
  metadata:
    labels:
      app: workload-template
  spec:
    containers:
    - name: main
      image: %s
`, imageTwo) + pluginRevision(owner, 1, "workload-template", imageOne) + pluginRevision(owner, 2, "workload-template", imageTwo))
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}

	stdout, stderr, err := plugin.run(undo.NewCmdUndo, "by-podtemplate", "--to-revision=1")
	require.NoError(t, err)
	assert.Equal(t, "rollout 'by-podtemplate' undo\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"patch podtemplates/workload-template"}, writes.Take())
	podTemplate, err := s.KubeClient().CoreV1().PodTemplates(s.Namespace()).Get(s.Context, "workload-template", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "labels map[app:workload-template], containers main="+imageOne, pluginTemplate(podTemplate.Template))
}
