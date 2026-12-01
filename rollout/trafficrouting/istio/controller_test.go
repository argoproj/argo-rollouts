package istio

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/dynamicinformer"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	rolloutfake "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned/fake"
	rolloutinformers "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
	testutil "github.com/argoproj/argo-rollouts/test/util"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
)

func NewFakeIstioController(objs ...runtime.Object) *IstioController {
	var argoprojObjs []runtime.Object
	var istioObjs []runtime.Object

	for _, obj := range objs {
		switch obj.(type) {
		case *v1alpha1.Rollout:
			argoprojObjs = append(argoprojObjs, obj)
		case *unstructured.Unstructured:
			istioObjs = append(istioObjs, obj)
		}
	}

	rolloutClient := rolloutfake.NewSimpleClientset(argoprojObjs...)
	rolloutInformerFactory := rolloutinformers.NewSharedInformerFactory(rolloutClient, 0)
	dynamicClientSet := testutil.NewFakeDynamicClient(istioObjs...)
	dynamicInformerFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClientSet, 0)
	virtualServiceInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioVirtualServiceGVR()).Informer()
	destinationRuleInformer := dynamicInformerFactory.ForResource(istioutil.GetIstioDestinationRuleGVR()).Informer()

	c := NewIstioController(IstioControllerConfig{
		ArgoprojClientSet:       rolloutClient,
		DynamicClientSet:        dynamicClientSet,
		EnqueueRollout:          func(ro any) {},
		RolloutsInformer:        rolloutInformerFactory.Argoproj().V1alpha1().Rollouts(),
		VirtualServiceInformer:  virtualServiceInformer,
		DestinationRuleInformer: destinationRuleInformer,
	})
	return c
}
