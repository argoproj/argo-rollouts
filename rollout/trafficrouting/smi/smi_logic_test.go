package smi

// Tests of what the SMI router decides, called with values: a Rollout, a
// weight, a TrafficSplit as it would be read from the cluster. None of them
// has a client or a cluster. What the router reads from and writes to a
// cluster is tested in test/e2e.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	smiv1alpha1 "github.com/servicemeshinterface/smi-sdk-go/pkg/apis/split/v1alpha1"
	smiv1alpha2 "github.com/servicemeshinterface/smi-sdk-go/pkg/apis/split/v1alpha2"
	smiv1alpha3 "github.com/servicemeshinterface/smi-sdk-go/pkg/apis/split/v1alpha3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

// The three versions of the SMI API the router can be told to use.
var smiVersions = []string{"v1alpha1", "v1alpha2", "v1alpha3"}

// rolloutKind is the kind the controller gives the router for the owner
// reference.
var rolloutKind = v1alpha1.SchemeGroupVersion.WithKind("Rollout")

// smiRollout is a Rollout named "the-rollout" in "the-namespace" that routes
// with SMI. rootService and trafficSplitName may be empty.
func smiRollout(rootService, trafficSplitName string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "the-rollout", Namespace: "the-namespace", UID: "uid-of-the-rollout"},
		Spec: v1alpha1.RolloutSpec{Strategy: v1alpha1.RolloutStrategy{Canary: &v1alpha1.CanaryStrategy{
			StableService: "stable-service",
			CanaryService: "canary-service",
			TrafficRouting: &v1alpha1.RolloutTrafficRouting{SMI: &v1alpha1.SMITrafficRouting{
				RootService:      rootService,
				TrafficSplitName: trafficSplitName,
			}},
		}}},
	}
}

// splitOf takes the TrafficSplit of the given version out of v and returns
// its metadata, its root service and its backends in their order, as
// "service weight, service weight". It fails the test when v has no object of
// that version, or one of another version as well.
func splitOf(t *testing.T, apiVersion string, v VersionedTrafficSplits) (metav1.ObjectMeta, string, string) {
	t.Helper()
	var meta metav1.ObjectMeta
	var service string
	var backends []string
	set := map[string]bool{"v1alpha1": v.ts1 != nil, "v1alpha2": v.ts2 != nil, "v1alpha3": v.ts3 != nil}
	for version, isSet := range set {
		require.Equal(t, version == apiVersion, isSet, "the object of %s", version)
	}
	switch apiVersion {
	case "v1alpha1":
		meta, service = v.ts1.ObjectMeta, v.ts1.Spec.Service
		for _, b := range v.ts1.Spec.Backends {
			backends = append(backends, b.Service+" "+b.Weight.String())
		}
	case "v1alpha2":
		meta, service = v.ts2.ObjectMeta, v.ts2.Spec.Service
		for _, b := range v.ts2.Spec.Backends {
			backends = append(backends, fmt.Sprintf("%s %d", b.Service, b.Weight))
		}
	case "v1alpha3":
		meta, service = v.ts3.ObjectMeta, v.ts3.Spec.Service
		for _, b := range v.ts3.Spec.Backends {
			backends = append(backends, fmt.Sprintf("%s %d", b.Service, b.Weight))
		}
	}
	return meta, service, strings.Join(backends, ", ")
}

// TestVersionOfTheAPIAReconcilerSpeaks: a reconciler is built for the version
// of the SMI API its configuration names, and asks for its TrafficSplit in
// that version. When the configuration names none, which is how the
// controller builds it, the version is the setting of the process, read
// whenever it is asked.
func TestVersionOfTheAPIAReconcilerSpeaks(t *testing.T) {
	ro := smiRollout("", "")
	for _, version := range smiVersions {
		r, err := NewReconciler(ReconcilerConfig{Rollout: ro, APIVersion: version})
		require.NoError(t, err, version)
		assert.Equal(t, version, r.apiVersion())
	}
	_, err := NewReconciler(ReconcilerConfig{Rollout: ro, APIVersion: "v1alpha4"})
	assert.EqualError(t, err, "Unsupported TrafficSplit API version `v1alpha4`")

	r, err := NewReconciler(ReconcilerConfig{Rollout: ro})
	require.NoError(t, err)
	assert.Equal(t, defaults.DefaultSMITrafficSplitVersion, r.apiVersion())
	defaults.SetSMIAPIVersion("v1alpha3")
	defer defaults.SetSMIAPIVersion(defaults.DefaultSMITrafficSplitVersion)
	assert.Equal(t, "v1alpha3", r.apiVersion())
	_, err = NewReconciler(ReconcilerConfig{Rollout: ro, APIVersion: "v1alpha2"})
	assert.NoError(t, err, "the version of the configuration, with the process set to another")
}

// TestTrafficSplitARolloutWants is the table of the TrafficSplit the router
// asks for: its name, its root service, its backends with their weights in
// their order, and whose it is. Every row holds for each of the three API
// versions. The object is the same whether it is then created or compared
// with one that exists.
func TestTrafficSplitARolloutWants(t *testing.T) {
	two := []v1alpha1.WeightDestination{{ServiceName: "ex-svc-1", Weight: 5}, {ServiceName: "ex-svc-2", Weight: 5}}
	tests := []struct {
		name         string
		rollout      *v1alpha1.Rollout
		weight       int32
		extra        []v1alpha1.WeightDestination
		wantName     string
		wantService  string
		wantBackends string
	}{
		{
			name:         "the Rollout names the TrafficSplit and the root service",
			rollout:      smiRollout("root-service", "traffic-split-name"),
			weight:       10,
			wantName:     "traffic-split-name",
			wantService:  "root-service",
			wantBackends: "canary-service 10, stable-service 90",
		},
		{
			name:         "the Rollout names neither: the TrafficSplit has the name of the Rollout and the stable Service is the root",
			rollout:      smiRollout("", ""),
			weight:       10,
			wantName:     "the-rollout",
			wantService:  "stable-service",
			wantBackends: "canary-service 10, stable-service 90",
		},
		{
			name:         "weight 0: both backends are there, the canary at 0",
			rollout:      smiRollout("root-service", "traffic-split-name"),
			weight:       0,
			wantName:     "traffic-split-name",
			wantService:  "root-service",
			wantBackends: "canary-service 0, stable-service 100",
		},
		{
			name:         "weight 100: both backends are there, the stable one at 0",
			rollout:      smiRollout("root-service", "traffic-split-name"),
			weight:       100,
			wantName:     "traffic-split-name",
			wantService:  "root-service",
			wantBackends: "canary-service 100, stable-service 0",
		},
		{
			name:         "two more destinations: they come between the canary and the stable backend, and their weights come off the stable one",
			rollout:      smiRollout("root-service", "traffic-split-name"),
			weight:       10,
			extra:        two,
			wantName:     "traffic-split-name",
			wantService:  "root-service",
			wantBackends: "canary-service 10, ex-svc-1 5, ex-svc-2 5, stable-service 80",
		},
		{
			// What the code does. Nothing keeps the weight of the stable backend at 0 or above: with a
			// canary weight and other destinations that add up to more than 100, the TrafficSplit asked
			// for has a negative weight.
			name:         "more than 100 in all: the stable backend gets a negative weight",
			rollout:      smiRollout("root-service", "traffic-split-name"),
			weight:       95,
			extra:        two,
			wantName:     "traffic-split-name",
			wantService:  "root-service",
			wantBackends: "canary-service 95, ex-svc-1 5, ex-svc-2 5, stable-service -5",
		},
	}
	for _, tc := range tests {
		for _, apiVersion := range smiVersions {
			t.Run(tc.name+"/"+apiVersion, func(t *testing.T) {
				name, splits := desiredTrafficSplits(apiVersion, tc.rollout, rolloutKind, tc.weight, tc.extra...)

				assert.Equal(t, tc.wantName, name)
				meta, service, backends := splitOf(t, apiVersion, splits)
				assert.Equal(t, metav1.ObjectMeta{
					Name:      tc.wantName,
					Namespace: "the-namespace",
					OwnerReferences: []metav1.OwnerReference{{
						APIVersion:         "argoproj.io/v1alpha1",
						Kind:               "Rollout",
						Name:               "the-rollout",
						UID:                "uid-of-the-rollout",
						Controller:         ptr.To(true),
						BlockOwnerDeletion: ptr.To(true),
					}},
				}, meta)
				assert.Equal(t, tc.wantService, service)
				assert.Equal(t, tc.wantBackends, backends)
			})
		}
	}

	t.Run("a version the router does not know: a name and no object", func(t *testing.T) {
		name, splits := desiredTrafficSplits("v1alpha4", smiRollout("", ""), rolloutKind, 10)
		assert.Equal(t, "the-rollout", name)
		assert.Equal(t, VersionedTrafficSplits{}, splits)
	})

	// The object as it is sent, whole. At v1alpha1 a weight is a quantity, which is a string on the
	// wire; at the other two it is a number.
	t.Run("as JSON", func(t *testing.T) {
		const metadata = `"metadata":{"name":"the-rollout","namespace":"the-namespace","ownerReferences":[{"apiVersion":"argoproj.io/v1alpha1","kind":"Rollout","name":"the-rollout","uid":"uid-of-the-rollout","controller":true,"blockOwnerDeletion":true}]}`
		const asNumbers = `{` + metadata + `,"spec":{"service":"stable-service","backends":[{"service":"canary-service","weight":10},{"service":"ex-svc-1","weight":5},{"service":"ex-svc-2","weight":5},{"service":"stable-service","weight":80}]}}`
		const asStrings = `{` + metadata + `,"spec":{"service":"stable-service","backends":[{"service":"canary-service","weight":"10"},{"service":"ex-svc-1","weight":"5"},{"service":"ex-svc-2","weight":"5"},{"service":"stable-service","weight":"80"}]}}`

		_, splits := desiredTrafficSplits("v1alpha1", smiRollout("", ""), rolloutKind, 10, two...)
		sent, err := json.Marshal(splits.ts1)
		require.NoError(t, err)
		assert.Equal(t, asStrings, string(sent))

		_, splits = desiredTrafficSplits("v1alpha2", smiRollout("", ""), rolloutKind, 10, two...)
		sent, err = json.Marshal(splits.ts2)
		require.NoError(t, err)
		assert.Equal(t, asNumbers, string(sent))

		_, splits = desiredTrafficSplits("v1alpha3", smiRollout("", ""), rolloutKind, 10, two...)
		sent, err = json.Marshal(splits.ts3)
		require.NoError(t, err)
		assert.Equal(t, asNumbers, string(sent))
	})
}

// smiBackend is one backend of a TrafficSplit of a test.
type smiBackend struct {
	service string
	weight  int
}

// smiSplit is a TrafficSplit of the given version, as it would be read from
// the cluster or asked for.
func smiSplit(apiVersion string, meta metav1.ObjectMeta, service string, backends ...smiBackend) VersionedTrafficSplits {
	var v VersionedTrafficSplits
	switch apiVersion {
	case "v1alpha1":
		v.ts1 = &smiv1alpha1.TrafficSplit{ObjectMeta: meta, Spec: smiv1alpha1.TrafficSplitSpec{Service: service}}
		for _, b := range backends {
			v.ts1.Spec.Backends = append(v.ts1.Spec.Backends, smiv1alpha1.TrafficSplitBackend{Service: b.service, Weight: resource.NewQuantity(int64(b.weight), resource.DecimalExponent)})
		}
	case "v1alpha2":
		v.ts2 = &smiv1alpha2.TrafficSplit{ObjectMeta: meta, Spec: smiv1alpha2.TrafficSplitSpec{Service: service}}
		for _, b := range backends {
			v.ts2.Spec.Backends = append(v.ts2.Spec.Backends, smiv1alpha2.TrafficSplitBackend{Service: b.service, Weight: b.weight})
		}
	case "v1alpha3":
		v.ts3 = &smiv1alpha3.TrafficSplit{ObjectMeta: meta, Spec: smiv1alpha3.TrafficSplitSpec{Service: service}}
		for _, b := range backends {
			v.ts3.Spec.Backends = append(v.ts3.Spec.Backends, smiv1alpha3.TrafficSplitBackend{Service: b.service, Weight: b.weight})
		}
	}
	return v
}

// TestPatchOfAnExistingTrafficSplit is the table of what the router sends
// for a TrafficSplit that exists: the patch, and whether there is one to
// send at all. Every row holds for each of the three API versions; the patch
// differs between them only in how a weight is written, a string at v1alpha1
// and a number at the other two.
func TestPatchOfAnExistingTrafficSplit(t *testing.T) {
	owned := metav1.ObjectMeta{Name: "split", Namespace: "the-namespace", OwnerReferences: []metav1.OwnerReference{{Name: "the-rollout", UID: "uid-of-the-rollout", Controller: ptr.To(true)}}}
	canary, stable := "canary-service", "stable-service"
	tests := []struct {
		name     string
		existing func(apiVersion string) VersionedTrafficSplits
		desired  func(apiVersion string) VersionedTrafficSplits
		// The patch with numbers as weights, and with strings.
		wantPatch         string
		wantPatchV1Alpha1 string
		wantModified      bool
	}{
		{
			name: "another weight: the backends are sent, all of them",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 50}, smiBackend{stable, 50})
			},
			wantPatch:         `{"spec":{"backends":[{"service":"canary-service","weight":50},{"service":"stable-service","weight":50}]}}`,
			wantPatchV1Alpha1: `{"spec":{"backends":[{"service":"canary-service","weight":"50"},{"service":"stable-service","weight":"50"}]}}`,
			wantModified:      true,
		},
		{
			name: "the weight it has: nothing to send",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			wantPatch:         `{}`,
			wantPatchV1Alpha1: `{}`,
		},
		{
			name: "another root service: the service is sent and the backends are not",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "old-root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			wantPatch:         `{"spec":{"service":"root"}}`,
			wantPatchV1Alpha1: `{"spec":{"service":"root"}}`,
			wantModified:      true,
		},
		{
			name: "a destination more: the backends are sent, all of them",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{"ex-svc-1", 5}, smiBackend{stable, 85})
			},
			wantPatch:         `{"spec":{"backends":[{"service":"canary-service","weight":10},{"service":"ex-svc-1","weight":5},{"service":"stable-service","weight":85}]}}`,
			wantPatchV1Alpha1: `{"spec":{"backends":[{"service":"canary-service","weight":"10"},{"service":"ex-svc-1","weight":"5"},{"service":"stable-service","weight":"85"}]}}`,
			wantModified:      true,
		},
		{
			name: "a backend the Rollout does not ask for: the backends are sent without it",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{"of-someone-else", 5}, smiBackend{stable, 85})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			wantPatch:         `{"spec":{"backends":[{"service":"canary-service","weight":10},{"service":"stable-service","weight":90}]}}`,
			wantPatchV1Alpha1: `{"spec":{"backends":[{"service":"canary-service","weight":"10"},{"service":"stable-service","weight":"90"}]}}`,
			wantModified:      true,
		},
		{
			name: "the same backends in another order: they are sent in the order the router wants",
			existing: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{stable, 90}, smiBackend{canary, 10})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			wantPatch:         `{"spec":{"backends":[{"service":"canary-service","weight":10},{"service":"stable-service","weight":90}]}}`,
			wantPatchV1Alpha1: `{"spec":{"backends":[{"service":"canary-service","weight":"10"},{"service":"stable-service","weight":"90"}]}}`,
			wantModified:      true,
		},
		{
			name: "only the metadata differs: nothing to send, so labels and owners of the existing one stay as they are",
			existing: func(v string) VersionedTrafficSplits {
				meta := metav1.ObjectMeta{Name: "split", Namespace: "the-namespace", Labels: map[string]string{"of": "someone-else"}, ResourceVersion: "7"}
				return smiSplit(v, meta, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			desired: func(v string) VersionedTrafficSplits {
				return smiSplit(v, owned, "root", smiBackend{canary, 10}, smiBackend{stable, 90})
			},
			wantPatch:         `{}`,
			wantPatchV1Alpha1: `{}`,
		},
	}
	for _, tc := range tests {
		for _, apiVersion := range smiVersions {
			t.Run(tc.name+"/"+apiVersion, func(t *testing.T) {
				existing, desired := tc.existing(apiVersion), tc.desired(apiVersion)
				var patch []byte
				var modified bool
				var err error
				want := tc.wantPatch
				switch apiVersion {
				case "v1alpha1":
					patch, modified, err = trafficSplitPatchV1Alpha1(existing.ts1, desired.ts1)
					want = tc.wantPatchV1Alpha1
				case "v1alpha2":
					patch, modified, err = trafficSplitPatchV1Alpha2(existing.ts2, desired.ts2)
				case "v1alpha3":
					patch, modified, err = trafficSplitPatchV1Alpha3(existing.ts3, desired.ts3)
				}
				require.NoError(t, err)
				assert.Equal(t, want, string(patch))
				assert.Equal(t, tc.wantModified, modified)
			})
		}
	}
}
