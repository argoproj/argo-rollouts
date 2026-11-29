package fixtures

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// Helpers for tests of Experiments that are not part of a Rollout.

// WaitForExperiment waits until the Experiment is in the state the condition
// describes. It looks at the Experiment as it is, four times a second, so it
// also returns when the state was reached before the call; the older
// WaitForExperimentCondition only sees changes that come after it.
func (w *When) WaitForExperiment(name string, what string, condition func(ex *rov1.Experiment) bool) *When {
	w.t.Helper()
	return w.WaitFor(fmt.Sprintf("Experiment %s: %s", name, what), func(w *When) bool {
		return condition(w.GetExperimentByName(name))
	})
}

// PatchExperiment changes the Experiment with a JSON merge patch.
func (w *When) PatchExperiment(name string, patch string) *When {
	w.t.Helper()
	w.log.Infof("Patching Experiment %s: %s", name, patch)
	_, err := w.rolloutClient.ArgoprojV1alpha1().Experiments(w.namespace).Patch(w.Context, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	w.CheckError(err)
	return w
}

// ExpectExperiment checks the Experiment of that name.
func (t *Then) ExpectExperiment(name string, expectation string, expectFunc ExperimentExpectation) *Then {
	t.t.Helper()
	ex := t.GetExperimentByName(name)
	if !t.guardBool(func() bool { return expectFunc(ex) }) {
		t.log.Errorf("Experiment %s expectation '%s' failed", name, expectation)
		t.t.FailNow()
	}
	t.log.Infof("Experiment %s expectation '%s' met", name, expectation)
	return t
}

// GetExperimentAnalysisRuns returns the AnalysisRuns the Experiment controls.
// There may be none.
func (c *Common) GetExperimentAnalysisRuns(exp *rov1.Experiment) []rov1.AnalysisRun {
	c.t.Helper()
	aruns, err := c.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(c.namespace).List(c.Context, metav1.ListOptions{})
	c.CheckError(err)
	var owned []rov1.AnalysisRun
	for _, ar := range aruns.Items {
		if ref := metav1.GetControllerOf(&ar); ref != nil && ref.UID == exp.UID {
			owned = append(owned, ar)
		}
	}
	return owned
}

// GetExperimentReplicaSets returns the ReplicaSets the Experiment controls.
// There may be none.
func (c *Common) GetExperimentReplicaSets(exp *rov1.Experiment) []appsv1.ReplicaSet {
	c.t.Helper()
	replicasets, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).List(c.Context, metav1.ListOptions{})
	c.CheckError(err)
	var owned []appsv1.ReplicaSet
	for _, rs := range replicasets.Items {
		if ref := metav1.GetControllerOf(&rs); ref != nil && ref.UID == exp.UID {
			owned = append(owned, rs)
		}
	}
	return owned
}

// ClusterScopedName returns a name for an object that is not in a namespace,
// such as a ClusterAnalysisTemplate, that no other test uses: the base with
// the name of the test's namespace after it. Tests run in parallel against
// one cluster, so a fixed name would be shared.
func (c *Common) ClusterScopedName(base string) string {
	return base + "-" + c.namespace
}

// deleteClusterScopedOnCleanup deletes a ClusterAnalysisTemplate the test
// applied when the test ends. Deleting the test's namespace does not reach it.
func (c *Common) deleteClusterScopedOnCleanup(name string) {
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := c.dynamicClient.Resource(rov1.ClusterAnalysisTemplateGVR).Delete(ctx, name, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not delete ClusterAnalysisTemplate %s: %v", name, err)
		}
	})
}

// DeleteExperiment deletes the Experiment and does not wait for it to be gone.
// An Experiment with a finalizer stays, marked for deletion.
func (w *When) DeleteExperiment(name string) *When {
	w.t.Helper()
	w.log.Infof("Deleting Experiment %s", name)
	err := w.rolloutClient.ArgoprojV1alpha1().Experiments(w.namespace).Delete(w.Context, name, metav1.DeleteOptions{})
	w.CheckError(err)
	return w
}

// ReleaseExperimentOnCleanup removes the finalizers of the Experiment when
// the test ends. A test that gives an Experiment a finalizer, to keep it
// around while it is marked for deletion, calls this before it creates the
// Experiment: with a finalizer left on it, the test's namespace would never
// finish deleting.
func (c *Common) ReleaseExperimentOnCleanup(name string) {
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			// The namespace is kept, and with it the Experiment as it is. The
			// next run takes the finalizer off before it deletes the namespace.
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if c.t.Failed() {
			// This runs before the test's namespace is printed, and an
			// Experiment that is marked for deletion is gone once its
			// finalizer is.
			if ex, err := c.rolloutClient.ArgoprojV1alpha1().Experiments(c.namespace).Get(ctx, name, metav1.GetOptions{}); err == nil {
				fmt.Fprintf(c.printOut(logrus.StandardLogger().Out), "\nExperiment %s before its finalizers are removed:\n", name)
				c.PrintExperimentYAML(ex)
			}
		}
		_, err := c.rolloutClient.ArgoprojV1alpha1().Experiments(c.namespace).Patch(ctx, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not remove the finalizers of Experiment %s: %v", name, err)
		}
	})
}

// ReleaseReplicaSetOnCleanup removes the finalizers of the ReplicaSet when
// the test ends, for the reason given at ReleaseExperimentOnCleanup. A test
// that gives a ReplicaSet a finalizer calls this before it creates the
// ReplicaSet.
func (c *Common) ReleaseReplicaSetOnCleanup(name string) {
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).Patch(ctx, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not remove the finalizers of ReplicaSet %s: %v", name, err)
		}
	})
}

// ReleaseReplicaSet deletes the ReplicaSet and removes its finalizers, so
// that it is gone. It does not wait for that.
func (w *When) ReleaseReplicaSet(name string) *When {
	w.t.Helper()
	w.log.Infof("Deleting ReplicaSet %s and removing its finalizers", name)
	replicaSets := w.kubeClient.AppsV1().ReplicaSets(w.namespace)
	if err := replicaSets.Delete(w.Context, name, metav1.DeleteOptions{}); err != nil && !k8serrors.IsNotFound(err) {
		w.CheckError(err)
	}
	_, err := replicaSets.Patch(w.Context, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		w.CheckError(err)
	}
	return w
}

// GetExperimentServices returns the Services the Experiment controls. There
// may be none.
func (c *Common) GetExperimentServices(exp *rov1.Experiment) []corev1.Service {
	c.t.Helper()
	services, err := c.kubeClient.CoreV1().Services(c.namespace).List(c.Context, metav1.ListOptions{})
	c.CheckError(err)
	var owned []corev1.Service
	for _, svc := range services.Items {
		if ref := metav1.GetControllerOf(&svc); ref != nil && ref.UID == exp.UID {
			owned = append(owned, svc)
		}
	}
	return owned
}
