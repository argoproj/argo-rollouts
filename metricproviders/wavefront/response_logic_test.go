package wavefront

import (
	"errors"
	"math"
	"strconv"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	wavefrontapi "github.com/spaceapegames/go-wavefront"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	timeutil "github.com/argoproj/argo-rollouts/utils/time"
)

// TestWhatAnAnswerWithoutPointsGives: What the code does, for two answers
// of Wavefront that have no value to measure.
//
//   - No series: processResponse says Failed, with an error; Run turns
//     every error of processResponse into a measurement in Error, so the
//     Failed is never seen (survey B14).
//   - A series without points is measured as 0, with the timestamp 0 and a
//     drift that is +Inf made an integer, a value that depends on the
//     machine (-9223372036854775808 on amd64): a metric whose condition
//     holds for 0 succeeds (survey B11).
func TestWhatAnAnswerWithoutPointsGives(t *testing.T) {
	now := metav1.NewTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	timeutil.SetNowTimeFunc(func() time.Time { return now.Time })
	t.Cleanup(func() { timeutil.SetNowTimeFunc(time.Now) })
	infinity := math.Inf(1)
	noDrift := strconv.Itoa(int(int64(infinity)))
	withoutPoints := wavefrontapi.TimeSeries{DataPoints: []wavefrontapi.DataPoint{}}
	tests := []struct {
		name        string
		condition   string
		series      []wavefrontapi.TimeSeries
		response    wavefrontResponse
		err         error
		measurement v1alpha1.Measurement
	}{
		{
			name:      "no series",
			condition: "result == 0",
			series:    []wavefrontapi.TimeSeries{},
			response:  wavefrontResponse{newStatus: v1alpha1.AnalysisPhaseFailed},
			err:       errors.New("No TimeSeries found in response from Wavefront"),
			measurement: v1alpha1.Measurement{
				Phase:      v1alpha1.AnalysisPhaseError,
				Message:    "No TimeSeries found in response from Wavefront",
				StartedAt:  &now,
				FinishedAt: &now,
				Metadata:   map[string]string{},
			},
		},
		{
			name:      "one series without points",
			condition: "result == 0",
			series:    []wavefrontapi.TimeSeries{withoutPoints},
			response:  wavefrontResponse{newValue: "0.00", newStatus: v1alpha1.AnalysisPhaseSuccessful, epochsUsed: "0", drift: noDrift},
			measurement: v1alpha1.Measurement{
				Phase:      v1alpha1.AnalysisPhaseSuccessful,
				Value:      "0.00",
				StartedAt:  &now,
				FinishedAt: &now,
				Metadata:   map[string]string{"timestamps": "0", "drift": noDrift},
			},
		},
		{
			name:      "two series, one without points",
			condition: "0 in result",
			series:    []wavefrontapi.TimeSeries{withoutPoints, {DataPoints: []wavefrontapi.DataPoint{{float64(now.Unix()), 11}}}},
			response:  wavefrontResponse{newValue: "[0.00,11.00]", newStatus: v1alpha1.AnalysisPhaseSuccessful, epochsUsed: "[0," + strconv.FormatInt(now.Unix(), 10) + "]", drift: "[" + noDrift + ",0]"},
			measurement: v1alpha1.Measurement{
				Phase:      v1alpha1.AnalysisPhaseSuccessful,
				Value:      "[0.00,11.00]",
				StartedAt:  &now,
				FinishedAt: &now,
				Metadata:   map[string]string{"timestamps": "[0," + strconv.FormatInt(now.Unix(), 10) + "]", "drift": "[" + noDrift + ",0]"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metric := v1alpha1.Metric{
				Name:             "foo",
				SuccessCondition: test.condition,
				Provider:         v1alpha1.MetricProvider{Wavefront: &v1alpha1.WavefrontMetric{Query: "test"}},
			}
			answer := &wavefrontapi.QueryResponse{TimeSeries: test.series}
			p := NewWavefrontProvider(mockAPI{response: answer}, *log.NewEntry(log.New()))

			response, err := p.processResponse(metric, answer, now)
			assert.Equal(t, test.response, response)
			assert.Equal(t, test.err, err)

			assert.Equal(t, test.measurement, p.Run(newAnalysisRun(), metric))
		})
	}
}
