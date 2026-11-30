package fixtures

import (
	"context"
	"os"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
)

// What the component tests of the kubectl plugin need beyond component.go.
// A command of the plugin works with up to three clients: the clientset of
// Argo Rollouts, the clientset of Kubernetes and a dynamic client.

// PluginClients are the three clients a command of the kubectl plugin is
// given.
type PluginClients struct {
	Kube     kubernetes.Interface
	Dynamic  dynamic.Interface
	Rollouts clientset.Interface
}

// RecordingClients returns the three clients for a command of the kubectl
// plugin, with one list of the writes that are sent through any of them to
// objects in the test's namespace. It is RecordingDynamicClient for all three
// kinds of client: the list is how a test says which writes a command made,
// in which order, and that it made none.
func (c *Common) RecordingClients() (PluginClients, *RecordedWrites) {
	c.t.Helper()
	return c.recordingClients("")
}

// RecordingClientsAs is RecordingClients with clients whose calls are made as
// another user, by impersonation, as those of DynamicClientAs are. A user that
// no RBAC rule names may do nothing; AllowUser gives a user some rights in the
// test's namespace. A write the API server refuses is in the list with its
// status: "patch rollouts/guestbook/status -> 403".
func (c *Common) RecordingClientsAs(user string) (PluginClients, *RecordedWrites) {
	c.t.Helper()
	return c.recordingClients(user)
}

func (c *Common) recordingClients(user string) (PluginClients, *RecordedWrites) {
	c.t.Helper()
	sh, err := getShared()
	c.CheckError(err)
	config := rest.CopyConfig(sh.restConfig)
	if user != "" {
		config.Impersonate = rest.ImpersonationConfig{UserName: user}
	}
	calls := newAPICalls(config.Host)
	calls.watch(c.namespace)
	config.Wrap(calls.wrap)

	var clients PluginClients
	clients.Kube, err = kubernetes.NewForConfig(config)
	c.CheckError(err)
	clients.Dynamic, err = dynamic.NewForConfig(config)
	c.CheckError(err)
	clients.Rollouts, err = clientset.NewForConfig(config)
	c.CheckError(err)
	return clients, &RecordedWrites{calls: calls, namespace: c.namespace}
}

// InstanceIDOfNoController is the instance ID that
// ApplyManifestsOfAnotherInstance gives its objects: the ID of a controller
// that does not exist. A test that has a command of the plugin create an
// object, from a file of its own, puts it into the file as the label
// v1alpha1.LabelKeyControllerInstanceID, so that the object stays as the
// command made it whatever instance ID the controller of the e2e tests has.
func InstanceIDOfNoController() string {
	return otherInstanceID()
}

// SecondNamespace creates one more namespace for the test and returns its
// name. It is for a test of something that works across namespaces, or that
// has to leave another namespace alone: an object gets into it by naming it
// in its manifest. Nothing waits for its default ServiceAccount, so it is not
// for pods. It is deleted when the test ends, unless E2E_DEBUG=true, and a
// later run sweeps it like the namespace of a test.
func (c *Common) SecondNamespace() string {
	c.t.Helper()
	name := c.namespace + "-2"
	_, err := c.kubeClient.CoreV1().Namespaces().Create(c.Context, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name:        name,
		Labels:      map[string]string{E2ELabelKeyTestName: labelValue(c.t.Name())},
		Annotations: map[string]string{AnnotationKeyTestName: c.t.Name()},
	}}, metav1.CreateOptions{})
	c.CheckError(err)
	c.t.Cleanup(func() {
		if os.Getenv(EnvVarE2EDebug) == "true" {
			return
		}
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), E2EWaitTimeout)
		defer cancel()
		background := metav1.DeletePropagationBackground
		err := c.kubeClient.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{PropagationPolicy: &background})
		if err != nil && !k8serrors.IsNotFound(err) {
			c.t.Errorf("could not delete namespace %s: %v", name, err)
		}
	})
	return name
}
