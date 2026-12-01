package rollout

import (
	"context"
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	rolloutinformers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions/rollouts/v1alpha1"

	"github.com/stretchr/testify/assert"
	disco "k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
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

func TestRemashalMapFails(t *testing.T) {
	err := remarshalMap(nil, struct{}{})
	assert.Error(t, err)
}
