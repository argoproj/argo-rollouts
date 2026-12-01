package fixtures

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
)

// What the component tests of the RolloutPlugin reconciler need beyond component.go. The
// reconciler (rolloutplugin.RolloutPluginReconciler) works with two clients: a client of
// controller-runtime, which the controller's manager serves from its caches, and the clientset of
// Argo Rollouts.

// ReconcilerClients are the two clients the RolloutPlugin reconciler of a component test is
// built with.
type ReconcilerClients struct {
	// Client is a client of controller-runtime for the kinds of Argo Rollouts and the built-in
	// kinds. It reads from the API server, not from a cache: what it reads is what is stored.
	Client   client.Client
	Rollouts clientset.Interface
}

// RecordingReconcilerClients returns the two clients for the RolloutPlugin reconciler, with one
// list of the writes that are sent through either of them to objects in the test's namespace,
// as RecordingClients does for the commands of the kubectl plugin.
func (c *Common) RecordingReconcilerClients() (ReconcilerClients, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	scheme := runtime.NewScheme()
	c.CheckError(rov1.AddToScheme(scheme))
	c.CheckError(appsv1.AddToScheme(scheme))
	c.CheckError(corev1.AddToScheme(scheme))

	var clients ReconcilerClients
	var err error
	clients.Client, err = client.New(config, client.Options{Scheme: scheme})
	c.CheckError(err)
	clients.Rollouts, err = clientset.NewForConfig(config)
	c.CheckError(err)
	return clients, writes
}
