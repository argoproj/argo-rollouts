package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/cache"
	k8srecord "k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	"github.com/argoproj/argo-rollouts/metric"
	"github.com/argoproj/argo-rollouts/metricproviders/mocks"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	listers "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/queue"
	"github.com/argoproj/argo-rollouts/utils/record"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

var (
	noResyncPeriodFunc = func() time.Duration { return 0 }
)

type resyncFunc func() time.Duration

// fixture gives a test a Controller that has no clientset and no informer.
// What a sync needs from outside is replaced here:
//
//   - the metric provider is a mock;
//   - a run is looked up in analysisRunLister, the list of the fixture;
//   - the three calls to the API server (the read of a Secret, the status
//     patch of a run, the deletion of a run) are functions of the Controller
//     that the fixture sets: a Secret is found in secrets, a patch and a
//     deletion are written down in writes.
//
// The two clientset fields of the Controller stay nil. A sync that reached
// for one of them would dereference nil, which ends the test binary. A
// status patch that comes from a reconcile a test called directly, and not
// from a sync, fails the test. A read of a Secret that nobody expected is
// answered like any other and is not noticed; nor was it with the fake
// clientsets the fixture used to have.
//
// Events are logged the way the controller's recorder logs them, so a test
// that reads the log reads them too, and a requeue is counted under the key
// of the run. Both fail on a nil object, as the real ones do.
type fixture struct {
	t *testing.T

	// Objects to put in the store.
	analysisRunLister []*v1alpha1.AnalysisRun
	// Writes expected to happen on the API server, for runController.
	actions []apiWrite
	// Objects from here were preloaded into the fake clientset. Nothing reads
	// them now; the tests that fill it also fill analysisRunLister.
	objects []runtime.Object

	// writes are the patches and deletions the Controller asked for, in
	// order.
	writes []apiWrite
	// syncing is set while runController runs a sync.
	syncing bool
	// deleted lists the runs the Controller asked to be deleted, as
	// "namespace/name", in order.
	deleted []string
	// deleteErr is what the deletion of a run answers.
	deleteErr error
	// secrets is what the Controller's read of a Secret finds, by namespace
	// and name.
	secrets map[string]*corev1.Secret
	// events are the events the Controller recorded, as "reason: message".
	events []string

	// Acquire 'enqueuedObjectMutex' before accessing enqueuedObjects
	enqueuedObjects     map[string]int
	enqueuedObjectMutex sync.Mutex

	unfreezeTime func() error
	// fake provider
	provider *mocks.Provider

	// Reference to frozen now
	now time.Time
}

// apiWrite is one call of the Controller that changes something on the API
// server.
type apiWrite struct {
	verb      string // "patch" or "delete"
	namespace string
	name      string
	patch     []byte
}

func (w apiWrite) String() string {
	return fmt.Sprintf("%s analysisruns %s/%s %s", w.verb, w.namespace, w.name, w.patch)
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{}
	f.t = t
	f.objects = []runtime.Object{}
	f.enqueuedObjects = make(map[string]int)
	f.secrets = map[string]*corev1.Secret{}
	f.now = time.Now()
	timeutil.SetNowTimeFunc(func() time.Time {
		return f.now
	})
	f.unfreezeTime = func() error {
		timeutil.SetNowTimeFunc(time.Now)
		return nil
	}
	return f
}

func (f *fixture) Close() {
	f.unfreezeTime()
}

// addSecret makes a Secret one that the Controller finds.
func (f *fixture) addSecret(namespace string, secret *corev1.Secret) {
	f.secrets[namespace+"/"+secret.Name] = secret
}

// newController returns the Controller. The two other results were informer
// factories when the fixture had fake clientsets; they are kept, as nothing,
// so that the tests did not have to change.
func (f *fixture) newController(resync resyncFunc) (*Controller, any, any) {
	return f.newControllerWithSharedSecret(resync, "", DefaultSharedSecretMode)
}

// newControllerWithSharedSecret returns a Controller with the shared-secret
// settings of an administrator. The mode goes through the function that
// NewController normalises it with; that NewController does so is the
// subject of TestNewControllerSharedSecretMode.
func (f *fixture) newControllerWithSharedSecret(resync resyncFunc, sharedSecretNamespace string, sharedSecretMode SharedSecretMode) (*Controller, any, any) {
	f.provider = &mocks.Provider{}
	c := &Controller{
		analysisRunLister:    runStore{f: f},
		analysisRunWorkQueue: workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "AnalysisRuns"),
		// The server is not started: it is where a sync counts itself.
		metricsServer: metrics.NewMetricsServer(metrics.ServerConfig{
			Addr:               "localhost:8080",
			K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
		}),
		recorder:                      eventLog{f: f},
		resyncPeriod:                  resync(),
		analysisSharedSecretNamespace: sharedSecretNamespace,
		sharedSecretMode:              normalizeSharedSecretMode(sharedSecretMode),
		newProvider: func(logCtx log.Entry, namespace string, metric v1alpha1.Metric) (metric.Provider, error) {
			return f.provider, nil
		},
		getSecret: func(ctx context.Context, namespace, name string) (*corev1.Secret, error) {
			if secret, ok := f.secrets[namespace+"/"+name]; ok {
				return secret, nil
			}
			return nil, k8serrors.NewNotFound(schema.GroupResource{Resource: "secrets"}, name)
		},
		deleteAnalysisRun: func(ctx context.Context, namespace, name string) error {
			f.writes = append(f.writes, apiWrite{verb: "delete", namespace: namespace, name: name})
			f.deleted = append(f.deleted, namespace+"/"+name)
			return f.deleteErr
		},
		patchAnalysisRun: func(ctx context.Context, namespace, name string, patch []byte) error {
			if !f.syncing {
				// The status is written by the sync, after the reconcile. A
				// test that calls the reconcile itself must see no patch.
				f.t.Errorf("a run was patched outside a sync: %s/%s %s", namespace, name, patch)
			}
			f.writes = append(f.writes, apiWrite{verb: "patch", namespace: namespace, name: name, patch: patch})
			return nil
		},
	}
	c.enqueueAnalysis = func(obj any) {
		var key string
		var err error
		if key, err = cache.MetaNamespaceKeyFunc(obj); err != nil {
			panic(err)
		}

		f.enqueuedObjectMutex.Lock()
		defer f.enqueuedObjectMutex.Unlock()

		count, ok := f.enqueuedObjects[key]
		if !ok {
			count = 0
		}
		count++
		f.enqueuedObjects[key] = count
		c.analysisRunWorkQueue.Add(obj)
	}
	c.enqueueAnalysisAfter = func(obj any, duration time.Duration) {
		c.enqueueAnalysis(obj)
	}
	return c, nil, nil
}

func (f *fixture) run(analysisRunName string) {
	c, i, k8sI := f.newController(noResyncPeriodFunc)
	f.runController(analysisRunName, true, false, c, i, k8sI)
}

// runController runs one sync of the key and compares what the Controller
// asked the API server to change with the writes the test expects, in
// order. startInformers and the last two arguments had a meaning when the
// fixture had informers.
func (f *fixture) runController(analysisRunName string, startInformers bool, expectError bool, c *Controller, i any, k8sI any) *Controller {
	f.syncing = true
	err := c.syncHandler(context.Background(), analysisRunName)
	f.syncing = false
	if !expectError && err != nil {
		f.t.Errorf("error syncing analysisrun: %v", err)
	} else if expectError && err == nil {
		f.t.Error("expected error syncing analysisrun, got nil")
	}

	for i, write := range f.writes {
		if len(f.actions) < i+1 {
			f.t.Errorf("%d unexpected writes: %v", len(f.writes)-len(f.actions), f.writes[i:])
			break
		}
		expected := f.actions[i]
		if expected.verb != write.verb || expected.namespace != write.namespace || expected.name != write.name {
			f.t.Errorf("Expected\n\t%v\ngot\n\t%v", expected, write)
		}
	}
	if len(f.actions) > len(f.writes) {
		f.t.Errorf("%d expected writes did not occur: %v", len(f.actions)-len(f.writes), f.actions[len(f.writes):])
	}
	return c
}

// expectPatchAnalysisRunAction says that the sync is to patch the run, and
// returns the place of that patch among the writes.
func (f *fixture) expectPatchAnalysisRunAction(analysisRun *v1alpha1.AnalysisRun) int {
	len := len(f.actions)
	f.actions = append(f.actions, apiWrite{verb: "patch", namespace: analysisRun.Namespace, name: analysisRun.Name})
	return len
}

// getPatchedAnalysisRun returns the patch at that place among the writes, as
// the run it describes.
func (f *fixture) getPatchedAnalysisRun(index int) v1alpha1.AnalysisRun {
	if index >= len(f.writes) || f.writes[index].verb != "patch" {
		f.t.Fatalf("Expected a patch as write %d, have %v", index, f.writes)
	}
	ar := v1alpha1.AnalysisRun{}
	err := json.Unmarshal(f.writes[index].patch, &ar)
	if err != nil {
		panic(err)
	}
	return ar
}

// runStore is where the Controller looks a run up: the list of the fixture,
// in place of the cache of an informer.
type runStore struct {
	f         *fixture
	namespace string
}

func (s runStore) List(selector labels.Selector) ([]*v1alpha1.AnalysisRun, error) {
	var runs []*v1alpha1.AnalysisRun
	for _, run := range s.f.analysisRunLister {
		if (s.namespace == "" || run.Namespace == s.namespace) && selector.Matches(labels.Set(run.Labels)) {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

func (s runStore) AnalysisRuns(namespace string) listers.AnalysisRunNamespaceLister {
	return runStore{f: s.f, namespace: namespace}
}

func (s runStore) Get(name string) (*v1alpha1.AnalysisRun, error) {
	for _, run := range s.f.analysisRunLister {
		if run.Namespace == s.namespace && run.Name == name {
			return run, nil
		}
	}
	return nil, k8serrors.NewNotFound(v1alpha1.Resource("analysisrun"), name)
}

// eventLog is the event recorder of the fixture. It keeps what was recorded
// and logs it as the recorder of the controller does (utils/record), without
// the clientset that one is built on.
type eventLog struct {
	f *fixture
}

func (e eventLog) Eventf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.record(object, opts.EventType == corev1.EventTypeWarning, opts, messageFmt, args...)
}

func (e eventLog) Warnf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	opts.EventType = corev1.EventTypeWarning
	e.record(object, true, opts, messageFmt, args...)
}

func (e eventLog) K8sRecorder() k8srecord.EventRecorder { return nil }

func (e eventLog) record(object runtime.Object, warn bool, opts record.EventOptions, messageFmt string, args ...any) {
	if object == nil || reflect.ValueOf(object).IsNil() {
		panic("an event about no object: " + opts.EventReason)
	}
	e.f.events = append(e.f.events, opts.EventReason+": "+fmt.Sprintf(messageFmt, args...))
	logCtx := logutil.WithObject(object)
	if opts.EventReason != "" {
		logCtx = logCtx.WithField("event_reason", opts.EventReason)
	}
	logFn := logCtx.Infof
	if warn {
		logFn = logCtx.Warnf
	}
	logFn(messageFmt, args...)
}
