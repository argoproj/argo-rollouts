//go:build e2e
// +build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/get"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/status"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/viewcontroller"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Component tests of what `get rollout`, `get experiment` and `status` of the
// kubectl plugin stand on: the view controller, which keeps a Rollout or an
// Experiment and everything under it in informers and says when the picture
// changes, the functions that print the picture, and the two watch loops.
//
// The three commands themselves are not run here. `get rollout` and `status`
// install a handler for SIGINT and SIGTERM in the process on every run, and
// `get experiment` starts informers that nothing stops; the tests share
// their process with each other and with the controller. So the tests do what
// the commands do between their flags and their return: build the view
// controller with the clients of the test, start it, ask it, print, watch,
// each with a context that the test ends. What the commands add to that, the
// flags, the two error messages of `status` and the channel between the view
// controller and a watch, is not run on a cluster by anything.
//
// What is printed for a set of objects is tested with values in
// pkg/kubectl-argo-rollouts. Here the objects are real: the view of a Rollout
// has the pod the kubelet runs for it.

// pluginOutput is the output of a function that prints from a goroutine of
// its own while the test reads.
type pluginOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *pluginOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *pluginOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// pluginPrinted is what was printed, line by line, with every run of blanks
// as one blank and every age as "<age>". The plugin pads its columns to the
// longest cell, and an age is longer or shorter from one moment to the next.
func pluginPrinted(text string) []string {
	age := regexp.MustCompile(`^(\d+[smhdy])+$`)
	lines := []string{}
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		fields := strings.Fields(line)
		for i, field := range fields {
			if age.MatchString(field) {
				fields[i] = "<age>"
			}
		}
		lines = append(lines, strings.Join(fields, " "))
	}
	return lines
}

// pluginLastFrame is what a watch of `get` printed last: it clears the screen
// before it prints the picture again.
func pluginLastFrame(text string) string {
	const clear = "\033[H\033[2J\033[0;0H"
	if i := strings.LastIndex(text, clear); i >= 0 {
		return text[i+len(clear):]
	}
	return text
}

// pluginPrintOptions are the options of the functions of `get` and `status`
// that print: without colours, and with one writer for both streams.
func pluginPrintOptions(out *pluginOutput) options.ArgoRolloutsOptions {
	return options.ArgoRolloutsOptions{IOStreams: genericclioptions.IOStreams{In: strings.NewReader(""), Out: out, ErrOut: out}}
}

// pluginEnded waits for something the test has told to end, and fails the
// test when it does not.
func pluginEnded(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(fixtures.E2EWaitTimeout):
		t.Fatalf("%s did not end within %v of its context", what, fixtures.E2EWaitTimeout)
	}
}

// pluginViewRollout is a healthy canary Rollout of one pod whose only step is
// a pause, at rest.
func pluginViewRollout(s *fixtures.Test, name string) *fixtures.When {
	w := s.Given().HealthyRollout(scenarioRollout(name, 1, "canary:\n  steps:\n  - pause: {}")).When()
	pluginRolloutAtRest(w)
	return w
}

// pluginRolloutAtRest waits until nothing writes the Rollout any more: a view
// that begins then begins with the picture that stays.
func pluginRolloutAtRest(w *fixtures.When) {
	w.WaitForUnchanged("the Rollout", 2*time.Second, func(w *fixtures.When) string { return w.GetRollout().ResourceVersion })
}

// pluginRolloutPicture is what `get rollout` prints for the Rollout of
// pluginViewRollout: status is its status line with the lines that depend on
// it, tree the lines of its tree under the Rollout.
func pluginRolloutPicture(s *fixtures.Test, name, image, statusLine string, statusLines []string, replicas string, tree ...string) []string {
	lines := []string{"Name: " + name, "Namespace: " + s.Namespace(), "Status: " + statusLine}
	lines = append(lines, statusLines...)
	lines = append(lines, "Images: "+image+" (stable)", "Replicas:")
	lines = append(lines, strings.Split(replicas, ", ")...)
	lines = append(lines, "", "NAME KIND STATUS AGE INFO", "⟳ "+name+" Rollout "+statusLine+" <age>")
	return append(lines, tree...)
}

// The view of a Rollout: what `get rollout` prints for it, the "not found" of
// a name that is not there, and the watch of `get rollout --watch`, which
// prints the picture again when the Rollout changes and ends with its
// context.
func TestPluginViewOfARolloutFollowsIt(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const name = "view"
	w := pluginViewRollout(s, name)
	image := w.GetRollout().Spec.Template.Spec.Containers[0].Image
	stable := w.GetReplicaSetByRevision("1").Name
	pods := w.GetPodsByRevision("1").Items
	require.Len(t, pods, 1)
	healthy := pluginRolloutPicture(s, name, image, "✔ Healthy",
		[]string{"Strategy: Canary", "Step: 1/1", "SetWeight: 100", "ActualWeight: 100"},
		"Desired: 1, Current: 1, Updated: 1, Ready: 1, Available: 1",
		"└──# revision:1",
		"└──⧉ "+stable+" ReplicaSet ✔ Healthy <age> stable",
		"└──□ "+pods[0].Name+" Pod ✔ Running <age> ready:1/1")

	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()
	controller := viewcontroller.NewRolloutViewController(s.Namespace(), name, s.KubeClient(), s.RolloutsClient())
	controller.Start(ctx)
	info, err := controller.GetRolloutInfo()
	require.NoError(t, err)
	printed := &pluginOutput{}
	(&get.GetOptions{NoColor: true, ArgoRolloutsOptions: pluginPrintOptions(printed)}).PrintRollout(info)
	assert.Equal(t, healthy, pluginPrinted(printed.String()))

	// A Rollout that is not there: the error `get rollout` and `status` return.
	missing := viewcontroller.NewRolloutViewController(s.Namespace(), "does-not-exist", s.KubeClient(), s.RolloutsClient())
	missing.Start(ctx)
	_, err = missing.GetRolloutInfo()
	assert.EqualError(t, err, `rollout.argoproj.io "does-not-exist" not found`)

	// The watch. The callback hands each new picture to the watch, as the one of the command does,
	// and gives up when the context ends.
	updates := make(chan *rollout.RolloutInfo)
	controller.RegisterCallback(func(info *rollout.RolloutInfo) {
		select {
		case updates <- info:
		case <-ctx.Done():
		}
	})
	runEnded, watchEnded := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(runEnded)
		defer s.ReportPanic()
		_ = controller.Run(ctx)
	}()
	watched := &pluginOutput{}
	watchOptions := &get.GetOptions{NoColor: true, ArgoRolloutsOptions: pluginPrintOptions(watched)}
	go func() {
		defer close(watchEnded)
		defer s.ReportPanic()
		watchOptions.WatchRollout(ctx.Done(), updates)
	}()
	lastFrame := func() []string { return pluginPrinted(pluginLastFrame(watched.String())) }
	frameIs := func(want []string) func() bool {
		return func() bool { return assert.ObjectsAreEqual(want, lastFrame()) }
	}
	if !assert.Eventually(t, frameIs(healthy), fixtures.E2EWaitTimeout, 250*time.Millisecond, "the watch did not print the Rollout as it is") {
		assert.Equal(t, healthy, lastFrame())
	}

	// An update: the Rollout stops at its pause with a second ReplicaSet of no pods, and the watch
	// prints that.
	w.UpdateSpec().WaitForRolloutStatus("Paused")
	canary := w.GetReplicaSetByRevision("2").Name
	paused := pluginRolloutPicture(s, name, image, "॥ Paused",
		[]string{"Message: CanaryPauseStep", "Strategy: Canary", "Step: 0/1", "SetWeight: 0", "ActualWeight: 0"},
		"Desired: 1, Current: 1, Updated: 0, Ready: 1, Available: 1",
		"├──# revision:2",
		"│ └──⧉ "+canary+" ReplicaSet • ScaledDown <age> canary",
		"└──# revision:1",
		"└──⧉ "+stable+" ReplicaSet ✔ Healthy <age> stable",
		"└──□ "+pods[0].Name+" Pod ✔ Running <age> ready:1/1")
	if !assert.Eventually(t, frameIs(paused), fixtures.E2EWaitTimeout, 250*time.Millisecond, "the watch did not print the Rollout as it is after the update") {
		assert.Equal(t, paused, lastFrame())
	}

	// The end of the context ends both, and the view controller still answers from what it has.
	cancel()
	pluginEnded(t, runEnded, "the view controller")
	pluginEnded(t, watchEnded, "the watch")
	info, err = controller.GetRolloutInfo()
	require.NoError(t, err)
	assert.Equal(t, "Paused", info.Status)
}

// pluginStatusWatch is one run of the watch of `status`.
type pluginStatusWatch struct {
	// timeout is the --timeout of the command; none when it is zero.
	timeout time.Duration
	// beforeWatch, if set, runs when the first picture of the Rollout is on its way to the watch and
	// the watch has not begun: what it changes of the Rollout reaches the watch as a second picture.
	beforeWatch func()
	// afterWatch, if set, runs after the watch has returned and before the view controller is told
	// to end.
	afterWatch func(controller *viewcontroller.RolloutViewController)
}

// run runs the watch on a view controller of its own, as the command does,
// until the watch returns. It returns what the watch returned, what it
// printed, and how many pictures of the Rollout the view controller had for
// it by then.
func (p pluginStatusWatch) run(s *fixtures.Test, name string) (string, string, int32) {
	t := s.T()
	t.Helper()
	// A watch that never gets what it waits for ends with this context, and returns no status.
	ctx, cancel := context.WithTimeout(s.Context, fixtures.E2EWaitTimeout)
	defer cancel()
	controller := viewcontroller.NewRolloutViewController(s.Namespace(), name, s.KubeClient(), s.RolloutsClient())
	controller.Start(ctx)
	// The callback of the command sends without a way out, and nothing reads once the watch has
	// returned; here it gives up when the context ends, so that the view controller can end.
	updates := make(chan *rollout.RolloutInfo)
	var pictures atomic.Int32
	controller.RegisterCallback(func(info *rollout.RolloutInfo) {
		pictures.Add(1)
		select {
		case updates <- info:
		case <-ctx.Done():
		}
	})
	runEnded := make(chan struct{})
	go func() {
		defer close(runEnded)
		defer s.ReportPanic()
		_ = controller.Run(ctx)
	}()
	if p.beforeWatch != nil {
		require.Eventually(t, func() bool { return pictures.Load() > 0 }, fixtures.E2EWaitTimeout, 50*time.Millisecond, "the view controller had no picture of the Rollout for the watch")
		p.beforeWatch()
	}
	printed := &pluginOutput{}
	statusOptions := &status.StatusOptions{Watch: true, Timeout: p.timeout, ArgoRolloutsOptions: pluginPrintOptions(printed)}
	returned := statusOptions.WatchStatus(ctx.Done(), updates)
	require.NoError(t, ctx.Err(), "the watch of the status did not return by itself: it lasted until the test ended it")
	seen := pictures.Load()
	if p.afterWatch != nil {
		p.afterWatch(controller)
	}
	cancel()
	pluginEnded(t, runEnded, "the view controller")
	return returned, printed.String(), seen
}

// The watch of `status` on a Rollout as it goes from healthy to paused to
// aborted: it prints the status, with the message where there is one, once
// for as long as it stays the same, and returns at once for a Rollout that is
// Healthy or Degraded and at its timeout for one that is neither. What
// reaches it after it has returned prints nothing.
func TestPluginStatusWatchOfARollout(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const name = "status"
	w := pluginViewRollout(s, name)
	rollouts := s.RolloutsClient().ArgoprojV1alpha1().Rollouts(s.Namespace())
	touch := func(value string) {
		t.Helper()
		_, err := rollouts.Patch(s.Context, name, types.MergePatchType, []byte(fmt.Sprintf(`{"metadata":{"annotations":{"touched":%q}}}`, value)), metav1.PatchOptions{})
		require.NoError(t, err)
	}

	returned, printed, _ := pluginStatusWatch{}.run(s, name)
	assert.Equal(t, "Healthy", returned)
	assert.Equal(t, "Healthy\n", printed)

	// Paused at its step: neither Healthy nor Degraded, so the watch lasts until its timeout and
	// returns no status. `status` makes "Rollout status watch exceeded timeout" of that. The Rollout
	// changes while the watch lasts, in nothing that the watch prints: the line is printed once.
	w.UpdateSpec().WaitForRolloutStatus("Paused")
	pluginRolloutAtRest(w)
	returned, printed, pictures := pluginStatusWatch{timeout: 3 * time.Second, beforeWatch: func() { touch("while it was watched") }}.run(s, name)
	assert.Equal(t, "", returned)
	assert.Equal(t, "Paused - CanaryPauseStep\n", printed)
	assert.GreaterOrEqual(t, pictures, int32(2), "the watch was to get the Rollout a second time, after it had changed")

	// Aborted: Degraded, with the message that `status` returns as its error.
	w.AbortRollout().WaitForRolloutStatus("Degraded")
	pluginRolloutAtRest(w)
	const degraded = "Degraded - RolloutAborted: Rollout aborted update to revision 2\n"
	var after string
	returned, printed, _ = pluginStatusWatch{afterWatch: func(controller *viewcontroller.RolloutViewController) {
		// The Rollout changes after the watch has returned, and the view controller sees it.
		for _, value := range []string{"once", "twice", "three times"} {
			touch(value)
		}
		require.Eventually(t, func() bool {
			info, err := controller.GetRolloutInfo()
			return err == nil && info.ObjectMeta.Annotations["touched"] == "three times"
		}, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the view controller did not see the Rollout change")
		info, err := controller.GetRolloutInfo()
		require.NoError(t, err)
		after = info.Status + " - " + info.Message + "\n"
	}}.run(s, name)
	assert.Equal(t, "Degraded", returned)
	assert.Equal(t, degraded, printed, "what the watch printed, with what reached it after it had returned")
	assert.Equal(t, degraded, after, "the Rollout as the view controller has it in the end")
}

// The view of an Experiment: what `get experiment` prints for it and for the
// ReplicaSet and the AnalysisRun under it, the callback when the Experiment
// changes, and the "not found" of a name that is not there. The Experiment is
// one that no controller reconciles.
func TestPluginViewOfAnExperiment(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const name = "experiment"
	s.ApplyManifestsOfAnotherInstance(strings.Replace(pluginExperiment(name), "phase: Failed", "phase: Running", 1))
	ex, err := s.RolloutsClient().ArgoprojV1alpha1().Experiments(s.Namespace()).Get(s.Context, name, metav1.GetOptions{})
	require.NoError(t, err)
	owner := fmt.Sprintf(`
ownerReferences:
- apiVersion: argoproj.io/v1alpha1
  kind: Experiment
  name: %s
  uid: %s
  controller: true`, ex.Name, ex.UID)
	measured := metav1.NewTime(time.Now().Add(-time.Minute)).UTC().Format(time.RFC3339)
	run := strings.Replace(analysisRun(name+"-check", "metrics:"+webMetric("check", "http://127.0.0.1:1/nothing-asks", ""), fmt.Sprintf(`status:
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
      finishedAt: %[1]q`, measured)), "name: "+name+"-check\n", "name: "+name+"-check"+indentLines(owner, 2)+"\n", 1)
	s.ApplyManifestsOfAnotherInstance(run)
	s.ApplyManifests(pluginWorkload("ReplicaSet", name+"-baseline", name, owner, "", "\ncontainers:\n- name: main\n  image: nginx:1.19-alpine"))
	// The ReplicaSet controller has to have seen the ReplicaSet: until then it counts as progressing.
	s.Given().When().WaitFor("the ReplicaSet to be observed", func(*fixtures.When) bool {
		rs, err := s.KubeClient().AppsV1().ReplicaSets(s.Namespace()).Get(s.Context, name+"-baseline", metav1.GetOptions{})
		return err == nil && rs.Status.ObservedGeneration >= rs.Generation
	})

	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()
	controller := viewcontroller.NewExperimentViewController(s.Namespace(), name, s.KubeClient(), s.RolloutsClient())
	controller.Start(ctx)
	info, err := controller.GetExperimentInfo()
	require.NoError(t, err)
	printed := &pluginOutput{}
	(&get.GetOptions{NoColor: true, ArgoRolloutsOptions: pluginPrintOptions(printed)}).PrintExperiment(info)
	assert.Equal(t, []string{
		"Name: " + name,
		"Namespace: " + s.Namespace(),
		"Status: ◌ Running",
		"Message: a status that the test wrote",
		"",
		"NAME KIND STATUS AGE INFO",
		"Σ " + name + " Experiment ◌ Running <age>",
		"├──⧉ " + name + "-baseline ReplicaSet • ScaledDown <age>",
		"└──α " + name + "-check AnalysisRun ✔ Successful <age> ✔ 1",
	}, pluginPrinted(printed.String()))

	// The callback: once with the Experiment as it is, and again when it changes.
	infos := make(chan *rollout.ExperimentInfo, 100)
	controller.RegisterCallback(func(info *rollout.ExperimentInfo) {
		select {
		case infos <- info:
		case <-ctx.Done():
		}
	})
	runEnded := make(chan struct{})
	go func() {
		defer close(runEnded)
		defer s.ReportPanic()
		_ = controller.Run(ctx)
	}()
	next := func(what string) *rollout.ExperimentInfo {
		t.Helper()
		select {
		case info := <-infos:
			return info
		case <-time.After(fixtures.E2EWaitTimeout):
			t.Fatalf("no callback within %v: %s", fixtures.E2EWaitTimeout, what)
			return nil
		}
	}
	first := next("the Experiment as it is")
	assert.Equal(t, name+" is Running", first.ObjectMeta.Name+" is "+first.Status)
	_, err = s.RolloutsClient().ArgoprojV1alpha1().Experiments(s.Namespace()).Patch(s.Context, name, types.MergePatchType, []byte(`{"status":{"phase":"Successful"}}`), metav1.PatchOptions{})
	require.NoError(t, err)
	second := next("the Experiment after its phase changed")
	assert.Equal(t, name+" is Successful", second.ObjectMeta.Name+" is "+second.Status)

	// The end of the context ends Run, and the view controller still answers from what it has.
	cancel()
	pluginEnded(t, runEnded, "the view controller")
	info, err = controller.GetExperimentInfo()
	require.NoError(t, err)
	assert.Equal(t, name+" is Successful", info.ObjectMeta.Name+" is "+info.Status)

	// An Experiment that is not there: the error `get experiment` returns.
	ctx, cancel = context.WithCancel(s.Context)
	defer cancel()
	missing := viewcontroller.NewExperimentViewController(s.Namespace(), "does-not-exist", s.KubeClient(), s.RolloutsClient())
	missing.Start(ctx)
	_, err = missing.GetExperimentInfo()
	assert.EqualError(t, err, `experiment.argoproj.io "does-not-exist" not found`)
}

// pluginContainers describes the containers of a view of a Rollout.
func pluginContainers(info *rollout.RolloutInfo) string {
	list := func(containers []*rollout.ContainerInfo) string {
		var parts []string
		for _, c := range containers {
			parts = append(parts, c.Name+"="+c.Image)
		}
		return strings.Join(parts, " ")
	}
	return fmt.Sprintf("containers %s, init containers %s", list(info.Containers), list(info.InitContainers))
}

// pluginViewOfWorkloadRollout starts a view of a Rollout and asks it until it
// answers without an error, or until the tests' time to wait is over. It
// returns the last answer.
//
// What the code does. The view controller starts an informer for Deployments
// and does not wait for it, as it does for its other informers, so a view of
// a Rollout whose pod template is in a Deployment can be asked before it has
// the Deployment, and then says that the Deployment is not found. That is why
// the tests ask more than once.
func pluginViewOfWorkloadRollout(s *fixtures.Test, name string) (*rollout.RolloutInfo, error) {
	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()
	controller := viewcontroller.NewRolloutViewController(s.Namespace(), name, s.KubeClient(), s.RolloutsClient())
	controller.Start(ctx)
	var info *rollout.RolloutInfo
	var err error
	assert.Eventually(s.T(), func() bool {
		info, err = controller.GetRolloutInfo()
		return err == nil
	}, fixtures.E2EWaitTimeout, 100*time.Millisecond, "the view of %s never answered without an error", name)
	return info, err
}

// The view of a Rollout whose pod template is in a Deployment has the
// containers of the Deployment.
func TestPluginViewOfARolloutWithAWorkloadRef(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginWorkloadRollout("by-deployment", "apps/v1", "Deployment", "workload"))
	s.ApplyManifests(pluginWorkload("Deployment", "workload", "workload", "", "", pluginThreeContainers))

	info, err := pluginViewOfWorkloadRollout(s, "by-deployment")
	require.NoError(t, err)
	assert.Equal(t, "containers main=nginx:1.19-alpine sidecar=nginx:1.19-alpine, init containers init=busybox:1.36", pluginContainers(info))
	assert.Equal(t, "Canary", info.Strategy)
}

// The view of a Rollout whose pod template is in a ReplicaSet has the
// containers of the ReplicaSet.
func TestPluginViewOfARolloutWhoseWorkloadIsAReplicaSet(t *testing.T) {
	fixtures.KnownFailure(t, "get rollout and status cannot show a Rollout whose workloadRef is a ReplicaSet: the view controller looks for a Deployment of that name whatever kind the workloadRef has (test/migration-reports/fix-plans/plugin-view-of-a-workloadref-looks-for-a-deployment.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginWorkloadRollout("by-replicaset", "apps/v1", "ReplicaSet", "workload-rs"))
	s.ApplyManifests(pluginWorkload("ReplicaSet", "workload-rs", "workload-rs", "", "", pluginThreeContainers))

	info, err := pluginViewOfWorkloadRollout(s, "by-replicaset")
	require.NoError(t, err)
	assert.Equal(t, "containers main=nginx:1.19-alpine sidecar=nginx:1.19-alpine, init containers init=busybox:1.36", pluginContainers(info))
}
