package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/metric"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func getKey(analysisRun *v1alpha1.AnalysisRun, t *testing.T) string {
	key, err := cache.DeletionHandlingMetaNamespaceKeyFunc(analysisRun)
	if err != nil {
		t.Errorf("Unexpected error getting key for analysisRun %v: %v", analysisRun.Name, err)
		return ""
	}
	return key
}

func TestNoReconcileForNotFoundAnalysisRun(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	ar := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: metav1.NamespaceDefault,
		},
	}
	f.run(getKey(ar, t))
}

func TestNoReconcileForAnalysisRunWithDeletionTimestamp(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	ar := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: metav1.NamespaceDefault,
		},
	}
	now := metav1.Now()
	ar.DeletionTimestamp = &now

	f.analysisRunLister = append(f.analysisRunLister, ar)
	f.objects = append(f.objects, ar)

	f.run(getKey(ar, t))
}

func TestFailedToCreateProviderError(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	ar := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.AnalysisRunSpec{
			Metrics: []v1alpha1.Metric{
				{
					Name: "metric1",
					Provider: v1alpha1.MetricProvider{
						Plugin: map[string]json.RawMessage{"mypluginns/myplugin": []byte(`{"invalid": "json"}`)},
					},
				},
			},
		},
	}
	f.analysisRunLister = append(f.analysisRunLister, ar)
	f.objects = append(f.objects, ar)

	c, i, k8sI := f.newController(noResyncPeriodFunc)
	c.newProvider = func(logCtx log.Entry, namespace string, metric v1alpha1.Metric) (metric.Provider, error) {
		return nil, fmt.Errorf("failed to create provider")
	}

	pi := f.expectPatchAnalysisRunAction(ar)

	f.runController(getKey(ar, t), true, false, c, i, k8sI)

	updatedAr := f.getPatchedAnalysisRun(pi)

	assert.Equal(t, v1alpha1.AnalysisPhaseError, updatedAr.Status.MetricResults[0].Measurements[0].Phase)
	assert.Equal(t, "failed to create provider", updatedAr.Status.MetricResults[0].Measurements[0].Message)
}

func TestRun(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	// make sure we can start and top the controller
	c, _, _ := f.newController(noResyncPeriodFunc)
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()
	go func() {
		time.Sleep(1000 * time.Millisecond)
		c.analysisRunWorkQueue.ShutDownWithDrain()
		cancel()
	}()
	c.Run(ctx, 1)
}
