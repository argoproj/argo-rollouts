package ingress

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	kubectlutil "k8s.io/kubectl/pkg/cmd/util"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions/rollouts/v1alpha1"
	controllerutil "github.com/argoproj/argo-rollouts/utils/controller"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

const (
	// ingressIndexName is the index by which Ingress resources are cached
	ingressIndexName = "byIngress"
)

// ControllerConfig describes the data required to instantiate a new ingress controller
type ControllerConfig struct {
	Client            kubernetes.Interface
	Argoprojclientset clientset.Interface
	IngressWrap       *ingressutil.IngressWrap
	IngressWorkQueue  workqueue.RateLimitingInterface

	RolloutsInformer informers.RolloutInformer
	RolloutWorkQueue workqueue.RateLimitingInterface

	MetricsServer *metrics.MetricsServer
	ALBClasses    []string
	NGINXClasses  []string
}

// Controller describes an ingress controller
type Controller struct {
	client            kubernetes.Interface
	argoprojclientset clientset.Interface
	rolloutsIndexer   cache.Indexer
	ingressWrapper    IngressWrapper
	ingressWorkqueue  workqueue.RateLimitingInterface

	metricServer   *metrics.MetricsServer
	enqueueRollout func(obj any)
	// getRollout reads a Rollout from the API server. NewController sets it;
	// it is a field so that a test can put a function of its own in its place.
	getRollout   func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error)
	albClasses   []string
	nginxClasses []string
}

type IngressWrapper interface {
	GetCached(namespace, name string) (*ingressutil.Ingress, error)
	Update(ctx context.Context, namespace string, ingress *ingressutil.Ingress) (*ingressutil.Ingress, error)
}

// rolloutsByIngressIndexers is the index the controller keeps of the Rollouts
// in its cache: by the Ingresses each of them names.
func rolloutsByIngressIndexers() cache.Indexers {
	return cache.Indexers{
		ingressIndexName: func(obj any) ([]string, error) {
			if ro := unstructuredutil.ObjectToRollout(obj); ro != nil {
				return ingressutil.GetRolloutIngressKeys(ro), nil
			}
			return []string{}, nil
		},
	}
}

// NewController returns a new ingress controller
func NewController(cfg ControllerConfig) *Controller {

	controller := &Controller{
		client:            cfg.Client,
		argoprojclientset: cfg.Argoprojclientset,
		rolloutsIndexer:   cfg.RolloutsInformer.Informer().GetIndexer(),
		ingressWrapper:    cfg.IngressWrap,

		ingressWorkqueue: cfg.IngressWorkQueue,
		metricServer:     cfg.MetricsServer,
		albClasses:       cfg.ALBClasses,
		nginxClasses:     cfg.NGINXClasses,
	}

	kubectlutil.CheckErr(cfg.RolloutsInformer.Informer().AddIndexers(rolloutsByIngressIndexers()))

	cfg.IngressWrap.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			controllerutil.Enqueue(obj, cfg.IngressWorkQueue)
		},
		UpdateFunc: func(oldObj, newObj any) {
			controllerutil.Enqueue(newObj, cfg.IngressWorkQueue)
		},
		DeleteFunc: func(obj any) {
			controllerutil.Enqueue(obj, cfg.IngressWorkQueue)
		},
	})
	controller.enqueueRollout = func(obj any) {
		controllerutil.EnqueueRateLimited(obj, cfg.RolloutWorkQueue)
	}
	controller.getRollout = func(ctx context.Context, namespace, name string) (*v1alpha1.Rollout, error) {
		return controller.argoprojclientset.ArgoprojV1alpha1().Rollouts(namespace).Get(ctx, name, metav1.GetOptions{})
	}

	return controller
}

// Run starts the controller threads
func (c *Controller) Run(ctx context.Context, threadiness int) error {
	log.Info("Starting Ingress workers")
	wg := sync.WaitGroup{}
	for i := 0; i < threadiness; i++ {
		wg.Add(1)
		go wait.Until(func() {
			controllerutil.RunWorker(ctx, c.ingressWorkqueue, logutil.IngressKey, c.syncIngress, c.metricServer)
			wg.Done()
			log.Debug("Ingress worker has stopped")
		}, time.Second, ctx.Done())
	}

	log.Info("Started Ingress workers")
	<-ctx.Done()
	wg.Wait()
	log.Info("All ingress workers have stopped")

	return nil
}

// syncIngress queues all rollouts referencing the Ingress for reconciliation
func (c *Controller) syncIngress(ctx context.Context, key string) error {
	namespace, name, err := cache.SplitMetaNamespaceKey(key)
	if err != nil {
		return err
	}
	ingress, err := c.ingressWrapper.GetCached(namespace, name)
	if err != nil {
		if !errors.IsNotFound(err) {
			// Unknown error occurred
			return err
		}

		if !strings.HasSuffix(name, ingressutil.CanaryIngressSuffix) {
			// a primary ingress was deleted, simply ignore the event
			log.WithField(logutil.IngressKey, key).Warn("primary ingress has been deleted")
			return nil
		}
		// A canary Ingress was deleted. The Rollouts that name it make it again when they reconcile, and
		// nothing else tells them. The class of the Ingress is not known any more; an Ingress that merely
		// has the suffix of a canary Ingress is among no Rollout's Ingresses.
		rollouts, err := c.getRolloutsByIngress(namespace, name)
		if err != nil {
			return err
		}
		for i := range rollouts {
			c.enqueueRollout(rollouts[i])
		}
		return nil
	}
	rollouts, err := c.getRolloutsByIngress(ingress.GetNamespace(), ingress.GetName())
	if err != nil {
		return nil
	}
	class := ingress.GetClass()
	switch {
	case hasClass(c.albClasses, class):
		return c.syncALBIngress(ingress, rollouts)
	case hasClass(c.nginxClasses, class):
		return c.syncNginxIngress(name, namespace, rollouts)
	default:
		return nil
	}
}

func hasClass(classes []string, class string) bool {
	for _, str := range classes {
		if str == class {
			return true
		}
	}
	return false
}

func (c *Controller) syncNginxIngress(name, namespace string, rollouts []*v1alpha1.Rollout) error {
	for i := range rollouts {
		// reconciling the Rollout will ensure the canaryIngress is updated or created
		c.enqueueRollout(rollouts[i])
	}
	return nil
}

// rolloutManagesIngress asks the API server whether a Rollout exists and names the Ingress. It is for a Rollout
// that an Ingress names as its manager and that is not among the Rollouts the controller has in its cache for
// the Ingress: a controller with an instance ID has only the Rollouts of that ID in its cache, and the Rollout
// may be another controller's. A Rollout that does not exist manages nothing. Any other error of the read,
// "forbidden" among them, is returned: then it is not known.
func (c *Controller) rolloutManagesIngress(ctx context.Context, ingress *ingressutil.Ingress, rolloutName string) (bool, error) {
	rollout, err := c.getRollout(ctx, ingress.GetNamespace(), rolloutName)
	if err != nil {
		if errors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	ingressKey := fmt.Sprintf("%s/%s", ingress.GetNamespace(), ingress.GetName())
	for _, key := range ingressutil.GetRolloutIngressKeys(rollout) {
		if key == ingressKey {
			return true, nil
		}
	}
	return false, nil
}

// getRolloutsByIngress returns all rollouts which are referencing specified ingress
func (c *Controller) getRolloutsByIngress(namespace string, ingressName string) ([]*v1alpha1.Rollout, error) {
	objs, err := c.rolloutsIndexer.ByIndex(ingressIndexName, fmt.Sprintf("%s/%s", namespace, ingressName))
	if err != nil {
		return nil, err
	}
	var rollouts []*v1alpha1.Rollout
	for _, obj := range objs {
		if ro := unstructuredutil.ObjectToRollout(obj); ro != nil {
			rollouts = append(rollouts, ro)
		}
	}
	return rollouts, nil
}
