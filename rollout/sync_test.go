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

// TestPersistRolloutStatusConditionsObservedGeneration verifies that a reconciliation records the current
// generation on the conditions, including the ones that do not change otherwise
func TestPersistRolloutStatusConditionsObservedGeneration(t *testing.T) {
	newCtx := func(r *v1alpha1.Rollout, clientset *fake.Clientset) *rolloutContext {
		return &rolloutContext{
			rollout: r,
			log:     logutil.WithRollout(r),
			reconcilerBase: reconcilerBase{
				argoprojclientset: clientset,
				recorder:          record.NewFakeEventRecorder(),
				metricsServer:     newFakeMetricsRecorder(t),
			},
			pauseContext: &pauseContext{rollout: r},
		}
	}
	// newStaleRollout returns a rollout whose conditions were all evaluated against the previous generation
	newStaleRollout := func() *v1alpha1.Rollout {
		r := newCanaryRollout("foo", 1, nil, nil, nil, intstr.FromInt(1), intstr.FromInt(0))
		r.Status.CurrentPodHash = "abc123"
		r.Status.StableRS = "def456"
		progressing, _ := newProgressingCondition(conditions.ReplicaSetUpdatedReason, r, "")
		available, _ := newAvailableCondition(false)
		completed, _ := newCompletedCondition(false)
		paused, _ := newPausedCondition(false)
		r.Status.Conditions = []v1alpha1.RolloutCondition{progressing, available, completed, paused}
		for i := range r.Status.Conditions {
			r.Status.Conditions[i].ObservedGeneration = r.Generation - 1
			r.Status.Conditions[i].LastUpdateTime = metav1.NewTime(timeutil.Now().Add(-time.Minute).Truncate(time.Second))
		}
		r.Status.ObservedGeneration = strconv.Itoa(int(r.Generation))
		return r
	}
	observedGenerations := func(status v1alpha1.RolloutStatus) map[v1alpha1.RolloutConditionType]int64 {
		generations := map[v1alpha1.RolloutConditionType]int64{}
		for _, cond := range status.Conditions {
			generations[cond.Type] = cond.ObservedGeneration
		}
		return generations
	}

	t.Run("unchanged conditions", func(t *testing.T) {
		r := newStaleRollout()
		roCtx := newCtx(r, fake.NewSimpleClientset(r))
		// calculateBaseStatus shares the conditions slice between the old and new status
		newStatus := roCtx.rollout.Status
		assert.NoError(t, roCtx.persistRolloutStatus(&newStatus))

		// newRollout is only set when the patch was sent
		require.NotNil(t, roCtx.newRollout)
		assert.Equal(t, map[v1alpha1.RolloutConditionType]int64{
			v1alpha1.RolloutProgressing: r.Generation,
			v1alpha1.RolloutAvailable:   r.Generation,
			v1alpha1.RolloutCompleted:   r.Generation,
			v1alpha1.RolloutPaused:      r.Generation,
		}, observedGenerations(roCtx.newRollout.Status))
		for i, cond := range roCtx.newRollout.Status.Conditions {
			assert.True(t, cond.LastUpdateTime.Equal(&r.Status.Conditions[i].LastUpdateTime))
		}
	})

	t.Run("conditions that do not reflect the new pause yet", func(t *testing.T) {
		r := newStaleRollout()
		r.Spec.Paused = true
		clientset := fake.NewSimpleClientset(r)
		roCtx := newCtx(r, clientset)
		newStatus := roCtx.rollout.Status
		assert.NoError(t, roCtx.persistRolloutStatus(&newStatus))
		require.NotNil(t, roCtx.newRollout)
		assert.Equal(t, map[v1alpha1.RolloutConditionType]int64{
			v1alpha1.RolloutProgressing: r.Generation - 1,
			v1alpha1.RolloutAvailable:   r.Generation,
			v1alpha1.RolloutCompleted:   r.Generation,
			v1alpha1.RolloutPaused:      r.Generation - 1,
		}, observedGenerations(roCtx.newRollout.Status))

		// The next reconciliation sets them
		roCtx = newCtx(roCtx.newRollout, clientset)
		assert.NoError(t, roCtx.checkPausedConditions())
		require.NotNil(t, roCtx.newRollout)
		pausedCond := conditions.GetRolloutCondition(roCtx.newRollout.Status, v1alpha1.RolloutPaused)
		assert.Equal(t, corev1.ConditionTrue, pausedCond.Status)
		assert.Equal(t, map[v1alpha1.RolloutConditionType]int64{
			v1alpha1.RolloutProgressing: r.Generation,
			v1alpha1.RolloutAvailable:   r.Generation,
			v1alpha1.RolloutCompleted:   r.Generation,
			v1alpha1.RolloutPaused:      r.Generation,
		}, observedGenerations(roCtx.newRollout.Status))
	})

	t.Run("stale Paused condition while the rollout is aborted", func(t *testing.T) {
		r := newStaleRollout()
		paused, _ := newPausedCondition(true)
		paused.ObservedGeneration = r.Generation - 1
		conditions.SetRolloutCondition(&r.Status, paused)
		aborted, _ := newProgressingCondition(conditions.RolloutAbortedReason, r, "")
		aborted.ObservedGeneration = r.Generation - 1
		conditions.SetRolloutCondition(&r.Status, aborted)
		r.Status.Abort = true
		now := timeutil.MetaNow()
		r.Status.AbortedAt = &now

		clientset := fake.NewSimpleClientset(r)
		roCtx := newCtx(r, clientset)
		newStatus := roCtx.rollout.Status
		assert.NoError(t, roCtx.persistRolloutStatus(&newStatus))
		require.NotNil(t, roCtx.newRollout)
		pausedCond := conditions.GetRolloutCondition(roCtx.newRollout.Status, v1alpha1.RolloutPaused)
		assert.Equal(t, corev1.ConditionTrue, pausedCond.Status)
		generations := observedGenerations(roCtx.newRollout.Status)
		assert.Equal(t, r.Generation-1, generations[v1alpha1.RolloutPaused])
		assert.Equal(t, r.Generation, generations[v1alpha1.RolloutProgressing])

		// The kept generation does not cause another patch
		roCtx = newCtx(roCtx.newRollout, clientset)
		newStatus = roCtx.rollout.Status
		assert.NoError(t, roCtx.persistRolloutStatus(&newStatus))
		assert.Nil(t, roCtx.newRollout)
	})

	t.Run("InvalidSpec without a generation from an older controller", func(t *testing.T) {
		r := newStaleRollout()
		specErr := errors.New("bad spec")
		msg := fmt.Sprintf("The Rollout \"%s\" is invalid: %s", r.Name, specErr)
		invalid := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, msg)
		invalid.LastUpdateTime = metav1.NewTime(timeutil.Now().Add(-time.Minute).Truncate(time.Second))
		conditions.SetRolloutCondition(&r.Status, *invalid)

		clientset := fake.NewSimpleClientset(r)
		roCtx := newCtx(r, clientset)
		assert.NoError(t, roCtx.createInvalidRolloutCondition(specErr, r))
		require.NotNil(t, roCtx.newRollout)
		cond := conditions.GetRolloutCondition(roCtx.newRollout.Status, v1alpha1.InvalidSpec)
		assert.Equal(t, r.Generation, cond.ObservedGeneration)
		assert.True(t, cond.LastUpdateTime.Equal(&invalid.LastUpdateTime))

		// It is only written once
		roCtx = newCtx(roCtx.newRollout, clientset)
		assert.NoError(t, roCtx.createInvalidRolloutCondition(specErr, roCtx.rollout))
		assert.Nil(t, roCtx.newRollout)
	})

	t.Run("only InvalidSpec is evaluated when the spec is invalid", func(t *testing.T) {
		r := newStaleRollout()
		specErr := errors.New("bad spec")
		msg := fmt.Sprintf("The Rollout \"%s\" is invalid: %s", r.Name, specErr)
		invalid := conditions.NewRolloutCondition(v1alpha1.InvalidSpec, corev1.ConditionTrue, conditions.InvalidSpecReason, msg)
		invalid.ObservedGeneration = r.Generation - 1
		conditions.SetRolloutCondition(&r.Status, *invalid)
		r.Status.ObservedGeneration = strconv.Itoa(int(r.Generation - 1))

		roCtx := newCtx(r, fake.NewSimpleClientset(r))
		assert.NoError(t, roCtx.createInvalidRolloutCondition(specErr, r))
		require.NotNil(t, roCtx.newRollout)
		generations := observedGenerations(roCtx.newRollout.Status)
		assert.Equal(t, r.Generation, generations[v1alpha1.InvalidSpec])
		assert.Equal(t, r.Generation-1, generations[v1alpha1.RolloutProgressing])
		assert.Equal(t, r.Generation-1, generations[v1alpha1.RolloutAvailable])
	})
}
