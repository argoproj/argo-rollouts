package fixtures

import (
	"fmt"
	"strings"

	"github.com/go-logr/logr"
	log "github.com/sirupsen/logrus"
)

// The RolloutPlugin controller is a controller-runtime manager. controller-runtime does not log
// through logrus: it logs through the logger of sigs.k8s.io/controller-runtime/pkg/log, and the
// controller sets that to a logger that drops everything (newRolloutPluginScheme in
// controller/rolloutplugin.go). A reconcile that returns an error, and a panic in a reconcile,
// which controller-runtime recovers and turns into an error, are logged there as
// "Reconciler error" and nowhere else. In the test process the first logger set is the one that
// stays (a later SetLogger does nothing), so StartController sets this one first: it passes the
// errors of controller-runtime on to logrus, with the namespace of the object, where the hook of
// the in-process controller sees them as it sees the other controllers' lines. Info lines are
// left out: there are many and nothing reads them.

// reconcilerErrorMessage is the message controller-runtime logs a reconcile that ended in an
// error with.
const reconcilerErrorMessage = "Reconciler error"

// recoveredPanicPrefix starts the error of a reconcile that panicked, once controller-runtime has
// recovered it ("panic: <value> [recovered]").
const recoveredPanicPrefix = "panic: "

// logrusSink is a logr.LogSink that writes the errors logged to it to a logrus logger.
type logrusSink struct {
	logger *log.Logger
	name   string
	values []any
}

func newControllerRuntimeLogger(logger *log.Logger) logr.Logger {
	return logr.New(&logrusSink{logger: logger})
}

func (s *logrusSink) Init(logr.RuntimeInfo) {}

// Enabled is asked for Info lines only: they are left out.
func (s *logrusSink) Enabled(int) bool { return false }

func (s *logrusSink) Info(int, string, ...any) {}

func (s *logrusSink) Error(err error, msg string, keysAndValues ...any) {
	fields := log.Fields{}
	if s.name != "" {
		fields["logger"] = s.name
	}
	addFields(fields, s.values)
	addFields(fields, keysAndValues)
	if err != nil {
		fields[log.ErrorKey] = err.Error()
	}
	message := msg
	if msg == reconcilerErrorMessage && err != nil && strings.HasPrefix(err.Error(), recoveredPanicPrefix) {
		// The hook of the in-process controller counts lines that start like this as panics.
		message = "Recovered from panic in a reconcile of controller-runtime: " + err.Error()
	}
	s.logger.WithFields(fields).Error(message)
}

func (s *logrusSink) WithValues(keysAndValues ...any) logr.LogSink {
	values := make([]any, 0, len(s.values)+len(keysAndValues))
	values = append(values, s.values...)
	values = append(values, keysAndValues...)
	return &logrusSink{logger: s.logger, name: s.name, values: values}
}

func (s *logrusSink) WithName(name string) logr.LogSink {
	if s.name != "" {
		name = s.name + "." + name
	}
	return &logrusSink{logger: s.logger, name: name, values: s.values}
}

// addFields adds key/value pairs as logr has them to fields. controller-runtime logs the
// namespace of the object as "namespace", the key the hook files lines by.
func addFields(fields log.Fields, keysAndValues []any) {
	for i := 0; i+1 < len(keysAndValues); i += 2 {
		key, ok := keysAndValues[i].(string)
		if !ok {
			key = fmt.Sprint(keysAndValues[i])
		}
		fields[key] = keysAndValues[i+1]
	}
}
