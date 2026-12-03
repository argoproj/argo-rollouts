//go:build e2e
// +build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rolloutplugin/plugins/statefulset"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// Scenarios of the built-in StatefulSet plugin of RolloutPlugin that look at what the controller
// wrote to the API server (ControllerWrites), logged (ControllerLog) or could not write
// (FailControllerCalls), so they need the controller inside the test binary. What the plugin
// decides from a StatefulSet and its pods is tested with values in
// rolloutplugin/plugins/statefulset; these are about what the API server and the StatefulSet
// controller make of it.

// rpAcceptedWrites returns the writes of the controller to the StatefulSet named sts and to its
// pods that the API server accepted, in order, as "<verb> <resource>/<name>".
func rpAcceptedWrites(writes []fixtures.APICall, sts string) []string {
	var accepted []string
	for _, w := range writes {
		if w.Status < 200 || w.Status > 299 || w.Subresource != "" {
			continue
		}
		if (w.Resource == "statefulsets" && w.Name == sts) || (w.Resource == "pods" && strings.HasPrefix(w.Name, sts+"-")) {
			accepted = append(accepted, w.Verb+" "+w.Resource+"/"+w.Name)
		}
	}
	return accepted
}

// rpLogHas reports whether a line of the controller's log has every part. A line ends in
// " key=value" fields, sorted by key; a part " key=value " matches the last one too.
func rpLogHas(lines []string, parts ...string) bool {
	for _, line := range lines {
		matches := true
		for _, part := range parts {
			if !strings.Contains(line+" ", part) {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

// rpPartitionOwners returns the field managers that own the StatefulSet's partition, in the order
// of its managedFields.
func rpPartitionOwners(t *testing.T, sts *appsv1.StatefulSet) []string {
	t.Helper()
	var owners []string
	for _, e := range sts.ManagedFields {
		if e.FieldsV1 == nil {
			continue
		}
		var fields map[string]any
		require.NoError(t, json.Unmarshal(e.FieldsV1.Raw, &fields))
		owns := true
		for _, key := range []string{"f:spec", "f:updateStrategy", "f:rollingUpdate", "f:partition"} {
			next, ok := fields[key].(map[string]any)
			if !ok {
				owns = false
				break
			}
			fields = next
		}
		if owns {
			owners = append(owners, e.Manager)
		}
	}
	return owners
}

// TestRolloutPluginStatefulSetPartitionOverridden: mid-rollout, another field manager (Argo CD,
// say) server-side applies the StatefulSet's partition with force. The plugin warns, naming that
// manager, the partition it had applied and the one it found, and applies its own partition again,
// which takes the field back from that manager. Then it rolls back the pod that the StatefulSet
// controller moved to the update revision in between. Its own change of partition from one step to
// the next is not reported. The plugin's apply is made to fail until that pod has moved, so that
// there is a pod to roll back; meanwhile the RolloutPlugin says why it is stuck.
func TestRolloutPluginStatefulSetPartitionOverridden(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	const (
		otherManager = "argocd-controller"
		warning      = "Partition was changed by another field manager during the rollout, restoring it"
	)
	w := s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {}
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginCanaryStepIndex(3, 300*time.Second).
		WaitForStatefulSetPartition(2)
	name := w.GetStatefulSet().Name
	// The partition was 3 at step 1 and is 2 now: the plugin's own changes.
	for _, line := range s.ControllerLog() {
		require.NotContains(t, line, warning, "the plugin's own change of the partition was reported")
	}

	fault := s.FailControllerCalls(fixtures.Fault{Verb: "patch", Resource: "statefulsets", Name: name, Status: http.StatusInternalServerError})
	before := len(s.ControllerWrites())
	// The warning, with the manager and both partitions, and then the apply that fails: the
	// error SetWeight returns is in the controller's log. (The RolloutPlugin's status does not
	// show it: at a pause step its message is the pause's.)
	w.ForceApplyStatefulSetPartition(1, otherManager).
		WaitFor("the plugin to warn and to fail to apply its partition", func(w *fixtures.When) bool {
			logged := s.ControllerLog()
			return rpLogHas(logged, warning, " appliedPartition=2 ", " managers=["+otherManager+"] ", " name="+name+" ", " partition=1 ") &&
				rpLogHas(logged, "Failed to set weight", " error=failed to update StatefulSet partition: ")
		}).
		WaitFor("the StatefulSet controller to move pod 1 to the update revision", func(w *fixtures.When) bool {
			sts := w.GetStatefulSet()
			return sts.Status.UpdatedReplicas == 3 && sts.Status.ReadyReplicas == 4
		})
	require.Positive(t, fault.Hits(), "the plugin did not try to apply its partition again")
	fault.Remove()

	w.WaitForStatefulSetPartition(2).
		WaitFor("pod 1 back on the current revision", func(w *fixtures.When) bool {
			sts := w.GetStatefulSet()
			pod, err := s.KubeClient().CoreV1().Pods(s.Namespace()).Get(w.Context, name+"-1", metav1.GetOptions{})
			return err == nil && sts.Status.UpdatedReplicas == 2 && sts.Status.ReadyReplicas == 4 &&
				pod.Labels[appsv1.StatefulSetRevisionLabel] == sts.Status.CurrentRevision
		}).
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Phase == rov1.RolloutPluginPhasePaused && rp.Status.CurrentStepIndex != nil && *rp.Status.CurrentStepIndex == 3 &&
				rp.Status.StableRevision != rp.Status.UpdatedRevision
		}, "the RolloutPlugin paused at step 3 again, not promoted")

	sts := w.GetStatefulSet()
	assert.Equal(t, []string{statefulset.FieldManager}, rpPartitionOwners(t, sts), "the plugin's forced apply takes the partition from %s", otherManager)
	assert.Equal(t, "2", sts.Annotations[statefulset.PartitionAnnotation])
	accepted := rpAcceptedWrites(s.ControllerWrites()[before:], name)
	assert.Contains(t, accepted, "delete pods/"+name+"-1", "pod 1 must be rolled back")
	for _, pod := range []string{name + "-0", name + "-2", name + "-3"} {
		for _, write := range s.ControllerWrites()[before:] {
			assert.NotEqual(t, pod, write.Name, "only pod 1 was on the wrong revision: %s", write)
		}
	}

	w.PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginAbortRollsBackOnePodAtATime: an abort with three canary pods. The plugin blocks
// the partition first, so that a pod it deletes comes back on the current revision, and then
// deletes the canary pods one after the other, the highest first; the pod that was on the current
// revision all along is left alone. Every abort of rolloutplugin_test.go has one canary pod.
func TestRolloutPluginAbortRollsBackOnePodAtATime(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t)
	w := s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 75
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		// 75% of 4: pods 1, 2 and 3 on the update revision.
		WaitForStatefulSetPartition(1)
	name := w.GetStatefulSet().Name
	before := len(s.ControllerWrites())

	w.AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second)

	writes := s.ControllerWrites()[before:]
	accepted := rpAcceptedWrites(writes, name)
	// A pass that read the StatefulSet from before the first apply sends the same apply again;
	// that is why more than one is allowed. A delete repeated from a stale cache is refused (the
	// pod is gone, or it is another pod under the same name), so only accepted writes are looked at.
	applies := 0
	for applies < len(accepted) && accepted[applies] == "patch statefulsets/"+name {
		applies++
	}
	assert.Positive(t, applies, "the partition must be blocked before any pod is deleted: %v", accepted)
	assert.Equal(t, []string{"delete pods/" + name + "-3", "delete pods/" + name + "-2", "delete pods/" + name + "-1"}, accepted[applies:])
	for _, write := range writes {
		assert.NotEqual(t, name+"-0", write.Name, "pod 0 was on the current revision: %s", write)
	}

	rp := w.GetRolloutPlugin()
	assert.True(t, rp.Status.Aborted)
	assert.Equal(t, rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
	w.Then().ExpectStatefulSetPartition(rpBlockedPartition)
	sts := w.GetStatefulSet()
	pods, err := s.KubeClient().CoreV1().Pods(s.Namespace()).List(w.Context, metav1.ListOptions{LabelSelector: "app=" + name})
	require.NoError(t, err)
	require.Len(t, pods.Items, 4)
	for _, pod := range pods.Items {
		assert.Equal(t, sts.Status.CurrentRevision, pod.Labels[appsv1.StatefulSetRevisionLabel], "pod %s", pod.Name)
	}
}
