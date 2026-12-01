package statefulset

import (
	"context"
	"fmt"
	"testing"

	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rolloutplugin"
)

// The rows of this file are for what the plugin decides from the StatefulSet and its pods that the
// tests of plugin_test.go do not execute: rolling pods back to the partition, PromoteFull's and
// Abort's outcomes other than the first, the warning about another field manager's partition,
// the status it reports, and the error a caller gets from each call that fails. They run against
// apiValues: what the API server makes of the plugin's writes, and what the StatefulSet controller
// does then, are in test/e2e (rolloutplugin_test.go, rolloutplugin_statefulset_test.go).

var errConnectionRefused = fmt.Errorf("connection refused")

// pod returns sts-<index>, Ready, on the revision.
func pod(index int32, revision string) client.Object {
	return readyPod(fmt.Sprintf("sts-%d", index), "default", revision)
}

func withPodManagementPolicy(policy appsv1.PodManagementPolicyType) stsOption {
	return func(sts *appsv1.StatefulSet) { sts.Spec.PodManagementPolicy = policy }
}

func withUpdateStrategyType(strategy appsv1.StatefulSetUpdateStrategyType) stsOption {
	return func(sts *appsv1.StatefulSet) { sts.Spec.UpdateStrategy.Type = strategy }
}

func withPartitionAnnotation(value string) stsOption {
	return func(sts *appsv1.StatefulSet) {
		sts.Annotations = map[string]string{PartitionAnnotation: value}
	}
}

// newLoggedPlugin is newPlugin with a logger whose entries the test reads.
func newLoggedPlugin(t *testing.T, objs ...client.Object) (*Plugin, *apiValues, *logtest.Hook) {
	t.Helper()
	p, api, _ := newPlugin(t, objs...)
	logger, hook := logtest.NewNullLogger()
	p.logCtx = log.NewEntry(logger)
	return p, api, hook
}

// infoMessages returns the messages logged at level info and above, in order: what an operator
// reads in the controller's log.
func infoMessages(hook *logtest.Hook) []string {
	var messages []string
	for _, e := range hook.AllEntries() {
		if e.Level <= log.InfoLevel {
			messages = append(messages, e.Message)
		}
	}
	return messages
}

// assertDeletes asserts the pods deleted, in order, each on the condition of its own UID (readyPod
// gives sts-N the UID sts-N-uid).
func assertDeletes(t *testing.T, api *apiValues, want []string) {
	t.Helper()
	assert.Equal(t, want, api.deletedPods())
	for _, d := range api.deletes {
		assert.Equal(t, types.UID(d.pod+"-uid"), d.uid, "the delete of %s must be conditioned on its UID", d.pod)
	}
}

func assertErr(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		assert.NoError(t, err)
		return
	}
	assert.EqualError(t, err, want)
}

const (
	logRollBackBelowPartition = "Deleting pod below the partition to roll it back to CurrentRevision"
	logStuckPod               = "Deleting not-Ready pod on an outdated revision so the StatefulSet can update it"
	logAbortDelete            = "Deleting pod on new revision to force rollback"
	logAbortComplete          = "Abort rollback complete, all pods on CurrentRevision and Ready"
)

// TestSyncPodsToPartition: once the partition is the one a weight wants, every SetWeight (and a
// PromoteFull at partition 0) deletes at most one pod, the highest first, so that the StatefulSet
// controller recreates it on the revision its index has to run: a pod below the partition not on
// the current revision, and, with OrderedReady, a not-Ready pod at or above the partition not on
// the update revision. It waits while a pod is missing, terminating or not Ready.
func TestSyncPodsToPartition(t *testing.T) {
	rolling := appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable", UpdateRevision: "new"}
	// at50 is a StatefulSet of 4 at 50%: the partition is 2 already, so SetWeight(50) goes on to the
	// pods.
	at50 := func(opts ...stsOption) []stsOption {
		return append([]stsOption{withReplicas(4), withPartition(2), withGeneration(1), withStatus(rolling)}, opts...)
	}
	tests := []struct {
		name        string
		opts        []stsOption
		pods        []client.Object
		podErr      error
		deleteErr   error
		wantDeleted []string
		wantLogs    []string
		wantErr     string
	}{
		{
			name: "every pod on the revision of its index: nothing to do",
			opts: at50(),
			pods: []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new"), pod(3, "new")},
		},
		{
			name:        "a pod below the partition on the update revision is rolled back",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name:        "one pod per call, the highest first",
			opts:        at50(),
			pods:        []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name:        "a pod below the partition on an earlier canary revision is rolled back",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "earlier"), pod(2, "new"), pod(3, "new")},
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name: "waits while a pod is missing",
			opts: at50(),
			pods: []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new")},
		},
		{
			name: "waits while a pod is terminating",
			opts: at50(),
			pods: []client.Object{pod(0, "new"), pod(1, "new"), terminating(pod(2, "new")), pod(3, "new")},
		},
		{
			name: "waits while a canary pod is not Ready",
			opts: at50(),
			pods: []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), notReady(pod(3, "new"))},
		},
		{
			name: "waits while a pod below the partition is not Ready",
			opts: at50(),
			pods: []client.Object{pod(0, "new"), notReady(pod(1, "stable")), pod(2, "new"), pod(3, "new")},
		},
		{
			name:        "OrderedReady: a not-Ready pod above the partition on the current revision is deleted",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new"), notReady(pod(3, "stable"))},
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logStuckPod},
		},
		{
			name:        "OrderedReady: a not-Ready pod at the partition on an earlier canary revision is deleted",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "stable"), notReady(pod(2, "earlier")), pod(3, "new")},
			wantDeleted: []string{"sts-2"},
			wantLogs:    []string{logStuckPod},
		},
		{
			name: "Parallel: a not-Ready pod on an outdated revision is left to the StatefulSet controller",
			opts: at50(withPodManagementPolicy(appsv1.ParallelPodManagement)),
			pods: []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new"), notReady(pod(3, "stable"))},
		},
		{
			name:        "Parallel: a pod below the partition is rolled back all the same",
			opts:        at50(withPodManagementPolicy(appsv1.ParallelPodManagement)),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name: "a Ready pod at the partition on an outdated revision is left to the StatefulSet controller",
			opts: at50(),
			pods: []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "earlier"), pod(3, "new")},
		},
		{
			name: "no rollout in the status (current is the update revision): pods below the partition are left",
			opts: at50(withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new"})),
			pods: []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new"), pod(3, "new")},
		},
		{
			name: "the StatefulSet controller has not observed the latest generation: nothing",
			opts: at50(withGeneration(2)),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
		},
		{
			name: "no current revision in the status: nothing",
			opts: at50(withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, UpdateRevision: "new"})),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
		},
		{
			name: "no update revision in the status: nothing",
			opts: at50(withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable"})),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
		},
		{
			name:        "pod names start at the ordinal start",
			opts:        at50(withOrdinalStart(10)),
			pods:        []client.Object{pod(10, "stable"), pod(11, "new"), pod(12, "new"), pod(13, "new")},
			wantDeleted: []string{"sts-11"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name:    "a pod read error is returned",
			opts:    at50(),
			pods:    []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			podErr:  errConnectionRefused,
			wantErr: "failed to get pod sts-3: connection refused",
		},
		{
			name:        "a delete error is returned",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			deleteErr:   errConnectionRefused,
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
			wantErr:     "failed to delete pod sts-1: connection refused",
		},
		{
			name:        "a pod that is gone already is not an error",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			deleteErr:   apierrors.NewNotFound(corev1.Resource("pods"), "sts-1"),
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
		{
			name:        "a pod replaced since the cache saw it (the UID precondition fails) is not an error",
			opts:        at50(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
			deleteErr:   apierrors.NewConflict(corev1.Resource("pods"), "sts-1", fmt.Errorf("the UID in the precondition does not match")),
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logRollBackBelowPartition},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, api, hook := newLoggedPlugin(t, append([]client.Object{newSts(tt.opts...)}, tt.pods...)...)
			api.podErr, api.deleteErr = tt.podErr, tt.deleteErr

			err := p.SetWeight(context.Background(), testRP, 50)
			assertErr(t, err, tt.wantErr)
			assert.Empty(t, api.applies, "the partition is in place")
			assertDeletes(t, api, tt.wantDeleted)
			assert.Equal(t, tt.wantLogs, infoMessages(hook))
		})
	}
}

// TestPromoteFull: PromoteFull is called on every pass until the rollout completes. It waits for the
// StatefulSet controller to observe the latest spec, holds a revision newer than the one promoted
// behind the blocked partition, unblocks every pod (partition 0) until the StatefulSet has
// converged, syncs the pods to partition 0 while it rolls, and blocks the partition again once it
// has converged.
func TestPromoteFull(t *testing.T) {
	notObserved := appsv1.StatefulSetStatus{ObservedGeneration: 0, CurrentRevision: "stable", UpdateRevision: "new"}
	newer := appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable", UpdateRevision: "newer"}
	rolling := appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable", UpdateRevision: "new", UpdatedReplicas: 2, ReadyReplicas: 4}
	converged := appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new", UpdatedReplicas: 4, ReadyReplicas: 4}
	of4 := func(partition int32, status appsv1.StatefulSetStatus) []stsOption {
		return []stsOption{withReplicas(4), withGeneration(1), withPartition(partition), withStatus(status)}
	}
	tests := []struct {
		name           string
		opts           []stsOption
		pods           []client.Object
		statefulSetErr error
		podErr         error
		applyErr       error
		wantApplied    []int32
		wantDeleted    []string
		wantLogs       []string
		wantErr        string
	}{
		{
			name: "the status is of an older generation: waits",
			opts: of4(3, notObserved),
		},
		{
			name:        "a newer revision than the promoted one is held behind the blocked partition",
			opts:        of4(2, newer),
			wantApplied: []int32{blockedPartition},
		},
		{
			name: "a newer revision and the partition blocked already: nothing",
			opts: of4(blockedPartition, newer),
		},
		{
			name:        "rolling: every pod is unblocked",
			opts:        of4(2, rolling),
			wantApplied: []int32{0},
			wantLogs:    []string{"Promoting rollout", "Successfully promoted rollout"},
		},
		{
			name:        "converged: the partition is blocked until the next rollout",
			opts:        of4(0, converged),
			wantApplied: []int32{blockedPartition},
			wantLogs:    []string{"Rollout promoted, partition blocked until the next rollout"},
		},
		{
			name: "converged and blocked already: nothing",
			opts: of4(blockedPartition, converged),
		},
		{
			name: "every pod updated and one not Ready: not converged, the partition stays 0",
			opts: of4(0, appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new", UpdatedReplicas: 4, ReadyReplicas: 3}),
			pods: []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), notReady(pod(3, "new"))},
		},
		{
			name:        "a pod not on the update revision: not converged",
			opts:        of4(blockedPartition, appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new", UpdatedReplicas: 3, ReadyReplicas: 4}),
			wantApplied: []int32{0},
			wantLogs:    []string{"Promoting rollout", "Successfully promoted rollout"},
		},
		{
			name:        "every pod updated before the current revision follows: not converged",
			opts:        of4(blockedPartition, appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable", UpdateRevision: "new", UpdatedReplicas: 4, ReadyReplicas: 4}),
			wantApplied: []int32{0},
			wantLogs:    []string{"Promoting rollout", "Successfully promoted rollout"},
		},
		{
			name:        "partition 0 already: the pods are synced to it",
			opts:        of4(0, rolling),
			pods:        []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), notReady(pod(3, "earlier"))},
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logStuckPod},
		},
		{
			name: "partition 0 already and every pod on the update revision: nothing to do",
			opts: of4(0, rolling),
			pods: []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), pod(3, "new")},
		},
		{
			name:           "a read error is returned",
			opts:           of4(2, rolling),
			statefulSetErr: errConnectionRefused,
			wantErr:        "failed to promote StatefulSet: failed to get StatefulSet: connection refused",
		},
		{
			name:        "an apply error holding a newer revision is returned",
			opts:        of4(2, newer),
			applyErr:    errConnectionRefused,
			wantApplied: []int32{blockedPartition},
			wantErr:     "failed to promote StatefulSet: connection refused",
		},
		{
			name:        "an apply error unblocking the pods is returned",
			opts:        of4(2, rolling),
			applyErr:    errConnectionRefused,
			wantApplied: []int32{0},
			wantLogs:    []string{"Promoting rollout"},
			wantErr:     "failed to promote StatefulSet: connection refused",
		},
		{
			name:        "an apply error blocking the converged StatefulSet is returned",
			opts:        of4(0, converged),
			applyErr:    errConnectionRefused,
			wantApplied: []int32{blockedPartition},
			wantErr:     "failed to promote StatefulSet: connection refused",
		},
		{
			// What the code does. The error of the sync is returned without the "failed to
			// promote StatefulSet" of PromoteFull's other errors.
			name:    "a pod read error while syncing is returned as it is",
			opts:    of4(0, rolling),
			podErr:  errConnectionRefused,
			wantErr: "failed to get pod sts-3: connection refused",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, api, hook := newLoggedPlugin(t, append([]client.Object{newSts(tt.opts...)}, tt.pods...)...)
			api.statefulSetErr, api.podErr, api.applyErr = tt.statefulSetErr, tt.podErr, tt.applyErr
			rp := rolloutPluginFor("default", ref)
			rp.Status.UpdatedRevision = "new"

			err := p.PromoteFull(context.Background(), rp)
			assertErr(t, err, tt.wantErr)
			assert.Equal(t, tt.wantApplied, api.partitions.applied)
			assertDeletes(t, api, tt.wantDeleted)
			assert.Equal(t, tt.wantLogs, infoMessages(hook))
		})
	}
}

// TestAbort: each call does one unit of the rollback and returns: block the partition, or delete
// the highest pod not on the current revision, or wait for one pod. It reports the rollback
// complete in its log once every pod is on the current revision and Ready; the controller tells
// completion from the status.
func TestAbort(t *testing.T) {
	aborting := appsv1.StatefulSetStatus{CurrentRevision: "stable", UpdateRevision: "new"}
	blocked := func(opts ...stsOption) []stsOption {
		return append([]stsOption{withReplicas(4), withPartition(blockedPartition), withStatus(aborting)}, opts...)
	}
	canary := []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), pod(3, "new")}
	tests := []struct {
		name           string
		opts           []stsOption
		pods           []client.Object
		statefulSetErr error
		podErr         error
		applyErr       error
		deleteErr      error
		wantApplied    []int32
		wantDeleted    []string
		wantLogs       []string
		wantErr        string
	}{
		{
			name:        "partition not blocked: it is blocked, and nothing else this call",
			opts:        blocked(withPartition(1)),
			pods:        canary,
			wantApplied: []int32{blockedPartition},
		},
		{
			name: "no current revision in the status: waits",
			opts: blocked(withStatus(appsv1.StatefulSetStatus{UpdateRevision: "new"})),
			pods: canary,
		},
		{
			name:        "the highest pod not on the current revision is deleted first",
			opts:        blocked(),
			pods:        canary,
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logAbortDelete},
		},
		{
			name: "a pod being deleted: waits for its replacement",
			opts: blocked(),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), terminating(pod(3, "new"))},
		},
		{
			name: "a pod not recreated yet: waits",
			opts: blocked(),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new")},
		},
		{
			name: "a recreated pod not Ready yet: waits",
			opts: blocked(),
			pods: []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "new"), notReady(pod(3, "stable"))},
		},
		{
			name:        "pods rolled back and Ready are passed over",
			opts:        blocked(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "new"), pod(2, "stable"), pod(3, "stable")},
			wantDeleted: []string{"sts-1"},
			wantLogs:    []string{logAbortDelete},
		},
		{
			name:        "a pod on an earlier canary revision is rolled back too",
			opts:        blocked(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "stable"), pod(3, "earlier")},
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logAbortDelete},
		},
		{
			name:        "a canary pod that is not Ready is deleted too",
			opts:        blocked(),
			pods:        []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "stable"), notReady(pod(3, "new"))},
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logAbortDelete},
		},
		{
			name:     "every pod on the current revision and Ready: the rollback is complete",
			opts:     blocked(),
			pods:     []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "stable"), pod(3, "stable")},
			wantLogs: []string{logAbortComplete},
		},
		{
			name:        "pod names start at the ordinal start",
			opts:        blocked(withOrdinalStart(10)),
			pods:        []client.Object{pod(10, "stable"), pod(11, "stable"), pod(12, "stable"), pod(13, "new")},
			wantDeleted: []string{"sts-13"},
			wantLogs:    []string{logAbortDelete},
		},
		{
			name:           "a read error is returned",
			opts:           blocked(),
			pods:           canary,
			statefulSetErr: errConnectionRefused,
			wantErr:        "failed to get StatefulSet: connection refused",
		},
		{
			name:        "an apply error is returned",
			opts:        blocked(withPartition(1)),
			pods:        canary,
			applyErr:    errConnectionRefused,
			wantApplied: []int32{blockedPartition},
			wantErr:     "failed to update StatefulSet during abort: connection refused",
		},
		{
			name:    "a pod read error is returned",
			opts:    blocked(),
			pods:    canary,
			podErr:  errConnectionRefused,
			wantErr: "abort: failed to get pod sts-3: connection refused",
		},
		{
			name:        "a delete error is returned",
			opts:        blocked(),
			pods:        canary,
			deleteErr:   errConnectionRefused,
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logAbortDelete},
			wantErr:     "failed to delete pod sts-3: connection refused",
		},
		{
			name:        "a pod that is gone already is not an error",
			opts:        blocked(),
			pods:        canary,
			deleteErr:   apierrors.NewNotFound(corev1.Resource("pods"), "sts-3"),
			wantDeleted: []string{"sts-3"},
			wantLogs:    []string{logAbortDelete},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, api, hook := newLoggedPlugin(t, append([]client.Object{newSts(tt.opts...)}, tt.pods...)...)
			api.statefulSetErr, api.podErr, api.applyErr, api.deleteErr = tt.statefulSetErr, tt.podErr, tt.applyErr, tt.deleteErr

			err := p.Abort(context.Background(), testRP)
			assertErr(t, err, tt.wantErr)
			assert.Equal(t, tt.wantApplied, api.partitions.applied)
			assertDeletes(t, api, tt.wantDeleted)
			assert.Equal(t, tt.wantLogs, infoMessages(hook))
		})
	}
}

// TestPartitionOverrideWarning: when SetWeight finds a partition other than the one it applied
// last (PartitionAnnotation, written in the same apply), it warns, naming the other field managers
// that own the partition in the StatefulSet's managedFields, and applies its partition again. On a
// cluster, with the managedFields the API server writes: TestRolloutPluginStatefulSetPartitionOverridden.
func TestPartitionOverrideWarning(t *testing.T) {
	const (
		partitionFields  = `{"f:spec":{"f:updateStrategy":{"f:rollingUpdate":{"f:partition":{}}}}}`
		annotationFields = `{"f:metadata":{"f:annotations":{"f:rolloutplugin.argoproj.io/partition":{}}}}`
		replicasFields   = `{"f:spec":{"f:replicas":{}}}`
		typeFields       = `{"f:spec":{"f:updateStrategy":{"f:type":{}}}}`
		warning          = "Partition was changed by another field manager during the rollout, restoring it"
		restore          = `{"apiVersion":"apps/v1","kind":"StatefulSet","metadata":{"name":"sts","namespace":"default",` +
			`"annotations":{"rolloutplugin.argoproj.io/partition":"2"}},"spec":{"updateStrategy":{"rollingUpdate":{"partition":2}}}}`
	)
	entry := func(manager, fields string) metav1.ManagedFieldsEntry {
		e := metav1.ManagedFieldsEntry{Manager: manager, Operation: metav1.ManagedFieldsOperationApply}
		if fields != "" {
			e.FieldsV1 = &metav1.FieldsV1{Raw: []byte(fields)}
		}
		return e
	}
	// overridden finds partition 1 where the plugin applied 2, the partition SetWeight(50) wants for
	// 4 replicas.
	overridden := []stsOption{withReplicas(4), withPartition(1), withPartitionAnnotation("2")}
	warned := func(managers []string) log.Fields {
		return log.Fields{"name": "sts", "namespace": "default", "appliedPartition": int32(2), "partition": int32(1), "managers": managers}
	}
	tests := []struct {
		name          string
		opts          []stsOption
		managedFields []metav1.ManagedFieldsEntry
		liveErr       error
		// wantWarning is the fields of the one warning; nil for none.
		wantWarning log.Fields
		wantApplied []int32
	}{
		{
			name:        "the partition the plugin applied last is not reported",
			opts:        []stsOption{withReplicas(4), withPartition(3), withPartitionAnnotation("3")},
			wantApplied: []int32{2},
		},
		{
			name:        "no annotation: nothing to compare with",
			opts:        []stsOption{withReplicas(4)},
			wantApplied: []int32{2},
		},
		{
			name:        "an annotation that is not a number is ignored",
			opts:        []stsOption{withReplicas(4), withPartition(3), withPartitionAnnotation("three")},
			wantApplied: []int32{2},
		},
		{
			name: "another manager's partition is reported with that manager, and restored",
			opts: overridden,
			managedFields: []metav1.ManagedFieldsEntry{
				entry(FieldManager, annotationFields), entry("argocd-controller", partitionFields), entry("kubectl", replicasFields),
			},
			wantWarning: warned([]string{"argocd-controller"}),
			wantApplied: []int32{2},
		},
		{
			name: "every other manager that owns the partition is named, in order, and the plugin not",
			opts: overridden,
			managedFields: []metav1.ManagedFieldsEntry{
				entry("argocd-controller", partitionFields), entry(FieldManager, partitionFields), entry("helm", partitionFields),
			},
			wantWarning: warned([]string{"argocd-controller", "helm"}),
			wantApplied: []int32{2},
		},
		{
			name:          "an entry without fields names no manager",
			opts:          overridden,
			managedFields: []metav1.ManagedFieldsEntry{entry("argocd-controller", "")},
			wantWarning:   warned(nil),
			wantApplied:   []int32{2},
		},
		{
			name:          "an entry whose fields are not JSON names no manager",
			opts:          overridden,
			managedFields: []metav1.ManagedFieldsEntry{entry("argocd-controller", "{")},
			wantWarning:   warned(nil),
			wantApplied:   []int32{2},
		},
		{
			name:          "an entry with other fields of the update strategy names no manager",
			opts:          overridden,
			managedFields: []metav1.ManagedFieldsEntry{entry("argocd-controller", typeFields)},
			wantWarning:   warned(nil),
			wantApplied:   []int32{2},
		},
		{
			name:        "the live StatefulSet cannot be read: reported without managers",
			opts:        overridden,
			liveErr:     errConnectionRefused,
			wantWarning: log.Fields{"name": "sts", "namespace": "default", "appliedPartition": int32(2), "partition": int32(1)},
			wantApplied: []int32{2},
		},
		{
			// What the code does. Another manager's partition is noticed only on the way to
			// applying the plugin's own: one that is what the weight wants is not reported.
			name: "another manager set the partition the weight wants: not reported",
			opts: []stsOption{withReplicas(4), withPartition(2), withPartitionAnnotation("3")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sts := newSts(tt.opts...)
			p, api, hook := newLoggedPlugin(t, sts)
			live := sts.DeepCopy()
			live.ManagedFields = tt.managedFields
			api.liveStatefulSets[stsKey] = live
			api.liveErr = tt.liveErr

			require.NoError(t, p.SetWeight(context.Background(), testRP, 50))
			var warnings []*log.Entry
			for _, e := range hook.AllEntries() {
				if e.Level == log.WarnLevel {
					warnings = append(warnings, e)
				}
			}
			if tt.wantWarning == nil {
				assert.Empty(t, warnings)
			} else if assert.Len(t, warnings, 1) {
				assert.Equal(t, warning, warnings[0].Message)
				assert.Equal(t, tt.wantWarning, warnings[0].Data)
			}
			assert.Equal(t, tt.wantApplied, api.partitions.applied)
			// The partition goes with the annotation that records it, in one apply that takes
			// the partition from the manager that changed it.
			for _, a := range api.applies {
				assert.JSONEq(t, restore, a.object)
				assert.True(t, a.force, "the plugin's apply must take the partition from the other manager")
			}
		})
	}
}

// TestRestart: Restart blocks the partition (TestRestart_BlocksPartition) unless it is blocked
// already, and says so in the log either way.
func TestRestart(t *testing.T) {
	tests := []struct {
		name           string
		partition      int32
		statefulSetErr error
		applyErr       error
		wantApplied    []int32
		wantLogs       []string
		wantErr        string
	}{
		{
			name:      "blocked already: nothing is applied",
			partition: blockedPartition,
			wantLogs:  []string{"Restarting StatefulSet for restart", "Successfully restarted StatefulSet"},
		},
		{
			name:           "a read error is returned",
			partition:      1,
			statefulSetErr: errConnectionRefused,
			wantErr:        "failed to get StatefulSet: connection refused",
		},
		{
			name:        "an apply error is returned",
			partition:   1,
			applyErr:    errConnectionRefused,
			wantApplied: []int32{blockedPartition},
			wantLogs:    []string{"Restarting StatefulSet for restart"},
			wantErr:     "failed to restart StatefulSet: connection refused",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, api, hook := newLoggedPlugin(t, newSts(withReplicas(3), withPartition(tt.partition)))
			api.statefulSetErr, api.applyErr = tt.statefulSetErr, tt.applyErr

			err := p.Restart(context.Background(), testRP)
			assertErr(t, err, tt.wantErr)
			assert.Equal(t, tt.wantApplied, api.partitions.applied)
			assert.Equal(t, tt.wantLogs, infoMessages(hook))
		})
	}
}

// TestErrorsAreReturned: the error a caller gets when a read or a write of SetWeight, VerifyWeight
// or GetResourceStatus fails, or the StatefulSet is not there. PromoteFull's, Abort's, Restart's
// and DeletionCleanup's are in their own tables.
func TestErrorsAreReturned(t *testing.T) {
	rolling := appsv1.StatefulSetStatus{CurrentRevision: "stable", UpdateRevision: "new"}
	setWeight := func(t *testing.T, p *Plugin) error { return p.SetWeight(context.Background(), testRP, 50) }
	verifyWeight := func(weight int32) func(t *testing.T, p *Plugin) error {
		return func(t *testing.T, p *Plugin) error {
			verified, err := p.VerifyWeight(context.Background(), testRP, weight)
			assert.False(t, verified)
			return err
		}
	}
	getResourceStatus := func(t *testing.T, p *Plugin) error {
		status, err := p.GetResourceStatus(context.Background(), testRP)
		assert.Nil(t, status)
		return err
	}
	tests := []struct {
		name           string
		sts            *appsv1.StatefulSet
		statefulSetErr error
		podErr         error
		applyErr       error
		call           func(t *testing.T, p *Plugin) error
		wantErr        string
	}{
		{
			name:           "SetWeight: the StatefulSet cannot be read",
			sts:            newSts(withReplicas(4)),
			statefulSetErr: errConnectionRefused,
			call:           setWeight,
			wantErr:        "failed to get StatefulSet: connection refused",
		},
		{
			name:     "SetWeight: the partition cannot be applied",
			sts:      newSts(withReplicas(4)),
			applyErr: errConnectionRefused,
			call:     setWeight,
			wantErr:  "failed to update StatefulSet partition: connection refused",
		},
		{
			name:           "VerifyWeight: the StatefulSet cannot be read",
			sts:            newSts(withReplicas(4), withPartition(2), withStatus(rolling)),
			statefulSetErr: errConnectionRefused,
			call:           verifyWeight(50),
			wantErr:        "failed to get StatefulSet: connection refused",
		},
		{
			name:    "VerifyWeight: a pod below the partition cannot be read",
			sts:     newSts(withReplicas(4), withPartition(2), withStatus(rolling)),
			podErr:  errConnectionRefused,
			call:    verifyWeight(50),
			wantErr: "failed to get pod sts-1: connection refused",
		},
		{
			// At partition 0 no pod is below the partition: the first pod read is of the pods
			// counted as updated.
			name:    "VerifyWeight: a pod at or above the partition cannot be read",
			sts:     newSts(withReplicas(4), withPartition(0), withStatus(rolling)),
			podErr:  errConnectionRefused,
			call:    verifyWeight(100),
			wantErr: "failed to get pod sts-0: connection refused",
		},
		{
			name:           "GetResourceStatus: the StatefulSet cannot be read",
			sts:            newSts(withReplicas(4)),
			statefulSetErr: errConnectionRefused,
			call:           getResourceStatus,
			wantErr:        "failed to get StatefulSet: connection refused",
		},
		{
			name:    "GetResourceStatus: the StatefulSet is not there",
			call:    getResourceStatus,
			wantErr: `failed to get StatefulSet: statefulsets.apps "sts" not found`,
		},
		{
			name:    "GetResourceStatus: a StatefulSet with updateStrategy OnDelete is refused",
			sts:     newSts(withReplicas(4), withUpdateStrategyType(appsv1.OnDeleteStatefulSetStrategyType)),
			call:    getResourceStatus,
			wantErr: "StatefulSet default/sts uses updateStrategy OnDelete, which RolloutPlugin's statefulset plugin does not support (requires RollingUpdate)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var objs []client.Object
			if tt.sts != nil {
				objs = append(objs, tt.sts)
			}
			p, api, _ := newPlugin(t, objs...)
			api.statefulSetErr, api.podErr, api.applyErr = tt.statefulSetErr, tt.podErr, tt.applyErr

			assert.EqualError(t, tt.call(t, p), tt.wantErr)
		})
	}
}

// TestOnlyGetResourceStatusRefusesOnDelete pins where the plugin looks at the update strategy.
// What the code does. Only GetResourceStatus refuses a StatefulSet with updateStrategy OnDelete;
// SetWeight sends it a partition, which the API server refuses for OnDelete. The controller calls
// GetResourceStatus before SetWeight on every pass (rolloutplugin/controller.go), so the
// RolloutPlugin reports the plugin's message and SetWeight is not reached.
func TestOnlyGetResourceStatusRefusesOnDelete(t *testing.T) {
	p, _, rec := newPlugin(t, newSts(withReplicas(4), withUpdateStrategyType(appsv1.OnDeleteStatefulSetStrategyType)))
	_, err := p.GetResourceStatus(context.Background(), testRP)
	require.Error(t, err)

	require.NoError(t, p.SetWeight(context.Background(), testRP, 50))
	assert.Equal(t, []int32{2}, rec.applied)
}

// TestGetResourceStatusReportsTheStatefulSet asserts the whole status GetResourceStatus reports
// (TestGetResourceStatus asserts four of its fields, and only some per row).
func TestGetResourceStatusReportsTheStatefulSet(t *testing.T) {
	tests := []struct {
		name string
		sts  *appsv1.StatefulSet
		want rolloutplugin.ResourceStatus
	}{
		{
			name: "mid-rollout",
			sts: newSts(withReplicas(4), withPartition(2), withGeneration(3), withStatus(appsv1.StatefulSetStatus{
				ObservedGeneration: 3, Replicas: 4, ReadyReplicas: 4, AvailableReplicas: 3, CurrentReplicas: 2, UpdatedReplicas: 2,
				CurrentRevision: "stable", UpdateRevision: "new",
			})),
			want: rolloutplugin.ResourceStatus{
				DesiredReplicas: 4, UpdatedReplicas: 2, ReadyReplicas: 4, AvailableReplicas: 3,
				StableRevision: "stable", UpdatedRevision: "new", Ready: true, ObservedResourceVersion: "7",
			},
		},
		{
			name: "converged",
			sts: newSts(withReplicas(4), withPartition(blockedPartition), withGeneration(3), withStatus(appsv1.StatefulSetStatus{
				ObservedGeneration: 3, Replicas: 4, ReadyReplicas: 4, AvailableReplicas: 4, CurrentReplicas: 4, UpdatedReplicas: 4,
				CurrentRevision: "new", UpdateRevision: "new",
			})),
			want: rolloutplugin.ResourceStatus{
				DesiredReplicas: 4, UpdatedReplicas: 4, ReadyReplicas: 4, AvailableReplicas: 4,
				StableRevision: "new", UpdatedRevision: "new", Ready: true, ObservedResourceVersion: "7",
			},
		},
		{
			name: "scaled up, the new pod not there yet",
			sts: newSts(withReplicas(4), withPartition(2), withGeneration(3), withStatus(appsv1.StatefulSetStatus{
				ObservedGeneration: 3, Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 2, CurrentReplicas: 1, UpdatedReplicas: 2,
				CurrentRevision: "stable", UpdateRevision: "new",
			})),
			want: rolloutplugin.ResourceStatus{
				DesiredReplicas: 4, UpdatedReplicas: 2, ReadyReplicas: 3, AvailableReplicas: 2,
				StableRevision: "stable", UpdatedRevision: "new", Ready: false, ObservedResourceVersion: "7",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.sts.ResourceVersion = "7"
			p, _, _ := newPlugin(t, tt.sts)
			status, err := p.GetResourceStatus(context.Background(), testRP)
			require.NoError(t, err)
			assert.Equal(t, tt.want, *status)
		})
	}
}

// TestDeletionCleanupRecordsItsWrite: like the partition applies, the release is remembered, so the
// plugin does not report a StatefulSet from before it as Ready.
func TestDeletionCleanupRecordsItsWrite(t *testing.T) {
	sts := newSts(withReplicas(1), withGeneration(1), withStatus(appsv1.StatefulSetStatus{
		ObservedGeneration: 1, ReadyReplicas: 1, CurrentRevision: "stable", UpdateRevision: "stable",
	}))
	sts.UID, sts.ResourceVersion = "sts-uid", "1"
	p, api, _ := newPlugin(t, sts)
	live := sts.DeepCopy()
	live.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: FieldManager, Operation: metav1.ManagedFieldsOperationApply}}
	api.liveStatefulSets[stsKey] = live
	api.appliedUID, api.appliedResourceVersion = sts.UID, "2"

	require.NoError(t, p.DeletionCleanup(context.Background(), rolloutPluginFor("default", v1alpha1.WorkloadRef{APIVersion: "apps/v1", Kind: "StatefulSet", Name: "sts"})))
	status, err := p.GetResourceStatus(context.Background(), testRP)
	require.NoError(t, err)
	assert.False(t, status.Ready, "the cache has not seen the release yet")
}

// TestVerifyWeightWithOneThingMissing: each row is a StatefulSet at 50% that VerifyWeight takes as
// verified, with one thing changed. (In TestVerifyWeight, "partition not yet applied" and "status
// not yet observed latest generation" have no pod below the partition, which is reason enough for
// the weight not to be verified.)
func TestVerifyWeightWithOneThingMissing(t *testing.T) {
	rolling := appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable", UpdateRevision: "new"}
	at50 := func(opts ...stsOption) []stsOption {
		return append([]stsOption{withReplicas(4), withPartition(2), withGeneration(1), withStatus(rolling)}, opts...)
	}
	verifiedPods := []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new"), pod(3, "new")}
	tests := []struct {
		name     string
		opts     []stsOption
		pods     []client.Object
		weight   int32
		verified bool
	}{
		{
			name:     "nothing missing: verified",
			opts:     at50(),
			pods:     verifiedPods,
			weight:   50,
			verified: true,
		},
		{
			name:   "the partition is below the weight's",
			opts:   at50(withPartition(1)),
			pods:   verifiedPods,
			weight: 50,
		},
		{
			name:   "the partition is above the weight's",
			opts:   at50(withPartition(3)),
			pods:   verifiedPods,
			weight: 50,
		},
		{
			name:   "the StatefulSet controller has not observed the latest generation",
			opts:   at50(withGeneration(2)),
			pods:   verifiedPods,
			weight: 50,
		},
		{
			name:   "a pod below the partition is missing",
			opts:   at50(),
			pods:   []client.Object{pod(1, "stable"), pod(2, "new"), pod(3, "new")},
			weight: 50,
		},
		{
			name:   "a pod below the partition is terminating",
			opts:   at50(),
			pods:   []client.Object{pod(0, "stable"), terminating(pod(1, "stable")), pod(2, "new"), pod(3, "new")},
			weight: 50,
		},
		{
			name:   "a canary pod is missing",
			opts:   at50(),
			pods:   []client.Object{pod(0, "stable"), pod(1, "stable"), pod(2, "new")},
			weight: 50,
		},
		{
			name:   "no update revision in the status",
			opts:   at50(withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "stable"})),
			pods:   verifiedPods,
			weight: 50,
		},
		{
			// No rollout in the status: there is nothing to roll back below the partition, so a
			// pod there is not waited for.
			name:     "no rollout in the status: a pod below the partition that is missing is not waited for",
			opts:     at50(withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new"})),
			pods:     []client.Object{pod(0, "new"), pod(2, "new"), pod(3, "new")},
			weight:   50,
			verified: true,
		},
		{
			// No rollout in the status, so no pod is below the partition on another revision;
			// still only the pods from the partition up count for the weight.
			name:   "a Ready pod below the partition does not count for a canary pod that is not Ready",
			opts:   at50(withPartition(3), withStatus(appsv1.StatefulSetStatus{ObservedGeneration: 1, CurrentRevision: "new", UpdateRevision: "new"})),
			pods:   []client.Object{pod(0, "new"), pod(1, "new"), pod(2, "new"), notReady(pod(3, "new"))},
			weight: 25,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, api, _ := newPlugin(t, append([]client.Object{newSts(tt.opts...)}, tt.pods...)...)
			verified, err := p.VerifyWeight(context.Background(), testRP, tt.weight)
			require.NoError(t, err)
			assert.Equal(t, tt.verified, verified)
			assert.Empty(t, api.applies)
			assert.Empty(t, api.deletes)
		})
	}
}
