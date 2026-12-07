package trackprivacy

import "math"

// earthRadiusM is the mean Earth radius used by HaversineM.
const earthRadiusM = 6371000.0

// HaversineM returns the great-circle distance between a and b in metres.
func HaversineM(a, b LatLon) float64 {
	lat1, lat2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLat := lat2 - lat1
	dLon := (b.Lon - a.Lon) * math.Pi / 180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// Contains reports whether p lies inside the polygon. Points on an edge or a
// vertex count as inside.
func (pg Polygon) Contains(p LatLon) bool {
	n := len(pg)
	if n == 0 {
		return false
	}
	inside := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		a, b := pg[j], pg[i]
		if onSegment(a, b, p) {
			return true
		}
		// Ray casting towards increasing longitude.
		if (a.Lat > p.Lat) != (b.Lat > p.Lat) {
			x := a.Lon + (p.Lat-a.Lat)*(b.Lon-a.Lon)/(b.Lat-a.Lat)
			if p.Lon < x {
				inside = !inside
			}
		}
	}
	return inside
}

// CrossedBy reports whether the segment a–b intersects any polygon edge,
// touching included.
func (pg Polygon) CrossedBy(a, b LatLon) bool {
	n := len(pg)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		if segmentsIntersect(a, b, pg[j], pg[i]) {
			return true
		}
	}
	return false
}

// orientation is the sign of the cross product (q-p)×(r-p), with Lon as x
// and Lat as y: >0 counter-clockwise, <0 clockwise, 0 collinear.
func orientation(p, q, r LatLon) float64 {
	return (q.Lon-p.Lon)*(r.Lat-p.Lat) - (q.Lat-p.Lat)*(r.Lon-p.Lon)
}

// withinBox reports whether r lies in the bounding box of p–q.
func withinBox(p, q, r LatLon) bool {
	return r.Lon >= math.Min(p.Lon, q.Lon) && r.Lon <= math.Max(p.Lon, q.Lon) &&
		r.Lat >= math.Min(p.Lat, q.Lat) && r.Lat <= math.Max(p.Lat, q.Lat)
}

// onSegment reports whether r lies on the segment p–q.
func onSegment(p, q, r LatLon) bool {
	return orientation(p, q, r) == 0 && withinBox(p, q, r)
}

// segmentsIntersect reports whether segments p1–p2 and q1–q2 share a point.
func segmentsIntersect(p1, p2, q1, q2 LatLon) bool {
	d1 := orientation(q1, q2, p1)
	d2 := orientation(q1, q2, p2)
	d3 := orientation(p1, p2, q1)
	d4 := orientation(p1, p2, q2)
	if strictlyOpposite(d1, d2) && strictlyOpposite(d3, d4) {
		return true
	}
	return (d1 == 0 && withinBox(q1, q2, p1)) ||
		(d2 == 0 && withinBox(q1, q2, p2)) ||
		(d3 == 0 && withinBox(p1, p2, q1)) ||
		(d4 == 0 && withinBox(p1, p2, q2))
}

// strictlyOpposite reports whether x and y are non-zero with opposite signs.
func strictlyOpposite(x, y float64) bool {
	return (x > 0 && y < 0) || (x < 0 && y > 0)
}
