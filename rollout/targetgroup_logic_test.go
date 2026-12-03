package rollout

// Tests of the verification of AWS target groups, without AWS and without a
// cluster. The first has what the controller makes of the answers, which the
// test gives. The others run the verification of a Service from its
// beginning: what it reads from the cluster, the TargetGroupBindings and
// the Endpoints, is given by the test as values, and AWS is a stand-in that
// lists the targets the test says are registered.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/aws"
	"github.com/argoproj/argo-rollouts/utils/aws/mocks"
	"github.com/argoproj/argo-rollouts/utils/defaults"
)

// TestNoteTargetGroupVerification: the events, the request to look again and
// what the pass knows about the targets afterwards, for the answers the
// verification of the Service's target groups can give. Before the first
// answer the pass has the targets down as not verified, as
// awsVerifyTargetGroups leaves them.
func TestNoteTargetGroupVerification(t *testing.T) {
	binding := func(arn string) aws.TargetGroupBinding {
		return aws.TargetGroupBinding{Spec: aws.TargetGroupBindingSpec{TargetGroupARN: arn}}
	}
	type answer struct {
		result *aws.TargetGroupVerifyResult
		err    error
	}
	verified := answer{result: &aws.TargetGroupVerifyResult{Verified: true, EndpointsRegistered: 2, EndpointsTotal: 2}}
	missing := answer{result: &aws.TargetGroupVerifyResult{Verified: false, EndpointsRegistered: 1, EndpointsTotal: 2}}
	notApplicable := answer{}
	failed := answer{err: errors.New("no credentials")}
	again := []enqueued{{rollout: "foo", after: defaults.GetRolloutVerifyRetryInterval()}}

	tests := []struct {
		name     string
		answers  map[string]answer
		bindings []string
		verified bool
		events   []string
		again    []enqueued
		err      string
		asked    []string
	}{
		{
			name:    "one target group that has all the endpoints",
			answers: map[string]answer{"arn-a": verified}, bindings: []string{"arn-a"},
			verified: true, asked: []string{"arn-a"},
			events: []string{"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 2 endpoints registered"},
		},
		{
			name:    "one target group that lacks an endpoint",
			answers: map[string]answer{"arn-a": missing}, bindings: []string{"arn-a"},
			asked: []string{"arn-a"}, again: again,
			events: []string{"Warning TargetGroupUnverified: Service active (TargetGroup arn-a) not verified: 1/2 endpoints registered"},
		},
		{
			name:    "the verification fails",
			answers: map[string]answer{"arn-a": failed}, bindings: []string{"arn-a"},
			asked: []string{"arn-a"}, err: "no credentials",
			events: []string{"Warning TargetGroupVerifyError: Failed to verify Service active (TargetGroup arn-a): no credentials"},
		},
		{
			// For instance a target group of the type "instance": there is
			// nothing to compare, and nothing is said.
			name:    "a target group the verification does not apply to",
			answers: map[string]answer{"arn-a": notApplicable}, bindings: []string{"arn-a"},
			verified: true, asked: []string{"arn-a"},
		},
		{
			name:    "two target groups that have all the endpoints",
			answers: map[string]answer{"arn-a": verified, "arn-b": verified}, bindings: []string{"arn-a", "arn-b"},
			verified: true, asked: []string{"arn-a", "arn-b"},
			events: []string{
				"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 2 endpoints registered",
				"TargetGroupVerified: Service active (TargetGroup arn-b) verified: 2 endpoints registered",
			},
		},
		{
			name:    "the second of two target groups lacks an endpoint",
			answers: map[string]answer{"arn-a": verified, "arn-b": missing}, bindings: []string{"arn-a", "arn-b"},
			asked: []string{"arn-a", "arn-b"}, again: again,
			events: []string{
				"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 2 endpoints registered",
				"Warning TargetGroupUnverified: Service active (TargetGroup arn-b) not verified: 1/2 endpoints registered",
			},
		},
		{
			// The second is not asked about.
			name:    "the first of two target groups lacks an endpoint",
			answers: map[string]answer{"arn-a": missing, "arn-b": verified}, bindings: []string{"arn-a", "arn-b"},
			asked: []string{"arn-a"}, again: again,
			events: []string{"Warning TargetGroupUnverified: Service active (TargetGroup arn-a) not verified: 1/2 endpoints registered"},
		},
		{
			name:    "the verification of the first of two fails",
			answers: map[string]answer{"arn-a": failed, "arn-b": verified}, bindings: []string{"arn-a", "arn-b"},
			asked: []string{"arn-a"}, err: "no credentials",
			events: []string{"Warning TargetGroupVerifyError: Failed to verify Service active (TargetGroup arn-a): no credentials"},
		},
		{
			name:    "one that the verification does not apply to and one that has all the endpoints",
			answers: map[string]answer{"arn-a": notApplicable, "arn-b": verified}, bindings: []string{"arn-a", "arn-b"},
			verified: true, asked: []string{"arn-a", "arn-b"},
			events: []string{"TargetGroupVerified: Service active (TargetGroup arn-b) verified: 2 endpoints registered"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, requests, activeSvc := blueGreenBeforePromotion()
			events := &eventLog{}
			c.recorder = events
			c.targetsVerified = ptr.To(false)
			var bindings []aws.TargetGroupBinding
			for _, arn := range test.bindings {
				bindings = append(bindings, binding(arn))
			}
			var asked []string
			err := c.noteTargetGroupVerification(activeSvc, bindings, func(tgb aws.TargetGroupBinding) (*aws.TargetGroupVerifyResult, error) {
				asked = append(asked, tgb.Spec.TargetGroupARN)
				a := test.answers[tgb.Spec.TargetGroupARN]
				return a.result, a.err
			})
			if test.err == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, test.err)
			}
			assert.Equal(t, test.asked, asked)
			assert.Equal(t, test.verified, c.areTargetsVerified())
			assert.Equal(t, test.events, events.events)
			assert.Equal(t, test.again, *requests)
		})
	}
}

// TestAreTargetsVerified: a pass that did not verify anything has its targets
// down as verified: without target groups there is nothing to wait for.
func TestAreTargetsVerified(t *testing.T) {
	c := &rolloutContext{rollout: &v1alpha1.Rollout{}}
	assert.True(t, c.areTargetsVerified())
	c.targetsVerified = ptr.To(false)
	assert.False(t, c.areTargetsVerified())
	c.targetsVerified = ptr.To(true)
	assert.True(t, c.areTargetsVerified())
}

// targetGroups is what the verification of a Service's target groups finds
// outside the controller: in the cluster the TargetGroupBindings that refer
// to the Service and its Endpoints, and in AWS the targets that are
// registered with each target group.
type targetGroups struct {
	bindings    []aws.TargetGroupBinding
	bindingsErr error
	// endpoints are the addresses of the pods behind the Service.
	endpoints    []string
	endpointsErr error
	// registered are the targets of every target group, as "ip:port".
	registered []string
	// awsErr is what AWS answers with, and clientErr what making the client
	// for AWS fails with.
	awsErr, clientErr error

	// reads are the reads from the cluster, and asked the target groups AWS
	// was asked about, both in their order.
	reads []string
	asked []string
}

// binding is a TargetGroupBinding for port 80 of a Service, with a target
// group of that name whose targets are of that type.
func binding(service, targetGroup string, targetType aws.TargetType) aws.TargetGroupBinding {
	return aws.TargetGroupBinding{
		ObjectMeta: metav1.ObjectMeta{Name: targetGroup, Namespace: metav1.NamespaceDefault},
		Spec: aws.TargetGroupBindingSpec{
			TargetGroupARN: targetGroup,
			TargetType:     &targetType,
			ServiceRef:     aws.ServiceReference{Name: service, Port: intstr.FromInt32(80)},
		},
	}
}

// verifyingWith turns the verification of target groups on for the test and
// gives the context what the test says there is to find.
func verifyingWith(t *testing.T, c *rolloutContext, found *targetGroups) {
	t.Helper()
	defaults.SetVerifyTargetGroup(true)
	t.Cleanup(func() { defaults.SetVerifyTargetGroup(false) })

	c.targetGroupBindingsOf = func(_ context.Context, svc corev1.Service) ([]aws.TargetGroupBinding, error) {
		found.reads = append(found.reads, fmt.Sprintf("the TargetGroupBindings of %s/%s", svc.Namespace, svc.Name))
		return found.bindings, found.bindingsErr
	}
	c.endpointsOf = func(_ context.Context, svc *corev1.Service) (*corev1.Endpoints, error) {
		found.reads = append(found.reads, fmt.Sprintf("the Endpoints of %s/%s", svc.Namespace, svc.Name))
		if found.endpointsErr != nil {
			return nil, found.endpointsErr
		}
		endpoints := &corev1.Endpoints{ObjectMeta: metav1.ObjectMeta{Name: svc.Name, Namespace: svc.Namespace}, Subsets: []corev1.EndpointSubset{{}}}
		for _, ip := range found.endpoints {
			endpoints.Subsets[0].Addresses = append(endpoints.Subsets[0].Addresses, corev1.EndpointAddress{IP: ip})
		}
		return endpoints, nil
	}

	health := &elbv2.DescribeTargetHealthOutput{}
	for _, target := range found.registered {
		ip, portText, err := net.SplitHostPort(target)
		require.NoError(t, err)
		port, err := strconv.Atoi(portText)
		require.NoError(t, err)
		health.TargetHealthDescriptions = append(health.TargetHealthDescriptions, elbv2types.TargetHealthDescription{
			Target: &elbv2types.TargetDescription{Id: ptr.To(ip), Port: ptr.To(int32(port))},
		})
	}
	elb := &mocks.ELBv2APIClient{}
	elb.On("DescribeTargetHealth", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		found.asked = append(found.asked, *args.Get(1).(*elbv2.DescribeTargetHealthInput).TargetGroupArn)
	}).Return(health, found.awsErr)
	aws.NewClient = aws.FakeNewClientFunc(elb)
	if found.clientErr != nil {
		aws.NewClient = func() (aws.Client, error) { return nil, found.clientErr }
	}
	t.Cleanup(func() { aws.NewClient = aws.DefaultNewClientFunc })
}

// activeSwitched is a blue-green Rollout of 3 replicas at revision 2 whose
// active Service has just been switched to the new ReplicaSet: the stable
// ReplicaSet is still that of revision 1.
func activeSwitched() (ro *v1alpha1.Rollout, stableRS, newRS *appsv1.ReplicaSet, activeSvc *corev1.Service) {
	r1 := newBlueGreenRollout("foo", 3, nil, "active", "")
	r2 := bumpVersion(r1)
	stableRS = newReplicaSetWithStatus(r1, 3, 3)
	newRS = newReplicaSetWithStatus(r2, 3, 3)
	newHash := newRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	ro = updateBlueGreenRolloutStatus(r2, "", newHash, stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey], 3, 3, 6, 3, false, true, false)
	activeSvc = newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: newHash}, ro)
	return ro, stableRS, newRS, activeSvc
}

// The Service of these tests has three pods behind it.
var threePods = []string{"1.2.3.4", "5.6.7.8", "2.4.6.8"}

// TestVerifyTargetGroupsOfAService: the verification of the target groups
// of the active Service of a blue-green Rollout, right after the Service
// was switched: what is read, what AWS is asked, and what the pass knows
// and says afterwards.
func TestVerifyTargetGroupsOfAService(t *testing.T) {
	ip := aws.TargetTypeIP
	again := []enqueued{{rollout: "foo", after: 10 * time.Second}}
	const bindings, endpoints = "the TargetGroupBindings of default/active", "the Endpoints of default/active"
	notFound := errors.New("the server could not find the requested resource")

	tests := []struct {
		name  string
		found targetGroups
		// off is the verification turned off, and notSwitched an active
		// Service that still selects the stable ReplicaSet.
		off, notSwitched bool

		reads []string
		asked []string
		err   string
		// verified is what the pass has the targets down as: "yes", "no", or
		// "not asked" when nothing was to be verified.
		verified string
		events   []string
		again    []enqueued
	}{
		{
			name:     "the verification is turned off: nothing is read",
			found:    targetGroups{bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods},
			off:      true,
			verified: "not asked",
		},
		{
			name:        "the Service is not switched yet: nothing is read",
			found:       targetGroups{bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods},
			notSwitched: true,
			verified:    "not asked",
		},
		{
			name:  "the TargetGroupBindings cannot be read: the error, and nothing else is read",
			found: targetGroups{bindingsErr: notFound},
			reads: []string{bindings}, err: "the server could not find the requested resource", verified: "not asked",
		},
		{
			// A blue-green Rollout that has no load balancer of AWS in front
			// of it: there is nothing to wait for.
			name:  "no TargetGroupBinding for the Service: nothing to verify, and the Endpoints are not read",
			found: targetGroups{endpoints: threePods},
			reads: []string{bindings}, verified: "not asked",
		},
		{
			name:  "the Endpoints cannot be read: the error, and the targets are down as not verified",
			found: targetGroups{bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpointsErr: notFound},
			reads: []string{bindings, endpoints}, err: "the server could not find the requested resource", verified: "no",
		},
		{
			name:  "no client for AWS: the error, and the targets are down as not verified",
			found: targetGroups{bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods, clientErr: errors.New("no region")},
			reads: []string{bindings, endpoints}, err: "no region", verified: "no",
		},
		{
			name: "every pod of the Service is registered with the target group, among other targets: verified",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods,
				registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:80", "9.8.7.6:80"},
			},
			reads: []string{bindings, endpoints}, asked: []string{"arn-a"}, verified: "yes",
			events: []string{"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 3 endpoints registered"},
		},
		{
			name: "one pod is registered with another port: not verified, and looked at again in 10 seconds",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods,
				registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:81", "9.8.7.6:80"},
			},
			reads: []string{bindings, endpoints}, asked: []string{"arn-a"}, verified: "no",
			events: []string{"Warning TargetGroupUnverified: Service active (TargetGroup arn-a) not verified: 2/3 endpoints registered"},
			again:  again,
		},
		{
			name: "no target is registered yet: not verified",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods,
			},
			reads: []string{bindings, endpoints}, asked: []string{"arn-a"}, verified: "no",
			events: []string{"Warning TargetGroupUnverified: Service active (TargetGroup arn-a) not verified: 0/3 endpoints registered"},
			again:  again,
		},
		{
			name: "AWS does not answer: the error and an event, and the targets are down as not verified",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip)}, endpoints: threePods, awsErr: errors.New("throttled"),
			},
			reads: []string{bindings, endpoints}, asked: []string{"arn-a"}, err: "throttled", verified: "no",
			events: []string{"Warning TargetGroupVerifyError: Failed to verify Service active (TargetGroup arn-a): throttled"},
		},
		{
			// Only target groups whose targets are pod addresses can be
			// compared with the Endpoints.
			name: "a target group whose targets are instances: AWS is not asked, and the targets are down as verified",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", aws.TargetTypeInstance)}, endpoints: threePods,
			},
			reads: []string{bindings, endpoints}, verified: "yes",
		},
		{
			name: "two target groups that have every pod: both are asked about, in their order",
			found: targetGroups{
				bindings: []aws.TargetGroupBinding{binding("active", "arn-a", ip), binding("active", "arn-b", ip)}, endpoints: threePods,
				registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:80"},
			},
			reads: []string{bindings, endpoints}, asked: []string{"arn-a", "arn-b"}, verified: "yes",
			events: []string{
				"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 3 endpoints registered",
				"TargetGroupVerified: Service active (TargetGroup arn-b) verified: 3 endpoints registered",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ro, stableRS, newRS, activeSvc := activeSwitched()
			if tc.notSwitched {
				activeSvc.Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey] = stableRS.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
			}
			c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS}, activeSvc)
			var requests []enqueued
			c.enqueueRolloutAfter = func(obj any, after time.Duration) {
				requests = append(requests, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, after: after})
			}
			found := tc.found
			verifyingWith(t, c, &found)
			defaults.SetVerifyTargetGroup(!tc.off)

			err := c.awsVerifyTargetGroups(activeSvc)

			if tc.err == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.err)
			}
			assert.Equal(t, tc.reads, found.reads)
			assert.Equal(t, tc.asked, found.asked)
			verified := "not asked"
			if c.targetsVerified != nil {
				verified = map[bool]string{true: "yes", false: "no"}[*c.targetsVerified]
			}
			assert.Equal(t, tc.verified, verified)
			// Targets that were not asked about hold nothing up.
			assert.Equal(t, tc.verified != "no", c.areTargetsVerified())
			assert.Equal(t, tc.events, events.events)
			assert.Equal(t, tc.again, requests)
		})
	}
}

// TestBlueGreenIsPromotedOnceItsTargetGroupHasThePods: a blue-green Rollout
// whose active Service was switched to the new ReplicaSet makes that the
// stable one when the target group of the Service has every pod, and not
// before. The stage of the blue-green pipeline that verifies is run, and
// then the status of the pass is worked out.
func TestBlueGreenIsPromotedOnceItsTargetGroupHasThePods(t *testing.T) {
	now := freezeTime(t)
	hashOf := func(rs *appsv1.ReplicaSet) string { return rs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey] }
	pass := func(t *testing.T, found *targetGroups) (*rolloutContext, *eventLog, []enqueued, v1alpha1.RolloutStatus, *appsv1.ReplicaSet, *appsv1.ReplicaSet) {
		ro, stableRS, newRS, activeSvc := activeSwitched()
		c, events := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS}, activeSvc)
		var requests []enqueued
		c.enqueueRolloutAfter = func(obj any, after time.Duration) {
			requests = append(requests, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, after: after})
		}
		verifyingWith(t, c, found)
		c.blueGreenActiveSvc = activeSvc
		assert.Equal(t, stageResult{outcome: stageContinue}, blueGreenStageTargetGroups(c))
		return c, events, requests, blueGreenStatusOfPass(t, c, nil, activeSvc), stableRS, newRS
	}

	t.Run("one pod is not registered: the stable ReplicaSet stays, and the status says what the Rollout waits for", func(t *testing.T) {
		found := &targetGroups{
			bindings: []aws.TargetGroupBinding{binding("active", "arn-a", aws.TargetTypeIP)}, endpoints: threePods,
			registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:81", "9.8.7.6:80"},
		}
		c, events, requests, status, stableRS, newRS := pass(t, found)
		assert.Equal(t, hashOf(stableRS), status.StableRS)
		assert.Equal(t, hashOf(newRS), status.BlueGreen.ActiveSelector)
		assert.Equal(t, v1alpha1.RolloutPhaseProgressing, status.Phase)
		assert.Equal(t, "waiting for post-promotion verification to complete", status.Message)
		assert.Equal(t, "False RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Nil(t, status.Duration.CompletionStatus)
		assert.Nil(t, c.pendingDurationMetric)
		assert.Equal(t, []string{"Warning TargetGroupUnverified: Service active (TargetGroup arn-a) not verified: 2/3 endpoints registered"}, events.events)
		assert.Equal(t, []enqueued{{rollout: "foo", after: 10 * time.Second}}, requests)
	})

	t.Run("every pod is registered: the new ReplicaSet is the stable one, and the update is over", func(t *testing.T) {
		found := &targetGroups{
			bindings: []aws.TargetGroupBinding{binding("active", "arn-a", aws.TargetTypeIP)}, endpoints: threePods,
			registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:80", "9.8.7.6:80"},
		}
		c, events, requests, status, _, newRS := pass(t, found)
		assert.Equal(t, hashOf(newRS), status.StableRS)
		assert.Equal(t, v1alpha1.RolloutPhaseHealthy, status.Phase)
		assert.Empty(t, status.Message)
		assert.Equal(t, "True RolloutCompleted", conditionOf(status, v1alpha1.RolloutCompleted))
		assert.Equal(t, ptr.To(v1alpha1.CompletionStatusPromoted), status.Duration.CompletionStatus)
		assert.Equal(t, &now, status.Duration.FinishedAt)
		// The duration of the update is to be reported once the status is saved.
		assert.NotNil(t, c.pendingDurationMetric)
		assert.Equal(t, []string{
			"TargetGroupVerified: Service active (TargetGroup arn-a) verified: 3 endpoints registered",
			fmt.Sprintf("RolloutCompleted: Rollout completed update to revision 2 (%s): Completed blue-green update", hashOf(newRS)),
		}, events.events)
		assert.Empty(t, requests)
	})

	t.Run("the verification fails: the pass ends with the error and without a status", func(t *testing.T) {
		ro, stableRS, newRS, activeSvc := activeSwitched()
		c, _ := passContext(t, ro, []*appsv1.ReplicaSet{stableRS, newRS}, activeSvc)
		verifyingWith(t, c, &targetGroups{bindingsErr: errors.New("forbidden")})
		c.blueGreenActiveSvc = activeSvc
		result := blueGreenStageTargetGroups(c)
		assert.Equal(t, stageStopNoStatus, result.outcome)
		assert.EqualError(t, result.err, "forbidden")
	})
}

// TestCanaryKeepsItsOldReplicaSetsUntilTheStableTargetGroupHasThePods: an
// ALB canary that is fully promoted does nothing to an old ReplicaSet that
// still has pods before the target group of the stable Service has the pods
// the Service now selects.
func TestCanaryKeepsItsOldReplicaSetsUntilTheStableTargetGroupHasThePods(t *testing.T) {
	const bindings, endpoints = "the TargetGroupBindings of default/stable", "the Endpoints of default/stable"
	// promoted is an ALB canary of 3 replicas whose revision 2 is stable, in
	// a namespace with its stable Service. The ReplicaSet of revision 1
	// still has its 3 pods.
	promoted := func(t *testing.T, found *targetGroups) (c *rolloutContext, events *eventLog, requests *[]enqueued, oldRS *appsv1.ReplicaSet) {
		v := routedCanaryAt(3, []v1alpha1.CanaryStep{setWeight(10)}, 1, pods{3, 3}, pods{3, 3})
		v.ro.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{ALB: &v1alpha1.ALBTrafficRouting{Ingress: "ingress", RootService: "root"}}
		v.ro.Spec.Strategy.Canary.MaxUnavailable = ptr.To(intstr.FromString("25%"))
		v.ro.Status.StableRS = v.hash(2)
		c, events = passContext(t, v.ro, v.sets, v.service("stable", 2))
		requests = &[]enqueued{}
		c.enqueueRolloutAfter = func(obj any, after time.Duration) {
			*requests = append(*requests, enqueued{rollout: obj.(*v1alpha1.Rollout).Name, after: after})
		}
		verifyingWith(t, c, found)
		require.Equal(t, []*appsv1.ReplicaSet{v.sets[0]}, c.otherRSs)
		return c, events, requests, v.sets[0]
	}
	untouched := func(t *testing.T, oldRS *appsv1.ReplicaSet) {
		assert.Equal(t, int32(3), *oldRS.Spec.Replicas)
		assert.NotContains(t, oldRS.Annotations, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
	}

	t.Run("one pod is not registered: nothing is done to the old ReplicaSet, and the Rollout is looked at again", func(t *testing.T) {
		found := &targetGroups{
			bindings: []aws.TargetGroupBinding{binding("stable", "arn-s", aws.TargetTypeIP)}, endpoints: threePods,
			registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:81", "9.8.7.6:80"},
		}
		c, events, requests, oldRS := promoted(t, found)
		// The context has no clientset: a write to the ReplicaSet would end
		// the test with a nil pointer.
		scaledDown, err := c.scaleDownOldReplicaSetsForCanary(c.otherRSs)
		require.NoError(t, err)
		assert.Equal(t, int32(0), scaledDown)
		untouched(t, oldRS)
		assert.Equal(t, []string{bindings, endpoints}, found.reads)
		assert.Equal(t, []string{"Warning TargetGroupUnverified: Service stable (TargetGroup arn-s) not verified: 2/3 endpoints registered"}, events.events)
		assert.Equal(t, []enqueued{{rollout: "foo", after: 10 * time.Second}}, *requests)
	})

	t.Run("the TargetGroupBindings cannot be read: the error, and nothing is done to the old ReplicaSet", func(t *testing.T) {
		found := &targetGroups{bindingsErr: errors.New("forbidden")}
		c, events, requests, oldRS := promoted(t, found)
		scaledDown, err := c.scaleDownOldReplicaSetsForCanary(c.otherRSs)
		assert.EqualError(t, err, "forbidden")
		assert.Equal(t, int32(0), scaledDown)
		untouched(t, oldRS)
		assert.Empty(t, events.events)
		assert.Empty(t, *requests)
	})

	t.Run("every pod is registered: the old ReplicaSet may get its deadline", func(t *testing.T) {
		found := &targetGroups{
			bindings: []aws.TargetGroupBinding{binding("stable", "arn-s", aws.TargetTypeIP)}, endpoints: threePods,
			registered: []string{"1.2.3.4:80", "5.6.7.8:80", "2.4.6.8:80", "9.8.7.6:80"},
		}
		c, events, requests, _ := promoted(t, found)
		proceed, err := c.canProceedWithScaleDownAnnotation(c.otherRSs)
		require.NoError(t, err)
		assert.True(t, proceed)
		assert.Equal(t, []string{bindings, endpoints}, found.reads)
		assert.Equal(t, []string{"arn-s"}, found.asked)
		assert.Equal(t, []string{"TargetGroupVerified: Service stable (TargetGroup arn-s) verified: 3 endpoints registered"}, events.events)
		assert.Empty(t, *requests)
	})

	t.Run("one pod is not registered: the old ReplicaSet may not get its deadline", func(t *testing.T) {
		found := &targetGroups{
			bindings: []aws.TargetGroupBinding{binding("stable", "arn-s", aws.TargetTypeIP)}, endpoints: threePods,
			registered: []string{"1.2.3.4:80", "5.6.7.8:80"},
		}
		c, _, _, _ := promoted(t, found)
		proceed, err := c.canProceedWithScaleDownAnnotation(c.otherRSs)
		require.NoError(t, err)
		assert.False(t, proceed)
	})

	t.Run("no TargetGroupBinding for the stable Service: it may, and the Endpoints are not read", func(t *testing.T) {
		found := &targetGroups{endpoints: threePods}
		c, events, _, _ := promoted(t, found)
		proceed, err := c.canProceedWithScaleDownAnnotation(c.otherRSs)
		require.NoError(t, err)
		assert.True(t, proceed)
		assert.Equal(t, []string{bindings}, found.reads)
		assert.Empty(t, events.events)
	})

	t.Run("the old ReplicaSet has its deadline already: it may, and nothing is read", func(t *testing.T) {
		found := &targetGroups{bindingsErr: errors.New("forbidden")}
		c, _, _, oldRS := promoted(t, found)
		oldRS.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = "2026-03-04T12:00:30Z"
		proceed, err := c.canProceedWithScaleDownAnnotation(c.otherRSs)
		require.NoError(t, err)
		assert.True(t, proceed)
		assert.Empty(t, found.reads)
	})

	t.Run("the stable Service is not there: the error", func(t *testing.T) {
		found := &targetGroups{}
		c, _, _, _ := promoted(t, found)
		c.rollout.Spec.Strategy.Canary.StableService = "gone"
		proceed, err := c.canProceedWithScaleDownAnnotation(c.otherRSs)
		assert.EqualError(t, err, `service "gone" not found`)
		assert.False(t, proceed)
		assert.Empty(t, found.reads)
	})
}
