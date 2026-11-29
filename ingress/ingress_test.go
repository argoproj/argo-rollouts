package ingress

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/utils/queue"

	"github.com/stretchr/testify/assert"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/util/workqueue"

	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
)

const stableService string = "test-stable-service"
const additionalIngress string = "test-stable-ingress-additional"
const stableIngress string = "test-stable-ingress"

func testString(val string) string {
	return fmt.Sprintf("default/%s", val)

}

func newNginxIngress(name string, port int, serviceName string) *extensionsv1beta1.Ingress {
	class := "nginx"
	return &extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: extensionsv1beta1.IngressSpec{
			IngressClassName: &class,
			Rules: []extensionsv1beta1.IngressRule{
				{
					Host: "fakehost.example.com",
					IngressRuleValue: extensionsv1beta1.IngressRuleValue{
						HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
							Paths: []extensionsv1beta1.HTTPIngressPath{
								{
									Path: "/foo",
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: serviceName,
										ServicePort: intstr.FromInt(port),
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func newNginxIngressWithAnnotation(name string, port int, serviceName string) *extensionsv1beta1.Ingress {
	return &extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
			Annotations: map[string]string{
				"kubernetes.io/ingress.class": "nginx",
			},
		},
		Spec: extensionsv1beta1.IngressSpec{
			Rules: []extensionsv1beta1.IngressRule{
				{
					Host: "fakehost.example.com",
					IngressRuleValue: extensionsv1beta1.IngressRuleValue{
						HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
							Paths: []extensionsv1beta1.HTTPIngressPath{
								{
									Path: "/foo",
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: serviceName,
										ServicePort: intstr.FromInt(port),
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

// apiCalls is what the Controller asked the API server to change, written
// down as actions of client-go's testing package, which is how the tests read
// them. Nothing stands behind it: there is no clientset in these tests.
type apiCalls struct {
	actions []k8stesting.Action
}

func (c *apiCalls) Actions() []k8stesting.Action {
	return c.actions
}

// ingressStore is the Controller's way to Ingresses in these tests, in place
// of a cache of an informer and a clientset: it finds an Ingress in its list
// and writes an update down. It refuses the updates an API server refuses
// before it looks at anything else, as the fake clientset did: one whose
// object is not of the namespace of the request, and one of an Ingress that
// does not exist.
type ingressStore struct {
	ingresses []*extensionsv1beta1.Ingress
	calls     *apiCalls
}

func (s ingressStore) GetCached(namespace, name string) (*ingressutil.Ingress, error) {
	for _, ing := range s.ingresses {
		if ing.Namespace == namespace && ing.Name == name {
			return ingressutil.NewLegacyIngress(ing), nil
		}
	}
	return nil, k8serrors.NewNotFound(extensionsv1beta1.Resource("ingresses"), name)
}

func (s ingressStore) Update(ctx context.Context, namespace string, ingress *ingressutil.Ingress) (*ingressutil.Ingress, error) {
	legacy, err := ingress.GetExtensionsIngress()
	if err != nil {
		return nil, err
	}
	s.calls.actions = append(s.calls.actions, k8stesting.NewUpdateAction(extensionsv1beta1.SchemeGroupVersion.WithResource("ingresses"), namespace, legacy))
	if legacy.Namespace != namespace {
		return nil, k8serrors.NewBadRequest(fmt.Sprintf("the namespace of the object (%q) does not match the namespace of the request (%q)", legacy.Namespace, namespace))
	}
	if _, err := s.GetCached(namespace, legacy.Name); err != nil {
		return nil, err
	}
	return ingress, nil
}

func newFakeIngressControllerMultiIngress(t *testing.T, ing []*extensionsv1beta1.Ingress, rollout *v1alpha1.Rollout) (*Controller, *apiCalls, map[string]int) {
	return underlyingControllerBuilder(t, ing, rollout)
}

func newFakeIngressController(t *testing.T, ing *extensionsv1beta1.Ingress, rollout *v1alpha1.Rollout) (*Controller, *apiCalls, map[string]int) {
	return underlyingControllerBuilder(t, []*extensionsv1beta1.Ingress{ing}, rollout)
}

// underlyingControllerBuilder returns a Controller that has no clientset and
// no informer, for a cluster that has the Ingresses and the Rollout, if they
// are given, and nothing else. The Rollout is in the index of Rollouts by
// Ingress, which is the index of the real controller over a store in
// memory; a read of a Rollout from the API server is answered from the same
// store, and with "not found" for any other Rollout. The second result has
// the updates of Ingresses the Controller asked for; the third counts the
// Rollouts it asked to be reconciled, by key.
func underlyingControllerBuilder(t *testing.T, ing []*extensionsv1beta1.Ingress, rollout *v1alpha1.Rollout) (*Controller, *apiCalls, map[string]int) {
	t.Helper()
	kubeclient := &apiCalls{}
	store := ingressStore{calls: kubeclient}
	for _, i := range ing {
		if i != nil {
			store.ingresses = append(store.ingresses, i)
		}
	}
	rolloutsIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, rolloutsByIngressIndexers())
	if rollout != nil {
		if err := rolloutsIndexer.Add(rollout); err != nil {
			t.Fatal(err)
		}
	}

	c := &Controller{
		rolloutsIndexer:  rolloutsIndexer,
		ingressWrapper:   store,
		ingressWorkqueue: workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Ingresses"),
		// The server is not started: it is where a sync counts itself.
		metricServer: metrics.NewMetricsServer(metrics.ServerConfig{
			Addr:               "localhost:8080",
			K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
		}),
		albClasses:   []string{"alb"},
		nginxClasses: []string{"nginx"},
	}
	c.getRollout = func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error) {
		obj, exists, err := rolloutsIndexer.GetByKey(namespace + "/" + name)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, k8serrors.NewNotFound(v1alpha1.Resource("rollouts"), name)
		}
		return obj.(*v1alpha1.Rollout), nil
	}
	enqueuedObjects := map[string]int{}
	var enqueuedObjectsLock sync.Mutex
	c.enqueueRollout = func(obj any) {
		var key string
		var err error
		if key, err = cache.MetaNamespaceKeyFunc(obj); err != nil {
			panic(err)
		}
		enqueuedObjectsLock.Lock()
		defer enqueuedObjectsLock.Unlock()
		count, ok := enqueuedObjects[key]
		if !ok {
			count = 0
		}
		count++
		enqueuedObjects[key] = count
	}
	return c, kubeclient, enqueuedObjects
}

func TestSyncMissingIngress(t *testing.T) {
	ctrl, _, _ := newFakeIngressController(t, nil, nil)

	err := ctrl.syncIngress(context.Background(), "default/test-ingress")
	assert.NoError(t, err)
}

func TestSyncIngressNotReferencedByRollout(t *testing.T) {

	tests := []struct {
		ings []*extensionsv1beta1.Ingress
		name string
		keys []string
	}{
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngress(stableIngress, 80, stableService),
			},
			"Single Ingress",
			[]string{
				testString(stableIngress),
			},
		},
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngress(stableIngress, 80, stableService),
				newNginxIngress(additionalIngress, 80, stableService),
			},
			"Multi Ingress",
			[]string{
				testString(stableIngress),
				testString(additionalIngress),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {

			ctrl, kubeclient, _ := newFakeIngressControllerMultiIngress(t, test.ings, nil)
			for _, key := range test.keys {
				err := ctrl.syncIngress(context.Background(), key)
				assert.NoError(t, err)
				actions := kubeclient.Actions()
				assert.Len(t, actions, 0)
			}
		})
	}
}

func TestSyncIngressReferencedByRollout(t *testing.T) {
	tests := []struct {
		ings                   []*extensionsv1beta1.Ingress
		name                   string
		keys                   []string
		additionalIngressNames []string
	}{
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngress(stableIngress, 80, stableService),
			},
			"Single Ingress",
			[]string{
				testString(stableIngress),
			},
			[]string{},
		},
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngress(stableIngress, 80, stableService),
				newNginxIngress(additionalIngress, 80, stableService),
			},
			"Multi Ingress",
			[]string{
				testString(stableIngress),
				testString(additionalIngress),
				testString(additionalIngress),
			},
			[]string{additionalIngress},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {

			rollout := &v1alpha1.Rollout{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "rollout",
					Namespace: metav1.NamespaceDefault,
				},
				Spec: v1alpha1.RolloutSpec{
					Strategy: v1alpha1.RolloutStrategy{
						Canary: &v1alpha1.CanaryStrategy{
							StableService: stableService,
							CanaryService: "canary-service",
							TrafficRouting: &v1alpha1.RolloutTrafficRouting{
								Nginx: &v1alpha1.NginxTrafficRouting{
									StableIngress:   stableIngress,
									StableIngresses: test.additionalIngressNames,
								},
							},
						},
					},
				},
			}

			ctrl, kubeclient, enqueuedObjects := newFakeIngressControllerMultiIngress(t, test.ings, rollout)

			for i, key := range test.keys {
				err := ctrl.syncIngress(context.Background(), key)
				assert.NoError(t, err)
				actions := kubeclient.Actions()
				assert.Len(t, actions, 0)
				assert.Equal(t, i+1, enqueuedObjects["default/rollout"])
			}
		})
	}
}

func TestSkipIngressWithNoClass(t *testing.T) {
	tests := []struct {
		ings                   []*extensionsv1beta1.Ingress
		name                   string
		keys                   []string
		additionalIngressNames []string
	}{
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngressWithAnnotation(stableIngress, 80, stableService),
			},
			"Single Ingress",
			[]string{
				testString(stableIngress),
			},
			[]string{},
		},
		{
			[]*extensionsv1beta1.Ingress{
				newNginxIngressWithAnnotation(stableIngress, 80, stableService),
				newNginxIngressWithAnnotation(additionalIngress, 80, stableService),
			},
			"Multi Ingress",
			[]string{
				testString(stableIngress),
				testString(additionalIngress),
			},
			[]string{stableIngress},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, i := range test.ings {
				i.Annotations = nil
			}

			rollout := &v1alpha1.Rollout{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "rollout",
					Namespace: metav1.NamespaceDefault,
				},
				Spec: v1alpha1.RolloutSpec{
					Strategy: v1alpha1.RolloutStrategy{
						Canary: &v1alpha1.CanaryStrategy{
							StableService: stableService,
							CanaryService: "canary-service",
							TrafficRouting: &v1alpha1.RolloutTrafficRouting{
								Nginx: &v1alpha1.NginxTrafficRouting{
									StableIngress:   stableIngress,
									StableIngresses: test.additionalIngressNames,
								},
							},
						},
					},
				},
			}

			ctrl, kubeclient, enqueuedObjects := newFakeIngressControllerMultiIngress(t, test.ings, rollout)

			for _, key := range test.keys {
				err := ctrl.syncIngress(context.Background(), key)
				assert.NoError(t, err)
				actions := kubeclient.Actions()
				assert.Len(t, actions, 0)
				assert.Len(t, enqueuedObjects, 0)
			}
		})
	}
}

func TestRun(t *testing.T) {
	// make sure we can start and top the controller
	c, _, _ := newFakeIngressController(t, nil, nil)
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()
	go func() {
		time.Sleep(1000 * time.Millisecond)
		c.ingressWorkqueue.ShutDownWithDrain()
		cancel()
	}()
	c.Run(ctx, 1)
}
