package rollout

import (
	"context"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	rolloutinformers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions/rollouts/v1alpha1"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	disco "k8s.io/client-go/discovery"
	discofake "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/scheme"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
)

func newResolver(dynamicClient dynamic.Interface, discoveryClient disco.DiscoveryInterface, rolloutClient versioned.Interface) (*informerBasedTemplateResolver, context.CancelFunc) {
	rolloutsInformer := rolloutinformers.NewRolloutInformer(rolloutClient, "", time.Minute, cache.Indexers{})
	// argoprojectclientset := fake.Clientset{}
	resolver := NewInformerBasedWorkloadRefResolver("", dynamicClient, discoveryClient, rolloutClient, rolloutsInformer)
	stop := make(chan struct{})
	go rolloutsInformer.Run(stop)
	cache.WaitForCacheSync(stop, rolloutsInformer.HasSynced)
	return resolver, func() {
		close(stop)
		resolver.Stop()
	}
}

func TestResolve_NotSupportedKind(t *testing.T) {
	rollout := v1alpha1.Rollout{
		ObjectMeta: v1.ObjectMeta{
			Namespace: "default",
		},
		Spec: v1alpha1.RolloutSpec{
			WorkloadRef: &v1alpha1.ObjectRef{
				Name:       "my-rs",
				Kind:       "Deployment",
				APIVersion: "apps/v1",
			},
		},
	}

	discoveryClient := &discofake.FakeDiscovery{Fake: &k8stesting.Fake{
		Resources: []*metav1.APIResourceList{
			{
				GroupVersion: appsv1.SchemeGroupVersion.String(),
				APIResources: []metav1.APIResource{
					{Name: "replicasets", Namespaced: true, Kind: "ReplicaSet"},
				},
			},
		},
	}}
	dynamicClient := dynamicfake.NewSimpleDynamicClient(scheme.Scheme)

	resolver, cancel := newResolver(dynamicClient, discoveryClient, fake.NewSimpleClientset())
	defer cancel()

	err := resolver.Resolve(&rollout)

	assert.Error(t, err)
	assert.True(t, errors.IsNotFound(err))
}

func TestRemashalMapFails(t *testing.T) {
	err := remarshalMap(nil, struct{}{})
	assert.Error(t, err)
}
