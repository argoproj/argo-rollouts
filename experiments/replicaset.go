package experiments

import (
	"context"
	"fmt"
	"time"

	log "github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	patchtypes "k8s.io/apimachinery/pkg/types"
	labelsutil "k8s.io/kubernetes/pkg/util/labels"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
	"github.com/argoproj/argo-rollouts/utils/hash"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

const (
	addScaleDownAtAnnotationsPatch    = `[{ "op": "add", "path": "/metadata/annotations/%s", "value": "%s"}]`
	removeScaleDownAtAnnotationsPatch = `[{ "op": "remove", "path": "/metadata/annotations/%s"}]`
)

var controllerKind = v1alpha1.SchemeGroupVersion.WithKind("Experiment")

func (c *Controller) getReplicaSetsForExperiment(experiment *v1alpha1.Experiment) (map[string]*appsv1.ReplicaSet, error) {
	rsList, err := c.replicaSetLister.ReplicaSets(experiment.Namespace).List(labels.Everything())
	if err != nil {
		return nil, err
	}
	return replicaSetsByTemplate(experiment, rsList)
}

// replicaSetsByTemplate returns, per template name, the ReplicaSet of rsList
// that belongs to that template of the experiment: the experiment controls
// it and it is annotated with the experiment's name and with the name of a
// template the experiment has. It is an error when two belong to the same
// template.
func replicaSetsByTemplate(experiment *v1alpha1.Experiment, rsList []*appsv1.ReplicaSet) (map[string]*appsv1.ReplicaSet, error) {
	templateDefined := func(name string) bool {
		for _, tmpl := range experiment.Spec.Templates {
			if tmpl.Name == name {
				return true
			}
		}
		return false
	}
	templateToRS := make(map[string]*appsv1.ReplicaSet)
	for _, rs := range rsList {
		controllerRef := metav1.GetControllerOf(rs)
		if controllerRef == nil || controllerRef.UID != experiment.UID || rs.Annotations == nil || rs.Annotations[v1alpha1.ExperimentNameAnnotationKey] != experiment.Name {
			continue
		}
		if templateName := rs.Annotations[v1alpha1.ExperimentTemplateNameAnnotationKey]; templateName != "" {
			if _, ok := templateToRS[templateName]; ok {
				return nil, fmt.Errorf("multiple ReplicaSets match single experiment template: %s", templateName)
			}
			if templateDefined(templateName) {
				templateToRS[templateName] = rs
				logCtx := log.WithField(logutil.ExperimentKey, experiment.Name).WithField(logutil.NamespaceKey, experiment.Namespace)
				logCtx.Infof("Claimed ReplicaSet '%s' for template '%s'", rs.Name, templateName)
			}
		}
	}

	return templateToRS, nil
}

// createReplicaSet creates a new replicaset based on the template
func (ec *experimentContext) createReplicaSet(template v1alpha1.TemplateSpec, collisionCount *int32) (*appsv1.ReplicaSet, error) {
	ctx := context.TODO()
	newRS := newReplicaSetFromTemplate(ec.ex, template, collisionCount)

	newReplicasCount := experimentutil.CalculateTemplateReplicasCount(ec.ex, template)
	*(newRS.Spec.Replicas) = newReplicasCount

	// Create the new ReplicaSet. If it already exists, then we need to check for possible
	// hash collisions. If there is any other error, we need to report it in the status of
	// the Experiment.
	alreadyExists := false
	createdRS, err := ec.kubeclientset.AppsV1().ReplicaSets(ec.ex.Namespace).Create(ctx, &newRS, metav1.CreateOptions{})
	switch {
	// We may end up hitting this due to a slow cache or a fast resync of the Experiment.
	case errors.IsAlreadyExists(err):
		alreadyExists = true

		// Fetch a copy of the ReplicaSet.
		rs, rsErr := ec.replicaSetLister.ReplicaSets(newRS.Namespace).Get(newRS.Name)
		if rsErr != nil {
			if !errors.IsNotFound(rsErr) {
				return nil, rsErr
			}
			// Lister cache may be stale — fall back to a direct API Get
			rs, rsErr = ec.kubeclientset.AppsV1().ReplicaSets(newRS.Namespace).Get(ctx, newRS.Name, metav1.GetOptions{})
			if errors.IsNotFound(rsErr) {
				// The ReplicaSet that had the name was removed after the create was refused, as what is left
				// of an earlier Experiment is: the name is free now. Look again shortly, and write nothing
				// until then.
				ec.log.Warnf("ReplicaSet '%s' is gone since its name was refused: trying again", newRS.Name)
				ec.enqueueExperimentAfter(ec.ex, time.Second)
				return nil, err
			}
			if rsErr != nil {
				return nil, rsErr
			}
			ec.log.Warnf("ReplicaSet '%s' missing from informer cache, fell back to API get", rs.Name)
		}

		// If the Experiment owns the ReplicaSet and the ReplicaSet's PodTemplateSpec is semantically
		// deep equal to the PodTemplateSpec of the Experiment, it's the Experiment's new ReplicaSet.
		// Otherwise, this is a hash collision and we need to increment the collisionCount field in
		// the status of the Experiment and requeue to try the creation in the next sync.
		if ec.isReplicaSetSemanticallyEqual(&newRS, rs) {
			// NOTE: we should only get here when the informer cache is stale and we already
			// succeeded in creating this replicaset
			createdRS = rs
			err = nil
			ec.log.Warnf("Claimed existing ReplicaSet %s with equivalent template spec", createdRS.Name)
			break
		}

		// A ReplicaSet has the name this template's ReplicaSet has to have, and it is not this Experiment's.
		// The name is made of the names of the Experiment and of the template and of nothing else, so trying
		// again gives the same name.
		holder, leftover := replicaSetNameHolder(ec.ex, rs)
		if leftover {
			// What is left of an Experiment of this name that was deleted: the garbage collector removes
			// it. Look again shortly, and write nothing until then.
			ec.log.Warnf("ReplicaSet '%s' exists and is %s: waiting for it to be gone", rs.Name, holder)
			ec.enqueueExperimentAfter(ec.ex, time.Second)
			return nil, err
		}
		return nil, fmt.Errorf("a ReplicaSet named '%s' exists and is %s", rs.Name, holder)
	case err != nil:
		msg := fmt.Sprintf(conditions.FailedRSCreateMessage, newRS.Name, err)
		ec.recorder.Eventf(ec.ex, record.EventOptions{EventReason: conditions.FailedRSCreateReason}, msg)
		return nil, err
	default:
		ec.log.Infof("Created ReplicaSet %s", createdRS.Name)
	}

	if !alreadyExists && newReplicasCount > int32(0) {
		ec.recorder.Eventf(ec.ex, record.EventOptions{EventReason: conditions.NewReplicaSetReason}, conditions.NewReplicaSetMessage+" with size %d", createdRS.Name, newReplicasCount)
	}

	return createdRS, nil
}

// replicaSetNameHolder says whose a ReplicaSet is that has the name an Experiment wants for the ReplicaSet of one
// of its templates and is not that Experiment's own. leftover is true when it is controlled by an Experiment of
// the same name and another UID: by an Experiment that was deleted before this one was made, whose ReplicaSets
// the garbage collector has not removed yet. Any other holder stays.
func replicaSetNameHolder(ex *v1alpha1.Experiment, rs *appsv1.ReplicaSet) (holder string, leftover bool) {
	ref := metav1.GetControllerOf(rs)
	if ref == nil {
		return "controlled by nothing", false
	}
	if ref.UID == ex.UID {
		return "this Experiment's, with another pod template or other annotations", false
	}
	if ref.Kind == controllerKind.Kind && ref.Name == ex.Name {
		return fmt.Sprintf("controlled by an earlier %s '%s'", ref.Kind, ref.Name), true
	}
	return fmt.Sprintf("controlled by %s '%s'", ref.Kind, ref.Name), false
}

// newReplicaSetFromTemplate is a helper to formulate a replicaset from an experiment's template
func newReplicaSetFromTemplate(experiment *v1alpha1.Experiment, template v1alpha1.TemplateSpec, collisionCount *int32) appsv1.ReplicaSet {
	newRSTemplate := *template.Template.DeepCopy()
	replicaSetAnnotations := newReplicaSetAnnotations(experiment.Name, template.Name)
	if newRSTemplate.Labels != nil {
		if _, ok := newRSTemplate.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]; ok {
			delete(newRSTemplate.Labels, v1alpha1.DefaultRolloutUniqueLabelKey)
		}
	}
	podHash := hash.ComputePodTemplateHash(&newRSTemplate, collisionCount)

	newRSTemplate.Labels = labelsutil.CloneAndAddLabel(newRSTemplate.Labels, v1alpha1.DefaultRolloutUniqueLabelKey, podHash)
	// Add podTemplateHash label to selector.
	newRSSelector := labelsutil.CloneSelectorAndAddLabel(template.Selector, v1alpha1.DefaultRolloutUniqueLabelKey, podHash)
	newRSLabels := map[string]string{}
	// enrich with template labels
	for k, v := range newRSTemplate.Labels {
		newRSLabels[k] = v
	}
	newRSLabels[v1alpha1.DefaultRolloutUniqueLabelKey] = podHash

	// The annotations must be different for each template because annotations are used to match
	// replicasets to templates. We inject the experiment and template name in the replicaset
	// annotations to ensure uniqueness.
	rs := appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            fmt.Sprintf("%s-%s", experiment.Name, template.Name),
			Namespace:       experiment.Namespace,
			Labels:          newRSLabels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(experiment, controllerKind)},
			Annotations:     replicaSetAnnotations,
		},
		Spec: appsv1.ReplicaSetSpec{
			Replicas:        new(int32),
			MinReadySeconds: template.MinReadySeconds,
			Selector:        newRSSelector,
			Template:        newRSTemplate,
		},
	}
	return rs
}

// isReplicaSetSemanticallyEqual checks to see if an existing ReplicaSet is semantically equal
// to the ReplicaSet we are trying to create
func (ec *experimentContext) isReplicaSetSemanticallyEqual(newRS, existingRS *appsv1.ReplicaSet) bool {
	controllerRef := metav1.GetControllerOf(existingRS)
	podTemplatesEqual := replicasetutil.PodTemplateEqualIgnoreHash(&existingRS.Spec.Template, &newRS.Spec.Template)
	existingAnnotations := existingRS.GetAnnotations()
	newAnnotations := newRS.GetAnnotations()
	return controllerRef != nil &&
		controllerRef.UID == ec.ex.UID &&
		podTemplatesEqual &&
		existingAnnotations != nil &&
		existingAnnotations[v1alpha1.ExperimentNameAnnotationKey] == newAnnotations[v1alpha1.ExperimentNameAnnotationKey] &&
		existingAnnotations[v1alpha1.ExperimentTemplateNameAnnotationKey] == newAnnotations[v1alpha1.ExperimentTemplateNameAnnotationKey]
}

// addScaleDownDelay injects the `scale-down-deadline` annotation to the ReplicaSet, or if
// scaleDownDelaySeconds is zero, removes it if it exists
// returns True if ReplicaSet is patched, otherwise False
func (ec *experimentContext) addScaleDownDelay(rs *appsv1.ReplicaSet) (bool, error) {
	rsIsUpdated := false
	if rs == nil {
		return rsIsUpdated, nil
	}
	ctx := context.TODO()
	scaleDownDelaySeconds := time.Duration(defaults.GetExperimentScaleDownDelaySecondsOrDefault(ec.ex))
	if scaleDownDelaySeconds == 0 {
		// If scaledown deadline is zero, it means we need to remove any replicasets with the delay
		if replicasetutil.HasScaleDownDeadline(rs) {
			return ec.removeScaleDownDelay(rs)
		}
		return rsIsUpdated, nil
	} else {
		// If RS already has non-zero scaleDownDelayDeadline set, then we don't do anything
		if replicasetutil.HasScaleDownDeadline(rs) {
			return rsIsUpdated, nil
		}
	}

	deadline := timeutil.MetaNow().Add(scaleDownDelaySeconds * time.Second).UTC().Format(time.RFC3339)
	patch := fmt.Sprintf(addScaleDownAtAnnotationsPatch, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, deadline)
	_, err := ec.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, patchtypes.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if err == nil {
		ec.log.Infof("Set '%s' annotation on '%s' to %s (%s)", v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, rs.Name, deadline, scaleDownDelaySeconds)
		rsIsUpdated = true
	}
	return rsIsUpdated, err
}

// removeScaleDownDelay removes the `scale-down-deadline` annotation from the ReplicaSet (if it exists)
// returns True if ReplicaSet is patched, otherwise False
func (ec *experimentContext) removeScaleDownDelay(rs *appsv1.ReplicaSet) (bool, error) {
	ctx := context.TODO()
	rsIsUpdated := false
	if !replicasetutil.HasScaleDownDeadline(rs) {
		return rsIsUpdated, nil
	}
	patch := fmt.Sprintf(removeScaleDownAtAnnotationsPatch, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
	_, err := ec.kubeclientset.AppsV1().ReplicaSets(rs.Namespace).Patch(ctx, rs.Name, patchtypes.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if err == nil {
		ec.log.Infof("Removed '%s' annotation from RS '%s'", v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, rs.Name)
		rsIsUpdated = true
	}
	return rsIsUpdated, err
}

func (ec *experimentContext) scaleReplicaSetAndRecordEvent(rs *appsv1.ReplicaSet, newScale int32) (bool, *appsv1.ReplicaSet, error) {
	// No need to scale
	if *(rs.Spec.Replicas) == newScale {
		return false, rs, nil
	}
	var scalingOperation string
	if *(rs.Spec.Replicas) < newScale {
		scalingOperation = "up"
	} else {
		scalingOperation = "down"
	}
	scaled, newRS, err := ec.scaleReplicaSet(rs, newScale, scalingOperation)
	if err != nil {
		if k8serrors.IsConflict(err) {
			ec.log.Warnf("Retrying scaling of ReplicaSet '%s': %s", rs.Name, err)
			ec.enqueueExperimentAfter(ec.ex, time.Second)
			return false, nil, nil
		}
		msg := fmt.Sprintf("Failed to scale %s %s: %v", rs.Name, scalingOperation, err)
		ec.recorder.Warnf(ec.ex, record.EventOptions{EventReason: "ReplicaSetUpdateError"}, msg)
	} else {
		ec.log.Infof("Scaled %s ReplicaSet %s from %d to %d", scalingOperation, rs.Name, *(rs.Spec.Replicas), newScale)
	}
	return scaled, newRS, err
}

func (ec *experimentContext) scaleReplicaSet(rs *appsv1.ReplicaSet, newScale int32, scalingOperation string) (bool, *appsv1.ReplicaSet, error) {
	ctx := context.TODO()
	oldScale := *(rs.Spec.Replicas)
	sizeNeedsUpdate := oldScale != newScale
	scaled := false
	var err error
	if sizeNeedsUpdate {
		rsCopy := rs.DeepCopy()
		*(rsCopy.Spec.Replicas) = newScale
		rs, err = ec.kubeclientset.AppsV1().ReplicaSets(rsCopy.Namespace).Update(ctx, rsCopy, metav1.UpdateOptions{})
		if err == nil && sizeNeedsUpdate {
			scaled = true
			ec.recorder.Eventf(ec.ex, record.EventOptions{EventReason: conditions.ScalingReplicaSetReason}, "Scaled %s ReplicaSet %s from %d to %d", scalingOperation, rs.Name, oldScale, newScale)
		}
	}
	return scaled, rs, err
}

func newReplicaSetAnnotations(experimentName, templateName string) map[string]string {
	return map[string]string{
		v1alpha1.ExperimentNameAnnotationKey:         experimentName,
		v1alpha1.ExperimentTemplateNameAnnotationKey: templateName,
	}
}
