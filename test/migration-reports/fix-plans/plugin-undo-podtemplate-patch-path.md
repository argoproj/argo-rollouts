# Fix plan: `undo` cannot restore a Rollout whose workloadRef names a PodTemplate

**Status:** open. Nothing in the plugin is changed.
`TestPluginUndoRestoresAPodTemplate` in `test/e2e/plugin_commands_test.go`
shows it and is a known failure: skipped by default, run when asked for by
name.

## The defect

`kubectl argo rollouts undo NAME` puts the pod template of an earlier
revision back. For a Rollout with `spec.workloadRef` the template is not in
the Rollout, so the command writes it into the workload the Rollout refers
to. That works for a Deployment and for a ReplicaSet. For a PodTemplate, the
third kind a `workloadRef` may name, the command ends with

    Error: failed restoring revision 1: the server rejected our request due to an error in our request

and the PodTemplate is as it was. A Rollout on a PodTemplate cannot be
rolled back with the plugin; its user has to put the old template into the
PodTemplate by hand.

## Evidence

Fork run 46442934014 (commit 34f03d5c, Kubernetes 1.37): the test failed in
3 of 3 passes, each time at the `require.NoError` after the command, with
the text above. `TestPluginUndoRestoresTheTemplateOfARevision`, in the same
file, has the undo of a Rollout on a Deployment and of one on a ReplicaSet;
it passes.

The unit test of the command, `TestUndoCmdToRevisionOfWorkloadRef`, has rows
for a ReplicaSet and a Deployment and none for a PodTemplate. On a fake
clientset a row for it would have passed: the fake takes a patch whatever
its path.

## The cause

`getRolloutPatch` in `pkg/kubectl-argo-rollouts/cmd/undo/undo.go` builds one
JSON patch for every kind:

```go
map[string]any{
	"op":    "replace",
	"path":  "/spec/template",
	"value": podTemplate,
}
```

and `undoWorkloadRef` sends it to the workload. A Rollout, a Deployment and
a ReplicaSet have their pod template at `/spec/template`. A PodTemplate has
no `spec`: its pod template is at `/template`. A `replace` of a path that
is not there is an error of the patch, and the API server refuses it.

## The fix

Give the patch the path of the kind it is for: `/template` when
`undoWorkloadRef` writes to a PodTemplate, `/spec/template` otherwise.

## When it is fixed

- Take the `KnownFailure` line out of `TestPluginUndoRestoresAPodTemplate`
  and its name out of `test/e2e/expected-skips.txt`.
- A row for a PodTemplate in the unit table of the patch, if the patch is
  built by a function of the kind by then.
