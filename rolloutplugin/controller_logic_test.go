package rolloutplugin

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// Tables of the decisions of the reconciler that are functions of values: whether the plugin's
// view of the workload is behind the controller's (G-FENCE), which kind of workload a
// RolloutPlugin may reference (G-KIND), and which updates of a RolloutPlugin are reconciled.

// TestPluginViewIsBehind: the plugin's view is behind when the resourceVersion it reports is
// older than the workload's, compared as the API server's numbers are (a longer number is newer).
// A version that is not reported, or that cannot be compared, is never behind.
func TestPluginViewIsBehind(t *testing.T) {
	workload := func(resourceVersion string) metav1.Object {
		return &metav1.ObjectMeta{ResourceVersion: resourceVersion}
	}
	for _, tt := range []struct {
		name     string
		observed *ResourceStatus
		workload string
		behind   bool
	}{
		{name: "older by one", observed: &ResourceStatus{ObservedResourceVersion: "998"}, workload: "999", behind: true},
		{name: "equal", observed: &ResourceStatus{ObservedResourceVersion: "999"}, workload: "999"},
		{name: "newer", observed: &ResourceStatus{ObservedResourceVersion: "1000"}, workload: "999"},
		{name: "not reported", observed: &ResourceStatus{}, workload: "999"},
		{name: "not a number", observed: &ResourceStatus{ObservedResourceVersion: "not-a-number"}, workload: "999"},
		{name: "no status", observed: nil, workload: "999"},
		{name: "the workload's version is not a number", observed: &ResourceStatus{ObservedResourceVersion: "1"}, workload: "abc"},
		{name: "the workload has no version", observed: &ResourceStatus{ObservedResourceVersion: "5"}, workload: ""},
		{name: "a shorter number is older", observed: &ResourceStatus{ObservedResourceVersion: "99"}, workload: "100", behind: true},
		{name: "a longer number is newer", observed: &ResourceStatus{ObservedResourceVersion: "1000"}, workload: "999"},
		{name: "same length, older at the last digit", observed: &ResourceStatus{ObservedResourceVersion: "123"}, workload: "124", behind: true},
		{name: "same length, older at the first digit", observed: &ResourceStatus{ObservedResourceVersion: "199"}, workload: "200", behind: true},
		{name: "same length, newer at the first digit", observed: &ResourceStatus{ObservedResourceVersion: "200"}, workload: "199"},
		{name: "a leading zero is not a version", observed: &ResourceStatus{ObservedResourceVersion: "0999"}, workload: "1000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.behind, pluginViewIsBehind(tt.observed, workload(tt.workload)))
		})
	}
}

// kindPlugin is a plugin that reports a workload kind, or fails to.
type kindPlugin struct {
	fakeResourcePlugin
	gvk schema.GroupVersionKind
	err error
}

func (p *kindPlugin) WatchedGVK() (schema.GroupVersionKind, error) { return p.gvk, p.err }

// TestWorkloadKindFor: a RolloutPlugin's workloadRef must name the group and the kind of workload
// its plugin manages; the version is not compared, and the kind returned is the plugin's. The kind
// is the one registered for the plugin's name when the watches were set up, else the one the
// plugin reports.
func TestWorkloadKindFor(t *testing.T) {
	statefulSet := appsv1.SchemeGroupVersion.WithKind("StatefulSet")
	deployment := appsv1.SchemeGroupVersion.WithKind("Deployment")
	for _, tt := range []struct {
		name          string
		workloadKinds map[string]schema.GroupVersionKind
		plugin        *kindPlugin
		apiVersion    string
		kind          string
		want          schema.GroupVersionKind
		err           string
	}{
		{name: "the kind the plugin manages", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1", kind: "StatefulSet", want: statefulSet},
		{name: "another kind", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1", kind: "Deployment",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got apps/v1 Deployment"},
		{name: "another version of the group: the plugin's version is returned", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1beta2", kind: "StatefulSet", want: statefulSet},
		{name: "another group", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "v1", kind: "StatefulSet",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got v1 StatefulSet"},
		{name: "a group in capitals", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "Apps/v1", kind: "StatefulSet",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got Apps/v1 StatefulSet"},
		{name: "the kind in lower case", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1", kind: "statefulset",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got apps/v1 statefulset"},
		{name: "an apiVersion that does not parse", plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1/beta", kind: "StatefulSet",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got apps/v1/beta StatefulSet"},
		{name: "an apiVersion that does not parse, for a plugin of the core group", plugin: &kindPlugin{gvk: schema.GroupVersionKind{Version: "v1", Kind: "Pod"}},
			apiVersion: "v1/a/b", kind: "Pod", err: "spec.workloadRef must reference a Pod, the kind the plugin manages, got v1/a/b Pod"},
		{name: "the core group", plugin: &kindPlugin{gvk: schema.GroupVersionKind{Version: "v1", Kind: "Pod"}}, apiVersion: "v1", kind: "Pod",
			want: schema.GroupVersionKind{Version: "v1", Kind: "Pod"}},
		{name: "the kind registered for the plugin's name, not asked", workloadKinds: map[string]schema.GroupVersionKind{"argoproj/statefulset": deployment},
			plugin: &kindPlugin{err: errors.New("not asked")}, apiVersion: "apps/v1", kind: "Deployment", want: deployment},
		{name: "a kind registered for another name is not used", workloadKinds: map[string]schema.GroupVersionKind{"another": deployment},
			plugin: &kindPlugin{gvk: statefulSet}, apiVersion: "apps/v1", kind: "Deployment",
			err: "spec.workloadRef must reference a StatefulSet.apps, the kind the plugin manages, got apps/v1 Deployment"},
		{name: "the plugin cannot say", plugin: &kindPlugin{err: errors.New("plugin process exited")}, apiVersion: "apps/v1", kind: "StatefulSet",
			err: "failed to get the workload kind the plugin manages: plugin process exited"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rp := validRolloutPlugin("kind")
			rp.Spec.WorkloadRef.APIVersion, rp.Spec.WorkloadRef.Kind = tt.apiVersion, tt.kind
			r := &RolloutPluginReconciler{workloadKinds: tt.workloadKinds}
			got, err := r.workloadKindFor(rp, tt.plugin)
			if tt.err != "" {
				assert.EqualError(t, err, tt.err)
				assert.Equal(t, schema.GroupVersionKind{}, got)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestShouldReconcileRolloutPluginUpdate: an update of a RolloutPlugin is reconciled when its
// spec changed (a new generation), when its deletion started, when a user set or cleared a
// command of the status (abort, restart, promoteFull), or when the number of pause conditions
// changed; not for a resync (the same resourceVersion) or the controller's own status writes.
func TestShouldReconcileRolloutPluginUpdate(t *testing.T) {
	now := metav1.Now()
	base := func() *v1alpha1.RolloutPlugin {
		return &v1alpha1.RolloutPlugin{
			ObjectMeta: metav1.ObjectMeta{ResourceVersion: "1", Generation: 1},
			Status: v1alpha1.RolloutPluginStatus{
				PauseConditions: []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonCanaryPauseStep}},
			},
		}
	}
	for _, tt := range []struct {
		name      string
		old       func(rp *v1alpha1.RolloutPlugin)
		new       func(rp *v1alpha1.RolloutPlugin)
		reconcile bool
	}{
		{name: "a resync: the same resourceVersion, even with a new generation", new: func(rp *v1alpha1.RolloutPlugin) { rp.Generation = 2 }},
		{name: "a new generation", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Generation = "2", 2 }, reconcile: true},
		{name: "the deletion started", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.DeletionTimestamp = "2", &now }, reconcile: true},
		{name: "the deletion started, with the new generation the API server gives it", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion, rp.Generation, rp.DeletionTimestamp = "2", 2, &now
		}, reconcile: true},
		{name: "a finalizer removed while it is being deleted",
			old: func(rp *v1alpha1.RolloutPlugin) { rp.DeletionTimestamp = &now; rp.Finalizers = []string{"a", "b"} },
			new: func(rp *v1alpha1.RolloutPlugin) {
				rp.ResourceVersion, rp.DeletionTimestamp, rp.Finalizers = "2", &now, []string{"a"}
			}},
		{name: "a finalizer added", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion, rp.Finalizers = "2", []string{DeletionCleanupFinalizer}
		}},
		{name: "abort set", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Status.Abort = "2", true }, reconcile: true},
		{name: "abort cleared", old: func(rp *v1alpha1.RolloutPlugin) { rp.Status.Abort = true },
			new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Status.Abort = "2", false }, reconcile: true},
		{name: "restart set", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Status.Restart = "2", true }, reconcile: true},
		{name: "promoteFull set", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Status.PromoteFull = "2", true }, reconcile: true},
		{name: "the pause conditions cleared (a promote)", new: func(rp *v1alpha1.RolloutPlugin) { rp.ResourceVersion, rp.Status.PauseConditions = "2", nil }, reconcile: true},
		{name: "a pause condition added", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion = "2"
			rp.Status.PauseConditions = append(rp.Status.PauseConditions, v1alpha1.PauseCondition{Reason: v1alpha1.PauseReasonInconclusiveAnalysis})
		}, reconcile: true},
		{name: "a pause condition replaced by another", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion = "2"
			rp.Status.PauseConditions = []v1alpha1.PauseCondition{{Reason: v1alpha1.PauseReasonInconclusiveAnalysis}}
		}},
		{name: "the controller's status: phase, message, step, conditions", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion = "2"
			rp.Status.Phase, rp.Status.Message, rp.Status.CurrentStepIndex = v1alpha1.RolloutPluginPhaseProgressing, "progressing", int32Ptr(1)
			rp.Status.Conditions = []v1alpha1.RolloutPluginCondition{{Type: v1alpha1.RolloutPluginConditionProgressing}}
			rp.Status.Aborted, rp.Status.ControllerPause = true, true
		}},
		{name: "a label and an annotation", new: func(rp *v1alpha1.RolloutPlugin) {
			rp.ResourceVersion, rp.Labels, rp.Annotations = "2", map[string]string{"a": "b"}, map[string]string{"c": "d"}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// newRP is oldRP with the change of the row.
			oldRP := base()
			if tt.old != nil {
				tt.old(oldRP)
			}
			newRP := oldRP.DeepCopy()
			tt.new(newRP)
			assert.Equal(t, tt.reconcile, shouldReconcileRolloutPluginUpdate(oldRP, newRP))
		})
	}
}
