# Fix plan: the ALB router decides "verified" by a count that fits only the simplest Rollout

**Status:** open. Nothing in the controller is changed. Three rows of
`TestWeightsVerified` and one of `TestWeightsOfAnIngressAtAWS` in
`rollout/trafficrouting/alb/alb_logic_test.go` pin it, marked as what the
code does, and so do two steps of
`TestALBRouterVerifiesTheWeightsOfItsIngresses` in
`test/e2e/alb_router_test.go`.

## The defect

With weight verification switched on, the ALB router asks AWS for the target
groups behind each Ingress of a Rollout and counts the ones whose weight is
the one it asked for: the canary's, and the one of each Service of a running
experiment. It then says "verified" when the count equals

    the number of Ingresses + the number of experiment Services

That is the right number for one Ingress with one load balancer. It is not
the number of weights that were compared in two other cases:

| Rollout | Weights compared | Count that is wanted | What follows |
|---|---|---|---|
| two Ingresses, one experiment Service | 4 (canary and experiment at each load balancer) | 3 | all four right: not verified. One of them wrong: verified |
| two Ingresses, two experiment Services | 6 | 4 | all six right: not verified. Any four right: verified |
| one Ingress whose status has two hostnames, so two load balancers | 2 (the canary at each) | 1 | both right: not verified. One right: verified |

The weight of the stable target group is never compared, in any case.

What it costs:

- During an `experiment` step of a Rollout with several Ingresses,
  `status.canary.weights.verified` says the opposite of what is the case,
  the Rollout is reconciled again every verify interval, and each time AWS is
  asked and events are recorded. The step itself does not wait for the
  verification, so the Rollout goes on (read from the code).
- A `setWeight` step does wait for it. For an Ingress with two load
  balancers it would wait for good once both have the weight (read from the
  code). An Ingress of the AWS load balancer controller normally has one
  hostname, so this is rare.

A Rollout with one Ingress per load balancer and no experiment is not
affected, and neither is one with one Ingress and an experiment.

## Evidence

Without a cluster, `TestWeightsVerified`: the rows "two Ingresses and two
experiment Services: four of the six weights are enough", "… all six weights
are too many" and "one Ingress with two load balancers, both at the weight:
too many". `TestWeightsOfAnIngressAtAWS` has the row that shows the canary of
an Ingress with two hostnames counted twice.

Through `VerifyWeight` itself, with real Ingresses and a stand-in for AWS, in
`TestALBRouterVerifiesTheWeightsOfItsIngresses`: two Ingresses and one
experiment Service, the canary at 10 and the experiment at 5 at both load
balancers. The four "verified" events are recorded and the answer is "not
verified"; with the experiment's target group of the second Ingress at
another weight the answer is "verified". Those two steps were written with
this plan and have not run on a cluster at the time of writing; AWS is a
value of the test in any case.

The old unit tests did not show it. The "all correct" block of
`TestVerifyWeightWithAdditionalDestinationsMultiIngress` gave AWS the
experiment's target groups for the first of its two Ingresses only, which is
four right weights of six, and was verified.

## The cause

`weightsVerified` in `rollout/trafficrouting/alb/alb.go`:

```go
return numVerifiedWeights == numIngresses+numAdditionalDestinations
```

and `verifyWeightsOfIngress`, which adds one for every target group that
matches, for every hostname of the Ingress.

## The fix

Count what is wrong rather than what is right: an Ingress is verified when
it has a load balancer and, at each of its load balancers, the canary's
target group and the one of every experiment Service is there and at its
weight; the Rollout is verified when each of its Ingresses is. That needs no
total.

Smaller, and enough for the first two rows of the table: compare with
`numIngresses * (1 + numAdditionalDestinations)`. The Ingress with two
hostnames stays wrong with it.

## When it is fixed

- The rows of `TestWeightsVerified` that are marked "What the code does"
  become the verdicts the table above calls right, or go with the function.
- The two steps of `TestALBRouterVerifiesTheWeightsOfItsIngresses` change
  round: verified when every weight is right, not verified when one is off.
