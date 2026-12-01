package fixtures

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	log "github.com/sirupsen/logrus"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

const (
	// AnnotationKeyTestName holds the full test name on a test namespace. The
	// label of the same purpose is truncated to fit a label value.
	AnnotationKeyTestName = "e2e-test-name"

	namespacePrefix = "e2e-"
	// A namespace name is at most 63 characters. GenerateName appends 5, and
	// the prefix and a separator take 5 more.
	namespaceNameBudget = 50
)

// Test is the environment of one e2e test written as a plain test function.
// It owns a namespace that no other test uses, so tests can run in parallel.
// Create it with New.
type Test struct {
	Common

	IstioEnabled   bool
	SMIEnabled     bool
	AppMeshEnabled bool
	ApisixEnabled  bool
}

type testOptions struct {
	serialReason string
}

// Option configures New.
type Option func(*testOptions)

// Serial opts a test out of running in parallel with other tests. It needs a
// reason, because every serial test adds its full duration to the run.
func Serial(reason string) Option {
	return func(o *testOptions) {
		o.serialReason = reason
	}
}

// New sets up the environment for one test: it marks the test parallel, creates
// a namespace for it and registers the cleanup. A test should call it first.
//
// When the test fails, the rollouts and experiments in its namespace are
// printed before the namespace is deleted. Set E2E_DEBUG=true to keep the
// namespace.
func New(t *testing.T, opts ...Option) *Test {
	t.Helper()
	var o testOptions
	for _, opt := range opts {
		opt(&o)
	}
	if o.serialReason == "" {
		t.Parallel()
	}

	sh, err := getShared()
	if err != nil {
		t.Fatalf("e2e setup: %v", err)
	}

	logger := log.New()
	logger.SetOutput(t.Output())
	logger.SetLevel(testLogLevel)
	logger.SetFormatter(log.StandardLogger().Formatter)

	e := &Test{
		Common: Common{
			Context:        t.Context(),
			t:              t,
			out:            t.Output(),
			kubernetesHost: sh.kubernetesHost,
			kubeClient:     sh.kubeClient,
			dynamicClient:  sh.dynamicClient,
			rolloutClient:  sh.rolloutClient,
			smiClient:      sh.smiClient,
		},
		IstioEnabled:   sh.istioEnabled,
		SMIEnabled:     sh.smiEnabled,
		AppMeshEnabled: sh.appMeshEnabled,
		ApisixEnabled:  sh.apisixEnabled,
	}
	e.namespace = createTestNamespace(t, sh)
	e.log = log.NewEntry(logger).WithField("namespace", e.namespace)
	if o.serialReason != "" {
		e.log.Infof("Running serially: %s", o.serialReason)
	}

	// Cleanups run last-registered first: the failure dump, then the deletion.
	t.Cleanup(e.deleteNamespace)
	t.Cleanup(e.dumpOnFailure)
	return e
}

// T returns the test this environment belongs to.
func (e *Test) T() *testing.T {
	return e.t
}

// Namespace returns the namespace owned by this test.
func (e *Test) Namespace() string {
	return e.namespace
}

// Given starts a scenario. Every call starts from a fresh copy of the state,
// so one test can set up more than one rollout.
func (e *Test) Given() *Given {
	c := e.Common
	return &Given{
		Common: &c,
	}
}

func createTestNamespace(t *testing.T, sh *sharedEnv) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), E2EWaitTimeout)
	defer cancel()

	ns, err := sh.kubeClient.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: namespacePrefix + dnsLabel(t.Name(), namespaceNameBudget) + "-",
			Labels:       map[string]string{E2ELabelKeyTestName: labelValue(t.Name())},
			Annotations:  map[string]string{AnnotationKeyTestName: t.Name()},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("e2e setup: creating namespace: %v", err)
	}
	if inProcess != nil {
		inProcess.watchNamespace(ns.Name)
	}

	// Pods are rejected until the namespace has its default ServiceAccount.
	err = wait.PollUntilContextCancel(ctx, 100*time.Millisecond, true, func(ctx context.Context) (bool, error) {
		_, err := sh.kubeClient.CoreV1().ServiceAccounts(ns.Name).Get(ctx, "default", metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return false, nil
		}
		return err == nil, err
	})
	if err != nil {
		t.Fatalf("e2e setup: waiting for the default ServiceAccount in %s: %v", ns.Name, err)
	}
	return ns.Name
}

// dumpOnFailure prints the rollouts and experiments of a failed test. It
// writes to the test's own output, so the dump stays with the test that
// failed when tests run in parallel.
func (e *Test) dumpOnFailure() {
	// Taken whether the test failed or not, so that nothing is kept.
	var controllerLog []string
	var controllerWrites []APICall
	if inProcess != nil {
		var panics int
		controllerLog, controllerWrites, panics = inProcess.releaseNamespace(e.namespace)
		if panics > 0 {
			// The controller recovers from a panic in a reconcile and tries
			// again, so the test may well have passed. It is a failure of the
			// code under test all the same, and this test is the one that
			// knows what led to it.
			e.t.Errorf("the controller recovered from a panic %d time(s) while reconciling an object in %s; the stack is in the controller log below", panics, e.namespace)
		}
	}
	if !e.t.Failed() {
		return
	}

	// The test's own context is cancelled by the time cleanups run.
	ctx, cancel := context.WithTimeout(context.Background(), E2EWaitTimeout)
	defer cancel()
	c := e.Common
	c.Context = ctx

	out := c.out
	fmt.Fprintf(out, "\n=== FAILED %s (namespace %s)\n", e.t.Name(), e.namespace)
	roList, err := c.rolloutClient.ArgoprojV1alpha1().Rollouts(c.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		fmt.Fprintf(out, "could not list rollouts: %v\n", err)
	} else {
		for _, ro := range roList.Items {
			c.PrintRollout(ro.Name)
			c.PrintRolloutYAML(&ro)
			c.PrintRolloutEvents(&ro)
		}
	}
	exList, err := c.rolloutClient.ArgoprojV1alpha1().Experiments(c.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		fmt.Fprintf(out, "could not list experiments: %v\n", err)
	} else {
		for _, ex := range exList.Items {
			c.PrintExperiment(ex.Name)
			c.PrintExperimentYAML(&ex)
			c.PrintExperimentEvents(&ex)
		}
	}
	c.printStandaloneAnalysisRuns(ctx)
	if inProcess != nil {
		fmt.Fprintf(out, "\nController writes in %s: %s\n", e.namespace, summarizeWrites(controllerWrites))
		fmt.Fprintf(out, "\nController log for %s: the last %d lines at info level and above (all of it is in %s)\n",
			e.namespace, len(controllerLog), inProcess.logPath)
		for _, line := range controllerLog {
			fmt.Fprintln(out, line)
		}
	}
	fmt.Fprintf(out, "=== END %s\n\n", e.t.Name())
}

// DeleteResources deletes every object the test has applied so far and waits
// until they are gone. A test that applies several sets of manifests one
// after another calls it between them. With E2E_DEBUG=true it does nothing,
// like the namespace deletion at the end of the test.
func (e *Test) DeleteResources() {
	if os.Getenv(EnvVarE2EDebug) == "true" {
		e.log.Info("skipping resource cleanup")
		return
	}
	// The label value applyObject gives the objects of a top-level test.
	// Matching it, and not just the label, keeps this off the cluster-scoped
	// objects of tests that run at the same time.
	req, err := labels.NewRequirement(E2ELabelKeyTestName, selection.Equals, []string{e.t.Name()})
	e.CheckError(err)
	e.deleteResources(req, metav1.DeletePropagationBackground)
}

// deleteNamespace removes everything the test created. It does not wait for
// the deletion to finish.
func (e *Test) deleteNamespace() {
	if os.Getenv(EnvVarE2EDebug) == "true" {
		e.log.Infof("E2E_DEBUG is set: keeping namespace %s", e.namespace)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), E2EWaitTimeout)
	defer cancel()

	// Delete the rollouts and experiments first so the controller stops
	// creating objects in a namespace that is going away.
	background := metav1.DeletePropagationBackground
	deleteOpts := metav1.DeleteOptions{PropagationPolicy: &background}
	if err := e.rolloutClient.ArgoprojV1alpha1().Rollouts(e.namespace).DeleteCollection(ctx, deleteOpts, metav1.ListOptions{}); err != nil {
		e.log.Warnf("could not delete rollouts in %s: %v", e.namespace, err)
	}
	if err := e.rolloutClient.ArgoprojV1alpha1().Experiments(e.namespace).DeleteCollection(ctx, deleteOpts, metav1.ListOptions{}); err != nil {
		e.log.Warnf("could not delete experiments in %s: %v", e.namespace, err)
	}
	if err := e.kubeClient.CoreV1().Namespaces().Delete(ctx, e.namespace, deleteOpts); err != nil && !k8serrors.IsNotFound(err) {
		e.t.Errorf("could not delete namespace %s: %v", e.namespace, err)
	}
}

// SweepTestNamespaces deletes the namespaces earlier runs left behind, for
// example after a crash or with E2E_DEBUG=true, and the ClusterAnalysisTemplates
// their tests applied. It does not wait for the deletions to finish. Call it
// once before the tests start.
//
// It cannot tell a leftover namespace from one that another test process is
// using right now, so do not run two test processes against one cluster at
// the same time.
func SweepTestNamespaces(ctx context.Context) error {
	sh, err := getShared()
	if err != nil {
		return err
	}
	list, err := sh.kubeClient.CoreV1().Namespaces().List(ctx, metav1.ListOptions{LabelSelector: E2ELabelKeyTestName})
	if err != nil {
		return err
	}
	background := metav1.DeletePropagationBackground
	stale := map[string]bool{}
	for _, ns := range list.Items {
		if strings.HasPrefix(ns.Name, namespacePrefix) {
			stale[ns.Name] = true
		}
	}
	// A test that gives an Experiment a finalizer takes it off again when it
	// ends. If the test process died first, the finalizer is still there and
	// the namespace cannot finish deleting, whether its deletion has started
	// or not. The same for AnalysisRuns, ReplicaSets and Rollouts.
	if err := releaseHeldObjects(ctx, sh, stale); err != nil {
		return err
	}
	for _, ns := range list.Items {
		if !stale[ns.Name] || ns.DeletionTimestamp != nil {
			continue
		}
		err := sh.kubeClient.CoreV1().Namespaces().Delete(ctx, ns.Name, metav1.DeleteOptions{PropagationPolicy: &background})
		if err != nil && !k8serrors.IsNotFound(err) {
			return err
		}
	}

	// What tests leave outside their namespaces: ClusterAnalysisTemplates.
	// Every object a test applies carries the test-name label.
	err = sh.dynamicClient.Resource(rov1.ClusterAnalysisTemplateGVR).DeleteCollection(ctx,
		metav1.DeleteOptions{PropagationPolicy: &background}, metav1.ListOptions{LabelSelector: E2ELabelKeyTestName})
	if err != nil && !k8serrors.IsNotFound(err) {
		return err
	}
	// And the Secrets they put in the namespace the controller reads shared
	// Secrets from. That namespace is not there on a cluster that was set up
	// without it.
	err = sh.kubeClient.CoreV1().Secrets(SharedSecretNamespace).DeleteCollection(ctx,
		metav1.DeleteOptions{}, metav1.ListOptions{LabelSelector: E2ELabelKeyTestName})
	if err != nil && !k8serrors.IsNotFound(err) {
		return err
	}
	return nil
}

// releaseHeldObjects removes the finalizers of the Experiments, AnalysisRuns,
// ReplicaSets, Rollouts and RolloutPlugins in the given namespaces. It lists each kind once,
// in all namespaces. A list per namespace is a thousand calls when a run of
// the whole suite has just ended and its namespaces are still being deleted,
// which is when a rerun of a failed test starts: that took longer than the
// sweep has, and the rerun ended before it ran a test.
func releaseHeldObjects(ctx context.Context, sh *sharedEnv, namespaces map[string]bool) error {
	if len(namespaces) == 0 {
		return nil
	}
	release := []byte(`{"metadata":{"finalizers":null}}`)
	held := func(meta metav1.ObjectMeta) bool {
		return namespaces[meta.Namespace] && len(meta.Finalizers) > 0
	}
	gone := func(err error) error {
		if err == nil || k8serrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	argo := sh.rolloutClient.ArgoprojV1alpha1()

	experiments, err := argo.Experiments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if gone(err) != nil {
		return err
	}
	if err == nil {
		for _, ex := range experiments.Items {
			if held(ex.ObjectMeta) {
				_, err := argo.Experiments(ex.Namespace).Patch(ctx, ex.Name, types.MergePatchType, release, metav1.PatchOptions{})
				if gone(err) != nil {
					return err
				}
			}
		}
	}
	runs, err := argo.AnalysisRuns(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if gone(err) != nil {
		return err
	}
	if err == nil {
		for _, run := range runs.Items {
			if held(run.ObjectMeta) {
				_, err := argo.AnalysisRuns(run.Namespace).Patch(ctx, run.Name, types.MergePatchType, release, metav1.PatchOptions{})
				if gone(err) != nil {
					return err
				}
			}
		}
	}
	rollouts, err := argo.Rollouts(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if gone(err) != nil {
		return err
	}
	if err == nil {
		for _, ro := range rollouts.Items {
			if held(ro.ObjectMeta) {
				_, err := argo.Rollouts(ro.Namespace).Patch(ctx, ro.Name, types.MergePatchType, release, metav1.PatchOptions{})
				if gone(err) != nil {
					return err
				}
			}
		}
	}
	// A deleted RolloutPlugin keeps the controller's finalizer until its plugin has cleaned up,
	// which no controller does once the test process is gone. Not served on a cluster without
	// the RolloutPlugin CRD.
	plugins, err := argo.RolloutPlugins(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if gone(err) != nil {
		return err
	}
	if err == nil {
		for _, rp := range plugins.Items {
			if held(rp.ObjectMeta) {
				_, err := argo.RolloutPlugins(rp.Namespace).Patch(ctx, rp.Name, types.MergePatchType, release, metav1.PatchOptions{})
				if gone(err) != nil {
					return err
				}
			}
		}
	}
	replicaSets, err := sh.kubeClient.AppsV1().ReplicaSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for _, rs := range replicaSets.Items {
		if held(rs.ObjectMeta) {
			_, err := sh.kubeClient.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, types.MergePatchType, release, metav1.PatchOptions{})
			if gone(err) != nil {
				return err
			}
		}
	}
	return nil
}

// dnsLabel turns a test name into a lowercase DNS label fragment of at most
// max characters: "TestCanary/With Pause" becomes "canary-with-pause".
func dnsLabel(name string, max int) string {
	name = strings.TrimPrefix(name, "Test")
	var sb strings.Builder
	dash := true // suppress a leading dash
	for _, r := range strings.ToLower(name) {
		if r < unicode.MaxASCII && (unicode.IsLower(r) || unicode.IsDigit(r)) {
			sb.WriteRune(r)
			dash = false
		} else if !dash {
			sb.WriteByte('-')
			dash = true
		}
	}
	out := sb.String()
	if len(out) > max {
		out = out[:max]
	}
	out = strings.Trim(out, "-")
	if out == "" {
		out = "test"
	}
	return out
}

// labelValue makes a test name usable as a label value: at most 63 characters
// of letters, digits, '-', '_' and '.', starting and ending with a letter or digit.
func labelValue(name string) string {
	var sb strings.Builder
	for _, r := range name {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)), r == '-', r == '_', r == '.':
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	out := sb.String()
	if len(out) > 63 {
		out = out[:63]
	}
	return strings.Trim(out, "-_.")
}

// RequireInProcessController skips the test unless the controller runs inside
// the test binary, which is the default. A test that injects faults into the
// controller's API calls, or looks at what it writes, cannot run against a
// controller that is a process of its own (E2E_CONTROLLER=external). Call it
// before New, so that a test that is skipped does not create a namespace
// first.
func RequireInProcessController(t *testing.T) {
	t.Helper()
	if inProcess == nil {
		t.Skipf("needs the controller inside the test binary, and %s=%s", EnvVarE2EController, os.Getenv(EnvVarE2EController))
	}
}

// FailControllerCalls makes calls of the controller to the API server fail
// instead of reaching it, for objects in this test's namespace only. The
// fault ends with the test, or earlier with Remove. Assert on Hits of the
// result: a fault that was never hit has tested nothing.
func (e *Test) FailControllerCalls(fault Fault) *InjectedFault {
	e.t.Helper()
	RequireInProcessController(e.t)
	if err := fault.validate(); err != nil {
		e.t.Fatal(err)
	}
	e.log.Infof("Injecting fault: the controller's %s of %s fails with %d", fault.Verb, fault.Resource, fault.Status)
	return inProcess.calls.inject(e.namespace, fault)
}

// ControllerWrites returns the writes the controller has made, or tried to
// make, to the API server in this test's namespace since the test began. A
// write is in the list once its answer has come back to the controller; what
// it did to the object can be seen on the cluster a moment before that.
func (e *Test) ControllerWrites() []APICall {
	e.t.Helper()
	RequireInProcessController(e.t)
	return inProcess.calls.writesIn(e.namespace)
}

// ControllerLog returns what the controller has logged, at info level and
// above, about objects in this test's namespace since the test began: at
// most the last 200 lines. It is how a test shows that the controller did
// look at an object before it asserts that the controller wrote nothing.
//
// It needs the controller inside the test binary and skips the test without.
func (e *Test) ControllerLog() []string {
	e.t.Helper()
	RequireInProcessController(e.t)
	return inProcess.hook.lines(e.namespace)
}

// ExpectNoControllerSyncErrors fails the test when the controller has logged
// a sync that ended in an error for an object in this test's namespace, among
// the last 200 lines it logged about the namespace. A test that asserts that
// the controller left an object as it was calls it: a sync that fails and is
// tried again for ever leaves the object as it was, too.
//
// With the controller outside the test binary there is no log to read, and
// this checks nothing.
func (e *Test) ExpectNoControllerSyncErrors() {
	e.t.Helper()
	e.expectNoControllerSyncErrors(false)
}

// ExpectNoControllerSyncErrorsButConflicts is ExpectNoControllerSyncErrors
// without the syncs that ended because the API server refused a write as a
// conflict. That happens to a sync that starts before the controller's cache
// has the result of the sync before it: it sends the same change again, from
// an object that is behind, is refused, and is tried again. It is how a
// controller finds out that it was behind, and it happens now and then to
// any Rollout that is updated. A test for which one such sync is the defect
// calls ExpectNoControllerSyncErrors.
func (e *Test) ExpectNoControllerSyncErrorsButConflicts() {
	e.t.Helper()
	e.expectNoControllerSyncErrors(true)
}

// conflictMessage is in the message of every error the API server answers
// an update from a stale object with.
const conflictMessage = "the object has been modified; please apply your changes to the latest version and try again"

func (e *Test) expectNoControllerSyncErrors(butConflicts bool) {
	e.t.Helper()
	if inProcess == nil {
		return
	}
	for _, line := range inProcess.hook.lines(e.namespace) {
		// "syncHandler error" ends a sync of the controllers of Rollouts, Experiments,
		// AnalysisRuns, Services and Ingresses; reconcilerErrorMessage a reconcile of the
		// RolloutPlugin controller (controller_runtime_log.go).
		if !strings.Contains(line, "syncHandler error") && !strings.Contains(line, reconcilerErrorMessage) {
			continue
		}
		if butConflicts && strings.Contains(line, conflictMessage) {
			continue
		}
		e.t.Errorf("a sync of the controller ended in an error: %s", line)
	}
}

// summarizeWrites says how many writes there were, and of which kind, most
// frequent first.
func summarizeWrites(writes []APICall) string {
	if len(writes) == 0 {
		return "none"
	}
	counts := map[string]int{}
	for _, w := range writes {
		kind := w.Verb + " " + w.Resource
		if w.Subresource != "" {
			kind += "/" + w.Subresource
		}
		counts[kind]++
	}
	kinds := make([]string, 0, len(counts))
	for kind := range counts {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool {
		if counts[kinds[i]] != counts[kinds[j]] {
			return counts[kinds[i]] > counts[kinds[j]]
		}
		return kinds[i] < kinds[j]
	})
	parts := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		parts = append(parts, fmt.Sprintf("%s x%d", kind, counts[kind]))
	}
	return fmt.Sprintf("%d (%s)", len(writes), strings.Join(parts, ", "))
}
