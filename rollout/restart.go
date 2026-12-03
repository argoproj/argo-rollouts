package rollout

import (
	"context"
	"fmt"
	"sort"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1beta1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	podutil "k8s.io/kubernetes/pkg/api/v1/pod"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/defaults"
	"github.com/argoproj/argo-rollouts/utils/replicaset"
	replicasetutil "github.com/argoproj/argo-rollouts/utils/replicaset"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

const (
	// restartPodCheckTime prevents the Rollout from not making any progress with restarting Pods. When pods can be restarted
	// faster than the old pods can be scaled down, the parent's ReplicaSet's availableReplicas does not change. A rollout
	// relies on changes to the availableReplicas of the ReplicaSet to detect when the controller should requeue and continue
	// deleting pods. In this situation, the rollout does not requeue and won't make any more progress restarting pods until
	// the resync period passes or another change is made to the Rollout. The controller requeue Rollouts with deleted
	// Polls every 30 seconds to make sure the rollout is not stuck.
	restartPodCheckTime = 30 * time.Second
)

// RolloutPodRestarter describes the components needed for the controller to restart all the pods of
// a rollout.
type RolloutPodRestarter struct {
	client       kubernetes.Interface
	resyncPeriod time.Duration
	enqueueAfter func(obj any, duration time.Duration)
}

// checkEnqueueRollout enqueues a Rollout if the Rollout's restartedAt is within the next resync
func (p RolloutPodRestarter) checkEnqueueRollout(roCtx *rolloutContext) {
	logCtx := roCtx.log.WithField("Reconciler", "PodRestarter")
	now := nowFn().UTC()
	if roCtx.rollout.Spec.RestartAt == nil || now.After(roCtx.rollout.Spec.RestartAt.Time) {
		return
	}
	nextResync := now.Add(p.resyncPeriod)
	// Only enqueue if the Restart time is before the next sync period
	if nextResync.After(roCtx.rollout.Spec.RestartAt.Time) {
		timeRemaining := roCtx.rollout.Spec.RestartAt.Sub(now)
		logCtx.Infof("Enqueueing Rollout in %s seconds for restart", timeRemaining.String())
		p.enqueueAfter(roCtx.rollout, timeRemaining)
	}
}

// Reconcile gets all pods of a Rollout and confirms that have creationTimestamps newer than
// spec.restartAt. If not, iterates pods and deletes pods which do not have a deletion timestamp,
// and were created before spec.restartedAt. If the rollout is a canary rollout, it can restart
// multiple pods, up to maxUnavailable or 1, whichever is greater. Returns the number of pods
// restarted.
func (p *RolloutPodRestarter) Reconcile(roCtx *rolloutContext) (int, error) {
	ctx := context.TODO()
	logCtx := roCtx.log.WithField("Reconciler", "PodRestarter")
	p.checkEnqueueRollout(roCtx)
	restarted := 0
	if !replicaset.NeedsRestart(roCtx.rollout) {
		return restarted, nil
	}
	s := NewSortReplicaSetsByPriority(roCtx)
	sort.Sort(s)
	rolloutPods, err := p.getRolloutPods(ctx, roCtx.rollout, s.allRSs)
	if err != nil {
		return restarted, err
	}
	plan := planPodRestart(roCtx.rollout, s.allRSs, rolloutPods)
	logCtx.Infof("Reconcile pod restart (%s)", plan.reasoning)

	restartedAt := roCtx.rollout.Spec.RestartAt
	needsRestart := plan.needsRestart
	canRestart := plan.canRestart
	for _, pod := range plan.candidates {
		if canRestart <= 0 {
			break
		}
		newLogCtx := logCtx.WithField("Pod", pod.Name).WithField("CreatedAt", pod.CreationTimestamp.Format(time.RFC3339)).WithField("RestartAt", restartedAt.Format(time.RFC3339))
		newLogCtx.Info("restarting Pod that's older than restartAt Time")
		evictTarget := policy.Eviction{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pod.Name,
				Namespace: pod.Namespace,
			},
		}
		err := p.client.CoreV1().Pods(pod.Namespace).Evict(ctx, &evictTarget)
		if err != nil {
			if k8serrors.IsTooManyRequests(err) {
				// A PodDisruptionBudget prevented us from evicting the pod.
				// Continue and allow rollout requeue to try again later.
				newLogCtx.Warn(err)
				continue
			}
			return restarted, err
		}
		canRestart -= 1
		restarted += 1
	}
	remaining := needsRestart - restarted

	if remaining != 0 {
		logCtx.Infof("%d/%d pods require restart. restarted %d. retrying in %v", needsRestart, len(rolloutPods), restarted, restartPodCheckTime)
		p.enqueueAfter(roCtx.rollout, restartPodCheckTime)
	} else {
		logCtx.Infof("all %d pods are current. setting restartedAt", len(rolloutPods))
		roCtx.SetRestartedAt()
	}
	return restarted, err
}

// podRestartPlan is what a pass of a restart does with the pods of a Rollout.
type podRestartPlan struct {
	// needsRestart is how many pods are older than spec.restartAt, those that are being deleted included.
	needsRestart int
	// candidates are the pods that are older than spec.restartAt and are not being deleted, in the order in
	// which they are evicted.
	candidates []*corev1.Pod
	// canRestart is how many of the candidates may be evicted in this pass. It can be zero or less.
	canRestart int32
	// reasoning is the numbers that canRestart comes from, for the log.
	reasoning string
}

// planPodRestart decides which pods of a Rollout a pass of a restart evicts. The ReplicaSets are in the order
// in which their pods are to go. As many pods are evicted at once as maxUnavailable allows, and at least one;
// pods that are unavailable already count against that.
func planPodRestart(ro *v1alpha1.Rollout, sortedRSs []*appsv1.ReplicaSet, rolloutPods []*corev1.Pod) podRestartPlan {
	// total replicas can be higher than spec.replicas (e.g. when we are a canary weight that is not
	// evenly divisible by the spec.replicas)
	totalReplicas := replicasetutil.GetReplicaCountForReplicaSets(sortedRSs)
	replicas := defaults.GetReplicasOrDefault(ro.Spec.Replicas)
	available := getAvailablePodCount(rolloutPods, ro.Spec.MinReadySeconds)
	maxUnavailable := replicasetutil.MaxUnavailable(ro)
	// maxUnavailable might be 0. we ignore this because need to be able to restart at least 1
	concurrentRestart := maxInt(maxUnavailable, int32(1))

	// we take the higher of totalReplicas vs. replicas when calculating effectiveMinAvailable
	// to handle the case where we are at a non-divisible canary weight
	effMinAvailable := maxInt(replicas, totalReplicas) - concurrentRestart

	plan := podRestartPlan{canRestart: available - effMinAvailable}
	plan.reasoning = fmt.Sprintf("replicas:%d, totalReplicas:%d, available:%d, maxUnavailable:%d, effectiveMinAvailable:%d, concurrentRestart:%d, canRestart:%d",
		replicas, totalReplicas, available, maxUnavailable, effMinAvailable, concurrentRestart, plan.canRestart)

	restartedAt := ro.Spec.RestartAt
	for _, pod := range rolloutPods {
		if pod.CreationTimestamp.After(restartedAt.Time) || pod.CreationTimestamp.Equal(restartedAt) {
			continue
		}
		plan.needsRestart += 1
		if pod.DeletionTimestamp != nil {
			continue
		}
		plan.candidates = append(plan.candidates, pod)
	}
	return plan
}

// podsOfReplicaSets returns the pods that one of the ReplicaSets owns.
func podsOfReplicaSets(pods []corev1.Pod, allRSs []*appsv1.ReplicaSet) []*corev1.Pod {
	rolloutReplicaSetUIDS := make(map[types.UID]bool)
	for _, rs := range allRSs {
		rolloutReplicaSetUIDS[rs.UID] = true
	}
	var rolloutPods []*corev1.Pod
	for i, pod := range pods {
		for _, ownerRef := range pod.OwnerReferences {
			if _, ok := rolloutReplicaSetUIDS[ownerRef.UID]; ok {
				rolloutPods = append(rolloutPods, &pods[i])
			}
		}
	}
	return rolloutPods
}

func maxInt(left, right int32) int32 {
	if left > right {
		return left
	}
	return right
}

func minInt(left, right int32) int32 {
	if left < right {
		return left
	}
	return right
}

// getRolloutPods returns all pods associated with a rollout
func (p *RolloutPodRestarter) getRolloutPods(ctx context.Context, ro *v1alpha1.Rollout, allRSs []*appsv1.ReplicaSet) ([]*corev1.Pod, error) {
	pods, err := p.client.CoreV1().Pods(ro.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: metav1.FormatLabelSelector(ro.Spec.Selector),
	})
	if err != nil {
		return nil, err
	}
	return podsOfReplicaSets(pods.Items, allRSs), nil
}

func getAvailablePodCount(pods []*corev1.Pod, minReadySeconds int32) int32 {
	var available int32
	now := timeutil.MetaNow()
	for _, pod := range pods {
		if podutil.IsPodAvailable(pod, minReadySeconds, now) && pod.DeletionTimestamp == nil {
			available += 1
		}
	}
	return available
}

func NewSortReplicaSetsByPriority(roCtx *rolloutContext) SortReplicaSetsByPriority {
	newRSName := ""
	if roCtx.newRS != nil {
		newRSName = roCtx.newRS.Name
	}
	stableRS := roCtx.stableRS
	stableRSName := ""
	if stableRS != nil {
		stableRSName = stableRS.Name
	}
	return SortReplicaSetsByPriority{
		allRSs:   roCtx.allRSs,
		newRS:    newRSName,
		stableRS: stableRSName,
	}
}

// SortReplicaSetsByPriority sorts the ReplicaSets with the following Priority:
// 1. Stable RS
// 2. New RS
// 3. Older ReplicaSets
type SortReplicaSetsByPriority struct {
	allRSs   []*appsv1.ReplicaSet
	newRS    string
	stableRS string
}

func (s SortReplicaSetsByPriority) Len() int {
	return len(s.allRSs)
}

func (s SortReplicaSetsByPriority) Swap(i, j int) {
	rs := s.allRSs[i]
	s.allRSs[i] = s.allRSs[j]
	s.allRSs[j] = rs
}

func (s SortReplicaSetsByPriority) Less(i, j int) bool {
	iRS := s.allRSs[i]
	jRS := s.allRSs[j]
	if iRS.Name == s.stableRS {
		return true
	}
	if jRS.Name == s.stableRS {
		return false
	}
	if iRS.Name == s.newRS {
		return true
	}
	if jRS.Name == s.newRS {
		return false
	}

	return iRS.CreationTimestamp.Before(&jRS.CreationTimestamp)
}
