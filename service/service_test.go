package service

import (
	"context"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/utils/queue"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	corelisters "k8s.io/client-go/listers/core/v1"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/util/workqueue"

	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func newService(name string, port int, selector map[string]string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: corev1.ServiceSpec{
			Selector: selector,
			Ports: []corev1.ServicePort{{
				Protocol:   "TCP",
				Port:       int32(port),
				TargetPort: intstr.FromInt(port),
			}},
		},
	}
}

func TestGenerateRemovePatch(t *testing.T) {
	svc := &corev1.Service{}
	assert.Equal(t, "", generateRemovePatch(svc))
	svc = &corev1.Service{
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				v1alpha1.DefaultRolloutUniqueLabelKey: "abc123",
			},
		},
	}
	assert.Equal(t, removeSelectorPatch, generateRemovePatch(svc))
	svc.Annotations = map[string]string{
		v1alpha1.ManagedByRolloutsKey: "test",
	}
	assert.Equal(t, removeSelectorAndManagedByPatch, generateRemovePatch(svc))
}

// apiCalls is what the Controller asked of an API server, written down as
// actions of client-go's testing package, which is how the tests read them.
// Nothing stands behind it: there is no clientset in these tests.
type apiCalls struct {
	actions []k8stesting.Action
	// gone makes the API server answer NotFound to a patch: the Service was
	// deleted after it reached the controller's cache.
	gone bool
}

func (c *apiCalls) Actions() []k8stesting.Action {
	return c.actions
}

// serviceStore is where the Controller looks a Service up, in place of the
// cache of an informer.
type serviceStore struct {
	services  []*corev1.Service
	namespace string
}

func (s serviceStore) List(selector labels.Selector) ([]*corev1.Service, error) {
	var found []*corev1.Service
	for _, svc := range s.services {
		if (s.namespace == "" || svc.Namespace == s.namespace) && selector.Matches(labels.Set(svc.Labels)) {
			found = append(found, svc)
		}
	}
	return found, nil
}

func (s serviceStore) Services(namespace string) corelisters.ServiceNamespaceLister {
	return serviceStore{services: s.services, namespace: namespace}
}

func (s serviceStore) Get(name string) (*corev1.Service, error) {
	for _, svc := range s.services {
		if svc.Namespace == s.namespace && svc.Name == name {
			return svc, nil
		}
	}
	return nil, k8serrors.NewNotFound(corev1.Resource("services"), name)
}

// newFakeServiceController returns a Controller that has no clientset and no
// informer, for a cluster that has the Service and the Rollout, if they are
// given, and nothing else.
//
//   - The Service is where the Controller looks Services up.
//   - The Rollout is in the index of Rollouts by Service, which is the index
//     of the real controller over a store in memory, and it is what a read
//     of that Rollout from the API server answers.
//   - The two calls to the API server, the read of a Rollout and the patch
//     of a Service, are functions of the Controller. Here they write down
//     what was asked: the patches in the second result, the reads in the
//     third.
//   - The fourth result counts the Rollouts the Controller asked to be
//     reconciled, by key.
func newFakeServiceController(svc *corev1.Service, rollout *v1alpha1.Rollout) (*Controller, *apiCalls, *apiCalls, map[string]int) {
	kubeclient := &apiCalls{}
	client := &apiCalls{}
	store := serviceStore{}
	if svc != nil {
		store.services = append(store.services, svc)
	}
	rolloutsIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, rolloutsByServiceIndexers())
	if rollout != nil {
		if err := rolloutsIndexer.Add(rollout); err != nil {
			panic(err)
		}
	}

	c := &Controller{
		rolloutsIndexer:  rolloutsIndexer,
		servicesLister:   store,
		rolloutWorkqueue: workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Rollouts"),
		serviceWorkqueue: workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Services"),
		// The server is not started: it is where a sync counts itself.
		metricServer: metrics.NewMetricsServer(metrics.ServerConfig{
			Addr:               "localhost:8080",
			K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
		}),
		getRollout: func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error) {
			client.actions = append(client.actions, k8stesting.NewGetAction(v1alpha1.RolloutGVR, namespace, name))
			if rollout != nil && rollout.Namespace == namespace && rollout.Name == name {
				return rollout, nil
			}
			return nil, k8serrors.NewNotFound(v1alpha1.Resource("rollouts"), name)
		},
		patchService: func(ctx context.Context, namespace, name string, patch []byte) error {
			kubeclient.actions = append(kubeclient.actions, k8stesting.NewPatchAction(corev1.SchemeGroupVersion.WithResource("services"), namespace, name, types.MergePatchType, patch))
			if kubeclient.gone {
				return k8serrors.NewNotFound(corev1.Resource("services"), name)
			}
			return nil
		},
	}
	enqueuedObjects := map[string]int{}
	c.enqueueRollout = func(obj any) {
		var key string
		var err error
		if key, err = cache.MetaNamespaceKeyFunc(obj); err != nil {
			panic(err)
		}
		count, ok := enqueuedObjects[key]
		if !ok {
			count = 0
		}
		count++
		enqueuedObjects[key] = count
	}
	return c, kubeclient, client, enqueuedObjects
}

func TestSyncMissingService(t *testing.T) {
	ctrl, _, _, _ := newFakeServiceController(nil, nil)

	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
}

// TestSyncMissingServiceInCache confirms that the controller does not return an error when a patch fails because the
// service does not exist anymore
func TestSyncMissingServiceInCache(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})
	ctrl, kubeclient, _, _ := newFakeServiceController(svc, nil)
	kubeclient.gone = true
	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
}

func TestSyncServiceNotReferencedByRollout(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})

	ctrl, kubeclient, _, _ := newFakeServiceController(svc, nil)

	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
	actions := kubeclient.Actions()
	assert.Len(t, actions, 1)
	patch, ok := actions[0].(k8stesting.PatchAction)
	assert.True(t, ok)
	assert.Equal(t, string(patch.GetPatch()), removeSelectorPatch)
}

// TestSyncServiceWithNoManagedBy ensures a Rollout without a managed-by but has a Rollout referencing it
// does not have the controller delete the hash selector
func TestSyncServiceWithNoManagedBy(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{
					ActiveService: "test-service",
				},
			},
		},
	}

	ctrl, kubeclient, client, _ := newFakeServiceController(svc, ro)

	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
	actions := kubeclient.Actions()
	assert.Len(t, actions, 0)
	// No argo api call since the controller reads from the indexer
	argoActions := client.Actions()
	assert.Len(t, argoActions, 0)
}

// TestSyncServiceWithManagedByWithNoRolloutReference ensures the service controller removes the
// pod template service and managed-by annotation if the rollout listed doesn't have reference
// the service.
func TestSyncServiceWithManagedByWithNoRolloutReference(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})
	svc.Annotations = map[string]string{
		v1alpha1.ManagedByRolloutsKey: "test",
	}
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: metav1.NamespaceDefault,
		},
	}

	ctrl, kubeclient, client, _ := newFakeServiceController(svc, ro)

	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
	actions := kubeclient.Actions()
	patch, ok := actions[0].(k8stesting.PatchAction)
	assert.True(t, ok)
	assert.Equal(t, string(patch.GetPatch()), removeSelectorAndManagedByPatch)
	assert.Len(t, actions, 1)
	argoActions := client.Actions()
	assert.Len(t, argoActions, 1)
}

func TestSyncServiceReferencedByRollout(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})
	svc.Annotations = map[string]string{
		v1alpha1.ManagedByRolloutsKey: "rollout",
	}
	rollout := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{
					ActiveService:  "test-service",
					PreviewService: "test-service-preview",
				},
			},
		},
	}

	ctrl, kubeclient, _, enqueuedObjects := newFakeServiceController(svc, rollout)

	err := ctrl.syncService(context.Background(), "default/test-service")
	assert.NoError(t, err)
	actions := kubeclient.Actions()
	assert.Len(t, actions, 0)
	assert.Equal(t, 1, enqueuedObjects["default/rollout"])
}

func TestRun(t *testing.T) {
	// make sure we can start and top the controller
	c, _, _, _ := newFakeServiceController(nil, nil)
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()
	go func() {
		time.Sleep(1000 * time.Millisecond)
		c.serviceWorkqueue.ShutDownWithDrain()
		cancel()
	}()
	c.Run(ctx, 1)
}
