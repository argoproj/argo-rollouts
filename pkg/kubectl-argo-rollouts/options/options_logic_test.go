package options_test

// Where the options get their namespace and their clients from: the
// kubeconfig that the kubectl flags name. The kubeconfig of these tests is a
// file in a temporary directory, and no client that is built from it is
// called: there is no fake and no cluster.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

const kubeconfig = `
apiVersion: v1
kind: Config
current-context: staging
clusters:
- name: nowhere
  cluster:
    server: https://127.0.0.1:1
contexts:
- name: staging
  context: {cluster: nowhere, user: nobody, namespace: foo}
- name: production
  context: {cluster: nowhere, user: nobody, namespace: bar}
- name: no-namespace
  context: {cluster: nowhere, user: nobody}
users:
- name: nobody
  user: {token: not-a-token}
`

// runWithKubeconfig makes options as the plugin's main function makes them and
// a command with the kubectl flags of the plugin, which are bound to those
// options. It runs the command with the kubeconfig above and the arguments
// given; the command calls do when its flags are read.
func runWithKubeconfig(t *testing.T, args []string, do func(o *options.ArgoRolloutsOptions)) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(path, []byte(kubeconfig), 0o600))
	streams, _, _, _ := genericclioptions.NewTestIOStreams()
	o := options.NewArgoRolloutsOptions(streams)
	cmd := &cobra.Command{
		Use:               "foo",
		SilenceUsage:      true,
		PersistentPreRunE: o.PersistentPreRunE,
		RunE: func(c *cobra.Command, args []string) error {
			do(o)
			return nil
		},
	}
	o.AddKubectlFlags(cmd)
	cmd.SetArgs(append([]string{"--kubeconfig", path}, args...))
	return cmd.Execute()
}

func TestNamespaceOfTheOptions(t *testing.T) {
	for _, row := range []struct {
		name      string
		args      []string
		namespace string
	}{
		{name: "no flag: the namespace of the kubeconfig's current context", namespace: "foo"},
		{name: "--context: the namespace of that context", args: []string{"--context", "production"}, namespace: "bar"},
		{name: "a context without a namespace: default", args: []string{"--context", "no-namespace"}, namespace: "default"},
		{name: "-n: that namespace, whatever the context says", args: []string{"-n", "baz"}, namespace: "baz"},
		{name: "--namespace and --context: the flag", args: []string{"--context", "production", "--namespace", "baz"}, namespace: "baz"},
	} {
		t.Run(row.name, func(t *testing.T) {
			ran := false
			err := runWithKubeconfig(t, row.args, func(o *options.ArgoRolloutsOptions) {
				ran = true
				assert.Equal(t, row.namespace, o.Namespace())
			})
			require.NoError(t, err)
			assert.True(t, ran)
		})
	}
}

// What TestClientsets asserts with kubectl's TestFactory in the place of a
// kubeconfig: each accessor builds its client from the kubeconfig the flags
// name. And what it does not: the client is built once and kept.
func TestClientsAreBuiltFromTheKubeconfigAndKept(t *testing.T) {
	err := runWithKubeconfig(t, nil, func(o *options.ArgoRolloutsOptions) {
		assert.Nil(t, o.RolloutsClient)
		assert.Nil(t, o.KubeClient)
		assert.Nil(t, o.DynamicClient)

		rollouts := o.RolloutsClientset()
		require.NotNil(t, rollouts)
		assert.Same(t, rollouts, o.RolloutsClient)
		assert.Same(t, rollouts, o.RolloutsClientset())

		kube := o.KubeClientset()
		require.NotNil(t, kube)
		assert.Same(t, kube, o.KubeClient)
		assert.Same(t, kube, o.KubeClientset())

		dynamic := o.DynamicClientset()
		require.NotNil(t, dynamic)
		assert.Same(t, dynamic, o.DynamicClient)
		assert.Same(t, dynamic, o.DynamicClientset())
	})
	require.NoError(t, err)
}

// What the code does. A kubeconfig that cannot be used does not end a command
// with an error: the accessors and Namespace panic. `create` and
// `create analysisrun` ask for their client before they look at their flags,
// so there even a usage mistake ends this way.
func TestOptionsPanicWithoutAUsableKubeconfig(t *testing.T) {
	const noSuchContext = `context "does-not-exist" does not exist`
	err := runWithKubeconfig(t, []string{"--context", "does-not-exist"}, func(o *options.ArgoRolloutsOptions) {
		assert.PanicsWithError(t, noSuchContext, func() { o.RolloutsClientset() })
		assert.PanicsWithError(t, noSuchContext, func() { o.KubeClientset() })
		assert.PanicsWithError(t, noSuchContext, func() { o.DynamicClientset() })
		assert.PanicsWithError(t, "invalid configuration: context was not found for specified context: does-not-exist", func() { o.Namespace() })
		assert.Nil(t, o.RolloutsClient)
		assert.Nil(t, o.KubeClient)
		assert.Nil(t, o.DynamicClient)
	})
	require.NoError(t, err)
}
