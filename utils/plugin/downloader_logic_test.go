package plugin

// Tests of what DownloadPlugins does with the plugins of the config, with the
// read of a header Secret given as a function (downloadPlugins) and the
// download as a FileDownloader that keeps what it is asked for. They write to
// the plugin folder of the package directory, as TestPlugin does, and remove
// it; none of them runs in parallel. The read of the Secret itself, and the
// ConfigMap the config is made of, are reads of the controller on a cluster.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/utils/config"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/plugin/types"
)

// secretReads answers the reads of header Secrets as an API server that has
// these Secrets would: the Secret of that namespace and name, or NotFound. It
// keeps each read as "namespace/name".
type secretReads struct {
	secrets []*v1.Secret
	reads   []string
}

func (s *secretReads) get(namespace, name string) (*v1.Secret, error) {
	s.reads = append(s.reads, namespace+"/"+name)
	for _, secret := range s.secrets {
		if secret.Namespace == namespace && secret.Name == name {
			return secret, nil
		}
	}
	return nil, k8serrors.NewNotFound(v1.Resource("secrets"), name)
}

// secretsOf is the read of header Secrets for a test that does not look at
// the reads.
func secretsOf(secrets ...*v1.Secret) func(namespace, name string) (*v1.Secret, error) {
	return (&secretReads{secrets: secrets}).get
}

// downloadCall is one call of a FileDownloader.
type downloadCall struct {
	URL    string
	Header http.Header
}

// recordingDownloader keeps what it is asked for. It answers as
// MockFileDownloader does, a 404 for https://test/plugin/fail and the body
// "test" for any other URL, and fails for https://test/plugin/unreachable.
type recordingDownloader struct {
	calls []downloadCall
}

func (d *recordingDownloader) Get(url string, header http.Header) (*http.Response, error) {
	d.calls = append(d.calls, downloadCall{URL: url, Header: header.Clone()})
	switch url {
	case "https://test/plugin/unreachable":
		return nil, errors.New("connection refused")
	case "https://test/plugin/fail":
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil))}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte("test")))}, nil
}

// pluginFolder lists what is in the plugin folder of the package directory, a
// line per directory and file under it: its path, its mode and, for a file,
// its content.
func pluginFolder(t *testing.T) []string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(defaults.DefaultRolloutPluginFolder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == defaults.DefaultRolloutPluginFolder {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(defaults.DefaultRolloutPluginFolder, path)
		if err != nil {
			return err
		}
		line := rel + " " + info.Mode().String()
		if !d.IsDir() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += " " + string(content)
		}
		lines = append(lines, line)
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	return lines
}

// withEmptyPluginFolder starts a test without a plugin folder and without a
// config, and removes both when it ends.
func withEmptyPluginFolder(t *testing.T) {
	t.Helper()
	require.NoError(t, os.RemoveAll(defaults.DefaultRolloutPluginFolder))
	config.UnInitializeConfig()
	t.Cleanup(func() {
		config.UnInitializeConfig()
		assert.NoError(t, os.RemoveAll(defaults.DefaultRolloutPluginFolder))
	})
}

// TestWhatDownloadPluginsDoes: for each plugin of the config, in its order,
// the folder of its namespace in the plugin folder, and in it the plugin: an
// http(s) location is downloaded with the headers of the Secrets it names,
// read in the controller's namespace, and its sha256 checked when one is
// given; a file location is copied; both are made executable. The first
// plugin that fails ends it, with an error that says why.
func TestWhatDownloadPluginsDoes(t *testing.T) {
	ns := defaults.Namespace()
	here, err := filepath.Abs(".")
	require.NoError(t, err)
	pluginBin, err := filepath.Abs(defaults.DefaultRolloutPluginFolder)
	require.NoError(t, err)
	pluginSource, err := os.ReadFile("plugin.go")
	require.NoError(t, err)
	_, parseErr := url.ParseRequestURI("agwegasdlkjf2324")
	require.Error(t, parseErr)
	secret := func(name string, data map[string]string) *v1.Secret {
		s := &v1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Data: map[string][]byte{}}
		for k, v := range data {
			s.Data[k] = []byte(v)
		}
		return s
	}
	const dir = "argoproj-labs drwx------"
	noHeader := http.Header{}

	tests := []struct {
		name string
		// data is that of the ConfigMap; nil for no config at all.
		data       map[string]string
		secrets    []*v1.Secret
		wantErr    string
		wantCalls  []downloadCall
		wantReads  []string
		wantFolder []string
	}{
		{
			name: "no config: an error, and nothing done", data: nil,
			wantErr: "failed to get config: config not initialized, please initialize before use",
		},
		{name: "a config without plugins: nothing done", data: map[string]string{}},
		{
			name:       "an https location: downloaded into the folder of its namespace, executable",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin"},
			wantCalls:  []downloadCall{{"https://test/plugin", noHeader}},
			wantFolder: []string{dir, "argoproj-labs/http -rwx------ test"},
		},
		{
			name:       "an http location",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: http://test/plugin"},
			wantCalls:  []downloadCall{{"http://test/plugin", noHeader}},
			wantFolder: []string{dir, "argoproj-labs/http -rwx------ test"},
		},
		{
			name:       "the header of a Secret reaches the downloader",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin\n  headersFrom:\n  - secretRef:\n      name: secret-name"},
			secrets:    []*v1.Secret{secret("secret-name", map[string]string{"Authorization": "Basic VE9LRU4="})},
			wantCalls:  []downloadCall{{"https://test/plugin", http.Header{"Authorization": {"Basic VE9LRU4="}}}},
			wantReads:  []string{ns + "/secret-name"},
			wantFolder: []string{dir, "argoproj-labs/http -rwx------ test"},
		},
		{
			name: "the headers of two Secrets: every entry of each, the values of one name in the order of the Secrets",
			data: map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin\n  headersFrom:\n  - secretRef:\n      name: first\n  - secretRef:\n      name: second"},
			secrets: []*v1.Secret{
				secret("second", map[string]string{"x-token": "two", "Authorization": "Basic Mg=="}),
				secret("first", map[string]string{"Authorization": "Basic MQ==", "X-Other": "one"}),
			},
			wantCalls: []downloadCall{{"https://test/plugin", http.Header{
				"Authorization": {"Basic MQ==", "Basic Mg=="},
				"X-Other":       {"one"},
				"X-Token":       {"two"},
			}}},
			wantReads:  []string{ns + "/first", ns + "/second"},
			wantFolder: []string{dir, "argoproj-labs/http -rwx------ test"},
		},
		{
			name:       "a Secret of that name in another namespace is not found",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin\n  headersFrom:\n  - secretRef:\n      name: secret-name"},
			secrets:    []*v1.Secret{{ObjectMeta: metav1.ObjectMeta{Name: "secret-name", Namespace: "elsewhere"}, Data: map[string][]byte{"Authorization": []byte("x")}}},
			wantErr:    `failed to get secret in secretRef: secrets "secret-name" not found`,
			wantReads:  []string{ns + "/secret-name"},
			wantFolder: []string{dir},
		},
		{
			name:       "a header Secret that is not there: an error, and nothing downloaded",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin\n  headersFrom:\n  - secretRef:\n      name: secret-name"},
			wantErr:    `failed to get secret in secretRef: secrets "secret-name" not found`,
			wantReads:  []string{ns + "/secret-name"},
			wantFolder: []string{dir},
		},
		{
			name:       "a 404: an error that names the location and the status",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http-fail\n  location: https://test/plugin/fail"},
			wantErr:    "failed to download plugin from https://test/plugin/fail: failed to download file from https://test/plugin/fail: response code Not Found",
			wantCalls:  []downloadCall{{"https://test/plugin/fail", noHeader}},
			wantFolder: []string{dir},
		},
		{
			name:       "a download that fails: an error with the downloader's",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: https://test/plugin/unreachable"},
			wantErr:    "failed to download plugin from https://test/plugin/unreachable: failed to download file from https://test/plugin/unreachable: connection refused",
			wantCalls:  []downloadCall{{"https://test/plugin/unreachable", noHeader}},
			wantFolder: []string{dir},
		},
		{
			name:       "a sha256 that matches",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http-sha\n  location: https://test/plugin\n  sha256: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"},
			wantCalls:  []downloadCall{{"https://test/plugin", noHeader}},
			wantFolder: []string{dir, "argoproj-labs/http-sha -rwx------ test"},
		},
		{
			// What the code does. The plugin that does not match is left in the plugin folder, under
			// the name the plugin runs from; it is not removed.
			name:       "a sha256 that does not match: an error, and the plugin stays on disk",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http-badsha\n  location: https://test/plugin\n  sha256: ae448ac86c4e8e4dec645729708ef41873ae79c6dff84eff73360989487f08e5"},
			wantErr:    "sha256 hash of downloaded plugin (https://test/plugin) does not match expected hash",
			wantCalls:  []downloadCall{{"https://test/plugin", noHeader}},
			wantFolder: []string{dir, "argoproj-labs/http-badsha -rwx------ test"},
		},
		{
			// What the code does. A value that is not 64 characters long is compared with the bytes of
			// the file in hex followed by the sha256 of nothing (TestShaOfAPlugin).
			name:       "a value of 72 characters that matches the bytes of the file and the sha256 of nothing",
			data:       map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http-sha\n  location: https://test/plugin\n  sha256: 74657374e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
			wantCalls:  []downloadCall{{"https://test/plugin", noHeader}},
			wantFolder: []string{dir, "argoproj-labs/http-sha -rwx------ test"},
		},
		{
			name:       "a file location: copied into the folder of its namespace, executable; its headers are not read",
			data:       map[string]string{"stepPlugins": "\n- name: argoproj-labs/file-plugin\n  location: file://./plugin.go\n  headersFrom:\n  - secretRef:\n      name: secret-name"},
			wantFolder: []string{dir, "argoproj-labs/file-plugin -rwx------ " + string(pluginSource)},
		},
		{
			name:       "a file location that is not there",
			data:       map[string]string{"stepPlugins": "\n- name: argoproj-labs/file-plugin\n  location: file://./not-there.go"},
			wantErr:    "failed to copy plugin from " + here + "/not-there.go to " + pluginBin + "/argoproj-labs/file-plugin: failed to get file stat of " + here + "/not-there.go: stat " + here + "/not-there.go: no such file or directory",
			wantFolder: []string{dir},
		},
		{
			name:    "a location without a scheme: an error, and no folder",
			data:    map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/http\n  location: agwegasdlkjf2324"},
			wantErr: "failed to parse plugin location: " + parseErr.Error(),
		},
		{
			// What the code does. The folder of the plugin's namespace is made before the scheme is
			// looked at.
			name:       "a location with another scheme: an error, after the folder is made",
			data:       map[string]string{"trafficRouterPlugins": "\n- name: argoproj-labs/router\n  location: ftp://test/plugin"},
			wantErr:    "plugin location must be of http(s) or file scheme",
			wantFolder: []string{dir},
		},
		{
			// A config with such a name is an error of InitializeConfigFromConfigMap, and the config of
			// the process all the same (utils/config TestConfigOfTheProcess).
			name:    "a name that is not <namespace>/<name>",
			data:    map[string]string{"metricProviderPlugins": "\n- name: no-namespace\n  location: https://test/plugin"},
			wantErr: "failed to convert plugin name (no-namespace) to directory and filename: (plugin repository (no-namespace) must be in the format of <namespace>/<name>)",
		},
		{
			name: "plugins of the three lists and two namespaces, in the order of the config; the headers are read for each",
			data: map[string]string{
				"stepPlugins":           "\n- name: other-labs/step\n  location: file://./plugin.go",
				"metricProviderPlugins": "\n- name: argoproj-labs/metric\n  location: https://test/metric\n  headersFrom:\n  - secretRef:\n      name: secret-name",
				"trafficRouterPlugins":  "\n- name: argoproj-labs/router\n  location: https://test/router\n  headersFrom:\n  - secretRef:\n      name: secret-name",
			},
			secrets: []*v1.Secret{secret("secret-name", map[string]string{"Authorization": "Basic VE9LRU4="})},
			wantCalls: []downloadCall{
				{"https://test/router", http.Header{"Authorization": {"Basic VE9LRU4="}}},
				{"https://test/metric", http.Header{"Authorization": {"Basic VE9LRU4="}}},
			},
			wantReads:  []string{ns + "/secret-name", ns + "/secret-name"},
			wantFolder: []string{dir, "argoproj-labs/metric -rwx------ test", "argoproj-labs/router -rwx------ test", "other-labs drwx------", "other-labs/step -rwx------ " + string(pluginSource)},
		},
		{
			name:    "the first plugin that fails ends it: those after it are not downloaded",
			data:    map[string]string{"metricProviderPlugins": "\n- name: argoproj-labs/first\n  location: https://test/plugin\n- name: argoproj-labs/fails\n  location: https://test/plugin/fail\n- name: argoproj-labs/third\n  location: https://test/plugin"},
			wantErr: "failed to download plugin from https://test/plugin/fail: failed to download file from https://test/plugin/fail: response code Not Found",
			wantCalls: []downloadCall{
				{"https://test/plugin", noHeader},
				{"https://test/plugin/fail", noHeader},
			},
			wantFolder: []string{dir, "argoproj-labs/first -rwx------ test"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withEmptyPluginFolder(t)
			if tt.data != nil {
				// The error of a name that is not valid is that of the config; the config is set.
				_, _ = config.InitializeConfigFromConfigMap(&v1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: defaults.DefaultRolloutsConfigMapName, Namespace: ns}, Data: tt.data})
				_, err := config.GetConfig()
				require.NoError(t, err)
			}
			downloader := &recordingDownloader{}
			secrets := &secretReads{secrets: tt.secrets}

			err := downloadPlugins(downloader, secrets.get)

			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.wantCalls, downloader.calls, "the downloads")
			assert.Equal(t, tt.wantReads, secrets.reads, "the reads of Secrets")
			assert.Equal(t, tt.wantFolder, pluginFolder(t), "the plugin folder")
		})
	}
}

// TestShaOfAPlugin: checkShaOfPlugin compares the value of the config with the
// sha256 of the file in lower-case hex when the value is 64 characters long.
func TestShaOfAPlugin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plugin")
	require.NoError(t, os.WriteFile(file, []byte("test"), 0o700))
	const sha256OfTest = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	const sha256OfNothing = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	tests := []struct {
		name     string
		expected string
		want     bool
	}{
		{name: "the sha256 of the file", expected: sha256OfTest, want: true},
		{name: "the sha256 of another file", expected: fmt.Sprintf("%x", sha256.Sum256([]byte("another"))), want: false},
		{name: "the sha256 of nothing", expected: sha256OfNothing, want: false},
		// What the code does. The comparison is of lower-case hex: the same sha256 in capitals does
		// not match.
		{name: "the sha256 of the file in capitals", expected: "9F86D081884C7D659A2FEAA0C55AD015A3BF4F1B2B0B822CD15D6C15B0F00A08", want: false},
		// What the code does. A value of another length than 64 is not compared with the sha256 of the
		// file: hasher.Sum(fileBytes) appends the sha256 of an empty hasher to the bytes of the file,
		// and the value is compared with that, in hex. For a file "test" that is 74657374 followed by
		// the sha256 of nothing; the sha256 of the file cut short never matches.
		{name: "not 64 characters: the bytes of the file in hex and the sha256 of nothing", expected: "74657374" + sha256OfNothing, want: true},
		{name: "not 64 characters: the sha256 of the file cut to 63", expected: sha256OfTest[:63], want: false},
		{name: "not 64 characters: the bytes of the file in hex alone", expected: "74657374", want: false},
		{name: "not 64 characters: nothing", expected: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := checkShaOfPlugin(file, tt.expected)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	missing := filepath.Join(t.TempDir(), "not-there")
	got, err := checkShaOfPlugin(missing, sha256OfTest)
	assert.EqualError(t, err, "failed to read file "+missing+": open "+missing+": no such file or directory")
	assert.False(t, got)
}

// TestFileDownloaderSendsTheHeaders: the downloader of the product sends a GET
// to the URL with the headers it is given. The server is the test's.
func TestFileDownloaderSendsTheHeaders(t *testing.T) {
	type request struct {
		method, path string
		header       http.Header
	}
	received := make(chan request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- request{r.Method, r.URL.Path, r.Header.Clone()}
		_, _ = w.Write([]byte("test"))
	}))
	t.Cleanup(server.Close)

	resp, err := FileDownloaderImpl{}.Get(server.URL+"/plugin", http.Header{"Authorization": {"Basic VE9LRU4="}, "X-Token": {"one", "two"}})
	require.NoError(t, err)
	t.Cleanup(func() { resp.Body.Close() })
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "test", string(body))
	got := <-received
	assert.Equal(t, http.MethodGet, got.method)
	assert.Equal(t, "/plugin", got.path)
	assert.Equal(t, []string{"Basic VE9LRU4="}, got.header.Values("Authorization"))
	assert.Equal(t, []string{"one", "two"}, got.header.Values("X-Token"))
}

// TestWhereAPluginIs: GetPluginInfo gives the absolute path of a configured
// plugin in the plugin folder and its arguments, for the type it is
// configured as.
func TestWhereAPluginIs(t *testing.T) {
	t.Cleanup(config.UnInitializeConfig)
	config.UnInitializeConfig()
	location, args, err := GetPluginInfo("argoproj-labs/http", types.PluginTypeMetricProvider)
	assert.EqualError(t, err, "failed to get config: config not initialized, please initialize before use")
	assert.Equal(t, "", location)
	assert.Nil(t, args)

	_, err = config.InitializeConfigFromConfigMap(&v1.ConfigMap{Data: map[string]string{
		"metricProviderPlugins": "\n- name: argoproj-labs/metric\n  location: https://test/plugin\n  args: [\"-l 2\"]\n- name: argoproj-labs/metric-no-args\n  location: https://test/plugin",
		"trafficRouterPlugins":  "\n- name: argoproj-labs/router\n  location: https://test/plugin\n  args: [\"-l 2\", \"-v\"]\n- name: other-labs/router-no-args\n  location: https://test/plugin",
		"stepPlugins":           "\n- name: argoproj-labs/step\n  location: file://./plugin.go\n  args: [\"-l 2\"]\n- name: argoproj-labs/step-no-args\n  location: file://./plugin.go",
	}})
	require.NoError(t, err)
	pluginBin, err := filepath.Abs(defaults.DefaultRolloutPluginFolder)
	require.NoError(t, err)

	tests := []struct {
		name         string
		plugin       string
		pluginType   types.PluginType
		wantLocation string
		wantArgs     []string
		wantErr      string
	}{
		{name: "a metric provider with arguments", plugin: "argoproj-labs/metric", pluginType: types.PluginTypeMetricProvider, wantLocation: pluginBin + "/argoproj-labs/metric", wantArgs: []string{"-l 2"}},
		{name: "a metric provider without arguments", plugin: "argoproj-labs/metric-no-args", pluginType: types.PluginTypeMetricProvider, wantLocation: pluginBin + "/argoproj-labs/metric-no-args"},
		{name: "a traffic router with arguments", plugin: "argoproj-labs/router", pluginType: types.PluginTypeTrafficRouter, wantLocation: pluginBin + "/argoproj-labs/router", wantArgs: []string{"-l 2", "-v"}},
		{name: "a traffic router of another namespace without arguments", plugin: "other-labs/router-no-args", pluginType: types.PluginTypeTrafficRouter, wantLocation: pluginBin + "/other-labs/router-no-args"},
		{name: "a step with arguments", plugin: "argoproj-labs/step", pluginType: types.PluginTypeStep, wantLocation: pluginBin + "/argoproj-labs/step", wantArgs: []string{"-l 2"}},
		{name: "a step without arguments", plugin: "argoproj-labs/step-no-args", pluginType: types.PluginTypeStep, wantLocation: pluginBin + "/argoproj-labs/step-no-args"},
		{name: "a name that is not configured", plugin: "argoproj-labs/steps", pluginType: types.PluginTypeStep, wantErr: "plugin argoproj-labs/steps not configured in configmap"},
		{name: "a name configured for another type", plugin: "argoproj-labs/metric", pluginType: types.PluginTypeStep, wantErr: "plugin argoproj-labs/metric not configured in configmap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			location, args, err := GetPluginInfo(tt.plugin, tt.pluginType)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.wantLocation, location)
			assert.Equal(t, tt.wantArgs, args)
		})
	}
}
