//go:build e2e
// +build e2e

package e2e

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// TestRolloutWarnsOnceOfEphemeralMetadataThatOverridesTheTemplate: a label
// that the pod template and the canary metadata both set is reported in a
// Warning event DuplicateEphemeralMetadata, once for each version of the spec
// and not on each of the reconciles that take the Rollout there. A Rollout
// whose canary metadata sets a label the template does not have gets no such
// event. The text of the warning is in the unit tests of
// pkg/apis/rollouts/validation (GetRolloutWarnings).
//
// The controller writes an event once per message and counts repeats in it,
// so the test adds up the counts. It waits for the controller to have
// nothing more to write, which needs the controller in the test process.
func TestRolloutWarnsOnceOfEphemeralMetadataThatOverridesTheTemplate(t *testing.T) {
	s := fixtures.New(t)
	ns := s.Namespace()
	warnings := func(rollout string) int32 {
		t.Helper()
		events, err := s.KubeClient().CoreV1().Events(ns).List(s.Context, metav1.ListOptions{
			FieldSelector: "involvedObject.name=" + rollout + ",reason=" + conditions.DuplicateEphemeralMetadataReason,
		})
		require.NoError(t, err)
		var n int32
		for _, event := range events.Items {
			assert.Equal(t, "Warning", event.Type)
			n += max(event.Count, 1)
		}
		return n
	}
	rollout := func(name, canaryLabel string) string {
		return `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: ` + name + `
spec:
  replicas: 1
  strategy:
    canary:
      canaryMetadata:
        labels:
          ` + canaryLabel + `: canary
  selector:
    matchLabels:
      app: ` + name + `
  template:
    metadata:
      labels:
        app: ` + name + `
        role: stable
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`
	}

	w := s.Given().
		RolloutObjects(rollout("duplicate", "role")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitForControllerQuiet(2 * time.Second)
	assert.Equal(t, int32(1), warnings("duplicate"), "one warning for the first version")

	// Another version of the spec: one warning more, for it.
	w.UpdateSpec().
		WaitForRolloutStatus("Healthy").
		WaitForControllerQuiet(2 * time.Second)
	assert.Equal(t, int32(2), warnings("duplicate"), "one warning more for the second version")

	// A label the template does not set: no warning.
	s.Given().
		RolloutObjects(rollout("distinct", "other")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitForControllerQuiet(2 * time.Second)
	assert.Equal(t, int32(0), warnings("distinct"))
}
