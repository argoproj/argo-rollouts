package analysis

import (
	"testing"

	"github.com/stretchr/testify/assert"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/util/workqueue"

	"github.com/argoproj/argo-rollouts/controller/metrics"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	"github.com/argoproj/argo-rollouts/utils/queue"
)

// newControllerForTest calls NewController with what it needs to return: no
// clientset, and informers that have none either and are never started.
func newControllerForTest(f *fixture, sharedSecretMode SharedSecretMode) *Controller {
	i := informers.NewSharedInformerFactory(nil, 0)
	k8sI := kubeinformers.NewSharedInformerFactory(nil, 0)
	return NewController(ControllerConfig{
		AnalysisRunInformer:  i.Argoproj().V1alpha1().AnalysisRuns(),
		JobInformer:          k8sI.Batch().V1().Jobs(),
		JobPodsInformer:      k8sI.Core().V1().Pods(),
		AnalysisRunWorkQueue: workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "AnalysisRuns"),
		MetricsServer: metrics.NewMetricsServer(metrics.ServerConfig{
			Addr:               "localhost:8080",
			K8SRequestProvider: &metrics.K8sRequestsCountProvider{},
		}),
		Recorder:                      eventLog{f: f},
		AnalysisSharedSecretNamespace: "shared",
		SharedSecretMode:              sharedSecretMode,
	})
}

// TestNewControllerSharedSecretMode: a mode that is not set, or not one the
// controller knows, becomes the strict one when the Controller is built, so
// that a mistake in the flag cannot open every Secret of the shared
// namespace to AnalysisRuns.
//
// The tests of resolveArgs use a Controller that the fixture puts together;
// this is the test that NewController does the same.
func TestNewControllerSharedSecretMode(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	for given, want := range map[SharedSecretMode]SharedSecretMode{
		"":                          SharedSecretModeLabelFilter,
		"NoSuchMode":                SharedSecretModeLabelFilter,
		SharedSecretModeLabelFilter: SharedSecretModeLabelFilter,
		SharedSecretModeAllSecrets:  SharedSecretModeAllSecrets,
	} {
		c := newControllerForTest(f, given)
		assert.Equal(t, want, c.sharedSecretMode, "mode %q", given)
		assert.Equal(t, "shared", c.analysisSharedSecretNamespace)
	}
}
