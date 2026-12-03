# Fix plan: `create -f` cannot create a ClusterAnalysisTemplate

**Status:** open. Nothing in the plugin is changed.
`TestPluginCreateAClusterAnalysisTemplateFromAFile` in
`test/e2e/plugin_create_test.go` shows it and is a known failure: skipped by
default, run when asked for by name.

## The defect

`kubectl argo rollouts create -f FILE` creates the object in the file. Its
help names five kinds: Rollout, Experiment, AnalysisTemplate,
ClusterAnalysisTemplate and AnalysisRun. For the file of a
ClusterAnalysisTemplate the command ends with

    Error: the server could not find the requested resource

and nothing is created. The other four kinds work
(`TestPluginCreatePutsTheObjectsOfFilesIntoTheNamespace` in the same file).

The way round it is `kubectl apply -f`, so what is lost is small: a
documented use of the command that has never worked on a cluster.

## Evidence

Fork run 46442934014 (commit 34f03d5c, Kubernetes 1.37): the test failed in
3 of 3 passes, each time at the `require.NoError` after the command, with
the text above.

No unit test of the command creates a ClusterAnalysisTemplate from a file.
On the fake dynamic client one would have passed: the fake keeps an object
under whatever namespace it is given.

## The cause

`createResource` in `pkg/kubectl-argo-rollouts/cmd/create/create.go` sends
every kind to the namespace of the command:

```go
obj, err := c.DynamicClient.Resource(v1alpha1.ClusterAnalysisTemplateGVR).Namespace(ns).Create(ctx, &un, metav1.CreateOptions{})
```

A ClusterAnalysisTemplate is not in a namespace. The request goes to
`/apis/argoproj.io/v1alpha1/namespaces/<ns>/clusteranalysistemplates`, which
the API server does not have.

Read from the code, not seen in a run, because the command does not get
that far: the line it prints after a create that worked names the wrong
kind for this one, `analysistemplate.argoproj.io/<name> created`.

## The fix

Create it without a namespace:

```go
obj, err := c.DynamicClient.Resource(v1alpha1.ClusterAnalysisTemplateGVR).Create(ctx, &un, metav1.CreateOptions{})
```

and print `rollouts.ClusterAnalysisTemplateSingular` in the line after it.
The test expects `clusteranalysistemplate.argoproj.io/<name> created`, so it
fails until both are done.

## When it is fixed

Take the `KnownFailure` line out of
`TestPluginCreateAClusterAnalysisTemplateFromAFile` and its name out of
`test/e2e/expected-skips.txt`.
