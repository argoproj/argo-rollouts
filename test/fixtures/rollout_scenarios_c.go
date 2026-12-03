package fixtures

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Helpers for the tests of the rollout controller in
// test/e2e/rollout_controller_test.go.

// ReleaseRolloutOnCleanup removes the finalizers of the Rollout when the test
// ends. A test that gives a Rollout a finalizer, to keep it around while it
// is marked for deletion, calls this before it creates the Rollout: with a
// finalizer left on it, the test's namespace would never finish deleting.
func (c *Common) ReleaseRolloutOnCleanup(name string) {
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			// The namespace is kept, and with it the Rollout as it is.
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if c.t.Failed() {
			// This runs before the test's namespace is printed, and a Rollout
			// that is marked for deletion is gone once its finalizer is.
			if ro, err := c.rolloutClient.ArgoprojV1alpha1().Rollouts(c.namespace).Get(ctx, name, metav1.GetOptions{}); err == nil {
				fmt.Fprintf(c.printOut(logrus.StandardLogger().Out), "\nRollout %s before its finalizers are removed:\n", name)
				c.PrintRolloutYAML(ro)
			}
		}
		_, err := c.rolloutClient.ArgoprojV1alpha1().Rollouts(c.namespace).Patch(ctx, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not remove the finalizers of Rollout %s: %v", name, err)
		}
	})
}

// PokeRollout writes a label on the test's Rollout that says nothing to the
// controller except that the Rollout changed, which makes the controller
// reconcile it. It is a label and not an annotation because the controller
// copies the annotations of a Rollout to its new ReplicaSet, which would be a
// write of its own. It returns the resource version the Rollout has after
// the write: a Rollout that still has it later was not written to by anyone
// since.
func (c *Common) PokeRollout() string {
	c.t.Helper()
	patch := fmt.Sprintf(`{"metadata":{"labels":{"e2e.argoproj.io/poke":"%d"}}}`, time.Now().UnixNano())
	ro, err := c.rolloutClient.ArgoprojV1alpha1().Rollouts(c.namespace).Patch(c.Context, c.rollout.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	c.CheckError(err)
	c.log.Infof("Poked rollout %s", ro.Name)
	return ro.ResourceVersion
}

// NamespaceReplicaSets returns every ReplicaSet in the test's namespace,
// whoever it belongs to, ordered by name.
func (c *Common) NamespaceReplicaSets() []appsv1.ReplicaSet {
	c.t.Helper()
	list, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).List(c.Context, metav1.ListOptions{})
	c.CheckError(err)
	sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].Name < list.Items[j].Name })
	return list.Items
}

// ReplicaSetNamed returns the ReplicaSet of that name in the test's
// namespace, or nil when there is none.
func (c *Common) ReplicaSetNamed(name string) *appsv1.ReplicaSet {
	c.t.Helper()
	rs, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return rs
}

// RolloutPods returns the pods that the selector of the test's Rollout
// matches and that are not being deleted, ordered by name.
func (c *Common) RolloutPods() []corev1.Pod {
	c.t.Helper()
	selector, err := metav1.LabelSelectorAsSelector(c.Rollout().Spec.Selector)
	c.CheckError(err)
	list, err := c.kubeClient.CoreV1().Pods(c.namespace).List(c.Context, metav1.ListOptions{LabelSelector: selector.String()})
	c.CheckError(err)
	var pods []corev1.Pod
	for _, pod := range list.Items {
		if pod.DeletionTimestamp == nil {
			pods = append(pods, pod)
		}
	}
	sort.Slice(pods, func(i, j int) bool { return pods[i].Name < pods[j].Name })
	return pods
}

// PodNamed returns the pod of that name in the test's namespace, or nil when
// there is none.
func (c *Common) PodNamed(name string) *corev1.Pod {
	c.t.Helper()
	pod, err := c.kubeClient.CoreV1().Pods(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return pod
}

// PatchPod applies a JSON merge patch to a pod in the test's namespace.
func (w *When) PatchPod(name string, patch string) *When {
	w.t.Helper()
	_, err := w.kubeClient.CoreV1().Pods(w.namespace).Patch(w.Context, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	w.CheckError(err)
	w.log.Infof("Patched pod %s: %s", name, patch)
	return w
}
