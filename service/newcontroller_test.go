package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	"github.com/argoproj/argo-rollouts/utils/queue"
)

// TestNewController: what NewController wires, without a clientset. Its
// informers have no client and are never started; a Service and a Rollout
// are put into their stores by hand.
//
// The other tests of the package get their Controller from
// newFakeServiceController, which does not call NewController. This is the
// test that the controller the binary runs looks Services up where the
// informer keeps them, has the index of Rollouts by Service on the informer
// of Rollouts, and has its queues and its two calls to the API server.
func TestNewController(t *testing.T) {
	i := informers.NewSharedInformerFactory(nil, 0)
	k8sI := kubeinformers.NewSharedInformerFactory(nil, 0)
	rolloutQueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Rollouts")
	serviceQueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Services")
	metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:               "localhost:8080",
		K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
	})
	// Two clientsets that are nobody's: nil pointers of the real types. They
	// are never called; they are there to be found in the Controller.
	kubeclientset := (*kubernetes.Clientset)(nil)
	argoprojclientset := (*clientset.Clientset)(nil)
	c := NewController(ControllerConfig{
		Kubeclientset:     kubeclientset,
		Argoprojclientset: argoprojclientset,
		RolloutsInformer:  i.Argoproj().V1alpha1().Rollouts(),
		ServicesInformer:  k8sI.Core().V1().Services(),
		RolloutWorkqueue:  rolloutQueue,
		ServiceWorkqueue:  serviceQueue,
		MetricsServer:     metricsServer,
	})

	svc := newService("test-service", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc"})
	require.NoError(t, k8sI.Core().V1().Services().Informer().GetStore().Add(svc))
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "rollout", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{
			BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "test-service"},
		}},
	}
	require.NoError(t, i.Argoproj().V1alpha1().Rollouts().Informer().GetStore().Add(ro))

	// A Service is looked up in the store of the Services informer.
	found, err := c.servicesLister.Services(metav1.NamespaceDefault).Get("test-service")
	require.NoError(t, err)
	assert.Same(t, svc, found)

	// The Rollouts informer has the index by Service, and the Controller
	// reads it.
	rollouts, err := c.getRolloutsByService(metav1.NamespaceDefault, "test-service")
	require.NoError(t, err)
	if assert.Len(t, rollouts, 1) {
		assert.Equal(t, "rollout", rollouts[0].Name)
	}
	rollouts, err = c.getRolloutsByService(metav1.NamespaceDefault, "another-service")
	require.NoError(t, err)
	assert.Empty(t, rollouts)

	assert.Equal(t, workqueue.RateLimitingInterface(serviceQueue), c.serviceWorkqueue)
	assert.Equal(t, workqueue.RateLimitingInterface(rolloutQueue), c.rolloutWorkqueue)
	assert.Same(t, metricsServer, c.metricServer)
	assert.True(t, c.kubeclientset == kubernetes.Interface(kubeclientset), "the Controller does not have the kube clientset it was given")
	assert.True(t, c.argoprojclientset == clientset.Interface(argoprojclientset), "the Controller does not have the argoproj clientset it was given")
	assert.NotNil(t, c.getRollout)
	assert.NotNil(t, c.patchService)

	// A Rollout that is enqueued lands in the queue of Rollouts, after the
	// delay of the queue's rate limiter.
	c.enqueueRollout(ro)
	assert.Eventually(t, func() bool { return rolloutQueue.Len() == 1 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, 0, serviceQueue.Len())
}

// TestRemovePatches: what the two patches of the controller do to a Service
// when the API server applies them, as JSON merge patches. The tests of the
// sync compare what is sent with these constants; this is the test of the
// constants.
func TestRemovePatches(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{
		"app":                                 "x",
		v1alpha1.DefaultRolloutUniqueLabelKey: "abc",
	})
	svc.Annotations = map[string]string{
		v1alpha1.ManagedByRolloutsKey: "rollout",
		"kept":                        "yes",
	}
	apply := func(patch string) *corev1.Service {
		before, err := json.Marshal(svc)
		require.NoError(t, err)
		after, err := jsonpatch.MergePatch(before, []byte(patch))
		require.NoError(t, err)
		patched := &corev1.Service{}
		require.NoError(t, json.Unmarshal(after, patched))
		return patched
	}

	// For a Service that carries the annotation: the annotation and the
	// hash go, and nothing else.
	patched := apply(removeSelectorAndManagedByPatch)
	assert.Equal(t, map[string]string{"app": "x"}, patched.Spec.Selector)
	assert.Equal(t, map[string]string{"kept": "yes"}, patched.Annotations)
	assert.Equal(t, svc.Spec.Ports, patched.Spec.Ports)

	// For a Service without the annotation: despite its name the patch
	// leaves the selector as it is. It takes the annotation off, which such
	// a Service does not have.
	patched = apply(removeSelectorPatch)
	assert.Equal(t, svc.Spec.Selector, patched.Spec.Selector)
	assert.Equal(t, map[string]string{"kept": "yes"}, patched.Annotations)
	assert.Equal(t, svc.Spec.Ports, patched.Spec.Ports)
}

// managedRollout is a Rollout "rollout" that names the Service "test-service".
func managedRollout() *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "rollout", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				BlueGreen: &v1alpha1.BlueGreenStrategy{ActiveService: "test-service", PreviewService: "test-service-preview"},
			},
		},
	}
}

// TestSyncServiceRolloutReadFails: the controller asks for the Rollout that a
// Service names to see whether the Service is still that Rollout's. When the
// read fails it does not know: it leaves the Service alone and returns the
// error, so that the sync is tried again. It used to clean the Service.
func TestSyncServiceRolloutReadFails(t *testing.T) {
	svc := newService("test-service", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc"})
	svc.Annotations = map[string]string{v1alpha1.ManagedByRolloutsKey: "rollout"}
	ctrl, kubeclient, _, enqueuedObjects := newFakeServiceController(svc, managedRollout())
	ctrl.getRollout = func(context.Context, string, string) (*v1alpha1.Rollout, error) {
		return nil, k8serrors.NewInternalError(errors.New("the API server is not well"))
	}

	err := ctrl.syncService(context.Background(), "default/test-service")

	assert.ErrorContains(t, err, "the API server is not well")
	assert.Empty(t, kubeclient.Actions(), "the Service was patched although its Rollout could not be read")
	assert.Empty(t, enqueuedObjects)
}

// TestSyncServiceWithManagedByAndNoHash: a Service that has the annotation and
// has lost the hash of its selector is not skipped. Its Rollout is told, which
// puts the hash back; if no Rollout owns it any more, the annotation goes. A
// Service with neither mark is none of the controller's business.
func TestSyncServiceWithManagedByAndNoHash(t *testing.T) {
	managed := func() *corev1.Service {
		svc := newService("test-service", 80, map[string]string{"app": "x"})
		svc.Annotations = map[string]string{v1alpha1.ManagedByRolloutsKey: "rollout"}
		return svc
	}

	// Its Rollout names it: the Rollout is reconciled, and nothing is patched.
	ctrl, kubeclient, client, enqueuedObjects := newFakeServiceController(managed(), managedRollout())
	assert.NoError(t, ctrl.syncService(context.Background(), "default/test-service"))
	assert.Len(t, client.Actions(), 1, "reads of the Rollout")
	assert.Empty(t, kubeclient.Actions())
	assert.Equal(t, map[string]int{"default/rollout": 1}, enqueuedObjects)

	// Its Rollout is gone: the annotation is taken off.
	ctrl, kubeclient, _, enqueuedObjects = newFakeServiceController(managed(), nil)
	assert.NoError(t, ctrl.syncService(context.Background(), "default/test-service"))
	if actions := kubeclient.Actions(); assert.Len(t, actions, 1) {
		patch, ok := actions[0].(k8stesting.PatchAction)
		if assert.True(t, ok) {
			assert.Equal(t, removeSelectorAndManagedByPatch, string(patch.GetPatch()))
		}
	}
	assert.Empty(t, enqueuedObjects)

	// Neither mark: no read, no patch.
	ctrl, kubeclient, client, enqueuedObjects = newFakeServiceController(newService("test-service", 80, map[string]string{"app": "x"}), managedRollout())
	assert.NoError(t, ctrl.syncService(context.Background(), "default/test-service"))
	assert.Empty(t, client.Actions())
	assert.Empty(t, kubeclient.Actions())
	assert.Empty(t, enqueuedObjects)
}
