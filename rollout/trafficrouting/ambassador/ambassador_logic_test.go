package ambassador

// Tests of what the Ambassador router decides, called with values: a mapping
// as it would be read from the cluster, the names of two Services, a weight.
// None of them has a client or a cluster. What the router reads from and
// writes to a cluster is tested in test/e2e.

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// mappingObject is a mapping of a test, from its YAML, decoded as the
// dynamic client decodes what the API server sends: a whole number is an
// int64.
func mappingObject(t *testing.T, manifest string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}
	_, _, err := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme).Decode([]byte(manifest), nil, obj)
	require.NoError(t, err)
	return obj
}

// TestCanaryMappingOfABaseMapping is the table of the mapping the router
// creates next to a mapping of the Rollout: a copy that is named after it,
// sends to the canary Service and has the weight. want is the whole canary
// mapping.
func TestCanaryMappingOfABaseMapping(t *testing.T) {
	tests := []struct {
		name   string
		base   string
		stable string
		canary string
		weight int32
		want   string
	}{
		{
			name: "a service with a port: the name of the Service is replaced and the port stays",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  prefix: /myapp/
  rewrite: /myapp/
  service: main-service:8080`,
			stable: "main-service", canary: "canary-service", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  prefix: /myapp/
  rewrite: /myapp/
  service: canary-service:8080
  weight: 13`,
		},
		{
			name: "a service without a port",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  prefix: /myapp/
  service: main-service`,
			stable: "main-service", canary: "canary-service", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  prefix: /myapp/
  service: canary-service
  weight: 13`,
		},
		{
			name: "a mapping of another version and kind: both are carried over as they are, with every field of the spec",
			base: `
apiVersion: x.getambassador.io/v3alpha1
kind: AmbassadorMapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  hostname: example.com
  prefix: /myapp/
  rewrite: /myapp/
  service: main-service:8080`,
			stable: "main-service", canary: "canary-service", weight: 13,
			want: `
apiVersion: x.getambassador.io/v3alpha1
kind: AmbassadorMapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  hostname: example.com
  prefix: /myapp/
  rewrite: /myapp/
  service: canary-service:8080
  weight: 13`,
		},
		{
			// What the code does. Of the metadata of the base mapping, the canary mapping has the
			// namespace and nothing else: no labels, no annotations, and no owner. Nothing ties it to
			// the Rollout or to the base mapping, so only the router's own cleanup at weight 0 removes
			// it. The status of the base mapping is copied.
			name: "a mapping as it is read from the cluster: its metadata is left behind and its status is copied",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
  uid: 0d8e3a5c-0c8b-4d7e-9a57-6a3f6a2b9b11
  resourceVersion: "4711"
  generation: 3
  creationTimestamp: "2024-01-01T00:00:00Z"
  labels:
    team: a
  annotations:
    note: of-the-user
  ownerReferences:
  - apiVersion: v1
    kind: ConfigMap
    name: owner
    uid: 6c1d1f7e-3f0e-4d43-8a0f-0f2f3c1f6e21
spec:
  prefix: /myapp/
  service: main-service:8080
status:
  state: Running`,
			stable: "main-service", canary: "canary-service", weight: 50,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  prefix: /myapp/
  service: canary-service:8080
  weight: 50
status:
  state: Running`,
		},
		{
			name: "the name of the stable Service twice in the service: the first is replaced",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  service: main.main.svc:80`,
			stable: "main", canary: "canary", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  service: canary.main.svc:80
  weight: 13`,
		},
		{
			// What the code does. The name of the stable Service is replaced where it first occurs in
			// the service of the mapping, whether that is a whole name or part of another.
			name: "the name of the stable Service inside another name: that part is replaced",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  service: https://webapp.prod:8443`,
			stable: "app", canary: "app-canary", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  service: https://webapp-canary.prod:8443
  weight: 13`,
		},
		{
			// What the code does. When the service of the mapping does not have the name of the stable
			// Service in it, the canary mapping sends where the base mapping sends, with the canary's
			// weight, and nothing says so.
			name: "a service that is not the stable Service: the canary mapping sends to the same place",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  service: something-else:8080`,
			stable: "main-service", canary: "canary-service", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  service: something-else:8080
  weight: 13`,
		},
		{
			// What the code does. A mapping without a service gets a canary mapping with an empty one.
			name: "no service: an empty service",
			base: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping
  namespace: default
spec:
  prefix: /myapp/`,
			stable: "main-service", canary: "canary-service", weight: 13,
			want: `
apiVersion: getambassador.io/v2
kind: Mapping
metadata:
  name: myapp-mapping-canary
  namespace: default
spec:
  prefix: /myapp/
  service: ""
  weight: 13`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := mappingObject(t, tc.base)

			got := buildCanaryMapping(base, tc.canary, tc.stable, tc.weight)

			assert.Equal(t, mappingObject(t, tc.want).Object, got.Object)
			assert.Equal(t, mappingObject(t, tc.base).Object, base.Object, "the base mapping that was passed in was changed")
		})
	}
}

// TestNameOfTheCanaryMapping is the table of the name of the canary mapping:
// the name of the base mapping and "-canary", cut so that it is a name the
// API server takes (253 characters at most).
func TestNameOfTheCanaryMapping(t *testing.T) {
	long := strings.Repeat("very-long-mapping-name-", 11) // 253 characters
	require.Len(t, long, 253)
	tests := []struct {
		name string
		base string
		want string
	}{
		{name: "a short name", base: "myapp-mapping", want: "myapp-mapping-canary"},
		{name: "246 characters: all of them", base: long[:246], want: long[:246] + "-canary"},
		{name: "247 characters: the last one is cut off", base: long[:247], want: long[:246] + "-canary"},
		{name: "253 characters: the last seven are cut off", base: long, want: long[:246] + "-canary"},
		// What the code does. Two mappings whose names differ after the 246th character have one
		// canary mapping between them.
		{name: "another name with the same first 246 characters: the same canary mapping", base: long[:246] + "-other", want: long[:246] + "-canary"},
		{name: "an empty name", base: "", want: "-canary"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, buildCanaryMappingName(tc.base))
		})
	}
}

// TestErrorsOfSeveralMappings is the table of the one error SetWeight
// returns for the errors of its mappings.
func TestErrorsOfSeveralMappings(t *testing.T) {
	first, second, third := errors.New("error getting mapping 1"), errors.New("error getting mapping 2"), errors.New("error getting mapping 3")

	assert.NoError(t, formatErrors(nil))
	assert.NoError(t, formatErrors([]error{}))
	// One error is returned as it is, so that what kind of error it is can still be asked.
	assert.Same(t, first, formatErrors([]error{first}))
	assert.EqualError(t, formatErrors([]error{first, second}), "2 errors found: [error getting mapping 1][error getting mapping 2]")
	assert.EqualError(t, formatErrors([]error{third, first, second}), "3 errors found: [error getting mapping 3][error getting mapping 1][error getting mapping 2]")
}

// TestWeightOfAMapping is the table of the weight the router reads from a
// mapping. A base mapping with a weight other than 0 is refused.
func TestWeightOfAMapping(t *testing.T) {
	tests := []struct {
		name string
		spec map[string]any
		want int64
	}{
		{name: "a weight", spec: map[string]any{"weight": int64(20)}, want: 20},
		{name: "weight 0", spec: map[string]any{"weight": int64(0)}, want: 0},
		{name: "no weight", spec: map[string]any{"service": "main-service"}, want: 0},
		{name: "no spec", spec: nil, want: 0},
		// What the code does. A weight that is not a whole number on the wire reads as 0, so a base
		// mapping with such a weight is not refused.
		{name: "a weight with a fraction reads as 0", spec: map[string]any{"weight": 20.5}, want: 0},
		{name: "a weight that is a string reads as 0", spec: map[string]any{"weight": "20"}, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			obj := &unstructured.Unstructured{Object: map[string]any{"kind": "Mapping"}}
			if tc.spec != nil {
				obj.Object["spec"] = tc.spec
			}
			assert.Equal(t, tc.want, GetMappingWeight(obj))
		})
	}
}

// TestMappingResourceOfAnAPIVersion is the table of the resource the router
// asks the API server for, by the API version the controller was started
// with. The function is called with the version; the setting of the process
// is not touched.
func TestMappingResourceOfAnAPIVersion(t *testing.T) {
	tests := []struct {
		name       string
		apiVersion string
		want       schema.GroupVersionResource
	}{
		{name: "the default", apiVersion: "getambassador.io/v2", want: schema.GroupVersionResource{Group: "getambassador.io", Version: "v2", Resource: "mappings"}},
		{name: "a version without a group: the group of Ambassador", apiVersion: "v1", want: schema.GroupVersionResource{Group: "getambassador.io", Version: "v1", Resource: "mappings"}},
		{name: "the group whose mappings have another name", apiVersion: "x.getambassador.io/v3alpha1", want: schema.GroupVersionResource{Group: "x.getambassador.io", Version: "v3alpha1", Resource: "ambassadormappings"}},
		{name: "the same version in the group of Ambassador: mappings", apiVersion: "getambassador.io/v3alpha1", want: schema.GroupVersionResource{Group: "getambassador.io", Version: "v3alpha1", Resource: "mappings"}},
		{name: "a group the router does not know: that group, and mappings", apiVersion: "invalid.com/v1alpha1", want: schema.GroupVersionResource{Group: "invalid.com", Version: "v1alpha1", Resource: "mappings"}},
		{name: "more than one slash: the first part is the group and the last the version", apiVersion: "a/b/c", want: schema.GroupVersionResource{Group: "a", Version: "c", Resource: "mappings"}},
		{name: "nothing: the group of Ambassador and no version", apiVersion: "", want: schema.GroupVersionResource{Group: "getambassador.io", Version: "", Resource: "mappings"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, toMappingGVR(tc.apiVersion))
		})
	}
}

// TestWhatTheRouterDoesWithoutItsClient is the list of the methods that
// answer without reading or writing a mapping. The router has no client and
// no recorder here: a call to either is a nil dereference.
func TestWhatTheRouterDoesWithoutItsClient(t *testing.T) {
	r := &Reconciler{Rollout: &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "rollout", Namespace: "default"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService:  "main-service",
			CanaryService:  "canary-service",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{Ambassador: &v1alpha1.AmbassadorTrafficRouting{Mappings: []string{"myapp-mapping"}}},
		}}},
	}}

	assert.Equal(t, "Ambassador", r.Type())

	verified, err := r.VerifyWeight(13)
	assert.NoError(t, err)
	assert.Nil(t, verified, "the router says whether the weight is verified, which it cannot know")

	assert.NoError(t, r.UpdateHash("abc123", "def456"))
}
