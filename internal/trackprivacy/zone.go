package trackprivacy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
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

// derivePolygon builds the irregular, off-centre polygon of an around zone.
// It is a deterministic function of its inputs. Guarantees (tested): 8–12
// vertices, simple, around inside it at least 0.3·radiusM from every edge,
// and the polygon's centroid at least 0.25·radiusM from around.
//
// Construction, in a local metre frame centred on around: n vertices at
// evenly spaced angles around a ring centre, each jittered by up to a quarter
// step and placed 0.80–1.25·R from it (monotonic angles keep the ring
// simple); the ring is then shifted so its area centroid lies 0.25–0.30·R
// from around in a salt-determined direction. The shift moves the ring centre
// at most ~0.5·R from around, which leaves every edge ≥ ~0.42·R away (checked
// over 60 000 salts).
func derivePolygon(salt, name string, around LatLon, radiusM float64) Polygon {
	s := newSaltedStream(salt, name, around, radiusM)

	// The ring around its own centre, in metres.
	n := 8 + int(s.float()*5) // 8..12
	step := 2 * math.Pi / float64(n)
	xs, ys := make([]float64, n), make([]float64, n)
	for i := range n {
		a := float64(i)*step + s.between(-0.25, 0.25)*step
		r := s.between(0.80, 1.25) * radiusM
		xs[i], ys[i] = r*math.Cos(a), r*math.Sin(a)
	}

	// Place the ring so that its area centroid, not just its centre, sits
	// d from around in direction theta: the jittered radii pull the area
	// centroid off the ring centre by up to ~0.2·R, which could otherwise
	// bring it back over the protected point.
	theta := s.between(0, 2*math.Pi)
	d := s.between(0.25, 0.30) * radiusM
	gx, gy := ringCentroid(xs, ys)
	ox, oy := d*math.Cos(theta)-gx, d*math.Sin(theta)-gy

	mPerDegLon := metresPerDegLon * math.Cos(around.Lat*math.Pi/180)
	pg := make(Polygon, n)
	for i := range n {
		pg[i] = LatLon{Lat: around.Lat + (ys[i]+oy)/metresPerDegLat, Lon: around.Lon + (xs[i]+ox)/mPerDegLon}
	}
	return pg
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
