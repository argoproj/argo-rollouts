//go:build e2e
// +build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/aws"
)

// GetTargetGroupBindingsByService of utils/aws against a real API server:
// it lists the TargetGroupBindings of the Service's namespace and returns
// those that name the Service and one of its ports, by number or by name, as
// the API server stored them. The rollout controller calls it to verify the
// target groups of an ALB. The unit table of the package
// (targetgroupbinding_logic_test.go) has which bindings are taken from a list
// it is given; this test has the list the API server answers with. The CRD is
// test/e2e/crds/targetgroupbinding.yaml, which nothing acts on.
func TestTargetGroupBindingsOfAServiceAreReadFromTheCluster(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	ns := s.Namespace()
	gvr, err := aws.GetTargetGroupBindingsGVR()
	require.NoError(t, err)
	bindings := s.DynamicClient().Resource(gvr).Namespace(ns)
	binding := func(name, service string, port intstr.IntOrString, targetType string) {
		t.Helper()
		spec := map[string]any{
			"targetGroupARN": "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/" + name + "/0123456789abcdef",
			"serviceRef":     map[string]any{"name": service, "port": port.String()},
		}
		if port.Type == intstr.Int {
			spec["serviceRef"].(map[string]any)["port"] = int64(port.IntVal)
		}
		if targetType != "" {
			spec["targetType"] = targetType
		}
		_, err := bindings.Create(s.Context, &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": gvr.GroupVersion().String(),
			"kind":       "TargetGroupBinding",
			"metadata":   map[string]any{"name": name},
			"spec":       spec,
		}}, metav1.CreateOptions{})
		require.NoError(t, err)
	}
	// The API server lists by name: the result is in this order.
	binding("a-by-number", "web", intstr.FromInt32(80), "ip")
	binding("b-another-service", "other", intstr.FromInt32(80), "ip")
	binding("c-by-name", "web", intstr.FromString("metrics"), "instance")
	binding("d-a-port-the-service-has-not", "web", intstr.FromInt32(8443), "")
	binding("e-without-a-target-type", "web", intstr.FromInt32(80), "")
	// The Service is not read: its name, namespace and ports are what the function is given.
	web := corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{
			{Name: "http", Port: 80},
			{Name: "metrics", Port: 9090},
		}},
	}

	found, err := aws.GetTargetGroupBindingsByService(s.Context, s.DynamicClient(), web)
	require.NoError(t, err)
	type seen struct {
		Name, ARN, Service, Port string
		TargetType               *aws.TargetType
	}
	var got []seen
	for _, tgb := range found {
		got = append(got, seen{tgb.Name, tgb.Spec.TargetGroupARN, tgb.Spec.ServiceRef.Name, tgb.Spec.ServiceRef.Port.String(), tgb.Spec.TargetType})
	}
	arn := func(name string) string {
		return "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/" + name + "/0123456789abcdef"
	}
	assert.Equal(t, []seen{
		{"a-by-number", arn("a-by-number"), "web", "80", ptr.To(aws.TargetType("ip"))},
		{"c-by-name", arn("c-by-name"), "web", "metrics", ptr.To(aws.TargetType("instance"))},
		{"e-without-a-target-type", arn("e-without-a-target-type"), "web", "80", nil},
	}, got)
	for _, tgb := range found {
		assert.Equal(t, ns, tgb.Namespace)
		assert.NotEmpty(t, tgb.UID, "the binding %s is not the one the API server stored", tgb.Name)
	}

	// A Service of another namespace: the bindings of this one are not listed for it.
	elsewhere := web.DeepCopy()
	elsewhere.Namespace = s.SecondNamespace()
	found, err = aws.GetTargetGroupBindingsByService(s.Context, s.DynamicClient(), *elsewhere)
	require.NoError(t, err)
	assert.Empty(t, found)

	// A LIST that the API server refuses is the error, and nothing is returned.
	const reader = "tgb-reader-without-rights"
	refused, err := aws.GetTargetGroupBindingsByService(s.Context, s.DynamicClientAs(reader), web)
	assert.True(t, k8serrors.IsForbidden(err), "%v", err)
	assert.Nil(t, refused)

	// What the code does. A binding in the namespace that does not decode,
	// here one whose port is neither a number nor a name, is an error for
	// every Service of the namespace, also one it does not name, and nothing
	// is returned.
	_, err = bindings.Create(s.Context, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": gvr.GroupVersion().String(),
		"kind":       "TargetGroupBinding",
		"metadata":   map[string]any{"name": "z-does-not-decode"},
		"spec": map[string]any{
			"targetGroupARN": arn("z-does-not-decode"),
			"serviceRef":     map[string]any{"name": "other", "port": map[string]any{"not": "a port"}},
		},
	}}, metav1.CreateOptions{})
	require.NoError(t, err)
	found, err = aws.GetTargetGroupBindingsByService(s.Context, s.DynamicClient(), web)
	assert.Error(t, err)
	assert.Nil(t, found)
}
