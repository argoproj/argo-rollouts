package fixtures

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Helpers for tests that look at Services by name.

// GetServiceByName returns the Service of that name and fails the test when
// there is none.
func (c *Common) GetServiceByName(name string) *corev1.Service {
	c.t.Helper()
	svc, err := c.kubeClient.CoreV1().Services(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	c.CheckError(err)
	return svc
}

// PatchService changes the Service with a JSON merge patch.
func (w *When) PatchService(name string, patch string) *When {
	w.t.Helper()
	w.log.Infof("Patching Service %s: %s", name, patch)
	_, err := w.kubeClient.CoreV1().Services(w.namespace).Patch(w.Context, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	w.CheckError(err)
	return w
}
