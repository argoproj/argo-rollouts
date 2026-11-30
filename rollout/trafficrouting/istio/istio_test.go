package istio

import (
	"encoding/json"
	"fmt"

	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	unstructured "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	evalUtils "github.com/argoproj/argo-rollouts/utils/evaluate"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

const NoTlsRouteFoundError = "No matching TLS routes found in the defined Virtual Service."

const NoTcpRouteFoundError = "No matching TCP routes found in the defined Virtual Service."

func rollout(stableSvc, canarySvc string, istioVirtualService *v1alpha1.IstioVirtualService) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualService: istioVirtualService,
						},
					},
				},
			},
		},
	}
}

func rolloutPingPong(istioVirtualService *v1alpha1.IstioVirtualService) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					PingPong: &v1alpha1.PingPongSpec{
						PingService: "ping",
						PongService: "pong",
					},
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualService: istioVirtualService,
						},
					},
				},
			},
		},
		Status: v1alpha1.RolloutStatus{Canary: v1alpha1.CanaryStatus{StablePingPong: "ping"}},
	}
}

func rolloutWithHttpRoutes(stableSvc, canarySvc, vsvc string, httpRoutes []string) *v1alpha1.Rollout {
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:   vsvc,
		Routes: httpRoutes,
	}
	return rollout(stableSvc, canarySvc, istioVirtualService)
}

func rolloutWithTlsRoutes(stableSvc, canarySvc, vsvc string, tlsRoutes []v1alpha1.TLSRoute) *v1alpha1.Rollout {
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:      vsvc,
		TLSRoutes: tlsRoutes,
	}
	return rollout(stableSvc, canarySvc, istioVirtualService)
}

func rolloutWithTcpRoutes(stableSvc, canarySvc, vsvc string, tcpRoutes []v1alpha1.TCPRoute) *v1alpha1.Rollout {
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:      vsvc,
		TCPRoutes: tcpRoutes,
	}
	return rollout(stableSvc, canarySvc, istioVirtualService)
}

func rolloutWithHttpAndTlsAndTcpRoutes(stableSvc, canarySvc, vsvc string, httpRoutes []string, tlsRoutes []v1alpha1.TLSRoute, tcpRoutes []v1alpha1.TCPRoute) *v1alpha1.Rollout {
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:      vsvc,
		Routes:    httpRoutes,
		TLSRoutes: tlsRoutes,
		TCPRoutes: tcpRoutes,
	}
	return rollout(stableSvc, canarySvc, istioVirtualService)
}

func rolloutWithHttpAndTlsAndTcpRoutesPingPong(vsvc string, httpRoutes []string, tlsRoutes []v1alpha1.TLSRoute, tcpRoutes []v1alpha1.TCPRoute) *v1alpha1.Rollout {
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:      vsvc,
		Routes:    httpRoutes,
		TLSRoutes: tlsRoutes,
		TCPRoutes: tcpRoutes,
	}
	return rolloutPingPong(istioVirtualService)
}

func checkDestination(t *testing.T, destinations []VirtualServiceRouteDestination, svc string, expectWeight int) {
	for _, destination := range destinations {
		if destination.Destination.Host == svc {
			assert.Equal(t, expectWeight, int(destination.Weight))
			return
		}
	}
	msg := fmt.Sprintf("Service '%s' not found within hosts of routes.", svc)
	assert.Fail(t, msg)
}

const regularVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: secondary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularTlsVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularTcpVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularMixedVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: secondary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularMixedVsvcPingPong = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0
  - name: secondary
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'ping'
      weight: 100
    - destination:
        host: pong
      weight: 0`

const regularMixedVsvcTwoHttpRoutes = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: secondary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularMixedVsvcTwoTlsRoutes = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularMixedVsvcTwoTcpRoutes = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularTlsSniVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tls:
  - match:
    - sniHosts:
      - foo.bar.com
      - bar.foo.com
    - sniHosts:
      - localhost
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - match:
    - port: 3001
      sniHosts:
      - localhost
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const singleRouteVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const singleRouteSubsetVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - route:
    - destination:
        host: 'rollout-service'
        subset: 'stable-subset'
      weight: 100
    - destination:
        host: rollout-service
        subset: 'canary-subset'
      weight: 0`

const singleRouteSubsetMultipleDestRuleVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - route:
    - destination:
        host: rollout-service
        subset: stable
      weight: 100
    - destination:
        host: rollout-service
        subset: canary
      weight: 0
    - destination:
        host: additional-service
        subset: stable-subset
      weight: 20`

const singleRouteTlsVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const singleRouteTcpVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const singleRouteMixedVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tls:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  tcp:
  - match:
    - port: 3000
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const invalidVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - route:
    - destination:
        host: rollout-service
        subset: stable
      weight: 100
    - destination:
        host: rollout-service
        subset: canary
      weight: 0
    - destination:
        host: example-service
        subset: stable
      weight: 25`

const invalidTlsVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tls:
  - invalid`

const invalidTcpVsvc = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  tcp:
  - invalid`

func extractTcpRoutes(t *testing.T, modifiedObj *unstructured.Unstructured) []VirtualServiceTCPRoute {
	routes, ok, err := unstructured.NestedSlice(modifiedObj.Object, "spec", "tcp")
	assert.Nil(t, err)
	assert.True(t, ok)
	routeBytes, _ := json.Marshal(routes)
	var tcpRoutes []VirtualServiceTCPRoute
	err = json.Unmarshal(routeBytes, &tcpRoutes)
	assert.Nil(t, err)
	return tcpRoutes
}

func assertTcpRouteWeightChanges(t *testing.T, tcpRoute VirtualServiceTCPRoute, portNum, canaryWeight, stableWeight int) {
	assertTcpRouteWeightChangesBase(t, tcpRoute, portNum, canaryWeight, stableWeight, "stable", "canary")
}

func assertTcpRouteWeightChangesPingPong(t *testing.T, tcpRoute VirtualServiceTCPRoute, portNum, canaryWeight, stableWeight int) {
	assertTcpRouteWeightChangesBase(t, tcpRoute, portNum, canaryWeight, stableWeight, "ping", "pong")
}

func assertTcpRouteWeightChangesBase(t *testing.T, tcpRoute VirtualServiceTCPRoute, portNum, canaryWeight, stableWeight int, stableSvc, canarySvc string) {
	portsMap := make(map[int64]bool)
	for _, routeMatch := range tcpRoute.Match {
		if routeMatch.Port != 0 {
			portsMap[routeMatch.Port] = true
		}
	}
	port := 0
	for portNumber := range portsMap {
		port = int(portNumber)
	}
	if portNum != 0 {
		assert.Equal(t, portNum, port)
	}
	checkDestination(t, tcpRoute.Route, stableSvc, stableWeight)
	checkDestination(t, tcpRoute.Route, canarySvc, canaryWeight)
}

func extractHttpRoutes(t *testing.T, modifiedObj *unstructured.Unstructured) []VirtualServiceHTTPRoute {
	routes, ok, err := unstructured.NestedSlice(modifiedObj.Object, "spec", "http")
	assert.Nil(t, err)
	assert.True(t, ok)
	routeBytes, _ := json.Marshal(routes)
	var httpRoutes []VirtualServiceHTTPRoute
	err = json.Unmarshal(routeBytes, &httpRoutes)
	assert.Nil(t, err)
	return httpRoutes
}

func assertHttpRouteWeightChanges(t *testing.T, httpRoute VirtualServiceHTTPRoute, routeName string, canaryWeight, stableWeight int) {
	assert.Equal(t, httpRoute.Name, routeName)
	checkDestination(t, httpRoute.Route, "stable", stableWeight)
	checkDestination(t, httpRoute.Route, "canary", canaryWeight)
}

func extractTlsRoutes(t *testing.T, modifiedObj *unstructured.Unstructured) []VirtualServiceTLSRoute {
	routes, ok, err := unstructured.NestedSlice(modifiedObj.Object, "spec", "tls")
	assert.Nil(t, err)
	assert.True(t, ok)
	routeBytes, _ := json.Marshal(routes)
	var tlsRoutes []VirtualServiceTLSRoute
	err = json.Unmarshal(routeBytes, &tlsRoutes)
	assert.Nil(t, err)
	return tlsRoutes
}

func assertTlsRouteWeightChanges(t *testing.T, tlsRoute VirtualServiceTLSRoute, snis []string, portNum, canaryWeight, stableWeight int) {
	assertTlsRouteWeightChangesBase(t, tlsRoute, snis, portNum, canaryWeight, stableWeight, "stable", "canary")
}

func assertTlsRouteWeightChangesPingPong(t *testing.T, tlsRoute VirtualServiceTLSRoute, snis []string, portNum, canaryWeight, stableWeight int) {
	assertTlsRouteWeightChangesBase(t, tlsRoute, snis, portNum, canaryWeight, stableWeight, "ping", "pong")
}

func assertTlsRouteWeightChangesBase(t *testing.T, tlsRoute VirtualServiceTLSRoute, snis []string, portNum, canaryWeight, stableWeight int, stableSvc, canarySvc string) {
	portsMap := make(map[int64]bool)
	sniHostsMap := make(map[string]bool)
	for _, routeMatch := range tlsRoute.Match {
		if routeMatch.Port != 0 {
			portsMap[routeMatch.Port] = true
		}
		for _, sniHost := range routeMatch.SNI {
			sniHostsMap[sniHost] = true
		}
	}
	port := 0
	for portNumber := range portsMap {
		port = int(portNumber)
	}
	sniHosts := []string{}
	for sniHostName := range sniHostsMap {
		sniHosts = append(sniHosts, sniHostName)
	}
	if portNum != 0 {
		assert.Equal(t, portNum, port)
	}
	if len(snis) != 0 {
		assert.Equal(t, evalUtils.Equal(snis, sniHosts), true)
	}
	checkDestination(t, tlsRoute.Route, stableSvc, stableWeight)
	checkDestination(t, tlsRoute.Route, canarySvc, canaryWeight)
}

func TestHttpReconcileWeightsBaseCase(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}),
	}

	// Test for both the HTTP VS & Mixed VS
	for _, vsvc := range []string{regularVsvc, regularMixedVsvcTwoHttpRoutes} {
		obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
		vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
		vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
		vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
		modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 10)
		assert.Nil(t, err)
		assert.NotNil(t, modifiedObj)

		// HTTP Routes
		httpRoutes := extractHttpRoutes(t, modifiedObj)

		// Assertions
		assertHttpRouteWeightChanges(t, httpRoutes[0], "primary", 10, 90)
		assertHttpRouteWeightChanges(t, httpRoutes[1], "secondary", 0, 100)
	}
}

func TestTlsReconcileWeightsBaseCase(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TLSRoute{
				{
					Port: 3000,
				},
			},
		),
	}

	// Test for both the TLS VS & Mixed VS
	for _, vsvc := range []string{regularTlsVsvc, regularMixedVsvcTwoTlsRoutes} {
		obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
		vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
		vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
		vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
		modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 30)
		assert.Nil(t, err)
		assert.NotNil(t, modifiedObj)

		// TLS Routes
		tlsRoutes := extractTlsRoutes(t, modifiedObj)

		// Assestions
		assertTlsRouteWeightChanges(t, tlsRoutes[0], nil, 3000, 30, 70)
		assertTlsRouteWeightChanges(t, tlsRoutes[1], nil, 3001, 0, 100)
	}
}

func TestTlsSniReconcileWeightsBaseCase(t *testing.T) {
	snis := []string{"foo.bar.com", "bar.foo.com", "localhost"}
	r := &Reconciler{
		rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TLSRoute{
				{
					SNIHosts: snis,
				},
			},
		),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTlsSniVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 30)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	// TLS Routes
	tlsRoutes := extractTlsRoutes(t, modifiedObj)

	// Assestions
	assertTlsRouteWeightChanges(t, tlsRoutes[0], snis, 0, 30, 70)
	assertTlsRouteWeightChanges(t, tlsRoutes[1], []string{"localhost"}, 3001, 0, 100)
}

func TestTlsPortAndSniReconcileWeightsBaseCase(t *testing.T) {
	snis := []string{"localhost"}
	r := &Reconciler{
		rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TLSRoute{
				{
					Port:     3001,
					SNIHosts: snis,
				},
			},
		),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTlsSniVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 30)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	// TLS Routes
	tlsRoutes := extractTlsRoutes(t, modifiedObj)

	// Assestions
	assertTlsRouteWeightChanges(t, tlsRoutes[1], []string{"localhost"}, 3001, 30, 70)
	assertTlsRouteWeightChanges(t, tlsRoutes[0], []string{"foo.bar.com", "bar.foo.com", "localhost"}, 0, 0, 100)
}

func TestTcpReconcileWeightsBaseCase(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TCPRoute{
				{
					Port: 3000,
				},
			},
		),
	}

	// Test for both the TCP VS & Mixed VS
	for _, vsvc := range []string{regularTcpVsvc, regularMixedVsvcTwoTcpRoutes} {
		obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
		vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
		vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
		vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
		modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 30)
		assert.Nil(t, err)
		assert.NotNil(t, modifiedObj)

		// TCP Routes
		tcpRoutes := extractTcpRoutes(t, modifiedObj)

		// Assestions
		assertTcpRouteWeightChanges(t, tcpRoutes[0], 3000, 30, 70)
		assertTcpRouteWeightChanges(t, tcpRoutes[1], 3001, 0, 100)
	}
}

func TestReconcileWeightsBaseCase(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithHttpAndTlsAndTcpRoutes("stable", "canary", "vsvc", []string{"primary"},
			[]v1alpha1.TLSRoute{
				{
					Port: 3000,
				},
			},
			[]v1alpha1.TCPRoute{
				{
					Port: 3000,
				},
			},
		),
	}
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularMixedVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 20)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, modifiedObj)

	// Assertions
	assertHttpRouteWeightChanges(t, httpRoutes[0], "primary", 20, 80)
	assertHttpRouteWeightChanges(t, httpRoutes[1], "secondary", 0, 100)

	// TLS Routes
	tlsRoutes := extractTlsRoutes(t, modifiedObj)

	// Assestions
	assertTlsRouteWeightChanges(t, tlsRoutes[0], nil, 3000, 20, 80)
	assertTlsRouteWeightChanges(t, tlsRoutes[1], nil, 3001, 0, 100)

	// TCP Routes
	tcpRoutes := extractTcpRoutes(t, modifiedObj)

	// Assestions
	assertTcpRouteWeightChanges(t, tcpRoutes[0], 3000, 20, 80)
	assertTcpRouteWeightChanges(t, tcpRoutes[1], 3001, 0, 100)
}

func TestReconcileWeightsPingPongBaseCase(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithHttpAndTlsAndTcpRoutesPingPong("vsvc", []string{"primary"},
			[]v1alpha1.TLSRoute{
				{
					Port: 3000,
				},
			},
			[]v1alpha1.TCPRoute{
				{
					Port: 3000,
				},
			},
		),
	}
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularMixedVsvcPingPong)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 20)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, modifiedObj)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, "primary")
	checkDestination(t, httpRoutes[0].Route, "ping", 80)
	checkDestination(t, httpRoutes[0].Route, "pong", 20)

	//assertHttpRouteWeightChanges(t, httpRoutes[1], "secondary", 0, 100)
	assert.Equal(t, httpRoutes[1].Name, "secondary")
	checkDestination(t, httpRoutes[1].Route, "ping", 100)
	checkDestination(t, httpRoutes[1].Route, "pong", 0)

	// TLS Routes
	tlsRoutes := extractTlsRoutes(t, modifiedObj)
	//
	// Assestions
	assertTlsRouteWeightChangesPingPong(t, tlsRoutes[0], nil, 3000, 20, 80)
	assertTlsRouteWeightChangesPingPong(t, tlsRoutes[1], nil, 3001, 0, 100)
	//
	// TCP Routes
	tcpRoutes := extractTcpRoutes(t, modifiedObj)

	// Assestions
	assertTcpRouteWeightChangesPingPong(t, tcpRoutes[0], 3000, 20, 80)
	assertTcpRouteWeightChangesPingPong(t, tcpRoutes[1], 3001, 0, 100)
}

func TestHttpReconcileInvalidVsvc(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"}),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	_, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 10)
	assert.NotNil(t, err)
}

func TestTlsReconcileInvalidVsvc(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithTlsRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TLSRoute{
				{
					Port: 3000,
				},
			},
		),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidTlsVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	_, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 10)
	assert.NotNil(t, err)
}

func TestTcpReconcileInvalidVsvc(t *testing.T) {
	r := &Reconciler{
		rollout: rolloutWithTcpRoutes("stable", "canary", "vsvc",
			[]v1alpha1.TCPRoute{
				{
					Port: 3000,
				},
			},
		),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidTcpVsvc)
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	_, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 10)
	assert.NotNil(t, err)
}

func TestInvalidPatches(t *testing.T) {
	patches := virtualServicePatches{{
		routeIndex:       0,
		routeType:        "http",
		destinationIndex: 0,
		weight:           10,
	}}
	{
		invalidHTTPRoute := make([]any, 1)
		invalidTlsRoute := make([]any, 1)
		invalidTcpRoute := make([]any, 1)
		invalidHTTPRoute[0] = "not a map"
		err := patches.patchVirtualService(invalidHTTPRoute, invalidTlsRoute, invalidTcpRoute)
		assert.Error(t, err, invalidCasting, "http[]", "map[string]interface")
	}
	{
		invalidHTTPRoute := []any{
			map[string]any{
				"route": "not a []interface",
			},
		}
		invalidTlsRoute := make([]any, 1)
		invalidTcpRoute := make([]any, 1)
		err := patches.patchVirtualService(invalidHTTPRoute, invalidTlsRoute, invalidTcpRoute)
		assert.Error(t, err, invalidCasting, "http[].route", "[]interface")
	}
	{
		invalidHTTPRoute := []any{
			map[string]any{
				"route": []any{
					"destination",
				},
			},
		}
		invalidTlsRoute := make([]any, 1)
		invalidTCPRoute := make([]any, 1)
		err := patches.patchVirtualService(invalidHTTPRoute, invalidTlsRoute, invalidTCPRoute)
		assert.Error(t, err, invalidCasting, "http[].route[].destination", "map[string]interface")
	}
}

func TestValidateHTTPRoutes(t *testing.T) {
	newRollout := func(routes []string) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						StableService: "stable",
						CanaryService: "canary",
						TrafficRouting: &v1alpha1.RolloutTrafficRouting{
							Istio: &v1alpha1.IstioTrafficRouting{
								VirtualService: &v1alpha1.IstioVirtualService{
									Routes: routes,
								},
							},
						},
					},
				},
			},
		}
	}
	httpRoutes := []VirtualServiceHTTPRoute{{
		Name: "test",
		Route: []VirtualServiceRouteDestination{{
			Destination: VirtualServiceDestination{
				Host: "stable",
			},
		}, {
			Destination: VirtualServiceDestination{
				Host: "canary",
			},
		}},
	}}
	rollout := newRollout([]string{"test"})
	vsvcRoutes := rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes

	err := ValidateHTTPRoutes(rollout, vsvcRoutes, httpRoutes)
	assert.Nil(t, err)

	rolloutWithNotFoundRoute := newRollout([]string{"not-found-route"})
	vsvcRoutes = rolloutWithNotFoundRoute.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	err = ValidateHTTPRoutes(rolloutWithNotFoundRoute, vsvcRoutes, httpRoutes)
	assert.Equal(t, "HTTP Route 'not-found-route' is not found in the defined Virtual Service.", err.Error())
}

func TestValidateTLSRoutes(t *testing.T) {
	newRollout := func(routes []string, tlsRoutes []v1alpha1.TLSRoute) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						StableService: "stable",
						CanaryService: "canary",
						TrafficRouting: &v1alpha1.RolloutTrafficRouting{
							Istio: &v1alpha1.IstioTrafficRouting{
								VirtualService: &v1alpha1.IstioVirtualService{
									Routes:    routes,
									TLSRoutes: tlsRoutes,
								},
							},
						},
					},
				},
			},
		}
	}
	tlsRoutes := []VirtualServiceTLSRoute{{
		Match: []TLSMatchAttributes{{
			Port: 3000,
		}},
		Route: []VirtualServiceRouteDestination{{
			Destination: VirtualServiceDestination{
				Host: "stable",
			},
		}},
	}}

	rollout := newRollout([]string{},
		[]v1alpha1.TLSRoute{
			{
				Port: 3000,
			},
		},
	)

	tlsRoutes[0].Route = []VirtualServiceRouteDestination{{
		Destination: VirtualServiceDestination{
			Host: "stable",
		},
	}, {
		Destination: VirtualServiceDestination{
			Host: "canary",
		},
	}}
	vsvcTLSRoutes := rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	err := ValidateTlsRoutes(rollout, vsvcTLSRoutes, tlsRoutes)
	assert.Nil(t, err)

	rolloutWithNotFoundRoute := newRollout([]string{},
		[]v1alpha1.TLSRoute{
			{
				Port: 2002,
			},
		},
	)
	vsvcTLSRoutes = rolloutWithNotFoundRoute.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	err = ValidateTlsRoutes(rolloutWithNotFoundRoute, vsvcTLSRoutes, tlsRoutes)
	assert.Equal(t, NoTlsRouteFoundError, err.Error())
}

func TestValidateTCPRoutes(t *testing.T) {
	newRollout := func(routes []string, tcpRoutes []v1alpha1.TCPRoute) *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			Spec: v1alpha1.RolloutSpec{
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{
						StableService: "stable",
						CanaryService: "canary",
						TrafficRouting: &v1alpha1.RolloutTrafficRouting{
							Istio: &v1alpha1.IstioTrafficRouting{
								VirtualService: &v1alpha1.IstioVirtualService{
									Routes:    routes,
									TCPRoutes: tcpRoutes,
								},
							},
						},
					},
				},
			},
		}
	}
	tcpRoutes := []VirtualServiceTCPRoute{{
		Match: []L4MatchAttributes{{
			Port: 3000,
		}},
		Route: []VirtualServiceRouteDestination{{
			Destination: VirtualServiceDestination{
				Host: "stable",
			},
		}},
	}}

	rollout := newRollout([]string{},
		[]v1alpha1.TCPRoute{
			{
				Port: 3000,
			},
		},
	)

	tcpRoutes[0].Route = []VirtualServiceRouteDestination{{
		Destination: VirtualServiceDestination{
			Host: "stable",
		},
	}, {
		Destination: VirtualServiceDestination{
			Host: "canary",
		},
	}}
	vsvcTCPRoutes := rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	err := ValidateTcpRoutes(rollout, vsvcTCPRoutes, tcpRoutes)
	assert.Nil(t, err)

	rolloutWithNotFoundRoute := newRollout([]string{},
		[]v1alpha1.TCPRoute{
			{
				Port: 2002,
			},
		},
	)
	vsvcTCPRoutes = rolloutWithNotFoundRoute.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	err = ValidateTcpRoutes(rolloutWithNotFoundRoute, vsvcTCPRoutes, tcpRoutes)
	assert.Equal(t, NoTcpRouteFoundError, err.Error())
}

func TestValidateHosts(t *testing.T) {
	hr := VirtualServiceHTTPRoute{
		Name: "test",
		Route: []VirtualServiceRouteDestination{{
			Destination: VirtualServiceDestination{
				Host: "stable",
			},
		}, {
			Destination: VirtualServiceDestination{
				Host: "canary",
			},
		}},
	}

	err := validateVirtualServiceRouteDestinations(hr.Route, "stable", "canary", nil)
	assert.Nil(t, err)

	err = validateVirtualServiceRouteDestinations(hr.Route, "not-found-stable", "canary", nil)
	assert.Equal(t, fmt.Errorf("Stable Service 'not-found-stable' not found in route"), err)

	err = validateVirtualServiceRouteDestinations(hr.Route, "stable", "not-found-canary", nil)
	assert.Equal(t, fmt.Errorf("Canary Service 'not-found-canary' not found in route"), err)

	hr.Route = []VirtualServiceRouteDestination{{
		Destination: VirtualServiceDestination{
			Host: "stable.namespace",
		},
	}, {
		Destination: VirtualServiceDestination{
			Host: "canary.namespace",
		},
	}}
	err = validateVirtualServiceRouteDestinations(hr.Route, "stable", "canary", nil)
	assert.Nil(t, err)
}

func TestValidateHTTPRoutesSubsets(t *testing.T) {
	rollout := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualService: &v1alpha1.IstioVirtualService{
								Routes: []string{"primary"},
							},
							DestinationRule: &v1alpha1.IstioDestinationRule{
								Name:             "subset",
								CanarySubsetName: "canary",
								StableSubsetName: "stable",
							},
						},
					},
				},
			},
		},
	}
	httpRoutes := []VirtualServiceHTTPRoute{{
		Name: "primary",
		Route: []VirtualServiceRouteDestination{
			{
				Destination: VirtualServiceDestination{
					Host:   "rollout",
					Subset: "stable",
				},
			},
			{
				Destination: VirtualServiceDestination{
					Host:   "rollout",
					Subset: "canary",
				},
			},
		},
	}}

	vsvcRoutes := rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes

	{
		// the good case
		err := ValidateHTTPRoutes(rollout, vsvcRoutes, httpRoutes)
		assert.NoError(t, err)
	}
	{
		// the stable subset doesnt exist
		rollout = rollout.DeepCopy()
		rollout.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.StableSubsetName = "doesntexist"
		err := ValidateHTTPRoutes(rollout, vsvcRoutes, httpRoutes)
		assert.EqualError(t, err, "Stable DestinationRule subset 'doesntexist' not found in route")
	}
	{
		// the canary subset doesnt exist
		rollout = rollout.DeepCopy()
		rollout.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.CanarySubsetName = "doesntexist"
		err := ValidateHTTPRoutes(rollout, vsvcRoutes, httpRoutes)
		assert.EqualError(t, err, "Canary DestinationRule subset 'doesntexist' not found in route")
	}
}

func rolloutWithDestinationRule(additionalSubsetNames []string) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: metav1.NamespaceDefault,
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualService: &v1alpha1.IstioVirtualService{
								Routes: []string{"primary"},
							},
							DestinationRule: &v1alpha1.IstioDestinationRule{
								Name:                  "istio-destrule",
								CanarySubsetName:      "canary",
								StableSubsetName:      "stable",
								AdditionalSubsetNames: additionalSubsetNames,
							},
						},
					},
				},
			},
		},
	}
}

//Multiple Virtual Service Support Unit Tests

func multiVsRollout(stableSvc string, canarySvc string, multipleVirtualService []v1alpha1.IstioVirtualService) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: stableSvc,
					CanaryService: canarySvc,
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualServices: multipleVirtualService,
						},
					},
				},
			},
		},
	}
}

const sampleRouteVirtualService1 = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc1
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: secondary
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const sampleRouteVirtualService2 = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc2
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: blue-green
    route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const regularVsvcWithExtra = `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  gateways:
  - istio-rollout-gateway
  hosts:
  - istio-rollout.dev.argoproj.io
  http:
  - name: primary
    retries:
      attempts: 3
      perTryTimeout: 10s
      retryOn: 'gateway-error,connect-failure,refused-stream'
    route:
    - destination:
        host: 'stable'
        port:
          number: 8443
      weight: 100
    - destination:
        host: canary
        port:
          number: 8443
      weight: 0
  - name: secondary
    retries:
      attempts: 3
      perTryTimeout: 10s
      retryOn: 'gateway-error,connect-failure,refused-stream'
    corsPolicy:
      allowOrigins:
        - exact: https://example.com
      allowMethods:
        - POST
        - GET
      allowCredentials: false
      allowHeaders:
        - X-Foo-Bar
      maxAge: "24h"
    route:
    - destination:
        host: 'stable'
        port:
          number: 8443
      weight: 100
    - destination:
        host: canary
        port:
          number: 8443
      weight: 0`

func TestMultipleVirtualServiceConfigured(t *testing.T) {
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: []string{"primary", "secondary"}}, {Name: "vsvc2", Routes: []string{"blue-green"}}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	mvsvc := istioutil.MultipleVirtualServiceConfigured(ro)
	assert.Equal(t, true, mvsvc)
	istioVirtualService := &v1alpha1.IstioVirtualService{
		Name:   "vsvc",
		Routes: []string{"primary"},
	}
	ro = rollout("stable", "canary", istioVirtualService)
	mvsvc = istioutil.MultipleVirtualServiceConfigured(ro)
	assert.Equal(t, false, mvsvc)
}

// This Testcase validates the reconcileVirtualService using VirtualServices configuration
func TestMultipleVirtualServiceReconcileWeightsBaseCase(t *testing.T) {
	multipleVirtualService := []v1alpha1.IstioVirtualService{{
		Name:      "vsvc",
		Routes:    []string{"secondary"},
		TLSRoutes: []v1alpha1.TLSRoute{{Port: 3000}},
		TCPRoutes: []v1alpha1.TCPRoute{{Port: 3000}},
	}}
	mr := &Reconciler{
		rollout: multiVsRollout("stable", "canary", multipleVirtualService),
	}

	obj := unstructuredutil.StrToUnstructuredUnsafe(regularMixedVsvc)

	// Choosing the second virtual service i.e., secondary
	vsvc := mr.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualServices[0]
	modifiedObj, _, err := mr.reconcileVirtualService(obj, vsvc.Routes, vsvc.TLSRoutes, vsvc.TCPRoutes, 20)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, modifiedObj)

	// Assertions
	assertHttpRouteWeightChanges(t, httpRoutes[0], "primary", 0, 100)
	assertHttpRouteWeightChanges(t, httpRoutes[1], "secondary", 20, 80)

	// TLS Routes
	tlsRoutes := extractTlsRoutes(t, modifiedObj)

	// Assestions
	assertTlsRouteWeightChanges(t, tlsRoutes[0], nil, 3000, 20, 80)
	assertTlsRouteWeightChanges(t, tlsRoutes[1], nil, 3001, 0, 100)
}

func TestGetHttpRouteIndexesToPatch(t *testing.T) {
	t.Run("the rollout has no managed routes defined", func(t *testing.T) {
		httpRoutes := []VirtualServiceHTTPRoute{
			{Name: "foo", Match: nil},
			{Name: "", Match: nil},
		}

		indexes, err := getHttpRouteIndexesToPatch([]string{}, httpRoutes)
		assert.NoError(t, err)
		assert.Equal(t, []int{1}, indexes)
	})

	t.Run("the rollout has managed routes defined", func(t *testing.T) {
		httpRoutes := []VirtualServiceHTTPRoute{
			{Name: "foo", Match: nil},
			{Name: "bar", Match: nil},
		}

		indexes, err := getHttpRouteIndexesToPatch([]string{"foo", "bar"}, httpRoutes)
		assert.NoError(t, err)
		assert.Equal(t, []int{0, 1}, indexes)
	})

	t.Run("the rollout has only one managed route defined", func(t *testing.T) {
		httpRoutes := []VirtualServiceHTTPRoute{
			{Name: "foo", Match: nil},
		}

		indexes, err := getHttpRouteIndexesToPatch([]string{}, httpRoutes)
		assert.NoError(t, err)
		assert.Equal(t, []int{0}, indexes)
	})

	t.Run("http route is not found", func(t *testing.T) {
		httpRoutes := []VirtualServiceHTTPRoute{
			{Name: "foo", Match: nil},
		}

		indexes, err := getHttpRouteIndexesToPatch([]string{"bar"}, httpRoutes)
		assert.Equal(t, "HTTP Route 'bar' is not found in the defined Virtual Service.", err.Error())
		assert.Nil(t, indexes)
	})
}
