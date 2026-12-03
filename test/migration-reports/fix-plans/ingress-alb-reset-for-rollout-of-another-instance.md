# Fix plan: the ALB Ingress of another controller's Rollout is reset

**Status:** fixed, in the commit that changed this line, with option A
below. Before it resets the action of a Rollout that is not in its cache for
the Ingress, the controller reads the Rollout from the API server. The
action is reset when the Rollout does not exist, or exists and does not name
the Ingress. A Rollout that exists and names the Ingress is left its
action. Any other answer to the read, "forbidden" among them, is the error
of the sync: nothing is written and the work queue tries again.
`TestIngressALBOfAnotherInstanceIsLeftAlone` runs by default now; the unit
tests are `TestALBIngressOfARolloutNotInTheCache` and
`TestALBIngressOfTwoRolloutsOneUnreadable` in
`ingress/newcontroller_test.go`. The ingress controller has a client for
Rollouts now (`ControllerConfig.Argoprojclientset`). Option B is not done.
What follows describes the controller as it was.

## The defect

Several Argo Rollouts controllers can share a cluster, each with an instance
ID, each reconciling the Rollouts that carry its ID as a label. Each of them
watches every Ingress of the namespaces it watches, whatever Rollout the
Ingress belongs to.

An ALB Ingress can be left with the traffic split of a Rollout that no
longer exists. The ingress controller puts that right when it next looks at
the Ingress, which is at the Ingress's next event or at the resync of its
informer (the deletion of a Rollout does not make it look): it sets the
action annotation back to send everything to the stable Service, and removes
the Rollout from the annotation that lists what is managed. To decide that
the Rollout is gone it looks in its own cache of Rollouts, and that cache
has only the Rollouts of its own instance ID.

So a controller resets the traffic split of every ALB Ingress whose Rollout
belongs to another controller, at the Ingress's next event after the owner
wrote the split, which the owner's write is.

By reading, the owner is not told. The reset takes the Rollout's entry out
of the managed annotation, and the owner's ingress controller tells a
Rollout about a change to its Ingress only while the Rollout has an entry
there (`syncALBIngress` in `ingress/alb.go`). So the reset stays, with all
traffic on the stable Service and none on the canary, until the Rollout
reconciles for a reason of its own: its next step, a change to it, or the
resync. Then it writes the split again, and the other controller resets it
again. That part was not run: the test has one controller.

The service controller is in the same position and does it differently: for
a Service that names a Rollout it asks the API server, with the comment
"Handles case where the controller is not watching all Rollouts in the
cluster due to instance-ids".

## Evidence

Fork workflow run 46216368130 (commit `56547519`, Kubernetes 1.37, controller
inside the test binary), `TestIngressALBOfAnotherInstanceIsLeftAlone`. The
job ran the test three times, reruns off; it failed the same way each time.

The test at that commit created a Rollout without the label of the e2e
controller's instance ID, so that the controller did not have it in its
cache (it now gives the Rollout the label of another instance ID, which
holds also for a controller that runs without an instance ID), and an
ALB Ingress with an action that splits traffic 85 to 15 and names that
Rollout as its manager. Within a second:

```
the action annotation
expected: {"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"svc","ServicePort":"80","Weight":85},{"ServiceName":"svc-canary","ServicePort":"8080","Weight":15}]}}
actual  : {"Type":"forward","ForwardConfig":{"TargetGroups":[{"ServiceName":"svc","ServicePort":"80","Weight":100}]}}

the annotation that lists what is managed
expected: {"theirs":["alb.ingress.kubernetes.io/actions.svc","alb.ingress.kubernetes.io/conditions.svc"]}
actual  : (gone)
```

A first version of the test passed, in fork run 46215691109. It compared the
Ingress at the end with the Ingress as read right after it was applied, and
by then the controller had already reset it.

## Root cause

`syncIngress` in `ingress/ingress.go` takes the Rollouts of an Ingress from
`getRolloutsByIngress`, which reads the index of the Rollout informer. With
an instance ID the informer lists only Rollouts with that label
(`controller/options.go`). `syncALBIngress` in `ingress/alb.go` then resets
every entry of the managed annotation whose Rollout is not among them:

```go
for roName := range managedActions {
    if _, ok := actionHasExistingRollout[roName]; !ok {
        modified = true
        …
        resetALBAction, err := getResetALBActionStr(ingress, actionKey)
```

"Not in my cache" and "does not exist" are the same thing there.

## Options

**A. Ask the API server before a reset.** For an entry whose Rollout is not
in the cache, read the Rollout by name, as the service controller does. If
it exists, leave the entry alone; reset only on "not found"; on any other
error return it, so that the sync is tried again. One read per reset
candidate, which is rare. It needs a client for Rollouts in the ingress
controller, which has none today.

**B. Record the instance ID with the entry.** Have the Rollout write its
instance ID next to its entry in the managed annotation, and reset only
entries of the controller's own ID. No API call, and it changes the format
of an annotation that older controllers read.

A is the smaller step and is what the code next door does.

## Risks and what to check

- With A, a controller that is not allowed to read a Rollout gets a
  "forbidden", which must not be taken for "not found".
- The error handling of the read is the same question as in
  `service-stripped-when-rollout-read-fails.md`; decide them together.
- The unit test `TestALBIngressResetAction` has an Ingress whose Rollout is
  in no cache and does not exist; with A it needs the read to answer "not
  found".

## Tests

- **Written, disabled:** `TestIngressALBOfAnotherInstanceIsLeftAlone` in
  `test/e2e/ingress_controller_test.go`. Run it by name:

  ```
  make test-e2e E2E_TEST_OPTIONS="-run TestIngressALBOfAnotherInstanceIsLeftAlone"
  ```

  It validates option A. Its Ingress names the Rollout in the managed
  annotation as that is written today, for the other controller's Rollout
  and for the orphaned one alike. With option B the annotation has another
  format, and the test has to write it that way before it can say anything.

- **Passing today:** `TestIngressALBResetWhenItsRolloutIsGone` (the reset
  for a Rollout that does not exist, which has to stay).
- **To add with the fix:** a unit test in `ingress/` for a Rollout that is
  not in the index and exists.

## How to validate the fix

Remove the `KnownFailure` line from the test and its entry in
`test/e2e/expected-skips.txt`. With option A the test has to pass as it is;
with option B, once its annotations are written the new way.
