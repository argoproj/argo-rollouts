package rollout

// Tests of which pods a restart of a Rollout evicts, by calling the
// function that decides with plain values. None of them needs a clientset,
// a controller or a cluster. That the pods are evicted, and what a
// PodDisruptionBudget does to that, is tested in test/e2e.

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

// TestPlanPodRestart: which pods one pass of a restart may evict. Every row
// has a canary Rollout whose spec.restartAt is now, with one ReplicaSet;
// its pods are described by a letter each:
//
//	o  older than restartAt, available
//	u  older than restartAt, not available
//	d  older than restartAt, being deleted
//	n  created at or after restartAt, available
//	y  created at or after restartAt, not available yet
func TestPlanPodRestart(t *testing.T) {
	now := freezeTime(t)
	tests := []struct {
		name           string
		replicas       int32
		maxUnavailable string
		maxSurge       int
		pods           string
		// needsRestart is how many pods are older than restartAt; evict is
		// how many of them go in this pass.
		needsRestart, evict int
		// candidates are the pods that could be evicted, by their index in
		// pods.
		candidates []int
	}{
		{name: "nothing to restart", replicas: 3, maxUnavailable: "1", pods: "nnn"},
		{name: "no pods at all", replicas: 3, maxUnavailable: "1", pods: ""},
		{name: "one at a time", replicas: 3, maxUnavailable: "1", pods: "ooo", needsRestart: 3, evict: 1, candidates: []int{0, 1, 2}},
		{name: "two at a time", replicas: 4, maxUnavailable: "2", pods: "oooo", needsRestart: 4, evict: 2, candidates: []int{0, 1, 2, 3}},
		{name: "three of four, as a percentage", replicas: 4, maxUnavailable: "75%", pods: "oooo", needsRestart: 4, evict: 3, candidates: []int{0, 1, 2, 3}},
		{name: "all at once", replicas: 3, maxUnavailable: "100%", pods: "ooo", needsRestart: 3, evict: 3, candidates: []int{0, 1, 2}},
		{
			// A restart has to be possible: maxUnavailable 0 counts as 1.
			// (With maxSurge 0 as well, the two are not both taken at their
			// word anyway.)
			name: "maxUnavailable 0 still restarts one", replicas: 3, maxUnavailable: "0", maxSurge: 1, pods: "ooo", needsRestart: 3, evict: 1, candidates: []int{0, 1, 2},
		},
		{
			// A pod that is unavailable already uses up the allowance.
			name: "one is unavailable already", replicas: 3, maxUnavailable: "1", pods: "uoo", needsRestart: 3, evict: 0, candidates: []int{0, 1, 2},
		},
		{name: "one of two allowed is unavailable already", replicas: 4, maxUnavailable: "2", pods: "uooo", needsRestart: 4, evict: 1, candidates: []int{0, 1, 2, 3}},
		{
			name: "one is being deleted, its successor is not there yet", replicas: 3, maxUnavailable: "1", pods: "doo", needsRestart: 3, evict: 0, candidates: []int{1, 2},
		},
		{
			name: "one is being deleted, its successor is not available yet", replicas: 3, maxUnavailable: "1", pods: "dooy", needsRestart: 3, evict: 0, candidates: []int{1, 2},
		},
		{name: "one is restarted, the next may go", replicas: 3, maxUnavailable: "1", pods: "noo", needsRestart: 2, evict: 1, candidates: []int{1, 2}},
		{name: "the last one", replicas: 3, maxUnavailable: "1", pods: "nno", needsRestart: 1, evict: 1, candidates: []int{2}},
		{name: "fewer left than may go", replicas: 4, maxUnavailable: "75%", pods: "nnno", needsRestart: 1, evict: 1, candidates: []int{3}},
		{
			// With more pods than spec.replicas, as at a canary weight that
			// does not divide evenly, the surplus is not an allowance.
			name: "more pods than replicas", replicas: 3, maxUnavailable: "1", pods: "oooo", needsRestart: 4, evict: 1, candidates: []int{0, 1, 2, 3},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro := newCanaryRollout("foo", int(test.replicas), nil, nil, nil, intstr.FromInt(test.maxSurge), intstr.Parse(test.maxUnavailable))
			ro.Spec.RestartAt = &now
			rs := newReplicaSetWithStatus(ro, len(test.pods), len(test.pods))
			var pods []*corev1.Pod
			for i, kind := range test.pods {
				pod := &corev1.Pod{}
				pod.Name = fmt.Sprintf("pod-%d", i)
				pod.CreationTimestamp = metav1.NewTime(now.Add(-time.Hour))
				available := true
				switch kind {
				case 'o':
				case 'u':
					available = false
				case 'd':
					pod.DeletionTimestamp = &now
				case 'n':
					pod.CreationTimestamp = now
				case 'y':
					pod.CreationTimestamp, available = now, false
				default:
					t.Fatalf("no such kind of pod: %c", kind)
				}
				if available {
					pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
				}
				pods = append(pods, pod)
			}
			plan := planPodRestart(ro, []*appsv1.ReplicaSet{rs}, pods)
			assert.Equal(t, test.needsRestart, plan.needsRestart, "pods older than restartAt")
			var candidates []int
			for _, candidate := range plan.candidates {
				for i, pod := range pods {
					if pod == candidate {
						candidates = append(candidates, i)
					}
				}
			}
			assert.Equal(t, test.candidates, candidates, "pods that could be evicted")
			// As many candidates go as the allowance has room for.
			evict := int(plan.canRestart)
			if evict < 0 {
				evict = 0
			}
			if evict > len(plan.candidates) {
				evict = len(plan.candidates)
			}
			assert.Equal(t, test.evict, evict, "pods that are evicted in this pass (%s)", plan.reasoning)
		})
	}
}

// TestPodsOfReplicaSets: of the pods that the selector of a Rollout
// matches, the ones that belong to it are those that one of its ReplicaSets
// owns.
func TestPodsOfReplicaSets(t *testing.T) {
	owner := func(uid string) metav1.OwnerReference {
		return metav1.OwnerReference{Kind: "ReplicaSet", UID: "uid-" + types.UID(uid), Controller: ptr.To(true)}
	}
	replicaSet := func(uid string) *appsv1.ReplicaSet {
		rs := &appsv1.ReplicaSet{}
		rs.UID = "uid-" + types.UID(uid)
		return rs
	}
	pod := func(name string, owners ...metav1.OwnerReference) corev1.Pod {
		p := corev1.Pod{}
		p.Name = name
		p.OwnerReferences = owners
		return p
	}
	pods := []corev1.Pod{
		pod("of-the-stable", owner("stable")),
		pod("of-nobody"),
		pod("of-another-replicaset", owner("someone-elses")),
		pod("of-the-new", owner("new")),
		pod("of-the-new-too", metav1.OwnerReference{Kind: "Something", UID: "other"}, owner("new")),
	}
	var names []string
	for _, p := range podsOfReplicaSets(pods, []*appsv1.ReplicaSet{replicaSet("stable"), replicaSet("new")}) {
		names = append(names, p.Name)
	}
	assert.Equal(t, []string{"of-the-stable", "of-the-new", "of-the-new-too"}, names)
	assert.Empty(t, podsOfReplicaSets(pods, nil))
	assert.Empty(t, podsOfReplicaSets(nil, []*appsv1.ReplicaSet{replicaSet("stable")}))
}
