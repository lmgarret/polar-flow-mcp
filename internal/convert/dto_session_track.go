package convert

import (
	"math"
	"strconv"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// TrackPoint is one GPS fix of a recorded session: its offset from the start
// and its WGS84 position.
type TrackPoint struct {
	TS        int      `json:"t_s"` // seconds from Start
	Lat       float64  `json:"lat"`
	Lon       float64  `json:"lon"`
	AltitudeM *float64 `json:"altitude_m"`
}

// SessionTrack is the get_training_session_track payload: the GPS track of one
// exercise (COORDINATE in the details response), evenly down-sampled like
// get_route. PointCount is always the full count, Points holds what was
// returned.
type SessionTrack struct {
	SessionID      int64        `json:"session_id"`
	ExerciseID     int64        `json:"exercise_id"`
	Start          string       `json:"start,omitempty"`
	DurationS      *int         `json:"duration_s"`
	PointCount     int          `json:"point_count"`
	ReturnedPoints int          `json:"returned_points"`
	DistanceM      float64      `json:"distance_m"`
	Points         []TrackPoint `json:"points"`
}

// FromWireSessionTrack maps one exercise's GPS fixes to SessionTrack, reading
// its start, duration and COORDINATE samples from the session's details
// response. A fix without a valid position is skipped, like import_route; the
// cumulative distance is the haversine sum of consecutive kept fixes, over the
// full track even when points are thinned. ok=false when the exercise recorded
// no usable fix. maxPoints <= 0 means all.
func FromWireSessionTrack(d *gen.SessionDetails, sessionID, exerciseID int64, maxPoints int) (SessionTrack, bool) {
	out := SessionTrack{SessionID: sessionID, ExerciseID: exerciseID, Points: []TrackPoint{}}
	if d == nil {
		return out, false
	}
	key := strconv.FormatInt(exerciseID, 10)
	ex := d.Exercises.Or(nil)[key]
	if v, ok := ex.Duration.Get(); ok {
		if secs, parsed := ISO8601DurationToSeconds(v); parsed {
			out.DurationS = &secs
		}
	}
	if start, ok := parseLocal(ex.StartTime.Or("")); ok {
		out.Start = start.Format("2006-01-02T15:04:05")
	}
	fixes, ok := d.Samples.Or(nil)[key].COORDINATE.Get()
	if !ok {
		return out, false
	}
	all := make([]TrackPoint, 0, len(fixes.Samples))
	for _, f := range fixes.Samples {
		if !validLatLon(f.Latitude, f.Longitude) {
			continue
		}
		p := TrackPoint{TS: fixOffsetS(f.Time), Lat: f.Latitude, Lon: f.Longitude}
		if v, has := f.Altitude.Get(); has && !math.IsNaN(v) && !math.IsInf(v, 0) {
			p.AltitudeM = &v
		}
		if len(all) > 0 {
			prev := all[len(all)-1]
			out.DistanceM += HaversineM(prev.Lat, prev.Lon, p.Lat, p.Lon)
		}
		all = append(all, p)
	}
	if len(all) == 0 {
		return SessionTrack{SessionID: sessionID, ExerciseID: exerciseID, Points: []TrackPoint{}}, false
	}
	out.PointCount = len(all)
	for _, i := range sampleIndexes(out.PointCount, maxPoints) {
		out.Points = append(out.Points, all[i])
	}
	out.ReturnedPoints = len(out.Points)
	return out, true
}

// fixOffsetS rounds a fix's ISO 8601 offset to whole seconds.
func fixOffsetS(t string) int {
	secs, ok := ISO8601DurationToSecondsF(t)
	if !ok || math.IsNaN(secs) {
		return 0
	}
	return int(math.Round(secs))
}

func validLatLon(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}
