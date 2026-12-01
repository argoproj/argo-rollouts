# Fix plan: an Istio primary-cluster Secret without a data entry makes the controller panic as it starts

**Status:** open. Nothing in the controller is changed.
`TestIstioPrimaryClusterSecretWithoutData` in
`test/e2e/istio_primary_cluster_defects_test.go` shows it and is a known
failure: skipped by default, run when asked for by name.

## The defect

With a multi-cluster Istio, the controller reads the VirtualServices and
DestinationRules of the cluster named by a Secret labelled
`istio.argoproj.io/primary-cluster=true`: the key of its data entry is the
cluster's ID and the value a kubeconfig. As it starts, it lists such
Secrets (`GetPrimaryClusterDynamicClient` in `utils/istio/multicluster.go`,
called by `NewManagerFromOptions` in `controller/options.go`) and builds a
client from the first.

A Secret with that label and no data entry makes it panic with a nil
pointer dereference: `getKubeClientConfig` returns no config and no error
for it, and `GetPrimaryClusterDynamicClient` calls `ClientConfig()` on the
nil config. The controller is not running yet, so nothing recovers it; its
process ends, and it ends again each time it is started while the Secret is
there. No Rollout of the cluster is reconciled in the meantime.

Where it looks: in the namespace the controller is started for, and in a
cluster-wide install (the default, `--namespace` not set) in every
namespace, taking the first Secret the API server lists. So in a
cluster-wide install, a user who may create a Secret in any namespace whose
Secret is listed first can stop the controller at its next start. By
accident it takes a labelled Secret that has not been filled in yet, or
whose data was removed.

## Evidence

Fork run 46610692837 (commit `f48f2268`, Kubernetes 1.37, three passes with
reruns off; the first attempt of the job could not download k3s and ran
again). The test creates, in its namespace, a Secret labelled
`istio.argoproj.io/primary-cluster=true` without data, and calls
`GetPrimaryClusterDynamicClient` for that namespace with the test's client.
In 3 of 3 passes:

```
component.go:157: the component panicked: runtime error: invalid memory address or nil pointer dereference
    utils/istio/multicluster.go:30
    test/e2e/istio_primary_cluster_test.go:90 (istioPrimaryClusterIs)
    test/e2e/istio_primary_cluster_defects_test.go:23
```

Through the controller: seeded bug `p6-39` (the Secret looked for with a
selector of "not true", so that the controller took a Secret of its
namespace without data) made the controller of the e2e tests panic in the
same line as it started, before any test ran (fork run 46607461648,
`test/migration-reports/phase-6/seeded-bugs.md`). That the same happens
without the patch, for a Secret with the label, is this test's result and
the code; the controller was not started on such a Secret.

## The cause

`utils/istio/multicluster.go`:

```go
func getKubeClientConfig(secret *corev1.Secret) (string, clientcmd.ClientConfig, error) {
	for clusterId, kubeConfig := range secret.Data {
		...
		return clusterId, primaryClusterConfig, err
	}
	return "", nil, nil
}
```

and in `GetPrimaryClusterDynamicClient`, after it, only `err` is looked at
before `clientConfig.ClientConfig()`.

## Options

**A. A Secret without data is no primary cluster.** Return an error from
`getKubeClientConfig` when the Secret has no data entry, or check for a nil
config in `GetPrimaryClusterDynamicClient`; either way the result is no
cluster ID and no client, and the controller uses its own cluster, as it
does for a kubeconfig that cannot be used. Log it at error level, so that
whoever made the Secret sees why it is not taken. A few lines.

**B. A, and look only in the controller's namespace.** In a cluster-wide
install, take the primary-cluster Secret only from the namespace the
controller runs in (`defaults.Namespace()`), not from every namespace.
That closes the way by which a user of any namespace decides which cluster
the controller takes for Istio, which is not about this panic alone: a
Secret of theirs with a kubeconfig that is listed first is taken just the
same. It changes where users may put the Secret, which the docs leave
open (`docs/features/traffic-management/istio.md` labels it with
`-n <namespace-of-the-secret>`); it needs the maintainer's decision.

A ends the crash. B is a change of behaviour for the reason in its text.

## How a fix is checked

Take the `KnownFailure` line out of
`TestIstioPrimaryClusterSecretWithoutData` and its entry out of
`test/e2e/expected-skips.txt`; the test has to pass with reruns off: no
cluster ID and no client. For B, a step in
`TestIstioPrimaryClusterSecretOfAllNamespaces` for a Secret outside the
controller's namespace.
