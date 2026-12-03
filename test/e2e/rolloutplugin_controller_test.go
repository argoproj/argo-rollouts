//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rolloutplugin"
	"github.com/argoproj/argo-rollouts/test/fixtures"
	"github.com/argoproj/argo-rollouts/utils/conditions"
)

// The RolloutPlugin reconciler against a real API server: deletion and its finalizer in a
// component test, a RolloutPlugin whose StatefulSet comes after it, and a read of an
// AnalysisTemplate that fails once.

// rpDeletionPlugin stands in for the plugin of a RolloutPlugin in the component test of the
// deletion: its workload is settled at one revision, and DeletionCleanup is counted and fails
// with cleanupErr. It is not Kubernetes: the plugin is reached through an interface.
type rpDeletionPlugin struct {
	mu         sync.Mutex
	cleanups   int
	cleanupErr error
}

var _ rolloutplugin.ResourcePlugin = (*rpDeletionPlugin)(nil)

func (p *rpDeletionPlugin) Init(context.Context, string) error { return nil }
func (p *rpDeletionPlugin) WatchedGVK() (schema.GroupVersionKind, error) {
	return appsv1.SchemeGroupVersion.WithKind("StatefulSet"), nil
}
func (p *rpDeletionPlugin) Validate(context.Context, *rov1.RolloutPlugin) error { return nil }
func (p *rpDeletionPlugin) GetResourceStatus(context.Context, *rov1.RolloutPlugin) (*rolloutplugin.ResourceStatus, error) {
	return &rolloutplugin.ResourceStatus{StableRevision: "rev-1", UpdatedRevision: "rev-1", Ready: true}, nil
}
func (p *rpDeletionPlugin) SetWeight(context.Context, *rov1.RolloutPlugin, int32) error { return nil }
func (p *rpDeletionPlugin) VerifyWeight(context.Context, *rov1.RolloutPlugin, int32) (bool, error) {
	return true, nil
}
func (p *rpDeletionPlugin) PromoteFull(context.Context, *rov1.RolloutPlugin) error { return nil }
func (p *rpDeletionPlugin) Abort(context.Context, *rov1.RolloutPlugin) error       { return nil }
func (p *rpDeletionPlugin) Restart(context.Context, *rov1.RolloutPlugin) error     { return nil }
func (p *rpDeletionPlugin) DeletionCleanup(context.Context, *rov1.RolloutPlugin) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleanups++
	return p.cleanupErr
}

func (p *rpDeletionPlugin) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cleanups
}

func (p *rpDeletionPlugin) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleanupErr = err
}

// rpPluginManager stands in for the plugin manager: it returns the plugin, or err when set.
type rpPluginManager struct {
	plugin rolloutplugin.ResourcePlugin
	err    error
}

func (m *rpPluginManager) GetPlugin(string) (rolloutplugin.ResourcePlugin, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.plugin, nil
}
func (m *rpPluginManager) IsBuiltinEnabled(string) bool { return true }
func (m *rpPluginManager) EnabledPlugins() (map[string]rolloutplugin.ResourcePlugin, error) {
	return map[string]rolloutplugin.ResourcePlugin{"argoproj/statefulset": m.plugin}, nil
}

// rpOfNoController is a RolloutPlugin of the StatefulSet rp-workload with the finalizers given.
// The component test applies it with ApplyManifestsOfAnotherInstance, so that the controller of
// the e2e tests does not reconcile it.
func rpOfNoController(name string, finalizers ...string) string {
	meta := ""
	if len(finalizers) > 0 {
		meta = "\n  finalizers: [" + strings.Join(finalizers, ", ") + "]"
	}
	return fmt.Sprintf(`
apiVersion: argoproj.io/v1alpha1
kind: RolloutPlugin
metadata:
  name: %s%s
spec:
  workloadRef:
    apiVersion: apps/v1
    kind: StatefulSet
    name: rp-workload
  plugin:
    name: argoproj/statefulset
  strategy:
    canary:
      steps:
      - setWeight: 50
`, name, meta)
}

// rpStatefulSet is a StatefulSet of the given name and number of replicas, with the pod template of
// the other RolloutPlugin tests.
func rpStatefulSet(name string, replicas int) string {
	return fmt.Sprintf(`
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: %[1]s
spec:
  serviceName: %[1]s
  replicas: %[2]d
  selector:
    matchLabels:
      app: %[1]s
  template:
    metadata:
      labels:
        app: %[1]s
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
`, name, replicas)
}

// TestRolloutPluginDeletionCleanupFinalizer builds the RolloutPlugin reconciler with the test's
// clients, a stand-in plugin and a stand-in plugin manager, and calls Reconcile for RolloutPlugins
// that no controller reconciles. It is about what the API server does with the finalizer the
// reconciler adds and with the deletion it waits for: the finalizer is added once and another
// controller's is kept; a deleted RolloutPlugin is cleaned up once and only its finalizer is
// removed; a failed cleanup keeps the finalizer and is retried; a plugin that is not enabled is
// not asked, and one that cannot be reached keeps the finalizer; a RolloutPlugin deleted before it
// was reconciled gets no finalizer, which the API server would refuse.
func TestRolloutPluginDeletionCleanupFinalizer(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const keep = "e2e.argoproj.io/keep"
	s.ApplyManifests(rpStatefulSet("rp-workload", 0))
	s.ApplyManifestsOfAnotherInstance(
		rpOfNoController("add-and-clean", keep) +
			"---" + rpOfNoController("cleanup-fails") +
			"---" + rpOfNoController("not-enabled") +
			"---" + rpOfNoController("unavailable") +
			"---" + rpOfNoController("never-reconciled", keep))
	clients, writes := s.RecordingReconcilerClients()
	rpIf := s.RolloutsClient().ArgoprojV1alpha1().RolloutPlugins(s.Namespace())

	type reconciler struct {
		r       *rolloutplugin.RolloutPluginReconciler
		plugin  *rpDeletionPlugin
		manager *rpPluginManager
		events  *fixtures.RecordedEvents
	}
	newReconciler := func() reconciler {
		plugin := &rpDeletionPlugin{}
		manager := &rpPluginManager{plugin: plugin}
		events := &fixtures.RecordedEvents{}
		return reconciler{
			r: &rolloutplugin.RolloutPluginReconciler{
				Client:            clients.Client,
				ArgoProjClientset: clients.Rollouts,
				PluginManager:     manager,
				Recorder:          events,
			},
			plugin: plugin, manager: manager, events: events,
		}
	}
	reconcile := func(rec reconciler, name string) ctrl.Result {
		t.Helper()
		result, err := rec.r.Reconcile(s.Context, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: s.Namespace(), Name: name}})
		require.NoError(t, err)
		return result
	}
	get := func(name string) *rov1.RolloutPlugin {
		t.Helper()
		rp, err := rpIf.Get(s.Context, name, metav1.GetOptions{})
		require.NoError(t, err)
		return rp
	}
	deleteRP := func(name string) {
		t.Helper()
		require.NoError(t, rpIf.Delete(s.Context, name, metav1.DeleteOptions{}))
	}
	gone := func(name string) {
		t.Helper()
		require.Eventually(t, func() bool {
			_, err := rpIf.Get(s.Context, name, metav1.GetOptions{})
			return k8serrors.IsNotFound(err)
		}, 10*time.Second, 100*time.Millisecond, "%s is still there", name)
	}
	releaseKeep := func(name string) {
		t.Helper()
		_, err := rpIf.Patch(s.Context, name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		require.NoError(t, err)
	}
	// patchesOf are the writes to the object itself, not to its status.
	patchesOf := func(taken []string, name string) []string {
		out := []string{}
		for _, w := range taken {
			if w == "patch rolloutplugins/"+name || strings.HasPrefix(w, "patch rolloutplugins/"+name+" ") {
				out = append(out, w)
			}
		}
		return out
	}
	cleanupFailed := func(message string) string {
		return "Warning RolloutPluginDeletionCleanupFailed: Deletion cleanup failed, deletion will be retried: " + message
	}

	// The finalizer is added once, after the other controller's, which stays.
	rec := newReconciler()
	writes.Take()
	reconcile(rec, "add-and-clean")
	reconcile(rec, "add-and-clean")
	assert.Equal(t, []string{keep, rolloutplugin.DeletionCleanupFinalizer}, get("add-and-clean").Finalizers)
	assert.Equal(t, []string{"patch rolloutplugins/add-and-clean"}, patchesOf(writes.Take(), "add-and-clean"))
	assert.Zero(t, rec.plugin.calls())

	// Deleted: the cleanup runs once, and only its finalizer is removed. The event says the
	// RolloutPlugin is deleted while the other finalizer keeps it.
	deleteRP("add-and-clean")
	rec.events.Take()
	reconcile(rec, "add-and-clean")
	cur := get("add-and-clean")
	assert.NotNil(t, cur.DeletionTimestamp)
	assert.Equal(t, []string{keep}, cur.Finalizers)
	assert.Equal(t, 1, rec.plugin.calls())
	assert.Equal(t, []string{"patch rolloutplugins/add-and-clean"}, writes.Take())
	assert.Equal(t, []string{"Normal RolloutPluginDeleted: RolloutPlugin 'add-and-clean' deleted"}, rec.events.Take())
	reconcile(rec, "add-and-clean")
	assert.Equal(t, 1, rec.plugin.calls(), "the cleanup runs once")
	assert.Empty(t, writes.Take())
	assert.Empty(t, rec.events.Take())
	releaseKeep("add-and-clean")
	gone("add-and-clean")

	// A failed cleanup keeps the finalizer and is retried after 30 s, with an event each time; the
	// RolloutPlugin is gone once the cleanup succeeds.
	rec = newReconciler()
	reconcile(rec, "cleanup-fails")
	rec.plugin.fail(errors.New("conflict patching the workload"))
	deleteRP("cleanup-fails")
	writes.Take()
	for i := 0; i < 2; i++ {
		assert.Equal(t, ctrl.Result{RequeueAfter: 30 * time.Second}, reconcile(rec, "cleanup-fails"))
	}
	assert.Equal(t, []string{rolloutplugin.DeletionCleanupFinalizer}, get("cleanup-fails").Finalizers)
	assert.Empty(t, writes.Take())
	assert.Equal(t, []string{cleanupFailed("conflict patching the workload"), cleanupFailed("conflict patching the workload")}, rec.events.Take())
	rec.plugin.fail(nil)
	assert.Equal(t, ctrl.Result{}, reconcile(rec, "cleanup-fails"))
	assert.Equal(t, 3, rec.plugin.calls())
	assert.Equal(t, []string{"patch rolloutplugins/cleanup-fails"}, writes.Take())
	gone("cleanup-fails")

	// A plugin that is not enabled is not asked to clean up, and the deletion goes on.
	rec = newReconciler()
	reconcile(rec, "not-enabled")
	rec.manager.err = fmt.Errorf("plugin %q is %w", "argoproj/statefulset", rolloutplugin.ErrPluginNotEnabled)
	deleteRP("not-enabled")
	reconcile(rec, "not-enabled")
	assert.Zero(t, rec.plugin.calls())
	gone("not-enabled")

	// A plugin that cannot be reached keeps the finalizer, and the cleanup is retried.
	rec = newReconciler()
	reconcile(rec, "unavailable")
	rec.manager.err = errors.New("plugin process exited")
	deleteRP("unavailable")
	writes.Take()
	rec.events.Take()
	assert.Equal(t, ctrl.Result{RequeueAfter: 30 * time.Second}, reconcile(rec, "unavailable"))
	assert.Zero(t, rec.plugin.calls())
	assert.Equal(t, []string{rolloutplugin.DeletionCleanupFinalizer}, get("unavailable").Finalizers)
	assert.Empty(t, writes.Take())
	assert.Equal(t, []string{cleanupFailed("plugin process exited")}, rec.events.Take())

	// Deleted before the reconciler saw it: it gets no finalizer and nothing is cleaned up. The API
	// server would refuse the finalizer: no finalizer can be added to an object being deleted.
	rec = newReconciler()
	deleteRP("never-reconciled")
	writes.Take()
	reconcile(rec, "never-reconciled")
	assert.Zero(t, rec.plugin.calls())
	assert.Equal(t, []string{keep}, get("never-reconciled").Finalizers)
	assert.Empty(t, writes.Take())
	_, err := rpIf.Patch(s.Context, "never-reconciled", types.MergePatchType,
		[]byte(`{"metadata":{"finalizers":["`+keep+`","`+rolloutplugin.DeletionCleanupFinalizer+`"]}}`), metav1.PatchOptions{})
	assert.True(t, k8serrors.IsInvalid(err) || k8serrors.IsForbidden(err), "a new finalizer on a RolloutPlugin being deleted: %v", err)
	releaseKeep("never-reconciled")
	gone("never-reconciled")
}

// TestRolloutPluginBeforeItsStatefulSet: a RolloutPlugin whose StatefulSet does not exist yet gets
// its finalizer and reports that it cannot read the workload, with the text of the manager's
// cache; once the StatefulSet is created the rollout becomes Healthy without anything done to the
// RolloutPlugin. The reconciler looks again every second while the workload cannot be read, and
// the watch of StatefulSets maps the new StatefulSet to the RolloutPlugin: the test shows that
// one of the two brings it back, not which.
func TestRolloutPluginBeforeItsStatefulSet(t *testing.T) {
	s := fixtures.New(t)
	then := s.Given().
		RolloutPluginObjects(`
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
`).
		SetRolloutPluginSteps(`
- setWeight: 50
- pause: {}`).
		When().
		ApplyManifests().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseDegraded).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			cond := conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionProgressing)
			require.NotNil(s.T(), cond)
			assert.Equal(s.T(), corev1.ConditionFalse, cond.Status)
			assert.Equal(s.T(), conditions.RolloutPluginReconciliationErrorReason, cond.Reason)
			assert.Equal(s.T(), fmt.Sprintf(`Failed to get workload: StatefulSet.apps %q not found`, rp.Name), cond.Message)
			assert.Contains(s.T(), rp.Finalizers, rolloutplugin.DeletionCleanupFinalizer, "the finalizer is added before the workload is read")
			assert.Nil(s.T(), conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec))
		})

	s.ApplyManifests(rpStatefulSet(then.RolloutPluginObj().Name, 1))
	then.When().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		Then().
		Assert(func(t *fixtures.Then) {
			rp := t.GetRolloutPlugin()
			assert.NotEmpty(s.T(), rp.Status.StableRevision)
			assert.Equal(s.T(), rp.Status.StableRevision, rp.Status.UpdatedRevision)
			assert.Nil(s.T(), conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec))
		})
}

// TestRolloutPluginAnalysisTemplateReadFailsOnce: the reconciler reads the AnalysisTemplates of
// the analysis steps from the API server on every pass, to check the spec. One such read fails,
// at a timed pause, where the next pass is the one the pause asks for when it ends. What should
// happen: the failed read is retried, the RolloutPlugin is not left InvalidSpec, and it goes on
// to the analysis step once the pause is over.
func TestRolloutPluginAnalysisTemplateReadFailsOnce(t *testing.T) {
	fixtures.KnownFailure(t, "a failed read of an AnalysisTemplate is reported as InvalidSpec and not retried: test/migration-reports/fix-plans/rolloutplugin-template-read-error-is-invalid-spec.md")
	fixtures.RequireInProcessController(t)
	s := newRolloutPluginTest(t)
	when := s.Given().
		RolloutPluginObjects(rpCanary2Replicas).
		SetRolloutPluginSteps(`
- setWeight: 50
- pause: {duration: 20s}
- analysis:
    templates:
    - templateName: rp-sleep-job
- pause: {}`).
		When().
		ApplyManifests().
		WaitForStatefulSetReady().
		WaitForRolloutPluginStatus(rov1.RolloutPluginPhaseHealthy).
		UpdateStatefulSetImage("quay.io/prometheus/busybox:glibc").
		WaitForRolloutPluginCanaryStepIndex(1).
		WaitForStatefulSetReady()

	fault := s.FailControllerCalls(fixtures.Fault{Verb: "get", Resource: "analysistemplates", Status: 500, Times: 1})
	when.
		WaitForRolloutPluginCondition(func(rp *rov1.RolloutPlugin) bool {
			return rp.Status.CurrentStepIndex != nil && *rp.Status.CurrentStepIndex >= 2
		}, "past the timed pause", 2*time.Minute).
		Then().
		Assert(func(t *fixtures.Then) {
			assert.Equal(s.T(), 1, fault.Hits(), "the fault was hit")
			rp := t.GetRolloutPlugin()
			assert.Nil(s.T(), conditions.GetRolloutPluginCondition(rp.Status, rov1.RolloutPluginConditionInvalidSpec))
		})
}
