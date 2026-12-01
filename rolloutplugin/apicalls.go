package rolloutplugin

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	patchtypes "k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	argoprojclient "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/typed/rollouts/v1alpha1"
)

// apiCalls are the calls a reconcile makes to the API server and to the manager's caches, one
// function each, so that the reconciler can be tested without a client. The reconciler builds
// them from Client and ArgoProjClientset on first use (api); a test sets them before that. Only
// the list of RolloutPlugins that maps a workload to its RolloutPlugins
// (findRolloutPluginsForWorkload) is not among them: it is made by the watch, not by a reconcile.
type apiCalls struct {
	// getRolloutPlugin reads a RolloutPlugin from the manager's cache.
	getRolloutPlugin func(ctx context.Context, key client.ObjectKey, rolloutPlugin *v1alpha1.RolloutPlugin) error
	// patchRolloutPlugin sends a patch of a RolloutPlugin, not of its status, and reads the
	// answer into it.
	patchRolloutPlugin func(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin, patch client.Patch) error
	// patchRolloutPluginStatus sends a patch of the status of a RolloutPlugin and reads the
	// answer into it.
	patchRolloutPluginStatus func(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin, patch client.Patch) error
	// getWorkload reads the metadata of a workload, of the kind workload names, from the
	// manager's cache.
	getWorkload func(ctx context.Context, key client.ObjectKey, workload *metav1.PartialObjectMetadata) error
	// getAnalysisTemplate and getClusterAnalysisTemplate read a template from the API server.
	getAnalysisTemplate        func(ctx context.Context, namespace, name string) (*v1alpha1.AnalysisTemplate, error)
	getClusterAnalysisTemplate func(ctx context.Context, name string) (*v1alpha1.ClusterAnalysisTemplate, error)
	// getCachedAnalysisTemplate and getCachedClusterAnalysisTemplate read a template from the
	// manager's cache.
	getCachedAnalysisTemplate        func(ctx context.Context, key client.ObjectKey, template *v1alpha1.AnalysisTemplate) error
	getCachedClusterAnalysisTemplate func(ctx context.Context, key client.ObjectKey, template *v1alpha1.ClusterAnalysisTemplate) error
	// listAnalysisRuns lists the AnalysisRuns of a namespace from the manager's cache.
	listAnalysisRuns func(ctx context.Context, namespace string, list *v1alpha1.AnalysisRunList) error
	// getAnalysisRun, createAnalysisRun, patchAnalysisRun (a JSON merge patch) and
	// deleteAnalysisRun go to the API server.
	getAnalysisRun    func(ctx context.Context, namespace, name string, opts metav1.GetOptions) (*v1alpha1.AnalysisRun, error)
	createAnalysisRun func(ctx context.Context, namespace string, run *v1alpha1.AnalysisRun, opts metav1.CreateOptions) (*v1alpha1.AnalysisRun, error)
	patchAnalysisRun  func(ctx context.Context, namespace, name string, patch []byte) error
	deleteAnalysisRun func(ctx context.Context, namespace, name string) error
}

// api returns the calls of the reconciler, built from its clients the first time unless a test
// set them.
func (r *RolloutPluginReconciler) api() *apiCalls {
	r.callsOnce.Do(func() {
		if r.calls == nil {
			r.calls = r.clientCalls()
		}
	})
	return r.calls
}

// clientCalls makes each call with the client the reconciler has for it.
func (r *RolloutPluginReconciler) clientCalls() *apiCalls {
	return &apiCalls{
		getRolloutPlugin: func(ctx context.Context, key client.ObjectKey, rolloutPlugin *v1alpha1.RolloutPlugin) error {
			return r.Get(ctx, key, rolloutPlugin)
		},
		patchRolloutPlugin: func(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin, patch client.Patch) error {
			return r.Patch(ctx, rolloutPlugin, patch)
		},
		patchRolloutPluginStatus: func(ctx context.Context, rolloutPlugin *v1alpha1.RolloutPlugin, patch client.Patch) error {
			return r.Status().Patch(ctx, rolloutPlugin, patch)
		},
		getWorkload: func(ctx context.Context, key client.ObjectKey, workload *metav1.PartialObjectMetadata) error {
			return r.Client.Get(ctx, key, workload)
		},
		getAnalysisTemplate: func(ctx context.Context, namespace, name string) (*v1alpha1.AnalysisTemplate, error) {
			return r.ArgoProjClientset.ArgoprojV1alpha1().AnalysisTemplates(namespace).Get(ctx, name, metav1.GetOptions{})
		},
		getClusterAnalysisTemplate: func(ctx context.Context, name string) (*v1alpha1.ClusterAnalysisTemplate, error) {
			return r.ArgoProjClientset.ArgoprojV1alpha1().ClusterAnalysisTemplates().Get(ctx, name, metav1.GetOptions{})
		},
		getCachedAnalysisTemplate: func(ctx context.Context, key client.ObjectKey, template *v1alpha1.AnalysisTemplate) error {
			return r.Client.Get(ctx, key, template)
		},
		getCachedClusterAnalysisTemplate: func(ctx context.Context, key client.ObjectKey, template *v1alpha1.ClusterAnalysisTemplate) error {
			return r.Client.Get(ctx, key, template)
		},
		listAnalysisRuns: func(ctx context.Context, namespace string, list *v1alpha1.AnalysisRunList) error {
			return r.Client.List(ctx, list, client.InNamespace(namespace))
		},
		getAnalysisRun: func(ctx context.Context, namespace, name string, opts metav1.GetOptions) (*v1alpha1.AnalysisRun, error) {
			return r.ArgoProjClientset.ArgoprojV1alpha1().AnalysisRuns(namespace).Get(ctx, name, opts)
		},
		createAnalysisRun: func(ctx context.Context, namespace string, run *v1alpha1.AnalysisRun, opts metav1.CreateOptions) (*v1alpha1.AnalysisRun, error) {
			return r.ArgoProjClientset.ArgoprojV1alpha1().AnalysisRuns(namespace).Create(ctx, run, opts)
		},
		patchAnalysisRun: func(ctx context.Context, namespace, name string, patch []byte) error {
			_, err := r.ArgoProjClientset.ArgoprojV1alpha1().AnalysisRuns(namespace).Patch(
				ctx,
				name,
				patchtypes.MergePatchType,
				patch,
				metav1.PatchOptions{},
			)
			return err
		},
		deleteAnalysisRun: func(ctx context.Context, namespace, name string) error {
			return r.ArgoProjClientset.ArgoprojV1alpha1().AnalysisRuns(namespace).Delete(ctx, name, metav1.DeleteOptions{})
		},
	}
}

// analysisRunCreator is the AnalysisRun client that analysisutil.CreateWithCollisionCounter is
// given. That function makes two calls of the client, the create of a run and the get of the run
// that has its name, and this sends them through createAnalysisRun and getAnalysisRun. Its other
// methods are those of the embedded client: the reconciler's ArgoProjClientset, or nil in a test
// that has none (CreateWithCollisionCounter calls no other method).
type analysisRunCreator struct {
	argoprojclient.AnalysisRunInterface
	namespace string
	calls     *apiCalls
}

func (c analysisRunCreator) Create(ctx context.Context, run *v1alpha1.AnalysisRun, opts metav1.CreateOptions) (*v1alpha1.AnalysisRun, error) {
	return c.calls.createAnalysisRun(ctx, c.namespace, run, opts)
}

func (c analysisRunCreator) Get(ctx context.Context, name string, opts metav1.GetOptions) (*v1alpha1.AnalysisRun, error) {
	return c.calls.getAnalysisRun(ctx, c.namespace, name, opts)
}
