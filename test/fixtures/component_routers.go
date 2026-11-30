package fixtures

import (
	smiclientset "github.com/servicemeshinterface/smi-sdk-go/pkg/gen/client/split/clientset/versioned"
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
