package alb

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"

	"github.com/sirupsen/logrus"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/utils/ptr"

	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rollout/trafficrouting"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	jsonutil "github.com/argoproj/argo-rollouts/utils/json"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
)

const (
	// Type holds this controller type
	Type = "ALB"
)

// ReconcilerConfig describes static configuration data for the ALB Ingress reconciler
type ReconcilerConfig struct {
	Rollout        *v1alpha1.Rollout
	Client         kubernetes.Interface
	Recorder       record.EventRecorder
	ControllerKind schema.GroupVersionKind
	IngressWrapper IngressWrapper
	Status         *v1alpha1.RolloutStatus
	VerifyWeight   *bool
	// AWS is the client that the reconciler asks AWS with when it verifies weights. Left nil, as the controller
	// leaves it, the reconciler builds the client itself, with aws.NewClient.
	AWS aws.Client
}

type IngressWrapper interface {
	GetCached(namespace, name string) (*ingressutil.Ingress, error)
	Patch(ctx context.Context, namespace, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions, subresources ...string) (*ingressutil.Ingress, error)
}

// Reconciler holds required fields to reconcile ALB Ingress resources
type Reconciler struct {
	cfg ReconcilerConfig
	log *logrus.Entry
	aws aws.Client
}

// NewReconciler returns a reconciler struct that brings the ALB Ingress into the desired state
func NewReconciler(cfg ReconcilerConfig) (*Reconciler, error) {
	awsClient := cfg.AWS
	if awsClient == nil {
		var err error
		awsClient, err = aws.NewClient()
		if err != nil {
			return nil, err
		}
	}
	reconciler := Reconciler{
		cfg: cfg,
		log: logutil.WithRollout(cfg.Rollout).WithField(logutil.IngressKey, cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress),
		aws: awsClient,
	}
	return &reconciler, nil
}

// Type indicates this reconciler is an ALB ingress reconciler
func (r *Reconciler) Type() string {
	return Type
}

// SetWeight modifies ALB Ingress resources to reach desired state
func (r *Reconciler) SetWeight(desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) error {
	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses; ingresses != nil {
		return r.SetWeightPerIngress(desiredWeight, ingresses, additionalDestinations...)
	} else {
		return r.SetWeightPerIngress(desiredWeight, []string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress}, additionalDestinations...)
	}
}

// SetWeightPerIngress modifies each ALB Ingress resource to reach desired state in the scenario of a rollout
func (r *Reconciler) SetWeightPerIngress(desiredWeight int32, ingresses []string, additionalDestinations ...v1alpha1.WeightDestination) error {
	for _, ingress := range ingresses {
		ctx := context.TODO()
		rollout := r.cfg.Rollout
		ingressName := ingress
		ingress, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, ingressName)
		if err != nil {
			return err
		}
		patch, modified, err := r.weightPatch(ingress, desiredWeight, additionalDestinations...)
		if _, notBuilt := err.(patchNotBuilt); notBuilt {
			return nil
		}
		if err != nil {
			return err
		}
		if !modified {
			r.log.Info("no changes to the ALB Ingress")
			return nil
		}
		r.log.WithField("patch", string(patch)).Debug("applying ALB Ingress patch")
		r.log.WithField("desiredWeight", desiredWeight).Info("updating ALB Ingress")
		r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "PatchingALBIngress"}, "Updating Ingress `%s` to desiredWeight '%d'", ingressName, desiredWeight)

		_, err = r.cfg.IngressWrapper.Patch(ctx, ingress.GetNamespace(), ingress.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
		if err != nil {
			r.log.WithField("err", err.Error()).Error("error patching alb ingress")
			return fmt.Errorf("error patching alb ingress `%s`: %v", ingressName, err)
		}
	}
	return nil
}

// patchNotBuilt is an error of working out the patch for an Ingress from what it is and what it should be.
// The methods that patch an Ingress end on it without an error and without a word, and do not go on to the
// Rollout's other Ingresses.
type patchNotBuilt struct {
	error
}

// weightPatch works out what SetWeight sends for one Ingress, from the Ingress as it was read: the merge patch
// that gives it the forward action for the weight and lists that action among the annotations the Rollout
// manages. modified says whether there is anything to send. It reads the Rollout and the Ingress, and
// nothing else.
func (r *Reconciler) weightPatch(ingress *ingressutil.Ingress, desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) ([]byte, bool, error) {
	rollout := r.cfg.Rollout
	actionService := rollout.Spec.Strategy.Canary.StableService
	if rollout.Spec.Strategy.Canary.TrafficRouting.ALB.RootService != "" {
		actionService = rollout.Spec.Strategy.Canary.TrafficRouting.ALB.RootService
	}
	port := rollout.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort
	if !ingressutil.HasRuleWithService(ingress, actionService) {
		return nil, false, fmt.Errorf("ingress does not have service `%s` in rules", actionService)
	}

	desiredAnnotations, err := getDesiredAnnotations(ingress, rollout, port, desiredWeight, additionalDestinations...)
	if err != nil {
		return nil, false, err
	}
	desiredIngress := ingressutil.NewIngressWithAnnotations(ingress.Mode(), desiredAnnotations)
	patch, modified, err := ingressutil.BuildIngressPatch(ingress.Mode(), ingress, desiredIngress, ingressutil.WithAnnotations())
	if err != nil {
		return nil, false, patchNotBuilt{err}
	}
	return patch, modified, nil
}

func (r *Reconciler) SetHeaderRoute(headerRoute *v1alpha1.SetHeaderRoute) error {
	if headerRoute == nil {
		return nil
	}

	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses; ingresses != nil {
		return r.SetHeaderRoutePerIngress(headerRoute, ingresses)
	} else {
		return r.SetHeaderRoutePerIngress(headerRoute, []string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress})
	}

}

func (r *Reconciler) SetHeaderRoutePerIngress(headerRoute *v1alpha1.SetHeaderRoute, ingresses []string) error {
	for _, ingress := range ingresses {
		ctx := context.TODO()
		rollout := r.cfg.Rollout
		ingressName := ingress

		ingress, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, ingressName)
		if err != nil {
			return err
		}

		patch, modified, err := r.headerRoutePatch(ingress, headerRoute)
		if _, notBuilt := err.(patchNotBuilt); notBuilt {
			return nil
		}
		if err != nil {
			return err
		}
		if !modified {
			r.log.Info("no changes to the ALB Ingress for header routing")
			return nil
		}
		r.log.WithField("patch", string(patch)).Debug("applying ALB Ingress patch")
		r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "PatchingALBIngress"}, "Updating Ingress `%s` to headerRoute '%d'", ingressName, headerRoute)

		_, err = r.cfg.IngressWrapper.Patch(ctx, ingress.GetNamespace(), ingress.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
		if err != nil {
			r.log.WithField("err", err.Error()).Error("error patching alb ingress")
			return fmt.Errorf("error patching alb ingress `%s`: %v", ingressName, err)
		}
	}
	return nil
}

// headerRoutePatch works out what SetHeaderRoute sends for one Ingress, from the Ingress as it was read. For a
// step with a match it is the merge patch that gives the Ingress the action and the condition of the header
// route, lists the two among the annotations the Rollout manages, and puts a path to the route's action into
// every rule; for a step without a match, the patch that takes all that out. Either way the paths are in the
// order of the Rollout's managedRoutes afterwards. modified says whether there is anything to send. It reads
// the Rollout and the Ingress, and nothing else.
func (r *Reconciler) headerRoutePatch(ingress *ingressutil.Ingress, headerRoute *v1alpha1.SetHeaderRoute) ([]byte, bool, error) {
	rollout := r.cfg.Rollout
	action := headerRoute.Name
	port := rollout.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort

	desiredAnnotations, err := getDesiredHeaderAnnotations(ingress, rollout, port, headerRoute)
	if err != nil {
		return nil, false, err
	}
	desiredIngress := ingressutil.NewIngressWithSpecAndAnnotations(ingress, desiredAnnotations)
	hasRule := ingressutil.HasRuleWithService(ingress, action)
	if hasRule && headerRoute.Match == nil {
		desiredIngress.RemovePathByServiceName(action)
	}
	if !hasRule && headerRoute.Match != nil {
		desiredIngress.CreateAnnotationBasedPath(action)
	}
	desiredIngress.SortHttpPaths(rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes)
	patch, modified, err := ingressutil.BuildIngressPatch(ingress.Mode(), ingress, desiredIngress, ingressutil.WithAnnotations(), ingressutil.WithSpec())
	if err != nil {
		return nil, false, patchNotBuilt{err}
	}
	return patch, modified, nil
}

// Gets the controller configuration flag for verifying alb weights
func (r *Reconciler) getShouldVerifyWeightCfg() bool {
	if r.cfg.VerifyWeight != nil {
		return *r.cfg.VerifyWeight
	}
	return defaults.VerifyTargetGroup()
}

func (r *Reconciler) VerifyWeight(desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) (*bool, error) {
	ingresses, verify := r.ingressesToVerify(desiredWeight)
	if !verify {
		return nil, nil
	}
	return r.VerifyWeightPerIngress(desiredWeight, ingresses, additionalDestinations...)
}

// ingressesToVerify says whether VerifyWeight is to ask AWS about the weights now, and for which Ingresses. When
// it is, the status the reconciler was given has a place for what will be found: status.alb, and one entry in
// status.albs for each Ingress. When verification is switched off, both are cleared. It reads the Rollout and
// the configuration, and writes to that status, and nothing else.
func (r *Reconciler) ingressesToVerify(desiredWeight int32) ([]string, bool) {
	if !r.getShouldVerifyWeightCfg() {
		r.cfg.Status.ALB = nil
		r.cfg.Status.ALBs = nil
		return nil, false
	}

	if !rolloututil.ShouldVerifyWeight(r.cfg.Rollout, desiredWeight) {
		// If we should not verify weight but the ALB status has not been set yet due to a Rollout resource just being
		// installed in the cluster we want to actually run the rest of the function, so we do not return if
		// r.cfg.Rollout.Status.ALB is nil. However, if we should not verify, and we have already updated the status once
		// we return early to avoid calling AWS apis.
		if r.cfg.Rollout.Status.ALBs != nil || r.cfg.Rollout.Status.ALB != nil {
			return nil, false
		}
	}

	if r.cfg.Status.ALB == nil {
		r.cfg.Status.ALB = &v1alpha1.ALBStatus{}
	}
	albsCount := len(r.cfg.Status.ALBs)
	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses; len(ingresses) > 0 {
		if albsCount == 0 || albsCount != len(ingresses) {
			r.cfg.Status.ALBs = make([]v1alpha1.ALBStatus, len(ingresses))
		}
		return ingresses, true
	} else {
		if albsCount == 0 || albsCount != 1 {
			r.cfg.Status.ALBs = make([]v1alpha1.ALBStatus, 1)
		}
		return []string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress}, true
	}
}

func (r *Reconciler) VerifyWeightPerIngress(desiredWeight int32, ingresses []string, additionalDestinations ...v1alpha1.WeightDestination) (*bool, error) {
	var numVerifiedWeights int
	numVerifiedWeights = 0
	for i, ingress := range ingresses {
		ctx := context.TODO()
		rollout := r.cfg.Rollout
		ingressName := ingress
		ingress, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, ingressName)
		if err != nil {
			return ptr.To[bool](false), err
		}
		verifiedWeights, stop, err := r.verifyWeightsOfIngress(ctx, i, ingressName, ingress, desiredWeight, additionalDestinations...)
		if stop {
			return ptr.To[bool](false), err
		}
		numVerifiedWeights += verifiedWeights
	}
	return ptr.To[bool](weightsVerified(numVerifiedWeights, len(ingresses), len(additionalDestinations))), nil
}

// weightsVerified is the verdict of VerifyWeightPerIngress, from how many weights were found at AWS as they
// were asked for: as many as the Rollout has Ingresses and additional destinations together, no fewer and no
// more.
func weightsVerified(numVerifiedWeights, numIngresses, numAdditionalDestinations int) bool {
	return numVerifiedWeights == numIngresses+numAdditionalDestinations
}

// verifyWeightsOfIngress asks AWS about the load balancers of one Ingress, the i-th of the Rollout, from the
// Ingress as it was read. For each hostname in the status of the Ingress it looks up the load balancer and its
// target groups, writes what it finds into the status the reconciler was given, into status.alb and into the
// i-th entry of status.albs, and compares the weight of the target group of the canary Service, and of each
// additional destination, with the weight asked for, with an event for each. It returns how many it found as
// asked for; whether the verification as a whole ends here as "not verified", because a load balancer was not
// found or a call failed; and the error of the call that failed. It asks AWS and records events, reads the
// Rollout and the Ingress, writes to that status, and touches nothing else.
func (r *Reconciler) verifyWeightsOfIngress(ctx context.Context, i int, ingressName string, ingress *ingressutil.Ingress, desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) (int, bool, error) {
	numVerifiedWeights := 0
	rollout := r.cfg.Rollout
	resourceIDToDest := map[string]v1alpha1.WeightDestination{}

	stableService, canaryService := trafficrouting.GetStableAndCanaryServices(rollout, true)
	canaryResourceID := aws.BuildTargetGroupResourceID(rollout.Namespace, ingress.GetName(), canaryService, rollout.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort)
	stableResourceID := aws.BuildTargetGroupResourceID(rollout.Namespace, ingress.GetName(), stableService, rollout.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort)

	for _, dest := range additionalDestinations {
		resourceID := aws.BuildTargetGroupResourceID(rollout.Namespace, ingress.GetName(), dest.ServiceName, rollout.Spec.Strategy.Canary.TrafficRouting.ALB.ServicePort)
		resourceIDToDest[resourceID] = dest
	}

	hostnames := ingress.GetLoadBalancerHostnames()
	if len(hostnames) == 0 {
		r.log.Infof("LoadBalancer not yet allocated")
	}

	for _, hostname := range hostnames {
		if hostname == "" {
			continue
		}
		lb, err := r.aws.FindLoadBalancerByDNSName(ctx, hostname)
		if err != nil {
			r.cfg.Recorder.Warnf(rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifyErrorReason}, conditions.TargetGroupVerifyErrorMessage, canaryService, "unknown", err.Error())
			return numVerifiedWeights, true, err
		}
		if lb == nil || lb.LoadBalancerArn == nil {
			r.cfg.Recorder.Warnf(rollout, record.EventOptions{EventReason: conditions.LoadBalancerNotFoundReason}, conditions.LoadBalancerNotFoundMessage, hostname)
			return numVerifiedWeights, true, nil
		}

		r.cfg.Status.ALBs[i].Ingress = ingressName
		r.cfg.Status.ALB.Ingress = ingressName
		updateLoadBalancerStatus(&r.cfg.Status.ALBs[i], lb, r.log)
		updateLoadBalancerStatus(r.cfg.Status.ALB, lb, r.log)

		lbTargetGroups, err := r.aws.GetTargetGroupMetadata(ctx, *lb.LoadBalancerArn)
		if err != nil {
			r.cfg.Recorder.Warnf(rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifyErrorReason}, conditions.TargetGroupVerifyErrorMessage, canaryService, "unknown", err.Error())
			return numVerifiedWeights, true, err
		}
		logCtx := r.log.WithField("lb", *lb.LoadBalancerArn)
		for _, tg := range lbTargetGroups {
			updateTargetGroupStatus(&r.cfg.Status.ALBs[i], &tg, canaryResourceID, stableResourceID, r.log)
			updateTargetGroupStatus(r.cfg.Status.ALB, &tg, canaryResourceID, stableResourceID, r.log)
			if tg.Weight != nil {
				if tg.Tags[defaults.GetalbTagKeyResourceID()] == canaryResourceID {
					logCtx := logCtx.WithField("tg", *tg.TargetGroupArn)
					logCtx.Infof("canary weight of %s (desired: %d, current: %d)", canaryResourceID, desiredWeight, *tg.Weight)
					verified := *tg.Weight == desiredWeight
					if verified {
						numVerifiedWeights += 1
						r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifiedReason}, conditions.TargetGroupVerifiedWeightsMessage, canaryService, *tg.TargetGroupArn, desiredWeight)
					} else {
						r.cfg.Recorder.Warnf(rollout, record.EventOptions{EventReason: conditions.TargetGroupUnverifiedReason}, conditions.TargetGroupUnverifiedWeightsMessage, canaryService, *tg.TargetGroupArn, desiredWeight, *tg.Weight)
					}
				} else if dest, ok := resourceIDToDest[tg.Tags[defaults.GetalbTagKeyResourceID()]]; ok {
					logCtx := logCtx.WithField("tg", *tg.TargetGroupArn)
					logCtx.Infof("%s weight of %s (desired: %d, current: %d)", dest.ServiceName, tg.Tags[defaults.GetalbTagKeyResourceID()], dest.Weight, *tg.Weight)
					verified := *tg.Weight == dest.Weight
					if verified {
						numVerifiedWeights += 1
						r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: conditions.TargetGroupVerifiedReason}, conditions.TargetGroupVerifiedWeightsMessage, dest.ServiceName, *tg.TargetGroupArn, dest.Weight)
					} else {
						r.cfg.Recorder.Warnf(rollout, record.EventOptions{EventReason: conditions.TargetGroupUnverifiedReason}, conditions.TargetGroupUnverifiedWeightsMessage, dest.ServiceName, *tg.TargetGroupArn, dest.Weight, *tg.Weight)
					}
				}
			}
		}
	}
	return numVerifiedWeights, false, nil
}

func updateLoadBalancerStatus(status *v1alpha1.ALBStatus, lb *elbv2types.LoadBalancer, log *logrus.Entry) {
	status.LoadBalancer.Name = *lb.LoadBalancerName
	status.LoadBalancer.ARN = *lb.LoadBalancerArn
	if lbArnParts := strings.Split(*lb.LoadBalancerArn, "/"); len(lbArnParts) > 2 {
		status.LoadBalancer.FullName = strings.Join(lbArnParts[2:], "/")
	} else {
		status.LoadBalancer.FullName = ""
		log.Errorf("error parsing load balancer arn: '%s'", *lb.LoadBalancerArn)
	}
}

func updateTargetGroupStatus(status *v1alpha1.ALBStatus, tg *aws.TargetGroupMeta, canaryResourceID string, stableResourceID string, log *logrus.Entry) {
	if tg.Tags[defaults.GetalbTagKeyResourceID()] == canaryResourceID {
		status.CanaryTargetGroup.Name = *tg.TargetGroupName
		status.CanaryTargetGroup.ARN = *tg.TargetGroupArn
		if tgArnParts := strings.Split(*tg.TargetGroupArn, "/"); len(tgArnParts) > 1 {
			status.CanaryTargetGroup.FullName = strings.Join(tgArnParts[1:], "/")
		} else {
			status.CanaryTargetGroup.FullName = ""
			log.Errorf("error parsing canary target group arn: '%s'", *tg.TargetGroupArn)
		}
	} else if tg.Tags[defaults.GetalbTagKeyResourceID()] == stableResourceID {
		status.StableTargetGroup.Name = *tg.TargetGroupName
		status.StableTargetGroup.ARN = *tg.TargetGroupArn
		if tgArnParts := strings.Split(*tg.TargetGroupArn, "/"); len(tgArnParts) > 1 {
			status.StableTargetGroup.FullName = strings.Join(tgArnParts[1:], "/")
		} else {
			status.StableTargetGroup.FullName = ""
			log.Errorf("error parsing stable target group arn: '%s'", *tg.TargetGroupArn)
		}
	}
}

func getForwardActionString(r *v1alpha1.Rollout, port int32, desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) (string, error) {
	stableService, canaryService := trafficrouting.GetStableAndCanaryServices(r, true)
	portStr := strconv.Itoa(int(port))
	stableWeight := int32(100)
	targetGroups := make([]ingressutil.ALBTargetGroup, 0)
	// create target group for canary
	targetGroups = append(targetGroups, ingressutil.ALBTargetGroup{
		ServiceName: canaryService,
		ServicePort: portStr,
		Weight:      ptr.To[int64](int64(desiredWeight)),
	})
	// update stableWeight
	stableWeight -= desiredWeight

	for _, dest := range additionalDestinations {
		// Create target group for each additional destination
		targetGroups = append(targetGroups, ingressutil.ALBTargetGroup{
			ServiceName: dest.ServiceName,
			ServicePort: portStr,
			Weight:      ptr.To[int64](int64(dest.Weight)),
		})
		stableWeight -= dest.Weight
	}

	// Create target group for stable with updated stableWeight
	targetGroups = append(targetGroups, ingressutil.ALBTargetGroup{
		ServiceName: stableService,
		ServicePort: portStr,
		Weight:      ptr.To[int64](int64(stableWeight)),
	})

	action := ingressutil.ALBAction{
		Type: "forward",
		ForwardConfig: ingressutil.ALBForwardConfig{
			TargetGroups: targetGroups,
		},
	}

	var stickinessConfig = r.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig
	if stickinessConfig != nil && stickinessConfig.Enabled {
		// AWS API valid range
		// https://docs.aws.amazon.com/elasticloadbalancing/latest/APIReference/API_TargetGroupStickinessConfig.html
		if stickinessConfig.DurationSeconds < 1 || stickinessConfig.DurationSeconds > 604800 {
			return "", fmt.Errorf("TargetGroupStickinessConfig's duration must be between 1 and 604800 seconds (7 days)!")
		}
		newStickyConfig := ingressutil.ALBTargetGroupStickinessConfig{
			Enabled:         true,
			DurationSeconds: stickinessConfig.DurationSeconds,
		}
		action.ForwardConfig.TargetGroupStickinessConfig = &newStickyConfig
	}

	bytes := jsonutil.MustMarshal(action)
	return string(bytes), nil
}

func getDesiredAnnotations(current *ingressutil.Ingress, r *v1alpha1.Rollout, port int32, desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) (map[string]string, error) {
	desired := current.DeepCopy().GetAnnotations()
	key := ingressutil.ALBActionAnnotationKey(r)
	value, err := getForwardActionString(r, port, desiredWeight, additionalDestinations...)
	if err != nil {
		return nil, err
	}
	if desired == nil {
		desired = make(map[string]string)
	}
	desired[key] = value
	return modifyManagedAnnotation(desired, r.Name, true, key)
}

func getDesiredHeaderAnnotations(current *ingressutil.Ingress, r *v1alpha1.Rollout, port int32, headerRoute *v1alpha1.SetHeaderRoute) (map[string]string, error) {
	desired := current.DeepCopy().GetAnnotations()
	actionKey := ingressutil.ALBHeaderBasedActionAnnotationKey(r, headerRoute.Name)
	conditionKey := ingressutil.ALBHeaderBasedConditionAnnotationKey(r, headerRoute.Name)
	add := headerRoute.Match != nil
	if add {
		actionValue, err := getTrafficForwardActionString(r, port)
		if err != nil {
			return nil, err
		}
		conditionValue, err := getTrafficForwardConditionString(headerRoute)
		if err != nil {
			return nil, err
		}
		desired[actionKey] = actionValue
		desired[conditionKey] = conditionValue
	} else {
		delete(desired, actionKey)
		delete(desired, conditionKey)
	}

	return modifyManagedAnnotation(desired, r.Name, add, actionKey, conditionKey)
}

func modifyManagedAnnotation(annotations map[string]string, rolloutName string, add bool, annotationKeys ...string) (map[string]string, error) {
	m, err := ingressutil.NewManagedALBAnnotations(annotations[ingressutil.ManagedAnnotations])
	if err != nil {
		return nil, err
	}
	managedAnnotation := m[rolloutName]
	if managedAnnotation == nil {
		managedAnnotation = ingressutil.ManagedALBAnnotation{}
	}
	for _, annotationKey := range annotationKeys {
		if add {
			if !hasValue(managedAnnotation, annotationKey) {
				managedAnnotation = append(managedAnnotation, annotationKey)
			}
		} else {
			managedAnnotation = removeValue(managedAnnotation, annotationKey)
		}
	}
	m[rolloutName] = managedAnnotation
	annotations[ingressutil.ManagedAnnotations] = m.String()
	return annotations, nil
}

func hasValue(array []string, key string) bool {
	for _, item := range array {
		if item == key {
			return true
		}
	}
	return false
}

func removeValue(array []string, key string) []string {
	for i, v := range array {
		if v == key {
			array = append(array[:i], array[i+1:]...)
		}
	}
	return array
}

func getTrafficForwardActionString(r *v1alpha1.Rollout, port int32) (string, error) {
	_, canaryService := trafficrouting.GetStableAndCanaryServices(r, true)
	portStr := strconv.Itoa(int(port))
	weight := int64(100)
	targetGroups := make([]ingressutil.ALBTargetGroup, 0)
	// create target group for canary
	targetGroups = append(targetGroups, ingressutil.ALBTargetGroup{
		ServiceName: canaryService,
		ServicePort: portStr,
		Weight:      ptr.To[int64](weight),
	})

	action := ingressutil.ALBAction{
		Type: "forward",
		ForwardConfig: ingressutil.ALBForwardConfig{
			TargetGroups: targetGroups,
		},
	}

	var stickinessConfig = r.Spec.Strategy.Canary.TrafficRouting.ALB.StickinessConfig
	if stickinessConfig != nil && stickinessConfig.Enabled {
		// AWS API valid range
		// https://docs.aws.amazon.com/elasticloadbalancing/latest/APIReference/API_TargetGroupStickinessConfig.html
		if stickinessConfig.DurationSeconds < 1 || stickinessConfig.DurationSeconds > 604800 {
			return "", fmt.Errorf("TargetGroupStickinessConfig's duration must be between 1 and 604800 seconds (7 days)!")
		}
		newStickyConfig := ingressutil.ALBTargetGroupStickinessConfig{
			Enabled:         true,
			DurationSeconds: stickinessConfig.DurationSeconds,
		}
		action.ForwardConfig.TargetGroupStickinessConfig = &newStickyConfig
	}

	bytes := jsonutil.MustMarshal(action)
	return string(bytes), nil
}

// Two exact matches with the same header name should be merged into the values array of the same condition
func upsertCondition(res []ingressutil.ALBCondition, match v1alpha1.HeaderRoutingMatch) []ingressutil.ALBCondition {
	for i, condition := range res {
		if condition.HttpHeaderConfig.HttpHeaderName == match.HeaderName {
			res[i].HttpHeaderConfig.Values = append(res[i].HttpHeaderConfig.Values, match.HeaderValue.Exact)
			return res
		}
	}
	condition := ingressutil.ALBCondition{
		Field: "http-header",
		HttpHeaderConfig: ingressutil.HttpHeaderConfig{
			HttpHeaderName: match.HeaderName,
			Values:         []string{match.HeaderValue.Exact},
		},
	}
	return append(res, condition)
}

func getTrafficForwardConditionString(headerRoute *v1alpha1.SetHeaderRoute) (string, error) {
	var res []ingressutil.ALBCondition
	for _, match := range headerRoute.Match {
		res = upsertCondition(res, match)
	}
	bytes := jsonutil.MustMarshal(res)
	return string(bytes), nil
}

// UpdateHash informs a traffic routing reconciler about new canary/stable pod hashes
func (r *Reconciler) UpdateHash(canaryHash, stableHash string, additionalDestinations ...v1alpha1.WeightDestination) error {
	return nil
}

func (r *Reconciler) SetMirrorRoute(setMirrorRoute *v1alpha1.SetMirrorRoute) error {
	return nil
}

func (r *Reconciler) RemoveManagedRoutes() error {
	if len(r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes) == 0 {
		return nil
	}

	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingresses; ingresses != nil {
		return r.RemoveManagedRoutesPerIngress(ingresses)
	} else {
		return r.RemoveManagedRoutesPerIngress([]string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.ALB.Ingress})
	}
}

func (r *Reconciler) RemoveManagedRoutesPerIngress(ingresses []string) error {
	for _, ingress := range ingresses {
		ctx := context.TODO()
		rollout := r.cfg.Rollout
		ingressName := ingress

		ingress, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, ingressName)
		if err != nil {
			return err
		}

		patch, modified, err := r.removeManagedRoutesPatch(ingress)
		if _, notBuilt := err.(patchNotBuilt); notBuilt {
			return nil
		}
		if err != nil {
			return err
		}
		if !modified {
			r.log.Info("no changes to the ALB Ingress for header routing")
			return nil
		}
		r.log.WithField("patch", string(patch)).Debug("applying ALB Ingress patch")
		r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "PatchingALBIngress"}, "Updating Ingress `%s` removing managed routes", ingressName)

		_, err = r.cfg.IngressWrapper.Patch(ctx, ingress.GetNamespace(), ingress.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
		if err != nil {
			r.log.WithField("err", err.Error()).Error("error patching alb ingress")
			return fmt.Errorf("error patching alb ingress `%s`: %v", ingressName, err)
		}
	}
	return nil
}

// removeManagedRoutesPatch works out what RemoveManagedRoutes sends for one Ingress, from the Ingress as it was
// read: the merge patch that takes out the action, the condition and the path of each of the Rollout's
// managedRoutes, and takes the two annotations off the list of what the Rollout manages. modified says whether
// there is anything to send. It reads the Rollout and the Ingress, and nothing else.
func (r *Reconciler) removeManagedRoutesPatch(ingress *ingressutil.Ingress) ([]byte, bool, error) {
	rollout := r.cfg.Rollout
	desiredAnnotations := ingress.DeepCopy().GetAnnotations()
	var actionKeys []string
	for _, managedRoute := range rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes {
		actionKey := ingressutil.ALBHeaderBasedActionAnnotationKey(rollout, managedRoute.Name)
		conditionKey := ingressutil.ALBHeaderBasedConditionAnnotationKey(rollout, managedRoute.Name)
		delete(desiredAnnotations, actionKey)
		delete(desiredAnnotations, conditionKey)
		actionKeys = append(actionKeys, actionKey, conditionKey)
	}
	desiredAnnotations, err := modifyManagedAnnotation(desiredAnnotations, rollout.Name, false, actionKeys...)
	if err != nil {
		return nil, false, err
	}

	desiredIngress := ingressutil.NewIngressWithSpecAndAnnotations(ingress, desiredAnnotations)

	for _, managedRoute := range rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes {
		desiredIngress.RemovePathByServiceName(managedRoute.Name)
	}

	patch, modified, err := ingressutil.BuildIngressPatch(ingress.Mode(), ingress, desiredIngress, ingressutil.WithAnnotations(), ingressutil.WithSpec())
	if err != nil {
		return nil, false, patchNotBuilt{err}
	}
	return patch, modified, nil
}
