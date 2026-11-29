package annotations

import (
	"testing"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

// TestRevisionOfTheNewReplicaSet: the revision a ReplicaSet is given when it
// is, or becomes again, the one of the Rollout's pod template, and the
// revisions it had before, which it keeps as its history. A ReplicaSet gets a
// higher revision when the Rollout goes back to it; it never gets a lower
// one.
func TestRevisionOfTheNewReplicaSet(t *testing.T) {
	tests := []struct {
		name string
		// has are the revision and the history the ReplicaSet has; exists
		// says that it is in the cluster already.
		has     map[string]string
		exists  bool
		asked   string
		changed bool
		want    map[string]string
	}{
		{
			name: "a ReplicaSet that is about to be created", asked: "1", changed: true,
			want: map[string]string{RevisionAnnotation: "1", DesiredReplicasAnnotation: "3"},
		},
		{
			name: "one that has the revision it is asked to have", exists: true, asked: "2",
			has:  map[string]string{RevisionAnnotation: "2"},
			want: map[string]string{RevisionAnnotation: "2"},
		},
		{
			name: "gone back to: revision 1 becomes 3, and 1 is its history", exists: true, asked: "3", changed: true,
			has:  map[string]string{RevisionAnnotation: "1"},
			want: map[string]string{RevisionAnnotation: "3", RevisionHistoryAnnotation: "1"},
		},
		{
			name: "gone back to a second time: the history grows", exists: true, asked: "5", changed: true,
			has:  map[string]string{RevisionAnnotation: "3", RevisionHistoryAnnotation: "1"},
			want: map[string]string{RevisionAnnotation: "5", RevisionHistoryAnnotation: "1,3"},
		},
		{
			// Old ReplicaSets were deleted since, and the number worked out
			// from the ones that are left is lower.
			name: "asked to have a lower revision than it has", exists: true, asked: "2",
			has:  map[string]string{RevisionAnnotation: "4", RevisionHistoryAnnotation: "1"},
			want: map[string]string{RevisionAnnotation: "4", RevisionHistoryAnnotation: "1"},
		},
		{
			name: "one in the cluster without a revision", exists: true, asked: "2", changed: true,
			has:  map[string]string{},
			want: map[string]string{RevisionAnnotation: "2"},
		},
		{
			name: "a revision that is no number is left alone", exists: true, asked: "2",
			has:  map[string]string{RevisionAnnotation: "two"},
			want: map[string]string{RevisionAnnotation: "two"},
		},
		{
			name: "asked for a revision that is no number", exists: true, asked: "next",
			has:  map[string]string{RevisionAnnotation: "1"},
			want: map[string]string{RevisionAnnotation: "1"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ro := &v1alpha1.Rollout{Spec: v1alpha1.RolloutSpec{Replicas: ptr.To[int32](3)}}
			rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "foo-abc", Annotations: test.has}}
			assert.Equal(t, test.changed, SetNewReplicaSetAnnotations(ro, rs, test.asked, test.exists))
			assert.Equal(t, test.want, rs.Annotations)
		})
	}
}
