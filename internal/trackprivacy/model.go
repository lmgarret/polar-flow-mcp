// Package trackprivacy sanitises GPS activity tracks for sharing: it removes
// or alters the parts of a track that would reveal private places. It imports
// the Go standard library only, so it can be extracted into its own module.
package trackprivacy

import "time"

// LatLon is a WGS84 position in decimal degrees.
type LatLon struct{ Lat, Lon float64 }

// Point is one recorded fix of an activity track. Optional channels are nil
// when the fix carries no value for them.
type Point struct {
	Time       time.Time // UTC
	Lat, Lon   float64
	EleM       *float64 // elevation, metres
	HR         *int     // heart rate, bpm
	Cadence    *int     // cadence, rpm
	PowerW     *int     // power, watts
	NewSegment bool     // first point of a new track segment
}

// LatLon returns the point's position.
func (p Point) LatLon() LatLon { return LatLon{Lat: p.Lat, Lon: p.Lon} }

// Activity is a recorded track with its descriptive metadata.
type Activity struct {
	Sport, Name string
	Points      []Point
}

// Polygon is a closed ring of vertices; the last vertex connects back to the
// first. It is treated as planar in raw lat/lon, which is accurate enough for
// zones at most a few kilometres wide.
type Polygon []LatLon

// Report summarises what Sanitize did. It never contains coordinates, so it is
// safe to show in chat. Distances are haversine metres rounded to 0.1 m.
type Report struct {
	PointsIn     int     `json:"points_in"`
	PointsOut    int     `json:"points_out"`
	DistanceInM  float64 `json:"distance_in_m"`  // every consecutive pair
	DistanceOutM float64 `json:"distance_out_m"` // within segments only
	DurationInS  int     `json:"duration_in_s"`
	DurationOutS int     `json:"duration_out_s"`
	// ZonesHit names the zones that contained a point or crossed a line
	// between two kept points, in policy file order. Never nil.
	ZonesHit []string `json:"zones_hit"`
	// HeadTrimmedM is the input path from the first input point to the first
	// output point; TailTrimmedM from the last output point to the last input
	// point.
	HeadTrimmedM  float64 `json:"head_trimmed_m"`
	TailTrimmedM  float64 `json:"tail_trimmed_m"`
	InteriorCuts  int     `json:"interior_cuts"`
	LoopAttempted bool    `json:"loop_attempted"`
	LoopClosed    bool    `json:"loop_closed"`
	// Stripped lists the sensor channels the policy does not keep, as a
	// subset of hr, cadence, power, elevation in that order. Never nil.
	Stripped []string `json:"stripped"`
	// StartShiftS is the uniform time shift applied by start rounding, in
	// whole seconds (truncated towards zero); always ≤ 0.
	StartShiftS int `json:"start_shift_s"`
}
