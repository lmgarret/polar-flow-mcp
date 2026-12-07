package trackprivacy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
)

// Metres per degree in the local equirectangular frame used to build zones.
const (
	metresPerDegLat = 110540.0
	metresPerDegLon = 111320.0 // at the equator; scaled by cos(lat)
)

// Zone is a named privacy zone, resolved to a polygon.
type Zone struct {
	Name    string
	Polygon Polygon // resolved: explicit, or derived from around+radius
}

// saltedStream yields deterministic uniform floats in [0, 1) from
// HMAC-SHA256(salt, name|lat|lon|radius|counter), 8 bytes per draw.
type saltedStream struct {
	mac     []byte // key
	prefix  string // name|lat|lon|radius|
	counter uint64
	buf     []byte
}

func newSaltedStream(salt, name string, around LatLon, radiusM float64) *saltedStream {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return &saltedStream{
		mac:    []byte(salt),
		prefix: name + "|" + f(around.Lat) + "|" + f(around.Lon) + "|" + f(radiusM) + "|",
	}
}

// float returns the next uniform value in [0, 1).
func (s *saltedStream) float() float64 {
	if len(s.buf) < 8 {
		h := hmac.New(sha256.New, s.mac)
		h.Write([]byte(s.prefix + strconv.FormatUint(s.counter, 10)))
		s.counter++
		s.buf = h.Sum(nil)
	}
	u := binary.BigEndian.Uint64(s.buf[:8])
	s.buf = s.buf[8:]
	return float64(u>>11) / (1 << 53)
}

// between returns a uniform value in [lo, hi).
func (s *saltedStream) between(lo, hi float64) float64 { return lo + (hi-lo)*s.float() }

// derivePolygonMaxAttempts bounds the candidate redraws of derivePolygon.
// Nearly every first candidate passes; the bound only guarantees termination.
const derivePolygonMaxAttempts = 1000

// Derived-zone invariants, as fractions of the radius.
const (
	minEdgeDistR      = 0.30 // protected point to every edge
	minCentroidDistR  = 0.25 // protected point to the area centroid
	minVertexDistR    = 0.80 // area centroid to every vertex
	maxVertexDistR    = 1.25
	minDerivedVertexN = 8
	maxDerivedVertexN = 12
	// maxReachR bounds how far any accepted vertex lies from the protected
	// point: around is inside the polygon, so within maxVertexDistR of the
	// centroid, and every vertex is within maxVertexDistR of it too.
	maxReachR = 2 * maxVertexDistR
)

// checkMargin keeps checkDerived slightly stricter than the invariants, so
// float rounding in another projection of the same polygon cannot flip them.
const checkMargin = 1e-6

// derivePolygon builds the irregular, off-centre polygon of an around zone.
// It is a deterministic function of its inputs. Every returned polygon has
// passed checkDerived: 8–12 vertices, simple, around inside it at least
// 0.3·radiusM from every edge, its area centroid at least 0.25·radiusM from
// around, and every vertex 0.8–1.25·radiusM from that centroid.
//
// Candidates come from one HMAC stream; a candidate that fails a check is
// discarded and the next one drawn from the continuing stream. If none
// passes within derivePolygonMaxAttempts it returns an error, never an
// unchecked polygon. A zone that could reach a pole or the ±180° meridian
// fails at once: the construction does not wrap, so it is never drawn.
func derivePolygon(salt, name string, around LatLon, radiusM float64) (Polygon, error) {
	return derivePolygonAttempts(salt, name, around, radiusM, derivePolygonMaxAttempts)
}

func derivePolygonAttempts(salt, name string, around LatLon, radiusM float64, attempts int) (Polygon, error) {
	if err := checkReach(around, radiusM); err != nil {
		return nil, err
	}
	s := newSaltedStream(salt, name, around, radiusM)
	for range attempts {
		if pg := candidatePolygon(s, around, radiusM); checkDerived(pg, around, radiusM) {
			return pg, nil
		}
	}
	return nil, errors.New("no derived polygon satisfied the zone invariants")
}

// checkReach rejects a zone whose polygon could leave the valid lat/lon
// range: every vertex checkDerived accepts lies within maxReachR·radiusM of
// around, so a zone clear of the poles and the meridian by that much never
// needs to wrap. Errors carry no coordinates.
func checkReach(around LatLon, radiusM float64) error {
	reach := maxReachR * radiusM
	dLat := reach / metresPerDegLat
	dLon := reach / (metresPerDegLon * math.Cos(around.Lat*math.Pi/180))
	if !validLat(around.Lat-dLat) || !validLat(around.Lat+dLat) {
		return errors.New("zone would reach a pole; move it towards the equator or shrink radius_m")
	}
	if !validLon(around.Lon-dLon) || !validLon(around.Lon+dLon) {
		return errors.New("zone would cross the ±180° meridian; keep the protected point at least 2.5 × radius_m from it")
	}
	return nil
}

// candidatePolygon draws one polygon from s. In a local metre frame: n
// vertices at evenly spaced angles around a ring centre, each jittered by up
// to a quarter step (monotonic angles keep the ring simple) and placed
// 0.88–1.14·R from it; the ring is then shifted so its area centroid lies
// 0.26–0.30·R from around in a salt-determined direction. The radius band is
// narrower than the 0.8–1.25·R invariant so that the area centroid, which
// the jitter pulls off the ring centre, still leaves every vertex within it.
func candidatePolygon(s *saltedStream, around LatLon, radiusM float64) Polygon {
	n := minDerivedVertexN + int(s.float()*(maxDerivedVertexN-minDerivedVertexN+1))
	step := 2 * math.Pi / float64(n)
	xs, ys := make([]float64, n), make([]float64, n)
	for i := range n {
		a := float64(i)*step + s.between(-0.25, 0.25)*step
		r := s.between(0.88, 1.14) * radiusM
		xs[i], ys[i] = r*math.Cos(a), r*math.Sin(a)
	}

	theta := s.between(0, 2*math.Pi)
	d := s.between(0.26, 0.30) * radiusM
	gx, gy := ringCentroid(xs, ys)
	ox, oy := d*math.Cos(theta)-gx, d*math.Sin(theta)-gy

	mPerDegLon := metresPerDegLon * math.Cos(around.Lat*math.Pi/180)
	pg := make(Polygon, n)
	for i := range n {
		pg[i] = LatLon{Lat: around.Lat + (ys[i]+oy)/metresPerDegLat, Lon: around.Lon + (xs[i]+ox)/mPerDegLon}
	}
	return pg
}

// checkDerived reports whether pg meets every derived-zone invariant for the
// protected point around and radius radiusM. It measures the finished
// lat/lon polygon, not the construction's intermediate values.
func checkDerived(pg Polygon, around LatLon, radiusM float64) bool {
	n := len(pg)
	if n < minDerivedVertexN || n > maxDerivedVertexN || !inRange(pg) || !pg.Contains(around) || !isSimple(pg) {
		return false
	}
	lo, hi := 1+checkMargin, 1-checkMargin
	xs, ys := make([]float64, n), make([]float64, n)
	for i, p := range pg {
		xs[i] = (p.Lon - around.Lon) * math.Cos(around.Lat*math.Pi/180) * metresPerDegLon
		ys[i] = (p.Lat - around.Lat) * metresPerDegLat
	}
	for i := range n {
		j := (i + 1) % n
		if distToSegment(0, 0, xs[i], ys[i], xs[j], ys[j]) < minEdgeDistR*radiusM*lo {
			return false
		}
	}
	gx, gy := ringCentroid(xs, ys)
	if math.Hypot(gx, gy) < minCentroidDistR*radiusM*lo {
		return false
	}
	for i := range n {
		d := math.Hypot(xs[i]-gx, ys[i]-gy)
		if d < minVertexDistR*radiusM*lo || d > maxVertexDistR*radiusM*hi {
			return false
		}
	}
	return true
}

// inRange reports whether every vertex is finite and within ±90°/±180°.
func inRange(pg Polygon) bool {
	for _, v := range pg {
		if !validLat(v.Lat) || !validLon(v.Lon) {
			return false
		}
	}
	return true
}

// isSimple reports whether no two non-adjacent edges of pg touch.
func isSimple(pg Polygon) bool {
	n := len(pg)
	for a := range n {
		for b := a + 2; b < n; b++ {
			if a == 0 && b == n-1 {
				continue // adjacent through the closing edge
			}
			if segmentsIntersect(pg[a], pg[(a+1)%n], pg[b], pg[(b+1)%n]) {
				return false
			}
		}
	}
	return true
}

// distToSegment is the distance from (px, py) to the segment a–b.
func distToSegment(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0
	if l2 := dx*dx + dy*dy; l2 > 0 {
		t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/l2))
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// ringCentroid is the area centroid of the closed ring (xs[i], ys[i]).
func ringCentroid(xs, ys []float64) (cx, cy float64) {
	var a float64
	for i, j := 0, len(xs)-1; i < len(xs); j, i = i, i+1 {
		c := xs[j]*ys[i] - xs[i]*ys[j]
		a += c
		cx += (xs[j] + xs[i]) * c
		cy += (ys[j] + ys[i]) * c
	}
	return cx / (3 * a), cy / (3 * a)
}
