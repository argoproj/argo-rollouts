# Fix plan: with several ALB Ingresses, the router stops at the first one that needs no change

**Status:** open. Nothing in the controller is changed. The two tests that
show it are known failures: they are skipped by default and run when they
are asked for by name.

- `TestALBRouterSetsTheWeightOnAnIngressAfterOneThatHasIt` in
  `test/e2e/alb_router_test.go` (the router, called by the test)
- `TestALBIngressesRepairedByTheirRollout` in
  `test/e2e/ingress_router_controller_test.go` (the controller)

## The defect

A Rollout may name several ALB Ingresses in
`trafficRouting.alb.ingresses`. The router goes through them in order and
gives each the weight. When it comes to an Ingress that has the weight
already, it does not go on to the next one: the call ends there, with no
error.

As long as all Ingresses of the Rollout are alike, nothing shows: each one
needs the change, or none does. Once they differ, every Ingress after the
first that is as wanted stays as it is:

| What made them differ | What happens |
|---|---|
| The patch of a later Ingress failed after an earlier one was written | The call returns the error and the Rollout is reconciled again. This time the earlier Ingress has the weight, the call ends there without an error, and the Rollout goes on as if the weight were set everywhere. The later Ingress keeps the weight of the step before until the weight changes again |
| Someone changes the weights in a later Ingress by hand | The Rollout is reconciled, finds the first Ingress as wanted and leaves the other as it was changed. A change to the first Ingress is put back at once |
| An Ingress is added to the list of a Rollout at rest (read from the code, not run) | The Ingresses that were there need no change, so the new one never gets its forward action until the next update of the Rollout |

The Rollout's status reports the weight as set in each case. With weight
verification switched on, AWS would report the other weight for that
Ingress and the step would wait (read from the code; the tests have no
AWS); without it nothing notices.

The same early end is in the loops that write a header route
(`SetHeaderRoutePerIngress`) and that remove the managed routes
(`RemoveManagedRoutesPerIngress`). Those two are read from the code; the
tests are about the weight.

A Rollout with one Ingress is not affected.

## Evidence

Fork run 46364667831 (commit `3d473310`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). Both tests failed in 3 of 3
passes, with the same text each time.

The router alone. Two Ingresses at weight 5; the first is then set to 10 by
a router that knows only that one, as when the patch of the second had
failed; then the router of the Rollout is asked for 10:

```
alb_router_test.go:350:
expected: {"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary","ServicePort":"80","Weight":10},{"ServiceName":"stable","ServicePort":"80","Weight":90}]}}
actual  : {"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"canary","ServicePort":"80","Weight":5},{"ServiceName":"stable","ServicePort":"80","Weight":95}]}}
the second Ingress of the Rollout was left at the weight it had
```

The router's log for that last call is one line, `no changes to the ALB
Ingress`.

The controller. A healthy Rollout with two Ingresses, both sending
everything to the stable Service. The test sets the weights of the first to
50 / 50 by hand: put back within the second. It then does the same to the
second:

```
ingress_router_controller_test.go:168: timeout after 1m30s waiting for: the second Ingress to send everything to the stable Service again
```

| Time (first pass) | What the test did | The controller's log |
|---|---|---|
| 06:16:57 | patched the first Ingress | `updating ALB Ingress desiredWeight=0`, then `no changes to the ALB Ingress` twice |
| 06:17:00 | patched the second Ingress | `no changes to the ALB Ingress`, once, and nothing more in the 90 seconds |

So the controller was told of the change, reconciled the Rollout, and ended
at the first Ingress.

## The cause

`rollout/trafficrouting/alb/alb.go`, `SetWeightPerIngress`:

```go
for _, ingress := range ingresses {
	…
	if !modified {
		r.log.Info("no changes to the ALB Ingress")
		return nil
	}
	…
}
```

The body of the loop was the whole function when the router had one
Ingress, and `return nil` was "nothing to do". Inside the loop it means
"nothing to do for any of the others either". `SetHeaderRoutePerIngress`
and `RemoveManagedRoutesPerIngress` have the same lines, and all three end
the same way when the patch for an Ingress cannot be built.

## The fix

Smallest: `continue` in place of `return nil` at those places, three loops,
two places each.

Larger: go through all Ingresses whatever happens to one of them, and
return the errors together. Today an Ingress that cannot be read, or whose
patch is refused, also keeps the ones after it from being written
(`TestALBRouterSetsTheWeightOnItsIngresses` and
`TestALBRouterPatchThatIsRefused` pin that as what the code does).

## When it is fixed

- The two tests lose their `KnownFailure` line and their entries in
  `test/e2e/expected-skips.txt`.
- With the larger fix, the steps of `TestALBRouterSetsTheWeightOnItsIngresses`
  and `TestALBRouterPatchThatIsRefused` that are marked "What the code does"
  for an Ingress after a missing or refused one change with it.
