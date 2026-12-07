package trackprivacy

import (
	"math"
	"testing"
)

func TestHaversineM(t *testing.T) {
	// 0.001° of latitude ≈ 111.19 m
	got := HaversineM(LatLon{46.5, 6.6}, LatLon{46.501, 6.6})
	if math.Abs(got-111.19) > 0.5 {
		t.Fatalf("got %v", got)
	}
	if HaversineM(LatLon{46.5, 6.6}, LatLon{46.5, 6.6}) != 0 {
		t.Fatal("identical points")
	}
}

func TestPolygonContains(t *testing.T) {
	sq := Polygon{{46.50, 6.60}, {46.51, 6.60}, {46.51, 6.61}, {46.50, 6.61}}
	for _, tc := range []struct {
		p    LatLon
		want bool
	}{
		{LatLon{46.505, 6.605}, true},
		{LatLon{46.52, 6.605}, false},
		{LatLon{46.50, 6.605}, true}, // on an edge
		{LatLon{46.50, 6.60}, true},  // on a vertex
	} {
		if got := sq.Contains(tc.p); got != tc.want {
			t.Errorf("Contains(%v) = %v, want %v", tc.p, got, tc.want)
		}
	}
}

func TestPolygonCrossedBy(t *testing.T) {
	sq := Polygon{{46.50, 6.60}, {46.51, 6.60}, {46.51, 6.61}, {46.50, 6.61}}
	// both ends outside, line passes through
	if !sq.CrossedBy(LatLon{46.505, 6.59}, LatLon{46.505, 6.62}) {
		t.Fatal("through")
	}
	// both ends outside, line misses
	if sq.CrossedBy(LatLon{46.52, 6.59}, LatLon{46.52, 6.62}) {
		t.Fatal("miss")
	}
	// zero-length segment outside
	if sq.CrossedBy(LatLon{46.52, 6.59}, LatLon{46.52, 6.59}) {
		t.Fatal("degenerate")
	}
}

// dy builds positions from exactly representable offsets (units of 1/256°),
// so touching and collinear cases are exact rather than rounding-dependent.
func dy(lat, lon float64) LatLon { return LatLon{46.5 + lat/256, 6.5 + lon/256} }

func TestPolygonCrossedByTouching(t *testing.T) {
	sq := Polygon{dy(0, 0), dy(2, 0), dy(2, 2), dy(0, 2)}
	for _, tc := range []struct {
		name string
		a, b LatLon
		want bool
	}{
		{"grazes a vertex only", dy(2.5, 0.5), dy(1.5, -0.5), true},
		{"ends on a vertex", dy(3, 0), dy(2, 0), true},
		{"ends on an edge", dy(1, -1), dy(1, 0), true},
		{"runs along an edge", dy(0, -1), dy(0, 3), true},
		{"collinear with an edge, beyond it", dy(0, 3), dy(0, 4), false},
		{"parallel just outside", dy(-0.5, -1), dy(-0.5, 3), false},
	} {
		if got := sq.CrossedBy(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: CrossedBy = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestConcavePolygon(t *testing.T) {
	// A U open to the north: arms at lon 0–1 and 2–3, notch lon 1–2 above lat 1.
	u := Polygon{dy(0, 0), dy(0, 3), dy(3, 3), dy(3, 2), dy(1, 2), dy(1, 1), dy(3, 1), dy(3, 0)}
	for _, tc := range []struct {
		name string
		p    LatLon
		want bool
	}{
		{"in the notch", dy(2, 1.5), false},
		{"in an arm", dy(2, 0.5), true},
		{"in the base", dy(0.5, 1.5), true},
		{"on the notch floor", dy(1, 1.5), true},
		{"on an inner vertex", dy(1, 2), true},
	} {
		if got := u.Contains(tc.p); got != tc.want {
			t.Errorf("%s: Contains = %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		a, b LatLon
		want bool
	}{
		{"down into the notch", dy(4, 1.5), dy(1.5, 1.5), false},
		{"across both arms", dy(2, -1), dy(2, 4), true},
		{"across the mouth, above", dy(3.5, -1), dy(3.5, 4), false},
		{"onto the notch floor", dy(4, 1.5), dy(1, 1.5), true},
	} {
		if got := u.CrossedBy(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: CrossedBy = %v, want %v", tc.name, got, tc.want)
		}
	}
}
