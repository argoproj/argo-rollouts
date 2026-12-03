package tolerantinformer

import (
	"bytes"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	testutil "github.com/argoproj/argo-rollouts/test/util"
)

// TestWhatTheTolerantDecodeKeepsOfAMalformedObject: an object is put into the
// store of its tolerant informer, as the informer puts in what it lists, and
// read back with the lister. What comes back is compared with the object as
// it was given, decoded without tolerance, less the fields the row says are
// lost. A malformed object is logged as such, with its namespace and name.
func TestWhatTheTolerantDecodeKeepsOfAMalformedObject(t *testing.T) {
	// The Rollout of test/e2e/expectedfailures/malformed-rollout.yaml, with a
	// field before its template (revisionHistoryLimit), one after it
	// (workloadRef), a field of its container after the resources (workingDir)
	// and a status. memory is the value of its one request.
	rollout := func(memory string) *unstructured.Unstructured {
		ro := testutil.ObjectFromPath("test/e2e/expectedfailures/malformed-rollout.yaml")
		ro.SetNamespace(dummyNamespace)
		require.NoError(t, unstructured.SetNestedField(ro.Object, int64(5), "spec", "revisionHistoryLimit"))
		require.NoError(t, unstructured.SetNestedMap(ro.Object, map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "name": "guestbook"}, "spec", "workloadRef"))
		containers, _, err := unstructured.NestedSlice(ro.Object, "spec", "template", "spec", "containers")
		require.NoError(t, err)
		require.NoError(t, unstructured.SetNestedField(containers[0].(map[string]any), memory, "resources", "requests", "memory"))
		require.NoError(t, unstructured.SetNestedField(containers[0].(map[string]any), "/app", "workingDir"))
		require.NoError(t, unstructured.SetNestedSlice(ro.Object, containers, "spec", "template", "spec", "containers"))
		require.NoError(t, unstructured.SetNestedMap(ro.Object, map[string]any{"phase": "Healthy", "currentPodHash": "5b9d8f7c4", "stableRS": "5b9d8f7c4"}, "status"))
		return ro
	}
	// The AnalysisRun of test/e2e/expectedfailures/malformed-analysisrun.yaml,
	// with arguments (before its metrics), the request to terminate (after
	// them) and a status.
	analysisRun := func(memory string) *unstructured.Unstructured {
		ar := testutil.ObjectFromPath("test/e2e/expectedfailures/malformed-analysisrun.yaml")
		ar.SetNamespace(dummyNamespace)
		require.NoError(t, unstructured.SetNestedSlice(ar.Object, []any{map[string]any{"name": "service", "value": "guestbook"}}, "spec", "args"))
		require.NoError(t, unstructured.SetNestedField(ar.Object, true, "spec", "terminate"))
		metrics, _, err := unstructured.NestedSlice(ar.Object, "spec", "metrics")
		require.NoError(t, err)
		containers, _, err := unstructured.NestedSlice(metrics[0].(map[string]any), "provider", "job", "spec", "template", "spec", "containers")
		require.NoError(t, err)
		require.NoError(t, unstructured.SetNestedField(containers[0].(map[string]any), memory, "resources", "requests", "memory"))
		require.NoError(t, unstructured.SetNestedSlice(metrics[0].(map[string]any), containers, "provider", "job", "spec", "template", "spec", "containers"))
		require.NoError(t, unstructured.SetNestedSlice(ar.Object, metrics, "spec", "metrics"))
		require.NoError(t, unstructured.SetNestedMap(ar.Object, map[string]any{"phase": "Running", "message": "measuring"}, "status"))
		return ar
	}
	getRollout := func(fi *fakeInformers) (runtime.Object, error) {
		return fi.rollout.Lister().Rollouts(dummyNamespace).Get("malformed-rollout")
	}
	getAnalysisRun := func(fi *fakeInformers) (runtime.Object, error) {
		return fi.analysisRun.Lister().AnalysisRuns(dummyNamespace).Get("malformed-analysis")
	}
	rolloutRequest := []string{"spec", "template", "spec", "containers", "0", "resources", "requests", "memory"}
	analysisRunRequest := []string{"spec", "metrics", "0", "provider", "job", "spec", "template", "spec", "containers", "0", "resources", "requests", "memory"}

	tests := []struct {
		name   string
		object *unstructured.Unstructured
		get    func(fi *fakeInformers) (runtime.Object, error)
		typed  func() runtime.Object
		// lost are the fields of the object that do not come back.
		lost [][]string
		// warning is the warning logged for the object, "" for none.
		warning string
	}{
		{
			name:   "a Rollout whose request is a quantity comes back whole",
			object: rollout("64Mi"),
			get:    getRollout,
			typed:  func() runtime.Object { return &v1alpha1.Rollout{} },
		},
		{
			// What the code does. The request is no quantity, so the object is
			// decoded with encoding/json, which stops at that value: json.Marshal
			// writes the keys of a map in order, and encoding/json gives up at
			// the first error of a field's UnmarshalJSON. What sorts before the
			// value comes back, everything after it is lost: the workingDir of
			// the container, the workloadRef and the whole status. The comment of coerceToTyped says that
			// encoding/json "continues past invalid fields"; it does not. The
			// controller sees such a Rollout without its status.
			name:    "a Rollout whose request is no quantity loses everything after it, its status among it",
			object:  rollout("invalid"),
			get:     getRollout,
			typed:   func() runtime.Object { return &v1alpha1.Rollout{} },
			lost:    [][]string{rolloutRequest, {"spec", "template", "spec", "containers", "0", "workingDir"}, {"spec", "workloadRef"}, {"status"}},
			warning: `level=warning msg="malformed object: quantities must match the regular expression '^([+-]?[0-9.]+)([eEinumkKMGTP]*[-+]?[0-9]*)$'" namespace=dummy-namespace rollout=malformed-rollout`,
		},
		{
			name:   "an AnalysisRun whose request is a quantity comes back whole",
			object: analysisRun("64Mi"),
			get:    getAnalysisRun,
			typed:  func() runtime.Object { return &v1alpha1.AnalysisRun{} },
		},
		{
			// What the code does. As for the Rollout: of an AnalysisRun whose
			// request is no quantity, spec.terminate comes back false and the
			// status empty. The controller does not see that it is told to
			// terminate such a run.
			name:    "an AnalysisRun whose request is no quantity loses everything after it, the request to terminate and its status among it",
			object:  analysisRun("invalid"),
			get:     getAnalysisRun,
			typed:   func() runtime.Object { return &v1alpha1.AnalysisRun{} },
			lost:    [][]string{analysisRunRequest, {"spec", "terminate"}, {"status"}},
			warning: `level=warning msg="malformed object: quantities must match the regular expression '^([+-]?[0-9.]+)([eEinumkKMGTP]*[-+]?[0-9]*)$'" analysisrun=malformed-analysis namespace=dummy-namespace`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prev := log.StandardLogger().Out
			logged := &bytes.Buffer{}
			log.SetOutput(logged)
			fi := newFakeDynamicInformer(tt.object)
			log.SetOutput(prev)
			if tt.warning == "" {
				assert.NotContains(t, logged.String(), "malformed object")
			} else {
				assert.Contains(t, logged.String(), tt.warning)
				assert.Equal(t, 1, bytes.Count(logged.Bytes(), []byte("malformed object")), "the object is decoded once")
			}

			got, err := tt.get(fi)
			require.NoError(t, err)

			kept := tt.object.DeepCopy()
			for _, path := range tt.lost {
				removeField(t, kept.Object, path)
			}
			want := tt.typed()
			require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(kept.Object, want), "what is kept is well formed")
			assert.Equal(t, want, got)
		})
	}
}

// removeField removes the field at the path, in which a number is the index
// of an element of a list.
func removeField(t *testing.T, obj map[string]any, path []string) {
	t.Helper()
	var current any = obj
	for i, step := range path {
		last := i == len(path)-1
		switch node := current.(type) {
		case map[string]any:
			if last {
				_, ok := node[step]
				require.True(t, ok, "no field %v", path)
				delete(node, step)
				return
			}
			current = node[step]
		case []any:
			index := 0
			for _, c := range step {
				index = index*10 + int(c-'0')
			}
			require.Less(t, index, len(node), "no field %v", path)
			current = node[index]
		default:
			t.Fatalf("no field %v", path)
		}
	}
}
