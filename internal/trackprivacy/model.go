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
