package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	patchtypes "k8s.io/apimachinery/pkg/types"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/record"
	serviceutil "github.com/argoproj/argo-rollouts/utils/service"
)

// Controller-managed ping and pong services (spec.strategy.blueGreen.trafficRouting.pingPong: {})
//
// The controller creates <rollout>-ping and <rollout>-pong in the rollout's namespace, owned by the
// rollout (garbage collected with it). They copy activeService's ports and selector and are pinned to
// a ReplicaSet (rollouts-pod-template-hash) from the moment they are created, so they never select
// every pod of the rollout. They follow later changes to activeService's ports and selector, and are
// deleted when the rollout stops using them.

const (
	pingPongServiceConflictReason = "PingPongServiceConflict"
	pingPongServiceCreatedReason  = "PingPongServiceCreated"
	pingPongServiceDeletedReason  = "PingPongServiceDeleted"
)

// desiredPingPongSelector is activeService's selector with rollouts-pod-template-hash set to hash.
func desiredPingPongSelector(activeSvc *corev1.Service, hash string) map[string]string {
	sel := map[string]string{}
	for k, v := range activeSvc.Spec.Selector {
		if k != v1alpha1.DefaultRolloutUniqueLabelKey {
			sel[k] = v
		}
	}
	if hash != "" {
		sel[v1alpha1.DefaultRolloutUniqueLabelKey] = hash
	}
	return sel
}

// desiredPingPongPorts copies activeService's ports without node ports (the ping/pong services are
// ClusterIP services).
func desiredPingPongPorts(activeSvc *corev1.Service) []corev1.ServicePort {
	ports := make([]corev1.ServicePort, 0, len(activeSvc.Spec.Ports))
	for _, p := range activeSvc.Spec.Ports {
		p.NodePort = 0
		ports = append(ports, p)
	}
	return ports
}

// pingPongPinHash is the ReplicaSet a newly created ping or pong service selects: the one the active
// service selects (the live version), else the stable one, else the new one (first deployment).
func (c *rolloutContext) pingPongPinHash(activeSvc *corev1.Service) string {
	if h := serviceutil.GetRolloutSelectorLabel(activeSvc); h != "" {
		return h
	}
	if c.rollout.Status.StableRS != "" {
		return c.rollout.Status.StableRS
	}
	if c.newRS != nil {
		return c.newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	}
	return ""
}

func (c *rolloutContext) newManagedPingPongService(name string, role v1alpha1.PingPongType, activeSvc *corev1.Service, hash string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			Namespace:       c.rollout.Namespace,
			Labels:          map[string]string{serviceutil.BlueGreenPingPongServiceLabel: string(role)},
			Annotations:     map[string]string{v1alpha1.ManagedByRolloutsKey: c.rollout.Name},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(c.rollout, controllerKind)},
		},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Ports:    desiredPingPongPorts(activeSvc),
			Selector: desiredPingPongSelector(activeSvc, hash),
		},
	}
}

// reconcileBlueGreenPingPongServices creates, adopts and syncs the controller-managed ping and pong
// services, or deletes them when they are no longer used. It returns true if a service was created
// in this reconcile (the services lister does not have it yet).
func (c *rolloutContext) reconcileBlueGreenPingPongServices(activeSvc *corev1.Service) (bool, error) {
	ping, pong, managed := serviceutil.BlueGreenPingPongServiceNames(c.rollout)
	if !managed {
		return false, c.deleteUnusedPingPongServices(nil)
	}
	if activeSvc == nil {
		return false, nil
	}
	created := false
	for _, s := range []struct {
		name string
		role v1alpha1.PingPongType
	}{{ping, v1alpha1.PPPing}, {pong, v1alpha1.PPPong}} {
		made, err := c.ensureManagedPingPongService(s.name, s.role, activeSvc)
		if err != nil {
			return false, err
		}
		created = created || made
	}
	return created, c.deleteUnusedPingPongServices(map[string]bool{ping: true, pong: true})
}

func (c *rolloutContext) ensureManagedPingPongService(name string, role v1alpha1.PingPongType, activeSvc *corev1.Service) (bool, error) {
	ctx := context.TODO()
	existing, err := c.servicesLister.Services(c.rollout.Namespace).Get(name)
	if k8serrors.IsNotFound(err) {
		svc := c.newManagedPingPongService(name, role, activeSvc, c.pingPongPinHash(activeSvc))
		_, err = c.kubeclientset.CoreV1().Services(c.rollout.Namespace).Create(ctx, svc, metav1.CreateOptions{})
		if k8serrors.IsAlreadyExists(err) {
			return false, nil // created meanwhile (cache lag); handled next reconcile
		}
		if err != nil {
			return false, err
		}
		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: pingPongServiceCreatedReason},
			"Created %s service '%s' selecting ReplicaSet '%s'", role, name, svc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey])
		return true, nil
	}
	if err != nil {
		return false, err
	}

	var ops []map[string]any
	if !metav1.IsControlledBy(existing, c.rollout) {
		if metav1.GetControllerOf(existing) != nil || existing.Annotations[v1alpha1.ManagedByRolloutsKey] != c.rollout.Name {
			msg := fmt.Sprintf("Service '%s' already exists and is not managed by this rollout: delete it, or set "+
				"blueGreen.trafficRouting.pingPong.pingService/pongService to use existing services", name)
			c.recorder.Warnf(c.rollout, record.EventOptions{EventReason: pingPongServiceConflictReason}, msg)
			return false, fmt.Errorf("%s", msg)
		}
		// adopt: a service this rollout already manages (e.g. formerly set as pingService/pongService)
		c.log.Infof("blue-green traffic routing: adopting %s service '%s'", role, name)
		refs := append([]metav1.OwnerReference{}, existing.OwnerReferences...)
		refs = append(refs, *metav1.NewControllerRef(c.rollout, controllerKind))
		ops = append(ops, map[string]any{"op": "add", "path": "/metadata/ownerReferences", "value": refs})
	}
	if existing.Labels[serviceutil.BlueGreenPingPongServiceLabel] != string(role) {
		lbls := map[string]string{}
		for k, v := range existing.Labels {
			lbls[k] = v
		}
		lbls[serviceutil.BlueGreenPingPongServiceLabel] = string(role)
		ops = append(ops, map[string]any{"op": "add", "path": "/metadata/labels", "value": lbls})
	}
	// follow activeService's ports and selector; keep the ReplicaSet this service is pinned to
	pinned := serviceutil.GetRolloutSelectorLabel(existing)
	if pinned == "" {
		pinned = c.pingPongPinHash(activeSvc)
	}
	if wantSel := desiredPingPongSelector(activeSvc, pinned); !reflect.DeepEqual(existing.Spec.Selector, wantSel) {
		ops = append(ops, map[string]any{"op": "add", "path": "/spec/selector", "value": wantSel})
	}
	if wantPorts := desiredPingPongPorts(activeSvc); !portsEqual(existing.Spec.Ports, wantPorts) {
		ops = append(ops, map[string]any{"op": "replace", "path": "/spec/ports", "value": wantPorts})
	}
	if len(ops) == 0 {
		return false, nil
	}
	patch, err := json.Marshal(ops)
	if err != nil {
		return false, err
	}
	updated, err := c.kubeclientset.CoreV1().Services(c.rollout.Namespace).Patch(ctx, name, patchtypes.JSONPatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return false, err
	}
	c.log.Infof("blue-green traffic routing: synced %s service '%s' with active service '%s'", role, name, activeSvc.Name)
	*existing = *updated // keep the cached object current for this reconcile
	return false, nil
}

// portsEqual compares the fields of the ping/pong service ports that come from activeService.
func portsEqual(a, b []corev1.ServicePort) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Port != b[i].Port || a[i].TargetPort != b[i].TargetPort ||
			(a[i].Protocol != b[i].Protocol && a[i].Protocol != "" && b[i].Protocol != "") {
			return false
		}
	}
	return true
}

// deleteUnusedPingPongServices deletes the ping/pong services this rollout created that are not in
// keep. A service still referenced by the controller-written Ingress action is kept until the action
// no longer forwards to it. With other traffic routers the routing objects (HTTPRoute, VirtualService,
// ...) reference the services by name and are written by the user, so unused services are kept; they
// are deleted with the rollout (ownerReference).
func (c *rolloutContext) deleteUnusedPingPongServices(keep map[string]bool) error {
	svcs, err := c.servicesLister.Services(c.rollout.Namespace).List(labels.Everything())
	if err != nil {
		return err
	}
	for _, svc := range svcs {
		if keep[svc.Name] || svc.Labels[serviceutil.BlueGreenPingPongServiceLabel] == "" || !metav1.IsControlledBy(svc, c.rollout) {
			continue
		}
		if !c.onlyALBRoutesToPingPong() {
			c.log.Infof("blue-green traffic routing: keeping unused service '%s': delete it once no route references it", svc.Name)
			continue
		}
		if c.ingressActionReferences(svc.Name) {
			c.log.Infof("blue-green traffic routing: keeping unused service '%s' until the Ingress action no longer forwards to it", svc.Name)
			continue
		}
		err := c.kubeclientset.CoreV1().Services(svc.Namespace).Delete(context.TODO(), svc.Name, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			return err
		}
		c.recorder.Eventf(c.rollout, record.EventOptions{EventReason: pingPongServiceDeletedReason}, "Deleted unused service '%s'", svc.Name)
	}
	return nil
}

// onlyALBRoutesToPingPong reports whether blueGreen.trafficRouting uses the ALB router only, whose
// routing (the Ingress action) is written by the controller.
func (c *rolloutContext) onlyALBRoutesToPingPong() bool {
	tr := blueGreenTrafficRouting(c.rollout)
	return tr != nil && tr.ALB != nil && tr.Istio == nil && tr.Nginx == nil && tr.SMI == nil && tr.Ambassador == nil &&
		tr.Traefik == nil && tr.Apisix == nil && tr.AppMesh == nil && len(tr.Plugins) == 0
}

// ingressActionReferences reports whether the controller-written ALB action of any of the rollout's
// Ingresses forwards to the service.
func (c *rolloutContext) ingressActionReferences(svcName string) bool {
	tr := blueGreenTrafficRouting(c.rollout)
	if tr == nil || tr.ALB == nil || c.ingressWrapper == nil {
		return false
	}
	albCfg := tr.ALB
	ingresses := albCfg.Ingresses
	if len(ingresses) == 0 {
		ingresses = []string{albCfg.Ingress}
	}
	root := albCfg.RootService
	if root == "" {
		root = c.rollout.Spec.Strategy.BlueGreen.ActiveService
	}
	for _, name := range ingresses {
		ing, err := c.ingressWrapper.GetCached(c.rollout.Namespace, name)
		if err != nil {
			continue
		}
		action := ing.GetAnnotations()["alb.ingress.kubernetes.io/actions."+root]
		if strings.Contains(action, `"ServiceName":"`+svcName+`"`) || strings.Contains(action, `"serviceName":"`+svcName+`"`) {
			return true
		}
	}
	return false
}
