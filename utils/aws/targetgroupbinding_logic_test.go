package aws

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

// TestTargetGroupBindingsOfAService: which of the TargetGroupBindings of the
// namespace of a Service are those of the Service, and what is read of each.
// That they are listed in the namespace of the Service, at the API version
// the controller is told, is in rollout:TestTargetGroupReadsAskTheCluster.
func TestTargetGroupBindingsOfAService(t *testing.T) {
	// binding is a TargetGroupBinding as the API server lists it; port is its
	// YAML, a number or a name.
	binding := func(name, service, port, targetType string) unstructured.Unstructured {
		return *unstructuredutil.StrToUnstructuredUnsafe(fmt.Sprintf(`
apiVersion: elbv2.k8s.aws/v1beta1
kind: TargetGroupBinding
metadata:
  name: %s
  namespace: default
spec:
  serviceRef:
    name: %s
    port: %s
  targetGroupARN: arn::%s
  targetType: %s
`, name, service, port, name, targetType))
	}
	// decoded is what binding comes back as.
	decoded := func(name, service string, port intstr.IntOrString, targetType TargetType) TargetGroupBinding {
		return TargetGroupBinding{
			TypeMeta:   metav1.TypeMeta{APIVersion: "elbv2.k8s.aws/v1beta1", Kind: "TargetGroupBinding"},
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: TargetGroupBindingSpec{
				TargetGroupARN: "arn::" + name,
				TargetType:     ptr.To(targetType),
				ServiceRef:     ServiceReference{Name: service, Port: port},
			},
		}
	}
	service := func(ports ...corev1.ServicePort) corev1.Service {
		return corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "active", Namespace: metav1.NamespaceDefault},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{}, Ports: ports},
		}
	}
	port80 := corev1.ServicePort{Protocol: "TCP", Port: 80, TargetPort: intstr.FromInt(80)}
	namedFoo := corev1.ServicePort{Protocol: "TCP", Name: "foo", TargetPort: intstr.FromInt(80)}
	http := corev1.ServicePort{Protocol: "TCP", Name: "http", Port: 80, TargetPort: intstr.FromInt(8080)}
	metrics := corev1.ServicePort{Protocol: "TCP", Name: "metrics", Port: 9090, TargetPort: intstr.FromInt(9090)}

	tests := []struct {
		name    string
		items   []unstructured.Unstructured
		svc     corev1.Service
		want    []TargetGroupBinding
		wantErr string
	}{
		{
			name:  "a binding to the port of the Service by its number",
			items: []unstructured.Unstructured{binding("active", "active", "80", "ip")},
			svc:   service(port80),
			want:  []TargetGroupBinding{decoded("active", "active", intstr.FromInt32(80), TargetTypeIP)},
		},
		{
			name:  "a binding to the port of the Service by its name",
			items: []unstructured.Unstructured{binding("active", "active", "foo", "instance")},
			svc:   service(namedFoo),
			want:  []TargetGroupBinding{decoded("active", "active", intstr.FromString("foo"), TargetTypeInstance)},
		},
		{
			name:  "a binding to the second port of the Service, by number and by name",
			items: []unstructured.Unstructured{binding("by-number", "active", "9090", "ip"), binding("by-name", "active", "metrics", "ip")},
			svc:   service(http, metrics),
			want:  []TargetGroupBinding{decoded("by-number", "active", intstr.FromInt32(9090), TargetTypeIP), decoded("by-name", "active", intstr.FromString("metrics"), TargetTypeIP)},
		},
		{
			name:  "a binding of another Service is left out",
			items: []unstructured.Unstructured{binding("preview", "preview", "80", "ip"), binding("active", "active", "80", "ip")},
			svc:   service(port80),
			want:  []TargetGroupBinding{decoded("active", "active", intstr.FromInt32(80), TargetTypeIP)},
		},
		{
			name:  "a binding to a port number that the Service does not have is left out",
			items: []unstructured.Unstructured{binding("other-port", "active", "8080", "ip")},
			svc:   service(http, metrics),
		},
		{
			name:  "a binding to a port name that the Service does not have is left out",
			items: []unstructured.Unstructured{binding("other-name", "active", "grpc", "ip")},
			svc:   service(http, metrics),
		},
		{
			name:  "a binding by number to a port of the Service that only has a name is left out",
			items: []unstructured.Unstructured{binding("by-number", "active", "80", "ip")},
			svc:   service(namedFoo),
		},
		{
			name:  "a binding whose port is the number of a port of the Service written as text is left out: a text is a name",
			items: []unstructured.Unstructured{binding("as-text", "active", `"80"`, "ip")},
			svc:   service(port80),
		},
		{
			name:  "a binding to a number that two ports of the Service have comes once",
			items: []unstructured.Unstructured{binding("active", "active", "80", "ip")},
			svc:   service(port80, http),
			want:  []TargetGroupBinding{decoded("active", "active", intstr.FromInt32(80), TargetTypeIP)},
		},
		{
			name:  "the bindings of the Service come in the order of the list",
			items: []unstructured.Unstructured{binding("b", "active", "80", "ip"), binding("other", "preview", "80", "ip"), binding("a", "active", "http", "instance"), binding("c", "active", "80", "ip")},
			svc:   service(http),
			want:  []TargetGroupBinding{decoded("b", "active", intstr.FromInt32(80), TargetTypeIP), decoded("a", "active", intstr.FromString("http"), TargetTypeInstance), decoded("c", "active", intstr.FromInt32(80), TargetTypeIP)},
		},
		{
			name:  "a binding whose port is an empty name is left out, also by a port without a name",
			items: []unstructured.Unstructured{binding("no-port", "active", `""`, "ip")},
			svc:   service(port80),
		},
		{
			name:  "no binding in the namespace",
			items: nil,
			svc:   service(port80),
		},
		{
			// What the code does. One binding in the namespace that does not
			// decode makes the call fail, for every Service of the namespace,
			// the bindings that do decode included.
			name: "a binding that does not decode fails the call",
			items: []unstructured.Unstructured{binding("active", "active", "80", "ip"), *unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: elbv2.k8s.aws/v1beta1
kind: TargetGroupBinding
metadata:
  name: broken
  namespace: default
spec:
  serviceRef:
    name: preview
    port: 80
  targetGroupARN: 1234
`)},
			svc:     service(port80),
			wantErr: "json: cannot unmarshal number into Go struct field TargetGroupBindingSpec.spec.targetGroupARN of type string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := targetGroupBindingsOfService(tt.items, tt.svc)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
