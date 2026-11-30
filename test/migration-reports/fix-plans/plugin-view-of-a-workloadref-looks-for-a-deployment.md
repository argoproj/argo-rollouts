# Fix plan: `get rollout` and `status` cannot show a Rollout whose workloadRef is not a Deployment

**Status:** open. Nothing in the plugin is changed.
`TestPluginViewOfARolloutWhoseWorkloadIsAReplicaSet` in
`test/e2e/plugin_view_test.go` shows it and is a known failure: skipped by
default, run when asked for by name.

## The defect

A Rollout may take its pod template from another object: `spec.workloadRef`
names a Deployment, a ReplicaSet or a PodTemplate. `kubectl argo rollouts
get rollout NAME` and `kubectl argo rollouts status NAME` work for the
first. For a Rollout on a ReplicaSet or a PodTemplate both end with

    Error: deployment.apps "<name of the workload>" not found

unless a Deployment of that name happens to exist in the namespace, in
which case they show its containers and images, which are not the
Rollout's.

The controller is not affected: the Rollout runs. What is lost is the view
of it in the plugin and in everything that is built on the same view, the
dashboard among them (read from the code: `server/server.go` builds the
same view controller).

## Evidence

Fork run 46442934014 (commit 34f03d5c, Kubernetes 1.37): the test, with a
Rollout on a ReplicaSet named `workload-rs`, failed in 3 of 3 passes. The
view was asked every 100 ms for the tests' time to wait and answered
`deployment.apps "workload-rs" not found` each time.

The same run shows it for a PodTemplate, by the way: when a test fails the
harness prints its Rollouts through this view, and for the Rollout of
`TestPluginUndoRestoresAPodTemplate`, which is on a PodTemplate named
`workload-template`, it printed `deployment.apps "workload-template" not
found` in place of the Rollout.

`TestPluginViewOfARolloutWithAWorkloadRef`, the same test with a
Deployment, passes.

## The cause

`GetRolloutInfo` in
`pkg/kubectl-argo-rollouts/viewcontroller/viewcontroller.go`:

```go
var workloadRef *v1.Deployment
if ro.Spec.WorkloadRef != nil {
	workloadRef, err = c.deploymentLister.Get(ro.Spec.WorkloadRef.Name)
	if err != nil {
		return nil, err
	}
}
```

The kind of the `workloadRef` is not looked at, and `info.NewRolloutInfo`
takes a `*appsv1.Deployment`, of which it reads only the containers and init
containers of the pod template.

## The fix

Read the object of the kind the `workloadRef` names (the view controller
has a lister for ReplicaSets already; a PodTemplate needs an informer or one
read), and hand `NewRolloutInfo` the pod template, which is all it uses,
where it now takes a Deployment.

Smaller, and enough for the commands to work: for a kind that is not a
Deployment, show the Rollout without containers and do not fail.

While there (what the code does, pinned in the comment of
`pluginViewOfWorkloadRollout`): the informer for Deployments is started and
not waited for, as the other informers of the view are, so the first answer
for a Rollout on a Deployment can be "not found" as well. The component
tests ask until the view answers.

## When it is fixed

Take the `KnownFailure` line out of
`TestPluginViewOfARolloutWhoseWorkloadIsAReplicaSet` and its name out of
`test/e2e/expected-skips.txt`.
