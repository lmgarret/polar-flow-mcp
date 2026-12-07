package trackprivacy

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// vec is a position in a local metre frame (x east, y north).
type vec struct{ x, y float64 }

// toLocal projects p into a metre frame centred on origin, using the same
// equirectangular factors as the zone construction.
func toLocal(origin, p LatLon) vec {
	return vec{
		x: (p.Lon - origin.Lon) * math.Cos(origin.Lat*math.Pi/180) * 111320,
		y: (p.Lat - origin.Lat) * 110540,
	}
}

// pointSegmentDist is the distance from p to the segment a–b.
func pointSegmentDist(p, a, b vec) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

// areaCentroid is the centroid of the polygon's area (shoelace formula).
func areaCentroid(v []vec) vec {
	var a, cx, cy float64
	for i := range v {
		p, q := v[i], v[(i+1)%len(v)]
		c := p.x*q.y - q.x*p.y
		a += c
		cx += (p.x + q.x) * c
		cy += (p.y + q.y) * c
	}
	return vec{cx / (3 * a), cy / (3 * a)}
}

func TestDerivedPolygonInvariants(t *testing.T) {
	point := LatLon{46.5191, 6.6323}
	for i := range 200 {
		salt := fmt.Sprintf("salt-%d", i)
		for _, r := range []float64{50, 500, 5000} {
			pg, err := derivePolygon(salt, "home", point, r)
			if err != nil {
				t.Fatalf("%s r=%v: %v", salt, r, err)
			}
			if msg := derivedViolation(pg, point, r); msg != "" {
				t.Fatalf("%s r=%v: %s", salt, r, msg)
			}
		}
	}
}

// derivedViolation independently re-checks the derived-zone invariants of pg
// around point with radius r; it returns "" when all hold.
func derivedViolation(pg Polygon, point LatLon, r float64) string {
	n := len(pg)
	if n < 8 || n > 12 {
		return fmt.Sprintf("%d vertices", n)
	}
	if !pg.Contains(point) {
		return "point not inside"
	}
	v := make([]vec, n)
	for k, ll := range pg {
		v[k] = toLocal(point, ll)
	}
	for k := range n {
		if d := pointSegmentDist(vec{}, v[k], v[(k+1)%n]); d < 0.3*r {
			return fmt.Sprintf("edge %d at %.1f m < 0.3R", k, d)
		}
	}
	c := areaCentroid(v)
	if d := math.Hypot(c.x, c.y); d < 0.25*r {
		return fmt.Sprintf("centroid at %.1f m < 0.25R", d)
	}
	for k := range n {
		if d := math.Hypot(v[k].x-c.x, v[k].y-c.y); d < 0.8*r || d > 1.25*r {
			return fmt.Sprintf("vertex %d at %.1f m from the centroid, outside 0.8–1.25R", k, d)
		}
	}
	return crossingEdges(pg)
}

// crossingEdges names the first pair of non-adjacent edges of pg that touch,
// or returns "" for a simple polygon.
func crossingEdges(pg Polygon) string {
	n := len(pg)
	for a := range n {
		for b := a + 2; b < n; b++ {
			if a == 0 && b == n-1 {
				continue // adjacent through the closing edge
			}
			if segmentsIntersect(pg[a], pg[(a+1)%n], pg[b], pg[(b+1)%n]) {
				return fmt.Sprintf("edges %d and %d intersect", a, b)
			}
		}
	}
	return ""
}

// mustDerive is derivePolygon for inputs known to succeed.
func mustDerive(t *testing.T, salt, name string, around LatLon, radiusM float64) Polygon {
	t.Helper()
	pg, err := derivePolygon(salt, name, around, radiusM)
	if err != nil {
		t.Fatal(err)
	}
	return pg
}

func TestDerivedPolygonDeterministic(t *testing.T) {
	point := LatLon{46.5191, 6.6323}
	base := mustDerive(t, "salt", "home", point, 500)
	if !reflect.DeepEqual(base, mustDerive(t, "salt", "home", point, 500)) {
		t.Fatal("same inputs gave different polygons")
	}
	for name, other := range map[string]Polygon{
		"salt":   mustDerive(t, "salt2", "home", point, 500),
		"name":   mustDerive(t, "salt", "home2", point, 500),
		"point":  mustDerive(t, "salt", "home", LatLon{46.5192, 6.6323}, 500),
		"radius": mustDerive(t, "salt", "home", point, 501),
	} {
		if reflect.DeepEqual(base, other) {
			t.Errorf("changing the %s did not change the polygon", name)
		}
	}
}

// TestDerivedPolygonExhausted: when no candidate passes within the attempt
// budget, derivation fails instead of returning an unchecked polygon.
func TestDerivedPolygonExhausted(t *testing.T) {
	pg, err := derivePolygonAttempts("salt", "home", LatLon{46.5191, 6.6323}, 500, 0)
	if err == nil || pg != nil {
		t.Fatalf("got %v, %v; want nil and an error", pg, err)
	}
}

// TestCheckDerivedRejects: each invariant on its own rejects a candidate.
func TestCheckDerivedRejects(t *testing.T) {
	const r = 500.0
	point := LatLon{46.5191, 6.6323}
	// ring returns n vertices at the given distances (metres, east/north)
	// from point+offset, evenly spaced.
	ring := func(n int, offX, offY float64, dist func(i int) float64) Polygon {
		pg := make(Polygon, n)
		for i := range n {
			a := 2 * math.Pi * float64(i) / float64(n)
			x, y := offX+dist(i)*math.Cos(a), offY+dist(i)*math.Sin(a)
			pg[i] = LatLon{
				Lat: point.Lat + y/110540,
				Lon: point.Lon + x/(111320*math.Cos(point.Lat*math.Pi/180)),
			}
		}
		return pg
	}
	one := func(int) float64 { return r }
	// bump moves vertex 5 to k·r and leaves the rest at r.
	bump := func(k float64) func(int) float64 {
		return func(i int) float64 {
			if i == 5 {
				return k * r
			}
			return r
		}
	}
	good := ring(10, 0.27*r, 0, one)
	if !checkDerived(good, point, r) {
		t.Fatal("valid candidate rejected")
	}
	swapped := append(Polygon(nil), good...)
	swapped[2], swapped[3] = swapped[3], swapped[2]
	for name, pg := range map[string]Polygon{
		"too few vertices":  ring(7, 0.27*r, 0, one),
		"too many vertices": ring(13, 0.27*r, 0, one),
		"point outside":     ring(10, 2*r, 0, one),
		"edge too close":    ring(10, 0.75*r, 0, one),
		"centroid too near": ring(10, 0.1*r, 0, one),
		"vertex too near":   ring(10, 0.27*r, 0, bump(0.75)),
		"vertex too far":    ring(10, 0.27*r, 0, bump(1.3)),
		"self-intersecting": swapped,
	} {
		if checkDerived(pg, point, r) {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestDerivePolygonRejectsAntimeridian: a zone whose derived polygon could
// reach ±180° fails on the first call with a clear error, without drawing
// candidates (an attempt budget of 1 would otherwise mask a redraw loop).
func TestDerivePolygonRejectsAntimeridian(t *testing.T) {
	for _, around := range []LatLon{{-16.8, 179.995}, {-16.8, -179.995}, {65.5, 180}} {
		pg, err := derivePolygonAttempts("salt", "home", around, 2000, 1)
		if err == nil || pg != nil {
			t.Fatalf("%v: got %v, %v; want nil and an error", around, pg, err)
		}
		if !strings.Contains(err.Error(), "180") {
			t.Errorf("%v: error %q does not name the meridian", around, err)
		}
	}
}

// TestCheckDerivedRejectsOutOfRange: candidates drawn near the meridian or
// a pole, whose vertices are non-finite or beyond ±90°/±180°, are never
// accepted, however well they meet the shape invariants in the unwrapped
// frame.
func TestCheckDerivedRejectsOutOfRange(t *testing.T) {
	const r = 2000.0
	for _, around := range []LatLon{{-16.8, 179.995}, {89.99, 6.6}, {90, 6.6}} {
		s := newSaltedStream("salt", "home", around, r)
		invalid := 0
		for range 50 {
			pg := candidatePolygon(s, around, r)
			if polygonInRange(pg) {
				continue
			}
			invalid++
			if checkDerived(pg, around, r) {
				t.Fatalf("%v: accepted a candidate with an out-of-range vertex", around)
			}
		}
		if invalid == 0 {
			t.Fatalf("%v: no out-of-range candidate drawn; the test proves nothing", around)
		}
	}
}

// polygonInRange reports whether every vertex is finite and within ±90°/±180°.
func polygonInRange(pg Polygon) bool {
	for _, v := range pg {
		if !(v.Lat >= -90 && v.Lat <= 90 && v.Lon >= -180 && v.Lon <= 180) {
			return false
		}
	}
	return true
}
