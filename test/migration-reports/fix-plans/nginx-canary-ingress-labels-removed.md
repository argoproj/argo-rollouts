# Fix plan: the nginx router takes the labels off its canary Ingress

**Status:** open. Nothing in the controller is changed.
`TestNginxRouterKeepsTheLabelsOfItsCanaryIngress` in
`test/e2e/nginx_router_test.go` shows it and is a known failure: skipped by
default, run when asked for by name. The row "the labels of the canary
Ingress are taken off" of `TestPatchOfACanaryIngress` in
`rollout/trafficrouting/nginx/nginx_logic_test.go` pins it, marked as what
the code does.

## The defect

For each stable Ingress of a Rollout the nginx router makes a canary Ingress
and keeps its weight annotation up to date with a patch. An annotation that
someone else put on the canary Ingress is kept; the code says why ("the
desired Ingress may not have all annotations previously added by other
controllers (e.g. Rancher)").

Labels are treated the other way round. The canary Ingress the Rollout wants
has no labels, and the patch makes the labels of the one on the cluster
equal to that: every label is taken off. Two things follow:

- a label put on the canary Ingress, by a person, a policy controller or a
  deployment tool that marks what it tracks, is gone at the next reconcile
  of the Rollout;
- a canary Ingress that is as wanted in everything else is patched for the
  label alone. When whatever set the label sets it again, the two take
  turns, one write each per round (read from the code, not run).

The labels of the stable Ingress are not copied to the canary Ingress
either, so there is no way to have a label on it.

## Evidence

Fork run 46364667831 (commit `3d473310`, Kubernetes 1.37, three passes with
reruns off). The test has the router make a canary Ingress at weight 10,
puts the label `team: payments` on it, and calls the router for weight 10
again and then for 20. Two assertions failed, in 3 of 3 passes:

```
nginx_router_test.go:464:
    expected: "1028"
    actual  : "1029"
    a canary Ingress that was as wanted was written

nginx_router_test.go:470:
    expected: map[string]string{"team":"payments"}
    actual  : map[string]string(nil)
```

(the resourceVersions are those of the first pass; in the others they
differ and move by one in the same way).

Without a cluster, the unit row: a canary Ingress with two labels, and the
patch for it is `{"metadata":{"labels":null}}`.

## The cause

`canaryIngressPatch` in `rollout/trafficrouting/nginx/nginx.go`:

```go
desiredCanaryIngress.SetAnnotations(getDesiredAnnotations(canaryIngress, desiredCanaryIngress))
patch, modified, err := ingressutil.BuildIngressPatch(canaryIngress.Mode(), canaryIngress,
	desiredCanaryIngress, ingressutil.WithAnnotations(), ingressutil.WithLabels(), ingressutil.WithSpec())
```

The annotations of the Ingress on the cluster are merged into the wanted
ones before the two are compared. The labels are compared as they are, and
the wanted Ingress never has any.

`test/cmd/trafficrouter-plugin-sample/internal/plugin/plugin.go` has a copy
of the same lines.

## The fix

Smallest: leave the labels out of the patch (drop `ingressutil.WithLabels()`).
The router sets no label of its own, so there is nothing it has to put back.

If the canary Ingress should carry the labels of the stable Ingress: copy
them into the wanted Ingress in `buildCanaryIngress`, and merge the labels
of the Ingress on the cluster into the wanted ones as is done for
annotations.

Related, and not part of this: an annotation the Rollout once asked for with
`additionalIngressAnnotations` and no longer asks for (a `canary-by-header`,
for instance) is never taken off the canary Ingress, for the same reason
foreign annotations stay. `TestPatchOfACanaryIngress` pins it in the row "an
annotation that the Rollout no longer asks for stays as well". Taking those
off needs a record of which annotations the router wrote, as the ALB router
keeps.

## When it is fixed

- The test loses its `KnownFailure` line and its entry in
  `test/e2e/expected-skips.txt`.
- The unit row becomes "nothing to send".
