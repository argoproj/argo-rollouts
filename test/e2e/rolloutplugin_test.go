//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rolloutplugin"
	"github.com/argoproj/argo-rollouts/rolloutplugin/plugins/statefulset"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	analysisutil "github.com/argoproj/argo-rollouts/utils/analysis"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// rpCanary2Replicas is the base YAML for a 2-replica RolloutPlugin+StatefulSet canary setup.
// Resource names and labels are overridden by RolloutPluginObjects to be unique per test.
// Steps are set dynamically via SetRolloutPluginSteps or the HealthyRolloutPlugin variadic.
const rpCanary2Replicas = `
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-canary
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-canary
  plugin:
    name: argoproj/statefulset
  strategy:
    canary: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-canary
spec:
  serviceName: rp-canary
  replicas: 2
  selector:
    matchLabels:
      app: rp-canary
  template:
    metadata:
      labels:
        app: rp-canary
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`

// rpCanary4Replicas is the base YAML for a 4-replica RolloutPlugin+StatefulSet canary setup.
const rpCanary4Replicas = `
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-canary
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-canary
  plugin:
    name: argoproj/statefulset
  strategy:
    canary: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-canary
spec:
  serviceName: rp-canary
  replicas: 4
  selector:
    matchLabels:
      app: rp-canary
  template:
    metadata:
      labels:
        app: rp-canary
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`

// rpBlockedPartition is the partition the StatefulSet plugin holds whenever pods must not move to
// a new revision on their own: after an abort and once a rollout completes.
const rpBlockedPartition int32 = math.MaxInt32

// newRolloutPluginTest is the start of each test of this file: its namespace,
// and the analysis templates the tests share, applied in it.
func newRolloutPluginTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	// Shared analysis templates for analysis tests
	s.ApplyManifests(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: rp-web-background
spec:
  args:
  - name: url-val
    value: "https://dns.google/resolve?name=google.com"
  metrics:
  - name: web
    interval: 5s
    successCondition: result.Status == 0
    provider:
      web:
        url: "{{args.url-val}}"
`)
	s.ApplyManifests(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: rp-web-background-fail
spec:
  args:
  - name: url-val
    value: "https://dns.google/resolve?name=google.com"
  metrics:
  - name: web
    interval: 5s
    failureLimit: 0
    successCondition: result.Status == 999
    failureCondition: result.Status == 0
    provider:
      web:
        url: "{{args.url-val}}"
`)
	s.ApplyManifests(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: rp-sleep-job
spec:
  args:
  - name: duration
    value: "0"
  - name: exit-code
    value: "0"
  metrics:
  - name: sleep-job
    count: 1
    provider:
      job:
        spec:
          template:
            spec:
              containers:
              - name: sleep-job
                image: nginx:1.19-alpine
                command: [sh, -c, -x]
                args:
                - sleep {{args.duration}}; exit {{args.exit-code}}
              restartPolicy: Never
          backoffLimit: 0
`)
	s.ApplyManifests(`
apiVersion: argoproj.io/v1alpha1
kind: AnalysisTemplate
metadata:
  name: rp-web-background-inconclusive
spec:
  args:
  - name: url-val
    value: "https://dns.google/resolve?name=google.com"
  metrics:
  - name: web
    count: 2
    interval: 5s
    inconclusiveLimit: 1
    successCondition: result.Status == 999
    failureCondition: result.Status == -1
    provider:
      web:
        url: "{{args.url-val}}"
`)
	return s
}

// Basic Canary Lifecycle Tests

func TestRolloutPluginBasicCanary(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(rpCanary2Replicas).
		SetRolloutPluginSteps(`
- setWeight: 50
- pause: {}`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
			assert.NotNil(s.T(), rp.Status.CurrentStepIndex)
			assert.Equal(s.T(), int32(1), *rp.Status.CurrentStepIndex)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
		})
}

// TestRolloutPluginCanaryNoSteps tests a canary rollout with no steps (immediate promotion).
func TestRolloutPluginCanaryNoSteps(t *testing.T) {
	s := newRolloutPluginTest(t)
	var initialRevision string
	s.Given().
		RolloutPluginObjects(rpCanary2Replicas).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		Then().
		Assert(func(t *fixtures.Then) {
			initialRevision = t.GetRolloutPlugin().Status.StableRevision
			assert.NotEmpty(s.T(), initialRevision)
		}).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		// The phase is already Healthy before the update, so wait for the new revision to be the stable one.
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Phase == rov1.RolloutPluginPhaseHealthy &&
				rp.Status.UpdatedRevision != initialRevision &&
				rp.Status.StableRevision == rp.Status.UpdatedRevision
		}, "Healthy on the new revision", 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			sts := t.GetStatefulSet()
			assert.Equal(s.T(), rp.Status.UpdatedRevision, sts.Status.CurrentRevision)
			assert.Equal(s.T(), int32(2), sts.Status.UpdatedReplicas)
		})
}

func TestRolloutPluginCanaryMultipleSteps(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(rpCanary4Replicas).
		SetRolloutPluginSteps(`
- setWeight: 25
- pause: {}
- setWeight: 50
- pause: {}
- setWeight: 75
- pause: {}`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginCanaryStepIndex(3, 300*time.Second).
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginCanaryStepIndex(5, 300*time.Second).
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		})
}

// TestRolloutPluginInitialDeploy tests the initial deployment (no prior revision).
func TestRolloutPluginInitialDeploy(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(rpCanary2Replicas).
		SetRolloutPluginSteps(`
- setWeight: 50
- pause: {}`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.NotEmpty(s.T(), rp.Status.StableRevision)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
		})
}

// Pause and Resume Tests

// TestRolloutPluginManualPause tests manual pause via spec.paused.
func TestRolloutPluginManualPause(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {duration: 5s}
- setWeight: 50
- setWeight: 75
- setWeight: 100`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PauseRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhasePaused, 60*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Spec.Paused, "spec.paused should be true")
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
		}).
		When().
		ResumeRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.False(s.T(), rp.Spec.Paused)
		})
}

// TestRolloutPluginStepPauseAndPromote tests pause via canary step and promote.
func TestRolloutPluginStepPauseAndPromote(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {}
- setWeight: 75
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.ControllerPause)
			assert.True(s.T(), len(rp.Status.PauseConditions) > 0)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginCanaryStepIndex(3, 300*time.Second).
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginPauseResumeDuringRollout tests pause/resume mid-rollout.
func TestRolloutPluginPauseResumeDuringRollout(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {}
- setWeight: 50
- pause: {duration: 5s}
- setWeight: 100`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		// Manual pause while at a canary step pause
		PauseRolloutPlugin().
		Then().
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		// Resume both manual and step pause
		ResumeRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		})
}

// Abort Tests

// TestRolloutPluginAbort tests aborting a rollout mid-canary.
func TestRolloutPluginAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
			assert.NotEmpty(s.T(), rp.Status.AbortedRevision)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
			assert.NotNil(s.T(), rp.Status.AbortedAt)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginAbortBeforePause tests aborting before reaching a pause step.
func TestRolloutPluginAbortBeforePause(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {duration: 300s}
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginAbortIdempotent tests that aborting an already-aborted rollout is idempotent.
func TestRolloutPluginAbortIdempotent(t *testing.T) {
	s := newRolloutPluginTest(t)
	var firstAbortedAt time.Time
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.NotNil(s.T(), rp.Status.AbortedAt)
			firstAbortedAt = rp.Status.AbortedAt.Time
		}).
		When().
		// Second abort should be a no-op
		AbortRolloutPlugin().
		Sleep(5 * time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
			assert.NotNil(s.T(), rp.Status.AbortedAt)
			assert.Equal(s.T(), firstAbortedAt, rp.Status.AbortedAt.Time, "AbortedAt timestamp should not change on second abort")
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// Restart Tests

// TestRolloutPluginRestartAfterAbort tests restarting a rollout after abort.
func TestRolloutPluginRestartAfterAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		RestartRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseProgressing, 300*time.Second).
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), int32(1), rp.Status.RestartCount)
			assert.NotNil(s.T(), rp.Status.RestartedAt)
			assert.False(s.T(), rp.Status.Aborted)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.Equal(s.T(), int32(1), rp.Status.RestartCount)
		})
}

// TestRolloutPluginRestartRejectedWithoutAbort tests that restart is rejected when not aborted.
func TestRolloutPluginRestartRejectedWithoutAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		// Restart without abort should be rejected
		RestartRolloutPlugin().
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted, "Rollout should not be aborted")
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
			assert.Equal(s.T(), int32(0), rp.Status.RestartCount, "RestartCount should remain 0")
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginMultipleRestarts tests multiple restart cycles.
func TestRolloutPluginMultipleRestarts(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		// First abort + restart
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		RestartRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseProgressing, 300*time.Second).
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), int32(1), rp.Status.RestartCount)
		}).
		When().
		// Second abort + restart
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		RestartRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseProgressing, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), int32(2), rp.Status.RestartCount)
		}).
		When().
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// Promote Full Tests

// TestRolloutPluginPromoteFull tests promoting a rollout to full (skip remaining steps).
func TestRolloutPluginPromoteFull(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {}
- setWeight: 50
- pause: {}
- setWeight: 75
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPluginFull().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.False(s.T(), rp.Status.PromoteFull)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
		})
}

// TestRolloutPluginPromoteFullFromFirstStep tests PromoteFull from step 0.
func TestRolloutPluginPromoteFullFromFirstStep(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(rpCanary2Replicas).
		SetRolloutPluginSteps(`
- pause: {}
- setWeight: 50
- pause: {}
- setWeight: 100`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(0, 300*time.Second).
		PromoteRolloutPluginFull().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		})
}

// New Revision Mid-Rollout Tests

// TestRolloutPluginNewRevisionMidRollout tests updating the image while a canary is in progress.
func TestRolloutPluginNewRevisionMidRollout(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
		}).
		When().
		// Trigger a second revision while paused
		UpdateStatefulSetImage("quay.io/prometheus/busybox:uclibc").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseProgressing, 60*time.Second).
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
		})
}

// TestRolloutPluginNewRevisionClearsAbort tests that a new revision clears the aborted state.
func TestRolloutPluginNewRevisionClearsAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
		}).
		When().
		// New revision should clear aborted state
		UpdateStatefulSetImage("quay.io/prometheus/busybox:uclibc").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseProgressing, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted, "New revision should clear aborted state")
			assert.Empty(s.T(), rp.Status.AbortedRevision)
		}).
		When().
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// Progress Timeout Tests

// TestRolloutPluginTimeoutNoAbort tests spec.timeoutSeconds exceeded without abort.
func TestRolloutPluginTimeoutNoAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-deadline-no-abort
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-deadline-no-abort
  plugin:
    name: argoproj/statefulset
  timeoutSeconds: 5
  strategy:
    canary:
      steps:
      - setWeight: 50
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-deadline-no-abort
spec:
  serviceName: rp-deadline-no-abort
  replicas: 2
  selector:
    matchLabels:
      app: rp-deadline-no-abort
  template:
    metadata:
      labels:
        app: rp-deadline-no-abort
    spec:
      # Deliberately keep the default 30s termination grace period here (unlike every other
      # StatefulSet fixture in this file): this test's timeoutSeconds: 5 must expire before the
      # single setWeight step can possibly converge, or the rollout completes normally instead
      # of exercising the timeout path. A fast pod replacement would race the deadline check.
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionProgressing && cond.Reason == conditions.RolloutPluginTimedOutReason {
					return true
				}
			}
			return false
		}, conditions.RolloutPluginTimedOutReason, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			// Without timeoutAbort, rollout should NOT be aborted but phase is Degraded
			assert.False(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
		})
}

// TestRolloutPluginTimeoutAbort tests spec.timeoutSeconds exceeded with abort enabled.
func TestRolloutPluginTimeoutAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-deadline-abort
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-deadline-abort
  plugin:
    name: argoproj/statefulset
  timeoutSeconds: 5
  timeoutAbort: true
  strategy:
    canary:
      steps:
      - setWeight: 50
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-deadline-abort
spec:
  serviceName: rp-deadline-abort
  replicas: 2
  selector:
    matchLabels:
      app: rp-deadline-abort
  template:
    metadata:
      labels:
        app: rp-deadline-abort
    spec:
      # Deliberately keep the default 30s termination grace period here (unlike every other
      # StatefulSet fixture in this file): this test's timeoutSeconds: 5 must expire before the
      # single setWeight step can possibly converge, or the rollout completes normally instead
      # of exercising the timeout path. A fast pod replacement would race the deadline check.
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		// Degraded fires as soon as the timeout condition is set, before the StatefulSet abort
		// (which rolls back one pod per reconcile) has necessarily finished — wait for it
		// explicitly rather than asserting immediately.
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Aborted
		}, "status.aborted=true", 60*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted, "Should be aborted due to timeoutAbort")
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
		})
}

// Validation Tests

// TestRolloutPluginInvalidSpecMissingStrategy tests InvalidSpec condition for missing strategy.
func TestRolloutPluginInvalidSpecMissingStrategy(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-invalid-strategy
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-invalid-strategy
  plugin:
    name: argoproj/statefulset
  strategy: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-invalid-strategy
spec:
  serviceName: rp-invalid-strategy
  replicas: 1
  selector:
    matchLabels:
      app: rp-invalid-strategy
  template:
    metadata:
      labels:
        app: rp-invalid-strategy
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionInvalidSpec {
					return true
				}
			}
			return false
		}, "InvalidSpec", 60*time.Second).
		Then().
		ExpectRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec)
}

// TestRolloutPluginInvalidSpecPluginNotFound tests InvalidSpec for a nonexistent plugin.
func TestRolloutPluginInvalidSpecPluginNotFound(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-invalid-plugin
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-invalid-plugin
  plugin:
    name: nonexistent-plugin
  strategy:
    canary:
      steps:
      - setWeight: 50
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-invalid-plugin
spec:
  serviceName: rp-invalid-plugin
  replicas: 1
  selector:
    matchLabels:
      app: rp-invalid-plugin
  template:
    metadata:
      labels:
        app: rp-invalid-plugin
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionInvalidSpec {
					return true
				}
			}
			return false
		}, "InvalidSpec", 60*time.Second).
		Then().
		ExpectRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec)
}

// TestRolloutPluginInvalidSpecFix tests that fixing an invalid spec removes the InvalidSpec condition.
func TestRolloutPluginInvalidSpecFix(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-invalid-fix
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-invalid-fix
  plugin:
    name: argoproj/statefulset
  strategy: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-invalid-fix
spec:
  serviceName: rp-invalid-fix
  replicas: 1
  selector:
    matchLabels:
      app: rp-invalid-fix
  template:
    metadata:
      labels:
        app: rp-invalid-fix
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionInvalidSpec {
					return true
				}
			}
			return false
		}, "InvalidSpec", 60*time.Second).
		Then().
		ExpectRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec).
		When().
		// Fix the spec by adding a proper canary strategy
		PatchRolloutPluginSpec(`
spec:
  strategy:
    canary:
      steps:
      - setWeight: 50
`).
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionInvalidSpec {
					return false
				}
			}
			return true
		}, "InvalidSpecRemoved", 60*time.Second).
		Then().
		ExpectNoRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec)
}

// TestRolloutPluginInvalidSpecRejectedByPlugin tests that a spec rejected by the plugin's Validate
// (the built-in StatefulSet plugin defines no plugin.config) is marked InvalidSpec with the plugin's
// reason, and that removing the config clears the condition and lets the rollout become Healthy.
func TestRolloutPluginInvalidSpecRejectedByPlugin(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-plugin-rejects
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-plugin-rejects
  plugin:
    name: argoproj/statefulset
    config:
      maxSurge: 2
  strategy:
    canary:
      steps:
      - setWeight: 50
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-plugin-rejects
spec:
  serviceName: rp-plugin-rejects
  replicas: 1
  selector:
    matchLabels:
      app: rp-plugin-rejects
  template:
    metadata:
      labels:
        app: rp-plugin-rejects
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec) != nil
		}, "InvalidSpec", 60*time.Second).
		Then().
		ExpectRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec).
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			cond := conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec)
			assert.Equal(s.T(), conditions.RolloutPluginInvalidSpecReason, cond.Reason)
			assert.Contains(s.T(), cond.Message, "Plugin 'argoproj/statefulset' rejected the spec")
			assert.Contains(s.T(), cond.Message, "spec.plugin.config is not supported by the statefulset plugin")
			assert.NotEqual(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		}).
		When().
		PatchRolloutPluginSpec(`
spec:
  plugin:
    config: null
`).
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec) == nil
		}, "InvalidSpecRemoved", 60*time.Second).
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 120*time.Second).
		Then().
		ExpectNoRolloutPluginCondition(rov1.RolloutPluginConditionInvalidSpec)
}

// Analysis Tests

// TestRolloutPluginBackgroundAnalysisSuccess tests successful background analysis.
func TestRolloutPluginBackgroundAnalysisSuccess(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-bg-analysis-ok
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-bg-analysis-ok
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      analysis:
        templates:
        - templateName: rp-web-background
        startingStep: 0
        args:
        - name: url-val
          value: "https://dns.google/resolve?name=google.com"
      steps:
      - setWeight: 50
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-bg-analysis-ok
spec:
  serviceName: rp-bg-analysis-ok
  replicas: 2
  selector:
    matchLabels:
      app: rp-bg-analysis-ok
  template:
    metadata:
      labels:
        app: rp-bg-analysis-ok
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		Then().
		ExpectRolloutPluginAnalysisRunCount(0).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		ExpectRolloutPluginAnalysisRunCount(1).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		WaitForRolloutPluginBackgroundAnalysisRunPhase("Successful").
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		})
}

// TestRolloutPluginBackgroundAnalysisFail tests that a failed background analysis aborts the rollout.
func TestRolloutPluginBackgroundAnalysisFail(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-bg-analysis-fail
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-bg-analysis-fail
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      analysis:
        templates:
        - templateName: rp-web-background-fail
        startingStep: 0
        args:
        - name: url-val
          value: "https://dns.google/resolve?name=google.com"
      steps:
      - setWeight: 50
      - pause: {duration: 300s}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-bg-analysis-fail
spec:
  serviceName: rp-bg-analysis-fail
  replicas: 2
  selector:
    matchLabels:
      app: rp-bg-analysis-fail
  template:
    metadata:
      labels:
        app: rp-bg-analysis-fail
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginBackgroundAnalysisRunPhase("Failed").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
		})
}

// TestRolloutPluginInlineAnalysisSuccess tests successful inline (step) analysis.
func TestRolloutPluginInlineAnalysisSuccess(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-inline-ok
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-inline-ok
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      steps:
      - setWeight: 50
      - analysis:
          templates:
          - templateName: rp-sleep-job
          args:
          - name: exit-code
            value: "0"
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-inline-ok
spec:
  serviceName: rp-inline-ok
  replicas: 2
  selector:
    matchLabels:
      app: rp-inline-ok
  template:
    metadata:
      labels:
        app: rp-inline-ok
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForRolloutPluginInlineAnalysisRunPhase("Successful").
		WaitForRolloutPluginCanaryStepIndex(2, 300*time.Second).
		Then().
		ExpectRolloutPluginAnalysisRunCount(1).
		ExpectRolloutPluginStatus(rov1.RolloutPluginPhasePaused).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginInlineAnalysisFail tests that a failed inline analysis aborts the rollout.
func TestRolloutPluginInlineAnalysisFail(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-inline-fail
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-inline-fail
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      steps:
      - setWeight: 50
      - analysis:
          templates:
          - templateName: rp-sleep-job
          args:
          - name: exit-code
            value: "1"
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-inline-fail
spec:
  serviceName: rp-inline-fail
  replicas: 2
  selector:
    matchLabels:
      app: rp-inline-fail
  template:
    metadata:
      labels:
        app: rp-inline-fail
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForRolloutPluginInlineAnalysisRunPhase("Failed").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		// Degraded fires as soon as the analysis-failure condition is set, before the
		// StatefulSet abort (which rolls back one pod per reconcile) has necessarily finished
		// — wait for it explicitly rather than asserting immediately.
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Aborted
		}, "status.aborted=true", 60*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.True(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhaseDegraded, rp.Status.Phase)
		})
}

// TestRolloutPluginAnalysisRunOwnership tests that AnalysisRuns are owned by the RolloutPlugin.
func TestRolloutPluginAnalysisRunOwnership(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-ar-ownership
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-ar-ownership
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      analysis:
        templates:
        - templateName: rp-web-background
        startingStep: 0
        args:
        - name: url-val
          value: "https://dns.google/resolve?name=google.com"
      steps:
      - setWeight: 50
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-ar-ownership
spec:
  serviceName: rp-ar-ownership
  replicas: 2
  selector:
    matchLabels:
      app: rp-ar-ownership
  template:
    metadata:
      labels:
        app: rp-ar-ownership
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		ExpectRolloutPluginAnalysisRunCount(1).
		Assert(func(t *fixtures.Then) {
			aruns := t.GetRolloutPluginAnalysisRuns()
			rp := t.GetRolloutPlugin()
			for _, ar := range aruns.Items {
				ownerRef := ar.OwnerReferences
				assert.Len(s.T(), ownerRef, 1)
				assert.Equal(s.T(), rp.Name, ownerRef[0].Name)
				assert.Equal(s.T(), "RolloutPlugin", ownerRef[0].Kind)
			}
		})
}

// TestRolloutPluginInlineAnalysisInconclusive tests that an inconclusive inline analysis pauses
// the rollout with PauseReasonInconclusiveAnalysis instead of aborting it.
func TestRolloutPluginInlineAnalysisInconclusive(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-inline-inconclusive
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-inline-inconclusive
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      steps:
      - setWeight: 50
      - analysis:
          templates:
          - templateName: rp-web-background-inconclusive
          args:
          - name: url-val
            value: "https://dns.google/resolve?name=google.com"
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-inline-inconclusive
spec:
  serviceName: rp-inline-inconclusive
  replicas: 2
  selector:
    matchLabels:
      app: rp-inline-inconclusive
  template:
    metadata:
      labels:
        app: rp-inline-inconclusive
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForRolloutPluginInlineAnalysisRunPhase("Inconclusive").
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhasePaused, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted, "rollout should not be aborted on inconclusive")
			assert.True(s.T(), rp.Status.ControllerPause, "rollout should be controller-paused")
			foundInconclusivePause := false
			for _, pc := range rp.Status.PauseConditions {
				if pc.Reason == rov1.PauseReasonInconclusiveAnalysis {
					foundInconclusivePause = true
					break
				}
			}
			assert.True(s.T(), foundInconclusivePause, "expected PauseReasonInconclusiveAnalysis pause condition")
		})
}

// TestRolloutPluginStepAnalysisRunLabels tests that step AnalysisRuns get the correct
// RolloutCanaryStepIndexLabel, RolloutTypeLabel and revision label and annotation.
func TestRolloutPluginStepAnalysisRunLabels(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-step-labels
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-step-labels
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      steps:
      - setWeight: 50
      - analysis:
          templates:
          - templateName: rp-sleep-job
          args:
          - name: exit-code
            value: "0"
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-step-labels
spec:
  serviceName: rp-step-labels
  replicas: 2
  selector:
    matchLabels:
      app: rp-step-labels
  template:
    metadata:
      labels:
        app: rp-step-labels
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForRolloutPluginInlineAnalysisRunPhase("Successful").
		WaitForRolloutPluginCanaryStepIndex(2, 300*time.Second).
		Then().
		ExpectRolloutPluginAnalysisRunCount(1).
		Assert(func(t *fixtures.Then) {
			revision := t.GetRolloutPlugin().Status.UpdatedRevision
			aruns := t.GetRolloutPluginAnalysisRuns()
			for _, ar := range aruns.Items {
				assert.Equal(s.T(), rov1.RolloutTypeStepLabel, ar.Labels[rov1.RolloutTypeLabel],
					"AnalysisRun should have RolloutTypeLabel=Step")
				stepIdx, ok := ar.Labels[rov1.RolloutCanaryStepIndexLabel]
				assert.True(s.T(), ok, "AnalysisRun should have RolloutCanaryStepIndexLabel")
				assert.Equal(s.T(), strconv.Itoa(1), stepIdx,
					"step-index label should match the analysis step index")
				assert.Equal(s.T(), analysisutil.RolloutPluginRevisionLabelValue(revision), ar.Labels[rov1.RolloutPluginRevisionLabel],
					"revision label should hold the hashed revision")
				assert.Equal(s.T(), revision, ar.Annotations[rov1.RolloutPluginRevisionAnnotation],
					"revision annotation should hold the full revision")
			}
		})
}

// Conditions Tests

// TestRolloutPluginConditions tests that proper conditions are set during lifecycle.
func TestRolloutPluginConditions(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Sleep(5*time.Second). // Wait for Paused condition to be set on next reconcile
		Then().
		// During pause, should have Paused condition with Status=True
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			var hasPausedTrue bool
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionPaused && cond.Status == corev1.ConditionTrue {
					hasPausedTrue = true
				}
			}
			assert.True(s.T(), hasPausedTrue, "Should have Paused condition with Status=True")
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Sleep(5 * time.Second). // Wait for conditions to update after promotion
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			for _, cond := range rp.Status.Conditions {
				if cond.Type == rov1.RolloutPluginConditionPaused {
					assert.Equal(s.T(), corev1.ConditionFalse, cond.Status,
						"Paused condition should be False after completion")
				}
			}
		})
}

// Event Tests

// TestRolloutPluginEvents tests that events are recorded during rollout lifecycle.
func TestRolloutPluginEvents(t *testing.T) {
	s := newRolloutPluginTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.Given().
		StartEventWatch(ctx).
		RolloutPluginObjects(rpCanary2Replicas).
		SetRolloutPluginSteps(`
- setWeight: 50
- pause: {}`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		WaitForRolloutPluginEvent(conditions.RolloutPluginCompletedReason).
		Then().
		Assert(func(t *fixtures.Then) {
			reasons := t.GetRolloutPluginEventReasons()
			assert.NotEmpty(s.T(), reasons, "Should have recorded events")
			assert.Contains(s.T(), reasons, conditions.RolloutPluginProgressingReason, "Should have RolloutPluginProgressing event")
			assert.Contains(s.T(), reasons, conditions.RolloutPluginPausedReason, "Should have RolloutPluginPaused event")
			assert.Contains(s.T(), reasons, conditions.RolloutPluginCompletedReason, "Should have RolloutPluginCompleted event")
			// Verify event ordering: Progressing → Paused → Completed should appear as a subsequence
			expectedSeq := []string{conditions.RolloutPluginProgressingReason, conditions.RolloutPluginPausedReason, conditions.RolloutPluginCompletedReason}
			i := 0
			for _, r := range reasons {
				if i < len(expectedSeq) && r == expectedSeq[i] {
					i++
				}
			}
			assert.Equal(s.T(), len(expectedSeq), i,
				"Events should appear in order: Progressing → Paused → Completed, got: %v", reasons)
		})
}

// TestRolloutPluginAbortEvent tests that an abort event is recorded.
func TestRolloutPluginAbortEvent(t *testing.T) {
	s := newRolloutPluginTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.Given().
		StartEventWatch(ctx).
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		WaitForRolloutPluginEvent(conditions.RolloutPluginAbortedReason).
		Then().
		Assert(func(t *fixtures.Then) {
			reasons := t.GetRolloutPluginEventReasons()
			assert.Contains(s.T(), reasons, conditions.RolloutPluginAbortedReason, "Should have RolloutPluginAborted event")
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// Status Field Tests

// TestRolloutPluginStatusFields tests that all key status fields are properly set.
func TestRolloutPluginStatusFields(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			// Verify all key fields are populated after initial deploy
			assert.NotEmpty(s.T(), rp.Status.StableRevision, "StableRevision should be set")
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision, "Revisions should match when healthy")
			assert.Greater(s.T(), rp.Status.ObservedGeneration, int64(0), "ObservedGeneration should be > 0")
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
			assert.False(s.T(), rp.Status.Aborted)
			assert.False(s.T(), rp.Status.ControllerPause)
			assert.Equal(s.T(), int32(0), rp.Status.RestartCount)
		}).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			// During canary, verify mid-rollout fields
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
			assert.NotEqual(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision, "Revisions should differ during rollout")
			assert.True(s.T(), rp.Status.ControllerPause)
			assert.True(s.T(), len(rp.Status.PauseConditions) > 0)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginObservedGeneration tests that ObservedGeneration is updated on spec changes.
func TestRolloutPluginObservedGeneration(t *testing.T) {
	s := newRolloutPluginTest(t)
	var initialGen int64
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			initialGen = rp.Generation
			assert.Equal(s.T(), rp.Generation, rp.Status.ObservedGeneration, "ObservedGeneration should match Generation after initial deploy")
		}).
		When().
		// Spec change: pause triggers a new generation
		PauseRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhasePaused, 60*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Greater(s.T(), rp.Generation, initialGen, "Generation should increment after spec change")
			assert.Equal(s.T(), rp.Generation, rp.Status.ObservedGeneration, "ObservedGeneration should catch up to new Generation")
		}).
		When().
		ResumeRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// Timed Pause Step Tests

// TestRolloutPluginTimedPause tests that timed pause steps auto-advance.
func TestRolloutPluginTimedPause(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {duration: 5s}
- setWeight: 100`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		// Should auto-advance past the 5s timed pause and complete
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhaseHealthy, rp.Status.Phase)
		})
}

// StatefulSet Partition Tests

// TestRolloutPluginStatefulSetPartition tests that partition is set correctly during canary.
func TestRolloutPluginStatefulSetPartition(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		// With 4 replicas and 50% weight, partition should allow 2 pods to update
		Assert(func(t *fixtures.Then) {
			sts := t.GetStatefulSet()
			var partition int32
			if sts.Spec.UpdateStrategy.RollingUpdate != nil && sts.Spec.UpdateStrategy.RollingUpdate.Partition != nil {
				partition = *sts.Spec.UpdateStrategy.RollingUpdate.Partition
			}
			// Partition should be set to limit canary to 50%
			assert.True(s.T(), partition == 2,
				"Partition should be 2 for 50%% weight with 4 replicas, got %d", partition)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		// After completion the partition is blocked again, so the next template change waits for
		// the controller instead of rolling out on its own.
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginNoStepsBlocksPartition tests that a canary without steps promotes the new
// revision and blocks the partition again once every pod has converged.
func TestRolloutPluginNoStepsBlocksPartition(t *testing.T) {
	s := newRolloutPluginTest(t)
	var stableRevision string
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas).
		When().
		Then().
		Assert(func(t *fixtures.Then) {
			stableRevision = t.GetRolloutPlugin().Status.StableRevision
		}).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Phase == rov1.RolloutPluginPhaseHealthy && rp.Status.StableRevision != stableRevision &&
				rp.Status.StableRevision == rp.Status.UpdatedRevision
		}, "healthy on the new revision", 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			sts := t.GetStatefulSet()
			assert.Equal(s.T(), sts.Status.UpdateRevision, sts.Status.CurrentRevision)
			assert.Equal(s.T(), int32(2), sts.Status.UpdatedReplicas)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginDeletionReleasesPartition tests that deleting a RolloutPlugin mid-rollout
// removes the partition the plugin alone owned, so the StatefulSet's rolling update finishes the
// rollout.
func TestRolloutPluginDeletionReleasesPartition(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		ExpectStatefulSetPartition(2).
		Assert(func(t *fixtures.Then) {
			assert.Contains(s.T(), t.GetRolloutPlugin().Finalizers, rolloutplugin.DeletionCleanupFinalizer)
			assert.True(s.T(), pluginOwnsStatefulSetFields(t.GetStatefulSet()), "plugin should own the partition mid-rollout")
		}).
		When().
		DeleteRolloutPlugin().
		Then().
		ExpectStatefulSetPartition(0).
		Assert(func(t *fixtures.Then) {
			assert.False(s.T(), pluginOwnsStatefulSetFields(t.GetStatefulSet()), "plugin should no longer own any StatefulSet field")
			assert.NotContains(s.T(), t.GetStatefulSet().Annotations, statefulset.PartitionAnnotation, "the plugin's annotation should be gone with its partition")
			assert.Eventually(s.T(), func() bool {
				sts := t.GetStatefulSet()
				return sts.Status.UpdatedReplicas == 4 && sts.Status.CurrentRevision == sts.Status.UpdateRevision
			}, 300*time.Second, 2*time.Second, "the StatefulSet's rolling update should finish the rollout")
		})
}

// TestRolloutPluginDeletionKeepsSharedPartition tests that deleting a RolloutPlugin keeps a
// partition another manager also applied, and drops only the plugin's ownership, so that manager
// can then apply its own value without a conflict.
func TestRolloutPluginDeletionKeepsSharedPartition(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		ApplyStatefulSetPartition(2, "rp-e2e-user").
		DeleteRolloutPlugin().
		Then().
		ExpectStatefulSetPartition(2).
		Assert(func(t *fixtures.Then) {
			sts := t.GetStatefulSet()
			assert.False(s.T(), pluginOwnsStatefulSetFields(sts), "plugin should no longer own any StatefulSet field")
			assert.NotContains(s.T(), sts.Annotations, statefulset.PartitionAnnotation, "the plugin's annotation, which it alone owned, should be gone")
			assert.Equal(s.T(), int32(2), sts.Status.UpdatedReplicas, "deletion should not move any pod")
		}).
		When().
		ApplyStatefulSetPartition(0, "rp-e2e-user").
		Then().
		ExpectStatefulSetPartition(0)
}

func pluginOwnsStatefulSetFields(sts *appsv1.StatefulSet) bool {
	return slices.ContainsFunc(sts.ManagedFields, func(e metav1.ManagedFieldsEntry) bool {
		return e.Manager == statefulset.FieldManager
	})
}

// TestRolloutPluginRevertToStable tests that reverting the StatefulSet to the stable template
// mid-canary rolls the canary pods back right away instead of running the steps again.
func TestRolloutPluginRevertToStable(t *testing.T) {
	s := newRolloutPluginTest(t)
	var stableRevision string
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		Then().
		Assert(func(t *fixtures.Then) {
			stableRevision = t.GetRolloutPlugin().Status.StableRevision
		}).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:latest").
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Phase == rov1.RolloutPluginPhaseHealthy && rp.Status.UpdatedRevision == stableRevision
		}, "healthy on the stable revision", 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), stableRevision, rp.Status.StableRevision)
			assert.False(s.T(), rp.Status.Aborted)
			sts := t.GetStatefulSet()
			assert.Equal(s.T(), stableRevision, sts.Status.CurrentRevision)
			assert.Equal(s.T(), stableRevision, sts.Status.UpdateRevision)
			assert.Equal(s.T(), int32(4), sts.Status.UpdatedReplicas)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginPromoteFullAfterAbort tests that promoteFull resumes an aborted rollout and
// promotes the canary revision to every pod.
func TestRolloutPluginPromoteFullAfterAbort(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		AbortRolloutPlugin().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.Aborted
		}, "status.aborted=true", 300*time.Second).
		PromoteRolloutPluginFull().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted)
			assert.Empty(s.T(), rp.Status.AbortedRevision)
			assert.False(s.T(), rp.Status.PromoteFull)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
			sts := t.GetStatefulSet()
			assert.Equal(s.T(), "quay.io/prometheus/busybox:glibc", sts.Spec.Template.Spec.Containers[0].Image)
			assert.Equal(s.T(), sts.Status.UpdateRevision, sts.Status.CurrentRevision)
			assert.Equal(s.T(), int32(2), sts.Status.UpdatedReplicas)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginAbortIgnoredWhenFullyUpdated tests that an abort requested once every pod
// already runs the canary revision is ignored with a warning event, since there is no stable pod
// left to roll back to.
func TestRolloutPluginAbortIgnoredWhenFullyUpdated(t *testing.T) {
	s := newRolloutPluginTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.Given().
		StartEventWatch(ctx).
		HealthyRolloutPlugin(rpCanary2Replicas, `
- setWeight: 100
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			// The StatefulSet reports the new revision as current once every pod is updated and Ready.
			assert.Eventually(s.T(), func() bool {
				sts := t.GetStatefulSet()
				return sts.Status.CurrentRevision == sts.Status.UpdateRevision
			}, 60*time.Second, time.Second)
		}).
		When().
		AbortRolloutPlugin().
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return !rp.Status.Abort
		}, "status.abort=false", 60*time.Second).
		Sleep(2*time.Second).
		WaitForRolloutPluginEvent(conditions.RolloutPluginAbortIgnoredReason).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.False(s.T(), rp.Status.Aborted)
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
			assert.Contains(s.T(), t.GetRolloutPluginEventReasons(), conditions.RolloutPluginAbortIgnoredReason)
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginStepsChangedMidRollout tests that editing the canary steps during a rollout
// restarts it from the first of the new steps, including when the current step index is past the
// end of the new steps.
func TestRolloutPluginStepsChangedMidRollout(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 25
- pause: {}
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		PromoteRolloutPlugin().
		WaitForRolloutPluginCanaryStepIndex(3, 300*time.Second).
		WaitForStatefulSetPartition(2).
		PatchRolloutPluginSpec(`
spec:
  strategy:
    canary:
      steps:
      - setWeight: 75
      - pause: {}`).
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForStatefulSetPartition(1).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.Equal(s.T(), rov1.RolloutPluginPhasePaused, rp.Status.Phase)
			assert.NotEqual(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision, "the rollout must not have been promoted")
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second)
}

// TestRolloutPluginScaleDuringCanary tests that scaling the StatefulSet while paused at a step
// keeps the canary at the step's weight of the new replica count.
func TestRolloutPluginScaleDuringCanary(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		HealthyRolloutPlugin(rpCanary4Replicas, `
- setWeight: 50
- pause: {}`).
		When().
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForStatefulSetPartition(2).
		ScaleStatefulSet(6).
		// 50% of 6 replicas is 3 canary pods: ordinals 3-5.
		WaitForStatefulSetPartition(3, 120*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			assert.Eventually(s.T(), func() bool {
				sts := t.GetStatefulSet()
				return sts.Status.UpdatedReplicas == 3 && sts.Status.ReadyReplicas == 6
			}, 120*time.Second, time.Second, "3 of 6 pods on the canary revision")
		}).
		When().
		PromoteRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy, 300*time.Second).
		Then().
		Assert(func(t *fixtures.Then) {
			sts := t.GetStatefulSet()
			assert.Equal(s.T(), int32(6), sts.Status.UpdatedReplicas)
			assert.Equal(s.T(), sts.Status.UpdateRevision, sts.Status.CurrentRevision)
		}).
		ExpectStatefulSetPartition(rpBlockedPartition)
}

// TestRolloutPluginAbortTerminatesAnalysis tests that an abort terminates the running background
// AnalysisRun (an indefinite one here) instead of leaving it running after the rollout is aborted.
func TestRolloutPluginAbortTerminatesAnalysis(t *testing.T) {
	s := newRolloutPluginTest(t)
	s.Given().
		RolloutPluginObjects(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: rp-abort-analysis
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-abort-analysis
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      analysis:
        templates:
        - templateName: rp-web-background
      steps:
      - setWeight: 50
      - pause: {}
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: rp-abort-analysis
spec:
  serviceName: rp-abort-analysis
  replicas: 2
  selector:
    matchLabels:
      app: rp-abort-analysis
  template:
    metadata:
      labels:
        app: rp-abort-analysis
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - name: busybox
        image: quay.io/prometheus/busybox:latest
        command: ["/bin/sh", "-c", "while true; do sleep 30; done"]
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1, 300*time.Second).
		WaitForRolloutPluginBackgroundAnalysisRunPhase("Running").
		AbortRolloutPlugin().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded, 300*time.Second).
		Then().
		ExpectRolloutPluginAnalysisRunCount(1).
		Assert(func(t *fixtures.Then) {
			for _, ar := range t.GetRolloutPluginAnalysisRuns().Items {
				assert.True(s.T(), ar.Spec.Terminate, "AnalysisRun %s should be terminated by the abort", ar.Name)
			}
		})
}
