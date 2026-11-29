package ingress

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	"github.com/argoproj/argo-rollouts/utils/queue"
)

// TestNewController: what NewController wires, without a clientset. Its
// informers have no client and are never started; an Ingress and a Rollout
// are put into their stores by hand.
//
// The other tests of the package get their Controller from
// underlyingControllerBuilder, which does not call NewController. This is
// the test that the controller the binary runs finds an Ingress through the
// wrapper it is given, has the index of Rollouts by Ingress on the informer
// of Rollouts, keeps the two lists of classes apart, and has its queue. The
// Ingress here is of networking.k8s.io/v1, the kind a cluster has; the
// other tests of the package use the one of extensions/v1beta1.
func TestNewController(t *testing.T) {
	i := informers.NewSharedInformerFactory(nil, 0)
	k8sI := kubeinformers.NewSharedInformerFactory(nil, 0)
	wrapper, err := ingressutil.NewIngressWrapper(ingressutil.IngressModeNetworking, nil, k8sI)
	require.NoError(t, err)
	rolloutQueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Rollouts")
	ingressQueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Ingresses")
	metricsServer := metrics.NewMetricsServer(metrics.ServerConfig{
		Addr:               "localhost:8080",
		K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
	})
	c := NewController(ControllerConfig{
		IngressWrap:      wrapper,
		IngressWorkQueue: ingressQueue,
		RolloutsInformer: i.Argoproj().V1alpha1().Rollouts(),
		RolloutWorkQueue: rolloutQueue,
		ALBClasses:       []string{"alb", "alb-internal"},
		NGINXClasses:     []string{"nginx"},
		MetricsServer:    metricsServer,
	})

	ing := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "ingress", Namespace: metav1.NamespaceDefault}}
	require.NoError(t, k8sI.Networking().V1().Ingresses().Informer().GetStore().Add(ing))
	ro := rollout("rollout", "stable-service", "ingress")
	require.NoError(t, i.Argoproj().V1alpha1().Rollouts().Informer().GetStore().Add(ro))

	// An Ingress is looked up through the wrapper, in the store of its
	// informer.
	found, err := c.ingressWrapper.GetCached(metav1.NamespaceDefault, "ingress")
	require.NoError(t, err)
	assert.Equal(t, "ingress", found.GetName())

	// The Rollouts informer has the index by Ingress, and the Controller
	// reads it.
	rollouts, err := c.getRolloutsByIngress(metav1.NamespaceDefault, "ingress")
	require.NoError(t, err)
	if assert.Len(t, rollouts, 1) {
		assert.Equal(t, "rollout", rollouts[0].Name)
	}
	rollouts, err = c.getRolloutsByIngress(metav1.NamespaceDefault, "another-ingress")
	require.NoError(t, err)
	assert.Empty(t, rollouts)

	assert.Equal(t, []string{"alb", "alb-internal"}, c.albClasses)
	assert.Equal(t, []string{"nginx"}, c.nginxClasses)
	assert.Equal(t, workqueue.RateLimitingInterface(ingressQueue), c.ingressWorkqueue)
	assert.Same(t, metricsServer, c.metricServer)

	// A Rollout that is enqueued lands in the queue of Rollouts, after the
	// delay of the queue's rate limiter.
	c.enqueueRollout(ro)
	assert.Eventually(t, func() bool { return rolloutQueue.Len() == 1 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, 0, ingressQueue.Len())
}
