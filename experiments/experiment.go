package experiments

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	rolloutslisters "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	experimentutil "github.com/argoproj/argo-rollouts/utils/experiment"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	templateutil "github.com/argoproj/argo-rollouts/utils/template"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"

	log "github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	appslisters "k8s.io/client-go/listers/apps/v1"
	v1 "k8s.io/client-go/listers/core/v1"
	"k8s.io/utils/ptr"
)

const (
	requiredAnalysisCompletedMessage = "Required AnalysisRuns completed"
	metricTerminatedMessage          = "Metric Terminated"
	terminationRetryDelay            = 5 * time.Second
)

type experimentContext struct {
	// parameters supplied to the context
	ex                            *v1alpha1.Experiment
	templateRSs                   map[string]*appsv1.ReplicaSet
	templateServices              map[string]*corev1.Service
	kubeclientset                 kubernetes.Interface
	argoProjClientset             clientset.Interface
	analysisTemplateLister        rolloutslisters.AnalysisTemplateLister
	clusterAnalysisTemplateLister rolloutslisters.ClusterAnalysisTemplateLister
	analysisRunLister             rolloutslisters.AnalysisRunLister
	replicaSetLister              appslisters.ReplicaSetLister
	serviceLister                 v1.ServiceLister
	recorder                      record.EventRecorder
	enqueueExperimentAfter        func(obj any, duration time.Duration)
	resyncPeriod                  time.Duration

	// calculated values during reconciliation
	log       *log.Entry
	newStatus *v1alpha1.ExperimentStatus
	// if isTerminating is true, will not create any analysis runs or replicasets, will scale down
	// all existing replicasets, and terminate all analysis runs
	isTerminating bool
	// terminatedInconclusiveRuns tracks non-required AnalysisRuns that ended in
	// AnalysisPhaseInconclusive solely because their in-flight measurement was
	// terminated when the Experiment's templates completed.
	terminatedInconclusiveRuns map[string]bool
	// terminationRetryNeeded is set when a transient error occurs while
	// terminating a non-required AnalysisRun after template completion.
	terminationRetryNeeded bool
}

func newExperimentContext(
	experiment *v1alpha1.Experiment,
	templateRSs map[string]*appsv1.ReplicaSet,
	templateServices map[string]*corev1.Service,
	kubeclientset kubernetes.Interface,
	argoProjClientset clientset.Interface,
	replicaSetLister appslisters.ReplicaSetLister,
	analysisTemplateLister rolloutslisters.AnalysisTemplateLister,
	clusterAnalysisTemplateLister rolloutslisters.ClusterAnalysisTemplateLister,
	analysisRunLister rolloutslisters.AnalysisRunLister,
	serviceLister v1.ServiceLister,
	recorder record.EventRecorder,
	resyncPeriod time.Duration,
	enqueueExperimentAfter func(obj any, duration time.Duration),
) *experimentContext {
	exCtx := experimentContext{
		ex:                            experiment,
		templateRSs:                   templateRSs,
		templateServices:              templateServices,
		kubeclientset:                 kubeclientset,
		argoProjClientset:             argoProjClientset,
		replicaSetLister:              replicaSetLister,
		analysisTemplateLister:        analysisTemplateLister,
		clusterAnalysisTemplateLister: clusterAnalysisTemplateLister,
		analysisRunLister:             analysisRunLister,
		serviceLister:                 serviceLister,
		recorder:                      recorder,
		enqueueExperimentAfter:        enqueueExperimentAfter,
		resyncPeriod:                  resyncPeriod,

		log:                        log.WithField(logutil.ExperimentKey, experiment.Name).WithField(logutil.NamespaceKey, experiment.Namespace),
		newStatus:                  experiment.Status.DeepCopy(),
		terminatedInconclusiveRuns: map[string]bool{},
	}
	exCtx.isTerminating = exCtx.computeIsTerminating()
	return &exCtx
}

func (ec *experimentContext) reconcile() *v1alpha1.ExperimentStatus {
	for _, template := range ec.ex.Spec.Templates {
		ec.reconcileTemplate(template)
	}

	for _, analysis := range ec.ex.Spec.Analyses {
		ec.reconcileAnalysisRun(analysis, ec.ex.Spec.DryRun, ec.ex.Spec.MeasurementRetention, &ec.ex.Spec.AnalysisRunMetadata)
	}

	newStatus := ec.calculateStatus()
	duration := calculateEnqueueDuration(ec.ex, newStatus)
	if ec.terminationRetryNeeded && (duration == nil || *duration > terminationRetryDelay) {
		retryDelay := terminationRetryDelay
		duration = &retryDelay
	}
	if duration != nil {
		ec.log.Infof("Enqueueing Experiment in %s seconds", duration.String())
		ec.enqueueExperimentAfter(ec.ex, *duration)
	}
	return newStatus
}

// reconcileTemplate reconciles a template to a ReplicaSet and/or Service. Creates or scales them down as necessary
// will update status.templateStatuses with the current assessed values
func (ec *experimentContext) reconcileTemplate(template v1alpha1.TemplateSpec) {
	logCtx := ec.log.WithField("template", template.Name)
	logCtx.Info("Reconciling template")
	templateStatus := experimentutil.GetTemplateStatus(ec.ex.Status, template.Name)
	if templateStatus == nil {
		templateStatus = &v1alpha1.TemplateStatus{
			Name: template.Name,
		}
	}
	prevStatus := templateStatus.DeepCopy()
	desiredReplicaCount := experimentutil.CalculateTemplateReplicasCount(ec.ex, template)
	now := timeutil.MetaNow()

	rs := ec.templateRSs[template.Name]

	// Create ReplicaSet if does not exist
	if rs == nil {
		ec.createReplicaSetForTemplate(template, templateStatus, logCtx, now)
		rs = ec.templateRSs[template.Name]
	} else {
		if template.Service != nil {
			// Create service for template if service field is set
			if desiredReplicaCount != 0 {
				ec.createTemplateService(&template, templateStatus, rs)
			} else {
				if rs.Status.AvailableReplicas == 0 {
					// Check if service should be deleted when ReplicaSet has scaled down to 0 available replicas
					svc := ec.templateServices[template.Name]
					ec.deleteTemplateService(svc, templateStatus, template.Name)
				}
			}

		} else {
			// If service field nil but service exists, then delete it
			// Code should not enter this path
			svc := ec.templateServices[template.Name]
			ec.deleteTemplateService(svc, templateStatus, template.Name)
		}

		// add scaleDownDelaySeconds if replicas will be scaled down
		if desiredReplicaCount == 0 {
			ec.addScaleDownDelayToTemplateRS(rs, template.Name)
			rs = ec.templateRSs[template.Name]
		}

		// Replicaset exists. We ensure it is scaled properly based on termination, or changed replica count
		if *rs.Spec.Replicas != desiredReplicaCount {
			experimentReplicas := defaults.GetReplicasOrDefault(template.Replicas)
			ec.scaleTemplateRS(rs, template, templateStatus, desiredReplicaCount, experimentReplicas)
			templateStatus.LastTransitionTime = &now
		}

	}

	if rs == nil {
		templateStatus.Replicas = 0
		templateStatus.UpdatedReplicas = 0
		templateStatus.ReadyReplicas = 0
		templateStatus.AvailableReplicas = 0
	} else {
		templateStatus.Replicas = replicasetutil.GetActualReplicaCountForReplicaSets([]*appsv1.ReplicaSet{rs})
		templateStatus.UpdatedReplicas = replicasetutil.GetActualReplicaCountForReplicaSets([]*appsv1.ReplicaSet{rs})
		templateStatus.ReadyReplicas = replicasetutil.GetReadyReplicaCountForReplicaSets([]*appsv1.ReplicaSet{rs})
		templateStatus.AvailableReplicas = replicasetutil.GetAvailableReplicaCountForReplicaSets([]*appsv1.ReplicaSet{rs})
	}

	if prevStatus.Replicas != templateStatus.Replicas ||
		prevStatus.UpdatedReplicas != templateStatus.UpdatedReplicas ||
		prevStatus.ReadyReplicas != templateStatus.ReadyReplicas ||
		prevStatus.AvailableReplicas != templateStatus.AvailableReplicas {

		logCtx.Info("Template progressed")
		logCtx.Infof("Prev status: Current: %d, Updated: %d, Ready: %d, Available: %d",
			prevStatus.Replicas, prevStatus.UpdatedReplicas, prevStatus.ReadyReplicas, prevStatus.AvailableReplicas)
		logCtx.Infof("New status: Current: %d, Updated: %d, Ready: %d, Available: %d",
			templateStatus.Replicas, templateStatus.UpdatedReplicas, templateStatus.ReadyReplicas, templateStatus.AvailableReplicas)
		templateStatus.LastTransitionTime = &now
	}

	// Don't allow template statuses to transition out of completed statuses
	if !templateStatus.Status.Completed() {
		if desiredReplicaCount == templateStatus.AvailableReplicas {
			passedDuration, _ := experimentutil.PassedDurations(ec.ex)
			if passedDuration {
				templateStatus.Status = v1alpha1.TemplateStatusSuccessful
			} else if ec.isTerminating {
				templateStatus.Status = v1alpha1.TemplateStatusSuccessful
			} else {
				templateStatus.Status = v1alpha1.TemplateStatusRunning
			}
		} else {
			from := now
			if templateStatus.LastTransitionTime != nil {
				from = *templateStatus.LastTransitionTime
			}
			progressDeadlineSeconds := defaults.GetExperimentProgressDeadlineSecondsOrDefault(ec.ex)
			deadline := from.Add(time.Duration(progressDeadlineSeconds) * time.Second)
			if now.Time.After(deadline) {
				templateStatus.Status = v1alpha1.TemplateStatusFailed
				templateStatus.Message = fmt.Sprintf("Template '%s' exceeded its progressDeadlineSeconds (%d)", template.Name, progressDeadlineSeconds)
			} else if ec.isTerminating {
				templateStatus.Status = v1alpha1.TemplateStatusSuccessful
			} else {
				templateStatus.Status = v1alpha1.TemplateStatusProgressing
			}
		}
	}

	if prevStatus.Status != templateStatus.Status {
		msg := fmt.Sprintf("Template '%s' transitioned from %s -> %s", template.Name, prevStatus.Status, templateStatus.Status)
		if templateStatus.Message != "" {
			msg = msg + ": " + templateStatus.Message
		}
		eventType := corev1.EventTypeNormal
		switch templateStatus.Status {
		case v1alpha1.TemplateStatusFailed, v1alpha1.TemplateStatusError:
			eventType = corev1.EventTypeWarning
		}
		ec.recorder.Eventf(ec.ex, record.EventOptions{EventType: eventType, EventReason: "Template" + string(templateStatus.Status)}, msg)
	}
	experimentutil.SetTemplateStatus(ec.newStatus, *templateStatus)
}

func (ec *experimentContext) addScaleDownDelayToTemplateRS(rs *appsv1.ReplicaSet, templateName string) {
	rsIsUpdated, err := ec.addScaleDownDelay(rs)
	if err != nil {
		ec.log.Warnf("Unable to add scaleDownDelay label on rs '%s'", rs.Name)
	} else {
		if rsIsUpdated {
			ctx := context.TODO()
			rs, err = ec.kubeclientset.AppsV1().ReplicaSets(ec.ex.Namespace).Get(ctx, rs.Name, metav1.GetOptions{})
			if err != nil {
				ec.log.Warnf("Unable to get rs '%s' with added scaleDownDelay", rs.Name)
			} else {
				ec.templateRSs[templateName] = rs
			}
		}
	}
}

func (ec *experimentContext) scaleTemplateRS(rs *appsv1.ReplicaSet, template v1alpha1.TemplateSpec, templateStatus *v1alpha1.TemplateStatus, desiredReplicaCount int32, experimentReplicas int32) {
	if desiredReplicaCount == 0 {
		// Add delay before scaling
		remainingTime, err := replicasetutil.GetTimeRemainingBeforeScaleDownDeadline(rs)
		if err != nil {
			ec.log.Warnf("%v", err)
		} else if remainingTime != nil {
			ec.log.Infof("RS '%s' has not reached the scaleDownTime", rs.Name)
			if *remainingTime < ec.resyncPeriod {
				ec.enqueueExperimentAfter(ec.ex, *remainingTime)
			}
			desiredReplicaCount = experimentReplicas
		}
	} else {
		ctx := context.TODO()
		updatedRS, err := ec.kubeclientset.AppsV1().ReplicaSets(ec.ex.Namespace).Get(ctx, rs.Name, metav1.GetOptions{})
		if err != nil {
			ec.log.Warnf("Unable to get updated rs '%s'", updatedRS.Name)
		} else {
			ec.templateRSs[template.Name] = updatedRS
		}
		rs = updatedRS
	}
	_, _, err := ec.scaleReplicaSetAndRecordEvent(rs, desiredReplicaCount)
	if err != nil {
		templateStatus.Status = v1alpha1.TemplateStatusError
		templateStatus.Message = fmt.Sprintf("Unable to scale ReplicaSet for template '%s' to desired replica count '%v': %v", templateStatus.Name, desiredReplicaCount, err)
	}
}

// createServiceTemplate creates service for given experiment template
func (ec *experimentContext) createTemplateService(template *v1alpha1.TemplateSpec, templateStatus *v1alpha1.TemplateStatus, rs *appsv1.ReplicaSet) {
	// Create service with has same name, podTemplateHash, and labels as RS
	podTemplateHash := rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	svc := ec.templateServices[template.Name]
	var ports []corev1.ServicePort
	for _, ctr := range rs.Spec.Template.Spec.Containers {
		for _, port := range ctr.Ports {
			servicePort := corev1.ServicePort{
				Protocol:   port.Protocol,
				Port:       port.ContainerPort,
				TargetPort: intstr.FromInt(int(port.ContainerPort)),
			}
			if port.Name != "" {
				servicePort.Name = port.Name
			}
			ports = append(ports, servicePort)
		}
	}
	if (svc == nil || svc.Name != rs.Name) && len(ports) > 0 {
		serviceName := rs.Name
		if template.Service.Name != "" {
			serviceName = template.Service.Name
		}
		newService, err := ec.CreateService(serviceName, *template, rs.Labels, ports)
		if err != nil {
			templateStatus.Status = v1alpha1.TemplateStatusError
			templateStatus.Message = fmt.Sprintf("Failed to create Service %s for template '%s': %v", serviceName, template.Name, err)
		} else {
			ec.templateServices[template.Name] = newService
			templateStatus.ServiceName = newService.Name
			templateStatus.PodTemplateHash = podTemplateHash
		}
	}
}

// createReplicaSetForTemplate initializes ReplicaSet with zero replicas for given experiment template
func (ec *experimentContext) createReplicaSetForTemplate(template v1alpha1.TemplateSpec, templateStatus *v1alpha1.TemplateStatus, logCtx *log.Entry, now metav1.Time) {
	template.Replicas = ptr.To[int32](0)
	rs, err := ec.createReplicaSet(template, templateStatus.CollisionCount)
	if err != nil {
		logCtx.Warnf("Failed to create ReplicaSet: %v", err)
		if !k8serrors.IsAlreadyExists(err) {
			templateStatus.Status = v1alpha1.TemplateStatusError
			templateStatus.Message = fmt.Sprintf("Failed to create ReplicaSet for template '%s': %v", template.Name, err)
		}
	}
	if rs != nil {
		ec.templateRSs[template.Name] = rs
		templateStatus.LastTransitionTime = &now
	}
}

func (ec *experimentContext) deleteTemplateService(svc *corev1.Service, templateStatus *v1alpha1.TemplateStatus, templateName string) {
	if svc != nil {
		err := ec.deleteService(*svc)
		if err != nil {
			templateStatus.Status = v1alpha1.TemplateStatusError
			templateStatus.Message = fmt.Sprintf("Failed to delete Service for template '%s': %v", templateName, err)
		} else {
			ec.templateServices[templateName] = nil
			templateStatus.ServiceName = ""
			templateStatus.PodTemplateHash = ""
		}
	}
}

// calculateEnqueueDuration returns an appropriate duration to requeue the experiment. This will be
// the shortest of:
// * status.availableAt + spec.duration
// * status.templateStatuses[].lastTransitionTime + spec.progressDeadlineSeconds
// Returns nil if there is no need to requeue
func calculateEnqueueDuration(ex *v1alpha1.Experiment, newStatus *v1alpha1.ExperimentStatus) *time.Duration {
	ex = ex.DeepCopy()
	ex.Status = *(newStatus.DeepCopy())
	if experimentutil.IsTerminating(ex) {
		return nil
	}
	var candidateDuration *time.Duration
	if ex.Status.AvailableAt != nil && ex.Spec.Duration != "" {
		// Set candidate duration to status.availableAt + duration
		passedDuration, timeRemaining := experimentutil.PassedDurations(ex)
		if !passedDuration {
			candidateDuration = &timeRemaining
		}
	}
	deadlineSeconds := defaults.GetExperimentProgressDeadlineSecondsOrDefault(ex)
	now := timeutil.Now()
	for _, template := range ex.Spec.Templates {
		// Set candidate to the earliest of LastTransitionTime + progressDeadlineSeconds
		ts := experimentutil.GetTemplateStatus(ex.Status, template.Name)
		if ts == nil || (ts.Status != v1alpha1.TemplateStatusProgressing && ts.Status != v1alpha1.TemplateStatusRunning) {
			continue
		}
		desiredReplicaCount := experimentutil.CalculateTemplateReplicasCount(ex, template)
		// only requeue if we are not meeting our desired replicas, since if we are at our desired
		// replicas, then there's nothing to check on
		if ts.AvailableReplicas != desiredReplicaCount && ts.LastTransitionTime != nil {
			progressDeadlineDuration := ts.LastTransitionTime.Add(time.Second * time.Duration(deadlineSeconds)).Sub(now)
			if candidateDuration == nil || progressDeadlineDuration < *candidateDuration {
				candidateDuration = &progressDeadlineDuration
			}
		}
	}
	return candidateDuration
}

// reconcileAnalysisRun reconciles a single analysis run, creating or terminating it as necessary.
// Updates the analysis run statuses, which may subsequently fail the experiment.
func (ec *experimentContext) reconcileAnalysisRun(analysis v1alpha1.ExperimentAnalysisTemplateRef, dryRunMetrics []v1alpha1.DryRun, measurementRetentionMetrics []v1alpha1.MeasurementRetention, analysisRunMetadata *v1alpha1.AnalysisRunMetadata) {
	logCtx := ec.log.WithField("analysis", analysis.Name)
	logCtx.Infof("Reconciling analysis")
	prevStatus := experimentutil.GetAnalysisRunStatus(ec.ex.Status, analysis.Name)
	if prevStatus == nil {
		prevStatus = &v1alpha1.ExperimentAnalysisRunStatus{
			Name: analysis.Name,
		}
	}
	newStatus := prevStatus.DeepCopy()

	// setAnalysisRunStatus is a convenience method to:
	// 1. update the runStatus
	// 2. log a message and emit an event on status changes
	defer func() {
		if prevStatus.Phase != newStatus.Phase && newStatus.Phase != "" {
			msg := fmt.Sprintf("AnalysisRun '%s' transitioned from %s -> %s", analysis.Name, prevStatus.Phase, newStatus.Phase)
			if newStatus.Message != "" {
				msg = msg + ": " + newStatus.Message
			}
			eventType := corev1.EventTypeNormal
			switch newStatus.Phase {
			case v1alpha1.AnalysisPhaseFailed, v1alpha1.AnalysisPhaseError, v1alpha1.AnalysisPhaseInconclusive:
				eventType = corev1.EventTypeWarning
			}
			ec.recorder.Eventf(ec.ex, record.EventOptions{EventType: eventType, EventReason: "AnalysisRun" + string(newStatus.Phase)}, msg)

			// Handle the case where the Analysis Run belongs to an Experiment, and the Experiment is a Step in the Rollout
			// This makes sure the rollout gets the Analysis Run events, which will then trigger any subscribed notifications
			// #4009
			roRef := experimentutil.GetRolloutOwnerRef(ec.ex)
			if roRef != nil {
				rollout, err := ec.argoProjClientset.ArgoprojV1alpha1().Rollouts(ec.ex.Namespace).Get(context.TODO(), roRef.Name, metav1.GetOptions{})
				if err != nil {
					ec.log.Warnf("Failed to get parent Rollout of the Experiment '%s': %v", roRef.Name, err)
				} else {
					ec.recorder.Eventf(rollout, record.EventOptions{EventType: corev1.EventTypeWarning, EventReason: "AnalysisRun" + string(newStatus.Phase)}, msg)
				}
			}
		}
		experimentutil.SetAnalysisRunStatus(ec.newStatus, *newStatus)
	}()

	if ec.ex.Status.AvailableAt == nil {
		// If we are not available yet, don't start any runs
		if analysis.IsClusterScope() {
			if err := ec.verifyClusterAnalysisTemplate(analysis); err != nil {
				msg := fmt.Sprintf("ClusterAnalysisTemplate verification failed for analysis '%s': %v", analysis.Name, err.Error())
				newStatus.Phase = v1alpha1.AnalysisPhaseError
				newStatus.Message = msg
				logCtx.Warn(msg)
			}
		} else {
			if err := ec.verifyAnalysisTemplate(analysis); err != nil {
				msg := fmt.Sprintf("AnalysisTemplate verification failed for analysis '%s': %v", analysis.Name, err.Error())
				newStatus.Phase = v1alpha1.AnalysisPhaseError
				newStatus.Message = msg
				logCtx.Warn(msg)
			}
		}
		return
	}

	templateStatus, _ := ec.assessTemplates()
	shouldTerminate := ec.isTerminating || (templateStatus.Completed() && !analysis.RequiredForCompletion)

	var run *v1alpha1.AnalysisRun
	if prevStatus.AnalysisRun == "" {
		// AnalysisRun needs to be created (unless we are terminating)
		if shouldTerminate {
			existing, err := ec.findExistingAnalysisRun(analysis)
			if err != nil {
				logCtx.Warnf("Failed to check for existing AnalysisRun for analysis '%s': %v", analysis.Name, err)
				if !newStatus.Phase.Completed() {
					newStatus.Phase = v1alpha1.AnalysisPhasePending
				}
				ec.terminationRetryNeeded = true
				return
			}
			if existing == nil {
				if newStatus.Phase == v1alpha1.AnalysisPhasePending {
					newStatus.Phase = ""
					newStatus.Message = ""
				}
				logCtx.Warnf("Skipping AnalysisRun creation for analysis %s: experiment is terminating", analysis.Name)
				return
			}
			logCtx.Infof("Recovered existing AnalysisRun '%s' during termination", existing.Name)
			newStatus.AnalysisRun = existing.Name
			if existing.Status.Phase != "" {
				newStatus.Phase = existing.Status.Phase
				newStatus.Message = existing.Status.Message
			} else {
				newStatus.Phase = v1alpha1.AnalysisPhasePending
			}
			run = existing
		} else {
			created, err := ec.createAnalysisRun(analysis, dryRunMetrics, measurementRetentionMetrics, analysisRunMetadata)
			if err != nil {
				msg := fmt.Sprintf("Failed to create AnalysisRun for analysis '%s': %v", analysis.Name, err.Error())
				newStatus.Phase = v1alpha1.AnalysisPhaseError
				newStatus.Message = msg
				logCtx.Warn(msg)
			} else {
				newStatus.Phase = v1alpha1.AnalysisPhasePending
				newStatus.AnalysisRun = created.Name
				logCtx.Infof("Created %s", created.Name)
			}
			return
		}
	}

	// If we get here, analysis run has been previously created and we are just checking its status
	if prevStatus.Phase.Completed() {
		if ec.isTerminatedInconclusiveNonRequired(analysis, prevStatus.AnalysisRun, prevStatus.Phase, templateStatus) {
			ec.terminatedInconclusiveRuns[analysis.Name] = true
		}
		// runStatus is already completed. nothing to do
		return
	}

	if run == nil {
		var err error
		run, err = ec.analysisRunLister.AnalysisRuns(ec.ex.Namespace).Get(prevStatus.AnalysisRun)
		if err != nil {
			// We recorded a run in the experiment status, but it didn't appear in the lister.
			// Perform a get to see if it truly exists.
			run, err = ec.argoProjClientset.ArgoprojV1alpha1().AnalysisRuns(ec.ex.Namespace).Get(context.TODO(), prevStatus.AnalysisRun, metav1.GetOptions{})
			if err == nil && run != nil {
				logCtx.Infof("Found analysis run '%s' missing from informer cache", run.Name)
			}
		}
		if err != nil {
			if k8serrors.IsNotFound(err) {
				newStatus.Phase = v1alpha1.AnalysisPhaseError
				newStatus.Message = err.Error()
				return
			}
			logCtx.Warnf("Failed to get AnalysisRun '%s': %v", prevStatus.AnalysisRun, err)
			if newStatus.Phase == "" {
				newStatus.Phase = v1alpha1.AnalysisPhasePending
			}
			ec.terminationRetryNeeded = true
			return
		}
	}

	if shouldTerminate {
		if !run.Status.Phase.Completed() && !run.Spec.Terminate {
			ec.recorder.Eventf(ec.ex, record.EventOptions{EventReason: "AnalysisRunTerminating"}, "Terminating %s (%s)", analysis.Name, run.Name)
			analysisRunIf := ec.argoProjClientset.ArgoprojV1alpha1().AnalysisRuns(ec.ex.Namespace)
			err := analysisutil.TerminateRun(analysisRunIf, run.Name)
			if err != nil {
				logCtx.Warnf("Failed to terminate AnalysisRun '%s': %v", run.Name, err)
				ec.terminationRetryNeeded = true
				return
			}
		}
		if run.Status.Phase != "" {
			newStatus.Phase = run.Status.Phase
			newStatus.Message = run.Status.Message
		}
		if !analysis.RequiredForCompletion && templateStatus == v1alpha1.AnalysisPhaseSuccessful && run.Spec.Terminate && isInconclusiveFromTermination(run) {
			ec.terminatedInconclusiveRuns[analysis.Name] = true
		}
		return
	}

	newStatus.Phase = run.Status.Phase
	newStatus.Message = run.Status.Message
}

// createAnalysisRun creates the analysis run. If an existing runs exists with same name, is
// semantically equal, and is not complete, returns the existing one, otherwise creates a new
// run with a collision counter increase.
func (ec *experimentContext) createAnalysisRun(analysis v1alpha1.ExperimentAnalysisTemplateRef, dryRunMetrics []v1alpha1.DryRun, measurementRetentionMetrics []v1alpha1.MeasurementRetention, analysisRunMetadata *v1alpha1.AnalysisRunMetadata) (*v1alpha1.AnalysisRun, error) {
	analysisRunIf := ec.argoProjClientset.ArgoprojV1alpha1().AnalysisRuns(ec.ex.Namespace)
	args, err := ec.ResolveAnalysisRunArgs(analysis.Args)
	if err != nil {
		return nil, err
	}
	run, err := ec.newAnalysisRun(analysis, args, dryRunMetrics, measurementRetentionMetrics, analysisRunMetadata)
	if err != nil {
		return nil, err
	}
	return analysisutil.CreateWithCollisionCounter(ec.log, analysisRunIf, *run)
}

func (ec *experimentContext) ResolveAnalysisRunArgs(args []v1alpha1.Argument) ([]v1alpha1.Argument, error) {
	resolvedArgs := []v1alpha1.Argument{}
	for _, arg := range args {
		resolvedArg := v1alpha1.Argument{Name: arg.Name}
		if arg.Value != nil {
			value, err := templateutil.ResolveExperimentArgsValue(*arg.Value, ec.ex, ec.templateRSs)
			if err != nil {
				return nil, err
			}
			resolvedArg.Value = &value
		}
		resolvedArgs = append(resolvedArgs, resolvedArg)
	}
	return resolvedArgs, nil
}

func (ec *experimentContext) calculateStatus() *v1alpha1.ExperimentStatus {
	switch ec.newStatus.Phase {
	case "":
		ec.newStatus.Phase = v1alpha1.AnalysisPhasePending
	case v1alpha1.AnalysisPhasePending, v1alpha1.AnalysisPhaseRunning:
		templateStatus, templateMessage := ec.assessTemplates()
		analysesStatus, analysesMessage := ec.assessAnalysisRuns()
		if templateStatus == v1alpha1.AnalysisPhaseRunning && ec.newStatus.AvailableAt == nil {
			now := timeutil.MetaNow()
			ec.newStatus.AvailableAt = &now
			ec.log.Infof("Marked AvailableAt: %v", now)
		}
		if templateStatus.Completed() {
			if templateStatus == v1alpha1.AnalysisPhaseSuccessful {
				// If the templates have completed successfully (e.g. it ran without degrading for
				// the entire duration), defer the status of the Experiment to the analyses results.
				// Non-required analysis runs are terminated once templates complete and the
				// Experiment waits for all analysis runs to reach a completed phase.
				ec.newStatus.Phase = analysesStatus
				ec.newStatus.Message = analysesMessage
			} else {
				// Otherwise, use the Failed/Error template status as the Experiment status
				ec.newStatus.Phase = templateStatus
				ec.newStatus.Message = templateMessage
			}
		} else {
			if analysesStatus.Completed() && analysesStatus != v1alpha1.AnalysisPhaseSuccessful {
				// The templates are still Running, but analysis failed, errored or was inconclusive
				// We will now fail the experiment.
				ec.newStatus.Phase = analysesStatus
				ec.newStatus.Message = analysesMessage
			} else if experimentutil.RequiredAnalysisRunsSuccessful(ec.ex, ec.newStatus) {
				// All the required analysis runs have completed successfully so we can conclude the experiment
				// successfully.
				ec.newStatus.Phase = analysesStatus
				ec.newStatus.Message = analysesMessage
			} else {
				// The templates are still Running/Progressing, and the analysis are either still
				// Running/Pending/Successful.
				ec.newStatus.Phase = templateStatus
				ec.newStatus.Message = templateMessage
			}
		}
	}
	ec.newStatus = calculateExperimentConditions(ec.ex, *ec.newStatus)
	return ec.newStatus
}

// assessTemplates examines at all the template statuses, and returns the worst of them to be
// considered as the experiment status, along with the message
func (ec *experimentContext) assessTemplates() (v1alpha1.AnalysisPhase, string) {
	worstStatus := v1alpha1.TemplateStatusSuccessful
	message := ""
	for _, template := range ec.ex.Spec.Templates {
		templateStatus := experimentutil.GetTemplateStatus(*ec.newStatus, template.Name)
		if templateStatus == nil {
			worstStatus = experimentutil.Worst(worstStatus, v1alpha1.TemplateStatusProgressing)
		} else {
			if experimentutil.TemplateIsWorse(worstStatus, templateStatus.Status) {
				worstStatus = templateStatus.Status
				message = templateStatus.Message
			}
		}
	}
	switch worstStatus {
	case v1alpha1.TemplateStatusProgressing:
		return v1alpha1.AnalysisPhasePending, message
	case v1alpha1.TemplateStatusFailed:
		return v1alpha1.AnalysisPhaseFailed, message
	case v1alpha1.TemplateStatusError:
		return v1alpha1.AnalysisPhaseError, message
	case v1alpha1.TemplateStatusSuccessful:
		return v1alpha1.AnalysisPhaseSuccessful, message
	}
	return v1alpha1.AnalysisPhaseRunning, message
}

// assessTemplates examines all the analysisrun statuses, and returns the worst of the statuses.
// This status will be under consideration as the experiment status (dependent on other factors).
// Any Failed, Error, Inconclusive runs will cause the Experiment to complete prematurely. If there
// are no analyses, will return AnalysisPhaseSuccessful.
func (ec *experimentContext) assessAnalysisRuns() (v1alpha1.AnalysisPhase, string) {
	worstStatus := v1alpha1.AnalysisPhaseSuccessful
	message := ""

	for _, a := range ec.ex.Spec.Analyses {
		as := experimentutil.GetAnalysisRunStatus(*ec.newStatus, a.Name)
		phase := as.Phase
		msg := as.Message
		if phase == v1alpha1.AnalysisPhaseInconclusive && ec.terminatedInconclusiveRuns[a.Name] {
			phase = v1alpha1.AnalysisPhaseSuccessful
			msg = ""
		}
		if analysisutil.IsWorse(worstStatus, phase) {
			worstStatus = phase
			message = msg
		}
	}

	if experimentutil.RequiredAnalysisRunsSuccessful(ec.ex, ec.newStatus) && analysisutil.IsWorse(worstStatus, v1alpha1.AnalysisPhaseRunning) {
		return v1alpha1.AnalysisPhaseSuccessful, requiredAnalysisCompletedMessage
	}
	if worstStatus == v1alpha1.AnalysisPhasePending {
		// since this will be used as experiment status, we should return Running instead of Pending
		worstStatus = v1alpha1.AnalysisPhaseRunning
	}
	return worstStatus, message
}

// newAnalysisRun generates an AnalysisRun from the experiment and template
func (ec *experimentContext) newAnalysisRun(analysis v1alpha1.ExperimentAnalysisTemplateRef, args []v1alpha1.Argument, dryRunMetrics []v1alpha1.DryRun, measurementRetentionMetrics []v1alpha1.MeasurementRetention, analysisRunMetadata *v1alpha1.AnalysisRunMetadata) (*v1alpha1.AnalysisRun, error) {
	if analysis.IsClusterScope() {
		analysisTemplates, clusterAnalysisTemplates, err := ec.getAnalysisTemplatesFromClusterAnalysis(analysis)
		if err != nil {
			return nil, err
		}
		name := fmt.Sprintf("%s-%s", ec.ex.Name, analysis.Name)

		runLabels := map[string]string{}
		runAnnotations := map[string]string{}

		instanceID := analysisutil.GetInstanceID(ec.ex)
		if instanceID != "" {
			runLabels[v1alpha1.LabelKeyControllerInstanceID] = ec.ex.Labels[v1alpha1.LabelKeyControllerInstanceID]
		}
		if analysisRunMetadata != nil {
			for k, v := range analysisRunMetadata.Labels {
				runLabels[k] = v
			}
			for k, v := range analysisRunMetadata.Annotations {
				runAnnotations[k] = v
			}
		}
		run, err := analysisutil.NewAnalysisRunFromTemplates(analysisTemplates, clusterAnalysisTemplates, args, dryRunMetrics, measurementRetentionMetrics, runLabels, runAnnotations, name, "", ec.ex.Namespace)
		if err != nil {
			return nil, err
		}

		run.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(ec.ex, controllerKind)}
		return run, nil
	} else {
		analysisTemplates, clusterAnalysisTemplates, err := ec.getAnalysisTemplatesFromAnalysis(analysis)
		if err != nil {
			return nil, err
		}
		name := fmt.Sprintf("%s-%s", ec.ex.Name, analysis.Name)

		runLabels := map[string]string{}
		runAnnotations := map[string]string{}
		instanceID := analysisutil.GetInstanceID(ec.ex)
		if instanceID != "" {
			runLabels[v1alpha1.LabelKeyControllerInstanceID] = ec.ex.Labels[v1alpha1.LabelKeyControllerInstanceID]
		}
		if analysisRunMetadata != nil {
			for k, v := range analysisRunMetadata.Labels {
				runLabels[k] = v
			}
			for k, v := range analysisRunMetadata.Annotations {
				runAnnotations[k] = v
			}
		}

		run, err := analysisutil.NewAnalysisRunFromTemplates(analysisTemplates, clusterAnalysisTemplates, args, dryRunMetrics, measurementRetentionMetrics, runLabels, runAnnotations, name, "", ec.ex.Namespace)
		if err != nil {
			return nil, err
		}

		run.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(ec.ex, controllerKind)}
		return run, nil
	}
}

func (ec *experimentContext) getAnalysisTemplatesFromClusterAnalysis(analysis v1alpha1.ExperimentAnalysisTemplateRef) ([]*v1alpha1.AnalysisTemplate, []*v1alpha1.ClusterAnalysisTemplate, error) {
	clusterTemplate, err := ec.clusterAnalysisTemplateLister.Get(analysis.TemplateName)
	if err != nil {
		return nil, nil, err
	}
	templates := make([]*v1alpha1.AnalysisTemplate, 0)
	clusterTemplates := make([]*v1alpha1.ClusterAnalysisTemplate, 0)
	clusterTemplates = append(clusterTemplates, clusterTemplate)

	if clusterTemplate.Spec.Templates != nil {
		innerTemplates, innerClusterTemplates, innerErr := ec.getAnalysisTemplatesFromRefs(&clusterTemplate.Spec.Templates)
		if innerErr != nil {
			return nil, nil, innerErr
		}
		clusterTemplates = append(clusterTemplates, innerClusterTemplates...)
		templates = append(templates, innerTemplates...)
	}
	uniqueTemplates, uniqueClusterTemplates := analysisutil.FilterUniqueTemplates(templates, clusterTemplates)
	return uniqueTemplates, uniqueClusterTemplates, nil
}

func (ec *experimentContext) getAnalysisTemplatesFromAnalysis(analysis v1alpha1.ExperimentAnalysisTemplateRef) ([]*v1alpha1.AnalysisTemplate, []*v1alpha1.ClusterAnalysisTemplate, error) {
	template, err := ec.analysisTemplateLister.AnalysisTemplates(ec.ex.Namespace).Get(analysis.TemplateName)
	if err != nil {
		return nil, nil, err
	}
	templates := make([]*v1alpha1.AnalysisTemplate, 0)
	clusterTemplates := make([]*v1alpha1.ClusterAnalysisTemplate, 0)
	templates = append(templates, template)

	if template.Spec.Templates != nil {
		innerTemplates, innerClusterTemplates, innerErr := ec.getAnalysisTemplatesFromRefs(&template.Spec.Templates)
		if innerErr != nil {
			return nil, nil, innerErr
		}
		clusterTemplates = append(clusterTemplates, innerClusterTemplates...)
		templates = append(templates, innerTemplates...)
	}
	uniqueTemplates, uniqueClusterTemplates := analysisutil.FilterUniqueTemplates(templates, clusterTemplates)
	return uniqueTemplates, uniqueClusterTemplates, nil
}

func (ec *experimentContext) getAnalysisTemplatesFromRefs(templateRefs *[]v1alpha1.AnalysisTemplateRef) ([]*v1alpha1.AnalysisTemplate, []*v1alpha1.ClusterAnalysisTemplate, error) {
	templates := make([]*v1alpha1.AnalysisTemplate, 0)
	clusterTemplates := make([]*v1alpha1.ClusterAnalysisTemplate, 0)
	for _, templateRef := range *templateRefs {
		if templateRef.IsClusterScope() {
			template, err := ec.clusterAnalysisTemplateLister.Get(templateRef.TemplateName)
			if err != nil {
				if k8serrors.IsNotFound(err) {
					ec.log.Warnf("ClusterAnalysisTemplate '%s' not found", templateRef.TemplateName)
				}
				return nil, nil, err
			}
			clusterTemplates = append(clusterTemplates, template)
			// Look for nested templates
			if template.Spec.Templates != nil {
				innerTemplates, innerClusterTemplates, innerErr := ec.getAnalysisTemplatesFromRefs(&template.Spec.Templates)
				if innerErr != nil {
					return nil, nil, innerErr
				}
				clusterTemplates = append(clusterTemplates, innerClusterTemplates...)
				templates = append(templates, innerTemplates...)
			}
		} else {
			template, err := ec.analysisTemplateLister.AnalysisTemplates(ec.ex.Namespace).Get(templateRef.TemplateName)
			if err != nil {
				if k8serrors.IsNotFound(err) {
					ec.log.Warnf("AnalysisTemplate '%s' not found", templateRef.TemplateName)
				}
				return nil, nil, err
			}
			templates = append(templates, template)
			// Look for nested templates
			if template.Spec.Templates != nil {
				innerTemplates, innerClusterTemplates, innerErr := ec.getAnalysisTemplatesFromRefs(&template.Spec.Templates)
				if innerErr != nil {
					return nil, nil, innerErr
				}
				clusterTemplates = append(clusterTemplates, innerClusterTemplates...)
				templates = append(templates, innerTemplates...)
			}
		}
	}
	uniqueTemplates, uniqueClusterTemplates := analysisutil.FilterUniqueTemplates(templates, clusterTemplates)
	return uniqueTemplates, uniqueClusterTemplates, nil
}

// verifyAnalysisTemplate verifies an AnalysisTemplate. For now, it simply means that it exists
func (ec *experimentContext) verifyAnalysisTemplate(analysis v1alpha1.ExperimentAnalysisTemplateRef) error {
	_, err := ec.analysisTemplateLister.AnalysisTemplates(ec.ex.Namespace).Get(analysis.TemplateName)
	return err
}

// verifyAnalysisTemplate verifies a ClusterAnalysisTemplate. For now, it simply means that it exists
func (ec *experimentContext) verifyClusterAnalysisTemplate(analysis v1alpha1.ExperimentAnalysisTemplateRef) error {
	_, err := ec.clusterAnalysisTemplateLister.Get(analysis.TemplateName)
	return err
}

func (ec *experimentContext) computeIsTerminating() bool {
	if ec.ex.Spec.Terminate || experimentutil.HasFinished(ec.ex) {
		return true
	}
	for _, ts := range ec.ex.Status.TemplateStatuses {
		switch ts.Status {
		case v1alpha1.TemplateStatusFailed, v1alpha1.TemplateStatusError:
			return true
		}
	}
	requiredByName := make(map[string]bool, len(ec.ex.Spec.Analyses))
	for _, a := range ec.ex.Spec.Analyses {
		requiredByName[a.Name] = a.RequiredForCompletion
	}
	for _, runStatus := range ec.ex.Status.AnalysisRuns {
		switch runStatus.Phase {
		case v1alpha1.AnalysisPhaseFailed, v1alpha1.AnalysisPhaseError:
			return true
		case v1alpha1.AnalysisPhaseInconclusive:
			if !requiredByName[runStatus.Name] && ec.analysisRunLister != nil {
				if run, err := ec.analysisRunLister.AnalysisRuns(ec.ex.Namespace).Get(runStatus.AnalysisRun); err == nil && run != nil && run.Spec.Terminate && isInconclusiveFromTermination(run) {
					continue
				}
			}
			return true
		}
	}
	return experimentutil.RequiredAnalysisRunsSuccessful(ec.ex, &ec.ex.Status)
}

func (ec *experimentContext) isTerminatedInconclusiveNonRequired(analysis v1alpha1.ExperimentAnalysisTemplateRef, runName string, phase v1alpha1.AnalysisPhase, templateStatus v1alpha1.AnalysisPhase) bool {
	if phase != v1alpha1.AnalysisPhaseInconclusive || analysis.RequiredForCompletion || templateStatus != v1alpha1.AnalysisPhaseSuccessful {
		return false
	}
	existing, err := ec.analysisRunLister.AnalysisRuns(ec.ex.Namespace).Get(runName)
	return err == nil && existing != nil && existing.Spec.Terminate && isInconclusiveFromTermination(existing)
}

func (ec *experimentContext) findExistingAnalysisRun(analysis v1alpha1.ExperimentAnalysisTemplateRef) (*v1alpha1.AnalysisRun, error) {
	baseName := fmt.Sprintf("%s-%s", ec.ex.Name, analysis.Name)
	if runs, err := ec.analysisRunLister.AnalysisRuns(ec.ex.Namespace).List(labels.Everything()); err == nil {
		if matched := ec.selectMatchingAnalysisRun(runs, baseName); matched != nil && !matched.Status.Phase.Completed() {
			return matched, nil
		}
	}
	// Cache miss or completed predecessor does not prove no newer active run exists; confirm via API.
	runList, err := ec.argoProjClientset.ArgoprojV1alpha1().AnalysisRuns(ec.ex.Namespace).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	runs := make([]*v1alpha1.AnalysisRun, len(runList.Items))
	for i := range runList.Items {
		runs[i] = &runList.Items[i]
	}
	return ec.selectMatchingAnalysisRun(runs, baseName), nil
}

func (ec *experimentContext) selectMatchingAnalysisRun(runs []*v1alpha1.AnalysisRun, baseName string) *v1alpha1.AnalysisRun {
	var matched *v1alpha1.AnalysisRun
	var matchedCounter int
	for _, run := range runs {
		if !metav1.IsControlledBy(run, ec.ex) {
			continue
		}
		counter, ok := parseAnalysisRunCollisionCounter(run.Name, baseName)
		if !ok {
			continue
		}
		if matched == nil || isPreferredAnalysisRun(run, counter, matched, matchedCounter) {
			matched = run
			matchedCounter = counter
		}
	}
	return matched
}

func isPreferredAnalysisRun(candidate *v1alpha1.AnalysisRun, candidateCounter int, current *v1alpha1.AnalysisRun, currentCounter int) bool {
	if candidate.CreationTimestamp.After(current.CreationTimestamp.Time) {
		return true
	}
	if current.CreationTimestamp.After(candidate.CreationTimestamp.Time) {
		return false
	}
	// On equal second-resolution timestamps, prefer an active run over a
	// completed predecessor, then higher collision counter, then name for
	// deterministic list-order-independent selection.
	candidateCompleted := candidate.Status.Phase.Completed()
	currentCompleted := current.Status.Phase.Completed()
	if candidateCompleted != currentCompleted {
		return !candidateCompleted
	}
	if candidateCounter != currentCounter {
		return candidateCounter > currentCounter
	}
	return candidate.Name > current.Name
}

func matchesAnalysisRunBaseName(runName, baseName string) bool {
	_, ok := parseAnalysisRunCollisionCounter(runName, baseName)
	return ok
}

func parseAnalysisRunCollisionCounter(runName, baseName string) (int, bool) {
	if runName == baseName {
		return 0, true
	}
	prefix := baseName + "."
	if !strings.HasPrefix(runName, prefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(runName, prefix))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// isInconclusiveFromTermination reports whether an AnalysisRun ended in
// AnalysisPhaseInconclusive solely because in-flight measurements were
// terminated (e.g. a Job metric killed when the Experiment duration elapsed)
// rather than due to genuine inconclusive measurements.
func isInconclusiveFromTermination(run *v1alpha1.AnalysisRun) bool {
	if run.Status.Phase != v1alpha1.AnalysisPhaseInconclusive {
		return false
	}
	nonSecretArgs := make([]v1alpha1.Argument, 0, len(run.Spec.Args))
	for _, arg := range run.Spec.Args {
		copied := arg.DeepCopy()
		if copied.ValueFrom != nil && copied.ValueFrom.SecretKeyRef != nil {
			copied.ValueFrom = nil
			copied.Value = ptr.To("temp-for-secret")
		}
		nonSecretArgs = append(nonSecretArgs, *copied)
	}
	inconclusiveLimits := make(map[string]int32, len(run.Spec.Metrics))
	for _, m := range run.Spec.Metrics {
		if m.InconclusiveLimit == nil {
			continue
		}
		resolvedMetric, err := analysisutil.ResolveMetricArgs(m, nonSecretArgs)
		if err != nil {
			return false
		}
		if resolvedMetric.InconclusiveLimit != nil {
			inconclusiveLimits[resolvedMetric.Name] = int32(resolvedMetric.InconclusiveLimit.IntValue())
		}
	}
	foundTerminatedInconclusive := false
	for _, mr := range run.Status.MetricResults {
		if mr.DryRun || mr.Phase != v1alpha1.AnalysisPhaseInconclusive {
			continue
		}
		var terminatedCount int32
		for _, measurement := range mr.Measurements {
			if measurement.Phase == v1alpha1.AnalysisPhaseInconclusive && measurement.Message == metricTerminatedMessage {
				terminatedCount++
			}
		}
		if terminatedCount == 0 || mr.Inconclusive-terminatedCount > inconclusiveLimits[mr.Name] {
			return false
		}
		foundTerminatedInconclusive = true
	}
	return foundTerminatedInconclusive
}
