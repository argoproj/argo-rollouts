package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/pkg/kubeclientmetrics"
)

const expectedKubernetesRequest = `# TYPE controller_clientset_k8s_request_total counter
controller_clientset_k8s_request_total{kind="Unknown",name="Unknown",namespace="Unknown",status_code="200",verb="Unknown"} 1
controller_clientset_k8s_request_total{kind="replicasets",name="N/A",namespace="default",status_code="200",verb="List"} 1`

func TestIncKubernetesRequest(t *testing.T) {
	config := newFakeServerConfig()
	metricsServ := NewMetricsServer(config)
	config.K8SRequestProvider.IncKubernetesRequest(kubeclientmetrics.ResourceInfo{
		Kind:       "replicasets",
		Namespace:  "default",
		Name:       "test",
		Verb:       kubeclientmetrics.List,
		StatusCode: 200,
	})
	config.K8SRequestProvider.IncKubernetesRequest(kubeclientmetrics.ResourceInfo{
		Verb:       kubeclientmetrics.Unknown,
		StatusCode: 200,
	})
	testHttpResponse(t, metricsServ.Handler, expectedKubernetesRequest, assert.Contains)
}

func TestIncKubernetesRequestDropsGeneratedNames(t *testing.T) {
	config := newFakeServerConfig()
	metricsServ := NewMetricsServer(config)
	for _, kind := range []string{"pods", "analysisruns", "experiments", "jobs"} {
		for _, name := range []string{kind + "-abc12", kind + "-def34"} {
			config.K8SRequestProvider.IncKubernetesRequest(kubeclientmetrics.ResourceInfo{
				Kind:       kind,
				Namespace:  "default",
				Name:       name,
				Verb:       kubeclientmetrics.Update,
				StatusCode: 200,
			})
		}
	}
	config.K8SRequestProvider.IncKubernetesRequest(kubeclientmetrics.ResourceInfo{
		Kind:       "rollouts",
		Namespace:  "default",
		Name:       "guestbook",
		Verb:       kubeclientmetrics.Update,
		StatusCode: 200,
	})
	expected := `controller_clientset_k8s_request_total{kind="analysisruns",name="N/A",namespace="default",status_code="200",verb="Update"} 2
controller_clientset_k8s_request_total{kind="experiments",name="N/A",namespace="default",status_code="200",verb="Update"} 2
controller_clientset_k8s_request_total{kind="jobs",name="N/A",namespace="default",status_code="200",verb="Update"} 2
controller_clientset_k8s_request_total{kind="pods",name="N/A",namespace="default",status_code="200",verb="Update"} 2
controller_clientset_k8s_request_total{kind="rollouts",name="guestbook",namespace="default",status_code="200",verb="Update"} 1`
	testHttpResponse(t, metricsServ.Handler, expected, assert.Contains)
}
