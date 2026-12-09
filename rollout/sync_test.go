package rollout

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	patchtypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	testclient "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	metricsmocks "github.com/argoproj/argo-rollouts/controller/metrics/mocks"
	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"

	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	"github.com/argoproj/argo-rollouts/utils/annotations"
	"github.com/argoproj/argo-rollouts/utils/conditions"
	logutil "github.com/argoproj/argo-rollouts/utils/log"
	"github.com/argoproj/argo-rollouts/utils/record"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	resourceversionutil "github.com/argoproj/argo-rollouts/utils/resourceversion"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"

	"context"
)

func rs(name string, replicas int, selector map[string]string, timestamp metav1.Time, ownerRef *metav1.OwnerReference) *appsv1.ReplicaSet {
	ownerRefs := []metav1.OwnerReference{}
	if ownerRef != nil {
		ownerRefs = append(ownerRefs, *ownerRef)
	}

	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			CreationTimestamp: timestamp,
			Namespace:         metav1.NamespaceDefault,
			OwnerReferences:   ownerRefs,
			Labels:            selector,
			Annotations:       map[string]string{annotations.DesiredReplicasAnnotation: strconv.Itoa(replicas)},
		},
		Spec: appsv1.ReplicaSetSpec{
			Replicas: func() *int32 { i := int32(replicas); return &i }(),
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Template: corev1.PodTemplateSpec{},
		},
	}
}

func TestReconcileRevisionHistoryLimit(t *testing.T) {
	now := timeutil.MetaNow()
	before := metav1.Time{Time: now.Add(-time.Minute)}

	newRS := func(name string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:              name,
				CreationTimestamp: before,
			},
			Spec:   appsv1.ReplicaSetSpec{Replicas: int32Ptr(0)},
			Status: appsv1.ReplicaSetStatus{Replicas: int32(0)},
		}
	}

	tests := []struct {
		name                 string
		revisionHistoryLimit *int32
		replicaSets          []*appsv1.ReplicaSet
		expectedDeleted      map[string]bool
	}{
		{
			name:                 "No Revision History Limit",
			revisionHistoryLimit: nil,
			replicaSets: []*appsv1.ReplicaSet{
				newRS("foo1"),
				newRS("foo2"),
				newRS("foo3"),
				newRS("foo4"),
				newRS("foo5"),
				newRS("foo6"),
				newRS("foo7"),
				newRS("foo8"),
				newRS("foo9"),
				newRS("foo10"),
				newRS("foo11"),
			},
			expectedDeleted: map[string]bool{"foo1": true},
		},
		{
			name:                 "Avoid deleting RS with deletion timestamp",
			revisionHistoryLimit: int32Ptr(1),
			replicaSets: []*appsv1.ReplicaSet{{
				ObjectMeta: metav1.ObjectMeta{
					Name:              "foo",
					DeletionTimestamp: &now,
				},
			}},
		},
		// {
		// 	name:                 "Return early on failed replicaset delete attempt.",
		// 	revisionHistoryLimit: int32Ptr(1),
		// },
		{
			name:                 "Delete extra replicasets",
			revisionHistoryLimit: int32Ptr(1),
			replicaSets: []*appsv1.ReplicaSet{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:              "foo",
						CreationTimestamp: before,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(0),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(0),
					},
				}, {
					ObjectMeta: metav1.ObjectMeta{
						Name:              "bar",
						CreationTimestamp: now,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(1),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(1),
					},
				},
			},
			expectedDeleted: map[string]bool{"foo": true},
		},
		{
			name:                 "Dont delete scaled replicasets",
			revisionHistoryLimit: int32Ptr(1),
			replicaSets: []*appsv1.ReplicaSet{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:              "foo",
						CreationTimestamp: before,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(1),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(1),
					},
				}, {
					ObjectMeta: metav1.ObjectMeta{
						Name:              "bar",
						CreationTimestamp: now,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(1),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(1),
					},
				},
			},
			expectedDeleted: map[string]bool{},
		},
		{
			name: "Do not delete any replicasets",
			replicaSets: []*appsv1.ReplicaSet{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:              "foo",
						CreationTimestamp: before,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(1),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(1),
					},
				}, {
					ObjectMeta: metav1.ObjectMeta{
						Name:              "bar",
						CreationTimestamp: now,
					},
					Spec: appsv1.ReplicaSetSpec{
						Replicas: int32Ptr(1),
					},
					Status: appsv1.ReplicaSetStatus{
						Replicas: int32(1),
					},
				},
			},
			revisionHistoryLimit: int32Ptr(2),
		},
	}
	for i := range tests {
		test := tests[i]
		t.Run(test.name, func(t *testing.T) {
			r := newBlueGreenRollout("baz", 1, test.revisionHistoryLimit, "", "")
			fake := fake.Clientset{}
			k8sfake := k8sfake.Clientset{}
			roCtx := &rolloutContext{
				rollout:  r,
				log:      logutil.WithRollout(r),
				olderRSs: test.replicaSets,
				reconcilerBase: reconcilerBase{
					argoprojclientset: &fake,
					kubeclientset:     &k8sfake,
					recorder:          record.NewFakeEventRecorder(),
				},
			}
			err := roCtx.reconcileRevisionHistoryLimit(test.replicaSets)
			assert.Nil(t, err)
			assert.Equal(t, len(test.expectedDeleted), len(k8sfake.Actions()))
			for _, action := range k8sfake.Actions() {
				rsName := action.(testclient.DeleteAction).GetName()
				assert.True(t, test.expectedDeleted[rsName])
			}
		})
	}
}

func TestPersistWorkloadRefGeneration(t *testing.T) {
	replica := int32(1)
	r := &v1alpha1.Rollout{
		Spec: v1alpha1.RolloutSpec{
			Replicas: &replica,
		},
	}
	fake := fake.Clientset{}
	roCtx := &rolloutContext{
		rollout: r,
		log:     logutil.WithRollout(r),
		reconcilerBase: reconcilerBase{
			argoprojclientset: &fake,
			recorder:          record.NewFakeEventRecorder(),
		},
		pauseContext: &pauseContext{
			rollout: r,
		},
	}

	tests := []struct {
		annotatedRefGeneration string
		currentObserved        string
	}{
		{"1", ""},
		{"2", "1"},
		{"", "1"},
	}

	for _, tc := range tests {
		newStatus := &v1alpha1.RolloutStatus{
			UpdatedReplicas:   int32(1),
			AvailableReplicas: int32(1),
		}

		if tc.annotatedRefGeneration != "" {
			annotations.SetRolloutWorkloadRefGeneration(r, tc.annotatedRefGeneration)
			r.Spec.TemplateResolvedFromRef = true

			newStatus.WorkloadObservedGeneration = tc.currentObserved
		} else {
			r.Spec.TemplateResolvedFromRef = false
			annotations.RemoveRolloutWorkloadRefGeneration(r)
		}
		roCtx.persistRolloutStatus(newStatus)
		assert.Equal(t, tc.annotatedRefGeneration, newStatus.WorkloadObservedGeneration)
	}
}

// TestPersistRolloutStatusDurationMetricEmittedAfterPatch verifies that the rollout
// completion duration metric is not emitted when the status patch recording the
// completion fails (the transition is re-detected and retried on the next reconcile),
// and is emitted exactly once when the patch succeeds.
func TestPersistRolloutStatusDurationMetricEmittedAfterPatch(t *testing.T) {
	startedAt := metav1.NewTime(timeutil.MetaNow().Add(-5 * time.Minute))
	newAbortedRollout := func() *v1alpha1.Rollout {
		return &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: metav1.NamespaceDefault},
			Spec:       v1alpha1.RolloutSpec{Replicas: ptr.To(int32(1))},
			Status: v1alpha1.RolloutStatus{
				CurrentPodHash: "abc123", // non-empty so this is not treated as an initial rollout
				Abort:          true,
				Duration: &v1alpha1.RolloutDurationStatus{
					RolloutStartedAt: &startedAt,
				},
			},
		}
	}
	newCtx := func(r *v1alpha1.Rollout, clientset *fake.Clientset, recorder *metricsmocks.MetricsRecorder) *rolloutContext {
		return &rolloutContext{
			rollout: r,
			log:     logutil.WithRollout(r),
			reconcilerBase: reconcilerBase{
				argoprojclientset: clientset,
				recorder:          record.NewFakeEventRecorder(),
				metricsServer:     recorder,
			},
			pauseContext: &pauseContext{rollout: r},
		}
	}

	t.Run("does not emit when the status patch fails", func(t *testing.T) {
		r := newAbortedRollout()
		clientset := fake.NewSimpleClientset(r)
		clientset.PrependReactor("patch", "rollouts", func(action testclient.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("patch failed")
		})
		recorder := metricsmocks.NewMetricsRecorder(t)
		roCtx := newCtx(r, clientset, recorder)

		newStatus := r.Status.DeepCopy()
		err := roCtx.persistRolloutStatus(newStatus)
		assert.Error(t, err)
		recorder.AssertNotCalled(t, "EmitRolloutDuration", mock.Anything)
	})

	t.Run("emits exactly once when the status patch succeeds", func(t *testing.T) {
		r := newAbortedRollout()
		clientset := fake.NewSimpleClientset(r)
		recorder := metricsmocks.NewMetricsRecorder(t)
		recorder.On("EmitRolloutDuration", mock.Anything).Return().Once()
		roCtx := newCtx(r, clientset, recorder)

		newStatus := r.Status.DeepCopy()
		err := roCtx.persistRolloutStatus(newStatus)
		assert.NoError(t, err)
		recorder.AssertNumberOfCalls(t, "EmitRolloutDuration", 1)
		assert.True(t, newStatus.Duration.IsCompleted())
		assert.Equal(t, v1alpha1.CompletionStatusAborted, newStatus.Duration.GetCompletionStatus())
	})
}

func TestPingPongCanaryPromoteStable(t *testing.T) {
	ro := &v1alpha1.Rollout{}
	ro.Spec.Strategy.Canary = &v1alpha1.CanaryStrategy{PingPong: &v1alpha1.PingPongSpec{}}
	ro.Status.Canary.StablePingPong = v1alpha1.PPPing
	roCtx := &rolloutContext{
		pauseContext: &pauseContext{},
		rollout:      ro,
		reconcilerBase: reconcilerBase{
			recorder: record.NewFakeEventRecorder(),
		},
	}
	newStatus := &v1alpha1.RolloutStatus{
		CurrentPodHash: "2f646bf702",
		StableRS:       "15fb5ffc01",
	}

	// test call
	err := roCtx.promoteStable(newStatus, "reason")

	assert.Nil(t, err)
	assert.Equal(t, v1alpha1.PPPong, newStatus.Canary.StablePingPong)
}

// TestCanaryPromoteFull verifies skip pause, analysis, steps when promote full is set for a canary rollout
func TestCanaryPromoteFull(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	// these steps should be ignored
	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: int32Ptr(10),
		},
		{
			Pause: &v1alpha1.RolloutPause{
				Duration: v1alpha1.DurationFromInt(60),
			},
		},
	}

	at := analysisTemplate("bar")
	r1 := newCanaryRollout("foo", 10, nil, steps, int32Ptr(0), intstr.FromInt(10), intstr.FromInt(0))
	r1.Spec.Strategy.Canary.Analysis = &v1alpha1.RolloutAnalysisBackground{
		RolloutAnalysis: v1alpha1.RolloutAnalysis{
			Templates: []v1alpha1.AnalysisTemplateRef{
				{
					TemplateName: at.Name,
				},
			},
		},
	}

	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	r1.Status.StableRS = rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2 := bumpVersion(r1)
	r2.Status.PromoteFull = true
	r2.Annotations[annotations.RevisionAnnotation] = "1"
	rs2 := newReplicaSetWithStatus(r2, 1, 0)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, at)
	f.kubeobjects = append(f.kubeobjects, rs1)
	f.replicaSetLister = append(f.replicaSetLister, rs1)

	createdRS2Index := f.expectCreateReplicaSetAction(rs2) // sync 1: create new ReplicaSet (size 0)
	f.expectUpdateRolloutAction(r2)                        // sync 1: update rollout revision
	f.expectUpdateRolloutStatusAction(r2)                  // sync 1: update rollout conditions
	f.expectGetRolloutAction(r2)                           // re-seed between syncs
	patchedRolloutIndex := f.expectPatchRolloutAction(r2)  // sync 2: patch status
	updatedRS2Index := f.expectPatchReplicaSetAction(rs2)  // sync 2: scale new ReplicaSet to 10
	f.runWithSyncs(getKey(r2, t), 2)

	createdRS2 := f.getCreatedReplicaSet(createdRS2Index)
	assert.Equal(t, int32(0), *createdRS2.Spec.Replicas)
	updatedRS2 := f.getPatchedReplicaSet(updatedRS2Index)
	assert.Equal(t, int32(10), *updatedRS2.Spec.Replicas) // verify we ignored steps and fully scaled it

	patchedRollout := f.getPatchedRolloutAsObject(patchedRolloutIndex)
	assert.Equal(t, int32(2), *patchedRollout.Status.CurrentStepIndex) // verify we updated to last step
	assert.False(t, patchedRollout.Status.PromoteFull)
}

// TesBlueGreenPromoteFull verifies skip pause, analysis when promote full is set for a blue-green rollout
func TestBlueGreenPromoteFull(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	at := analysisTemplate("bar")
	r1 := newBlueGreenRollout("foo", 10, nil, "active", "preview")
	r1.Spec.Strategy.BlueGreen.AutoPromotionEnabled = ptr.To[bool](false)
	r1.Spec.Strategy.BlueGreen.PrePromotionAnalysis = &v1alpha1.RolloutAnalysis{
		Templates: []v1alpha1.AnalysisTemplateRef{
			{
				TemplateName: at.Name,
			},
		},
	}
	r1.Spec.Strategy.BlueGreen.PostPromotionAnalysis = &v1alpha1.RolloutAnalysis{
		Templates: []v1alpha1.AnalysisTemplateRef{
			{
				TemplateName: at.Name,
			},
		},
	}
	rs1 := newReplicaSetWithStatus(r1, 10, 10)
	rs1PodHash := rs1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r1.Status.StableRS = rs1PodHash
	r1.Status.BlueGreen.ActiveSelector = rs1PodHash
	r1.Status.BlueGreen.PreviewSelector = rs1PodHash
	activeSvc := newService("active", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs1PodHash}, r1)

	// create a replicaset on the verge of promotion
	r2 := bumpVersion(r1)
	r2.Status.PromoteFull = true
	rs2 := newReplicaSetWithStatus(r2, 10, 10)
	rs2PodHash := rs2.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2.Status.BlueGreen.PreviewSelector = rs2PodHash
	previewSvc := newService("preview", 80, map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: rs2PodHash}, r2)

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2, at)
	f.serviceLister = append(f.serviceLister, activeSvc, previewSvc)
	f.kubeobjects = append(f.kubeobjects, rs1, rs2, previewSvc, activeSvc)
	f.replicaSetLister = append(f.replicaSetLister, rs1, rs2)

	f.expectPatchServiceAction(activeSvc, rs2PodHash) // update active to rs2
	patchRolloutIdx := f.expectPatchRolloutAction(r2) // update rollout status
	f.run(getKey(r2, t))

	patchedRollout := f.getPatchedRolloutAsObject(patchRolloutIdx)
	assert.Equal(t, rs2PodHash, patchedRollout.Status.StableRS)
	assert.Equal(t, rs2PodHash, patchedRollout.Status.BlueGreen.ActiveSelector)
	assert.False(t, patchedRollout.Status.PromoteFull)
}

// TestSendStateChangeEvents verifies we emit appropriate events on rollout state changes
func TestSendStateChangeEvents(t *testing.T) {
	now := timeutil.MetaNow()
	tests := []struct {
		prevStatus           v1alpha1.RolloutStatus
		newStatus            v1alpha1.RolloutStatus
		expectedEventReasons []string
	}{
		{
			prevStatus: v1alpha1.RolloutStatus{
				PauseConditions: []v1alpha1.PauseCondition{
					{Reason: v1alpha1.PauseReasonBlueGreenPause, StartTime: now},
				},
			},
			newStatus: v1alpha1.RolloutStatus{
				PauseConditions: nil,
			},
			expectedEventReasons: []string{conditions.RolloutResumedReason},
		},
		{
			prevStatus: v1alpha1.RolloutStatus{
				PauseConditions: nil,
			},
			newStatus: v1alpha1.RolloutStatus{
				PauseConditions: []v1alpha1.PauseCondition{
					{Reason: v1alpha1.PauseReasonBlueGreenPause, StartTime: now},
				},
			},
			expectedEventReasons: []string{conditions.RolloutPausedReason},
		},
		{
			prevStatus: v1alpha1.RolloutStatus{
				PauseConditions: []v1alpha1.PauseCondition{
					{Reason: v1alpha1.PauseReasonBlueGreenPause, StartTime: now},
				},
			},
			newStatus: v1alpha1.RolloutStatus{
				PauseConditions: nil,
				AbortedAt:       &now,
			},
			expectedEventReasons: nil,
		},
	}
	for _, test := range tests {
		roCtx := &rolloutContext{}
		roCtx.rollout = &v1alpha1.Rollout{ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: "default",
		}}
		recorder := record.NewFakeEventRecorder()
		roCtx.recorder = recorder
		roCtx.sendStateChangeEvents(&test.prevStatus, &test.newStatus)
		assert.Equal(t, test.expectedEventReasons, recorder.Events())
	}
}

// TestRollbackWindow verifies the rollback window conditions
func TestRollbackWindow(t *testing.T) {
	now := timeutil.MetaNow()

	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-4",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 5)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-3",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 4)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-2",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 3)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-1",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute * 2)},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo-experiment",
				CreationTimestamp: metav1.Time{Time: now.Add(-time.Minute)},
				Annotations: map[string]string{
					v1alpha1.ExperimentNameAnnotationKey: "my-experiment",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo",
				CreationTimestamp: now,
			},
		},
	}
	testRuns := []struct {
		stableRS       *appsv1.ReplicaSet
		newRS          *appsv1.ReplicaSet
		revisionWindow int32
		expectedWithin bool
	}{
		{
			replicaSets[0], nil, 1, false,
		},
		{
			replicaSets[0], replicaSets[1], 1, false,
		},
		{
			replicaSets[1], replicaSets[0], 1, true,
		},
		{
			replicaSets[2], replicaSets[0], 2, true,
		},
		{
			replicaSets[3], replicaSets[0], 2, false,
		},
		// from 5->3 the window is 1 because experiments are excluded
		{
			replicaSets[5], replicaSets[3], 1, true,
		},
	}
	for _, test := range testRuns {
		ctx := &rolloutContext{
			allRSs:   replicaSets,
			newRS:    test.newRS,
			stableRS: test.stableRS,
		}

		ctx.rollout = &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "foo",
				Namespace: "default",
			},
			Spec: v1alpha1.RolloutSpec{
				RollbackWindow: &v1alpha1.RollbackWindowSpec{
					Revisions: test.revisionWindow,
				},
			},
		}
		ctx.log = logutil.WithRollout(ctx.rollout)
		if test.expectedWithin {
			assert.True(t, ctx.isRollbackWithinWindow())
		} else {
			assert.False(t, ctx.isRollbackWithinWindow())
		}
	}
}

func Test_shouldFullPromote(t *testing.T) {
	now := timeutil.MetaNow()
	before1m := metav1.Time{Time: now.Add(-time.Minute)}
	replicaSets := []*appsv1.ReplicaSet{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "foo",
				CreationTimestamp: now,
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "bar",
				CreationTimestamp: before1m,
			},
			Status: v1.ReplicaSetStatus{
				AvailableReplicas: int32(1),
			},
		},
	}
	// test canary
	ctx := &rolloutContext{
		allRSs:   replicaSets,
		stableRS: replicaSets[0],
		newRS:    replicaSets[1],
		rollout: &v1alpha1.Rollout{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "foo",
				Namespace: "default",
			},
			Spec: v1alpha1.RolloutSpec{
				RollbackWindow: &v1alpha1.RollbackWindowSpec{
					Revisions: 1,
				},
				Strategy: v1alpha1.RolloutStrategy{
					Canary: &v1alpha1.CanaryStrategy{},
				},
			},
		},
	}
	ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
	ctx.log = logutil.WithRollout(ctx.rollout)
	newStatus := v1alpha1.RolloutStatus{}

	result := ctx.shouldFullPromote(newStatus)
	assert.Equal(t, result, "Rollback within window")

	// test bluegreen
	podHash := "xxx"
	ctx.rollout.Spec.Strategy.Canary = nil
	ctx.rollout.Spec.Strategy.BlueGreen = &v1alpha1.BlueGreenStrategy{}
	newStatus.BlueGreen = v1alpha1.BlueGreenStatus{ActiveSelector: podHash}
	newStatus.CurrentPodHash = podHash

	result = ctx.shouldFullPromote(newStatus)
	assert.Equal(t, result, "Rollback within window")
}

func TestShouldFullPromoteWithReplicaProgressThreshold(t *testing.T) {
	tests := []struct {
		name                     string
		availableReplicas        int32
		threshold                *v1alpha1.ReplicaProgressThreshold
		expectedPromotionMessage string
		description              string
	}{
		{
			name:              "threshold met - 90% available with 90% threshold",
			availableReplicas: 9,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 90,
			},
			expectedPromotionMessage: "Completed all 1 canary steps",
			description:              "Should promote when threshold is met (9/10 = 90%)",
		},
		{
			name:              "threshold not met - 80% available with 90% threshold",
			availableReplicas: 8,
			threshold: &v1alpha1.ReplicaProgressThreshold{
				Type:  v1alpha1.ProgressTypePercentage,
				Value: 90,
			},
			expectedPromotionMessage: "",
			description:              "Should not promote when threshold is not met (8/10 = 80% < 90%)",
		},
		{
			name:                     "nil threshold - requires 100% availability",
			availableReplicas:        9,
			threshold:                nil,
			expectedPromotionMessage: "",
			description:              "Should not promote with nil threshold, requiring 100% availability (9/10 = 90%)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create stable RS and new RS
			stableRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "stable",
					Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "stablehash"},
				},
				Spec: appsv1.ReplicaSetSpec{
					Replicas: int32Ptr(10),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: int32(10),
				},
			}

			newRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "new",
					Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "newhash"},
				},
				Spec: appsv1.ReplicaSetSpec{
					Replicas: int32Ptr(10),
				},
				Status: v1.ReplicaSetStatus{
					AvailableReplicas: tt.availableReplicas,
				},
			}

			replicaSets := []*appsv1.ReplicaSet{stableRS, newRS}

			ctx := &rolloutContext{
				allRSs:   replicaSets,
				stableRS: stableRS,
				newRS:    newRS,
				rollout: &v1alpha1.Rollout{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "foo",
						Namespace: "default",
					},
					Spec: v1alpha1.RolloutSpec{
						Replicas: int32Ptr(10),
						Strategy: v1alpha1.RolloutStrategy{
							Canary: &v1alpha1.CanaryStrategy{
								Steps: []v1alpha1.CanaryStep{
									{SetWeight: int32Ptr(100)},
								},
								ReplicaProgressThreshold: tt.threshold,
							},
						},
					},
				},
			}
			ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
			ctx.log = logutil.WithRollout(ctx.rollout)

			// Set to last step to trigger full promotion check
			ctx.rollout.Status.CurrentStepIndex = int32Ptr(1)
			ctx.rollout.Status.StableRS = "stablehash"
			newStatus := v1alpha1.RolloutStatus{}

			result := ctx.shouldFullPromote(newStatus)

			assert.Equal(t, tt.expectedPromotionMessage, result, tt.description)
		})
	}
}

// TestShouldFullPromoteCanaryAvailableVsDesired verifies that promotion is allowed when canary
// has >= desired replicas (e.g. after HPA scales spec.replicas down), and blocked only when
// canary has fewer available than desired.
func TestShouldFullPromoteCanaryAvailableVsDesired(t *testing.T) {
	tests := []struct {
		name                     string
		rolloutReplicas          int32
		canaryAvailableReplicas  int32
		expectedPromotionMessage string
	}{
		{
			name:                     "block when canary has fewer available than desired",
			rolloutReplicas:          10,
			canaryAvailableReplicas:  5,
			expectedPromotionMessage: "",
		},
		{
			name:                     "promote when canary available equals desired",
			rolloutReplicas:          10,
			canaryAvailableReplicas:  10,
			expectedPromotionMessage: "Completed all 1 canary steps",
		},
		{
			name:                     "promote when canary has more available than desired (e.g. HPA scaled down)",
			rolloutReplicas:          1,
			canaryAvailableReplicas:  2,
			expectedPromotionMessage: "Completed all 1 canary steps",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stableRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{Name: "stable", Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "stablehash"}},
				Spec:       appsv1.ReplicaSetSpec{Replicas: &tt.rolloutReplicas},
				Status:     v1.ReplicaSetStatus{AvailableReplicas: tt.rolloutReplicas},
			}
			newRS := &appsv1.ReplicaSet{
				ObjectMeta: metav1.ObjectMeta{Name: "new", Labels: map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: "newhash"}},
				Spec:       appsv1.ReplicaSetSpec{Replicas: &tt.rolloutReplicas},
				Status:     v1.ReplicaSetStatus{AvailableReplicas: tt.canaryAvailableReplicas},
			}
			replicaSets := []*appsv1.ReplicaSet{stableRS, newRS}

			ctx := &rolloutContext{
				allRSs:   replicaSets,
				stableRS: stableRS,
				newRS:    newRS,
				rollout: &v1alpha1.Rollout{
					ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "default"},
					Spec: v1alpha1.RolloutSpec{
						Replicas: int32Ptr(tt.rolloutReplicas),
						Strategy: v1alpha1.RolloutStrategy{
							Canary: &v1alpha1.CanaryStrategy{
								Steps: []v1alpha1.CanaryStep{{SetWeight: int32Ptr(100)}},
							},
						},
					},
				},
			}
			ctx.pauseContext = &pauseContext{rollout: ctx.rollout}
			ctx.log = logutil.WithRollout(ctx.rollout)
			ctx.rollout.Status.CurrentStepIndex = int32Ptr(1)
			ctx.rollout.Status.StableRS = "stablehash"

			result := ctx.shouldFullPromote(v1alpha1.RolloutStatus{})
			assert.Equal(t, tt.expectedPromotionMessage, result)
		})
	}
}

func TestScaleDownDeploymentOnSuccess(t *testing.T) {
	ctx := createScaleDownRolloutContext(v1alpha1.ScaleDownOnSuccess, 5, true, nil)
	newStatus := &v1alpha1.RolloutStatus{
		CurrentPodHash: "2f646bf702",
		StableRS:       "15fb5ffc01",
	}
	err := ctx.promoteStable(newStatus, "reason")

	assert.Nil(t, err)
	k8sfakeClient := ctx.kubeclientset.(*k8sfake.Clientset)
	updatedDeployment, err := k8sfakeClient.AppsV1().Deployments("default").Get(context.TODO(), "workload-test", metav1.GetOptions{})
	assert.Nil(t, err)
	assert.Equal(t, int32(0), *updatedDeployment.Spec.Replicas)

	// test scale deployment error
	ctx = createScaleDownRolloutContext(v1alpha1.ScaleDownOnSuccess, 5, false, nil)
	newStatus = &v1alpha1.RolloutStatus{
		CurrentPodHash: "2f646bf702",
		StableRS:       "15fb5ffc01",
	}
	err = ctx.promoteStable(newStatus, "reason")

	assert.NotNil(t, err)
}

// This tests validates that when there are old replicasets that have miss matched desired-count annotations aka they do
// not match the spec.replicas field. When this happens we get stuck in a reconcile loop of only trying to scale replicasets
// only because of a supposed scaling event. This test validates that we do not get stuck in this loop by checking that status.replicas
// and status.readyreplicas are updated because those will not be updated in that loop.
func TestIsScalingEventMissMatchedDesiredOldReplicas(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	// these steps should be ignored
	steps := []v1alpha1.CanaryStep{
		{
			SetWeight: int32Ptr(10),
		},
		{
			Pause: &v1alpha1.RolloutPause{
				Duration: v1alpha1.DurationFromInt(60),
			},
		},
	}

	r0 := newCanaryRollout("foo", 10, int32Ptr(4), steps, int32Ptr(0), intstr.FromInt(10), intstr.FromInt(0))
	r0.Annotations[annotations.RevisionAnnotation] = "1"
	oldRs := newReplicaSetWithStatus(r0, 3, 3)
	oldRs.Annotations[annotations.DesiredReplicasAnnotation] = "2"

	r1 := bumpVersion(r0)

	// Desired rs will be created during reconcile
	stableRs := newReplicaSetWithStatus(r1, 10, 10)
	r1.Status.StableRS = stableRs.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	r2 := bumpVersion(r1)
	r2.Annotations[annotations.RevisionAnnotation] = "2"

	f.rolloutLister = append(f.rolloutLister, r2)
	f.objects = append(f.objects, r2)
	f.kubeobjects = append(f.kubeobjects, oldRs, stableRs)
	f.replicaSetLister = append(f.replicaSetLister, oldRs, stableRs)

	createdRS2Index := f.expectCreateReplicaSetAction(stableRs) // sync 1: create RS
	f.expectUpdateRolloutAction(r2)                             // sync 1: update rollout revision
	f.expectUpdateRolloutStatusAction(r2)                       // sync 1: update status
	f.expectGetRolloutAction(r2)                                // re-seed between syncs
	updatedROIndex := f.expectPatchRolloutAction(r2)            // sync 2: patch status
	updatedRS2Index := f.expectPatchReplicaSetAction(stableRs)  // sync 2: scale RS
	f.runWithSyncs(getKey(r2, t), 2)

	createdRS2 := f.getCreatedReplicaSet(createdRS2Index)
	assert.Equal(t, int32(0), *createdRS2.Spec.Replicas)
	updatedRS2 := f.getPatchedReplicaSet(updatedRS2Index)
	assert.Equal(t, int32(1), *updatedRS2.Spec.Replicas)

	updateRO := f.getPatchedRollout(updatedROIndex)

	//Will only contain status
	roStatus := v1alpha1.Rollout{}
	err := json.Unmarshal([]byte(updateRO), &roStatus)
	assert.Nil(t, err)

	// We have two ReplicaSets, one with 3 pods and one with 10
	assert.Equal(t, int32(13), roStatus.Status.Replicas)
	assert.Equal(t, int32(13), roStatus.Status.ReadyReplicas)
	assert.Equal(t, int32(0), roStatus.Status.UpdatedReplicas)
}

// replicaSetPatchFixture holds a rolloutContext whose kube client contains a ReplicaSet as it is in the API, and the
// older copy of it that the controller read from its informer.
type replicaSetPatchFixture struct {
	roCtx      *rolloutContext
	kubeclient *k8sfake.Clientset
	rollout    *v1alpha1.Rollout
	// cached is the copy the controller read at the start of the reconcile.
	cached *appsv1.ReplicaSet
}

// newReplicaSetPatchFixture creates a 10-replica canary Rollout and its 10-replica ReplicaSet. mutateCached changes the
// ReplicaSet before the controller "reads" it, mutateLive changes the one in the API afterwards. By default the two
// differ in what the status updates of the ReplicaSet controller change: the resourceVersion and the status.
//
// The kube client rejects an Update that does not carry the resourceVersion of the live ReplicaSet, as the API
// server does.
func newReplicaSetPatchFixture(t *testing.T, mutateCached, mutateLive func(*appsv1.ReplicaSet)) *replicaSetPatchFixture {
	t.Helper()
	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](10)}}
	ro := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](0), intstr.FromInt32(1), intstr.FromInt32(0))

	cached := newReplicaSetWithStatus(ro, 10, 10)
	cached.Generation = 3
	cached.ResourceVersion = "100"
	if mutateCached != nil {
		mutateCached(cached)
	}

	live := cached.DeepCopy()
	live.ResourceVersion = "250"
	live.Status.ReadyReplicas = 7
	live.Status.AvailableReplicas = 7
	if mutateLive != nil {
		mutateLive(live)
	}

	kubeclient := k8sfake.NewSimpleClientset(live)
	kubeclient.PrependReactor("update", "replicasets", func(action testclient.Action) (bool, runtime.Object, error) {
		update := action.(testclient.UpdateAction).GetObject().(*appsv1.ReplicaSet)
		if update.ResourceVersion != live.ResourceVersion {
			return true, nil, k8serrors.NewConflict(appsv1.Resource("replicasets"), update.Name, errors.New("the object has been modified; please apply your changes to the latest version and try again"))
		}
		return false, nil, nil
	})
	roCtx := &rolloutContext{
		log:     logutil.WithRollout(ro),
		rollout: ro,
		reconcilerBase: reconcilerBase{
			kubeclientset:            kubeclient,
			recorder:                 record.NewFakeEventRecorder(),
			replicaSetVersionTracker: resourceversionutil.NewTracker(),
			ephemeralMetadataThreads: 1,
		},
		pauseContext: &pauseContext{rollout: ro},
	}
	return &replicaSetPatchFixture{roCtx: roCtx, kubeclient: kubeclient, rollout: ro, cached: cached}
}

// replicaSetVerbs returns the verbs of the ReplicaSet requests that were made, in order.
func (f *replicaSetPatchFixture) replicaSetVerbs() []string {
	verbs := []string{}
	for _, action := range f.kubeclient.Actions() {
		if action.GetResource().Resource == "replicasets" {
			verbs = append(verbs, action.GetVerb())
		}
	}
	return verbs
}

// replicaSetPatch returns the only ReplicaSet patch that was made.
func (f *replicaSetPatchFixture) replicaSetPatch(t *testing.T) testclient.PatchAction {
	t.Helper()
	var patches []testclient.PatchAction
	for _, action := range f.kubeclient.Actions() {
		if patch, ok := action.(testclient.PatchAction); ok && action.GetResource().Resource == "replicasets" {
			patches = append(patches, patch)
		}
	}
	require.Len(t, patches, 1)
	return patches[0]
}

func (f *replicaSetPatchFixture) liveReplicaSet(t *testing.T) *appsv1.ReplicaSet {
	t.Helper()
	live, err := f.kubeclient.AppsV1().ReplicaSets(f.cached.Namespace).Get(context.Background(), f.cached.Name, metav1.GetOptions{})
	require.NoError(t, err)
	return live
}

func (f *replicaSetPatchFixture) events() []string {
	return f.roCtx.recorder.(*record.FakeEventRecorder).Events()
}

// The scale is a merge patch of the fields that change. It is applied although the ReplicaSet in the API has a newer
// resourceVersion than the copy the scale was computed for, which would reject an Update.
func TestScaleReplicaSetPatchesTheScale(t *testing.T) {
	f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
		// An outdated desired-replicas annotation, to show that the patch corrects it.
		rs.Annotations[annotations.DesiredReplicasAnnotation] = "20"
	}, nil)

	// The fixture is set up so that an Update of the cached copy is rejected.
	_, err := f.roCtx.updateReplicaSet(context.Background(), f.cached.DeepCopy())
	require.True(t, k8serrors.IsConflict(err), "got: %v", err)
	f.kubeclient.ClearActions()

	scaled, updated, err := f.roCtx.scaleReplicaSet(f.cached, 4, f.rollout, "down")

	require.NoError(t, err)
	assert.True(t, scaled)
	assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())

	patch := f.replicaSetPatch(t)
	assert.Equal(t, patchtypes.MergePatchType, patch.GetPatchType())
	assert.Empty(t, patch.GetSubresource())
	// Compared as exact bytes: the patch must contain nothing else, in particular no resourceVersion.
	assert.Equal(t, fmt.Sprintf(
		`{"metadata":{"annotations":{"rollout.argoproj.io/desired-replicas":"10"},"uid":"%s"},"spec":{"replicas":4}}`,
		f.cached.UID), string(patch.GetPatch()))

	live := f.liveReplicaSet(t)
	assert.Equal(t, int32(4), *live.Spec.Replicas)
	assert.Equal(t, "10", live.Annotations[annotations.DesiredReplicasAnnotation])
	// Everything the patch does not name is left as it was in the API.
	assert.Equal(t, int32(7), live.Status.ReadyReplicas)
	assert.Equal(t, f.cached.Annotations[annotations.RevisionAnnotation], live.Annotations[annotations.RevisionAnnotation])
	assert.Equal(t, f.cached.Spec.Template, live.Spec.Template)

	// The caller gets the ReplicaSet as the API has it, and the copy it passed in is not modified.
	assert.Equal(t, int32(4), *updated.Spec.Replicas)
	assert.Equal(t, int32(7), updated.Status.ReadyReplicas)
	assert.Equal(t, int32(10), *f.cached.Spec.Replicas)
	assert.Equal(t, "20", f.cached.Annotations[annotations.DesiredReplicasAnnotation])

	assert.Equal(t, []string{conditions.ScalingReplicaSetReason}, f.events())

	// The write is recorded, so that no reconcile starts from the copy that predates it.
	assert.Equal(t, f.cached, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{f.cached}))
	assert.Nil(t, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{live}))
}

// The patch names the replica count only if the scale changes, and an annotation only if its value changes.
func TestScaleReplicaSetPatchesOnlyWhatChanges(t *testing.T) {
	t.Run("only the scale", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, nil, nil)

		scaled, _, err := f.roCtx.scaleReplicaSet(f.cached, 4, f.rollout, "down")

		require.NoError(t, err)
		assert.True(t, scaled)
		assert.Equal(t, fmt.Sprintf(`{"metadata":{"uid":"%s"},"spec":{"replicas":4}}`, f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
		assert.Equal(t, int32(4), *f.liveReplicaSet(t).Spec.Replicas)
	})
	t.Run("only the desired-replicas annotation", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
			rs.Annotations[annotations.DesiredReplicasAnnotation] = "20"
		}, func(rs *appsv1.ReplicaSet) {
			// Something else scaled the ReplicaSet after it was read. A patch that only has to correct the
			// annotation must not undo that.
			rs.Spec.Replicas = ptr.To[int32](8)
		})

		scaled, _, err := f.roCtx.scaleReplicaSet(f.cached, 10, f.rollout, "down")

		require.NoError(t, err)
		assert.False(t, scaled, "the replica count did not change")
		assert.Equal(t, fmt.Sprintf(`{"metadata":{"annotations":{"rollout.argoproj.io/desired-replicas":"10"},"uid":"%s"}}`, f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
		live := f.liveReplicaSet(t)
		assert.Equal(t, int32(8), *live.Spec.Replicas)
		assert.Equal(t, "10", live.Annotations[annotations.DesiredReplicasAnnotation])
		assert.Empty(t, f.events())
	})
}

// Scaling to zero removes the scale-down-deadline annotation, but only if the copy the scale was computed for has it.
func TestScaleReplicaSetScaleDownDeadline(t *testing.T) {
	future := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)

	t.Run("removed on a full scale-down", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
			rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = past
		}, nil)

		scaled, _, err := f.roCtx.scaleReplicaSet(f.cached, 0, f.rollout, "down")

		require.NoError(t, err)
		assert.True(t, scaled)
		assert.Equal(t, fmt.Sprintf(`{"metadata":{"annotations":{"scale-down-deadline":null},"uid":"%s"},"spec":{"replicas":0}}`, f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
		live := f.liveReplicaSet(t)
		assert.Equal(t, int32(0), *live.Spec.Replicas)
		assert.NotContains(t, live.Annotations, v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
		assert.Contains(t, live.Annotations, annotations.RevisionAnnotation)
	})
	t.Run("not removed if the scale was computed without it", func(t *testing.T) {
		// The ReplicaSet was given a deadline after the copy was read. newRolloutContext does not start a reconcile
		// from such a copy if the deadline was our own write (see staleReplicaSet). If a scale to zero is computed
		// from one anyway, it does not also take away a deadline it never took into account.
		f := newReplicaSetPatchFixture(t, nil, func(rs *appsv1.ReplicaSet) {
			rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = future
		})

		_, _, err := f.roCtx.scaleReplicaSet(f.cached, 0, f.rollout, "down")

		require.NoError(t, err)
		assert.NotContains(t, string(f.replicaSetPatch(t).GetPatch()), v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
		assert.Equal(t, future, f.liveReplicaSet(t).Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey])
	})
	t.Run("kept when an aborted Rollout delays the scale-down", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
			rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = past
		}, nil)
		f.rollout.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
		f.rollout.Status.Abort = true
		f.roCtx.stableRS = f.cached
		require.True(t, f.roCtx.shouldDelayScaleDownOnAbort())

		scaled, _, err := f.roCtx.scaleReplicaSet(f.cached, 0, f.rollout, "down")

		require.NoError(t, err)
		assert.True(t, scaled)
		assert.NotContains(t, string(f.replicaSetPatch(t).GetPatch()), v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey)
		live := f.liveReplicaSet(t)
		assert.Equal(t, int32(0), *live.Spec.Replicas)
		assert.Equal(t, past, live.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey])
	})
}

// A ReplicaSet that is already as scaleReplicaSet wants it is not written to.
func TestScaleReplicaSetSendsNothingWhenNothingChanges(t *testing.T) {
	// A Rollout that was scaled to zero and aborted keeps the scale-down-deadline of its canary. The deadline makes
	// ReplicasAnnotationsNeedUpdate report a change, but there is none to make.
	f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
		rs.Spec.Replicas = ptr.To[int32](0)
		rs.Annotations[annotations.DesiredReplicasAnnotation] = "0"
		rs.Annotations[v1alpha1.DefaultReplicaSetScaleDownDeadlineAnnotationKey] = time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	}, nil)
	f.rollout.Spec.Replicas = ptr.To[int32](0)
	f.rollout.Spec.Strategy.Canary.TrafficRouting = &v1alpha1.RolloutTrafficRouting{}
	f.rollout.Status.Abort = true
	f.roCtx.stableRS = f.cached
	require.True(t, f.roCtx.shouldDelayScaleDownOnAbort())
	require.True(t, annotations.ReplicasAnnotationsNeedUpdate(f.cached, 0))

	scaled, rs, err := f.roCtx.scaleReplicaSet(f.cached, 0, f.rollout, "down")

	require.NoError(t, err)
	assert.False(t, scaled)
	assert.Equal(t, f.cached, rs)
	assert.Empty(t, f.replicaSetVerbs())
	assert.Empty(t, f.events())
}

// If the patch is rejected, its error is returned, no scaling event is recorded and no write is remembered.
func TestScaleReplicaSetReturnsPatchError(t *testing.T) {
	f := newReplicaSetPatchFixture(t, nil, nil)
	f.kubeclient.PrependReactor("patch", "replicasets", func(action testclient.Action) (bool, runtime.Object, error) {
		return true, nil, k8serrors.NewForbidden(appsv1.Resource("replicasets"), f.cached.Name, errors.New("not allowed"))
	})

	scaled, _, err := f.roCtx.scaleReplicaSet(f.cached, 4, f.rollout, "down")

	require.Error(t, err)
	assert.True(t, k8serrors.IsForbidden(err), "got: %v", err)
	assert.False(t, scaled)
	assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())
	assert.Equal(t, int32(10), *f.liveReplicaSet(t).Spec.Replicas)
	assert.Empty(t, f.events())
	assert.Nil(t, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{f.cached}))
}

func TestReplicaSetScalePatch(t *testing.T) {
	newRS := func(uid string, replicas int32, annotations map[string]string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{Name: "foo", UID: patchtypes.UID(uid), ResourceVersion: "100", Annotations: annotations},
			Spec:       appsv1.ReplicaSetSpec{Replicas: &replicas},
		}
	}
	tests := []struct {
		name   string
		from   *appsv1.ReplicaSet
		scaled *appsv1.ReplicaSet
		want   string
	}{
		{
			name:   "scale",
			from:   newRS("abc", 100, map[string]string{"a": "1"}),
			scaled: newRS("abc", 90, map[string]string{"a": "1"}),
			want:   `{"metadata":{"uid":"abc"},"spec":{"replicas":90}}`,
		},
		{
			name:   "annotations added, changed and removed, the others left alone",
			from:   newRS("abc", 100, map[string]string{"keep": "1", "change": "1", "remove": "1"}),
			scaled: newRS("abc", 100, map[string]string{"keep": "1", "change": "2", "add": "1"}),
			want:   `{"metadata":{"annotations":{"add":"1","change":"2","remove":null},"uid":"abc"}}`,
		},
		{
			name:   "scale and annotations",
			from:   newRS("abc", 100, nil),
			scaled: newRS("abc", 0, map[string]string{"a": "1"}),
			want:   `{"metadata":{"annotations":{"a":"1"},"uid":"abc"},"spec":{"replicas":0}}`,
		},
		{
			name:   "no uid precondition when the uid is unknown",
			from:   newRS("", 100, nil),
			scaled: newRS("", 90, nil),
			want:   `{"spec":{"replicas":90}}`,
		},
		{
			name:   "nothing to change",
			from:   newRS("abc", 100, map[string]string{"a": "1"}),
			scaled: newRS("abc", 100, map[string]string{"a": "1"}),
			want:   "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			patch, err := replicaSetScalePatch(test.from, test.scaled)
			require.NoError(t, err)
			// Compared as exact bytes: the patch must contain nothing else, in particular no resourceVersion.
			assert.Equal(t, test.want, string(patch))
		})
	}
}

// injectedAntiAffinity returns the affinity of a ReplicaSet whose pod template holds the anti-affinity rule that the
// controller injects against the pods of the stable ReplicaSet with the given pod-template-hash.
func injectedAntiAffinity(stablePodHash string) *corev1.Affinity {
	return &corev1.Affinity{PodAntiAffinity: &corev1.PodAntiAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{{
			LabelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{
				Key:      v1alpha1.DefaultRolloutUniqueLabelKey,
				Operator: metav1.LabelSelectorOpIn,
				Values:   []string{stablePodHash},
			}}},
			Namespaces:  []string{metav1.NamespaceDefault},
			TopologyKey: "kubernetes.io/hostname",
		}},
	}}
}

// The revision is written with a merge patch of the annotations that change. It is applied although the ReplicaSet
// in the API has a newer resourceVersion than the copy the revision was computed for, which would reject an Update.
// That is the rollback case: the ReplicaSet that gets the new revision already has its pods, so the ReplicaSet
// controller keeps updating its status.
func TestSyncReplicaSetRevisionPatchesTheRevision(t *testing.T) {
	f := newReplicaSetPatchFixture(t, nil, nil)
	older := f.cached.DeepCopy()
	older.Name = "foo-older"
	older.UID = "older-uid"
	older.Annotations[annotations.RevisionAnnotation] = "3"
	f.roCtx.newRS = f.cached
	f.roCtx.olderRSs = []*appsv1.ReplicaSet{older}

	// The fixture is set up so that an Update of the cached copy is rejected.
	_, err := f.roCtx.updateReplicaSet(context.Background(), f.cached.DeepCopy())
	require.True(t, k8serrors.IsConflict(err), "got: %v", err)
	f.kubeclient.ClearActions()

	synced, err := f.roCtx.syncReplicaSetRevision()

	require.NoError(t, err)
	assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())
	patch := f.replicaSetPatch(t)
	assert.Equal(t, patchtypes.MergePatchType, patch.GetPatchType())
	assert.Empty(t, patch.GetSubresource())
	// Compared as exact bytes: the patch must contain nothing else, in particular no resourceVersion and no affinity,
	// which did not change.
	assert.Equal(t, fmt.Sprintf(
		`{"metadata":{"annotations":{"rollout.argoproj.io/revision":"4","rollout.argoproj.io/revision-history":"1"},"uid":"%s"}}`,
		f.cached.UID), string(patch.GetPatch()))

	live := f.liveReplicaSet(t)
	assert.Equal(t, "4", live.Annotations[annotations.RevisionAnnotation])
	assert.Equal(t, "1", live.Annotations[annotations.RevisionHistoryAnnotation])
	// Everything the patch does not name is left as it was in the API.
	assert.Equal(t, int32(7), live.Status.ReadyReplicas)
	assert.Equal(t, int32(10), *live.Spec.Replicas)
	assert.Equal(t, f.cached.Spec.Template, live.Spec.Template)

	// The caller gets the ReplicaSet as the API has it, and the copy it passed in is not modified.
	assert.Equal(t, "4", synced.Annotations[annotations.RevisionAnnotation])
	assert.Equal(t, int32(7), synced.Status.ReadyReplicas)
	assert.Equal(t, "1", f.cached.Annotations[annotations.RevisionAnnotation])

	// The write is recorded, so that no reconcile starts from the copy that predates it.
	assert.Equal(t, f.cached, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{f.cached}))
	assert.Nil(t, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{live}))
}

func TestSyncReplicaSetRevisionPatchesMinReadySeconds(t *testing.T) {
	f := newReplicaSetPatchFixture(t, nil, func(rs *appsv1.ReplicaSet) {
		// Something else scaled the ReplicaSet after it was read. The patch must not undo that.
		rs.Spec.Replicas = ptr.To[int32](8)
	})
	f.rollout.Spec.MinReadySeconds = 30
	f.roCtx.newRS = f.cached

	_, err := f.roCtx.syncReplicaSetRevision()

	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf(`{"metadata":{"uid":"%s"},"spec":{"minReadySeconds":30}}`, f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
	live := f.liveReplicaSet(t)
	assert.Equal(t, int32(30), live.Spec.MinReadySeconds)
	assert.Equal(t, int32(8), *live.Spec.Replicas)
}

// The injected anti-affinity rule is also patched, as the merge patch between the two affinities: only the list of
// terms that holds the rule is sent, and the rest of the affinity is left as it is.
func TestSyncReplicaSetRevisionPatchesTheInjectedAntiAffinityRule(t *testing.T) {
	nodeAffinity := &corev1.NodeAffinity{PreferredDuringSchedulingIgnoredDuringExecution: []corev1.PreferredSchedulingTerm{{
		Weight:     1,
		Preference: corev1.NodeSelectorTerm{MatchExpressions: []corev1.NodeSelectorRequirement{{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"a"}}}},
	}}}

	t.Run("moved to the new stable ReplicaSet", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
			rs.Spec.Template.Spec.Affinity = injectedAntiAffinity("old-stable")
			rs.Spec.Template.Spec.Affinity.NodeAffinity = nodeAffinity.DeepCopy()
		}, nil)
		f.rollout.Spec.Template.Spec.Affinity = &corev1.Affinity{NodeAffinity: nodeAffinity.DeepCopy()}
		f.rollout.Spec.Strategy.Canary.AntiAffinity = &v1alpha1.AntiAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &v1alpha1.RequiredDuringSchedulingIgnoredDuringExecution{},
		}
		f.rollout.Status.StableRS = "new-stable"
		f.roCtx.newRS = f.cached
		require.True(t, replicasetutil.IfInjectedAntiAffinityRuleNeedsUpdate(f.cached.Spec.Template.Spec.Affinity, *f.rollout))

		_, err := f.roCtx.syncReplicaSetRevision()

		require.NoError(t, err)
		assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())
		assert.Equal(t, fmt.Sprintf(
			`{"metadata":{"uid":"%s"},"spec":{"template":{"spec":{"affinity":{"podAntiAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":[{"labelSelector":{"matchExpressions":[{"key":"rollouts-pod-template-hash","operator":"In","values":["new-stable"]}]},"namespaces":["default"],"topologyKey":"kubernetes.io/hostname"}]}}}}}}`,
			f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
		live := f.liveReplicaSet(t)
		assert.Equal(t, replicasetutil.GenerateReplicaSetAffinity(*f.rollout), live.Spec.Template.Spec.Affinity)
		assert.Equal(t, nodeAffinity, live.Spec.Template.Spec.Affinity.NodeAffinity)
		assert.Equal(t, int32(7), live.Status.ReadyReplicas)
	})
	t.Run("removed once the ReplicaSet is the stable one", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, func(rs *appsv1.ReplicaSet) {
			rs.Spec.Template.Spec.Affinity = injectedAntiAffinity("old-stable")
		}, nil)
		f.rollout.Spec.Strategy.Canary.AntiAffinity = &v1alpha1.AntiAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &v1alpha1.RequiredDuringSchedulingIgnoredDuringExecution{},
		}
		f.rollout.Status.StableRS = f.cached.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
		// An annotation copied from the Rollout is what makes the sync write to the ReplicaSet.
		f.rollout.Annotations["team"] = "payments"
		f.roCtx.newRS = f.cached

		_, err := f.roCtx.syncReplicaSetRevision()

		require.NoError(t, err)
		assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())
		assert.Equal(t, fmt.Sprintf(
			`{"metadata":{"annotations":{"rollout.argoproj.io/revision-history":"1","team":"payments"},"uid":"%s"},"spec":{"template":{"spec":{"affinity":null}}}}`,
			f.cached.UID), string(f.replicaSetPatch(t).GetPatch()))
		live := f.liveReplicaSet(t)
		assert.Nil(t, live.Spec.Template.Spec.Affinity)
		assert.Equal(t, "payments", live.Annotations["team"])
	})
}

// A ReplicaSet that is already as the sync wants it is not written to.
func TestPatchReplicaSetRevisionSendsNothingWhenNothingChanges(t *testing.T) {
	f := newReplicaSetPatchFixture(t, nil, nil)
	synced := f.cached.DeepCopy()

	rs, err := f.roCtx.patchReplicaSetRevision(context.Background(), f.cached, synced)

	require.NoError(t, err)
	assert.Same(t, synced, rs)
	assert.Empty(t, f.replicaSetVerbs())
	assert.Nil(t, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{f.cached}))
}

// If the patch is rejected, its error is returned and no write is remembered.
func TestSyncReplicaSetRevisionReturnsPatchError(t *testing.T) {
	f := newReplicaSetPatchFixture(t, nil, nil)
	f.kubeclient.PrependReactor("patch", "replicasets", func(action testclient.Action) (bool, runtime.Object, error) {
		return true, nil, k8serrors.NewForbidden(appsv1.Resource("replicasets"), f.cached.Name, errors.New("not allowed"))
	})
	f.rollout.Spec.MinReadySeconds = 30
	f.roCtx.newRS = f.cached

	synced, err := f.roCtx.syncReplicaSetRevision()

	require.Error(t, err)
	assert.True(t, k8serrors.IsForbidden(err), "got: %v", err)
	assert.Nil(t, synced)
	assert.Equal(t, []string{"patch"}, f.replicaSetVerbs())
	assert.Equal(t, int32(0), f.liveReplicaSet(t).Spec.MinReadySeconds)
	assert.Nil(t, f.roCtx.staleReplicaSet([]*appsv1.ReplicaSet{f.cached}))
}

// A change that the patch cannot express is sent as an Update, as it was before. There is none today, so this calls
// patchReplicaSetRevision with one directly.
func TestPatchReplicaSetRevisionFallsBackToUpdate(t *testing.T) {
	newUnsupportedChange := func(rs *appsv1.ReplicaSet) *appsv1.ReplicaSet {
		synced := rs.DeepCopy()
		synced.Annotations[annotations.RevisionAnnotation] = "2"
		synced.Spec.Template.Labels["role"] = "canary"
		return synced
	}

	t.Run("updated", func(t *testing.T) {
		// The ReplicaSet in the API is the one that was read, so the Update is accepted.
		f := newReplicaSetPatchFixture(t, nil, func(rs *appsv1.ReplicaSet) {
			rs.ResourceVersion = "100"
		})

		synced, err := f.roCtx.patchReplicaSetRevision(context.Background(), f.cached, newUnsupportedChange(f.cached))

		require.NoError(t, err)
		assert.Equal(t, []string{"update"}, f.replicaSetVerbs())
		live := f.liveReplicaSet(t)
		assert.Equal(t, "2", live.Annotations[annotations.RevisionAnnotation])
		assert.Equal(t, "canary", live.Spec.Template.Labels["role"])
		assert.Equal(t, live.ResourceVersion, synced.ResourceVersion)
	})
	t.Run("rejected if the ReplicaSet was written to since it was read", func(t *testing.T) {
		f := newReplicaSetPatchFixture(t, nil, nil)

		_, err := f.roCtx.patchReplicaSetRevision(context.Background(), f.cached, newUnsupportedChange(f.cached))

		require.Error(t, err)
		assert.True(t, k8serrors.IsConflict(err), "got: %v", err)
		assert.Equal(t, []string{"update"}, f.replicaSetVerbs())
		assert.Equal(t, "1", f.liveReplicaSet(t).Annotations[annotations.RevisionAnnotation])
	})
}

func TestReplicaSetRevisionPatch(t *testing.T) {
	newRS := func(uid string, annotations map[string]string, minReadySeconds int32, affinity *corev1.Affinity) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{Name: "foo", UID: patchtypes.UID(uid), ResourceVersion: "100", Annotations: annotations},
			Spec: appsv1.ReplicaSetSpec{
				Replicas:        ptr.To[int32](10),
				MinReadySeconds: minReadySeconds,
				Template:        corev1.PodTemplateSpec{Spec: corev1.PodSpec{Affinity: affinity}},
			},
		}
	}
	revision := func(revision, history string) map[string]string {
		annotations := map[string]string{"rollout.argoproj.io/revision": revision}
		if history != "" {
			annotations["rollout.argoproj.io/revision-history"] = history
		}
		return annotations
	}
	tests := []struct {
		name   string
		from   *appsv1.ReplicaSet
		synced *appsv1.ReplicaSet
		want   string
	}{
		{
			name:   "revision",
			from:   newRS("abc", revision("1", ""), 0, nil),
			synced: newRS("abc", revision("4", "1"), 0, nil),
			want:   `{"metadata":{"annotations":{"rollout.argoproj.io/revision":"4","rollout.argoproj.io/revision-history":"1"},"uid":"abc"}}`,
		},
		{
			name:   "minReadySeconds",
			from:   newRS("abc", revision("1", ""), 0, nil),
			synced: newRS("abc", revision("1", ""), 30, nil),
			want:   `{"metadata":{"uid":"abc"},"spec":{"minReadySeconds":30}}`,
		},
		{
			name:   "affinity added",
			from:   newRS("abc", nil, 0, nil),
			synced: newRS("abc", nil, 0, injectedAntiAffinity("stable")),
			want:   `{"metadata":{"uid":"abc"},"spec":{"template":{"spec":{"affinity":{"podAntiAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":[{"labelSelector":{"matchExpressions":[{"key":"rollouts-pod-template-hash","operator":"In","values":["stable"]}]},"namespaces":["default"],"topologyKey":"kubernetes.io/hostname"}]}}}}}}`,
		},
		{
			name:   "affinity removed",
			from:   newRS("abc", nil, 0, injectedAntiAffinity("stable")),
			synced: newRS("abc", nil, 0, nil),
			want:   `{"metadata":{"uid":"abc"},"spec":{"template":{"spec":{"affinity":null}}}}`,
		},
		{
			name: "part of the affinity removed",
			from: func() *appsv1.ReplicaSet {
				affinity := injectedAntiAffinity("stable")
				affinity.PodAffinity = &corev1.PodAffinity{}
				return newRS("abc", nil, 0, affinity)
			}(),
			synced: newRS("abc", nil, 0, &corev1.Affinity{PodAffinity: &corev1.PodAffinity{}}),
			want:   `{"metadata":{"uid":"abc"},"spec":{"template":{"spec":{"affinity":{"podAntiAffinity":null}}}}}`,
		},
		{
			name:   "everything",
			from:   newRS("abc", revision("1", ""), 0, nil),
			synced: newRS("abc", revision("2", "1"), 5, &corev1.Affinity{}),
			want:   `{"metadata":{"annotations":{"rollout.argoproj.io/revision":"2","rollout.argoproj.io/revision-history":"1"},"uid":"abc"},"spec":{"minReadySeconds":5,"template":{"spec":{"affinity":{}}}}}`,
		},
		{
			name:   "no uid precondition when the uid is unknown",
			from:   newRS("", nil, 0, nil),
			synced: newRS("", nil, 30, nil),
			want:   `{"spec":{"minReadySeconds":30}}`,
		},
		{
			name:   "nothing to change",
			from:   newRS("abc", revision("1", ""), 30, injectedAntiAffinity("stable")),
			synced: newRS("abc", revision("1", ""), 30, injectedAntiAffinity("stable")),
			want:   "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			patch, err := replicaSetRevisionPatch(test.from, test.synced)
			require.NoError(t, err)
			// Compared as exact bytes: the patch must contain nothing else, in particular no resourceVersion.
			assert.Equal(t, test.want, string(patch))
		})
	}

	t.Run("a change it cannot express", func(t *testing.T) {
		from := newRS("abc", revision("1", ""), 0, nil)
		synced := newRS("abc", revision("2", "1"), 0, nil)
		synced.Spec.Replicas = ptr.To[int32](5)

		patch, err := replicaSetRevisionPatch(from, synced)

		require.ErrorIs(t, err, errNotRevisionChange)
		assert.Nil(t, patch)
	})
}

func TestSetNewRS(t *testing.T) {
	newRS := func(name, resourceVersion string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: metav1.NamespaceDefault, ResourceVersion: resourceVersion}}
	}
	older := newRS("foo-older", "1")
	cached := newRS("foo-new", "2")
	written := newRS("foo-new", "3")
	allRSs := []*appsv1.ReplicaSet{older, cached}
	c := &rolloutContext{newRS: cached, allRSs: allRSs}

	c.setNewRS(written)

	assert.Same(t, written, c.newRS)
	require.Len(t, c.allRSs, 2)
	assert.Same(t, older, c.allRSs[0])
	assert.Same(t, written, c.allRSs[1], "the entry of the new ReplicaSet in allRSs is replaced too")
	assert.Same(t, cached, allRSs[1], "the slice allRSs was taken from is not changed")

	c.setNewRS(nil)

	assert.Nil(t, c.newRS)
	assert.Same(t, written, c.allRSs[1], "allRSs is left as it is when there is no new ReplicaSet")
}

// The rollback of #5258: the pod template is changed back to that of the stable ReplicaSet while a canary update is
// half way. The stable ReplicaSet is the new one again and gets the next revision. It still has its pods, so the
// ReplicaSet controller has updated its status since the informer delivered it. That must not stop the reconcile
// before it scales anything, and the replica counts of that reconcile are taken from one copy of the ReplicaSet.
func TestRollbackPatchesRevisionOfReplicaSetWrittenToSinceItWasRead(t *testing.T) {
	f := newFixture(t)
	defer f.Close()

	steps := []v1alpha1.CanaryStep{{SetWeight: ptr.To[int32](50)}, {Pause: &v1alpha1.RolloutPause{}}}
	r1 := newCanaryRollout("foo", 10, nil, steps, ptr.To[int32](1), intstr.FromInt32(1), intstr.FromInt32(1))
	r2 := bumpVersion(r1)
	// The pod template was changed back to that of the first revision.
	r3 := bumpVersion(r2)
	r3.Spec.Template = r1.Spec.Template

	// The stable ReplicaSet, which is the new one again, as the informer has it and as it is in the API.
	cachedRS1 := newReplicaSetWithStatus(r1, 5, 5)
	cachedRS1.ResourceVersion = "100"
	rs1PodHash := cachedRS1.Labels[v1alpha1.DefaultRolloutUniqueLabelKey]
	liveRS1 := cachedRS1.DeepCopy()
	liveRS1.ResourceVersion = "250"
	liveRS1.Status.ReadyReplicas = 4
	liveRS1.Status.AvailableReplicas = 4
	// The abandoned canary ReplicaSet.
	rs2 := newReplicaSetWithStatus(r2, 5, 5)
	require.Equal(t, "1", cachedRS1.Annotations[annotations.RevisionAnnotation])
	require.Equal(t, "2", rs2.Annotations[annotations.RevisionAnnotation])

	// The reconcile that noticed the change of the pod template has already run.
	r3 = updateCanaryRolloutStatus(r3, rs1PodHash, 10, 5, 10, false)
	r3.Status.CurrentPodHash = rs1PodHash
	r3.Status.CurrentStepIndex = ptr.To[int32](2)
	r3.Status.ObservedGeneration = strconv.Itoa(int(r3.Generation))

	f.kubeobjects = append(f.kubeobjects, liveRS1, rs2)
	f.replicaSetLister = append(f.replicaSetLister, cachedRS1, rs2)
	f.rolloutLister = append(f.rolloutLister, r3)
	f.objects = append(f.objects, r3)

	// The informers are not started: they hold what the fixture put in them.
	c, _, _ := f.newController(noResyncPeriodFunc)
	// As the API server does, reject an Update that does not carry the resourceVersion of the ReplicaSet.
	f.kubeclient.PrependReactor("update", "replicasets", func(action testclient.Action) (bool, runtime.Object, error) {
		update := action.(testclient.UpdateAction).GetObject().(*appsv1.ReplicaSet)
		if update.Name == liveRS1.Name && update.ResourceVersion != liveRS1.ResourceVersion {
			return true, nil, k8serrors.NewConflict(appsv1.Resource("replicasets"), update.Name, errors.New("the object has been modified; please apply your changes to the latest version and try again"))
		}
		return false, nil, nil
	})
	getReplicaSet := func(name string) *appsv1.ReplicaSet {
		rs, err := f.kubeclient.AppsV1().ReplicaSets(metav1.NamespaceDefault).Get(context.Background(), name, metav1.GetOptions{})
		require.NoError(t, err)
		return rs
	}

	err := c.syncHandler(context.Background(), getKey(r3, t))

	require.NoError(t, err)
	// The stable ReplicaSet has the next revision, and what the ReplicaSet controller wrote is kept.
	rs1 := getReplicaSet(liveRS1.Name)
	assert.Equal(t, "3", rs1.Annotations[annotations.RevisionAnnotation])
	assert.Equal(t, "1", rs1.Annotations[annotations.RevisionHistoryAnnotation])
	assert.Equal(t, int32(4), rs1.Status.ReadyReplicas)
	// The reconcile went on to the scaling: the stable ReplicaSet is being scaled back up.
	assert.Greater(t, *rs1.Spec.Replicas, int32(5))
	for _, action := range f.kubeclient.Actions() {
		assert.False(t, action.Matches("update", "replicasets"), "no ReplicaSet is written with an Update")
	}
}
