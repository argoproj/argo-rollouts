package rollout

// Tests of the few places where the Rollout controller asks the cluster for
// something on its own, outside a traffic router, with a client that has no
// cluster: every request is kept and answered with an error. What is
// asserted is which request is made, and what the caller makes of the error.
// What a cluster answers is tested in test/e2e.

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/argoproj/argo-rollouts/utils/annotations"
)

// noCluster is the transport of a client of client-go in a test without a
// cluster. It keeps the method and the path of every request and answers
// each with an error.
type noCluster struct {
	mu       sync.Mutex
	requests []string
}

func (n *noCluster) RoundTrip(req *http.Request) (*http.Response, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.requests = append(n.requests, req.Method+" "+req.URL.Path)
	return nil, errors.New("no cluster in this test")
}

// take returns the requests since the last call, and forgets them.
func (n *noCluster) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	requests := n.requests
	n.requests = nil
	return requests
}

func (n *noCluster) config() *rest.Config {
	return &rest.Config{Host: "https://no-cluster.invalid", Transport: n}
}

// TestTargetGroupReadsAskTheCluster: the verification of target groups reads
// the TargetGroupBindings of the namespace of the Service and the Endpoints
// of the Service, through the clients the controller is built with, and
// hands on the error of a read.
func TestTargetGroupReadsAskTheCluster(t *testing.T) {
	asked := &noCluster{}
	dynamicClient, err := dynamic.NewForConfig(asked.config())
	require.NoError(t, err)
	kubeClient, err := kubernetes.NewForConfig(asked.config())
	require.NoError(t, err)
	svc := corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "active"}}

	bindings, err := targetGroupBindingsReader(dynamicClient)(context.Background(), svc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no cluster in this test")
	assert.Nil(t, bindings)
	assert.Equal(t, []string{"GET /apis/elbv2.k8s.aws/v1beta1/namespaces/shop/targetgroupbindings"}, asked.take())

	endpoints, err := endpointsReader(kubeClient)(context.Background(), &svc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no cluster in this test")
	assert.Empty(t, endpoints.Subsets)
	assert.Equal(t, []string{"GET /api/v1/namespaces/shop/endpoints/active"}, asked.take())
}

// TestCanaryStagesHandOnTheErrorOfTheirSync: each of the first two stages of
// the canary pipeline makes the sync of the revision itself, and when the
// write of that sync fails, the stage ends the pass with that error, without
// a status, and with the new ReplicaSet the context had.
func TestCanaryStagesHandOnTheErrorOfTheirSync(t *testing.T) {
	// behind is a new ReplicaSet whose revision is not that of the Rollout yet, so that the sync has
	// something to write.
	behind := func(v *routedVersions) { v.sets[1].Annotations[annotations.RevisionAnnotation] = "1" }
	// templateChanged is the Rollout before the first status of its new pod template.
	templateChanged := func(v *routedVersions) { v.ro.Status.CurrentPodHash = v.hash(1) }
	for name, test := range map[string]struct {
		changes []func(v *routedVersions)
		stage   func(c *rolloutContext) stageResult
	}{
		"the first stage, for a pod template that has changed": {[]func(v *routedVersions){behind, templateChanged}, canaryStageSyncRevisionOnChange},
		"the second stage": {[]func(v *routedVersions){behind}, canaryStageSyncReplicaSets},
	} {
		t.Run(name, func(t *testing.T) {
			asked := &noCluster{}
			kubeClient, err := kubernetes.NewForConfig(asked.config())
			require.NoError(t, err)
			v := routedCanaryAt(10, tenThenPause, 0, pods{10, 10}, pods{1, 1})
			for _, change := range test.changes {
				change(v)
			}
			c, _ := passContext(t, v.ro, v.sets)
			c.kubeclientset = kubeClient
			newRS := c.newRS
			require.NotNil(t, newRS)

			result := test.stage(c)

			assert.Equal(t, stageStopNoStatus, result.outcome)
			require.Error(t, result.err)
			assert.Contains(t, result.err.Error(), "error updating replicaset in updateReplicaSet "+newRS.Name)
			assert.Contains(t, result.err.Error(), "no cluster in this test")
			assert.Same(t, newRS, c.newRS, "the context has another new ReplicaSet after the sync that failed")
			assert.Equal(t, []string{"PUT /apis/apps/v1/namespaces/" + newRS.Namespace + "/replicasets/" + newRS.Name}, asked.take())
		})
	}
}
