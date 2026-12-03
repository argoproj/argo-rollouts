package fixtures

import (
	appsv1 "k8s.io/api/apps/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Helpers for the tests of what the rollout controller does with the
// AnalysisRuns and Experiments of a Rollout
// (test/e2e/rollout_analysis_experiment_test.go).

// FindReplicaSetByName returns the ReplicaSet of that name, or nil when there
// is none. GetReplicaSetByRevision fails the test for a ReplicaSet that is
// gone; a test that waits for one to go asks with this.
func (c *Common) FindReplicaSetByName(name string) *appsv1.ReplicaSet {
	c.t.Helper()
	rs, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return rs
}

// PatchRolloutStatus changes the status of the Rollout with a JSON merge
// patch, the way the kubectl plugin writes a promotion, an abort or a retry.
// Unlike PromoteRollout it does not wait for the controller to act on what
// was written, so it can be used while the controller's own status writes
// are made to fail.
func (w *When) PatchRolloutStatus(patch string) *When {
	w.t.Helper()
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	w.log.Infof("Patching the status of the rollout: %s", patch)
	_, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Patch(w.Context, w.rollout.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{}, "status")
	w.CheckError(err)
	return w
}
