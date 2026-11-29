package service

import (
	"encoding/json"
	"testing"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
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
