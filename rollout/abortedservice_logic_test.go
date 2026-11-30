package rollout

// Tests of what the traffic stage decides about the canary Service of an
// aborted Rollout: whether the Service is switched back to the stable pods
// in this pass. The decision is called on a context that reads the Service
// from a store in memory; it writes nothing, and none of the tests needs a
// clientset or a cluster. That the Service is switched on a cluster is
// tested in test/e2e.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestCanaryServiceSwitchOfAnAbortedRollout: with traffic routing it is the
// traffic stage that gives the canary Service of an aborted Rollout back to
// the stable pods: at once, or with dynamicStableScale when the canary has
// no traffic left. The pods of the stable ReplicaSet are not waited for.
func TestCanaryServiceSwitchOfAnAbortedRollout(t *testing.T) {
	const (
		toStable = "canary to v1"
		left     = "left as it is"
	)
	tests := []struct {
		name   string
		stable pods
		// weight is the weight the pass has worked out for the canary.
		weight  int32
		dynamic bool
		// canaryService is the revision the canary Service selects, and 0 for
		// a namespace without that Service. unmanaged is a Service that does
		// not name the Rollout as its manager yet.
		canaryService int
		unmanaged     bool
		change        func(c *rolloutContext)
		want          string
		err           string
	}{
		{
			name:   "the Service is on the canary: it goes to the stable pods",
			stable: pods{5, 5}, canaryService: 2,
			want: toStable,
		},
		{
			// Whether the stable pods are ready is not asked: with readiness
			// gates of a load balancer they are not ready until the Service
			// selects them.
			name:   "the stable ReplicaSet has no available pod: all the same",
			stable: pods{5, 0}, canaryService: 2,
			want: toStable,
		},
		{
			name:   "a Service the Rollout does not manage yet, and stable has 3 pods of 5: all the same",
			stable: pods{5, 3}, canaryService: 2, unmanaged: true,
			want: toStable,
		},
		{
			name:   "the Service selects the stable pods already",
			stable: pods{5, 5}, canaryService: 1,
			want: left,
		},
		{
			name:   "the Service is not there: the error",
			stable: pods{5, 5},
			err:    `service "canary" not found`,
		},
		{
			name:   "dynamicStableScale, the canary has no traffic left: it goes to the stable pods",
			stable: pods{5, 5}, dynamic: true, canaryService: 2,
			want: toStable,
		},
		{
			name:   "dynamicStableScale, no traffic left and no stable pod available: all the same",
			stable: pods{0, 0}, dynamic: true, canaryService: 2,
			want: toStable,
		},
		{
			// No Service is there, and none is missed.
			name:   "dynamicStableScale, the canary still has 50 of the traffic: left, and not looked up",
			stable: pods{5, 3}, dynamic: true, weight: 50,
			want: left,
		},
		{
			name:   "dynamicStableScale, the canary still has 1 of the traffic: left",
			stable: pods{5, 5}, dynamic: true, weight: 1, canaryService: 2,
			want: left,
		},
		{
			// The weight plays no part without dynamicStableScale, where it is
			// 0 for every aborted Rollout.
			name:   "without dynamicStableScale the weight is not asked about",
			stable: pods{5, 5}, weight: 50, canaryService: 2,
			want: toStable,
		},
		{
			name:   "the Rollout names no canary Service: nothing to switch, and nothing looked up",
			stable: pods{5, 5},
			change: func(c *rolloutContext) { c.rollout.Spec.Strategy.Canary.CanaryService = "" },
			want:   left,
		},
		{
			name:   "no stable ReplicaSet: nothing to switch, and nothing looked up",
			stable: pods{5, 5},
			change: func(c *rolloutContext) { c.stableRS = nil },
			want:   left,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := routedCanaryAt(5, []v1alpha1.CanaryStep{setWeight(50), pauseStep}, 1, tc.stable, pods{2, 2}).with(aborted)
			if tc.dynamic {
				v.with(dynamicStableScale)
			}
			var services []*corev1.Service
			if tc.canaryService != 0 {
				svc := v.service("canary", tc.canaryService)
				if tc.unmanaged {
					svc.Annotations = nil
				}
				services = append(services, svc)
			}
			c, events := passContext(t, v.ro, v.sets, services...)
			if tc.change != nil {
				tc.change(c)
			}

			planned, err := c.abortedCanaryServiceSwitch(tc.weight)

			if tc.err != "" {
				assert.EqualError(t, err, tc.err)
				assert.Nil(t, planned)
				return
			}
			assert.NoError(t, err)
			got := left
			if planned != nil {
				assert.Same(t, services[0], planned.service)
				got = planned.service.Name + " to " + hashName(planned.hash, v.names())
			}
			assert.Equal(t, tc.want, got)
			// It is a decision: nothing is switched, and nothing is said.
			assert.Empty(t, events.events)
			if len(services) > 0 {
				assert.Equal(t, v.hash(tc.canaryService), services[0].Spec.Selector[v1alpha1.DefaultRolloutUniqueLabelKey])
			}
		})
	}

	t.Run("no switch to make: nothing is done", func(t *testing.T) {
		v := routedCanaryAt(5, tenThenPause, 1, pods{5, 5}, pods{2, 2})
		// The context has no clientset: a write would end the test.
		c, events := passContext(t, v.ro, v.sets)
		assert.NoError(t, c.carryOutServiceSwitch(nil))
		assert.Empty(t, events.events)
	})
}
