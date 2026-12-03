package istio

// Tests of what the Istio router decides, called with values: a Rollout, a
// VirtualService or a DestinationRule as it would be read from the cluster,
// and what is asked for. None of them has a client, a lister or a cluster.
// What the router reads from and writes to a cluster is tested in test/e2e.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

// routesOf lists the routes of a VirtualService with the weights of their
// destinations, in the order the destinations are in:
//
//	"http primary": "stable 90, canary 10"
//
// An HTTP route without a name, and every TLS and TCP route, is named by its
// place: "http #0", "tls #1". A destination with a subset is "host/subset".
func routesOf(t *testing.T, obj *unstructured.Unstructured) map[string]string {
	t.Helper()
	routes := map[string]string{}
	for _, kind := range []string{"http", "tls", "tcp"} {
		list, _, err := unstructured.NestedSlice(obj.Object, "spec", kind)
		require.NoError(t, err)
		for i, item := range list {
			route, ok := item.(map[string]any)
			require.True(t, ok, "%s route %d is no object", kind, i)
			key := fmt.Sprintf("%s #%d", kind, i)
			if name, _ := route["name"].(string); name != "" {
				key = kind + " " + name
			}
			var destinations []string
			destinationList, _ := route["route"].([]any)
			for _, d := range destinationList {
				destination := d.(map[string]any)
				host, _, _ := unstructured.NestedString(destination, "destination", "host")
				if subset, _, _ := unstructured.NestedString(destination, "destination", "subset"); subset != "" {
					host += "/" + subset
				}
				destinations = append(destinations, fmt.Sprintf("%s %v", host, destination["weight"]))
			}
			routes[key] = strings.Join(destinations, ", ")
		}
	}
	return routes
}

// virtualServiceOf is the entry of the Rollout that names a VirtualService
// and the routes in it: the one of virtualService, or the i-th of
// virtualServices.
func virtualServiceOf(ro *v1alpha1.Rollout, i int) v1alpha1.IstioVirtualService {
	istio := ro.Spec.Strategy.Canary.TrafficRouting.Istio
	if istio.VirtualService != nil {
		return *istio.VirtualService
	}
	return istio.VirtualServices[i]
}

const (
	ambiguousHTTPRoutes = "spec.http[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.routes"
	ambiguousTLSRoutes  = "spec.tls[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.tlsRoutes"
	ambiguousTCPRoutes  = "spec.tcp[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.tcpRoutes"
)

// TestWeightsOfAVirtualService is the table of what setting a weight does to
// one VirtualService: which routes get it, what each destination of those
// routes gets, whether there is anything to write, and the errors. want has
// the routes that change; every other route has to be as it was, and when
// want is empty there is nothing to write.
func TestWeightsOfAVirtualService(t *testing.T) {
	port := func(p int64) []v1alpha1.TLSRoute { return []v1alpha1.TLSRoute{{Port: p}} }
	tcpPort := func(p int64) []v1alpha1.TCPRoute { return []v1alpha1.TCPRoute{{Port: p}} }
	twoVirtualServices := func(routes1, routes2 []string) *v1alpha1.Rollout {
		return multiVsRollout("stable", "canary", []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: routes1}, {Name: "vsvc2", Routes: routes2}})
	}
	bySubset := rolloutWithDestinationRule([]string{"stable-subset"})
	bySubset.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil

	const withAnotherDestination = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: stable
      weight: 80
    - destination:
        host: somewhere-else
      weight: 20
    - destination:
        host: canary
      weight: 0`

	const oneNamedRoute = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: the-only-one
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`

	// twoRoutesForOnePort is a VirtualService with two routes of that kind, "tls" or "tcp", that both
	// match port 3000.
	twoRoutesForOnePort := func(kind string) string {
		const route = `
  - match:
    - port: 3000
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`
		return "apiVersion: networking.istio.io/v1alpha3\nkind: VirtualService\nmetadata:\n  name: vsvc\n  namespace: default\nspec:\n  hosts:\n  - istio-rollout.dev.argoproj.io\n  " +
			kind + ":" + route + route
	}

	tests := []struct {
		name    string
		vsvc    string
		rollout *v1alpha1.Rollout
		// entry is which entry of virtualServices the VirtualService is.
		entry   int
		weight  int32
		extra   []v1alpha1.WeightDestination
		want    map[string]string
		wantErr string
	}{
		// The route the Rollout names, and nothing else, gets the weight.
		{
			name: "the HTTP route that is named",
			vsvc: regularVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), weight: 10,
			want: map[string]string{"http primary": "stable 90, canary 10"},
		},
		{
			name: "the TLS route for the port that is named",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", port(3000)), weight: 10,
			want: map[string]string{"tls #0": "stable 90, canary 10"},
		},
		{
			name: "the TCP route for the port that is named",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", tcpPort(3000)), weight: 10,
			want: map[string]string{"tcp #0": "stable 90, canary 10"},
		},
		{
			name: "the TLS route for the port that is named, when it is not the first",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", port(3001)), weight: 10,
			want: map[string]string{"tls #1": "stable 90, canary 10"},
		},
		{
			name: "the TCP route for the port that is named, when it is not the first",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", tcpPort(3001)), weight: 10,
			want: map[string]string{"tcp #1": "stable 90, canary 10"},
		},
		{
			name: "every TLS route that matches the port that is named",
			vsvc: twoRoutesForOnePort("tls"), rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", port(3000)), weight: 10,
			want: map[string]string{"tls #0": "stable 90, canary 10", "tls #1": "stable 90, canary 10"},
		},
		{
			name: "every TCP route that matches the port that is named",
			vsvc: twoRoutesForOnePort("tcp"), rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", tcpPort(3000)), weight: 10,
			want: map[string]string{"tcp #0": "stable 90, canary 10", "tcp #1": "stable 90, canary 10"},
		},

		// A VirtualService that has the weights already is not written.
		{
			name: "an HTTP route that is at the weight",
			vsvc: regularVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), weight: 0,
		},
		{
			name: "a TLS route that is at the weight",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", port(3001)), weight: 0,
		},
		{
			name: "a TCP route that is at the weight",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", tcpPort(3001)), weight: 0,
		},
		{
			name: "the first of two VirtualServices, at the weight",
			vsvc: sampleRouteVirtualService1, rollout: twoVirtualServices([]string{"primary", "secondary"}, []string{"blue-green"}), weight: 0,
		},
		{
			name: "the second of two VirtualServices, at the weight",
			vsvc: sampleRouteVirtualService2, rollout: twoVirtualServices([]string{"primary", "secondary"}, []string{"blue-green"}), entry: 1, weight: 0,
		},

		// One route of a kind, and none named in the Rollout: that one.
		{
			name: "the only HTTP route, not named",
			vsvc: singleRouteVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", nil), weight: 10,
			want: map[string]string{"http #0": "stable 90, canary 10"},
		},
		{
			name: "the only HTTP route, which has a name, not named in the Rollout",
			vsvc: oneNamedRoute, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", nil), weight: 10,
			want: map[string]string{"http the-only-one": "stable 90, canary 10"},
		},
		{
			name: "the only TLS route, no port named",
			vsvc: singleRouteTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", nil), weight: 10,
			want: map[string]string{"tls #0": "stable 90, canary 10"},
		},
		{
			name: "the only TCP route, no port named",
			vsvc: singleRouteTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", nil), weight: 10,
			want: map[string]string{"tcp #0": "stable 90, canary 10"},
		},
		{
			name: "one route of each kind, none named",
			vsvc: singleRouteMixedVsvc, rollout: rolloutWithHttpAndTlsAndTcpRoutes("stable", "canary", "vsvc", nil, nil, nil), weight: 10,
			want: map[string]string{"http #0": "stable 90, canary 10", "tls #0": "stable 90, canary 10", "tcp #0": "stable 90, canary 10"},
		},

		// By subset of a DestinationRule. A destination of a subset that the
		// Rollout lists as additional keeps its weight, which comes off the
		// stable one.
		{
			name: "by subset, with a destination of an additional subset",
			vsvc: singleRouteSubsetMultipleDestRuleVsvc, rollout: bySubset, weight: 10,
			want: map[string]string{"http #0": "rollout-service/stable 70, rollout-service/canary 10, additional-service/stable-subset 20"},
		},

		// Destinations the Rollout does not know.
		{
			name: "a destination that is neither stable nor canary is taken out of the route",
			vsvc: withAnotherDestination, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), weight: 10,
			want: map[string]string{"http primary": "stable 90, canary 10"},
		},
		{
			// What the code does: such a destination is taken out only when
			// its weight has to change, and 0 is what it would be given.
			name: "a destination that is neither stable nor canary and has no weight stays",
			vsvc: strings.Replace(withAnotherDestination, "weight: 20", "weight: 0", 1), rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), weight: 20,
			want: map[string]string{"http primary": "stable 80, somewhere-else 0, canary 20"},
		},
		{
			name: "more asked for than there is: the stable weight is not negative",
			vsvc: regularVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), weight: 10,
			extra: []v1alpha1.WeightDestination{{ServiceName: "exp-a", Weight: 60}, {ServiceName: "exp-b", Weight: 50}},
			want:  map[string]string{"http primary": "stable 0, canary 10, exp-a 60, exp-b 50"},
		},

		// What cannot be done, and what is said about it.
		{
			name: "the HTTP route that is named is not there",
			vsvc: regularVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"route-not-found"}),
			wantErr: "HTTP Route 'route-not-found' is not found in the defined Virtual Service.",
		},
		{
			name: "the HTTP route that is named is not there, in one of two VirtualServices",
			vsvc: sampleRouteVirtualService1, rollout: twoVirtualServices([]string{"route-not-found"}, []string{"route-not-found"}),
			wantErr: "HTTP Route 'route-not-found' is not found in the defined Virtual Service.",
		},
		{
			name: "no TLS route for the port that is named",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", port(1001)),
			wantErr: NoTlsRouteFoundError,
		},
		{
			name: "no TCP route for the port that is named",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", tcpPort(1001)),
			wantErr: NoTcpRouteFoundError,
		},
		{
			name: "the TLS route for the port that is named does not go to the canary Service",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "another-canary", "vsvc", port(3000)),
			wantErr: "Canary Service 'another-canary' not found in route",
		},
		{
			name: "the TCP route for the port that is named does not go to the stable Service",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("another-stable", "canary", "vsvc", tcpPort(3000)),
			wantErr: "Stable Service 'another-stable' not found in route",
		},
		{
			name: "two HTTP routes and none named",
			vsvc: regularVsvc, rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", nil),
			wantErr: ambiguousHTTPRoutes,
		},
		{
			name: "two HTTP routes and none named, in one of two VirtualServices",
			vsvc: sampleRouteVirtualService1, rollout: twoVirtualServices(nil, nil),
			wantErr: ambiguousHTTPRoutes,
		},
		{
			name: "two TLS routes and no port named",
			vsvc: regularTlsVsvc, rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc", nil),
			wantErr: ambiguousTLSRoutes,
		},
		{
			name: "two TCP routes and no port named",
			vsvc: regularTcpVsvc, rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc", nil),
			wantErr: ambiguousTCPRoutes,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := unstructuredutil.StrToUnstructuredUnsafe(tt.vsvc)
			untouched := before.DeepCopy()
			r := &Reconciler{rollout: tt.rollout}
			entry := virtualServiceOf(tt.rollout, tt.entry)

			// applyWeight is what SetWeight calls between reading the VirtualService and writing it.
			after, modified, err := r.applyWeight(entry, before, tt.weight, tt.extra...)

			assert.Equal(t, untouched, before, "the object that was passed in is changed")
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
				assert.Nil(t, after, "an object although it failed")
				assert.False(t, modified, "something to write although it failed")
				return
			}
			require.NoError(t, err)
			if !modified {
				require.Nil(t, after, "an object although there is nothing to write")
				after = before
			}
			want := routesOf(t, before)
			for route, destinations := range tt.want {
				require.Contains(t, want, route, "the test names a route the VirtualService does not have")
				want[route] = destinations
			}
			assert.Equal(t, want, routesOf(t, after))
			assert.Equal(t, len(tt.want) > 0, modified, "whether there is something to write")
		})
	}
}

// TestWeightsOfAnExperimentInAVirtualService follows one VirtualService
// through an experiment step: the Service of each of the experiment's
// templates becomes a destination of the route with its weight, which comes
// off the stable one; its weight follows; and it is taken out again when the
// step is over. Each step starts from what the step before left.
func TestWeightsOfAnExperimentInAVirtualService(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := &Reconciler{rollout: ro}
	experiment := func(weights ...int32) []v1alpha1.WeightDestination {
		names := []string{"exp-baseline", "exp-canary"}
		var out []v1alpha1.WeightDestination
		for i, weight := range weights {
			out = append(out, v1alpha1.WeightDestination{ServiceName: names[i], Weight: weight})
		}
		return out
	}

	steps := []struct {
		name         string
		extra        []v1alpha1.WeightDestination
		wantPrimary  string
		wantModified bool
	}{
		{"one template at 20", experiment(20), "stable 70, canary 10, exp-baseline 20", true},
		{"the same again", experiment(20), "stable 70, canary 10, exp-baseline 20", false},
		{"its weight changed to 10", experiment(10), "stable 80, canary 10, exp-baseline 10", true},
		{"a second template", experiment(10, 20), "stable 60, canary 10, exp-baseline 10, exp-canary 20", true},
		{"the experiment is over: both are taken out", nil, "stable 90, canary 10", true},
		{"nothing left to do", nil, "stable 90, canary 10", false},
	}
	vsvc := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	for _, step := range steps {
		after, modified, err := r.applyWeight(virtualServiceOf(ro, 0), vsvc, 10, step.extra...)
		require.NoError(t, err, step.name)
		if !modified {
			require.Nil(t, after, "%s: an object although there is nothing to write", step.name)
			after = vsvc
		}
		routes := routesOf(t, after)
		assert.Equal(t, step.wantPrimary, routes["http primary"], step.name)
		assert.Equal(t, "stable 100, canary 0", routes["http secondary"], "%s: the route that is not named", step.name)
		assert.Equal(t, step.wantModified, modified, "%s: whether there is something to write", step.name)
		vsvc = after
	}
}

// TestDestinationRuleSwitchWaitsForItsReplicaSets is the table of when the
// hashes of a DestinationRule are not written yet. A Rollout that routes by
// subset alone, with no canary and stable Service, sends traffic to the pods
// a subset selects the moment its hash is written, so the write waits until
// the ReplicaSets that are to get traffic have all their pods available.
//
// A ReplicaSet is given as hash, pods wanted, pods available. The canary hash
// is "canary" and the stable hash "stable" unless the row says otherwise.
func TestDestinationRuleSwitchWaitsForItsReplicaSets(t *testing.T) {
	type rs struct {
		hash              string
		wanted, available int32
	}
	tests := []struct {
		name string
		// withServices gives the Rollout a canary and a stable Service.
		withServices bool
		aborted      bool
		canaryHash   string
		replicaSets  []rs
		// waitsFor is the ReplicaSet the switch waits for; "" when it does not wait.
		waitsFor string
	}{
		{
			name:        "both have their pods",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 1}},
		},
		{
			name:        "the canary lacks a pod",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 0}},
			waitsFor:    "rs-canary",
		},
		{
			name:        "the canary has some of its pods",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 3, 2}},
			waitsFor:    "rs-canary",
		},
		{
			name:        "the stable one lacks a pod",
			replicaSets: []rs{{"stable", 1, 0}, {"canary", 1, 1}},
			waitsFor:    "rs-stable",
		},
		{
			name:        "a ReplicaSet that is neither is not waited for",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 1}, {"other", 1, 0}},
		},
		{
			name:        "a ReplicaSet without the hash label is not looked at",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 1}, {"", 1, 0}},
		},
		{
			name:        "a ReplicaSet that is scaled to zero is not waited for",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 0, 0}},
		},
		{
			name:        "no canary hash: neither the ReplicaSet that had it nor one without a label is waited for",
			canaryHash:  "none",
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 0}, {"", 1, 0}},
		},
		{
			name:         "with a canary and a stable Service the Services hold the traffic: never",
			withServices: true,
			replicaSets:  []rs{{"stable", 1, 0}, {"canary", 1, 0}},
		},
		{
			name:        "aborted: the canary is not waited for",
			aborted:     true,
			replicaSets: []rs{{"stable", 1, 1}, {"canary", 1, 0}},
		},
		{
			name:        "aborted: the stable one is",
			aborted:     true,
			replicaSets: []rs{{"stable", 1, 0}, {"canary", 1, 0}},
			waitsFor:    "rs-stable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ro := rolloutWithDestinationRule(nil)
			if tt.withServices {
				ro.Spec.Strategy.Canary.CanaryService = "canary-svc"
				ro.Spec.Strategy.Canary.StableService = "stable-svc"
			}
			ro.Status.Abort = tt.aborted
			var replicaSets []*appsv1.ReplicaSet
			for _, set := range tt.replicaSets {
				wanted := set.wanted
				replicaSet := &appsv1.ReplicaSet{
					ObjectMeta: metav1.ObjectMeta{Name: "rs-" + set.hash, Namespace: ro.Namespace},
					Spec:       appsv1.ReplicaSetSpec{Replicas: &wanted},
					Status:     appsv1.ReplicaSetStatus{Replicas: set.wanted, AvailableReplicas: set.available},
				}
				if set.hash != "" {
					replicaSet.Labels = map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: set.hash}
				}
				replicaSets = append(replicaSets, replicaSet)
			}
			canaryHash := "canary"
			if tt.canaryHash == "none" {
				canaryHash = ""
			}
			// No client: a switch that is not delayed would have to read the
			// DestinationRule, and that would end the test.
			r := &Reconciler{rollout: ro, replicaSets: replicaSets, log: log.NewEntry(log.New())}

			waits, name := r.shouldDelayDestinationRuleUpdate(canaryHash, "stable")

			assert.Equal(t, tt.waitsFor != "", waits)
			assert.Equal(t, tt.waitsFor, name)
			if tt.waitsFor != "" {
				// What the controller is told: the pass ends here, before a
				// weight is set.
				err := r.UpdateHash(canaryHash, "stable")
				assert.EqualError(t, err, "delaying destination rule switch: ReplicaSet "+tt.waitsFor+" not fully available")
			}
		})
	}
}

// sentFor is the DestinationRule UpdateHash would send for the one that was
// read, as JSON, or "" when it would send nothing.
func sentFor(t *testing.T, read string, ro *v1alpha1.Rollout, canaryHash, stableHash string, extra ...v1alpha1.WeightDestination) string {
	t.Helper()
	orig, dRule, dRuleNew, err := unstructuredToDestinationRules(unstructuredutil.StrToUnstructuredUnsafe(read))
	require.NoError(t, err)
	setDestinationRuleHashes(dRuleNew, ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule, ro.Name, canaryHash, stableHash, extra...)
	toSend, _, err := destinationRuleToSend(orig, dRule, dRuleNew)
	require.NoError(t, err)
	if toSend == nil {
		return ""
	}
	sent, err := json.Marshal(toSend)
	require.NoError(t, err)
	return string(sent)
}

// describeRule is a DestinationRule as sentFor returns it, in a line: who
// manages it, then every subset with its labels and the names of its other
// fields. "" stays "".
func describeRule(t *testing.T, sent string) string {
	t.Helper()
	if sent == "" {
		return ""
	}
	var rule struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
		Spec struct {
			Subsets []map[string]any `json:"subsets"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal([]byte(sent), &rule))
	out := []string{"managed by " + rule.Metadata.Annotations[v1alpha1.ManagedByRolloutsKey] + ":"}
	for _, subset := range rule.Spec.Subsets {
		var labels, others []string
		for key, value := range subset {
			switch key {
			case "name":
			case "labels":
				for label, v := range value.(map[string]any) {
					labels = append(labels, fmt.Sprintf("%s=%v", strings.TrimPrefix(label, "rollouts-pod-template-"), v))
				}
			default:
				others = append(others, "+"+key)
			}
		}
		slices.Sort(labels)
		slices.Sort(others)
		out = append(out, fmt.Sprintf("%v{%s}%s", subset["name"], strings.Join(labels, ","), strings.Join(others, "")))
	}
	return strings.Join(out, " ")
}

// TestDestinationRuleARolloutWants is the table of what UpdateHash makes of a
// DestinationRule: the annotation that says which Rollout manages it, the
// hash label on the canary and the stable subset, a subset for each
// destination of an experiment step, and whether there is anything to send.
// The hash label is written "hash" in the expectations.
func TestDestinationRuleARolloutWants(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	rule := func(annotated bool, subsets string) string {
		annotation := ""
		if annotated {
			annotation = "\n  annotations:\n    argo-rollouts.argoproj.io/managed-by-rollouts: rollout"
		}
		return "apiVersion: networking.istio.io/v1alpha3\nkind: DestinationRule\nmetadata:\n  name: istio-destrule\n  namespace: default" +
			annotation + "\nspec:\n  host: ratings.prod.svc.cluster.local\n  subsets:\n" + subsets
	}
	const bare = "  - name: stable\n  - name: canary\n"
	const current = "  - name: stable\n    labels:\n      rollouts-pod-template-hash: def456\n  - name: canary\n    labels:\n      rollouts-pod-template-hash: abc123\n"
	experiment := func(name, hash string) v1alpha1.WeightDestination {
		return v1alpha1.WeightDestination{ServiceName: name, PodTemplateHash: hash}
	}

	tests := []struct {
		name        string
		read        string
		canary      string
		stable      string
		experiments []v1alpha1.WeightDestination
		want        string
	}{
		{
			name: "a rule that has neither: the annotation and both hashes",
			read: rule(false, bare), canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456} canary{hash=abc123}",
		},
		{
			name: "a rule that has them: nothing to send",
			read: rule(true, current), canary: "abc123", stable: "def456",
			want: "",
		},
		{
			// What the code does. A subset with any field besides its name and its labels makes the rule
			// that was read and the rule that is wanted look different to the comparison, which has the
			// field under another key on the one side than on the other. So such a rule is sent again on
			// every call, with what it has already, and the caller records an UpdatedDestinationRule event
			// each time. The API server writes nothing for an update that changes nothing.
			name: "a rule that has them, and a subset with a field of its own: the same rule is sent again",
			read: rule(true, "  - name: stable\n    labels:\n      rollouts-pod-template-hash: def456\n    trafficPolicy:\n      loadBalancer:\n        simple: ROUND_ROBIN\n"+
				"  - name: canary\n    labels:\n      rollouts-pod-template-hash: abc123\n"), canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456}+trafficPolicy canary{hash=abc123}",
		},
		{
			name: "new hashes replace the old",
			read: rule(true, current), canary: "new111", stable: "abc123",
			want: "managed by rollout: stable{hash=abc123} canary{hash=new111}",
		},
		{
			name: "the hashes there, the annotation not",
			read: rule(false, current), canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456} canary{hash=abc123}",
		},
		{
			name: "no canary hash: the canary subset loses its hash",
			read: rule(true, current), canary: "", stable: "def456",
			want: "managed by rollout: stable{hash=def456} canary{}",
		},
		{
			name: "no stable hash: the stable subset loses its hash",
			read: rule(true, current), canary: "abc123", stable: "",
			want: "managed by rollout: stable{} canary{hash=abc123}",
		},
		{
			name:   "other labels and other fields of the two subsets are kept",
			read:   rule(false, "  - name: stable\n    labels:\n      version: v3\n  - name: canary\n    trafficPolicy:\n      loadBalancer:\n        simple: ROUND_ROBIN\n"),
			canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456,version=v3} canary{hash=abc123}+trafficPolicy",
		},
		{
			name: "the Service of an experiment's template gets a subset with the template's hash",
			read: rule(true, current), canary: "abc123", stable: "def456",
			experiments: []v1alpha1.WeightDestination{experiment("exp-a", "h1")},
			want:        "managed by rollout: stable{hash=def456} canary{hash=abc123} exp-a{hash=h1}",
		},
		{
			name:   "an experiment's subset that is there gets the new hash, and one that is no longer asked for goes",
			read:   rule(true, current+"  - name: exp-a\n    labels:\n      rollouts-pod-template-hash: h1\n  - name: exp-b\n    labels:\n      rollouts-pod-template-hash: h2\n"),
			canary: "abc123", stable: "def456",
			experiments: []v1alpha1.WeightDestination{experiment("exp-b", "h3")},
			want:        "managed by rollout: stable{hash=def456} canary{hash=abc123} exp-b{hash=h3}",
		},
		{
			name:   "the experiment is over: its subsets go",
			read:   rule(true, current+"  - name: exp-a\n    labels:\n      rollouts-pod-template-hash: h1\n"),
			canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456} canary{hash=abc123}",
		},
		{
			// What the code does. The same rule that takes an experiment's
			// subset away when the experiment is over takes away a subset the
			// user wrote.
			name:   "a subset that is neither the canary's, the stable's nor an experiment's is taken out of the rule",
			read:   rule(true, current+"  - name: mine\n    labels:\n      version: v9\n"),
			canary: "abc123", stable: "def456",
			want: "managed by rollout: stable{hash=def456} canary{hash=abc123}",
		},
		{
			// What the code does: the subset that is there loses its hash, and
			// a second subset of the same name is added with an empty one.
			name:   "an experiment destination without a hash, whose subset is there",
			read:   rule(true, current+"  - name: exp-a\n    labels:\n      rollouts-pod-template-hash: h1\n"),
			canary: "abc123", stable: "def456",
			experiments: []v1alpha1.WeightDestination{experiment("exp-a", "")},
			want:        "managed by rollout: stable{hash=def456} canary{hash=abc123} exp-a{} exp-a{hash=}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sent := sentFor(t, tt.read, ro, tt.canary, tt.stable, tt.experiments...)
			assert.Equal(t, tt.want, describeRule(t, sent))
		})
	}

	// What the rule holds besides the subsets' names and labels comes back as
	// it was: the whole object, compared as it would be sent.
	t.Run("the object that is sent is the one that was read, with the hashes and the annotation", func(t *testing.T) {
		const read = `
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  host: ratings.prod.svc.cluster.local
  trafficPolicy:
    loadBalancer:
      simple: LEAST_CONN
  subsets:
  - name: stable
    labels:
      version: v3
  - name: canary
    trafficPolicy:
      loadBalancer:
        simple: ROUND_ROBIN
`
		assert.Equal(t, `{"apiVersion":"networking.istio.io/v1alpha3","kind":"DestinationRule","metadata":{"annotations":{"argo-rollouts.argoproj.io/managed-by-rollouts":"rollout"},"name":"istio-destrule","namespace":"default"},"spec":{"host":"ratings.prod.svc.cluster.local","subsets":[{"labels":{"rollouts-pod-template-hash":"def456","version":"v3"},"name":"stable"},{"labels":{"rollouts-pod-template-hash":"abc123"},"name":"canary","trafficPolicy":{"loadBalancer":{"simple":"ROUND_ROBIN"}}}],"trafficPolicy":{"loadBalancer":{"simple":"LEAST_CONN"}}}}`,
			sentFor(t, read, ro, "abc123", "def456"))
	})
}

// TestTypeOfTheRouter: the name by which the Rollout controller and its
// events know this router.
func TestTypeOfTheRouter(t *testing.T) {
	assert.Equal(t, "Istio", (&Reconciler{}).Type())
}
