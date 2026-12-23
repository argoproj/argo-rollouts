package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/client-go/dynamic/dynamicinformer"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubeinformers "k8s.io/client-go/informers"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	core "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	corev1defaults "k8s.io/kubernetes/pkg/apis/core/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	metricsmocks "github.com/argoproj/argo-rollouts/controller/metrics/mocks"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/validation"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	"github.com/argoproj/argo-rollouts/rollout/mocks"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	controllerutil "github.com/argoproj/argo-rollouts/utils/controller"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/hash"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	"github.com/argoproj/argo-rollouts/utils/queue"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

var (
	noResyncPeriodFunc = func() time.Duration { return 0 }
)

const (
	OnlyObservedGenerationPatch = `{
			"status" : {
				"observedGeneration": ""
			}
	}`
)

type FakeWorkloadRefResolver struct {
	// resolveFn, if set, is invoked for workloadRef rollouts (kind != "Error") to mimic the real
	// resolver repopulating the pod template that remarshalRollout strips when TemplateResolvedFromRef.
	resolveFn func(r *v1alpha1.Rollout) error
}

func (f *FakeWorkloadRefResolver) Resolve(r *v1alpha1.Rollout) error {
	if r.Spec.WorkloadRef == nil {
		return nil
	}

	if r.Spec.WorkloadRef.Kind == "Error" {
		return &errors.StatusError{
			ErrStatus: metav1.Status{
				Status:  metav1.StatusFailure,
				Code:    http.StatusNotFound,
				Reason:  metav1.StatusReasonNotFound,
				Message: "not found",
			},
		}
	}

	if f.resolveFn != nil {
		return f.resolveFn(r)
	}

	return nil
}

func (f *FakeWorkloadRefResolver) Init() error {
	return nil
}

type fixture struct {
	t *testing.T

	client     *fake.Clientset
	kubeclient *k8sfake.Clientset
	// Objects to put in the store.
	rolloutLister                 []*v1alpha1.Rollout
	experimentLister              []*v1alpha1.Experiment
	analysisRunLister             []*v1alpha1.AnalysisRun
	clusterAnalysisTemplateLister []*v1alpha1.ClusterAnalysisTemplate
	analysisTemplateLister        []*v1alpha1.AnalysisTemplate
	replicaSetLister              []*appsv1.ReplicaSet
	serviceLister                 []*corev1.Service
	ingressLister                 []*ingressutil.Ingress
	virtualServiceLister          []*unstructured.Unstructured
	// Actions expected to happen on the client.
	kubeactions []core.Action
	actions     []core.Action
	// Objects from here preloaded into NewSimpleFake.
	kubeobjects []runtime.Object
	objects     []runtime.Object
	// dynamicOnlyObjects: added to dynamic client only (not Argo client). Use for Istio VS/DR so listers don't see unstructured as rollout.
	dynamicOnlyObjects []runtime.Object
	// Acquire 'enqueuedObjectsLock' before accessing enqueuedObjects
	enqueuedObjects     map[string]int
	enqueuedObjectsLock sync.Mutex
	unfreezeTime        func() error

	// metricsRecorder allows injecting a mock metrics recorder for testing
	metricsRecorder *metricsmocks.MetricsRecorder

	// events holds all the K8s Event Reasons emitted during the run
	events             []string
	fakeTrafficRouting *mocks.TrafficRoutingReconciler
	// reseedRolloutMutator, if set, is applied to the rollout when re-seeding between syncs (for multi-sync tests).
	reseedRolloutMutator func(*v1alpha1.Rollout)
	// allowErrorOnLastSync, if set, do not fail the test when the final sync returns an error (e.g. "delaying destination rule switch").
	allowErrorOnLastSync bool
	// workloadRefResolveFn, if set, is used by the fake workload ref resolver to repopulate the pod
	// template (which remarshalRollout strips for TemplateResolvedFromRef rollouts), mimicking the real resolver.
	workloadRefResolveFn func(*v1alpha1.Rollout) error
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{}
	f.t = t
	f.objects = []runtime.Object{}
	f.kubeobjects = []runtime.Object{}
	f.enqueuedObjects = make(map[string]int)
	now := time.Now()

	timeutil.SetNowTimeFunc(func() time.Time {
		return now
	})
	f.unfreezeTime = func() error {
		timeutil.SetNowTimeFunc(time.Now)
		return nil
	}

	f.metricsRecorder = newFakeMetricsRecorder(t)
	f.fakeTrafficRouting = newFakeSingleTrafficRoutingReconciler()
	return f
}

func (f *fixture) Close() {
	f.unfreezeTime()
}

func newFakeMetricsRecorder(t *testing.T) *metricsmocks.MetricsRecorder {
	metricsRecorder := metricsmocks.NewMetricsRecorder(t)
	metricsRecorder.On("IncRolloutReconcile", mock.Anything, mock.Anything).Return(nil).Maybe()
	metricsRecorder.On("IncExperimentReconcile", mock.Anything, mock.Anything).Return(nil).Maybe()
	metricsRecorder.On("IncAnalysisRunReconcile", mock.Anything, mock.Anything).Return(nil).Maybe()
	metricsRecorder.On("IncError", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	metricsRecorder.On("Remove", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	metricsRecorder.On("EmitRolloutDuration", mock.Anything).Return(nil).Maybe()
	return metricsRecorder
}

func newRollout(name string, replicas int, revisionHistoryLimit *int32, selector map[string]string) *v1alpha1.Rollout {
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{
			UID:       uuid.NewUUID(),
			Name:      name,
			Namespace: metav1.NamespaceDefault,
			Annotations: map[string]string{
				annotations.RevisionAnnotation: "1",
			},
			Generation: 123,
		},
		Spec: v1alpha1.RolloutSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "container-name",
							Image: "foo/bar",
						},
					},
				},
			},
			RevisionHistoryLimit: revisionHistoryLimit,
			Replicas:             func() *int32 { i := int32(replicas); return &i }(),
			Selector:             &metav1.LabelSelector{MatchLabels: selector},
		},
		Status: v1alpha1.RolloutStatus{},
	}
	progressingCondition, _ := newProgressingCondition(conditions.ReplicaSetUpdatedReason, ro, "")
	conditions.SetRolloutCondition(&ro.Status, progressingCondition)
	return ro
}

func newReplicaSetWithStatus(r *v1alpha1.Rollout, replicas int, availableReplicas int) *appsv1.ReplicaSet {
	rs := newReplicaSet(r, replicas)
	rs.Status.Replicas = int32(replicas)
	rs.Status.AvailableReplicas = int32(availableReplicas)
	rs.Status.ReadyReplicas = int32(availableReplicas)
	return rs
}

func newPausedCondition(isPaused bool) (v1alpha1.RolloutCondition, string) {
	status := corev1.ConditionTrue
	if !isPaused {
		status = corev1.ConditionFalse
	}
	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            conditions.RolloutPausedMessage,
		Reason:             conditions.RolloutPausedReason,
		Status:             status,
		Type:               v1alpha1.RolloutPaused,
	}
	conditionBytes, err := json.Marshal(condition)
	if err != nil {
		panic(err)
	}
	return condition, string(conditionBytes)
}

func newHealthyCondition(isHealthy bool) (v1alpha1.RolloutCondition, string) {
	status := corev1.ConditionTrue
	msg := conditions.RolloutHealthyMessage
	if !isHealthy {
		status = corev1.ConditionFalse
		msg = conditions.RolloutNotHealthyMessage
	}
	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            msg,
		Reason:             conditions.RolloutHealthyReason,
		Status:             status,
		Type:               v1alpha1.RolloutHealthy,
	}
	conditionBytes, err := json.Marshal(condition)
	if err != nil {
		panic(err)
	}
	return condition, string(conditionBytes)
}

func newCompletedCondition(isCompleted bool) (v1alpha1.RolloutCondition, string) {
	status := corev1.ConditionTrue
	if !isCompleted {
		status = corev1.ConditionFalse
	}
	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            conditions.RolloutCompletedReason,
		Reason:             conditions.RolloutCompletedReason,
		Status:             status,
		Type:               v1alpha1.RolloutCompleted,
	}
	conditionBytes, err := json.Marshal(condition)
	if err != nil {
		panic(err)
	}
	return condition, string(conditionBytes)
}

func newProgressingCondition(reason string, resourceObj runtime.Object, optionalMessage string) (v1alpha1.RolloutCondition, string) {
	status := corev1.ConditionTrue
	msg := ""
	switch resource := resourceObj.(type) {
	case *appsv1.ReplicaSet:
		if reason == conditions.ReplicaSetUpdatedReason {
			msg = fmt.Sprintf(conditions.ReplicaSetProgressingMessage, resource.Name)
		}
		if reason == conditions.ReplicaSetUpdatedReason {
			msg = fmt.Sprintf(conditions.ReplicaSetProgressingMessage, resource.Name)
		}
		if reason == conditions.NewReplicaSetReason {
			msg = fmt.Sprintf(conditions.NewReplicaSetMessage, resource.Name)
		}
		if reason == conditions.NewRSAvailableReason {
			msg = fmt.Sprintf(conditions.ReplicaSetCompletedMessage, resource.Name)
		}
		if reason == conditions.ReplicaSetNotAvailableReason {
			msg = conditions.NotAvailableMessage
		}
	case *v1alpha1.Rollout:
		if reason == conditions.ReplicaSetUpdatedReason {
			msg = fmt.Sprintf(conditions.RolloutProgressingMessage, resource.Name)
		}
		if reason == conditions.RolloutAbortedReason {
			rev, _ := replicasetutil.Revision(resourceObj)
			msg = fmt.Sprintf(conditions.RolloutAbortedMessage, rev)
			status = corev1.ConditionFalse
		}
		if reason == conditions.RolloutExperimentFailedReason {
			// rollout-experiment-step-5668c9d57b-2-1
			exName := fmt.Sprintf("%s-%s-%s-%s", resource.Name, resource.Status.CurrentPodHash, "2", "0")
			msg = fmt.Sprintf(conditions.RolloutExperimentFailedMessage, exName, resource.Name)
			status = corev1.ConditionFalse
		}
		if reason == conditions.RolloutAnalysisRunFailedReason {
			// rollout-analysis-step-58bfdcfddd-4-random-fail
			atName := ""
			if resource.Spec.Strategy.Canary.Analysis != nil {
				atName = resource.Spec.Strategy.Canary.Analysis.Templates[0].TemplateName
			} else if resource.Spec.Strategy.Canary.Steps != nil && resource.Status.CurrentStepIndex != nil {
				atName = resource.Spec.Strategy.Canary.Steps[*resource.Status.CurrentStepIndex].Analysis.Templates[0].TemplateName
			}
			arName := fmt.Sprintf("%s-%s-%s-%s", resource.Name, resource.Status.CurrentPodHash, "10", atName)
			msg = fmt.Sprintf(conditions.RolloutAnalysisRunFailedMessage, arName, resource.Name)
			status = corev1.ConditionFalse
		}
		if reason == conditions.RolloutRetryReason {
			msg = conditions.RolloutRetryMessage
			status = corev1.ConditionUnknown
		}
	}

	if reason == conditions.RolloutPausedReason {
		msg = conditions.RolloutPausedMessage
		status = corev1.ConditionUnknown
	}
	if reason == conditions.RolloutResumedReason {
		msg = conditions.RolloutResumedMessage
		status = corev1.ConditionUnknown
	}

	if optionalMessage != "" {
		if msg != "" {
			msg += ": " + optionalMessage
		} else {
			msg = optionalMessage
		}
	}

	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            msg,
		Reason:             reason,
		Status:             status,
		Type:               v1alpha1.RolloutProgressing,
	}
	conditionBytes, err := json.Marshal(condition)
	if err != nil {
		panic(err)
	}
	return condition, string(conditionBytes)

}

func newAvailableCondition(available bool) (v1alpha1.RolloutCondition, string) {
	message := conditions.NotAvailableMessage
	status := corev1.ConditionFalse
	if available {
		message = conditions.AvailableMessage
		status = corev1.ConditionTrue

	}
	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            message,
		Reason:             conditions.AvailableReason,
		Status:             status,
		Type:               v1alpha1.RolloutAvailable,
	}
	conditionBytes, _ := json.Marshal(condition)
	return condition, string(conditionBytes)
}

func generateConditionsPatch(available bool, progressingReason string, progressingResource runtime.Object, availableConditionFirst bool, progressingMessage string, isCompleted bool) string {
	_, availableCondition := newAvailableCondition(available)
	_, progressingCondition := newProgressingCondition(progressingReason, progressingResource, progressingMessage)
	_, completedCondition := newCompletedCondition(isCompleted)
	if availableConditionFirst {
		return fmt.Sprintf("[%s, %s, %s]", availableCondition, progressingCondition, completedCondition)
	}
	return fmt.Sprintf("[%s, %s, %s]", progressingCondition, availableCondition, completedCondition)
}

func generateConditionsPatchWithPause(available bool, progressingReason string, progressingResource runtime.Object, availableConditionFirst bool, progressingMessage string, isPaused bool, isCompleted bool) string {
	_, availableCondition := newAvailableCondition(available)
	_, progressingCondition := newProgressingCondition(progressingReason, progressingResource, progressingMessage)
	_, pauseCondition := newPausedCondition(isPaused)
	_, completedCondition := newCompletedCondition(isCompleted)
	if availableConditionFirst {
		return fmt.Sprintf("[%s, %s, %s, %s]", availableCondition, completedCondition, progressingCondition, pauseCondition)
	}
	return fmt.Sprintf("[%s, %s, %s, %s]", progressingCondition, pauseCondition, availableCondition, completedCondition)
}

func generateConditionsPatchWithHealthy(available bool, progressingReason string, progressingResource runtime.Object, availableConditionFirst bool, progressingMessage string, isHealthy bool, isCompleted bool) string {
	_, availableCondition := newAvailableCondition(available)
	_, progressingCondition := newProgressingCondition(progressingReason, progressingResource, progressingMessage)
	_, healthyCondition := newHealthyCondition(isHealthy)
	_, completedCondition := newCompletedCondition(isCompleted)
	if availableConditionFirst {
		return fmt.Sprintf("[%s, %s, %s, %s]", availableCondition, completedCondition, healthyCondition, progressingCondition)
	}
	return fmt.Sprintf("[%s, %s, %s, %s]", completedCondition, healthyCondition, progressingCondition, availableCondition)
}

func generateConditionsPatchWithCompleted(available bool, progressingReason string, progressingResource runtime.Object, availableConditionFirst bool, progressingMessage string, isCompleted bool) string {
	_, availableCondition := newAvailableCondition(available)
	_, progressingCondition := newProgressingCondition(progressingReason, progressingResource, progressingMessage)
	_, completeCondition := newCompletedCondition(isCompleted)
	if availableConditionFirst {
		return fmt.Sprintf("[%s, %s, %s]", availableCondition, progressingCondition, completeCondition)
	}
	return fmt.Sprintf("[%s, %s, %s]", progressingCondition, availableCondition, completeCondition)
}

func generateConditionsPatchWithCompletedHealthy(available bool, progressingReason string, progressingResource runtime.Object, availableConditionFirst bool, progressingMessage string, isHealthy bool, isCompleted bool) string {
	_, completedCondition := newCompletedCondition(isCompleted)
	_, availableCondition := newAvailableCondition(available)
	_, progressingCondition := newProgressingCondition(progressingReason, progressingResource, progressingMessage)
	_, healthyCondition := newHealthyCondition(isHealthy)
	if availableConditionFirst {
		return fmt.Sprintf("[%s, %s, %s, %s]", availableCondition, healthyCondition, completedCondition, progressingCondition)
	}
	return fmt.Sprintf("[%s, %s, %s, %s]", healthyCondition, completedCondition, progressingCondition, availableCondition)
}

func updateConditionsPatch(r v1alpha1.Rollout, newCondition v1alpha1.RolloutCondition) string {
	conditions.SetRolloutCondition(&r.Status, newCondition)
	conditionsBytes, _ := json.Marshal(r.Status.Conditions)
	return string(conditionsBytes)
}

// func updateBlueGreenRolloutStatus(r *v1alpha1.Rollout, preview, active string, availableReplicas, updatedReplicas, hpaReplicas int32, pause bool, available bool, progressingStatus string) *v1alpha1.Rollout {
func updateBlueGreenRolloutStatus(r *v1alpha1.Rollout, preview, active, stable string, availableReplicas, updatedReplicas, totalReplicas, hpaReplicas int32, pause bool, available bool, isCompleted bool) *v1alpha1.Rollout {
	newRollout := updateBaseRolloutStatus(r, availableReplicas, updatedReplicas, totalReplicas, hpaReplicas)
	selector := newRollout.Spec.Selector.DeepCopy()
	if active != "" {
		selector.MatchLabels[v1alpha1.DefaultRolloutUniqueLabelKey] = active
	}
	newRollout.Status.Selector = metav1.FormatLabelSelector(selector)
	newRollout.Status.BlueGreen.ActiveSelector = active
	newRollout.Status.BlueGreen.PreviewSelector = preview
	newRollout.Status.StableRS = stable
	cond, _ := newAvailableCondition(available)
	newRollout.Status.Conditions = append(newRollout.Status.Conditions, cond)
	completeCond, _ := newCompletedCondition(isCompleted)
	newRollout.Status.Conditions = append(newRollout.Status.Conditions, completeCond)
	now := timeutil.MetaNow()
	if pause {
		cond := v1alpha1.PauseCondition{
			Reason:    v1alpha1.PauseReasonBlueGreenPause,
			StartTime: now,
		}
		newRollout.Status.ControllerPause = true
		newRollout.Status.PauseConditions = append(newRollout.Status.PauseConditions, cond)
		if requiresManualAction(cond.Reason, newRollout) {
			previousTime := metav1.Time{Time: now.Time.Add(time.Second * -5)}
			newRollout.Status.Duration.ManualPauseStartedAt = &previousTime
		}
	} else {
		newRollout.Status.Duration.ManualPauseStartedAt = nil
	}
	if isCompleted {
		newRollout.Status.Duration.CompletionStatus = ptr.To(v1alpha1.CompletionStatusPromoted)
		if available {
			newRollout.Status.Duration.FinishedAt = &now
		}
	}
	newRollout.Status.Phase, newRollout.Status.Message = rolloututil.CalculateRolloutPhase(r.Spec, newRollout.Status)
	return newRollout
}
func updateCanaryRolloutStatus(r *v1alpha1.Rollout, stableRS string, availableReplicas, updatedReplicas, hpaReplicas int32, pause bool) *v1alpha1.Rollout {
	newRollout := updateBaseRolloutStatus(r, availableReplicas, updatedReplicas, availableReplicas, hpaReplicas)
	newRollout.Status.StableRS = stableRS
	if pause {
		now := timeutil.MetaNow()
		cond := v1alpha1.PauseCondition{
			Reason:    v1alpha1.PauseReasonCanaryPauseStep,
			StartTime: now,
		}
		newRollout.Status.ControllerPause = true
		newRollout.Status.PauseConditions = append(newRollout.Status.PauseConditions, cond)
		if requiresManualAction(cond.Reason, newRollout) {
			previousTime := metav1.Time{Time: now.Time.Add(time.Second * -5)}
			newRollout.Status.Duration.ManualPauseStartedAt = &previousTime
		}
	}
	newRollout.Status.Phase, newRollout.Status.Message = rolloututil.CalculateRolloutPhase(r.Spec, newRollout.Status)
	return newRollout
}

func updateBaseRolloutStatus(r *v1alpha1.Rollout, availableReplicas, updatedReplicas, totalReplicas, hpaReplicas int32) *v1alpha1.Rollout {
	newRollout := r.DeepCopy()
	newRollout.Status.Replicas = totalReplicas
	newRollout.Status.AvailableReplicas = availableReplicas
	newRollout.Status.ReadyReplicas = availableReplicas
	newRollout.Status.UpdatedReplicas = updatedReplicas
	newRollout.Status.HPAReplicas = hpaReplicas
	return newRollout
}

func newReplicaSet(r *v1alpha1.Rollout, replicas int) *appsv1.ReplicaSet {
	podHash := hash.ComputePodTemplateHash(&r.Spec.Template, r.Status.CollisionCount)
	rsLabels := map[string]string{
		v1alpha1.DefaultRolloutUniqueLabelKey: podHash,
	}
	for k, v := range r.Spec.Selector.MatchLabels {
		rsLabels[k] = v
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            fmt.Sprintf("%s-%s", r.Name, podHash),
			UID:             uuid.NewUUID(),
			Namespace:       metav1.NamespaceDefault,
			Labels:          rsLabels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(r, controllerKind)},
			Annotations: map[string]string{
				annotations.DesiredReplicasAnnotation: strconv.Itoa(int(*r.Spec.Replicas)),
				annotations.RevisionAnnotation:        r.Annotations[annotations.RevisionAnnotation],
			},
		},
		Spec: appsv1.ReplicaSetSpec{
			Selector: metav1.SetAsLabelSelector(rsLabels),
			Replicas: func() *int32 { i := int32(replicas); return &i }(),
			Template: r.Spec.Template,
		},
	}
	rs.Spec.Template.ObjectMeta.Labels = rsLabels
	return rs
}

func calculatePatch(ro *v1alpha1.Rollout, patch string) string {
	origBytes, err := json.Marshal(ro)
	if err != nil {
		panic(err)
	}
	newBytes, err := strategicpatch.StrategicMergePatch(origBytes, []byte(patch), v1alpha1.Rollout{})
	if err != nil {
		fmt.Println(patch)
		panic(err)
	}
	newRO := &v1alpha1.Rollout{}
	json.Unmarshal(newBytes, newRO)
	newObservedGen := strconv.Itoa(int(newRO.Generation))

	newPatch := make(map[string]any)
	err = json.Unmarshal([]byte(patch), &newPatch)
	if err != nil {
		panic(err)
	}
	newStatus := newPatch["status"].(map[string]any)
	newStatus["observedGeneration"] = newObservedGen
	newPatch["status"] = newStatus
	newPatchBytes, _ := json.Marshal(newPatch)
	return string(newPatchBytes)
}

func cleanPatch(expectedPatch string) string {
	patch := make(map[string]any)
	err := json.Unmarshal([]byte(expectedPatch), &patch)
	if err != nil {
		panic(err)
	}
	patchStr, err := json.Marshal(patch)
	if err != nil {
		panic(err)
	}
	return string(patchStr)
}

func getKey(rollout *v1alpha1.Rollout, t *testing.T) string {
	key, err := cache.DeletionHandlingMetaNamespaceKeyFunc(rollout)
	if err != nil {
		t.Errorf("Unexpected error getting key for rollout %v: %v", rollout.Name, err)
		return ""
	}
	return key
}

type resyncFunc func() time.Duration

func (f *fixture) newController(resync resyncFunc) (*Controller, informers.SharedInformerFactory, kubeinformers.SharedInformerFactory) {
	f.t.Helper()
	f.client = fake.NewSimpleClientset(f.objects...)
	f.kubeclient = k8sfake.NewSimpleClientset(f.kubeobjects...)

	dynamicClientObjects := f.objects
	if len(f.dynamicOnlyObjects) > 0 {
		dynamicClientObjects = append(append([]runtime.Object{}, f.objects...), f.dynamicOnlyObjects...)
	}

	i := informers.NewSharedInformerFactory(f.client, resync())
	k8sI := kubeinformers.NewSharedInformerFactory(f.kubeclient, resync())

	// Pass in objects to dynamicClient
	scheme := runtime.NewScheme()
	v1alpha1.AddToScheme(scheme)
	tgbGVR := schema.GroupVersionResource{
		Group:    "elbv2.k8s.aws",
		Version:  "v1beta1",
		Resource: "targetgroupbindings",
	}
	vsvcGVR := istioutil.GetIstioVirtualServiceGVR()
	destGVR := istioutil.GetIstioDestinationRuleGVR()
	listMapping := map[schema.GroupVersionResource]string{
		tgbGVR:  "TargetGroupBindingList",
		vsvcGVR: vsvcGVR.Resource + "List",
		destGVR: destGVR.Resource + "List",
	}

	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listMapping, dynamicClientObjects...)
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, 0)
	istioVirtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
	istioDestinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

	rolloutWorkqueue := workqueue.NewNamedRateLimitingQueue(workqueue.NewItemExponentialFailureRateLimiter(time.Millisecond, 10*time.Second), "Rollouts")
	serviceWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Services")
	ingressWorkqueue := workqueue.NewNamedRateLimitingQueue(queue.DefaultArgoRolloutsRateLimiter(), "Ingresses")

	ingressWrapper, err := ingressutil.NewIngressWrapper(ingressutil.IngressModeExtensions, f.kubeclient, k8sI)
	if err != nil {
		f.t.Fatal(err)
	}

	c := NewController(ControllerConfig{
		Namespace:                       metav1.NamespaceAll,
		KubeClientSet:                   f.kubeclient,
		ArgoProjClientset:               f.client,
		DynamicClientSet:                dynamicClient,
		ExperimentInformer:              i.Argoproj().V1alpha1().Experiments(),
		AnalysisRunInformer:             i.Argoproj().V1alpha1().AnalysisRuns(),
		AnalysisTemplateInformer:        i.Argoproj().V1alpha1().AnalysisTemplates(),
		ClusterAnalysisTemplateInformer: i.Argoproj().V1alpha1().ClusterAnalysisTemplates(),
		ReplicaSetInformer:              k8sI.Apps().V1().ReplicaSets(),
		ServicesInformer:                k8sI.Core().V1().Services(),
		IngressWrapper:                  ingressWrapper,
		RolloutsInformer:                i.Argoproj().V1alpha1().Rollouts(),
		IstioPrimaryDynamicClient:       dynamicClient,
		IstioVirtualServiceInformer:     istioVirtualServiceInformer,
		IstioDestinationRuleInformer:    istioDestinationRuleInformer,
		ResyncPeriod:                    resync(),
		RolloutWorkQueue:                rolloutWorkqueue,
		ServiceWorkQueue:                serviceWorkqueue,
		IngressWorkQueue:                ingressWorkqueue,
		MetricsServer:                   f.metricsRecorder,
		Recorder:                        record.NewFakeEventRecorder(),
		RefResolver:                     &FakeWorkloadRefResolver{resolveFn: f.workloadRefResolveFn},
		EphemeralMetadataThreads:        DefaultEphemeralMetadataThreads,
		EphemeralMetadataPodRetries:     DefaultEphemeralMetadataPodRetries,
	})

	c.enqueueRollout = func(obj any) {
		var key string
		var err error
		if key, err = cache.MetaNamespaceKeyFunc(obj); err != nil {
			panic(err)
		}

		f.enqueuedObjectsLock.Lock()
		defer f.enqueuedObjectsLock.Unlock()
		count, ok := f.enqueuedObjects[key]
		if !ok {
			count = 0
		}
		count++
		f.enqueuedObjects[key] = count
		c.rolloutWorkqueue.Add(obj)
	}
	c.enqueueRolloutAfter = func(obj any, duration time.Duration) {
		c.enqueueRollout(obj)
	}
	if f.fakeTrafficRouting != nil {
		c.newTrafficRoutingReconciler = func(roCtx *rolloutContext) ([]trafficrouting.TrafficRoutingReconciler, error) {
			if roCtx.rollout.Spec.Strategy.Canary == nil || roCtx.rollout.Spec.Strategy.Canary.TrafficRouting == nil {
				return nil, nil
			}
			var reconcilers = []trafficrouting.TrafficRoutingReconciler{}
			reconcilers = append(reconcilers, f.fakeTrafficRouting)
			return reconcilers, nil
		}
	}

	for _, r := range f.rolloutLister {
		i.Argoproj().V1alpha1().Rollouts().Informer().GetIndexer().Add(r)
	}

	for _, e := range f.experimentLister {
		i.Argoproj().V1alpha1().Experiments().Informer().GetIndexer().Add(e)
	}

	for _, r := range f.replicaSetLister {
		k8sI.Apps().V1().ReplicaSets().Informer().GetIndexer().Add(r)
	}
	for _, s := range f.serviceLister {
		k8sI.Core().V1().Services().Informer().GetIndexer().Add(s)
	}
	for _, i := range f.ingressLister {
		ing, err := i.GetExtensionsIngress()
		if err != nil {
			log.Fatal(err)
		}
		k8sI.Extensions().V1beta1().Ingresses().Informer().GetIndexer().Add(ing)
	}
	for _, at := range f.analysisTemplateLister {
		i.Argoproj().V1alpha1().AnalysisTemplates().Informer().GetIndexer().Add(at)
	}
	for _, cat := range f.clusterAnalysisTemplateLister {
		i.Argoproj().V1alpha1().ClusterAnalysisTemplates().Informer().GetIndexer().Add(cat)
	}
	for _, ar := range f.analysisRunLister {
		i.Argoproj().V1alpha1().AnalysisRuns().Informer().GetIndexer().Add(ar)
	}
	for _, vs := range f.virtualServiceLister {
		c.IstioController.VirtualServiceInformer.GetIndexer().Add(vs)
	}

	return c, i, k8sI
}

func (f *fixture) run(rolloutName string) {
	c, i, k8sI := f.newController(noResyncPeriodFunc)
	f.runController(rolloutName, true, false, c, i, k8sI)
}

// runWithSyncs runs the controller syncHandler n times (e.g. 2 for two reconciliation loops) then verifies actions.
func (f *fixture) runWithSyncs(rolloutName string, syncs int) {
	c, i, k8sI := f.newController(noResyncPeriodFunc)
	f.runControllerWithSyncs(rolloutName, syncs, true, false, c, i, k8sI)
}

func (f *fixture) runExpectError(rolloutName string, startInformers bool) {
	c, i, k8sI := f.newController(noResyncPeriodFunc)
	f.runController(rolloutName, startInformers, true, c, i, k8sI)
}

func (f *fixture) runControllerWithSyncs(rolloutName string, syncs int, startInformers bool, expectError bool, c *Controller, i informers.SharedInformerFactory, k8sI kubeinformers.SharedInformerFactory) *Controller {
	if startInformers {
		stopCh := make(chan struct{})
		defer close(stopCh)
		i.Start(stopCh)
		k8sI.Start(stopCh)
		assert.True(f.t, cache.WaitForCacheSync(stopCh, c.replicaSetSynced, c.rolloutsSynced))
	}

	for n := 0; n < syncs; n++ {
		err := c.syncHandler(context.Background(), rolloutName)
		allowErr := f.allowErrorOnLastSync && (n == syncs-1)
		f.assertSyncHandlerResult(n, syncs, err, expectError, allowErr)
		f.reseedRolloutInInformerIfNeeded(c, rolloutName, n, syncs)
		f.reseedKubeResourcesInInformerIfNeeded(k8sI, n, syncs)
	}

	return f.verifyActionsAndReturn(c)
}

func (f *fixture) assertSyncHandlerResult(n, syncs int, err error, expectError, allowErr bool) {
	if !expectError && err != nil && !allowErr {
		f.t.Errorf("error syncing rollout (sync %d/%d): %v", n+1, syncs, err)
		return
	}
	if expectError && err == nil {
		f.t.Error("expected error syncing rollout, got nil")
	}
}

// reseedRolloutInInformerIfNeeded re-seeds the rollout in the informer after a sync so the next sync
// sees an updated typed Rollout (e.g. multi-sync tests that mutate status between reconciles).
// No-op when syncs <= 1 or on the final sync index.
func (f *fixture) reseedRolloutInInformerIfNeeded(c *Controller, rolloutName string, n, syncs int) {
	if syncs <= 1 || n >= syncs-1 {
		return
	}
	namespace, name, err := cache.SplitMetaNamespaceKey(rolloutName)
	if err != nil {
		f.t.Fatalf("re-seed rollout: split key: %v", err)
	}
	ro, err := f.client.ArgoprojV1alpha1().Rollouts(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		f.t.Fatalf("re-seed rollout: get: %v", err)
	}
	if f.reseedRolloutMutator != nil {
		f.reseedRolloutMutator(ro)
	}
	c.rolloutVersionTracker.Forget(rolloutName)
	if err := c.rolloutsIndexer.Update(ro); err != nil {
		f.t.Fatalf("re-seed rollout: update indexer: %v", err)
	}
}

// reseedKubeResourcesInInformerIfNeeded re-seeds ReplicaSets and Services from the fake kube client
// into the informer indexers between syncs. The controller creates/updates these resources via the
// fake client during a sync, but the informer only learns about them through asynchronous watch
// propagation, which races with the next synchronous sync. Re-seeding makes the multi-sync harness
// deterministic. No-op when syncs <= 1 or on the last sync.
func (f *fixture) reseedKubeResourcesInInformerIfNeeded(k8sI kubeinformers.SharedInformerFactory, n, syncs int) {
	if syncs <= 1 || n >= syncs-1 {
		return
	}
	rsIndexer := k8sI.Apps().V1().ReplicaSets().Informer().GetIndexer()
	rsList, err := f.kubeclient.AppsV1().ReplicaSets(metav1.NamespaceAll).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		f.t.Fatalf("re-seed replicasets: list: %v", err)
	}
	for i := range rsList.Items {
		if err := rsIndexer.Update(&rsList.Items[i]); err != nil {
			f.t.Fatalf("re-seed replicasets: update indexer: %v", err)
		}
	}

	svcIndexer := k8sI.Core().V1().Services().Informer().GetIndexer()
	svcList, err := f.kubeclient.CoreV1().Services(metav1.NamespaceAll).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		f.t.Fatalf("re-seed services: list: %v", err)
	}
	for i := range svcList.Items {
		if err := svcIndexer.Update(&svcList.Items[i]); err != nil {
			f.t.Fatalf("re-seed services: update indexer: %v", err)
		}
	}
}

func (f *fixture) runController(rolloutName string, startInformers bool, expectError bool, c *Controller, i informers.SharedInformerFactory, k8sI kubeinformers.SharedInformerFactory) *Controller {
	if startInformers {
		stopCh := make(chan struct{})
		defer close(stopCh)
		i.Start(stopCh)
		k8sI.Start(stopCh)

		assert.True(f.t, cache.WaitForCacheSync(stopCh, c.replicaSetSynced, c.rolloutsSynced))
	}

	err := c.syncHandler(context.Background(), rolloutName)
	if !expectError && err != nil {
		f.t.Errorf("error syncing rollout: %v", err)
	} else if expectError && err == nil {
		f.t.Error("expected error syncing rollout, got nil")
	}

	return f.verifyActionsAndReturn(c)
}

func (f *fixture) verifyActionsAndReturn(c *Controller) *Controller {
	actions := filterInformerActions(f.client.Actions())
	for i, action := range actions {
		if len(f.actions) < i+1 {
			actionsBytes, _ := json.MarshalIndent(actions[i:], "", "  ")
			f.t.Errorf("%d unexpected actions: %+v", len(actions)-len(f.actions), string(actionsBytes))
			break
		}

		expectedAction := f.actions[i]
		checkAction(expectedAction, action, f.t)
	}

	if len(f.actions) > len(actions) {
		f.t.Errorf("%d expected actions did not happen:%+v", len(f.actions)-len(actions), f.actions[len(actions):])
	}

	k8sActions := filterInformerActions(f.kubeclient.Actions())
	for i, action := range k8sActions {
		if len(f.kubeactions) < i+1 {
			actionsBytes, _ := json.MarshalIndent(k8sActions[i:], "", "  ")
			f.t.Errorf("%d unexpected actions: %+v", len(k8sActions)-len(f.kubeactions), string(actionsBytes))
			break
		}

		expectedAction := f.kubeactions[i]
		checkAction(expectedAction, action, f.t)
	}

	if len(f.kubeactions) > len(k8sActions) {
		f.t.Errorf("%d expected actions did not happen:%+v", len(f.kubeactions)-len(k8sActions), f.kubeactions[len(k8sActions):])
	}
	fakeRecorder := c.recorder.(*record.FakeEventRecorder)
	f.events = fakeRecorder.Events()
	return c
}

// checkAction verifies that expected and actual actions are equal
func checkAction(expected, actual core.Action, t *testing.T) {
	if !(expected.Matches(actual.GetVerb(), actual.GetResource().Resource) && actual.GetSubresource() == expected.GetSubresource()) {
		t.Errorf("Expected\n\t%#v\ngot\n\t%#v", expected, actual)
		if patch, ok := actual.(core.PatchAction); ok {
			patchBytes := patch.GetPatch()
			t.Errorf("Patch Received: %s", string(patchBytes))
		}
		if patch, ok := expected.(core.PatchAction); ok {
			patchBytes := patch.GetPatch()
			t.Errorf("Expected Patch: %s", string(patchBytes))
		}
		return
	}

	if reflect.TypeOf(actual) != reflect.TypeOf(expected) {
		t.Errorf("Action has wrong type. Expected: %t. Got: %t", expected, actual)
		return
	}
}

// filterInformerActions filters list, and watch actions for testing resources.
// Since list, and watch don't change resource state we can filter it to lower
// noise level in our tests.
func filterInformerActions(actions []core.Action) []core.Action {
	ret := []core.Action{}
	for _, action := range actions {
		if action.Matches("list", "experiments") ||
			action.Matches("watch", "experiments") ||
			action.Matches("list", "analysisruns") ||
			action.Matches("watch", "analysisruns") ||
			action.Matches("list", "analysistemplates") ||
			action.Matches("watch", "analysistemplates") ||
			action.Matches("list", "clusteranalysistemplates") ||
			action.Matches("watch", "clusteranalysistemplates") ||
			action.Matches("list", "rollouts") ||
			action.Matches("watch", "rollouts") ||
			action.Matches("list", "replicaSets") ||
			action.Matches("watch", "replicaSets") ||
			action.Matches("list", "services") ||
			action.Matches("watch", "services") ||
			action.Matches("list", "ingresses") ||
			action.Matches("watch", "ingresses") ||
			action.Matches("list", "pods") {
			continue
		}
		ret = append(ret, action)
	}

	return ret
}

func (f *fixture) expectPatchServiceAction(s *corev1.Service, newLabel string) int {
	patch := fmt.Sprintf(switchSelectorPatch, newLabel)
	serviceSchema := schema.GroupVersionResource{
		Resource: "services",
		Version:  "v1",
	}
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewPatchAction(serviceSchema, s.Namespace, s.Name, types.MergePatchType, []byte(patch)))
	return len
}

func (f *fixture) expectGetReplicaSetAction(r *appsv1.ReplicaSet) int { //nolint:unused
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewGetAction(schema.GroupVersionResource{Resource: "replicasets"}, r.Namespace, r.Name))
	return len
}

func (f *fixture) expectCreateReplicaSetAction(r *appsv1.ReplicaSet) int {
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewCreateAction(schema.GroupVersionResource{Resource: "replicasets"}, r.Namespace, r))
	return len
}

func (f *fixture) expectUpdateReplicaSetAction(r *appsv1.ReplicaSet) int {
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewUpdateAction(schema.GroupVersionResource{Resource: "replicasets"}, r.Namespace, r))
	return len
}

func (f *fixture) expectPatchReplicaSetAction(rs *appsv1.ReplicaSet) int {
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewPatchAction(schema.GroupVersionResource{Resource: "replicasets"}, rs.Namespace, rs.Name, types.MergePatchType, nil))
	return len
}

func (f *fixture) expectUpdatePodAction(p *corev1.Pod) int {
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewUpdateAction(schema.GroupVersionResource{Resource: "pods"}, p.Namespace, p))
	return len
}

func (f *fixture) expectGetRolloutAction(rollout *v1alpha1.Rollout) int {
	len := len(f.actions)
	f.actions = append(f.actions, core.NewGetAction(v1alpha1.RolloutGVR, rollout.Namespace, rollout.Name))
	return len
}
func (f *fixture) expectCreateExperimentAction(ex *v1alpha1.Experiment) int {
	action := core.NewCreateAction(schema.GroupVersionResource{Resource: "experiments"}, ex.Namespace, ex)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectUpdateExperimentAction(ex *v1alpha1.Experiment) int { //nolint:unused
	action := core.NewUpdateAction(schema.GroupVersionResource{Resource: "experiments"}, ex.Namespace, ex)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectPatchAnalysisRunAction(ar *v1alpha1.AnalysisRun) int {
	analysisRunSchema := schema.GroupVersionResource{
		Resource: "analysisruns",
		Version:  "v1alpha1",
	}
	len := len(f.actions)
	f.actions = append(f.actions, core.NewPatchAction(analysisRunSchema, ar.Namespace, ar.Name, types.MergePatchType, nil))
	return len
}

func (f *fixture) expectCreateAnalysisRunAction(ar *v1alpha1.AnalysisRun) int {
	action := core.NewCreateAction(schema.GroupVersionResource{Resource: "analysisruns"}, ar.Namespace, ar)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectGetAnalysisRunAction(ar *v1alpha1.AnalysisRun) int {
	len := len(f.actions)
	f.actions = append(f.actions, core.NewGetAction(schema.GroupVersionResource{Resource: "analysisruns"}, ar.Namespace, ar.Name))
	return len
}

func (f *fixture) expectGetExperimentAction(ex *v1alpha1.Experiment) int {
	len := len(f.actions)
	f.actions = append(f.actions, core.NewGetAction(schema.GroupVersionResource{Resource: "experiments"}, ex.Namespace, ex.Name))
	return len
}

func (f *fixture) expectUpdateRolloutAction(rollout *v1alpha1.Rollout) int {
	action := core.NewUpdateAction(schema.GroupVersionResource{Resource: "rollouts"}, rollout.Namespace, rollout)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectUpdateRolloutStatusAction(rollout *v1alpha1.Rollout) int {
	action := core.NewUpdateSubresourceAction(schema.GroupVersionResource{Resource: "rollouts"}, "status", rollout.Namespace, rollout)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectPatchExperimentAction(ex *v1alpha1.Experiment) int {
	experimentSchema := schema.GroupVersionResource{
		Resource: "experiments",
		Version:  "v1alpha1",
	}
	len := len(f.actions)
	f.actions = append(f.actions, core.NewPatchAction(experimentSchema, ex.Namespace, ex.Name, types.MergePatchType, nil))
	return len
}

func (f *fixture) expectPatchRolloutAction(rollout *v1alpha1.Rollout) int {
	serviceSchema := schema.GroupVersionResource{
		Resource: "rollouts",
		Version:  "v1alpha1",
	}
	len := len(f.actions)
	f.actions = append(f.actions, core.NewPatchSubresourceAction(serviceSchema, rollout.Namespace, rollout.Name, types.MergePatchType, nil, "status"))
	return len
}

func (f *fixture) expectPatchRolloutActionWithPatch(rollout *v1alpha1.Rollout, patch string) int {
	expectedPatch := calculatePatch(rollout, patch)
	serviceSchema := schema.GroupVersionResource{
		Resource: "rollouts",
		Version:  "v1alpha1",
	}
	len := len(f.actions)
	f.actions = append(f.actions, core.NewPatchSubresourceAction(serviceSchema, rollout.Namespace, rollout.Name, types.MergePatchType, []byte(expectedPatch), "status"))
	return len
}

func (f *fixture) expectGetEndpointsAction(ep *corev1.Endpoints) int {
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, core.NewGetAction(schema.GroupVersionResource{Resource: "endpoints"}, ep.Namespace, ep.Name))
	return len
}

// kubeActionAt returns the filtered kube action at the given index, failing the test (instead of
// panicking) when fewer actions occurred than expected. This keeps a single failing test from
// aborting the rest of the package via an index-out-of-range panic.
func (f *fixture) kubeActionAt(index int) core.Action {
	f.t.Helper()
	actions := filterInformerActions(f.kubeclient.Actions())
	require.Greaterf(f.t, len(actions), index, "expected at least %d kube actions, got %d", index+1, len(actions))
	return actions[index]
}

// actionAt returns the filtered argoproj action at the given index, failing the test (instead of
// panicking) when fewer actions occurred than expected.
func (f *fixture) actionAt(index int) core.Action {
	f.t.Helper()
	actions := filterInformerActions(f.client.Actions())
	require.Greaterf(f.t, len(actions), index, "expected at least %d rollout actions, got %d", index+1, len(actions))
	return actions[index]
}

func (f *fixture) getCreatedReplicaSet(index int) *appsv1.ReplicaSet {
	action := f.kubeActionAt(index)
	createAction, ok := action.(core.CreateAction)
	if !ok {
		assert.Fail(f.t, "Expected Created action, not %s", action.GetVerb())
	}
	obj := createAction.GetObject()
	rs := &appsv1.ReplicaSet{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, _ := converter.ToUnstructured(obj)
	runtime.NewTestUnstructuredConverter(equality.Semantic).FromUnstructured(objMap, rs)
	return rs
}

func (f *fixture) getUpdatedReplicaSet(index int) *appsv1.ReplicaSet {
	action := f.kubeActionAt(index)
	updateAction, ok := action.(core.UpdateAction)
	if !ok {
		assert.Fail(f.t, "Expected Update action, not %s", action.GetVerb())
	}
	obj := updateAction.GetObject()
	rs := &appsv1.ReplicaSet{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, _ := converter.ToUnstructured(obj)
	runtime.NewTestUnstructuredConverter(equality.Semantic).FromUnstructured(objMap, rs)
	return rs
}

// getPatchedReplicaSet returns what the ReplicaSet scale patch at index names. See replicaSetFromScalePatch.
func (f *fixture) getPatchedReplicaSet(index int) *appsv1.ReplicaSet {
	f.t.Helper()
	return replicaSetFromScalePatch(f.t, f.kubeActionAt(index))
}

// replicaSetFromScalePatch returns the fields that a scale patch of scaleReplicaSet names, as a ReplicaSet:
// spec.replicas, which is nil if the patch does not change the scale, and the annotations the patch sets. An
// annotation that the patch removes has an empty value. The name and namespace are those of the patched ReplicaSet.
// Everything else is left out of the patch and is empty here.
func replicaSetFromScalePatch(t *testing.T, action core.Action) *appsv1.ReplicaSet {
	t.Helper()
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	if patchAction.GetPatchType() != types.MergePatchType {
		t.Fatalf("Expected a merge patch, not %s: %s", patchAction.GetPatchType(), patchAction.GetPatch())
	}
	rs := appsv1.ReplicaSet{}
	if err := json.Unmarshal(patchAction.GetPatch(), &rs); err != nil {
		t.Fatalf("Scale patch %s is not a ReplicaSet: %v", patchAction.GetPatch(), err)
	}
	rs.Name = patchAction.GetName()
	rs.Namespace = patchAction.GetNamespace()
	return &rs
}

// getReplicaSetAfterPatch returns the ReplicaSet rs as it is after the merge patch at index is applied to it.
func (f *fixture) getReplicaSetAfterPatch(index int, rs *appsv1.ReplicaSet) *appsv1.ReplicaSet {
	f.t.Helper()
	patchAction, ok := f.kubeActionAt(index).(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", f.kubeActionAt(index).GetVerb())
	}
	if patchAction.GetPatchType() != types.MergePatchType {
		f.t.Fatalf("Expected a merge patch, not %s: %s", patchAction.GetPatchType(), patchAction.GetPatch())
	}
	assert.Equal(f.t, rs.Name, patchAction.GetName())
	return applyReplicaSetMergePatch(f.t, rs, patchAction.GetPatch())
}

// applyReplicaSetMergePatch returns the ReplicaSet rs as it is after the JSON merge patch is applied to it.
func applyReplicaSetMergePatch(t *testing.T, rs *appsv1.ReplicaSet, patch []byte) *appsv1.ReplicaSet {
	t.Helper()
	original, err := json.Marshal(rs)
	require.NoError(t, err)
	patched, err := jsonpatch.MergePatch(original, patch)
	require.NoError(t, err)
	patchedRS := &appsv1.ReplicaSet{}
	require.NoError(t, json.Unmarshal(patched, patchedRS))
	return patchedRS
}

// getReplicaSetScalePatch returns the body of the ReplicaSet scale patch at index.
func (f *fixture) getReplicaSetScalePatch(index int) string {
	f.t.Helper()
	patchAction, ok := f.kubeActionAt(index).(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", f.kubeActionAt(index).GetVerb())
	}
	return string(patchAction.GetPatch())
}

func (f *fixture) verifyPatchedReplicaSet(index int, scaleDownDelaySeconds int32) {
	action := f.kubeActionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		assert.Fail(f.t, "Expected Patch action, not %s", action.GetVerb())
	}
	now := timeutil.Now().Add(time.Duration(scaleDownDelaySeconds) * time.Second).UTC().Format(time.RFC3339)
	patch := fmt.Sprintf(addScaleDownAtAnnotationsPatch, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey, now)
	assert.Equal(f.t, string(patchAction.GetPatch()), patch)
}

func (f *fixture) verifyPatchedService(index int, newPodHash string, managedBy string) {
	action := f.kubeActionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		assert.Fail(f.t, "Expected Patch action, not %s", action.GetVerb())
	}
	patch := fmt.Sprintf(switchSelectorPatch, newPodHash)
	if managedBy != "" {
		patch = fmt.Sprintf(switchSelectorAndAddManagedByPatch, managedBy, newPodHash)
	}
	assert.Equal(f.t, patch, string(patchAction.GetPatch()))
}

func (f *fixture) verifyPatchedRolloutAborted(index int, rsName string) {
	ro := f.getPatchedRolloutAsObject(index)
	assert.NotNil(f.t, ro)
	assert.True(f.t, ro.Status.Abort)
	assert.Equal(f.t, v1alpha1.RolloutPhaseDegraded, ro.Status.Phase)
	expectedMsg := fmt.Sprintf("ReplicaSet %q has timed out progressing.", rsName)
	assert.Contains(f.t, ro.Status.Message, expectedMsg)
}

func (f *fixture) verifyPatchedAnalysisRun(index int, ar *v1alpha1.AnalysisRun) bool {
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		assert.Fail(f.t, "Expected Patch action, not %s", action.GetVerb())
	}
	return ar.Name == patchAction.GetName() && string(patchAction.GetPatch()) == cancelAnalysisRun
}

func (f *fixture) getUpdatedRollout(index int) *v1alpha1.Rollout {
	action := f.actionAt(index)
	updateAction, ok := action.(core.UpdateAction)
	require.True(f.t, ok, "Expected Update action, not %s", action.GetVerb())
	obj := updateAction.GetObject()
	rollout := &v1alpha1.Rollout{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, err := converter.ToUnstructured(obj)
	require.NoError(f.t, err)
	err = converter.FromUnstructured(objMap, rollout)
	require.NoError(f.t, err)
	return rollout
}

func (f *fixture) getPatchedAnalysisRun(index int) *v1alpha1.AnalysisRun { //nolint:unused
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	ar := v1alpha1.AnalysisRun{}
	err := json.Unmarshal(patchAction.GetPatch(), &ar)
	if err != nil {
		panic(err)
	}
	return &ar
}

func (f *fixture) getCreatedAnalysisRun(index int) *v1alpha1.AnalysisRun {
	action := f.actionAt(index)
	createAction, ok := action.(core.CreateAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	obj := createAction.GetObject()
	ar := &v1alpha1.AnalysisRun{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, _ := converter.ToUnstructured(obj)
	runtime.NewTestUnstructuredConverter(equality.Semantic).FromUnstructured(objMap, ar)
	return ar
}

func (f *fixture) getCreatedExperiment(index int) *v1alpha1.Experiment {
	action := f.actionAt(index)
	createAction, ok := action.(core.CreateAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	obj := createAction.GetObject()
	ex := &v1alpha1.Experiment{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, _ := converter.ToUnstructured(obj)
	runtime.NewTestUnstructuredConverter(equality.Semantic).FromUnstructured(objMap, ex)
	return ex
}

func (f *fixture) getPatchedExperiment(index int) *v1alpha1.Experiment {
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	e := v1alpha1.Experiment{}
	log.Infof("patch: %s", patchAction.GetPatch())
	err := json.Unmarshal(patchAction.GetPatch(), &e)
	if err != nil {
		panic(err)
	}
	return &e
}

func (f *fixture) getPatchedRollout(index int) string {
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	return string(patchAction.GetPatch())
}

func (f *fixture) getPatchedRolloutWithoutConditions(index int) string {
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	ro := make(map[string]any)
	err := json.Unmarshal(patchAction.GetPatch(), &ro)
	if err != nil {
		f.t.Fatalf("Unable to unmarshal Patch")
	}
	unstructured.RemoveNestedField(ro, "status", "conditions")
	roBytes, err := json.Marshal(ro)
	if err != nil {
		f.t.Fatalf("Unable to marshal Patch")
	}
	return string(roBytes)
}

func (f *fixture) getPatchedRolloutAsObject(index int) *v1alpha1.Rollout {
	action := f.actionAt(index)
	patchAction, ok := action.(core.PatchAction)
	if !ok {
		f.t.Fatalf("Expected Patch action, not %s", action.GetVerb())
	}
	ro := v1alpha1.Rollout{}
	err := json.Unmarshal(patchAction.GetPatch(), &ro)
	if err != nil {
		panic(err)
	}
	return &ro
}

func (f *fixture) expectDeleteAnalysisRunAction(ar *v1alpha1.AnalysisRun) int {
	action := core.NewDeleteAction(schema.GroupVersionResource{Resource: "analysisruns"}, ar.Namespace, ar.Name)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectDeleteExperimentAction(ex *v1alpha1.Experiment) int {
	action := core.NewDeleteAction(schema.GroupVersionResource{Resource: "experiments"}, ex.Namespace, ex.Name)
	len := len(f.actions)
	f.actions = append(f.actions, action)
	return len
}

func (f *fixture) expectDeleteReplicaSetAction(rs *appsv1.ReplicaSet) int {
	action := core.NewDeleteAction(schema.GroupVersionResource{Resource: "replicasets"}, rs.Namespace, rs.Name)
	len := len(f.kubeactions)
	f.kubeactions = append(f.kubeactions, action)
	return len
}

func (f *fixture) getDeletedReplicaSet(index int) string { //nolint:unused
	action := f.kubeActionAt(index)
	deleteAction, ok := action.(core.DeleteAction)
	if !ok {
		assert.Fail(f.t, "Expected Delete action, not %s", action.GetVerb())
	}
	return deleteAction.GetName()
}

func (f *fixture) getDeletedAnalysisRun(index int) string {
	action := f.actionAt(index)
	deleteAction, ok := action.(core.DeleteAction)
	if !ok {
		assert.Fail(f.t, "Expected Delete action, not %s", action.GetVerb())
	}
	return deleteAction.GetName()
}

func (f *fixture) getDeletedExperiment(index int) string {
	action := f.actionAt(index)
	deleteAction, ok := action.(core.DeleteAction)
	if !ok {
		assert.Fail(f.t, "Expected Delete action, not %s", action.GetVerb())
	}
	return deleteAction.GetName()
}

func (f *fixture) getUpdatedPod(index int) *corev1.Pod {
	action := f.kubeActionAt(index)
	updateAction, ok := action.(core.UpdateAction)
	if !ok {
		assert.Fail(f.t, "Expected Update action, not %s", action.GetVerb())
	}
	obj := updateAction.GetObject()
	pod := &corev1.Pod{}
	converter := runtime.NewTestUnstructuredConverter(equality.Semantic)
	objMap, _ := converter.ToUnstructured(obj)
	runtime.NewTestUnstructuredConverter(equality.Semantic).FromUnstructured(objMap, pod)
	return pod
}

func (f *fixture) assertEvents(events []string) {
	f.t.Helper()
	assert.Equal(f.t, events, f.events)
}

func TestDontSyncRolloutsWithEmptyPodSelector(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "")
	activeSvc := newService("active", 80, nil, r)
	f.rolloutLister = append(f.rolloutLister, r)
	f.serviceLister = append(f.serviceLister, activeSvc)
	f.objects = append(f.objects, r)
	f.kubeobjects = append(f.kubeobjects, activeSvc)

	f.expectCreateReplicaSetAction(&appsv1.ReplicaSet{}) // sync 1: create RS
	f.expectUpdateRolloutStatusAction(r)                 // sync 1: update status
	f.expectGetRolloutAction(r)                          // re-seed between syncs
	f.expectPatchRolloutAction(r)                        // sync 2: patch status
	f.expectPatchReplicaSetAction(&appsv1.ReplicaSet{})  // sync 2: scale up RS
	f.runWithSyncs(getKey(r, t), 2)
}

func TestAdoptReplicaSet(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Status.Conditions = []v1alpha1.RolloutCondition{}
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	previewSvc := newService("preview", 80, nil, r)
	activeSvc := newService("active", 80, nil, r)

	rs := newReplicaSet(r, 1)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)
	f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

	updatedRolloutIndex := f.expectUpdateRolloutStatusAction(r) // update rollout progressing condition
	f.expectPatchServiceAction(previewSvc, "")
	f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))

	updatedRollout := f.getUpdatedRollout(updatedRolloutIndex)
	progressingCondition := conditions.GetRolloutCondition(updatedRollout.Status, v1alpha1.RolloutProgressing)
	assert.NotNil(t, progressingCondition)
	assert.Equal(t, fmt.Sprintf(conditions.FoundNewRSMessage, rs.Name), progressingCondition.Message)
	assert.Equal(t, conditions.FoundNewRSReason, progressingCondition.Reason)
}

func TestRequeueStuckRollout(t *testing.T) {
	//t.Skip("broken in the refactor")
	rollout := func(progressingConditionReason string, rolloutCompleted bool, rolloutPaused bool, progressDeadlineSeconds *int32) *v1alpha1.Rollout {
		r := newCanaryRollout("foo", 0, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
		r.Status.Conditions = nil
		r.Spec.ProgressDeadlineSeconds = progressDeadlineSeconds
		//r.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{}
		r.Generation = 123
		if rolloutPaused {
			r.Status.PauseConditions = []v1alpha1.PauseCondition{{
				Reason: v1alpha1.PauseReasonBlueGreenPause,
			}}
		}
		if rolloutCompleted {
			r.Status.ObservedGeneration = strconv.Itoa(int(r.Generation))
			r.Status.StableRS = "fakesha"
			r.Status.CurrentPodHash = "fakesha"
		}

		if progressingConditionReason != "" {
			lastUpdated := metav1.Time{
				Time: timeutil.MetaNow().Add(-10 * time.Second),
			}
			r.Status.Conditions = []v1alpha1.RolloutCondition{{
				Type:           v1alpha1.RolloutProgressing,
				Reason:         progressingConditionReason,
				LastUpdateTime: lastUpdated,
			}}
		}

		return r
	}

	tests := []struct {
		name               string
		rollout            *v1alpha1.Rollout
		requeueImmediately bool
		noRequeue          bool
	}{
		{
			name:      "No Progressing Condition",
			rollout:   rollout("", false, false, nil),
			noRequeue: true,
		},
		{
			name:      "Rollout Completed",
			rollout:   rollout(conditions.ReplicaSetUpdatedReason, true, false, nil),
			noRequeue: true,
		},
		{
			name:      "Rollout Timed out",
			rollout:   rollout(conditions.TimedOutReason, false, false, nil),
			noRequeue: true,
		},
		{
			name:      "Rollout Paused",
			rollout:   rollout(conditions.ReplicaSetUpdatedReason, false, true, nil),
			noRequeue: true,
		},
		{
			name:               "Less than a second",
			rollout:            rollout(conditions.ReplicaSetUpdatedReason, false, false, ptr.To[int32](10)),
			requeueImmediately: true,
		},
		{
			name:    "More than a second",
			rollout: rollout(conditions.ReplicaSetUpdatedReason, false, false, ptr.To[int32](20)),
		},
	}
	for i := range tests {
		test := tests[i]
		t.Run(test.name, func(t *testing.T) {
			savedRollout := test.rollout.DeepCopy()
			f := newFixture(t)
			defer f.Close()
			c, _, _ := f.newController(noResyncPeriodFunc)
			f.client.PrependReactor("*", "rollouts", func(action core.Action) (bool, runtime.Object, error) {
				savedRollout.DeepCopyInto(test.rollout)
				return true, savedRollout, nil
			})
			roCtx, err := c.newRolloutContext(test.rollout)
			assert.NoError(t, err)
			duration := roCtx.requeueStuckRollout(test.rollout.Status)
			if test.noRequeue {
				assert.Equal(t, time.Duration(-1), duration)
			} else if test.requeueImmediately {
				assert.Equal(t, time.Duration(0), duration)
			} else {
				assert.NotEqual(t, time.Duration(-1), duration)
				assert.NotEqual(t, time.Duration(0), duration)
			}
		})
	}
}

func TestSetReplicaToDefault(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Replicas = nil
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	f.expectUpdateRolloutStatusAction(r)          // sync 1: create RS and set Progressing condition, then exit early
	f.expectGetRolloutAction(r)                   // second reconciliation
	updateIndex := f.expectUpdateRolloutAction(r) // sync 2: default .spec.replicas, then exit early
	f.expectGetRolloutAction(r)                   // third reconciliation
	f.expectPatchRolloutAction(r)                 // sync 3: patch status
	f.expectCreateReplicaSetAction(&appsv1.ReplicaSet{})
	f.expectPatchReplicaSetAction(&appsv1.ReplicaSet{})
	f.runWithSyncs(getKey(r, t), 3)
	updatedRollout := f.getUpdatedRollout(updateIndex)
	assert.Equal(t, defaults.DefaultReplicas, *updatedRollout.Spec.Replicas)
}

func TestSyncHandlerLogsUnderlyingErrorFromNewRolloutContext(t *testing.T) {
	// When newRolloutContext returns (nil, err), syncHandler must include err in the log
	// line, and emit at Warn for benign 409 conflicts (the workqueue retries) and Error
	// for everything else.
	cases := []struct {
		name      string
		injectErr error
		wantLevel log.Level
		wantMsg   string
	}{
		{
			name: "conflict is logged at warn",
			injectErr: errors.NewConflict(
				schema.GroupResource{Group: "argoproj.io", Resource: "rollouts"},
				"foo",
				fmt.Errorf("the object has been modified; please apply your changes to the latest version and try again"),
			),
			wantLevel: log.WarnLevel,
			wantMsg:   "the object has been modified",
		},
		{
			name:      "non-conflict is logged at error",
			injectErr: fmt.Errorf("boom"),
			wantLevel: log.ErrorLevel,
			wantMsg:   "boom",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			defer f.Close()

			r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
			f.rolloutLister = append(f.rolloutLister, r)
			f.objects = append(f.objects, r)

			c, i, k8sI := f.newController(noResyncPeriodFunc)
			stopCh := make(chan struct{})
			defer close(stopCh)
			i.Start(stopCh)
			k8sI.Start(stopCh)
			assert.True(t, cache.WaitForCacheSync(stopCh, c.replicaSetSynced, c.rolloutsSynced))

			f.client.PrependReactor("update", "rollouts", func(action core.Action) (bool, runtime.Object, error) {
				if action.GetSubresource() == "status" {
					return true, nil, tc.injectErr
				}
				return false, nil, nil
			})

			hook := logtest.NewGlobal()
			defer hook.Reset()

			assert.Error(t, c.syncHandler(context.Background(), getKey(r, t)))

			var found *log.Entry
			for _, e := range hook.AllEntries() {
				if strings.HasPrefix(e.Message, "newRolloutContext returned nil") {
					found = e
					break
				}
			}
			if found == nil {
				t.Fatal("expected 'newRolloutContext returned nil' log entry, got none")
			}
			assert.Contains(t, found.Message, tc.wantMsg)
			assert.Equal(t, tc.wantLevel, found.Level)
		})
	}
}

// TestSwitchInvalidSpecMessage verifies message is updated when reason for InvalidSpec changes
func TestSwitchInvalidSpecMessage(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "")
	activeSvc := newService("active", 80, nil, r)
	r.Spec.Selector = &metav1.LabelSelector{}
	cond := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, conditions.RolloutSelectAllMessage)
	conditions.SetRolloutCondition(&r.Status, *cond)
	r.Status.Phase, r.Status.Message = rolloututil.CalculateRolloutPhase(r.Spec, r.Status)

	r.Spec.Selector = nil
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	f.kubeobjects = append(f.kubeobjects, activeSvc)
	f.serviceLister = append(f.serviceLister, activeSvc)

	patchIndex := f.expectPatchRolloutAction(r)
	//f.run(getKey(r, t))
	f.runExpectError(getKey(r, t), true)

	expectedPatchWithoutSub := `{
		"status": {
			"conditions": [%s,%s],
			"message": "%s: %s"
		}
	}`
	errmsg := "The Rollout \"foo\" is invalid: spec.selector: Required value: Rollout has missing field '.spec.selector'"
	_, progressingCond := newProgressingCondition(conditions.ReplicaSetUpdatedReason, r, "")
	invalidSpecCond := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, errmsg)
	invalidSpecBytes, _ := json.Marshal(invalidSpecCond)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutSub, progressingCond, string(invalidSpecBytes), conditions.InvalidSpecReason, strings.ReplaceAll(errmsg, "\"", "\\\""))

	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r, expectedPatch), patch)
}

func TestInvalidWorkloadRef(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Selector = nil
	r.Spec.Template = corev1.PodTemplateSpec{}
	r.Spec.WorkloadRef = &v1alpha1.ObjectRef{
		Kind: "Error",
	}

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	patchIndex := f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))

	expectedPatchWithoutSub := `{
		"status": {
			"conditions": [%s,%s],
			"message": "%s: %s",
			"phase": "Degraded"
		}
	}`
	errmsg := "The Rollout \"foo\" is invalid: not found"
	_, progressingCond := newProgressingCondition(conditions.ReplicaSetUpdatedReason, r, "")
	invalidSpecCond := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, errmsg)
	invalidSpecBytes, _ := json.Marshal(invalidSpecCond)
	expectedPatch := fmt.Sprintf(expectedPatchWithoutSub, progressingCond, string(invalidSpecBytes), conditions.InvalidSpecReason, strings.ReplaceAll(errmsg, "\"", "\\\""))

	patch := f.getPatchedRollout(patchIndex)
	assert.JSONEq(t, calculatePatch(r, expectedPatch), patch)
}

// TestPodTemplateHashEquivalence verifies the hash is computed consistently when there are slight
// variations made to the pod template in equivalent ways.
func TestPodTemplateHashEquivalence(t *testing.T) {
	var err error
	// NOTE: This test will fail on every k8s library upgrade.
	// To fix it, update expectedReplicaSetName to match the new hash.
	expectedReplicaSetName := "guestbook-6f496f9f78"

	r1 := newBlueGreenRollout("guestbook", 1, nil, "active", "")
	r1Resources := `
limits:
  cpu: 2000m
  memory: 8192M
requests:
  cpu: 150m
  memory: 8192M
`
	err = yaml.Unmarshal([]byte(r1Resources), &r1.Spec.Template.Spec.Containers[0].Resources)
	assert.NoError(t, err)

	r2 := newBlueGreenRollout("guestbook", 1, nil, "active", "")
	r2Resources := `
  limits:
    cpu: '2'
    memory: 8192M
  requests:
    cpu: 0.15
    memory: 8192M
`
	err = yaml.Unmarshal([]byte(r2Resources), &r2.Spec.Template.Spec.Containers[0].Resources)
	assert.NoError(t, err)

	for _, r := range []*v1alpha1.Rollout{r1, r2} {
		f := newFixture(t)
		activeSvc := newService("active", 80, nil, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc)
		f.rolloutLister = append(f.rolloutLister, r)
		f.serviceLister = append(f.serviceLister, activeSvc)
		f.objects = append(f.objects, r)

		rs := newReplicaSet(r, 1)
		rsIdx := f.expectCreateReplicaSetAction(rs) // sync 1: create RS
		f.expectUpdateRolloutStatusAction(r)        // sync 1: update status
		f.expectGetRolloutAction(r)                 // re-seed between syncs
		f.expectPatchRolloutAction(r)               // sync 2: patch status
		f.runWithSyncs(getKey(r, t), 2)
		rs = f.getCreatedReplicaSet(rsIdx)
		assert.Equal(t, expectedReplicaSetName, rs.Name)
		f.Close()
	}
}

func TestNoReconcileForDeletedRollout(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newRollout("foo", 1, nil, nil)
	now := metav1.Now()
	r.DeletionTimestamp = &now

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	f.run(getKey(r, t))
}

// TestComputeHashChangeTolerationBlueGreen verifies that we can tolerate a change in
// controller.ComputeHash() for the blue-green strategy and do not redeploy any replicasets
func TestComputeHashChangeTolerationBlueGreen(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newBlueGreenRollout("foo", 1, nil, "active", "")
	r.Status.CurrentPodHash = "fakepodhash"
	r.Status.StableRS = "fakepodhash"
	r.Status.AvailableReplicas = 1
	r.Status.ReadyReplicas = 1
	r.Status.BlueGreen.ActiveSelector = "fakepodhash"
	r.Status.ObservedGeneration = "122"
	r.Status.Duration.CompletionStatus = ptr.To(v1alpha1.CompletionStatusPromoted)
	r.Status.Duration.FinishedAt = ptr.To(timeutil.MetaNow())
	rs := newReplicaSet(r, 1)
	rs.Name = "foo-fakepodhash"
	rs.Status.AvailableReplicas = 1
	rs.Status.ReadyReplicas = 1
	rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] = "fakepodhash"

	selector := metav1.LabelSelector{
		MatchLabels: map[string]string{
			v1alpha1.DefaultRolloutUniqueLabelKey: "fakepodhash",
			"foo":                                 "bar",
		},
	}
	r.Status.Selector = metav1.FormatLabelSelector(&selector)
	rs.Spec.Selector = &selector
	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r.Status, availableCondition)
	progressingCondition, _ := newProgressingCondition(conditions.ReplicaSetUpdatedReason, rs, "")
	conditions.SetRolloutCondition(&r.Status, progressingCondition)
	completedCondition, _ := newCompletedCondition(true)
	conditions.SetRolloutCondition(&r.Status, completedCondition)
	r.Status.Phase, r.Status.Message = rolloututil.CalculateRolloutPhase(r.Spec, r.Status)

	podTemplate := corev1.PodTemplate{
		Template: rs.Spec.Template,
	}
	corev1defaults.SetObjectDefaults_PodTemplate(&podTemplate)
	rs.Spec.Template = podTemplate.Template

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	activeSvc := newService("active", 80, selector.MatchLabels, r)

	f.kubeobjects = append(f.kubeobjects, activeSvc, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)
	f.serviceLister = append(f.serviceLister, activeSvc)

	patchIndex := f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))
	expectedPatch := `{"status":{"observedGeneration":"123"}}`
	patch := f.getPatchedRollout(patchIndex)
	assert.Equal(t, expectedPatch, patch)
}

// TestComputeHashChangeTolerationCanary verifies that we can tolerate a change in
// controller.ComputeHash() for the canary strategy and do not redeploy any replicasets
func TestComputeHashChangeTolerationCanary(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))

	r.Status.CurrentPodHash = "fakepodhash"
	r.Status.StableRS = "fakepodhash"
	r.Status.AvailableReplicas = 1
	r.Status.ReadyReplicas = 1
	r.Status.ObservedGeneration = "122"
	r.Status.Duration.CompletionStatus = ptr.To(v1alpha1.CompletionStatusPromoted)
	r.Status.Duration.FinishedAt = ptr.To(timeutil.MetaNow())
	rs := newReplicaSet(r, 1)
	rs.Name = "foo-fakepodhash"
	rs.Status.AvailableReplicas = 1
	rs.Status.ReadyReplicas = 1
	rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] = "fakepodhash"
	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r.Status, availableCondition)
	progressingCondition, _ := newProgressingCondition(conditions.ReplicaSetUpdatedReason, rs, "")
	conditions.SetRolloutCondition(&r.Status, progressingCondition)
	completedCondition, _ := newCompletedCondition(true)
	conditions.SetRolloutCondition(&r.Status, completedCondition)

	podTemplate := corev1.PodTemplate{
		Template: rs.Spec.Template,
	}
	corev1defaults.SetObjectDefaults_PodTemplate(&podTemplate)
	rs.Spec.Template = podTemplate.Template

	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	f.kubeobjects = append(f.kubeobjects, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)

	patchIndex := f.expectPatchRolloutAction(r)
	f.run(getKey(r, t))
	expectedPatch := `{"status":{"observedGeneration":"123"}}`
	patch := f.getPatchedRollout(patchIndex)
	assert.Equal(t, expectedPatch, patch)
}

func TestSwitchBlueGreenToCanary(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	activeSvc := newService("active", 80, nil, r)
	rs := newReplicaSetWithStatus(r, 1, 1)
	rsPodHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r = updateBlueGreenRolloutStatus(r, "", rsPodHash, rsPodHash, 1, 1, 1, 1, false, true, true)
	// StableRS is set to avoid running the migration code. When .status.canary.stableRS is removed, the line below can be deleted
	//r.Status.Canary.StableRS = rsPodHash
	r.Spec.Strategy.BlueGreen = nil
	r.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{
		Steps: []v1alpha1.CanaryStep{{
			SetWeight: int32Ptr(1),
		}},
	}

	f.rolloutLister = append(f.rolloutLister, r)
	f.kubeobjects = append(f.kubeobjects, rs, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs)

	i := f.expectPatchRolloutAction(r)
	f.objects = append(f.objects, r)
	f.run(getKey(r, t))
	patch := f.getPatchedRollout(i)

	// The controller emits conditions in the order [Available, Completed, Progressing]
	// because the Progressing condition is rewritten (and re-appended) this reconcile.
	_, availableCondition := newAvailableCondition(true)
	_, completedCondition := newCompletedCondition(true)
	_, progressingCondition := newProgressingCondition(conditions.ReplicaSetUpdatedReason, rs, "")
	expectedPatch := fmt.Sprintf(`{
			"status": {
				"blueGreen": {
					"activeSelector": null
				},
				"conditions": [%s, %s, %s],
				"currentStepIndex": 1,
				"currentStepHash": "%s",
				"selector": "foo=bar"
			}
		}`, availableCondition, completedCondition, progressingCondition, conditions.ComputeStepHash(r))
	assert.JSONEq(t, calculatePatch(r, expectedPatch), patch)
	f.metricsRecorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
}

func newInvalidSpecCondition(reason string, resourceObj runtime.Object, optionalMessage string) (v1alpha1.RolloutCondition, string) {
	status := corev1.ConditionTrue
	msg := ""
	if optionalMessage != "" {
		msg = optionalMessage
	}

	condition := v1alpha1.RolloutCondition{
		LastTransitionTime: timeutil.MetaNow(),
		LastUpdateTime:     timeutil.MetaNow(),
		Message:            msg,
		Reason:             reason,
		Status:             status,
		Type:               v1alpha1.InvalidSpec,
	}
	conditionBytes, err := json.Marshal(condition)
	if err != nil {
		panic(err)
	}
	return condition, string(conditionBytes)
}

func TestGetReferencedAnalyses(t *testing.T) {
	//f := newFixture(t)

	rolloutAnalysisFail := v1alpha1.RolloutAnalysis{
		Templates: []v1alpha1.AnalysisTemplateRef{{
			TemplateName: "does-not-exist",
			ClusterScope: ptr.To(false),
		}},
	}

	t.Run("blueGreen pre-promotion analysis - fail", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		r := newBlueGreenRollout("rollout", 1, nil, "active-service", "preview-service")
		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.objects = append(f.objects, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.rolloutLister = append(f.rolloutLister, r)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
		r.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &rolloutAnalysisFail
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NotNil(t, err)
		assert.Nil(t, roCtx)
		msg := "spec.strategy.blueGreen.prePromotionAnalysis.templates: Invalid value: \"does-not-exist\": AnalysisTemplate 'does-not-exist' not found"
		assert.Equal(t, msg, err.Error())
	})

	t.Run("blueGreen post-promotion analysis - fail", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		r := newBlueGreenRollout("rollout", 1, nil, "active-service", "preview-service")
		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.objects = append(f.objects, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.rolloutLister = append(f.rolloutLister, r)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
		r.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &rolloutAnalysisFail
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NotNil(t, err)
		assert.Nil(t, roCtx)
		msg := "spec.strategy.blueGreen.postPromotionAnalysis.templates: Invalid value: \"does-not-exist\": AnalysisTemplate 'does-not-exist' not found"
		assert.Equal(t, msg, err.Error())
	})

	t.Run("canary analysis - fail", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		r := newCanaryRollout("rollout-canary", 1, nil, nil, int32Ptr(0), intstr.FromInt(0), intstr.FromInt(1))
		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.objects = append(f.objects, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.rolloutLister = append(f.rolloutLister, r)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
		r.Spec.Strategy.Canary.Analysis = &v1alpha1.RolloutAnalysisBackground{
			RolloutAnalysis: rolloutAnalysisFail,
		}
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NotNil(t, err)
		assert.Nil(t, roCtx)
		msg := "spec.strategy.canary.analysis.templates: Invalid value: \"does-not-exist\": AnalysisTemplate 'does-not-exist' not found"
		assert.Equal(t, msg, err.Error())
	})

	t.Run("canary step analysis - fail", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()
		canarySteps := []v1alpha1.CanaryStep{{
			Analysis: &rolloutAnalysisFail,
		}}
		r := newCanaryRollout("rollout-canary", 1, nil, canarySteps, int32Ptr(0), intstr.FromInt(0), intstr.FromInt(1))
		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.objects = append(f.objects, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.rolloutLister = append(f.rolloutLister, r)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NotNil(t, err)
		assert.Nil(t, roCtx)
		msg := "spec.strategy.canary.steps[0].analysis.templates: Invalid value: \"does-not-exist\": AnalysisTemplate 'does-not-exist' not found"
		assert.Equal(t, msg, err.Error())
	})
}

// TestNewRolloutContextALBStatusNotAliased ensures newStatus does not alias the ALB status
// of the rollout it was built from. Traffic routers mutate newStatus.ALB/ALBs in place
// (e.g. ALB VerifyWeight); if those objects are shared with rollout.Status, the mutation is
// visible on both sides of the diff in persistRolloutStatus, so target group updates are
// never patched and the persisted ALB status stays frozen at its initial value
// (https://github.com/argoproj/argo-rollouts/issues/3673).
func TestNewRolloutContextALBStatusNotAliased(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Status.ALB = &v1alpha1.ALBStatus{Ingress: "ingress"}
	r.Status.ALBs = []v1alpha1.ALBStatus{{Ingress: "ingress"}}
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	c, _, _ := f.newController(noResyncPeriodFunc)
	roCtx, err := c.newRolloutContext(r)
	assert.NoError(t, err)

	roCtx.newStatus.ALB.CanaryTargetGroup.Name = "canary-tg"
	roCtx.newStatus.ALBs[0].CanaryTargetGroup.Name = "canary-tg"
	assert.Empty(t, r.Status.ALB.CanaryTargetGroup.Name)
	assert.Empty(t, r.Status.ALBs[0].CanaryTargetGroup.Name)
}

func TestGetReferencedClusterAnalysisTemplate(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newBlueGreenRollout("rollout", 1, nil, "active-service", "preview-service")
	roAnalysisTemplate := &v1alpha1.RolloutAnalysis{
		Templates: []v1alpha1.AnalysisTemplateRef{{
			TemplateName: "cluster-analysis-template-name",
			ClusterScope: ptr.To(true),
		}},
	}
	activeSvc := newService("active-service", 80, nil, r)
	previewSvc := newService("preview-service", 80, nil, r)
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

	t.Run("get referenced analysisTemplate - fail", func(t *testing.T) {
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedAnalysisTemplates(r, roAnalysisTemplate, validation.PrePromotionAnalysis, 0)
		expectedErr := field.Invalid(validation.GetAnalysisTemplateWithTypeFieldPath(validation.PrePromotionAnalysis, 0), roAnalysisTemplate.Templates[0].TemplateName, "ClusterAnalysisTemplate 'cluster-analysis-template-name' not found")
		assert.Equal(t, expectedErr.Error(), err.Error())
	})

	t.Run("get referenced analysisTemplate - success", func(t *testing.T) {
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplate("cluster-analysis-template-name", "cluster-example"))
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedAnalysisTemplates(r, roAnalysisTemplate, validation.PrePromotionAnalysis, 0)
		assert.NoError(t, err)
	})
}

func TestGetInnerReferencedAnalysisTemplate(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newBlueGreenRollout("rollout", 1, nil, "active-service", "preview-service")
	roAnalysisTemplate := &v1alpha1.RolloutAnalysis{
		Templates: []v1alpha1.AnalysisTemplateRef{{
			TemplateName: "first-cluster-analysis-template-name",
			ClusterScope: ptr.To(true),
		}},
	}
	f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplateWithAnalysisRefs("first-cluster-analysis-template-name", "second-cluster-analysis-template-name", "third-cluster-analysis-template-name"))
	activeSvc := newService("active-service", 80, nil, r)
	previewSvc := newService("preview-service", 80, nil, r)
	f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
	f.objects = append(f.objects, r)
	f.rolloutLister = append(f.rolloutLister, r)

	t.Run("get inner referenced analysisTemplate - fail", func(t *testing.T) {
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedAnalysisTemplates(r, roAnalysisTemplate, validation.PrePromotionAnalysis, 0)
		expectedErr := field.Invalid(field.NewPath("spec", "templates"), "second-cluster-analysis-template-name", "ClusterAnalysisTemplate 'second-cluster-analysis-template-name' not found")
		assert.Error(t, err)
		assert.Equal(t, expectedErr.Error(), err.Error())
	})

	t.Run("get inner referenced analysisTemplate second level - fail", func(t *testing.T) {
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplate("second-cluster-analysis-template-name", "cluster-example"))
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplateWithAnalysisRefs("third-cluster-analysis-template-name", "fourth-cluster-analysis-template-name"))
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedAnalysisTemplates(r, roAnalysisTemplate, validation.PrePromotionAnalysis, 0)
		expectedErr := field.Invalid(field.NewPath("spec", "templates"), "fourth-cluster-analysis-template-name", "ClusterAnalysisTemplate 'fourth-cluster-analysis-template-name' not found")
		assert.Error(t, err)
		assert.Equal(t, expectedErr.Error(), err.Error())
	})

	t.Run("get inner referenced analysisTemplate - success", func(t *testing.T) {
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplate("second-cluster-analysis-template-name", "cluster-example"))
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplateWithAnalysisRefs("third-cluster-analysis-template-name", "fourth-cluster-analysis-template-name"))
		f.clusterAnalysisTemplateLister = append(f.clusterAnalysisTemplateLister, clusterAnalysisTemplate("fourth-cluster-analysis-template-name", "cluster-example"))
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedAnalysisTemplates(r, roAnalysisTemplate, validation.PrePromotionAnalysis, 0)
		assert.NoError(t, err)
	})
}

func TestGetReferencedIngressesALB(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		ALB: &v1alpha1.ALBTrafficRouting{
			Ingress: "alb-ingress-name",
		},
	}
	r.Namespace = metav1.NamespaceDefault
	stableSvc := newService("stable", 80, nil, r)
	canarySvc := newService("canary", 80, nil, r)
	r.Spec.Strategy.Canary.StableService = stableSvc.Name
	r.Spec.Strategy.Canary.CanaryService = canarySvc.Name
	f.kubeobjects = append(f.kubeobjects, stableSvc, canarySvc)
	f.serviceLister = append(f.serviceLister, stableSvc, canarySvc)
	f.objects = append(f.objects, r)
	f.rolloutLister = append(f.rolloutLister, r)

	t.Run("get referenced ALB ingress - fail", func(t *testing.T) {
		c, _, _ := f.newController(noResyncPeriodFunc)
		_, err := c.newRolloutContext(r)
		assert.Error(t, err)
	})

	t.Run("get referenced ALB ingress - success", func(t *testing.T) {
		ingress := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "alb-ingress-name",
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "stable",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingress))
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		i, err := roCtx.getReferencedIngresses()
		assert.NoError(t, err)
		assert.NotNil(t, i)
	})
}

func TestGetReferencedIngressesALBMultiIngress(t *testing.T) {
	primaryIngress := "alb-ingress-name"
	addIngress := "alb-ingress-additional"
	ingresses := []string{primaryIngress, addIngress}
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		ALB: &v1alpha1.ALBTrafficRouting{
			Ingresses: ingresses,
		},
	}
	r.Namespace = metav1.NamespaceDefault
	defer f.Close()

	tests := []struct {
		name        string
		ingresses   []*ingressutil.Ingress
		expectedErr *field.Error
	}{
		{
			"get referenced ALB ingress - fail first ingress when both missing",
			[]*ingressutil.Ingress{},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "alb", "ingresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", primaryIngress)),
		},
		{
			"get referenced ALB ingress - fail on primary when additional present",
			[]*ingressutil.Ingress{
				ingressutil.NewLegacyIngress(&extensionsv1beta1.Ingress{
					ObjectMeta: metav1.ObjectMeta{
						Name:      addIngress,
						Namespace: metav1.NamespaceDefault,
					},
				}),
			},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "alb", "ingresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", primaryIngress)),
		},
		{
			"get referenced ALB ingress - fail on secondary when only secondary missing",
			[]*ingressutil.Ingress{
				ingressutil.NewLegacyIngress(&extensionsv1beta1.Ingress{
					ObjectMeta: metav1.ObjectMeta{
						Name:      primaryIngress,
						Namespace: metav1.NamespaceDefault,
					},
				}),
			},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "alb", "ingresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", addIngress)),
		},
	}

	//TODO: cleanup expectedErr
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// clear fixture
			f.ingressLister = []*ingressutil.Ingress{}
			for _, ing := range test.ingresses {
				f.ingressLister = append(f.ingressLister, ing)
			}
			c, _, _ := f.newController(noResyncPeriodFunc)
			_, err := c.newRolloutContext(r)
			assert.Error(t, err)
			//_, err = roCtx.getReferencedIngresses()
			//assert.Equal(t, test.expectedErr.Error(), err.Error())
		})
	}

	t.Run("get referenced ALB ingress - success", func(t *testing.T) {
		// clear fixture
		f.ingressLister = []*ingressutil.Ingress{}
		ingress := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      primaryIngress,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "active-service",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		ingressAdditional := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      addIngress,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "active-service",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingress))
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingressAdditional))
		f.kubeobjects = append(f.objects, ingress, ingressAdditional)

		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		r.Spec.Strategy.Canary.CanaryService = previewSvc.Name
		r.Spec.Strategy.Canary.StableService = activeSvc.Name

		f.rolloutLister = append(f.rolloutLister, r)
		f.objects = append(f.objects, r)

		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		ingresses, err := roCtx.getReferencedIngresses()
		assert.NoError(t, err)
		assert.Len(t, *ingresses, 2, "Should find the main ingress and the additional ingress")
	})
}

func TestGetReferencedIngressesNginx(t *testing.T) {
	primaryIngress := "nginx-ingress-name"
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		Nginx: &v1alpha1.NginxTrafficRouting{
			StableIngress: "nginx-ingress-name",
		},
	}
	r.Namespace = metav1.NamespaceDefault
	defer f.Close()

	t.Run("get referenced Nginx ingress - fail", func(t *testing.T) {
		// clear fixture
		f.ingressLister = []*ingressutil.Ingress{}
		c, _, _ := f.newController(noResyncPeriodFunc)
		_, err := c.newRolloutContext(r)
		assert.Error(t, err)
	})

	t.Run("get referenced Nginx ingress - success", func(t *testing.T) {
		// clear fixture
		f.ingressLister = []*ingressutil.Ingress{}
		ingress := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      primaryIngress,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "active-service",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingress))
		f.kubeobjects = append(f.kubeobjects, ingress)

		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		r.Spec.Strategy.Canary.CanaryService = previewSvc.Name
		r.Spec.Strategy.Canary.StableService = activeSvc.Name

		f.rolloutLister = append(f.rolloutLister, r)
		f.objects = append(f.objects, r)

		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		_, err = roCtx.getReferencedIngresses()
		assert.NoError(t, err)
	})
}
func TestGetReferencedIngressesNginxMultiIngress(t *testing.T) {
	primaryIngress := "nginx-ingress-name"
	addIngress := "nginx-ingress-additional"
	ingresses := []string{primaryIngress, addIngress}
	f := newFixture(t)
	defer f.Close()
	r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		Nginx: &v1alpha1.NginxTrafficRouting{
			StableIngresses: ingresses,
		},
	}
	r.Namespace = metav1.NamespaceDefault
	defer f.Close()

	tests := []struct {
		name        string
		ingresses   []*ingressutil.Ingress
		expectedErr *field.Error
	}{
		{
			"get referenced Nginx ingress - fail first ingress when both missing",
			[]*ingressutil.Ingress{},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "nginx", "StableIngresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", primaryIngress)),
		},
		{
			"get referenced Nginx ingress - fail on primary when additional present",
			[]*ingressutil.Ingress{
				ingressutil.NewLegacyIngress(&extensionsv1beta1.Ingress{
					ObjectMeta: metav1.ObjectMeta{
						Name:      addIngress,
						Namespace: metav1.NamespaceDefault,
					},
				}),
			},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "nginx", "StableIngresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", primaryIngress)),
		},
		{
			"get referenced Nginx ingress - fail on secondary when only secondary missing",
			[]*ingressutil.Ingress{
				ingressutil.NewLegacyIngress(&extensionsv1beta1.Ingress{
					ObjectMeta: metav1.ObjectMeta{
						Name:      primaryIngress,
						Namespace: metav1.NamespaceDefault,
					},
				}),
			},
			field.Invalid(field.NewPath("spec", "strategy", "canary", "trafficRouting", "nginx", "StableIngresses"), ingresses, fmt.Sprintf("ingress.extensions \"%s\" not found", addIngress)),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// clear fixture
			f.ingressLister = []*ingressutil.Ingress{}
			for _, ing := range test.ingresses {
				f.ingressLister = append(f.ingressLister, ing)
			}
			c, _, _ := f.newController(noResyncPeriodFunc)
			_, err := c.newRolloutContext(r)
			assert.Error(t, err)
		})
	}

	t.Run("get referenced Nginx ingress - success", func(t *testing.T) {
		// clear fixture
		f.ingressLister = []*ingressutil.Ingress{}
		ingress := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      primaryIngress,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "active-service",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		ingressAdditional := &extensionsv1beta1.Ingress{
			ObjectMeta: metav1.ObjectMeta{
				Name:      addIngress,
				Namespace: metav1.NamespaceDefault,
			},
			Spec: extensionsv1beta1.IngressSpec{
				IngressClassName: ptr.To[string]("alb"),
				Backend: &extensionsv1beta1.IngressBackend{
					ServiceName: "active-service",
					ServicePort: intstr.IntOrString{IntVal: 80},
				},
				Rules: []extensionsv1beta1.IngressRule{
					{
						Host: "example.com",
						IngressRuleValue: extensionsv1beta1.IngressRuleValue{
							HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
								Paths: []extensionsv1beta1.HTTPIngressPath{{
									Path:     "",
									PathType: nil,
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "active-service",
										ServicePort: intstr.IntOrString{IntVal: 80},
									},
								},
								},
							},
						},
					},
				},
			},
		}
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingress))
		f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ingressAdditional))
		f.kubeobjects = append(f.kubeobjects, ingress, ingressAdditional)

		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		r.Spec.Strategy.Canary.CanaryService = previewSvc.Name
		r.Spec.Strategy.Canary.StableService = activeSvc.Name

		f.objects = append(f.objects, r)

		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		ingresses, err := roCtx.getReferencedIngresses()
		assert.NoError(t, err)
		assert.Len(t, *ingresses, 2, "Should find the main ingress and the additional ingress")
	})
}

func TestGetReferencedAppMeshResources(t *testing.T) {
	r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		AppMesh: &v1alpha1.AppMeshTrafficRouting{
			VirtualService: &v1alpha1.AppMeshVirtualService{
				Name:   "mysvc",
				Routes: []string{"primary"},
			},
			VirtualNodeGroup: &v1alpha1.AppMeshVirtualNodeGroup{
				CanaryVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{
					Name: "mysvc-canary-vn",
				},
				StableVirtualNodeRef: &v1alpha1.AppMeshVirtualNodeReference{
					Name: "mysvc-stable-vn",
				},
			},
		},
	}
	r.Namespace = "default"

	t.Run("should return error when virtual-service is not defined on rollout", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		c, _, _ := f.newController(noResyncPeriodFunc)
		rCopy := r.DeepCopy()
		rCopy.Spec.Strategy.Canary.TrafficRouting.AppMesh.VirtualService = nil
		_, err := c.newRolloutContext(rCopy)
		assert.Error(t, err)
	})

	t.Run("should return error when virtual-service is not-found", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		c, _, _ := f.newController(noResyncPeriodFunc)
		_, err := c.newRolloutContext(r)
		assert.Error(t, err)
	})

	t.Run("should return error when virtual-router is not-found", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		vsvc := `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: mysvc
  namespace: default
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: mysvc-vrouter
`
		uVsvc := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
		f.objects = append(f.objects, uVsvc)
		c, _, _ := f.newController(noResyncPeriodFunc)
		_, err := c.newRolloutContext(r)
		assert.Error(t, err)
	})

	t.Run("get referenced App Mesh - success", func(t *testing.T) {
		f := newFixture(t)
		defer f.Close()

		vsvc := `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: mysvc
  namespace: default
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: mysvc-vrouter
`

		vrouter := `
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: mysvc-vrouter
  namespace: default
spec:
  listeners:
    - portMapping:
        port: 8080
        protocol: http
  routes:
    - name: primary
      httpRoute:
        match:
          prefix: /
        action:
          weightedTargets:
            - virtualNodeRef:
                name: mysvc-canary-vn
              weight: 0
            - virtualNodeRef:
                name: mysvc-stable-vn
              weight: 100
`
		r := r.DeepCopy()
		activeSvc := newService("active-service", 80, nil, r)
		previewSvc := newService("preview-service", 80, nil, r)
		f.kubeobjects = append(f.kubeobjects, activeSvc, previewSvc)
		f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)

		r.Spec.Strategy.Canary.CanaryService = previewSvc.Name
		r.Spec.Strategy.Canary.StableService = activeSvc.Name

		uVsvc := unstructuredutil.StrToUnstructuredUnsafe(vsvc)
		uVrouter := unstructuredutil.StrToUnstructuredUnsafe(vrouter)
		f.objects = append(f.objects, uVsvc, uVrouter)
		f.rolloutLister = append(f.rolloutLister, r)
		f.objects = append(f.objects, r)
		c, _, _ := f.newController(noResyncPeriodFunc)
		roCtx, err := c.newRolloutContext(r)
		assert.NoError(t, err)
		refRsources, err := roCtx.getRolloutReferencedResources()
		assert.NoError(t, err)
		assert.Len(t, refRsources.AppMeshResources, 1)
		assert.Equal(t, refRsources.AppMeshResources[0].GetKind(), "VirtualRouter")
	})

}

func TestGetAmbassadorMappings(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)
	schema := runtime.NewScheme()
	c.dynamicclientset = dynamicfake.NewSimpleDynamicClient(schema)

	t.Run("will get mappings successfully", func(t *testing.T) {
		// given
		t.Parallel()
		r := newCanaryRollout("rollout", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
		r.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			Ambassador: &v1alpha1.AmbassadorTrafficRouting{
				Mappings: []string{"some-mapping"},
			},
		}
		r.Namespace = metav1.NamespaceDefault
		_, err := c.newRolloutContext(r)
		assert.Error(t, err)

		//// when
		//_, err = roCtx.getAmbassadorMappings()
		//
		//// then
		//assert.Error(t, err)
	})
}

func TestRolloutStrategyNotSet(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newBlueGreenRollout("foo", 1, nil, "active", "preview")
	r.Spec.Strategy.BlueGreen = nil
	r.Status.Conditions = []v1alpha1.RolloutCondition{}
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)
	previewSvc := newService("preview", 80, nil, r)
	activeSvc := newService("active", 80, nil, r)

	rs := newReplicaSet(r, 1)
	f.kubeobjects = append(f.kubeobjects, previewSvc, activeSvc, rs)
	f.replicaSetLister = append(f.replicaSetLister, rs)
	f.serviceLister = append(f.serviceLister, previewSvc, activeSvc)

	patchIndex := f.expectPatchRolloutAction(r)
	f.runExpectError(getKey(r, t), true)
	patchedRollout := f.getPatchedRollout(patchIndex)
	assert.Contains(t, patchedRollout, `Rollout has missing field '.spec.strategy.canary or .spec.strategy.blueGreen'`)
}

func TestSyncHandlerStaleCacheGuard(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newCanaryRollout("foo", 10, nil, nil, int32Ptr(0), intstr.FromInt(1), intstr.FromInt(0))
	r.ResourceVersion = "100"
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	c, _, _ := f.newController(noResyncPeriodFunc)
	roKey := getKey(r, t)
	c.rolloutVersionTracker.Record(roKey, "200")

	err := c.syncHandler(context.Background(), roKey)
	assert.ErrorIs(t, err, controllerutil.StaleCacheError)
}

func TestRun(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	// make sure we can start and top the controller
	c, _, _ := f.newController(noResyncPeriodFunc)
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()
	go func() {
		time.Sleep(1000 * time.Millisecond)
		c.rolloutWorkqueue.ShutDownWithDrain()
		cancel()
	}()
	c.Run(ctx, 1)
}

func TestDuplicateEphemeralMetadataWarningEvent(t *testing.T) {
	tests := []struct {
		name             string
		canaryLabels     map[string]string
		expectedWarnings int
	}{
		{name: "duplicate key emits warning event", canaryLabels: map[string]string{"role": "canary"}, expectedWarnings: 1},
		{name: "distinct keys emit no warning event", canaryLabels: map[string]string{"other": "canary"}, expectedWarnings: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			defer f.Close()

			r := newCanaryRollout("foo", 10, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
			r.Status.CurrentPodHash = ""
			r.Status.Duration = nil
			r.Spec.Template.Labels["role"] = "stable"
			r.Spec.Strategy.Canary.CanaryMetadata = &v1alpha1.PodTemplateMetadata{Labels: tt.canaryLabels}
			f.rolloutLister = append(f.rolloutLister, r)
			f.objects = append(f.objects, r)

			rs := newReplicaSet(r, 1)
			f.expectCreateReplicaSetAction(rs)   // sync 1: create RS
			f.expectUpdateRolloutStatusAction(r) // sync 1: update status
			f.expectGetRolloutAction(r)          // re-seed between syncs
			f.expectPatchRolloutAction(r)        // sync 2: patch status
			f.expectPatchReplicaSetAction(rs)    // sync 2: scale up rs
			f.runWithSyncs(getKey(r, t), 2)

			warningEvents := 0
			for _, e := range f.events {
				if e == conditions.DuplicateEphemeralMetadataReason {
					warningEvents++
				}
			}
			// the warning must be emitted exactly once per generation, not once per reconcile
			assert.Equal(t, tt.expectedWarnings, warningEvents)
		})
	}
}

// TestRequeueStuckRolloutBackoff verifies that a rollout stuck past its progress deadline is requeued
// with a delay that grows exponentially (1ms doubling to a 10s cap) instead of re-enqueueing every ~1ms forever, and that the
// backoff resets once the rollout leaves the stuck state.
func TestRequeueStuckRolloutBackoff(t *testing.T) {
	f := newFixture(t)
	defer f.Close()
	c, _, _ := f.newController(noResyncPeriodFunc)

	r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(0), intstr.FromInt(1))
	r.Spec.ProgressDeadlineSeconds = ptr.To[int32](10)
	r.Status.Conditions = []v1alpha1.RolloutCondition{{
		Type:           v1alpha1.RolloutProgressing,
		Reason:         conditions.ReplicaSetUpdatedReason,
		LastUpdateTime: metav1.Time{Time: timeutil.MetaNow().Add(-time.Minute)},
	}}

	saved := r.DeepCopy()
	f.client.PrependReactor("*", "rollouts", func(action core.Action) (bool, runtime.Object, error) {
		return true, saved.DeepCopy(), nil
	})
	var delays []time.Duration
	c.enqueueRolloutAfter = func(obj any, d time.Duration) { delays = append(delays, d) }
	roCtx, err := c.newRolloutContext(r)
	assert.NoError(t, err)

	for i := 0; i < 20; i++ {
		assert.Equal(t, time.Duration(0), roCtx.requeueStuckRollout(r.Status))
	}
	assert.Len(t, delays, 20)
	assert.Equal(t, time.Millisecond, delays[0])
	for i := 1; i < len(delays); i++ {
		assert.Equal(t, min(2*delays[i-1], 10*time.Second), delays[i], "delay %d", i)
	}
	assert.Equal(t, 10*time.Second, delays[len(delays)-1])

	// Leaving the stuck state (paused here) resets the backoff.
	roCtx.rollout.Spec.Paused = true
	assert.Equal(t, time.Duration(-1), roCtx.requeueStuckRollout(r.Status))
	roCtx.rollout.Spec.Paused = false

	delays = nil
	assert.Equal(t, time.Duration(0), roCtx.requeueStuckRollout(r.Status))
	assert.Equal(t, []time.Duration{time.Millisecond}, delays)
}

// TestStuckRequeueBackoffClearedForDeletingRollout verifies that the stuck-requeue backoff state is
// dropped when a rollout marked for deletion is synced.
func TestStuckRequeueBackoffClearedForDeletingRollout(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	r := newRollout("foo", 1, nil, nil)
	now := metav1.Now()
	r.DeletionTimestamp = &now
	f.rolloutLister = append(f.rolloutLister, r)
	f.objects = append(f.objects, r)

	c, i, k8sI := f.newController(noResyncPeriodFunc)
	key := getKey(r, t)
	c.stuckRequeueLimiter.When(key)
	c.stuckRequeueLimiter.When(key)
	assert.Equal(t, 2, c.stuckRequeueLimiter.NumRequeues(key))

	f.runController(key, true, false, c, i, k8sI)
	assert.Equal(t, 0, c.stuckRequeueLimiter.NumRequeues(key))
}

func TestProgressingConditionUpdated(t *testing.T) {
	t0 := metav1.NewTime(time.Now().Add(-time.Minute).Truncate(time.Second))
	t1 := metav1.NewTime(t0.Add(30 * time.Second))
	status := func(ts *metav1.Time) *v1alpha1.RolloutStatus {
		s := &v1alpha1.RolloutStatus{}
		if ts != nil {
			s.Conditions = []v1alpha1.RolloutCondition{{Type: v1alpha1.RolloutProgressing, LastUpdateTime: *ts}}
		}
		return s
	}
	assert.False(t, progressingConditionUpdated(status(nil), status(nil)))
	assert.False(t, progressingConditionUpdated(status(&t0), status(&t0)))
	assert.True(t, progressingConditionUpdated(status(nil), status(&t0)))
	assert.True(t, progressingConditionUpdated(status(&t0), status(&t1)))
}
