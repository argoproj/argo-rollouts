package metrics

import (
	"strconv"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/argoproj/pkg/kubeclientmetrics"
)

const (
	clientsetMetricsNamespace = "controller_clientset"
)

// unboundedNameKinds are kinds whose object names are generated per revision or per run.
// Keeping their names as a label value would add a new series for every object, forever.
var unboundedNameKinds = map[string]bool{
	"events":       true,
	"replicasets":  true,
	"pods":         true,
	"analysisruns": true,
	"experiments":  true,
	"jobs":         true,
}

type K8sRequestsCountProvider struct {
	k8sRequestsCount *prometheus.CounterVec
}

func (f *K8sRequestsCountProvider) MustRegister(registerer prometheus.Registerer) {
	f.k8sRequestsCount = MetricK8sRequestTotal
	registerer.MustRegister(f.k8sRequestsCount)
}

// IncKubernetesRequest increments the kubernetes client counter
func (m *K8sRequestsCountProvider) IncKubernetesRequest(resourceInfo kubeclientmetrics.ResourceInfo) error {
	name := resourceInfo.Name
	namespace := resourceInfo.Namespace
	kind := resourceInfo.Kind
	statusCode := strconv.Itoa(resourceInfo.StatusCode)
	if resourceInfo.Verb == kubeclientmetrics.List || unboundedNameKinds[kind] {
		name = "N/A"
	}
	if resourceInfo.Verb == kubeclientmetrics.Unknown {
		namespace = "Unknown"
		name = "Unknown"
		kind = "Unknown"
	}
	if m.k8sRequestsCount != nil {
		m.k8sRequestsCount.WithLabelValues(kind, namespace, name, string(resourceInfo.Verb), statusCode).Inc()
	}
	return nil
}
