package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/mock"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/client-go/dynamic/dynamicinformer"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubeinformers "k8s.io/client-go/informers"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	"k8s.io/utils/ptr"

	metricsmocks "github.com/argoproj/argo-rollouts/controller/metrics/mocks"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	informers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	"github.com/argoproj/argo-rollouts/rollout/mocks"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/hash"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
	"github.com/argoproj/argo-rollouts/utils/queue"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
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

	fakeTrafficRouting *mocks.TrafficRoutingReconciler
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
