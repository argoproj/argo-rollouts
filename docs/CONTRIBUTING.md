# Contributing

## Before You Start

Argo Rollouts is written in Golang. If you do not have a good grounding in Go, try out [the tutorial](https://tour.golang.org/).

## Pre-requisites

Install:

- [Git](https://git-scm.com/downloads)
- [curl](https://curl.se/download.html) (Linux)
- [docker](https://docs.docker.com/install/#supported-platforms)
- [golang](https://golang.org/)
- [kubectl](https://kubernetes.io/docs/tasks/tools/#kubectl)
- [kustomize](https://github.com/kubernetes-sigs/kustomize/releases) >= 4.5.5
- [k3d](https://k3d.io/) recommended

Kustomize is required for unit tests (`make test` is using it), so you [must install it](https://kubectl.docs.kubernetes.io/installation/kustomize/)
locally if you wish to make code contributions to Argo Rollouts.

Argo Rollout additionally uses the following tools

- `golangci-lint` to lint the project.
- `protoc` to generate proto related files. `swagger-codegen` is pinned and run in Docker by `hack/swagger-codegen.sh`, so it does not need to be installed.
- `pnpm` to build the UI ([install via Corepack](https://nodejs.org/api/corepack.html): `corepack enable`)

Set up environment variables (e.g. in `~/.bashrc`):

```bash
export GOPATH=~/go
export PATH="$PATH:$GOPATH/bin"
```

Install `golangci-lint`:

```bash
# macOS
brew install golangci-lint

# Linux (the same version used in CI)
curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b "$GOPATH/bin" v2.11.1
```

Brew users can quickly install the lot:

```bash
brew install go kubectl kustomize golangci-lint protobuf k3d
```

Checkout the code:

```bash
mkdir -p "$GOPATH/src/github.com/argoproj"
git clone https://github.com/argoproj/argo-rollouts.git "$GOPATH/src/github.com/argoproj/argo-rollouts"
cd "$GOPATH/src/github.com/argoproj/argo-rollouts"
```

## Building

`go.mod` is used, so the `go build/test` commands automatically install the needed dependencies

The `make controller` command will build the controller.

- `make install-tools-local` - Runs scripts to install codegen utility CLIs necessary for codegen.

- `make codegen` - Runs the code generator that creates the informers, client, lister, and deepcopies from the types.go and modifies the open-api spec.

## Running Controller Locally

It is much easier to run and debug if you run Argo Rollout in your local machine than in the Kubernetes cluster.

```bash
cd ~/go/src/github.com/argoproj/argo-rollouts
go run ./cmd/rollouts-controller/main.go
```

When running locally it will connect to whatever kubernetes cluster you have configured in your kubeconfig. You will need to make sure to install the Argo Rollout CRDs into your local cluster, and have the `argo-rollouts` namespace.

## Running Unit Tests

To run unit tests:

```bash
make test
```

## Writing Tests

There are two kinds of test, and a change usually wants both:

* **Unit tests of logic.** They call a function with values and look at what it returns. They use
  no fake of Kubernetes: no fake clientset, fake dynamic or discovery client, or reactor. Where code
  reads or writes through a client and also decides something, the part that decides is a function
  of its own, and the unit test calls that; see the `*_logic_test.go` files, for example
  `rollout/canary_logic_test.go`. Where a test only needs a few objects to read, a lister over an
  in-memory `cache.Indexer` or a function field set in place of one call does the job. A stand-in
  for an API that is not Kubernetes (the AWS SDK, an HTTP metrics service in an `httptest.Server`, a
  plugin's RPC) is fine.
* **Tests on a cluster**, in [test/e2e](https://github.com/argoproj/argo-rollouts/tree/master/test/e2e).
  Anything about what the API server does with a call (names that are taken, conflicts, what a patch
  does, objects that are not there, calls that are refused) is tested against a real one. A
  *scenario* creates objects and looks at what the controller does with them. A *component test*
  builds one part of the product, such as a traffic router or a command of the kubectl plugin, with
  clients for its own namespace and calls it directly (`test/e2e/istio_router_test.go`,
  `test/e2e/plugin_commands_test.go`); `test/fixtures/component.go` gives it clients that record the
  writes they send and clients of a user without rights, for calls the API server refuses. A custom
  resource that nothing in the cluster acts on needs only a CRD without a schema in
  `test/e2e/crds`, which CI applies (`targetgroupbinding.yaml`, `traefik.yaml`).

Behaviour that looks wrong is not changed in a test-only change: a test row pins what the code does,
with a comment that begins `What the code does.`, and a fix comes with its own change.

`test/migration-ledger.yaml` lists, for every unit test that was replaced when the project moved off
fake clients, where its behaviour is asserted now. CI checks that every test named there exists, so
renaming or deleting one of those tests means changing its row too.

## Running E2E tests

The end-to-end tests run against a kubernetes cluster. They run the Argo Rollouts controller
themselves, inside the test process, built from your working tree.

Start and prepare your cluster for e2e tests:

```
k3d cluster create --k3s-arg '--kubelet-arg=max-pods=250@server:*'
kubectl create ns argo-rollouts
kubectl apply --server-side -k manifests/crds
kubectl apply --server-side -f test/e2e/crds
```

The tests run several at a time, each in a namespace of its own. A node takes 110 pods by default,
which is not enough for that; the `max-pods` setting raises the limit.

Build the e2e plugins the tests use (a step plugin and a resource plugin of RolloutPlugins) and
register them, and the built-in StatefulSet plugin, in the `argo-rollouts-config` ConfigMap; it also
installs the RolloutPlugin CRD. Without this the step plugin tests skip themselves and the
RolloutPlugin tests fail:

```
make setup-e2e E2E_K8S_CONTEXT=$(kubectl config current-context)
```

Then run the e2e tests:

```
make test-e2e
```

The controller's log goes to a file in the temporary directory; a failed test prints the last lines
about its namespace and the name of the file. Set `E2E_CONTROLLER_LOG` to choose the file.

To run the tests against a controller that you start yourself, for example under a debugger, start
it with `make start-e2e` and tell the tests not to start their own:

```
make start-e2e
make test-e2e E2E_CONTROLLER=external
```

A few tests make the controller's calls to the API server fail, or look at what it writes
(`test/e2e/controller_faults_test.go` and some in the `*_controller_test.go` files). They only work with the
controller inside the test process and skip themselves with `E2E_CONTROLLER=external`.

Every test creates a namespace named `e2e-<test name>-<random suffix>`, works only in it, and deletes
it when it is done. `E2E_PARALLEL` is the number of tests that run at the same time (8 unless you
set it):

```
make test-e2e E2E_PARALLEL=4
```

To run a subset of e2e tests, pass `-run` with a regular expression that matches the test names:

```
make test-e2e E2E_TEST_OPTIONS="-run TestCanaryScaleDownOnAbortNoTrafficRouting"
make test-e2e E2E_TEST_OPTIONS="-run TestCanary"
```

The tests are plain Go test functions, grouped by file in
[test/e2e](https://github.com/argoproj/argo-rollouts/tree/master/test/e2e). A test that needs
something the cluster does not have skips itself: a CRD from `test/e2e/crds` (Istio, APISIX, SMI,
App Mesh, Ambassador, Traefik), a real AWS load balancer, or the step plugin. A test that shows a
known defect is held back with `fixtures.KnownFailure`: it runs when it is named in `-run`, or with
`E2E_RUN_KNOWN_FAILURES=true`, and its reason names the plan for the fix under
`test/migration-reports/fix-plans/`.
CI fails when a test skips that is not listed in `test/e2e/expected-skips.txt`.

When you add an e2e test:

* Start it with the constructor of its file, for example `s := newCanaryTest(t)`, or with
  `s := fixtures.New(t)`. That gives the test its namespace and makes it run in parallel with the
  others.
* Keep everything the test creates inside that namespace. A test that has to change something other
  tests can see must not run beside them: create it with `fixtures.New(t, fixtures.Serial("why"))`.
* Put assertions in the callbacks of the fixture functions (`Assert`, the `Expect...` and
  `WaitFor...Condition` functions). A panic there fails only that test; a panic anywhere else in a
  test stops the whole run.

## Running the UI

If you'd like to run the UI locally, you first need a running Rollouts controller. This can be a locally running controller with a k3d cluster, as described above, or a controller running in a remote Kubernetes cluster.

In order for the local React app to communicate with the controller and Kubernetes API, run the dashboard API server from source:

```bash
go run ./cmd/kubectl-argo-rollouts/main.go dashboard --root-path ''
```

The `--root-path ''` flag is required: by default the dashboard serves its API under `/rollouts/api/v1`, but the UI dev server proxies API requests to `http://localhost:3100/api/v1` (see `ui/src/app/webpack.dev.js`), so API calls would fail with 404. The dashboard serves rollouts from the current namespace of your kubeconfig context; pass `-n <namespace>` to use a different one.

Note that you can also use an installed kubectl plugin (`kubectl argo rollouts dashboard --root-path ''`) or build the plugin and run it instead:

```
make plugin
./dist/kubectl-argo-rollouts dashboard --root-path ''
```

In another terminal, run the following to start the UI dev server:

```bash
cd ui
pnpm install
pnpm start
```

The UI is now available at [http://localhost:3101](http://localhost:3101) and picks up source changes via hot reload.

## Getting your feature accepted 

To be eligible for inclusion in a minor release, a new feature must meet the following criteria before the release’s RC
date.

If it is a large feature that involves significant design decisions, that feature must be described in a Proposal.

The feature PR must include:

* Tests (passing)
* Documentation
* If necessary, a note in the Upgrading docs for the planned minor release
* The PR must be reviewed, approved, and merged by an Approver.

If these criteria are not met by the RC date, the feature will be ineligible for inclusion in the RC series or GA for
that minor release. It will have to wait for the next minor release.

## Controller architecture

Argo Rollouts is actually a collection of individual controllers
that handle a specific aspect of Progressive Delivery.

[![Internal Architecture](architecture-assets/internal-architecture.png)](architecture-assets/internal-architecture.png)

The controllers are:

- [Rollout Controller](https://github.com/argoproj/argo-rollouts/blob/master/rollout/controller.go)
- [Service Controller](https://github.com/argoproj/argo-rollouts/blob/master/service/service.go)
- [Ingress Controller](https://github.com/argoproj/argo-rollouts/blob/master/ingress/ingress.go)
- [Experiment Controller](https://github.com/argoproj/argo-rollouts/blob/master/experiments/controller.go)
- [AnalysisRun Controller](https://github.com/argoproj/argo-rollouts/blob/master/analysis/controller.go)

### Tips

1. You can run the tests using a different kubeconfig by setting the `KUBECONFIG` environment variable:

```shell
KUBECONFIG=~/.kube/minikube make test-e2e
```

2. To run a specific e2e test, set the `E2E_TEST_OPTIONS` environment variable to specify the test
   (or test regex):

```shell
make test-e2e E2E_TEST_OPTIONS="-run TestRolloutRestart"
```

   Set `E2E_DEBUG=true` as well to keep the test's namespace afterwards and look at what it left.

3. The e2e tests are designed to run as quickly as possible, eliminating readiness and termination
   delays. However, it is often desired to artificially slow down the tests for debugging purposes,
   as well as to understand what the test is doing. To delay startup and termination of pods, set the
   `E2E_POD_DELAY` to an integer value in seconds. This environment variable is often coupled with
   `E2E_TEST_OPTIONS` to debug and slow down a specific test.

```shell
make test-e2e E2E_POD_DELAY=10
```

4. Increasing the timeout. The E2E tests time out waiting on conditions to be met within 60 seconds.
   If debugging the rollout controller, it may be useful to increase this timeout while say sitting
   at a debugger breakpoint:

```shell
make test-e2e E2E_WAIT_TIMEOUT=999999
```

5. The e2e tests leverage a feature of the controller allowing the controller to be sharded with
   a user-specific "instance id" label. This allows the tests to operate only on rollouts with the
   specified label, and prevents any other controllers (including the system rollout controller),
   from also operating on the same set of rollouts. This value can be changed (from the default of
   `argo-rollouts-e2e`), using the `E2E_INSTANCE_ID` environment variable:

```shell
make test-e2e E2E_INSTANCE_ID=foo
```

Alternatively, the e2e tests can be run against the system controller (i.e. without an instance id
and without starting a controller of their own):

```shell
make test-e2e E2E_CONTROLLER=external E2E_INSTANCE_ID=''
```

6. Four tests run the kubectl plugin as its users do, as a binary (`TestPluginBinary...`). They
   build it with `go build` the first time one of them runs. To have them run a binary that is
   built already, give its path in `E2E_KUBECTL_PLUGIN`:

```shell
go build -o dist/kubectl-argo-rollouts ./cmd/kubectl-argo-rollouts
make test-e2e E2E_KUBECTL_PLUGIN=$PWD/dist/kubectl-argo-rollouts
```

7. Working on CRDs? While editing them directly works when you are finding the shape of things you want, the final CRDs are autogenerated. Make sure to regenerate them by running `make gen-crd` before submitting PRs. They are controlled by the relevant annotations in the types file:

eg: Analysis Templates are controlled by annotations in `pkg/apis/rollouts/v1alpha1/analysis_types.go`.

Refer to https://book-v1.book.kubebuilder.io/beyond_basics/generating_crd.html and https://book.kubebuilder.io/reference/markers/crd-validation.html for more info on annotations you can use.

## Running Local Containers

You may need to run containers locally, so here's how:

Create login to Docker Hub, then login.

```bash
docker login
```

Add your username as the environment variable, e.g. to your `~/.bash_profile`:

```bash
export IMAGE_NAMESPACE=argoproj
```

Build the images:

```bash
DOCKER_PUSH=true make image
```

Update the manifests:

```bash
make manifests
```

Install the manifests:

```bash
kubectl -n argo-rollouts apply -f manifests/install.yaml
```

## Upgrading Kubernetes Libraries

Argo Rollouts has a dependency on the kubernetes/kubernetes repo for some of the functionality that has not been
pushed into the other kubernetes repositories yet. In order to import the kubernetes/kubernetes repo, all of the
associated repos have to pinned to the correct version specified by the kubernetes/kubernetes release. The
`./hack/update-k8s-dependencies.sh` updates all the dependencies to the those correct versions.

## Upgrading Notifications Engine

Argo Rollouts has a dependency on the [argoproj/notifications-engines](https://github.com/argoproj/notifications-engine) repo
for the notifications functionality and related documentation.

This is updated by upgrading the Go library in `go.mod` by running the commands:

```shell
go get github.com/argoproj/notifications-engine@LATEST_COMMIT_HASH
go mod tidy
```

Next the latest notifications documentation can be imported by running:

```shell
make docs
```

## Documentation Changes

Modify contents in `docs/` directory.

Preview changes in your browser by visiting http://localhost:8000 after running:

```shell
make serve-docs
```

To publish changes, run:

```shell
make release-docs
```
