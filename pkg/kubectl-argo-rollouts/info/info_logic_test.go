package info

// What the info says about a pod, about a ReplicaSet and about the restart of
// a Rollout. The functions are called with objects; there is no client.
//
// The tests are here because of mistakes that were drawn at random for the
// code of the plugin and that no test noticed, before the migration of the
// plugin's tests or after it (test/migration-reports/kubectl-plugin/seeded-bugs.md).

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// The word in the STATUS column of a pod, how many of its containers are
// ready, and its restarts.

func TestInfoOfAPod(t *testing.T) {
	running := corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}
	waiting := func(reason string) corev1.ContainerState {
		return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}}
	}
	terminated := func(exitCode, signal int32, reason string) corev1.ContainerState {
		return corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: exitCode, Signal: signal, Reason: reason}}
	}
	containers := func(names ...string) []corev1.Container {
		var cs []corev1.Container
		for _, name := range names {
			cs = append(cs, corev1.Container{Name: name})
		}
		return cs
	}
	sidecar := corev1.Container{Name: "proxy", RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways)}
	now := metav1.Now()

	for _, tc := range []struct {
		name string
		pod  corev1.Pod

		status   string
		icon     string
		ready    string
		restarts int32
	}{{
		name: "two containers that run and are ready: the restarts are those of both",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app", "helper")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, State: running, RestartCount: 3},
				{Name: "helper", Ready: true, State: running, RestartCount: 4},
			}},
		},
		status: "Running", icon: IconOK, ready: "2/2", restarts: 7,
	}, {
		name: "one of two containers is not ready",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app", "helper")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, State: running},
				{Name: "helper", State: running},
			}},
		},
		status: "Running", icon: IconOK, ready: "1/2",
	}, {
		// A sidecar is an init container that restarts always. It goes on running beside the
		// containers, so a pod that has one is not initializing once the sidecar is started and ready,
		// and the sidecar is not one of the containers that are counted.
		name: "a sidecar that is started and ready, and a container that runs",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: []corev1.Container{sidecar}, Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "proxy", Ready: true, Started: ptr.To(true), State: running, RestartCount: 5}},
				ContainerStatuses:     []corev1.ContainerStatus{{Name: "app", Ready: true, State: running, RestartCount: 1}},
			},
		},
		status: "Running", icon: IconOK, ready: "1/1", restarts: 1,
	}, {
		// The name of an init container is what makes it a sidecar or not: a container of the same
		// position that is no init container says nothing about it.
		name: "an init container that still runs, in a pod whose container restarts always",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{
				InitContainers: containers("setup"),
				Containers:     []corev1.Container{{Name: "setup", RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways)}},
			},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", Started: ptr.To(true), State: running, RestartCount: 2}},
				ContainerStatuses:     []corev1.ContainerStatus{{Name: "setup", State: waiting("PodInitializing"), RestartCount: 9}},
			},
		},
		status: "Init:0/1", icon: IconProgressing, ready: "0/1", restarts: 2,
	}, {
		name: "a sidecar that is not started yet",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: []corev1.Container{sidecar}, Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "proxy", Started: ptr.To(false), State: running}},
				ContainerStatuses:     []corev1.ContainerStatus{{Name: "app", State: waiting("PodInitializing")}},
			},
		},
		status: "Init:0/1", icon: IconProgressing, ready: "0/1",
	}, {
		name: "a sidecar that is ready, and an init container after it that still runs",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: []corev1.Container{sidecar, {Name: "setup"}}, Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{
					{Name: "proxy", Ready: true, Started: ptr.To(true), State: running, RestartCount: 1},
					{Name: "setup", State: running, RestartCount: 2},
				},
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: waiting("PodInitializing")}},
			},
		},
		status: "Init:1/2", icon: IconProgressing, ready: "0/1", restarts: 3,
	}, {
		// What the code does: a sidecar that is started and not ready ends the look at the init
		// containers, and the pod is described by its containers.
		name: "a sidecar that is started and not ready",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: []corev1.Container{sidecar}, Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "proxy", Started: ptr.To(true), State: running, RestartCount: 2}},
				ContainerStatuses:     []corev1.ContainerStatus{{Name: "app", State: waiting("PodInitializing")}},
			},
		},
		status: "PodInitializing", icon: " ", ready: "0/1",
	}, {
		name: "an init container that waits for the pod to be initialized",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("setup"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: waiting("PodInitializing")}},
			},
		},
		status: "Init:0/1", icon: IconProgressing, ready: "0/1",
	}, {
		name: "the second of two init containers still runs",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("first", "second"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{
					{Name: "first", State: terminated(0, 0, "Completed"), RestartCount: 1},
					{Name: "second", State: running, RestartCount: 2},
				},
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: waiting("PodInitializing")}},
			},
		},
		status: "Init:1/2", icon: IconProgressing, ready: "0/1", restarts: 3,
	}, {
		// While a pod is initializing, the restarts are those of its init containers and its
		// containers are not looked at.
		name: "an init container that ended with an exit code and no reason",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("setup"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: terminated(2, 0, ""), RestartCount: 4}},
				ContainerStatuses:     []corev1.ContainerStatus{{Name: "app", State: waiting("PodInitializing"), RestartCount: 1}},
			},
		},
		status: "Init:ExitCode:2", icon: IconProgressing, ready: "0/1", restarts: 4,
	}, {
		name: "an init container that was ended by a signal",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("setup"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: terminated(137, 9, "")}},
			},
		},
		status: "Init:Signal:9", icon: IconProgressing, ready: "0/1",
	}, {
		name: "an init container that ended with a reason",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("setup"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: terminated(1, 0, "Error")}},
			},
		},
		status: "Init:Error", icon: IconProgressing, ready: "0/1",
	}, {
		name: "an init container that waits to be started again",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{InitContainers: containers("setup"), Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: waiting("CrashLoopBackOff"), RestartCount: 6}},
			},
		},
		status: "Init:CrashLoopBackOff", icon: IconProgressing, ready: "0/1", restarts: 6,
	}, {
		name: "a container that waits for its image",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodPending,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: waiting("ImagePullBackOff")}},
			},
		},
		status: "ImagePullBackOff", icon: IconWarning, ready: "0/1",
	}, {
		name: "a container that was ended by a signal, without a reason",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: terminated(137, 9, ""), RestartCount: 2}},
			},
		},
		status: "Signal:9", icon: IconBad, ready: "0/1", restarts: 2,
	}, {
		name: "a container that ended with an exit code, without a reason",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: terminated(3, 0, "")}},
			},
		},
		status: "ExitCode:3", icon: IconBad, ready: "0/1",
	}, {
		name: "one container is done and the other runs: the pod runs",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("app", "job")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, State: running},
				{Name: "job", State: terminated(0, 0, "Completed")},
			}},
		},
		status: "Running", icon: IconOK, ready: "1/2",
	}, {
		name: "every container is done",
		pod: corev1.Pod{
			Spec: corev1.PodSpec{Containers: containers("job")},
			Status: corev1.PodStatus{Phase: corev1.PodSucceeded,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "job", State: terminated(0, 0, "Completed")}},
			},
		},
		status: "Completed", icon: IconOK, ready: "0/1",
	}, {
		// What the code does: only some of the words have an icon, and Evicted is not one of them.
		name: "the reason of the pod comes before its phase",
		pod: corev1.Pod{
			Spec:   corev1.PodSpec{Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Evicted"},
		},
		status: "Evicted", icon: " ", ready: "0/1",
	}, {
		name: "a pod that is being deleted",
		pod: corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &now},
			Spec:       corev1.PodSpec{Containers: containers("app")},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", Ready: true, State: running}},
			},
		},
		status: "Terminating", icon: IconProgressing, ready: "1/1",
	}, {
		name: "a pod that is being deleted on a node that cannot be reached",
		pod: corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &now},
			Spec:       corev1.PodSpec{Containers: containers("app")},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, Reason: "NodeLost"},
		},
		status: "Unknown", icon: IconUnknown, ready: "0/1",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			tc.pod.Name = "pod"
			tc.pod.Namespace = "ns"
			tc.pod.UID = "uid-of-the-pod"

			got := newPodInfo(&tc.pod)

			assert.Equal(t, tc.status, got.Status, "status")
			assert.Equal(t, tc.icon, got.Icon, "icon")
			assert.Equal(t, tc.ready, got.Ready, "ready")
			assert.Equal(t, tc.restarts, got.Restarts, "restarts")
			assert.Equal(t, "pod", got.ObjectMeta.Name)
			assert.Equal(t, "ns", got.ObjectMeta.Namespace)
			assert.EqualValues(t, "uid-of-the-pod", got.ObjectMeta.UID)
		})
	}
}

// The word in the STATUS column of a ReplicaSet, and its icon.
func TestHealthOfAReplicaSet(t *testing.T) {
	failure := func(status corev1.ConditionStatus) []appsv1.ReplicaSetCondition {
		return []appsv1.ReplicaSetCondition{{Type: appsv1.ReplicaSetReplicaFailure, Status: status}}
	}
	for _, tc := range []struct {
		name     string
		replicas *int32
		// generation and observed are the generation of the ReplicaSet and the one its status is of.
		generation, observed int64
		status               appsv1.ReplicaSetStatus

		health string
		icon   string
	}{{
		name:     "every pod is available",
		replicas: ptr.To[int32](3), generation: 2, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 3},
		health: "Healthy", icon: IconOK,
	}, {
		// Ready is not available: a pod counts as available once it has been ready for
		// minReadySeconds.
		name:     "every pod is ready and one is not available yet",
		replicas: ptr.To[int32](3), generation: 2, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 2},
		health: "Progressing", icon: IconProgressing,
	}, {
		name:     "more pods are available than are wanted",
		replicas: ptr.To[int32](2), generation: 2, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 3},
		health: "Healthy", icon: IconOK,
	}, {
		name:     "the status is of an earlier generation",
		replicas: ptr.To[int32](3), generation: 3, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 3},
		health: "Progressing", icon: IconProgressing,
	}, {
		name:     "the status is of a later generation than the object that was read",
		replicas: ptr.To[int32](3), generation: 2, observed: 3,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 3},
		health: "Healthy", icon: IconOK,
	}, {
		name:     "pods could not be created",
		replicas: ptr.To[int32](3), generation: 2, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 1, Conditions: failure(corev1.ConditionTrue)},
		health: "ReplicaFailure", icon: IconBad,
	}, {
		name:     "the failure comes before the pods that are missing, and not before a status that is behind",
		replicas: ptr.To[int32](3), generation: 3, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 1, Conditions: failure(corev1.ConditionTrue)},
		health: "Progressing", icon: IconProgressing,
	}, {
		name:     "a failure condition that is false",
		replicas: ptr.To[int32](3), generation: 2, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 3, AvailableReplicas: 3, Conditions: failure(corev1.ConditionFalse)},
		health: "Healthy", icon: IconOK,
	}, {
		name:     "scaled to zero",
		replicas: ptr.To[int32](0), generation: 2, observed: 2,
		health: "ScaledDown", icon: IconNeutral,
	}, {
		name:     "scaled to zero, with a status that is behind",
		replicas: ptr.To[int32](0), generation: 3, observed: 2,
		status: appsv1.ReplicaSetStatus{Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1},
		health: "Progressing", icon: IconProgressing,
	}, {
		// What the code does: without a number of replicas nothing is compared.
		name:       "no number of replicas",
		generation: 2, observed: 2,
		health: "Healthy", icon: IconOK,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			rs := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{Generation: tc.generation},
				Spec:       appsv1.ReplicaSetSpec{Replicas: tc.replicas},
				Status:     tc.status,
			}
			rs.Status.ObservedGeneration = tc.observed

			health := getReplicaSetHealth(rs)

			assert.Equal(t, tc.health, health)
			assert.Equal(t, tc.icon, replicaSetIcon(health))
		})
	}
}

// When a Rollout was restarted is what its status says. A restart that is
// asked for in the spec and that the controller has not done is no restart yet.
func TestWhenARolloutWasRestarted(t *testing.T) {
	at := metav1.NewTime(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	asked := metav1.NewTime(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		name   string
		spec   *metav1.Time
		status *metav1.Time
		want   string
	}{
		{name: "never restarted", want: "Never"},
		{name: "restarted", status: &at, want: at.String()},
		{name: "a restart is asked for and not done", spec: &asked, want: "Never"},
		{name: "restarted, and asked for again", spec: &asked, status: &at, want: at.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ro := &v1alpha1.Rollout{
				ObjectMeta: metav1.ObjectMeta{Name: "restarted", Namespace: "ns"},
				Spec:       v1alpha1.RolloutSpec{RestartAt: tc.spec},
				Status:     v1alpha1.RolloutStatus{RestartedAt: tc.status},
			}

			var got string
			assert.NotPanics(t, func() { got = NewRolloutInfo(ro, nil, nil, nil, nil, nil).RestartedAt })
			assert.Equal(t, tc.want, got)
		})
	}
}
