package fixtures

import (
	"fmt"
	"runtime/debug"
	"sync"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	k8srecord "k8s.io/client-go/tools/record"

	clientset "github.com/argoproj/argo-rollouts/pkg/client/clientset/versioned"
	"github.com/argoproj/argo-rollouts/utils/record"
)

// A component test builds one part of the product itself, a traffic router or
// a command of the kubectl plugin, gives it the clients of the test, and calls
// it against objects in the test's namespace. No controller is asked for
// anything: the objects of such a test are ones the controller of the e2e
// tests leaves alone. What the part reads and writes is in a real API server;
// what it is told to do, and the Rollout it is told it for, are values of the
// test.
//
// The calls such a part makes are the test's own, not the controller's: they
// are not among ControllerWrites and a Fault does not reach them.

// KubeClient is the client for the built-in kinds that the test itself uses.
func (c *Common) KubeClient() kubernetes.Interface {
	return c.kubeClient
}

// DynamicClient is the client for any kind that the test itself uses.
func (c *Common) DynamicClient() dynamic.Interface {
	return c.dynamicClient
}

// RolloutsClient is the client for the kinds of Argo Rollouts that the test
// itself uses.
func (c *Common) RolloutsClient() clientset.Interface {
	return c.rolloutClient
}

// DynamicClientAs is a dynamic client whose calls are made as another user,
// by impersonation. A user that no RBAC rule names may do nothing, so every
// call of such a client is refused by the API server with 403 Forbidden;
// AllowUser gives a user some rights in the test's namespace. It is how a
// component test has a read or a write of the component refused for real.
//
// The user the tests run as has to be allowed to impersonate, as a cluster
// administrator is.
func (c *Common) DynamicClientAs(user string) dynamic.Interface {
	c.t.Helper()
	sh, err := getShared()
	c.CheckError(err)
	config := rest.CopyConfig(sh.restConfig)
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	client, err := dynamic.NewForConfig(config)
	c.CheckError(err)
	return client
}

// AllowUser lets a user do what the rules say in the test's namespace, and
// nothing else: it creates a Role with the rules and binds the user to it.
// The API server takes a moment to act on a new binding.
func (c *Common) AllowUser(user string, rules ...rbacv1.PolicyRule) {
	c.t.Helper()
	meta := metav1.ObjectMeta{Name: "component-test-" + user, Namespace: c.namespace}
	_, err := c.kubeClient.RbacV1().Roles(c.namespace).Create(c.Context, &rbacv1.Role{ObjectMeta: meta, Rules: rules}, metav1.CreateOptions{})
	c.CheckError(err)
	_, err = c.kubeClient.RbacV1().RoleBindings(c.namespace).Create(c.Context, &rbacv1.RoleBinding{
		ObjectMeta: meta,
		Subjects:   []rbacv1.Subject{{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: user}},
		RoleRef:    rbacv1.RoleRef{Kind: "Role", APIGroup: rbacv1.GroupName, Name: meta.Name},
	}, metav1.CreateOptions{})
	c.CheckError(err)
}

// RecordingDynamicClient is a dynamic client for the component of a component
// test, with a list of the writes that are sent through it to objects in the
// test's namespace. It is how such a test says which writes the component
// made, and that it made none: the resourceVersion of an object does not tell,
// because the API server stores nothing for an update that changes nothing.
func (c *Common) RecordingDynamicClient() (dynamic.Interface, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	client, err := dynamic.NewForConfig(config)
	c.CheckError(err)
	return client, writes
}

// RecordingKubeClient is RecordingDynamicClient for a component that takes a
// client for the built-in kinds.
func (c *Common) RecordingKubeClient() (kubernetes.Interface, *RecordedWrites) {
	c.t.Helper()
	config, writes := c.recordingConfig()
	client, err := kubernetes.NewForConfig(config)
	c.CheckError(err)
	return client, writes
}

// recordingConfig is the configuration of a client of the test whose writes
// to objects in the test's namespace are kept, and the list they are kept in.
func (c *Common) recordingConfig() (*rest.Config, *RecordedWrites) {
	c.t.Helper()
	sh, err := getShared()
	c.CheckError(err)
	config := rest.CopyConfig(sh.restConfig)
	calls := newAPICalls(config.Host)
	calls.watch(c.namespace)
	config.Wrap(calls.wrap)
	return config, &RecordedWrites{calls: calls, namespace: c.namespace}
}

// RecordedWrites is the list of the writes that went through a client of
// RecordingDynamicClient or RecordingKubeClient.
type RecordedWrites struct {
	calls     *apiCalls
	namespace string
	taken     int
}

// Take returns the writes sent since the last call of Take, oldest first, and
// forgets them. Each is "verb resource/name", with "/subresource" where there
// is one, and with " -> status" where the API server did not answer with
// success: "update virtualservices/vsvc", "update destinationrules/rule -> 403".
func (w *RecordedWrites) Take() []string {
	all := w.calls.writesIn(w.namespace)
	out := []string{}
	for _, call := range all[w.taken:] {
		text := call.Verb + " " + call.Resource
		if call.Name != "" {
			text += "/" + call.Name
		}
		if call.Subresource != "" {
			text += "/" + call.Subresource
		}
		if call.Status < 200 || call.Status > 299 {
			text += fmt.Sprintf(" -> %d", call.Status)
		}
		out = append(out, text)
	}
	w.taken = len(all)
	return out
}

// ReportPanic is for `defer s.ReportPanic()` at the top of a component test.
// Such a test calls the product on its own goroutine, where a panic ends the
// whole test binary and cuts off every other test with it. With this, the
// panic fails the test it happened in, with its stack, and the others go on.
func (c *Common) ReportPanic() {
	if r := recover(); r != nil {
		c.t.Errorf("the component panicked: %v\n%s", r, debug.Stack())
	}
}

// RecordedEvents is the event recorder of a component test. It keeps what the
// component records, each event as "Type Reason: message", and sends nothing
// to the cluster.
type RecordedEvents struct {
	mu     sync.Mutex
	events []string
}

var _ record.EventRecorder = (*RecordedEvents)(nil)

func (e *RecordedEvents) add(eventType, reason, messageFmt string, args ...any) {
	if eventType == "" {
		eventType = corev1.EventTypeNormal
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, fmt.Sprintf("%s %s: %s", eventType, reason, fmt.Sprintf(messageFmt, args...)))
}

// Eventf records an event of the type in opts, Normal when it names none.
func (e *RecordedEvents) Eventf(_ runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.add(opts.EventType, opts.EventReason, messageFmt, args...)
}

// Warnf records a Warning event.
func (e *RecordedEvents) Warnf(_ runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.add(corev1.EventTypeWarning, opts.EventReason, messageFmt, args...)
}

// K8sRecorder is a recorder with the interface of client-go that records
// into the same list.
func (e *RecordedEvents) K8sRecorder() k8srecord.EventRecorder {
	return k8sRecordedEvents{e}
}

// Take returns the events recorded since the last call of Take, oldest
// first, and forgets them.
func (e *RecordedEvents) Take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	taken := e.events
	e.events = nil
	if taken == nil {
		taken = []string{}
	}
	return taken
}

type k8sRecordedEvents struct {
	events *RecordedEvents
}

func (k k8sRecordedEvents) Event(_ runtime.Object, eventType, reason, message string) {
	k.events.add(eventType, reason, "%s", message)
}

func (k k8sRecordedEvents) Eventf(_ runtime.Object, eventType, reason, messageFmt string, args ...any) {
	k.events.add(eventType, reason, messageFmt, args...)
}

func (k k8sRecordedEvents) AnnotatedEventf(_ runtime.Object, _ map[string]string, eventType, reason, messageFmt string, args ...any) {
	k.events.add(eventType, reason, messageFmt, args...)
}
