package config

// Tests of the in-memory config that is made of the ConfigMap
// argo-rollouts-config, called with plain values. The read of that ConfigMap
// by InitializeConfig is done on a cluster by every start of the controller.
// The config is a variable of the process: each test undoes it when it ends.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/argoproj/argo-rollouts/utils/plugin/types"
)

func configMapWith(data map[string]string) *v1.ConfigMap {
	return &v1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "argo-rollouts-config", Namespace: "argo-rollouts"}, Data: data}
}

// yamlError is the error the YAML of a list of plugins gives, as
// sigs.k8s.io/yaml gives it for this input.
func yamlError(t *testing.T, text string) string {
	t.Helper()
	var items []types.PluginItem
	err := yaml.Unmarshal([]byte(text), &items)
	require.Error(t, err)
	return err.Error()
}

// TestConfigFromAConfigMap: the plugins of the three lists of the
// ConfigMap, each with the type of its list, traffic routers first, then
// metric providers, then steps; what is wrong with a list or a name. A
// config that is made becomes the config of the process.
func TestConfigFromAConfigMap(t *testing.T) {
	t.Cleanup(UnInitializeConfig)
	const allFields = `
- name: argoproj-labs/one
  location: https://example.com/one
  sha256: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
  disabled: true
  args: ["-l 2", "--verbose"]
  headersFrom:
  - secretRef:
      name: secret-one
  - secretRef:
      name: secret-two`
	one := func(pluginType types.PluginType) types.PluginItem {
		return types.PluginItem{
			Name:        "argoproj-labs/one",
			Location:    "https://example.com/one",
			Sha256:      "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
			Type:        pluginType,
			Disabled:    true,
			Args:        []string{"-l 2", "--verbose"},
			HeadersFrom: []types.HeadersFrom{{SecretRef: types.SecretRef{Name: "secret-one"}}, {SecretRef: types.SecretRef{Name: "secret-two"}}},
		}
	}
	named := func(name string, pluginType types.PluginType) types.PluginItem {
		return types.PluginItem{Name: name, Location: "file://./" + name, Type: pluginType}
	}
	list := func(names ...string) string {
		text := ""
		for _, name := range names {
			text += "\n- name: " + name + "\n  location: file://./" + name
		}
		return text
	}

	tests := []struct {
		name    string
		data    map[string]string
		want    []types.PluginItem
		wantErr string
	}{
		{name: "no data: no plugins", want: []types.PluginItem{}},
		{name: "other keys only: no plugins", data: map[string]string{"metricProvider": "x", "other": list("a/b")}, want: []types.PluginItem{}},
		{name: "a traffic router plugin with all its fields", data: map[string]string{"trafficRouterPlugins": allFields}, want: []types.PluginItem{one(types.PluginTypeTrafficRouter)}},
		{name: "a metric provider plugin with all its fields", data: map[string]string{"metricProviderPlugins": allFields}, want: []types.PluginItem{one(types.PluginTypeMetricProvider)}},
		{name: "a step plugin with all its fields", data: map[string]string{"stepPlugins": allFields}, want: []types.PluginItem{one(types.PluginTypeStep)}},
		{
			name: "the three lists: traffic routers, metric providers, steps, each in its order",
			data: map[string]string{"stepPlugins": list("s/2", "s/1"), "metricProviderPlugins": list("m/2", "m/1"), "trafficRouterPlugins": list("t/2", "t/1")},
			want: []types.PluginItem{
				named("t/2", types.PluginTypeTrafficRouter), named("t/1", types.PluginTypeTrafficRouter),
				named("m/2", types.PluginTypeMetricProvider), named("m/1", types.PluginTypeMetricProvider),
				named("s/2", types.PluginTypeStep), named("s/1", types.PluginTypeStep),
			},
		},
		{
			name: "a type written in a list is replaced by the type of the list",
			data: map[string]string{"trafficRouterPlugins": list("t/1") + "\n  type: Step"},
			want: []types.PluginItem{named("t/1", types.PluginTypeTrafficRouter)},
		},
		{
			name:    "traffic router plugins that are not a list",
			data:    map[string]string{"trafficRouterPlugins": "badconfigmap", "metricProviderPlugins": list("m/1")},
			wantErr: "failed to unmarshal traffic router plugins while initializing: " + yamlError(t, "badconfigmap"),
		},
		{
			name:    "metric provider plugins that are not a list",
			data:    map[string]string{"trafficRouterPlugins": list("t/1"), "metricProviderPlugins": "badconfigmap"},
			wantErr: "failed to unmarshal metric provider plugins while initializing: " + yamlError(t, "badconfigmap"),
		},
		{
			name:    "step plugins that are not a list",
			data:    map[string]string{"trafficRouterPlugins": list("t/1"), "stepPlugins": "- name: [a, b]"},
			wantErr: "failed to unmarshal step plugins while initializing: " + yamlError(t, "- name: [a, b]"),
		},
		{
			name:    "a name without a namespace",
			data:    map[string]string{"metricProviderPlugins": list("argoproj-labs/fine", "no-namespace")},
			wantErr: "validation of config due to (plugin repository (no-namespace) must be in the format of <namespace>/<name>)",
		},
		{
			name:    "a name with two slashes",
			data:    map[string]string{"stepPlugins": list("argoproj-labs/one/two")},
			wantErr: "validation of config due to (plugin repository (argoproj-labs/one/two) must be in the format of <namespace>/<name>)",
		},
		{
			name:    "a name whose namespace has a dot",
			data:    map[string]string{"trafficRouterPlugins": list("argoproj.labs/one")},
			wantErr: "validation of config due to (plugin repository (argoproj.labs/one) must be in the format of <namespace>/<name>)",
		},
		{
			name: "a name whose plugin has a dot, an underscore and a dash",
			data: map[string]string{"trafficRouterPlugins": list("argoproj-labs/one_two.three-four")},
			want: []types.PluginItem{named("argoproj-labs/one_two.three-four", types.PluginTypeTrafficRouter)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			UnInitializeConfig()
			got, err := InitializeConfigFromConfigMap(configMapWith(tt.data))
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, got.GetAllPlugins())
			current, err := GetConfig()
			require.NoError(t, err)
			assert.Same(t, got, current, "the config made is not the config of the process")
		})
	}
}

// TestConfigOfTheProcess: what making a config does to the config of the
// process that GetConfig gives.
func TestConfigOfTheProcess(t *testing.T) {
	t.Cleanup(UnInitializeConfig)
	UnInitializeConfig()
	_, err := GetConfig()
	assert.EqualError(t, err, "config not initialized, please initialize before use")

	first, err := InitializeConfigFromConfigMap(configMapWith(map[string]string{"metricProviderPlugins": "\n- name: a/first\n  location: file://./first"}))
	require.NoError(t, err)
	second, err := InitializeConfigFromConfigMap(configMapWith(map[string]string{"stepPlugins": "\n- name: a/second\n  location: file://./second"}))
	require.NoError(t, err)
	current, err := GetConfig()
	require.NoError(t, err)
	assert.Same(t, second, current, "a second config does not replace the first")
	assert.NotSame(t, first, second)
	assert.Nil(t, current.GetPlugin("a/first", types.PluginTypeMetricProvider))
	assert.Equal(t, &types.PluginItem{Name: "a/second", Location: "file://./second", Type: types.PluginTypeStep}, current.GetPlugin("a/second", types.PluginTypeStep))
	assert.Nil(t, current.GetPlugin("a/second", types.PluginTypeMetricProvider), "a plugin of another type")

	// A ConfigMap whose lists cannot be read leaves the config as it was.
	_, err = InitializeConfigFromConfigMap(configMapWith(map[string]string{"stepPlugins": "badconfigmap"}))
	require.Error(t, err)
	current, err = GetConfig()
	require.NoError(t, err)
	assert.Same(t, second, current)

	// What the code does. A ConfigMap with a name that is not <namespace>/<name> is an error, and
	// its config is the config of the process all the same: GetConfig gives it, with that name.
	// The controller does not start on that error, so nothing it does reads it.
	_, err = InitializeConfigFromConfigMap(configMapWith(map[string]string{"stepPlugins": "\n- name: no-namespace\n  location: file://./x"}))
	require.Error(t, err)
	current, err = GetConfig()
	require.NoError(t, err)
	assert.Equal(t, []types.PluginItem{{Name: "no-namespace", Location: "file://./x", Type: types.PluginTypeStep}}, current.GetAllPlugins())
}
