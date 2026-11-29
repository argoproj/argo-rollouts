package rollout

// Tests of what the rollout controller's sync handler decides before it
// asks the cluster for anything, on a lister over a store in memory. None
// of them needs a clientset or a cluster.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/cache"

	listers "github.com/argoproj/argo-rollouts/pkg/client/listers/rollouts/v1alpha1"
	controllerutil "github.com/argoproj/argo-rollouts/utils/controller"
	"github.com/argoproj/argo-rollouts/utils/resourceversion"
)

// TestSyncHandlerBeforeItAsksTheCluster: a key that is no key is an error; a
// Rollout that is gone is nothing to do; and a Rollout that the cache has in
// an older version than the one the controller wrote last is left for a
// later try, so that a pass does not act on a status it has itself replaced
// already.
func TestSyncHandlerBeforeItAsksTheCluster(t *testing.T) {
	ro := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
	ro.ResourceVersion = "100"
	store := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	require.NoError(t, store.Add(ro))
	// Nothing but the lister and the tracker is set: a pass that went on
	// would end the test with a nil pointer.
	c := &Controller{
		reconcilerBase:        reconcilerBase{rolloutsLister: listers.NewRolloutLister(store)},
		rolloutVersionTracker: resourceversion.NewTracker(),
	}
	const key = "default/foo"

	assert.Error(t, c.syncHandler(context.Background(), "not/a/key"))

	c.rolloutVersionTracker.Record(key, "200")
	assert.ErrorIs(t, c.syncHandler(context.Background(), key), controllerutil.StaleCacheError)
	// Again, as long as the cache is behind.
	assert.ErrorIs(t, c.syncHandler(context.Background(), key), controllerutil.StaleCacheError)

	// A Rollout that is gone: nothing to do, and what was noted about it is
	// forgotten, so that a Rollout of the same name that comes later is not
	// held up by it.
	c.rolloutVersionTracker.Record("default/gone", "200")
	assert.NoError(t, c.syncHandler(context.Background(), "default/gone"))
	assert.False(t, c.rolloutVersionTracker.IsCacheStale("default/gone", "1"))
	assert.NoError(t, c.syncHandler(context.Background(), "elsewhere/foo"))
	// The other Rollout is still held.
	assert.True(t, c.rolloutVersionTracker.IsCacheStale(key, "100"))
}
