package fixtures

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
)

// What the tests of the StatefulSet plugin of RolloutPlugin need beyond when.go.

// ForceApplyStatefulSetPartition server-side applies the StatefulSet's partition as fieldManager
// with force, as Argo CD does with server-side apply and force: it takes the partition from the
// manager that owns it (the plugin, mid-rollout) instead of failing with a conflict, as
// ApplyStatefulSetPartition does.
func (w *When) ForceApplyStatefulSetPartition(partition int32, fieldManager string) *When {
	w.t.Helper()
	if w.statefulSet == nil {
		w.t.Fatal("StatefulSet not set")
	}
	force := true
	patchBytes := []byte(fmt.Sprintf(`{"apiVersion":"apps/v1","kind":"StatefulSet","metadata":{"name":"%s"},"spec":{"updateStrategy":{"rollingUpdate":{"partition":%d}}}}`, w.statefulSet.GetName(), partition))
	_, err := w.kubeClient.AppsV1().StatefulSets(w.namespace).Patch(w.Context, w.statefulSet.GetName(), types.ApplyPatchType, patchBytes, metav1.PatchOptions{FieldManager: fieldManager, Force: &force})
	w.CheckError(err)
	w.log.Infof("Applied StatefulSet partition %d as %s, with force", partition, fieldManager)
	return w
}

// RecordingRestConfig returns a rest config for the API server of the tests, with the writes sent
// through it to objects in the test's namespace recorded, for a component of the product that
// builds its clients from a config itself: the StatefulSet plugin of RolloutPlugin does, in Init.
func (c *Common) RecordingRestConfig() (*rest.Config, *RecordedWrites) {
	c.t.Helper()
	return c.recordingConfig()
}
