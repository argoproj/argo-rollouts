package restart

// When a restart is due and what is sent for it. The two functions are called
// with values; there is no client and no cluster.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

func TestWhenARestartIsDue(t *testing.T) {
	// The moment the command is run, as a clock in Tokyo reads it.
	tokyo := time.FixedZone("JST", 9*60*60)
	now := time.Date(2024, time.March, 9, 8, 30, 15, 123456789, tokyo)
	const (
		nowUTC   = "2024-03-08T23:30:15.123456789Z"
		noResult = "0001-01-01T00:00:00Z"
	)
	for _, row := range []struct {
		name  string
		in    string
		at    string
		delay string
		err   string
	}{
		// TestRestartCmdSuccessSetNow.
		{name: "no --in: now, in UTC, and the command says 0s", in: "", at: nowUTC, delay: "0s"},
		// TestRestartCmdSuccessSetIn10Minutes.
		{name: "--in 10m: ten minutes from now, worded as it was given", in: "10m", at: "2024-03-08T23:40:15.123456789Z", delay: "10m"},
		{name: "--in 30s", in: "30s", at: "2024-03-08T23:30:45.123456789Z", delay: "30s"},
		{name: "--in 1h30m: over midnight", in: "1h30m", at: "2024-03-09T01:00:15.123456789Z", delay: "1h30m"},
		{name: "--in 0: a duration, so now", in: "0", at: nowUTC, delay: "0"},
		// What the code does: a negative delay is taken as it is, and the time that
		// is sent is already past.
		{name: "--in -5m: five minutes ago", in: "-5m", at: "2024-03-08T23:25:15.123456789Z", delay: "-5m"},
		// TestRestartInvalidIn. What the code does with these errors: the command
		// panics with them, where every other bad argument of the plugin is
		// answered with an error. That test runs the command and names the panic.
		{name: "--in with a value that is no duration", in: "not-valid-time", at: noResult, err: `time: invalid duration "not-valid-time"`},
		{name: "--in with a number and no unit", in: "10", at: noResult, err: `time: missing unit in duration "10"`},
		{name: "--in with a unit Go does not know", in: "1d", at: noResult, err: `time: unknown unit "d" in duration "1d"`},
	} {
		t.Run(row.name, func(t *testing.T) {
			at, delay, err := restartTime(now, row.in)
			if row.err != "" {
				assert.EqualError(t, err, row.err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, row.at, at.Format(time.RFC3339Nano))
			assert.Equal(t, time.UTC, at.Location())
			assert.Equal(t, row.delay, delay)
		})
	}
}

func TestPatchThatRestartsARollout(t *testing.T) {
	// The clock, for the row that gives no time: the kubectl plugin always gives
	// one, the e2e harness and other callers of RestartRollout may not.
	timeutil.SetNowTimeFunc(func() time.Time {
		return time.Date(2024, time.March, 9, 8, 30, 15, 987654321, time.FixedZone("JST", 9*60*60))
	})
	defer timeutil.SetNowTimeFunc(time.Now)

	at := func(value time.Time) *time.Time { return &value }
	for _, row := range []struct {
		name      string
		restartAt *time.Time
		patch     string
	}{
		{
			// The patch the two old tests compared with, there built with the
			// format string of the code under test.
			name:      "a time in UTC: to the second",
			restartAt: at(time.Date(2024, time.March, 8, 23, 40, 15, 123456789, time.UTC)),
			patch:     "{\n\t\"spec\": {\n\t\t\"restartAt\": \"2024-03-08T23:40:15Z\"\n\t}\n}",
		},
		{
			name:      "no time: the current time, in UTC",
			restartAt: nil,
			patch:     "{\n\t\"spec\": {\n\t\t\"restartAt\": \"2024-03-08T23:30:15Z\"\n\t}\n}",
		},
		{
			// The command never gives such a time; restartTime returns UTC.
			name:      "a time in another zone: sent with its offset, the same moment",
			restartAt: at(time.Date(2024, time.March, 9, 8, 40, 15, 0, time.FixedZone("JST", 9*60*60))),
			patch:     "{\n\t\"spec\": {\n\t\t\"restartAt\": \"2024-03-09T08:40:15+09:00\"\n\t}\n}",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			assert.Equal(t, row.patch, string(restartAtPatch(row.restartAt)))
		})
	}
}
