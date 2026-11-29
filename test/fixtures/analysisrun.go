package fixtures

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/sirupsen/logrus"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/yaml"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// Helpers for tests of AnalysisRuns that no Rollout and no Experiment made.

// FindAnalysisRun returns the AnalysisRun of that name, or nil when there is
// none.
func (c *Common) FindAnalysisRun(name string) *rov1.AnalysisRun {
	c.t.Helper()
	run, err := c.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return run
}

// GetAnalysisRunByName returns the AnalysisRun of that name and fails the
// test when there is none.
func (c *Common) GetAnalysisRunByName(name string) *rov1.AnalysisRun {
	c.t.Helper()
	run, err := c.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	c.CheckError(err)
	return run
}

// WaitForAnalysisRun waits until the AnalysisRun is in the state the
// condition describes. It looks at the run as it is, four times a second, so
// it also returns when the state was reached before the call; the older
// WaitForAnalysisRunCondition only sees changes that come after it. A run
// that does not exist fails the test.
func (w *When) WaitForAnalysisRun(name string, what string, condition func(run *rov1.AnalysisRun) bool) *When {
	w.t.Helper()
	return w.WaitFor(fmt.Sprintf("AnalysisRun %s: %s", name, what), func(w *When) bool {
		return condition(w.GetAnalysisRunByName(name))
	})
}

// WaitForAnalysisRunGone waits until there is no AnalysisRun of that name.
func (w *When) WaitForAnalysisRunGone(name string) *When {
	w.t.Helper()
	return w.WaitFor(fmt.Sprintf("AnalysisRun %s to be gone", name), func(w *When) bool {
		return w.FindAnalysisRun(name) == nil
	})
}

// PatchAnalysisRun changes the AnalysisRun with a JSON merge patch.
func (w *When) PatchAnalysisRun(name string, patch string) *When {
	w.t.Helper()
	w.log.Infof("Patching AnalysisRun %s: %s", name, patch)
	_, err := w.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(w.namespace).Patch(w.Context, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	w.CheckError(err)
	return w
}

// DeleteAnalysisRun deletes the AnalysisRun and does not wait for it to be
// gone. A run with a finalizer stays, marked for deletion.
func (w *When) DeleteAnalysisRun(name string) *When {
	w.t.Helper()
	w.log.Infof("Deleting AnalysisRun %s", name)
	err := w.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(w.namespace).Delete(w.Context, name, metav1.DeleteOptions{})
	w.CheckError(err)
	return w
}

// ReleaseAnalysisRunOnCleanup removes the finalizers of the AnalysisRun when
// the test ends. A test that gives a run a finalizer, to keep it around while
// it is marked for deletion, calls this before it creates the run: with a
// finalizer left on it, the test's namespace would never finish deleting.
func (c *Common) ReleaseAnalysisRunOnCleanup(name string) {
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			// The namespace is kept, and with it the run as it is. The next
			// test process takes the finalizer off before it deletes the
			// namespace.
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if c.t.Failed() {
			// This runs before the test's namespace is printed, and a run
			// that is marked for deletion is gone once its finalizer is.
			fmt.Fprintf(c.printOut(logrus.StandardLogger().Out), "\nAnalysisRun %s before its finalizers are removed:\n", name)
			c.printStandaloneAnalysisRuns(ctx)
		}
		_, err := c.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(c.namespace).Patch(ctx, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not remove the finalizers of AnalysisRun %s: %v", name, err)
		}
	})
}

// releaseAnalysisRuns removes the finalizers of the AnalysisRuns in a
// namespace.
func releaseAnalysisRuns(ctx context.Context, sh *sharedEnv, namespace string) error {
	runs, err := sh.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	for _, run := range runs.Items {
		if len(run.Finalizers) == 0 {
			continue
		}
		_, err := sh.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(namespace).Patch(ctx, run.Name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// FindJob returns the Job of that name, or nil when there is none.
func (c *Common) FindJob(name string) *batchv1.Job {
	c.t.Helper()
	job, err := c.kubeClient.BatchV1().Jobs(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return job
}

// AnalysisRunEvents returns the events that are about the AnalysisRun. The
// controller writes events after the fact, so wait for the ones a test
// expects.
func (c *Common) AnalysisRunEvents(run *rov1.AnalysisRun) []corev1.Event {
	c.t.Helper()
	opts := metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("involvedObject.uid=%s", run.UID)).String()}
	events, err := c.kubeClient.CoreV1().Events(c.namespace).List(c.Context, opts)
	c.CheckError(err)
	return events.Items
}

// AnalysisRunEventReasons returns the reasons of the events that are about
// the AnalysisRun, sorted. An event that happened more than once is there
// once.
func (c *Common) AnalysisRunEventReasons(run *rov1.AnalysisRun) []string {
	c.t.Helper()
	seen := map[string]bool{}
	var reasons []string
	for _, event := range c.AnalysisRunEvents(run) {
		if !seen[event.Reason] {
			seen[event.Reason] = true
			reasons = append(reasons, event.Reason)
		}
	}
	sort.Strings(reasons)
	return reasons
}

// SharedSecretNamespace is the namespace the controller of the e2e tests
// reads shared Secrets of AnalysisRuns from: what it is started with as
// --analysis-shared-secret-namespace.
const SharedSecretNamespace = "argo-rollouts"

// CreateSharedSecret creates a Secret in the namespace that the controller
// reads shared Secrets from, and deletes it when the test ends. The name it
// returns is the base with the test's namespace after it, as that namespace
// is shared by all tests. labels are the labels of the Secret besides the one
// that marks it as a test's.
func (c *Common) CreateSharedSecret(base string, labels map[string]string, data map[string]string) string {
	c.t.Helper()
	name := c.ClusterScopedName(base)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: SharedSecretNamespace,
			Labels:    map[string]string{E2ELabelKeyTestName: c.namespace},
		},
		StringData: data,
	}
	for k, v := range labels {
		secret.Labels[k] = v
	}
	_, err := c.kubeClient.CoreV1().Secrets(SharedSecretNamespace).Create(c.Context, secret, metav1.CreateOptions{})
	c.CheckError(err)
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := c.kubeClient.CoreV1().Secrets(SharedSecretNamespace).Delete(ctx, name, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not delete Secret %s/%s: %v", SharedSecretNamespace, name, err)
		}
	})
	return name
}

// printStandaloneAnalysisRuns prints the AnalysisRuns of the namespace that
// nothing owns, with their events: what a test of the analysis controller on
// its own made. The runs of a Rollout or an Experiment are printed with it.
func (c *Common) printStandaloneAnalysisRuns(ctx context.Context) {
	out := c.printOut(logrus.StandardLogger().Out)
	runs, err := c.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(c.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		fmt.Fprintf(out, "could not list analysisruns: %v\n", err)
		return
	}
	for _, run := range runs.Items {
		if metav1.GetControllerOf(&run) != nil {
			continue
		}
		run := run.DeepCopy()
		// declutter the output
		delete(run.Annotations, "kubectl.kubernetes.io/last-applied-configuration")
		run.ManagedFields = nil
		yamlBytes, err := yaml.Marshal(run)
		if err != nil {
			fmt.Fprintf(out, "could not print AnalysisRun %s: %v\n", run.Name, err)
			continue
		}
		fmt.Fprintf(out, "\n---\n%s\n", string(yamlBytes))
		c.PrintObjectEvents(metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("involvedObject.uid=%s", run.UID)).String()})
	}
}
