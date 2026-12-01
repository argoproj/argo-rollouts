package record

// What the notification settings of the controller (NewAPIFactorySettings)
// read: the ConfigMap and the Secret of their names, and the AnalysisRuns of a
// Rollout. The informers are made from factories without a client and are
// never started: the test puts the objects into their stores.

import (
	"testing"
	"time"

	notificationapi "github.com/argoproj/notifications-engine/pkg/api"
	"github.com/argoproj/notifications-engine/pkg/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/informers"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	argoinformersfactory "github.com/argoproj/argo-rollouts/pkg/client/informers/externalversions"
)

// TestNotificationSettingsReadTheirConfigMapAndSecret: the API that the
// factory makes with the settings has the triggers of the ConfigMap of the
// settings' name, and the values of the Secret of the settings' name, in the
// namespace of the controller.
func TestNotificationSettingsReadTheirConfigMapAndSecret(t *testing.T) {
	const namespace = "rollouts-system"
	configMap := func(name string) *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Data: map[string]string{
				"context":                "environment: production",
				"trigger.on-foo-reason":  "- send: [foo]\n  when: len(secrets.token) == 6 && context.environment == 'production'\n",
				"template.foo":           "message: Rollout {{.rollout.metadata.name}}",
				"service.webhook.notice": "url: http://notice.invalid\n",
			},
		}
	}
	secret := func(name string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Data:       map[string][]byte{"token": []byte("s3cr3t")},
		}
	}
	tests := []struct {
		name          string
		configMap     *corev1.ConfigMap
		secret        *corev1.Secret
		wantTriggered bool
		wantErr       string
	}{
		{
			name:          "the ConfigMap and the Secret of their names",
			configMap:     configMap("argo-rollouts-notification-configmap"),
			secret:        secret("argo-rollouts-notification-secret"),
			wantTriggered: true,
		},
		{
			name:      "a Secret of another name is not read",
			configMap: configMap("argo-rollouts-notification-configmap"),
			secret:    secret("argo-rollouts-notification-configmap"),
		},
		{
			name:      "a ConfigMap of another name is not read",
			configMap: configMap("argo-rollouts-notification-secret"),
			secret:    secret("argo-rollouts-notification-secret"),
			wantErr:   "trigger 'on-foo-reason' is not configured",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			factory := informers.NewSharedInformerFactory(nil, 0)
			secretInformer := factory.Core().V1().Secrets().Informer()
			configMapInformer := factory.Core().V1().ConfigMaps().Informer()
			require.NoError(t, secretInformer.GetIndexer().Add(tt.secret))
			require.NoError(t, configMapInformer.GetIndexer().Add(tt.configMap))
			ro, err := toObjectMap(&v1alpha1.Rollout{ObjectMeta: metav1.ObjectMeta{Name: "guestbook", Namespace: "shop"}})
			require.NoError(t, err)

			notifications, err := notificationapi.NewFactory(NewAPIFactorySettings(nil), namespace, secretInformer, configMapInformer).GetAPI()
			require.NoError(t, err)
			results, err := notifications.RunTrigger("on-foo-reason", ro)

			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, results, 1)
			assert.Equal(t, tt.wantTriggered, results[0].Triggered)
		})
	}
}

// TestGetVarsAnalysisRunsOfTheRollout: the AnalysisRuns that the template of
// a notification of a Rollout gets as analysisRuns: those of its namespace
// with its current pod hash and its revision, newest first.
func TestGetVarsAnalysisRunsOfTheRollout(t *testing.T) {
	now := time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC)
	run := func(name, namespace, podHash, revision string, age time.Duration) *v1alpha1.AnalysisRun {
		return &v1alpha1.AnalysisRun{ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			Namespace:         namespace,
			CreationTimestamp: metav1.NewTime(now.Add(-age)),
			Labels:            map[string]string{v1alpha1.DefaultRolloutUniqueLabelKey: podHash},
			Annotations:       map[string]string{"rollout.argoproj.io/revision": revision},
		}}
	}
	ro := &v1alpha1.Rollout{
		ObjectMeta: metav1.ObjectMeta{Name: "guestbook", Namespace: "shop", Annotations: map[string]string{"rollout.argoproj.io/revision": "2"}},
		Status:     v1alpha1.RolloutStatus{CurrentPodHash: "abc123"},
	}

	tests := []struct {
		name string
		runs []*v1alpha1.AnalysisRun
		// want are the names of analysisRuns in order; nil when it is nil.
		want []string
	}{
		{
			name: "the runs of the pod hash and the revision of the Rollout, newest first",
			runs: []*v1alpha1.AnalysisRun{run("oldest", "shop", "abc123", "2", 3*time.Hour), run("newest", "shop", "abc123", "2", time.Hour), run("middle", "shop", "abc123", "2", 2*time.Hour)},
			want: []string{"newest", "middle", "oldest"},
		},
		{
			name: "a run of another namespace is left out",
			runs: []*v1alpha1.AnalysisRun{run("here", "shop", "abc123", "2", time.Hour), run("elsewhere", "other", "abc123", "2", time.Hour)},
			want: []string{"here"},
		},
		{
			name: "a run of another pod hash is left out",
			runs: []*v1alpha1.AnalysisRun{run("current", "shop", "abc123", "2", time.Hour), run("stable", "shop", "def456", "2", time.Hour)},
			want: []string{"current"},
		},
		{
			name: "a run of another revision is left out",
			runs: []*v1alpha1.AnalysisRun{run("current", "shop", "abc123", "2", time.Hour), run("earlier", "shop", "abc123", "1", time.Hour)},
			want: []string{"current"},
		},
		{
			name: "no run of the pod hash: nil",
			runs: []*v1alpha1.AnalysisRun{run("stable", "shop", "def456", "2", time.Hour)},
		},
		{
			// What the code does. When there are runs of the pod hash, but none
			// of the revision, analysisRuns is an empty list, and not nil as when
			// there is no run of the pod hash.
			name: "runs of the pod hash, none of the revision: an empty list",
			runs: []*v1alpha1.AnalysisRun{run("earlier", "shop", "abc123", "1", time.Hour)},
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arInformer := argoinformersfactory.NewSharedInformerFactory(nil, 0).Argoproj().V1alpha1().AnalysisRuns()
			for _, ar := range tt.runs {
				require.NoError(t, arInformer.Informer().GetStore().Add(ar))
			}
			getVars, err := NewAPIFactorySettings(arInformer).InitGetVars(nil, &corev1.ConfigMap{}, &corev1.Secret{})
			require.NoError(t, err)
			obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ro)
			require.NoError(t, err)

			vars := getVars(obj, services.Destination{})

			got, ok := vars["analysisRuns"]
			require.True(t, ok, "no analysisRuns")
			if tt.want == nil {
				assert.Nil(t, got)
				return
			}
			list, ok := got.([]any)
			require.True(t, ok, "analysisRuns is a %T", got)
			names := []string{}
			for _, item := range list {
				names = append(names, item.(map[string]any)["metadata"].(map[string]any)["name"].(string))
			}
			assert.Equal(t, tt.want, names)
		})
	}
}
