package optionstest

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
)

// The options of a test are a literal, so nothing keeps them equal to what the plugin's own
// constructor makes but this test. It goes through every field of the options: a field that is added
// to the constructor and not to New fails here.
func TestNewIsWhatTheConstructorMakesButForTheCluster(t *testing.T) {
	streams, _, _, _ := genericclioptions.NewTestIOStreams()
	want := reflect.ValueOf(*options.NewArgoRolloutsOptions(streams))
	o := New()
	got := reflect.ValueOf(*o)

	// What each of the two has of its own: the fields are pointers, buffers and a function.
	ownInstance := map[string]bool{"ConfigFlags": true, "Log": true, "IOStreams": true, "Now": true}
	for i := 0; i < want.NumField(); i++ {
		name := want.Type().Field(i).Name
		switch {
		case name == "RESTClientGetter":
			assert.False(t, want.Field(i).IsNil(), "the constructor has a way to a kubeconfig")
			assert.True(t, got.Field(i).IsNil(), "the options of a test have none")
		case ownInstance[name]:
			assert.False(t, want.Field(i).IsZero(), "%s of the constructor", name)
			assert.False(t, got.Field(i).IsZero(), "%s of New", name)
		default:
			assert.Equal(t, want.Field(i).Interface(), got.Field(i).Interface(), name)
		}
	}

	assert.Nil(t, o.RolloutsClient)
	assert.Nil(t, o.KubeClient)
	assert.Nil(t, o.DynamicClient)

	// The streams are buffers, and the logger writes to the one for errors.
	out, isBuffer := o.Out.(*bytes.Buffer)
	require.True(t, isBuffer)
	errOut, isBuffer := o.ErrOut.(*bytes.Buffer)
	require.True(t, isBuffer)
	o.Log.Info("a line of the logger")
	assert.Contains(t, errOut.String(), "a line of the logger")
	assert.Empty(t, out.String())
}

// A command that reaches for a client, or for the namespace, does not get one made from the
// kubeconfig of whoever runs the tests: it panics.
func TestNewHasNoWayToACluster(t *testing.T) {
	assert.Panics(t, func() { New().RolloutsClientset() })
	assert.Panics(t, func() { New().KubeClientset() })
	assert.Panics(t, func() { New().DynamicClientset() })
	assert.Panics(t, func() { New().Namespace() })
}
