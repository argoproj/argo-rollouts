# Fix plan: an ALB Ingress without any annotation makes the router panic

**Status:** open. Nothing in the controller is changed.
`TestALBRouterWorksWithAnIngressWithoutAnnotations` in
`test/e2e/alb_router_test.go` shows it and is a known failure: skipped by
default, run when asked for by name. Three rows of the unit tables in
`rollout/trafficrouting/alb/alb_logic_test.go` pin it, marked as what the
code does.

## The defect

An Ingress need not have an annotation: its class can be given in
`spec.ingressClassName`, and an Ingress made by a client other than
`kubectl apply` (Helm, a Go client, server-side apply) carries none of its
own.

For such an Ingress, a Rollout that has `trafficRouting.managedRoutes`
cannot work. Two of the router's methods write into the annotations of the
Ingress without making the map first, and panic with `assignment to entry in
nil map`:

| Method | When the controller calls it |
|---|---|
| `RemoveManagedRoutes` | in every pass over a Rollout that is fully promoted, aborted, or whose new ReplicaSet has no available pod yet: that is, before the first weight is ever set |
| `SetHeaderRoute` | at a `setHeaderRoute` step, with or without a match |

`SetWeight` has the check and would give the Ingress its first annotation,
but the controller calls the removal first. The panic is caught by the
controller, the pass over the Rollout ends there, and the next pass does the
same: the Rollout never sets a weight on that Ingress and is never
reconciled to the end.

A Rollout without `managedRoutes` is not affected (the removal returns
before it reads the Ingress), and neither is an Ingress with any annotation
at all. Most Ingresses for the AWS load balancer controller have some
(`alb.ingress.kubernetes.io/scheme` and the like), so this is rare; when it
happens, nothing but the controller's log says why the Rollout does not
move.

## Evidence

Fork run 46364667831 (commit `3d473310`, Kubernetes 1.37, three passes with
reruns off). The test creates an Ingress with a Go client, checks that the
API server left it without annotations, builds the router for a Rollout with
one managed route and calls `RemoveManagedRoutes`. In 3 of 3 passes:

```
alb_router_test.go:578:
    Error:       func (assert.PanicTestFunc)(…) should not panic
    Panic value: assignment to entry in nil map
    Panic stack: …
                 rollout/trafficrouting/alb.modifyManagedAnnotation(0x0, …)             alb.go:550
                 rollout/trafficrouting/alb.(*Reconciler).removeManagedRoutesPatch      alb.go:706
                 rollout/trafficrouting/alb.(*Reconciler).RemoveManagedRoutesPerIngress alb.go:668
                 rollout/trafficrouting/alb.(*Reconciler).RemoveManagedRoutes           alb.go:653
```

The test ends at that assertion, so the header route was not called on the
cluster. It panics the same way without one, in the unit tables:

- `TestManagedRoutesPatchOfAnIngress`, row "the Ingress has no annotation at
  all: a panic";
- `TestHeaderRoutePatchOfAnIngress`, rows "a match, and the Ingress has no
  annotation at all: a panic" and "no match, and the Ingress has no
  annotation at all: a panic".

That the controller catches the panic and goes round again is read from the
code (`utils/controller/controller.go`, "Recovered from panic"); it was not
run on a cluster with a controller.

## The cause

`rollout/trafficrouting/alb/alb.go`. The three functions that work out the
annotations an Ingress should have each start from a copy of the ones it
has:

```go
desired := current.DeepCopy().GetAnnotations()
```

which is a nil map for an Ingress without annotations. `getDesiredAnnotations`
(for a weight) goes on with

```go
if desired == nil {
	desired = make(map[string]string)
}
```

`getDesiredHeaderAnnotations` and `removeManagedRoutesPatch` do not, and
write into it: the first directly (`desired[actionKey] = …`), both through
`modifyManagedAnnotation` (`annotations[ingressutil.ManagedAnnotations] = …`).

## The fix

Smallest: the same three lines in the other two functions. Or once, in
`modifyManagedAnnotation`, with the direct write of
`getDesiredHeaderAnnotations` moved behind it.

Worth a thought with it: the removal for an Ingress that has nothing of the
Rollout writes `{"<rollout>":[]}` into the list of what is managed
(`TestManagedRoutesPatchOfAnIngress` pins that). With the map made, an
Ingress without annotations would get that annotation, and a patch, for
nothing. Leaving the list alone when the Rollout is not on it and there is
nothing to take off avoids both.

## When it is fixed

- The test loses its `KnownFailure` line and its entry in
  `test/e2e/expected-skips.txt`.
- The three unit rows become what the patch is: for the removal nothing to
  send (or the empty list, by the choice above), for the header route the
  action, the condition and the path.
