package analysis

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestSecretReadErrorIsRetried: a read of a Secret that fails says nothing
// about the Secret. The run is left as it was, nothing is measured, and the
// reconcile returns an error, which makes the work queue try again. When the
// read works the run goes on. A Secret that is not there is an answer, and
// ends the run as before.
func TestSecretReadErrorIsRetried(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "token", Namespace: metav1.NamespaceDefault},
		Data:       map[string][]byte{"value": []byte("x")},
	}
	run := &v1alpha1.AnalysisRun{
		ObjectMeta: metav1.ObjectMeta{Name: "run", Namespace: metav1.NamespaceDefault},
		Spec: v1alpha1.AnalysisRunSpec{
			Args: []v1alpha1.Argument{{
				Name:      "token",
				ValueFrom: &v1alpha1.ValueFrom{SecretKeyRef: &v1alpha1.SecretKeyRef{Name: "token", Key: "value"}},
			}},
			Metrics: []v1alpha1.Metric{{
				Name:     "check",
				Provider: v1alpha1.MetricProvider{Web: &v1alpha1.WebMetric{URL: "http://example.invalid/{{args.token}}"}},
			}},
		},
	}
	f.provider.On("Run", mock.Anything, mock.Anything, mock.Anything).Return(newMeasurement(v1alpha1.AnalysisPhaseSuccessful))
	f.provider.On("GetMetadata", mock.Anything, mock.Anything).Return(map[string]string{}, nil)

	// The read fails.
	readSecret := c.getSecret
	c.getSecret = func(context.Context, string, string) (*corev1.Secret, error) {
		return nil, k8serrors.NewInternalError(errors.New("the API server is not well"))
	}
	newRun, err := c.reconcile(run)
	require.Error(t, err)
	var readErr *secretReadError
	assert.True(t, errors.As(err, &readErr), "the error is not the one of a failed read: %v", err)
	assert.Contains(t, err.Error(), "the API server is not well")
	assert.Equal(t, run.Status, newRun.Status, "the status of the run was changed")
	f.provider.AssertNotCalled(t, "Run", mock.Anything, mock.Anything, mock.Anything)
	require.Len(t, f.events, 1)
	assert.True(t, strings.HasPrefix(f.events[0], "SecretReadFailed: "), f.events[0])

	// The Secret is not there: the run can do nothing about that, and ends.
	c.getSecret = readSecret
	newRun, err = c.reconcile(run)
	require.NoError(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseError, newRun.Status.Phase)
	assert.Contains(t, newRun.Status.Message, "secret token not found")

	// The Secret is there and the read works: the run measures.
	f.addSecret(metav1.NamespaceDefault, secret)
	newRun, err = c.reconcile(run)
	require.NoError(t, err)
	assert.Equal(t, v1alpha1.AnalysisPhaseSuccessful, newRun.Status.Phase)
	f.provider.AssertNumberOfCalls(t, "Run", 1)
}
