//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/controller"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// These tests are about the rollout controller itself: what it does with a
// Rollout that is being deleted, that is invalid, whose first status write
// fails, whose ReplicaSet it did not name, and so on. They stand for unit
// tests of the rollout package that went through the whole controller on a
// fake clientset; which test stands for which is in
// test/migration-ledger.yaml, and where the scenarios come from is
// test/migration-reports/rollout/survey-controller-and-the-rest.md.

func newRolloutControllerTest(t *testing.T) *fixtures.Test {
	return fixtures.New(t)
}

// rcRollout is the manifest of a Rollout of nginx pods with the label
// app: <name>. spec is the YAML of the rest of its spec, such as replicas and
// the strategy; podSpec is more YAML for the spec of its pods.
func rcRollout(name, spec, podSpec string) string {
	return fmt.Sprintf(`
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: %[1]s
spec:%[2]s
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
    spec:%[3]s
      containers:
      - name: main
        image: nginx:1.19-alpine
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`, name, indentLines(spec, 2), indentLines(podSpec, 6))
}

// rcReplicaSet is the manifest of a ReplicaSet of one nginx pod, the same pod
// as that of rcRollout. labels is the YAML of the labels of the ReplicaSet,
// of its selector and of its pods.
func rcReplicaSet(name, labels string) string {
	return fmt.Sprintf(`
---
apiVersion: apps/v1
kind: ReplicaSet
metadata:
  name: %[1]s
  labels:%[2]s
spec:
  replicas: 1
  selector:
    matchLabels:%[3]s
  template:
    metadata:
      labels:%[4]s
    spec:
      containers:
      - name: main
        image: nginx:1.19-alpine
        resources:
          requests:
            memory: 16Mi
            cpu: 1m
`, name, indentLines(labels, 4), indentLines(labels, 6), indentLines(labels, 8))
}

// rcInvalidSpec is the InvalidSpec condition of the Rollout, or nil.
func rcInvalidSpec(ro *rov1.Rollout) *rov1.RolloutCondition {
	return conditions.GetRolloutCondition(ro.Status, rov1.InvalidSpec)
}

// rcObserved reports whether the status of the Rollout is about its spec as
// it is now.
func rcObserved(ro *rov1.Rollout) bool {
	return ro.Status.ObservedGeneration == strconv.FormatInt(ro.Generation, 10)
}

// rcLogLines counts the lines of the controller's log about the test's
// namespace that have the text.
func rcLogLines(s *fixtures.Test, text string) int {
	count := 0
	for _, line := range s.ControllerLog() {
		if strings.Contains(line, text) {
			count++
		}
	}
	return count
}

// rcPodUIDs is the pods of the Rollout as a string of their names and UIDs:
// it changes when a pod is replaced.
func rcPodUIDs(w *fixtures.When) string {
	var sb strings.Builder
	for _, pod := range w.RolloutPods() {
		fmt.Fprintf(&sb, "%s/%s ", pod.Name, pod.UID)
	}
	return sb.String()
}

// rcReplicaSetNames is the names of the ReplicaSets in the test's namespace.
func rcReplicaSetNames(s *fixtures.Test) []string {
	var names []string
	for _, rs := range s.NamespaceReplicaSets() {
		names = append(names, rs.Name)
	}
	return names
}

// TestRolloutBeingDeletedIsLeftAlone: a Rollout that is marked for deletion
// is not reconciled. A finalizer keeps it around after it is deleted; its
// size and its pod template are changed then, and after that its strategy is
// taken away, which would make it invalid. The controller looks at it each
// time, says in its log that it leaves it alone, and writes nothing: no
// ReplicaSet is made or scaled, and no InvalidSpec condition appears, so the
// check for a deletion comes before the validation.
func TestRolloutBeingDeletedIsLeftAlone(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	const name = "rc-deleting"
	const leftAlone = "No reconciliation as rollout marked for deletion"
	g := s.Given()
	g.ReleaseRolloutOnCleanup(name)
	w := g.RolloutObjects(strings.Replace(
		rcRollout(name, "replicas: 1\nstrategy:\n  canary: {}", ""),
		"  name: "+name, "  name: "+name+"\n  finalizers: [e2e.argoproj.io/hold]", 1)).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")

	require.Equal(t, []string{"e2e.argoproj.io/hold"}, w.GetRollout().Finalizers, "without the finalizer the Rollout would just be gone")
	before := s.NamespaceReplicaSets()
	require.Len(t, before, 1)

	w.DeleteRollout().
		WaitFor("the Rollout to be marked for deletion", func(w *fixtures.When) bool {
			return w.GetRollout().DeletionTimestamp != nil
		}).
		WaitFor("the controller to look at the Rollout that is being deleted", func(w *fixtures.When) bool {
			return rcLogLines(s, leftAlone) > 0
		})

	// Another size and another pod template: a Rollout that is reconciled
	// gets a second ReplicaSet for these, and more pods.
	looks, writes := rcLogLines(s, leftAlone), len(s.ControllerWrites())
	w.UpdateSpec(`{"spec":{"replicas":3,"template":{"metadata":{"annotations":{"changed":"yes"}}}}}`).
		// The absence of writes below is not that of a controller that did
		// not look.
		WaitFor("the controller to look at the change", func(w *fixtures.When) bool {
			return rcLogLines(s, leftAlone) > looks
		}).
		Then().
		ExpectNoControllerWritesSince(writes, 5*time.Second)
	after := s.NamespaceReplicaSets()
	require.Len(t, after, 1)
	assert.Equal(t, before[0].UID, after[0].UID)
	assert.EqualValues(t, 1, *after[0].Spec.Replicas)

	// No strategy: a Rollout that is validated gets an InvalidSpec condition
	// for this.
	looks, writes = rcLogLines(s, leftAlone), len(s.ControllerWrites())
	w.UpdateSpec(`{"spec":{"strategy":{"canary":null}}}`).
		WaitFor("the controller to look at the Rollout without a strategy", func(w *fixtures.When) bool {
			return rcLogLines(s, leftAlone) > looks
		}).
		Then().
		ExpectNoControllerWritesSince(writes, 3*time.Second)
	ro := w.GetRollout()
	require.Nil(t, ro.Spec.Strategy.Canary, "the strategy was not taken away: the test has shown nothing")
	assert.Nil(t, rcInvalidSpec(ro))
	assert.Len(t, s.NamespaceReplicaSets(), 1)
}

// TestRolloutInvalidSpec: a Rollout whose spec is invalid, or that names
// something that is not there, says so in its status, with the field and the
// reason, and gets no ReplicaSet. The controller goes on retrying such a
// Rollout and does not write the condition again each time. When the reason
// changes the message follows, and when the reason is gone so is the
// condition.
func TestRolloutInvalidSpec(t *testing.T) {
	s := newRolloutControllerTest(t)
	const active, stable, canary = "rc-invalid-active", "rc-invalid-stable", "rc-invalid-canary"
	// The cluster-scoped name no other test uses.
	const clusterTemplate = "rc-invalid-no-such-cluster-template"
	// What the rows that are about something else refer to is there.
	s.ApplyManifests(plainService(active, "app: rc-invalid", "") + plainService(stable, "app: rc-invalid", "") + plainService(canary, "app: rc-invalid", ""))

	blueGreen := func(replicas int, fields string) string {
		return fmt.Sprintf("replicas: %d\nstrategy:\n  blueGreen:%s", replicas, indentLines(fields, 4))
	}
	canaryWith := func(fields string) string {
		return "replicas: 0\nstrategy:\n  canary:" + indentLines(fields, 4)
	}
	type invalidRollout struct {
		name     string
		manifest string
		// want is the message after `The Rollout "<name>" is invalid: `.
		want string
		// loosely is for a message whose exact text this test does not
		// know: it has to end with want and to have mentions in it.
		loosely  bool
		mentions string
		w        *fixtures.When
	}
	rows := []invalidRollout{
		{
			// This one has a pod to run once it is valid, at the end.
			name:     "rc-invalid-active-service",
			manifest: rcRollout("rc-invalid-active-service", blueGreen(1, "activeService: missing-active"), ""),
			want:     `spec.strategy.blueGreen.activeService: Invalid value: "missing-active": service "missing-active" not found`,
		},
		{
			name:     "rc-invalid-preview-service",
			manifest: rcRollout("rc-invalid-preview-service", blueGreen(0, "activeService: "+active+"\npreviewService: missing-preview"), ""),
			want:     `spec.strategy.blueGreen.previewService: Invalid value: "missing-preview": service "missing-preview" not found`,
		},
		{
			name: "rc-invalid-pre-promotion",
			manifest: rcRollout("rc-invalid-pre-promotion", blueGreen(0, "activeService: "+active+
				"\nprePromotionAnalysis:\n  templates:\n  - templateName: missing-template"), ""),
			want: `spec.strategy.blueGreen.prePromotionAnalysis.templates: Invalid value: "missing-template": AnalysisTemplate 'missing-template' not found`,
		},
		{
			name: "rc-invalid-post-promotion",
			manifest: rcRollout("rc-invalid-post-promotion", blueGreen(0, "activeService: "+active+
				"\npostPromotionAnalysis:\n  templates:\n  - templateName: missing-template"), ""),
			want: `spec.strategy.blueGreen.postPromotionAnalysis.templates: Invalid value: "missing-template": AnalysisTemplate 'missing-template' not found`,
		},
		{
			name:     "rc-invalid-background",
			manifest: rcRollout("rc-invalid-background", canaryWith("analysis:\n  templates:\n  - templateName: missing-template"), ""),
			want:     `spec.strategy.canary.analysis.templates: Invalid value: "missing-template": AnalysisTemplate 'missing-template' not found`,
		},
		{
			name: "rc-invalid-step",
			manifest: rcRollout("rc-invalid-step", canaryWith(
				"steps:\n- setWeight: 50\n- analysis:\n    templates:\n    - templateName: missing-template"), ""),
			want: `spec.strategy.canary.steps[1].analysis.templates: Invalid value: "missing-template": AnalysisTemplate 'missing-template' not found`,
		},
		{
			name: "rc-invalid-cluster-template",
			manifest: rcRollout("rc-invalid-cluster-template", canaryWith(
				"analysis:\n  templates:\n  - templateName: "+clusterTemplate+"\n    clusterScope: true"), ""),
			want: fmt.Sprintf(`spec.strategy.canary.analysis.templates: Invalid value: "%[1]s": ClusterAnalysisTemplate '%[1]s' not found`, clusterTemplate),
		},
		{
			name: "rc-invalid-alb-ingress",
			manifest: rcRollout("rc-invalid-alb-ingress", canaryWith(
				"stableService: "+stable+"\ncanaryService: "+canary+
					"\ntrafficRouting:\n  alb:\n    ingress: missing-ingress\n    servicePort: 80"), ""),
			want: `spec.strategy.canary.trafficRouting.alb.ingress: Invalid value: "missing-ingress": ingress.networking.k8s.io "missing-ingress" not found`,
		},
		{
			name:     "rc-invalid-no-strategy",
			manifest: rcRollout("rc-invalid-no-strategy", "replicas: 0", ""),
			want:     `spec.strategy.strategy: Required value: Rollout has missing field '.spec.strategy.canary or .spec.strategy.blueGreen'`,
		},
		{
			name: "rc-invalid-no-selector",
			manifest: strings.Replace(rcRollout("rc-invalid-no-selector", "replicas: 0\nstrategy:\n  canary: {}", ""),
				"  selector:\n    matchLabels:\n      app: rc-invalid-no-selector\n", "", 1),
			want: `spec.selector: Required value: Rollout has missing field '.spec.selector'`,
		},
		{
			// The workload a Rollout takes its template from is not there.
			// What the message says about it is whatever the cache answers.
			name: "rc-invalid-workload",
			manifest: `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: rc-invalid-workload
spec:
  replicas: 0
  workloadRef:
    apiVersion: apps/v1
    kind: Deployment
    name: rc-invalid-no-such-deployment
  strategy:
    canary: {}
`,
			want:     "not found",
			loosely:  true,
			mentions: "rc-invalid-no-such-deployment",
		},
		{
			// A kind the controller can take a template from, in a version
			// of its group that the API server does not serve. The message
			// is the API server's.
			name: "rc-invalid-workload-version",
			manifest: `
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata:
  name: rc-invalid-workload-version
spec:
  replicas: 0
  workloadRef:
    apiVersion: apps/v1beta2
    kind: Deployment
    name: rc-invalid-no-such-deployment
  strategy:
    canary: {}
`,
			want:    "the server could not find the requested resource",
			loosely: true,
		},
	}
	if s.IstioEnabled {
		// A VirtualService that is not there, alone and after one that is, and one that is there and
		// has no route of the name the Rollout gives.
		const vsvc = "rc-invalid-vsvc"
		s.ApplyManifests(istioVirtualService(vsvc, `
  - name: primary
    route:
    - destination:
        host: `+stable+`
      weight: 100
    - destination:
        host: `+canary+`
      weight: 0`))
		const routeVsvc, routeStable, routeCanary = "rc-invalid-route-vsvc", "rc-invalid-route-stable", "rc-invalid-route-canary"
		s.ApplyManifests(plainService(routeStable, "app: rc-invalid-istio-route", "") + plainService(routeCanary, "app: rc-invalid-istio-route", "") +
			istioVirtualService(routeVsvc, `
  - name: primary
    route:
    - destination:
        host: `+routeStable+`
      weight: 100
    - destination:
        host: `+routeCanary+`
      weight: 0`))
		istioWith := func(fields string) string {
			return canaryWith("stableService: " + stable + "\ncanaryService: " + canary + "\ntrafficRouting:\n  istio:" + indentLines(fields, 4))
		}
		rows = append(rows,
			invalidRollout{
				name:     "rc-invalid-istio-vsvc",
				manifest: rcRollout("rc-invalid-istio-vsvc", istioWith("virtualService:\n  name: missing-vsvc"), ""),
				want:     `spec.strategy.canary.trafficRouting.istio.virtualService.name: Invalid value: "missing-vsvc": virtualservices.networking.istio.io "missing-vsvc" not found`,
			},
			invalidRollout{
				name:     "rc-invalid-istio-vsvcs",
				manifest: rcRollout("rc-invalid-istio-vsvcs", istioWith("virtualServices:\n- name: "+vsvc+"\n  routes:\n  - primary\n- name: missing-vsvc"), ""),
				want:     `spec.strategy.canary.trafficRouting.istio.virtualServices.name: Invalid value: "missing-vsvc": virtualservices.networking.istio.io "missing-vsvc" not found`,
			},
			invalidRollout{
				// The Services of a Rollout are looked at before the routes of its VirtualService, so
				// this one has Services of its own, which select its pods.
				name: "rc-invalid-istio-route",
				manifest: rcRollout("rc-invalid-istio-route", canaryWith("stableService: "+routeStable+"\ncanaryService: "+routeCanary+
					"\ntrafficRouting:\n  istio:\n    virtualService:\n      name: "+routeVsvc+"\n      routes:\n      - route-not-found"), ""),
				want: `spec.strategy.canary.trafficRouting.istio.virtualService.name: Invalid value: "` + routeVsvc +
					`": Istio VirtualService has invalid HTTP routes. Error: HTTP Route 'route-not-found' is not found in the defined Virtual Service.`,
			},
		)
	}
	if s.AppMeshEnabled {
		// An App Mesh VirtualService that is not there, and one that is there whose VirtualRouter has
		// a route with three targets: the router that the controller looks up for the VirtualService
		// is what the validation of the Rollout is given.
		const meshVsvc, meshRouter = "rc-invalid-mesh-vsvc", "rc-invalid-mesh-of-vsvc"
		const meshStable, meshCanary = "rc-invalid-mesh-stable", "rc-invalid-mesh-canary"
		s.ApplyManifests(plainService(meshStable, "app: rc-invalid-mesh-router", "") + plainService(meshCanary, "app: rc-invalid-mesh-router", "") + fmt.Sprintf(`
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualService
metadata:
  name: %[1]s
spec:
  provider:
    virtualRouter:
      virtualRouterRef:
        name: %[2]s
---
apiVersion: appmesh.k8s.aws/v1beta2
kind: VirtualRouter
metadata:
  name: %[2]s
spec:
  routes:
  - name: primary
    httpRoute:
      match:
        prefix: /
      action:
        weightedTargets:
        - virtualNodeRef:
            name: one
          weight: 50
        - virtualNodeRef:
            name: two
          weight: 25
        - virtualNodeRef:
            name: three
          weight: 25
`, meshVsvc, meshRouter))
		meshWith := func(stableService, canaryService, vsvc string) string {
			return canaryWith("stableService: " + stableService + "\ncanaryService: " + canaryService +
				"\ntrafficRouting:\n  appMesh:\n    virtualService:\n      name: " + vsvc +
				"\n    virtualNodeGroup:\n      canaryVirtualNodeRef:\n        name: canary-node\n      stableVirtualNodeRef:\n        name: stable-node")
		}
		rows = append(rows,
			invalidRollout{
				name:     "rc-invalid-mesh-vsvc-missing",
				manifest: rcRollout("rc-invalid-mesh-vsvc-missing", meshWith(stable, canary, "missing-vsvc"), ""),
				want: `spec.strategy.canary.trafficRouting.appmesh.virtualService: Invalid value: "missing-vsvc.` + s.Namespace() +
					`": virtualservices.appmesh.k8s.aws "missing-vsvc" not found`,
			},
			invalidRollout{
				// The Services of a Rollout are looked at before its VirtualRouter, so this one has
				// Services of its own, which select its pods.
				name:     "rc-invalid-mesh-router",
				manifest: rcRollout("rc-invalid-mesh-router", meshWith(meshStable, meshCanary, meshVsvc), ""),
				want: `spec.routes[0].httpRoute.action.weightedTargets: Invalid value: "` + meshRouter +
					`": Invalid number of weightedTargets (3) for AppMesh virtual-router ` + meshRouter + ` and route primary, expected 2`,
			},
		)
	}
	for i := range rows {
		require.Contains(t, rows[i].manifest, "name: "+rows[i].name+"\n")
		if rows[i].name == "rc-invalid-no-selector" {
			require.NotContains(t, rows[i].manifest, "selector:", "the selector was not taken out of the manifest")
		}
		rows[i].w = s.Given().RolloutObjects(rows[i].manifest).When().ApplyManifests()
	}
	for _, row := range rows {
		row.w.WaitForRolloutCondition(func(ro *rov1.Rollout) bool { return rcInvalidSpec(ro) != nil }, "InvalidSpec")
	}
	for _, row := range rows {
		ro := row.w.GetRollout()
		cond := rcInvalidSpec(ro)
		if !assert.NotNil(t, cond, "%s: the InvalidSpec condition is gone again", row.name) {
			continue
		}
		prefix := fmt.Sprintf("The Rollout %q is invalid: ", row.name)
		if row.loosely {
			assert.True(t, strings.HasPrefix(cond.Message, prefix) && strings.HasSuffix(cond.Message, row.want), "%s: %s", row.name, cond.Message)
			assert.Greater(t, len(cond.Message), len(prefix), "%s: the message does not say what is wrong", row.name)
			assert.Contains(t, cond.Message, row.mentions, row.name)
			t.Logf("%s: %s", row.name, cond.Message)
		} else {
			assert.Equal(t, prefix+row.want, cond.Message, row.name)
		}
		assert.Equal(t, corev1.ConditionTrue, cond.Status, row.name)
		assert.Equal(t, conditions.InvalidSpecReason, cond.Reason, row.name)
		assert.Equal(t, rov1.RolloutPhaseDegraded, ro.Status.Phase, row.name)
		assert.Equal(t, string(rov1.InvalidSpec)+": "+cond.Message, ro.Status.Message, row.name)
		assert.True(t, rcObserved(ro), "%s: the status is not about the spec as it is", row.name)
	}
	assert.Empty(t, rcReplicaSetNames(s), "an invalid Rollout got a ReplicaSet")

	// The controller tries an invalid Rollout again and again, ten seconds
	// apart at most; the one whose workload is missing is tried every
	// twenty. In twelve seconds each of the others is tried once more at
	// least, and none of them is written to.
	rows[0].w.WaitForUnchanged("the invalid Rollouts", 12*time.Second, func(*fixtures.When) string {
		var versions []string
		for _, row := range rows {
			versions = append(versions, row.w.GetRollout().ResourceVersion)
		}
		return strings.Join(versions, " ")
	})

	// Invalid for another reason: the message follows, and there is still
	// one condition.
	first := rows[0]
	otherReason := fmt.Sprintf(`The Rollout %q is invalid: spec.strategy.blueGreen.activeService: Invalid value: "missing-too": service "missing-too" not found`, first.name)
	first.w.UpdateSpec(`{"spec":{"strategy":{"blueGreen":{"activeService":"missing-too"}}}}`).
		WaitForRolloutCondition(func(ro *rov1.Rollout) bool {
			cond := rcInvalidSpec(ro)
			return cond != nil && cond.Message == otherReason
		}, "InvalidSpec for the other Service")
	ro := first.w.GetRollout()
	invalid := 0
	for _, cond := range ro.Status.Conditions {
		if cond.Type == rov1.InvalidSpec {
			invalid++
		}
	}
	assert.Equal(t, 1, invalid, "the condition was added and not replaced")
	assert.Equal(t, string(rov1.InvalidSpec)+": "+otherReason, ro.Status.Message)
	assert.Empty(t, rcReplicaSetNames(s))

	// The Service is made: the condition goes and the Rollout runs.
	s.ApplyManifests(plainService("missing-too", "app: "+first.name, ""))
	first.w.WaitForRolloutCondition(func(ro *rov1.Rollout) bool { return rcInvalidSpec(ro) == nil }, "no InvalidSpec").
		WaitForRolloutStatus("Healthy")
	assert.Len(t, rcReplicaSetNames(s), 1)
}

// The status of a Rollout that is invalid says so. When the write of that
// status fails, the sync ends in the error of the write, the Rollout is
// looked at again, and the condition is there once a write goes through.
func TestRolloutInvalidSpecIsWrittenAfterAStatusWriteThatFailed(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	const name = "rc-invalid-status-refused"
	fault := s.FailControllerCalls(fixtures.Fault{
		Verb: "patch", Resource: "rollouts", Subresource: "status", Name: name, Status: http.StatusInternalServerError, Times: 2,
	})
	w := s.Given().
		RolloutObjects(rcRollout(name, "replicas: 0\nstrategy:\n  blueGreen:\n    activeService: missing-active", "")).
		When().
		ApplyManifests().
		WaitFor("two writes of the status to fail", func(*fixtures.When) bool { return fault.Hits() == 2 }).
		WaitFor("the controller to say that a sync ended in the error of the write", func(*fixtures.When) bool {
			for _, line := range s.ControllerLog() {
				if strings.Contains(line, "injected by the e2e test") && strings.Contains(line, name) {
					return true
				}
			}
			return false
		}).
		WaitForRolloutCondition(func(ro *rov1.Rollout) bool { return rcInvalidSpec(ro) != nil }, "InvalidSpec")
	assert.Equal(t, 2, fault.Hits())
	ro := w.GetRollout()
	if cond := rcInvalidSpec(ro); assert.NotNil(t, cond) {
		assert.Equal(t, fmt.Sprintf("The Rollout %q is invalid: ", name)+
			`spec.strategy.blueGreen.activeService: Invalid value: "missing-active": service "missing-active" not found`, cond.Message)
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
	}
	assert.Equal(t, rov1.RolloutPhaseDegraded, ro.Status.Phase)
	assert.Empty(t, rcReplicaSetNames(s), "an invalid Rollout got a ReplicaSet")
}

// TestRolloutFirstStatusWriteFails: the first write to the status of a new
// Rollout comes after its ReplicaSet is created. When that write fails, the
// reconcile ends there and is tried again; the retry finds the ReplicaSet
// and makes no second one, and the Rollout gets to Healthy. The controller
// says what failed in its log, as a warning for a conflict and as an error
// for anything else.
func TestRolloutFirstStatusWriteFails(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	for _, tc := range []struct {
		name   string
		status int
		level  string
	}{
		{"rc-status-conflict", http.StatusConflict, "warning"},
		{"rc-status-error", http.StatusInternalServerError, "error"},
	} {
		fault := s.FailControllerCalls(fixtures.Fault{
			Verb: "update", Resource: "rollouts", Subresource: "status", Name: tc.name, Status: tc.status, Times: 1,
		})
		// The line says what the error was; "injected by the e2e test" is
		// how the error of a fault begins.
		said := fmt.Sprintf(" %s newRolloutContext returned nil: ", tc.level)
		w := s.Given().
			RolloutObjects(rcRollout(tc.name, "replicas: 1\nstrategy:\n  canary: {}", "")).
			When().
			ApplyManifests().
			WaitFor("the first status write of "+tc.name+" to fail", func(w *fixtures.When) bool {
				return fault.Hits() == 1
			}).
			// Looked for now: the log keeps its last lines only.
			WaitFor("the controller to say so in its log, with the error", func(w *fixtures.When) bool {
				for _, line := range s.ControllerLog() {
					if strings.Contains(line, said) && strings.Contains(line, "injected by the e2e test") && strings.Contains(line, tc.name) {
						return true
					}
				}
				return false
			}).
			WaitForRolloutStatus("Healthy")
		assert.Equal(t, 1, fault.Hits(), tc.name)

		ro := w.GetRollout()
		var own []appsv1.ReplicaSet
		for _, rs := range s.NamespaceReplicaSets() {
			if ref := metav1.GetControllerOf(&rs); ref != nil && ref.UID == ro.UID {
				own = append(own, rs)
			}
		}
		if assert.Len(t, own, 1, "%s: the retry made a second ReplicaSet", tc.name) {
			assert.EqualValues(t, 1, *own[0].Spec.Replicas, tc.name)
		}
	}
}

// TestRolloutNotesItsReplicaSetInTheProgressingCondition: the first thing a
// Rollout's status says about a ReplicaSet is the Progressing condition, with
// the time from which the progress deadline is counted: "Created new replica
// set" for one the controller makes, "Found new replica set" for one that was
// there with the Rollout's pod template.
//
// The condition lasts until the next status write. The controller writes it
// with an update of the status and everything after it with a patch, so the
// test has the patches fail and reads what the update left.
func TestRolloutNotesItsReplicaSetInTheProgressingCondition(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	progressing := func(w *fixtures.When) *rov1.RolloutCondition {
		return conditions.GetRolloutCondition(w.GetRollout().Status, rov1.RolloutProgressing)
	}
	noted := func(name, strategy string) *fixtures.When {
		fault := s.FailControllerCalls(fixtures.Fault{
			Verb: "patch", Resource: "rollouts", Subresource: "status", Name: name, Status: http.StatusInternalServerError,
		})
		w := s.Given().
			RolloutObjects(rcRollout(name, "replicas: 1\nstrategy:\n  "+strategy, "")).
			When().
			ApplyManifests().
			WaitFor("the status of "+name+" to have a Progressing condition, and a status patch to have failed", func(w *fixtures.When) bool {
				return progressing(w) != nil && fault.Hits() > 0
			})
		t.Cleanup(fault.Remove)
		return w
	}

	// A ReplicaSet the controller makes.
	const created = "rc-condition-created"
	w := noted(created, "canary: {}")
	var own []appsv1.ReplicaSet
	for _, rs := range s.NamespaceReplicaSets() {
		if rs.Labels["app"] == created {
			own = append(own, rs)
		}
	}
	require.Len(t, own, 1)
	if cond := progressing(w); assert.NotNil(t, cond) {
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
		assert.Equal(t, conditions.NewReplicaSetReason, cond.Reason)
		assert.Equal(t, fmt.Sprintf("Created new replica set %q", own[0].Name), cond.Message)
	}

	// A ReplicaSet that was there.
	const found = "rc-condition-found"
	s.ApplyManifests(rcReplicaSet(found+"-fakepodhash", "app: "+found+"\n"+hashKey+": fakepodhash"))
	w = noted(found, "canary: {}")
	if cond := progressing(w); assert.NotNil(t, cond) {
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
		assert.Equal(t, conditions.FoundNewRSReason, cond.Reason)
		assert.Equal(t, fmt.Sprintf("Found new replica set %q", found+"-fakepodhash"), cond.Message)
	}
	assert.ElementsMatch(t, []string{own[0].Name, found + "-fakepodhash"}, rcReplicaSetNames(s), "a ReplicaSet was made for a Rollout that had one")
}

// rcAdoption has ReplicaSets waiting for a Rollout before the Rollout is
// made: one that has the Rollout's pod template under a hash the controller
// would not compute, as a change of the hash function leaves behind; one
// that has the Rollout's labels and belongs to something else, here a
// Deployment; and one with other labels. The Rollout takes the first for
// its own and makes no new one, and leaves the other two as they are.
func rcAdoption(t *testing.T, name, strategy, more string) (*fixtures.Test, *fixtures.When) {
	s := newRolloutControllerTest(t)
	const fakeHash = "fakepodhash"
	foreign, deployment, unrelated := name+"-"+fakeHash, name+"-deployment", name+"-unrelated"
	s.ApplyManifests(
		rcReplicaSet(foreign, "app: "+name+"\n"+hashKey+": "+fakeHash) +
			rcReplicaSet(unrelated, "app: "+unrelated) +
			// The Deployment's selector asks for a label the first
			// ReplicaSet does not have, so that the Deployment does not
			// take that one for its own.
			strings.NewReplacer("kind: ReplicaSet", "kind: Deployment").Replace(
				rcReplicaSet(deployment, "app: "+name+"\nowner: deployment")) +
			more)
	var owned appsv1.ReplicaSet
	s.Given().When().WaitFor("the Deployment to have its ReplicaSet", func(w *fixtures.When) bool {
		for _, rs := range w.NamespaceReplicaSets() {
			if ref := metav1.GetControllerOf(&rs); ref != nil && ref.Kind == "Deployment" && ref.Name == deployment {
				owned = rs
				return true
			}
		}
		return false
	})
	require.Equal(t, name, owned.Labels["app"], "the ReplicaSet of the Deployment does not have the Rollout's label: the test would show nothing")
	require.Len(t, s.NamespaceReplicaSets(), 3)

	w := s.Given().
		RolloutObjects(rcRollout(name, "replicas: 1\nstrategy:"+indentLines(strategy, 2), "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")

	ro := w.GetRollout()
	assert.Equal(t, fakeHash, ro.Status.CurrentPodHash)
	assert.Equal(t, fakeHash, ro.Status.StableRS)
	// No ReplicaSet was made.
	assert.ElementsMatch(t, []string{foreign, owned.Name, unrelated}, rcReplicaSetNames(s))

	adopted := w.ReplicaSetNamed(foreign)
	require.NotNil(t, adopted)
	if ref := metav1.GetControllerOf(adopted); assert.NotNil(t, ref, "the ReplicaSet with the Rollout's pod template was not taken over") {
		assert.Equal(t, ro.UID, ref.UID)
		assert.Equal(t, "Rollout", ref.Kind)
	}
	assert.EqualValues(t, 1, *adopted.Spec.Replicas)
	w.Then().ExpectRevisionPodCount("1", 1)

	// The one of the Deployment and the one with other labels are as they
	// were.
	if stillOwned := w.ReplicaSetNamed(owned.Name); assert.NotNil(t, stillOwned) {
		assert.Equal(t, owned.OwnerReferences, stillOwned.OwnerReferences)
		assert.EqualValues(t, 1, *stillOwned.Spec.Replicas)
	}
	if other := w.ReplicaSetNamed(unrelated); assert.NotNil(t, other) {
		assert.Empty(t, other.OwnerReferences)
		assert.EqualValues(t, 1, *other.Spec.Replicas)
	}
	return s, w
}

// TestRolloutTakesOverReplicaSetWithForeignHashCanary is rcAdoption for a
// canary Rollout.
func TestRolloutTakesOverReplicaSetWithForeignHashCanary(t *testing.T) {
	rcAdoption(t, "rc-adopt-canary", "canary: {}", "")
}

// TestRolloutTakesOverReplicaSetWithForeignHashBlueGreen is rcAdoption for a
// blue-green Rollout, whose active Service then selects the pods of the
// ReplicaSet that was taken over.
func TestRolloutTakesOverReplicaSetWithForeignHashBlueGreen(t *testing.T) {
	const name = "rc-adopt-bluegreen"
	_, w := rcAdoption(t, name, "blueGreen:\n  activeService: "+name+"-active", plainService(name+"-active", "app: "+name, ""))
	w.WaitFor("the active Service to select the ReplicaSet that was taken over", func(w *fixtures.When) bool {
		return w.GetServiceByName(name + "-active").Spec.Selector[hashKey] == "fakepodhash"
	})
	assert.Equal(t, "fakepodhash", w.GetRollout().Status.BlueGreen.ActiveSelector)
}

// TestRolloutWithoutReplicasGetsOne: a Rollout that does not say how many
// replicas it wants gets spec.replicas: 1 written by the controller, which
// an autoscaler needs. It is the controller that writes it: the same Rollout
// under a controller that does not exist keeps its spec as it was applied.
func TestRolloutWithoutReplicasGetsOne(t *testing.T) {
	s := newRolloutControllerTest(t)
	const name, unseen = "rc-no-replicas", "rc-no-replicas-unseen"
	strategy := "strategy:\n  canary: {}"
	other := s.Given().RolloutObjects(rcRollout(unseen, strategy, ""))
	s.ApplyManifestsOfAnotherInstance(rcRollout(unseen, strategy, ""))

	w := s.Given().
		RolloutObjects(rcRollout(name, strategy, "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	require.Nil(t, w.Rollout().Spec.Replicas, "the manifest names a number of replicas: the test would show nothing")
	ro := w.GetRollout()
	if assert.NotNil(t, ro.Spec.Replicas, "spec.replicas was not written") {
		assert.EqualValues(t, 1, *ro.Spec.Replicas)
	}
	w.Then().ExpectRevisionPodCount("1", 1)

	assert.Nil(t, other.GetRollout().Spec.Replicas, "the API server gave the Rollout a number of replicas by itself")
}

// TestRolloutBlueGreenToCanarySameTemplate: the strategy of a blue-green
// Rollout that is done is changed to canary with steps, and nothing else.
// There is nothing to roll out, so the steps are skipped: the Rollout is not
// paused at the pause step, its pods and its ReplicaSet stay, and its status
// becomes that of a canary Rollout.
func TestRolloutBlueGreenToCanarySameTemplate(t *testing.T) {
	s := newRolloutControllerTest(t)
	const name = "rc-bg-to-canary"
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()
	w := s.Given().
		StartEventWatch(ctx).
		RolloutObjects(plainService(name+"-active", "app: "+name, "")+
			rcRollout(name, "replicas: 2\nstrategy:\n  blueGreen:\n    activeService: "+name+"-active", "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("two pods", func(w *fixtures.When) bool { return len(w.RolloutPods()) == 2 })

	before := w.GetRollout()
	require.NotEmpty(t, before.Status.BlueGreen.ActiveSelector)
	require.Equal(t, "app="+name+","+hashKey+"="+before.Status.CurrentPodHash, before.Status.Selector)
	pods, replicaSets := rcPodUIDs(w), rcReplicaSetNames(s)
	require.Len(t, replicaSets, 1)

	state := func(w *fixtures.When) string {
		ro := w.GetRollout()
		step := "none"
		if ro.Status.CurrentStepIndex != nil {
			step = strconv.Itoa(int(*ro.Status.CurrentStepIndex))
		}
		return fmt.Sprintf("observed %v, %s, step %s, %d pause conditions, pods %s", rcObserved(ro), ro.Status.Phase, step, len(ro.Status.PauseConditions), rcPodUIDs(w))
	}
	w.UpdateSpec(`{"spec":{"strategy":{"blueGreen":null,"canary":{"steps":[{"setWeight":50},{"pause":{}}]}}}}`).
		WaitFor("the Rollout to be at the end of its steps", func(w *fixtures.When) bool {
			ro := w.GetRollout()
			return rcObserved(ro) && ro.Status.CurrentStepIndex != nil && *ro.Status.CurrentStepIndex == 2
		}).
		WaitForUnchanged("the Rollout and its pods", 5*time.Second, state).
		// Events come after what they are about.
		WaitFor("the event that says the steps were skipped", func(w *fixtures.When) bool {
			for _, reason := range w.GetRolloutEventReasons() {
				if reason == "SkipSteps" {
					return true
				}
			}
			return false
		})

	after := w.GetRollout()
	require.NotNil(t, after.Spec.Strategy.Canary)
	require.Nil(t, after.Spec.Strategy.BlueGreen)
	assert.Equal(t, rov1.RolloutPhaseHealthy, after.Status.Phase, after.Status.Message)
	require.NotNil(t, after.Status.CurrentStepIndex)
	assert.EqualValues(t, 2, *after.Status.CurrentStepIndex)
	assert.Empty(t, after.Status.PauseConditions)
	assert.False(t, after.Status.ControllerPause)
	assert.NotContains(t, w.GetRolloutEventReasons(), conditions.RolloutPausedReason, "the Rollout was paused on its way")
	// The status is that of a canary Rollout.
	assert.Empty(t, after.Status.BlueGreen.ActiveSelector)
	assert.Empty(t, after.Status.BlueGreen.PreviewSelector)
	assert.Equal(t, "app="+name, after.Status.Selector)
	assert.Equal(t, before.Status.CurrentPodHash, after.Status.CurrentPodHash)
	assert.Equal(t, before.Status.CurrentPodHash, after.Status.StableRS)
	assert.Equal(t, conditions.ComputeStepHash(after), after.Status.CurrentStepHash, "the status does not have the hash of the steps the Rollout has now")
	if cond := conditions.GetRolloutCondition(after.Status, rov1.RolloutCompleted); assert.NotNil(t, cond) {
		assert.Equal(t, corev1.ConditionTrue, cond.Status)
	}
	// Nothing was rolled out.
	assert.Equal(t, pods, rcPodUIDs(w))
	assert.Equal(t, replicaSets, rcReplicaSetNames(s))
}

// TestRolloutEphemeralMetadataIsInThePodTemplates: the ephemeral metadata of
// a role is written into the pod template of the ReplicaSet that has the
// role, so that a pod the ReplicaSet makes later has it from the start. The
// ReplicaSet of a new version is made with the metadata of a canary; when
// the version becomes the stable one, the template of that ReplicaSet is
// rewritten.
func TestRolloutEphemeralMetadataIsInThePodTemplates(t *testing.T) {
	s := newRolloutControllerTest(t)
	const name = "rc-metadata-template"
	role := func(w *fixtures.When, revision string) string {
		return w.GetReplicaSetByRevision(revision).Spec.Template.Labels["role"]
	}
	w := s.Given().
		RolloutObjects(rcRollout(name, `replicas: 1
strategy:
  canary:
    stableMetadata:
      labels:
        role: stable
    canaryMetadata:
      labels:
        role: canary
    steps:
    - pause: {}`, "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	assert.Equal(t, "stable", role(w, "1"))

	w.UpdateSpec().WaitForRolloutStatus("Paused")
	assert.Equal(t, "canary", role(w, "2"))
	assert.Equal(t, "stable", role(w, "1"))

	w.PromoteRollout().
		WaitForRolloutStatus("Healthy").
		WaitFor("the pod template of the promoted ReplicaSet, and its pod, to have the metadata of the stable version", func(w *fixtures.When) bool {
			pods := w.RolloutPods()
			return role(w, "2") == "stable" && len(pods) == 1 && pods[0].Labels["role"] == "stable"
		})
}

// rcEphemeralMetadataPutBack: the pods of a Rollout that is done have the
// label its ephemeral metadata asks for, and so has the ReplicaSet. One pod
// gets another value for the label behind the controller's back. The next
// reconcile puts the value back on that pod, through an update that fails
// once with a conflict and is tried again, and writes neither the ReplicaSet
// nor the other pod, which have what they should.
func rcEphemeralMetadataPutBack(t *testing.T, name, strategy, more string) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	role := func(pod *corev1.Pod) string {
		if pod == nil {
			return ""
		}
		return pod.Labels["role"]
	}
	w := s.Given().
		RolloutObjects(more+rcRollout(name, "replicas: 2\nstrategy:"+indentLines(strategy, 2), "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("two pods with the label", func(w *fixtures.When) bool {
			pods := w.RolloutPods()
			return len(pods) == 2 && role(&pods[0]) == "stable" && role(&pods[1]) == "stable"
		}).
		WaitForControllerQuiet(2 * time.Second)
	pods := w.RolloutPods()
	require.Len(t, pods, 2)
	changed, other := pods[0].Name, pods[1].Name

	// The fault is in place, and the writes counted, before the label is
	// changed: a reconcile that starts between the two would otherwise send
	// its update before the fault and be recorded after the count (fork run
	// 46624823487: no hit, one update that went through).
	conflict := s.FailControllerCalls(fixtures.Fault{Verb: "update", Resource: "pods", Status: http.StatusConflict, Times: 1})
	writes := len(s.ControllerWrites())
	w.PatchPod(changed, `{"metadata":{"labels":{"role":"canary"}}}`)
	require.Equal(t, "canary", role(w.PodNamed(changed)))
	// The controller does not watch pods: something else has to make it
	// look.
	w.PokeRollout()
	w.WaitFor("the pod to have its label back", func(w *fixtures.When) bool {
		return role(w.PodNamed(changed)) == "stable"
	}).
		WaitForControllerQuiet(2 * time.Second)

	assert.Equal(t, 1, conflict.Hits(), "the update of the pod did not fail once: the test has not shown the retry")
	var podUpdates []fixtures.APICall
	for _, call := range s.ControllerWrites()[writes:] {
		switch {
		case call.Resource == "replicasets":
			t.Errorf("the controller wrote to a ReplicaSet that had the metadata: %s", call)
		case call.Resource == "pods" && call.Name == other:
			t.Errorf("the controller wrote to the pod that had the label: %s", call)
		case call.Resource == "pods" && call.Name == changed && call.Verb == "update":
			podUpdates = append(podUpdates, call)
		}
	}
	// The first update is the one that was made to fail, the last one went
	// through. The controller tries three times: between the two there can
	// be one that the API server refused, when the pod had changed since the
	// controller read it, as it had in 2 of the first 3 runs of this test.
	if assert.GreaterOrEqual(t, len(podUpdates), 2, "one update of the pod that failed and one that did not") {
		assert.LessOrEqual(t, len(podUpdates), 3, "the controller tries three times")
		assert.True(t, podUpdates[0].Injected, "the first update is the one the test made fail: %s", podUpdates[0])
		last := podUpdates[len(podUpdates)-1]
		assert.Equal(t, http.StatusOK, last.Status, "the last update went through: %s", last)
		for _, between := range podUpdates[1 : len(podUpdates)-1] {
			assert.Equal(t, http.StatusConflict, between.Status, "an update in between was a conflict: %s", between)
		}
	}
	assert.Equal(t, "stable", role(w.PodNamed(other)))
}

// TestRolloutEphemeralMetadataPutBackCanary is rcEphemeralMetadataPutBack
// for the stableMetadata of a canary Rollout.
func TestRolloutEphemeralMetadataPutBackCanary(t *testing.T) {
	rcEphemeralMetadataPutBack(t, "rc-metadata-canary", "canary:\n  stableMetadata:\n    labels:\n      role: stable", "")
}

// TestRolloutEphemeralMetadataPutBackBlueGreen is rcEphemeralMetadataPutBack
// for the activeMetadata of a blue-green Rollout.
func TestRolloutEphemeralMetadataPutBackBlueGreen(t *testing.T) {
	const name = "rc-metadata-bluegreen"
	rcEphemeralMetadataPutBack(t, name,
		"blueGreen:\n  activeService: "+name+"-active\n  activeMetadata:\n    labels:\n      role: stable",
		plainService(name+"-active", "app: "+name, ""))
}

// TestRolloutScaledDuringAbortDelay: an aborted canary with traffic routing
// keeps its canary ReplicaSet for abortScaleDownDelaySeconds. When the size
// of the Rollout is changed in that time, the stable ReplicaSet gets the new
// size, and the canary ReplicaSet is told the new size in its annotation and
// is otherwise held as it is, with its deadline. After the deadline it is
// scaled down as it would have been: the change of size does not leave the
// Rollout stuck.
func TestRolloutScaledDuringAbortDelay(t *testing.T) {
	s := newRolloutControllerTest(t)
	const deadlineKey = rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey
	w := s.Given().
		RolloutTemplate("@functional/canary-scaledownonabort.yaml", map[string]string{
			"abortScaleDownDelaySeconds: 1": "abortScaleDownDelaySeconds: 30",
		}).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused").
		AbortRollout().
		WaitForRolloutStatus("Degraded").
		ScaleRollout(3).
		WaitFor("the stable ReplicaSet to get the new size and the canary ReplicaSet to be told it", func(w *fixtures.When) bool {
			canary, stable := w.GetReplicaSetByRevision("2"), w.GetReplicaSetByRevision("1")
			return *stable.Spec.Replicas == 3 &&
				canary.Annotations[annotations.DesiredReplicasAnnotation] == "3" &&
				canary.Annotations[deadlineKey] != ""
		})
	canary := w.GetReplicaSetByRevision("2")
	deadline, err := time.Parse(time.RFC3339, canary.Annotations[deadlineKey])
	require.NoError(t, err)
	// Read well before the deadline, or the test has shown nothing about
	// the time until then.
	require.Greater(t, time.Until(deadline), 2*time.Second, "the deadline of the canary ReplicaSet, %s, was too close when it was read", deadline)
	assert.EqualValues(t, 1, *canary.Spec.Replicas, "the canary ReplicaSet was not held at its size until its deadline")
	assert.True(t, w.GetRollout().Status.Abort)

	w.WaitFor("the canary ReplicaSet to be scaled down after its deadline, and the stable one to have its pods", func(w *fixtures.When) bool {
		canary, stable := w.GetReplicaSetByRevision("2"), w.GetReplicaSetByRevision("1")
		return *canary.Spec.Replicas == 0 && *stable.Spec.Replicas == 3 && stable.Status.AvailableReplicas == 3
	})
	assert.False(t, time.Now().Before(deadline), "the canary ReplicaSet was scaled down before its deadline, %s", deadline)
	assert.True(t, w.GetRollout().Status.Abort)
	w.Then().
		ExpectRevisionPodCount("1", 3).
		ExpectRevisionPodCount("2", 0)
}

// TestRolloutAbortedCanaryWhoseDeadlineCannotBeWritten: after an abort the
// canary ReplicaSet is to get a scale-down deadline, and here the write of
// it fails. The controller goes on trying and does not scale the ReplicaSet
// down meanwhile. When the size of the Rollout changes in that state, the
// canary ReplicaSet is told the new size and is held as it is. Once the
// write goes through, the ReplicaSet has its deadline.
func TestRolloutAbortedCanaryWhoseDeadlineCannotBeWritten(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	const deadlineKey = rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey
	w := s.Given().
		RolloutTemplate("@functional/canary-scaledownonabort.yaml", map[string]string{
			"abortScaleDownDelaySeconds: 1": "abortScaleDownDelaySeconds: 30",
		}).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused")
	canary := w.GetReplicaSetByRevision("2").Name

	// The deadline is written with a patch, the size and the other
	// annotations of a ReplicaSet with an update.
	fault := s.FailControllerCalls(fixtures.Fault{
		Verb: "patch", Resource: "replicasets", Name: canary, Status: http.StatusInternalServerError,
	})
	w.AbortRollout().
		WaitFor("the controller to have failed twice to write the deadline", func(w *fixtures.When) bool {
			return fault.Hits() >= 2
		})
	held := w.ReplicaSetNamed(canary)
	require.NotNil(t, held)
	assert.Empty(t, held.Annotations[deadlineKey])
	assert.EqualValues(t, 1, *held.Spec.Replicas, "the canary ReplicaSet was scaled although it has no deadline yet")

	w.ScaleRollout(3).
		WaitFor("the stable ReplicaSet to get the new size and the canary ReplicaSet to be told it", func(w *fixtures.When) bool {
			return *w.GetReplicaSetByRevision("1").Spec.Replicas == 3 &&
				w.ReplicaSetNamed(canary).Annotations[annotations.DesiredReplicasAnnotation] == "3"
		})
	held = w.ReplicaSetNamed(canary)
	assert.Empty(t, held.Annotations[deadlineKey])
	assert.EqualValues(t, 1, *held.Spec.Replicas, "the canary ReplicaSet was not held at its size")

	fault.Remove()
	w.WaitFor("the canary ReplicaSet to have its deadline", func(w *fixtures.When) bool {
		return w.ReplicaSetNamed(canary).Annotations[deadlineKey] != ""
	})
	held = w.ReplicaSetNamed(canary)
	deadline, err := time.Parse(time.RFC3339, held.Annotations[deadlineKey])
	require.NoError(t, err)
	require.Greater(t, time.Until(deadline), 2*time.Second, "the deadline, %s, was too close when it was read", deadline)
	assert.EqualValues(t, 1, *held.Spec.Replicas)
	assert.Equal(t, "3", held.Annotations[annotations.DesiredReplicasAnnotation])
	assert.True(t, w.GetRollout().Status.Abort)
}

// TestRolloutAbortDelayOfAnHourHoldsTheCanary: an aborted canary with
// traffic routing and abortScaleDownDelaySeconds of an hour keeps its canary
// ReplicaSet, as one with a delay of half a minute does
// (TestRolloutScaledDuringAbortDelay).
func TestRolloutAbortDelayOfAnHourHoldsTheCanary(t *testing.T) {
	// It fails today: a deadline that is further away than the resync
	// period of the controller, 15 minutes by default, does not hold the
	// ReplicaSet. In fork run 46314953197 the pass after the one that wrote
	// the deadline scaled it down, 13 to 33 milliseconds later.
	fixtures.KnownFailure(t, "an abortScaleDownDelaySeconds longer than the controller's resync period does not hold the canary ReplicaSet at all (test/migration-reports/fix-plans/rollout-abort-delay-longer-than-resync-not-held.md)")
	s := newRolloutControllerTest(t)
	const deadlineKey = rov1.DefaultReplicaSetScaleDownDeadlineAnnotationKey
	w := s.Given().
		RolloutTemplate("@functional/canary-scaledownonabort.yaml", map[string]string{
			"abortScaleDownDelaySeconds: 1": "abortScaleDownDelaySeconds: 3600",
		}).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused")
	require.EqualValues(t, 1, *w.GetReplicaSetByRevision("2").Spec.Replicas, "the canary ReplicaSet has no pod before the abort: the test has shown nothing")

	w.AbortRollout().
		WaitForRolloutStatus("Degraded").
		WaitFor("the canary ReplicaSet to have its deadline", func(w *fixtures.When) bool {
			return w.GetReplicaSetByRevision("2").Annotations[deadlineKey] != ""
		}).
		// The write of the deadline brings the controller back to the
		// Rollout; five seconds without a change are several passes.
		WaitForUnchanged("the canary ReplicaSet", 5*time.Second, func(w *fixtures.When) string {
			rs := w.GetReplicaSetByRevision("2")
			return fmt.Sprint(*rs.Spec.Replicas, rs.Status.Replicas, rs.Annotations[deadlineKey])
		})
	canary := w.GetReplicaSetByRevision("2")
	deadline, err := time.Parse(time.RFC3339, canary.Annotations[deadlineKey])
	require.NoError(t, err)
	assert.Greater(t, time.Until(deadline), 50*time.Minute, "the deadline is not an hour away")
	assert.EqualValues(t, 1, *canary.Spec.Replicas, "the canary ReplicaSet was scaled down an hour before its deadline")
	assert.True(t, w.GetRollout().Status.Abort)
}

// rcContainersReady reports whether the containers of every pod are ready.
// With a readiness gate that is not passed, such a pod is still not ready.
func rcContainersReady(pods []corev1.Pod) bool {
	for _, pod := range pods {
		ready := false
		for _, cond := range pod.Status.Conditions {
			if cond.Type == corev1.ContainersReady && cond.Status == corev1.ConditionTrue {
				ready = true
			}
		}
		if !ready {
			return false
		}
	}
	return true
}

// TestRolloutServicesWaitForReadyPods: the stable and the canary Service of
// a canary Rollout without traffic routing are pointed at a ReplicaSet only
// when it has pods to take the requests. Services the Rollout takes over,
// which have no hash in their selector yet, wait until every pod of the
// ReplicaSet is available. After that, the canary Service is switched to
// the ReplicaSet of an update as soon as one of its pods is available, and
// not before. A readiness gate that the test opens pod by pod decides when
// a pod is ready.
func TestRolloutServicesWaitForReadyPods(t *testing.T) {
	s := newRolloutControllerTest(t)
	const name = "rc-services-ready"
	stable, canary := name+"-stable", name+"-canary"
	w := s.Given().
		RolloutObjects(plainService(stable, "app: "+name, "") + plainService(canary, "app: "+name, "") +
			rcRollout(name,
				"replicas: 3\nstrategy:\n  canary:\n    stableService: "+stable+"\n    canaryService: "+canary+
					"\n    steps:\n    - setWeight: 30\n    - pause: {}",
				"readinessGates:\n- conditionType: argoproj.io/e2e-readiness")).
		When().
		ApplyManifests()
	selects := func(service string) string { return w.GetServiceByName(service).Spec.Selector[hashKey] }
	managed := func(service string) string {
		return w.GetServiceByName(service).Annotations[rov1.ManagedByRolloutsKey]
	}
	atRest := func() {
		w.WaitForUnchanged("the Rollout and its Services", unchangedFor, rolloutAndServices(stable, canary))
	}

	// Three pods, none of them ready: the Services are left as they are.
	w.WaitFor("three pods whose containers are ready", func(w *fixtures.When) bool {
		pods := w.RolloutPods()
		return len(pods) == 3 && rcContainersReady(pods)
	})
	atRest()
	assert.Zero(t, w.GetRollout().Status.AvailableReplicas)
	assert.Empty(t, selects(stable), "the stable Service was pointed at pods that are not ready")
	assert.Empty(t, selects(canary), "the canary Service was pointed at pods that are not ready")

	// One of three ready: still as they are.
	w.MarkPodsReady("1", 1).
		WaitForRolloutAvailableReplicas(1)
	atRest()
	assert.Empty(t, selects(stable), "the stable Service was pointed at a ReplicaSet with one of three pods")
	assert.Empty(t, selects(canary), "the canary Service was pointed at a ReplicaSet with one of three pods")
	assert.Empty(t, managed(stable))
	assert.Empty(t, managed(canary))

	// All three: both Services are the Rollout's now.
	w.MarkPodsReady("1", 2).
		WaitForRolloutStatus("Healthy")
	first := w.GetRollout().Status.StableRS
	require.NotEmpty(t, first)
	w.WaitFor("both Services to select the ReplicaSet", func(w *fixtures.When) bool {
		return selects(stable) == first && selects(canary) == first
	})
	assert.Equal(t, name, managed(stable))
	assert.Equal(t, name, managed(canary))

	// An update: the canary Service stays where it is while the pod of the
	// new ReplicaSet is not ready.
	w.UpdateSpec().
		WaitFor("a pod of the new version whose containers are ready", func(w *fixtures.When) bool {
			var fresh []corev1.Pod
			for _, pod := range w.RolloutPods() {
				if pod.Labels[hashKey] != first {
					fresh = append(fresh, pod)
				}
			}
			return len(fresh) == 1 && rcContainersReady(fresh)
		})
	atRest()
	second := w.GetRollout().Status.CurrentPodHash
	require.NotEqual(t, first, second)
	assert.Equal(t, first, selects(canary), "the canary Service was pointed at a ReplicaSet without a ready pod")
	assert.Equal(t, first, selects(stable))

	// The pod is ready: the canary Service goes over, the stable one stays.
	w.MarkPodsReady("2", 1).
		WaitFor("the canary Service to select the new ReplicaSet", func(w *fixtures.When) bool {
			return selects(canary) == second
		}).
		WaitForRolloutStatus("Paused")
	assert.Equal(t, first, selects(stable))
	assert.Equal(t, second, selects(canary))
}

// TestRolloutRestartAtASetTime: spec.restartAt in the near future. Until
// then the pod of the Rollout is left alone; after it, the pod is evicted
// and replaced, and status.restartedAt says so. The first eviction fails
// with a server error and the controller tries again.
func TestRolloutRestartAtASetTime(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	w := s.Given().
		RolloutObjects(rcRollout("rc-restart-at", "replicas: 1\nstrategy:\n  canary: {}", "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		WaitFor("one pod", func(w *fixtures.When) bool { return len(w.RolloutPods()) == 1 })
	old := rcPodUIDs(w)

	evictions := s.FailControllerCalls(fixtures.Fault{
		Verb: "create", Resource: "pods", Subresource: "eviction", Status: http.StatusInternalServerError, Times: 1,
	})
	// The restart reads the pods from the API server. A read that fails
	// ends that pass of the restart: no pod is taken for restarted because
	// none was listed.
	lists := s.FailControllerCalls(fixtures.Fault{
		Verb: "list", Resource: "pods", Status: http.StatusInternalServerError, Times: 2,
	})
	restartAt := metav1.NewTime(time.Now().Add(8 * time.Second).Truncate(time.Second))
	w.UpdateSpec(fmt.Sprintf(`{"spec":{"restartAt":"%s"}}`, restartAt.UTC().Format(time.RFC3339)))

	// Looked at until a second before the time, which is as exact as the
	// times of pods are.
	early := ""
	w.WaitFor("the time of the restart", func(w *fixtures.When) bool {
		if time.Now().Before(restartAt.Add(-time.Second)) {
			if pods := rcPodUIDs(w); pods != old {
				early = "the pod was replaced: " + pods
			}
			if w.GetRollout().Status.RestartedAt != nil {
				early = "status.restartedAt was set"
			}
			if evictions.Hits() > 0 {
				early = "the controller tried to evict a pod"
			}
			if lists.Hits() > 0 {
				early = "the controller listed the pods for a restart"
			}
			return false
		}
		return !time.Now().Before(restartAt.Time)
	})
	assert.Empty(t, early, "before spec.restartAt")

	w.WaitFor("the pod to be replaced and the restart to be noted", func(w *fixtures.When) bool {
		ro, pods := w.GetRollout(), w.RolloutPods()
		return ro.Status.RestartedAt != nil && len(pods) == 1 && rcPodUIDs(w) != old
	}).
		WaitForRolloutStatus("Healthy")
	assert.Equal(t, 1, evictions.Hits(), "the first eviction did not fail: the test has not shown the retry")
	assert.Equal(t, 2, lists.Hits(), "the first two reads of the pods did not fail: the test has not shown what a failed read does")
	ro := w.GetRollout()
	assert.True(t, ro.Status.RestartedAt.Equal(&restartAt), "status.restartedAt is %s and spec.restartAt %s", ro.Status.RestartedAt, restartAt)
	pods := w.RolloutPods()
	require.Len(t, pods, 1)
	assert.False(t, pods[0].CreationTimestamp.Time.Before(restartAt.Time), "the pod that is there now is older than spec.restartAt")
}

// TestRolloutRevisionHistoryLimit: with revisionHistoryLimit: 1 a Rollout
// keeps the ReplicaSet of one earlier version. After three updates the
// ReplicaSets of the last two versions are there and the older two are
// gone.
//
// The controller orders old ReplicaSets by creationTimestamp, which has whole
// seconds, and those of one second by name: of two versions made in the same
// second it may keep the older (TestReplicaSetsToCleanUpCreatedInTheSameSecond
// pins that). Each version is made in a later second than the one before.
func TestRolloutRevisionHistoryLimit(t *testing.T) {
	s := newRolloutControllerTest(t)
	w := s.Given().
		RolloutObjects(rcRollout("rc-history", "replicas: 1\nrevisionHistoryLimit: 1\nstrategy:\n  canary: {}", "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy")
	for _, revision := range []string{"2", "3", "4"} {
		w.WaitFor("a second since the newest ReplicaSet was made", func(w *fixtures.When) bool {
			var newest time.Time
			for _, rs := range s.NamespaceReplicaSets() {
				if rs.CreationTimestamp.Time.After(newest) {
					newest = rs.CreationTimestamp.Time
				}
			}
			return time.Since(newest) >= time.Second
		})
		w.UpdateVersion(revision).
			WaitFor("revision "+revision+" to be rolled out", func(w *fixtures.When) bool {
				ro := w.GetRollout()
				return rcObserved(ro) && ro.Annotations[annotations.RevisionAnnotation] == revision && ro.Status.Phase == rov1.RolloutPhaseHealthy
			})
	}
	revisions := func() map[string]int32 {
		sizes := map[string]int32{}
		for _, rs := range s.NamespaceReplicaSets() {
			sizes[rs.Annotations[annotations.RevisionAnnotation]] = *rs.Spec.Replicas
		}
		return sizes
	}
	w.WaitFor("two ReplicaSets to be left", func(w *fixtures.When) bool { return len(revisions()) == 2 }).
		WaitForUnchanged("the ReplicaSets", unchangedFor, func(w *fixtures.When) string {
			return strings.Join(rcReplicaSetNames(s), " ")
		})
	assert.Equal(t, map[string]int32{"3": 0, "4": 1}, revisions())
}

// TestRolloutFailedReplicaSetUpdateLosesNothing: a canary Rollout is paused
// at a step in the middle of an update, and spec.minReadySeconds is changed,
// which the controller has to write on the new ReplicaSet. That update
// fails. The reconcile ends there, without a write to the status: the pause,
// the step, the pod hash and the replica counts are what they were, and the
// status is still about the spec before. Once the update works, the
// ReplicaSet gets the new value and the Rollout is paused where it was.
//
// A status sync after the failed update would work from a reconcile that has
// no new ReplicaSet, and write a status that has lost the pause and counts
// no updated replicas.
func TestRolloutFailedReplicaSetUpdateLosesNothing(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := newRolloutControllerTest(t)
	w := s.Given().
		RolloutObjects(rcRollout("rc-replicaset-update",
			"replicas: 2\nstrategy:\n  canary:\n    steps:\n    - setWeight: 50\n    - pause: {}", "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused").
		WaitForControllerQuiet(2 * time.Second)

	before := w.GetRollout()
	require.Len(t, before.Status.PauseConditions, 1)
	require.Equal(t, rov1.PauseReasonCanaryPauseStep, before.Status.PauseConditions[0].Reason)
	require.NotNil(t, before.Status.CurrentStepIndex)
	require.EqualValues(t, 1, *before.Status.CurrentStepIndex)
	require.EqualValues(t, 1, before.Status.UpdatedReplicas)
	require.True(t, rcObserved(before))

	updates := s.FailControllerCalls(fixtures.Fault{Verb: "update", Resource: "replicasets", Status: http.StatusInternalServerError})
	writes := len(s.ControllerWrites())
	w.UpdateSpec(`{"spec":{"minReadySeconds":5}}`).
		// More than once: what the controller does after a failed update
		// includes trying again.
		WaitFor("the update of the ReplicaSet to fail, and to fail again", func(w *fixtures.When) bool {
			return updates.Hits() >= 2
		})

	during := w.GetRollout()
	assert.Equal(t, before.Status, during.Status, "the status changed while the ReplicaSet could not be updated")
	assert.False(t, rcObserved(during), "the status says it is about the new spec, which was not carried out")
	for _, call := range s.ControllerWrites()[writes:] {
		if call.Resource == "rollouts" {
			t.Errorf("the controller wrote to the Rollout while the ReplicaSet could not be updated: %s", call)
		}
	}
	assert.Zero(t, w.GetReplicaSetByRevision("2").Spec.MinReadySeconds)

	updates.Remove()
	w.WaitFor("the new ReplicaSet to get minReadySeconds and the status to be about the new spec", func(w *fixtures.When) bool {
		return w.GetReplicaSetByRevision("2").Spec.MinReadySeconds == 5 && rcObserved(w.GetRollout())
	}).
		WaitForRolloutStatus("Paused")
	after := w.GetRollout()
	assert.Equal(t, before.Status.PauseConditions, after.Status.PauseConditions, "the pause is not the one that was there")
	require.NotNil(t, after.Status.CurrentStepIndex)
	assert.EqualValues(t, 1, *after.Status.CurrentStepIndex)
	assert.Equal(t, before.Status.CurrentPodHash, after.Status.CurrentPodHash)
	assert.Equal(t, before.Status.StableRS, after.Status.StableRS)
	assert.EqualValues(t, 1, after.Status.UpdatedReplicas)
}

// rcDurationCount is how many updates the controller has counted in its
// metric rollout_duration_seconds as ended in the given way, read from its
// metrics endpoint. The metric has no label for the Rollout: the number is
// that of all Rollouts of the cluster.
func rcDurationCount(t *testing.T, ended rov1.CompletionStatus) int {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://localhost:%d/metrics", controller.DefaultMetricsPort))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "# TYPE rollout_duration_seconds histogram", "the controller has no such metric")
	prefix := fmt.Sprintf("rollout_duration_seconds_count{status=%q} ", string(ended))
	for _, line := range strings.Split(string(body), "\n") {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			count, err := strconv.Atoi(strings.TrimSpace(rest))
			require.NoError(t, err, line)
			return count
		}
	}
	// A histogram with labels has no line for a label value before the
	// first observation.
	return 0
}

// rcEndedAs is how the status says the last update of the Rollout ended, and
// empty while it says nothing about that.
func rcEndedAs(ro *rov1.Rollout) rov1.CompletionStatus {
	if ro.Status.Duration == nil || ro.Status.Duration.CompletionStatus == nil {
		return ""
	}
	return *ro.Status.Duration.CompletionStatus
}

// TestRolloutDurationMetricFollowsTheStatusWrite: the end of an update is
// counted in rollout_duration_seconds when the status that records the end
// is written, and once. While that write fails, the controller finds the
// same end again in every pass, and counts it in none of them.
//
// The update here ends by an abort. The test runs alone: an abort of any
// other Rollout in the cluster would add to the same number.
func TestRolloutDurationMetricFollowsTheStatusWrite(t *testing.T) {
	fixtures.RequireInProcessController(t)
	s := fixtures.New(t, fixtures.Serial("reads a number in the controller's metrics that every Rollout of the cluster adds to"))
	const name = "rc-duration-metric"
	w := s.Given().
		RolloutObjects(rcRollout(name, "replicas: 1\nstrategy:\n  canary:\n    steps:\n    - pause: {}", "")).
		When().
		ApplyManifests().
		WaitForRolloutStatus("Healthy").
		UpdateSpec().
		WaitForRolloutStatus("Paused")
	before := rcDurationCount(t, rov1.CompletionStatusAborted)

	fault := s.FailControllerCalls(fixtures.Fault{
		Verb: "patch", Resource: "rollouts", Subresource: "status", Name: name, Status: http.StatusInternalServerError,
	})
	w.AbortRollout().
		WaitFor("the controller to have failed three times to write the status of the aborted Rollout", func(w *fixtures.When) bool {
			return fault.Hits() >= 3
		})
	assert.Empty(t, rcEndedAs(w.GetRollout()), "the status says how the update ended, with every status write of the controller refused")
	assert.Equal(t, before, rcDurationCount(t, rov1.CompletionStatusAborted), "counted before the status was written")

	fault.Remove()
	w.WaitFor("the status to say that the update was aborted", func(w *fixtures.When) bool {
		return rcEndedAs(w.GetRollout()) == rov1.CompletionStatusAborted
	}).
		WaitFor("the aborted update to be counted", func(w *fixtures.When) bool {
			return rcDurationCount(t, rov1.CompletionStatusAborted) > before
		}).
		WaitForControllerQuiet(2 * time.Second)
	assert.Equal(t, before+1, rcDurationCount(t, rov1.CompletionStatusAborted), "counted once for each pass that found the end")
}
