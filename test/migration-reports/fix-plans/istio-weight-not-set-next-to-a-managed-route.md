# Fix plan: next to a header or mirror route, a Rollout that names no route no longer sets its weights

**Status:** open. Nothing in the controller is changed. The two tests that
show it, `TestIstioWeightReachesTheRouteWhileThereIsAMirrorRoute` and
`TestIstioWeightReachesANamedRouteNextToAHeaderRoute` in
`test/e2e/istio_controller_test.go`, are known failures: they are skipped by
default and run when they are asked for by name.

## The defect

A Rollout with Istio traffic routing need not name the route of its
VirtualService when the VirtualService has one HTTP route:
`trafficRouting.istio.virtualService.routes` may be left out. Its `setWeight`
steps then set the weights of that one route.

That stops once the Rollout has put a managed route of its own next to it,
with a `setHeaderRoute` or a `setMirrorRoute` step:

| The one route | Managed route that is there | What a later `setWeight` does |
|---|---|---|
| has no name | header route | sets the weights of the route (as it should) |
| has no name | mirror route | sets the weights in the mirror route only; the route itself keeps the weights it had |
| has a name | header route | sets nothing, writes nothing, and reports no error |
| has a name | mirror route | sets the weights in the mirror route only |
| has a name | header route, and then a `setMirrorRoute` step | the router panics (index out of range) |

In each of the wrong cases the Rollout goes on as if the weight had been set:
the step completes, the status says `ActualWeight: 40`, and the analysis of
the following steps judges a canary that receives another share of the
traffic than the Rollout says. With a header route the canary gets less than
is believed, apart from the requests the header route sends it. With a
mirror route the requests that the mirror route matches are split by the new
weight and all the others by the old one.

The weights are right again when the managed routes are removed: at an abort,
and when the Rollout is fully promoted.

A Rollout that names its route in `routes` is not affected, and neither is
one that uses no header or mirror step.

## Evidence

Fork run 46354728219 (commit `b65d2ffa`, Kubernetes 1.37, controller inside
the test binary, three passes with reruns off). Each test takes a Rollout of
two pods that names no route past a step `setWeight: 40` next to a managed
route and reads the route. Both failed in 3 of 3 passes:

```
expected: "(no name): mirror-and-weight-stable 60, mirror-and-weight-canary 40"
actual  : "(no name): mirror-and-weight-stable 80, mirror-and-weight-canary 20"

expected: "the-only-one: header-and-weight-stable 60, header-and-weight-canary 40"
actual  : "the-only-one: header-and-weight-stable 80, header-and-weight-canary 20"
```

What the controller wrote to the VirtualService, from its log, first pass
(the other two are the same):

| Steps: setWeight 20, setMirrorRoute, pause, setWeight 40, pause | Routes written |
|---|---|
| `set to desiredWeight '20'`, step 1 of 5 completed | the route: 80 / 20 |
| `set mirrorRoute 'mirror-1'`, step 2 completed | mirror-1: 80 / 20; the route: 80 / 20 |
| `set to desiredWeight '40'`, step 4 completed | mirror-1: 60 / 40; the route: 80 / 20 |

| Steps: setWeight 20, pause, setHeaderRoute, setWeight 40, pause | Routes written |
|---|---|
| `set to desiredWeight '20'`, step 1 of 5 completed | the-only-one: 80 / 20 |
| `set headerRoute 'by-header'`, step 3 completed | by-header: canary 100; the-only-one: 80 / 20 |
| step 4 (`setWeight: 40`) completed, `Traffic weight updated from 20 to 40` | nothing is written |

In both, the status of the Rollout then says `ActualWeight: 40` and weights
of 40 and 60. The controller's log has no error and no panic.

Without a cluster, in `rollout/trafficrouting/istio/istio_managed_routes_logic_test.go`,
`TestHeaderAndMirrorRoutesOfAVirtualService`: the three chains that begin "one
route without a name and none named in the Rollout: once there is a mirror
route", "one route with a name and none named in the Rollout: once there is a
header route" (which also has the panic of a mirror route) and "one route
with a name and none named in the Rollout: once there is a mirror route". The
chain before them, a route without a name next to a header route, is the case
that works.

## The cause

Three places in `rollout/trafficrouting/istio/istio.go` each take "the
Rollout names no route" to mean something a little different.

1. `getHttpRouteIndexesToPatch` answers "which routes get the weights". With
   no names it takes the only route when there is one, and otherwise the
   first route without a name. A VirtualService with one named route and a
   managed route has two routes and none without a name, so the answer is
   "none", with no error. `reconcileVirtualService` then finds nothing to
   change and `SetWeight` returns nil.
2. `generateVirtualServicePatches` adds the names of the managed mirror
   routes to the names the Rollout gives, so that a weight is set in them
   too. When the Rollout gives none, the list was empty, which means "the one
   route"; with a mirror route's name in it, it means "exactly these", and
   the route itself is no longer looked for.
3. `createMirrorRoute` copies the destinations of the route that gets the
   weights and reads its port with `len(route) >= 0 && route[0]…`, which is
   an index out of range when 1 gave no route.

`ValidateHTTPRoutes` already has the right notion: with no names, the
VirtualService must have exactly one route that is not a managed route.

## The fix

Smaller: make 1 use that notion. With no names, the route that gets the
weights is the one route that is not named in `managedRoutes`; none or
several is an error, as `ValidateHTTPRoutes` says today. In 2, work that
route out first and add the mirror routes afterwards. In 3, `> 0`.

Larger: work out once per call which routes are the Rollout's own (named, or
the single one that is not managed) and which are managed mirror routes, and
hand that to validation, to the weights and to the header and mirror code,
so that the three cannot disagree.

Either way a `setWeight` that finds no route to set should be an error, not
silence.

## When it is fixed

- The two tests lose their `KnownFailure` line and their entries in
  `test/e2e/expected-skips.txt`.
- The three chains of `TestHeaderAndMirrorRoutesOfAVirtualService` that are
  marked "What the code does" for this get the weights of the step in the
  route itself, and the mirror step of the second no longer panics.
