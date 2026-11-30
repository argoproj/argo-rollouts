package fixtures

import (
	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

// What the component tests of the smaller traffic routers (SMI, App Mesh,
// Ambassador, APISIX, Traefik) need beyond component.go. All of those but
// SMI take a dynamic client; SMI takes the typed client of the SMI SDK.

// SMIClient is the client for the TrafficSplits of SMI that the test itself
// uses.
func (c *Common) SMIClient() smiclientset.Interface {
	return c.smiClient
}

// SMIClientAs is SMIClient with the calls made as another user, by
// impersonation, as DynamicClientAs is for the dynamic client: a user that
// no RBAC rule names is refused everything, and AllowUser gives a user some
// rights in the test's namespace.
func (c *Common) SMIClientAs(user string) smiclientset.Interface {
	c.t.Helper()
	sh, err := getShared()
	c.CheckError(err)
	config := rest.CopyConfig(sh.restConfig)
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	client, err := smiclientset.NewForConfig(config)
	c.CheckError(err)
	return client
}

// ServesResource says whether the API server of the tests serves a resource:
// whether it answers a list of it in the test's namespace. The harness knows
// this for Istio, SMI, App Mesh and APISIX (IstioEnabled and the others); a
// component test of a router whose kind the cluster may lack asks here, and
// skips without.
func (c *Common) ServesResource(gvr schema.GroupVersionResource) bool {
	_, err := c.dynamicClient.Resource(gvr).Namespace(c.namespace).List(c.Context, metav1.ListOptions{Limit: 1})
	return err == nil
}

// RecordingDynamicClientAs is RecordingDynamicClient with the calls made as
// another user, as DynamicClientAs makes them. A write the API server refuses
// that user is in the list too, as "update virtualnodes/stable -> 403": it is
// how a test says which write a component tried, in which order, and that it
// tried no other after the refusal.
func (c *Common) RecordingDynamicClientAs(user string) (dynamic.Interface, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	client, err := dynamic.NewForConfig(config)
	c.CheckError(err)
	return client, writes
}

// RecordingSMIClient is RecordingDynamicClient for the SMI router, which
// takes the typed client of the SMI SDK.
func (c *Common) RecordingSMIClient() (smiclientset.Interface, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	client, err := smiclientset.NewForConfig(config)
	c.CheckError(err)
	return client, writes
}

// RecordingSMIClientAs is RecordingSMIClient with the calls made as another
// user, as RecordingDynamicClientAs is for the dynamic client.
func (c *Common) RecordingSMIClientAs(user string) (smiclientset.Interface, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	client, err := smiclientset.NewForConfig(config)
	c.CheckError(err)
	return client, writes
}
