package ingress

// Tests of the parts of the Ingress wrapper that need no API server, called
// with plain values: what its cache gives, and what a wrapper of no mode
// does. Its reads and writes through a client are shown on a cluster by the
// component tests of the nginx router (test/e2e/nginx_router_test.go) and
// by the ingress controller's (test/e2e/ingress_controller_test.go).

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/api/extensions/v1beta1"
	v1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	kubeinformers "k8s.io/client-go/informers"
)

// TestWhatTheCacheOfAWrapperGives: GetCached answers from the informer of
// the wrapper's mode, with the cached Ingress wrapped whole, or with the
// lister's NotFound; HasSynced is false for an informer that never ran. The
// wrapper has no client and its informers are never started, so nothing
// but their caches can answer.
func TestWhatTheCacheOfAWrapperGives(t *testing.T) {
	networking := &v1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "cached", Namespace: "some-namespace", Labels: map[string]string{"app": "a"}},
		Spec: v1.IngressSpec{DefaultBackend: &v1.IngressBackend{Service: &v1.IngressServiceBackend{
			Name: "backend", Port: v1.ServiceBackendPort{Number: 8080},
		}}},
	}
	legacy := &v1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "cached", Namespace: "some-namespace", Labels: map[string]string{"app": "b"}},
		Spec:       v1beta1.IngressSpec{Backend: &v1beta1.IngressBackend{ServiceName: "some-service", ServicePort: intstr.FromInt(8080)}},
	}
	// Each informer has an Ingress of the other's name in another namespace too, so that a
	// lookup in the wrong cache or the wrong namespace finds something else.
	otherNetworking := networking.DeepCopy()
	otherNetworking.Namespace, otherNetworking.Labels = "other-namespace", map[string]string{"app": "other"}
	otherLegacy := legacy.DeepCopy()
	otherLegacy.Namespace, otherLegacy.Labels = "other-namespace", map[string]string{"app": "other"}
	wrapper := func(t *testing.T, mode IngressMode) *IngressWrap {
		factory := kubeinformers.NewSharedInformerFactory(nil, 0)
		for _, obj := range []any{networking, otherNetworking} {
			assert.NoError(t, factory.Networking().V1().Ingresses().Informer().GetIndexer().Add(obj))
		}
		for _, obj := range []any{legacy, otherLegacy} {
			assert.NoError(t, factory.Extensions().V1beta1().Ingresses().Informer().GetIndexer().Add(obj))
		}
		w, err := NewIngressWrapper(mode, nil, factory)
		assert.NoError(t, err)
		return w
	}

	tests := []struct {
		name            string
		mode            IngressMode
		namespace, item string
		want            *Ingress
		wantErr         string
	}{
		{
			name: "networking: the cached networking/v1 Ingress, whole", mode: IngressModeNetworking,
			namespace: "some-namespace", item: "cached", want: NewIngress(networking),
		},
		{
			name: "networking: the one of the namespace asked for", mode: IngressModeNetworking,
			namespace: "other-namespace", item: "cached", want: NewIngress(otherNetworking),
		},
		{
			name: "networking: an Ingress not in the cache is the lister's NotFound", mode: IngressModeNetworking,
			namespace: "not_found", item: "not_found", wantErr: `ingress.networking.k8s.io "not_found" not found`,
		},
		{
			name: "networking: a name of another namespace is not found", mode: IngressModeNetworking,
			namespace: "third-namespace", item: "cached", wantErr: `ingress.networking.k8s.io "cached" not found`,
		},
		{
			name: "extensions: the cached extensions/v1beta1 Ingress, whole", mode: IngressModeExtensions,
			namespace: "some-namespace", item: "cached", want: NewLegacyIngress(legacy),
		},
		{
			name: "extensions: the one of the namespace asked for", mode: IngressModeExtensions,
			namespace: "other-namespace", item: "cached", want: NewLegacyIngress(otherLegacy),
		},
		{
			name: "extensions: an Ingress not in the cache is the lister's NotFound", mode: IngressModeExtensions,
			namespace: "not_found", item: "not_found", wantErr: `ingress.extensions "not_found" not found`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := wrapper(t, tt.mode)
			got, err := w.GetCached(tt.namespace, tt.item)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
			assert.False(t, w.HasSynced(), "an informer that never ran has synced")
			assert.Same(t, w.Informer(), w.Informer(), "the informer is not the one of the factory")
		})
	}

	// The informer of the wrapper is the factory's informer of its mode: the one the controller
	// starts and waits for.
	factory := kubeinformers.NewSharedInformerFactory(nil, 0)
	w, err := NewIngressWrapper(IngressModeNetworking, nil, factory)
	assert.NoError(t, err)
	assert.Same(t, factory.Networking().V1().Ingresses().Informer(), w.Informer())
	w, err = NewIngressWrapper(IngressModeExtensions, nil, factory)
	assert.NoError(t, err)
	assert.Same(t, factory.Extensions().V1beta1().Ingresses().Informer(), w.Informer())
}

// TestWhatAWrapperOfNoModeDoes: a wrapper whose mode is neither of the two
// cannot be made, and one that is not made by NewIngressWrapper (its zero
// value, or a mode it does not know) answers every method with nil and an
// error of that method, or with nil or false, without reaching for a client
// or an informer, which it does not have.
func TestWhatAWrapperOfNoModeDoes(t *testing.T) {
	for _, mode := range []IngressMode{0, 9999} {
		w, err := NewIngressWrapper(mode, nil, nil)
		assert.EqualError(t, err, "error creating ingress wrapper: undefined ingress mode", "mode %d", mode)
		assert.Nil(t, w, "mode %d", mode)
	}

	ctx := context.Background()
	networking := NewIngress(&v1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "networking-ingress", Namespace: "some-namespace"}})
	legacy := NewLegacyIngress(&v1beta1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "extensions-ingress", Namespace: "some-namespace"}})
	calls := []struct {
		name    string
		call    func(w *IngressWrap) (*Ingress, error)
		wantErr string
	}{
		{"Patch", func(w *IngressWrap) (*Ingress, error) {
			return w.Patch(ctx, "some-namespace", "networking-ingress", types.MergePatchType, []byte("{}"), metav1.PatchOptions{})
		}, "ingress patch error: undefined ingress mode"},
		{"Update with no Ingress", func(w *IngressWrap) (*Ingress, error) {
			return w.Update(ctx, "some-namespace", nil)
		}, "error updating ingress: undefined ingress mode"},
		{"Update with a networking/v1 Ingress", func(w *IngressWrap) (*Ingress, error) {
			return w.Update(ctx, "some-namespace", networking)
		}, "error updating ingress: undefined ingress mode"},
		{"Get", func(w *IngressWrap) (*Ingress, error) {
			return w.Get(ctx, "some-namespace", "extensions-ingress", metav1.GetOptions{})
		}, "error running IngressWrap.Get: undefined ingress mode"},
		{"GetCached", func(w *IngressWrap) (*Ingress, error) {
			return w.GetCached("some-namespace", "extensions-ingress")
		}, "error running IngressWrap.GetCached: undefined ingress mode"},
		{"Create with an extensions/v1beta1 Ingress", func(w *IngressWrap) (*Ingress, error) {
			return w.Create(ctx, "some-namespace", legacy, metav1.CreateOptions{})
		}, "error creating ingress: undefined ingress mode"},
		{"Create with no Ingress", func(w *IngressWrap) (*Ingress, error) {
			return w.Create(ctx, "some-namespace", nil, metav1.CreateOptions{})
		}, "error creating ingress: undefined ingress mode"},
	}
	for _, wrapper := range []struct {
		name string
		w    *IngressWrap
	}{
		{"the zero value", &IngressWrap{}},
		{"a mode it does not know", &IngressWrap{mode: 9999}},
	} {
		t.Run(wrapper.name, func(t *testing.T) {
			for _, c := range calls {
				got, err := c.call(wrapper.w)
				assert.EqualError(t, err, c.wantErr, c.name)
				assert.Nil(t, got, c.name)
			}
			assert.Nil(t, wrapper.w.Informer(), "Informer")
			assert.False(t, wrapper.w.HasSynced(), "HasSynced")
		})
	}
}
