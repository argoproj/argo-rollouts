//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/rolloutplugin/plugins/statefulset"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// TestStatefulSetPluginAppliesItsPartitionAsItsOwnFieldManager builds the built-in StatefulSet
// plugin of RolloutPlugin on a config for the test's namespace, as the controller does, and calls
// it against a StatefulSet whose partition another field manager has applied. SetWeight applies
// the partition of its weight with force, as the plugin's field manager, together with the
// annotation that records it: the API server answers that apply, gives the plugin the field and
// takes it from the other manager. DeletionCleanup then releases what the plugin applied: it owns
// no field afterwards and the annotation is gone. This is the plugin's own calls to the API server
// (the clients that Init builds), which its unit tests answer with values; it needs no controller,
// so it runs where the controller runs outside the test process too.
func TestStatefulSetPluginAppliesItsPartitionAsItsOwnFieldManager(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	const name = "sts-component"
	s.ApplyManifests(rpStatefulSet(name, 2))
	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()

	// Another manager owns the partition, with the value 0.
	other := "e2e-other-manager"
	applyPatch := []byte(fmt.Sprintf(`{"apiVersion":"apps/v1","kind":"StatefulSet","metadata":{"name":%q},"spec":{"updateStrategy":{"rollingUpdate":{"partition":0}}}}`, name))
	_, err := s.KubeClient().AppsV1().StatefulSets(s.Namespace()).Patch(ctx, name, types.ApplyPatchType, applyPatch, metav1.PatchOptions{FieldManager: other})
	require.NoError(t, err)

	config, writes := s.RecordingRestConfig()
	plugin, err := statefulset.NewPlugin(log.WithField("test", t.Name()), config, nil)
	require.NoError(t, err)
	require.NoError(t, plugin.Init(ctx, s.Namespace()))
	rp := &rov1.RolloutPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "rp-" + name, Namespace: s.Namespace()},
		Spec: rov1.RolloutPluginSpec{
			WorkloadRef: rov1.WorkloadRef{APIVersion: "apps/v1", Kind: "StatefulSet", Name: name},
		},
	}
	read := func() (partition int32, annotation string, owners []string) {
		t.Helper()
		sts, err := s.KubeClient().AppsV1().StatefulSets(s.Namespace()).Get(ctx, name, metav1.GetOptions{})
		require.NoError(t, err)
		if ru := sts.Spec.UpdateStrategy.RollingUpdate; ru != nil && ru.Partition != nil {
			partition = *ru.Partition
		}
		return partition, sts.Annotations[statefulset.PartitionAnnotation], rpPartitionOwners(t, sts)
	}

	// 50% of 2 replicas: one pod is updated, so the partition is 1.
	require.NoError(t, plugin.SetWeight(ctx, rp, 50))
	partition, annotation, owners := read()
	assert.Equal(t, int32(1), partition)
	assert.Equal(t, "1", annotation, "the annotation records the partition the plugin applied")
	assert.Equal(t, []string{statefulset.FieldManager}, owners, "the forced apply takes the partition from %s", other)
	assert.Equal(t, []string{"patch statefulsets/" + name}, writes.Take(), "one apply")

	require.NoError(t, plugin.DeletionCleanup(ctx, rp))
	assert.Equal(t, []string{"patch statefulsets/" + name}, writes.Take(), "one apply that releases the fields")
	sts, err := s.KubeClient().AppsV1().StatefulSets(s.Namespace()).Get(ctx, name, metav1.GetOptions{})
	require.NoError(t, err)
	assert.False(t, pluginOwnsStatefulSetFields(sts), "the plugin owns no field once it has released them")
	assert.NotContains(t, sts.Annotations, statefulset.PartitionAnnotation)
	partition, _, owners = read()
	assert.Empty(t, owners, "nobody owns the partition: the API server defaults it")
	assert.Equal(t, int32(0), partition)
}
