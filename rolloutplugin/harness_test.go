package rolloutplugin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	jsonpatch "github.com/evanphx/json-patch/v5"
	appsv1 "k8s.io/api/apps/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// What the reconcile harness keeps in place of the API server and the manager's caches, and the
// reconciler's calls (apicalls.go) that it answers from it. It holds one RolloutPlugin, the
// resourceVersion of its workload, the AnalysisTemplates and the AnalysisRuns. The calls do what
// the API server does with them where a test of this package can see it:
//
//   - a patch of the RolloutPlugin is applied as a JSON merge patch to the object without its
//     status, a patch of its status to the status alone; a patch that carries a resourceVersion
//     other than the stored one is a Conflict (the optimistic lock);
//   - every write gives the object the next resourceVersion; a change of the spec also the next
//     generation, and so does the start of a deletion;
//   - a deleted RolloutPlugin with finalizers keeps them and gets a deletionTimestamp, and is
//     gone once the last one is removed; no finalizer can be added to it meanwhile;
//   - the list of AnalysisRuns returns every run the harness holds in the namespace, as the
//     manager's cache does once it has seen them, so that the runs a RolloutPlugin no longer
//     names in its status are seen too;
//   - a run that is not there, or a template, is NotFound with the text of the API server; a
//     run created with the name of one that is there is AlreadyExists.
//
// Reads are served from the same objects as writes (a cache that is never behind) unless a
// test sets cacheBehind. The workload of a missing name is NotFound with the client's text,
// `statefulsets.apps "<name>" not found`; the manager's cache would say `StatefulSet.apps`.

// apiWrite is a write the reconciler sent through its calls.
type apiWrite struct {
	Verb, Resource, Name, Subresource string
	// Data is the patch that was sent, if the write was a patch.
	Data string
	// Err is the error the write was answered with, nil when it went through.
	Err error
}

// String is "verb resource/name", with "/subresource" where there is one and " -> refused"
// where the write did not go through, as fixtures.RecordedWrites writes it.
func (w apiWrite) String() string {
	s := w.Verb + " " + w.Resource + "/" + w.Name
	if w.Subresource != "" {
		s += "/" + w.Subresource
	}
	if w.Err != nil {
		s += " -> refused"
	}
	return s
}

// apiState is what the harness holds.
type apiState struct {
	key types.NamespacedName
	// rp is the stored RolloutPlugin, nil once it is gone.
	rp *v1alpha1.RolloutPlugin
	// previous is the RolloutPlugin as it was before the last write to it.
	previous *v1alpha1.RolloutPlugin
	// cacheBehind makes reads of the RolloutPlugin through the reconciler's calls return previous,
	// as a cache that has not seen the last write does.
	cacheBehind bool
	// resourceVersion is the last resourceVersion given to an object. All kinds share it, as on
	// a cluster.
	resourceVersion int64

	workloadName string
	workloadRV   string

	templates        map[string]*v1alpha1.AnalysisTemplate
	clusterTemplates map[string]*v1alpha1.ClusterAnalysisTemplate
	// runs are the AnalysisRuns in the order they were created.
	runs []*v1alpha1.AnalysisRun
	// notInCache are the names of runs the list of AnalysisRuns does not return yet: the cache
	// has not seen them.
	notInCache map[string]bool

	// writes are the writes so far; taken is how many of them takeWrites has returned.
	writes []apiWrite
	taken  int

	// createAnalysisRunErr, if set, is asked before each create of an AnalysisRun; an error it
	// returns is the answer of the create, and nothing is created.
	createAnalysisRunErr func(run *v1alpha1.AnalysisRun) error
	// patchStatusErr, patchErr and patchAnalysisRunErr are the same for a patch of the status of
	// the RolloutPlugin, of the RolloutPlugin, and of an AnalysisRun.
	patchStatusErr      func() error
	patchErr            func() error
	patchAnalysisRunErr func(name string) error
	// getTemplateErr is the same for the reads of AnalysisTemplates that go to the API server.
	getTemplateErr func(name string) error
}

var (
	rolloutPluginResource    = v1alpha1.Resource("rolloutplugins")
	analysisRunResource      = v1alpha1.Resource("analysisruns")
	rolloutPluginGroupKind   = v1alpha1.SchemeGroupVersion.WithKind("RolloutPlugin").GroupKind()
	statefulSetGroupVersKind = appsv1.SchemeGroupVersion.WithKind("StatefulSet")
)

// nextResourceVersion returns a new resourceVersion.
func (s *apiState) nextResourceVersion() string {
	s.resourceVersion++
	return strconv.FormatInt(s.resourceVersion, 10)
}

// storeRolloutPlugin makes rp the stored RolloutPlugin with a new resourceVersion, and a new
// generation if bumpGeneration.
func (s *apiState) storeRolloutPlugin(rp *v1alpha1.RolloutPlugin, bumpGeneration bool) {
	s.previous = s.rp
	rp = rp.DeepCopy()
	rp.ResourceVersion = s.nextResourceVersion()
	if bumpGeneration {
		rp.Generation++
	}
	s.rp = rp
}

func (s *apiState) calls() *apiCalls {
	return &apiCalls{
		getRolloutPlugin:                 s.getRolloutPlugin,
		patchRolloutPlugin:               s.patchRolloutPlugin,
		patchRolloutPluginStatus:         s.patchRolloutPluginStatus,
		getWorkload:                      s.getWorkload,
		getAnalysisTemplate:              s.getAnalysisTemplate,
		getClusterAnalysisTemplate:       s.getClusterAnalysisTemplate,
		getCachedAnalysisTemplate:        s.getCachedAnalysisTemplate,
		getCachedClusterAnalysisTemplate: s.getCachedClusterAnalysisTemplate,
		listAnalysisRuns:                 s.listAnalysisRuns,
		getAnalysisRun:                   s.getAnalysisRun,
		createAnalysisRun:                s.createAnalysisRun,
		patchAnalysisRun:                 s.patchAnalysisRun,
		deleteAnalysisRun:                s.deleteAnalysisRun,
	}
}

func (s *apiState) getRolloutPlugin(_ context.Context, key client.ObjectKey, rp *v1alpha1.RolloutPlugin) error {
	stored := s.rp
	if s.cacheBehind && s.previous != nil {
		stored = s.previous
	}
	if key != s.key || stored == nil {
		return apierrors.NewNotFound(rolloutPluginResource, key.Name)
	}
	*rp = *stored.DeepCopy()
	return nil
}

// mergePatch applies a JSON merge patch to obj, refusing it as the API server does when it
// carries a resourceVersion other than the one of obj.
func mergePatch[T any](obj *T, resourceVersion, name string, groupResource schema.GroupResource, data []byte) (*T, error) {
	var meta struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	if meta.Metadata.ResourceVersion != "" && meta.Metadata.ResourceVersion != resourceVersion {
		return nil, apierrors.NewConflict(groupResource, name,
			fmt.Errorf("the object has been modified; please apply your changes to the latest version and try again"))
	}
	doc, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	patched, err := jsonpatch.MergePatch(doc, data)
	if err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	out := new(T)
	if err := json.Unmarshal(patched, out); err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	return out, nil
}

func (s *apiState) patchRolloutPlugin(_ context.Context, rp *v1alpha1.RolloutPlugin, patch client.Patch) error {
	write := apiWrite{Verb: "patch", Resource: "rolloutplugins", Name: rp.Name}
	err := s.applyRolloutPluginPatch(rp, patch, &write, false)
	write.Err = err
	s.writes = append(s.writes, write)
	return err
}

func (s *apiState) patchRolloutPluginStatus(_ context.Context, rp *v1alpha1.RolloutPlugin, patch client.Patch) error {
	write := apiWrite{Verb: "patch", Resource: "rolloutplugins", Name: rp.Name, Subresource: "status"}
	err := s.applyRolloutPluginPatch(rp, patch, &write, true)
	write.Err = err
	s.writes = append(s.writes, write)
	return err
}

func (s *apiState) applyRolloutPluginPatch(rp *v1alpha1.RolloutPlugin, patch client.Patch, write *apiWrite, status bool) error {
	if patch.Type() != types.MergePatchType {
		return fmt.Errorf("the harness takes JSON merge patches only, not %s", patch.Type())
	}
	data, err := patch.Data(rp)
	if err != nil {
		return err
	}
	write.Data = string(data)
	if status && s.patchStatusErr != nil {
		if err := s.patchStatusErr(); err != nil {
			return err
		}
	}
	if !status && s.patchErr != nil {
		if err := s.patchErr(); err != nil {
			return err
		}
	}
	if s.rp == nil || rp.Namespace != s.key.Namespace || rp.Name != s.key.Name {
		return apierrors.NewNotFound(rolloutPluginResource, rp.Name)
	}
	stored := s.rp
	patched, err := mergePatch(stored, stored.ResourceVersion, stored.Name, rolloutPluginResource, data)
	if err != nil {
		return err
	}
	bumpGeneration := false
	if status {
		// The status subresource takes the status of the patch and nothing else.
		status := patched.Status
		patched = stored.DeepCopy()
		patched.Status = status
	} else {
		// The object itself takes everything but the status.
		patched.Status = stored.Status
		patched.ResourceVersion = stored.ResourceVersion
		patched.Generation = stored.Generation
		patched.DeletionTimestamp = stored.DeletionTimestamp
		patched.UID = stored.UID
		if stored.DeletionTimestamp != nil {
			var added []string
			for _, f := range patched.Finalizers {
				if !slices.Contains(stored.Finalizers, f) {
					added = append(added, f)
				}
			}
			if len(added) > 0 {
				return apierrors.NewInvalid(rolloutPluginGroupKind, stored.Name, field.ErrorList{field.Forbidden(field.NewPath("metadata", "finalizers"),
					fmt.Sprintf("no new finalizers can be added if the object is being deleted, found new finalizers %#v", added))})
			}
		}
		bumpGeneration = !apiequality.Semantic.DeepEqual(stored.Spec, patched.Spec)
	}
	if apiequality.Semantic.DeepEqual(stored, patched) {
		// The API server stores nothing for a patch that changes nothing.
		*rp = *stored.DeepCopy()
		return nil
	}
	s.storeRolloutPlugin(patched, bumpGeneration)
	*rp = *s.rp.DeepCopy()
	if s.rp.DeletionTimestamp != nil && len(s.rp.Finalizers) == 0 {
		s.previous, s.rp = s.rp, nil
	}
	return nil
}

func (s *apiState) getWorkload(_ context.Context, key client.ObjectKey, workload *metav1.PartialObjectMetadata) error {
	gvk := workload.GroupVersionKind()
	if key.Namespace != s.key.Namespace || key.Name != s.workloadName || gvk != statefulSetGroupVersKind {
		return apierrors.NewNotFound(schema.GroupResource{Group: gvk.Group, Resource: strings.ToLower(gvk.Kind) + "s"}, key.Name)
	}
	workload.Namespace, workload.Name, workload.ResourceVersion = key.Namespace, key.Name, s.workloadRV
	return nil
}

func (s *apiState) getAnalysisTemplate(_ context.Context, namespace, name string) (*v1alpha1.AnalysisTemplate, error) {
	if s.getTemplateErr != nil {
		if err := s.getTemplateErr(name); err != nil {
			return nil, err
		}
	}
	template := &v1alpha1.AnalysisTemplate{}
	if err := s.getCachedAnalysisTemplate(context.Background(), client.ObjectKey{Namespace: namespace, Name: name}, template); err != nil {
		return nil, err
	}
	return template, nil
}

func (s *apiState) getClusterAnalysisTemplate(_ context.Context, name string) (*v1alpha1.ClusterAnalysisTemplate, error) {
	template := &v1alpha1.ClusterAnalysisTemplate{}
	if err := s.getCachedClusterAnalysisTemplate(context.Background(), client.ObjectKey{Name: name}, template); err != nil {
		return nil, err
	}
	return template, nil
}

func (s *apiState) getCachedAnalysisTemplate(_ context.Context, key client.ObjectKey, template *v1alpha1.AnalysisTemplate) error {
	stored, ok := s.templates[key.Name]
	if !ok || stored.Namespace != key.Namespace {
		return apierrors.NewNotFound(v1alpha1.Resource("analysistemplates"), key.Name)
	}
	*template = *stored.DeepCopy()
	return nil
}

func (s *apiState) getCachedClusterAnalysisTemplate(_ context.Context, key client.ObjectKey, template *v1alpha1.ClusterAnalysisTemplate) error {
	stored, ok := s.clusterTemplates[key.Name]
	if !ok {
		return apierrors.NewNotFound(v1alpha1.Resource("clusteranalysistemplates"), key.Name)
	}
	*template = *stored.DeepCopy()
	return nil
}

func (s *apiState) listAnalysisRuns(_ context.Context, namespace string, list *v1alpha1.AnalysisRunList) error {
	list.Items = nil
	for _, run := range s.runs {
		if run.Namespace == namespace && !s.notInCache[run.Name] {
			list.Items = append(list.Items, *run.DeepCopy())
		}
	}
	return nil
}

func (s *apiState) run(namespace, name string) (int, *v1alpha1.AnalysisRun) {
	for i, run := range s.runs {
		if run.Namespace == namespace && run.Name == name {
			return i, run
		}
	}
	return -1, nil
}

func (s *apiState) getAnalysisRun(_ context.Context, namespace, name string, _ metav1.GetOptions) (*v1alpha1.AnalysisRun, error) {
	_, run := s.run(namespace, name)
	if run == nil {
		return nil, apierrors.NewNotFound(analysisRunResource, name)
	}
	return run.DeepCopy(), nil
}

func (s *apiState) createAnalysisRun(_ context.Context, namespace string, run *v1alpha1.AnalysisRun, _ metav1.CreateOptions) (*v1alpha1.AnalysisRun, error) {
	write := apiWrite{Verb: "create", Resource: "analysisruns", Name: run.Name}
	created, err := s.storeAnalysisRun(namespace, run)
	write.Err = err
	s.writes = append(s.writes, write)
	return created, err
}

func (s *apiState) storeAnalysisRun(namespace string, run *v1alpha1.AnalysisRun) (*v1alpha1.AnalysisRun, error) {
	if s.createAnalysisRunErr != nil {
		if err := s.createAnalysisRunErr(run); err != nil {
			return nil, err
		}
	}
	if _, existing := s.run(namespace, run.Name); existing != nil {
		return nil, apierrors.NewAlreadyExists(analysisRunResource, run.Name)
	}
	created := run.DeepCopy()
	created.Namespace = namespace
	created.UID = types.UID(namespace + "-" + run.Name + "-uid")
	created.ResourceVersion = s.nextResourceVersion()
	created.CreationTimestamp = timeutil.MetaNow()
	s.runs = append(s.runs, created)
	return created.DeepCopy(), nil
}

func (s *apiState) patchAnalysisRun(_ context.Context, namespace, name string, patch []byte) error {
	write := apiWrite{Verb: "patch", Resource: "analysisruns", Name: name, Data: string(patch)}
	write.Err = func() error {
		if s.patchAnalysisRunErr != nil {
			if err := s.patchAnalysisRunErr(name); err != nil {
				return err
			}
		}
		i, run := s.run(namespace, name)
		if run == nil {
			return apierrors.NewNotFound(analysisRunResource, name)
		}
		patched, err := mergePatch(run, run.ResourceVersion, name, analysisRunResource, patch)
		if err != nil {
			return err
		}
		patched.ResourceVersion = s.nextResourceVersion()
		s.runs[i] = patched
		return nil
	}()
	s.writes = append(s.writes, write)
	return write.Err
}

func (s *apiState) deleteAnalysisRun(_ context.Context, namespace, name string) error {
	write := apiWrite{Verb: "delete", Resource: "analysisruns", Name: name}
	i, run := s.run(namespace, name)
	if run == nil {
		write.Err = apierrors.NewNotFound(analysisRunResource, name)
	} else {
		s.runs = slices.Delete(s.runs, i, i+1)
	}
	s.writes = append(s.writes, write)
	return write.Err
}

// takeWrites returns the writes since the last call, oldest first, as strings.
func (s *apiState) takeWrites() []string {
	out := []string{}
	for _, w := range s.writes[s.taken:] {
		out = append(out, w.String())
	}
	s.taken = len(s.writes)
	return out
}

// lastPatchOf returns the data of the last patch of a resource ("rolloutplugins", "analysisruns")
// and subresource ("" for the object) that was sent.
func (s *apiState) lastPatchOf(resource, subresource string) string {
	for i := len(s.writes) - 1; i >= 0; i-- {
		if w := s.writes[i]; w.Verb == "patch" && w.Resource == resource && w.Subresource == subresource {
			return w.Data
		}
	}
	return ""
}
