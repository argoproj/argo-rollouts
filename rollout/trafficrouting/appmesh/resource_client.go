package appmesh

import (
	"context"
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	appmeshutil "github.com/argoproj/argo-rollouts/utils/appmesh"
)

type ResourceClient struct {
	client dynamic.Interface
}

func NewResourceClient(client dynamic.Interface) *ResourceClient {
	return &ResourceClient{
		client: client,
	}
}

func (rc *ResourceClient) GetVirtualServiceCR(ctx context.Context, namespace string, name string) (*unstructured.Unstructured, error) {
	return rc.client.Resource(appmeshutil.GetAppMeshVirtualServiceGVR()).
		Namespace(namespace).
		Get(ctx, name, metav1.GetOptions{})
}

func (rc *ResourceClient) GetVirtualRouterCR(ctx context.Context, namespace string, name string) (*unstructured.Unstructured, error) {
	return rc.client.Resource(appmeshutil.GetAppMeshVirtualRouterGVR()).
		Namespace(namespace).
		Get(ctx, name, metav1.GetOptions{})
}

func (rc *ResourceClient) GetVirtualNodeCR(ctx context.Context, namespace string, name string) (*unstructured.Unstructured, error) {
	return rc.client.Resource(appmeshutil.GetAppMeshVirtualNodeGVR()).
		Namespace(namespace).
		Get(ctx, name, metav1.GetOptions{})
}

func (rc *ResourceClient) UpdateVirtualRouterCR(ctx context.Context, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	client := rc.client.Resource(appmeshutil.GetAppMeshVirtualRouterGVR()).Namespace(obj.GetNamespace())
	return client.Update(ctx, obj, metav1.UpdateOptions{})
}

func (rc *ResourceClient) UpdateVirtualNodeCR(ctx context.Context, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	client := rc.client.Resource(appmeshutil.GetAppMeshVirtualNodeGVR()).Namespace(obj.GetNamespace())
	return client.Update(ctx, obj, metav1.UpdateOptions{})
}

func (rc *ResourceClient) GetVirtualRouterCRForVirtualService(ctx context.Context, uVsvc *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	namespace, name, err := virtualRouterOf(uVsvc)
	if err != nil {
		return nil, err
	}
	return rc.GetVirtualRouterCR(ctx, namespace, name)
}

// virtualRouterOf is the namespace and the name of the virtual router that a
// virtual service names as its provider. The namespace is the one of the
// virtual service when the reference has none.
func virtualRouterOf(uVsvc *unstructured.Unstructured) (string, string, error) {
	virtualRouterRefMap, found, err := unstructured.NestedMap(uVsvc.Object, "spec", "provider", "virtualRouter", "virtualRouterRef")
	if !found {
		return "", "", errors.New(ErrVirtualServiceNotUsingVirtualRouter)
	}
	if err != nil {
		return "", "", err
	}
	namespace := defaultIfEmpty(virtualRouterRefMap["namespace"], uVsvc.GetNamespace())
	name := virtualRouterRefMap["name"].(string)
	return namespace, name, nil
}

func defaultIfEmpty(strI any, defaultStr string) string {
	if strI == nil {
		return defaultStr
	} else {
		str, _ := strI.(string)
		if str == "" {
			return defaultStr
		}
		return str
	}
}
