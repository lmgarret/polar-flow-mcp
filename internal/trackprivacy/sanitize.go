package trackprivacy

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// ErrNothingLeft is returned when fewer than two points remain after the
// privacy zones are cut.
var ErrNothingLeft = errors.New("nothing left outside the privacy zones")

// sensorOrder is the order of Report.Stripped.
var sensorOrder = []string{"hr", "cadence", "power", "elevation"}

// Sanitize returns a copy of a with every point inside a privacy zone
// removed, the loop closed where the outbound and inbound legs overlap,
// sensors outside the policy's keep list stripped and the start time rounded.
// Every output point is an input point, apart from one uniform time shift.
// It is deterministic and does not modify a. Errors never quote coordinates;
// fewer than two remaining points give ErrNothingLeft.
func (p *Policy) Sanitize(a Activity) (Activity, Report, error) {
	rep := Report{ZonesHit: []string{}, Stripped: []string{}}
	if err := validatePoints(a.Points); err != nil {
		return Activity{}, rep, err
	}
	r := newSanitizeRun(p, a.Points)
	kept := r.removeZones()
	if len(kept) < 2 {
		return Activity{}, rep, ErrNothingLeft
	}
	if p.closeLoop && r.endsInSameZone() {
		rep.LoopAttempted = true
		if lo, hi, ok := r.closeLoop(kept); ok {
			kept = kept[lo : hi+1]
			rep.LoopClosed = true
		}
	}

	out := a
	out.Points = r.output(kept)
	shift := p.startShift(out.Points[0].Time)
	for i := range out.Points {
		out.Points[i].Time = out.Points[i].Time.Add(shift)
	}
	r.fillReport(&rep, kept, out.Points)
	rep.StartShiftS = int(shift / time.Second)
	return out, rep, nil
}

// validatePoints checks that times are present and non-decreasing and that
// coordinates are valid. Errors name the point index, never its values.
func validatePoints(pts []Point) error {
	for i, pt := range pts {
		switch {
		case pt.Time.IsZero():
			return fmt.Errorf("point %d: time is missing", i)
		case i > 0 && pt.Time.Before(pts[i-1].Time):
			return fmt.Errorf("point %d: time is before the previous point's", i)
		case !validLat(pt.Lat):
			return fmt.Errorf("point %d: lat must be within -90–90", i)
		case !validLon(pt.Lon):
			return fmt.Errorf("point %d: lon must be within -180–180", i)
		}
	}
	return nil
}

// sanitizeRun holds the per-call state of Sanitize.
type sanitizeRun struct {
	p       *Policy
	in      []Point
	cum     []float64 // cum[i]: input path length from point 0 to point i
	inside  []bool    // point i lies inside some zone
	zoneHit []bool    // per zone, in file order
}

// keptPoint is an input point that survives zone removal.
type keptPoint struct {
	idx    int  // index into the input
	newSeg bool // starts a segment: in the input, or because of a cut
	cut    bool // starts a segment because of an interior cut
}

func newSanitizeRun(p *Policy, in []Point) *sanitizeRun {
	r := &sanitizeRun{
		p:       p,
		in:      in,
		cum:     make([]float64, len(in)),
		inside:  make([]bool, len(in)),
		zoneHit: make([]bool, len(p.zones)),
	}
	for i, pt := range in {
		if i > 0 {
			r.cum[i] = r.cum[i-1] + HaversineM(in[i-1].LatLon(), pt.LatLon())
		}
		for z, zone := range p.zones {
			if zone.Polygon.Contains(pt.LatLon()) {
				r.inside[i] = true
				r.zoneHit[z] = true
			}
		}
	}
	return r
}

// removeZones drops the points inside zones. A kept point starts a new
// segment (an interior cut) when points were removed just before it, or when
// the line from the previous kept point crosses a zone.
func (r *sanitizeRun) removeZones() []keptPoint {
	var kept []keptPoint
	for i, pt := range r.in {
		if r.inside[i] {
			continue
		}
		k := keptPoint{idx: i, newSeg: pt.NewSegment}
		if len(kept) > 0 {
			prev := kept[len(kept)-1].idx
			k.cut = i-prev > 1 || (!pt.NewSegment && r.lineCrossesZone(prev, i))
		}
		k.newSeg = k.newSeg || k.cut
		kept = append(kept, k)
	}
	return kept
}

// lineCrossesZone reports whether the line between input points i and j
// touches any zone, marking every zone it touches as hit.
func (r *sanitizeRun) lineCrossesZone(i, j int) bool {
	crosses := false
	for z, zone := range r.p.zones {
		if zone.Polygon.CrossedBy(r.in[i].LatLon(), r.in[j].LatLon()) {
			r.zoneHit[z] = true
			crosses = true
		}
	}
	return crosses
}

// endsInSameZone reports whether the first and last input points share at
// least one containing zone.
func (r *sanitizeRun) endsInSameZone() bool {
	a, b := r.in[0].LatLon(), r.in[len(r.in)-1].LatLon()
	for _, zone := range r.p.zones {
		if zone.Polygon.Contains(a) && zone.Polygon.Contains(b) {
			return true
		}
	}
	return false
}

// loopPair is a candidate (h, t) pair of positions in the kept list.
type loopPair struct {
	h, t       int
	cost, dist float64
}

// better orders candidates: lower trimmed path, then shorter join, then
// lower h, then lower t.
func (c loopPair) better(o loopPair) bool {
	if c.cost != o.cost {
		return c.cost < o.cost
	}
	if c.dist != o.dist {
		return c.dist < o.dist
	}
	if c.h != o.h {
		return c.h < o.h
	}
	return c.t < o.t
}

// closeLoop finds the pair (h, t), h in the head of the first segment and t
// in the tail of the last, each within maxExtraTrimM of path from its cut,
// that are at most joinToleranceM apart and trim the least path. It returns
// their positions in kept.
func (r *sanitizeRun) closeLoop(kept []keptPoint) (lo, hi int, ok bool) {
	headEnd := r.headCandidates(kept)
	tailStart := r.tailCandidates(kept)
	grid := r.newJoinGrid(kept[0])
	for j := len(kept) - 1; j >= tailStart; j-- {
		grid.add(j, r.in[kept[j].idx].LatLon())
	}

	firstM, lastM := r.cum[kept[0].idx], r.cum[kept[len(kept)-1].idx]
	var best loopPair
	for h := 0; h < headEnd; h++ {
		hp := r.in[kept[h].idx].LatLon()
		for _, t := range grid.near(hp) {
			if t <= h {
				continue
			}
			d := HaversineM(hp, r.in[kept[t].idx].LatLon())
			if d > r.p.joinToleranceM {
				continue
			}
			c := loopPair{h: h, t: t, dist: d,
				cost: (r.cum[kept[h].idx] - firstM) + (lastM - r.cum[kept[t].idx])}
			if !ok || c.better(best) {
				best, ok = c, true
			}
		}
	}
	return best.h, best.t, ok
}

// headCandidates returns the end (exclusive) of the head candidates: points
// of the first segment within maxExtraTrimM of path from its start.
func (r *sanitizeRun) headCandidates(kept []keptPoint) int {
	start := r.cum[kept[0].idx]
	j := 1
	for j < len(kept) && !kept[j].newSeg && r.cum[kept[j].idx]-start <= r.p.maxExtraTrimM {
		j++
	}
	return j
}

// tailCandidates returns the start of the tail candidates: points of the
// last segment within maxExtraTrimM of path from its end.
func (r *sanitizeRun) tailCandidates(kept []keptPoint) int {
	end := r.cum[kept[len(kept)-1].idx]
	j := len(kept) - 1
	for j > 0 && !kept[j].newSeg && end-r.cum[kept[j-1].idx] <= r.p.maxExtraTrimM {
		j--
	}
	return j
}

// joinGrid buckets tail candidates in square cells of twice the join
// tolerance in a local equirectangular frame, so the head search only
// measures nearby candidates. The frame only narrows the search: every
// candidate it yields is checked with HaversineM.
type joinGrid struct {
	cellM, cosLat float64
	cells         map[[2]int64][]int
}

func (r *sanitizeRun) newJoinGrid(origin keptPoint) *joinGrid {
	return &joinGrid{
		cellM:  2 * r.p.joinToleranceM,
		cosLat: math.Cos(r.in[origin.idx].Lat * math.Pi / 180),
		cells:  map[[2]int64][]int{},
	}
}

func (g *joinGrid) cell(ll LatLon) [2]int64 {
	x := ll.Lon * metresPerDegLon * g.cosLat / g.cellM
	y := ll.Lat * metresPerDegLat / g.cellM
	return [2]int64{int64(math.Floor(x)), int64(math.Floor(y))}
}

func (g *joinGrid) add(j int, ll LatLon) {
	c := g.cell(ll)
	g.cells[c] = append(g.cells[c], j)
}

// near returns the candidates in ll's cell and its eight neighbours.
func (g *joinGrid) near(ll LatLon) []int {
	c := g.cell(ll)
	var out []int
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			out = append(out, g.cells[[2]int64{c[0] + dx, c[1] + dy}]...)
		}
	}
	return out
}

// output copies the kept points, stripping the sensors the policy does not
// keep. Kept sensor values are copied too, so the output shares no memory
// with the input.
func (r *sanitizeRun) output(kept []keptPoint) []Point {
	out := make([]Point, len(kept))
	for j, k := range kept {
		in := r.in[k.idx]
		q := Point{Time: in.Time, Lat: in.Lat, Lon: in.Lon, NewSegment: j > 0 && k.newSeg}
		if r.p.keep["hr"] {
			q.HR = clonePtr(in.HR)
		}
		if r.p.keep["cadence"] {
			q.Cadence = clonePtr(in.Cadence)
		}
		if r.p.keep["power"] {
			q.PowerW = clonePtr(in.PowerW)
		}
		if r.p.keep["elevation"] {
			q.EleM = clonePtr(in.EleM)
		}
		out[j] = q
	}
	return out
}

func clonePtr[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// startShift is the uniform shift that moves t back to the previous multiple
// of startRoundingMin minutes since UTC midnight; zero when rounding is off.
func (p *Policy) startShift(t time.Time) time.Duration {
	if p.startRoundingMin == 0 {
		return 0
	}
	u := t.UTC()
	sinceMidnight := u.Sub(time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC))
	return sinceMidnight.Truncate(time.Duration(p.startRoundingMin)*time.Minute) - sinceMidnight
}

// fillReport sets the counts, distances, durations and zones of rep.
func (r *sanitizeRun) fillReport(rep *Report, kept []keptPoint, out []Point) {
	n, firstIdx, lastIdx := len(r.in), kept[0].idx, kept[len(kept)-1].idx
	rep.PointsIn, rep.PointsOut = n, len(out)
	rep.DistanceInM = round1(r.cum[n-1])
	rep.DistanceOutM = round1(segmentDistance(out))
	rep.DurationInS = wholeSeconds(r.in[n-1].Time.Sub(r.in[0].Time))
	rep.DurationOutS = wholeSeconds(out[len(out)-1].Time.Sub(out[0].Time))
	rep.HeadTrimmedM = round1(r.cum[firstIdx])
	rep.TailTrimmedM = round1(r.cum[n-1] - r.cum[lastIdx])
	for _, k := range kept[1:] {
		if k.cut {
			rep.InteriorCuts++
		}
	}
	for z, hit := range r.zoneHit {
		if hit {
			rep.ZonesHit = append(rep.ZonesHit, r.p.zones[z].Name)
		}
	}
	for _, s := range sensorOrder {
		if !r.p.keep[s] {
			rep.Stripped = append(rep.Stripped, s)
		}
	}
}

// segmentDistance sums the haversine distance between consecutive points of
// the same segment.
func segmentDistance(pts []Point) float64 {
	var d float64
	for i := 1; i < len(pts); i++ {
		if !pts[i].NewSegment {
			d += HaversineM(pts[i-1].LatLon(), pts[i].LatLon())
		}
	}
	return d
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func wholeSeconds(d time.Duration) int { return int(d.Round(time.Second) / time.Second) }
