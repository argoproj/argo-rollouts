//go:build e2e
// +build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

// The wrapper of utils/ingress, through which the routers and the ingress
// controller reach Ingresses, against a real API server. The tests of the
// routers show what the writes do to an Ingress; this one shows what the
// caller gets back from each call of the wrapper: the Ingress as the API server
// stored it, or the API server's error and no Ingress.
func TestIngressWrapperAnswersWithTheIngressAsStored(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	client, writes := s.RecordingKubeClient()
	ingresses := routerIngresses(s, client)
	stored := func(name string) *networkingv1.Ingress {
		t.Helper()
		ingress, err := s.KubeClient().NetworkingV1().Ingresses(ns).Get(s.Context, name, metav1.GetOptions{})
		require.NoError(t, err)
		return ingress
	}
	networking := func(ingress *ingressutil.Ingress) *networkingv1.Ingress {
		t.Helper()
		require.NotNil(t, ingress, "no Ingress in the answer")
		n, err := ingress.GetNetworkingIngress()
		require.NoError(t, err)
		return n
	}
	newIngress := func() *ingressutil.Ingress {
		return ingressutil.NewIngress(&networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{Name: "first", Annotations: map[string]string{"made": "by-the-test"}},
			Spec: networkingv1.IngressSpec{
				IngressClassName: ptr.To(routerIngressClass),
				DefaultBackend: &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
					Name: "first", Port: networkingv1.ServiceBackendPort{Number: 80},
				}},
			},
		})
	}
	ctx := s.Context
	const annotate = `{"metadata":{"annotations":{"patched":"yes"}}}`

	created, err := ingresses.Create(ctx, ns, newIngress(), metav1.CreateOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{"create ingresses"}, writes.Take())
	assert.Equal(t, ns, networking(created).Namespace)
	assert.Equal(t, stored("first"), networking(created))

	again, err := ingresses.Create(ctx, ns, newIngress(), metav1.CreateOptions{})
	assert.True(t, k8serrors.IsAlreadyExists(err), "%v", err)
	assert.Nil(t, again)
	assert.Equal(t, []string{"create ingresses -> 409"}, writes.Take())

	got, err := ingresses.Get(ctx, ns, "first", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, stored("first"), networking(got))
	missing, err := ingresses.Get(ctx, ns, "not-there", metav1.GetOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "%v", err)
	assert.Nil(t, missing)

	patched, err := ingresses.Patch(ctx, ns, "first", types.MergePatchType, []byte(annotate), metav1.PatchOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch ingresses/first"}, writes.Take())
	assert.Equal(t, "yes", networking(patched).Annotations["patched"])
	assert.Equal(t, stored("first"), networking(patched))
	missing, err = ingresses.Patch(ctx, ns, "not-there", types.MergePatchType, []byte(annotate), metav1.PatchOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "%v", err)
	assert.Nil(t, missing)
	assert.Equal(t, []string{"patch ingresses/not-there -> 404"}, writes.Take())

	changed := networking(patched).DeepCopy()
	changed.Annotations["updated"] = "yes"
	updated, err := ingresses.Update(ctx, ns, ingressutil.NewIngress(changed))
	require.NoError(t, err)
	assert.Equal(t, []string{"update ingresses/first"}, writes.Take())
	assert.Equal(t, "yes", networking(updated).Annotations["updated"])
	assert.Equal(t, stored("first"), networking(updated))

	// An update of the Ingress as it was before the last write: the API server refuses it for
	// its resourceVersion, and the Ingress stays as it was.
	stale := networking(patched).DeepCopy()
	stale.Annotations["stale"] = "yes"
	refused, err := ingresses.Update(ctx, ns, ingressutil.NewIngress(stale))
	assert.True(t, k8serrors.IsConflict(err), "%v", err)
	assert.Nil(t, refused)
	assert.Equal(t, []string{"update ingresses/first -> 409"}, writes.Take())
	assert.Equal(t, networking(updated), stored("first"))
}
