package fixtures

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/tools/cache"
	watchutil "k8s.io/client-go/tools/watch"
	retryutil "k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"

	"github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/abort"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/promote"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/restart"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/retry"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/status"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/cmd/undo"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options"
	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/viewcontroller"
	rolloututil "github.com/argoproj/argo-rollouts/utils/rollout"
	unstructuredutil "github.com/argoproj/argo-rollouts/utils/unstructured"
)

type When struct {
	*Common
}

// GitHub action runners are slow and unpredictable.
// Current backoff is about 15 seconds. It used to be less than a second.
// If you see more flaky tests in the future try increasing the values here.
var reconcileBackoff = wait.Backoff{
	Duration: 100 * time.Millisecond,
	Factor:   1.5,
	Jitter:   0.1,
	Steps:    12,
}

func (w *When) ApplyManifests(yaml ...string) *When {
	var objects []*unstructured.Unstructured
	if len(yaml) == 0 {
		if w.rollout == nil {
			w.t.Fatal("No rollout to create")
		}
		objects = w.objects
	} else {
		objects = w.parseTextToObjects(yaml[0])
	}
	for _, obj := range objects {
		if obj.GetKind() == "Rollout" {
			w.injectDelays(obj)
			w.injectImagePrefix(obj)
		}
		if obj.GetKind() == "Ingress" {
			w.injectIngressAnnotations(obj)
		}
		w.applyObject(obj)
	}
	return w
}

func (w *When) DeleteObject(kind, name string) *When {
	w.deleteObject(kind, name)
	return w
}

// injectDelays adds postStart/preStop handlers to slow down readiness/termination by adding a
// preStart and postStart handlers which sleeps for the specified duration.
func (w *When) injectDelays(un *unstructured.Unstructured) {
	if E2EPodDelay == 0 {
		return
	}
	sleepHandler := corev1.LifecycleHandler{
		Exec: &corev1.ExecAction{
			Command: []string{"sleep", strconv.Itoa(E2EPodDelay)},
		},
	}
	lifecycle := corev1.Lifecycle{
		PostStart: &sleepHandler,
		PreStop:   &sleepHandler,
	}
	lifecycleObj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&lifecycle)
	w.CheckError(err)
	containersIf, _, err := unstructured.NestedSlice(un.Object, "spec", "template", "spec", "containers")
	w.CheckError(err)
	container := containersIf[0].(map[string]any)
	container["lifecycle"] = lifecycleObj
	containersIf[0] = container
	err = unstructured.SetNestedSlice(un.Object, containersIf, "spec", "template", "spec", "containers")
	w.CheckError(err)
}

// injectImagePrefix prefixes images used in tests with a prefix. Useful if container registries are blocked
func (w *When) injectImagePrefix(un *unstructured.Unstructured) {
	imagePrefix := os.Getenv(EnvVarE2EImagePrefix)
	if imagePrefix == "" {
		return
	}
	containersIf, _, err := unstructured.NestedSlice(un.Object, "spec", "template", "spec", "containers")
	w.CheckError(err)
	container := containersIf[0].(map[string]any)
	container["image"] = imagePrefix + container["image"].(string)
	containersIf[0] = container
	err = unstructured.SetNestedSlice(un.Object, containersIf, "spec", "template", "spec", "containers")
	w.CheckError(err)
}

// injectIngressAnnotations injects ingress annotations defined in environment variables. Currently
// E2E_ALB_INGESS_ANNOTATIONS
func (w *When) injectIngressAnnotations(un *unstructured.Unstructured) {
	annotations := un.GetAnnotations()
	if len(annotations) == 0 {
		return
	}
	if annotations["kubernetes.io/ingress.class"] == "alb" && len(E2EALBIngressAnnotations) > 0 {
		for k, v := range E2EALBIngressAnnotations {
			annotations[k] = v
		}
		un.SetAnnotations(annotations)
	}
}

func (w *When) UpdateSpec(texts ...string) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	var patchBytes []byte
	if len(texts) == 0 {
		nowStr := time.Now().Format(time.RFC3339Nano)
		patchBytes = []byte(fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{"update":"%s"}}}}}`, nowStr))
		w.log.Infof("Updated rollout pod spec: %s", nowStr)
	} else {
		var err error
		patchBytes, err = yaml.YAMLToJSON([]byte(texts[0]))
		w.CheckError(err)
		w.log.Infof("Updated rollout spec: %s", string(patchBytes))
	}
	_, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Patch(w.Context, w.rollout.GetName(), types.MergePatchType, patchBytes, metav1.PatchOptions{})
	w.CheckError(err)
	return w
}

func (w *When) UpdateVersion(version string) *When {
	patchBytes := []byte(fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{"version":"%s"}}}}}`, version))
	w.log.Infof("Updated rollout to version: %s", version)
	return w.UpdateSpec(string(patchBytes))
}

// UpdateWorkloadRef updates the workload referenced by the rollout (e.g., deployment)
func (w *When) UpdateWorkloadRef(deploymentName string, texts ...string) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}

	currentRo, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(err)
	if currentRo.Spec.WorkloadRef == nil {
		w.t.Fatal("Rollout does not have workloadRef")
	}

	var patchBytes []byte
	if len(texts) == 0 {
		nowStr := time.Now().Format(time.RFC3339Nano)
		patchBytes = []byte(fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{"update":"%s"}}}}}`, nowStr))
		w.log.Infof("Updating workload ref deployment with timestamp: %s", nowStr)
	} else {
		var err error
		patchBytes, err = yaml.YAMLToJSON([]byte(texts[0]))
		w.CheckError(err)
		w.log.Infof("Updating workload ref deployment: %s", string(patchBytes))
	}

	_, err = w.kubeClient.AppsV1().Deployments(w.namespace).Patch(
		w.Context,
		deploymentName,
		types.MergePatchType,
		patchBytes,
		metav1.PatchOptions{},
	)
	w.CheckError(err)
	w.log.Infof("Updated workload ref deployment: %s", deploymentName)
	return w
}

func (w *When) PromoteRollout() *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	w.waitForPauseConditionsSet()
	_, err := promote.PromoteRollout(w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace), w.rollout.GetName(), false, false, false)
	w.CheckError(err)
	w.log.Info("Promoted rollout")
	w.clearControllerPauseIfNeeded()
	return w
}

func (w *When) PromoteRolloutFull() *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	w.waitForPauseConditionsSet()
	_, err := promote.PromoteRollout(w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace), w.rollout.GetName(), false, false, true)
	w.CheckError(err)
	w.log.Info("Promoted rollout fully")
	w.clearControllerPauseIfNeeded()
	return w
}

func (w *When) AbortRollout() *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	_, err := abort.AbortRollout(w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace), w.rollout.GetName())
	w.CheckError(err)
	w.log.Info("Aborted rollout")
	return w
}

func (w *When) RetryRollout() *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	_, err := retry.RetryRollout(w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace), w.rollout.GetName())
	w.CheckError(err)
	w.log.Info("Retried rollout")
	return w
}

func (w *When) UndoRollout(toRevision int64) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	_, err := undo.RunUndoRollout(w.dynamicClient.Resource(v1alpha1.RolloutGVR).Namespace(w.namespace), w.kubeClient, w.rollout.GetName(), toRevision)
	w.CheckError(err)
	w.log.Infof("Undo rollout to %d", toRevision)
	return w
}

func (w *When) RestartRollout() *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	_, err := restart.RestartRollout(w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace), w.rollout.GetName(), nil)
	w.CheckError(err)
	w.log.Info("Restarted rollout")
	return w
}

func (w *When) ScaleRollout(scale int) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	patchStr := fmt.Sprintf(`{"spec":{"replicas":%d}}`, scale)
	_, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Patch(w.Context, w.rollout.GetName(), types.MergePatchType, []byte(patchStr), metav1.PatchOptions{})
	w.CheckError(err)
	w.log.Infof("Scaled rollout to %d", scale)
	return w
}

// ScaleRolloutWithWorkloadRef scales a rollout with workload reference using JSON patch
// to ensure only the replicas field is modified and template remains untouched
func (w *When) ScaleRolloutWithWorkloadRef(scale int) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}

	currentRo, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(err)
	w.log.Infof("Current rollout replicas: %d, workloadRef: %v", *currentRo.Spec.Replicas, currentRo.Spec.WorkloadRef != nil)

	// Create JSON patch that only modifies replicas
	patch := []map[string]interface{}{
		{
			"op":    "replace",
			"path":  "/spec/replicas",
			"value": scale,
		},
	}

	patchBytes, err := json.Marshal(patch)
	w.CheckError(err)

	_, err = w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Patch(
		w.Context,
		w.rollout.GetName(),
		types.JSONPatchType,
		patchBytes,
		metav1.PatchOptions{},
	)
	w.CheckError(err)

	// Verify the patch was successful
	updatedRo, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(err)
	w.log.Infof("Scaled rollout with workload ref to %d (actual: %d)", scale, *updatedRo.Spec.Replicas)

	return w
}

func (w *When) Sleep(d time.Duration) *When {
	w.log.Infof("Sleeping %s", d)
	time.Sleep(d)
	return w
}

// UpdateResource modifies the specified resource
func (w *When) UpdateResource(gvr schema.GroupVersionResource, name string, update func(res *unstructured.Unstructured) error) *When {
	err := retryutil.RetryOnConflict(retryutil.DefaultRetry, func() error {
		client := w.dynamicClient.Resource(gvr).Namespace(w.namespace)
		res, err := client.Get(w.Context, name, metav1.GetOptions{})
		w.CheckError(err)
		w.guard(func() { err = update(res) })
		w.CheckError(err)
		_, err = client.Update(w.Context, res, metav1.UpdateOptions{})
		return err
	})
	w.CheckError(err)
	return w
}

// PatchSpec patches the rollout
func (w *When) PatchSpec(patch string) *When {
	if w.rollout == nil {
		w.t.Fatal("Rollout not set")
	}
	// convert YAML patch to JSON patch
	var patchObj map[string]any
	err := yaml.Unmarshal([]byte(patch), &patchObj)
	w.CheckError(err)
	jsonPatch, err := json.Marshal(patchObj)
	w.CheckError(err)

	// Apply patch
	err = retryutil.RetryOnConflict(retryutil.DefaultRetry, func() error {
		ro, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
		w.CheckError(err)
		originalBytes, err := json.Marshal(ro)
		w.CheckError(err)
		newRolloutBytes, err := strategicpatch.StrategicMergePatch(originalBytes, jsonPatch, rov1.Rollout{})
		w.CheckError(err)
		var newRollout rov1.Rollout
		err = json.Unmarshal(newRolloutBytes, &newRollout)
		w.CheckError(err)
		_, err = w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Update(w.Context, &newRollout, metav1.UpdateOptions{})
		return err
	})
	w.CheckError(err)
	w.log.Infof("Patched rollout: %s", string(jsonPatch))
	return w
}

func (w *When) WaitForRolloutStatus(status string, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		s, _ := rolloututil.GetRolloutPhase(ro)
		return string(s) == status
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("status=%s", status), timeout...)
}

func (w *When) WaitForRolloutMessage(message string, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		_, m := rolloututil.GetRolloutPhase(ro)
		return m == message
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("message=%s", message), timeout...)
}

func (w *When) MarkPodsReady(revision string, count int, timeouts ...time.Duration) *When {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	timeout := E2EWaitTimeout
	if len(timeouts) > 0 {
		timeout = timeouts[0]
	}
	timeoutCh := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timeoutCh <- true
	}()
	for {
		select {
		case <-ticker.C:
			marked := w.Common.MarkPodsReady(revision, count)
			count -= marked
			if count <= 0 {
				return w
			}
		case <-timeoutCh:
			w.t.Fatalf("timeout after %v waiting for marking pods ready", timeout)
		}
	}
}

func (w *When) WaitForRevisionPodCount(revision string, count int, timeouts ...time.Duration) *When {
	checkCount := func(ro *rov1.Rollout) bool {
		actual := 0
		pods := w.GetPodsByRevision(revision)
		for _, pod := range pods.Items {
			if pod.DeletionTimestamp != nil {
				continue
			}
			actual += 1
		}
		return actual == count
	}
	return w.WaitForRolloutCondition(checkCount, fmt.Sprintf("rev=%s podcount=%d", revision, count), timeouts...)

}

func (w *When) Wait(duration time.Duration) *When {
	time.Sleep(duration)
	return w
}

// WatchRolloutStatus returns success if Rollout becomes Healthy within timeout period
// Returns error is Rollout becomes Degraded or times out
func (w *When) WatchRolloutStatus(expectedStatus string, timeouts ...time.Duration) *When {
	timeout := E2EWaitTimeout
	if len(timeouts) > 0 {
		timeout = timeouts[0]
	}

	iostreams, _, _, _ := genericclioptions.NewTestIOStreams()
	statusOptions := status.StatusOptions{
		Watch:   true,
		Timeout: timeout,
		ArgoRolloutsOptions: options.ArgoRolloutsOptions{
			RolloutsClient: w.rolloutClient,
			KubeClient:     w.kubeClient,
			Log:            w.log.Logger,
			IOStreams:      iostreams,
		},
	}

	controller := viewcontroller.NewRolloutViewController(w.namespace, w.rollout.GetName(), w.kubeClient, w.rolloutClient)
	ctx, cancel := context.WithCancel(w.Context)
	controller.Start(ctx)

	rolloutUpdates := make(chan *rollout.RolloutInfo)
	controller.RegisterCallback(func(roInfo *rollout.RolloutInfo) {
		rolloutUpdates <- roInfo
	})

	go controller.Run(ctx)
	finalStatus := statusOptions.WatchStatus(ctx.Done(), rolloutUpdates)

	controller.DeregisterCallbacks()

	cancel()
	close(rolloutUpdates)

	if finalStatus == expectedStatus {
		w.log.Infof("expected status %s", finalStatus)
	} else {
		w.t.Fatalf("unexpected status %s", finalStatus)
	}

	return w
}

func (w *When) WaitForRolloutCanaryStepIndex(index int32, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		if ro.Status.CurrentStepIndex == nil || *ro.Status.CurrentStepIndex != index {
			return false
		}
		if ro.Spec.Strategy.Canary.Steps[*ro.Status.CurrentStepIndex].Pause != nil {
			// Special case for pause to deal with test timing issues. If we are waiting for a step
			// index, and that step is a pause step, we should also block until we *also* see the
			// pause condition saved in the rollout. This is because the controller increments the
			// step index in one reconciliation, and adds the pause condition in the next.
			// Without this convenience check, tests would always have to do
			//      WaitForRolloutCanaryStepIndex(N).
			//      WaitForRolloutStatus("Paused").
			// which would be annoying.
			status, _ := rolloututil.GetRolloutPhase(ro)
			return status == "Paused"
		}
		return true
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("status.currentStepIndex=%d", index), timeout...)
}

func (w *When) WaitForRolloutAvailableReplicas(count int32, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		return ro.Status.AvailableReplicas == count
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("status.availableReplicas=%d", count), timeout...)
}

func (w *When) WaitForRolloutReplicas(count int32, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		return ro.Status.Replicas == count
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("status.replicas=%d", count), timeout...)
}

// WaitForRolloutCanaryWeight waits until the rollout reports the given canary traffic weight.
func (w *When) WaitForRolloutCanaryWeight(weight int32, timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		return ro.Status.Canary.Weights != nil && ro.Status.Canary.Weights.Canary.Weight == weight
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("status.canary.weights.canary.weight=%d", weight), timeout...)
}

func (w *When) WaitForActiveRevision(revision string, timeout ...time.Duration) *When {
	rs := w.GetReplicaSetByRevision(revision)
	checkStatus := func(ro *rov1.Rollout) bool {
		return ro.Status.BlueGreen.ActiveSelector == rs.Labels[rov1.DefaultRolloutUniqueLabelKey]
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("active revision=%s", revision), timeout...)
}

func (w *When) WaitForRolloutStepPluginRunning(timeout ...time.Duration) *When {
	checkStatus := func(ro *rov1.Rollout) bool {
		for _, s := range ro.Status.Canary.StepPluginStatuses {
			if s.Index == *ro.Status.CurrentStepIndex && s.Operation == rov1.StepPluginOperationRun && s.Phase == v1alpha1.StepPluginPhaseRunning {
				return true
			}
		}
		return false
	}
	return w.WaitForRolloutCondition(checkStatus, fmt.Sprintf("stepPluginStatus[currentIndex].phase=Running"), timeout...)
}

func (w *When) WaitForRolloutCondition(test func(ro *rov1.Rollout) bool, condition string, timeouts ...time.Duration) *When {
	w.t.Helper()
	start := time.Now()
	w.log.Infof("Waiting for condition: %s", condition)
	rolloutIf := w.dynamicClient.Resource(rov1.RolloutGVR).Namespace(w.namespace)
	ro, err := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(err)
	retryWatcher, err := watchutil.NewRetryWatcher(ro.GetResourceVersion(), &cache.ListWatch{
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			opts := metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("metadata.name=%s", w.rollout.GetName())).String()}
			return w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Watch(w.Context, opts)
		},
	})
	w.CheckError(err)
	defer retryWatcher.Stop()
	timeout := E2EWaitTimeout
	if len(timeouts) > 0 {
		timeout = timeouts[0]
	}
	timeoutCh := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timeoutCh <- true
	}()
	// The watch begins with the rollout as it is and then reports its
	// changes. Now and then a change does not arrive: the rollout is in the
	// state that is waited for, as the dump after the timeout shows, and the
	// wait has not seen it. So whenever the watch has been silent for a
	// while, look at the rollout itself.
	quiet := time.NewTicker(waitQuietCheck)
	defer quiet.Stop()
	for {
		select {
		case event := <-retryWatcher.ResultChan():
			quiet.Reset(waitQuietCheck)
			ro, ok := event.Object.(*rov1.Rollout)
			if ok {
				if w.guardBool(func() bool { return test(ro) }) {
					//w.PrintRollout(ro)
					w.log.Infof("Condition '%s' met after %v", condition, time.Since(start).Truncate(time.Second))
					return w
				}
			} else {
				w.t.Fatal("not ok")
			}
		case <-quiet.C:
			if w.rolloutConditionHolds(test) {
				w.log.Warnf("Condition '%s' holds, and the watch has not reported it: nothing came from the watch for %v", condition, waitQuietCheck)
				return w
			}
		case <-timeoutCh:
			w.t.Fatalf("timeout after %v waiting for condition %s", timeout, condition)
		}
	}
}

// waitQuietCheck is how long WaitForRolloutCondition lets its watch be silent
// before it looks at the rollout as it is.
const waitQuietCheck = 15 * time.Second

// rolloutConditionHolds reports whether the condition holds for the rollout as
// it is now. It does not hold for a rollout whose controller has not yet seen
// its latest spec: that status is about the spec before.
func (w *When) rolloutConditionHolds(test func(ro *rov1.Rollout) bool) bool {
	ro, err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	if err != nil {
		w.log.Warnf("could not look at the rollout: %v", err)
		return false
	}
	if ro.Status.ObservedGeneration != strconv.FormatInt(ro.Generation, 10) {
		return false
	}
	return w.guardBool(func() bool { return test(ro) })
}

// WaitForRolloutConditionToNotExist this function will check for the condition to exist for the given duration, if it is found
// the test fails.
func (w *When) WaitForRolloutConditionToNotExist(test func(ro *rov1.Rollout) bool, condition string, timeout time.Duration) *When {
	start := time.Now()
	w.log.Infof("Waiting for condition to not exist: %s", condition)
	rolloutIf := w.dynamicClient.Resource(rov1.RolloutGVR).Namespace(w.namespace)
	ro, err := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(err)
	retryWatcher, err := watchutil.NewRetryWatcher(ro.GetResourceVersion(), &cache.ListWatch{
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			opts := metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("metadata.name=%s", w.rollout.GetName())).String()}
			return w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Watch(w.Context, opts)
		},
	})
	w.CheckError(err)
	defer retryWatcher.Stop()
	timeoutCh := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timeoutCh <- true
	}()
	for {
		select {
		case event := <-retryWatcher.ResultChan():
			ro, ok := event.Object.(*rov1.Rollout)
			if ok {
				if w.guardBool(func() bool { return test(ro) }) {
					//w.PrintRollout(ro)
					w.log.Infof("Condition '%s' met after %v", condition, time.Since(start).Truncate(time.Second))
					w.t.Fatal("not ok")
				}
			}
		case <-timeoutCh:
			w.t.Logf("Condition %s not found after %v", condition, timeout)
			return w
		}
	}
}

// WaitFor waits until the condition holds, checking it four times a second,
// and fails the test when it does not within E2E_WAIT_TIMEOUT. It is for a
// state that none of the other Wait helpers covers. What is said about the
// condition goes into the log and into the failure.
func (w *When) WaitFor(what string, condition func(w *When) bool) *When {
	w.t.Helper()
	w.log.Infof("Waiting for: %s", what)
	start := time.Now()
	for {
		if w.guardBool(func() bool { return condition(w) }) {
			w.log.Infof("'%s' met after %v", what, time.Since(start).Truncate(time.Second))
			return w
		}
		if time.Since(start) > E2EWaitTimeout {
			w.t.Fatalf("timeout after %v waiting for: %s", E2EWaitTimeout, what)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// WaitForUnchanged waits until what state returns has been the same for the
// given time, looking four times a second. It fails the test when that does
// not happen within E2E_WAIT_TIMEOUT.
//
// A test calls it before it changes an object behind the back of a Rollout
// that is to be at rest, with the resource versions of the Rollout and of the
// objects the Rollout writes to as the state. "Healthy" is not "at rest": a
// Rollout goes on writing to its Services and Ingresses after it is Healthy,
// and each of those writes makes it reconcile once more. A change made in
// between can be put right by a reconcile that was coming anyway, and the
// test then says nothing about what the change set off. Unlike
// WaitForControllerQuiet this needs no controller inside the test binary. It
// cannot see a reconcile that is queued and writes nothing; such a reconcile
// is over in less than the time given here unless the controller is far
// behind.
func (w *When) WaitForUnchanged(what string, unchanged time.Duration, state func(w *When) string) *When {
	w.t.Helper()
	w.log.Infof("Waiting for %s to be unchanged for %v", what, unchanged)
	start := time.Now()
	var last string
	var since time.Time
	for {
		var now string
		w.guard(func() { now = state(w) })
		if since.IsZero() || now != last {
			last, since = now, time.Now()
		} else if time.Since(since) >= unchanged {
			w.log.Infof("%s unchanged for %v, %v after the wait began", what, unchanged, time.Since(start).Truncate(time.Second))
			return w
		}
		if time.Since(start) > E2EWaitTimeout {
			w.t.Fatalf("timeout after %v waiting for %s to be unchanged for %v", E2EWaitTimeout, what, unchanged)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// WaitForControllerQuiet waits until the controller has made no write to the
// API server in the test's namespace for the given time: until it is done with
// what it has to do, for now. A write that a fault made fail counts as a
// write. It fails the test when that does not happen within E2E_WAIT_TIMEOUT.
//
// It needs the controller inside the test binary and skips the test without.
func (w *When) WaitForControllerQuiet(quiet time.Duration) *When {
	w.t.Helper()
	RequireInProcessController(w.t)
	w.log.Infof("Waiting for the controller to make no write for %v", quiet)
	w.waitForControllerQuiet(quiet)
	return w
}

func (w *When) DeleteRollout() *When {
	w.log.Info("Deleting")
	err := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace).Delete(w.Context, w.rollout.GetName(), metav1.DeleteOptions{})
	w.CheckError(err)
	return w
}

func (w *When) WaitForExperimentCondition(name string, test func(ex *rov1.Experiment) bool, condition string, timeout time.Duration) *When {
	start := time.Now()
	w.log.Infof("Waiting for Experiment %s condition: %s", name, condition)
	exIf := w.dynamicClient.Resource(rov1.ExperimentGVR).Namespace(w.namespace)
	ex, err := exIf.Get(w.Context, name, metav1.GetOptions{})
	w.CheckError(err)
	retryWatcher, err := watchutil.NewRetryWatcher(ex.GetResourceVersion(), &cache.ListWatch{
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			opts := metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("metadata.name=%s", name)).String()}
			return w.rolloutClient.ArgoprojV1alpha1().Experiments(w.namespace).Watch(w.Context, opts)
		},
	})
	w.CheckError(err)
	defer retryWatcher.Stop()
	timeoutCh := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timeoutCh <- true
	}()
	for {
		select {
		case event := <-retryWatcher.ResultChan():
			ex, ok := event.Object.(*rov1.Experiment)
			if ok {
				if w.guardBool(func() bool { return test(ex) }) {
					w.log.Infof("Condition '%s' met after %v", condition, time.Since(start).Truncate(time.Second))
					return w
				}
			} else {
				w.t.Fatal("not ok")
			}
		case <-timeoutCh:
			w.t.Fatalf("timeout after %v waiting for condition %s", timeout, condition)
		}
	}
}

func (w *When) WaitForAnalysisRunCondition(name string, test func(ar *rov1.AnalysisRun) bool, condition string, timeout time.Duration) *When {
	start := time.Now()
	w.log.Infof("Waiting for AnalysisRun %s condition: %s", name, condition)
	arIf := w.dynamicClient.Resource(rov1.AnalysisRunGVR).Namespace(w.namespace)
	ar, err := arIf.Get(w.Context, name, metav1.GetOptions{})
	w.CheckError(err)
	retryWatcher, err := watchutil.NewRetryWatcher(ar.GetResourceVersion(), &cache.ListWatch{
		WatchFunc: func(options metav1.ListOptions) (watch.Interface, error) {
			opts := metav1.ListOptions{FieldSelector: fields.ParseSelectorOrDie(fmt.Sprintf("metadata.name=%s", name)).String()}
			return w.rolloutClient.ArgoprojV1alpha1().AnalysisRuns(w.namespace).Watch(w.Context, opts)
		},
	})
	w.CheckError(err)
	defer retryWatcher.Stop()
	timeoutCh := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timeoutCh <- true
	}()
	for {
		select {
		case event := <-retryWatcher.ResultChan():
			ar, ok := event.Object.(*rov1.AnalysisRun)
			if ok {
				if w.guardBool(func() bool { return test(ar) }) {
					w.log.Infof("Condition '%s' met after %v", condition, time.Since(start).Truncate(time.Second))
					return w
				}
			} else {
				w.t.Fatal("not ok")
			}
		case <-timeoutCh:
			w.t.Fatalf("timeout after %v waiting for condition %s", timeout, condition)
		}
	}
}

func checkExperimentPhase(phase string) func(ex *rov1.Experiment) bool {
	return func(ex *rov1.Experiment) bool {
		return string(ex.Status.Phase) == phase
	}
}

func checkAnalysisRunPhase(phase string) func(ar *rov1.AnalysisRun) bool {
	return func(ar *rov1.AnalysisRun) bool {
		return string(ar.Status.Phase) == phase
	}
}

func (w *When) WaitForExperimentPhase(name string, phase string) *When {
	return w.WaitForExperimentCondition(name, checkExperimentPhase(phase), fmt.Sprintf("phase=%s", phase), E2EWaitTimeout)
}

func (w *When) WaitForBackgroundAnalysisRunPhase(phase string) *When {
	arun := w.GetBackgroundAnalysisRun()
	return w.WaitForAnalysisRunCondition(arun.Name, checkAnalysisRunPhase(phase), fmt.Sprintf("phase=%s", phase), E2EWaitTimeout)
}

func (w *When) WaitForInlineAnalysisRunPhase(phase string) *When {
	arun := w.GetInlineAnalysisRun()
	return w.WaitForAnalysisRunCondition(arun.Name, checkAnalysisRunPhase(phase), fmt.Sprintf("phase=%s", phase), E2EWaitTimeout)
}

// WaitForPrePromotionAnalysisRun waits until the rollout owns a pre-promotion
// AnalysisRun. WaitForPrePromotionAnalysisRunPhase looks the run up once and
// fails the test when it is not there yet; a test that cannot know how long
// the controller takes to create it calls this first.
func (w *When) WaitForPrePromotionAnalysisRun() *When {
	w.t.Helper()
	w.log.Info("Waiting for the pre-promotion AnalysisRun")
	deadline := time.Now().Add(E2EWaitTimeout)
	for {
		for _, arun := range w.GetRolloutAnalysisRuns().Items {
			if arun.Labels[rov1.RolloutTypeLabel] == rov1.RolloutTypePrePromotionLabel {
				return w
			}
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("timeout after %v waiting for the pre-promotion AnalysisRun", E2EWaitTimeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (w *When) WaitForPrePromotionAnalysisRunPhase(phase string) *When {
	arun := w.GetPrePromotionAnalysisRun()
	return w.WaitForAnalysisRunCondition(arun.Name, checkAnalysisRunPhase(phase), fmt.Sprintf("phase=%s", phase), E2EWaitTimeout)
}

func (w *When) WaitForPostPromotionAnalysisRunPhase(phase string) *When {
	arun := w.GetPostPromotionAnalysisRun()
	return w.WaitForAnalysisRunCondition(arun.Name, checkAnalysisRunPhase(phase), fmt.Sprintf("phase=%s", phase), E2EWaitTimeout)
}

func (w *When) StartLoad() *When {
	yamlBytes := w.yamlBytes("@istio/load-test-job.yaml")
	objs, err := unstructuredutil.SplitYAML(string(yamlBytes))
	w.CheckError(err)
	w.applyObject(objs[0])
	return w
}

func (w *When) StopLoad() *When {
	cmd := exec.Command("kubectl", "exec", "job/load-test", "--", "killall", "-s", "SIGINT", "wrk")
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.log.Errorf("kubectl exec failed: %s", out)
		w.t.FailNow()
	}
	w.log.Info(string(out))
	return w
}

// waitForPauseConditionsSet waits for the controller to finish setting up the pause state.
// This ensures pauseConditions is populated when controllerPause is true, which indicates
// the controller has completed its reconciliation and is ready for a promote.
func (w *When) waitForPauseConditionsSet() {
	rolloutIf := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace)
	err := retryutil.OnError(reconcileBackoff, func(err error) bool {
		return true
	}, func() error {
		ro, err := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
		if err != nil {
			return err
		}
		if ro.Status.ObservedGeneration != strconv.FormatInt(ro.Generation, 10) {
			return fmt.Errorf("waiting for observedGeneration (%s) to match generation (%d)", ro.Status.ObservedGeneration, ro.Generation)
		}
		if ro.Status.ControllerPause && len(ro.Status.PauseConditions) == 0 {
			return fmt.Errorf("waiting for pauseConditions to be set (controllerPause=true)")
		}
		return nil
	})
	w.CheckError(err)
}

// clearControllerPauseIfNeeded checks if the controller has processed the promote.
// Due to the controller's writeBackToInformer function, watch events may be missed
// after a reconciliation. If the controller hasn't processed the promote (indicated
// by controllerPause=true with empty pauseConditions), we force a reconciliation
// by scaling the rollout, which triggers ReplicaSet changes.
// Note: This workaround is only applied to canary rollouts. Bluegreen rollouts have
// different pause/promote semantics where the scale workaround causes the controller
// to re-add the pause when reconciling with stale informer cache.
func (w *When) clearControllerPauseIfNeeded() {
	rolloutIf := w.rolloutClient.ArgoprojV1alpha1().Rollouts(w.namespace)

	// Poll until the controller processes the promote (clears controllerPause).
	err := retryutil.OnError(reconcileBackoff, func(err error) bool {
		return true
	}, func() error {
		ro, err := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
		if err != nil {
			return err
		}
		if len(ro.Status.PauseConditions) > 0 {
			return nil
		}
		if !ro.Status.ControllerPause {
			return nil
		}
		return fmt.Errorf("waiting for controller to process promote")
	})

	ro, getErr := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
	w.CheckError(getErr)

	if len(ro.Status.PauseConditions) > 0 || !ro.Status.ControllerPause {
		return
	}

	// Force a reconciliation to make the controller process the promote
	if err != nil {
		w.log.Info("Forcing reconciliation (controller race condition workaround)")

		if ro.Spec.Strategy.Canary != nil {
			currentReplicas := int32(1)
			if ro.Spec.Replicas != nil {
				currentReplicas = *ro.Spec.Replicas
			}
			scalePatch := []byte(fmt.Sprintf(`{"spec":{"replicas":%d}}`, currentReplicas+1))
			_, scaleErr := rolloutIf.Patch(w.Context, w.rollout.GetName(), types.MergePatchType, scalePatch, metav1.PatchOptions{})
			w.CheckError(scaleErr)

			err = retryutil.OnError(reconcileBackoff, func(err error) bool {
				return true
			}, func() error {
				ro, err := rolloutIf.Get(w.Context, w.rollout.GetName(), metav1.GetOptions{})
				if err != nil {
					return err
				}

				observedGen, err := strconv.Atoi(ro.Status.ObservedGeneration)
				if err != nil {
					return err
				}

				if int64(observedGen) >= ro.Generation {
					return nil
				}

				return fmt.Errorf("waiting for controller to reconcile")
			})
			w.CheckError(err)

			scalePatch = []byte(fmt.Sprintf(`{"spec":{"replicas":%d}}`, currentReplicas))
			_, scaleErr = rolloutIf.Patch(w.Context, w.rollout.GetName(), types.MergePatchType, scalePatch, metav1.PatchOptions{})
			w.CheckError(scaleErr)
		} else if ro.Spec.Strategy.BlueGreen != nil {
			annotationPatch := []byte(fmt.Sprintf(`{"metadata":{"annotations":{"e2e-reconcile-trigger":"%d"}}}`, time.Now().UnixNano()))
			_, patchErr := rolloutIf.Patch(w.Context, w.rollout.GetName(), types.MergePatchType, annotationPatch, metav1.PatchOptions{})
			w.CheckError(patchErr)
		}
	}
}

func (w *When) Then() *Then {
	return &Then{
		Common: w.Common,
	}
}

func (w *When) Given() *Given {
	return &Given{
		Common: w.Common,
	}
}
