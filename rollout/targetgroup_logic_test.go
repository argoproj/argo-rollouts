package rollout

// Tests of what the controller makes of the verification of AWS target
// groups, without AWS and without a cluster: the answers are given by the
// test. Reading the TargetGroupBindings and the Endpoints and asking AWS is
// awsVerifyTargetGroups, which the tests of the ALB traffic router cover.

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/aws"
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
