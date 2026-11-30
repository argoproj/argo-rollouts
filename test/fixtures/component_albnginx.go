package fixtures

import (
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// KubeClientAs is a client for the built-in kinds whose calls are made as
// another user, by impersonation: what DynamicClientAs is for any kind. A
// user that no RBAC rule names may do nothing, so every call of such a
// client is refused by the API server with 403 Forbidden; AllowUser gives a
// user some rights in the test's namespace. It is how a component test has a
// write of a component that takes a typed client refused for real.
//
// The user the tests run as has to be allowed to impersonate, as a cluster
// administrator is.
func (c *Common) KubeClientAs(user string) kubernetes.Interface {
	c.t.Helper()
	sh, err := getShared()
	c.CheckError(err)
	config := rest.CopyConfig(sh.restConfig)
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	client, err := kubernetes.NewForConfig(config)
	c.CheckError(err)
	return client
}
