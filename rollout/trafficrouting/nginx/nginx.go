package nginx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/sirupsen/logrus"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	types "k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
)

// Type holds this controller type
const Type = "Nginx"

// managedHeaderRouteAnnotation marks a canary Ingress whose canary-by-header* annotations are managed by
// setHeaderRoute and records the name of the active route. Static canary-by-header* annotations are rejected
// by validation when setHeaderRoute is used, so while the marker is present all such annotations are ours.
const managedHeaderRouteAnnotation = "rollouts.argoproj.io/managed-nginx-header-route"

// ReconcilerConfig describes static configuration data for the nginx reconciler
type ReconcilerConfig struct {
	Rollout        *v1alpha1.Rollout
	Client         kubernetes.Interface
	Recorder       record.EventRecorder
	ControllerKind schema.GroupVersionKind
	IngressWrapper IngressWrapper
}

type IngressWrapper interface {
	Get(ctx context.Context, namespace, name string, opts metav1.GetOptions) (*ingressutil.Ingress, error)
	GetCached(namespace, name string) (*ingressutil.Ingress, error)
	Patch(ctx context.Context, namespace, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions, subresources ...string) (*ingressutil.Ingress, error)
	Create(ctx context.Context, namespace string, ingress *ingressutil.Ingress, opts metav1.CreateOptions) (*ingressutil.Ingress, error)
}

// Reconciler holds required fields to reconcile Nginx resources
type Reconciler struct {
	cfg ReconcilerConfig
	log *logrus.Entry
}

// NewReconciler returns a reconciler struct that brings the canary Ingress into the desired state
func NewReconciler(cfg ReconcilerConfig) *Reconciler {
	return &Reconciler{
		cfg: cfg,
		log: logutil.WithRollout(cfg.Rollout),
	}
}

// Type indicates this reconciler is an Nginx reconciler
func (r *Reconciler) Type() string {
	return Type
}

func (r *Reconciler) buildCanaryIngress(stableIngress *networkingv1.Ingress, name string, desiredWeight int32) (*ingressutil.Ingress, error) {
	stableIngressName := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngress
	stableServiceName := r.cfg.Rollout.Spec.Strategy.Canary.StableService
	canaryServiceName := r.cfg.Rollout.Spec.Strategy.Canary.CanaryService
	annotationPrefix := defaults.GetCanaryIngressAnnotationPrefixOrDefault(r.cfg.Rollout)

	desiredCanaryIngress := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Annotations: map[string]string{},
		},
		Spec: networkingv1.IngressSpec{
			Rules: make([]networkingv1.IngressRule, 0), // We have no way of knowing yet how many rules there will be
		},
	}

	// Preserve TLS from stable ingress
	if stableIngress.Spec.TLS != nil {
		desiredCanaryIngress.Spec.TLS = make([]networkingv1.IngressTLS, len(stableIngress.Spec.TLS))
		for it := 0; it < len(stableIngress.Spec.TLS); it++ {
			stableIngress.Spec.TLS[it].DeepCopyInto(&desiredCanaryIngress.Spec.TLS[it])
		}
	}

	// Preserve ingressClassName from stable ingress
	if stableIngress.Spec.IngressClassName != nil {
		desiredCanaryIngress.Spec.IngressClassName = stableIngress.Spec.IngressClassName
	}

	// Must preserve ingress.class on canary ingress, no other annotations matter
	// See: https://kubernetes.github.io/ingress-nginx/user-guide/nginx-configuration/annotations/#canary
	if val, ok := stableIngress.Annotations["kubernetes.io/ingress.class"]; ok {
		desiredCanaryIngress.Annotations["kubernetes.io/ingress.class"] = val
	}

	// Ensure canaryIngress is owned by this Rollout for cleanup
	desiredCanaryIngress.SetOwnerReferences([]metav1.OwnerReference{*metav1.NewControllerRef(r.cfg.Rollout, r.cfg.ControllerKind)})

	// Copy only the rules which reference the stableService from the stableIngress to the canaryIngress
	// and change service backend to canaryService. Rules **not** referencing the stableIngress will be ignored.
	for ir := 0; ir < len(stableIngress.Spec.Rules); ir++ {
		var hasStableServiceBackendRule bool
		ingressRule := stableIngress.Spec.Rules[ir].DeepCopy()

		// Update all backends pointing to the stableService to point to the canaryService now
		for ip := 0; ip < len(ingressRule.HTTP.Paths); ip++ {
			if ingressRule.HTTP.Paths[ip].Backend.Service.Name == stableServiceName {
				hasStableServiceBackendRule = true
				ingressRule.HTTP.Paths[ip].Backend.Service.Name = canaryServiceName
			}
		}

		// If this rule was using the specified stableService backend, append it to the canary Ingress spec
		if hasStableServiceBackendRule {
			desiredCanaryIngress.Spec.Rules = append(desiredCanaryIngress.Spec.Rules, *ingressRule)
		}
	}

	if len(desiredCanaryIngress.Spec.Rules) == 0 {
		return nil, fmt.Errorf("ingress `%s` has no rules using service %s backend", stableIngressName, stableServiceName)
	}

	// Process additional annotations, would commonly be things like `canary-by-header` or `load-balance`
	for k, v := range r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations {
		if !strings.HasPrefix(k, annotationPrefix) {
			k = fmt.Sprintf("%s/%s", annotationPrefix, k)
		}
		desiredCanaryIngress.Annotations[k] = v
	}

	// Process additional full annotations, overwriting any colliding values from the above
	for k, v := range r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations {
		desiredCanaryIngress.Annotations[k] = v
	}

	// Always set `canary` and `canary-weight` - `canary-by-header` and `canary-by-cookie`, if set,  will always take precedence
	desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary", annotationPrefix)] = "true"
	desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary-weight", annotationPrefix)] = fmt.Sprintf("%d", desiredWeight)

	if r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight != nil {
		weightTotal := *r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight
		desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary-weight-total", annotationPrefix)] = fmt.Sprintf("%d", weightTotal)
	}
	return ingressutil.NewIngress(desiredCanaryIngress), nil
}

func (r *Reconciler) buildLegacyCanaryIngress(stableIngress *extensionsv1beta1.Ingress, name string, desiredWeight int32) (*ingressutil.Ingress, error) {
	stableIngressName := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngress
	stableServiceName := r.cfg.Rollout.Spec.Strategy.Canary.StableService
	canaryServiceName := r.cfg.Rollout.Spec.Strategy.Canary.CanaryService
	annotationPrefix := defaults.GetCanaryIngressAnnotationPrefixOrDefault(r.cfg.Rollout)

	desiredCanaryIngress := &extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Annotations: map[string]string{},
		},
		Spec: extensionsv1beta1.IngressSpec{
			Rules: make([]extensionsv1beta1.IngressRule, 0), // We have no way of knowing yet how many rules there will be
		},
	}

	// Preserve TLS from stable ingress
	if stableIngress.Spec.TLS != nil {
		desiredCanaryIngress.Spec.TLS = make([]extensionsv1beta1.IngressTLS, len(stableIngress.Spec.TLS))
		for it := 0; it < len(stableIngress.Spec.TLS); it++ {
			stableIngress.Spec.TLS[it].DeepCopyInto(&desiredCanaryIngress.Spec.TLS[it])
		}
	}

	// Preserve ingressClassName from stable ingress
	if stableIngress.Spec.IngressClassName != nil {
		desiredCanaryIngress.Spec.IngressClassName = stableIngress.Spec.IngressClassName
	}

	// Must preserve ingress.class on canary ingress, no other annotations matter
	// See: https://kubernetes.github.io/ingress-nginx/user-guide/nginx-configuration/annotations/#canary
	if val, ok := stableIngress.Annotations["kubernetes.io/ingress.class"]; ok {
		desiredCanaryIngress.Annotations["kubernetes.io/ingress.class"] = val
	}

	// Ensure canaryIngress is owned by this Rollout for cleanup
	desiredCanaryIngress.SetOwnerReferences([]metav1.OwnerReference{*metav1.NewControllerRef(r.cfg.Rollout, r.cfg.ControllerKind)})

	// Copy only the rules which reference the stableService from the stableIngress to the canaryIngress
	// and change service backend to canaryService. Rules **not** referencing the stableIngress will be ignored.
	for ir := 0; ir < len(stableIngress.Spec.Rules); ir++ {
		var hasStableServiceBackendRule bool
		ingressRule := stableIngress.Spec.Rules[ir].DeepCopy()

		// Update all backends pointing to the stableService to point to the canaryService now
		for ip := 0; ip < len(ingressRule.HTTP.Paths); ip++ {
			if ingressRule.HTTP.Paths[ip].Backend.ServiceName == stableServiceName {
				hasStableServiceBackendRule = true
				ingressRule.HTTP.Paths[ip].Backend.ServiceName = canaryServiceName
			}
		}

		// If this rule was using the specified stableService backend, append it to the canary Ingress spec
		if hasStableServiceBackendRule {
			desiredCanaryIngress.Spec.Rules = append(desiredCanaryIngress.Spec.Rules, *ingressRule)
		}
	}

	if len(desiredCanaryIngress.Spec.Rules) == 0 {
		return nil, fmt.Errorf("ingress `%s` has no rules using service %s backend", stableIngressName, stableServiceName)
	}

	// Process additional annotations, would commonly be things like `canary-by-header` or `load-balance`
	for k, v := range r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.AdditionalIngressAnnotations {
		if !strings.HasPrefix(k, annotationPrefix) {
			k = fmt.Sprintf("%s/%s", annotationPrefix, k)
		}
		desiredCanaryIngress.Annotations[k] = v
	}

	// Process additional full annotations, overwriting any colliding values from the above
	for k, v := range r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.CanaryIngressAnnotations {
		desiredCanaryIngress.Annotations[k] = v
	}

	// Always set `canary` and `canary-weight` - `canary-by-header` and `canary-by-cookie`, if set,  will always take precedence
	desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary", annotationPrefix)] = "true"
	desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary-weight", annotationPrefix)] = fmt.Sprintf("%d", desiredWeight)

	if r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight != nil {
		weightTotal := *r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.MaxTrafficWeight
		desiredCanaryIngress.Annotations[fmt.Sprintf("%s/canary-weight-total", annotationPrefix)] = fmt.Sprintf("%d", weightTotal)
	}
	return ingressutil.NewLegacyIngress(desiredCanaryIngress), nil
}

// canaryIngress returns the desired state of the canary ingress
func (r *Reconciler) canaryIngress(stableIngress *ingressutil.Ingress, name string, desiredWeight int32) (*ingressutil.Ingress, error) {
	switch stableIngress.Mode() {
	case ingressutil.IngressModeNetworking:
		networkingIngress, err := stableIngress.GetNetworkingIngress()
		if err != nil {
			return nil, err
		}
		return r.buildCanaryIngress(networkingIngress, name, desiredWeight)
	case ingressutil.IngressModeExtensions:
		extensionsIngress, err := stableIngress.GetExtensionsIngress()
		if err != nil {
			return nil, err
		}
		return r.buildLegacyCanaryIngress(extensionsIngress, name, desiredWeight)
	default:
		return nil, errors.New("undefined ingress mode")
	}
}

// SetWeight modifies Nginx Ingress resources to reach desired state
func (r *Reconciler) SetWeight(desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) error {
	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngresses; ingresses != nil {
		return r.SetWeightPerIngress(desiredWeight, ingresses)
	} else {
		return r.SetWeightPerIngress(desiredWeight, []string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngress})
	}
}

// SetWeightMultiIngress modifies each Nginx Ingress resource to reach desired state in the scenario of a rollout
// having multiple Ngnix Ingress resources.
func (r *Reconciler) SetWeightPerIngress(desiredWeight int32, ingresses []string) error {
	for _, ingress := range ingresses {
		ctx := context.TODO()
		stableIngressName := ingress
		canaryIngressName := ingressutil.GetCanaryIngressName(r.cfg.Rollout.GetName(), stableIngressName)

		// Check if stable ingress exists (from lister, which has a cache), error if it does not
		stableIngress, err := r.cfg.IngressWrapper.GetCached(r.cfg.Rollout.Namespace, stableIngressName)
		if err != nil {
			r.log.WithField(logutil.IngressKey, stableIngressName).WithField("err", err.Error()).Error("error retrieving stableIngress")
			return fmt.Errorf("error retrieving stableIngress `%s` from cache: %v", stableIngressName, err)
		}
		// Check if canary ingress exists (from lister which has a cache), determines whether we later call Create() or Update()
		canaryIngress, err := r.cfg.IngressWrapper.GetCached(r.cfg.Rollout.Namespace, canaryIngressName)

		canaryIngressExists := true
		if err != nil {
			if !k8serrors.IsNotFound(err) {
				// An error other than "not found" occurred
				r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("err", err.Error()).Error("error retrieving canary ingress")
				return fmt.Errorf("error retrieving canary ingress `%s` from cache: %v", canaryIngressName, err)
			}
			r.log.WithField(logutil.IngressKey, canaryIngressName).Infof("canary ingress not found")
			canaryIngressExists = false
		}

		// Construct the desired canary Ingress resource
		desiredCanaryIngress, err := r.canaryIngress(stableIngress, canaryIngressName, desiredWeight)
		if err != nil {
			r.log.WithField(logutil.IngressKey, canaryIngressName).Error(err.Error())
			return err
		}

		if !canaryIngressExists {
			r.cfg.Recorder.Eventf(r.cfg.Rollout, record.EventOptions{EventReason: "CreatingCanaryIngress"}, "Creating canary ingress `%s` with weight `%d`", canaryIngressName, desiredWeight)
			_, err = r.cfg.IngressWrapper.Create(ctx, r.cfg.Rollout.Namespace, desiredCanaryIngress, metav1.CreateOptions{})
			if err == nil {
				continue
			}
			if !k8serrors.IsAlreadyExists(err) {
				r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("err", err.Error()).Error("error creating canary ingress")
				return fmt.Errorf("error creating canary ingress `%s`: %v", canaryIngressName, err)
			}
			// Canary ingress was created by a different reconcile call before this one could complete (race)
			// This means we just read it from the API now (instead of cache) and continue with the normal
			// flow we take when the canary already existed.
			canaryIngress, err = r.cfg.IngressWrapper.Get(ctx, r.cfg.Rollout.Namespace, canaryIngressName, metav1.GetOptions{})
			if err != nil {
				r.log.WithField(logutil.IngressKey, canaryIngressName).Error(err.Error())
				return fmt.Errorf("error retrieving canary ingress `%s` from api: %v", canaryIngressName, err)
			}
		}

		// Canary Ingress already exists, apply a patch if needed

		// Only modify canaryIngress if it is controlled by this Rollout
		if !metav1.IsControlledBy(canaryIngress.GetObjectMeta(), r.cfg.Rollout) {
			r.log.WithField(logutil.IngressKey, canaryIngressName).Error("canary ingress controlled by different object")
			return fmt.Errorf("canary ingress `%s` controlled by different object", canaryIngressName)
		}

		// Make patches
		desiredCanaryIngress.SetAnnotations(getDesiredAnnotations(canaryIngress, desiredCanaryIngress))
		patch, modified, err := ingressutil.BuildIngressPatch(canaryIngress.Mode(), canaryIngress,
			desiredCanaryIngress, ingressutil.WithAnnotations(), ingressutil.WithLabels(), ingressutil.WithSpec())

		if err != nil {
			r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("err", err.Error()).Error("error constructing canary ingress patch")
			return fmt.Errorf("error constructing canary ingress patch for `%s`: %v", canaryIngressName, err)
		}
		if !modified {
			r.log.WithField(logutil.IngressKey, canaryIngressName).Info("No changes to canary ingress - skipping patch")
			continue
		}

		r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("patch", string(patch)).Debug("applying canary Ingress patch")
		r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("desiredWeight", desiredWeight).Info("updating canary Ingress")
		r.cfg.Recorder.Eventf(r.cfg.Rollout, record.EventOptions{EventReason: "PatchingCanaryIngress"}, "Updating Ingress `%s` to desiredWeight '%d'", canaryIngressName, desiredWeight)

		_, err = r.cfg.IngressWrapper.Patch(ctx, r.cfg.Rollout.Namespace, canaryIngressName, types.MergePatchType, patch, metav1.PatchOptions{})
		if err != nil {
			r.log.WithField(logutil.IngressKey, canaryIngressName).WithField("err", err.Error()).Error("error patching canary ingress")
			return fmt.Errorf("error patching canary ingress `%s`: %v", canaryIngressName, err)
		}
	}

	return nil
}

// SetHeaderRoute sets, updates, or removes a header-based routing rule on the managed canary Ingress(es).
// Because NGINX Ingress allows only a single canary Ingress per stable Ingress, at most one header route
// is active at a time; setting a new route replaces the previously active one.
func (r *Reconciler) SetHeaderRoute(headerRouting *v1alpha1.SetHeaderRoute) error {
	if headerRouting == nil || !ingressutil.NginxManagesHeaderRoutes(r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting) {
		return nil
	}
	headerAnnotations, err := buildHeaderRouteAnnotations(defaults.GetCanaryIngressAnnotationPrefixOrDefault(r.cfg.Rollout), headerRouting)
	if err != nil {
		return err
	}
	for _, stableIngressName := range r.stableIngressNames() {
		if err := r.reconcileHeaderRoute(stableIngressName, headerRouting.Name, headerAnnotations, false); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) stableIngressNames() []string {
	if ingresses := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngresses; ingresses != nil {
		return ingresses
	}
	return []string{r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx.StableIngress}
}

func buildHeaderRouteAnnotations(annotationPrefix string, headerRoute *v1alpha1.SetHeaderRoute) (map[string]string, error) {
	if len(headerRoute.Match) == 0 {
		return nil, nil
	}
	if len(headerRoute.Match) > 1 {
		return nil, fmt.Errorf("nginx traffic router supports at most one header match per setHeaderRoute step, got %d", len(headerRoute.Match))
	}
	match := headerRoute.Match[0]
	if err := ingressutil.ValidateNginxHeaderMatch(match); err != nil {
		return nil, fmt.Errorf("invalid setHeaderRoute match: %w", err)
	}
	annotations := map[string]string{annotationPrefix + "/canary-by-header": match.HeaderName}
	if match.HeaderValue.Exact != "" {
		annotations[annotationPrefix+"/canary-by-header-value"] = match.HeaderValue.Exact
	} else {
		annotations[annotationPrefix+"/canary-by-header-pattern"] = ingressutil.NginxHeaderMatchPattern(match.HeaderValue)
	}
	return annotations, nil
}

// reconcileHeaderRoute updates the managed header routing annotations on a single canary Ingress.
// SetHeaderRoute reads live state so consecutive steps never act on a stale informer snapshot.
// RemoveManagedRoutes runs on every reconcile of a fully promoted rollout, so in that steady state the
// informer cache is used as a cheap pre-check; during an active rollout or abort it reads live state so
// cleanup is not skipped because of cache lag.
func (r *Reconciler) reconcileHeaderRoute(stableIngressName, routeName string, headerAnnotations map[string]string, removeAll bool) error {
	ctx := context.TODO()
	rollout := r.cfg.Rollout
	canaryIngressName := ingressutil.GetCanaryIngressName(rollout.GetName(), stableIngressName)

	if removeAll && rolloututil.IsFullyPromoted(rollout) {
		cached, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, canaryIngressName)
		if k8serrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("error retrieving canary ingress `%s` from cache: %v", canaryIngressName, err)
		}
		if _, ok := cached.GetAnnotations()[managedHeaderRouteAnnotation]; !ok {
			return nil
		}
	}

	canaryIngress, err := r.getOrCreateCanaryIngressForHeaderRoute(ctx, stableIngressName, canaryIngressName, routeName, headerAnnotations)
	if err != nil || canaryIngress == nil {
		return err
	}
	if !metav1.IsControlledBy(canaryIngress.GetObjectMeta(), rollout) {
		return fmt.Errorf("canary ingress `%s` controlled by different object", canaryIngressName)
	}
	if r.shouldSkipHeaderRouteRemoval(canaryIngress, routeName, headerAnnotations, removeAll) {
		return nil
	}
	return r.patchCanaryIngressHeaderAnnotations(ctx, canaryIngress, routeName, headerAnnotations)
}

// getOrCreateCanaryIngressForHeaderRoute reads the live canary Ingress. If it does not exist yet and a route
// is being set, it is created with weight 0 and the route applied, and nil is returned (nothing left to patch).
func (r *Reconciler) getOrCreateCanaryIngressForHeaderRoute(ctx context.Context, stableIngressName, canaryIngressName, routeName string, headerAnnotations map[string]string) (*ingressutil.Ingress, error) {
	rollout := r.cfg.Rollout
	canaryIngress, err := r.cfg.IngressWrapper.Get(ctx, rollout.Namespace, canaryIngressName, metav1.GetOptions{})
	if err == nil {
		return canaryIngress, nil
	}
	if !k8serrors.IsNotFound(err) {
		return nil, fmt.Errorf("error retrieving canary ingress `%s` from api: %v", canaryIngressName, err)
	}
	if len(headerAnnotations) == 0 {
		return nil, nil
	}

	stableIngress, err := r.cfg.IngressWrapper.GetCached(rollout.Namespace, stableIngressName)
	if err != nil {
		return nil, fmt.Errorf("error retrieving stableIngress `%s` from cache: %v", stableIngressName, err)
	}
	desiredCanaryIngress, err := r.canaryIngress(stableIngress, canaryIngressName, 0)
	if err != nil {
		return nil, err
	}
	annotations := desiredCanaryIngress.GetAnnotations()
	r.applyManagedHeaderAnnotations(annotations, canaryIngressName, routeName, headerAnnotations)
	desiredCanaryIngress.SetAnnotations(annotations)

	r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "CreatingCanaryIngress"}, "Creating canary ingress `%s` with header route `%s`", canaryIngressName, routeName)
	_, err = r.cfg.IngressWrapper.Create(ctx, rollout.Namespace, desiredCanaryIngress, metav1.CreateOptions{})
	if err == nil {
		return nil, nil
	}
	if !k8serrors.IsAlreadyExists(err) {
		return nil, fmt.Errorf("error creating canary ingress `%s`: %v", canaryIngressName, err)
	}
	canaryIngress, err = r.cfg.IngressWrapper.Get(ctx, rollout.Namespace, canaryIngressName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("error retrieving canary ingress `%s` from api: %v", canaryIngressName, err)
	}
	return canaryIngress, nil
}

// shouldSkipHeaderRouteRemoval skips removal when no managed route is marked on the Ingress (leaving
// user-configured static annotations untouched), or when a named unset targets a different active route.
func (r *Reconciler) shouldSkipHeaderRouteRemoval(canaryIngress *ingressutil.Ingress, routeName string, headerAnnotations map[string]string, removeAll bool) bool {
	if len(headerAnnotations) > 0 {
		return false
	}
	activeRoute, ok := canaryIngress.GetAnnotations()[managedHeaderRouteAnnotation]
	if !ok {
		return true
	}
	if removeAll || routeName == "" || activeRoute == "" || activeRoute == routeName {
		return false
	}
	r.log.WithField(logutil.IngressKey, canaryIngress.GetName()).Infof("skipping removal of header route `%s`: active managed header route is `%s`", routeName, activeRoute)
	return true
}

// applyManagedHeaderAnnotations replaces the canary-by-header* annotation group as a single unit: all
// existing header annotations (under any prefix, so an annotationPrefix change does not leak old keys) are
// removed, then the new route, if any, is written together with the marker.
func (r *Reconciler) applyManagedHeaderAnnotations(annotations map[string]string, canaryIngressName, routeName string, headerAnnotations map[string]string) {
	if prevRoute, ok := annotations[managedHeaderRouteAnnotation]; ok && len(headerAnnotations) > 0 && prevRoute != routeName {
		r.cfg.Recorder.Warnf(r.cfg.Rollout, record.EventOptions{EventReason: "ReplacingHeaderRoute"}, "Replacing active header route '%s' with '%s' on Ingress '%s' (NGINX Ingress supports a single active header route)", prevRoute, routeName, canaryIngressName)
	}
	maps.DeleteFunc(annotations, func(k, _ string) bool {
		return k == managedHeaderRouteAnnotation || ingressutil.IsNginxCanaryHeaderAnnotation(k)
	})
	maps.Copy(annotations, r.staticHeaderAnnotations())
	if len(headerAnnotations) == 0 {
		return
	}
	maps.Copy(annotations, headerAnnotations)
	annotations[managedHeaderRouteAnnotation] = routeName
}

// staticHeaderAnnotations returns the canary-by-header* annotations configured in the Rollout spec, keyed the
// same way the canary Ingress builder keys them. Validation only allows these when another router handles
// setHeaderRoute, in which case cleanup of a previously installed NGINX route must keep them.
func (r *Reconciler) staticHeaderAnnotations() map[string]string {
	nginx := r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx
	prefix := defaults.GetCanaryIngressAnnotationPrefixOrDefault(r.cfg.Rollout)
	static := map[string]string{}
	for k, v := range nginx.AdditionalIngressAnnotations {
		if !strings.HasPrefix(k, prefix) {
			k = fmt.Sprintf("%s/%s", prefix, k)
		}
		if ingressutil.IsNginxCanaryHeaderAnnotation(k) {
			static[k] = v
		}
	}
	for k, v := range nginx.CanaryIngressAnnotations {
		if ingressutil.IsNginxCanaryHeaderAnnotation(k) {
			static[k] = v
		}
	}
	return static
}

// patchCanaryIngressHeaderAnnotations applies the annotation changes with a merge patch. The patch includes
// metadata.uid, which is immutable, so it fails instead of mutating a canary Ingress that was deleted and
// recreated after it was read.
func (r *Reconciler) patchCanaryIngressHeaderAnnotations(ctx context.Context, canaryIngress *ingressutil.Ingress, routeName string, headerAnnotations map[string]string) error {
	rollout := r.cfg.Rollout
	canaryIngressName := canaryIngress.GetName()
	current := canaryIngress.GetAnnotations()
	desired := maps.Clone(current)
	if desired == nil {
		desired = map[string]string{}
	}
	r.applyManagedHeaderAnnotations(desired, canaryIngressName, routeName, headerAnnotations)

	changes := map[string]any{}
	for k := range current {
		if _, ok := desired[k]; !ok {
			changes[k] = nil
		}
	}
	for k, v := range desired {
		if cur, ok := current[k]; !ok || cur != v {
			changes[k] = v
		}
	}
	if len(changes) == 0 {
		return nil
	}
	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]any{"uid": canaryIngress.GetObjectMeta().GetUID(), "annotations": changes},
	})
	if err != nil {
		return fmt.Errorf("error constructing canary ingress patch for `%s`: %v", canaryIngressName, err)
	}

	if len(headerAnnotations) > 0 {
		r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "PatchingCanaryIngress"}, "Updating Ingress `%s` setting headerRoute '%s'", canaryIngressName, routeName)
	} else {
		r.cfg.Recorder.Eventf(rollout, record.EventOptions{EventReason: "PatchingCanaryIngress"}, "Updating Ingress `%s` removing managed header routes", canaryIngressName)
	}
	if _, err = r.cfg.IngressWrapper.Patch(ctx, rollout.Namespace, canaryIngressName, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("error patching canary ingress `%s`: %v", canaryIngressName, err)
	}
	return nil
}

func (r *Reconciler) VerifyWeight(desiredWeight int32, additionalDestinations ...v1alpha1.WeightDestination) (*bool, error) {
	return nil, nil
}

// UpdateHash informs a traffic routing reconciler about new canary/stable pod hashes
func (r *Reconciler) UpdateHash(canaryHash, stableHash string, additionalDestinations ...v1alpha1.WeightDestination) error {
	return nil
}

func (r *Reconciler) SetMirrorRoute(setMirrorRoute *v1alpha1.SetMirrorRoute) error {
	return nil
}

// RemoveManagedRoutes removes the header route managed by SetHeaderRoute from the canary Ingress(es).
// Cleanup is driven by the marker annotation on the canary Ingress, so routes are still removed even if
// managedRoutes was removed from the Rollout spec mid-rollout.
func (r *Reconciler) RemoveManagedRoutes() error {
	// Not gated on NginxManagesHeaderRoutes: a route installed before another header-capable router was added
	// must still be cleaned up. Ownership is determined by the marker on the live canary Ingress.
	if r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting == nil || r.cfg.Rollout.Spec.Strategy.Canary.TrafficRouting.Nginx == nil {
		return nil
	}
	for _, stableIngressName := range r.stableIngressNames() {
		if err := r.reconcileHeaderRoute(stableIngressName, "", nil, true); err != nil {
			return err
		}
	}
	return nil
}

func getDesiredAnnotations(current, desired *ingressutil.Ingress) map[string]string {
	// Merge existing annotations into the desired Ingress (giving precedence to the desired values)
	// This is necessary because the desired Ingress may not have all annotations previously added
	// by other controllers (e.g. Rancher)
	desiredAnnotations := desired.GetAnnotations()
	for k, v := range current.GetAnnotations() {
		if _, ok := desiredAnnotations[k]; !ok {
			desiredAnnotations[k] = v
		}
	}
	return desiredAnnotations
}
