package analysis

import (
	"context"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/diff"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
)

func (c *Controller) persistAnalysisRunStatus(orig *v1alpha1.AnalysisRun, newStatus v1alpha1.AnalysisRunStatus) error {
	ctx := context.TODO()
	logCtx := logutil.WithAnalysisRun(orig)
	patch, modified, err := diff.CreateTwoWayMergePatch(
		&v1alpha1.AnalysisRun{
			Status: orig.Status,
		},
		&v1alpha1.AnalysisRun{
			Status: newStatus,
		}, v1alpha1.AnalysisRun{})
	if err != nil {
		logCtx.Errorf("Error constructing AnalysisRun status patch: %v", err)
		return err
	}
	if !modified {
		logCtx.Info("No status changes. Skipping patch")
		return nil
	}
	logCtx.Debugf("AnalysisRun Patch: %s", patch)
	err = c.patchAnalysisRun(ctx, orig.Namespace, orig.Name, patch)
	if err != nil {
		logCtx.Warningf("Error updating analysisRun: %v", err)
		return err
	}
	logCtx.Info("Patch status successfully")
	return nil
}
