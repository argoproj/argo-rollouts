# Fix plan: a DestinationRule whose subsets have fields of their own is sent again on every reconcile

**Status:** open. Nothing in the controller is changed. A row of
`TestDestinationRuleARolloutWants` in
`rollout/trafficrouting/istio/istio_logic_test.go` pins what happens, marked
as what the code does. The cluster test
`TestIstioRouterWritesTheHashesIntoItsDestinationRule` in
`test/e2e/istio_router_test.go` asserts "nothing is sent, no event" only for
a rule that is not affected.

## The defect

A Rollout that splits traffic by the subsets of an Istio DestinationRule
writes the pod-template hashes of its canary and stable ReplicaSets into the
labels of two subsets. It does that in `UpdateHash`, on every reconcile, and
is meant to send nothing when the rule has the hashes already.

When a subset of the rule has any field besides `name` and `labels`, a
`trafficPolicy` for instance, the rule is sent every time, with the content
it already has, and the Rollout gets an `UpdatedDestinationRule` event every
time.

The API server stores nothing for an update that changes nothing: the
resourceVersion stays, there is no watch event, and so there is no loop. What
it costs is one update call to the API server for every reconcile of the
Rollout, an `updating destinationrule` log line and an event each time, and
events that say a rule was updated when it was not.

Rules whose subsets have only a name and labels are not affected.

## Evidence

Fork runs 46352695560 (controller inside the test binary) and 46352699231
(controller outside), commit `5f2e715e`, Kubernetes 1.37, three passes each.
The test builds the router with the test's client, calls
`UpdateHash("abc123", "def456")` on a rule whose two subsets have a
`trafficPolicy`, waits three seconds, and calls it again. In 6 of 6 passes
the second call recorded the event again. The router's log, first pass of
the second run:

| Time | Log |
|---|---|
| 04:26:00 | `updating destinationrule: {"metadata":{"annotations":{"argo-rollouts.argoproj.io/managed-by-rollouts":"by-subset"}},"spec":{"subsets":[…]}}` |
| 04:26:03 | `updating destinationrule: {"spec":{"subsets":[…]}}` with the same two subsets |

The resourceVersion of the rule was the same before and after the second
call, in every pass.

Without a cluster: the row "a rule that has them, and a subset with a field
of its own: the same rule is sent again" of `TestDestinationRuleARolloutWants`.
The row before it, a rule without such a field, sends nothing.

## The cause

`destinationRuleToSend` in `rollout/trafficrouting/istio/istio.go` decides
whether there is anything to send by a JSON merge patch between the rule as
it was read and the rule as it is wanted. The two are turned into JSON in
two different ways:

- the rule that was read with `json.Marshal`, which puts the fields of a
  subset that the type does not know under the key `Extra`;
- the rule that is wanted with `destinationRuleReplaceExtraMarshal`, which
  puts those fields back where they belong.

So a subset with such a field never compares equal to itself, the patch is
never empty, and the list of subsets, which a merge patch replaces as a
whole, is sent.

## The fix

Smallest: turn both sides into JSON the same way, so that only a real
difference is a difference.

```go
dRuleBytes := destinationRuleReplaceExtraMarshal(dRule)
dRuleNewBytes := destinationRuleReplaceExtraMarshal(dRuleNew)
```

`destinationRuleReplaceExtraMarshal` writes `metadata` and, of `spec`, `host`
and `subsets`; the patch is applied to the object as it was read, so what
the function leaves out is kept, as today.

Tried in a throwaway checkout, not committed: with this change every test of
the package passes except the pinned row, which then finds nothing to send.

Larger: give `Subset` a `MarshalJSON` that writes the extra fields in place,
and drop `destinationRuleReplaceExtraMarshal`.

## When it is fixed

- The pinned row of `TestDestinationRuleARolloutWants` becomes "nothing to
  send".
- `TestIstioRouterWritesTheHashesIntoItsDestinationRule` asserts no event for
  the second call on the rule with a `trafficPolicy` too, and the second rule
  it uses for that today can go.
