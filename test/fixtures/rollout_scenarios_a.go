package fixtures

import (
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
)

// GetReplicaSetByName returns the ReplicaSet of that name in the test's
// namespace. A test that follows one ReplicaSet through a rollback uses it:
// the revision of a ReplicaSet changes when its Rollout goes back to it, and
// its name does not.
func (c *Common) GetReplicaSetByName(name string) *appsv1.ReplicaSet {
	c.t.Helper()
	rs, err := c.kubeClient.AppsV1().ReplicaSets(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	c.CheckError(err)
	return rs
}

// LivePodsOfReplicaSet returns how many pods of the ReplicaSet of that name
// there are that are not being deleted, ready or not.
func (c *Common) LivePodsOfReplicaSet(name string) int {
	c.t.Helper()
	pods, err := replicasetutil.GetPodsOwnedByReplicaSet(c.Context, c.kubeClient, c.GetReplicaSetByName(name))
	c.CheckError(err)
	live := 0
	for _, pod := range pods {
		if pod.DeletionTimestamp == nil {
			live++
		}
	}
	return live
}
