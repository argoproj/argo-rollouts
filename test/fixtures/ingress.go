package fixtures

import (
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Helpers for tests that look at Ingresses by name.

// FindIngress returns the Ingress of that name, or nil when there is none.
func (c *Common) FindIngress(name string) *networkingv1.Ingress {
	c.t.Helper()
	ing, err := c.kubeClient.NetworkingV1().Ingresses(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	c.CheckError(err)
	return ing
}

// GetIngressByName returns the Ingress of that name and fails the test when
// there is none.
func (c *Common) GetIngressByName(name string) *networkingv1.Ingress {
	c.t.Helper()
	ing, err := c.kubeClient.NetworkingV1().Ingresses(c.namespace).Get(c.Context, name, metav1.GetOptions{})
	c.CheckError(err)
	return ing
}

// PatchIngress changes the Ingress with a JSON merge patch.
func (w *When) PatchIngress(name string, patch string) *When {
	w.t.Helper()
	w.log.Infof("Patching Ingress %s: %s", name, patch)
	_, err := w.kubeClient.NetworkingV1().Ingresses(w.namespace).Patch(w.Context, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	w.CheckError(err)
	return w
}
