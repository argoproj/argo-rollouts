package istio

// Tests of the routes the Istio router puts into a VirtualService and takes
// out again: header routes, mirror routes, their order, and their removal.
// They call the functions that work this out with values; none has a client,
// a lister or a cluster.

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

// httpRoutesOf lists the HTTP routes of a VirtualService in their order, one
// line each: the name, the destinations with their weights, and where there
// is one the match, the mirror and the names of the route's other fields:
//
//	primary: stable 100, canary 0
//	by-header: canary:8443 100 match [{"headers":{"agent":{"exact":"firefox"}}}]
//	mirror-1: stable 100, canary no weight match [{"method":{"exact":"GET"}}] mirror canary 100%
//	secondary: stable 100, canary 0 also corsPolicy, retries
//
// A route without a name is "(no name)". A destination is its host, with
// "/subset" and ":port" where it has them, and "no weight" when the field is
// not there.
func httpRoutesOf(t *testing.T, obj *unstructured.Unstructured) []string {
	t.Helper()
	list, _, err := unstructured.NestedSlice(obj.Object, "spec", "http")
	require.NoError(t, err)
	destination := func(d map[string]any) string {
		text, _ := d["host"].(string)
		if subset, _ := d["subset"].(string); subset != "" {
			text += "/" + subset
		}
		if number, found, _ := unstructured.NestedFieldNoCopy(d, "port", "number"); found {
			text += fmt.Sprintf(":%v", number)
		}
		return text
	}
	lines := []string{}
	for i, item := range list {
		route, ok := item.(map[string]any)
		require.True(t, ok, "http route %d is no object", i)
		line := "(no name)"
		if name, _ := route["name"].(string); name != "" {
			line = name
		}
		var destinations []string
		destinationList, _ := route["route"].([]any)
		for _, d := range destinationList {
			weighted := d.(map[string]any)
			to, _ := weighted["destination"].(map[string]any)
			weight := "no weight"
			if w, found := weighted["weight"]; found {
				weight = fmt.Sprint(w)
			}
			destinations = append(destinations, destination(to)+" "+weight)
		}
		line += ": " + strings.Join(destinations, ", ")
		if match, found := route["match"]; found {
			text, err := json.Marshal(match)
			require.NoError(t, err)
			line += " match " + string(text)
		}
		if mirror, found := route["mirror"].(map[string]any); found {
			percentage, _, _ := unstructured.NestedFieldNoCopy(route, "mirrorPercentage", "value")
			line += fmt.Sprintf(" mirror %s %v%%", destination(mirror), percentage)
		}
		var others []string
		for field := range route {
			if !slices.Contains([]string{"name", "route", "match", "mirror", "mirrorPercentage"}, field) {
				others = append(others, field)
			}
		}
		if len(others) > 0 {
			slices.Sort(others)
			line += " also " + strings.Join(others, ", ")
		}
		lines = append(lines, line)
	}
	return lines
}

// quietRouter is a router with a Rollout and a logger that prints nothing:
// all that the functions under test here read.
func quietRouter(ro *v1alpha1.Rollout) *Reconciler {
	logger := log.New()
	logger.SetOutput(io.Discard)
	return &Reconciler{rollout: ro, log: log.NewEntry(logger)}
}

// withManagedRoutes adds names to the Rollout's managedRoutes, in this order.
func withManagedRoutes(ro *v1alpha1.Rollout, names ...string) *v1alpha1.Rollout {
	for _, name := range names {
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{Name: name})
	}
	return ro
}

// rolloutBySubset is a Rollout that routes by the subsets of a
// DestinationRule, with one VirtualService in which it names no route.
func rolloutBySubset() *v1alpha1.Rollout {
	ro := rolloutWithDestinationRule(nil)
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name = "vsvc"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.StableSubsetName = "stable-subset"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.CanarySubsetName = "canary-subset"
	return ro
}

const oneNamedRouteVsvc = `apiVersion: networking.istio.io/v1alpha3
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

// TestHeaderAndMirrorRoutesOfAVirtualService follows one VirtualService
// through what the router does to it, a change at a time: a header route or
// a mirror route put in or taken out, a weight set, the managed routes
// removed. Each change is the function that SetHeaderRoute, SetMirrorRoute,
// SetWeight or RemoveManagedRoutes calls between reading the VirtualService
// and writing it; want is all its HTTP routes afterwards, in their order.
func TestHeaderAndMirrorRoutesOfAVirtualService(t *testing.T) {
	const (
		firefox     = ` match [{"headers":{"agent":{"exact":"firefox"}}}]`
		getRequests = ` match [{"method":{"exact":"GET"}}]`
		posts       = ` match [{"method":{"exact":"POST"}}]`
	)
	header := func(name string, value *v1alpha1.StringMatch) *v1alpha1.SetHeaderRoute {
		step := &v1alpha1.SetHeaderRoute{Name: name}
		if value != nil {
			step.Match = []v1alpha1.HeaderRoutingMatch{{HeaderName: "agent", HeaderValue: value}}
		}
		return step
	}
	mirror := func(name, method string, percentage int32) *v1alpha1.SetMirrorRoute {
		step := &v1alpha1.SetMirrorRoute{Name: name}
		if method != "" {
			step.Match = []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: method}}}
		}
		if percentage != 0 {
			step.Percentage = &percentage
		}
		return step
	}
	weight := func(w int32) *int32 { return &w }

	// A change is one of header, mirror, weight and remove.
	type change struct {
		header *v1alpha1.SetHeaderRoute // what SetHeaderRoute does with this step
		mirror *v1alpha1.SetMirrorRoute // what SetMirrorRoute does with this step
		weight *int32                   // what SetWeight does with this weight
		remove bool                     // what RemoveManagedRoutes does

		want []string // the HTTP routes afterwards
		// nothingToWrite: SetWeight or RemoveManagedRoutes finds nothing to write, and the routes are as before.
		nothingToWrite bool
		wantErr        string // the change fails with this, and the routes are as before
		wantPanic      string // the change panics with this
	}
	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		vsvc    string
		// destinationRuleHost is spec.host of the Rollout's DestinationRule, which the callers read first.
		destinationRuleHost string
		changes             []change
	}{
		{
			name:    "a header route goes before the other routes with the canary as its only destination, and goes away when its step has no match",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "by-header"),
			vsvc:    regularVsvc,
			changes: []change{
				{header: header("by-header", &v1alpha1.StringMatch{Exact: "firefox"}), want: []string{
					"by-header: canary 100" + firefox,
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{header: header("by-header", nil), want: []string{
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
			},
		},
		{
			name:    "the same header route set twice is there once",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "by-header"),
			vsvc:    regularVsvc,
			changes: []change{
				{header: header("by-header", &v1alpha1.StringMatch{Prefix: "Firefox"}), want: []string{
					`by-header: canary 100 match [{"headers":{"agent":{"prefix":"Firefox"}}}]`,
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{header: header("by-header", &v1alpha1.StringMatch{Prefix: "Firefox"}), want: []string{
					`by-header: canary 100 match [{"headers":{"agent":{"prefix":"Firefox"}}}]`,
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
			},
		},
		{
			name:                "with a DestinationRule the header route goes to the rule's host and the canary subset",
			rollout:             withManagedRoutes(rolloutBySubset(), "by-header"),
			vsvc:                singleRouteSubsetVsvc,
			destinationRuleHost: "rollout-service",
			changes: []change{
				{header: header("by-header", &v1alpha1.StringMatch{Regex: "firefox"}), want: []string{
					`by-header: rollout-service/canary-subset 100 match [{"headers":{"agent":{"regex":"firefox"}}}]`,
					"(no name): rollout-service/stable-subset 100, rollout-service/canary-subset 0",
				}},
			},
		},
		{
			name:    "a header route takes the port of the route that gets the weights, and the other fields of the other routes stay",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "by-header"),
			vsvc:    regularVsvcWithExtra,
			changes: []change{
				{header: header("by-header", &v1alpha1.StringMatch{Exact: "firefox"}), want: []string{
					"by-header: canary:8443 100" + firefox,
					"primary: stable:8443 100, canary:8443 0 also retries",
					"secondary: stable:8443 100, canary:8443 0 also corsPolicy, retries",
				}},
				{remove: true, want: []string{
					"primary: stable:8443 100, canary:8443 0 also retries",
					"secondary: stable:8443 100, canary:8443 0 also corsPolicy, retries",
				}},
			},
		},
		{
			name:    "a mirror route goes first with the destinations of the route that gets the weights, mirrors to the canary, and goes away when its step has no match",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "mirror-1", "mirror-2"),
			vsvc:    regularVsvc,
			changes: []change{
				// A destination with weight 0 is copied without its weight field.
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-1", "", 0), want: []string{
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-2", "GET", 90), want: []string{
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"mirror-2: stable 100, canary no weight" + getRequests + " mirror canary 90%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{remove: true, want: []string{
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
			},
		},
		{
			name:    "a mirror route and its mirror take the ports of the route that gets the weights, and the other fields of the other routes stay",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "mirror-1"),
			vsvc:    regularVsvcWithExtra,
			changes: []change{
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable:8443 100, canary:8443 no weight" + getRequests + " mirror canary:8443 100%",
					"primary: stable:8443 100, canary:8443 0 also retries",
					"secondary: stable:8443 100, canary:8443 0 also corsPolicy, retries",
				}},
			},
		},
		{
			name:                "with a DestinationRule the mirror is the rule's host and the canary subset, and the copied destinations keep their subsets",
			rollout:             withManagedRoutes(rolloutBySubset(), "mirror-1"),
			vsvc:                singleRouteSubsetVsvc,
			destinationRuleHost: "rollout-service",
			changes: []change{
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: rollout-service/stable-subset 100, rollout-service/canary-subset no weight" + getRequests + " mirror rollout-service/canary-subset 100%",
					"(no name): rollout-service/stable-subset 100, rollout-service/canary-subset 0",
				}},
				{remove: true, want: []string{
					"(no name): rollout-service/stable-subset 100, rollout-service/canary-subset 0",
				}},
			},
		},
		{
			name:    "managed routes come first in the order of managedRoutes whatever the order they were made in, and a weight is set in the mirror routes too",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary", "secondary"}), "mirror-2", "mirror-3", "mirror-1"),
			vsvc:    regularVsvc,
			changes: []change{
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-2", "POST", 90), want: []string{
					"mirror-2: stable 100, canary no weight" + posts + " mirror canary 90%",
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-3", "GET", 90), want: []string{
					"mirror-2: stable 100, canary no weight" + posts + " mirror canary 90%",
					"mirror-3: stable 100, canary no weight" + getRequests + " mirror canary 90%",
					"mirror-1: stable 100, canary no weight" + getRequests + " mirror canary 100%",
					"primary: stable 100, canary 0",
					"secondary: stable 100, canary 0",
				}},
				{weight: weight(40), want: []string{
					"mirror-2: stable 60, canary 40" + posts + " mirror canary 90%",
					"mirror-3: stable 60, canary 40" + getRequests + " mirror canary 90%",
					"mirror-1: stable 60, canary 40" + getRequests + " mirror canary 100%",
					"primary: stable 60, canary 40",
					"secondary: stable 60, canary 40",
				}},
				{weight: weight(40), nothingToWrite: true},
				{mirror: mirror("mirror-3", "", 0), want: []string{
					"mirror-2: stable 60, canary 40" + posts + " mirror canary 90%",
					"mirror-1: stable 60, canary 40" + getRequests + " mirror canary 100%",
					"primary: stable 60, canary 40",
					"secondary: stable 60, canary 40",
				}},
				{remove: true, want: []string{
					"primary: stable 60, canary 40",
					"secondary: stable 60, canary 40",
				}},
			},
		},
		{
			name:    "a mirror route made after a weight was set has that weight",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "mirror-1"),
			vsvc:    regularVsvc,
			changes: []change{
				{weight: weight(30), want: []string{
					"primary: stable 70, canary 30",
					"secondary: stable 100, canary 0",
				}},
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 70, canary 30" + getRequests + " mirror canary 100%",
					"primary: stable 70, canary 30",
					"secondary: stable 100, canary 0",
				}},
			},
		},
		{
			name:    "setting a weight puts managed routes that are out of place first again; when the weight is there already, nothing is written and they stay where they are",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}), "by-header"),
			vsvc: regularVsvc + `
  - name: by-header
    match:
    - headers:
        agent:
          exact: firefox
    route:
    - destination:
        host: canary
      weight: 100`,
			changes: []change{
				{weight: weight(0), nothingToWrite: true},
				{weight: weight(20), want: []string{
					"by-header: canary 100" + firefox,
					"primary: stable 80, canary 20",
					"secondary: stable 100, canary 0",
				}},
			},
		},
		{
			name:    "one route without a name and none named in the Rollout: the route stays last, a header route does not change which route gets the weights",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{}), "by-header"),
			vsvc:    singleRouteVsvc,
			changes: []change{
				{weight: weight(30), want: []string{
					"(no name): stable 70, canary 30",
				}},
				{header: header("by-header", &v1alpha1.StringMatch{Exact: "firefox"}), want: []string{
					"by-header: canary 100" + firefox,
					"(no name): stable 70, canary 30",
				}},
				{weight: weight(40), want: []string{
					"by-header: canary 100" + firefox,
					"(no name): stable 60, canary 40",
				}},
				{remove: true, want: []string{
					"(no name): stable 60, canary 40",
				}},
			},
		},
		{
			// What the code does. While a mirror route is there, the mirror routes are the only routes
			// SetWeight looks for by name, so the route without a name, which carries the traffic that
			// the mirror routes do not match, keeps the weight it had: 70 to 30 below, although 40 was
			// asked for and "there is something to write" is reported.
			name:    "one route without a name and none named in the Rollout: once there is a mirror route, a weight is set in the mirror routes and not in the route itself",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{}), "mirror-2", "mirror-3", "mirror-1"),
			vsvc:    singleRouteVsvc,
			changes: []change{
				{weight: weight(30), want: []string{
					"(no name): stable 70, canary 30",
				}},
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 70, canary 30" + getRequests + " mirror canary 100%",
					"(no name): stable 70, canary 30",
				}},
				{mirror: mirror("mirror-2", "POST", 90), want: []string{
					"mirror-2: stable 70, canary 30" + posts + " mirror canary 90%",
					"mirror-1: stable 70, canary 30" + getRequests + " mirror canary 100%",
					"(no name): stable 70, canary 30",
				}},
				{mirror: mirror("mirror-3", "GET", 90), want: []string{
					"mirror-2: stable 70, canary 30" + posts + " mirror canary 90%",
					"mirror-3: stable 70, canary 30" + getRequests + " mirror canary 90%",
					"mirror-1: stable 70, canary 30" + getRequests + " mirror canary 100%",
					"(no name): stable 70, canary 30",
				}},
				{weight: weight(40), want: []string{
					"mirror-2: stable 60, canary 40" + posts + " mirror canary 90%",
					"mirror-3: stable 60, canary 40" + getRequests + " mirror canary 90%",
					"mirror-1: stable 60, canary 40" + getRequests + " mirror canary 100%",
					"(no name): stable 70, canary 30",
				}},
				{mirror: mirror("mirror-3", "", 0), want: []string{
					"mirror-2: stable 60, canary 40" + posts + " mirror canary 90%",
					"mirror-1: stable 60, canary 40" + getRequests + " mirror canary 100%",
					"(no name): stable 70, canary 30",
				}},
				{remove: true, want: []string{
					"(no name): stable 70, canary 30",
				}},
			},
		},
		{
			// What the code does. A VirtualService with one route needs no route named in the Rollout,
			// whether that route has a name or not. Once a managed route is there too, there are two
			// routes, none without a name, and none is found for the weight or for a mirror route to copy.
			name:    "one route with a name and none named in the Rollout: once there is a header route, a weight is not set and nothing says so, and a mirror route panics",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", nil), "by-header", "mirror-1"),
			vsvc:    oneNamedRouteVsvc,
			changes: []change{
				{weight: weight(10), want: []string{
					"the-only-one: stable 90, canary 10",
				}},
				{header: header("by-header", &v1alpha1.StringMatch{Exact: "firefox"}), want: []string{
					"by-header: canary 100" + firefox,
					"the-only-one: stable 90, canary 10",
				}},
				{weight: weight(40), nothingToWrite: true},
				{mirror: mirror("mirror-1", "GET", 0), wantPanic: "runtime error: index out of range [0] with length 0"},
			},
		},
		{
			// What the code does, as in the chain of the route without a name: the mirror routes are the
			// only routes SetWeight looks for by name.
			name:    "one route with a name and none named in the Rollout: once there is a mirror route, a weight is set in the mirror route and not in the route itself",
			rollout: withManagedRoutes(rolloutWithHttpRoutes("stable", "canary", "vsvc", nil), "mirror-1"),
			vsvc:    oneNamedRouteVsvc,
			changes: []change{
				{weight: weight(10), want: []string{
					"the-only-one: stable 90, canary 10",
				}},
				{mirror: mirror("mirror-1", "GET", 0), want: []string{
					"mirror-1: stable 90, canary 10" + getRequests + " mirror canary 100%",
					"the-only-one: stable 90, canary 10",
				}},
				{weight: weight(40), want: []string{
					"mirror-1: stable 60, canary 40" + getRequests + " mirror canary 100%",
					"the-only-one: stable 90, canary 10",
				}},
			},
		},
		{
			name:    "a VirtualService without http routes takes neither a header route nor a mirror route",
			rollout: withManagedRoutes(rolloutWithTlsRoutes("stable", "canary", "vsvc", []v1alpha1.TLSRoute{{Port: 3000}}), "by-header", "mirror-1"),
			vsvc:    singleRouteTlsVsvc,
			changes: []change{
				{header: header("by-header", &v1alpha1.StringMatch{Exact: "firefox"}),
					wantErr: "[SetHeaderRoute] failed to reconcile header routes: [reconcileVirtualServiceHeaderRoutes] failed to remove http route from virtual service: spec.http not found"},
				{header: header("by-header", nil),
					wantErr: "[SetHeaderRoute] failed to reconcile header routes: [reconcileVirtualServiceHeaderRoutes] failed to remove route from virtual service: spec.http not found"},
				{mirror: mirror("mirror-1", "GET", 0),
					wantErr: "[SetMirrorRoute] failed reconcile virtual service for mirror routes: [reconcileVirtualServiceMirrorRoutes] failed to remove http route from virtual service: spec.http not found"},
				{mirror: mirror("mirror-1", "", 0),
					wantErr: "[SetMirrorRoute] failed reconcile virtual service for mirror routes: [reconcileVirtualServiceMirrorRoutes] failed to remove route from virtual service: spec.http not found"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := quietRouter(tt.rollout)
			entry := virtualServiceOf(tt.rollout, 0)
			obj := unstructuredutil.StrToUnstructuredUnsafe(tt.vsvc)
			for i, c := range tt.changes {
				before := httpRoutesOf(t, obj)
				var err error
				var what string
				nothingToWrite := false
				change := func() {
					switch {
					case c.header != nil:
						what = fmt.Sprintf("change %d, header route %q", i+1, c.header.Name)
						err = r.applyHeaderRoute(entry, obj, c.header, tt.destinationRuleHost)
					case c.mirror != nil:
						what = fmt.Sprintf("change %d, mirror route %q", i+1, c.mirror.Name)
						err = r.applyMirrorRoute(entry, obj, c.mirror, tt.destinationRuleHost)
					case c.weight != nil:
						what = fmt.Sprintf("change %d, weight %d", i+1, *c.weight)
						given := obj.DeepCopy()
						var changed *unstructured.Unstructured
						var modified bool
						changed, modified, err = r.applyWeight(entry, obj, *c.weight)
						assert.Equal(t, given, obj, "%s: the VirtualService that was passed in was changed", what)
						if modified {
							obj = changed
						} else {
							nothingToWrite = true
							assert.Nil(t, changed, "%s: an object although there is nothing to write", what)
						}
					case c.remove:
						what = fmt.Sprintf("change %d, removal", i+1)
						var modified, stop bool
						modified, stop, err = r.removeManagedRoutesFrom(obj)
						nothingToWrite = !modified
						assert.False(t, stop, "%s: asks the caller to stop", what)
					default:
						require.Fail(t, "a change that is nothing")
					}
				}
				if c.wantPanic != "" {
					assert.PanicsWithError(t, c.wantPanic, change, what)
					return
				}
				change()
				if c.wantErr != "" {
					require.EqualError(t, err, c.wantErr, what)
					assert.Equal(t, before, httpRoutesOf(t, obj), "%s: failed and changed the routes", what)
					continue
				}
				require.NoError(t, err, what)
				assert.Equal(t, c.nothingToWrite, nothingToWrite, "%s: whether there is nothing to write", what)
				want := c.want
				if c.nothingToWrite {
					require.Nil(t, c.want, "%s: a row with nothing to write names no routes", what)
					want = before
				}
				assert.Equal(t, want, httpRoutesOf(t, obj), what)
			}
		})
	}
}

// TestManagedRoutesTakenOutOfAVirtualService is the table of what
// RemoveManagedRoutes does to one VirtualService: which routes go, whether
// there is anything to write, and whether it goes on to the Rollout's next
// VirtualService.
func TestManagedRoutesTakenOutOfAVirtualService(t *testing.T) {
	withSteps := func(ro *v1alpha1.Rollout, headerRoutes, mirrorRoutes []string) *v1alpha1.Rollout {
		for _, name := range headerRoutes {
			ro.Spec.Strategy.Canary.Steps = append(ro.Spec.Strategy.Canary.Steps, v1alpha1.CanaryStep{SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name:  name,
				Match: []v1alpha1.HeaderRoutingMatch{{HeaderName: "x-test", HeaderValue: &v1alpha1.StringMatch{Exact: "true"}}},
			}})
		}
		for _, name := range mirrorRoutes {
			ro.Spec.Strategy.Canary.Steps = append(ro.Spec.Strategy.Canary.Steps, v1alpha1.CanaryStep{SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name:  name,
				Match: []v1alpha1.RouteMatch{{Method: &v1alpha1.StringMatch{Exact: "GET"}}},
			}})
		}
		return ro
	}
	plain := func() *v1alpha1.Rollout {
		return rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	}
	vsvc := func(http string) string {
		return `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  hosts:
  - istio-rollout.dev.argoproj.io
  http:` + http
	}
	const (
		headerRoute1 = `
  - name: test-header-1
    match:
    - headers:
        x-test:
          exact: "true"
    route:
    - destination:
        host: canary
      weight: 100`
		headerRoute2 = `
  - name: test-header-2
    match:
    - headers:
        x-version:
          exact: v2
    route:
    - destination:
        host: canary
      weight: 100`
		mirrorRoute1 = `
  - name: test-mirror-1
    match:
    - method:
        exact: GET
    route:
    - destination:
        host: stable
      weight: 100
    mirror:
      host: canary`
		managedRoute1 = `
  - name: managed-route-1
    route:
    - destination:
        host: stable
      weight: 50
    - destination:
        host: canary
      weight: 50`
		primaryRoute = `
  - name: primary
    route:
    - destination:
        host: stable
      weight: 50
    - destination:
        host: canary
      weight: 50`
		userRoute = `
  - name: user-defined-route
    match:
    - uri:
        prefix: /api
    route:
    - destination:
        host: stable
      weight: 100`
	)

	tests := []struct {
		name    string
		rollout *v1alpha1.Rollout
		vsvc    string

		want []string // the HTTP routes afterwards; nil when they are as before
		// modified: there is something to write. stop: RemoveManagedRoutes returns without a write and
		// without looking at the VirtualServices that follow this one in the Rollout.
		modified, stop bool
		wantErr        string
	}{
		{
			name:     "the routes of the header steps and the routes named in managedRoutes go; the route that gets the weights and a route of the user stay, in their order",
			rollout:  withManagedRoutes(withSteps(plain(), []string{"test-header-1", "test-header-2"}, nil), "managed-route-1"),
			vsvc:     vsvc(headerRoute1 + headerRoute2 + managedRoute1 + primaryRoute + userRoute),
			want:     []string{"primary: stable 50, canary 50", `user-defined-route: stable 100 match [{"uri":{"prefix":"/api"}}]`},
			modified: true,
		},
		{
			name:     "a route named in managedRoutes goes when the Rollout has no step for it",
			rollout:  withManagedRoutes(plain(), "managed-route-1"),
			vsvc:     vsvc(userRoute + managedRoute1 + primaryRoute),
			want:     []string{`user-defined-route: stable 100 match [{"uri":{"prefix":"/api"}}]`, "primary: stable 50, canary 50"},
			modified: true,
		},
		{
			name:     "the route of a header step goes although managedRoutes is empty",
			rollout:  withSteps(plain(), []string{"test-header-1"}, nil),
			vsvc:     vsvc(headerRoute1 + primaryRoute),
			want:     []string{"primary: stable 50, canary 50"},
			modified: true,
		},
		{
			name:     "the route of a mirror step goes although managedRoutes is empty",
			rollout:  withSteps(plain(), nil, []string{"test-mirror-1"}),
			vsvc:     vsvc(mirrorRoute1 + primaryRoute),
			want:     []string{"primary: stable 50, canary 50"},
			modified: true,
		},
		{
			name:    "routes named in managedRoutes that are not there: nothing to write, and on to the next VirtualService",
			rollout: withManagedRoutes(plain(), "managed-route-1", "managed-route-2"),
			vsvc:    vsvc(primaryRoute + userRoute),
		},
		{
			// What the code does. Taking a route out that is not there counts as a change, so a Rollout
			// with a header or a mirror step has its VirtualService written on every call.
			name:     "the route of a step that is not there: the routes are as before and there is something to write all the same",
			rollout:  withManagedRoutes(withSteps(plain(), []string{"test-header-1"}, []string{"test-mirror-1"}), "test-header-1", "test-mirror-1"),
			vsvc:     vsvc(primaryRoute + userRoute),
			modified: true,
		},
		{
			name:    "no step route and no managed route: nothing to write, and the VirtualServices that follow are not looked at",
			rollout: plain(),
			vsvc:    regularVsvc,
			stop:    true,
		},
		{
			// What the code does: the Rollout's VirtualServices that follow this one keep their managed routes.
			name:    "a VirtualService without http routes: nothing to write, and the VirtualServices that follow are not looked at",
			rollout: withManagedRoutes(withSteps(rolloutWithTlsRoutes("stable", "canary", "vsvc", []v1alpha1.TLSRoute{{Port: 3000}}), []string{"test-header-1"}, nil), "test-header-1"),
			vsvc:    singleRouteTlsVsvc,
			stop:    true,
		},
		{
			name:    "an http entry that is no route, with step routes and no managed route: no error, nothing to write, and the VirtualServices that follow are not looked at",
			rollout: withSteps(plain(), []string{"header-route"}, []string{"mirror-route"}),
			vsvc:    vsvc("\n  - not-a-route"),
			stop:    true,
		},
		{
			name:    "an http entry that is no route, with a managed route",
			rollout: withManagedRoutes(plain(), "primary"),
			vsvc:    vsvc("\n  - not-a-route"),
			wantErr: "[RemoveManagedRoutes] failed to split managed and non-managed routes: [splitManagedRoutesAndNonManagedRoutes] failed to unmarsharl http route interface: json: cannot unmarshal string into Go value of type map[string]interface {}",
		},
		{
			name:    "http that is no list",
			rollout: plain(),
			vsvc:    vsvc(" invalid"),
			wantErr: "[RemoveManagedRoutes] failed to get http routes from virtual service: .spec.http accessor error: invalid is of the type string, expected []interface{}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := quietRouter(tt.rollout)
			obj := unstructuredutil.StrToUnstructuredUnsafe(tt.vsvc)
			before := obj.DeepCopy()

			modified, stop, err := r.removeManagedRoutesFrom(obj)

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				assert.False(t, modified, "something to write although it failed")
				assert.False(t, stop)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.modified, modified, "whether there is something to write")
			assert.Equal(t, tt.stop, stop, "whether RemoveManagedRoutes stops here")
			if tt.want == nil {
				assert.Equal(t, before, obj, "the VirtualService was changed")
				return
			}
			assert.Equal(t, tt.want, httpRoutesOf(t, obj))
			// Nothing but the HTTP routes is touched.
			unstructured.RemoveNestedField(obj.Object, "spec", "http")
			unstructured.RemoveNestedField(before.Object, "spec", "http")
			assert.Equal(t, before, obj, "something other than the HTTP routes was changed")
		})
	}
}
