//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/argoproj/argo-rollouts/test/fixtures"
	istioutil "github.com/argoproj/argo-rollouts/utils/istio"
)

// These are component tests of how the controller finds the primary cluster
// of a multi-cluster Istio: istioutil.GetPrimaryClusterDynamicClient is
// called here as the controller calls it when it starts
// (controller/options.go), with the client of the test, against real
// Secrets. It lists the Secrets labelled istio.argoproj.io/primary-cluster=true
// of the controller's namespace, or of all namespaces, takes the first, and
// builds a client for the cluster of the kubeconfig in its first data entry.
// No Istio is needed: only Secrets are read.
//
// What the kubeconfig of such a Secret gives, and what is wrong with one,
// is tested with values in utils/istio (multicluster_logic_test.go). What
// these tests stand for among the unit tests of that package is in
// test/migration-ledger.yaml.

const (
	istioPrimaryServer = "https://primary.example.invalid:6443"
	istioOtherServer   = "https://other.example.invalid:6443"
)

// istioPrimaryKubeconfig is a kubeconfig for a cluster at server that loads and
// is valid. Nothing answers at that server: a client is built from it without
// a connection.
func istioPrimaryKubeconfig(t *testing.T, server string) []byte {
	t.Helper()
	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["primary"] = &clientcmdapi.Cluster{Server: server}
	cfg.AuthInfos["reader"] = &clientcmdapi.AuthInfo{Token: "token-of-the-reader"}
	cfg.Contexts["primary"] = &clientcmdapi.Context{Cluster: "primary", AuthInfo: "reader"}
	cfg.CurrentContext = "primary"
	data, err := clientcmd.Write(*cfg)
	require.NoError(t, err)
	return data
}

// istioPrimarySecret creates a Secret with the data in the namespace, with the
// primary-cluster label set to label, or without it for "". It deletes the
// Secret when the test ends, also with E2E_DEBUG=true, so that no other test
// that lists all namespaces finds it in a namespace that is kept or being
// deleted.
func istioPrimarySecret(s *fixtures.Test, namespace, name, label string, data map[string][]byte) {
	s.T().Helper()
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}, Data: data}
	if label != "" {
		secret.Labels = map[string]string{istioutil.PrimaryClusterSecretLabel: label}
	}
	_, err := s.KubeClient().CoreV1().Secrets(namespace).Create(s.Context, secret, metav1.CreateOptions{})
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		// The context of the test is cancelled by now.
		ctx, cancel := context.WithTimeout(context.Background(), fixtures.E2EWaitTimeout)
		defer cancel()
		err := s.KubeClient().CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			s.T().Errorf("could not delete Secret %s/%s: %v", namespace, name, err)
		}
	})
}

// istioPrimaryClusterIs checks what the controller takes for the primary
// cluster when it works in namespace ("" for all): the cluster ID, and a
// client for the cluster at server, or no client for "". The client is for
// that cluster when a call through it goes there; nothing answers there, so
// the call fails with an error that has the URL it was sent to.
func istioPrimaryClusterIs(s *fixtures.Test, namespace, wantClusterID, wantServer string) {
	t := s.T()
	t.Helper()
	clusterID, client := istioutil.GetPrimaryClusterDynamicClient(s.KubeClient(), namespace)
	assert.Equal(t, wantClusterID, clusterID)
	if wantServer == "" {
		assert.Nil(t, client, "a client for a primary cluster")
		return
	}
	if !assert.NotNil(t, client, "no client for the primary cluster") {
		return
	}
	// The call cannot succeed; the timeout is only there so that it does not wait for an answer that
	// never comes. The error names the URL whether it ends with a refusal or with the timeout.
	ctx, cancel := context.WithTimeout(s.Context, 30*time.Second)
	defer cancel()
	_, err := client.Resource(istioutil.GetIstioVirtualServiceGVR()).Namespace("default").List(ctx, metav1.ListOptions{})
	if assert.Error(t, err, "a call to a cluster that is not there") {
		assert.Contains(t, err.Error(), wantServer+"/apis/networking.istio.io/", "the client is not for the primary cluster")
	}
}

// The primary-cluster Secret of the controller's namespace: the one labelled
// "true" in that namespace, the first of them the API server lists, and the
// first data entry of it.
func TestIstioPrimaryClusterSecretOfTheNamespace(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	primary, other := istioPrimaryKubeconfig(t, istioPrimaryServer), istioPrimaryKubeconfig(t, istioOtherServer)

	// No Secret: no cluster ID and no client, and the controller uses its own cluster.
	istioPrimaryClusterIs(s, s.Namespace(), "", "")

	// A primary-cluster Secret of another namespace, a Secret with a kubeconfig and no label, and
	// one labelled with another value than "true" are not the namespace's primary-cluster Secret.
	istioPrimarySecret(s, s.SecondNamespace(), "elsewhere", "true", map[string][]byte{"cluster-elsewhere": primary})
	istioPrimarySecret(s, s.Namespace(), "unlabelled", "", map[string][]byte{"cluster-unlabelled": primary})
	istioPrimarySecret(s, s.Namespace(), "not-primary", "false", map[string][]byte{"cluster-not-primary": primary})
	istioPrimaryClusterIs(s, s.Namespace(), "", "")

	// The primary-cluster Secret of the namespace: the key of its data entry, and a client for the
	// cluster of the kubeconfig under it.
	istioPrimarySecret(s, s.Namespace(), "primary", "true", map[string][]byte{"cluster-a": primary})
	istioPrimaryClusterIs(s, s.Namespace(), "cluster-a", istioPrimaryServer)

	// What the code does. A kubeconfig that cannot be used is not an error: the cluster ID, no
	// client, and the controller uses its own cluster. The rows of TestGetPrimaryClusterDynamicClient
	// that had a cluster ID all went this way.
	secret, err := s.KubeClient().CoreV1().Secrets(s.Namespace()).Get(s.Context, "primary", metav1.GetOptions{})
	require.NoError(t, err)
	secret.Data = map[string][]byte{"cluster-a": []byte("kubeconfig0-0")}
	_, err = s.KubeClient().CoreV1().Secrets(s.Namespace()).Update(s.Context, secret, metav1.UpdateOptions{})
	require.NoError(t, err)
	istioPrimaryClusterIs(s, s.Namespace(), "cluster-a", "")

	// Two primary-cluster Secrets: the first the API server lists, which is the first by name. A
	// Secret after "primary" changes nothing; one before it is taken.
	istioPrimarySecret(s, s.Namespace(), "secondary", "true", map[string][]byte{"cluster-z": other})
	istioPrimaryClusterIs(s, s.Namespace(), "cluster-a", "")
	istioPrimarySecret(s, s.Namespace(), "first", "true", map[string][]byte{"cluster-0": other})
	istioPrimaryClusterIs(s, s.Namespace(), "cluster-0", istioOtherServer)
}

// The primary-cluster Secret of a controller of all namespaces: the first
// one labelled "true" that the API server lists of all of them.
func TestIstioPrimaryClusterSecretOfAllNamespaces(t *testing.T) {
	s := fixtures.New(t, fixtures.Serial("it lists the primary-cluster Secrets of all namespaces, where it would find one of a test that runs at the same time"))
	defer s.ReportPanic()

	// Only TestIstioPrimaryClusterSecretOfTheNamespace makes such Secrets besides this test, and it
	// cannot run at the same time: it is parallel, and a parallel test starts after the serial ones
	// are done. It deletes them when it ends; those of an earlier run can still be in a namespace
	// that is being deleted. A Secret that stays is not this test's to remove: the test fails.
	left := func() ([]string, error) {
		list, err := s.KubeClient().CoreV1().Secrets(metav1.NamespaceAll).List(s.Context, metav1.ListOptions{LabelSelector: istioutil.PrimaryClusterSecretLabel + "=true"})
		if err != nil {
			return nil, err
		}
		var names []string
		for _, secret := range list.Items {
			names = append(names, secret.Namespace+"/"+secret.Name)
		}
		return names, nil
	}
	if !assert.Eventually(t, func() bool {
		names, err := left()
		return err == nil && len(names) == 0
	}, fixtures.E2EWaitTimeout, time.Second) {
		names, err := left()
		t.Fatalf("primary-cluster Secrets that this test would find are left in the cluster: %s (%v)", strings.Join(names, ", "), err)
	}
	primary, other := istioPrimaryKubeconfig(t, istioPrimaryServer), istioPrimaryKubeconfig(t, istioOtherServer)

	// No Secret in any namespace.
	istioPrimaryClusterIs(s, metav1.NamespaceAll, "", "")

	// One, in the namespace of the test.
	istioPrimarySecret(s, s.Namespace(), "primary", "true", map[string][]byte{"primary0": primary})
	istioPrimaryClusterIs(s, metav1.NamespaceAll, "primary0", istioPrimaryServer)

	// One in each of two namespaces: the first the API server lists. It lists them in the order of
	// their keys, namespace and name: the second namespace's name is the first's with "-2" after it,
	// and "-" comes before "/", so its Secret is first.
	second := s.SecondNamespace()
	istioPrimarySecret(s, second, "primary", "true", map[string][]byte{"primary1": other})
	wantClusterID, wantServer := "primary0", istioPrimaryServer
	if second+"/primary" < s.Namespace()+"/primary" {
		wantClusterID, wantServer = "primary1", istioOtherServer
	}
	istioPrimaryClusterIs(s, metav1.NamespaceAll, wantClusterID, wantServer)
}
