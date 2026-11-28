package controller

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"

	"errors"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"

	log "github.com/sirupsen/logrus"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

// processNextWatchObj will process a single object from the watch by seeing if
// that object is in an index and enqueueing the value object from the indexer
func processNextWatchObj(watchEvent watch.Event, queue workqueue.RateLimitingInterface, indexer cache.Indexer, index string) {
	obj := watchEvent.Object
	acc, err := meta.Accessor(obj)
	if err != nil {
		log.Errorf("Error processing object from watch: %v", err)
		return
	}
	objsToEnqueue, err := indexer.ByIndex(index, fmt.Sprintf("%s/%s", acc.GetNamespace(), acc.GetName()))
	if err != nil {
		log.Errorf("Cannot process indexer: %s", err.Error())
		return
	}
	for i := range objsToEnqueue {
		Enqueue(objsToEnqueue[i], queue)
	}
}

// WatchResource is a long-running function that will continually call the
// processNextWatchObj function in order to watch changes on a resource kind
// and enqueue a different resources kind that interact with them
func WatchResource(client dynamic.Interface, namespace string, gvk schema.GroupVersionResource, queue workqueue.RateLimitingInterface, indexer cache.Indexer, index string) error {
	ctx := context.TODO()
	log.Infof("Starting watch on resource '%s'", gvk.Resource)
	var watchI watch.Interface
	var err error
	if namespace == metav1.NamespaceAll {
		watchI, err = client.Resource(gvk).Watch(ctx, metav1.ListOptions{})
	} else {
		watchI, err = client.Resource(gvk).Namespace(namespace).Watch(ctx, metav1.ListOptions{})
	}

	if err != nil {
		log.Warningf("Error with watch: %v", err)
		return err
	}
	for watchEvent := range watchI.ResultChan() {
		processNextWatchObj(watchEvent, queue, indexer, index)
	}
	return nil
}

// WatchResourceWithExponentialBackoff creates a watch for the gvk provided. If there are any error,
// the function will rety again using exponential backoff. It starts at 1 second wait, and wait afterwards
// increases by a factor of 2 and caps at 5 minutes.
func WatchResourceWithExponentialBackoff(stopCh <-chan struct{}, client dynamic.Interface, namespace string, gvk schema.GroupVersionResource, queue workqueue.RateLimitingInterface, indexer cache.Indexer, index string) {
	backoff := wait.Backoff{
		Duration: 1 * time.Second,
		Cap:      5 * time.Minute,
		Factor:   float64(2),
		Steps:    10,
	}
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		err := WatchResource(client, namespace, gvk, queue, indexer, index)
		if err == nil {
			backoff = wait.Backoff{
				Duration: 1 * time.Second,
				Cap:      5 * time.Minute,
				Factor:   float64(2),
				Steps:    10,
			}
			continue
		}
		time.Sleep(backoff.Step())
	}
}

// RunWorker is a long-running function that will continually call the
// processNextWorkItem function in order to read and process a message on the
// workqueue.
func RunWorker(ctx context.Context, workqueue workqueue.RateLimitingInterface, objType string, syncHandler func(context.Context, string) error, metricServer metrics.MetricsRecorder) {
	for processNextWorkItem(ctx, workqueue, objType, syncHandler, metricServer) {
	}
}

var StaleCacheError = errors.New("stale cache, requeuing item")

// StaleCacheRequeueDelay is how long to wait before retrying when the informer cache
// hasn't yet observed our previous write.
const StaleCacheRequeueDelay = 100 * time.Millisecond

const (
	// requeuesWorthALookAfterRecovery is the number of rate-limited adds of a key from which
	// on the back-off of the queue is long enough to matter: with the 1ms base delay of the
	// queues the controllers use, the tenth add in a row waits about a second, and the
	// fourteenth the maximum of ten.
	requeuesWorthALookAfterRecovery = 10

	// RecoveryRequeueDelay is how long after such a streak has ended in a successful sync the
	// key is synced once more.
	RecoveryRequeueDelay = 100 * time.Millisecond
)

// processNextWorkItem will read a single work item off the workqueue and
// attempt to process it, by calling the syncHandler.
func processNextWorkItem(ctx context.Context, workqueue workqueue.RateLimitingInterface, objType string, syncHandler func(context.Context, string) error, metricsServer metrics.MetricsRecorder) bool {
	obj, shutdown := workqueue.Get()

	if shutdown {
		return false
	}

	// We wrap this block in a func so we can defer c.workqueue.Done.
	err := func(obj any) error {
		// We call Done here so the workqueue knows we have finished
		// processing this item. We also must remember to call Forget if we
		// do not want this work item being re-queued. For example, we do
		// not call Forget if a transient error occurs, instead the item is
		// put back on the workqueue and attempted again after a back-off
		// period.
		defer workqueue.Done(obj)
		var key string
		var ok bool
		// We expect strings to come off the workqueue. These are of the
		// form namespace/name. We do this as the delayed nature of the
		// workqueue means the items in the informer cache may actually be
		// more up to date that when the item was initially put onto the
		// workqueue.
		if key, ok = obj.(string); !ok {
			// As the item in the workqueue is actually invalid, we call
			// Forget here else we'd go into a loop of attempting to
			// process a work item that is invalid.
			workqueue.Forget(obj)
			runtime.HandleError(fmt.Errorf("expected string in workqueue but got %#v", obj))
			return nil
		}
		namespace, name, err := cache.SplitMetaNamespaceKey(key)
		logCtx := log.WithField(objType, name).WithField(logutil.NamespaceKey, namespace)
		if err != nil {
			return err
		}
		runSyncHandler := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					logCtx.Errorf("Recovered from panic: %+v\n%s", r, debug.Stack())
					err = fmt.Errorf("Recovered from Panic")
				}
			}()
			return syncHandler(ctx, key)
		}
		// Run the syncHandler, passing it the namespace/name string of the
		// Rollout resource to be synced.
		if err := runSyncHandler(); err != nil {
			if errors.Is(err, StaleCacheError) {
				workqueue.AddAfter(key, StaleCacheRequeueDelay)
				logCtx.Infof("requeuing %s due to stale cache after %s, key %q", objType, StaleCacheRequeueDelay, key)
				return nil
			}
			logCtx.Errorf("%s syncHandler error: %v", objType, err)
			// Not every worker has a metrics server: the Istio DestinationRule
			// worker runs without one.
			if metricsServer != nil {
				metricsServer.IncError(namespace, name, objType)
			}
			if k8serrors.IsNotFound(err) {
				workqueue.Forget(obj)
				return nil
			}
			// Put the item back on
			// the workqueue to handle any transient errors.
			workqueue.AddRateLimited(key)

			logCtx.Infof("%s syncHandler queue retries: %v : key \"%v\"", objType, workqueue.NumRequeues(key), key)
			return err
		}
		// Finally, if no error occurs we Forget this item so it does not
		// get queued again until another change happens.
		requeues := workqueue.NumRequeues(key)
		workqueue.Forget(obj)
		if requeues >= requeuesWorthALookAfterRecovery {
			// The sync succeeded after a streak of retries. Change events are added to the
			// queue rate-limited as well, with the same counter: an event that arrived during
			// this sync, such as the one for the status it just wrote, was given the back-off
			// of the streak and is still waiting, up to ten seconds, although Forget has reset
			// the counter since. Nothing else may come for this key if what happens next is up
			// to the controller. Look again soon; the queue keeps the earlier of two delays.
			workqueue.AddAfter(key, RecoveryRequeueDelay)
		}
		return nil
	}(obj)

	if err != nil {
		runtime.HandleError(err)
		return true
	}

	return true
}

// metaNamespaceKeyFunc is a wrapper around cache.MetaNamespaceKeyFunc but also accepts strings
func metaNamespaceKeyFunc(obj any) (string, error) {
	if objStr, ok := obj.(string); ok {
		obj = cache.ExplicitKey(objStr)
	}
	return cache.MetaNamespaceKeyFunc(obj)
}

func Enqueue(obj any, q workqueue.RateLimitingInterface) {
	var key string
	var err error
	if key, err = metaNamespaceKeyFunc(obj); err != nil {
		runtime.HandleError(err)
		return
	}
	q.Add(key)
}

func EnqueueAfter(obj any, duration time.Duration, q workqueue.RateLimitingInterface) {
	var key string
	var err error
	if key, err = metaNamespaceKeyFunc(obj); err != nil {
		runtime.HandleError(err)
		return
	}
	q.AddAfter(key, duration)
}

func EnqueueRateLimited(obj any, q workqueue.RateLimitingInterface) {
	var key string
	var err error
	if key, err = metaNamespaceKeyFunc(obj); err != nil {
		runtime.HandleError(err)
		return
	}
	q.AddRateLimited(key)
}

// EnqueueParentObject will take any resource implementing metav1.Object and attempt
// to find the ownerType resource that 'owns' it. It does this by looking at the
// objects metadata.ownerReferences field for an appropriate OwnerReference.
// It then enqueues that ownerType resource to be processed. If the object does not
// have an appropriate OwnerReference, it will simply be skipped.
// This function assumes parent object is in the same namespace as the child
func EnqueueParentObject(obj any, ownerType string, enqueue func(obj any), parentGetter ...func(any) (*metav1.OwnerReference, string)) {
	var object metav1.Object
	var ok bool
	if object, ok = obj.(metav1.Object); !ok {
		tombstone, ok := obj.(cache.DeletedFinalStateUnknown)
		if !ok {
			runtime.HandleError(fmt.Errorf("error decoding object, invalid type"))
			return
		}
		object, ok = tombstone.Obj.(metav1.Object)
		if !ok {
			runtime.HandleError(fmt.Errorf("error decoding object tombstone, invalid type"))
			return
		}
		log.Infof("Recovered deleted object '%s' from tombstone", object.GetName())
	}

	var (
		ownerRef  *metav1.OwnerReference
		namespace string
	)

	if len(parentGetter) > 0 {
		ownerRef, namespace = parentGetter[0](obj)
	} else {
		ownerRef = metav1.GetControllerOf(object)
	}

	if ownerRef != nil {
		// If this object is not owned by the ownerType, we should not do anything more with it.
		if ownerRef.Kind != ownerType {
			return
		}
		// if namespace not set by parentGetter use object namespace
		if namespace == "" {
			namespace = object.GetNamespace()
		}
		parent := cache.ExplicitKey(namespace + "/" + ownerRef.Name)
		log.Infof("Enqueueing parent of %s/%s: %s %s", namespace, object.GetName(), ownerRef.Kind, parent)
		enqueue(parent)
	}
}

// InstanceIDRequirement returns the label requirement to filter against a controller instance (or not)
func InstanceIDRequirement(instanceID string) labels.Requirement {
	var instanceIDReq *labels.Requirement
	var err error
	if instanceID != "" {
		instanceIDReq, err = labels.NewRequirement(v1alpha1.LabelKeyControllerInstanceID, selection.Equals, []string{instanceID})
	} else {
		instanceIDReq, err = labels.NewRequirement(v1alpha1.LabelKeyControllerInstanceID, selection.DoesNotExist, nil)
	}
	if err != nil {
		panic(err)
	}
	return *instanceIDReq
}
