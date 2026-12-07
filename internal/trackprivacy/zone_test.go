package trackprivacy

import (
	"fmt"
	"math"
	"reflect"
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
			pg := derivePolygon(salt, "home", point, r)
			n := len(pg)
			if n < 8 || n > 12 {
				t.Fatalf("%s r=%v: %d vertices", salt, r, n)
			}
			if !pg.Contains(point) {
				t.Fatalf("%s r=%v: point not inside", salt, r)
			}
			v := make([]vec, n)
			for k, ll := range pg {
				v[k] = toLocal(point, ll)
			}
			origin := vec{}
			for k := range n {
				if d := pointSegmentDist(origin, v[k], v[(k+1)%n]); d < 0.3*r {
					t.Fatalf("%s r=%v: edge %d at %.1f m < 0.3R", salt, r, k, d)
				}
			}
			c := areaCentroid(v)
			if d := math.Hypot(c.x, c.y); d < 0.25*r {
				t.Fatalf("%s r=%v: centroid at %.1f m < 0.25R", salt, r, d)
			}
			for a := range n {
				for b := a + 2; b < n; b++ {
					if a == 0 && b == n-1 {
						continue // adjacent through the closing edge
					}
					if segmentsIntersect(pg[a], pg[(a+1)%n], pg[b], pg[(b+1)%n]) {
						t.Fatalf("%s r=%v: edges %d and %d intersect", salt, r, a, b)
					}
				}
			}
		}
	}
}

func TestDerivedPolygonDeterministic(t *testing.T) {
	point := LatLon{46.5191, 6.6323}
	base := derivePolygon("salt", "home", point, 500)
	if !reflect.DeepEqual(base, derivePolygon("salt", "home", point, 500)) {
		t.Fatal("same inputs gave different polygons")
	}
	for name, other := range map[string]Polygon{
		"salt":   derivePolygon("salt2", "home", point, 500),
		"name":   derivePolygon("salt", "home2", point, 500),
		"point":  derivePolygon("salt", "home", LatLon{46.5192, 6.6323}, 500),
		"radius": derivePolygon("salt", "home", point, 501),
	} {
		if reflect.DeepEqual(base, other) {
			t.Errorf("changing the %s did not change the polygon", name)
		}
	}
}
