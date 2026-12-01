package rolloutplugin

import (
	"sync"

	"k8s.io/apimachinery/pkg/runtime"
	k8srecord "k8s.io/client-go/tools/record"

	"github.com/argoproj/argo-rollouts/utils/record"
)

// eventLog stands in for the event recorder of the controller in the tests of this package. It
// keeps the reason of each event in order, which is what the tests read of the recorder:
// record.FakeEventRecorder did the same over a fake clientset until it was deleted from
// utils/record. K8sRecorder is client-go's FakeRecorder, a channel of strings with no API
// behind it.
type eventLog struct {
	mu      sync.Mutex
	reasons []string
	k8s     *k8srecord.FakeRecorder
}

var _ record.EventRecorder = &eventLog{}

func newEventLog() *eventLog {
	return &eventLog{k8s: k8srecord.NewFakeRecorder(1000)}
}

func (e *eventLog) Eventf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.add(opts.EventReason)
}

func (e *eventLog) Warnf(object runtime.Object, opts record.EventOptions, messageFmt string, args ...any) {
	e.add(opts.EventReason)
}

func (e *eventLog) K8sRecorder() k8srecord.EventRecorder {
	return e.k8s
}

func (e *eventLog) add(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reasons = append(e.reasons, reason)
}

// Events returns the reasons of the events so far, in order.
func (e *eventLog) Events() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.reasons...)
}
