package rollout

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

func newBlueGreenRollout(name string, replicas int, revisionHistoryLimit *int32, activeSvc string, previewSvc string) *v1alpha1.Rollout {
	rollout := newRollout(name, replicas, revisionHistoryLimit, map[string]string{"foo": "bar"})
	abortScaleDownDelaySeconds := int32(0)
	rollout.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{
		ActiveService:              activeSvc,
		PreviewService:             previewSvc,
		AbortScaleDownDelaySeconds: &abortScaleDownDelaySeconds,
	}
	pastTime := metav1.Time{Time: timeutil.MetaNow().Time.Add(time.Second * -10)}
	rollout.Status.Duration = &v1alpha1.RolloutDurationStatus{
		RolloutStartedAt: &pastTime,
	}
	rollout.Status.CurrentStepHash = conditions.ComputeStepHash(rollout)
	rollout.Status.CurrentPodHash = hash.ComputePodTemplateHash(&rollout.Spec.Template, rollout.Status.CollisionCount)
	return rollout
}
