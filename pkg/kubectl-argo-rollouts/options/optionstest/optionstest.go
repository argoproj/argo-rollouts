// Package optionstest has the options a unit test of the plugin gives to a
// command: buffers to read the output from, and no Kubernetes.
package optionstest

import (
	log "github.com/sirupsen/logrus"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

// New returns options as options.NewArgoRolloutsOptions makes them, with two
// differences.
//
// The streams are buffers: a test reads them as o.Out.(*bytes.Buffer) and
// o.ErrOut.(*bytes.Buffer).
//
// There is no way to a cluster. The three clients are nil and so is the
// RESTClientGetter, which is what the production constructor points at the
// kubeconfig of whoever runs the command. A command that reaches for a client
// or for the namespace therefore panics with a nil pointer, so a test built on
// these options is a test of what a command does before it talks to a cluster:
// its arguments, its flags, its usage text. ConfigFlags is set, because
// AddKubectlFlags binds the kubeconfig flags to it; nothing reads a kubeconfig
// through it unless it is asked for a client.
//
// The options are a literal and not the result of the constructor because the
// constructor also points klog's output, which is one per process, at the
// streams it is given.
func New() *options.ArgoRolloutsOptions {
	streams, _, _, _ := genericclioptions.NewTestIOStreams()
	logger := log.New()
	logger.SetOutput(streams.ErrOut)
	return &options.ArgoRolloutsOptions{
		CLIName:     "kubectl argo rollouts",
		ConfigFlags: genericclioptions.NewConfigFlags(true),
		IOStreams:   streams,
		Log:         logger,
		LogLevel:    log.InfoLevel.String(),
		Now:         metav1.Now,
	}
}
