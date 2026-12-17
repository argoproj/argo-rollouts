package istio

import (
	"context"
	"encoding/json"
	"fmt"

	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	unstructured "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/dynamic/dynamiclister"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	testutil "github.com/argoproj/argo-rollouts/test/util"
	evalUtils "github.com/argoproj/argo-rollouts/utils/evaluate"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	"github.com/argoproj/argo-rollouts/utils/record"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

const NoTlsRouteFoundError = "No matching TLS routes found in the defined Virtual Service."

const NoTcpRouteFoundError = "No matching TCP routes found in the defined Virtual Service."

func getIstioListers(client dynamic.Interface) (dynamiclister.Lister, dynamiclister.Lister) {
	vsvcGVR := istioutil.GetIstioVirtualServiceGVR()
	druleGVR := istioutil.GetIstioDestinationRuleGVR()
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(client, 0)
	istioVirtualServiceInformer := dynamicInformerFactory.ForResource(vsvcGVR).Informer()
	destinationRuleInformer := dynamicInformerFactory.ForResource(druleGVR).Informer()
	stopCh := make(chan struct{})
	dynamicInformerFactory.Start(stopCh)
	dynamicInformerFactory.WaitForCacheSync(stopCh)
	close(stopCh)
	vsvcLister := dynamiclister.New(istioVirtualServiceInformer.GetIndexer(), vsvcGVR)
	druleLister := dynamiclister.New(destinationRuleInformer.GetIndexer(), druleGVR)
	return vsvcLister, druleLister
}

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

func TestHttpReconcileMultipleDestRule(t *testing.T) {
	additionalSubsetNames := []string{"stable-subset"}
	ro := rolloutWithDestinationRule(additionalSubsetNames)
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name = "vsvc"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil

	dRule1 := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  host: rollout-service
  subsets:
  - name: stable
  - name: canary
`)

	dRule2 := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: additional-istio-destrule
  namespace: default
spec:
  host: additional-service
  subsets:
  - name: stable-subset
`)
	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteSubsetMultipleDestRuleVsvc)
	client := testutil.NewFakeDynamicClient(obj, dRule1, dRule2)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	vsvcTLSRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TLSRoutes
	vsvcTCPRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.TCPRoutes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, vsvcTLSRoutes, vsvcTCPRoutes, 10)
	assert.Nil(t, err)
	assert.NotNil(t, modifiedObj)

	httpRoutes := extractHttpRoutes(t, modifiedObj)

	// Assertions
	assert.Equal(t, httpRoutes[0].Route[0].Destination.Host, "rollout-service")
	assert.Equal(t, httpRoutes[0].Route[1].Destination.Host, "rollout-service")
	if httpRoutes[0].Route[0].Destination.Subset == "stable" || httpRoutes[0].Route[1].Destination.Subset == "canary" {
		assert.Equal(t, httpRoutes[0].Route[0].Weight, int64(70))
		assert.Equal(t, httpRoutes[0].Route[1].Weight, int64(10))
	} else {
		assert.Equal(t, httpRoutes[0].Route[0].Weight, int64(10))
		assert.Equal(t, httpRoutes[0].Route[1].Weight, int64(90))
	}

	assert.Equal(t, httpRoutes[0].Route[2].Destination.Host, "additional-service")
	assert.Equal(t, httpRoutes[0].Route[2].Destination.Subset, "stable-subset")
	assert.Equal(t, httpRoutes[0].Route[2].Weight, int64(20))
}

func TestHttpReconcileHeaderRouteHostBased(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	const headerName = "test-header-route"
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: headerName,
	},
	}...)

	// Test for both the HTTP VS & Mixed VS
	hr := &v1alpha1.SetHeaderRoute{
		Name: headerName,
		Match: []v1alpha1.HeaderRoutingMatch{
			{
				HeaderName:  "agent",
				HeaderValue: &v1alpha1.StringMatch{Exact: "firefox"},
			},
		},
	}

	err := r.SetHeaderRoute(hr)
	assert.Nil(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, headerName)
	checkDestination(t, httpRoutes[0].Route, "canary", 100)
	assert.Equal(t, len(httpRoutes[0].Route), 1)
	assert.Equal(t, httpRoutes[1].Name, "primary")
	checkDestination(t, httpRoutes[1].Route, "stable", 100)
	assert.Equal(t, httpRoutes[2].Name, "secondary")

	err = r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
		Name: headerName,
	})
	assert.Nil(t, err)

	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	// Assertions
	assert.Equal(t, httpRoutes[0].Name, "primary")
	assert.Equal(t, httpRoutes[1].Name, "secondary")
}

func TestHttpReconcileHeaderRouteSubsetBased(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	const StableSubsetName = "stable-subset"
	const CanarySubsetName = "canary-subset"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name = "vsvc"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.StableSubsetName = StableSubsetName
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.CanarySubsetName = CanarySubsetName
	dRule := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  host: rollout-service
  subsets:
  - name: stable-subset
  - name: canary-subset
`)

	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteSubsetVsvc)
	client := testutil.NewFakeDynamicClient(obj, dRule)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	const headerName = "test-header-route"
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: headerName,
	},
	}...)

	hr := &v1alpha1.SetHeaderRoute{
		Name: headerName,
		Match: []v1alpha1.HeaderRoutingMatch{
			{
				HeaderName: "agent",
				HeaderValue: &v1alpha1.StringMatch{
					Regex: "firefox",
				},
			},
		},
	}

	err := r.SetHeaderRoute(hr)
	assert.Nil(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, headerName)
	assert.Equal(t, httpRoutes[0].Route[0].Destination.Host, "rollout-service")
	assert.Equal(t, httpRoutes[0].Route[0].Destination.Subset, "canary-subset")
}

func TestHttpReconcileHeaderRouteWithExtra(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvcWithExtra)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	const headerName = "test-header-route"
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: headerName,
	},
	}...)

	// Test for both the HTTP VS & Mixed VS
	hr := &v1alpha1.SetHeaderRoute{
		Name: headerName,
		Match: []v1alpha1.HeaderRoutingMatch{
			{
				HeaderName:  "agent",
				HeaderValue: &v1alpha1.StringMatch{Exact: "firefox"},
			},
		},
	}

	err := r.SetHeaderRoute(hr)
	assert.Nil(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, headerName)
	checkDestination(t, httpRoutes[0].Route, "canary", 100)
	assert.Equal(t, len(httpRoutes[0].Route), 1)
	assert.Equal(t, httpRoutes[1].Name, "primary")
	checkDestination(t, httpRoutes[1].Route, "stable", 100)
	assert.Equal(t, httpRoutes[2].Name, "secondary")

	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	// Assertions
	assert.Equal(t, httpRoutes[0].Name, headerName)
	assert.Equal(t, httpRoutes[1].Name, "primary")
	assert.Equal(t, httpRoutes[2].Name, "secondary")

	routes, found, err := unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.True(t, found)

	r0 := routes[0].(map[string]any)
	route, found := r0["route"].([]any)
	assert.True(t, found)

	port1 := route[0].(map[string]any)["destination"].(map[string]any)["port"].(map[string]any)["number"]
	assert.True(t, port1 == int64(8443))

	r1 := routes[1].(map[string]any)
	_, found = r1["retries"]
	assert.True(t, found)

	r2 := routes[2].(map[string]any)
	_, found = r2["retries"]
	assert.True(t, found)
	_, found = r2["corsPolicy"]
	assert.True(t, found)

	r.RemoveManagedRoutes()
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	routes, found, err = unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.True(t, found)

	r0 = routes[0].(map[string]any)
	route, found = r0["route"].([]any)
	assert.True(t, found)

	port1 = route[0].(map[string]any)["destination"].(map[string]any)["port"].(map[string]any)["number"]
	assert.True(t, port1 == float64(8443))

	r2 = routes[1].(map[string]any)
	_, found = r2["retries"]
	assert.True(t, found)
	_, found = r2["corsPolicy"]
	assert.True(t, found)

}

func TestReconcileUpdateHeader(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{
		Name: "test-mirror-1",
	})
	AssertReconcileUpdateHeader(t, regularVsvc, ro)
}

func AssertReconcileUpdateHeader(t *testing.T, vsvc string, ro *v1alpha1.Rollout) *dynamicfake.FakeDynamicClient {
	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	var setHeader = &v1alpha1.SetHeaderRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.HeaderRoutingMatch{
			{
				HeaderName: "browser",
				HeaderValue: &v1alpha1.StringMatch{
					Prefix: "Firefox",
				},
			},
		},
	}
	err := r.SetHeaderRoute(setHeader)

	assert.Nil(t, err)

	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	return client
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

func TestReconcileUpdateVirtualService(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	AssertReconcileUpdateVirtualService(t, regularVsvc, ro)
}

func TestTlsReconcileUpdateVirtualService(t *testing.T) {
	ro := rolloutWithTlsRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TLSRoute{
			{
				Port: 3000,
			},
		},
	)
	AssertReconcileUpdateVirtualService(t, regularTlsVsvc, ro)
}

func TestTcpReconcileUpdateVirtualService(t *testing.T) {
	ro := rolloutWithTcpRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TCPRoute{
			{
				Port: 3000,
			},
		},
	)
	AssertReconcileUpdateVirtualService(t, regularTcpVsvc, ro)
}

func AssertReconcileUpdateVirtualService(t *testing.T, vsvc string, ro *v1alpha1.Rollout) *dynamicfake.FakeDynamicClient {
	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(10)
	assert.Nil(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	return client
}

func TestReconcileNoChanges(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	err := r.SetWeight(0)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 1)
	assert.Equal(t, "get", client.Actions()[0].GetVerb())
}

func TestReconcileVirtualServiceExperimentStep(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	additionalDestinations := []v1alpha1.WeightDestination{
		{
			ServiceName:     "exp-svc",
			PodTemplateHash: "",
			Weight:          20,
		},
	}
	// Set weight with additionalDestination
	err := r.SetWeight(10, additionalDestinations...)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 2)
	assert.Equal(t, "get", client.Actions()[0].GetVerb())
	assert.Equal(t, "update", client.Actions()[1].GetVerb())
	// Change weight of additionalDestination
	additionalDestinations[0].Weight = 10
	err = r.SetWeight(10, additionalDestinations...)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 4)
	assert.Equal(t, "get", client.Actions()[2].GetVerb())
	assert.Equal(t, "update", client.Actions()[3].GetVerb())
	// Delete additionalDestination
	err = r.SetWeight(10)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 6)
	assert.Equal(t, "get", client.Actions()[4].GetVerb())
	assert.Equal(t, "update", client.Actions()[5].GetVerb())
}

func TestHostSplitExperimentStep(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	additionalDestinations := []v1alpha1.WeightDestination{
		{
			ServiceName:     "exp-svc",
			PodTemplateHash: "",
			Weight:          20,
		},
	}
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, nil, nil, 10, additionalDestinations...)
	assert.Nil(t, err)
	// Create route for experiment service
	httpRoutes := extractHttpRoutes(t, modifiedObj)
	checkDestination(t, httpRoutes[0].Route, "stable", 70)
	checkDestination(t, httpRoutes[0].Route, "canary", 10)
	checkDestination(t, httpRoutes[0].Route, "exp-svc", 20)
	// Delete route for experiment service if no additionalDestinations specified
	modifiedObj, _, err = r.reconcileVirtualService(obj, vsvcRoutes, nil, nil, 10)
	assert.Nil(t, err)
	httpRoutes = extractHttpRoutes(t, modifiedObj)
	checkDestination(t, httpRoutes[0].Route, "stable", 90)
	checkDestination(t, httpRoutes[0].Route, "canary", 10)
}

// TestHostSplitExperimentStepMultipleServicesRemoved verifies that when an
// experiment adds more than one destination to a route, all of them are
// removed once the experiment completes. Deleting multiple destinations used
// to leave one behind because the deletions were applied in ascending index
// order, so the first deletion shifted the indices of the remaining ones.
func TestHostSplitExperimentStepMultipleServicesRemoved(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	additionalDestinations := []v1alpha1.WeightDestination{
		{ServiceName: "exp-baseline", PodTemplateHash: "", Weight: 20},
		{ServiceName: "exp-canary", PodTemplateHash: "", Weight: 20},
	}
	vsvcRoutes := r.rollout.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes

	// Create routes for both experiment services.
	modifiedObj, _, err := r.reconcileVirtualService(obj, vsvcRoutes, nil, nil, 10, additionalDestinations...)
	assert.Nil(t, err)
	httpRoutes := extractHttpRoutes(t, modifiedObj)
	assert.Len(t, httpRoutes[0].Route, 4)
	checkDestination(t, httpRoutes[0].Route, "stable", 50)
	checkDestination(t, httpRoutes[0].Route, "canary", 10)
	checkDestination(t, httpRoutes[0].Route, "exp-baseline", 20)
	checkDestination(t, httpRoutes[0].Route, "exp-canary", 20)

	// With no additionalDestinations, both experiment services must be removed,
	// leaving only stable and canary.
	modifiedObj, _, err = r.reconcileVirtualService(modifiedObj, vsvcRoutes, nil, nil, 10)
	assert.Nil(t, err)
	httpRoutes = extractHttpRoutes(t, modifiedObj)
	assert.Len(t, httpRoutes[0].Route, 2)
	checkDestination(t, httpRoutes[0].Route, "stable", 90)
	checkDestination(t, httpRoutes[0].Route, "canary", 10)
	for _, dest := range httpRoutes[0].Route {
		assert.NotContains(t, []string{"exp-baseline", "exp-canary"}, dest.Destination.Host,
			"experiment destination %q should have been removed", dest.Destination.Host)
	}
}

func TestTlsReconcileNoChanges(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTlsVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithTlsRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TLSRoute{
			{
				Port: 3001,
			},
		},
	)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	err := r.SetWeight(0)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 1)
	assert.Equal(t, "get", client.Actions()[0].GetVerb())
}

func TestTcpReconcileNoChanges(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTcpVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithTcpRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TCPRoute{
			{
				Port: 3001,
			},
		},
	)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	err := r.SetWeight(0)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 1)
	assert.Equal(t, "get", client.Actions()[0].GetVerb())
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

func TestReconcileInvalidValidation(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"route-not-found"})
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "HTTP Route 'route-not-found' is not found in the defined Virtual Service.", err.Error())
}

func TestTlsReconcileInvalidValidation(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTlsVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithTlsRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TLSRoute{
			{
				Port: 1001,
			},
		},
	)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, NoTlsRouteFoundError, err.Error())
}

func TestTcpReconcileInvalidValidation(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTcpVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithTcpRoutes("stable", "canary", "vsvc",
		[]v1alpha1.TCPRoute{
			{
				Port: 1001,
			},
		},
	)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, NoTcpRouteFoundError, err.Error())
}

func TestReconcileVirtualServiceNotFound(t *testing.T) {
	client := testutil.NewFakeDynamicClient()
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(10)
	assert.NotNil(t, err)
	assert.True(t, k8serrors.IsNotFound(err))
}

// TestReconcileAmbiguousRoutes tests when we omit route names and there are multiple routes in the VirtualService
func TestReconcileAmbiguousRoutes(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", nil)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "spec.http[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.routes", err.Error())
}

func TestTlsReconcileAmbiguousRoutes(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTlsVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", nil)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "spec.tls[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.tlsRoutes", err.Error())
}

func TestTcpReconcileAmbiguousRoutes(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularTcpVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	ro := rolloutWithTcpRoutes("stable", "canary", "vsvc", nil)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "spec.tcp[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.tcpRoutes", err.Error())
}

// TestReconcileInferredSingleRoute we can support case where we infer the only route in the VirtualService
func TestHttpReconcileInferredSingleRoute(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", nil)
	client := AssertReconcileUpdateVirtualService(t, singleRouteVsvc, ro)

	// Verify we actually made the correct change
	vsvcUn, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	vsHttpRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "http")
	routeBytes, _ := json.Marshal(vsHttpRoutes)
	var httpRoutes []VirtualServiceHTTPRoute
	err = json.Unmarshal(routeBytes, &httpRoutes)
	assert.Nil(t, err)
	route := httpRoutes[0]
	checkDestination(t, route.Route, "stable", 90)
	checkDestination(t, route.Route, "canary", 10)
}

func TestTlsReconcileInferredSingleRoute(t *testing.T) {
	ro := rolloutWithTlsRoutes("stable", "canary", "vsvc", nil)
	client := AssertReconcileUpdateVirtualService(t, singleRouteTlsVsvc, ro)

	// Verify we actually made the correct change
	vsvcUn, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	vsTlsRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "tls")
	routeBytes, _ := json.Marshal(vsTlsRoutes)
	var tlsRoutes []VirtualServiceTLSRoute
	err = json.Unmarshal(routeBytes, &tlsRoutes)
	assert.Nil(t, err)
	route := tlsRoutes[0]
	checkDestination(t, route.Route, "stable", 90)
	checkDestination(t, route.Route, "canary", 10)
}

func TestTcpReconcileInferredSingleRoute(t *testing.T) {
	ro := rolloutWithTcpRoutes("stable", "canary", "vsvc", nil)
	client := AssertReconcileUpdateVirtualService(t, singleRouteTcpVsvc, ro)

	// Verify we actually made the correct change
	vsvcUn, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	vsTcpRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "tcp")
	routeBytes, _ := json.Marshal(vsTcpRoutes)
	var tcpRoutes []VirtualServiceTCPRoute
	err = json.Unmarshal(routeBytes, &tcpRoutes)
	assert.Nil(t, err)
	route := tcpRoutes[0]
	checkDestination(t, route.Route, "stable", 90)
	checkDestination(t, route.Route, "canary", 10)
}

func TestReconcileInferredSingleRoute(t *testing.T) {
	ro := rolloutWithHttpAndTlsAndTcpRoutes("stable", "canary", "vsvc", nil, nil, nil)
	client := AssertReconcileUpdateVirtualService(t, singleRouteMixedVsvc, ro)

	// Verify we actually made the correct change
	vsvcUn, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)

	// HTTP Routes
	vsHttpRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "http")
	routeBytes, _ := json.Marshal(vsHttpRoutes)
	var httpRoutes []VirtualServiceHTTPRoute
	err = json.Unmarshal(routeBytes, &httpRoutes)
	assert.Nil(t, err)
	httpRoute := httpRoutes[0]
	checkDestination(t, httpRoute.Route, "stable", 90)
	checkDestination(t, httpRoute.Route, "canary", 10)

	// TLS Routes
	vsTlsRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "tls")
	routeBytes, _ = json.Marshal(vsTlsRoutes)
	var tlsRoutes []VirtualServiceTLSRoute
	err = json.Unmarshal(routeBytes, &tlsRoutes)
	assert.Nil(t, err)
	tlsRoute := tlsRoutes[0]
	checkDestination(t, tlsRoute.Route, "stable", 90)
	checkDestination(t, tlsRoute.Route, "canary", 10)

	// TCP Routes
	vsTcpRoutes, _, _ := unstructured.NestedSlice(vsvcUn.Object, "spec", "tcp")
	routeBytes, _ = json.Marshal(vsTcpRoutes)
	var tcpRoutes []VirtualServiceTCPRoute
	err = json.Unmarshal(routeBytes, &tcpRoutes)
	assert.Nil(t, err)
	tcpRoute := tcpRoutes[0]
	checkDestination(t, tcpRoute.Route, "stable", 90)
	checkDestination(t, tcpRoute.Route, "canary", 10)
}

func TestType(t *testing.T) {
	client := testutil.NewFakeDynamicClient()
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	assert.Equal(t, Type, r.Type())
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

// TestUpdateHashWithListers verifies behavior of UpdateHash when using informers/listers
func TestUpdateHashAdditionalFieldsWithListers(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	obj := unstructuredutil.StrToUnstructuredUnsafe(`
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
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())

	dRuleUn, err := client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)

	dRuleUnBytes, err := json.Marshal(dRuleUn)
	assert.NoError(t, err)
	assert.Equal(t, `{"apiVersion":"networking.istio.io/v1alpha3","kind":"DestinationRule","metadata":{"annotations":{"argo-rollouts.argoproj.io/managed-by-rollouts":"rollout"},"name":"istio-destrule","namespace":"default"},"spec":{"host":"ratings.prod.svc.cluster.local","subsets":[{"labels":{"rollouts-pod-template-hash":"def456","version":"v3"},"name":"stable"},{"labels":{"rollouts-pod-template-hash":"abc123"},"name":"canary","trafficPolicy":{"loadBalancer":{"simple":"ROUND_ROBIN"}}}],"trafficPolicy":{"loadBalancer":{"simple":"LEAST_CONN"}}}}`,
		string(dRuleUnBytes))

	_, dRule, _, err := unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Equal(t, dRule.Annotations[v1alpha1.ManagedByRolloutsKey], "rollout")
	assert.Equal(t, dRule.Spec.Subsets[0].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "def456")
	assert.Equal(t, dRule.Spec.Subsets[1].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "abc123")
	assert.Nil(t, dRule.Spec.Subsets[0].Extra)
	assert.NotNil(t, dRule.Spec.Subsets[1].Extra)

	jsonBytes, err := json.Marshal(dRule)
	assert.NoError(t, err)
	assert.Equal(t, `{"metadata":{"name":"istio-destrule","namespace":"default","annotations":{"argo-rollouts.argoproj.io/managed-by-rollouts":"rollout"}},"spec":{"host":"ratings.prod.svc.cluster.local","subsets":[{"name":"stable","labels":{"rollouts-pod-template-hash":"def456","version":"v3"}},{"name":"canary","labels":{"rollouts-pod-template-hash":"abc123"},"Extra":{"trafficPolicy":{"loadBalancer":{"simple":"ROUND_ROBIN"}}}}]}}`,
		string(jsonBytes))
}

// TestUpdateHashWithListers verifies behavior of UpdateHash when using informers/listers
func TestUpdateHashWithListers(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  subsets:
  - name: stable
  - name: canary
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())

	dRuleUn, err := client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)
	_, dRule, _, err := unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Equal(t, dRule.Annotations[v1alpha1.ManagedByRolloutsKey], "rollout")
	assert.Equal(t, dRule.Spec.Subsets[0].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "def456")
	assert.Equal(t, dRule.Spec.Subsets[1].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "abc123")
}

// TestUpdateHashNoChange verifies we don't make any API calls when there are no changes necessary to the destinationRule
func TestUpdateHashNoChange(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
  annotations:
    argo-rollouts.argoproj.io/managed-by-rollouts: rollout
spec:
  host: ratings.prod.svc.cluster.local
  subsets:
  - name: stable
    labels:
      rollouts-pod-template-hash: def456
  - name: canary
    labels:
      rollouts-pod-template-hash: abc123
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 0)
}

// TestUpdateHashWithListers verifies behavior of UpdateHash when we do not yet have a lister/informer
func TestUpdateHashWithoutListers(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  subsets:
  - name: stable
  - name: canary
`)
	client := testutil.NewFakeDynamicClient(obj)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 2)
	assert.Equal(t, "get", actions[0].GetVerb())
	assert.Equal(t, "update", actions[1].GetVerb())

	dRuleUn, err := client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)
	_, dRule, _, err := unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Equal(t, dRule.Annotations[v1alpha1.ManagedByRolloutsKey], "rollout")
	assert.Equal(t, dRule.Spec.Subsets[0].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "def456")
	assert.Equal(t, dRule.Spec.Subsets[1].Labels[v1alpha1.DefaultRolloutUniqueLabelKey], "abc123")
}

func TestUpdateHashDestinationRuleNotFound(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	client := testutil.NewFakeDynamicClient()
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	actions := client.Actions()
	assert.Len(t, actions, 0)
	assert.EqualError(t, err, "destinationrules.networking.istio.io \"istio-destrule\" not found")
}

func TestUpdateHashWithAdditionalDestinations(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  subsets:
  - name: stable
  - name: canary
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// UpdateHash for 1 additional destination
	additionalDestinations := []v1alpha1.WeightDestination{
		{
			ServiceName:     "exp-svc",
			PodTemplateHash: "exp-hash",
			Weight:          20,
		},
	}
	err := r.UpdateHash("abc123", "def456", additionalDestinations...)
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	dRuleUn, err := client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)
	_, dRule, _, err := unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Equal(t, dRule.Annotations[v1alpha1.ManagedByRolloutsKey], "rollout")
	assert.Len(t, dRule.Spec.Subsets, 3)
	assert.Equal(t, "def456", dRule.Spec.Subsets[0].Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
	assert.Equal(t, "abc123", dRule.Spec.Subsets[1].Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
	assert.Equal(t, "exp-svc", dRule.Spec.Subsets[2].Name)
	assert.Equal(t, "exp-hash", dRule.Spec.Subsets[2].Labels[v1alpha1.DefaultRolloutUniqueLabelKey])

	// Add another additionalDestination
	client = testutil.NewFakeDynamicClient(dRuleUn)
	vsvcLister, druleLister = getIstioListers(client)
	r = NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	additionalDestinations = append(additionalDestinations, v1alpha1.WeightDestination{
		ServiceName:     "exp-svc2",
		PodTemplateHash: "exp-hash2",
		Weight:          40,
	},
	)
	err = r.UpdateHash("abc123", "def456", additionalDestinations...)
	assert.NoError(t, err)
	actions = client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	dRuleUn, err = client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)
	_, dRule, _, err = unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Len(t, dRule.Spec.Subsets, 4)
	assert.Equal(t, "exp-svc2", dRule.Spec.Subsets[3].Name)
	assert.Equal(t, "exp-hash2", dRule.Spec.Subsets[3].Labels[v1alpha1.DefaultRolloutUniqueLabelKey])

	// Remove 1 of additionalDestinations
	client = testutil.NewFakeDynamicClient(dRuleUn)
	vsvcLister, druleLister = getIstioListers(client)
	r = NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err = r.UpdateHash("abc123", "def456", additionalDestinations[1])
	assert.NoError(t, err)
	actions = client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	dRuleUn, err = client.Resource(istioutil.GetIstioDestinationRuleGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "istio-destrule", metav1.GetOptions{})
	assert.NoError(t, err)
	_, dRule, _, err = unstructuredToDestinationRules(dRuleUn)
	assert.NoError(t, err)
	assert.Len(t, dRule.Spec.Subsets, 3)
	assert.Equal(t, "exp-svc2", dRule.Spec.Subsets[2].Name)
	assert.Equal(t, "exp-hash2", dRule.Spec.Subsets[2].Labels[v1alpha1.DefaultRolloutUniqueLabelKey])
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

const singleRouteMultipleVirtualService1 = `apiVersion: networking.istio.io/v1alpha3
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
  - route:
    - destination:
        host: 'stable'
      weight: 100
    - destination:
        host: canary
      weight: 0`

const singleRouteMultipleVirtualService2 = `apiVersion: networking.istio.io/v1alpha3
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
  - route:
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

func TestMultipleVirtualServiceReconcileNoChanges(t *testing.T) {
	obj1 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService1)
	obj2 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService2)
	client := testutil.NewFakeDynamicClient(obj1, obj2)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: []string{"primary", "secondary"}}, {Name: "vsvc2", Routes: []string{"blue-green"}}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)
	err := r.SetWeight(0)
	assert.Nil(t, err)
	assert.Len(t, client.Actions(), 2)
	assert.Equal(t, "get", client.Actions()[0].GetVerb())
	assert.Equal(t, "get", client.Actions()[1].GetVerb())
}

func TestMultipleVirtualServiceReconcileUpdateVirtualServices(t *testing.T) {
	obj1 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService1)
	obj2 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService2)
	client := testutil.NewFakeDynamicClient(obj1, obj2)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: []string{"primary", "secondary"}}, {Name: "vsvc2", Routes: []string{"blue-green"}}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(10)
	assert.Nil(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 2)
	assert.Equal(t, "update", actions[0].GetVerb())
	assert.Equal(t, "update", actions[1].GetVerb())
}

func TestMultipleVirtualServiceReconcileInvalidValidation(t *testing.T) {
	obj1 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService1)
	obj2 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService2)
	client := testutil.NewFakeDynamicClient(obj1, obj2)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: []string{"route-not-found"}}, {Name: "vsvc2", Routes: []string{"route-not-found"}}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "HTTP Route 'route-not-found' is not found in the defined Virtual Service.", err.Error())
}

func TestMultipleVirtualServiceReconcileVirtualServiceNotFound(t *testing.T) {
	obj := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService1)
	client := testutil.NewFakeDynamicClient(obj)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: []string{"primary", "secondary"}}, {Name: "vsvc2", Routes: []string{"blue-green"}}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(10)
	assert.NotNil(t, err)
	assert.True(t, k8serrors.IsNotFound(err))
}

// TestReconcileAmbiguousRoutes tests when we omit route names and there are multiple routes in the VirtualService
func TestMultipleVirtualServiceReconcileAmbiguousRoutes(t *testing.T) {
	obj1 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService1)
	obj2 := unstructuredutil.StrToUnstructuredUnsafe(sampleRouteVirtualService2)
	client := testutil.NewFakeDynamicClient(obj1, obj2)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: nil}, {Name: "vsvc2", Routes: nil}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(0)
	assert.Equal(t, "spec.http[] should be set in VirtualService and it must have exactly one route when omitting spec.strategy.canary.trafficRouting.istio.virtualService.routes", err.Error())
}

// TestReconcileInferredSingleRoute we can support case where we infer the only route in the VirtualService
func TestMultipleVirtualServiceReconcileInferredSingleRoute(t *testing.T) {
	obj1 := unstructuredutil.StrToUnstructuredUnsafe(singleRouteMultipleVirtualService1)
	obj2 := unstructuredutil.StrToUnstructuredUnsafe(singleRouteMultipleVirtualService2)
	client := testutil.NewFakeDynamicClient(obj1, obj2)
	multipleVirtualService := []v1alpha1.IstioVirtualService{{Name: "vsvc1", Routes: nil}, {Name: "vsvc2", Routes: nil}}
	ro := multiVsRollout("stable", "canary", multipleVirtualService)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()
	err := r.SetWeight(10)
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 2)
	assert.Equal(t, "update", actions[0].GetVerb())
	assert.Equal(t, "update", actions[1].GetVerb())

	// Verify we actually made the correct change
	for _, vsvName := range []string{"vsvc1", "vsvc2"} {
		vsvcUn, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), vsvName, metav1.GetOptions{})
		assert.NoError(t, err)
		// HTTP Routes
		httpRoutes := extractHttpRoutes(t, vsvcUn)
		// Assertions
		assertHttpRouteWeightChanges(t, httpRoutes[0], "", 10, 90)
	}
}

func TestHttpReconcileMirrorRoute(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// Test for both the HTTP VS & Mixed VS
	setMirror1 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	var percentage int32 = 90
	setMirror2 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-2",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
		Percentage: &percentage,
	}
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: "test-mirror-1",
	}, {
		Name: "test-mirror-2",
	},
	}...)

	err := r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 3)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-1")
	checkDestination(t, httpRoutes[0].Route, "canary", 0)
	assert.Equal(t, httpRoutes[0].Mirror.Host, "canary")
	assert.Equal(t, httpRoutes[0].Mirror.Subset, "")
	assert.Equal(t, httpRoutes[0].MirrorPercentage.Value, float64(100))
	assert.Equal(t, len(httpRoutes[0].Route), 2)
	assert.Equal(t, httpRoutes[1].Name, "primary")
	checkDestination(t, httpRoutes[1].Route, "stable", 100)
	assert.Equal(t, httpRoutes[2].Name, "secondary")
	checkDestination(t, httpRoutes[2].Route, "stable", 100)

	//Delete mirror route
	deleteSetMirror := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
	}
	err = r.SetMirrorRoute(deleteSetMirror)
	assert.Nil(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 2)
	assert.Equal(t, httpRoutes[0].Name, "primary")
	assert.Equal(t, httpRoutes[1].Name, "secondary")

	//Test adding two routes using fake client then cleaning them up with RemoveManagedRoutes
	err = r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror2)
	assert.Nil(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 4)
	assert.Equal(t, httpRoutes[1].MirrorPercentage.Value, float64(90))

	r.RemoveManagedRoutes()
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 2)

}

func TestSingleTlsRouteReconcile(t *testing.T) {
	ro := rolloutWithTlsRoutes("stable", "canary", "vsvc", []v1alpha1.TLSRoute{{
		Port:     3000,
		SNIHosts: nil,
	}})

	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteTlsVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.SetWeight(30, v1alpha1.WeightDestination{})
	assert.Nil(t, err)
	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	tlsRoutes := extractTlsRoutes(t, iVirtualService)
	assert.Equal(t, len(tlsRoutes), 1)
	assert.Equal(t, tlsRoutes[0].Route[0].Weight, int64(70))
	assert.Equal(t, tlsRoutes[0].Route[1].Weight, int64(30))

	err = r.RemoveManagedRoutes()
	assert.NoError(t, err)

	_, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
}

func TestHttpReconcileMirrorRouteWithExtraFields(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvcWithExtra)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// Test for both the HTTP VS & Mixed VS
	setMirror1 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: "test-mirror-1",
	},
	}...)

	err := r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	routes, found, err := unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.True(t, found)

	r0 := routes[0].(map[string]any)
	mirrorRoute, found := r0["route"].([]any)
	assert.True(t, found)

	port1 := mirrorRoute[0].(map[string]any)["destination"].(map[string]any)["port"].(map[string]any)["number"]
	port2 := mirrorRoute[1].(map[string]any)["destination"].(map[string]any)["port"].(map[string]any)["number"]
	assert.True(t, port1 == float64(8443))
	assert.True(t, port2 == float64(8443))

	r1 := routes[1].(map[string]any)
	_, found = r1["retries"]
	assert.True(t, found)

	r2 := routes[2].(map[string]any)
	_, found = r2["retries"]
	assert.True(t, found)
	_, found = r2["corsPolicy"]
	assert.True(t, found)

}

func TestHttpReconcileMirrorRouteOrder(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary", "secondary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	setMirror1 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	var percentage int32 = 90
	setMirror2 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-2",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "POST",
			},
		}},
		Percentage: &percentage,
	}
	setMirror3 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-3",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
		Percentage: &percentage,
	}
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: "test-mirror-2",
	}, {
		Name: "test-mirror-3",
	}, {
		Name: "test-mirror-1",
	},
	}...)

	err := r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror2)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror3)
	assert.Nil(t, err)
	err = r.SetWeight(40)
	assert.Nil(t, err)
	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 5)
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-2")
	checkDestination(t, httpRoutes[0].Route, "canary", 40)
	checkDestination(t, httpRoutes[0].Route, "stable", 60)
	assert.Equal(t, httpRoutes[1].Name, "test-mirror-3")
	assert.Equal(t, httpRoutes[2].Name, "test-mirror-1")
	assert.Equal(t, httpRoutes[3].Name, "primary")
	assert.Equal(t, httpRoutes[4].Name, "secondary")

	//Delete mirror route
	deleteSetMirror := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-3",
	}
	err = r.SetMirrorRoute(deleteSetMirror)
	assert.Nil(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 4)
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-2")
	assert.Equal(t, httpRoutes[1].Name, "test-mirror-1")
	assert.Equal(t, httpRoutes[2].Name, "primary")
	assert.Equal(t, httpRoutes[3].Name, "secondary")

	r.RemoveManagedRoutes()
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 2)
}

func TestHttpReconcileMirrorRouteOrderSingleRouteNoName(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{})
	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	_, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, druleLister, nil)
	client.ClearActions()

	setMirror1 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	var percentage int32 = 90
	setMirror2 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-2",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "POST",
			},
		}},
		Percentage: &percentage,
	}
	setMirror3 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-3",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
		Percentage: &percentage,
	}
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: "test-mirror-2",
	}, {
		Name: "test-mirror-3",
	}, {
		Name: "test-mirror-1",
	},
	}...)

	err := r.SetWeight(30)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror2)
	assert.Nil(t, err)
	err = r.SetMirrorRoute(setMirror3)
	assert.Nil(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 4)
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-2")
	assert.Equal(t, httpRoutes[1].Name, "test-mirror-3")
	assert.Equal(t, httpRoutes[2].Name, "test-mirror-1")
	assert.Equal(t, httpRoutes[3].Name, "")
	assert.Equal(t, httpRoutes[3].Route[0].Weight, int64(70))
	assert.Equal(t, httpRoutes[3].Route[1].Weight, int64(30))
	checkDestination(t, httpRoutes[0].Route, "canary", 30)
	checkDestination(t, httpRoutes[1].Route, "stable", 70)

	err = r.SetWeight(40)
	assert.Nil(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	checkDestination(t, httpRoutes[0].Route, "canary", 40)
	checkDestination(t, httpRoutes[1].Route, "stable", 60)

	//Delete mirror route
	deleteSetMirror := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-3",
	}
	err = r.SetMirrorRoute(deleteSetMirror)
	assert.Nil(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 3)
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-2")
	assert.Equal(t, httpRoutes[1].Name, "test-mirror-1")
	assert.Equal(t, httpRoutes[2].Name, "")

	r.RemoveManagedRoutes()
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 1)
}

func TestHttpReconcileMirrorRouteSubset(t *testing.T) {

	ro := rolloutWithDestinationRule(nil)
	const RolloutService = "rollout-service"
	const StableSubsetName = "stable-subset"
	const CanarySubsetName = "canary-subset"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name = "vsvc"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.StableSubsetName = StableSubsetName
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule.CanarySubsetName = CanarySubsetName
	dRule := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  host: rollout-service
  subsets:
  - name: stable-subset
  - name: canary-subset
`)

	//ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteSubsetVsvc)
	client := testutil.NewFakeDynamicClient(obj, dRule)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// Test for both the HTTP VS & Mixed VS
	setMirror1 := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: "test-mirror-1",
	},
	}...)

	err := r.SetMirrorRoute(setMirror1)
	assert.Nil(t, err)
	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 2)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, "test-mirror-1")
	assert.Equal(t, httpRoutes[0].Mirror.Host, RolloutService)
	assert.Equal(t, httpRoutes[0].Mirror.Subset, CanarySubsetName)
	assert.Equal(t, httpRoutes[0].Route[0].Destination.Host, RolloutService)
	assert.Equal(t, httpRoutes[0].Route[0].Destination.Subset, StableSubsetName)
	assert.Equal(t, httpRoutes[0].Route[1].Destination.Host, RolloutService)
	assert.Equal(t, httpRoutes[0].Route[1].Destination.Subset, CanarySubsetName)
	assert.Equal(t, len(httpRoutes[0].Route), 2)

	assert.Equal(t, httpRoutes[1].Name, "")
	assert.Nil(t, httpRoutes[1].Mirror)
	assert.Equal(t, httpRoutes[1].Route[0].Destination.Host, RolloutService)
	assert.Equal(t, httpRoutes[1].Route[0].Destination.Subset, StableSubsetName)
	assert.Equal(t, httpRoutes[1].Route[1].Destination.Host, RolloutService)
	assert.Equal(t, httpRoutes[1].Route[1].Destination.Subset, CanarySubsetName)
	assert.Equal(t, len(httpRoutes[1].Route), 2)

	r.RemoveManagedRoutes()
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, len(httpRoutes), 1)
}

func TestReconcileUpdateMirror(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, v1alpha1.MangedRoutes{
		Name: "test-mirror-1",
	})
	AssertReconcileUpdateMirror(t, regularVsvc, ro)
}
func AssertReconcileUpdateMirror(t *testing.T, vsvc string, ro *v1alpha1.Rollout) *dynamicfake.FakeDynamicClient {
	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	setMirror := &v1alpha1.SetMirrorRoute{
		Name: "test-mirror-1",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{
				Exact: "GET",
			},
		}},
	}
	err := r.SetMirrorRoute(setMirror)
	assert.Nil(t, err)

	actions := client.Actions()
	assert.Len(t, actions, 1)
	assert.Equal(t, "update", actions[0].GetVerb())
	return client
}

func TestReconcileHeaderRouteAvoidDuplicates(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	const headerName = "test-header-route"
	r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = append(r.rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes, []v1alpha1.MangedRoutes{{
		Name: headerName,
	},
	}...)

	var setHeader = &v1alpha1.SetHeaderRoute{
		Name: headerName,
		Match: []v1alpha1.HeaderRoutingMatch{
			{
				HeaderName: "browser",
				HeaderValue: &v1alpha1.StringMatch{
					Prefix: "Firefox",
				},
			},
		},
	}

	err := r.SetHeaderRoute(setHeader)
	assert.Nil(t, err)

	err = r.SetHeaderRoute(setHeader)
	assert.Nil(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	// HTTP Routes
	httpRoutes := extractHttpRoutes(t, iVirtualService)

	// Assertions
	assert.Equal(t, httpRoutes[0].Name, headerName)
	assert.Equal(t, httpRoutes[1].Name, "primary")
	assert.Equal(t, httpRoutes[2].Name, "secondary")
}

// TestUpdateHashNoReadyReplicaSets verifies we don't change rules when the destination ReplicaSets are not fully Ready yet
func TestUpdateHashNoReadyReplicaSets(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)

	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  host: ratings.prod.svc.cluster.local
  subsets:
  - name: stable
  - name: canary
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)

	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "ReplicaSetForTesting",
				Labels:    map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "abc123"},
				UID:       uuid.NewUUID(),
				Namespace: metav1.NamespaceDefault,
			},
			Spec: appsv1.ReplicaSetSpec{
				Replicas: func() *int32 { i := int32(1); return &i }(),
				Template: ro.Spec.Template,
			},
			Status: appsv1.ReplicaSetStatus{
				Replicas:          1,
				AvailableReplicas: 0,
			},
		},
	}

	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, replicaSets)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "delaying destination rule switch")
	actions := client.Actions()
	assert.Len(t, actions, 0)
}

// TestUpdateHashReadyReplicaSets verifies we do change rules when the destination ReplicaSets are fully Ready
func TestUpdateHashReadyReplicaSets(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)

	obj := unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
  annotations:
    argo-rollouts.argoproj.io/managed-by-rollouts: rollout
spec:
  host: ratings.prod.svc.cluster.local
  subsets:
  - name: stable
    labels:
      rollouts-pod-template-hash: def456
  - name: canary
    labels:
      rollouts-pod-template-hash: abc123
`)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "ReplicaSetForTesting",
				UID:       uuid.NewUUID(),
				Namespace: metav1.NamespaceDefault,
			},
			Spec: appsv1.ReplicaSetSpec{
				Replicas: func() *int32 { i := int32(1); return &i }(),
				Template: ro.Spec.Template,
			},
			Status: appsv1.ReplicaSetStatus{
				Replicas:          1,
				AvailableReplicas: 1,
			},
		},
	}

	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, replicaSets)
	client.ClearActions()

	err := r.UpdateHash("abc123", "def456")
	assert.NoError(t, err)
	actions := client.Actions()
	assert.Len(t, actions, 0)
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

// TestUpdateHashAbortScenarios tests both abort and non-abort scenarios for ReplicaSet availability checks
func TestUpdateHashAbortScenarios(t *testing.T) {
	createRollout := func(abort bool) *v1alpha1.Rollout {
		ro := rolloutWithDestinationRule(nil)
		ro.Spec.Strategy.Canary.CanaryService = ""
		ro.Spec.Strategy.Canary.StableService = ""
		ro.Status.Abort = abort
		return ro
	}

	createDestinationRuleObj := func() *unstructured.Unstructured {
		return unstructuredutil.StrToUnstructuredUnsafe(`
apiVersion: networking.istio.io/v1alpha3
kind: DestinationRule
metadata:
  name: istio-destrule
  namespace: default
spec:
  subsets:
  - name: stable
  - name: canary
`)
	}

	createUnavailableReplicaSet := func(ro *v1alpha1.Rollout, hash string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "rs-" + hash,
				UID:       uuid.NewUUID(),
				Namespace: metav1.NamespaceDefault,
				Labels: map[string]string{
					v1alpha1.DefaultRolloutUniqueLabelKey: hash,
				},
			},
			Spec: appsv1.ReplicaSetSpec{
				Replicas: func() *int32 { i := int32(1); return &i }(),
				Template: ro.Spec.Template,
			},
			Status: appsv1.ReplicaSetStatus{
				Replicas:          1,
				AvailableReplicas: 0,
			},
		}
	}

	createAvailableReplicaSet := func(ro *v1alpha1.Rollout, hash string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "rs-" + hash,
				UID:       uuid.NewUUID(),
				Namespace: metav1.NamespaceDefault,
				Labels: map[string]string{
					v1alpha1.DefaultRolloutUniqueLabelKey: hash,
				},
			},
			Spec: appsv1.ReplicaSetSpec{
				Replicas: func() *int32 { i := int32(1); return &i }(),
				Template: ro.Spec.Template,
			},
			Status: appsv1.ReplicaSetStatus{
				Replicas:          1,
				AvailableReplicas: 1,
			},
		}
	}

	setupReconciler := func(ro *v1alpha1.Rollout, client *dynamicfake.FakeDynamicClient, rsList []*appsv1.ReplicaSet) *Reconciler {
		vsvcLister, druleLister := getIstioListers(client)
		r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, rsList)
		client.ClearActions()
		return r
	}

	t.Run("only checks relevant ReplicaSets for traffic routing", func(t *testing.T) {
		ro := createRollout(false)
		obj := createDestinationRuleObj()
		client := testutil.NewFakeDynamicClient(obj)

		stableRS := createAvailableReplicaSet(ro, "stable123")   // Available - will receive traffic
		canaryRS := createUnavailableReplicaSet(ro, "canary456") // Unavailable - will receive traffic
		otherRS := createUnavailableReplicaSet(ro, "other789")   // Unavailable - but won't receive traffic

		rsList := []*appsv1.ReplicaSet{stableRS, canaryRS, otherRS}
		r := setupReconciler(ro, client, rsList)

		// Should return error when delaying (so SetWeight is not called); canary RS is not available
		err := r.UpdateHash("canary456", "stable123")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "delaying destination rule switch")

		actions := client.Actions()
		assert.Len(t, actions, 0)
	})

	t.Run("succeeds when all traffic-receiving ReplicaSets are available", func(t *testing.T) {
		ro := createRollout(false)
		obj := createDestinationRuleObj()
		client := testutil.NewFakeDynamicClient(obj)

		stableRS := createAvailableReplicaSet(ro, "stable123") // Available - will receive traffic
		canaryRS := createAvailableReplicaSet(ro, "canary456") // Available - will receive traffic
		otherRS := createUnavailableReplicaSet(ro, "other789") // Unavailable - but won't receive traffic

		rsList := []*appsv1.ReplicaSet{stableRS, canaryRS, otherRS}
		r := setupReconciler(ro, client, rsList)

		// This should succeed because all ReplicaSets that will receive traffic are available
		// otherRS being unavailable doesn't matter since it won't receive traffic
		err := r.UpdateHash("canary456", "stable123")
		assert.NoError(t, err)

		// Verify DestinationRule was updated
		actions := client.Actions()
		assert.Len(t, actions, 1)
		assert.Equal(t, "update", actions[0].GetVerb())
	})

	t.Run("works correctly during abort scenarios", func(t *testing.T) {
		ro := createRollout(true) // Aborted rollout
		obj := createDestinationRuleObj()
		client := testutil.NewFakeDynamicClient(obj)

		stableRS := createAvailableReplicaSet(ro, "stable123")
		canaryRS := createUnavailableReplicaSet(ro, "canary456")
		otherRS := createUnavailableReplicaSet(ro, "other789")

		rsList := []*appsv1.ReplicaSet{stableRS, canaryRS, otherRS}
		r := setupReconciler(ro, client, rsList) // ro.Status.Abort=true => shifting traffic to stable only

		// Since stable is available, this should succeed
		err := r.UpdateHash("", "stable123") // Empty canary hash = no traffic to canary
		assert.NoError(t, err)

		// Verify DestinationRule was updated
		actions := client.Actions()
		assert.Len(t, actions, 1)
		assert.Equal(t, "update", actions[0].GetVerb())
	})
}

// TestShouldDelayDestinationRuleUpdate tests that only ReplicaSets matching canaryHash or
// stableHash (the traffic targets) can cause a delay; other RSs in the rollout are ignored.
func TestShouldDelayDestinationRuleUpdate(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	ro.Spec.Strategy.Canary.CanaryService = ""
	ro.Spec.Strategy.Canary.StableService = ""

	createUnavailableRS := func(hash string, replicas int32) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "rs-" + hash,
				UID:       uuid.NewUUID(),
				Namespace: metav1.NamespaceDefault,
				Labels:    map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: hash},
			},
			Spec: appsv1.ReplicaSetSpec{
				Replicas: &replicas,
				Template: ro.Spec.Template,
			},
			Status: appsv1.ReplicaSetStatus{Replicas: replicas, AvailableReplicas: 0},
		}
	}
	createAvailableRS := func(hash string, replicas int32) *appsv1.ReplicaSet {
		rs := createUnavailableRS(hash, replicas)
		rs.Status.AvailableReplicas = replicas
		return rs
	}

	client := testutil.NewFakeDynamicClient()
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)

	t.Run("only canary and stable RSs are considered - unavailable other RS does not delay", func(t *testing.T) {
		stableRS := createAvailableRS("stable123", 1)
		canaryRS := createAvailableRS("canary456", 1)
		otherRS := createUnavailableRS("other789", 1) // Unavailable but not a traffic target
		r.replicaSets = []*appsv1.ReplicaSet{stableRS, canaryRS, otherRS}

		shouldDelay, rsName := r.shouldDelayDestinationRuleUpdate("canary456", "stable123")
		assert.False(t, shouldDelay, "unavailable RS with hash other789 should not delay; only canary and stable are targets")
		assert.Empty(t, rsName)
	})

	t.Run("unavailable canary RS delays when not abort", func(t *testing.T) {
		stableRS := createAvailableRS("stable123", 1)
		canaryRS := createUnavailableRS("canary456", 1)
		r.replicaSets = []*appsv1.ReplicaSet{stableRS, canaryRS}

		shouldDelay, rsName := r.shouldDelayDestinationRuleUpdate("canary456", "stable123")
		assert.True(t, shouldDelay)
		assert.Equal(t, "rs-canary456", rsName)
	})

	t.Run("unavailable stable RS delays", func(t *testing.T) {
		stableRS := createUnavailableRS("stable123", 1)
		canaryRS := createAvailableRS("canary456", 1)
		r.replicaSets = []*appsv1.ReplicaSet{stableRS, canaryRS}

		shouldDelay, rsName := r.shouldDelayDestinationRuleUpdate("canary456", "stable123")
		assert.True(t, shouldDelay)
		assert.Equal(t, "rs-stable123", rsName)
	})

	t.Run("when CanaryService is set, never delay", func(t *testing.T) {
		roWithSvc := rolloutWithDestinationRule(nil)
		roWithSvc.Spec.Strategy.Canary.CanaryService = "canary-svc"
		roWithSvc.Spec.Strategy.Canary.StableService = "stable-svc"
		rSvc := NewReconciler(roWithSvc, client, record.NewFakeEventRecorder(), nil, nil, nil)
		canaryRS := createUnavailableRS("canary456", 1)
		stableRS := createAvailableRS("stable123", 1)
		rSvc.replicaSets = []*appsv1.ReplicaSet{stableRS, canaryRS}

		shouldDelay, rsName := rSvc.shouldDelayDestinationRuleUpdate("canary456", "stable123")
		assert.False(t, shouldDelay, "delay check is skipped when canary/stable services are set")
		assert.Empty(t, rsName)
	})

	t.Run("ReplicaSet with 0 replicas is ignored", func(t *testing.T) {
		stableRS := createAvailableRS("stable123", 1)
		canaryRS := createUnavailableRS("canary456", 0) // Scaled down; "unavailable" but should not block
		r.replicaSets = []*appsv1.ReplicaSet{stableRS, canaryRS}

		shouldDelay, rsName := r.shouldDelayDestinationRuleUpdate("canary456", "stable123")
		assert.False(t, shouldDelay, "RS with 0 replicas should be skipped")
		assert.Empty(t, rsName)
	})
}

func TestUpdateHashInvalidDestinationRule(t *testing.T) {
	ro := rolloutWithDestinationRule(nil)
	// set to invalid destination rule
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.DestinationRule = &v1alpha1.IstioDestinationRule{
		Name:             "invalid-destination-rule",
		CanarySubsetName: "canary",
		StableSubsetName: "stable",
	}

	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name = "vsvc"
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Routes = nil

	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteSubsetMultipleDestRuleVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// Test UpdateHash since that's where DestinationRule validation occurs
	err := r.UpdateHash("abc123", "def456")
	assert.Error(t, err, "expected destination rule not found")
	assert.Contains(t, err.Error(), "invalid-destination-rule")
}

func TestRemoveManagedRoutesWithHeaderRoutes(t *testing.T) {
	// Create a rollout with header routes in steps
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{
		{
			SetWeight: ptr.To(int32(20)),
		},
		{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name: "test-header-1",
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "x-test",
						HeaderValue: &v1alpha1.StringMatch{
							Exact: "test",
						},
					},
				},
			},
		},
		{
			SetWeight: ptr.To(int32(50)),
		},
		{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name: "test-header-2",
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "x-version",
						HeaderValue: &v1alpha1.StringMatch{
							Prefix: "v2",
						},
					},
				},
			},
		},
	}

	// Add managed routes
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{
		{Name: "managed-route-1"},
	}

	// Create virtual service with existing routes
	vsvcWithRoutes := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - name: test-header-1
    match:
    - headers:
        x-test:
          exact: test
    route:
    - destination:
        host: canary
      weight: 100
  - name: test-header-2
    match:
    - headers:
        x-version:
          prefix: v2
    route:
    - destination:
        host: canary
      weight: 100
  - name: managed-route-1
    route:
    - destination:
        host: stable
      weight: 50
    - destination:
        host: canary
      weight: 50
  - name: primary
    route:
    - destination:
        host: stable
      weight: 50
    - destination:
        host: canary
      weight: 50
  - name: user-defined-route
    match:
    - uri:
        prefix: /api
    route:
    - destination:
        host: stable
      weight: 100
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvcWithRoutes)
	client := testutil.NewFakeDynamicClient(obj)

	// First verify the VirtualService exists in the client
	vsvcCheck, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	assert.NotNil(t, vsvcCheck)

	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	// Call RemoveManagedRoutes
	err = r.RemoveManagedRoutes()
	assert.NoError(t, err)

	// Verify the virtual service was updated
	updatedVsvc, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.Name, metav1.GetOptions{})
	assert.NoError(t, err)
	assert.NotNil(t, updatedVsvc)

	// Extract routes
	httpRoutes := extractHttpRoutes(t, updatedVsvc)

	// Assert that header routes and managed routes were removed, but user-defined routes remain
	assert.Equal(t, 2, len(httpRoutes))
	assert.Equal(t, "primary", httpRoutes[0].Name)
	assert.Equal(t, "user-defined-route", httpRoutes[1].Name)

	// Verify that test-header-1, test-header-2, and managed-route-1 were removed
	for _, route := range httpRoutes {
		assert.NotEqual(t, "test-header-1", route.Name)
		assert.NotEqual(t, "test-header-2", route.Name)
		assert.NotEqual(t, "managed-route-1", route.Name)
	}
}

func TestRemoveManagedRoutesVirtualServiceNotFound(t *testing.T) {
	// Create a rollout with managed routes
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{
		{Name: "route1"},
		{Name: "route2"},
	}

	// Create a client without any VirtualService (simulating it being deleted)
	client := testutil.NewFakeDynamicClient()
	_, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, druleLister, nil)

	// Call RemoveManagedRoutes - it should not fail when VirtualService doesn't exist
	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	// Verify no update was attempted, only get operations
	actions := client.Actions()
	updateCount := 0
	for _, action := range actions {
		if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 0, updateCount) // No updates should be attempted
}

func TestRemoveManagedRoutesMultipleVirtualServicesWithOneNotFound(t *testing.T) {
	// Create a rollout with multiple virtual services
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rollout",
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			Strategy: v1alpha1.RolloutStrategy{
				Canary: &v1alpha1.CanaryStrategy{
					StableService: "stable",
					CanaryService: "canary",
					TrafficRouting: &v1alpha1.RolloutTrafficRouting{
						Istio: &v1alpha1.IstioTrafficRouting{
							VirtualServices: []v1alpha1.IstioVirtualService{
								{Name: "vsvc1", Routes: []string{"primary"}},
								{Name: "vsvc2", Routes: []string{"secondary"}}, // This one won't exist
								{Name: "vsvc3", Routes: []string{"tertiary"}},
							},
						},
						ManagedRoutes: []v1alpha1.MangedRoutes{
							{Name: "managed-route"},
						},
					},
				},
			},
		},
	}

	// Create only vsvc1 and vsvc3, but not vsvc2
	vsvc1 := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	vsvc1.SetName("vsvc1")
	vsvc3 := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	vsvc3.SetName("vsvc3")

	client := testutil.NewFakeDynamicClient(vsvc1, vsvc3)
	_, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, druleLister, nil)
	client.ClearActions()

	// Call RemoveManagedRoutes - it should handle the missing vsvc2 gracefully
	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	// Verify get operations were performed for all three, but only two were updated
	actions := client.Actions()
	getCount := 0
	updateCount := 0
	for _, action := range actions {
		if action.GetVerb() == "get" {
			getCount++
		} else if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 3, getCount)          // Attempts to get all three
	assert.LessOrEqual(t, updateCount, 2) // Updates only the existing ones if needed
}

func TestRemoveManagedRoutesWithHeaderRoutesAndNoManagedRoutes(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{
		{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name: "test-header-1",
				Match: []v1alpha1.HeaderRoutingMatch{
					{
						HeaderName: "x-test",
						HeaderValue: &v1alpha1.StringMatch{
							Exact: "test",
						},
					},
				},
			},
		},
	}

	vsvcWithRoutes := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - name: test-header-1
    match:
    - headers:
        x-test:
          exact: test
    route:
    - destination:
        host: canary
      weight: 100
  - name: primary
    route:
    - destination:
        host: stable
      weight: 100
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvcWithRoutes)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	updatedVsvc, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes := extractHttpRoutes(t, updatedVsvc)
	assert.Len(t, httpRoutes, 1)
	assert.Equal(t, "primary", httpRoutes[0].Name)

	actions := client.Actions()
	updateCount := 0
	for _, action := range actions {
		if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 1, updateCount)
}

func TestRemoveManagedRoutesWithMirrorRoutesAndNoManagedRoutes(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{
		{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "test-mirror-1",
				Match: []v1alpha1.RouteMatch{
					{
						Method: &v1alpha1.StringMatch{
							Exact: "GET",
						},
					},
				},
			},
		},
	}

	vsvcWithRoutes := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - name: test-mirror-1
    match:
    - method:
        exact: GET
    route:
    - destination:
        host: stable
      weight: 100
    mirror:
      host: canary
  - name: primary
    route:
    - destination:
        host: stable
      weight: 100
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvcWithRoutes)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	updatedVsvc, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes := extractHttpRoutes(t, updatedVsvc)
	assert.Len(t, httpRoutes, 1)
	assert.Equal(t, "primary", httpRoutes[0].Name)

	actions := client.Actions()
	updateCount := 0
	for _, action := range actions {
		if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 1, updateCount)
}

func TestRemoveManagedRoutesWithInvalidStepRouteEntriesAndNoManagedRoutes(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.Steps = []v1alpha1.CanaryStep{
		{
			SetHeaderRoute: &v1alpha1.SetHeaderRoute{
				Name: "header-route",
			},
		},
		{
			SetMirrorRoute: &v1alpha1.SetMirrorRoute{
				Name: "mirror-route",
			},
		},
	}

	invalidVsvc := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - not-a-route
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	updatedVsvc, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(ro.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)

	httpRoutes, found, err := unstructured.NestedSlice(updatedVsvc.Object, "spec", Http)
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Len(t, httpRoutes, 1)

	updateCount := 0
	for _, action := range client.Actions() {
		if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 0, updateCount)
}

func TestRemoveManagedRoutesWithoutManagedRoutesOrStepRoutes(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})

	obj := unstructuredutil.StrToUnstructuredUnsafe(regularVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.NoError(t, err)

	updateCount := 0
	for _, action := range client.Actions() {
		if action.GetVerb() == "update" {
			updateCount++
		}
	}
	assert.Equal(t, 0, updateCount)
}

func TestRemoveManagedRoutesWithInvalidHTTPRoutes(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})

	invalidVsvc := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http: invalid
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get http routes from virtual service")
}

func TestRemoveManagedRoutesWithInvalidManagedRouteEntries(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{
		{Name: "primary"},
	}

	invalidVsvc := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - not-a-route
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(invalidVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to split managed and non-managed routes")
}

func TestRemoveManagedRoutesReturnsGetError(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	client := testutil.NewFakeDynamicClient()
	client.PrependReactor("get", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, fmt.Errorf("boom")
	})

	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), nil, nil, nil)

	err := r.RemoveManagedRoutes()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get virtual service")
}

func TestRemoveManagedRoutesReturnsUpdateError(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"primary"})
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{
		{Name: "managed-route"},
	}

	vsvcWithRoutes := `
apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc
  namespace: default
spec:
  http:
  - name: managed-route
    route:
    - destination:
        host: stable
      weight: 100
  - name: primary
    route:
    - destination:
        host: stable
      weight: 100
`

	obj := unstructuredutil.StrToUnstructuredUnsafe(vsvcWithRoutes)
	client := testutil.NewFakeDynamicClient(obj)
	client.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, fmt.Errorf("update failed")
	})

	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.RemoveManagedRoutes()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to update kubernetes virtual service")
}

const inheritRouteVsvc = `apiVersion: networking.istio.io/v1alpha3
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
  - name: api
    match:
    - uri:
        prefix: /api
      headers:
        tenant:
          exact: acme
    - uri:
        prefix: /v2/api
    rewrite:
      uri: /
    corsPolicy:
      allowOrigins:
      - exact: https://argoproj.io
    timeout: 5s
    mirrors:
    - host: shadow-service
      percentage:
        value: 50
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0
  - name: other-workload
    route:
    - destination:
        host: other
      weight: 100`

func TestHttpReconcileHeaderRouteInheritRoute(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"api"})
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}
	obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	hr := &v1alpha1.SetHeaderRoute{
		Name: "header-route",
		Match: []v1alpha1.HeaderRoutingMatch{{
			HeaderName:  "agent",
			HeaderValue: &v1alpha1.StringMatch{Exact: "firefox"},
		}},
	}
	err := r.SetHeaderRoute(hr)
	assert.NoError(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	routes, found, err := unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Len(t, routes, 3)

	headerRoute := routes[0].(map[string]any)
	assert.Equal(t, "header-route", headerRoute["name"])
	assert.Equal(t, map[string]any{"uri": "/"}, headerRoute["rewrite"])
	assert.Equal(t, "5s", headerRoute["timeout"])
	assert.Equal(t, []any{map[string]any{"exact": "https://argoproj.io"}}, headerRoute["corsPolicy"].(map[string]any)["allowOrigins"])
	// Header routes preserve mirrors from the base route
	assert.NotNil(t, headerRoute["mirrors"])
	assert.Equal(t, []any{
		map[string]any{
			"uri": map[string]any{"prefix": "/api"},
			"headers": map[string]any{
				"tenant": map[string]any{"exact": "acme"},
				"agent":  map[string]any{"exact": "firefox"},
			},
		},
		map[string]any{
			"uri":     map[string]any{"prefix": "/v2/api"},
			"headers": map[string]any{"agent": map[string]any{"exact": "firefox"}},
		},
	}, headerRoute["match"])

	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Len(t, httpRoutes[0].Route, 1)
	checkDestination(t, httpRoutes[0].Route, "canary", 100)

	// The base route is left untouched
	assert.Equal(t, "api", httpRoutes[1].Name)
	assert.Len(t, httpRoutes[1].Match, 2)
	assert.Len(t, httpRoutes[1].Match[0].Headers, 1)
	checkDestination(t, httpRoutes[1].Route, "stable", 100)
	assert.Equal(t, "other-workload", httpRoutes[2].Name)

	err = r.RemoveManagedRoutes()
	assert.NoError(t, err)
	iVirtualService, err = client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	httpRoutes = extractHttpRoutes(t, iVirtualService)
	assert.Len(t, httpRoutes, 2)
	assert.Equal(t, "api", httpRoutes[0].Name)
}

func TestHttpReconcileMirrorRouteInheritRoute(t *testing.T) {
	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"api"})
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "mirror-route"}}
	obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)
	client.ClearActions()

	err := r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
		Name: "mirror-route",
		Match: []v1alpha1.RouteMatch{{
			Method: &v1alpha1.StringMatch{Exact: "GET"},
		}},
	})
	assert.NoError(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	routes, found, err := unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Len(t, routes, 3)

	mirrorRoute := routes[0].(map[string]any)
	assert.Equal(t, "mirror-route", mirrorRoute["name"])
	assert.Equal(t, map[string]any{"uri": "/"}, mirrorRoute["rewrite"])
	assert.Equal(t, "5s", mirrorRoute["timeout"])
	// setMirrorRoute removes inherited mirrors to avoid Istio mirror+mirrors conflict
	_, hasMirrors := mirrorRoute["mirrors"]
	assert.False(t, hasMirrors)
	assert.Equal(t, []any{
		map[string]any{
			"uri":     map[string]any{"prefix": "/api"},
			"headers": map[string]any{"tenant": map[string]any{"exact": "acme"}},
			"method":  map[string]any{"exact": "GET"},
		},
		map[string]any{
			"uri":    map[string]any{"prefix": "/v2/api"},
			"method": map[string]any{"exact": "GET"},
		},
	}, mirrorRoute["match"])

	// Base route still keeps its mirrors field untouched
	baseRoute := routes[1].(map[string]any)
	assert.NotNil(t, baseRoute["mirrors"])

	httpRoutes := extractHttpRoutes(t, iVirtualService)
	assert.Equal(t, "canary", httpRoutes[0].Mirror.Host)
	checkDestination(t, httpRoutes[0].Route, "stable", 100)
	assert.Equal(t, "api", httpRoutes[1].Name)
}

func TestHttpReconcileHeaderRouteInheritRouteOmittedRoutes(t *testing.T) {
	singleRouteVsvc := `apiVersion: networking.istio.io/v1alpha3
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
  - name: mirror-route
    match:
    - method:
        exact: GET
    route:
    - destination:
        host: stable
      weight: 100
  - name: primary
    match:
    - uri:
        prefix: /app
    timeout: 10s
    route:
    - destination:
        host: stable
      weight: 100
    - destination:
        host: canary
      weight: 0`

	ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", nil)
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{
		{Name: "header-route"},
		{Name: "mirror-route"},
	}
	obj := unstructuredutil.StrToUnstructuredUnsafe(singleRouteVsvc)
	client := testutil.NewFakeDynamicClient(obj)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

	err := r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
		Name: "header-route",
		Match: []v1alpha1.HeaderRoutingMatch{{
			HeaderName:  "x-canary",
			HeaderValue: &v1alpha1.StringMatch{Exact: "true"},
		}},
	})
	assert.NoError(t, err)

	iVirtualService, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace(r.rollout.Namespace).Get(context.TODO(), "vsvc", metav1.GetOptions{})
	assert.NoError(t, err)
	routes, _, err := unstructured.NestedSlice(iVirtualService.Object, "spec", "http")
	assert.NoError(t, err)
	assert.Len(t, routes, 3)

	headerRoute := routes[0].(map[string]any)
	assert.Equal(t, "header-route", headerRoute["name"])
	assert.Equal(t, "10s", headerRoute["timeout"])
	assert.Equal(t, []any{
		map[string]any{
			"uri":     map[string]any{"prefix": "/app"},
			"headers": map[string]any{"x-canary": map[string]any{"exact": "true"}},
		},
	}, headerRoute["match"])
}

func TestHttpReconcileHeaderRouteInheritRouteMultipleVirtualServices(t *testing.T) {
	ingressVsvc := `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc-ingress
  namespace: default
spec:
  hosts: [api.example.local]
  http:
  - name: ingress-api
    match:
    - uri:
        prefix: /cart
    rewrite:
      uri: /
    route:
    - destination: {host: stable}
      weight: 100
    - destination: {host: canary}
      weight: 0`

	meshVsvc := `apiVersion: networking.istio.io/v1alpha3
kind: VirtualService
metadata:
  name: vsvc-mesh
  namespace: default
spec:
  hosts: [cart]
  http:
  - name: mesh-primary
    match:
    - uri:
        prefix: /internal
    timeout: 3s
    route:
    - destination: {host: stable}
      weight: 100
    - destination: {host: canary}
      weight: 0`

	ro := rolloutWithHttpRoutes("stable", "canary", "", nil)
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService = nil
	ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualServices = []v1alpha1.IstioVirtualService{
		{Name: "vsvc-ingress", Routes: []string{"ingress-api"}, InheritRoute: true},
		{Name: "vsvc-mesh", Routes: []string{"mesh-primary"}, InheritRoute: false},
	}
	ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}

	client := testutil.NewFakeDynamicClient(
		unstructuredutil.StrToUnstructuredUnsafe(ingressVsvc),
		unstructuredutil.StrToUnstructuredUnsafe(meshVsvc),
	)
	vsvcLister, druleLister := getIstioListers(client)
	r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

	err := r.SetHeaderRoute(&v1alpha1.SetHeaderRoute{
		Name: "header-route",
		Match: []v1alpha1.HeaderRoutingMatch{{
			HeaderName:  "x-canary",
			HeaderValue: &v1alpha1.StringMatch{Exact: "true"},
		}},
	})
	assert.NoError(t, err)

	gotIngress, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace("default").Get(context.TODO(), "vsvc-ingress", metav1.GetOptions{})
	assert.NoError(t, err)
	ingressRoutes, _, _ := unstructured.NestedSlice(gotIngress.Object, "spec", "http")
	ingressHeader := ingressRoutes[0].(map[string]any)
	assert.Equal(t, map[string]any{"uri": "/"}, ingressHeader["rewrite"])
	assert.Equal(t, []any{map[string]any{
		"uri":     map[string]any{"prefix": "/cart"},
		"headers": map[string]any{"x-canary": map[string]any{"exact": "true"}},
	}}, ingressHeader["match"])

	gotMesh, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace("default").Get(context.TODO(), "vsvc-mesh", metav1.GetOptions{})
	assert.NoError(t, err)
	meshRoutes, _, _ := unstructured.NestedSlice(gotMesh.Object, "spec", "http")
	meshHeader := meshRoutes[0].(map[string]any)
	assert.Nil(t, meshHeader["timeout"])
	assert.Equal(t, []any{map[string]any{
		"headers": map[string]any{"x-canary": map[string]any{"exact": "true"}},
	}}, meshHeader["match"])
}

func TestHttpReconcileInheritRouteErrors(t *testing.T) {
	hr := &v1alpha1.SetHeaderRoute{
		Name: "header-route",
		Match: []v1alpha1.HeaderRoutingMatch{{
			HeaderName:  "agent",
			HeaderValue: &v1alpha1.StringMatch{Exact: "firefox"},
		}},
	}

	t.Run("base route not found", func(t *testing.T) {
		ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"missing"})
		ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}
		obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
		client := testutil.NewFakeDynamicClient(obj)
		vsvcLister, druleLister := getIstioListers(client)
		r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

		err := r.SetHeaderRoute(hr)
		assert.ErrorContains(t, err, "route 'missing' not found in Istio Virtual Service")
	})

	t.Run("multiple routes configured with inheritRoute", func(t *testing.T) {
		ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"api", "other-workload"})
		ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}
		obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
		client := testutil.NewFakeDynamicClient(obj)
		vsvcLister, druleLister := getIstioListers(client)
		r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

		err := r.SetHeaderRoute(hr)
		assert.ErrorContains(t, err, "inheritRoute requires at most one route in VirtualService routes")
	})

	t.Run("omitted routes with multiple non-managed routes", func(t *testing.T) {
		ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", nil)
		ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}
		obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
		client := testutil.NewFakeDynamicClient(obj)
		vsvcLister, druleLister := getIstioListers(client)
		r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

		err := r.SetHeaderRoute(hr)
		assert.ErrorContains(t, err, "VirtualService must have a single non-managed HTTP route")
	})

	t.Run("omitted routes with no non-managed routes", func(t *testing.T) {
		_, err := findSingleNonManagedHttpRoute([]v1alpha1.MangedRoutes{{Name: "header-route"}}, []any{
			map[string]any{"name": "header-route"},
		})
		assert.ErrorContains(t, err, "no non-managed HTTP route found")
	})

	t.Run("omitted routes with unnamed base route", func(t *testing.T) {
		route, err := findSingleNonManagedHttpRoute([]v1alpha1.MangedRoutes{{Name: "header-route"}}, []any{
			map[string]any{"name": "header-route"},
			map[string]any{"timeout": "5s"},
		})
		assert.NoError(t, err)
		assert.Equal(t, "5s", route["timeout"])
	})

	t.Run("invalid route type in httpRoutesI", func(t *testing.T) {
		_, err := findHttpRoute("api", []any{"not-a-map"})
		assert.ErrorContains(t, err, "could not cast type to map[string]any")

		_, err = findSingleNonManagedHttpRoute(nil, []any{"not-a-map"})
		assert.ErrorContains(t, err, "could not cast type to map[string]any")
	})

	t.Run("base route with incompatible action", func(t *testing.T) {
		for _, action := range []string{"redirect", "directResponse", "delegate"} {
			ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"legacy"})
			ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
			ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "header-route"}}
			obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
			httpRoutes, _, err := unstructured.NestedSlice(obj.Object, "spec", "http")
			assert.NoError(t, err)
			httpRoutes = append(httpRoutes, map[string]any{
				"name":  "legacy",
				"match": []any{map[string]any{"uri": map[string]any{"prefix": "/legacy"}}},
				action:  map[string]any{"uri": "/api"},
			})
			assert.NoError(t, unstructured.SetNestedSlice(obj.Object, httpRoutes, "spec", "http"))
			client := testutil.NewFakeDynamicClient(obj)
			vsvcLister, druleLister := getIstioListers(client)
			r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

			err = r.SetHeaderRoute(hr)
			assert.ErrorContains(t, err, fmt.Sprintf("route 'legacy' uses %s, which can not be inherited by a managed route", action))
		}
	})

	t.Run("mirror route conflict on uri", func(t *testing.T) {
		ro := rolloutWithHttpRoutes("stable", "canary", "vsvc", []string{"api"})
		ro.Spec.Strategy.Canary.TrafficRouting.Istio.VirtualService.InheritRoute = true
		ro.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes = []v1alpha1.MangedRoutes{{Name: "mirror-route"}}
		obj := unstructuredutil.StrToUnstructuredUnsafe(inheritRouteVsvc)
		client := testutil.NewFakeDynamicClient(obj)
		vsvcLister, druleLister := getIstioListers(client)
		r := NewReconciler(ro, client, record.NewFakeEventRecorder(), vsvcLister, druleLister, nil)

		err := r.SetMirrorRoute(&v1alpha1.SetMirrorRoute{
			Name: "mirror-route",
			Match: []v1alpha1.RouteMatch{{
				Path: &v1alpha1.StringMatch{Prefix: "/"},
			}},
		})
		assert.ErrorContains(t, err, "match condition 'uri' conflicts with the inherited route")
	})
}

func TestCombineRouteMatches(t *testing.T) {
	headerMatch := map[string]any{"headers": map[string]any{"agent": map[string]any{"exact": "firefox"}}}

	// Without base matches, only the managed route matches are used
	combined, err := combineRouteMatches(nil, []any{headerMatch})
	assert.NoError(t, err)
	assert.Equal(t, []any{headerMatch}, combined)

	// Without managed route matches, a deep copy of base matches is returned
	base := []any{map[string]any{"uri": map[string]any{"prefix": "/api"}}}
	combined, err = combineRouteMatches(base, nil)
	assert.NoError(t, err)
	assert.Equal(t, base, combined)

	// Nil base match element or nil existing headers are handled safely
	combined, err = combineRouteMatches([]any{nil, map[string]any{"headers": nil}}, []any{headerMatch})
	assert.NoError(t, err)
	assert.Equal(t, []any{headerMatch, headerMatch}, combined)
	// Ensure combined entries do not alias the same headers map
	combined[0].(map[string]any)["headers"].(map[string]any)["extra"] = map[string]any{"exact": "1"}
	_, leaked := combined[1].(map[string]any)["headers"].(map[string]any)["extra"]
	assert.False(t, leaked)

	// An identical condition is kept as is
	base = []any{map[string]any{"headers": map[string]any{"agent": map[string]any{"exact": "firefox"}, "tenant": map[string]any{"exact": "acme"}}}}
	combined, err = combineRouteMatches(base, []any{headerMatch})
	assert.NoError(t, err)
	assert.Equal(t, base, combined)

	// A different value for the same header conflicts with the base match
	base = []any{map[string]any{"headers": map[string]any{"agent": map[string]any{"exact": "chrome"}}}}
	_, err = combineRouteMatches(base, []any{headerMatch})
	assert.EqualError(t, err, "match condition 'headers.agent' conflicts with the inherited route")
	// The base matches are not modified
	assert.Equal(t, map[string]any{"exact": "chrome"}, base[0].(map[string]any)["headers"].(map[string]any)["agent"])

	// A different uri conflicts with the base match
	base = []any{map[string]any{"uri": map[string]any{"prefix": "/api"}}}
	_, err = combineRouteMatches(base, []any{map[string]any{"uri": map[string]any{"prefix": "/"}}})
	assert.EqualError(t, err, "match condition 'uri' conflicts with the inherited route")
}
