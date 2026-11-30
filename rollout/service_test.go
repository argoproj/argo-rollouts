package rollout

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	corev1 "k8s.io/api/core/v1"
	extensionsv1beta1 "k8s.io/api/extensions/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/aws/mocks"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	ingressutil "github.com/argoproj/argo-rollouts/utils/ingress"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

func newService(name string, port int, selector map[string]string, ro *v1alpha1.Rollout) *corev1.Service {
	s := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: corev1.ServiceSpec{
			Selector: selector,
			Ports: []corev1.ServicePort{{
				Protocol:   "TCP",
				Port:       int32(port),
				TargetPort: intstr.FromInt(port),
			}},
		},
	}
	if ro != nil {
		s.Annotations = map[string]string{
			v1alpha1.ManagedByRolloutsKey: ro.Name,
		}
	}
	return s
}

func newEndpoints(name string, ips ...string) *corev1.Endpoints {
	ep := corev1.Endpoints{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Subsets: []corev1.EndpointSubset{
			{
				Addresses: []corev1.EndpointAddress{},
			},
		},
	}
	for _, ip := range ips {
		address := corev1.EndpointAddress{
			IP: ip,
		}
		ep.Subsets[0].Addresses = append(ep.Subsets[0].Addresses, address)
	}
	return &ep
}

func newTargetGroupBinding(name string) *unstructured.Unstructured {
	return unstructuredutil.StrToUnstructuredUnsafe(fmt.Sprintf(`
apiVersion: elbv2.k8s.aws/v1beta1
kind: TargetGroupBinding
metadata:
  name: %s
  namespace: default
spec:
  serviceRef:
    name: %s
    port: 80
  targetGroupARN: arn::1234
  targetType: ip
`, name, name))
}

func newIngress(name string, canary, stable *corev1.Service) *extensionsv1beta1.Ingress {
	ingress := extensionsv1beta1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: metav1.NamespaceDefault,
		},
		Spec: extensionsv1beta1.IngressSpec{
			Rules: []extensionsv1beta1.IngressRule{
				{
					Host: "fakehost.example.com",
					IngressRuleValue: extensionsv1beta1.IngressRuleValue{
						HTTP: &extensionsv1beta1.HTTPIngressRuleValue{
							Paths: []extensionsv1beta1.HTTPIngressPath{
								{
									Path: "/foo",
									Backend: extensionsv1beta1.IngressBackend{
										ServiceName: "root",
										ServicePort: intstr.FromString("use-annotations"),
									},
								},
							},
						},
					},
				},
			},
		},
	}
	return &ingress
}

// TestBlueGreenAWSVerifyTargetGroupsNotYetReady verifies we don't proceed with setting stable with
// the blue-green strategy until target group verification is successful
func TestBlueGreenAWSVerifyTargetGroupsNotYetReady(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	// Allow us to fake out the AWS API
	fakeELB := mocks.ELBv2APIClient{}
	aws.NewClient = aws.FakeNewClientFunc(&fakeELB)
	defer func() {
		aws.NewClient = aws.DefaultNewClientFunc
	}()

	f := newFixture(t)
	defer f.Close()

	tgb := newTargetGroupBinding("active")
	ep := newEndpoints("active", "1.2.3.4", "5.6.7.8", "2.4.6.8")
	thOut := elbv2.DescribeTargetHealthOutput{
		TargetHealthDescriptions: []elbv2types.TargetHealthDescription{
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("1.2.3.4"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("5.6.7.8"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("2.4.6.8"), // irrelevant
					Port: ptr.To[int32](81),         // wrong port
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("9.8.7.6"), // irrelevant ip
					Port: ptr.To[int32](80),
				},
			},
		},
	}
	fakeELB.On("DescribeTargetHealth", mock.Anything, mock.Anything).Return(&thOut, nil)

	r1 := newBlueGreenRollout("foo", 3, nil, "active", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	svc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs1PodHash, 3, 3, 6, 3, false, true, false)
	r2.Status.Message = ""
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	completedHealthyCondition, _ := newHealthyCondition(true)
	conditions.SetRolloutCondition(&r2.Status, completedHealthyCondition)
	progressingCondition, _ := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)
	completedCondition, _ := newCompletedCondition(false)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, tgb)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, svc, ep)
	f.serviceLister = append(f.serviceLister, svc)

	f.expectGetEndpointsAction(ep)
	patchIndex := f.expectPatchRolloutAction(r2) // update status message
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	expectedPatch := `{"status":{"message":"waiting for post-promotion verification to complete"}}`
	assert.Equal(t, expectedPatch, patch)
	f.assertEvents([]string{
		conditions.TargetGroupUnverifiedReason,
	})
}

// TestBlueGreenAWSVerifyTargetGroupsReady verifies we proceed with setting stable with
// the blue-green strategy when target group verification is successful
func TestBlueGreenAWSVerifyTargetGroupsReady(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	// Allow us to fake out the AWS API
	fakeELB := mocks.ELBv2APIClient{}
	aws.NewClient = aws.FakeNewClientFunc(&fakeELB)
	defer func() {
		aws.NewClient = aws.DefaultNewClientFunc
	}()

	f := newFixture(t)
	defer f.Close()

	tgb := newTargetGroupBinding("active")
	ep := newEndpoints("active", "1.2.3.4", "5.6.7.8", "2.4.6.8")
	thOut := elbv2.DescribeTargetHealthOutput{
		TargetHealthDescriptions: []elbv2types.TargetHealthDescription{
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("1.2.3.4"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("5.6.7.8"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("2.4.6.8"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("9.8.7.6"), // irrelevant ip
					Port: ptr.To[int32](80),
				},
			},
		},
	}
	fakeELB.On("DescribeTargetHealth", mock.Anything, mock.Anything).Return(&thOut, nil)

	r1 := newBlueGreenRollout("foo", 3, nil, "active", "")
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)

	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	svc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	r2 = updateBlueGreenRolloutStatus(r2, "", rs2PodHash, rs1PodHash, 3, 3, 6, 3, false, true, false)
	r2.Status.Message = "waiting for post-promotion verification to complete"
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	completedCondition, _ := newHealthyCondition(true)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)
	progressingCondition, _ := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)
	completedCond := conditions.NewRolloutCondition(v1alpha1.RolloutCompleted, corev1.ConditionTrue, conditions.RolloutCompletedReason, conditions.RolloutCompletedReason)
	conditions.SetRolloutCondition(&r2.Status, *completedCond)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, tgb)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, svc, ep)
	f.serviceLister = append(f.serviceLister, svc)

	f.expectGetEndpointsAction(ep)
	patchIndex := f.expectPatchRolloutAction(r2) // update status message
	f.run(getKey(r2, t))

	patch := f.getPatchedRollout(patchIndex)
	now := timeutil.MetaNow().UTC().Format(time.RFC3339)
	expectedPatch := fmt.Sprintf(`
	{
		"status":{
			"message":null,
			"phase":"Healthy",
			"stableRS":"%s",
			"duration": {
				"completionStatus": "Promoted",
				"finishedAt": "%s"
			}
		}
	}`, rs2PodHash, now)
	assert.Equal(t, cleanPatch(expectedPatch), patch)
	f.assertEvents([]string{
		conditions.TargetGroupVerifiedReason,
		conditions.RolloutCompletedReason,
	})
	f.metricsRecorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
}

// TestCanaryAWSVerifyTargetGroupsNotYetReady verifies we don't proceed with scale down of old
// ReplicaSets in the canary strategy until target group verification is successful
func TestCanaryAWSVerifyTargetGroupsNotYetReady(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	// Allow us to fake out the AWS API
	fakeELB := mocks.ELBv2APIClient{}
	aws.NewClient = aws.FakeNewClientFunc(&fakeELB)
	defer func() {
		aws.NewClient = aws.DefaultNewClientFunc
	}()

	f := newFixture(t)
	defer f.Close()

	tgb := newTargetGroupBinding("stable")
	ep := newEndpoints("stable", "1.2.3.4", "5.6.7.8", "2.4.6.8")
	thOut := elbv2.DescribeTargetHealthOutput{
		TargetHealthDescriptions: []elbv2types.TargetHealthDescription{
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("1.2.3.4"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("5.6.7.8"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("2.4.6.8"), // irrelevant
					Port: ptr.To[int32](81),         // wrong port
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("9.8.7.6"), // irrelevant ip
					Port: ptr.To[int32](80),
				},
			},
		},
	}
	fakeELB.On("DescribeTargetHealth", mock.Anything, mock.Anything).Return(&thOut, nil)

	r1 := newCanaryRollout("foo", 3, nil, []v1alpha1.CanaryStep{{
		SetWeight: ptr.To[int32](10),
	}}, ptr.To[int32](0), intstr.FromString("25%"), intstr.FromString("25%"))

	r1.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		ALB: &v1alpha1.ALBTrafficRouting{
			Ingress:     "ingress",
			RootService: "root",
		},
	}
	r1.Spec.Strategy.Canary.CanaryService = "canary"
	r1.Spec.Strategy.Canary.StableService = "stable"
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)

	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	rootSvc := newService("root", 80, map[string]string{"app": "foo"}, nil)
	stableSvc := newService("canary", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	canarySvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	ing := newIngress("ingress", canarySvc, stableSvc)

	r2 = updateCanaryRolloutStatus(r2, rs2PodHash, 6, 3, 6, false)
	r2.Status.Message = ""
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	r2.Status.StableRS = rs2PodHash
	r2.Status.CurrentStepIndex = ptr.To[int32](1)
	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)
	healthyCondition, _ := newHealthyCondition(false)
	conditions.SetRolloutCondition(&r2.Status, healthyCondition)
	progressingCondition, _ := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)
	completedCondition, _ := newCompletedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)
	_, r2.Status.Canary.Weights = calculateWeightStatus(r2, rs2PodHash, rs2PodHash, 0)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, tgb)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, ing, rootSvc, canarySvc, stableSvc, ep)
	f.serviceLister = append(f.serviceLister, rootSvc, canarySvc, stableSvc)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))

	// Duration is already completed so reconciliation makes no rollout status patch
	finishedAt := timeutil.MetaNow()
	promoted := v1alpha1.CompletionStatusPromoted
	r2.Status.Duration.FinishedAt = &finishedAt
	r2.Status.Duration.CompletionStatus = &promoted

	f.expectGetEndpointsAction(ep)
	f.run(getKey(r2, t))
	f.assertEvents([]string{
		conditions.TargetGroupUnverifiedReason,
	})
}

// TestCanaryAWSVerifyTargetGroupsReady verifies we proceed with scale down of old
// ReplicaSets in the canary strategy after target group verification is successful
func TestCanaryAWSVerifyTargetGroupsReady(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	// Allow us to fake out the AWS API
	fakeELB := mocks.ELBv2APIClient{}
	aws.NewClient = aws.FakeNewClientFunc(&fakeELB)
	defer func() {
		aws.NewClient = aws.DefaultNewClientFunc
	}()

	f := newFixture(t)
	defer f.Close()

	tgb := newTargetGroupBinding("stable")
	ep := newEndpoints("stable", "1.2.3.4", "5.6.7.8", "2.4.6.8")
	thOut := elbv2.DescribeTargetHealthOutput{
		TargetHealthDescriptions: []elbv2types.TargetHealthDescription{
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("1.2.3.4"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("5.6.7.8"),
					Port: ptr.To[int32](80),
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("2.4.6.8"), // irrelevant
					Port: ptr.To[int32](80),         // wrong port
				},
			},
			{
				Target: &elbv2types.TargetDescription{
					Id:   ptr.To[string]("9.8.7.6"), // irrelevant ip
					Port: ptr.To[int32](80),
				},
			},
		},
	}
	fakeELB.On("DescribeTargetHealth", mock.Anything, mock.Anything).Return(&thOut, nil)

	r1 := newCanaryRollout("foo", 3, nil, []v1alpha1.CanaryStep{{
		SetWeight: ptr.To[int32](10),
	}}, ptr.To[int32](0), intstr.FromString("25%"), intstr.FromString("25%"))
	r1.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
		ALB: &v1alpha1.ALBTrafficRouting{
			Ingress:     "ingress",
			RootService: "root",
		},
	}
	r1.Spec.Strategy.Canary.CanaryService = "canary"
	r1.Spec.Strategy.Canary.StableService = "stable"
	r2 := bumpVersion(r1)

	rs1 := newReplicaSetWithStatus(r1, 3, 3)
	rs2 := newReplicaSetWithStatus(r2, 3, 3)

	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]

	rootSvc := newService("root", 80, map[string]string{"app": "foo"}, nil)
	stableSvc := newService("canary", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	canarySvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)
	ing := newIngress("ingress", canarySvc, stableSvc)

	r2 = updateCanaryRolloutStatus(r2, rs2PodHash, 6, 3, 6, false)
	r2.Status.Message = ""
	r2.Status.ObservedGeneration = strconv.Itoa(int(r2.Generation))
	r2.Status.StableRS = rs2PodHash
	r2.Status.CurrentStepIndex = ptr.To[int32](1)
	availableCondition, _ := newAvailableCondition(true)
	conditions.SetRolloutCondition(&r2.Status, availableCondition)
	healthyCondition, _ := newHealthyCondition(false)
	conditions.SetRolloutCondition(&r2.Status, healthyCondition)
	progressingCondition, _ := newProgressingCondition(conditions.NewRSAvailableReason, rs2, "")
	conditions.SetRolloutCondition(&r2.Status, progressingCondition)
	completedCondition, _ := newCompletedCondition(true)
	conditions.SetRolloutCondition(&r2.Status, completedCondition)
	_, r2.Status.Canary.Weights = calculateWeightStatus(r2, rs2PodHash, rs2PodHash, 0)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, tgb)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, ing, rootSvc, canarySvc, stableSvc, ep)
	f.serviceLister = append(f.serviceLister, rootSvc, canarySvc, stableSvc)
	f.ingressLister = append(f.ingressLister, ingressutil.NewLegacyIngress(ing))

	// Duration is already completed so reconciliation makes no rollout status patch
	finishedAt := timeutil.MetaNow()
	promoted := v1alpha1.CompletionStatusPromoted
	r2.Status.Duration.FinishedAt = &finishedAt
	r2.Status.Duration.CompletionStatus = &promoted

	f.expectGetEndpointsAction(ep)
	scaleDownRSIndex := f.expectPatchReplicaSetAction(rs1)

	f.run(getKey(r2, t))
	f.verifyPatchedReplicaSet(scaleDownRSIndex, 30)
	f.assertEvents([]string{
		conditions.TargetGroupVerifiedReason,
	})
}

// TestShouldVerifyTargetGroups returns whether or not we should verify the target group
func TestShouldVerifyTargetGroups(t *testing.T) {
	defaults.SetVerifyTargetGroup(true)
	defer defaults.SetVerifyTargetGroup(false)

	t.Run("CanaryNotUsingTrafficRouting", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))

		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("CanaryNotFullyPromoted", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{
				Ingress: "ingress",
			},
		}
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "somethingelse"
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("CanaryFullyPromoted", func(t *testing.T) {
		ro := newCanaryRollout("foo", 3, nil, nil, nil, intstr.FromString("25%"), intstr.FromString("25%"))
		ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{
			ALB: &v1alpha1.ALBTrafficRouting{
				Ingress: "ingress",
			},
		}
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		stableSvc := newService("stable", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		assert.True(t, shouldVerifyTargetGroup(ro, newRS, stableSvc))
	})
	t.Run("BlueGreenFullyPromoted", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")

		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenBeforePromotion", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "oldrshash"}, ro)
		ro.Status.StableRS = "oldrshash"
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenAfterPromotionAfterPromotionAnalysisStarted", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "oldrshash"
		ro.Status.BlueGreen.PostPromotionAnalysisRunStatus = &v1alpha1.RolloutAnalysisRunStatus{}
		assert.False(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
	t.Run("BlueGreenAfterPromotion", func(t *testing.T) {
		ro := newBlueGreenRollout("foo", 3, nil, "active-svc", "")
		newRS := newReplicaSetWithStatus(ro, 3, 3)
		activeSvc := newService("active-svc", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]}, ro)
		ro.Status.StableRS = "oldrshash"
		assert.True(t, shouldVerifyTargetGroup(ro, newRS, activeSvc))
	})
}
