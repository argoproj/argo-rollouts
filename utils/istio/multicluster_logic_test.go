package istio

// Tests of the kubeconfig the controller takes from a primary-cluster
// Secret, called with plain values. Which Secret it takes (the label, the
// namespace, the first one listed) and the dynamic client it builds from
// it are shown on a cluster, by test/e2e/istio_primary_cluster_test.go.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// primaryKubeconfig is a kubeconfig that loads and is valid, for a cluster at
// server, and the kubeconfig as clientcmd.Load reads it back.
func primaryKubeconfig(t *testing.T, server string) ([]byte, *clientcmdapi.Config) {
	t.Helper()
	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["primary"] = &clientcmdapi.Cluster{Server: server}
	cfg.AuthInfos["reader"] = &clientcmdapi.AuthInfo{Token: "token-of-the-reader"}
	cfg.Contexts["primary"] = &clientcmdapi.Context{Cluster: "primary", AuthInfo: "reader"}
	cfg.CurrentContext = "primary"
	data, err := clientcmd.Write(*cfg)
	require.NoError(t, err)
	loaded, err := clientcmd.Load(data)
	require.NoError(t, err)
	return data, loaded
}

// kubeconfigOfNoContext is a kubeconfig that loads and fails validation: its
// current context is not in it.
func kubeconfigOfNoContext(t *testing.T) []byte {
	t.Helper()
	cfg := clientcmdapi.NewConfig()
	cfg.CurrentContext = "missing"
	data, err := clientcmd.Write(*cfg)
	require.NoError(t, err)
	return data
}

// The errors of clientcmd that buildKubeClientConfig passes on, as clientcmd
// gives them for this input.
func loadError(t *testing.T, data []byte) string {
	t.Helper()
	_, err := clientcmd.Load(data)
	require.Error(t, err)
	return err.Error()
}

func validateError(t *testing.T, data []byte) string {
	t.Helper()
	cfg, err := clientcmd.Load(data)
	require.NoError(t, err)
	err = clientcmd.Validate(*cfg)
	require.Error(t, err)
	return err.Error()
}

// TestKubeconfigOfThePrimaryCluster: buildKubeClientConfig makes a client
// configuration of a kubeconfig that loads and is valid, for its current
// context, and names what is wrong with any other.
func TestKubeconfigOfThePrimaryCluster(t *testing.T) {
	valid, loaded := primaryKubeconfig(t, "https://primary.example.invalid:6443")
	noContext := kubeconfigOfNoContext(t)
	notAKubeconfig := []byte("kubeconfig0-0")

	tests := []struct {
		name     string
		data     []byte
		wantHost string
		wantErr  string
	}{
		{name: "a valid kubeconfig: the configuration of its current context", data: valid, wantHost: "https://primary.example.invalid:6443"},
		{name: "no data", data: nil, wantErr: "kubeconfig is empty"},
		{name: "empty data", data: []byte{}, wantErr: "kubeconfig is empty"},
		{name: "data that is not a kubeconfig", data: notAKubeconfig, wantErr: "kubeconfig cannot be loaded: " + loadError(t, notAKubeconfig)},
		{name: "a kubeconfig whose current context is not in it", data: noContext, wantErr: "kubeconfig is not valid: " + validateError(t, noContext)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildKubeClientConfig(tt.data)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, got)
			raw, err := got.RawConfig()
			require.NoError(t, err)
			assert.Equal(t, *loaded, raw)
			restConfig, err := got.ClientConfig()
			require.NoError(t, err)
			assert.Equal(t, tt.wantHost, restConfig.Host)
			assert.Equal(t, "token-of-the-reader", restConfig.BearerToken)
		})
	}
}

// TestPrimaryClusterOfASecret: getKubeClientConfig gives the key of the
// Secret's data entry as the cluster ID, with the client configuration of
// the kubeconfig under it, or with an error that names the cluster ID. A
// Secret without data gives nothing and no error.
func TestPrimaryClusterOfASecret(t *testing.T) {
	valid, _ := primaryKubeconfig(t, "https://primary.example.invalid:6443")
	noContext := kubeconfigOfNoContext(t)
	notAKubeconfig := []byte("kubeconfig0-0")
	secret := func(data map[string][]byte) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "primary", Namespace: "argo-rollouts", Labels: map[string]string{PrimaryClusterSecretLabel: "true"}},
			Data:       data,
		}
	}

	tests := []struct {
		name          string
		secret        *corev1.Secret
		wantClusterID string
		wantHost      string
		wantErr       string
	}{
		{name: "no data: nothing", secret: secret(nil)},
		{name: "an empty map: nothing", secret: secret(map[string][]byte{})},
		{
			name: "a valid kubeconfig: its key and its configuration", secret: secret(map[string][]byte{"cluster-a": valid}),
			wantClusterID: "cluster-a", wantHost: "https://primary.example.invalid:6443",
		},
		{
			// TestGetPrimaryClusterDynamicClient gave every Secret this kubeconfig.
			name: "data that is not a kubeconfig: its key and the error", secret: secret(map[string][]byte{"primary0": notAKubeconfig}),
			wantClusterID: "primary0", wantErr: "error building primary cluster client primary0: kubeconfig cannot be loaded: " + loadError(t, notAKubeconfig),
		},
		{
			name: "an empty kubeconfig: its key and the error", secret: secret(map[string][]byte{"cluster-a": {}}),
			wantClusterID: "cluster-a", wantErr: "error building primary cluster client cluster-a: kubeconfig is empty",
		},
		{
			name: "a kubeconfig that is not valid: its key and the error", secret: secret(map[string][]byte{"cluster-a": noContext}),
			wantClusterID: "cluster-a", wantErr: "error building primary cluster client cluster-a: kubeconfig is not valid: " + validateError(t, noContext),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clusterID, got, err := getKubeClientConfig(tt.secret)
			assert.Equal(t, tt.wantClusterID, clusterID)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			if tt.wantHost == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			restConfig, err := got.ClientConfig()
			require.NoError(t, err)
			assert.Equal(t, tt.wantHost, restConfig.Host)
		})
	}

	// What the code does. With more than one data entry, the cluster ID and the kubeconfig are
	// those of the first entry that a range over the map gives, and Go gives the entries of a map
	// in an order that is not fixed: from one call to the next, the controller takes one primary
	// cluster or the other, or a kubeconfig that works or one that does not. Each call is
	// consistent in itself (the key and the kubeconfig under it), and over enough calls both
	// entries come first; the loop stops as soon as both have.
	t.Run("two data entries: either, from one call to the next", func(t *testing.T) {
		two := secret(map[string][]byte{"cluster-a": valid, "cluster-b": notAKubeconfig})
		seen := map[string]int{}
		for i := 0; i < 10000 && (seen["cluster-a"] == 0 || seen["cluster-b"] == 0); i++ {
			clusterID, got, err := getKubeClientConfig(two)
			seen[clusterID]++
			switch clusterID {
			case "cluster-a":
				require.NoError(t, err)
				require.NotNil(t, got)
				restConfig, err := got.ClientConfig()
				require.NoError(t, err)
				require.Equal(t, "https://primary.example.invalid:6443", restConfig.Host)
			case "cluster-b":
				require.EqualError(t, err, "error building primary cluster client cluster-b: kubeconfig cannot be loaded: "+loadError(t, notAKubeconfig))
				require.Nil(t, got)
			default:
				require.Failf(t, "a cluster ID that is not a key of the Secret", "%q", clusterID)
			}
		}
		assert.NotZero(t, seen["cluster-a"], "the first entry never came first: %v", seen)
		assert.NotZero(t, seen["cluster-b"], "the second entry never came first: %v", seen)
	})
}
