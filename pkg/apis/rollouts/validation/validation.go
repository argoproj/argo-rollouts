package validation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	unversionedvalidation "k8s.io/apimachinery/pkg/apis/meta/v1/validation"
	"k8s.io/apimachinery/pkg/util/intstr"
	validationutil "k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/kubernetes/pkg/apis/apps/validation"
	"k8s.io/kubernetes/pkg/apis/core"
	corev1defaults "k8s.io/kubernetes/pkg/apis/core/v1"
	apivalidation "k8s.io/kubernetes/pkg/apis/core/validation"
	"k8s.io/kubernetes/pkg/capabilities"
	"k8s.io/kubernetes/pkg/fieldpath"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
	"github.com/argoproj/argo-rollouts/utils/weightutil"
)

const (
	// Validate Spec constants

	// MissingFieldMessage the message to indicate rollout is missing a field
	MissingFieldMessage = "Rollout has missing field '%s'"
	// InvalidSetWeightMessage indicates the setweight value needs to be between 0 and max weight
	InvalidSetWeightMessage = "SetWeight needs to be between 0 and %d"
	// InvalidMaxTrafficWeightMessage indicates the maxTrafficWeight value is not a usable total weight
	InvalidMaxTrafficWeightMessage = "MaxTrafficWeight needs to be greater than 0"
	// InvalidCanaryExperimentTemplateWeightWithoutTrafficRouting indicates experiment weight cannot be set without trafficRouting
	InvalidCanaryExperimentTemplateWeightWithoutTrafficRouting = "Experiment template weight cannot be set unless TrafficRouting is enabled"
	// InvalidSetCanaryScaleTrafficPolicy indicates that TrafficRouting, required for SetCanaryScale, is missing
	InvalidSetCanaryScaleTrafficPolicy = "SetCanaryScale requires TrafficRouting to be set"
	// InvalidSetHeaderRouteTrafficPolicy indicates that TrafficRouting required for SetHeaderRoute is missing
	InvalidSetHeaderRouteTrafficPolicy = "SetHeaderRoute requires TrafficRouting, supports Istio and ALB and Apisix"
	// InvalidSetMirrorRouteTrafficPolicy indicates that TrafficRouting, required for SetMirrorRoute, is missing
	InvalidSetMirrorRouteTrafficPolicy = "SetMirrorRoute requires TrafficRouting, supports Istio and Plugins"
	// InvalidStringMatchMultipleValuePolicy indicates that SetCanaryScale, has multiple values set
	InvalidStringMatchMultipleValuePolicy = "StringMatch match value must have exactly one of the following: exact, regex, prefix"
	// InvalidStringMatchMissedValuePolicy indicates that SetCanaryScale, has multiple values set
	InvalidStringMatchMissedValuePolicy = "StringMatch value missed, match value must have one of the following: exact, regex, prefix"
	// InvalidSetHeaderRouteALBValuePolicy indicates that SetHeaderRouting using with ALB missed the 'exact' value
	InvalidSetHeaderRouteALBValuePolicy = "SetHeaderRoute match value invalid. ALB supports 'exact' value only"
	// InvalidDurationMessage indicates the Duration value needs to be greater than 0
	InvalidDurationMessage = "Duration needs to be greater than 0"
	// InvalidMaxSurgeMaxUnavailable indicates both maxSurge and MaxUnavailable can not be set to zero
	InvalidMaxSurgeMaxUnavailable = "MaxSurge and MaxUnavailable both can not be zero"
	// InvalidStepMessage indicates that a step must have either experiment, setWeight, setCanaryScale, plugin or pause
	InvalidStepMessage = "Step must have one of the following set: experiment, setWeight, setCanaryScale, plugin or pause"
	// InvalidStrategyMessage indicates that multiple strategies can not be listed
	InvalidStrategyMessage = "Multiple Strategies can not be listed"
	// DuplicatedServicesBlueGreenMessage the message to indicate that the rollout uses the same service for the active and preview services
	DuplicatedServicesBlueGreenMessage = "This rollout uses the same service for the active and preview services, but two different services are required."
	// BlueGreenTrafficRoutingRequiresRouterMessage indicates blueGreen.trafficRouting has no traffic router
	BlueGreenTrafficRoutingRequiresRouterMessage = "blueGreen.trafficRouting requires a traffic router"
	// BlueGreenTrafficRoutingAppMeshMessage indicates AppMesh is not supported by blueGreen.trafficRouting
	BlueGreenTrafficRoutingAppMeshMessage = "blueGreen.trafficRouting does not support appMesh"
	// BlueGreenTrafficRoutingManagedRoutesMessage indicates managedRoutes are canary-only
	BlueGreenTrafficRoutingManagedRoutesMessage = "managedRoutes are set by canary steps and are not supported with blueGreen"
	// BlueGreenTrafficRoutingRequiresPreviewMessage indicates blueGreen.trafficRouting needs a preview service
	BlueGreenTrafficRoutingRequiresPreviewMessage = "blueGreen.trafficRouting without pingPong requires a previewService: traffic is moved to it during promotion"
	// BlueGreenPingPongRequiresTrafficRoutingMessage indicates blueGreen.pingPong is set without trafficRouting
	BlueGreenPingPongRequiresTrafficRoutingMessage = "blueGreen.pingPong requires blueGreen.trafficRouting"
	// BlueGreenPingPongDestinationRuleMessage indicates blueGreen.pingPong is combined with Istio subset-level routing
	BlueGreenPingPongDestinationRuleMessage = "blueGreen.pingPong is not supported with an Istio destinationRule: subset-level routing already keeps each version in its own subset"
	// BlueGreenPingPongDistinctMessage indicates the ping/pong services overlap with each other or the active/preview service
	BlueGreenPingPongDistinctMessage = "blueGreen.pingPong services must be different from each other and from activeService/previewService"
	// DuplicatedServicesCanaryMessage indicates that the rollout uses the same service for the stable and canary services
	DuplicatedServicesCanaryMessage = "This rollout uses the same service for the stable and canary services, but two different services are required."
	// InvalidAntiAffinityStrategyMessage indicates that Anti-Affinity can only have one strategy listed
	InvalidAntiAffinityStrategyMessage = "AntiAffinity must have exactly one strategy listed"
	// InvalidAntiAffinityWeightMessage indicates that Anti-Affinity must have weight between 1-100
	InvalidAntiAffinityWeightMessage = "AntiAffinity weight must be between 1-100"
	// ScaleDownLimitLargerThanRevisionLimit the message to indicate that the rollout's revision history limit can not be smaller than the rollout's scale down limit
	ScaleDownLimitLargerThanRevisionLimit = "This rollout's revision history limit can not be smaller than the rollout's scale down limit"
	// InvalidTrafficRoutingMessage indicates that both canary and stable service must be set to use Traffic Routing
	InvalidTrafficRoutingMessage = "Canary service and Stable service must to be set to use Traffic Routing"
	// InvalidAnalysisArgsMessage indicates that arguments provided in analysis steps are referencing un-supported metadatafield.
	//supported fields are "metadata.annotations", "metadata.labels", "metadata.name", "metadata.namespace", "metadata.uid"
	InvalidAnalysisArgsMessage = "Analyses arguments must refer to valid object metadata supported by downwardAPI"
	// InvalidCanaryScaleDownDelay indicates that canary.scaleDownDelaySeconds cannot be used
	InvalidCanaryScaleDownDelay = "Canary scaleDownDelaySeconds can only be used with traffic routing"
	// InvalidCanaryDynamicStableScale indicates that canary.dynamicStableScale cannot be used
	InvalidCanaryDynamicStableScale = "Canary dynamicStableScale can only be used with traffic routing"
	// InvalidCanaryDynamicStableScaleWithScaleDownDelay indicates that canary.dynamicStableScale cannot be used with scaleDownDelaySeconds
	InvalidCanaryDynamicStableScaleWithScaleDownDelay = "Canary dynamicStableScale cannot be used with scaleDownDelaySeconds"
	// InvalidCanaryMaxWeightOnlySupportInNginxAndPlugins indicates that canary.maxTrafficWeight cannot be used
	InvalidCanaryMaxWeightOnlySupportInNginxAndPlugins = "Canary maxTrafficWeight in traffic routing only supported in Nginx and Plugins"
	// InvalidPingPongProvidedMessage indicates that both ping and pong service must be set to use Ping-Pong feature
	InvalidPingPongProvidedMessage = "Ping service and Pong service must to be set to use Ping-Pong feature"
	// DuplicatedPingPongServicesMessage indicates that the rollout uses the same service for the ping and pong services
	DuplicatedPingPongServicesMessage = "This rollout uses the same service for the ping and pong services, but two different services are required."
	// MissedAlbRootServiceMessage indicates that the rollout with ALB TrafficRouting and ping pong feature enabled must have root service provided
	MissedAlbRootServiceMessage = "Root service field is required for the configuration with ALB and ping-pong feature enabled"
	// PingPongWithRouterOnlyMessage At this moment ping-pong feature works with the ALB, Istio, and plugin-based traffic routers only
	PingPongWithRouterOnlyMessage = "Ping-pong feature works with the ALB, Istio, and plugin-based traffic routers only"
	// InvalideStepRouteNameNotFoundInManagedRoutes A step has been configured that requires managedRoutes and the route name
	// is missing from managedRoutes
	InvalideStepRouteNameNotFoundInManagedRoutes = "Steps define a route that does not exist in spec.strategy.canary.trafficRouting.managedRoutes"
	// DuplicateEphemeralMetadataWarning indicates that a label/annotation is defined both in the pod template and in ephemeral metadata.
	// TODO: turn this into a validation error in a future version
	DuplicateEphemeralMetadataWarning = "Rollout %q defines %s %q in both spec.template.metadata.%s and %s.%s. Overriding pod template metadata with ephemeral metadata is deprecated and will be prohibited in a future version of Argo Rollouts. Define it in only one place."
)

// allowAllPodValidationOptions allows all pod options to be true for the purposes of rollout pod
// spec validation. We allow everything because we don't know what is truly allowed in the cluster
// and rely on ReplicaSet/Pod creation to enforce if these options are truly allowed.
// NOTE: this variable may need to be updated whenever we update our k8s libraries as new options
// are introduced or removed.
var allowAllPodValidationOptions = apivalidation.PodValidationOptions{
	AllowInvalidPodDeletionCost:     true,
	AllowIndivisibleHugePagesValues: true,
}

// allowPrivilegedCapabilities mirrors what kube-apiserver sets at startup so
// that the upstream pod-spec validator we reuse below sees the rollout's pod
// spec as-is and can correctly evaluate cross-field rules such as
// "Bidirectional mountPropagation requires privileged container". It is
// applied via capabilities.Initialize() right before invoking the validator;
// capabilities.Initialize uses sync.Once internally, so subsequent calls are
// safe no-ops. Replaces the previous workaround that stripped Privileged from
// each container before validation, which broke other cross-field rules.
// See https://github.com/argoproj/argo-rollouts/issues/796 (original) and
// https://github.com/argoproj/argo-rollouts/issues/3130 (Bidirectional mounts).
var allowPrivilegedCapabilities = capabilities.Capabilities{
	AllowPrivileged: true,
	PrivilegedSources: capabilities.PrivilegedSources{
		HostNetworkSources: []string{},
		HostPIDSources:     []string{},
		HostIPCSources:     []string{},
	},
}

func ValidateRollout(rollout *v1alpha1.Rollout) field.ErrorList {
	allErrs := field.ErrorList{}
	allErrs = append(allErrs, ValidateRolloutSpec(rollout, field.NewPath("spec"))...)
	return allErrs
}

// GetRolloutWarnings returns non-blocking warnings about the rollout spec.
// Currently it reports labels/annotations that are defined both in the pod template and in ephemeral metadata.
func GetRolloutWarnings(rollout *v1alpha1.Rollout) []string {
	var warnings []string
	check := func(path string, md *v1alpha1.PodTemplateMetadata) {
		if md == nil {
			return
		}
		warnings = append(warnings, duplicateKeyWarnings(rollout.Name, "label", "labels", path, rollout.Spec.Template.Labels, md.Labels)...)
		warnings = append(warnings, duplicateKeyWarnings(rollout.Name, "annotation", "annotations", path, rollout.Spec.Template.Annotations, md.Annotations)...)
	}
	if canary := rollout.Spec.Strategy.Canary; canary != nil {
		check("spec.strategy.canary.canaryMetadata", canary.CanaryMetadata)
		check("spec.strategy.canary.stableMetadata", canary.StableMetadata)
	}
	if blueGreen := rollout.Spec.Strategy.BlueGreen; blueGreen != nil {
		check("spec.strategy.blueGreen.previewMetadata", blueGreen.PreviewMetadata)
		check("spec.strategy.blueGreen.activeMetadata", blueGreen.ActiveMetadata)
	}
	return warnings
}

func duplicateKeyWarnings(rolloutName, kind, field, path string, template, ephemeral map[string]string) []string {
	var warnings []string
	for key := range ephemeral {
		if _, ok := template[key]; ok {
			warnings = append(warnings, fmt.Sprintf(DuplicateEphemeralMetadataWarning, rolloutName, kind, key, field, path, field))
		}
	}
	slices.Sort(warnings)
	return warnings
}

// ValidateRolloutSpec checks for a valid spec otherwise returns a list of errors.
func ValidateRolloutSpec(rollout *v1alpha1.Rollout, fldPath *field.Path) field.ErrorList {
	spec := rollout.Spec
	allErrs := field.ErrorList{}

	replicas := defaults.GetReplicasOrDefault(spec.Replicas)
	allErrs = append(allErrs, apivalidation.ValidateNonnegativeField(int64(replicas), fldPath.Child("replicas"))...)

	if spec.WorkloadRef == nil {
		if spec.Selector == nil {
			message := fmt.Sprintf(MissingFieldMessage, ".spec.selector")
			allErrs = append(allErrs, field.Required(fldPath.Child("selector"), message))
		} else {
			allErrs = append(allErrs, unversionedvalidation.ValidateLabelSelector(spec.Selector, unversionedvalidation.LabelSelectorValidationOptions{}, fldPath.Child("selector"))...)
			if len(spec.Selector.MatchLabels)+len(spec.Selector.MatchExpressions) == 0 {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("selector"), spec.Selector, "empty selector is invalid for deployment"))
			}
		}
	}

	if !rollout.Spec.TemplateResolvedFromRef && (spec.WorkloadRef != nil && !spec.EmptyTemplate()) {
		// WorkloadRef and template can not be set at the same time for lint plugin
		// During reconciliation, TemplateResolvedFromRef is true and will not reach here
		allErrs = append(allErrs, field.InternalError(fldPath.Child("template"),
			fmt.Errorf("template must be empty for workload reference rollout")))
	}

	selector, err := metav1.LabelSelectorAsSelector(spec.Selector)
	if err != nil {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("selector"), spec.Selector, "invalid label selector"))
	} else {
		// The upstream K8s validation we are using expects the default values of a PodSpec to be set otherwise throwing a validation error.
		// However, the Rollout does not need to have them set since the ReplicaSet it creates will have the default values set.
		// As a result, the controller sets the default values before validation to prevent the validation errors due to the lack of these default fields. See #576 for more info.
		podTemplate := corev1.PodTemplate{
			Template: *spec.Template.DeepCopy(),
		}
		corev1defaults.SetObjectDefaults_PodTemplate(&podTemplate)
		templateCoreV1 := podTemplate.Template
		// ValidatePodTemplateSpecForReplicaSet function requires PodTemplateSpec from "k8s.io/api/core".
		// We must cast spec.Template from "k8s.io/api/core/v1" to "k8s.io/api/core" in order to use ValidatePodTemplateSpecForReplicaSet.
		data, structConvertErr := json.Marshal(&templateCoreV1)
		if structConvertErr != nil {
			allErrs = append(allErrs, field.InternalError(fldPath.Child("template"), structConvertErr))
			return allErrs
		}
		var template core.PodTemplateSpec
		structConvertErr = json.Unmarshal(data, &template)
		if structConvertErr != nil {
			allErrs = append(allErrs, field.InternalError(fldPath.Child("template"), structConvertErr))
			return allErrs
		}
		template.ObjectMeta = spec.Template.ObjectMeta

		// Skip validating empty template for rollout resolved from ref
		if rollout.Spec.TemplateResolvedFromRef || spec.WorkloadRef == nil {
			capabilities.Initialize(allowPrivilegedCapabilities)
			allErrs = append(allErrs, validation.ValidatePodTemplateSpecForReplicaSet(&template, selector, replicas, fldPath.Child("template"), allowAllPodValidationOptions)...)
		}
	}
	allErrs = append(allErrs, apivalidation.ValidateNonnegativeField(int64(spec.MinReadySeconds), fldPath.Child("minReadySeconds"))...)

	revisionHistoryLimit := defaults.GetRevisionHistoryLimitOrDefault(rollout)
	allErrs = append(allErrs, apivalidation.ValidateNonnegativeField(int64(revisionHistoryLimit), fldPath.Child("revisionHistoryLimit"))...)

	progressDeadlineSeconds := defaults.GetProgressDeadlineSecondsOrDefault(rollout)
	allErrs = append(allErrs, apivalidation.ValidateNonnegativeField(int64(progressDeadlineSeconds), fldPath.Child("progressDeadlineSeconds"))...)
	if progressDeadlineSeconds <= spec.MinReadySeconds {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("progressDeadlineSeconds"), progressDeadlineSeconds, "must be greater than minReadySeconds"))
	}

	allErrs = append(allErrs, ValidateRolloutStrategy(rollout, fldPath.Child("strategy"))...)

	return allErrs
}

func ValidateRolloutStrategy(rollout *v1alpha1.Rollout, fldPath *field.Path) field.ErrorList {
	strategy := rollout.Spec.Strategy
	allErrs := field.ErrorList{}
	if strategy.BlueGreen == nil && strategy.Canary == nil {
		message := fmt.Sprintf(MissingFieldMessage, ".spec.strategy.canary or .spec.strategy.blueGreen")
		allErrs = append(allErrs, field.Required(fldPath.Child("strategy"), message))
	} else if strategy.BlueGreen != nil && strategy.Canary != nil {
		errVal := fmt.Sprintf("blueGreen: %t canary: %t", rollout.Spec.Strategy.BlueGreen != nil, rollout.Spec.Strategy.Canary != nil)
		allErrs = append(allErrs, field.Invalid(fldPath.Child("strategy"), errVal, InvalidStrategyMessage))
	} else if strategy.BlueGreen != nil {
		allErrs = append(allErrs, ValidateRolloutStrategyBlueGreen(rollout, fldPath)...)
	} else if strategy.Canary != nil {
		allErrs = append(allErrs, ValidateRolloutStrategyCanary(rollout, fldPath)...)
	}
	return allErrs
}

func ValidateRolloutStrategyBlueGreen(rollout *v1alpha1.Rollout, fldPath *field.Path) field.ErrorList {
	blueGreen := rollout.Spec.Strategy.BlueGreen
	allErrs := field.ErrorList{}
	if blueGreen.ActiveService == blueGreen.PreviewService {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("activeService"), blueGreen.ActiveService, DuplicatedServicesBlueGreenMessage))
	}
	revisionHistoryLimit := defaults.GetRevisionHistoryLimitOrDefault(rollout)
	if blueGreen.ScaleDownDelayRevisionLimit != nil && revisionHistoryLimit < *blueGreen.ScaleDownDelayRevisionLimit {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("scaleDownDelayRevisionLimit"), *blueGreen.ScaleDownDelayRevisionLimit, ScaleDownLimitLargerThanRevisionLimit))
	}
	allErrs = append(allErrs, ValidateRolloutStrategyAntiAffinity(blueGreen.AntiAffinity, fldPath.Child("antiAffinity"))...)
	allErrs = append(allErrs, validateBlueGreenTrafficRouting(rollout.Name, blueGreen, fldPath.Child("blueGreen"))...)
	return allErrs
}

func validateBlueGreenTrafficRouting(rolloutName string, blueGreen *v1alpha1.BlueGreenStrategy, bgPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	tr := blueGreen.TrafficRouting
	fldPath := bgPath.Child("trafficRouting")
	if tr == nil {
		if blueGreen.PingPong != nil {
			allErrs = append(allErrs, field.Required(fldPath, BlueGreenPingPongRequiresTrafficRoutingMessage))
		}
		return allErrs
	}
	if tr.AppMesh != nil {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("appMesh"), tr.AppMesh, BlueGreenTrafficRoutingAppMeshMessage))
	}
	if tr.ALB == nil && tr.Istio == nil && tr.Nginx == nil && tr.SMI == nil && tr.Ambassador == nil &&
		tr.Traefik == nil && tr.Apisix == nil && tr.AppMesh == nil && len(tr.Plugins) == 0 {
		allErrs = append(allErrs, field.Required(fldPath, BlueGreenTrafficRoutingRequiresRouterMessage))
	}
	if len(tr.ManagedRoutes) > 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("managedRoutes"), tr.ManagedRoutes, BlueGreenTrafficRoutingManagedRoutesMessage))
	}
	if tr.MaxTrafficWeight != nil {
		if tr.Nginx == nil && len(tr.Plugins) == 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("maxTrafficWeight"), *tr.MaxTrafficWeight, InvalidCanaryMaxWeightOnlySupportInNginxAndPlugins))
		}
		if *tr.MaxTrafficWeight < 1 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("maxTrafficWeight"), *tr.MaxTrafficWeight, InvalidMaxTrafficWeightMessage))
		}
	}
	if tr.Apisix != nil && (tr.Apisix.Route == nil || tr.Apisix.Route.Name == "") {
		allErrs = append(allErrs, field.Required(fldPath.Child("apisix", "route", "name"), "an apisix route is required"))
	}
	if pp := blueGreen.PingPong; pp != nil {
		ppPath := bgPath.Child("pingPong")
		// every configured router must support ping-pong (they all route to the ping and pong services)
		if (tr.ALB == nil && tr.Istio == nil && len(tr.Plugins) == 0) ||
			tr.Nginx != nil || tr.SMI != nil || tr.Ambassador != nil || tr.Traefik != nil || tr.Apisix != nil || tr.AppMesh != nil {
			allErrs = append(allErrs, field.Invalid(ppPath, pp, PingPongWithRouterOnlyMessage))
		}
		if tr.Istio != nil && tr.Istio.DestinationRule != nil {
			// subset-level routing already keeps each version apart by pod template hash
			allErrs = append(allErrs, field.Invalid(fldPath.Child("istio", "destinationRule"), tr.Istio.DestinationRule.Name, BlueGreenPingPongDestinationRuleMessage))
		}
		if tr.ALB != nil && tr.ALB.RootService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("alb").Child("rootService"), tr.ALB.RootService, MissedAlbRootServiceMessage))
		}
		ping, pong := pp.PingService, pp.PongService
		switch {
		case ping == "" && pong == "":
			// controller-managed ping and pong services: their names must not be taken by active/preview
			for _, svc := range []string{serviceutil.ManagedPingPongServiceName(rolloutName, "ping"), serviceutil.ManagedPingPongServiceName(rolloutName, "pong")} {
				if svc == blueGreen.ActiveService || svc == blueGreen.PreviewService {
					allErrs = append(allErrs, field.Invalid(ppPath, svc, BlueGreenPingPongDistinctMessage))
				}
			}
		case ping == "":
			allErrs = append(allErrs, field.Required(ppPath.Child("pingService"), "pingService is required when pongService is set"))
		case pong == "":
			allErrs = append(allErrs, field.Required(ppPath.Child("pongService"), "pongService is required when pingService is set"))
		case ping == pong:
			allErrs = append(allErrs, field.Invalid(ppPath.Child("pongService"), pp.PongService, BlueGreenPingPongDistinctMessage))
		}
		for _, svc := range []string{pp.PingService, pp.PongService} {
			if svc != "" && (svc == blueGreen.ActiveService || svc == blueGreen.PreviewService) {
				allErrs = append(allErrs, field.Invalid(ppPath, svc, BlueGreenPingPongDistinctMessage))
			}
		}
	} else if blueGreen.PreviewService == "" {
		allErrs = append(allErrs, field.Required(bgPath.Child("previewService"), BlueGreenTrafficRoutingRequiresPreviewMessage))
	}
	if tr.ALB != nil {
		if tr.ALB.Ingress == "" && len(tr.ALB.Ingresses) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("alb", "ingress"), "an ingress or ingresses is required"))
		}
		if tr.ALB.ServicePort <= 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("alb", "servicePort"), tr.ALB.ServicePort, "servicePort must be greater than 0"))
		}
	}
	return allErrs
}

func InvalidWorkloadRef(rollout *v1alpha1.Rollout, err error) error {
	fldPath := field.NewPath("spec")
	return field.Invalid(fldPath.Child("workloadRef"), rollout.Spec.WorkloadRef, err.Error())
}

// requireCanaryStableServices returns true if the rollout requires canary.stableService and
// canary.canaryService to be defined
func requireCanaryStableServices(rollout *v1alpha1.Rollout) bool {
	canary := rollout.Spec.Strategy.Canary

	if canary.TrafficRouting == nil {
		return false
	}

	switch {
	case canary.TrafficRouting.ALB != nil && canary.PingPong == nil,
		canary.TrafficRouting.Istio != nil && canary.TrafficRouting.Istio.DestinationRule == nil && canary.PingPong == nil,
		canary.TrafficRouting.SMI != nil,
		canary.TrafficRouting.Apisix != nil,
		canary.TrafficRouting.Ambassador != nil,
		canary.TrafficRouting.Nginx != nil,
		canary.TrafficRouting.AppMesh != nil,
		canary.TrafficRouting.Traefik != nil:
		return true
	default:
		return false
	}
}

func ValidateRolloutStrategyCanary(rollout *v1alpha1.Rollout, fldPath *field.Path) field.ErrorList {
	canary := rollout.Spec.Strategy.Canary
	allErrs := field.ErrorList{}
	allErrs = append(allErrs, invalidMaxSurgeMaxUnavailable(rollout, fldPath.Child("maxSurge"))...)
	if canary.CanaryService != "" && canary.StableService != "" && canary.CanaryService == canary.StableService {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("stableService"), canary.StableService, DuplicatedServicesCanaryMessage))
	}
	if canary.PingPong != nil {
		if canary.TrafficRouting != nil && canary.TrafficRouting.ALB == nil && canary.TrafficRouting.Istio == nil && len(canary.TrafficRouting.Plugins) == 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("trafficRouting").Child("alb"), canary.TrafficRouting.ALB, PingPongWithRouterOnlyMessage))
		}
		if canary.PingPong.PingService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("pingPong").Child("pingService"), canary.PingPong.PingService, InvalidPingPongProvidedMessage))
		}
		if canary.PingPong.PongService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("pingPong").Child("pongService"), canary.PingPong.PongService, InvalidPingPongProvidedMessage))
		}
		if canary.PingPong.PingService == canary.PingPong.PongService {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("pingPong").Child("pingService"), canary.PingPong.PingService, DuplicatedPingPongServicesMessage))
		}
		if canary.TrafficRouting != nil && canary.TrafficRouting.ALB != nil && canary.TrafficRouting.ALB.RootService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("trafficRouting").Child("alb").Child("rootService"), canary.TrafficRouting.ALB.RootService, MissedAlbRootServiceMessage))
		}
	}
	if requireCanaryStableServices(rollout) {
		if canary.StableService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("stableService"), canary.StableService, InvalidTrafficRoutingMessage))
		}
		if canary.CanaryService == "" {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("canaryService"), canary.CanaryService, InvalidTrafficRoutingMessage))
		}
	}

	if canary.TrafficRouting == nil {
		if canary.ScaleDownDelaySeconds != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("scaleDownDelaySeconds"), *canary.ScaleDownDelaySeconds, InvalidCanaryScaleDownDelay))
		}
		if canary.DynamicStableScale {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("dynamicStableScale"), canary.DynamicStableScale, InvalidCanaryDynamicStableScale))
		}
	} else {
		if canary.ScaleDownDelaySeconds != nil && canary.DynamicStableScale {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("dynamicStableScale"), canary.DynamicStableScale, InvalidCanaryDynamicStableScaleWithScaleDownDelay))
		}
		// only the nginx and plugin have this support for now
		if canary.TrafficRouting.MaxTrafficWeight != nil {
			if canary.TrafficRouting.Nginx == nil && len(canary.TrafficRouting.Plugins) == 0 {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("trafficRouting").Child("maxTrafficWeight"), canary.TrafficRouting.MaxTrafficWeight, InvalidCanaryMaxWeightOnlySupportInNginxAndPlugins))
			}
			// The total weight divides the replica counts derived from the
			// traffic weights, so it cannot be zero or negative.
			if *canary.TrafficRouting.MaxTrafficWeight < 1 {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("trafficRouting").Child("maxTrafficWeight"), *canary.TrafficRouting.MaxTrafficWeight, InvalidMaxTrafficWeightMessage))
			}
		}
	}

	for i, step := range canary.Steps {
		stepFldPath := fldPath.Child("steps").Index(i)
		allErrs = append(allErrs, hasMultipleStepsType(step, stepFldPath)...)
		if step.Experiment == nil && step.Pause == nil && step.SetWeight == nil && step.Analysis == nil && step.SetCanaryScale == nil &&
			step.SetHeaderRoute == nil && step.SetMirrorRoute == nil && step.Plugin == nil {
			errVal := fmt.Sprintf("step.Experiment: %t step.Pause: %t step.SetWeight: %t step.Analysis: %t step.SetCanaryScale: %t step.SetHeaderRoute: %t step.SetMirrorRoute: %t step.Plugin: %t",
				step.Experiment == nil, step.Pause == nil, step.SetWeight == nil, step.Analysis == nil, step.SetCanaryScale == nil, step.SetHeaderRoute == nil, step.SetMirrorRoute == nil, step.Plugin == nil)
			allErrs = append(allErrs, field.Invalid(stepFldPath, errVal, InvalidStepMessage))
		}

		maxTrafficWeight := weightutil.MaxTrafficWeight(rollout)

		if step.SetWeight != nil && (*step.SetWeight < 0 || *step.SetWeight > maxTrafficWeight) {
			allErrs = append(allErrs, field.Invalid(stepFldPath.Child("setWeight"), *canary.Steps[i].SetWeight, fmt.Sprintf(InvalidSetWeightMessage, maxTrafficWeight)))
		}
		if step.Pause != nil && step.Pause.DurationSeconds() < 0 {
			allErrs = append(allErrs, field.Invalid(stepFldPath.Child("pause").Child("duration"), step.Pause.DurationSeconds(), InvalidDurationMessage))
		}
		if step.SetCanaryScale != nil && canary.TrafficRouting == nil {
			allErrs = append(allErrs, field.Required(fldPath.Child("trafficRouting"), InvalidSetCanaryScaleTrafficPolicy))
		}

		if step.SetHeaderRoute != nil {
			trafficRouting := rollout.Spec.Strategy.Canary.TrafficRouting
			if trafficRouting == nil || (trafficRouting.Istio == nil && trafficRouting.ALB == nil && trafficRouting.Apisix == nil && len(trafficRouting.Plugins) == 0) {
				allErrs = append(allErrs, field.Invalid(stepFldPath.Child("setHeaderRoute"), step.SetHeaderRoute, InvalidSetHeaderRouteTrafficPolicy))
			} else if step.SetHeaderRoute.Match != nil && len(step.SetHeaderRoute.Match) > 0 {
				for j, match := range step.SetHeaderRoute.Match {
					if trafficRouting.ALB != nil {
						matchFld := stepFldPath.Child("setHeaderRoute").Child("match").Index(j)
						allErrs = append(allErrs, hasALBInvalidValues(match.HeaderValue, matchFld)...)
					} else {
						matchFld := stepFldPath.Child("setHeaderRoute").Child("match").Index(j)
						allErrs = append(allErrs, hasMultipleMatchValues(match.HeaderValue, matchFld)...)
					}
				}
			}
		}

		if step.SetMirrorRoute != nil {
			trafficRouting := rollout.Spec.Strategy.Canary.TrafficRouting
			if trafficRouting == nil || (trafficRouting.Istio == nil && len(trafficRouting.Plugins) == 0) {
				allErrs = append(allErrs, field.Invalid(stepFldPath.Child("setMirrorRoute"), step.SetMirrorRoute, InvalidSetMirrorRouteTrafficPolicy))
			}
			if step.SetMirrorRoute.Match != nil && len(step.SetMirrorRoute.Match) > 0 {
				for j, match := range step.SetMirrorRoute.Match {
					matchFld := stepFldPath.Child("setMirrorRoute").Child("match").Index(j)
					if match.Method != nil {
						allErrs = append(allErrs, hasMultipleMatchValues(match.Method, matchFld)...)
					}
					if match.Path != nil {
						allErrs = append(allErrs, hasMultipleMatchValues(match.Path, matchFld)...)
					}
					if match.Method != nil {
						allErrs = append(allErrs, hasMultipleMatchValues(match.Method, matchFld)...)
					}
				}
			}
		}

		if rollout.Spec.Strategy.Canary.TrafficRouting != nil {
			if step.SetHeaderRoute != nil || step.SetMirrorRoute != nil {
				if rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes == nil {
					message := fmt.Sprintf(MissingFieldMessage, "spec.strategy.canary.trafficRouting.managedRoutes")
					allErrs = append(allErrs, field.Required(fldPath.Child("trafficRouting", "managedRoutes"), message))
				}
			}
		}
		if rollout.Spec.Strategy.Canary.TrafficRouting != nil && rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes != nil {
			if step.SetHeaderRoute != nil {
				allErrs = append(allErrs, ValidateStepRouteFoundInManagedRoute(stepFldPath.Child("setHeaderRoute"), step.SetHeaderRoute.Name, rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes)...)
			}
			if step.SetMirrorRoute != nil {
				allErrs = append(allErrs, ValidateStepRouteFoundInManagedRoute(stepFldPath.Child("setMirrorRoute"), step.SetMirrorRoute.Name, rollout.Spec.Strategy.Canary.TrafficRouting.ManagedRoutes)...)
			}
		}

		analysisRunArgs := make([]v1alpha1.AnalysisRunArgument, 0)
		if step.Experiment != nil {
			for tmplIndex, template := range step.Experiment.Templates {
				if template.Weight != nil {
					if canary.TrafficRouting == nil {
						allErrs = append(allErrs, field.Invalid(stepFldPath.Child("experiment").Child("templates").Index(tmplIndex).Child("weight"), *canary.Steps[i].Experiment.Templates[tmplIndex].Weight, InvalidCanaryExperimentTemplateWeightWithoutTrafficRouting))
					} else if canary.TrafficRouting.ALB == nil && canary.TrafficRouting.SMI == nil && canary.TrafficRouting.Istio == nil && len(canary.TrafficRouting.Plugins) == 0 {
						allErrs = append(allErrs, field.Invalid(stepFldPath.Child("experiment").Child("templates").Index(tmplIndex).Child("weight"), *canary.Steps[i].Experiment.Templates[tmplIndex].Weight, "Experiment template weight is only available for TrafficRouting with SMI, ALB, Istio and Plugins at this time"))
					}
				}
			}
			for _, analysis := range step.Experiment.Analyses {
				for _, arg := range analysis.Args {
					analysisRunArgs = append(analysisRunArgs, arg)
				}
			}
		}
		if step.Analysis != nil {
			for _, arg := range step.Analysis.Args {
				analysisRunArgs = append(analysisRunArgs, arg)
			}
		}

		for _, arg := range analysisRunArgs {
			if arg.ValueFrom != nil {
				if arg.ValueFrom.FieldRef != nil && strings.HasPrefix(arg.ValueFrom.FieldRef.FieldPath, "metadata") {
					_, err := fieldpath.ExtractFieldPathAsString(rollout, arg.ValueFrom.FieldRef.FieldPath)
					if err != nil {
						allErrs = append(allErrs, field.Invalid(stepFldPath.Child("analyses"), analysisRunArgs, InvalidAnalysisArgsMessage))
					}
				}
			}
		}

	}
	allErrs = append(allErrs, ValidateRolloutStrategyAntiAffinity(canary.AntiAffinity, fldPath.Child("antiAffinity"))...)
	return allErrs
}

func ValidateStepRouteFoundInManagedRoute(stepFldPath *field.Path, stepRoutName string, roManagedRoutes []v1alpha1.MangedRoutes) field.ErrorList {
	allErrs := field.ErrorList{}
	found := false
	for _, managedRoute := range roManagedRoutes {
		if stepRoutName == managedRoute.Name {
			found = true
		}
	}
	if !found {
		allErrs = append(allErrs, field.Invalid(stepFldPath, stepRoutName, InvalideStepRouteNameNotFoundInManagedRoutes))
	}
	return allErrs
}

func ValidateRolloutStrategyAntiAffinity(antiAffinity *v1alpha1.AntiAffinity, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if antiAffinity != nil {
		preferred, required := antiAffinity.PreferredDuringSchedulingIgnoredDuringExecution, antiAffinity.RequiredDuringSchedulingIgnoredDuringExecution
		if (preferred == nil && required == nil) || (preferred != nil && required != nil) {
			errVal := fmt.Sprintf("antiAffinity.PreferredDuringSchedulingIgnoredDuringExecution: %t antiAffinity.RequiredDuringSchedulingIgnoredDuringExecution: %t", antiAffinity.PreferredDuringSchedulingIgnoredDuringExecution != nil, antiAffinity.RequiredDuringSchedulingIgnoredDuringExecution != nil)
			allErrs = append(allErrs, field.Invalid(fldPath, errVal, InvalidAntiAffinityStrategyMessage))
		}
		if preferred != nil && (preferred.Weight < 1 || preferred.Weight > 100) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("weight"), preferred.Weight, InvalidAntiAffinityWeightMessage))
		}
	}
	return allErrs
}

func invalidMaxSurgeMaxUnavailable(rollout *v1alpha1.Rollout, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	maxSurge := defaults.GetMaxSurgeOrDefault(rollout)
	maxUnavailable := defaults.GetMaxUnavailableOrDefault(rollout)
	maxSurgeValue := getIntOrPercentValue(*maxSurge)
	maxUnavailableValue := getIntOrPercentValue(*maxUnavailable)
	if maxSurgeValue == 0 && maxUnavailableValue == 0 {
		allErrs = append(allErrs, field.Invalid(fldPath, *rollout.Spec.Strategy.Canary.MaxSurge, InvalidMaxSurgeMaxUnavailable))
	}
	return allErrs
}

func getPercentValue(intOrStringValue intstr.IntOrString) (int, bool) {
	if intOrStringValue.Type != intstr.String {
		return 0, false
	}
	if len(validationutil.IsValidPercent(intOrStringValue.StrVal)) != 0 {
		return 0, false
	}
	value, _ := strconv.Atoi(intOrStringValue.StrVal[:len(intOrStringValue.StrVal)-1])
	return value, true
}

func getIntOrPercentValue(intOrStringValue intstr.IntOrString) int {
	value, isPercent := getPercentValue(intOrStringValue)
	if isPercent {
		return value
	}
	return intOrStringValue.IntValue()
}

func hasMultipleStepsType(s v1alpha1.CanaryStep, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	oneOf := make([]bool, 0, 3)
	oneOf = append(oneOf, s.SetWeight != nil)
	oneOf = append(oneOf, s.Pause != nil)
	oneOf = append(oneOf, s.Experiment != nil)
	oneOf = append(oneOf, s.Analysis != nil)
	hasMultipleStepTypes := false
	for i := range oneOf {
		if oneOf[i] {
			if hasMultipleStepTypes {
				errVal := fmt.Sprintf("step.Experiment: %t step.Pause: %t step.SetWeight: %t step.Analysis: %t", s.Experiment != nil, s.Pause != nil, s.SetWeight != nil, s.Analysis != nil)
				allErrs = append(allErrs, field.Invalid(fldPath, errVal, InvalidStepMessage))
				break
			}
			hasMultipleStepTypes = true
		}
	}
	return allErrs
}

func hasALBInvalidValues(match *v1alpha1.StringMatch, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if match == nil {
		e := field.Invalid(fldPath, match, InvalidStringMatchMissedValuePolicy)
		allErrs = append(allErrs, e)
		return allErrs
	}
	if match.Exact == "" || match.Regex != "" || match.Prefix != "" {
		return append(allErrs, field.Invalid(fldPath, match, InvalidSetHeaderRouteALBValuePolicy))
	}
	return allErrs
}

func hasMultipleMatchValues(match *v1alpha1.StringMatch, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if match == nil {
		e := field.Invalid(fldPath, match, InvalidStringMatchMissedValuePolicy)
		allErrs = append(allErrs, e)
		return allErrs
	}

	var oneOf []bool
	oneOf = append(oneOf, match.Exact != "")
	oneOf = append(oneOf, match.Regex != "")
	oneOf = append(oneOf, match.Prefix != "")
	hasValue := false
	for i := range oneOf {
		if oneOf[i] {
			if hasValue {
				e := field.Invalid(fldPath, match, InvalidStringMatchMultipleValuePolicy)
				allErrs = append(allErrs, e)
				break
			}
			hasValue = true
		}
	}
	if !hasValue {
		e := field.Invalid(fldPath, match, InvalidStringMatchMissedValuePolicy)
		allErrs = append(allErrs, e)
	}
	return allErrs
}
