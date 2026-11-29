# The `controller` package and `controller/metrics`: unit tests without a fake clientset

The fifth package of Phase 4, and the metrics server that lives in a
directory of it. Done as `analysis`, `service` and `ingress` were: nothing was
replaced and nothing is proposed as dropped. What changed is what the tests
stand on.

There are two open questions for the maintainer, at the end.

## What changed

| | |
|---|---|
| `controller/`, tests upstream | 7. Three never used a clientset. Two run a Manager, with and without leader election, for five seconds, and assert nothing. Two call `NewManager` and `NewAnalysisManager` and assert that something came back. All four that touch a Manager did it on fake clientsets: the kube and argoproj fakes with informers on them, a fake dynamic client, and the fake kube clientset as the Lease of the leader election |
| `controller/`, tests of this branch | 5 more, from Phase 3, with the code they test: `NewManagerFromOptions`, and a `Run` that returns its errors where upstream ends the process. Three of them ran the same Manager on the same fakes; two build a Manager against an HTTP server in the test |
| `controller/`, now | The same 12, and 5 that are new. The Manager that the fixture builds has no fake clientset: its lock for the leader election is a record in the test, its informer factories have no client and nothing to start, its controllers stand on informers that are never started. Its one client is a real dynamic client whose every call fails, for the rollout controller, which asks about Istio itself when it is started. The bodies of the 7 upstream tests are as they were but for 2, which have their reason in `body-exceptions.yaml`; that file also says what changed in 3 of this branch's own |
| Production code | Two things that leading asks of the cluster outside of the informers and the controllers are functions of the Manager, set to what was there: the lock of the leader election (a Lease), by both constructors, and whether the cluster has Istio, by the constructor of the full Manager. No change in behaviour |
| `controller/metrics` | 21 tests, bodies unchanged. The one function that gives 20 of them the configuration of a metrics server built its listers on informers of a fake clientset; it builds the same generated listers over stores in memory |

No test file under `controller/` imports a fake any more.
`test/migration-ledger.yaml` has a row for each of the 7 and the 21 upstream
tests, and CI checks it; the tests of this branch are named on the rows of
the upstream tests whose ground they cover.

## The five new tests

The first three came with the change, the last two after the independent
review, which also made the first two assert more.

| Test | What it asserts | Asserted before |
|---|---|---|
| `TestRunTakesTheLeaseOfItsInstance` | With leader election, `Run` asks for the lock named after the instance ID, in the namespace of the leader election, as a holder that starts with the host name and differs between two Managers; it becomes the holder and goes on to start its controllers | by nothing: the fake clientset took any Lease |
| `TestManagerAsksItsCluster` | A Manager from `NewManagerFromOptions` asks the cluster it was given: its lock is a Lease of the name, namespace and holder asked for, on the cluster's API; a cluster that answers a list of Istio's resources is one with Istio, and one that does not is one without | by nothing |
| `TestRunStartsTheIstioInformersOnlyWithIstio` | The informers for Istio's resources are started when the Manager's answer is that the cluster has Istio, and not otherwise | by nothing: the Manager of the old fixture always found Istio |
| `TestRunStartsItsInformersAndRunsUntilItsContextIsDone` | Without leader election, `Run` starts each of its seven informer factories once, with a stop channel that is closed when the run is over and not before, and does not return until its context is done | by nothing: the two upstream tests that run a Manager for five seconds ran this and looked at none of it |
| `TestRunAnalysisOnly` | A Manager with everything that the analysis-only constructor leaves out set to nil runs and stops, and does not start the informers of Istio or of the notifications | by nothing; no unit test ran that branch |

## The evidence

| Check | Result | Where |
|---|---|---|
| Every upstream test accounted for | 7 rows and 21 rows, none dropped | `test/migration-ledger.yaml`, `ledger-check` in CI |
| No test body changed without a reason | 26 of the 28 identical to upstream, 2 listed | `body-exceptions.yaml`, `bodydiff -dir controller` in CI |
| Seeded bugs in the Manager, unit tests before and after | 20 patches, 5 of them mutants of the independent review. The tests on the fake clientsets catch 9, the tests now 18: 8 of the 9 with the same tests, and 10 more with the new ones. One that was caught is not caught now; it is not in the Manager's code (below). One is caught by neither, and nothing can observe it | `seeded-bugs.md` |
| Seeded bugs in the metrics server, before and after | 9 patches. The tests catch the same 7, with the same tests, on the fake clientset and now. 2 are caught by neither | `seeded-bugs.md` |
| Seeded bugs on a cluster | Of the 20 Manager patches, 5 show on a cluster: 3 with the controller inside the test binary, one of which no unit test caught before the review, and 4 with the controller as a process of its own. The others are in what `Run` does when it cannot lead, or need a second controller to show. None of the 9 metrics patches shows: no e2e test reads what the metrics say | `seeded-bugs.md`, fork runs 46223515755, 46223520804, 46223524748, 46232517739, 46232520726 |
| The whole suite, with the change to the Manager | Passes on Kubernetes 1.34 to 1.37, twice. At `0123fed2` in 336 to 576 seconds per version; one test passed at its second attempt, on 1.35, after waiting 90 seconds at its first: `TestExperimentAnalysisRunMissingFromCache`. At `e67bab81`, with the tests as they are after the review, in 384 to 426 seconds, 206 tests, no test rerun | fork runs 46222821886 and 46232515030 |
| Independent review | 7 findings. It found no change in behaviour of the production code and nothing weaker in `controller/metrics`; one path that the tests of `controller/` no longer run, and gaps in what the new tests asserted. What was done about each is at the end of the review | `behaviour-analysis.md` |

Statement coverage of `controller/` by its own tests:

| Tests | Statements executed |
|---|---|
| On the fake clientsets (commit `2e5844a4`) | 227 of 273, 83.2% |
| Now | 242 of 278, 87.1% |

Every statement of the package that the tests ran before, they run now. Five
of the statements are new with the change: the function that makes the Lease
lock, and the lines of the constructors that set the two functions. The rest
of the gain is the branch for a Manager that runs the analysis controller
alone, which no unit test ran. For `controller/metrics` the figure is 94.2%
before and after.

That holds for the code of `controller/` only. Outside it, the tests ran
one path before that they no longer run: see the next section.

## What the tests no longer do, and what does it now

- **The Lease is not taken through a clientset.** The tests with leader
  election acquired, renewed and lost a Lease in the fake kube clientset.
  They do the same with a lock that is a record in the test. That a Manager
  takes a real Lease is run by the e2e job that starts the controller as a
  process of its own, where leader election is on; the job with the
  controller inside the test binary runs without leader election.
  In fork run 46222821886 that job, on Kubernetes 1.34, passed with the
  change. With the Lease asked for in the wrong place (`ctl-10`, `ctl-11`)
  a controller of that kind never leads, and the tests that need it fail.
- **No informer is started.** The Manager of the old fixture started the
  informers of its kube and dynamic factories against the fake clientsets.
  Nothing was asserted of them. The e2e harness starts a Manager against a
  real cluster on every run and fails the run when it does not come up.
- **The rollout controller does not find Istio.** The fake dynamic client
  answers every list, so on the old fixture the rollout controller, started
  by the Manager, found Istio in every test, waited for its two Istio
  informers and started its Istio workers. On the new fixture it asks a
  client whose every call fails, and goes no further. A panic in that path
  made three tests of this package fail before and makes none fail now
  (`ctl-16`). The independent review found this; the first version of this
  page did not have it. The path is not the Manager's. It is run by
  `TestRun` of `rollout/trafficrouting/istio`, which stands on fake
  clientsets itself: when that package is migrated, its replacement has to
  keep a run of it. The ledger rows of the two five-second tests say so.

## Behaviour that looks questionable and is only written down

From `../service-ingress-controller/survey.md`, section 3 B, from the patches
that nothing catches, and from the independent review. None of it was
changed.

- When a leader cannot start its controllers, one line makes it give up the
  Lease. Nothing can observe that line missing (`ctl-04`): today the start
  fails only when its context is done, and then the leader election stops
  anyway.
- Mistakes in how a Manager starts that no unit test notices, before or
  now, by the review's mutants: a controller, or all of them, never run; the
  health or the metrics server never started; caches of ConfigMaps, Secrets
  or cluster-scoped templates that are not synced not being an error; a
  controller started before the caches are synced; `Run` not waiting for
  the controllers when it stops. On a cluster the first kind fails every
  test that needs the controller.
- `NewManager` and `NewAnalysisManager` have no caller but their two tests.
  The binary and the e2e harness build their Manager with
  `NewManagerFromOptions`.
- Two gauges of the metrics server can be wrong without a test noticing:
  the available replicas of a Rollout, and the Paused phase (`met-01`,
  `met-02`).
- The tests of `controller/metrics` fail when the package is run twice in
  one process (`go test -count=2`), upstream and now: they share counters
  that are package-level variables.

## The open questions

**The two five-second tests.** `TestPrimaryController` and
`TestPrimaryControllerSingleInstanceWithShutdown` run a Manager for five
seconds each and assert nothing; they are 10 of the 12 seconds the package
takes. What they ran is asserted now by the tests named on their ledger
rows, but for the Istio path above, which they no longer run either. They
could go.

**The tests on an HTTP server.** Five tests of `controller/` build a Manager against an HTTP server that the
test starts, which knows its version and answers "not found" to everything
else: `TestNewManagerFromOptions`, `TestNewManagerFromOptionsReturnsErrors`
and `TestManagerAsksItsCluster` of this branch, and now `TestNewManager` and
`TestNewAnalysisManager`, which stood on five fakes. The constructors read a
ConfigMap from the API server while they build the Manager, so a test of them
needs something that answers a read.

Such a test is neither of the two kinds this migration keeps: it is not a
test of plain values, and not a test on a cluster. It does not use a fake
clientset and it simulates next to nothing of Kubernetes. The choice:

- **Keep them.** Five tests, no fake.
- **Drop the two upstream ones.** `NewManager` and `NewAnalysisManager` are
  called by nothing else, and the two tests assert that a Manager came back
  and has an instance ID. With them the two functions could go.
- **Drop all five**, and leave what they assert to the e2e harness, which
  builds a Manager with `NewManagerFromOptions` on every run. Lost with
  that: the error returns of `NewManagerFromOptions`, the analysis-only
  Manager, which no e2e run builds, and the unit-level check that the
  constructors set the two functions.

## Files

| File | What |
|---|---|
| `../service-ingress-controller/survey.md` | The tests of `service`, `ingress` and `controller`, one row each, before anything was written. By a separate agent |
| `body-exceptions.yaml` | The two upstream tests whose bodies changed, with the reason |
| `seeded-bugs.md` | The 20 and the 9 patches against the unit tests, before and after, and on a cluster |
| `behaviour-analysis.md` | The independent review of the change, as it was written, and what was done about each of its findings |
| `results.md` | This page |
