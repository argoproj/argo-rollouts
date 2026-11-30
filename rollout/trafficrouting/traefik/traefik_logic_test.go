package traefik

// Tests of what the Traefik router decides, called with values: a
// TraefikService as it would be read from the cluster, the names of two
// Services, a weight. None of them has a client or a cluster. What the
// router reads from and writes to a cluster is tested in test/e2e.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

// traefikObject is a TraefikService of a test, from its YAML, decoded as the
// dynamic client decodes what the API server sends: a whole number is an
// int64.
func traefikObject(t *testing.T, manifest string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}
	_, _, err := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme).Decode([]byte(manifest), nil, obj)
	require.NoError(t, err)
	return obj
}

// weightedService is the manifest of a TraefikService named "the-service"
// with these entries, given as the YAML of the list's items.
func weightedService(entries ...string) string {
	return `
apiVersion: traefik.io/v1alpha1
kind: TraefikService
metadata:
  name: the-service
  namespace: the-namespace
  labels:
    of: the-user
spec:
  weighted:
    sticky:
      cookie:
        name: lvl1
    services:` + strings.Join(entries, "")
}

// TestWeightsOfATraefikService is the table of what setting a weight does to
// a TraefikService, for a Rollout whose Services are "stable" and "canary":
// the entry of the canary Service gets the weight and the entry of the
// stable Service the rest. want is the whole object after the call; with an
// error the object is as it was.
func TestWeightsOfATraefikService(t *testing.T) {
	tests := []struct {
		name    string
		service string
		weight  int32
		want    string
		wantErr string
	}{
		{
			name: "two entries: the canary gets the weight and the stable one the rest; nothing else changes",
			service: weightedService(`
    - name: stable
      port: 80
      weight: 100
    - name: canary
      port: 80
      weight: 0`),
			weight: 30,
			want: weightedService(`
    - name: stable
      port: 80
      weight: 70
    - name: canary
      port: 80
      weight: 30`),
		},
		{
			name: "weight 100",
			service: weightedService(`
    - name: stable
      port: 80
      weight: 70
    - name: canary
      port: 80
      weight: 30`),
			weight: 100,
			want: weightedService(`
    - name: stable
      port: 80
      weight: 0
    - name: canary
      port: 80
      weight: 100`),
		},
		{
			name: "entries without a weight get one, and an entry of another Service is left",
			service: weightedService(`
    - name: canary
      port: 80
    - name: somewhere-else
      kind: TraefikService
      weight: 5
    - name: stable
      port: 80`),
			weight: 0,
			want: weightedService(`
    - name: canary
      port: 80
      weight: 0
    - name: somewhere-else
      kind: TraefikService
      weight: 5
    - name: stable
      port: 80
      weight: 100`),
		},
		{
			name: "no weighted services",
			service: `
apiVersion: traefik.io/v1alpha1
kind: TraefikService
metadata:
  name: the-service
spec:
  mirroring:
    name: stable
    port: 80`,
			weight:  30,
			wantErr: "spec.weighted.services was not found in traefik service manifest",
		},
		{
			name: "no spec",
			service: `
apiVersion: traefik.io/v1alpha1
kind: TraefikService
metadata:
  name: the-service`,
			weight:  30,
			wantErr: "spec.weighted.services was not found in traefik service manifest",
		},
		{
			name:    "services that are not a list",
			service: weightedService(" none"),
			weight:  30,
			wantErr: ".spec.weighted.services accessor error: none is of the type string, expected []interface{}",
		},
		{
			name: "no entry for the canary Service",
			service: weightedService(`
    - name: stable
      port: 80
      weight: 100
    - name: canary-of-another
      port: 80
      weight: 0`),
			weight:  30,
			wantErr: "traefik canary service was not found",
		},
		{
			name: "no entry for the stable Service: the canary entry, which was found first, keeps its weight",
			service: weightedService(`
    - name: stable-of-another
      port: 80
      weight: 100
    - name: canary
      port: 80
      weight: 0`),
			weight:  30,
			wantErr: "traefik stable service was not found",
		},
		{
			name: "an entry before the one that is looked for is not an object",
			service: weightedService(`
    - not-an-entry
    - name: canary
      port: 80`),
			weight:  30,
			wantErr: "Failed type assertion setting weight for traefik service",
		},
		{
			name: "an entry before the one that is looked for has no name",
			service: weightedService(`
    - port: 80
    - name: canary
      port: 80`),
			weight:  30,
			wantErr: "name field was not found in service",
		},
		{
			name: "an entry before the one that is looked for has a name that is not a string",
			service: weightedService(`
    - name: 7
    - name: canary
      port: 80`),
			weight:  30,
			wantErr: ".name accessor error: 7 is of the type int64, expected string",
		},
		{
			// What the code does. The list is read up to the entry that is looked for, so a malformed
			// entry after both Services is not seen and stays in the object that is written.
			name: "a malformed entry after the two that are looked for: no error",
			service: weightedService(`
    - name: stable
      port: 80
    - name: canary
      port: 80
    - port: 80`),
			weight: 30,
			want: weightedService(`
    - name: stable
      port: 80
      weight: 70
    - name: canary
      port: 80
      weight: 30
    - port: 80`),
		},
	}
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "the-rollout", Namespace: "the-namespace"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService:  "stable",
			CanaryService:  "canary",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{Traefik: &v1alpha1.TraefikTrafficRouting{WeightedTraefikServiceName: "the-service"}},
		}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := traefikObject(t, tc.service)

			err := setServiceWeights(service, ro, tc.weight)

			if tc.wantErr != "" {
				assert.EqualError(t, err, tc.wantErr)
				assert.Equal(t, traefikObject(t, tc.service).Object, service.Object, "the object was changed though the call failed")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, traefikObject(t, tc.want).Object, service.Object)
		})
	}
}

// TestResourceOfTheTraefikService is the resource the router asks the API
// server for: by default, and for the API group and version Traefik had
// before version 3, which the controller is started with through
// --traefik-api-group and --traefik-api-version. The second half changes two
// settings of the process and puts them back; it must not run in parallel
// with anything that reads them.
func TestResourceOfTheTraefikService(t *testing.T) {
	assert.Equal(t, schema.GroupVersionResource{Group: "traefik.io", Version: "v1alpha1", Resource: "traefikservices"}, GetMappingGVR())

	t.Cleanup(func() {
		defaults.SetTraefikAPIGroup(defaults.DefaultTraefikAPIGroup)
		defaults.SetTraefikVersion(defaults.DefaultTraefikVersion)
	})
	defaults.SetTraefikAPIGroup("traefik.containo.us")
	defaults.SetTraefikVersion("traefik.containo.us/v1alpha1")
	assert.Equal(t, schema.GroupVersionResource{Group: "traefik.containo.us", Version: "v1alpha1", Resource: "traefikservices"}, GetMappingGVR())

	// A version without a group in front is taken as it is.
	defaults.SetTraefikVersion("v1alpha2")
	assert.Equal(t, schema.GroupVersionResource{Group: "traefik.containo.us", Version: "v1alpha2", Resource: "traefikservices"}, GetMappingGVR())
}
