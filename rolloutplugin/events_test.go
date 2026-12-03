package rolloutplugin

import (
	"fmt"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8srecord "k8s.io/client-go/tools/record"

	"github.com/argoproj/argo-rollouts/utils/record"
)

// eventLog stands in for the event recorder of the controller in the tests of this package. It
// keeps each event in order as "<Type> <Reason>: <message>", the message formatted as the real
// recorder formats it (fmt.Sprintf of the format and its arguments), and the type as it sets it:
// Warning for Warnf, the type of the options or Normal for Eventf. Events returns the reasons
// alone, which is what the tests read of record.FakeEventRecorder until it was deleted from
// utils/record; Entries returns the whole events.
type eventLog struct {
	mu      sync.Mutex
	reasons []string
	entries []string
}

var _ record.EventRecorder = &eventLog{}

func newEventLog() *eventLog {
	return &eventLog{}
}

func (e *eventLog) Eventf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	eventType := opts.EventType
	if eventType == "" {
		eventType = corev1.EventTypeNormal
	}
	e.add(eventType, opts.EventReason, fmt.Sprintf(messageFmt, args...))
}

func (e *eventLog) Warnf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.add(corev1.EventTypeWarning, opts.EventReason, fmt.Sprintf(messageFmt, args...))
}

// K8sRecorder panics: nothing in this package records an event through client-go's interface.
func (e *eventLog) K8sRecorder() k8srecord.EventRecorder {
	panic("eventLog: K8sRecorder is not used by the RolloutPlugin reconciler")
}

func (e *eventLog) add(eventType, reason, message string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reasons = append(e.reasons, reason)
	e.entries = append(e.entries, eventType+" "+reason+": "+message)
}

// Events returns the reasons of the events so far, in order.
func (e *eventLog) Events() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.reasons...)
}

// Entries returns the events so far, in order, each as "<Type> <Reason>: <message>".
func (e *eventLog) Entries() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.entries...)
}
