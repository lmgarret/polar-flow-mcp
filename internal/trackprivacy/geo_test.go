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
