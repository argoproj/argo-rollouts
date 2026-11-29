package ingress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeinformers "k8s.io/client-go/informers"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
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
// of Rollouts, keeps the two lists of classes apart, and has its queue and
// its call to the API server. The Ingress here is of networking.k8s.io/v1,
// the kind a cluster has; the other tests of the package use the one of
// extensions/v1beta1.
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
	// A clientset that is nobody's: a nil pointer of the real type. It is
	// never called; it is there to be found in the Controller.
	argoprojclientset := (*clientset.Clientset)(nil)
	c := NewController(ControllerConfig{
		Argoprojclientset: argoprojclientset,
		IngressWrap:       wrapper,
		IngressWorkQueue:  ingressQueue,
		RolloutsInformer:  i.Argoproj().V1alpha1().Rollouts(),
		RolloutWorkQueue:  rolloutQueue,
		ALBClasses:        []string{"alb", "alb-internal"},
		NGINXClasses:      []string{"nginx"},
		MetricsServer:     metricsServer,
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
	assert.True(t, c.argoprojclientset == clientset.Interface(argoprojclientset), "the Controller does not have the argoproj clientset it was given")
	assert.NotNil(t, c.getRollout)

	// A Rollout that is enqueued lands in the queue of Rollouts, after the
	// delay of the queue's rate limiter.
	c.enqueueRollout(ro)
	assert.Eventually(t, func() bool { return rolloutQueue.Len() == 1 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, 0, ingressQueue.Len())
}

// nginxRollout is a Rollout that routes with nginx through one Ingress.
func nginxRollout(name, ingress string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService: stableService,
			CanaryService: "canary-service",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{
				Nginx: &v1alpha1.NginxTrafficRouting{StableIngress: ingress},
			},
		}}},
	}
}

// TestSyncDeletedCanaryIngress: a sync for an Ingress that is gone. When it
// is the canary Ingress of a Rollout, the Rollout is told, and makes the
// Ingress again. Nobody is told about an Ingress that has the suffix of a
// canary Ingress and is no Rollout's, nor about the Ingress a Rollout was
// given, which the Rollout cannot make.
func TestSyncDeletedCanaryIngress(t *testing.T) {
	ro := nginxRollout("rollout", stableIngress)
	canaryIngress := ingressutil.GetCanaryIngressName(ro.Name, stableIngress)

	t.Run("the canary Ingress of a Rollout", func(t *testing.T) {
		ctrl, calls, enqueued := newFakeIngressController(t, newNginxIngress(stableIngress, 80, stableService), ro)
		require.NoError(t, ctrl.syncIngress(context.Background(), testString(canaryIngress)))
		assert.Equal(t, map[string]int{"default/rollout": 1}, enqueued)
		assert.Empty(t, calls.Actions())
	})
	t.Run("an Ingress with the suffix that is no Rollout's", func(t *testing.T) {
		ctrl, calls, enqueued := newFakeIngressController(t, newNginxIngress(stableIngress, 80, stableService), ro)
		require.NoError(t, ctrl.syncIngress(context.Background(), testString("another"+ingressutil.CanaryIngressSuffix)))
		assert.Empty(t, enqueued)
		assert.Empty(t, calls.Actions())
	})
	t.Run("the Ingress a Rollout was given", func(t *testing.T) {
		ctrl, calls, enqueued := newFakeIngressController(t, nil, ro)
		require.NoError(t, ctrl.syncIngress(context.Background(), testString(stableIngress)))
		assert.Empty(t, enqueued)
		assert.Empty(t, calls.Actions())
	})
}

// TestALBIngressOfARolloutNotInTheCache: an ALB Ingress names a Rollout as
// the manager of its action, and the controller does not have that Rollout
// in its cache, as it does not have the Rollouts of a controller with
// another instance ID. The API server is asked. The action is reset only
// when the Rollout does not exist (TestALBIngressResetAction) or exists and
// does not name the Ingress. A read that fails, also with "forbidden", is
// the error of the sync, and the Ingress is left as it is.
func TestALBIngressOfARolloutNotInTheCache(t *testing.T) {
	const ingressName = "test-ingress"
	sync := func(t *testing.T, read func() (*v1alpha1.Rollout, error)) (error, []k8stesting.Action, map[string]int, []string) {
		t.Helper()
		ing := newALBIngress(ingressName, 80, "stable-service", "theirs", false)
		ctrl, calls, enqueued := newFakeIngressController(t, ing, nil)
		var reads []string
		ctrl.getRollout = func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error) {
			reads = append(reads, namespace+"/"+name)
			return read()
		}
		err := ctrl.syncIngress(context.Background(), testString(ingressName))
		return err, calls.Actions(), enqueued, reads
	}

	t.Run("the Rollout exists and names the Ingress", func(t *testing.T) {
		err, actions, enqueued, reads := sync(t, func() (*v1alpha1.Rollout, error) {
			return rollout("theirs", "stable-service", ingressName), nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"default/theirs"}, reads)
		assert.Empty(t, actions)
		assert.Empty(t, enqueued)
	})
	t.Run("the Rollout exists and names another Ingress", func(t *testing.T) {
		err, actions, enqueued, _ := sync(t, func() (*v1alpha1.Rollout, error) {
			return rollout("theirs", "stable-service", "another-ingress"), nil
		})
		require.NoError(t, err)
		assert.Empty(t, enqueued)
		require.Len(t, actions, 1)
		updated, err := meta.Accessor(actions[0].(k8stesting.UpdateAction).GetObject())
		require.NoError(t, err)
		assert.NotContains(t, updated.GetAnnotations(), ingressutil.ManagedAnnotations)
		assert.Equal(t,
			`{"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"stable-service","ServicePort":"80","Weight":100}]}}`,
			updated.GetAnnotations()[albActionAnnotation("stable-service")])
	})
	t.Run("the read is forbidden", func(t *testing.T) {
		err, actions, enqueued, _ := sync(t, func() (*v1alpha1.Rollout, error) {
			return nil, k8serrors.NewForbidden(v1alpha1.Resource("rollouts"), "theirs", errors.New("not allowed"))
		})
		assert.True(t, k8serrors.IsForbidden(err), "the sync returned %v", err)
		assert.Empty(t, actions)
		assert.Empty(t, enqueued)
	})
	t.Run("the read fails", func(t *testing.T) {
		err, actions, enqueued, _ := sync(t, func() (*v1alpha1.Rollout, error) {
			return nil, k8serrors.NewInternalError(errors.New("the API server is not well"))
		})
		assert.True(t, k8serrors.IsInternalError(err), "the sync returned %v", err)
		assert.Empty(t, actions)
		assert.Empty(t, enqueued)
	})
}

// TestALBIngressOfTwoRolloutsOneUnreadable: an ALB Ingress names two
// Rollouts as managers, neither in the cache. One does not exist; the read
// of the other fails. Nothing is written, not even the reset for the one
// that is gone: the sync is tried again as a whole.
func TestALBIngressOfTwoRolloutsOneUnreadable(t *testing.T) {
	ing := newALBIngress("test-ingress", 80, "stable-service", "gone", false)
	managed := ingressutil.ManagedALBAnnotations{
		"gone":       ingressutil.ManagedALBAnnotation{albActionAnnotation("stable-service")},
		"unreadable": ingressutil.ManagedALBAnnotation{albActionAnnotation("other-service")},
	}
	ing.Annotations[ingressutil.ManagedAnnotations] = managed.String()
	ctrl, calls, enqueued := newFakeIngressController(t, ing, nil)
	ctrl.getRollout = func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error) {
		if name == "unreadable" {
			return nil, k8serrors.NewInternalError(errors.New("the API server is not well"))
		}
		return nil, k8serrors.NewNotFound(v1alpha1.Resource("rollouts"), name)
	}
	err := ctrl.syncIngress(context.Background(), "default/test-ingress")
	assert.True(t, k8serrors.IsInternalError(err), "the sync returned %v", err)
	assert.Empty(t, calls.Actions())
	assert.Empty(t, enqueued)
}
