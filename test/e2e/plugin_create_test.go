//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/create"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Component tests of `create` and `create analysisrun` of the kubectl plugin;
// see plugin_commands_test.go for what a component test of the plugin is.
//
// The files the commands read are written by the test. Each object in them
// has the instance ID of a controller that does not exist, so that the
// object stays as the command made it: a Rollout, an Experiment or an
// AnalysisRun without an instance ID is reconciled by a controller that runs
// without one.

// pluginFiles writes the files of a test into a directory of its own.
type pluginFiles struct {
	t   *testing.T
	dir string
}

func newPluginFiles(t *testing.T) pluginFiles {
	return pluginFiles{t: t, dir: t.TempDir()}
}

// write writes a file with one manifest and returns its path.
func (f pluginFiles) write(name, manifest string) string {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	// The manifests of the tests begin with the line that separates two of them.
	manifest = strings.TrimPrefix(manifest, "\n---\n")
	require.NoError(f.t, os.WriteFile(path, []byte(manifest), 0o600))
	return path
}

// pluginOfNoController is the YAML of metadata.labels with the instance ID of
// a controller that does not exist.
func pluginOfNoController() string {
	return fmt.Sprintf("labels:\n  %s: %s", rov1.LabelKeyControllerInstanceID, fixtures.InstanceIDOfNoController())
}

// pluginAnalysisTemplate is the manifest of an AnalysisTemplate, or with kind
// ClusterAnalysisTemplate of a cluster-scoped one, with the argument foo and
// a metric that nothing measures. metadata is more YAML for its metadata.
func pluginAnalysisTemplate(kind, name, metadata string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: %s
metadata:
  name: %s%s
spec:
  args:
  - name: foo
  metrics:
  - name: check
    provider:
      web:
        url: http://127.0.0.1:1/nothing-asks
`, kind, name, indentLines(metadata, 2))
}

// pluginSpecOf is the spec of a manifest, as JSON.
func pluginSpecOf(t *testing.T, manifest string) string {
	t.Helper()
	var obj map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(manifest), &obj))
	spec, err := json.Marshal(obj["spec"])
	require.NoError(t, err)
	return string(spec)
}

// pluginCreatedName takes the name out of the one line `create` prints for an
// object of that kind.
func pluginCreatedName(t *testing.T, stdout, kind string) string {
	t.Helper()
	prefix, suffix := kind+".argoproj.io/", " created\n"
	if !assert.True(t, strings.HasPrefix(stdout, prefix) && strings.HasSuffix(stdout, suffix) && strings.Count(stdout, "\n") == 1, "not one line for a created %s: %q", kind, stdout) {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(stdout, prefix), suffix)
}

// `create -f` puts the object of each file into the test's namespace, as the
// file has it, and prints a line with its kind and its name. For an object
// that asks for a generated name, the line has the name the API server gave
// it.
func TestPluginCreatePutsTheObjectsOfFilesIntoTheNamespace(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}
	files := newPluginFiles(t)
	labels := pluginOfNoController()
	wantLabels := map[string]string{rov1.LabelKeyControllerInstanceID: fixtures.InstanceIDOfNoController()}

	rollout := strings.Replace(pluginRollout("from-a-file", ""), "name: from-a-file\n", "name: from-a-file"+indentLines(labels, 2)+"\n", 1)
	experiment := strings.Replace(pluginExperiment("from-a-file"), "name: from-a-file\n", "name: from-a-file"+indentLines(labels, 2)+"\n", 1)
	// An Experiment has no status subresource: the status of the file would be stored with it.
	experiment = experiment[:strings.Index(experiment, "status:")]
	template := pluginAnalysisTemplate("AnalysisTemplate", "from-yaml", labels)
	var templateObject map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(strings.ReplaceAll(template, "from-yaml", "from-json")), &templateObject))
	templateJSON, err := json.MarshalIndent(templateObject, "", "  ")
	require.NoError(t, err)
	run := fmt.Sprintf(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisRun
metadata:
  generateName: from-a-file-%s
spec:
  metrics:
  - name: check
    provider:
      web:
        url: http://127.0.0.1:1/nothing-asks
`, indentLines(labels, 2))

	// created reads an object of the test's namespace and asserts that it has the spec of the
	// manifest and the labels of the files.
	created := func(gvr schema.GroupVersionResource, name, manifest string) {
		t.Helper()
		obj, err := s.DynamicClient().Resource(gvr).Namespace(s.Namespace()).Get(s.Context, name, metav1.GetOptions{})
		if !assert.NoError(t, err) {
			return
		}
		spec, err := json.Marshal(obj.Object["spec"])
		require.NoError(t, err)
		assert.JSONEq(t, pluginSpecOf(t, manifest), string(spec), "the spec of %s %s", gvr.Resource, name)
		assert.Equal(t, wantLabels, obj.GetLabels(), "the labels of %s %s", gvr.Resource, name)
	}

	stdout, stderr, err := plugin.run(create.NewCmdCreate, "-f", files.write("rollout.yaml", rollout))
	require.NoError(t, err)
	assert.Equal(t, "rollout.argoproj.io/from-a-file created\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"create rollouts"}, writes.Take())
	created(rov1.RolloutGVR, "from-a-file", rollout)

	stdout, stderr, err = plugin.run(create.NewCmdCreate, "-f", files.write("experiment.yaml", experiment))
	require.NoError(t, err)
	assert.Equal(t, "experiment.argoproj.io/from-a-file created\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"create experiments"}, writes.Take())
	created(rov1.ExperimentGVR, "from-a-file", experiment)

	// Two files in one call, one of them JSON: one line each, in the order of the files.
	stdout, stderr, err = plugin.run(create.NewCmdCreate, "-f", files.write("template.yaml", template), "-f", files.write("template.json", string(templateJSON)))
	require.NoError(t, err)
	assert.Equal(t, "analysistemplate.argoproj.io/from-yaml created\nanalysistemplate.argoproj.io/from-json created\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"create analysistemplates", "create analysistemplates"}, writes.Take())
	created(rov1.AnalysisTemplateGVR, "from-yaml", template)
	created(rov1.AnalysisTemplateGVR, "from-json", template)

	// An AnalysisRun that asks for a generated name: the line has the name it got.
	stdout, stderr, err = plugin.run(create.NewCmdCreate, "-f", files.write("run.yaml", run))
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Equal(t, []string{"create analysisruns"}, writes.Take())
	name := pluginCreatedName(t, stdout, "analysisrun")
	assert.True(t, strings.HasPrefix(name, "from-a-file-") && len(name) > len("from-a-file-"), "not a generated name: %q", name)
	created(rov1.AnalysisRunGVR, name, run)
	runs, err := s.RolloutsClient().ArgoprojV1alpha1().AnalysisRuns(s.Namespace()).List(s.Context, metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, runs.Items, 1, "one file, one AnalysisRun")

	// A file that names a namespace: the object goes there, whatever the namespace of the command.
	elsewhere := s.SecondNamespace()
	templateElsewhere := pluginInNamespace(pluginAnalysisTemplate("AnalysisTemplate", "elsewhere", labels), "elsewhere", elsewhere)
	require.Contains(t, templateElsewhere, "namespace: "+elsewhere)
	stdout, stderr, err = plugin.run(create.NewCmdCreate, "-f", files.write("elsewhere.yaml", templateElsewhere))
	require.NoError(t, err)
	assert.Equal(t, "analysistemplate.argoproj.io/elsewhere created\n", stdout)
	assert.Empty(t, stderr)
	assert.Empty(t, writes.Take(), "something was written to the namespace of the command")
	templates := s.DynamicClient().Resource(rov1.AnalysisTemplateGVR)
	_, err = templates.Namespace(elsewhere).Get(s.Context, "elsewhere", metav1.GetOptions{})
	assert.NoError(t, err, "the AnalysisTemplate in the namespace its file names")
	_, err = templates.Namespace(s.Namespace()).Get(s.Context, "elsewhere", metav1.GetOptions{})
	assert.True(t, k8serrors.IsNotFound(err), "an AnalysisTemplate in the namespace of the command: %v", err)

	// A name that is taken: the refusal of the API server comes back as it is, and nothing is printed.
	stdout, stderr, err = plugin.run(create.NewCmdCreate, "-f", files.write("rollout.yaml", rollout))
	require.Error(t, err)
	assert.True(t, k8serrors.IsAlreadyExists(err), "not an AlreadyExists error: %v", err)
	assert.Empty(t, stdout)
	assert.Equal(t, "Error: rollouts.argoproj.io \"from-a-file\" already exists\n", stderr)
	assert.Equal(t, []string{"create rollouts -> 409"}, writes.Take())
}

// `create analysisrun` makes an AnalysisRun out of an AnalysisTemplate, of a
// file or of the cluster, or with --global out of a ClusterAnalysisTemplate:
// with the metrics of the template, the arguments of the command line, and
// the name the flags ask for.
func TestPluginCreateAnalysisRunFromATemplate(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	clusterTemplate := s.ClusterScopedName("plugin-create")
	inCluster := pluginAnalysisTemplate("AnalysisTemplate", "in-the-namespace", "") + pluginAnalysisTemplate("ClusterAnalysisTemplate", clusterTemplate, "")
	s.ApplyManifestsOfAnotherInstance(inCluster)
	files := newPluginFiles(t)
	file := files.write("template.yaml", pluginAnalysisTemplate("AnalysisTemplate", "of-a-file", pluginOfNoController()))
	labelled := files.write("labelled.yaml", pluginAnalysisTemplate("AnalysisTemplate", "labelled", pluginOfNoController()+"\n  team: checkout"))
	withoutName := strings.Replace(pluginAnalysisTemplate("AnalysisTemplate", "nameless", pluginOfNoController()), "  name: nameless\n", "", 1)
	require.NotContains(t, withoutName, "nameless")
	nameless := files.write("nameless.yaml", withoutName)
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}
	ofNoController := map[string]string{rov1.LabelKeyControllerInstanceID: fixtures.InstanceIDOfNoController()}
	runs := s.DynamicClient().Resource(rov1.AnalysisRunGVR).Namespace(s.Namespace())

	// created runs `create analysisrun`, which has to succeed with one call, and returns the
	// AnalysisRun of the name it printed, after asserting that the run has the metrics of the
	// templates here and the argument foo with the value bar.
	created := func(args ...string) *unstructured.Unstructured {
		t.Helper()
		stdout, stderr, err := plugin.run(create.NewCmdCreate, append([]string{"analysisrun", "-a", "foo=bar"}, args...)...)
		require.NoError(t, err)
		assert.Empty(t, stderr)
		assert.Equal(t, []string{"create analysisruns"}, writes.Take())
		name := pluginCreatedName(t, stdout, "analysisrun")
		run, err := runs.Get(s.Context, name, metav1.GetOptions{})
		require.NoError(t, err)
		spec, err := json.Marshal(run.Object["spec"])
		require.NoError(t, err)
		assert.JSONEq(t, `{"args":[{"name":"foo","value":"bar"}],"metrics":[{"name":"check","provider":{"web":{"url":"http://127.0.0.1:1/nothing-asks"}}}]}`, string(spec))
		return run
	}
	// generated asserts that the name of a run is the prefix with something after it. The API server
	// uses no more than the first 58 characters of the prefix it is given.
	generated := func(run *unstructured.Unstructured, prefix string) {
		t.Helper()
		if len(prefix) > 58 {
			prefix = prefix[:58]
		}
		assert.True(t, strings.HasPrefix(run.GetName(), prefix) && len(run.GetName()) > len(prefix), "not a name generated from %q: %q", prefix, run.GetName())
	}

	// From a file. Without a name the run gets a generated one, after the template.
	run := created("--from-file", file)
	generated(run, "of-a-file-")
	assert.Equal(t, ofNoController, run.GetLabels(), "the labels of the file")
	run = created("--from-file", file, "--name", "my-run")
	assert.Equal(t, "my-run", run.GetName())
	run = created("--from-file", file, "--generate-name", "custom-")
	generated(run, "custom-")
	// What the code does. With --instance-id that label is the only one of the run: the other
	// labels of the template go, where without the flag the run has them all.
	run = created("--from-file", labelled, "--name", "labelled-run")
	assert.Equal(t, map[string]string{rov1.LabelKeyControllerInstanceID: fixtures.InstanceIDOfNoController(), "team": "checkout"}, run.GetLabels())
	run = created("--from-file", labelled, "--name", "of-an-instance", "--instance-id", "some-instance")
	assert.Equal(t, map[string]string{rov1.LabelKeyControllerInstanceID: "some-instance"}, run.GetLabels())

	// From an AnalysisTemplate of the namespace.
	template, err := s.DynamicClient().Resource(rov1.AnalysisTemplateGVR).Namespace(s.Namespace()).Get(s.Context, "in-the-namespace", metav1.GetOptions{})
	require.NoError(t, err)
	run = created("--from", "in-the-namespace")
	generated(run, "in-the-namespace-")
	// What the code does. The run is the template as it was read, with another kind, name and spec:
	// it has the labels of the template, so the instance ID of the template is the one of the run, and
	// its annotations, among them the one in which `kubectl apply` keeps what it applied, which here
	// describes an AnalysisTemplate.
	assert.Equal(t, template.GetLabels(), run.GetLabels(), "the labels of the template")
	assert.Equal(t, template.GetAnnotations(), run.GetAnnotations(), "the annotations of the template")
	assert.NotEqual(t, template.GetUID(), run.GetUID())

	// From a ClusterAnalysisTemplate.
	run = created("--global", "--from", clusterTemplate)
	generated(run, clusterTemplate+"-")
	assert.Equal(t, s.Namespace(), run.GetNamespace())

	// A template that is not there: the "not found" of the API server, and nothing is created.
	for _, row := range []struct {
		args     []string
		notFound string
	}{
		{[]string{"--from", "doesnotexist"}, `analysistemplates.argoproj.io "doesnotexist" not found`},
		// A ClusterAnalysisTemplate of the name of the AnalysisTemplate is not there either.
		{[]string{"--global", "--from", "in-the-namespace"}, `clusteranalysistemplates.argoproj.io "in-the-namespace" not found`},
		{[]string{"--from", clusterTemplate}, fmt.Sprintf(`analysistemplates.argoproj.io %q not found`, clusterTemplate)},
	} {
		stdout, stderr, err := plugin.run(create.NewCmdCreate, append([]string{"analysisrun", "-a", "foo=bar"}, row.args...)...)
		if assert.Error(t, err, row.notFound) {
			assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
		}
		assert.Empty(t, stdout, row.notFound)
		assert.Equal(t, "Error: "+row.notFound+"\n", stderr)
		assert.Empty(t, writes.Take(), row.notFound)
	}

	// What is wrong with the flags, or left open by them, is said before anything is sent: the
	// error is returned, cobra prints it after "Error:", and nothing is on stdout.
	for _, row := range []struct {
		args    []string
		message string
	}{
		{nil, "one of --from or --from-file must be specified"},
		{[]string{"--from-file", file, "--from", "in-the-namespace"}, "one of --from or --from-file must be specified"},
		{[]string{"--from-file", file, "-a", "bad-syntax"}, "arguments must be in the form NAME=VALUE"},
		{[]string{"--global", "--from-file", file, "-a", "bad-syntax"}, "arguments must be in the form NAME=VALUE"},
		// The template has an argument without a value, and none is given.
		{[]string{"--from-file", file}, "args.foo was not resolved"},
		{[]string{"--global", "--from-file", file}, "args.foo was not resolved"},
		// A template without a name, and no name for the run.
		{[]string{"--from-file", nameless, "-a", "foo=bar"}, "name is invalid"},
	} {
		stdout, stderr, err := plugin.run(create.NewCmdCreate, append([]string{"analysisrun"}, row.args...)...)
		assert.EqualError(t, err, row.message, "%v", row.args)
		assert.Empty(t, stdout, "%v", row.args)
		assert.Equal(t, "Error: "+row.message+"\n", stderr, "%v", row.args)
		assert.Empty(t, writes.Take(), "%v", row.args)
	}

	list, err := runs.List(s.Context, metav1.ListOptions{})
	require.NoError(t, err)
	assert.Len(t, list.Items, 7, "one AnalysisRun for each call that succeeded")
}

// `create -f` with the file of a ClusterAnalysisTemplate creates it.
func TestPluginCreateAClusterAnalysisTemplateFromAFile(t *testing.T) {
	fixtures.KnownFailure(t, "create -f sends a ClusterAnalysisTemplate to the namespace, and the kind is not in one: the API server does not find the resource (test/migration-reports/fix-plans/plugin-create-clusteranalysistemplate-sent-to-a-namespace.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	name := s.ClusterScopedName("plugin-from-a-file")
	templates := s.DynamicClient().Resource(rov1.ClusterAnalysisTemplateGVR)
	// The namespace of the test going does not take the template with it.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := templates.Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !k8serrors.IsNotFound(err) {
			t.Errorf("could not delete ClusterAnalysisTemplate %s: %v", name, err)
		}
	})
	// The label is the one by which a later run of the tests finds what this one left behind.
	manifest := pluginAnalysisTemplate("ClusterAnalysisTemplate", name, fmt.Sprintf("labels:\n  %s: %s", fixtures.E2ELabelKeyTestName, t.Name()))
	clients, writes := s.RecordingClients()
	plugin := pluginCommands{s: s, clients: clients}

	stdout, stderr, err := plugin.run(create.NewCmdCreate, "-f", newPluginFiles(t).write("template.yaml", manifest))
	require.NoError(t, err)
	assert.Equal(t, "clusteranalysistemplate.argoproj.io/"+name+" created\n", stdout)
	assert.Empty(t, stderr)
	assert.Empty(t, writes.Take(), "something was written to the namespace")
	template, err := templates.Get(s.Context, name, metav1.GetOptions{})
	require.NoError(t, err)
	spec, err := json.Marshal(template.Object["spec"])
	require.NoError(t, err)
	assert.JSONEq(t, pluginSpecOf(t, manifest), string(spec))
}
