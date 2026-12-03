package rollout

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func rollout(selector string, restartAt metav1.Time, restartedAt *metav1.Time) *v1alpha1.Rollout {
	return &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			Name: "restart-rollout",
		},
		Spec: v1alpha1.RolloutSpec{
			RestartAt: restartAt.DeepCopy(),
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"test": selector,
				},
			},
		},
		Status: v1alpha1.RolloutStatus{
			RestartedAt: restartedAt.DeepCopy(),
		},
	}
}

func TestRestartCheckEnqueueRollout(t *testing.T) {
	now := metav1.Now()
	t.Run(".Spec.Restart not set", func(t *testing.T) {
		roCtx := &rolloutContext{
			rollout: &v1alpha1.Rollout{},
			log:     logrus.WithField("", ""),
		}
		p := RolloutPodRestarter{
			enqueueAfter: func(obj any, duration time.Duration) {
				assert.Fail(t, "Should not enqueue rollout")
			},
		}
		p.checkEnqueueRollout(roCtx)
	})
	t.Run(".Spec.Restart has already past", func(t *testing.T) {
		ro := rollout("test", metav1.NewTime(now.Add(-10*time.Minute)), nil)
		roCtx := &rolloutContext{
			rollout: ro,
			log:     logrus.WithField("", ""),
		}
		p := RolloutPodRestarter{
			resyncPeriod: 10 * time.Minute,
			enqueueAfter: func(obj any, duration time.Duration) {
				assert.Fail(t, "Should not enqueue rollout")
			},
		}
		p.checkEnqueueRollout(roCtx)
	})
	t.Run("Enqueue Rollout since before next resync", func(t *testing.T) {
		ro := rollout("test", metav1.NewTime(now.Add(5*time.Minute)), nil)
		enqueued := false
		roCtx := &rolloutContext{
			rollout: ro,
			log:     logrus.WithField("", ""),
		}
		p := RolloutPodRestarter{
			resyncPeriod: 10 * time.Minute,
			enqueueAfter: func(obj any, duration time.Duration) {
				enqueued = true
			},
		}
		p.checkEnqueueRollout(roCtx)
		assert.True(t, enqueued)
	})
	t.Run("Do not enqueue Rollout since after next resync", func(t *testing.T) {
		enqueued := false
		ro := rollout("test", metav1.NewTime(now.Add(5*time.Minute)), nil)
		roCtx := &rolloutContext{
			rollout: ro,
			log:     logrus.WithField("", ""),
		}
		p := RolloutPodRestarter{
			resyncPeriod: 2 * time.Minute,
			enqueueAfter: func(obj any, duration time.Duration) {
				enqueued = true
			},
		}
		p.checkEnqueueRollout(roCtx)
		assert.False(t, enqueued)
	})
}

func TestRestartSortReplicaSetsByPriority(t *testing.T) {
	rs := func(name string, creationTimestamp metav1.Time) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:              name,
				CreationTimestamp: creationTimestamp,
			},
		}
	}
	rs1 := rs("rs1", metav1.Now())
	rs2 := rs("rs2", metav1.NewTime(metav1.Now().Add(10*time.Second)))
	allRS := []*appsv1.ReplicaSet{rs1, rs2}

	t.Run("NewSortReplicaSetsByPriority()", func(t *testing.T) {
		roCtx := &rolloutContext{
			newRS:    rs1,
			stableRS: rs2,
			allRSs:   allRS,
		}
		s := NewSortReplicaSetsByPriority(roCtx)
		assert.Equal(t, s.newRS, rs1.Name)
		assert.Equal(t, s.stableRS, rs2.Name)
		assert.Len(t, s.allRSs, 2)
	})
	t.Run("Less(): honor stable RS over new RS", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs:   allRS,
			stableRS: rs1.Name,
			newRS:    rs2.Name,
		}
		assert.True(t, s.Less(0, 1))
		assert.False(t, s.Less(1, 0))
	})
	t.Run("Less(): honor stable RS over older RS", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs:   allRS,
			stableRS: rs1.Name,
		}
		assert.True(t, s.Less(0, 1))
		assert.False(t, s.Less(1, 0))
	})
	t.Run("Less(): honor new RS over older RS", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs: allRS,
			newRS:  rs1.Name,
		}
		assert.True(t, s.Less(0, 1))
		assert.False(t, s.Less(1, 0))
	})
	t.Run("Less(): prioritize older ReplicaSet ", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs: allRS,
		}
		// RS1 is ten seconds older than RS2
		assert.True(t, s.Less(0, 1))
		assert.False(t, s.Less(1, 0))
	})
	t.Run("Len()", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs: allRS,
		}
		assert.Equal(t, s.Len(), 2)
	})
	t.Run("Swap()", func(t *testing.T) {
		s := SortReplicaSetsByPriority{
			allRSs: allRS,
		}
		s.Swap(0, 1)
		assert.Equal(t, s.allRSs[1].Name, rs1.Name)
		assert.Equal(t, s.allRSs[0].Name, rs2.Name)
	})
}
