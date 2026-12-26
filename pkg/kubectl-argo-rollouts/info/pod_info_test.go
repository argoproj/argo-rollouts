package info

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
)

func TestNewPodInfoWithSidecar(t *testing.T) {
	running := corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}
	completed := corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}
	crashLoop := corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}
	podInitializing := corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "PodInitializing"}}

	appRunning := corev1.ContainerStatus{Name: "app", Ready: true, RestartCount: 1, State: running}
	appWaiting := corev1.ContainerStatus{Name: "app", State: podInitializing}
	initCompleted := corev1.ContainerStatus{Name: "init", RestartCount: 5, State: completed}

	// The expected values are what `kubectl get pod` prints for the same pod.
	tests := []struct {
		name             string
		phase            corev1.PodPhase
		initialized      corev1.ConditionStatus
		sidecar          corev1.ContainerStatus
		init             corev1.ContainerStatus
		app              corev1.ContainerStatus
		expectedStatus   string
		expectedReady    string
		expectedRestarts int32
	}{
		{
			name:             "sidecar is ready",
			phase:            corev1.PodRunning,
			initialized:      corev1.ConditionTrue,
			sidecar:          corev1.ContainerStatus{Started: ptr.To(true), Ready: true, State: running},
			init:             initCompleted,
			app:              appRunning,
			expectedStatus:   "Running",
			expectedReady:    "2/2",
			expectedRestarts: 1,
		},
		{
			name:             "sidecar is started but not ready",
			phase:            corev1.PodRunning,
			initialized:      corev1.ConditionTrue,
			sidecar:          corev1.ContainerStatus{Started: ptr.To(true), RestartCount: 2, State: running},
			init:             initCompleted,
			app:              appRunning,
			expectedStatus:   "Running",
			expectedReady:    "1/2",
			expectedRestarts: 3,
		},
		{
			name:             "sidecar crashes after the pod is initialized",
			phase:            corev1.PodRunning,
			initialized:      corev1.ConditionTrue,
			sidecar:          corev1.ContainerStatus{Started: ptr.To(false), RestartCount: 2, State: crashLoop},
			init:             initCompleted,
			app:              appRunning,
			expectedStatus:   "Init:CrashLoopBackOff",
			expectedReady:    "1/2",
			expectedRestarts: 3,
		},
		{
			name:             "sidecar is not started yet",
			phase:            corev1.PodPending,
			initialized:      corev1.ConditionFalse,
			sidecar:          corev1.ContainerStatus{Started: ptr.To(false), RestartCount: 2, State: running},
			init:             corev1.ContainerStatus{Name: "init", State: podInitializing},
			app:              appWaiting,
			expectedStatus:   "Init:0/2",
			expectedReady:    "0/2",
			expectedRestarts: 2,
		},
		{
			name:             "init container after an unready sidecar crashes",
			phase:            corev1.PodPending,
			initialized:      corev1.ConditionFalse,
			sidecar:          corev1.ContainerStatus{Started: ptr.To(true), State: running},
			init:             corev1.ContainerStatus{Name: "init", RestartCount: 4, State: crashLoop},
			app:              appWaiting,
			expectedStatus:   "Init:CrashLoopBackOff",
			expectedReady:    "0/2",
			expectedRestarts: 4,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.sidecar.Name = "sidecar"
			pod := &corev1.Pod{
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{
						{Name: "sidecar", RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways)},
						{Name: "init"},
					},
					Containers: []corev1.Container{{Name: "app"}},
				},
				Status: corev1.PodStatus{
					Phase:                 test.phase,
					Conditions:            []corev1.PodCondition{{Type: corev1.PodInitialized, Status: test.initialized}},
					InitContainerStatuses: []corev1.ContainerStatus{test.sidecar, test.init},
					ContainerStatuses:     []corev1.ContainerStatus{test.app},
				},
			}

			podInfo := newPodInfo(pod)

			assert.Equal(t, test.expectedStatus, podInfo.Status)
			assert.Equal(t, test.expectedReady, podInfo.Ready)
			assert.Equal(t, test.expectedRestarts, podInfo.Restarts)
		})
	}
}
