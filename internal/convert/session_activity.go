package convert

// Where the details response places a recorded exercise in time (read from
// the vendored spec internal/flow/openapi.yaml, the generated gen types and
// the device capture internal/flow/testdata/session-details-intervals.json):
//
//  1. UTC offset. SessionExercise.startTime is local wall-clock time without a
//     zone. The offset is on the session's period tree (SessionDetails.
//     periodData): each EXERCISE node's startTime is a PeriodTime whose
//     localDateTime is the same local start (trailing "Z" notwithstanding;
//     17:20:00.708 on both in the capture) and whose
//     timezoneOffsetInMilliseconds is the local UTC offset (3 600 000 =
//     UTC+1). The node carries no exercise id, so an exercise is matched to
//     the EXERCISE node starting at the same instant. periodData is nullable
//     and the offset optional: without them the exercise has no offset
//     (ErrNoUTCOffset). SessionExercise.timezoneOffset (60 in the capture)
//     and the summary's session-level timezoneOffset ("minutes from UTC",
//     null on manual sessions) are not used: the former's unit is not
//     documented in the spec.
//  2. Sensor timing. HEART_RATE, CADENCE, POWER and the other metrics are
//     SampleSeries: values[i] was recorded at i × interval (ISO 8601, PT1S on
//     a device run, PT5S in the capture) from the exercise's startTime, null
//     where the sensor had no reading. COORDINATE is different: a list of
//     fixes, each with its own offset from the same startTime (PT4.013S),
//     roughly but not exactly 1 s apart. A fix is therefore joined to the
//     sample nearest its offset, within half the series' interval.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
	"github.com/lmgarret/polar-flow-mcp/internal/trackprivacy"
)

// ErrNoTrack reports an exercise without a usable GPS fix.
var ErrNoTrack = errors.New("the exercise has no GPS track")

// ErrNoUTCOffset reports an exercise whose start cannot be placed in UTC.
var ErrNoUTCOffset = errors.New("the session carries no UTC offset")

// SessionActivity maps one exercise at full resolution (no down-sampling).
// Every point is a recorded COORDINATE fix with a valid position and a
// parseable offset, timed in UTC; HR, cadence and power come from the
// recorded sample nearest the fix (within half the series' interval), else
// nil. Elevation comes from the barometric ALTITUDE series by the same
// nearest-sample rule; where that series is absent or has no reading for the
// fix, from the fix's own (coarser) GPS altitude, else nil. Sport is the exercise's
// SportCategory; Name is left empty (the details response carries none).
func SessionActivity(d *gen.SessionDetails, exerciseID int64) (trackprivacy.Activity, error) {
	if d == nil {
		return trackprivacy.Activity{}, ErrNoTrack
	}
	key := strconv.FormatInt(exerciseID, 10)
	block := d.Samples.Or(nil)[key]
	fixes, ok := block.COORDINATE.Get()
	if !ok || len(fixes.Samples) == 0 {
		return trackprivacy.Activity{}, ErrNoTrack
	}
	ex := d.Exercises.Or(nil)[key]
	localStart, ok := parseLocal(ex.StartTime.Or(""))
	if !ok {
		return trackprivacy.Activity{}, fmt.Errorf("exercise %d has no start time", exerciseID)
	}
	offsetMs, ok := exerciseUTCOffsetMs(d, localStart)
	if !ok {
		return trackprivacy.Activity{}, ErrNoUTCOffset
	}
	start := localStart.Add(-time.Duration(offsetMs) * time.Millisecond).UTC()

	hr, cadence, power := seriesOf(block.HEARTRATE), seriesOf(block.CADENCE), seriesOf(block.POWER)
	altitude := seriesOf(block.ALTITUDE)
	points := make([]trackprivacy.Point, 0, len(fixes.Samples))
	for _, f := range fixes.Samples {
		secs, ok := ISO8601DurationToSecondsF(f.Time)
		if !ok || math.IsNaN(secs) || !validLatLon(f.Latitude, f.Longitude) {
			continue
		}
		p := trackprivacy.Point{
			Time:    start.Add(time.Duration(math.Round(secs * float64(time.Second)))),
			Lat:     f.Latitude,
			Lon:     f.Longitude,
			HR:      hr.at(secs),
			Cadence: cadence.at(secs),
			PowerW:  power.at(secs),
			EleM:    elevation(altitude, f, secs),
		}
		points = append(points, p)
	}
	if len(points) == 0 {
		return trackprivacy.Activity{}, ErrNoTrack
	}
	sid := ex.Sport.Or(gen.SessionExerciseSport{}).ID.Or(0)
	return trackprivacy.Activity{Sport: SportCategory(ex.SportParent.Or(""), sid), Points: points}, nil
}

// exerciseUTCOffsetMs finds the period tree's EXERCISE node starting at the
// exercise's local start and returns its UTC offset in milliseconds.
func exerciseUTCOffsetMs(d *gen.SessionDetails, localStart time.Time) (int, bool) {
	root, ok := d.PeriodData.Get()
	if !ok {
		return 0, false
	}
	var walk func(p gen.PeriodData) (int, bool)
	walk = func(p gen.PeriodData) (int, bool) {
		st := p.StartTime.Or(gen.PeriodTime{})
		if p.Type.Or("") == "EXERCISE" {
			if t, ok := parseLocal(st.LocalDateTime.Or("")); ok && t.Equal(localStart) {
				return st.TimezoneOffsetInMilliseconds.Get()
			}
		}
		for _, c := range p.Subperiods {
			if ms, ok := walk(c); ok {
				return ms, true
			}
		}
		return 0, false
	}
	return walk(root)
}

// sensorSeries is one evenly-spaced sample series: values[i] at i × step
// seconds from the exercise start. A zero step means no usable series.
type sensorSeries struct {
	step   float64
	values []gen.NilFloat64
}

func seriesOf(opt gen.OptNilSampleSeries) sensorSeries {
	s, ok := opt.Get()
	if !ok {
		return sensorSeries{}
	}
	step, ok := ISO8601DurationToSecondsF(s.Samples.Interval)
	if !ok || math.IsNaN(step) || step <= 0 {
		return sensorSeries{}
	}
	return sensorSeries{step: step, values: s.Samples.Values}
}

// nearest returns the recorded value nearest secs: the sample at
// round(secs / step), which lies within half a step of secs. ok=false past
// either end of the series or on a null reading.
func (s sensorSeries) nearest(secs float64) (float64, bool) {
	if s.step <= 0 {
		return 0, false
	}
	i := int(math.Round(secs / s.step))
	if i < 0 || i >= len(s.values) {
		return 0, false
	}
	v, ok := s.values[i].Get()
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// at is nearest rounded to an integer; nil without a reading.
func (s sensorSeries) at(secs float64) *int {
	v, ok := s.nearest(secs)
	if !ok {
		return nil
	}
	n := int(math.Round(v))
	return &n
}

// elevation is the barometric ALTITUDE reading nearest the fix, else the
// fix's own GPS altitude, else nil. Neither is interpolated.
func elevation(altitude sensorSeries, f gen.CoordinateSample, secs float64) *float64 {
	if v, ok := altitude.nearest(secs); ok {
		return &v
	}
	if v, ok := f.Altitude.Get(); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return &v
	}
	return nil
}
