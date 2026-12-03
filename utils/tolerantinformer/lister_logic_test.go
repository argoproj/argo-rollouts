package tolerantinformer

import (
	"bytes"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/tools/cache"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	testutil "github.com/argoproj/argo-rollouts/test/util"
)

// What the listers and the store of the tolerant informers do besides
// converting a malformed object: what Get says of a name that is not there,
// what List selects, that both return copies, what they make of an object in
// the cache that is of no kind they know, and that every write through the
// store of the informer, whichever way it is reached, keeps typed objects in
// the cache.

// rolloutObject is the Rollout of examples/rollout-canary.yaml in the
// namespace, under the name, with the labels.
func rolloutObject(namespace, name string, labels map[string]string) *unstructured.Unstructured {
	ro := testutil.ObjectFromPath("examples/rollout-canary.yaml")
	ro.SetNamespace(namespace)
	ro.SetName(name)
	ro.SetLabels(labels)
	return ro
}

func rawRolloutIndexer(fi *fakeInformers) cache.Indexer {
	return fi.rollout.(*tolerantRolloutInformer).delegate.Informer().GetIndexer()
}

// TestTolerantGetOfANameThatIsNotThere: Get of a name that the cache does not
// have is the NotFound error of the API server for the kind.
func TestTolerantGetOfANameThatIsNotThere(t *testing.T) {
	fi := newFakeDynamicInformer()
	tests := []struct {
		kind string
		get  func() error
		want string
	}{
		{kind: "Rollout", get: func() error { _, err := fi.rollout.Lister().Rollouts("default").Get("missing"); return err }, want: `rollout.argoproj.io "missing" not found`},
		{kind: "AnalysisRun", get: func() error { _, err := fi.analysisRun.Lister().AnalysisRuns("default").Get("missing"); return err }, want: `analysisrun.argoproj.io "missing" not found`},
		{kind: "AnalysisTemplate", get: func() error {
			_, err := fi.analysisTemplate.Lister().AnalysisTemplates("default").Get("missing")
			return err
		}, want: `analysistemplate.argoproj.io "missing" not found`},
		{kind: "ClusterAnalysisTemplate", get: func() error { _, err := fi.clusterAnalysisTemplate.Lister().Get("missing"); return err }, want: `clusteranalysistemplate.argoproj.io "missing" not found`},
		{kind: "Experiment", get: func() error { _, err := fi.experiment.Lister().Experiments("default").Get("missing"); return err }, want: `experiment.argoproj.io "missing" not found`},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			err := tt.get()
			require.Error(t, err)
			assert.True(t, apierrors.IsNotFound(err), "not a NotFound error: %v", err)
			assert.EqualError(t, err, tt.want)
		})
	}
}

// TestTolerantListersSelectByLabels: List returns the objects that the
// selector selects, in all namespaces or in one.
func TestTolerantListersSelectByLabels(t *testing.T) {
	fi := newFakeDynamicInformer(
		rolloutObject("default", "web", map[string]string{"tier": "web"}),
		rolloutObject("default", "batch", map[string]string{"tier": "batch"}),
		rolloutObject("other", "web-elsewhere", map[string]string{"tier": "web"}),
	)
	names := func(list []*v1alpha1.Rollout, err error) []string {
		require.NoError(t, err)
		out := []string{}
		for _, ro := range list {
			out = append(out, ro.Namespace+"/"+ro.Name)
		}
		return out
	}
	web := labels.SelectorFromSet(labels.Set{"tier": "web"})

	assert.ElementsMatch(t, []string{"default/web", "other/web-elsewhere"}, names(fi.rollout.Lister().List(web)))
	assert.Equal(t, []string{"default/web"}, names(fi.rollout.Lister().Rollouts("default").List(web)))
	assert.ElementsMatch(t, []string{"default/web", "default/batch"}, names(fi.rollout.Lister().Rollouts("default").List(labels.Everything())))
}

// TestTolerantListReturnsIsolatedCopies: what List returns can be changed by
// the caller without changing what the next List returns, as for Get
// (TestListerReturnsIsolatedCopies).
func TestTolerantListReturnsIsolatedCopies(t *testing.T) {
	fi := newFakeDynamicInformer(rolloutObject("default", "web", nil))

	first, err := fi.rollout.Lister().Rollouts("default").List(labels.Everything())
	require.NoError(t, err)
	require.Len(t, first, 1)
	first[0].Spec.Paused = true
	first[0].Labels = map[string]string{"changed": "by the caller"}

	second, err := fi.rollout.Lister().List(labels.Everything())
	require.NoError(t, err)
	require.Len(t, second, 1)
	assert.False(t, second[0].Spec.Paused)
	assert.Nil(t, second[0].Labels)
}

// TestTolerantListersSkipWhatTheyCannotConvert: an object in the cache that
// is neither of the kind of the lister nor unstructured is left out of List,
// with a warning, and Get of it is an error.
func TestTolerantListersSkipWhatTheyCannotConvert(t *testing.T) {
	fi := newFakeDynamicInformer(rolloutObject("default", "web", nil))
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "not-a-rollout"}}
	require.NoError(t, rawRolloutIndexer(fi).Add(pod))

	prev := log.StandardLogger().Out
	defer log.SetOutput(prev)
	logged := &bytes.Buffer{}
	log.SetOutput(logged)

	list, err := fi.rollout.Lister().Rollouts("default").List(labels.Everything())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "web", list[0].Name)
	// What the code does. The warning has the name of the object under an empty key: the
	// logging context of utils/log names an object by its kind, and a Pod without a TypeMeta is of
	// no kind it knows.
	assert.Contains(t, logged.String(), `level=warning msg="tolerantinformer: skipping cache object: unexpected type *v1.Pod" =not-a-rollout namespace=default type="*v1.Pod"`)

	_, err = fi.rollout.Lister().Rollouts("default").Get("not-a-rollout")
	assert.EqualError(t, err, "unexpected type *v1.Pod")
}

// TestTheStoreOfATolerantInformerConvertsWhatItIsGiven: every write through
// the store of a tolerant informer, reached as GetStore or as GetIndexer,
// puts the typed object into the cache, and a write of an object of another
// type is refused and leaves the cache as it was.
func TestTheStoreOfATolerantInformerConvertsWhatItIsGiven(t *testing.T) {
	tests := []struct {
		name  string
		write func(fi *fakeInformers, obj any) error
	}{
		{name: "Add through GetStore", write: func(fi *fakeInformers, obj any) error { return fi.rollout.Informer().GetStore().Add(obj) }},
		{name: "Add through GetIndexer", write: func(fi *fakeInformers, obj any) error { return fi.rollout.Informer().GetIndexer().Add(obj) }},
		{name: "Update through GetIndexer", write: func(fi *fakeInformers, obj any) error { return fi.rollout.Informer().GetIndexer().Update(obj) }},
		{name: "Replace through GetStore", write: func(fi *fakeInformers, obj any) error {
			return fi.rollout.Informer().GetStore().Replace([]any{obj}, "7")
		}},
		{name: "Replace through GetIndexer", write: func(fi *fakeInformers, obj any) error {
			return fi.rollout.Informer().GetIndexer().Replace([]any{obj}, "7")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fi := newFakeDynamicInformer()

			require.NoError(t, tt.write(fi, rolloutObject("default", "web", nil)))
			cached, exists, err := rawRolloutIndexer(fi).GetByKey("default/web")
			require.NoError(t, err)
			require.True(t, exists)
			ro, ok := cached.(*v1alpha1.Rollout)
			require.True(t, ok, "the cache has a %T", cached)
			assert.Equal(t, "web", ro.Name)
			assert.NotNil(t, ro.Spec.Strategy.Canary)

			err = tt.write(fi, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web"}})
			assert.EqualError(t, err, "unexpected type *v1.Pod")
			cached, _, err = rawRolloutIndexer(fi).GetByKey("default/web")
			require.NoError(t, err)
			assert.Same(t, ro, cached, "the cache was changed by a write that was refused")
		})
	}
}
