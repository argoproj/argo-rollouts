package replicaset

// Tests of the pods a ReplicaSet controls, called with plain values. The
// LIST of pods with the ReplicaSet's selector that GetPodsOwnedByReplicaSet
// sends first is shown on a cluster: the e2e fixtures find the pods of a
// revision with it (MarkPodsReady in TestCanaryWithPausedRollout).

import (
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

// TestPodsAReplicaSetControls: of the pods the LIST found, those whose
// controller reference names the ReplicaSet's UID, in the order of the list,
// as copies; nil when there is none.
func TestPodsAReplicaSetControls(t *testing.T) {
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "guestbook", Namespace: corev1.NamespaceDefault, UID: "11-22-33-44"}}
	rsGVK := appsv1.SchemeGroupVersion.WithKind("ReplicaSet")
	pod := func(name string, owners ...metav1.OwnerReference) corev1.Pod {
		return corev1.Pod{ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			Namespace:       corev1.NamespaceDefault,
			Labels:          map[string]string{"rollouts-pod-template-hash": "abc123"},
			OwnerReferences: owners,
		}}
	}
	controller := *metav1.NewControllerRef(rs, rsGVK)
	notController := controller
	notController.Controller = ptr.To(false)
	noControllerField := controller
	noControllerField.Controller = nil
	anotherOfTheSameName := controller
	anotherOfTheSameName.UID = types.UID("55-66-77-88")
	sameUIDOtherName := controller
	sameUIDOtherName.Name = "renamed"
	otherOwner := metav1.OwnerReference{APIVersion: "v1", Kind: "ConfigMap", Name: "other", UID: "99"}

	tests := []struct {
		name string
		pods []corev1.Pod
		want []*corev1.Pod
	}{
		{name: "no pods: nil"},
		{
			// TestGetPodsOwnedByReplicaSet had these two pods.
			name: "of a pod the ReplicaSet controls and one with the same labels and no owner, the first",
			pods: []corev1.Pod{pod("guestbook-abc123", controller), pod("guestbook-xyz789")},
			want: []*corev1.Pod{ptr.To(pod("guestbook-abc123", controller))},
		},
		{
			name: "a pod with the same labels and no owner: nil",
			pods: []corev1.Pod{pod("guestbook-xyz789")},
		},
		{
			name: "a pod the ReplicaSet owns and does not control (controller: false): nil",
			pods: []corev1.Pod{pod("owned", notController)},
		},
		{
			name: "a pod the ReplicaSet owns without saying whether it controls it: nil",
			pods: []corev1.Pod{pod("owned", noControllerField)},
		},
		{
			name: "a pod controlled by an earlier ReplicaSet of the same name, with another UID: nil",
			pods: []corev1.Pod{pod("earlier", anotherOfTheSameName)},
		},
		{
			name: "the UID decides: a controller reference with the ReplicaSet's UID under another name is the ReplicaSet",
			pods: []corev1.Pod{pod("renamed", sameUIDOtherName)},
			want: []*corev1.Pod{ptr.To(pod("renamed", sameUIDOtherName))},
		},
		{
			name: "a pod with another owner first and the ReplicaSet as its controller after it",
			pods: []corev1.Pod{pod("two-owners", otherOwner, controller)},
			want: []*corev1.Pod{ptr.To(pod("two-owners", otherOwner, controller))},
		},
		{
			name: "several pods it controls, among others, in the order of the list",
			pods: []corev1.Pod{pod("c", controller), pod("x"), pod("a", controller), pod("y", notController), pod("b", controller)},
			want: []*corev1.Pod{ptr.To(pod("c", controller)), ptr.To(pod("a", controller)), ptr.To(pod("b", controller))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := podsControlledBy(tt.pods, rs)
			assert.Equal(t, tt.want, got)
			for i := range got {
				for j := range tt.pods {
					assert.NotSame(t, &tt.pods[j], got[i], "a pod of the result is the one in the list, not a copy")
				}
			}
		})
	}
}
