//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/golang/protobuf/ptypes/empty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	rolloutapi "github.com/argoproj/argo-rollouts/pkg/apiclient/rollout"
	rov1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/server"
	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// These are component tests of the API server of the dashboard
// (`kubectl argo rollouts dashboard`): its server is built here with the
// clients of the test, and its methods are called as its gRPC service calls
// them, against Rollouts in the test's namespace that no controller
// reconciles. Neither HTTP nor gRPC is in between.
//
// What the dashboard does to a Rollout is done by the functions of the kubectl
// plugin (promote, abort, retry, restart, set image, undo), which
// plugin_commands_test.go tests as commands. These tests are about what the
// dashboard adds: which Rollout it is asked for, and the Rollout it answers
// with, which is to be the one the API server stored.

// newDashboard is the API server of the dashboard with the clients, for the
// namespace of the test.
func newDashboard(s *fixtures.Test, clients fixtures.PluginClients) *server.ArgoRolloutsServer {
	return server.NewServer(server.ServerOptions{
		KubeClientset:     clients.Kube,
		RolloutsClientset: clients.Rollouts,
		DynamicClientset:  clients.Dynamic,
		Namespace:         s.Namespace(),
	})
}

// dashboardExpectAnswer asserts that the Rollout the dashboard answered with
// is the one the API server has now: nothing else writes the Rollouts of these
// tests, so it is the one the dashboard's own write left.
func dashboardExpectAnswer(s *fixtures.Test, answer *rov1.Rollout) {
	s.T().Helper()
	if assert.NotNil(s.T(), answer, "no Rollout in the answer") {
		assert.Equal(s.T(), pluginGetRollout(s, answer.Name), answer, "the answer is not the Rollout as stored")
	}
}

// `set image` and `undo` on the dashboard: the write goes to the Rollout that
// is named, and the dashboard answers with the Rollout as the API server
// stored it after the write. The dashboard joins the image and the tag it is
// given with a colon.
func TestDashboardSetImageAndUndoAnswerWithTheRolloutAsStored(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("inline", ""))
	owner := pluginGetRollout(s, "inline")
	// The Rollout has the image of its second revision; its first had another.
	s.ApplyManifests(pluginRevision(owner, 1, "inline", "nginx:1.18-alpine") + pluginRevision(owner, 2, "inline", "nginx:1.19-alpine"))
	clients, writes := s.RecordingClients()
	// The dashboard's own namespace is another one than the namespace the requests name: the
	// Rollout of a request is the one in the namespace of the request.
	dashboard := server.NewServer(server.ServerOptions{
		KubeClientset:     clients.Kube,
		RolloutsClientset: clients.Rollouts,
		DynamicClientset:  clients.Dynamic,
		Namespace:         s.SecondNamespace(),
	})
	inline := pluginGetRollout(s, "inline")
	require.Equal(t, "labels map[app:inline], containers main=nginx:1.19-alpine", pluginTemplate(inline.Spec.Template))
	// Once the dashboard waited for an informer that nobody started, and its answer never came
	// (#4956). With a deadline, a wait like that is an error and not a test that hangs.
	ctx, cancel := context.WithTimeout(s.Context, fixtures.E2EWaitTimeout)
	defer cancel()

	answer, err := dashboard.SetRolloutImage(ctx, &rolloutapi.SetImageRequest{Namespace: s.Namespace(), Rollout: "inline", Container: "main", Image: "nginx", Tag: "1.20-alpine"})
	require.NoError(t, err)
	assert.Equal(t, []string{"update rollouts/inline"}, writes.Take())
	assert.Equal(t, "labels map[app:inline], containers main=nginx:1.20-alpine", pluginTemplate(answer.Spec.Template))
	dashboardExpectAnswer(s, answer)
	inline = pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {
		ro.Spec.Template.Spec.Containers[0].Image = "nginx:1.20-alpine"
		ro.Generation++
	})

	// The template of the revision is the one of its ReplicaSet, with what the API server fills in
	// for a pod and without the pod hash label.
	answer, err = dashboard.UndoRollout(ctx, &rolloutapi.UndoRolloutRequest{Namespace: s.Namespace(), Rollout: "inline", Revision: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/inline"}, writes.Take())
	assert.Equal(t, "labels map[app:inline], containers main=nginx:1.18-alpine", pluginTemplate(answer.Spec.Template))
	dashboardExpectAnswer(s, answer)
	inline = pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {
		ro.Spec.Template = answer.Spec.Template
		ro.Generation++
	})

	// What the code does. An undo to the revision whose template the Rollout has is skipped: nothing
	// is sent. The plugin says so ("skipped rollback"); the dashboard drops that message and answers
	// as it does for an undo that was done, with the Rollout and no error.
	answer, err = dashboard.UndoRollout(ctx, &rolloutapi.UndoRolloutRequest{Namespace: s.Namespace(), Rollout: "inline", Revision: 1})
	require.NoError(t, err)
	assert.Empty(t, writes.Take(), "an undo to the revision the Rollout is at sent something")
	dashboardExpectAnswer(s, answer)
	inline = pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {})
	assert.Equal(t, inline.ResourceVersion, answer.ResourceVersion)
}

// What the dashboard answers for a Rollout, a container or a revision that is
// not there: the error, no Rollout, and nothing written.
func TestDashboardSetImageAndUndoReportWhatIsNotThere(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("inline", "") + pluginRollout("no-revisions", ""))
	owner := pluginGetRollout(s, "inline")
	s.ApplyManifests(pluginRevision(owner, 1, "inline", "nginx:1.18-alpine") + pluginRevision(owner, 2, "inline", "nginx:1.19-alpine"))
	clients, writes := s.RecordingClients()
	dashboard := newDashboard(s, clients)
	inline := pluginGetRollout(s, "inline")

	answer, err := dashboard.SetRolloutImage(s.Context, &rolloutapi.SetImageRequest{Namespace: s.Namespace(), Rollout: "missing", Container: "main", Image: "nginx", Tag: "1.20-alpine"})
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Nil(t, answer)

	answer, err = dashboard.SetRolloutImage(s.Context, &rolloutapi.SetImageRequest{Namespace: s.Namespace(), Rollout: "inline", Container: "sidecar", Image: "nginx", Tag: "1.20-alpine"})
	assert.EqualError(t, err, `unable to find container named "sidecar"`)
	assert.Nil(t, answer)

	answer, err = dashboard.UndoRollout(s.Context, &rolloutapi.UndoRolloutRequest{Namespace: s.Namespace(), Rollout: "missing", Revision: 1})
	require.Error(t, err)
	assert.True(t, k8serrors.IsNotFound(err), "not a NotFound error: %v", err)
	assert.Nil(t, answer)

	answer, err = dashboard.UndoRollout(s.Context, &rolloutapi.UndoRolloutRequest{Namespace: s.Namespace(), Rollout: "inline", Revision: 7})
	assert.EqualError(t, err, "unable to find specified revision 7 in history")
	assert.Nil(t, answer)

	answer, err = dashboard.UndoRollout(s.Context, &rolloutapi.UndoRolloutRequest{Namespace: s.Namespace(), Rollout: "no-revisions"})
	assert.EqualError(t, err, `no revision found for rollout "no-revisions"`)
	assert.Nil(t, answer)

	assert.Empty(t, writes.Take())
	pluginExpectRollout(s, inline, func(ro *rov1.Rollout) {})
}

// promote, abort, retry and restart on the dashboard: each patches the Rollout
// that is named, the API server stores what the patch says, and the dashboard
// answers with the Rollout as stored. For a Rollout that is not there, the
// error, and the patches that were tried.
func TestDashboardActionsPatchTheRolloutTheyName(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("paused", "paused: true") + pluginRollout("updating", "") + pluginRollout("guestbook", ""))
	clients, writes := s.RecordingClients()
	dashboard := newDashboard(s, clients)

	// A promotion of a Rollout that is paused by hand and by the controller.
	paused := pluginSetRolloutStatus(s, "paused", func(status *rov1.RolloutStatus) {
		status.PauseConditions = []rov1.PauseCondition{{Reason: rov1.PauseReasonCanaryPauseStep, StartTime: metav1.NewTime(time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC))}}
		status.ControllerPause = true
	})
	answer, err := dashboard.PromoteRollout(s.Context, &rolloutapi.PromoteRolloutRequest{Namespace: s.Namespace(), Name: "paused"})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/paused/status", "patch rollouts/paused"}, writes.Take())
	dashboardExpectAnswer(s, answer)
	pluginExpectRollout(s, paused, func(ro *rov1.Rollout) {
		ro.Spec.Paused = false
		ro.Generation++
		ro.Status.PauseConditions = nil
	})

	// A full promotion: the dashboard passes `full` on.
	updating := pluginSetRolloutStatus(s, "updating", func(status *rov1.RolloutStatus) {
		status.CurrentPodHash = "abc123"
		status.StableRS = "def456"
	})
	answer, err = dashboard.PromoteRollout(s.Context, &rolloutapi.PromoteRolloutRequest{Namespace: s.Namespace(), Name: "updating", Full: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/updating/status"}, writes.Take())
	dashboardExpectAnswer(s, answer)
	pluginExpectRollout(s, updating, func(ro *rov1.Rollout) { ro.Status.PromoteFull = true })

	guestbook := pluginGetRollout(s, "guestbook")
	answer, err = dashboard.AbortRollout(s.Context, &rolloutapi.AbortRolloutRequest{Namespace: s.Namespace(), Name: "guestbook"})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/guestbook/status"}, writes.Take())
	dashboardExpectAnswer(s, answer)
	guestbook = pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) { ro.Status.Abort = true })

	answer, err = dashboard.RetryRollout(s.Context, &rolloutapi.RetryRolloutRequest{Namespace: s.Namespace(), Name: "guestbook"})
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/guestbook/status"}, writes.Take())
	dashboardExpectAnswer(s, answer)
	guestbook = pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) { ro.Status.Abort = false })

	// A restart is due when the dashboard is asked, in UTC and to the second, as the API server
	// keeps it.
	before := time.Now().UTC().Truncate(time.Second)
	answer, err = dashboard.RestartRollout(s.Context, &rolloutapi.RestartRolloutRequest{Namespace: s.Namespace(), Name: "guestbook"})
	after := time.Now().UTC()
	require.NoError(t, err)
	assert.Equal(t, []string{"patch rollouts/guestbook"}, writes.Take())
	dashboardExpectAnswer(s, answer)
	stored, err := s.DynamicClient().Resource(rov1.RolloutGVR).Namespace(s.Namespace()).Get(s.Context, "guestbook", metav1.GetOptions{})
	require.NoError(t, err)
	text, _, err := unstructured.NestedString(stored.Object, "spec", "restartAt")
	require.NoError(t, err)
	restartAt, err := time.Parse(time.RFC3339, text)
	require.NoError(t, err, "restartAt %q", text)
	assert.Equal(t, restartAt.UTC().Format(time.RFC3339), text, "restartAt is not in UTC to the second")
	assert.False(t, restartAt.Before(before) || restartAt.After(after), "restartAt %s is not between %s and %s", text, before, after)
	restarted := pluginGetRollout(s, "guestbook")
	pluginExpectRollout(s, guestbook, func(ro *rov1.Rollout) { ro.Spec.RestartAt = restarted.Spec.RestartAt; ro.Generation++ })

	// A Rollout that is not there. Abort and retry try the patch of the status and then, for an
	// installation whose Rollouts have no status subresource, the patch of the object.
	_, err = dashboard.PromoteRollout(s.Context, &rolloutapi.PromoteRolloutRequest{Namespace: s.Namespace(), Name: "missing"})
	assert.True(t, k8serrors.IsNotFound(err), "promote: not a NotFound error: %v", err)
	assert.Empty(t, writes.Take(), "promote")
	_, err = dashboard.AbortRollout(s.Context, &rolloutapi.AbortRolloutRequest{Namespace: s.Namespace(), Name: "missing"})
	assert.True(t, k8serrors.IsNotFound(err), "abort: not a NotFound error: %v", err)
	assert.Equal(t, []string{"patch rollouts/missing/status -> 404", "patch rollouts/missing -> 404"}, writes.Take(), "abort")
	_, err = dashboard.RetryRollout(s.Context, &rolloutapi.RetryRolloutRequest{Namespace: s.Namespace(), Name: "missing"})
	assert.True(t, k8serrors.IsNotFound(err), "retry: not a NotFound error: %v", err)
	assert.Equal(t, []string{"patch rollouts/missing/status -> 404", "patch rollouts/missing -> 404"}, writes.Take(), "retry")
	_, err = dashboard.RestartRollout(s.Context, &rolloutapi.RestartRolloutRequest{Namespace: s.Namespace(), Name: "missing"})
	assert.True(t, k8serrors.IsNotFound(err), "restart: not a NotFound error: %v", err)
	assert.Equal(t, []string{"patch rollouts/missing -> 404"}, writes.Take(), "restart")
}

// The list of the dashboard: the Rollouts of the namespace it is asked for,
// each with the ReplicaSets it controls, newest revision first, and nothing of
// another namespace.
func TestDashboardListsTheRolloutsOfANamespace(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	elsewhere := s.SecondNamespace()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("first", "") + pluginRollout("second", "") + pluginInNamespace(pluginRollout("elsewhere", ""), "elsewhere", elsewhere))
	first := pluginGetRollout(s, "first")
	second := pluginGetRollout(s, "second")
	s.ApplyManifests(pluginRevision(first, 1, "first", "nginx:1.18-alpine") + pluginRevision(first, 2, "first", "nginx:1.19-alpine") + pluginRevision(second, 1, "second", "nginx:1.19-alpine"))
	clients, writes := s.RecordingClients()
	dashboard := newDashboard(s, clients)

	list, err := dashboard.ListRolloutInfos(s.Context, &rolloutapi.RolloutInfoListQuery{Namespace: s.Namespace()})
	require.NoError(t, err)
	type replicaSet struct {
		Name     string
		Revision int64
		Images   []string
	}
	type rolloutInfo struct {
		Namespace, Name string
		UID             string
		ResourceVersion string
		Strategy        string
		ReplicaSets     []replicaSet
	}
	var got []rolloutInfo
	for _, ri := range list.Rollouts {
		info := rolloutInfo{Namespace: ri.ObjectMeta.Namespace, Name: ri.ObjectMeta.Name, UID: string(ri.ObjectMeta.UID), ResourceVersion: ri.ObjectMeta.ResourceVersion, Strategy: ri.Strategy}
		for _, rs := range ri.ReplicaSets {
			info.ReplicaSets = append(info.ReplicaSets, replicaSet{Name: rs.ObjectMeta.Name, Revision: rs.Revision, Images: rs.Images})
		}
		got = append(got, info)
	}
	assert.Equal(t, []rolloutInfo{
		{Namespace: s.Namespace(), Name: "first", UID: string(first.UID), ResourceVersion: first.ResourceVersion, Strategy: "Canary", ReplicaSets: []replicaSet{
			{Name: "first-2", Revision: 2, Images: []string{"nginx:1.19-alpine"}},
			{Name: "first-1", Revision: 1, Images: []string{"nginx:1.18-alpine"}},
		}},
		{Namespace: s.Namespace(), Name: "second", UID: string(second.UID), ResourceVersion: second.ResourceVersion, Strategy: "Canary", ReplicaSets: []replicaSet{
			{Name: "second-1", Revision: 1, Images: []string{"nginx:1.19-alpine"}},
		}},
	}, got)
	assert.Empty(t, writes.Take())
}

// The namespaces the dashboard offers: its own, and those that have Rollouts,
// each once. A user who may not list the Rollouts of the cluster is offered
// none.
func TestDashboardOffersTheNamespacesThatHaveRollouts(t *testing.T) {
	s := fixtures.New(t)
	defer s.ReportPanic()
	elsewhere := s.SecondNamespace()
	s.ApplyManifestsOfAnotherInstance(pluginRollout("first", "") + pluginRollout("second", "") + pluginInNamespace(pluginRollout("elsewhere", ""), "elsewhere", elsewhere))
	clients, _ := s.RecordingClients()

	namespaces, err := newDashboard(s, clients).GetNamespace(s.Context, &empty.Empty{})
	require.NoError(t, err)
	assert.Equal(t, s.Namespace(), namespaces.Namespace)
	// Other tests have Rollouts in their namespaces at the same time.
	count := map[string]int{}
	for _, ns := range namespaces.AvailableNamespaces {
		count[ns]++
	}
	assert.Equal(t, 1, count[s.Namespace()], "the namespace of the test, in %v", namespaces.AvailableNamespaces)
	assert.Equal(t, 1, count[elsewhere], "the second namespace, in %v", namespaces.AvailableNamespaces)

	// What the code does. A user who may read the Rollouts of their namespace, and not those of the
	// cluster, is offered no namespace, and no error says why: the dashboard drops the refusal of
	// the API server. The list of the namespace itself works for that user.
	const user = "dashboard-namespace-reader"
	s.AllowUser(user,
		rbacv1.PolicyRule{APIGroups: []string{rov1.SchemeGroupVersion.Group}, Resources: []string{"rollouts"}, Verbs: []string{"get", "list"}},
		rbacv1.PolicyRule{APIGroups: []string{"apps"}, Resources: []string{"replicasets"}, Verbs: []string{"list"}},
		rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"list"}},
	)
	userClients, _ := s.RecordingClientsAs(user)
	userDashboard := newDashboard(s, userClients)
	// The API server takes a moment to act on a new binding.
	var list *rolloutapi.RolloutInfoList
	s.Given().When().WaitFor("the user may list the Rollouts of the namespace", func(*fixtures.When) bool {
		list, err = userDashboard.ListRolloutInfos(s.Context, &rolloutapi.RolloutInfoListQuery{Namespace: s.Namespace()})
		return err == nil
	})
	var names []string
	for _, ri := range list.Rollouts {
		names = append(names, ri.ObjectMeta.Name)
	}
	assert.Equal(t, []string{"first", "second"}, names)
	_, err = userClients.Rollouts.ArgoprojV1alpha1().Rollouts(metav1.NamespaceAll).List(s.Context, metav1.ListOptions{})
	require.True(t, k8serrors.IsForbidden(err), "the user may list the Rollouts of the cluster: %v", err)

	namespaces, err = userDashboard.GetNamespace(s.Context, &empty.Empty{})
	require.NoError(t, err)
	assert.Equal(t, &rolloutapi.NamespaceInfo{Namespace: s.Namespace()}, namespaces)
}
