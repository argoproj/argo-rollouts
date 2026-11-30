package create

// What `create analysisrun` would create, and how `create` reads a file. The
// functions are called with the flags as a struct and with files; there is no
// client and no cluster.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utiljson "k8s.io/apimachinery/pkg/util/json"
	"sigs.k8s.io/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// objectOf reads YAML or JSON text into an object the way a client does, so
// that a number is the same Go type as in an object the code under test read.
func objectOf(t *testing.T, text string) map[string]any {
	t.Helper()
	asJSON, err := yaml.YAMLToJSON([]byte(text))
	require.NoError(t, err)
	object := map[string]any{}
	require.NoError(t, utiljson.Unmarshal(asJSON, &object))
	return object
}

func TestAnalysisRunThatIsCreatedFromATemplateFile(t *testing.T) {
	const (
		templateFile        = "testdata/analysis-template.yaml"
		templateJSONFile    = "testdata/analysis-template.json"
		noNameFile          = "testdata/analysis-template-no-name.yaml"
		clusterTemplateFile = "testdata/cluster-analysis-template.yaml"
	)
	// A template as `kubectl get -o yaml` prints it, with what the API server
	// and its user added, and without arguments.
	const exported = `
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: success-rate
  namespace: staging
  resourceVersion: "123456"
  uid: 5a3c0c2e-exported
  labels: {team: checkout}
  annotations: {note: kept}
spec:
  metrics:
  - name: success-rate
    provider:
      prometheus: {address: "http://prometheus:9090", query: up}
`
	const nameIsNoText = `
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: 5
spec:
  metrics: []
`
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		return path
	}
	// testdata/analysis-template-no-name.yaml has a metadata key with nothing
	// under it. This is the same template without the key.
	const noMetadata = `
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
spec:
  metrics:
  - name: success-rate
    provider:
      prometheus: {address: "http://prometheus:9090", query: up}
`
	exportedFile := write("exported.yaml", exported)
	noMetadataFile := write("no-metadata.yaml", noMetadata)
	nameIsNoTextFile := write("name-is-no-text.yaml", nameIsNoText)
	notYAMLFile := write("not-yaml.yaml", "kind: [")

	for _, row := range []struct {
		name  string
		flags CreateAnalysisRunOptions
		// The run: its metadata and its arguments, as YAML. Everything else of
		// it is compared with the file the template was read from.
		metadata string
		args     string
		err      string
		// How often the namespace was asked for: once, and not at all when the
		// command gives up before the template is read.
		namespaceAsked int
	}{
		// The source of the template.
		{
			// TestCreateAnalysisRunUsage.
			name:  "neither --from nor --from-file",
			flags: CreateAnalysisRunOptions{},
			err:   "one of --from or --from-file must be specified",
		},
		{
			// TestCreateAnalysisRunMultipleFromSources.
			name:  "both --from and --from-file",
			flags: CreateAnalysisRunOptions{FromFile: templateFile, From: "my-template"},
			err:   "one of --from or --from-file must be specified",
		},
		{
			name:  "a file that is not there",
			flags: CreateAnalysisRunOptions{FromFile: filepath.Join(dir, "missing.yaml")},
			err:   "open " + filepath.Join(dir, "missing.yaml") + ": no such file or directory",
		},
		{
			name:  "a cluster template file that is not there",
			flags: CreateAnalysisRunOptions{FromFile: filepath.Join(dir, "missing.yaml"), Global: true},
			err:   "open " + filepath.Join(dir, "missing.yaml") + ": no such file or directory",
		},
		{
			name:  "a file that is no YAML",
			flags: CreateAnalysisRunOptions{FromFile: notYAMLFile},
			err:   "error converting YAML to JSON: yaml: line 1: did not find expected node content",
		},

		// The arguments.
		{
			// TestCreateAnalysisRunBadArg.
			name:  "an argument without an equals sign",
			flags: CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"bad-syntax"}},
			err:   "arguments must be in the form NAME=VALUE",
		},
		{
			// TestCreateAnalysisRunFromClusterTemplateBadArg: the same path as
			// the row before, the arguments are read before --global is looked at.
			name:  "an argument without an equals sign, with --global",
			flags: CreateAnalysisRunOptions{FromFile: clusterTemplateFile, ArgFlags: []string{"bad-syntax"}, Global: true},
			err:   "arguments must be in the form NAME=VALUE",
		},
		{
			name:  "a bad argument is reported before a file that is not there",
			flags: CreateAnalysisRunOptions{FromFile: filepath.Join(dir, "missing.yaml"), ArgFlags: []string{"foo=bar", "bad-syntax"}},
			err:   "arguments must be in the form NAME=VALUE",
		},
		{
			// TestCreateAnalysisRunUnresolvedArg.
			name:           "the template has an argument and none is given",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile},
			err:            "args.foo was not resolved",
			namespaceAsked: 1,
		},
		{
			// TestCreateAnalysisFromClusterTemplateRunUnresolvedArg.
			name:           "the cluster template has an argument and none is given",
			flags:          CreateAnalysisRunOptions{FromFile: clusterTemplateFile, Global: true},
			err:            "args.foo was not resolved",
			namespaceAsked: 1,
		},
		{
			// What the code does: an argument the template does not have is
			// dropped without a word, so a mistyped name reads as "not resolved".
			name:           "an argument the template does not have, and none for the one it has",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"fooo=bar"}},
			err:            "args.foo was not resolved",
			namespaceAsked: 1,
		},
		{
			name:           "an argument the template does not have beside the one it has: it is left out",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar", "other=1"}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			name:           "a value with an equals sign in it, and the argument given twice: the last one counts",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=first", "foo=a=b"}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: a=b}]`,
			namespaceAsked: 1,
		},
		{
			name:           "an empty value is a value",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo="}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: ""}]`,
			namespaceAsked: 1,
		},
		{
			// What the code does: where the template declares no arguments,
			// whatever is given becomes an argument of the run.
			name:           "a template without arguments: the arguments given are the run's",
			flags:          CreateAnalysisRunOptions{FromFile: exportedFile, ArgFlags: []string{"anything=goes"}},
			metadata:       `{name: "", generateName: success-rate-, namespace: prod, uid: 5a3c0c2e-exported, labels: {team: checkout}, annotations: {note: kept}}`,
			args:           `[{name: anything, value: goes}]`,
			namespaceAsked: 1,
		},

		// The name.
		{
			// TestCreateAnalysisRunDefaultGenerateName, which could not see the
			// generateName: the fake client does not make a name from it.
			name:           "no name given: generateName is the template's name and a dash",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar"}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			// TestCreateAnalysisRunName.
			name:           "--name",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar"}, Name: "my-run"},
			metadata:       `{name: my-run, generateName: "", namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			name:           "--generate-name",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar"}, GenerateName: "nightly-"},
			metadata:       `{name: "", generateName: nightly-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			name:           "--name and --generate-name: the name",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar"}, Name: "my-run", GenerateName: "nightly-"},
			metadata:       `{name: my-run, generateName: "", namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			// TestCreateAnalysisRunNameNotSpecified.
			name:           "a template without a name and no name given",
			flags:          CreateAnalysisRunOptions{FromFile: noNameFile, ArgFlags: []string{"foo=bar"}},
			err:            "name is invalid",
			namespaceAsked: 1,
		},
		{
			name:           "a template without metadata and no name given",
			flags:          CreateAnalysisRunOptions{FromFile: noMetadataFile},
			err:            "name is invalid",
			namespaceAsked: 1,
		},
		{
			name:           "a template without metadata, with --name",
			flags:          CreateAnalysisRunOptions{FromFile: noMetadataFile, Name: "my-run"},
			metadata:       `{name: my-run, generateName: "", namespace: prod}`,
			namespaceAsked: 1,
		},
		{
			name:           "a template without metadata, with --generate-name",
			flags:          CreateAnalysisRunOptions{FromFile: noMetadataFile, GenerateName: "nightly-"},
			metadata:       `{name: "", generateName: nightly-, namespace: prod}`,
			namespaceAsked: 1,
		},
		{
			// What the code does. The file of the row "a template without a
			// name and no name given" has "metadata:" with nothing under it.
			// Giving the name it asks for does not help: the name cannot be
			// written into a metadata that is null.
			name:           "a template whose metadata is empty, with --name",
			flags:          CreateAnalysisRunOptions{FromFile: noNameFile, ArgFlags: []string{"foo=bar"}, Name: "my-run"},
			err:            "value cannot be set because .metadata is not a map[string]interface{}",
			namespaceAsked: 1,
		},
		{
			name:  "a template whose name is no text: the namespace is not asked for",
			flags: CreateAnalysisRunOptions{FromFile: nameIsNoTextFile},
			err:   ".metadata.name accessor error: 5 is of the type int64, expected string",
		},

		// The rest of the run.
		{
			// TestCreateAnalysisRunWithInstanceID.
			name:           "--instance-id: the label a controller with that instance ID looks for",
			flags:          CreateAnalysisRunOptions{FromFile: templateFile, ArgFlags: []string{"foo=bar"}, Name: "my-run", InstanceID: "test"},
			metadata:       `{name: my-run, generateName: "", namespace: prod, labels: {argo-rollouts.argoproj.io/controller-instance-id: test}}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			name:           "a cluster template file: an AnalysisRun in the namespace of the command",
			flags:          CreateAnalysisRunOptions{FromFile: clusterTemplateFile, ArgFlags: []string{"foo=bar"}, Global: true},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			// The file of TestCreateJSON, which went through `create -f`.
			name:           "a template file in JSON",
			flags:          CreateAnalysisRunOptions{FromFile: templateJSONFile, ArgFlags: []string{"foo=bar"}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			// What the code does: the kind in the file is not looked at.
			// --global only chooses where --from reads from.
			name:           "a cluster template file without --global is taken all the same",
			flags:          CreateAnalysisRunOptions{FromFile: clusterTemplateFile, ArgFlags: []string{"foo=bar"}},
			metadata:       `{name: "", generateName: pass-, namespace: prod}`,
			args:           `[{name: foo, value: bar}]`,
			namespaceAsked: 1,
		},
		{
			name:           "a template as kubectl prints it: its namespace and resourceVersion go, its uid, labels and annotations stay",
			flags:          CreateAnalysisRunOptions{FromFile: exportedFile},
			metadata:       `{name: "", generateName: success-rate-, namespace: prod, uid: 5a3c0c2e-exported, labels: {team: checkout}, annotations: {note: kept}}`,
			namespaceAsked: 1,
		},
		{
			// What the code does: the label of --instance-id is not added to
			// the labels the template has, it takes their place.
			name:           "--instance-id and a template with labels: only the instance ID is left",
			flags:          CreateAnalysisRunOptions{FromFile: exportedFile, InstanceID: "test"},
			metadata:       `{name: "", generateName: success-rate-, namespace: prod, uid: 5a3c0c2e-exported, labels: {argo-rollouts.argoproj.io/controller-instance-id: test}, annotations: {note: kept}}`,
			namespaceAsked: 1,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			asked := 0
			namespace := func() string {
				asked++
				return "prod"
			}
			flags := row.flags

			run, ns, err := flags.analysisRunToCreate(namespace)

			assert.Equal(t, row.namespaceAsked, asked, "the namespace is asked for")
			assert.Equal(t, row.flags, flags, "the flags are not written to")
			if row.err != "" {
				assert.EqualError(t, err, row.err)
				assert.Nil(t, run)
				assert.Empty(t, ns)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "prod", ns)

			// The whole run: the file, with the kind of a run, and with the
			// metadata and the arguments of the row in place of the template's.
			file, err := os.ReadFile(row.flags.FromFile)
			require.NoError(t, err)
			want := objectOf(t, string(file))
			want["kind"] = "AnalysisRun"
			want["metadata"] = objectOf(t, row.metadata)
			if row.args != "" {
				require.NoError(t, unstructured.SetNestedField(want, objectOf(t, "args: "+row.args)["args"], "spec", "args"))
			} else {
				_, hasArgs, _ := unstructured.NestedFieldNoCopy(want, "spec", "args")
				require.False(t, hasArgs, "a row for a template with arguments says which the run has")
			}
			assert.Equal(t, want, run.Object)
		})
	}
}

func TestArgumentFlags(t *testing.T) {
	argument := func(name, value string) v1alpha1.Argument {
		return v1alpha1.Argument{Name: name, Value: &value}
	}
	for _, row := range []struct {
		name  string
		flags []string
		args  []v1alpha1.Argument
		err   string
	}{
		{name: "none", flags: nil, args: nil},
		{name: "NAME=VALUE", flags: []string{"foo=bar"}, args: []v1alpha1.Argument{argument("foo", "bar")}},
		{name: "several, in their order", flags: []string{"foo=bar", "baz=1"}, args: []v1alpha1.Argument{argument("foo", "bar"), argument("baz", "1")}},
		{name: "the value is everything after the first equals sign", flags: []string{"query=a=b,c=d"}, args: []v1alpha1.Argument{argument("query", "a=b,c=d")}},
		{name: "an empty value", flags: []string{"foo="}, args: []v1alpha1.Argument{argument("foo", "")}},
		// What the code does: an argument without a name is taken.
		{name: "an empty name", flags: []string{"=bar"}, args: []v1alpha1.Argument{argument("", "bar")}},
		// TestCreateAnalysisRunBadArg and TestCreateAnalysisRunFromClusterTemplateBadArg.
		{name: "no equals sign", flags: []string{"bad-syntax"}, err: "arguments must be in the form NAME=VALUE"},
		{name: "one good and one without an equals sign: none is returned", flags: []string{"foo=bar", "bad-syntax"}, err: "arguments must be in the form NAME=VALUE"},
	} {
		t.Run(row.name, func(t *testing.T) {
			args, err := (&CreateAnalysisRunOptions{ArgFlags: row.flags}).ParseArgFlags()
			if row.err != "" {
				assert.EqualError(t, err, row.err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, row.args, args)
		})
	}
}

// TestCreateJSON gave `create -f` a template in JSON and read the line the
// command prints after the create. What it showed of the plugin's own code is
// here: a file is read as JSON when it begins with a brace and as YAML
// otherwise, and both are read strictly.
func TestFilesThatCreateReads(t *testing.T) {
	const asYAML = `
kind: AnalysisTemplate
apiVersion: argoproj.io/v1alpha1
metadata:
  name: pass
spec:
  metrics:
  - name: pass
    failureLimit: 1
    provider: {job: {spec: {backoffLimit: 0}}}
`
	const asJSON = `

  {"kind": "AnalysisTemplate", "apiVersion": "argoproj.io/v1alpha1", "metadata": {"name": "pass"},
   "spec": {"metrics": [{"name": "pass", "failureLimit": 1, "provider": {"job": {"spec": {"backoffLimit": 0}}}}]}}
`
	t.Run("the JSON file and the YAML file of the old tests are the same template", func(t *testing.T) {
		for _, read := range []struct {
			what string
			into func() any
		}{
			{what: "as an object of any kind", into: func() any { return &unstructured.Unstructured{} }},
			{what: "as an AnalysisTemplate", into: func() any { return &v1alpha1.AnalysisTemplate{} }},
		} {
			fromJSON, fromYAML := read.into(), read.into()
			jsonBytes, err := os.ReadFile("testdata/analysis-template.json")
			require.NoError(t, err)
			yamlBytes, err := os.ReadFile("testdata/analysis-template.yaml")
			require.NoError(t, err)
			require.True(t, isJSON(jsonBytes))
			require.False(t, isJSON(yamlBytes))
			require.NoError(t, unmarshal(jsonBytes, fromJSON), read.what)
			require.NoError(t, unmarshal(yamlBytes, fromYAML), read.what)
			assert.Equal(t, fromYAML, fromJSON, read.what)
		}
		template := &v1alpha1.AnalysisTemplate{}
		jsonBytes, err := os.ReadFile("testdata/analysis-template.json")
		require.NoError(t, err)
		require.NoError(t, unmarshal(jsonBytes, template))
		assert.Equal(t, "pass", template.Name)
		assert.Equal(t, []v1alpha1.Argument{{Name: "foo"}}, template.Spec.Args)
		require.Len(t, template.Spec.Metrics, 1)
		assert.Equal(t, v1alpha1.DurationString("5s"), template.Spec.Metrics[0].Interval)
	})

	// The old tests of `create -f` created from three files of the project, and so were also a
	// check that those files have no field their kind lacks: the command reads a file strictly, once
	// as an object of any kind and once as its kind.
	t.Run("the files of the project that the old tests created from are read as their kinds", func(t *testing.T) {
		for path, kind := range map[string]any{
			"../../../../examples/rollout-canary.yaml":              &v1alpha1.Rollout{},
			"../../../../examples/experiment-with-analysis.yaml":    &v1alpha1.Experiment{},
			"../../../../test/e2e/functional/analysis-run-job.yaml": &v1alpha1.AnalysisRun{},
		} {
			fileBytes, err := os.ReadFile(path)
			require.NoError(t, err)
			un := &unstructured.Unstructured{}
			require.NoError(t, unmarshal(fileBytes, un), path)
			assert.NotEmpty(t, un.GetKind(), path)
			require.NoError(t, unmarshal(fileBytes, kind), path)
		}
	})

	for _, row := range []struct {
		name   string
		text   string
		isJSON bool
		// The name of the metric that was read, or the error.
		metric string
		err    string
	}{
		{name: "YAML", text: asYAML, metric: "pass"},
		{name: "JSON after blank lines and spaces", text: asJSON, isJSON: true, metric: "pass"},
		{
			name: "YAML with a field the type does not have",
			text: asYAML + "  rollbackWindow: 5\n",
			err:  `error unmarshaling JSON: while decoding JSON: json: unknown field "rollbackWindow"`,
		},
		{
			name:   "JSON with a field the type does not have",
			text:   `{"kind": "AnalysisTemplate", "spec": {"rollbackWindow": 5}}`,
			isJSON: true,
			err:    `json: unknown field "rollbackWindow"`,
		},
		{
			name: "YAML with a key twice",
			text: asYAML + "kind: Rollout\n",
			err:  "error converting YAML to JSON: yaml: unmarshal errors:\n  line 11: key \"kind\" already set in map",
		},
		{
			// What the code does: of a JSON file only the first value is
			// read. What follows it is not looked at, whatever it is.
			name:   "JSON followed by something else",
			text:   asJSON + "this is not JSON\n",
			isJSON: true,
			metric: "pass",
		},
		{
			// A JSON list begins with a bracket and is therefore read as
			// YAML, which it also is.
			name: "a list",
			text: `[{"kind": "AnalysisTemplate"}]`,
			err:  "error unmarshaling JSON: while decoding JSON: json: cannot unmarshal array into Go value of type v1alpha1.AnalysisTemplate",
		},
		{name: "nothing: an empty template", text: "", metric: ""},
		{name: "blank lines only: an empty template", text: " \n  \n", metric: ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			assert.Equal(t, row.isJSON, isJSON([]byte(row.text)))
			template := &v1alpha1.AnalysisTemplate{}
			err := unmarshal([]byte(row.text), template)
			if row.err != "" {
				assert.EqualError(t, err, row.err)
				return
			}
			require.NoError(t, err)
			metric := ""
			if len(template.Spec.Metrics) > 0 {
				metric = template.Spec.Metrics[0].Name
			}
			assert.Equal(t, row.metric, metric)
		})
	}
}
