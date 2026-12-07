package trackprivacy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
)

// Policy is a validated privacy policy: the zones to cut and how to treat
// what remains. Build one with LoadPolicy.
type Policy struct {
	zones            []Zone
	keep             map[string]bool // sensor channels retained; others stripped
	closeLoop        bool
	joinToleranceM   float64
	maxExtraTrimM    float64
	startRoundingMin int
}

// Zones returns the resolved privacy zones, in file order.
func (p *Policy) Zones() []Zone {
	return append([]Zone(nil), p.zones...)
}

// Policy defaults and limits.
const (
	defaultJoinToleranceM = 15
	defaultMaxExtraTrimM  = 1000
	minJoinToleranceM     = 5
	maxJoinToleranceM     = 50
	maxMaxExtraTrimM      = 5000
	maxStartRoundingMin   = 1440
	minRadiusM            = 50
	maxAroundLat          = 85 // equirectangular zone construction degrades towards the poles
	maxRadiusM            = 20000
)

// sensorChannels are the valid values of "keep".
var sensorChannels = map[string]bool{"hr": true, "cadence": true, "power": true, "elevation": true}

// Wire shapes. Pointer fields tell an absent key from a zero value.
type policyFile struct {
	Salt             string      `json:"salt"`
	Zones            *[]zoneFile `json:"zones"`
	AllowNoZones     bool        `json:"allow_no_zones"`
	Keep             *[]string   `json:"keep"`
	CloseLoop        *bool       `json:"close_loop"`
	JoinToleranceM   *float64    `json:"join_tolerance_m"`
	MaxExtraTrimM    *float64    `json:"max_extra_trim_m"`
	StartRoundingMin *int        `json:"start_rounding_min"`
}

type zoneFile struct {
	Name    string       `json:"name"`
	Around  *latLonFile  `json:"around"`
	RadiusM *float64     `json:"radius_m"`
	Polygon *[][]float64 `json:"polygon"`
}

type latLonFile struct {
	Lat *float64 `json:"lat"`
	Lon *float64 `json:"lon"`
}

// LoadPolicy reads and validates a JSON policy file. Errors name the
// offending field and never quote coordinates.
func LoadPolicy(r io.Reader) (*Policy, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var f policyFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("policy: trailing data after the JSON object")
	}

	p := &Policy{
		keep:           map[string]bool{"elevation": true},
		closeLoop:      true,
		joinToleranceM: defaultJoinToleranceM,
		maxExtraTrimM:  defaultMaxExtraTrimM,
	}
	if err := p.setZones(f); err != nil {
		return nil, err
	}
	if err := p.setOptions(f); err != nil {
		return nil, err
	}
	return p, nil
}

// setZones validates and resolves the zones list.
func (p *Policy) setZones(f policyFile) error {
	if f.Zones == nil {
		return errors.New("policy: zones is required")
	}
	if len(*f.Zones) == 0 && !f.AllowNoZones {
		return errors.New(`policy: zones is empty; set "allow_no_zones": true to export without privacy zones`)
	}
	seen := map[string]bool{}
	for i, zf := range *f.Zones {
		z, err := resolveZone(zf, f.Salt)
		if err != nil {
			return fmt.Errorf("policy: zones[%d]%w", i, err)
		}
		if seen[z.Name] {
			return fmt.Errorf("policy: zones[%d].name: duplicate zone name %q", i, z.Name)
		}
		seen[z.Name] = true
		p.zones = append(p.zones, z)
	}
	return nil
}

// setOptions validates the optional keys, keeping defaults for absent ones.
func (p *Policy) setOptions(f policyFile) error {
	if f.Keep != nil {
		p.keep = map[string]bool{}
		for i, k := range *f.Keep {
			if !sensorChannels[k] {
				return fmt.Errorf("policy: keep[%d]: unknown sensor %q (want hr, cadence, power or elevation)", i, k)
			}
			p.keep[k] = true
		}
	}
	if f.CloseLoop != nil {
		p.closeLoop = *f.CloseLoop
	}
	if v := f.JoinToleranceM; v != nil {
		if *v < minJoinToleranceM || *v > maxJoinToleranceM {
			return fmt.Errorf("policy: join_tolerance_m: must be within %d–%d", minJoinToleranceM, maxJoinToleranceM)
		}
		p.joinToleranceM = *v
	}
	if v := f.MaxExtraTrimM; v != nil {
		if *v < 0 || *v > maxMaxExtraTrimM {
			return fmt.Errorf("policy: max_extra_trim_m: must be within 0–%d", maxMaxExtraTrimM)
		}
		p.maxExtraTrimM = *v
	}
	if v := f.StartRoundingMin; v != nil {
		if *v < 0 || *v > maxStartRoundingMin {
			return fmt.Errorf("policy: start_rounding_min: must be within 0–%d", maxStartRoundingMin)
		}
		p.startRoundingMin = *v
	}
	return nil
}

// resolveZone validates one zone entry and resolves it to a polygon. Errors
// start with the field path below zones[i] (".name: …", ": …").
func resolveZone(zf zoneFile, salt string) (Zone, error) {
	if zf.Name == "" {
		return Zone{}, errors.New(".name: is required")
	}
	switch {
	case zf.Around != nil && zf.Polygon != nil:
		return Zone{}, errors.New(": set exactly one of around and polygon, not both")
	case zf.Around == nil && zf.Polygon == nil:
		return Zone{}, errors.New(": set exactly one of around and polygon")
	case zf.Polygon != nil:
		if zf.RadiusM != nil {
			return Zone{}, errors.New(".radius_m: only valid with around")
		}
		pg, err := explicitPolygon(*zf.Polygon)
		if err != nil {
			return Zone{}, err
		}
		return Zone{Name: zf.Name, Polygon: pg}, nil
	}

	return aroundZone(zf, salt)
}

// aroundZone validates an around zone and derives its polygon.
func aroundZone(zf zoneFile, salt string) (Zone, error) {
	a := zf.Around
	if a.Lat == nil {
		return Zone{}, errors.New(".around.lat: is required")
	}
	if a.Lon == nil {
		return Zone{}, errors.New(".around.lon: is required")
	}
	if !(math.Abs(*a.Lat) <= maxAroundLat) {
		return Zone{}, fmt.Errorf(".around.lat: must be within -%d–%d for an around zone", maxAroundLat, maxAroundLat)
	}
	if !validLon(*a.Lon) {
		return Zone{}, errors.New(".around.lon: must be within -180–180")
	}
	if zf.RadiusM == nil {
		return Zone{}, errors.New(".radius_m: is required with around")
	}
	if *zf.RadiusM < minRadiusM || *zf.RadiusM > maxRadiusM {
		return Zone{}, fmt.Errorf(".radius_m: must be within %d–%d", minRadiusM, maxRadiusM)
	}
	if salt == "" {
		return Zone{}, errors.New(": salt is required when a zone uses around")
	}
	around := LatLon{Lat: *a.Lat, Lon: *a.Lon}
	pg, err := derivePolygon(salt, zf.Name, around, *zf.RadiusM)
	if err != nil {
		return Zone{}, fmt.Errorf(".around: %w", err)
	}
	return Zone{Name: zf.Name, Polygon: pg}, nil
}

// explicitPolygon validates [lat, lon] pairs into a polygon.
func explicitPolygon(pairs [][]float64) (Polygon, error) {
	if len(pairs) < 3 {
		return nil, errors.New(".polygon: needs at least 3 vertices")
	}
	pg := make(Polygon, len(pairs))
	for i, v := range pairs {
		if len(v) != 2 {
			return nil, fmt.Errorf(".polygon[%d]: must be a [lat, lon] pair", i)
		}
		if !validLat(v[0]) || !validLon(v[1]) {
			return nil, fmt.Errorf(".polygon[%d]: lat must be within -90–90 and lon within -180–180", i)
		}
		pg[i] = LatLon{Lat: v[0], Lon: v[1]}
	}
	if polygonArea(pg) == 0 {
		return nil, errors.New(".polygon: has no area (vertices are collinear)")
	}
	if !isSimple(pg) {
		// Even-odd containment would leave holes in a self-crossing ring.
		return nil, errors.New(".polygon: edges cross; list the vertices in order around the zone")
	}
	return pg, nil
}

// polygonArea is the absolute shoelace area in square degrees.
func polygonArea(pg Polygon) float64 {
	var a float64
	for i, j := 0, len(pg)-1; i < len(pg); j, i = i, i+1 {
		a += pg[j].Lon*pg[i].Lat - pg[i].Lon*pg[j].Lat
	}
	return math.Abs(a) / 2
}

// validLat and validLon are false for NaN and ±Inf too.
func validLat(v float64) bool { return v >= -90 && v <= 90 }
func validLon(v float64) bool { return v >= -180 && v <= 180 }
